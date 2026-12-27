// Package unityprefs 读写 Unity PlayerPrefs 在 Windows 注册表里的存档。
//
// 存档是 HKCU\Software\<公司>\<产品> 下的注册表值。快照把它导出成一个
// playerprefs.json，里面保留每个值的注册表类型和原始字节，恢复时按原样写回。
package unityprefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// SnapshotFileName 是注册表快照在快照目录里的固定文件名。
const SnapshotFileName = "playerprefs.json"

const snapshotVersion = 1

// Value 是注册表里的一个值：保留原始类型和数据，恢复时不改写它的表示方式。
type Value struct {
	Name string `json:"name"`
	Type uint32 `json:"type"`
	Data []byte `json:"data"`
}

// Info 是一款游戏当前注册表存档的概况，给详情页展示用。
type Info struct {
	Present  bool
	Values   int
	Bytes    int64
	Modified time.Time
}

type snapshot struct {
	Version int     `json:"version"`
	Key     string  `json:"key"`
	Values  []Value `json:"values"`
}

// ValidateKey 限定只能操作 HKCU\Software 下的普通游戏子键，避免把系统注册表当存档。
func ValidateKey(key string) error {
	if key == "" {
		return errors.New("注册表位置为空")
	}
	if strings.ContainsAny(key, "/\x00") {
		return fmt.Errorf("注册表位置不合法：%s", key)
	}
	parts := strings.Split(key, `\`)
	if len(parts) < 3 || !strings.EqualFold(parts[0], "Software") {
		return fmt.Errorf("注册表位置必须在 HKCU\\Software 下：%s", key)
	}
	for _, p := range parts[1:] {
		if p == "" || p == "." || p == ".." {
			return fmt.Errorf("注册表位置不合法：%s", key)
		}
		for _, r := range p {
			if r < 0x20 {
				return fmt.Errorf("注册表位置不合法：%s", key)
			}
		}
	}
	switch strings.ToLower(parts[1]) {
	case "microsoft", "policies", "classes", "wow6432node":
		return fmt.Errorf("不能把系统注册表位置当存档：%s", key)
	}
	return nil
}

func encodeSnapshot(key string, values []Value) ([]byte, error) {
	if err := ValidateKey(key); err != nil {
		return nil, err
	}
	sorted := append([]Value(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Name == sorted[i-1].Name {
			return nil, fmt.Errorf("注册表值 %q 重复", sorted[i].Name)
		}
	}
	data, err := json.MarshalIndent(snapshot{Version: snapshotVersion, Key: key, Values: sorted}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func decodeSnapshot(data []byte) (snapshot, error) {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return snapshot{}, fmt.Errorf("注册表存档格式不对：%w", err)
	}
	if snap.Version != snapshotVersion {
		return snapshot{}, fmt.Errorf("不认识的注册表存档版本：%d", snap.Version)
	}
	if err := ValidateKey(snap.Key); err != nil {
		return snapshot{}, err
	}
	seen := map[string]bool{}
	for _, v := range snap.Values {
		if strings.ContainsRune(v.Name, 0) {
			return snapshot{}, fmt.Errorf("注册表值名不合法：%q", v.Name)
		}
		if seen[v.Name] {
			return snapshot{}, fmt.Errorf("注册表值 %q 重复", v.Name)
		}
		seen[v.Name] = true
	}
	return snap, nil
}

// looksLikeUnityPrefs 根据值名判断一个注册表键是不是 Unity PlayerPrefs。
// Unity 的值名都带 _h<hash> 后缀；设置项（分辨率、音量、语言等）不算进度，
// 只有发现至少一个不是设置项的值，才认为这款游戏把进度存在注册表里。
func looksLikeUnityPrefs(names []string) bool {
	for _, name := range names {
		base, ok := unityPrefBase(name)
		if ok && !isSettingName(base) {
			return true
		}
	}
	return false
}

func unityPrefBase(name string) (string, bool) {
	low := strings.ToLower(name)
	i := strings.LastIndex(low, "_h")
	if i <= 0 || i+2 >= len(name) {
		return "", false
	}
	for _, r := range low[i+2:] {
		if r < '0' || r > '9' {
			return "", false
		}
	}
	return name[:i], true
}

// isSettingName 判断 PlayerPrefs 的键名是不是常见设置项，而不是游戏进度。
func isSettingName(name string) bool {
	compact := strings.Map(func(r rune) rune {
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return -1
	}, name)
	if compact == "" {
		return true
	}
	if strings.HasPrefix(compact, "screenmanager") || strings.HasPrefix(compact, "unity") {
		return true
	}
	for _, word := range []string{
		"volume", "resolution", "resulution", "resoulution",
		"fullscreen", "fullscrean", "window", "vsync", "vertsync", "verticalsync", "quality",
		"language", "brightness", "gamma", "sensitivity", "sound", "music",
		"voice", "bgm", "fps", "framerate", "antialiasing", "shadow", "texture",
		"selector", "switch", "tutorial", "setting", "config", "audio", "video",
		"resource", "cache", "download", "bundle", "device", "uuid", "account",
		"login", "cookie", "hosts", "debug", "installpath", "performance",
	} {
		if strings.Contains(compact, word) {
			return true
		}
	}
	return false
}
