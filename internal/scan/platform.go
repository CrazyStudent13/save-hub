package scan

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// 游戏安装来源（平台）。值存进库里并给界面显示；认不出来的留空。
const (
	PlatformSteam     = "steam"
	PlatformEpic      = "epic"
	PlatformWeGame    = "wegame"
	PlatformGOG       = "gog"
	PlatformEA        = "ea"
	PlatformUbisoft   = "ubisoft"
	PlatformXbox      = "xbox"
	PlatformBattleNet = "battlenet"
	PlatformRockstar  = "rockstar"
	PlatformHoYoPlay  = "hoyoplay"
	PlatformAmazon    = "amazon"
	PlatformItch      = "itch"
	PlatformBethesda  = "bethesda"
	PlatformRiot      = "riot"
)

// platformDirPatterns 按安装目录里连续的目录名识别平台。Steam 另有安装清单确认，
// 最终以清单为准；其他平台没有统一的清单格式，先认常见的默认安装位置。
// 认不出来的留空（界面显示来源未识别），不硬猜。
var platformDirPatterns = []struct {
	platform string
	dirs     []string
}{
	{PlatformEpic, []string{"epic games"}},
	{PlatformWeGame, []string{"wegameapps"}},
	{PlatformWeGame, []string{"tgpapps"}},
	{PlatformWeGame, []string{"wegame", "rail_apps"}},
	{PlatformWeGame, []string{"wegame", "games"}},
	{PlatformWeGame, []string{"wegame", "apps"}},
	{PlatformGOG, []string{"gog games"}},
	{PlatformGOG, []string{"gog galaxy"}},
	{PlatformEA, []string{"ea games"}},
	{PlatformEA, []string{"origin games"}},
	{PlatformUbisoft, []string{"ubisoft game launcher"}},
	{PlatformUbisoft, []string{"ubisoft connect"}},
	{PlatformUbisoft, []string{"ubisoft", "games"}},
	{PlatformXbox, []string{"xboxgames"}},
	{PlatformBattleNet, []string{"battle.net"}},
	{PlatformBattleNet, []string{"battlenet"}},
	{PlatformRockstar, []string{"rockstar games"}},
	{PlatformHoYoPlay, []string{"hoyoplay"}},
	{PlatformHoYoPlay, []string{"mihoyo launcher"}},
	{PlatformAmazon, []string{"amazon games"}},
	{PlatformItch, []string{"itch", "apps"}},
	{PlatformItch, []string{"itch.io"}},
	{PlatformBethesda, []string{"bethesda.net launcher"}},
	{PlatformRiot, []string{"riot games"}},
}

// PlatformFromInstallDir 按安装目录推断游戏来自哪个平台；认不出来返回空串。
// 只匹配完整的目录名，不做子串匹配，免得路径里别的名字被误认成平台。
func PlatformFromInstallDir(dir string) string {
	if dir == "" {
		return ""
	}
	parts := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(dir, `\`, "/")), func(r rune) bool {
		return r == '/'
	})
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "steamapps" && parts[i+1] == "common" {
			return PlatformSteam
		}
	}
	for _, rule := range platformDirPatterns {
		if containsParts(parts, rule.dirs) {
			return rule.platform
		}
	}
	return ""
}

// containsParts 判断 parts 里是否连续出现 want。
func containsParts(parts, want []string) bool {
	for i := 0; i+len(want) <= len(parts); i++ {
		match := true
		for j := range want {
			if parts[i+j] != want[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// epicApp 是 Epic 安装清单里的一款游戏。
type epicApp struct {
	Name       string
	InstallDir string
}

// loadEpic 读 Epic Games Launcher 的安装清单（每个游戏一个 .item JSON），
// 返回本机装着、目录还在的游戏。清单目录为空或读不了就返回 nil。
func loadEpic(manifestDir string) []epicApp {
	if manifestDir == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(manifestDir, "*.item"))
	apps := make([]epicApp, 0, len(files))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var doc struct {
			DisplayName     string `json:"DisplayName"`
			InstallLocation string `json:"InstallLocation"`
		}
		// 有些清单文件带 UTF-8 BOM。
		if json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &doc) != nil {
			continue
		}
		install := filepath.Clean(doc.InstallLocation)
		if doc.DisplayName == "" || doc.InstallLocation == "" || !isDir(install) {
			continue
		}
		apps = append(apps, epicApp{Name: doc.DisplayName, InstallDir: install})
	}
	return apps
}

// attachEpic 用 Epic 安装清单补安装目录和平台。安装目录对得上的优先；
// 没有安装目录时，名字规范化后完全一样且只对应一款 Epic 游戏才认。
func attachEpic(cands []Candidate, apps []epicApp) {
	if len(apps) == 0 {
		return
	}
	byName := map[string]epicApp{}
	dup := map[string]bool{}
	for _, app := range apps {
		key := normName(app.Name)
		if key == "" {
			continue
		}
		if _, seen := byName[key]; seen {
			dup[key] = true
			continue
		}
		byName[key] = app
	}
	for i := range cands {
		c := &cands[i]
		if c.Platform == "" && c.InstallDir != "" {
			for _, app := range apps {
				if sameOrUnder(app.InstallDir, c.InstallDir) {
					c.Platform = PlatformEpic
					break
				}
			}
		}
		if c.Platform != "" || c.InstallDir != "" {
			continue
		}
		key := normName(c.Name)
		if key == "" || dup[key] {
			continue
		}
		app, ok := byName[key]
		if !ok {
			continue
		}
		c.InstallDir = app.InstallDir
		c.InstallExes = union(c.InstallExes, ExesIn(app.InstallDir))
		c.Platform = PlatformEpic
	}
}

// sameOrUnder 判断 child 是否和 parent 相同或在它下面。两个路径先规范化。
func sameOrUnder(parent, child string) bool {
	if parent == "" || child == "" {
		return false
	}
	p, c := NormPath(parent), NormPath(child)
	return p == c || isWithin(p, c)
}
