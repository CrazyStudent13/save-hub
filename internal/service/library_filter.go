package service

import (
	"path/filepath"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/gamemode"
	"github.com/CrazyStudent13/save-hub/internal/icon"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 自动扫描到的目录要满足「有实际存档」或「有足够强的游戏身份」才出现在列表里：
//   - 实际存档：scan.HasSaves 能分析出存档位；
//   - 强身份：内置预设、Steam AppID、已知网游/含联机名单，或者带真实主程序的安装目录。
//
// 只有引擎日志/配置/缓存的目录（比如 CrashReportClient、Live2DViewerEX、b1）会被隐藏；
// 以后真的出现存档时，它们还能重新被扫回来。手动添加、已有快照、已有自定义分类的条目
// 永远保留，不受这条规则和同名去重影响。

// saveEvidence 缓存每个目录有没有可识别存档位，避免同名比较时反复扫同一个目录。
type saveEvidence struct {
	cache map[string]bool
}

func (e *saveEvidence) has(path string) bool {
	key := scan.NormPath(path)
	if v, ok := e.cache[key]; ok {
		return v
	}
	v := scan.HasSaves(path)
	e.cache[key] = v
	return v
}

func (e *saveEvidence) hasAny(paths []string) bool {
	for _, p := range paths {
		if e.has(p) {
			return true
		}
	}
	return false
}

// validInstallDir 判断一个安装目录是否真的有游戏主程序。安装器/卸载器目录
// （比如 InstallShield 的安装缓存）不算：它们只有 setup.exe / unins*.exe。
func validInstallDir(dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false
	}
	clean := strings.ToLower(filepath.Clean(dir))
	if strings.Contains(clean, "installshield installation information") ||
		strings.Contains(clean, `\windows\installer`) {
		return false
	}
	return icon.MainExe(dir) != ""
}

func candidateStrong(c scan.Candidate) bool {
	if c.IsPreset() || c.SteamAppID != "" {
		return true
	}
	if c.RegistryKey != "" {
		return true
	}
	if validInstallDir(c.InstallDir) {
		return true
	}
	return gamemode.Classify(c.Name, c.SteamAppID, c.ExeNames, c.InstallDir, c.Path) != ""
}

func gameStrong(g store.Game) bool {
	if g.SteamAppID != "" || g.RegistryKey != "" || validInstallDir(g.InstallDir) {
		return true
	}
	return gamemode.Classify(g.Name, g.SteamAppID, g.ExeNames, g.InstallDir, g.Path) != ""
}

// protectedGame 是被用户动过、自动清理不能删的条目。
func protectedGame(g store.Game) bool {
	return g.Source == store.SourceManual || len(g.Snapshots) > 0 || len(g.Categories) > 0
}

func betterCandidate(a, b scan.Candidate) bool {
	av, bv := validInstallDir(a.InstallDir), validInstallDir(b.InstallDir)
	if av != bv {
		return av
	}
	if a.Trusted != b.Trusted {
		return a.Trusted
	}
	ak, bk := a.Kind != "", b.Kind != ""
	if ak != bk {
		return ak
	}
	return scan.NormPath(a.Path) < scan.NormPath(b.Path)
}

func betterGame(a, b store.Game) bool {
	av, bv := validInstallDir(a.InstallDir), validInstallDir(b.InstallDir)
	if av != bv {
		return av
	}
	if (a.SteamAppID != "") != (b.SteamAppID != "") {
		return a.SteamAppID != ""
	}
	if a.Trusted != b.Trusted {
		return a.Trusted
	}
	ak, bk := a.Kind != "", b.Kind != ""
	if ak != bk {
		return ak
	}
	return scan.NormPath(a.Path) < scan.NormPath(b.Path)
}

// filterCandidates 决定这轮嗅探里哪些候选允许入库。
//
// 同名（忽略大小写、空格、下划线、标点）的自动候选按以下规则合并：
//   - 有真实存档的保留；没有存档的同名项丢掉；
//   - 都没有真实存档时只留证据最强的一条；
//   - 两条都有真实存档时都保留（可能是不同版本/不同存档目录，宁可多一条也不藏存档）。
//
// 手动条目、带快照或带分类的旧条目视为受保护：它们自己永远保留；和受保护条目同名的
// 新候选只有在带真实存档时才允许并存。
func filterCandidates(lib store.Library, cands []scan.Candidate, ev *saveEvidence) []scan.Candidate {
	protectedPaths := map[string]bool{}
	protectedNames := map[string]bool{}
	for _, g := range lib.Games {
		if !protectedGame(g) {
			continue
		}
		for _, p := range g.SavePaths() {
			protectedPaths[scan.NormPath(p)] = true
		}
		if nk := scan.NormName(g.Name); nk != "" {
			protectedNames[nk] = true
		}
	}
	candidateProtected := func(c scan.Candidate) bool {
		for _, p := range c.SavePaths() {
			if protectedPaths[scan.NormPath(p)] {
				return true
			}
		}
		return false
	}

	var kept, pool []scan.Candidate
	for _, c := range cands {
		if scan.IsNonGameName(c.Name) {
			continue
		}
		if candidateProtected(c) {
			kept = append(kept, c)
			continue
		}
		nk := scan.NormName(c.Name)
		if nk != "" && protectedNames[nk] {
			if ev.hasAny(c.SavePaths()) {
				kept = append(kept, c)
			}
			continue
		}
		if !candidateStrong(c) && !ev.hasAny(c.SavePaths()) {
			continue
		}
		pool = append(pool, c)
	}

	groups := map[string][]scan.Candidate{}
	for _, c := range pool {
		nk := scan.NormName(c.Name)
		if nk == "" {
			kept = append(kept, c)
			continue
		}
		groups[nk] = append(groups[nk], c)
	}
	for _, group := range groups {
		if len(group) == 1 {
			kept = append(kept, group[0])
			continue
		}
		var saved []scan.Candidate
		for _, c := range group {
			if ev.hasAny(c.SavePaths()) {
				saved = append(saved, c)
			}
		}
		if len(saved) > 0 {
			kept = append(kept, saved...)
			continue
		}
		best := group[0]
		for _, c := range group[1:] {
			if betterCandidate(c, best) {
				best = c
			}
		}
		kept = append(kept, best)
	}
	return kept
}

// pruneAutoGames 清理旧自动条目。本轮被接受为候选的路径、强身份条目、实际有存档的条目
// 都保留；手动、带快照、带分类的条目受保护，永不在这里消失。
// 这是非破坏性的列表清理：不删快照、不删本地存档，也不把路径写进忽略名单——
// 以后目录里真出现存档，它还能重新被扫回来。
func pruneAutoGames(games []store.Game, accepted []scan.Candidate, ev *saveEvidence) []store.Game {
	acceptedPaths := map[string]bool{}
	for _, c := range accepted {
		for _, p := range c.SavePaths() {
			acceptedPaths[scan.NormPath(p)] = true
		}
	}

	kept := make([]store.Game, 0, len(games))
	for _, g := range games {
		if protectedGame(g) {
			kept = append(kept, g)
			continue
		}
		if g.Source != store.SourceAuto {
			kept = append(kept, g)
			continue
		}
		if scan.IsNonGameName(g.Name) {
			continue
		}
		matched := false
		for _, p := range g.SavePaths() {
			if acceptedPaths[scan.NormPath(p)] {
				matched = true
				break
			}
		}
		if matched {
			kept = append(kept, g)
			continue
		}
		if !gameStrong(g) && !ev.hasAny(g.SavePaths()) {
			continue
		}
		kept = append(kept, g)
	}

	protectedNames := map[string]bool{}
	for _, g := range kept {
		if protectedGame(g) {
			if nk := scan.NormName(g.Name); nk != "" {
				protectedNames[nk] = true
			}
		}
	}

	groups := map[string][]int{}
	for i := range kept {
		g := kept[i]
		if protectedGame(g) || g.Source != store.SourceAuto {
			continue
		}
		nk := scan.NormName(g.Name)
		if nk == "" {
			continue
		}
		groups[nk] = append(groups[nk], i)
	}

	remove := map[int]bool{}
	for nk, idxs := range groups {
		if protectedNames[nk] {
			// 已有受保护的同名条目：没有真实存档的自动重复项丢掉；有存档的保留，避免藏存档。
			for _, i := range idxs {
				if !ev.hasAny(kept[i].SavePaths()) {
					remove[i] = true
				}
			}
			continue
		}
		if len(idxs) < 2 {
			continue
		}
		var saved []int
		for _, i := range idxs {
			if ev.hasAny(kept[i].SavePaths()) {
				saved = append(saved, i)
			}
		}
		if len(saved) > 0 {
			for _, i := range idxs {
				if !ev.hasAny(kept[i].SavePaths()) {
					remove[i] = true
				}
			}
			continue
		}
		best := idxs[0]
		for _, i := range idxs[1:] {
			if betterGame(kept[i], kept[best]) {
				best = i
			}
		}
		for _, i := range idxs {
			if i != best {
				remove[i] = true
			}
		}
	}

	out := make([]store.Game, 0, len(kept))
	for i, g := range kept {
		if !remove[i] {
			out = append(out, g)
		}
	}
	return out
}
