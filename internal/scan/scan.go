// Package scan 在本机的常见位置嗅探游戏存档目录。
//
// 判断依据分三档，由强到弱：
//
//   - 内置预设：知名游戏的存档位置是确定知道的，名字、进程名、Steam AppID 都齐全。
//   - 引擎特征：Unity 游戏的存档目录里有 Player.log，虚幻游戏的在 Saved 下，
//     Ren'Py 和 Godot 各有固定位置。这些一定能确定是游戏，但名字只能取文件夹名。
//   - 存档特征：文件夹里直接放着 .sav、.save 这类存档文件，或者有 Saves、SaveData
//     这样的子目录。没有以上特征的只能靠用户手动添加。
//
// Steam 的安装清单用来给上面找到的目录补上游戏名对应的 AppID 和安装目录；
// Steam 自己的 userdata 云存档缓存不在嗅探范围内。
package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/CrazyStudent13/save-hub/internal/gamemode"
	"github.com/CrazyStudent13/save-hub/internal/gameproc"
	"github.com/CrazyStudent13/save-hub/internal/saves"
	"github.com/CrazyStudent13/save-hub/internal/unityprefs"
)

// Roots 是嗅探会涉及的系统目录。不存在的留空。
type Roots struct {
	Home          string // 用户主目录
	LocalLow      string // AppData\LocalLow，Unity 游戏的主阵地
	Roaming       string // AppData\Roaming
	Local         string // AppData\Local
	Documents     string // 「文档」，可能被 OneDrive 挪走，所以不能拼路径
	SavedGames    string // 「保存的游戏」
	Steam         string // Steam 安装目录，没装为空
	EpicManifests string // Epic Games Launcher 的安装清单目录，没装为空
}

// Candidate 是嗅探到的一个存档目录。
type Candidate struct {
	Name        string
	Path        string
	ExtraPaths  []string // 同一款游戏的其他存档目录，主目录在前
	Kind        string   // 引擎线索：unity、unreal、renpy、godot、rpgmaker、rage、steam-emu
	Trusted     bool     // 有预设或引擎特征做依据；否则只是像存档目录
	ExeNames    []string // 预设或引擎特征给出的进程名，全小写带 .exe：名字对上就算游戏在运行；不含通用程序名
	InstallDir  string   // 游戏安装目录
	InstallExes []string // 安装目录里翻到的全部 exe 名：只在拿不到进程路径时才拿来按名字认，见 gameproc.Running
	SteamAppID  string   // 外部标识
	Platform    string   // 安装来源平台：steam、epic 等；没识别出来为空
	RegistryKey string   // 非空：进度在 HKCU 的这个注册表键里（Unity PlayerPrefs），不在文件里
	// 存档位置从原来只有日志/配置的目录挪到安装目录里的存档文件夹时，这里记着原来的路径，用来认领旧条目。
	MovedFrom []string
	// 认出安装目录后建议把旧的自动名字换掉时，这里记着旧名字；用户手动改过的名字不受影响。
	RenameFrom string

	preset bool
}

// IsPreset reports whether the candidate came from a built-in save-location preset.
func (c Candidate) IsPreset() bool {
	return c.preset
}

// SavePaths 返回候选的存档目录：主目录在前，后面是其他目录，去重且顺序稳定。
func (c Candidate) SavePaths() []string {
	return candidatePaths(c.Path, c.ExtraPaths)
}

func candidatePaths(primary string, extra []string) []string {
	out := make([]string, 0, 1+len(extra))
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		key := NormPath(p)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}
	add(primary)
	for _, p := range extra {
		add(p)
	}
	return out
}

func mergeCandidatePaths(primary string, existing []string, add ...string) []string {
	paths := candidatePaths(primary, append(slices.Clone(existing), add...))
	if len(paths) > 0 && NormPath(paths[0]) == NormPath(primary) {
		return paths[1:]
	}
	return paths
}

// maxChildren 限制一层里最多往下看多少个子目录。 QQ、微信这类按账号开目录的
// 软件动辄上千个，游戏厂商不会有那么多款游戏。
const maxChildren = 80

// Scan 嗅探一遍，返回找到的存档目录候选（按名称排序）。
// 个别目录读不了不影响整体，直接跳过。
func Scan(r Roots) []Candidate {
	return ScanWithGuesses(r, nil)
}

// ScanWithGuesses 和 Scan 一样；guesses 是 GuessDirs 扫出来的目录，用来找安装目录里
// 带 RPG Maker 引擎特征的游戏（这类游戏的存档通常在安装目录的 www\save 或 save 下）。
// guesses 传 nil 时只靠 Steam 清单等途径找 RPG Maker。
func ScanWithGuesses(r Roots, guesses []DirGuess) []Candidate {
	s := &sniffer{roots: r}
	s.unity()
	s.renpy()
	s.godot()
	s.steamEmu()
	s.signals(r.Roaming, 2)
	s.signals(r.Local, 1)
	s.documents()
	s.eachGame(r.SavedGames)

	s.presets()
	cands := s.finish()
	apps := loadSteam(r.Steam)
	epicApps := loadEpic(r.EpicManifests)
	attachSteam(cands, apps)
	attachSteamCloud(cands, r.Steam)
	attachInstalled(cands, uninstallDirs())
	attachUnityPrefsInstallDirs(cands, guesses)
	LocateInInstall(cands)
	cands = append(cands, rpgMakerCandidates(cands, apps, guesses)...)
	renpyCands := renpyInstallCandidates(cands, apps, guesses)
	cands = append(cands, renpyCands...)
	installCands := installSaveCandidates(cands, apps, guesses)
	cands = append(cands, installCands...)
	attachEpic(cands, epicApps)
	for i := range cands {
		if cands[i].Platform == "" {
			cands[i].Platform = PlatformFromInstallDir(cands[i].InstallDir)
		}
		if cands[i].Kind == "" {
			if kind := KindFromInstallDir(cands[i].InstallDir); kind != "" {
				cands[i].Kind = kind
				cands[i].Trusted = true
			}
		}
	}
	// 通用进程名（game.exe、launcher.exe 这类）分不出是哪款游戏，不写进 ExeNames，
	// 免得别的游戏跑同名进程时被当成这款游戏在运行；它们在 InstallExes 里，靠安装目录认。
	for i := range cands {
		cands[i].ExeNames = slices.DeleteFunc(cands[i].ExeNames, gameproc.GenericExe)
	}
	slices.SortFunc(cands, func(a, b Candidate) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return cands
}

// installSaveDirs 是安装目录里可能放存档的文件夹名（小写）。很多小游戏不把存档写进
// AppData，而是直接放在游戏目录下（比如 TheCensorer 的 Records/1/Record.dat）。
var installSaveDirs = map[string]bool{
	"save": true, "saves": true, "savedata": true, "save data": true, "savegames": true,
	"save games": true, "savefile": true, "savefiles": true, "savegame": true,
	"records": true,
}

// LocateInInstall 处理「用户目录里只有日志/配置，真正的存档在安装目录里」的游戏：
// 如果候选目录里没有任何像存档的文件、而安装目录下有常见的存档文件夹，就把路径换到那边，
// 并把原来的路径记下来，供刷新时认领旧条目。
func LocateInInstall(cands []Candidate) {
	for i := range cands {
		c := &cands[i]
		if c.InstallDir == "" || c.preset || hasSavesAny(c.SavePaths()) {
			continue
		}
		dirs := SaveDirsInInstall(c.InstallDir)
		if len(dirs) == 0 {
			continue
		}
		// 安装目录里找到了真正的文件存档：之前因为 LocalLow 里只有日志而当成
		// 注册表存档的候选，要改回文件存档，不能把文件进度漏掉只备份注册表。
		c.RegistryKey = ""
		c.MovedFrom = append(c.MovedFrom, c.Path)
		c.Path = dirs[0]
		c.ExtraPaths = mergeCandidatePaths(c.Path, c.ExtraPaths, dirs[1:]...)
		c.Trusted = true
		renameFromInstallDir(c)
	}
}

// renameFromInstallDir 处理 LocalLow 目录名只是 exe 名的情况（例如 DefaultCompany\Yakuzarogue）：
// 安装目录用的是中文或日文标题时，自动条目改用安装目录名，列表里才认得出是哪款游戏。
// 旧名字记在 RenameFrom，刷新时库里已有的自动条目会跟着改；用户手动改过的名字不受影响。
func renameFromInstallDir(c *Candidate) {
	if c.RenameFrom != "" || c.InstallDir == "" {
		return
	}
	base := cleanInstallName(filepath.Base(c.InstallDir))
	if base == "" || !hasCJK(base) || NormName(base) == NormName(c.Name) || !nameLooksLikeExe(c) {
		return
	}
	c.RenameFrom = c.Name
	c.Name = base
}

func nameLooksLikeExe(c *Candidate) bool {
	want := NormName(c.Name)
	if want == "" {
		return false
	}
	for _, exe := range append(slices.Clone(c.ExeNames), topLevelGameExes(c.InstallDir)...) {
		if NormName(strings.TrimSuffix(exe, filepath.Ext(exe))) == want {
			return true
		}
	}
	return false
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

func hasSavesAny(paths []string) bool {
	for _, p := range paths {
		if HasSaves(p) {
			return true
		}
	}
	return false
}

// saveDirInInstall 在安装目录的下一层里找一个真放了存档的文件夹。
func saveDirInInstall(installDir string) string {
	dirs := SaveDirsInInstall(installDir)
	if len(dirs) == 0 {
		return ""
	}
	return dirs[0]
}

// SaveDirsInInstall 找安装目录里真正放了存档的文件夹，按可信度从高到低排：先看顶层
// 名字就是存档目录的，再看 Unity 数据目录里 Easy Save 3 的存档。
func SaveDirsInInstall(installDir string) []string {
	dirs, _, ok := sub(installDir)
	if !ok {
		return nil
	}
	slices.Sort(dirs)
	// 先看名字就是存档目录的，再看名字里带 save/records 的。
	var out []string
	for _, d := range dirs {
		low := strings.ToLower(d)
		if installSaveDirs[low] || strings.Contains(low, "save") || strings.Contains(low, "record") {
			full := filepath.Join(installDir, d)
			if HasSaves(full) {
				out = append(out, full)
			}
		}
	}
	if len(out) == 0 {
		out = saveDirsInUnityData(installDir, dirs)
	}
	return out
}

// unityDataSkip 是 Unity 数据目录里不放玩家存档的标准子目录（小写）：引擎运行时、脚本、
// 资源和流式资源、IL2CPP 元数据。里面的 .dat 之类文件不是存档，不能被当成存档目录。
var unityDataSkip = map[string]bool{
	"managed": true, "monobleedingedge": true, "plugins": true, "resources": true,
	"streamingassets": true, "il2cpp_data": true, "burstdebuginformation_donotship": true,
}

// saveDirsInUnityData 处理 Unity 游戏把存档放在安装目录数据目录里的情况：LocalLow 里只有
// 日志，真存档在 <名字>_Data\GameData 或 <名字>_Data\game_data 这样的两层深处。
// 认两类布局：带 Easy Save 3 的 storage_index.es3；或者存档文件名带 save / 存档 字样
// （例如 GlobalSave.bin + PlayerSave\PlayerSave1.bin）。只认顶层 <名字>_Data 的直接
// 子目录，跳过引擎自己的数据目录和「全CG存档」这类解锁包名字，套着同样结构的解锁包不会被误认。
func saveDirsInUnityData(installDir string, dirs []string) []string {
	var out []string
	for _, d := range dirs {
		if !strings.HasSuffix(strings.ToLower(d), "_data") {
			continue
		}
		subs, _, ok := sub(filepath.Join(installDir, d))
		if !ok {
			continue
		}
		slices.Sort(subs)
		for _, s := range subs {
			low := strings.ToLower(s)
			if unityDataSkip[low] || isBundledSaveName(s) {
				continue
			}
			full := filepath.Join(installDir, d, s)
			layout := saves.Analyze(collectSaveFiles(full, 3, 5000))
			if len(layout.Slots) == 0 {
				continue
			}
			if fileExists(filepath.Join(full, "storage_index.es3")) || saveNamedSlots(layout.Slots) {
				out = append(out, full)
			}
		}
	}
	return out
}

// saveNamedSlots 看这些存档位的文件名或所在目录有没有 save / 存档 字样，用来确认是玩家存档
// 而不是引擎数据目录里碰巧像存档的文件。
func saveNamedSlots(slots []saves.Slot) bool {
	for _, slot := range slots {
		for _, name := range slot.Files {
			if strings.Contains(strings.ToLower(name), "save") || strings.Contains(name, "存档") {
				return true
			}
		}
	}
	return false
}

// HasSaves 粗略判断一个目录里有没有像存档的文件：最多往下看三层、最多看几千个文件，
// 交给 saves.Analyze 一起判断（它会滤掉日志、截图、缓存这些）。
func HasSaves(dir string) bool {
	files := collectSaveFiles(dir, 3, 5000)
	if len(files) == 0 {
		return false
	}
	return len(saves.Analyze(files).Slots) > 0
}

func collectSaveFiles(dir string, maxDepth, limit int) []saves.File {
	var out []saves.File
	var walk func(d string, depth int)
	walk = func(d string, depth int) {
		if depth > maxDepth || len(out) >= limit {
			return
		}
		entries, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, e := range entries {
			if len(out) >= limit {
				return
			}
			if e.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				continue
			}
			p := filepath.Join(d, e.Name())
			if e.IsDir() {
				if isNoise(e.Name()) {
					continue
				}
				walk(p, depth+1)
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				continue
			}
			out = append(out, saves.File{
				Name: filepath.ToSlash(rel), Size: info.Size(), Modified: info.ModTime(),
				Embedded: saves.HasEmbeddedData(p), ConfigOnly: saves.IsConfigOnly(p),
			})
		}
	}
	walk(dir, 1)
	return out
}

// attachInstalled 把注册表里登记的安装目录补到候选上。Steam 清单没覆盖到的游戏，
// 很多在「已安装程序」里登记过，靠这张表把安装目录接上，图标的来源就有着落了。
func attachInstalled(cands []Candidate, dirs map[string]string) {
	if len(dirs) == 0 {
		return
	}
	for i := range cands {
		c := &cands[i]
		if c.InstallDir != "" {
			continue
		}
		if dir, ok := dirs[normName(c.Name)]; ok {
			c.InstallDir = dir
			c.InstallExes = union(c.InstallExes, ExesIn(dir))
		}
	}
}

// NormPath 把路径变成可以互相比较的形式。Windows 的路径不分大小写。
func NormPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

// NormName 把名字规范成能互相比较的形式：只留字母和数字并转小写，中文按字保留。
// 匹配游戏名和目录名的时候两边都过一遍它。
func NormName(s string) string {
	return normName(s)
}

type sniffer struct {
	roots Roots
	cands []Candidate
}

func (s *sniffer) add(c Candidate) {
	if IsNonGameName(c.Name) {
		return
	}
	s.cands = append(s.cands, c)
}

// sub 列出 dir 下的子目录名和文件名。链接和目录联接一律不看，读不了返回 ok=false。
func sub(dir string) (dirs, files []string, ok bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, false
	}
	for _, e := range entries {
		if e.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			continue
		}
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		} else if e.Type().IsRegular() {
			files = append(files, e.Name())
		}
	}
	return dirs, files, true
}

func isEmpty(dir string) bool {
	empty := true
	filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			empty = false
			return filepath.SkipAll
		}
		return nil
	})
	return empty
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// gameChildren 返回 dir 下含文件、且不是噪音的子目录名。
func gameChildren(dir string) []string {
	dirs, _, ok := sub(dir)
	if !ok {
		return nil
	}
	var names []string
	for _, name := range dirs {
		if isNoise(name) || isEmpty(filepath.Join(dir, name)) {
			continue
		}
		names = append(names, name)
	}
	return names
}

var devProject = regexp.MustCompile(`(?i)^(my project|new unity project)( \(\d+\))?$`)

// unity 扫 LocalLow\<厂商>\<游戏>。带 Player.log 的是 Unity 游戏；没有的是别的
// 软件留下的目录，收进来但标成未确认。
func (s *sniffer) unity() {
	vendors, _, ok := sub(s.roots.LocalLow)
	if !ok {
		return
	}
	for _, vendor := range vendors {
		if isNoise(vendor) {
			continue
		}
		vendorDir := filepath.Join(s.roots.LocalLow, vendor)
		products, _, ok := sub(vendorDir)
		if !ok {
			continue
		}
		for _, product := range products {
			if isNoise(product) || (vendor == "DefaultCompany" && devProject.MatchString(product)) {
				continue
			}
			dir := filepath.Join(vendorDir, product)
			if isEmpty(dir) {
				continue
			}
			c := Candidate{Name: product, Path: dir, ExeNames: exeHint(product)}
			if fileExists(filepath.Join(dir, "Player.log")) || fileExists(filepath.Join(dir, "Player-prev.log")) {
				c.Kind, c.Trusted = "unity", true
			}
			// Unity 的 PlayerPrefs 写在 HKCU\Software\<公司>\<产品>。只有 LocalLow 里没有
			// 可识别的存档文件、注册表里又有不像设置项的游戏进度值，并且不是已知的
			// 联机游戏（本地注册表里通常只是设置、缓存和账号信息）时，才把它当注册表存档。
			if gamemode.Classify(product, "", c.ExeNames, "", dir) == "" {
				if key, ok := unityprefs.Find(vendor, product); ok && !HasSaves(dir) {
					c.RegistryKey = key
					c.Kind, c.Trusted = "unity", true
				}
			}
			s.add(c)
		}
	}
}

var renpyID = regexp.MustCompile(`-\d+$`)

// renpy 扫 Roaming\RenPy\<游戏>-<数字>。
func (s *sniffer) renpy() {
	if s.roots.Roaming == "" {
		return
	}
	dir := filepath.Join(s.roots.Roaming, "RenPy")
	for _, name := range gameChildren(dir) {
		s.add(Candidate{
			Name:    renpyID.ReplaceAllString(name, ""),
			Path:    filepath.Join(dir, name),
			Kind:    "renpy",
			Trusted: true,
		})
	}
}

// godot 扫 Roaming\Godot\app_userdata\<游戏>。
func (s *sniffer) godot() {
	dir := filepath.Join(s.roots.Roaming, "Godot", "app_userdata")
	for _, name := range gameChildren(dir) {
		s.add(Candidate{Name: name, Path: filepath.Join(dir, name), Kind: "godot", Trusted: true})
	}
}

// steamEmu 扫 Roaming\Goldberg SteamEmu Saves\<appid>\remote。这类目录肯定是存档，
// 但游戏名无从得知，只能拿 appid 当名字。
func (s *sniffer) steamEmu() {
	dirs, _, ok := sub(s.roots.Roaming)
	if !ok {
		return
	}
	for _, name := range dirs {
		if !isSteamEmuRoot(name) {
			continue
		}
		root := filepath.Join(s.roots.Roaming, name)
		ids, _, ok := sub(root)
		if !ok {
			continue
		}
		for _, id := range ids {
			remote := filepath.Join(root, id, "remote")
			if isNoise(id) || isEmpty(remote) {
				continue
			}
			s.add(Candidate{
				Name:    fmt.Sprintf("Goldberg 存档 %s", id),
				Path:    remote,
				Kind:    "steam-emu",
				Trusted: true,
			})
		}
	}
}

// signals 在 root 下按存档特征找，最多下探 maxDepth 层。
func (s *sniffer) signals(root string, maxDepth int) {
	dirs, _, ok := sub(root)
	if !ok {
		return
	}
	for _, name := range dirs {
		if isNoise(name) || isEngineRoot(name) {
			continue
		}
		s.walk(filepath.Join(root, name), 1, maxDepth)
	}
}

func (s *sniffer) walk(dir string, level, maxDepth int) {
	dirs, files, ok := sub(dir)
	if !ok {
		return
	}
	name := filepath.Base(dir)
	if c, found := signal(dir, name, dirs, files); found {
		s.add(c)
		return
	}
	if level >= maxDepth || len(dirs) > maxChildren {
		return
	}
	for _, child := range dirs {
		if isNoise(child) {
			continue
		}
		s.walk(filepath.Join(dir, child), level+1, maxDepth)
	}
}

// signal 判断 dir 像不像一个游戏的存档位置。
func signal(dir, name string, dirs, files []string) (Candidate, bool) {
	// 虚幻引擎的存档、配置、日志都在 Saved 下。
	if slices.ContainsFunc(dirs, func(d string) bool { return strings.EqualFold(d, "Saved") }) &&
		!isEmpty(filepath.Join(dir, "Saved")) {
		return Candidate{Name: name, Path: filepath.Join(dir, "Saved"), Kind: "unreal", Trusted: true}, true
	}
	// 文件夹里直接放着存档文件。
	if slices.ContainsFunc(files, func(f string) bool {
		return saveExts[strings.ToLower(filepath.Ext(f))] || saves.IsRPGMakerSave(f)
	}) {
		return Candidate{Name: name, Path: dir, Trusted: true}, true
	}
	// Ren'Py 这类引擎把全局进度存成一个叫 persistent 的文件，没有扩展名。
	if slices.ContainsFunc(files, func(f string) bool { return strings.EqualFold(f, "persistent") }) {
		return Candidate{Name: name, Path: dir, Trusted: true}, true
	}
	// 有专门放存档的子目录：只有一个就只管那一个，有好几个就整个文件夹一起管。
	var saveDirs []string
	for _, d := range dirs {
		low := strings.ToLower(d)
		if !isSaveDirName(low) {
			continue
		}
		full := filepath.Join(dir, d)
		if isEmpty(full) {
			continue
		}
		// 固定名单保持原来的判断；save_xxx 这类变体要有能认出的存档才算，
		// 免得把普通目录当成存档目录。
		if !saveDirNames[low] && !HasSaves(full) {
			continue
		}
		saveDirs = append(saveDirs, d)
	}
	switch len(saveDirs) {
	case 0:
		return Candidate{}, false
	case 1:
		return Candidate{Name: name, Path: filepath.Join(dir, saveDirs[0]), Trusted: true}, true
	default:
		return Candidate{Name: name, Path: dir, Trusted: true}, true
	}
}

// documents 扫「文档」。My Games 下的每个文件夹都是一款游戏；
// 其他位置按存档特征找，比如 Documents\<厂商>\<游戏>\SaveData。
func (s *sniffer) documents() {
	dirs, _, ok := sub(s.roots.Documents)
	if !ok {
		return
	}
	for _, name := range dirs {
		dir := filepath.Join(s.roots.Documents, name)
		if strings.EqualFold(name, "My Games") {
			s.eachGame(dir)
			continue
		}
		if isNoise(name) {
			continue
		}
		s.walk(dir, 1, 2)
	}
}

// eachGame 把 dir 下的每个子文件夹当成一款游戏的存档位置。
func (s *sniffer) eachGame(dir string) {
	for _, name := range gameChildren(dir) {
		s.add(Candidate{Name: name, Path: filepath.Join(dir, name), Trusted: true})
	}
}

func (s *sniffer) presets() {
	for _, p := range presetList {
		path := s.expand(p.path)
		if path == "" || isEmpty(path) {
			continue
		}
		c := Candidate{
			Name:       p.name,
			Path:       path,
			Kind:       p.kind,
			Trusted:    true,
			ExeNames:   lowerAll(p.exe),
			SteamAppID: p.steam,
			preset:     true,
		}
		s.add(c)
	}
}

func (s *sniffer) expand(rel string) string {
	r := map[string]string{
		"%USERPROFILE%":  s.roots.Home,
		"%LOCALLOW%":     s.roots.LocalLow,
		"%APPDATA%":      s.roots.Roaming,
		"%LOCALAPPDATA%": s.roots.Local,
		"%DOCUMENTS%":    s.roots.Documents,
		"%SAVEDGAMES%":   s.roots.SavedGames,
	}
	for placeholder, root := range r {
		if strings.HasPrefix(rel, placeholder) {
			if root == "" {
				return ""
			}
			return filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(rel, placeholder)))
		}
	}
	return ""
}

// finish 合并指向同一目录的候选（以预设为准），再去掉和预设嵌套的候选。
func (s *sniffer) finish() []Candidate {
	var out []Candidate
	index := map[string]int{}
	add := func(c Candidate) {
		key := NormPath(c.Path)
		if i, ok := index[key]; ok {
			out[i] = merge(out[i], c)
			return
		}
		index[key] = len(out)
		out = append(out, c)
	}
	for _, c := range s.cands {
		if c.preset {
			add(c)
		}
	}
	for _, c := range s.cands {
		if !c.preset {
			add(c)
		}
	}
	return dropNested(out)
}

// merge 合并同一目录的两个候选。base 是先入列的那个；新来的是预设时以它为准。
func merge(base, c Candidate) Candidate {
	if c.preset {
		base, c = c, base
	}
	base.Trusted = base.Trusted || c.Trusted
	base.ExtraPaths = mergeCandidatePaths(base.Path, base.ExtraPaths, c.SavePaths()...)
	base.ExeNames = union(base.ExeNames, c.ExeNames)
	base.InstallExes = union(base.InstallExes, c.InstallExes)
	if base.Kind == "" {
		base.Kind = c.Kind
	}
	if base.SteamAppID == "" {
		base.SteamAppID = c.SteamAppID
	}
	if base.Platform == "" {
		base.Platform = c.Platform
	}
	if base.InstallDir == "" {
		base.InstallDir = c.InstallDir
	}
	if base.RegistryKey == "" {
		base.RegistryKey = c.RegistryKey
	}
	return base
}

// dropNested 去掉和某个预设目录互相嵌套的候选：那是同一款游戏被两种方式
// 各找到一次，比如 Unity 特征找到 RimWorld 的外层目录，预设指向它的 Saves。
func dropNested(cands []Candidate) []Candidate {
	var presets []string
	for _, c := range cands {
		if c.preset {
			presets = append(presets, NormPath(c.Path))
		}
	}
	if len(presets) == 0 {
		return cands
	}
	return slices.DeleteFunc(slices.Clone(cands), func(c Candidate) bool {
		if c.preset {
			return false
		}
		p := NormPath(c.Path)
		return slices.ContainsFunc(presets, func(q string) bool {
			return isWithin(p, q) || isWithin(q, p)
		})
	})
}

// isWithin 判断 child 是不是 parent 下面的路径。
func isWithin(parent, child string) bool {
	return strings.HasPrefix(child, parent+string(filepath.Separator))
}

func lowerAll(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	return union(nil, names)
}

func union(a, b []string) []string {
	if len(b) == 0 {
		return a
	}
	out := slices.Clone(a)
	for _, v := range b {
		v = strings.ToLower(v)
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}
