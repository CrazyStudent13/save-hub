package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 「移到游戏位置」：把一款游戏的本体文件夹一键搬进游戏位置（默认 common），像 Steam 的
// 「移动安装」。复制、逐文件校验、记录改成功之后才删旧文件夹；游戏在运行时不搬。

// MoveInstallResult 是把一款游戏的本体搬进游戏位置之后的样子。
type MoveInstallResult struct {
	Path    string   `json:"path"`    // 搬过去之后的安装目录
	Warning string   `json:"warning"` // 搬成功了，但旧文件夹没删干净之类的事
	Game    GameView `json:"game"`
}

// SetProgressEmitter 接上「把长时间操作的进度报给界面」，参数是事件名和已复制、总字节数。
// 由 main.go 接，只给 Go 侧用。
//
//wails:ignore
func (s *Service) SetProgressEmitter(fn func(name string, copied, total int64)) {
	s.progress = fn
}

// reportProgress 报一次进度；没接界面（测试里）时什么都不做。
func (s *Service) reportProgress(name string, copied, total int64) {
	if s.progress != nil {
		s.progress(name, copied, total)
	}
}

// MoveInstallToGamesDir 把游戏 gameID 的本体文件夹搬进游戏位置。顺序固定，任何一步
// 失败原来的游戏都原封不动：
//
//  1. 搬的期间不接备份、恢复和别的搬动（存档可能就在搬的文件夹里）。
//  2. 按规矩拒绝：没有安装目录、Steam 游戏、游戏在运行、已经在游戏位置里、安装目录
//     和游戏位置或任何存放位置互相包含、安装目录已经不在、目标盘放不下。
//  3. 复制到 <游戏位置>\<游戏名>，逐文件校验。
//  4. 记录改成新位置：安装目录、启动程序清单，装在旧安装目录里的存档路径一并改到新
//     前缀（槽位顺序不动，老备份照常恢复），旧路径记进 PrevPaths。
//  5. 记录写成功之后才删旧文件夹；删不干净只提醒。
func (s *Service) MoveInstallToGamesDir(gameID string) (MoveInstallResult, error) {
	res := MoveInstallResult{}
	if err := s.beginChange(); err != nil {
		return res, err
	}
	defer s.endChange()
	if err := s.store.ReadOnly(); err != nil {
		return res, err
	}
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return res, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	if g.InstallDir == "" {
		return res, errors.New("这款游戏还没有安装目录，先用「指定目录…」指一下")
	}
	if g.SteamAppID != "" {
		return res, errors.New("Steam 游戏由 Steam 管理，不能在这里搬")
	}
	if procs, _ := s.loadProcs(); len(s.running(g, procs)) > 0 {
		return res, fmt.Errorf("%w：游戏正在运行，请先退出再搬", ErrGameRunning)
	}
	games := s.gamesDir()
	if games == "" {
		return res, errors.New("游戏位置现在打不开，稍后再试")
	}
	if sameDir(g.InstallDir, games) || within(games, g.InstallDir) {
		return res, errors.New("这款游戏的安装目录已经在游戏位置里了")
	}
	// 安装目录里要是装着 SaveHub 自己的数据（备份位置、游戏位置本身），搬它就连自己的家一起动了。
	for _, root := range s.storageRoots() {
		if overlaps(g.InstallDir, root) {
			return res, errors.New("安装目录和 SaveHub 自己的存放位置互相包含，不能搬")
		}
	}
	if info, err := os.Stat(g.InstallDir); err != nil || !info.IsDir() {
		return res, errors.New("安装目录已经不在了，可能游戏卸载了")
	}

	// 目标文件夹名：用游戏名，重名加 (2)。
	taken := map[string]bool{}
	if entries, err := os.ReadDir(games); err == nil {
		for _, e := range entries {
			taken[strings.ToLower(e.Name())] = true
		}
	}
	base := store.CleanFolderName(g.Name)
	if base == "" {
		base = "game-" + g.ID
	}
	name := base
	for n := 2; taken[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s (%d)", base, n)
	}
	target := filepath.Join(games, name)

	// 目标盘放不下就别动手。
	if total := dirBytes(g.InstallDir); total > 0 {
		if free := diskFree(games); free >= 0 && free < total {
			return res, fmt.Errorf("游戏位置的盘放不下这款游戏，还差 %s", archive.FormatSize(total-free))
		}
	}

	// 复制 + 校验。哈希在复制时顺带算出来，源哈希再读一遍核对。
	copied, err := archive.CopyTree(g.InstallDir, target, 0, func(done, total int64) {
		s.reportProgress("savehub:install-move", done, total)
	})
	if err != nil {
		removeAll([]string{target})
		return res, fmt.Errorf("复制游戏文件失败：%w", err)
	}
	srcStats, err := archive.InspectDir(g.InstallDir)
	if err != nil {
		removeAll([]string{target})
		return res, fmt.Errorf("核对游戏文件失败：%w", err)
	}
	if copied.Hash != srcStats.Hash {
		removeAll([]string{target})
		return res, errors.New("复制过去之后校验对不上，没有搬")
	}

	// 记录改成新位置。启动程序清单从新目录重扫；装在旧安装目录下的存档路径一并改前缀。
	exes := scan.ExesIn(target)
	old := g.InstallDir
	err = s.store.Update(func(l *store.Library) error {
		i := slices.IndexFunc(l.Games, func(x store.Game) bool { return x.ID == gameID })
		if i < 0 {
			return fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
		}
		gp := &l.Games[i]
		gp.InstallDir = target
		gp.InstallExes = nonNil(exes)
		rewriteSavePaths(gp, old, target)
		return nil
	})
	if err != nil {
		removeAll([]string{target})
		return res, err
	}

	// 记录已经指向新位置，旧文件夹才删。删不干净只提醒：里面可能还有没关掉的文件。
	if err := os.RemoveAll(old); err != nil {
		res.Warning = fmt.Sprintf("游戏已经搬过去，旧文件夹 %s 没删干净，可以手动删除：%v", old, err)
	}
	s.reportProgress("savehub:install-move", 1, 1)
	got, ok := s.store.Library().Find(gameID)
	if !ok {
		return res, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	procs, _ := s.loadProcs()
	res.Path, res.Game = target, s.view(got, procs)
	return res, nil
}

// rewriteSavePaths 把游戏里所有待在 old 安装目录下的存档路径原地改到 nw 前缀下：
// Path 和 ExtraPaths 的槽位顺序不动（快照的 Roots[].Index 靠它映射），改掉的旧路径
// 记进 PrevPaths（带查重），之后嗅探不会从旧路径再建一条。
func rewriteSavePaths(gp *store.Game, old, nw string) {
	var changed []string
	fix := func(p string) string {
		np, moved := rewriteSavePath(old, nw, p)
		if moved {
			changed = append(changed, p)
		}
		return np
	}
	gp.Path = fix(gp.Path)
	for i, p := range gp.ExtraPaths {
		gp.ExtraPaths[i] = fix(p)
	}
	for _, p := range changed {
		if !slices.ContainsFunc(gp.PrevPaths, func(x string) bool { return scan.NormPath(x) == scan.NormPath(p) }) {
			gp.PrevPaths = append(gp.PrevPaths, p)
		}
	}
}

// rewriteSavePath 返回 p 搬家之后的路径；不待在 old 下面（或者就是 old 自己）时原样返回。
// 两个路径只有大小写和斜杠方向不同时长度相同，按原串切出剩下的一段是安全的。
func rewriteSavePath(old, nw, p string) (string, bool) {
	if !within(old, p) {
		return p, false
	}
	rest := strings.TrimLeft(p[len(old):], `\/`)
	if rest == "" {
		return p, false
	}
	return filepath.Join(nw, filepath.FromSlash(rest)), true
}
