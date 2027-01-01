// Package service 是前端能调用的全部操作，把嗅探、存储和运行检测串起来。
package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/gamemode"
	"github.com/CrazyStudent13/save-hub/internal/gameproc"
	"github.com/CrazyStudent13/save-hub/internal/icon"
	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/steamstore"
	"github.com/CrazyStudent13/save-hub/internal/store"
	"github.com/CrazyStudent13/save-hub/internal/trash"
	"github.com/CrazyStudent13/save-hub/internal/unityprefs"
)

// MaxSourceBytes 是单份存档目录的上限。存档通常很小，超过这个数的多半是
// 模拟经营、大战略或者重 mod 的游戏，第一版先不支持。
const MaxSourceBytes int64 = 200 << 20

// TimeLayout 是界面上时间的格式，本地时区。
const TimeLayout = "2006-01-02 15:04"

// ErrGameRunning 表示检测到游戏可能正在运行，已经拦下恢复。
var ErrGameRunning = errors.New("检测到游戏可能正在运行")

// playerLogInUse 是 Unity 游戏在运行时的一个旁证，用来在界面上说明原因。
const playerLogInUse = "Player.log 正被占用"

// procTable 是一张进程快照能回答的问题。gameproc.Table 实现了它，测试里换成桩。
type procTable interface {
	Running(exeNames, installExes []string, installDir string) []string
}

// Env 是服务要知道的外部位置：设置文件在哪、能不能写，存档库的位置是不是被写死的。
// 由 main.go 按环境变量算好传进来，测试里指到临时目录。
type Env struct {
	SettingsPath     string // 设置文件的完整路径
	SettingsWritable bool   // false 时不读写设置文件，改动只在本次运行内有效
	DataDirFixed     bool   // 存档库的位置由环境变量写死，界面不让改
	DefaultDataDir   string // 用户没选过位置时存档库所在的地方
}

type Service struct {
	store *store.Store
	roots scan.Roots
	env   Env

	mu         sync.Mutex
	aiMu       sync.Mutex // AI 解读的缓存读写和调用顺序
	authMu     sync.Mutex // 账号会话状态和设置读写
	settings   config.Settings
	settingsEr error // 设置文件损坏时的原因，读得出设置后清掉
	ops        int   // 正在进行的备份、恢复数。换存放位置要等它们结束。
	changing   bool  // 正在换存放位置。这时不接备份和恢复。

	authBaseURL  string                  // 当前登录服务地址
	authToken    string                  // 当前登录会话；空表示未登录
	authUser     *AuthUser               // 当前登录用户；token 有效但还没取到信息时为 nil
	authRemember *config.RememberedLogin // 本机记住的登录信息；过期前有效

	// 这几个在测试里替换，好不去碰真实的进程表、文件占用、目录换入、对话框和窗口。
	loadProcs    func() (procTable, error)
	locked       func(files []string) []string
	rename       func(oldpath, newpath string) error
	pickFolder   func(title, startDir string) (string, error)
	openURL      func(url string) error
	progress     func(name string, copied, total int64)     // 长时间操作的进度报给界面；测试里不接
	startProc    func(exePath, dir string) error            // 拉起一个游戏的 exe；测试里换成只记录的桩
	extractIcon  func(exePath, dest string, size int) error // 从 exe 里抠图标；测试里换成写假文件的桩
	systemDark   func() bool                                // 系统此刻是不是深色
	themeChanged func(dark bool)
	guessDirs    func() []scan.DirGuess                     // 扫固定磁盘找安装目录；测试里换成空列表，免得扫到真机
	steamMeta    func(appIDs []int) map[int]steamstore.Meta // 查 Steam 商店资料；测试里换成桩，免得联网

	// 清理时把本地存档目录放进系统回收站（实现见 internal/trash）；测试里换成只记录的桩，
	// 免得每跑一次测试就往回收站里丢东西。
	recycleBin trash.Recycler
}

// New 建一个服务。roots 是嗅探要用的系统目录，env 说明设置和存档库的位置。
// 存储打不开时传 store.Broken(err)：服务照常建得出来，每个操作都会把原因报给界面。
func New(st *store.Store, roots scan.Roots, env Env) *Service {
	s := &Service{store: st, roots: roots, env: env}
	s.loadProcs = func() (procTable, error) { return gameproc.Load() }
	s.locked = gameproc.Locked
	s.rename = os.Rename
	s.startProc = startProcess
	s.extractIcon = icon.Extract
	s.guessDirs = scan.GuessDirs
	s.steamMeta = steamstore.FetchMany
	s.recycleBin = trash.Bin
	if env.SettingsWritable {
		s.settings, s.settingsEr = config.Load(env.SettingsPath)
	}
	s.initAuth()
	// 游戏位置的默认文件夹（主位置旁边的 common）顺手建好，玩家第一次放游戏之前它就在。
	s.ensureGamesDir()
	return s
}

// GameView 是给前端看的一款游戏：库里的条目加上此刻的本地状态。
type GameView struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	NameEdited        bool              `json:"nameEdited"`     // 用户改过名字：界面不再按语言替换显示名
	LocalizedNames    map[string]string `json:"localizedNames"` // 多语言标题：语言代码 → 标题
	InfoSources       map[string]string `json:"infoSources"`    // 资料字段来自哪里：字段名 → 来源
	InfoPush          *InfoPushView     `json:"infoPush"`       // 最近一次向远端推送资料的结果
	Path              string            `json:"path"`
	ExtraPaths        []string          `json:"extraPaths"`  // 同一款游戏的其他存档目录
	Source            string            `json:"source"`      // auto：嗅探到的；manual：手动添加的
	Trusted           bool              `json:"trusted"`     // false 表示嗅探时没有明确依据、也没从界面启动过，界面标「未确认」
	Kind              string            `json:"kind"`        // 引擎线索，如 unity
	ExeNames          []string          `json:"exeNames"`    // 用来判断是否在运行的进程名
	SteamAppID        string            `json:"steamAppId"`  // 外部标识
	Platform          string            `json:"platform"`    // 安装来源平台：steam、epic 等；没识别出来为空
	InstallDir        string            `json:"installDir"`  // 安装目录：Steam 清单、注册表、按名字猜的，或者用户指定的
	LaunchExe         string            `json:"launchExe"`   // 玩家指定的启动程序（安装目录下的文件名）；空表示自动判断
	RegistryKey       string            `json:"registryKey"` // 非空：进度在 HKCU 的这个注册表键里（Unity PlayerPrefs）
	Categories        []string          `json:"categories"`  // 挂着的分类名
	IconURL           string            `json:"iconUrl"`     // 图标的地址，提取不到时为空，界面显示占位符
	Slots             []store.Slot      `json:"slots"`
	Snapshots         []SnapshotView    `json:"snapshots"`         // 新的在前
	SlotCount         int               `json:"slotCount"`         // 当前备份里的手动存档位数量；没备份或认不出为 0
	SlotLimit         int               `json:"slotLimit"`         // 游戏内手动存档位上限；认不出为 0
	Present           bool              `json:"present"`           // 存档目录还在不在
	TooLarge          bool              `json:"tooLarge"`          // 超过单份上限，备份不了
	InstallState      string            `json:"installState"`      // InstallYes、InstallNo 或 InstallUnknown
	CanLaunch         bool              `json:"canLaunch"`         // 知不知道怎么启动这款游戏
	Uploadable        bool              `json:"uploadable"`        // 按同步规则（来源、已安装）能不能同步游戏资料到远端；资料完整性在推送时检查
	InGamesDir        bool              `json:"inGamesDir"`        // 安装目录就在游戏位置里（默认 common），不用再搬
	UploadBlockReason string            `json:"uploadBlockReason"` // 不能同步资料的原因；能同步时为空
	LocalSize         int64             `json:"localSize"`
	LocalFiles        int               `json:"localFiles"`
	LocalTime         string            `json:"localTime"`       // 最近一次改动的时间，目录里没有文件时为空
	Running           []string          `json:"running"`         // 对得上的进程名；空表示没查到在运行
	PlayMode          string            `json:"playMode"`        // gamemode 的判断：online=纯网游，hybrid=单机为主带在线模式，空=普通单机/未列入
	LocationID        string            `json:"locationId"`      // 备份存放在哪个位置：空是主位置，否则是 Storage().Locations 里的 ID
	LocationPath      string            `json:"locationPath"`    // 那个位置的路径；还没有备份的游戏显示的是下次备份默认去的位置
	LocationDefault   bool              `json:"locationDefault"` // 这个位置是不是默认位置（新游戏的备份都先存到那儿）
	BackupDir         string            `json:"backupDir"`       // 这款游戏的备份文件夹：<位置>\snapshots\<游戏文件夹>；还没备份过时为空
}

// SnapshotView 是给前端看的一份快照。
type SnapshotView struct {
	ID        string `json:"id"`
	SlotID    string `json:"slotId"` // 留底为空
	Origin    string `json:"origin"` // backup、pre-restore、replaced
	Time      string `json:"time"`
	Size      int64  `json:"size"`
	FileCount int    `json:"fileCount"`
	Missing   bool   `json:"missing"` // 备份文件不在了
}

// RefreshResult 是一次嗅探合并后的结果。列表本身由前端另行调 ListGames 取。
type RefreshResult struct {
	Added int `json:"added"` // 这次新发现的游戏数
}

// viewWorkers 是同时统计多少款游戏。各款游戏的存档目录互不依赖，并发把
// 等磁盘和等文件系统应答的时间重叠起来；目录都很小，再多并发没有收益，
// 反而容易招来杀毒软件对每个文件的盘查。
const viewWorkers = 8

// ListGames 返回全部游戏及其当前状态，按名称排序。
func (s *Service) ListGames() ([]GameView, error) {
	if err := s.store.Err(); err != nil {
		return nil, err
	}
	lib := s.store.Library()
	// 取不到进程表就当查不了，别因此让整个列表都出不来。
	procs, _ := s.loadProcs()
	// 每款游戏的统计互不依赖，一起做；结果按下标写进各自的格子，不用加锁。
	views := make([]GameView, len(lib.Games))
	var wg sync.WaitGroup
	sem := make(chan struct{}, viewWorkers)
	for i, g := range lib.Games {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			views[i] = s.view(g, procs)
		}()
	}
	wg.Wait()
	slices.SortStableFunc(views, func(a, b GameView) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return views, nil
}

// Refresh 嗅探一遍本机，把新发现的目录加进库、把已有条目的信息补全。
// 用户移除过的目录不会加回来。
func (s *Service) Refresh() (RefreshResult, error) {
	// 只读库不嗅探：扫完全盘才在写库时报错，白费一遍功夫还让人以为能写。
	if err := s.store.ReadOnly(); err != nil {
		return RefreshResult{}, err
	}
	// 磁盘上的目录名猜安装位置，装没装的判断、启动和图标都用它，一趟猜完共用。
	guesses := s.guessDirs()
	// guesses 也拿去认安装目录里的 RPG Maker 游戏（存档在 www\save / save 这类位置）。
	cands := scan.ScanWithGuesses(s.roots, guesses)
	// 有些游戏的存档在安装目录里，先按名字把安装目录补上，再判断要不要把存档路径挪过去。
	for i := range cands {
		if cands[i].InstallDir == "" {
			if dir := guessInstallDirFull(cands[i].Name, guesses); dir != "" {
				cands[i].InstallDir = dir
				for _, exe := range scan.ExesIn(dir) {
					if !slices.Contains(cands[i].InstallExes, exe) {
						cands[i].InstallExes = append(cands[i].InstallExes, exe)
					}
				}
			}
		}
	}
	scan.LocateInInstall(cands)
	for i := range cands {
		if cands[i].Platform == "" {
			cands[i].Platform = scan.PlatformFromInstallDir(cands[i].InstallDir)
		}
		if cands[i].Kind == "" {
			if kind := scan.KindFromInstallDir(cands[i].InstallDir); kind != "" {
				cands[i].Kind = kind
				cands[i].Trusted = true
			}
		}
	}
	ev := &saveEvidence{cache: map[string]bool{}}
	accepted := filterCandidates(s.store.Library(), cands, ev)
	appIDs := make([]string, 0)
	for _, g := range s.store.Library().Games {
		if g.SteamAppID != "" {
			appIDs = append(appIDs, g.SteamAppID)
		}
	}
	for _, c := range accepted {
		if c.SteamAppID != "" {
			appIDs = append(appIDs, c.SteamAppID)
		}
	}
	localized := scan.SteamLocalizedNames(s.roots.Steam, appIDs)
	added := 0
	err := s.store.Update(func(l *store.Library) error {
		for i := range l.Games {
			splitDiscoveredExes(&l.Games[i])
			// 旧扫描规则会把安装目录顶层的 game.exe 这类通用名写进 ExeNames，
			// 它们光凭名字认不出游戏，留着只会让人以为还在用。
			l.Games[i].ExeNames = slices.DeleteFunc(l.Games[i].ExeNames, gameproc.GenericExe)
		}
		for _, c := range accepted {
			if absorbCandidate(l, c) {
				added++
			}
		}
		// 旧的自动条目以前可能靠引擎日志/缓存混进来了；按同一套规则清掉弱条目和同名重复项。
		// 手动添加、已有快照或自定义分类的条目不受影响。
		l.Games = pruneAutoGames(l.Games, accepted, ev)
		fillInstallDirs(l.Games, guesses)
		relocateToInstallSaves(l.Games, ev)
		for i := range l.Games {
			if l.Games[i].Platform == "" {
				l.Games[i].Platform = scan.PlatformFromInstallDir(l.Games[i].InstallDir)
			}
			if l.Games[i].Kind == "" {
				if kind := scan.KindFromInstallDir(l.Games[i].InstallDir); kind != "" {
					l.Games[i].Kind = kind
					l.Games[i].Trusted = true
				}
			}
			if l.Games[i].SteamAppID != "" {
				if names := localized[l.Games[i].SteamAppID]; len(names) > 0 {
					l.Games[i].LocalizedNames = names
					l.Games[i].SetInfoSource(store.InfoFieldName, store.InfoSourceSteam)
				}
			}
		}
		return nil
	})
	if err != nil {
		return RefreshResult{}, err
	}
	// 游戏位置里的游戏也认一遍（只认不搬）：玩家自己集中放游戏文件夹的地方，一个子文件夹
	// 算一款游戏，规矩和「添加游戏」一致。放进去或者搬进来的游戏从这里进列表。
	added += s.scanGamesDir()
	// 图标是提取出来缓存住的，缺谁的补谁的，有缓存的不重复提。
	// 列表前端随后会调 ListGames 另取，这里不重复算。
	s.extractIcons(s.store.Library(), guesses)
	return RefreshResult{Added: added}, nil
}

// absorbCandidate 把嗅探到的候选并入库：已有同路径的补全它；如果候选是从一个只有日志的旧目录
// 挪到安装目录里的存档文件夹，就认领旧条目、把路径改过来；都不是就新增一个游戏。
// 返回是否新增了游戏。
func absorbCandidate(l *store.Library, c scan.Candidate) bool {
	for _, old := range c.MovedFrom {
		if slices.Contains(l.Ignored, scan.NormPath(old)) {
			return false
		}
	}
	for _, p := range c.SavePaths() {
		if slices.Contains(l.Ignored, scan.NormPath(p)) {
			return false
		}
	}
	if i := slices.IndexFunc(l.Games, func(g store.Game) bool { return gameMatchesCandidate(g, c) }); i >= 0 {
		mergeInto(&l.Games[i], c)
		return false
	}
	if i := slices.IndexFunc(l.Games, func(g store.Game) bool {
		if g.Source != store.SourceAuto {
			return false
		}
		matched := slices.ContainsFunc(c.MovedFrom, func(old string) bool { return scan.NormPath(old) == scan.NormPath(g.Path) })
		if !matched {
			return false
		}
		return g.InstallDir == "" || c.InstallDir == "" || scan.NormPath(g.InstallDir) == scan.NormPath(c.InstallDir)
	}); i >= 0 {
		g := &l.Games[i]
		if g.Path != c.Path {
			if !slices.Contains(g.PrevPaths, g.Path) {
				g.PrevPaths = append(g.PrevPaths, g.Path)
			}
			g.Path = c.Path
		}
		mergeInto(g, c)
		return false
	}
	// 存档目录被改过（用户指定或自动迁移）的条目：旧路径是放弃了的。按旧路径扫出的
	// 候选不再建新条目，不然每次刷新都会多出一个重复的游戏。
	if slices.IndexFunc(l.Games, func(g store.Game) bool {
		for _, p := range g.PrevPaths {
			k := scan.NormPath(p)
			for _, cp := range c.SavePaths() {
				if k == scan.NormPath(cp) {
					return true
				}
			}
		}
		return false
	}) >= 0 {
		return false
	}
	l.Games = append(l.Games, newAutoGame(c))
	return true
}

// relocateToInstallSaves 处理「存档目录里没有真存档、安装目录里才有」的旧条目。
// 候选阶段的迁移（LocateInInstall）只对扫描时就知道安装目录的候选生效；安装目录是
// 刷新时按名字猜出来的游戏（fillInstallDirs）候选阶段不知道，这里补上同样的迁移。
// 只动自动条目：注册表存档、用户指定或迁移过的路径不碰。
func relocateToInstallSaves(games []store.Game, ev *saveEvidence) {
	for i := range games {
		g := &games[i]
		if g.Source != store.SourceAuto || g.RegistryKey != "" || g.InstallDir == "" || len(g.PrevPaths) > 0 {
			continue
		}
		if ev.hasAny(g.SavePaths()) {
			continue
		}
		dirs := scan.SaveDirsInInstall(g.InstallDir)
		if len(dirs) == 0 || scan.NormPath(dirs[0]) == scan.NormPath(g.Path) {
			continue
		}
		g.PrevPaths = append(g.PrevPaths, g.Path)
		g.Path = dirs[0]
		g.ExtraPaths = mergeGameExtraPaths(g.Path, g.ExtraPaths, dirs[1:])
		g.Trusted = true
	}
}

// gameMatchesCandidate 判断游戏条目和候选有没有指向同一个存档目录（主目录或其他目录都算）。
func gameMatchesCandidate(g store.Game, c scan.Candidate) bool {
	for _, gp := range g.SavePaths() {
		gk := scan.NormPath(gp)
		for _, cp := range c.SavePaths() {
			if gk == scan.NormPath(cp) {
				return true
			}
		}
	}
	return false
}

// newAutoGame 把一个嗅探结果变成库里的条目。
func newAutoGame(c scan.Candidate) store.Game {
	return store.Game{
		ID:          store.NewID(),
		Name:        c.Name,
		Path:        c.Path,
		ExtraPaths:  nonNil(slices.Clone(c.ExtraPaths)),
		Source:      store.SourceAuto,
		Trusted:     c.Trusted,
		Kind:        c.Kind,
		ExeNames:    c.ExeNames,
		InstallDir:  c.InstallDir,
		InstallExes: nonNil(c.InstallExes),
		SteamAppID:  c.SteamAppID,
		Platform:    c.Platform,
		RegistryKey: c.RegistryKey,
		Slots:       store.DefaultSlots(),
		Snapshots:   []store.Snapshot{},
	}
}

// mergeInto 把嗅探到的新信息补进已有的条目。名字和路径不动，那是用户可能改过的。
// 其他存档目录只追加、不重排，旧快照里按序号记录的目录映射才不会错位。
func mergeInto(g *store.Game, c scan.Candidate) {
	g.Trusted = g.Trusted || c.Trusted
	g.ExtraPaths = mergeGameExtraPaths(g.Path, g.ExtraPaths, c.SavePaths())
	// Ren'Py 游戏后来才认出安装目录时，自动条目的名字从存档目录名换成游戏目录名。
	// 只改还叫旧扫描名的自动条目；用户改过的名字不动。
	if c.RenameFrom != "" && g.Source == store.SourceAuto && !g.NameEdited &&
		scan.NormName(g.Name) == scan.NormName(c.RenameFrom) {
		g.Name = c.Name
	}
	// 旧条目里已经改过名字、现在又对不上嗅探名称的，别让按语言显示的名字把它盖掉。
	if !g.NameEdited && g.Source == store.SourceAuto && g.Name != "" && c.Name != "" &&
		scan.NormName(g.Name) != scan.NormName(c.Name) {
		g.NameEdited = true
	}
	if g.Kind == "" {
		g.Kind = c.Kind
	}
	if g.SteamAppID == "" {
		g.SteamAppID = c.SteamAppID
	}
	if c.Platform != "" {
		g.Platform = c.Platform
	}
	if g.InstallDir == "" {
		g.InstallDir = c.InstallDir
	} else if c.InstallDir != "" {
		// 老的安装目录已经不在了（游戏卸载过或者挪过位置），换上新找到的。
		if _, err := os.Stat(g.InstallDir); err != nil {
			g.InstallDir = c.InstallDir
		}
	}
	if g.RegistryKey == "" {
		g.RegistryKey = c.RegistryKey
	}
	if len(c.InstallExes) > 0 {
		g.InstallExes = c.InstallExes
	}
	for _, exe := range c.ExeNames {
		if !slices.Contains(g.ExeNames, exe) {
			g.ExeNames = append(g.ExeNames, exe)
		}
	}
	slices.Sort(g.ExeNames)
}

// mergeGameExtraPaths 把新发现的存档目录追加到已有目录后面，保留主目录和已有顺序。
func mergeGameExtraPaths(primary string, existing []string, add []string) []string {
	out := make([]string, 0, len(existing)+len(add))
	seen := map[string]bool{}
	addPath := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		key := scan.NormPath(p)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}
	addPath(primary)
	for _, p := range existing {
		addPath(p)
	}
	for _, p := range add {
		addPath(p)
	}
	if len(out) > 0 && scan.NormPath(out[0]) == scan.NormPath(primary) {
		return out[1:]
	}
	return out
}

// splitDiscoveredExes 把旧版本的条目挪到现在的存法上，每个条目只做一次。
//
// 旧版本把安装目录里翻到的进程名并进了 ExeNames，检测时一律按名字认，别家软件的同名进程
// 就能冒充这款游戏：QQ 的 crashpad_handler.exe 让荒野大镖客 2 一直显示在运行（它的安装目录里
// 碰巧也有这个名字）。现在这些名字放在 InstallExes 里，只在拿不到进程路径时才按名字算。
// 哪些是翻来的看安装目录：目录里找得到这个名字的，就是当年从里面收的。预设和引擎特征
// 给出的名字也在其中，不过 mergeInto 随后会从嗅探结果把它们补回 ExeNames。
// 旧条目的 InstallExes 是 nil（那时没有这一栏），新条目一律是数组，借这一点只做一次。
func splitDiscoveredExes(g *store.Game) {
	if g.InstallExes != nil {
		return
	}
	g.InstallExes = []string{}
	if g.InstallDir == "" {
		return
	}
	found := nonNil(scan.ExesIn(g.InstallDir))
	g.InstallExes = found
	g.ExeNames = slices.DeleteFunc(g.ExeNames, func(exe string) bool { return slices.Contains(found, exe) })
}

// nonNil 让数组不留 null：没有就是空数组。
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// AddGame 手动添加一个存档目录，名字先取文件夹名。已经加过的目录直接返回那条。
// 只收绝对路径：空串或者相对路径会被理解成别的目录，恢复时整个替换掉就糟了。
func (s *Service) AddGame(path string) (GameView, error) {
	abs := filepath.Clean(strings.TrimSpace(path))
	if abs == "" || abs == "." || !filepath.IsAbs(abs) {
		return GameView{}, errors.New("存档目录必须是一个完整的绝对路径")
	}
	if !dirExists(abs) {
		return GameView{}, fmt.Errorf("不是一个存在的文件夹：%s", path)
	}
	if err := s.checkSaveDir(abs); err != nil {
		return GameView{}, err
	}
	if existing, ok := s.gameWithSaveDir(abs); ok {
		procs, _ := s.loadProcs()
		return s.view(existing, procs), nil
	}
	return s.addGameEntry(manualGame(abs, abs, ""))
}

// RemoveGame 把游戏移出库，之后嗅探到它的目录也不再自动加回来。
// 游戏还有快照时要先令 deleteSnapshots 为 true，把快照一并删掉。
func (s *Service) RemoveGame(gameID string, deleteSnapshots bool) error {
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	if err := s.store.RemoveGame(gameID, deleteSnapshots); err != nil {
		return err
	}
	// 图标和 AI 解读缓存跟着游戏一起走，不留孤儿文件。
	s.removeGameArtifacts(gameID)
	for _, p := range g.SavePaths() {
		if err := s.store.Ignore(scan.NormPath(p)); err != nil {
			return err
		}
	}
	return nil
}

// RenameGame 改游戏名。
func (s *Service) RenameGame(gameID string, name string) error {
	return s.store.RenameGame(gameID, name)
}

// SetExeNames 设置用来判断游戏是否在运行的进程名。exeNames 是用户输入的一串，
// 用逗号、分号或换行分开——不能按空格切，Stardew Valley.exe 这样的进程名自己就带空格。
// 没写扩展名的按 .exe 补上。传空串就清空。
func (s *Service) SetExeNames(gameID string, exeNames string) error {
	split := func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == '\r'
	}
	names := []string{}
	for _, n := range strings.FieldsFunc(exeNames, split) {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		if filepath.Ext(n) == "" {
			n += ".exe"
		}
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return s.store.SetExeNames(gameID, names)
}

// SetInstallDir 手动指定游戏的安装目录，装没装的判断和「启动」都以它为准。
// 传空串清掉。传了路径就必须是一个已经存在的文件夹——指定的意义就是「它在这儿」。
func (s *Service) SetInstallDir(gameID string, dir string) error {
	if err := s.store.Err(); err != nil {
		return err
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return s.store.SetInstallDir(gameID, "", nil)
	}
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("不是一个存在的文件夹：%s", dir)
	}
	// 目录里的 exe 名跟着目录一起换，判断在不在运行时用得上。
	return s.store.SetInstallDir(gameID, dir, scan.ExesIn(dir))
}

// PickInstallDir 弹出系统的「选择文件夹」对话框，让用户指定一款游戏的安装目录。取消时返回空串。
func (s *Service) PickInstallDir() (string, error) {
	if s.pickFolder == nil {
		return "", errors.New("没有接上文件夹选择对话框")
	}
	start := s.gamesDir()
	if start == "" {
		start = s.roots.Home
	}
	return s.pickFolder("选择游戏安装目录", start)
}

// SetGameSaveDir 手动指定游戏的存档目录。嗅探按引擎猜的位置不对时（比如 Unity 游戏把
// 存档放在安装目录的数据目录里，LocalLow 里只有日志），用户指一次，之后的备份和恢复
// 都以它为准。传的路径必须是一个已经存在的文件夹。
func (s *Service) SetGameSaveDir(gameID string, dir string) error {
	if err := s.store.Err(); err != nil {
		return err
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New("存档目录不能为空")
	}
	dir = filepath.Clean(dir)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("不是一个存在的文件夹：%s", dir)
	}
	// 和现在的存档目录相同就什么都不动，PrevPaths 里也不留同一个目录的两份。
	if slices.ContainsFunc(s.store.Library().Games, func(g store.Game) bool {
		return g.ID == gameID && scan.NormPath(g.Path) == scan.NormPath(dir)
	}) {
		return nil
	}
	return s.store.SetSavePath(gameID, dir)
}

// AddSlot 给游戏加一个空插槽。
func (s *Service) AddSlot(gameID string) error {
	_, err := s.store.AddSlot(gameID)
	return err
}

// RenameSlot 改插槽名。
func (s *Service) RenameSlot(gameID string, slotID string, name string) error {
	return s.store.RenameSlot(gameID, slotID, name)
}

// RemoveSlot 删掉一个空插槽。
func (s *Service) RemoveSlot(gameID string, slotID string) error {
	return s.store.RemoveSlot(gameID, slotID)
}

// DeleteSnapshot 删除一份快照。插槽里的和留底的都可以删。它的 AI 解读缓存一起删。
func (s *Service) DeleteSnapshot(gameID, snapshotID string) error {
	if err := s.store.DeleteSnapshot(gameID, snapshotID); err != nil {
		return err
	}
	s.pruneAICache(gameID)
	return nil
}

// ClearKept 清空一款游戏的留底，它们的 AI 解读缓存一起删。
func (s *Service) ClearKept(gameID string) error {
	if _, err := s.store.ClearKept(gameID); err != nil {
		return err
	}
	s.pruneAICache(gameID)
	return nil
}

// gameInfoSources 返回给界面的资料来源。旧库里没有记录时按现有数据补一个：
// 改过名是手动，有 Steam 多语言标题是 Steam。
func gameInfoSources(g store.Game) map[string]string {
	out := make(map[string]string, len(g.InfoSources)+1)
	for field, source := range g.InfoSources {
		if field != "" && source != "" {
			out[field] = source
		}
	}
	if out[store.InfoFieldName] == "" {
		switch {
		case g.NameEdited:
			out[store.InfoFieldName] = store.InfoSourceManual
		case len(g.LocalizedNames) > 0:
			out[store.InfoFieldName] = store.InfoSourceSteam
		}
	}
	return out
}

// view 把库里的条目和此刻的本地状态拼成前端要的样子。
func (s *Service) view(g store.Game, procs procTable) GameView {
	v := GameView{
		ID:             g.ID,
		Name:           g.Name,
		NameEdited:     g.NameEdited,
		LocalizedNames: gameLocalizedNames(g),
		InfoSources:    gameInfoSources(g),
		InfoPush:       infoPushView(g.InfoPush),
		Path:           g.Path,
		ExtraPaths:     nonNil(slices.Clone(g.ExtraPaths)),
		Source:         g.Source,
		Trusted:        g.Trusted,
		Kind:           g.Kind,
		ExeNames:       g.ExeNames,
		SteamAppID:     g.SteamAppID,
		InstallDir:     g.InstallDir,
		LaunchExe:      g.LaunchExe,
		RegistryKey:    g.RegistryKey,
		Slots:          g.Slots,
		Snapshots:      []SnapshotView{},
		Running:        []string{},
		PlayMode:       string(gamemode.Classify(g.Name, g.SteamAppID, g.ExeNames, g.InstallDir, g.Path)),
	}
	v.Platform = g.Platform
	if v.Platform == "" {
		v.Platform = scan.PlatformFromInstallDir(g.InstallDir)
	}
	// 分类按总名单的顺序显示：改名和挪动之后，游戏里记的先后可能已经过时了。
	order := s.store.Library().Categories
	v.Categories = slices.Clone(g.Categories)
	slices.SortStableFunc(v.Categories, func(a, b string) int {
		return slices.Index(order, a) - slices.Index(order, b)
	})
	if s.hasIcon(g.ID) {
		v.IconURL = "/icons/" + g.ID + ".png"
	}
	if g.RegistryKey != "" {
		info, err := unityprefs.Inspect(g.RegistryKey)
		if err == nil {
			v.Present, v.TooLarge = info.Present, info.Bytes > MaxSourceBytes
			v.LocalFiles, v.LocalSize = info.Values, info.Bytes
			if !info.Modified.IsZero() {
				v.LocalTime = info.Modified.Local().Format(TimeLayout)
			}
		}
	} else {
		local := inspectDirs(g.SavePaths(), MaxSourceBytes)
		v.Present, v.TooLarge = local.Present, local.TooLarge
		v.LocalSize, v.LocalFiles = local.Size, local.Files
		if !local.Latest.IsZero() {
			v.LocalTime = local.Latest.Format(TimeLayout)
		}
	}
	v.InstallState, v.CanLaunch = installState(g)
	v.UploadBlockReason = s.uploadBlockReason(g)
	v.Uploadable = v.UploadBlockReason == ""
	v.Running = s.running(g, procs)
	v.LocationID, v.LocationPath, v.LocationDefault, v.BackupDir = s.gameLocation(g)
	if games := s.gamesDir(); games != "" && g.InstallDir != "" {
		v.InGamesDir = sameDir(g.InstallDir, games) || within(games, g.InstallDir)
	}

	snaps := slices.Clone(g.Snapshots)
	slices.SortStableFunc(snaps, func(a, b store.Snapshot) int { return b.CreatedAt.Compare(a.CreatedAt) })
	currentIdx := -1
	for i, snap := range snaps {
		if currentIdx < 0 && snap.SlotID != "" {
			currentIdx = i
		}
		v.Snapshots = append(v.Snapshots, s.snapshotView(g, snap))
	}
	if currentIdx >= 0 {
		v.SlotLimit = scan.SaveSlotLimit(g.Kind, g.InstallDir)
		if v.SlotLimit > 0 {
			v.SlotCount = s.snapshotManualSlotCount(g, snaps[currentIdx])
		}
	}
	return v
}

// gameLocation 说清一款游戏的备份放在哪儿：位置 ID、路径、是不是默认位置，以及它的备份文件夹。
// 还没有备份的游戏按「下次备份会去的位置」（默认位置）说。
func (s *Service) gameLocation(g store.Game) (id, path string, isDefault bool, backupDir string) {
	lib := s.store.Library()
	id = g.Location
	if id == "" && len(g.Snapshots) == 0 {
		id = lib.DefaultLocation
	}
	path, _ = s.store.LocationPath(id)
	isDefault = id == lib.DefaultLocation
	if g.DataFolder != "" {
		if root, ok := s.store.LocationPath(g.Location); ok {
			backupDir = filepath.Join(root, "snapshots", g.DataFolder)
		}
	}
	return id, path, isDefault, backupDir
}

func (s *Service) snapshotView(g store.Game, snap store.Snapshot) SnapshotView {
	info, err := os.Stat(s.store.SnapshotDir(g, snap.ID))
	return SnapshotView{
		ID:        snap.ID,
		SlotID:    snap.SlotID,
		Origin:    snap.Origin,
		Time:      snap.CreatedAt.Format(TimeLayout),
		Size:      snap.Size,
		FileCount: snap.FileCount,
		Missing:   err != nil || !info.IsDir(),
	}
}

// 装没装的三个结论。
const (
	InstallYes     = "installed"   // 安装目录还在，确实装着
	InstallNo      = "uninstalled" // 记过安装目录，它已经不在了
	InstallUnknown = "unknown"     // 没有任何安装目录的线索，不知道装没装
)

// installState 判断游戏此刻装没装，顺便说清知不知道怎么启动它。
//
// 有安装目录的按目录在不在算，卸载后目录会跟着消失。没线索的不拿存档目录凑合：
// 卸载游戏不会删存档，拿「存档还在」当「已安装」会把卸掉的游戏当成装着，
// 用户看着是已安装、启动按钮却是灰的。这时老实说不知道，界面上标「未找到」。
func installState(g store.Game) (state string, canLaunch bool) {
	if g.InstallDir != "" {
		if info, err := os.Stat(g.InstallDir); err == nil && info.IsDir() {
			return InstallYes, true
		}
		if g.SteamAppID != "" {
			return InstallYes, true // Steam 的安装清单里有它，目录对不上也让 Steam 去启动
		}
		return InstallNo, false
	}
	if g.SteamAppID != "" {
		return InstallYes, true
	}
	return InstallUnknown, false
}

// running 返回说明这款游戏正在运行的线索。空数组表示没查到，不等于一定没在运行。
func (s *Service) running(g store.Game, procs procTable) []string {
	// 一律给数组不给 null，前端按数组处理。
	hits := []string{}
	if procs != nil {
		hits = append(hits, procs.Running(g.ExeNames, g.InstallExes, g.InstallDir)...)
	}
	// Unity 游戏运行期间一直开着 Player.log，别的进程独占不到它。
	if g.Kind == "unity" && len(s.locked([]string{filepath.Join(g.Path, "Player.log")})) > 0 {
		hits = append(hits, playerLogInUse)
	}
	slices.Sort(hits)
	return slices.Compact(hits)
}

// RunningGames 返回此刻每款正在运行的游戏及其线索，键是游戏 ID；没在运行的不在结果里。
// 只查进程表和文件占用，不碰存档目录，界面拿它定时轮询：游戏从外面启动了或者退出了，
// 列表上的绿色要自己跟着变，不能等到下一次整表刷新。
func (s *Service) RunningGames() (map[string][]string, error) {
	if err := s.store.Err(); err != nil {
		return nil, err
	}
	lib := s.store.Library()
	// 取不到进程表就当查不了，和列表那边一样，别让轮询报错。
	procs, _ := s.loadProcs()
	running := map[string][]string{}
	for _, g := range lib.Games {
		if hits := s.running(g, procs); len(hits) > 0 {
			running[g.ID] = hits
		}
	}
	return running, nil
}

// checkSaveDir 拒绝明显不能当存档目录的路径：盘符根目录、系统目录本身或它的上级、
// 和应用自己的存储目录重叠的地方。恢复时会整个替换这个目录，选错了代价太大。
// 唯一的例外是游戏位置（默认在主位置旁边的 common）里严格更深的子目录：备份放在
// 旁边的 snapshots，不会把备份打进去，恢复时替换的也只是那款游戏自己的文件夹。
func (s *Service) checkSaveDir(dir string) error {
	dir = filepath.Clean(dir)
	if !filepath.IsAbs(dir) {
		return errors.New("存档目录必须是绝对路径")
	}
	if filepath.Dir(dir) == dir {
		return errors.New("不能把整个盘当成一款游戏的存档目录")
	}
	for _, root := range s.storageRoots() {
		if overlaps(root, dir) {
			// 严格待在游戏位置里面的目录放行；游戏位置本身（整个换掉会伤到别的游戏）不行。
			if save := s.gamesDir(); save != "" && within(save, dir) {
				continue
			}
			return errors.New("存档目录不能和 SaveHub 自己的存放位置重叠")
		}
	}
	for _, root := range s.systemRoots() {
		if root != "" && (scan.NormPath(dir) == scan.NormPath(root) || within(dir, root)) {
			return fmt.Errorf("%s 是系统目录，不能整个当成一款游戏的存档", dir)
		}
	}
	return nil
}

// overlaps 判断两个目录是不是同一个，或者其中一个在另一个里面。
func overlaps(a, b string) bool {
	return scan.NormPath(a) == scan.NormPath(b) || within(a, b) || within(b, a)
}

// within 判断 child 是不是 parent 下面的路径。
func within(parent, child string) bool {
	return strings.HasPrefix(scan.NormPath(child), scan.NormPath(parent)+string(filepath.Separator))
}

// inspectDirs 把一款游戏的多个存档目录合并统计：任一目录存在就算在，
// 总大小超过 limit 就停下来标成太大。
func inspectDirs(dirs []string, limit int64) localInfo {
	var out localInfo
	for _, dir := range dirs {
		remaining := limit - out.Size
		if remaining < 0 {
			remaining = 0
		}
		info := inspectDir(dir, remaining)
		if info.Present {
			out.Present = true
		}
		out.Files += info.Files
		out.Size += info.Size
		if info.Latest.After(out.Latest) {
			out.Latest = info.Latest
		}
		if info.TooLarge {
			out.TooLarge = true
			break
		}
	}
	return out
}

// localInfo 是存档目录此刻的样子。
type localInfo struct {
	Present  bool
	TooLarge bool
	Size     int64
	Files    int
	Latest   time.Time
}

// inspectDir 统计存档目录：在不在、多大、多少个文件、最近一次改动是什么时候。
// 总大小一超过 limit 就不往下数了，反正这么大的目录备份不了。
func inspectDir(dir string, limit int64) localInfo {
	var info localInfo
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == dir {
			info.Present = d.IsDir()
			if !d.IsDir() {
				return filepath.SkipAll
			}
			return nil
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		info.Size += st.Size()
		info.Files++
		if t := st.ModTime(); t.After(info.Latest) {
			info.Latest = t
		}
		if info.Size > limit {
			info.TooLarge = true
			return filepath.SkipAll
		}
		return nil
	})
	return info
}
