//go:build windows

package scan

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// uninstallKeys 是「已安装程序」在注册表里的几个位置：64 位、32 位兼容层和当前用户。
var uninstallKeys = []struct {
	root registry.Key
	path string
}{
	{registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
	{registry.LOCAL_MACHINE, `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	{registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
}

// uninstallDirs 从注册表的「已安装程序」里收集游戏名 → 安装目录。
// 非商店游戏的安装位置大多在这里登记过；Steam 的游戏走自己的清单，不在这张表里。
// 名字用 normName 规范化，匹配的时候两边都过一遍它。
func uninstallDirs() map[string]string {
	out := map[string]string{}
	for _, k := range uninstallKeys {
		root, err := registry.OpenKey(k.root, k.path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, err := root.ReadSubKeyNames(-1)
		root.Close()
		if err != nil {
			continue
		}
		for _, name := range names {
			sub, err := registry.OpenKey(k.root, k.path+`\`+name, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			display, _, _ := sub.GetStringValue("DisplayName")
			dir := installedDir(sub)
			sub.Close()
			key := normName(display)
			if key == "" || dir == "" {
				continue
			}
			if _, seen := out[key]; !seen {
				out[key] = dir
			}
		}
	}
	return out
}

// installedDir 从一条安装记录里拿出安装目录：优先用 DisplayIcon 指着的那个 exe（去掉
// 「,0」这种图标序号后缀）所在的目录，其次用 InstallLocation；哪个都不存在就算了。
func installedDir(sub registry.Key) string {
	if icon, _, _ := sub.GetStringValue("DisplayIcon"); icon != "" {
		// 有的写成「...,0」：逗号后面是图标序号。
		if i := strings.LastIndex(icon, ","); i > 0 {
			icon = icon[:i]
		}
		icon = strings.Trim(icon, `"`)
		if info, err := os.Stat(icon); err == nil {
			if info.IsDir() {
				return icon
			}
			return filepath.Dir(icon)
		}
	}
	if loc, _, _ := sub.GetStringValue("InstallLocation"); loc != "" {
		if info, err := os.Stat(loc); err == nil && info.IsDir() {
			return filepath.Clean(loc)
		}
	}
	return ""
}
