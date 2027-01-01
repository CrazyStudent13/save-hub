package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/scan"
)

// 「游戏位置」：玩家自己集中放游戏文件夹的地方，像 Steam 的库文件夹，一个子文件夹算一款游戏。
// SaveHub 只认不搬：放进去（或者搬进来）的游戏在嗅探时出现在列表里，能启动、能备份；
// 安装目录本身的挪动是玩家自己的事。设置记在设置文件里（gamesDir），和基础数据、存档位置分开。

// GamesDirName 是主位置里游戏位置默认文件夹的名字。
const GamesDirName = "common"

// GamesDirView 是游戏位置此刻的情况：还在不在、里面认出了几款游戏、占了多少、盘上还剩多少。
type GamesDirView struct {
	Path    string `json:"path"`
	Missing bool   `json:"missing"` // 文件夹现在打不开（盘没插上、删掉了）
	Games   int    `json:"games"`   // 安装目录就在这里的游戏数
	Used    int64  `json:"used"`    // 游戏文件夹总共占的字节数
	Free    int64  `json:"free"`    // 所在磁盘的剩余字节数，查不到时为 -1
}

// explicitGamesDir 返回设置里记的游戏位置；没记过（用默认 common）时为空串。
func (s *Service) explicitGamesDir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.TrimSpace(s.settings.GamesDir)
}

// gamesDir 返回游戏位置：设置里记的目录，没记过就是主位置旁边的 common 文件夹
// （像 Steam 的 steamapps\common）。不返回空值：存档库打得开，它就有默认去处。
func (s *Service) gamesDir() string {
	if dir := s.explicitGamesDir(); dir != "" {
		return dir
	}
	if root := s.store.Root(); root != "" {
		return filepath.Join(root, GamesDirName)
	}
	return ""
}

// ensureGamesDir 把游戏位置的文件夹建出来（默认的 common；玩家自己设的目录不存在时也一并建）。
// 建不了就算了：只读的盘照样能认游戏、能启动，界面上会照实标「打不开」。
func (s *Service) ensureGamesDir() {
	if dir := s.gamesDir(); dir != "" {
		os.MkdirAll(dir, 0o755)
	}
}

// checkGamesDir 检查 path 能不能当游戏位置，拒绝的理由一条条返回。文件夹本身写不写得进去
// 不查：SaveHub 对游戏文件夹只读不写，只读的盘照样能认游戏、能启动。
func (s *Service) checkGamesDir(path string) []string {
	var problems []string
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" || path == "." || !filepath.IsAbs(path) {
		return []string{"请选择一个完整的路径"}
	}
	if filepath.Dir(path) == path {
		problems = append(problems, "不能直接放在盘符根目录下，选一个文件夹")
	}
	for _, root := range s.systemRoots() {
		if sameDir(path, root) {
			problems = append(problems, "这是系统的文件夹，不适合放游戏，选一个自己的文件夹")
			break
		}
	}
	// 和存档的存放位置不能互相包含：备份放进游戏文件夹里，挪动、删除游戏时都会出乱子。
	for _, root := range s.storageRoots() {
		if sameDir(path, root) || overlaps(path, root) {
			problems = append(problems, fmt.Sprintf("它和存档位置 %s 互相包含，换一个不相干的文件夹", root))
			break
		}
	}
	if info, err := os.Stat(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		problems = append(problems, fmt.Sprintf("打不开这个位置：%v", err))
	} else if err == nil && !info.IsDir() {
		problems = append(problems, "这个位置是一个文件，不是文件夹")
	}
	return problems
}

// SetGamesDir 设置游戏位置，空串是恢复默认（主位置旁边的 common 文件夹）。
// 文件夹不存在不要紧：放进去游戏之后下次嗅探就认出来。设置不能落盘时只在本次运行内
// 有效（和主题一样）。
func (s *Service) SetGamesDir(path string) (GamesDirView, error) {
	path = strings.TrimSpace(path)
	if path != "" {
		if problems := s.checkGamesDir(path); len(problems) > 0 {
			return GamesDirView{}, errors.New(strings.Join(problems, "；"))
		}
		path = filepath.Clean(path)
	}
	if s.env.SettingsWritable {
		cur, _ := config.Load(s.env.SettingsPath)
		cur.GamesDir = path
		if err := config.Save(s.env.SettingsPath, cur); err != nil {
			return GamesDirView{}, err
		}
		s.mu.Lock()
		s.settingsEr = nil
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.settings.GamesDir = path
	s.mu.Unlock()
	return s.gamesDirView(), nil
}

// gamesDirView 汇总游戏位置此刻的情况。
func (s *Service) gamesDirView() GamesDirView {
	dir := s.gamesDir()
	v := GamesDirView{}
	if dir == "" {
		return v
	}
	v.Path = dir
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		v.Missing = true
		v.Free = -1
		return v
	}
	key := scan.NormPath(dir)
	for _, g := range s.store.Library().Games {
		if g.InstallDir != "" && scan.NormPath(filepath.Dir(g.InstallDir)) == key {
			v.Games++
		}
	}
	v.Used = dirBytes(dir)
	v.Free = diskFree(dir)
	return v
}

// PickGamesDir 弹出系统的「选择文件夹」对话框，让用户挑游戏位置。用户取消时返回空串。
func (s *Service) PickGamesDir() (string, error) {
	if s.pickFolder == nil {
		return "", errors.New("没有接上文件夹选择对话框")
	}
	start := s.gamesDir()
	if start == "" {
		start = s.roots.Home
	}
	return s.pickFolder("选择游戏位置", filepath.VolumeName(start)+string(filepath.Separator))
}

// scanGamesDir 把游戏位置里还没认过的游戏文件夹加进库，返回新加的款数。
// 每个子文件夹走「添加游戏」的同一套规矩：顶层有能当主程序的程序才算游戏；存档目录按
// 引擎的通用规矩挑；存档目录已经在库里的只补全那条，不另建。玩家移除过的游戏（存档目录
// 在忽略名单里）不加回来；哪个文件夹认不出就整个跳过，不报错——自动认游戏不该打扰玩家。
func (s *Service) scanGamesDir() int {
	dir := s.gamesDir()
	if dir == "" {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	added := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		folder := filepath.Join(dir, e.Name())
		if !isGameFolder(folder) {
			continue
		}
		// 「从列表移除」过的游戏不再自动加回来：它挑中的存档目录在忽略名单里。
		auto, _ := s.suggestSaveDir(folder, s.findSaveDirs(folder))
		if slices.Contains(s.store.Library().Ignored, scan.NormPath(auto)) {
			continue
		}
		res, err := s.AddGameFromFolder(folder, "", "")
		if err != nil {
			continue // 不是游戏、已经加过、存档目录被别的游戏占着……都跳过
		}
		if !res.Existed {
			added++
		}
	}
	return added
}
