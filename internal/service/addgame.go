package service

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 「添加游戏」弹窗：玩家把游戏文件夹拖进来，程序认出启动程序在哪、存档可能放在哪，玩家确认后加进库。

// 建议的存档目录是按哪条规矩找到的。
const (
	SaveDirFromInstall = "install" // 游戏文件夹自己里面的存档目录
	SaveDirFromUser    = "user"    // 用户目录里（Unity 游戏的 AppData\LocalLow）
	SaveDirFromFolder  = "folder"  // 别处没找到，先拿游戏文件夹本身
)

// SaveDirOption 是找到的一个存档目录和它的来历。
type SaveDirOption struct {
	Path string `json:"path"`
	From string `json:"from"` // install 或 user，见上面的说明
}

// GameFolderInfo 是选好一个游戏文件夹后，弹窗里要显示的东西。
type GameFolderInfo struct {
	Dir          string          `json:"dir"`          // 游戏文件夹
	Exes         []string        `json:"exes"`         // 顶层能当主程序运行的程序，最像的在前；一个都没有时为空
	LaunchExe    string          `json:"launchExe"`    // 默认选中的启动程序
	Guess        bool            `json:"guess"`        // LaunchExe 是按「顶层最大的」猜的，名字和游戏对不上
	SaveDirs     []SaveDirOption `json:"saveDirs"`     // 按引擎的通用规矩找到的存档目录，最可能的在前
	SaveDir      string          `json:"saveDir"`      // 建议的存档目录：找到了就是找到的第一个，没找到就是游戏文件夹本身
	SaveDirFrom  string          `json:"saveDirFrom"`  // SaveDir 是按哪条规矩来的：install、user 或 folder
	SaveDirBytes int64           `json:"saveDirBytes"` // 存档目录现在的大小；SaveDirFrom 是 folder 时没去数整个游戏目录，为 0
	TooLarge     bool            `json:"tooLarge"`     // 真实候选存档目录超过了单份上限，这样加进来备份不了；folder 时恒为 false
}

// AddGameResult 是添加游戏的结果：加进去（或者本来就在库里）的那条、它是不是本来就在，
// 这次给它的存档目录是按哪条规矩来的，以及补全时具体补上了什么。
type AddGameResult struct {
	Game             GameView `json:"game"`
	Existed          bool     `json:"existed"`          // 这个存档目录本来就在库里：没有新建，只把缺的安装目录和启动程序补上
	SaveDirFrom      string   `json:"saveDirFrom"`      // 存档目录按哪条规矩来的：install、user 或 folder（见 InspectGameFolder）；Existed 时为空
	FilledInstallDir bool     `json:"filledInstallDir"` // 本来就在库里，这次补上了安装目录
	FilledLaunchExe  bool     `json:"filledLaunchExe"`  // 本来就在库里，这次补上了启动程序
}

// InspectGameFolder 看一个游戏文件夹里有什么：能启动的程序在哪、存档可能放在哪。只读，不改任何东西。
func (s *Service) InspectGameFolder(path string) (GameFolderInfo, error) {
	dir := filepath.Clean(strings.TrimSpace(path))
	if !filepath.IsAbs(dir) || !dirExists(dir) {
		return GameFolderInfo{}, errors.New("游戏文件夹必须是一个存在的文件夹")
	}
	info := GameFolderInfo{Dir: dir, Exes: []string{}, SaveDirs: []SaveDirOption{}}
	if pick, err := chooseLauncher(dir, filepath.Base(dir), ""); err == nil {
		info.Exes = pick.exes
		info.LaunchExe, info.Guess = pick.name, pick.guess
	}
	info.SaveDirs = s.findSaveDirs(dir)
	info.SaveDir, info.SaveDirFrom = s.suggestSaveDir(dir, info.SaveDirs)
	// 回退到游戏文件夹本身时不算大小：整个游戏目录可能有几十 GB，统计起来会让弹窗卡住。
	if info.SaveDirFrom != SaveDirFromFolder {
		local := inspectDirs([]string{info.SaveDir}, MaxSourceBytes)
		info.SaveDirBytes, info.TooLarge = local.Size, local.TooLarge
	}
	return info, nil
}

// suggestSaveDir 从找到的存档目录里挑一个当默认值：最可能的排在前面，就用第一个；一个都没找到时
// 先拿游戏文件夹本身，界面会提醒玩家之后自己改。
func (s *Service) suggestSaveDir(dir string, found []SaveDirOption) (path, from string) {
	if len(found) > 0 {
		return found[0].Path, found[0].From
	}
	return dir, SaveDirFromFolder
}

// findSaveDirs 按引擎的通用规矩找一个游戏文件夹对应的存档目录，不针对任何一款游戏：
//   - 文件夹自己里面放存档的子目录（save、Records 这些顶层的，RPG Maker 的 www\save，以及 Unity
//     数据目录里的 Easy Save 3 存档），和嗅探器找「存档放在安装目录里」是同一套规矩；
//   - Unity 游戏按 <游戏>_Data\app.info 记的公司和产品名去用户目录（AppData\LocalLow）里找，
//     里面得真有存档才算，只有日志的不算。
func (s *Service) findSaveDirs(dir string) []SaveDirOption {
	out := []SaveDirOption{}
	for _, d := range scan.InstallSaveDirs(dir) {
		out = append(out, SaveDirOption{Path: d, From: SaveDirFromInstall})
	}
	if d := scan.UnityLocalLowDir(dir, s.roots.LocalLow); d != "" && scan.HasSaves(d) {
		out = append(out, SaveDirOption{Path: d, From: SaveDirFromUser})
	}
	return out
}

// AddGameFromFolder 是「添加游戏」弹窗点「添加」时做的。folder 是游戏自己的文件夹，启动程序从这里找；
// launchExe 是选定的启动程序，空串让它每次自动判断。
// saveDir 是选定的存档目录：空串时按引擎的通用规矩自动挑一个（见 findSaveDirs），找不到就先拿
// 游戏文件夹本身；非空时必须是找到的候选存档目录之一，或者就是游戏文件夹本身，否则报错。
// 这个存档目录已经在库里时不另建一条，只把缺的安装目录和启动程序补上（已有的启动程序不覆盖）。
func (s *Service) AddGameFromFolder(folder, launchExe, saveDir string) (AddGameResult, error) {
	folder = filepath.Clean(strings.TrimSpace(folder))
	if !filepath.IsAbs(folder) || !dirExists(folder) {
		return AddGameResult{}, errors.New("游戏文件夹必须是一个存在的文件夹")
	}
	found := s.findSaveDirs(folder)
	auto, autoFrom := s.suggestSaveDir(folder, found)
	chosen, saveDirFrom := auto, autoFrom
	if saveDir = strings.TrimSpace(saveDir); saveDir != "" {
		chosen = filepath.Clean(saveDir)
		if scan.NormPath(chosen) == scan.NormPath(folder) {
			chosen, saveDirFrom = folder, SaveDirFromFolder
		} else {
			matched := false
			for _, d := range found {
				if scan.NormPath(d.Path) == scan.NormPath(chosen) {
					chosen, saveDirFrom = d.Path, d.From
					matched = true
					break
				}
			}
			if !matched {
				return AddGameResult{}, errors.New("存档目录只能是游戏文件夹里的候选存档目录，或者游戏文件夹本身")
			}
		}
	}
	if err := s.checkSaveDir(chosen); err != nil {
		return AddGameResult{}, err
	}
	picked := ""
	if launchExe = strings.TrimSpace(launchExe); launchExe != "" {
		cands, err := launcherCandidates(folder, filepath.Base(folder))
		if err != nil {
			return AddGameResult{}, err
		}
		for _, c := range cands {
			if name := filepath.Base(c.path); strings.EqualFold(name, launchExe) {
				picked = name
				break
			}
		}
		if picked == "" {
			return AddGameResult{}, fmt.Errorf("游戏文件夹的顶层没有能启动的 %s", launchExe)
		}
	}
	game := manualGame(folder, chosen, picked)
	if existing, ok := s.gameWithSaveDir(chosen); ok {
		return s.completeManual(existing, game)
	}
	// 同一个游戏文件夹加过、但存档目录不是这个：不另建一条（两款游戏共用一个安装目录会乱），
	// 要换存档目录去那条的详情页改，那里会连同快照的记录一起处理。
	if game.InstallDir != "" {
		if existing, ok := s.gameWithInstallDir(folder); ok {
			return AddGameResult{}, fmt.Errorf(
				"这个游戏文件夹已经加过了，是「%s」，存档目录是 %s。要换存档目录，请在它的详情页点「改位置…」",
				existing.Name, existing.Path)
		}
	}
	g, err := s.addGameEntry(game)
	if err != nil {
		return AddGameResult{}, err
	}
	return AddGameResult{Game: g, SaveDirFrom: saveDirFrom}, nil
}

// completeManual 把一个已经在库里的存档目录对应的那条补全：缺安装目录的补上安装目录；
// 缺启动程序且这回选了才记下启动程序。玩家之前已经指定过的启动程序不动，缺什么补什么，
// 补上了什么通过结果里的 FilledInstallDir、FilledLaunchExe 告诉界面。
func (s *Service) completeManual(existing, wanted store.Game) (AddGameResult, error) {
	var filledInstall, filledLaunch bool
	if wanted.InstallDir != "" && existing.InstallDir == "" {
		if err := s.store.SetInstallDir(existing.ID, wanted.InstallDir, wanted.InstallExes); err != nil {
			return AddGameResult{}, err
		}
		filledInstall = true
	}
	if wanted.LaunchExe != "" && existing.LaunchExe == "" {
		if err := s.store.SetLaunchExe(existing.ID, wanted.LaunchExe); err != nil {
			return AddGameResult{}, err
		}
		filledLaunch = true
	}
	g, ok := s.store.Library().Find(existing.ID)
	if !ok {
		return AddGameResult{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, existing.ID)
	}
	procs, _ := s.loadProcs()
	return AddGameResult{
		Game:             s.view(g, procs),
		Existed:          true,
		FilledInstallDir: filledInstall,
		FilledLaunchExe:  filledLaunch,
	}, nil
}

// manualGame 按一个文件夹造一条手动添加的游戏：名字先取文件夹名。加进来的文件夹自己就是游戏目录时
// （见 isGameFolder）它同时就是安装目录，「启动」直接从这里找程序，引擎也从这里认；
// 只是普通存档目录的不乱猜，见 installState。
func manualGame(folder, saveDir, launchExe string) store.Game {
	game := store.Game{
		ID:          store.NewID(),
		Name:        filepath.Base(folder),
		Path:        saveDir,
		Source:      store.SourceManual,
		Trusted:     true,
		ExeNames:    []string{},
		InstallExes: []string{},
		LaunchExe:   launchExe,
		Slots:       store.DefaultSlots(),
		Snapshots:   []store.Snapshot{},
	}
	if isGameFolder(folder) {
		game.InstallDir = folder
		game.InstallExes = nonNil(scan.ExesIn(folder))
		game.Kind = scan.KindFromInstallDir(folder)
	}
	return game
}

// addGameEntry 把一条手动添加的游戏写进库。用户亲手加回来的游戏，之后嗅探到也要照常更新它的信息，
// 所以先从忽略列表里拿掉。
func (s *Service) addGameEntry(game store.Game) (GameView, error) {
	key := scan.NormPath(game.Path)
	if slices.Contains(s.store.Library().Ignored, key) {
		if err := s.store.Unignore(key); err != nil {
			return GameView{}, err
		}
	}
	g, err := s.store.AddGame(game)
	if err != nil {
		return GameView{}, err
	}
	procs, _ := s.loadProcs()
	return s.view(g, procs), nil
}

// gameWithSaveDir 找库里存档目录（含额外目录）就是这个的那款游戏。
func (s *Service) gameWithSaveDir(path string) (store.Game, bool) {
	key := scan.NormPath(path)
	for _, g := range s.store.Library().Games {
		if slices.ContainsFunc(g.SavePaths(), func(p string) bool { return scan.NormPath(p) == key }) {
			return g, true
		}
	}
	return store.Game{}, false
}

// gameWithInstallDir 找库里安装目录就是这个的那款游戏。
func (s *Service) gameWithInstallDir(path string) (store.Game, bool) {
	key := scan.NormPath(path)
	for _, g := range s.store.Library().Games {
		if g.InstallDir != "" && scan.NormPath(g.InstallDir) == key {
			return g, true
		}
	}
	return store.Game{}, false
}
