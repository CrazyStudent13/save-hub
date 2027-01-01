// Package store 管理应用自己的存储：存档库索引和快照。
//
// 存储根目录下是一个索引和按游戏分好的快照：
//
//	<root>/library.json                      游戏、存档位、留底记录、忽略列表
//	<root>/snapshots/<游戏文件夹>/<id>/       一份快照：当时存档目录里的文件原样放在里面
//	<root>/snapshots/<游戏文件夹>/<id>.json   这份快照的元数据，和快照目录成对
//
// 游戏文件夹的名字来自游戏名，记在 Game.DataFolder。v5 及以前快照直接平铺在 snapshots 下，
// 打开旧库时自动归进游戏文件夹（见 migrate.go）；没挪动的照样能读。
// 主位置之外还能添加别的存放位置（Library.Locations），每款游戏的备份放在其中一个里，
// 见 locations.go。
//
// 索引先写临时文件再改名；每次修改都在副本上做，写盘成功才生效。
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// 快照来源。
const (
	OriginBackup     = "backup"      // 用户手动备份到插槽
	OriginPreRestore = "pre-restore" // 恢复前自动留的底
	OriginReplaced   = "replaced"    // 被新的备份顶出插槽的旧存档
)

// 游戏条目的来源。
const (
	SourceAuto   = "auto"   // 嗅探到的
	SourceManual = "manual" // 用户手动添加的
)

// KeptLimit 是每个游戏最多保留的留底份数，超出后删最旧的。
const KeptLimit = 10

const (
	indexName    = "library.json"
	snapshotsDir = "snapshots"
	defaultSlots = 1 // 每款游戏留一个存档位放当前备份，界面上不显示这个存档位
	maxNameLen   = 40
	tempPrefix   = "tmp-" // 快照目录里临时文件夹的开头：TempDir 建的 tmp-* 和迁移旧库时的 tmp-migrate-*
)

// libraryVersion 是索引的格式版本。升版本时在 migrate.go 里写怎么迁。
const libraryVersion = 6

// ErrNotFound 表示要找的游戏、存档位或快照不在库里。
var ErrNotFound = errors.New("记录不存在")

// Slot 是一个存档位。现在每款游戏只留一个，用来放「当前备份」，界面不再显示存档位。
// 一个存档位最多放一份快照。
type Slot struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SnapshotRoot 记着一份快照里某个前缀子目录对应游戏的第几个存档目录。
// 没有这个列表的旧快照（或单目录游戏）是扁平布局，直接对应第 0 个目录。
type SnapshotRoot struct {
	Index  int    `json:"index"`
	Prefix string `json:"prefix"`
}

// Snapshot 是一份存档快照的元数据。
type Snapshot struct {
	ID        string         `json:"id"`
	GameID    string         `json:"gameId"`
	SlotID    string         `json:"slotId"` // 留底为空
	Origin    string         `json:"origin"`
	CreatedAt time.Time      `json:"createdAt"`
	Size      int64          `json:"size"`      // 文件总字节数
	FileCount int            `json:"fileCount"` // 文件数
	Hash      string         `json:"hash"`      // 快照目录内容的 SHA-256，由 archive 包算；不含修改时间
	Note      string         `json:"note"`
	Roots     []SnapshotRoot `json:"roots,omitempty"`
}

// Game 是库里的一个游戏条目，对应本机的一个存档目录。
type Game struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	NameEdited     bool              `json:"nameEdited"`            // 用户改过名字：界面不再按语言替换显示名
	LocalizedNames map[string]string `json:"localizedNames"`        // 多语言标题：语言代码 → 标题
	InfoSources    map[string]string `json:"infoSources,omitempty"` // 资料字段来自哪里：字段名 → 来源，见 InfoSource* 常量
	Path           string            `json:"path"`
	PrevPaths      []string          `json:"prevPaths,omitempty"`  // 改过存档目录之前的旧路径（用户指定或自动迁移），嗅探不再按它建新条目
	ExtraPaths     []string          `json:"extraPaths,omitempty"` // 同一款游戏的其他存档目录，顺序一旦定下不再重排
	Source         string            `json:"source"`               // auto：嗅探到的；manual：用户手动添加的
	Trusted        bool              `json:"trusted"`              // 嗅探时有明确的引擎特征或预设依据，或者用户从界面成功启动过
	Kind           string            `json:"kind"`                 // 引擎线索，如 unity
	ExeNames       []string          `json:"exeNames"`             // 预设或用户给的进程名，全小写：名字对上就算游戏在运行；通用名不算，见 gameproc.Running
	InstallDir     string            `json:"installDir"`           // 游戏安装目录，按路径判断是否在运行
	InstallExes    []string          `json:"installExes"`          // 安装目录里翻到的全部 exe 名，全小写。只在拿不到进程路径时才按名字认，见 gameproc.Running
	LaunchExe      string            `json:"launchExe,omitempty"`  // 玩家指定的启动程序（安装目录下的文件名）；空表示自动判断，见 service.chooseLauncher
	SteamAppID     string            `json:"steamAppId"`           // 外部标识，日后对服务端的游戏列表用
	Platform       string            `json:"platform"`             // 安装来源平台：steam、epic 等；没识别出来为空
	RegistryKey    string            `json:"registryKey"`          // 非空：进度在 HKCU 的这个注册表键里（Unity PlayerPrefs），不在文件里
	Categories     []string          `json:"categories"`           // 挂着的分类名，按总名单的顺序排
	Location       string            `json:"location,omitempty"`   // 备份存放在哪个位置：空是主位置，否则是 Library.Locations 里的 ID
	DataFolder     string            `json:"dataFolder,omitempty"` // 在存放位置的 snapshots 下放这款游戏快照的文件夹名，来自游戏名；还没存过备份时为空
	Slots          []Slot            `json:"slots"`
	Snapshots      []Snapshot        `json:"snapshots"`
	InfoPush       *InfoPushState    `json:"infoPush,omitempty"` // 最近一次向远端推送资料的结果与本地原版
}

// InfoOriginal 是本地标题资料的原版，推送到远端前留一份，之后有更新时还能追回。
type InfoOriginal struct {
	Name           string            `json:"name"`
	NameEdited     bool              `json:"nameEdited,omitempty"`
	LocalizedNames map[string]string `json:"localizedNames,omitempty"`
	InfoSources    map[string]string `json:"infoSources,omitempty"`
	SteamAppID     string            `json:"steamAppId,omitempty"`
}

// InfoPushState 是最近一次向远端推送资料的结果，连同推送前的本地原版。
type InfoPushState struct {
	PushedAt     time.Time    `json:"pushedAt"`
	Status       string       `json:"status"` // matched、conflict、unmatched
	RemoteGameID int          `json:"remoteGameId,omitempty"`
	MatchedBy    string       `json:"matchedBy,omitempty"`
	RemoteName   string       `json:"remoteName,omitempty"`
	Original     InfoOriginal `json:"original"`
}

// Library 是整个索引。
type Library struct {
	Version         int        `json:"version"`
	Games           []Game     `json:"games"`
	Categories      []string   `json:"categories"`                // 分类的总名单，名字就是身份，顺序是界面显示的顺序
	Ignored         []string   `json:"ignored"`                   // 用户移除过的存档目录（规范路径），嗅探时跳过
	Locations       []Location `json:"locations,omitempty"`       // 主位置之外添加的存放位置，只放游戏的备份文件夹
	DefaultLocation string     `json:"defaultLocation,omitempty"` // 新游戏的备份默认存到哪个位置；空是主位置
}

// 资料字段的来源。按可信度排优先级：Steam 和官方渠道最可信，个人库（catalog）只在字段
// 缺失时补，用户手动修改（manual）永远可以覆盖。
const (
	InfoSourceInstall  = "install"
	InfoSourceReadme   = "readme"
	InfoSourceCatalog  = "catalog"
	InfoSourceSteam    = "steam"
	InfoSourceOfficial = "official"
	InfoSourceManual   = "manual"
)

// InfoFieldName 是 infoSources 里游戏标题字段的键。
const InfoFieldName = "name"

var infoSourceRank = map[string]int{
	"":                 0,
	InfoSourceInstall:  1,
	InfoSourceReadme:   2,
	InfoSourceCatalog:  3,
	InfoSourceSteam:    4,
	InfoSourceOfficial: 4,
	InfoSourceManual:   5,
}

// SetInfoSource 记下字段的资料来源。只有空字段或新来源优先级不低于现有来源才写入；
// Steam 和官方渠道填过的字段不会被个人库等低优先级来源覆盖（冲突时以 Steam 为准）。
func (g *Game) SetInfoSource(field, source string) {
	if field == "" || source == "" {
		return
	}
	if infoSourceRank[source] < infoSourceRank[g.InfoSources[field]] {
		return
	}
	if g.InfoSources == nil {
		g.InfoSources = map[string]string{}
	}
	g.InfoSources[field] = source
}

// SavePaths 返回游戏的存档目录：主目录在前，后面是其他目录，去重且顺序稳定。
func (g Game) SavePaths() []string {
	out := make([]string, 0, 1+len(g.ExtraPaths))
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		key := savePathKey(p)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}
	add(g.Path)
	for _, p := range g.ExtraPaths {
		add(p)
	}
	return out
}

func savePathKey(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func cleanExtraPaths(primary string, extra []string) []string {
	out := []string{}
	seen := map[string]bool{}
	if strings.TrimSpace(primary) != "" {
		seen[savePathKey(primary)] = true
	}
	for _, p := range extra {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		key := savePathKey(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	return out
}

// Find 按游戏 ID 查找，返回副本。
func (l Library) Find(gameID string) (Game, bool) {
	for _, g := range l.Games {
		if g.ID == gameID {
			return g, true
		}
	}
	return Game{}, false
}

// Slot 按插槽 ID 查找，返回副本。
func (g Game) Slot(slotID string) (Slot, bool) {
	for _, slot := range g.Slots {
		if slot.ID == slotID {
			return slot, true
		}
	}
	return Slot{}, false
}

// Snapshot 按快照 ID 查找，返回副本。
func (g Game) Snapshot(snapshotID string) (Snapshot, bool) {
	for _, snap := range g.Snapshots {
		if snap.ID == snapshotID {
			return snap, true
		}
	}
	return Snapshot{}, false
}

// SnapshotInSlot 返回插槽里放着的快照；插槽是空的返回 false。
func (g Game) SnapshotInSlot(slotID string) (Snapshot, bool) {
	for _, snap := range g.Snapshots {
		if snap.SlotID == slotID {
			return snap, true
		}
	}
	return Snapshot{}, false
}

// CurrentSnapshot 返回游戏的当前备份：放在存档位里的那一份。
// 万一有多份，取最新的一份；留底不算。
func (g Game) CurrentSnapshot() (Snapshot, bool) {
	var current Snapshot
	found := false
	for _, snap := range g.Snapshots {
		if snap.SlotID == "" {
			continue
		}
		if !found || snap.CreatedAt.After(current.CreatedAt) {
			current, found = snap, true
		}
	}
	return current, found
}

// upgrade 把老版本的索引版本号标到当前版本。真正的迁移要碰磁盘上的快照，
// 都在 Open 里做（见 migrate.go）；这里只改传进来的这一份，不写盘。
func upgrade(l *Library) {
	if l.Version < libraryVersion {
		l.Version = libraryVersion
	}
}

// Store 是打开了的应用存储。
type Store struct {
	mu       sync.Mutex
	root     string
	lib      Library
	err      error // 不为零表示存储没打开，所有操作都直接报这个错
	readOnly error // 不为零表示库是更新版本的 SaveHub 建的：读照常，写一律报这个错
}

// ErrNewerLibrary 表示存档库是更新版本的 SaveHub 创建的。旧版本写下去会把它不认识的字段丢掉，
// 所以遇到这种库整个只读，让用户先升级。
var ErrNewerLibrary = errors.New("存档库是更新版本的 SaveHub 创建的")

// Broken 返回一个没打开的存储。应用照常启动，只是每个操作都会把 err 报给界面，
// 界面据此提示用户，而不是一启动就崩掉或者悄悄拿一个空库当没事。
func Broken(err error) *Store {
	return &Store{err: err}
}

// Err 返回存储没打开的原因；打开成功时为 nil。
func (s *Store) Err() error {
	return s.err
}

// Open 打开（必要时创建）root 下的存储。
func Open(root string) (*Store, error) {
	index := filepath.Join(root, indexName)
	lib := Library{Version: libraryVersion}
	onDiskVersion := libraryVersion
	data, err := os.ReadFile(index)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &lib); err != nil {
			return nil, fmt.Errorf("存档库索引 %s 已损坏：%w", index, err)
		}
		onDiskVersion = lib.Version
	case errors.Is(err, os.ErrNotExist):
		// 第一次运行，还没有索引。
	default:
		return nil, fmt.Errorf("读取存档库索引失败：%w", err)
	}
	upgrade(&lib)
	normalize(&lib)
	st := &Store{root: root, lib: lib}
	if onDiskVersion > libraryVersion {
		st.readOnly = fmt.Errorf("%w（格式版本 %d，这个版本只认到 %d）。为了不弄坏它，这次只能查看，不能改动；请升级 SaveHub",
			ErrNewerLibrary, onDiskVersion, libraryVersion)
	}
	// 只读库一个字节都不写：连快照目录也不建，留着原样。
	if st.readOnly == nil {
		if err := os.MkdirAll(filepath.Join(root, snapshotsDir), 0o755); err != nil {
			return nil, fmt.Errorf("创建存储目录失败：%w", err)
		}
	}
	// 旧版把一份备份存成一个 zip 包、界面摆很多存档位；打开时把这些旧格式搬到现在这个样子。
	if err := st.migrate(onDiskVersion); err != nil {
		return nil, err
	}
	return st, nil
}

// ReadOnly 返回库只读的原因；可以正常读写时为 nil。只读时列游戏、看备份都照常，
// 所有会改动库的操作都报这个错。
func (s *Store) ReadOnly() error {
	return s.readOnly
}

// ReadIndex 读 root 下的索引，不创建、不写入任何东西。没有索引时返回的错误满足 os.ErrNotExist。
// 用来在更换存放位置之前，先看看目标位置是不是已经有一个库。
func ReadIndex(root string) (Library, error) {
	data, err := os.ReadFile(IndexPath(root))
	if err != nil {
		return Library{}, err
	}
	var lib Library
	if err := json.Unmarshal(data, &lib); err != nil {
		return Library{}, fmt.Errorf("存档库索引已损坏：%w", err)
	}
	upgrade(&lib)
	normalize(&lib)
	return lib, nil
}

// IndexPath 返回 root 下索引文件的路径。
func IndexPath(root string) string { return filepath.Join(root, indexName) }

// SnapshotsPath 返回 root 下放快照的目录。
func SnapshotsPath(root string) string { return filepath.Join(root, snapshotsDir) }

// IconsPath 返回 root 下放游戏图标的目录。图标是提取出来的缓存，跟着存档库所在的目录走。
func IconsPath(root string) string { return filepath.Join(root, "icons") }

// Adopt 接过另一个已经打开的存储：之后读写的是它的位置。用于更换存放位置。
// 它自己不会失败，所以调用方的顺序是：先打开新位置、记好设置，最后才调它。
// 旧位置留下的文件由调用方处理。
func (s *Store) Adopt(other *Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.root, s.lib, s.err, s.readOnly = other.root, other.lib, other.err, other.readOnly
}

// Root 返回存储根目录。
func (s *Store) Root() string { return s.root }

// SnapshotsDir 返回存放快照的目录。
func (s *Store) SnapshotsDir() string { return filepath.Join(s.root, snapshotsDir) }

// IconsDir 返回存放游戏图标的目录。
func (s *Store) IconsDir() string { return IconsPath(s.root) }

// Library 返回当前索引。之后每次修改都会换一份新的，所以拿到的这份不会被改动。
func (s *Store) Library() Library {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lib
}

// Update 在锁内对索引的副本执行 fn；fn 不返回错误时才写盘并生效。
// fn 里用 Find 找到的是副本，要改就直接改 l.Games 的元素。
func (s *Store) Update(fn func(*Library) error) error {
	if s.err != nil {
		return s.err
	}
	if s.readOnly != nil {
		return s.readOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := cloneLibrary(s.lib)
	if err != nil {
		return err
	}
	if err := fn(&next); err != nil {
		return err
	}
	// 回调可能把某个切片设成了 nil，写盘前再归一化一次，别让 null 落进索引。
	normalize(&next)
	if err := writeJSON(filepath.Join(s.root, indexName), next); err != nil {
		return err
	}
	s.lib = next
	return nil
}

// CleanTempDirs 删掉快照目录里上次没来得及收拾的临时文件夹，返回删掉的个数。
// 程序在备份、恢复前留底或迁移旧库做到一半时被杀掉，复制到一半的文件夹会留在那儿；
// 它们只是存档的副本，删掉不丢东西。调用方保证此刻没有备份、恢复或迁移在进行。
func (s *Store) CleanTempDirs() int {
	if s.err != nil {
		return 0
	}
	s.mu.Lock()
	dirs := []string{filepath.Join(s.root, snapshotsDir)}
	for _, loc := range s.lib.Locations {
		dirs = append(dirs, filepath.Join(loc.Path, snapshotsDir))
	}
	s.mu.Unlock()
	n := 0
	for _, dir := range dirs {
		n += cleanTempIn(dir)
	}
	return n
}

// cleanTempIn 删掉一个 snapshots 目录里的临时文件夹，返回删掉的个数。读不到就当没有。
func cleanTempIn(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		// 只认真正的文件夹，链接和联接不碰。
		if !e.IsDir() || !strings.HasPrefix(e.Name(), tempPrefix) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err == nil {
			n++
		}
	}
	return n
}

// AddSnapshot 把已经复制到 tmpDir 的快照目录存进游戏 gameID 的存档位 slotID；
// slotID 为空表示直接进留底。返回带上了 ID 和时间的快照。
// 存档位里原有的快照不删，转为留底。游戏第一次存备份时顺手定下它的快照文件夹。
func (s *Store) AddSnapshot(gameID, slotID string, snap Snapshot, tmpDir string) (Snapshot, error) {
	if snap.ID == "" {
		snap.ID = NewID()
	}
	if snap.CreatedAt.IsZero() {
		snap.CreatedAt = time.Now()
	}
	snap.GameID = gameID
	snap.SlotID = slotID

	var (
		out     Snapshot
		owner   Game // 快照存进去之后游戏的样子，之后删文件要靠它找位置
		victims []string
		staged  bool
	)
	err := s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		slot, ok := g.Slot(slotID)
		if slotID != "" && !ok {
			return fmt.Errorf("%w：存档位 %s", ErrNotFound, slotID)
		}
		for i := range g.Snapshots {
			if g.Snapshots[i].SlotID == slotID {
				g.Snapshots[i].SlotID = ""
				g.Snapshots[i].Origin = OriginReplaced
			}
		}
		// 第一次给这款游戏存备份：定下它放在哪个位置（没定过就是默认位置）、文件夹叫什么。
		if g.Location == "" && g.DataFolder == "" {
			g.Location = l.DefaultLocation
		}
		root, err := locationRoot(l, s.root, *g)
		if err != nil {
			return err
		}
		if g.DataFolder == "" {
			g.DataFolder = dataFolderName(*g, takenFoldersIn(l, g.Location, g.ID))
		}
		g.Snapshots = append(g.Snapshots, snap)
		victims = pruneKept(g)
		owner = *g

		if err := os.MkdirAll(filepath.Join(root, snapshotsDir, g.DataFolder), 0o755); err != nil {
			return fmt.Errorf("存入快照失败：%w", err)
		}
		if err := os.Rename(tmpDir, SnapshotPath(root, *g, snap.ID)); err != nil {
			return fmt.Errorf("存入快照失败：%w", err)
		}
		staged = true
		if err := writeJSON(MetaPath(root, *g, snap.ID), newSidecar(g, slot, ok, snap)); err != nil {
			return err
		}
		out = snap
		return nil
	})
	if err != nil {
		if staged {
			// 回调做完了但索引没写成：这份快照没生效，把文件收走。
			s.removeFiles(owner, snap.ID)
		}
		return Snapshot{}, err
	}
	for _, id := range victims {
		s.removeFiles(owner, id)
	}
	return out, nil
}

// DeleteSnapshot 删除一份快照（连同它的文件）。插槽里的和留底的都可以删。
func (s *Store) DeleteSnapshot(gameID, snapshotID string) error {
	var owner Game
	if err := s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		for i := range g.Snapshots {
			if g.Snapshots[i].ID == snapshotID {
				owner = *g
				g.Snapshots = append(g.Snapshots[:i], g.Snapshots[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("%w：快照 %s", ErrNotFound, snapshotID)
	}); err != nil {
		return err
	}
	s.removeFiles(owner, snapshotID)
	return nil
}

// ClearKept 删掉一款游戏的全部留底，返回删掉的份数。
func (s *Store) ClearKept(gameID string) (int, error) {
	var (
		owner Game
		files []string
	)
	err := s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		for _, snap := range g.Snapshots {
			if snap.SlotID == "" {
				files = append(files, snap.ID)
			}
		}
		owner = *g
		g.Snapshots = slices.DeleteFunc(g.Snapshots, func(snap Snapshot) bool { return snap.SlotID == "" })
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, id := range files {
		s.removeFiles(owner, id)
	}
	return len(files), nil
}

// AddGame 往库里加一个游戏。ID 为空时自动生成，没有存档位时给默认的十个。
func (s *Store) AddGame(g Game) (Game, error) {
	if g.ID == "" {
		g.ID = NewID()
	}
	if len(g.Slots) == 0 {
		g.Slots = DefaultSlots()
	}
	if g.ExeNames == nil {
		g.ExeNames = []string{}
	}
	g.ExtraPaths = cleanExtraPaths(g.Path, g.ExtraPaths)
	if g.InstallExes == nil {
		g.InstallExes = []string{}
	}
	if g.Categories == nil {
		g.Categories = []string{}
	}
	if g.LocalizedNames == nil {
		g.LocalizedNames = map[string]string{}
	}
	if g.Snapshots == nil {
		g.Snapshots = []Snapshot{}
	}
	err := s.Update(func(l *Library) error {
		if _, exists := l.Find(g.ID); exists {
			return fmt.Errorf("游戏 ID %s 已存在", g.ID)
		}
		l.Games = append(l.Games, g)
		return nil
	})
	return g, err
}

// RenameGame 改游戏名。放它快照的文件夹跟着名字改；改不动（被别的程序占着）就算了，
// 文件夹名落后一点不影响使用。
func (s *Store) RenameGame(gameID, name string) error {
	name, err := CleanName(name)
	if err != nil {
		return err
	}
	var moved [2]string // 改名前后游戏文件夹的路径；索引没写成时要改回去
	err = s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		if g.DataFolder != "" {
			next := dataFolderName(Game{ID: g.ID, Name: name}, takenFoldersIn(l, g.Location, g.ID))
			if next != g.DataFolder {
				root, err := locationRoot(l, s.root, *g)
				if err != nil {
					return err
				}
				from, to := filepath.Join(root, snapshotsDir, g.DataFolder), filepath.Join(root, snapshotsDir, next)
				if !isDir(from) {
					g.DataFolder = next // 磁盘上还没有这个文件夹，只改记录
				} else if renameErr := os.Rename(from, to); renameErr == nil {
					moved = [2]string{from, to}
					g.DataFolder = next
				}
			}
		}
		g.Name = name
		g.NameEdited = true
		g.SetInfoSource(InfoFieldName, InfoSourceManual)
		return nil
	})
	if err != nil && moved[0] != "" {
		os.Rename(moved[1], moved[0])
	}
	return err
}

// SetExeNames 设置用来判断游戏是否在运行的进程名。
func (s *Store) SetExeNames(gameID string, names []string) error {
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		g.ExeNames = names
		return nil
	})
}

// SetInstallDir 手动指定游戏的安装目录，传空串清掉。装没装、能不能启动都以它为准。
// installExes 是新目录里的 exe 名，跟着目录一起换；没有就传 nil。
func (s *Store) SetInstallDir(gameID, dir string, installExes []string) error {
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		g.InstallDir = dir
		g.InstallExes = filled(installExes)
		return nil
	})
}

// SetLaunchExe 记下玩家指定的启动程序（安装目录下的文件名）；传空串清掉，回到自动判断。
// 只存名字不存完整路径：安装目录换了位置以后，新目录里还有同名程序就照常用，没有就回到自动判断。
func (s *Store) SetLaunchExe(gameID, exe string) error {
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		g.LaunchExe = exe
		return nil
	})
}

// SetSavePath 手动改游戏的存档目录。旧路径记进 PrevPaths：之后嗅探再扫到旧目录时，
// 不许拿它再建一条重复的游戏。
func (s *Store) SetSavePath(gameID, dir string) error {
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		if g.Path != dir {
			if !slices.Contains(g.PrevPaths, g.Path) {
				g.PrevPaths = append(g.PrevPaths, g.Path)
			}
			// 改回以前放弃过的路径时，把它从旧路径名单里拿掉，不留同一个目录两份。
			key := savePathKey(dir)
			g.PrevPaths = slices.DeleteFunc(g.PrevPaths, func(p string) bool { return savePathKey(p) == key })
			g.Path = dir
		}
		return nil
	})
}

// ConfirmGame 把游戏标成已确认，界面不再提示「未确认」。只往确认的方向改，没有反向的操作。
func (s *Store) ConfirmGame(gameID string) error {
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		g.Trusted = true
		return nil
	})
}

// CreateCategory 新建一个分类，排在名单末尾。名字就是身份，不能和现有的重样。
func (s *Store) CreateCategory(name string) (string, error) {
	name, err := CleanName(name)
	if err != nil {
		return "", err
	}
	err = s.Update(func(l *Library) error {
		if slices.Contains(l.Categories, name) {
			return fmt.Errorf("分类「%s」已经有了", name)
		}
		l.Categories = append(l.Categories, name)
		return nil
	})
	return name, err
}

// RenameCategory 改分类名，游戏里挂着的引用一起改。
func (s *Store) RenameCategory(oldName, name string) error {
	name, err := CleanName(name)
	if err != nil {
		return err
	}
	return s.Update(func(l *Library) error {
		at := slices.Index(l.Categories, oldName)
		if at < 0 {
			return fmt.Errorf("%w：分类 %s", ErrNotFound, oldName)
		}
		if oldName != name && slices.Contains(l.Categories, name) {
			return fmt.Errorf("分类「%s」已经有了", name)
		}
		l.Categories[at] = name
		for i := range l.Games {
			g := &l.Games[i]
			for j, c := range g.Categories {
				if c == oldName {
					g.Categories[j] = name
				}
			}
		}
		return nil
	})
}

// DeleteCategory 删掉一个分类，游戏里挂着的这个标签拿掉。游戏和存档都不动。
func (s *Store) DeleteCategory(name string) error {
	return s.Update(func(l *Library) error {
		at := slices.Index(l.Categories, name)
		if at < 0 {
			return fmt.Errorf("%w：分类 %s", ErrNotFound, name)
		}
		l.Categories = slices.Delete(l.Categories, at, at+1)
		for i := range l.Games {
			g := &l.Games[i]
			g.Categories = slices.DeleteFunc(g.Categories, func(c string) bool { return c == name })
		}
		return nil
	})
}

// MoveCategory 把分类在名单里往前或往后挪一位，界面上的上移下移用它。
func (s *Store) MoveCategory(name string, up bool) error {
	return s.Update(func(l *Library) error {
		at := slices.Index(l.Categories, name)
		if at < 0 {
			return fmt.Errorf("%w：分类 %s", ErrNotFound, name)
		}
		to := at - 1
		if !up {
			to = at + 1
		}
		if to < 0 || to >= len(l.Categories) {
			return errors.New("已经到头了，挪不动")
		}
		l.Categories[at], l.Categories[to] = l.Categories[to], l.Categories[at]
		return nil
	})
}

// SetGameCategories 给游戏设分类名单。名字必须在总名单里，重复的去掉，
// 顺序按总名单排，界面上显示的先后就一致了。
func (s *Store) SetGameCategories(gameID string, names []string) error {
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		set := make(map[string]bool, len(names))
		for _, name := range names {
			if !slices.Contains(l.Categories, name) {
				return fmt.Errorf("%w：分类 %s", ErrNotFound, name)
			}
			set[name] = true
		}
		g.Categories = slices.DeleteFunc(slices.Clone(l.Categories), func(c string) bool { return !set[c] })
		return nil
	})
}

// RemoveGame 把游戏移出库，并把它的存档目录记入忽略列表。
// 游戏还有快照时必须令 deleteSnapshots 为 true 一并删掉。
func (s *Store) RemoveGame(gameID string, deleteSnapshots bool) error {
	var owner Game
	err := s.Update(func(l *Library) error {
		for i := range l.Games {
			if l.Games[i].ID != gameID {
				continue
			}
			g := &l.Games[i]
			if len(g.Snapshots) > 0 {
				if !deleteSnapshots {
					return fmt.Errorf("游戏还有 %d 份存档", len(g.Snapshots))
				}
				owner = *g
			}
			l.Games = slices.Delete(l.Games, i, i+1)
			return nil
		}
		return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
	})
	if err != nil {
		return err
	}
	for _, snap := range owner.Snapshots {
		s.removeFiles(owner, snap.ID)
	}
	return nil
}

// Ignore 把一个存档目录的规范路径记入忽略列表，之后嗅探到也不再自动加回来。
func (s *Store) Ignore(normPath string) error {
	return s.Update(func(l *Library) error {
		if slices.Contains(l.Ignored, normPath) {
			return nil
		}
		l.Ignored = append(l.Ignored, normPath)
		return nil
	})
}

// Unignore 把一个存档目录从忽略列表里拿掉，之后嗅探到它会照常更新。
func (s *Store) Unignore(normPath string) error {
	return s.Update(func(l *Library) error {
		l.Ignored = slices.DeleteFunc(l.Ignored, func(p string) bool { return p == normPath })
		return nil
	})
}

// AddSlot 给游戏加一个空的存档位。
func (s *Store) AddSlot(gameID string) (Slot, error) {
	slot := Slot{ID: NewID()}
	err := s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		slot.Name = nextSlotName(g)
		g.Slots = append(g.Slots, slot)
		return nil
	})
	return slot, err
}

// RenameSlot 改存档位的名字。
func (s *Store) RenameSlot(gameID, slotID, name string) error {
	name, err := CleanName(name)
	if err != nil {
		return err
	}
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		for i := range g.Slots {
			if g.Slots[i].ID == slotID {
				g.Slots[i].Name = name
				return nil
			}
		}
		return fmt.Errorf("%w：存档位 %s", ErrNotFound, slotID)
	})
}

// RemoveSlot 删掉一个空的存档位。每个游戏至少保留一个。
func (s *Store) RemoveSlot(gameID, slotID string) error {
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		for i := range g.Slots {
			if g.Slots[i].ID != slotID {
				continue
			}
			if len(g.Slots) == 1 {
				return errors.New("至少保留一个存档位")
			}
			for _, snap := range g.Snapshots {
				if snap.SlotID == slotID {
					return errors.New("这个存档位里还有备份，先删除备份再移除存档位")
				}
			}
			g.Slots = slices.Delete(g.Slots, i, i+1)
			return nil
		}
		return fmt.Errorf("%w：存档位 %s", ErrNotFound, slotID)
	})
}

// DefaultSlots 返回新游戏默认的存档位：只有一个，装当前备份用，界面不显示。
func DefaultSlots() []Slot {
	slots := make([]Slot, defaultSlots)
	for i := range slots {
		slots[i] = Slot{ID: NewID(), Name: SlotName(i + 1)}
	}
	return slots
}

// SlotName 是第 n 个存档位的默认名。
func SlotName(n int) string {
	return fmt.Sprintf("存档 %d", n)
}

// nextSlotName 给游戏新增的存档位起一个不重样的默认名。
func nextSlotName(g *Game) string {
	for n := len(g.Slots) + 1; ; n++ {
		name := SlotName(n)
		if !slices.ContainsFunc(g.Slots, func(s Slot) bool { return s.Name == name }) {
			return name
		}
	}
}

// NewID 生成一个 16 位十六进制的随机 ID。
func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// CleanName 去掉首尾空白并校验名称。
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("名称不能为空")
	}
	if utf8.RuneCountInString(name) > maxNameLen {
		return "", fmt.Errorf("名称最多 %d 个字", maxNameLen)
	}
	return name, nil
}

// game 返回可以修改的游戏；只在 Update 的回调里用。
func (l *Library) game(gameID string) *Game {
	for i := range l.Games {
		if l.Games[i].ID == gameID {
			return &l.Games[i]
		}
	}
	return nil
}

// pruneKept 把超出 KeptLimit 的最旧留底从游戏里拿掉，返回被拿掉的快照 ID。
func pruneKept(g *Game) []string {
	var kept []Snapshot
	for _, snap := range g.Snapshots {
		if snap.SlotID == "" {
			kept = append(kept, snap)
		}
	}
	if len(kept) <= KeptLimit {
		return nil
	}
	byAge(kept)
	oldest := kept[:len(kept)-KeptLimit]
	drop := make(map[string]bool, len(oldest))
	for _, snap := range oldest {
		drop[snap.ID] = true
	}
	g.Snapshots = slices.DeleteFunc(g.Snapshots, func(snap Snapshot) bool { return drop[snap.ID] })
	var ids []string
	for _, snap := range oldest {
		ids = append(ids, snap.ID)
	}
	return ids
}

// byAge 按创建时间从旧到新排，时间相同按 ID。
func byAge(snaps []Snapshot) {
	slices.SortStableFunc(snaps, func(a, b Snapshot) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}

type ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// sidecar 是和快照目录配对的元数据文件。字段自足：将来上传时直接拿这一对，不用回头查索引。
type sidecar struct {
	Game      ref      `json:"game"`
	Slot      *ref     `json:"slot"` // 留底没有插槽
	SavePath  string   `json:"savePath"`
	SavePaths []string `json:"savePaths,omitempty"`
	Snapshot  Snapshot `json:"snapshot"`
}

func newSidecar(g *Game, slot Slot, hasSlot bool, snap Snapshot) sidecar {
	meta := sidecar{
		Game:      ref{ID: g.ID, Name: g.Name},
		SavePath:  g.Path,
		SavePaths: g.SavePaths(),
		Snapshot:  snap,
	}
	if hasSlot {
		meta.Slot = &ref{ID: slot.ID, Name: slot.Name}
	}
	return meta
}

// normalize 把 JSON 里的 null 换成空切片，免得序列化出 null。
func normalize(l *Library) {
	l.Games = filled(l.Games)
	l.Categories = filled(l.Categories)
	l.Ignored = filled(l.Ignored)
	l.Locations = filled(l.Locations)
	for i := range l.Games {
		g := &l.Games[i]
		g.Slots = filled(g.Slots)
		g.Snapshots = filled(g.Snapshots)
		g.ExtraPaths = cleanExtraPaths(g.Path, g.ExtraPaths)
		g.ExeNames = filled(g.ExeNames)
		g.Categories = filled(g.Categories)
		if g.LocalizedNames == nil {
			g.LocalizedNames = map[string]string{}
		}
	}
}

// filled 返回 s 的副本；s 为 nil 时返回空切片。
func filled[S ~[]E, E any](s S) S {
	if s == nil {
		return S{}
	}
	return slices.Clone(s)
}

func cloneLibrary(l Library) (Library, error) {
	data, err := json.Marshal(l)
	if err != nil {
		return Library{}, err
	}
	var out Library
	err = json.Unmarshal(data, &out)
	normalize(&out)
	return out, err
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
