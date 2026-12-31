//go:build windows

package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Windows 的回收站：走 shell 的 SHFileOperation。它和资源管理器里删东西是同一条路，
// 放进去的东西能在回收站里看到、能还原，盘里占的是回收站的份额。
type bin struct{}

var (
	modShell32            = syscall.NewLazyDLL("shell32.dll")
	procSHFileOperation   = modShell32.NewProc("SHFileOperationW")
	procSHQueryRecycleBin = modShell32.NewProc("SHQueryRecycleBinW")
)

const (
	foDelete = 3 // 删除

	fofSilent          = 0x0004 // 不显示进度框
	fofNoConfirmation  = 0x0010 // 不问「确定要删吗」，确认是调用方自己弹窗的事
	fofAllowUndo       = 0x0040 // 尽量放进回收站
	fofNoErrorUI       = 0x0400 // 不弹系统的错误框，错误用返回值交给调用方
	fofWantNukeWarning = 0x4000 // 放不进回收站、只能永久删除时必须问用户，不许悄悄直接删
)

// shFileOpStruct 对应 SHFILEOPSTRUCTW。字段顺序和 C 一致；对齐靠 Go 按字段类型自己补的空白，
// amd64 和 386 上补出来的位置和 C 编译器的一样。
type shFileOpStruct struct {
	hwnd              uintptr
	wFunc             uint32
	pFrom, pTo        *uint16
	fFlags            uint16
	aborted           int32
	hNameMappings     uintptr
	lpszProgressTitle *uint16
}

// shQueryRBInfo 对应 SHQUERYRBINFO。C 的 SHQUERYRBINFO 只有一个 DWORD 的 cbSize，
// 后面要补 4 个字节的空白才轮到 8 字节对齐的 i64Size：这里显式写出填充，
// 32 位和 64 位上的布局都和 C 一样，Size 填的 unsafe.Sizeof 也就是 24。
type shQueryRBInfo struct {
	Size  uint32
	_     uint32
	Bytes int64
	Items int64
}

// checkPathLength 拦住 SHFileOperationW 处理不了的长路径：它内部按 MAX_PATH 算，
// 超过 259 个 UTF-16 码元的路径会被截断或指错位置，所以宁可拒绝，也绝不改成直接删。
func checkPathLength(path string) error {
	if n := len(utf16.Encode([]rune(path))); n >= 260 {
		return fmt.Errorf("路径太长（%d 个字符）：回收站接口不支持超过 259 个字符的路径，请手动删除：%s", n, path)
	}
	return nil
}

// Available 看 path 所在的盘有没有回收站。只查，不动任何东西。
func (bin) Available(path string) error {
	if err := checkPathLength(path); err != nil {
		return err
	}
	return checkVolume(path)
}

// Recycle 把一个目录放进回收站。所在的盘没有回收站时什么都不动，直接报错。
// 放不进去（比如超过了回收站的容量）时 Windows 会当场问用户要不要永久删除：用户说不，
// 目录原地不动，这里报错。
func (bin) Recycle(path string) error {
	path = filepath.Clean(path)
	if err := checkPathLength(path); err != nil {
		return err
	}
	if err := checkVolume(path); err != nil {
		return err
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("放进回收站要完整的绝对路径：%s", path)
	}
	// pFrom 是一串以两个零结尾的路径。
	from := utf16.Encode([]rune(path))
	from = append(from, 0, 0)
	op := shFileOpStruct{
		wFunc:  foDelete,
		pFrom:  &from[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI | fofWantNukeWarning,
	}
	ret, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if ret != 0 {
		return fmt.Errorf("放进回收站失败（代码 0x%x）", ret)
	}
	if op.aborted != 0 {
		return errors.New("已取消，没有删除")
	}
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("操作结束以后目录还在原地，没有删除")
	}
	return nil
}

// recycleBinItems 返回 path 所在盘的回收站里现在有几样东西，顺带说明这个盘有没有回收站。
func recycleBinItems(path string) (int64, error) {
	var info shQueryRBInfo
	info.Size = uint32(unsafe.Sizeof(info))
	root, err := syscall.UTF16PtrFromString(volumeRoot(path))
	if err != nil {
		return 0, err
	}
	hr, _, _ := procSHQueryRecycleBin.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&info)))
	// HRESULT 失败时最高位是 1。
	if int32(hr) < 0 {
		return 0, fmt.Errorf("%w（%s 这个盘）", ErrUnavailable, volumeRoot(path))
	}
	return info.Items, nil
}

func checkVolume(path string) error {
	_, err := recycleBinItems(path)
	return err
}

// volumeRoot 返回 path 所在盘的根目录，I:\game\X 就是 I:\。
func volumeRoot(path string) string {
	volume := filepath.VolumeName(path)
	if volume == "" {
		volume = filepath.VolumeName(mustAbs(path))
	}
	return volume + string(filepath.Separator)
}

func mustAbs(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}
