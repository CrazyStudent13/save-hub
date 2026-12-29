//go:build windows

package unityprefs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var procRegSetValueExW = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegSetValueExW")

// Find 找某个 Unity 游戏对应的 PlayerPrefs 注册表键。只有键里出现不像设置项的
// 游戏进度值才返回，省得把只存分辨率、音量设置的 PlayerPrefs 当成存档。
func Find(vendor, product string) (string, bool) {
	vendor, product = strings.TrimSpace(vendor), strings.TrimSpace(product)
	if vendor == "" || product == "" {
		return "", false
	}
	key := `Software\` + vendor + `\` + product
	if err := ValidateKey(key); err != nil {
		return "", false
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer k.Close()
	names, err := k.ReadValueNames(-1)
	if err != nil || !looksLikeUnityPrefs(names) {
		return "", false
	}
	return key, true
}

// Inspect 返回注册表存档此刻的概况。键不存在不算错误，Present 为 false。
func Inspect(key string) (Info, error) {
	if err := ValidateKey(key); err != nil {
		return Info{}, err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return Info{}, nil
	}
	if err != nil {
		return Info{}, fmt.Errorf("读取注册表存档失败：%w", err)
	}
	defer k.Close()
	values, err := readAllValues(k)
	if err != nil {
		return Info{}, err
	}
	info := Info{Present: true, Values: len(values)}
	for _, v := range values {
		info.Bytes += int64(len(v.Data))
	}
	if stat, err := k.Stat(); err == nil {
		info.Modified = stat.ModTime()
	}
	return info, nil
}

// WriteSnapshot 把注册表键里的全部值导出到 destDir/playerprefs.json。
func WriteSnapshot(key, destDir string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("注册表存档不存在：HKCU\\%s", key)
	}
	if err != nil {
		return fmt.Errorf("读取注册表存档失败：%w", err)
	}
	defer k.Close()
	values, err := readAllValues(k)
	if err != nil {
		return err
	}
	data, err := encodeSnapshot(key, values)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(destDir, SnapshotFileName), data, 0o644)
}

// RestoreSnapshot 用快照整套覆盖注册表键里的值，并把快照里没有的值删掉。
func RestoreSnapshot(key, snapshotDir string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(snapshotDir, SnapshotFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("这份备份里没有注册表存档文件 %s", SnapshotFileName)
		}
		return fmt.Errorf("读取注册表存档失败：%w", err)
	}
	snap, err := decodeSnapshot(data)
	if err != nil {
		return err
	}
	if !strings.EqualFold(snap.Key, key) {
		return fmt.Errorf("备份里的注册表位置（%s）和游戏对不上", snap.Key)
	}
	return applySnapshot(key, snap.Values)
}

// Delete 删除一个 PlayerPrefs 注册表键，键本来就不存在时返回 nil。
func Delete(key string) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("删除注册表存档失败：%w", err)
	}
	return nil
}

func applySnapshot(key string, target []Value) error {
	k, existed, err := registry.CreateKey(registry.CURRENT_USER, key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开注册表存档位置失败：%w", err)
	}
	before, err := readAllValues(k)
	if err != nil {
		k.Close()
		if !existed {
			_ = registry.DeleteKey(registry.CURRENT_USER, key)
		}
		return fmt.Errorf("读取当前注册表存档失败：%w", err)
	}
	if err := applyValues(k, target); err != nil {
		rbErr := applyValues(k, before)
		k.Close()
		if rbErr == nil && !existed {
			_ = registry.DeleteKey(registry.CURRENT_USER, key)
		}
		if rbErr != nil {
			return fmt.Errorf("%w；回滚注册表也失败：%v", err, rbErr)
		}
		return err
	}
	return k.Close()
}

// applyValues 把注册表键调整成恰好是 target 这些值。调用方负责在失败时回滚。
func applyValues(k registry.Key, target []Value) error {
	currentNames, err := k.ReadValueNames(-1)
	if err != nil {
		return fmt.Errorf("列举当前注册表值失败：%w", err)
	}
	want := make(map[string]bool, len(target))
	for _, v := range target {
		want[strings.ToLower(v.Name)] = true
	}
	for _, v := range target {
		if err := setRawValue(k, v.Name, v.Type, v.Data); err != nil {
			return fmt.Errorf("写入注册表值 %q 失败：%w", v.Name, err)
		}
	}
	for _, name := range currentNames {
		if want[strings.ToLower(name)] {
			continue
		}
		if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("删除旧注册表值 %q 失败：%w", name, err)
		}
	}
	return nil
}

func readAllValues(k registry.Key) ([]Value, error) {
	names, err := k.ReadValueNames(-1)
	if err != nil {
		return nil, fmt.Errorf("列举注册表值失败：%w", err)
	}
	sort.Strings(names)
	values := make([]Value, 0, len(names))
	for _, name := range names {
		typ, data, err := readValue(k, name)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("读取注册表值 %q 失败：%w", name, err)
		}
		values = append(values, Value{Name: name, Type: typ, Data: data})
	}
	return values, nil
}

func readValue(k registry.Key, name string) (uint32, []byte, error) {
	// GetValue 传空缓冲区时只返回需要多大的缓冲区；先问大小，再按大小读。
	n, typ, err := k.GetValue(name, nil)
	if err != nil {
		return 0, nil, err
	}
	if n == 0 {
		return typ, []byte{}, nil
	}
	buf := make([]byte, n)
	for {
		n, typ, err := k.GetValue(name, buf)
		if err == nil {
			if n > len(buf) {
				n = len(buf)
			}
			out := make([]byte, n)
			copy(out, buf[:n])
			return typ, out, nil
		}
		if !errors.Is(err, registry.ErrShortBuffer) {
			return 0, nil, err
		}
		if n == 0 {
			return typ, []byte{}, nil
		}
		if n <= len(buf) {
			return 0, nil, err
		}
		buf = make([]byte, n)
	}
}

func setRawValue(k registry.Key, name string, typ uint32, data []byte) error {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	var dataPtr uintptr
	if len(data) > 0 {
		dataPtr = uintptr(unsafe.Pointer(&data[0]))
	}
	r, _, _ := procRegSetValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(p)), 0, uintptr(typ), dataPtr, uintptr(len(data)))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}
