package service

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

// genericInstallFolders 是安装目录里常见的「放启动程序」子目录名，不是游戏标题。
var genericInstallFolders = map[string]bool{
	"游戏启动在这里面": true, "启动游戏": true, "开始游戏": true, "游戏目录": true, "游戏本体": true,
	"bin": true, "binaries": true, "win64": true, "win32": true, "x64": true, "x86": true,
	"game": true, "client": true, "launcher": true, "start": true,
}

var (
	// 安装目录名开头的 [PC]、【PC硬盘】、『汉化组』 这类标签，不是标题的一部分。
	installTitleTag = regexp.MustCompile(`^\s*(?:\[[^\]]*\]|【[^】]*】|『[^』]*』)\s*`)
	// 文件夹名末尾的 Ver1.05 / Version 2 这类版本号。前面只能是开头、分隔符或汉字，
	// 免得把 Server1.0 这种英文单词里的 ver 当成版本号截掉。
	installTitleVersion = regexp.MustCompile(`(?i)(^|[\s_-]|[\p{Han}])(?:ver(?:sion)?\.?)[\s_-]*\d+(?:\.\d+)*$`)
)

// gameLocalizedNames 返回给界面的多语言标题。来源按优先级：
//  1. 库里已有的标题（Steam appinfo 缓存）；
//  2. 游戏目录里自带的多语言 readme（readme_cns / readme_cnt / readme_en / readme_jp）；
//  3. 仍然没有简体中文标题、显示名又是拉丁字母时，用清理后的中文安装目录名兜底。
func gameLocalizedNames(g store.Game) map[string]string {
	if g.NameEdited {
		return g.LocalizedNames
	}
	names := g.LocalizedNames
	if derived := readmeLocalizedTitles(g.InstallDir); len(derived) > 0 {
		merged := make(map[string]string, len(names)+len(derived))
		for lang, title := range names {
			merged[lang] = title
		}
		added := false
		for lang, title := range derived {
			if merged[lang] == "" {
				merged[lang] = title
				added = true
			}
		}
		if added {
			names = merged
		}
	}
	if names["schinese"] == "" && g.Name != "" && !hasHan(g.Name) {
		if title := installFolderTitle(g.InstallDir); title != "" {
			merged := make(map[string]string, len(names)+1)
			for lang, name := range names {
				merged[lang] = name
			}
			merged["schinese"] = title
			names = merged
		}
	}
	return names
}

// installTitleDirs 返回读 readme 和从目录名猜标题时要看的目录。安装目录本身是
// 「游戏启动在这里面」这类启动子目录时，把上一级游戏目录也算上。
func installTitleDirs(installDir string) []string {
	installDir = strings.TrimSpace(installDir)
	if installDir == "" {
		return nil
	}
	clean := filepath.Clean(installDir)
	if clean == "" || clean == "." {
		return nil
	}
	dirs := []string{clean}
	cur := clean
	for i := 0; i < 3; i++ {
		base := filepath.Base(cur)
		if base == "." || base == string(filepath.Separator) || !genericInstallFolders[strings.ToLower(base)] {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur || parent == "." {
			break
		}
		dirs = append(dirs, parent)
		cur = parent
	}
	return dirs
}

// installFolderTitle 从安装目录名里取一个适合显示的中文标题。安装目录本身是「游戏启动在这里面」
// 这类启动子目录时，往上看一级游戏目录。只收含汉字且不含假名的名字。
func installFolderTitle(installDir string) string {
	dirs := installTitleDirs(installDir)
	if len(dirs) == 0 {
		return ""
	}
	base := filepath.Base(dirs[len(dirs)-1])
	title := cleanInstallTitle(base)
	if title == "" || !hasHan(title) || hasKana(title) {
		return ""
	}
	return title
}

func cleanInstallTitle(name string) string {
	name = strings.TrimSpace(name)
	for {
		next := strings.TrimSpace(installTitleTag.ReplaceAllString(name, ""))
		if next == name {
			break
		}
		name = next
	}
	name = strings.TrimSpace(installTitleVersion.ReplaceAllString(name, "$1"))
	return strings.Join(strings.Fields(name), " ")
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func hasKana(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			return true
		}
	}
	return false
}
