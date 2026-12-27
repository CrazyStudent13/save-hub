package saves

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// settingTokens 是只存设置的文件（Easy Save 3 的 .es3 JSON）常见的顶层字段词。
// 只有顶层每个字段都像设置时才当配置；带进度/金钱/等级之类字段的仍算存档。
var settingTokens = map[string]bool{
	"volume": true, "sound": true, "bgm": true, "voice": true, "music": true, "audio": true,
	"setting": true, "settings": true, "config": true, "option": true, "options": true,
	"graphic": true, "graphics": true, "resolution": true, "language": true, "locale": true,
	"fullscreen": true, "window": true, "brightness": true, "quality": true, "keybind": true,
	"keybinding": true, "input": true, "mouse": true, "sensitivity": true, "vsync": true,
	"framerate": true, "fps": true, "display": true, "textspeed": true, "autospeed": true,
	"font": true, "skip": true, "speed": true,
}

// IsConfigOnly 判断一个 Easy Save 3 的 .es3 文件是不是只存了设置（音量、分辨率、语言等）。
// 这种文件常叫 SaveFile.es3，扩展名像存档，其实是设置，不能占一个存档位。
// 只读 .es3，且只读不超过 1 MB 的 JSON；其它文件直接返回 false，避免嗅探变慢。
func IsConfigOnly(fullPath string) bool {
	if strings.ToLower(filepath.Ext(fullPath)) != ".es3" {
		return false
	}
	info, err := os.Stat(fullPath)
	if err != nil || info.Size() == 0 || info.Size() > 1<<20 {
		return false
	}
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return false
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || len(top) == 0 {
		return false
	}
	for k := range top {
		if !settingKey(k) {
			return false
		}
	}
	return true
}

func settingKey(key string) bool {
	for _, w := range nameWords(key) {
		if settingTokens[w] {
			return true
		}
	}
	return false
}
