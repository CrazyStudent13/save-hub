// Package saves 把一份快照里的文件整理成「游戏里的存档」：哪些文件是一个存档位，哪些只是配置、日志、缓存。
//
// 只看文件名、路径和修改时间，不针对某一款游戏写规则。游戏的存档布局千差万别，
// 这里做的是常见规律的归纳：认不出就老实放回「其他文件」，不硬凑成存档。
package saves

import (
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// File 是快照里的一个文件（相对路径用 / 分隔）。
type File struct {
	Name     string
	Size     int64
	Modified time.Time
	// Embedded 表示图片文件里附带了存档数据（比如柚子社把 KSD 存档接在 BMP 缩略图后面）。
	// 这种图片本身就是一格存档，不能因为扩展名是图片就滤掉。
	Embedded bool
	// ConfigOnly 表示这个文件其实只存了设置（比如 Easy Save 3 里只含音量的 SaveFile.es3）。
	ConfigOnly bool
}

// Slot 是一个存档位：游戏里能单独读、单独写的一份存档，可能由一到多个文件组成。
type Slot struct {
	Key     string   // 稳定的标识，用来缓存 AI 解读、回传恢复
	Label   string   // 给人看的名字，如「存档 3」「自动存档」
	Auto    bool     // 自动存档
	Files   []string // 相对路径
	Primary string   // 主要文件：优先拿它做摘要/AI 输入
	Size    int64
	Time    time.Time
}

// Layout 是一份快照整理后的样子。
type Layout struct {
	Slots []Slot
	Other []File // 配置、日志、缓存、分析数据等不在存档位里的文件
}

// ---- 噪音与候选 ----

var noiseExt = map[string]bool{
	".log": true, ".dmp": true, ".vdf": true, ".html": true, ".htm": true,
	".upipelinecache": true, ".ushaderprecache": true, ".lock": true,
	".png": true, ".jpg": true, ".jpeg": true, ".bmp": true, ".gif": true, ".webp": true, ".ico": true,
	// 柚子社（KiriKiri）引擎的配置文件，不是存档；同样的名字在别处也当配置处理。
	".cfu": true,
	".mp4": true, ".webm": true, ".mkv": true, ".mp3": true, ".wav": true, ".ogg": true, ".flac": true,
	".exe": true, ".dll": true, ".so": true, ".pak": true, ".assetbundle": true, ".nkcache": true,
	".hash": true, ".lss": true, ".js": true, ".css": true, ".map": true,
	".txt": true, ".cfg": true, ".conf": true, ".config": true, ".prefs": true, ".json5": true,
	// 腾讯游戏 SDK 的下载任务元数据（S3_...json.TXDownloadTask），不是存档。
	".txdownloadtask": true,
}

// 存档常用扩展名。没有扩展名的文件另有判断。
var saveExt = map[string]bool{
	".sav": true, ".save": true, ".dat": true, ".data": true, ".sl2": true, ".es3": true,
	".nvlsav": true, ".ksd": true, ".blj": true, ".ds": true, ".asd": true, ".msk": true,
	".slot": true, ".profile": true, ".fs": true, ".srm": true, ".state": true,
}

// 这些扩展名是普通数据/配置用的，只有名字或所在目录像存档时才当存档。
var plainExt = map[string]bool{
	".json": true, ".ini": true, ".xml": true, ".bin": true, ".yaml": true, ".yml": true, ".toml": true,
	".csv": true, ".db": true, ".sqlite": true, ".sqlite3": true, ".props": true, ".plist": true,
	// RPG Maker 的游戏数据/脚本归档；只有 SaveN.* 才是存档。
	".rvdata2": true, ".rvdata": true, ".rxdata": true, ".lsd": true,
	".rgss3a": true, ".rgss2a": true, ".rgssad": true,
}

// 明显不是存档的目录名（小写）。按子串匹配，cache、webcache 这些都能盖到。
func noiseDir(dir string) bool {
	d := strings.ToLower(dir)
	switch {
	case d == "config" || d == "configs" || d == "logs" || d == "log" || d == "crashes" || d == "crash":
		return true
	case strings.Contains(d, "crashreport"), strings.Contains(d, "analytic"), strings.Contains(d, "cache"):
		return true
	case strings.Contains(d, "mmkv"):
		return true
	case d == "cookies":
		return true
	case d == "collectedpsos", d == "gamelet", d == "killcams", d == "sdklogs", d == "sdkdata",
		d == "persistentdownloaddir", d == "download", d == "downloads", d == "upload", d == "uploads":
		return true
	case strings.Contains(d, "download"), strings.Contains(d, "voicevedio"):
		return true
	case d == "screenshots" || d == "screenshot" || d == "backup" || d == "backups" || d == "sync":
		return true
	}
	return false
}

// 名字里带这些词的，当配置/系统文件，不算存档位。
var noiseWords = []string{
	"config", "setting", "prefs", "preference", "option", "keybind", "inputmap", "graphics",
	"display", "resolution", "locale", "language", "steam_autocloud", "savecheck", "systemsave",
	"sysconfig", "usersettings", "hosts", "cookies",
	// 柚子社（KiriKiri）引擎的全局数据/锚点文件：CG 解锁、设置和场景状态，不是玩家存档位。
	"data_anchor", "datasu", "datasc",
	// 厂商/引擎的全局元数据、缓存或照片容器，不是玩家存档位。
	"cloudsavedata", "mmkv", "persist", "prdr",
	// AliceSoft 的系统/设置文件；妮姬 SDK 的触发/持久化数据；Unity WebView 的本地库。
	"afinfo", "afbgmmode", "commonsystemdata", "msgskip", "volume", "nksd_trigger", "library",
	// 动作游戏里的服装/外观解锁数据，不是可读档的存档位。
	"costume",
}

func noiseName(stem string) bool {
	s := strings.ToLower(stem)
	for _, w := range noiseWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// inNoiseDir 判断文件是不是在配置、日志、缓存、截图这类目录下面。
func inNoiseDir(name string) bool {
	parts := strings.Split(strings.ToLower(name), "/")
	for _, d := range parts[:len(parts)-1] {
		if noiseDir(d) {
			return true
		}
	}
	return false
}

// isNoise 判断一个文件是不是明显不该当存档的（配置、日志、缓存、截图、分析数据）。
func isNoise(f File) bool {
	if inNoiseDir(f.Name) {
		return true
	}
	name := strings.ToLower(f.Name)
	parts := strings.Split(name, "/")
	base := parts[len(parts)-1]
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if noiseExt[ext] || noiseName(stem) || noiseName(base) {
		return true
	}
	if strings.Contains(stem, "cache") || strings.Contains(stem, "download") || stem == "cfg" {
		return true
	}
	// 常见的系统/引擎文件。
	switch base {
	case "player.log", "player-prev.log", "steam_autocloud.vdf", "output_log.txt", "savecheck":
		return true
	}
	// 没有扩展名的 system 是引擎的全局系统数据，不是玩家存档位。
	if stem == "system" {
		return true
	}
	return false
}

// isCandidate 判断不是噪音的文件里，哪些像存档文件。不像的（游戏资源、数据缓存）也放回其他文件。
func isCandidate(f File) bool {
	name := strings.ToLower(f.Name)
	parts := strings.Split(name, "/")
	base := parts[len(parts)-1]
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	// RPG Maker 只认 fileN / SaveN；global、config、common 等 .rpgsave/.rmmzsave 不是玩家存档位。
	if rpgModernFile.MatchString(base) || rpgLegacyFile.MatchString(base) {
		return true
	}
	if rpgGlobalExt[ext] || rpgLegacyExt[ext] {
		return false
	}
	if saveExt[ext] {
		return true
	}
	if strings.Contains(stem, "save") || strings.Contains(base, "存档") || strings.Contains(base, "slot") {
		return true
	}
	// 没有扩展名的（[SAVE]xxx、SGTA50015、PRDR31… 这类）通常就是游戏的存档。
	if ext == "" {
		return true
	}
	// 在存档目录里的 json/ini/xml/bin 也认。
	for _, d := range parts[:len(parts)-1] {
		if strings.Contains(d, "save") {
			return true
		}
	}
	// 不认识的扩展名（.dontdeletethisdata 这种）多半是游戏自定义的存档格式。
	return !plainExt[ext] && !noiseExt[ext]
}

// autoName 判断名字（不含扩展名）像不像自动存档：按大小写、下划线、括号、字母和数字的交界拆词，
// 出现 auto/autosave/quick/continue 就算。auto-1、autosave2、[SAVE]AUTO、saveAuto、data_continue 都能认出来。
func autoName(stem string) bool {
	words := nameWords(stem)
	for i, w := range words {
		switch w {
		case "auto", "autosave", "quick", "quicksave", "autocontinue":
			return true
		case "continue":
			// 「继续游戏」那种自动存档一般就叫 continue，或者以它收尾（data_continue）。
			// 放在前面的 ContinueStory 这种普通名字不算。
			if i == len(words)-1 {
				return true
			}
		}
	}
	return false
}

// nameWords 把名字拆成小写词。camelCase（saveAuto、AutoSave）、括号、横线、空格和字母数字交界都算分隔，
// 这样不会把 automatic 之类的普通单词误认成 auto。
func nameWords(s string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range s {
		switch {
		case unicode.IsLetter(r):
			if unicode.IsUpper(r) && len(cur) > 0 {
				last := cur[len(cur)-1]
				if unicode.IsLower(last) || unicode.IsDigit(last) {
					flush()
				}
			}
			cur = append(cur, r)
		case unicode.IsDigit(r):
			if len(cur) > 0 && unicode.IsLetter(cur[len(cur)-1]) {
				flush()
			}
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return words
}

// 扁平/编号式文件名：<名字><编号>_<子编号>，名字必须以字母收尾（Avatar0_0、StreamData0_0）。
var patternA = regexp.MustCompile(`^(.+?\p{L})(\d+)_(\d+)$`)

// 存档按文件夹分：文件夹名是数字（1、02）或者 save1/slot2/record3/auto1 这种，一个文件夹就是一个存档位。
// 比如 TheCensorer 的 Records/1/Record.dat、Records/1/RecordTitle.dat 是同一个存档。
var slotDirRe = regexp.MustCompile(`^(?:(save|slot|record|profile|user|data|auto)[ _-]*)?(\d+)$`)

// 名字末尾的编号：<名字>_<编号> 或 <名字>-<编号> 或 <名字> <编号>。
var trailingNum = regexp.MustCompile(`^(.*?)[_\-\s](\d+)$`)
var digitsOnly = regexp.MustCompile(`^\d+$`)
var trailingDigits = regexp.MustCompile(`^(.*?)(\d+)$`)
var renpySuffix = regexp.MustCompile(`(?i)-lt\d+$`)

// 附属数据文件：Pixel Crushers 等存档系统把一格存档拆成主文件和 External Save Data_N。
// 这类文件不能单独算存档位，只能和同一秒写的主存档合并；没有主存档的就放进其他文件。
var sidecarRe = regexp.MustCompile(`(?i)^external[ _-]*save[ _-]*data(?:[ _-]*\d+)?$`)

// RPG Maker 的玩家存档文件：MV/MZ 是 fileN.rpgsave / fileN.rmmzsave（MZ 的 file0 是自动存档）；
// XP / VX / VX Ace / 2000 / 2003 是 SaveN.rxdata / rvdata / rvdata2 / lsd。
var (
	rpgModernFile = regexp.MustCompile(`(?i)^file(\d+)\.(rpgsave|rmmzsave)$`)
	rpgLegacyFile = regexp.MustCompile(`(?i)^save(\d+)\.(rvdata2|rvdata|rxdata|lsd)$`)
	rpgGlobalExt  = map[string]bool{".rpgsave": true, ".rmmzsave": true}
	rpgLegacyExt  = map[string]bool{".rvdata2": true, ".rvdata": true, ".rxdata": true, ".lsd": true}
)

// AI6WIN 的存档位：同一编号的 FLAGNNN、SaveDataNNN.dat、selNNN、thmNNN 是同一格存档。
// 编号 000 和 onemes.dat 是全局数据（已读文本、设置等），不是玩家存档位。
var (
	ai6WinFlag = regexp.MustCompile(`(?i)^flag(\d{3})$`)
	ai6WinData = regexp.MustCompile(`(?i)^savedata(\d{3})\.dat$`)
	ai6WinSel  = regexp.MustCompile(`(?i)^sel(\d{3})$`)
	ai6WinThm  = regexp.MustCompile(`(?i)^thm(\d{3})$`)
)

func ai6WinNumber(base string) (num, kind string, ok bool) {
	switch {
	case ai6WinFlag.MatchString(base):
		return ai6WinFlag.FindStringSubmatch(base)[1], "flag", true
	case ai6WinData.MatchString(base):
		return ai6WinData.FindStringSubmatch(base)[1], "savedata", true
	case ai6WinSel.MatchString(base):
		return ai6WinSel.FindStringSubmatch(base)[1], "sel", true
	case ai6WinThm.MatchString(base):
		return ai6WinThm.FindStringSubmatch(base)[1], "thm", true
	}
	return "", "", false
}

// isAI6WinLayout 看文件集合是不是 AI6WIN 的存档布局。只有同时出现带编号的
// FLAG 和 SaveData*.dat 才算，免得影响别的游戏。
func isAI6WinLayout(files []File) bool {
	flag, data := false, false
	for _, f := range files {
		base := path.Base(f.Name)
		if ai6WinFlag.MatchString(base) {
			flag = true
		}
		if ai6WinData.MatchString(base) {
			data = true
		}
	}
	return flag && data
}

// Analyze 把快照文件整理成存档位和其他文件。
func Analyze(files []File) Layout {
	var cands []File
	var other []File
	// Rockstar 的游戏档案目录（GTA V、RDR2 的 Profiles\<SteamID>\）里有个没有扩展名的 Player 文件，
	// 是玩家档案/配置，不是剧情存档。只在同目录有 cloudsavedata.dat 时按这个方式处理。
	rockstarProfile := map[string]bool{}
	for _, f := range files {
		if strings.EqualFold(path.Base(f.Name), "cloudsavedata.dat") {
			rockstarProfile[path.Dir(f.Name)] = true
		}
	}
	for _, f := range files {
		// 0 字节的文件是占位或残留（比如游戏里还没用到的空存档位只有一份空的标题文件），
		// 不能拿来证明「这里有一个存档」。
		if f.Size == 0 {
			continue
		}
		// 只存了设置的文件（如只含音量的 SaveFile.es3）不是存档位。
		if f.ConfigOnly {
			other = append(other, f)
			continue
		}
		if base := path.Base(f.Name); strings.EqualFold(base, "player") && path.Ext(base) == "" && rockstarProfile[path.Dir(f.Name)] {
			other = append(other, f)
			continue
		}
		// 图片里附带了存档数据（缩略图 + 存档尾巴）的，图片本身就是存档，不受图片扩展名影响。
		if f.Embedded && !inNoiseDir(f.Name) {
			cands = append(cands, f)
			continue
		}
		if isNoise(f) || !isCandidate(f) {
			other = append(other, f)
			continue
		}
		cands = append(cands, f)
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].Name < cands[j].Name })
	sort.Slice(other, func(i, j int) bool { return other[i].Name < other[j].Name })

	type group struct {
		key     string
		label   string
		auto    bool
		files   []File
		pattern string // "slot"、"stem"、"single"、"time"
	}
	groups := map[string]*group{}
	var order []string

	add := func(key, label string, auto bool, pattern string, f File) {
		g := groups[key]
		if g == nil {
			g = &group{key: key, label: label, auto: auto, pattern: pattern}
			groups[key] = g
			order = append(order, key)
		}
		g.files = append(g.files, f)
		if auto {
			g.auto = true
		}
	}
	used := map[string]bool{}
	baseParts := func(f File) (dir, stem, ext string) {
		i := strings.LastIndex(f.Name, "/")
		dir, base := "", f.Name
		if i >= 0 {
			dir, base = f.Name[:i+1], f.Name[i+1:]
		}
		ext = strings.ToLower(path.Ext(base))
		stem = base[:len(base)-len(path.Ext(base))]
		return dir, stem, ext
	}
	isAutoName := func(stem string) bool {
		return autoName(stem)
	}

	// 0) 文件在「数字命名的存档文件夹」里（Records/1/…、Saves/02/…、autosave/3/…）：一个文件夹为一个存档位。
	dirGroups := map[string][]File{}
	var dirOrder []string
	for _, f := range cands {
		dir, _, _ := baseParts(f)
		if dir == "" {
			continue
		}
		segs := strings.Split(strings.TrimSuffix(dir, "/"), "/")
		last := segs[len(segs)-1]
		if slotDirRe.MatchString(strings.ToLower(last)) {
			if _, ok := dirGroups[dir]; !ok {
				dirOrder = append(dirOrder, dir)
			}
			dirGroups[dir] = append(dirGroups[dir], f)
		}
	}
	for _, dir := range dirOrder {
		fs := dirGroups[dir]
		segs := strings.Split(strings.TrimSuffix(dir, "/"), "/")
		m := slotDirRe.FindStringSubmatch(strings.ToLower(segs[len(segs)-1]))
		auto := m[1] == "auto"
		label := "存档 " + m[2]
		if auto {
			label = "自动存档 " + m[2]
		}
		key := "dir:" + strings.ToLower(dir)
		for _, f := range fs {
			_, stem, _ := baseParts(f)
			add(key, label, auto || isAutoName(stem), "dir", f)
			used[f.Name] = true
		}
	}

	// 0.5) 图片里附带了存档数据（比如柚子社的 BMP 缩略图 + KSD 存档）：一张图片就是一个存档位。
	// 这种文件的扩展名是图片，但名字往往也带编号，不能按「同编号合并」处理。
	for _, f := range cands {
		if !f.Embedded || used[f.Name] {
			continue
		}
		_, stem, _ := baseParts(f)
		key := "file:" + strings.ToLower(f.Name)
		add(key, "", isAutoName(stem), "single", f)
		used[f.Name] = true
	}

	// 0.4) RPG Maker 的玩家存档位：一个 fileN / SaveN 就是一格，不能和同秒的 global/config/common 合并，
	// 也不能被自动存档环规则误判（玩家填满 10 格以上后很容易出现回卷）。
	for _, f := range cands {
		if used[f.Name] {
			continue
		}
		base := path.Base(f.Name)
		if m := rpgModernFile.FindStringSubmatch(base); m != nil {
			n, _ := strconv.Atoi(m[1])
			auto := n == 0
			label := "存档 " + strconv.Itoa(n)
			if auto {
				label = "自动存档 0"
			}
			add("rpg:"+strings.ToLower(f.Name), label, auto, "rpg", f)
			used[f.Name] = true
			continue
		}
		if m := rpgLegacyFile.FindStringSubmatch(base); m != nil {
			n, _ := strconv.Atoi(m[1])
			add("rpg:"+strings.ToLower(f.Name), "存档 "+strconv.Itoa(n), false, "rpg", f)
			used[f.Name] = true
		}
	}

	// 0.5) AI6WIN：按共有编号把 FLAG / SaveData / sel / thm 合成一个存档位。
	// 000 是全局数据；sel 只有 8 字节、SaveData 只有 4 字节的是没用的空位，
	// 和全局文件一起放回「其他文件」，不单独算一格。
	if isAI6WinLayout(cands) {
		type ai6Group struct {
			files    []File
			hasSaves bool
		}
		groups := map[string]*ai6Group{}
		var keys []string
		for _, f := range cands {
			if used[f.Name] {
				continue
			}
			num, kind, ok := ai6WinNumber(path.Base(f.Name))
			if !ok {
				continue
			}
			key := path.Dir(f.Name) + "\x00" + num
			g := groups[key]
			if g == nil {
				g = &ai6Group{}
				groups[key] = g
				keys = append(keys, key)
			}
			g.files = append(g.files, f)
			if (kind == "sel" && f.Size > 8) || (kind == "savedata" && f.Size > 4) {
				g.hasSaves = true
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			g := groups[key]
			parts := strings.SplitN(key, "\x00", 2)
			dir, num := parts[0], parts[1]
			n, _ := strconv.Atoi(num)
			if n == 0 || !g.hasSaves {
				for _, f := range g.files {
					other = append(other, f)
					used[f.Name] = true
				}
				continue
			}
			label := "存档 " + strconv.Itoa(n)
			for _, f := range g.files {
				add("ai6win:"+dir+":"+num, label, false, "ai6win", f)
				used[f.Name] = true
			}
		}
		for _, f := range cands {
			if used[f.Name] {
				continue
			}
			if strings.EqualFold(path.Base(f.Name), "onemes.dat") {
				other = append(other, f)
				used[f.Name] = true
			}
		}
		sort.Slice(other, func(i, j int) bool { return other[i].Name < other[j].Name })
	}

	// 0.6) 主存档 + 附属文件的配对：同目录、同一秒修改的主存档和 External Save Data_N
	// 合成一个存档位；找不到主存档的孤儿附属文件放回其他文件，不能单独当一格存档。
	mains := map[string][]File{}
	sidecars := map[string][]File{}
	secKey := func(f File) string {
		dir, _, _ := baseParts(f)
		return dir + "\x00" + strconv.FormatInt(f.Modified.Unix(), 10)
	}
	for _, f := range cands {
		if used[f.Name] {
			continue
		}
		_, stem, _ := baseParts(f)
		if sidecarRe.MatchString(stem) {
			sidecars[secKey(f)] = append(sidecars[secKey(f)], f)
		} else {
			mains[secKey(f)] = append(mains[secKey(f)], f)
		}
	}
	var orphans []File
	for key, side := range sidecars {
		main := mains[key]
		if len(main) == 0 {
			for _, f := range side {
				orphans = append(orphans, f)
				used[f.Name] = true
			}
			continue
		}
		auto := false
		for _, f := range append(append([]File{}, main...), side...) {
			_, stem, _ := baseParts(f)
			if isAutoName(stem) {
				auto = true
			}
		}
		// 组名按主存档起，不能拿附属文件名（External Save Data_2 → 存档 2）。
		label := labelFromFile(pickPrimary(main), main, auto)
		for _, f := range main {
			add("pair:"+key, label, auto, "pair", f)
			used[f.Name] = true
		}
		for _, f := range side {
			add("pair:"+key, label, auto, "pair", f)
			used[f.Name] = true
		}
	}

	// 1) <名字><存档号>_<子号>.<扩展名>：同一个存档号的文件归为一个存档位。
	slotNums := map[string][]File{}
	for _, f := range cands {
		if used[f.Name] {
			continue
		}
		_, stem, _ := baseParts(f)
		if m := patternA.FindStringSubmatch(stem); m != nil {
			slotNums[m[2]] = append(slotNums[m[2]], f)
		}
	}
	slotKeys := make([]string, 0, len(slotNums))
	for k := range slotNums {
		slotKeys = append(slotKeys, k)
	}
	sort.Strings(slotKeys)
	for _, slot := range slotKeys {
		fs := slotNums[slot]
		// 只有一个文件的别按编号合并，可能是带 `_1` 的普通文件；交给后面的规则。
		if len(fs) < 2 {
			continue
		}
		auto := false
		for _, f := range fs {
			_, stem, _ := baseParts(f)
			if isAutoName(stem) {
				auto = true
			}
		}
		label := "存档 " + slot
		if auto {
			label = "自动存档 " + slot
		}
		key := "slot:" + slot
		for _, f := range fs {
			add(key, label, auto, "slot", f)
			used[f.Name] = true
		}
	}

	// 2) 同目录同一个名字、扩展名不同的，合成一个存档位。
	stemGroups := map[string][]File{}
	var stemOrder []string
	for _, f := range cands {
		if used[f.Name] {
			continue
		}
		dir, stem, _ := baseParts(f)
		key := "stem:" + dir + strings.ToLower(stem)
		if _, ok := stemGroups[key]; !ok {
			stemOrder = append(stemOrder, key)
		}
		stemGroups[key] = append(stemGroups[key], f)
	}
	for _, key := range stemOrder {
		fs := stemGroups[key]
		if len(fs) < 2 {
			continue
		}
		for _, f := range fs {
			_, stem, _ := baseParts(f)
			add(key, "", isAutoName(stem), "stem", f)
			used[f.Name] = true
		}
	}

	// 3) 文件名是编号（0.sav）或末尾带编号（…_27.sav）的，一个文件就是一个存档位。
	for _, f := range cands {
		if used[f.Name] {
			continue
		}
		_, stem, _ := baseParts(f)
		clean := renpySuffix.ReplaceAllString(stem, "")
		if digitsOnly.MatchString(clean) || trailingNum.MatchString(clean) {
			auto := isAutoName(stem)
			key := "file:" + strings.ToLower(f.Name)
			add(key, "", auto, "single", f)
			used[f.Name] = true
		}
	}

	// 4) 剩下的：同目录、同一秒内改动、同为自动/手动的一组（比如 savedata.ini + inventory.sav）。
	for _, f := range cands {
		if used[f.Name] {
			continue
		}
		dir, stem, _ := baseParts(f)
		auto := isAutoName(stem)
		key := "time:" + dir + strconv.FormatInt(f.Modified.Truncate(time.Second).Unix(), 10) + ":false"
		// 同目录的自动存档文件常常拆成两个、改名时还会差几秒（Atelier 的 autosave.ini +
		// inventory_auto.sav 相差 18 秒），没编号的自动存档按目录并成一个自动存档位。
		if auto {
			key = "auto:" + dir
		}
		add(key, "", auto, "time", f)
		used[f.Name] = true
	}

	// 把 group 变成 Slot。
	var slots []Slot
	for _, k := range order {
		g := groups[k]
		if len(g.files) == 0 {
			continue
		}
		// 单个文件的 group 才能按文件名重新起名；多文件优先用组名。
		primary := pickPrimary(g.files)
		label := g.label
		if label == "" {
			label = labelFromFile(primary, g.files, g.auto)
		}
		slot := Slot{Key: g.key, Label: label, Auto: g.auto, Primary: primary.Name}
		for _, f := range g.files {
			slot.Files = append(slot.Files, f.Name)
			slot.Size += f.Size
			if f.Modified.After(slot.Time) {
				slot.Time = f.Modified
			}
		}
		sort.Strings(slot.Files)
		slots = append(slots, slot)
	}

	markAutoRings(slots, cands)

	// 标签去重：撞名了就用主文件名。
	seen := map[string]int{}
	for i := range slots {
		seen[strings.ToLower(slots[i].Label)]++
	}
	for i := range slots {
		if seen[strings.ToLower(slots[i].Label)] > 1 {
			_, stem, _ := baseParts(File{Name: slots[i].Primary})
			slots[i].Label = stem
		}
	}

	sort.SliceStable(slots, func(i, j int) bool { return lessLabel(slots[i].Label, slots[j].Label) })
	if len(orphans) > 0 {
		other = append(other, orphans...)
		sort.Slice(other, func(i, j int) bool { return other[i].Name < other[j].Name })
	}
	return Layout{Slots: slots, Other: other}
}

// numberedSlot 是纯数字/前缀+数字的单文件存档位，用来找自动存档的环形缓冲。
type numberedSlot struct {
	idx int
	num int
	at  time.Time
}

// markAutoRings 找「循环自动存档」：同一个目录里、名字是同一前缀加编号的单文件存档位，
// 如果一段连续编号都存在，而且按修改时间从旧到新正好是这个编号区间的循环旋转（发生过回卷，
// 比如 30..59 的写入顺序是 50..59 再回到 30..49），那它就是一个环形自动存档缓冲，不是玩家的手动存档位。
// 光凭「连续编号」不够（玩家也可能连续存好几格），必须看到回卷才认定。
func markAutoRings(slots []Slot, files []File) {
	byName := make(map[string]File, len(files))
	for _, f := range files {
		byName[f.Name] = f
	}
	groups := map[string][]numberedSlot{}
	for i := range slots {
		s := &slots[i]
		if len(s.Files) != 1 || s.Auto || strings.HasPrefix(s.Key, "rpg:") {
			continue
		}
		f, ok := byName[s.Files[0]]
		if !ok {
			continue
		}
		ext := path.Ext(f.Name)
		stem := strings.TrimSuffix(path.Base(f.Name), ext)
		m := trailingDigits.FindStringSubmatch(stem)
		if m == nil {
			continue
		}
		num, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		key := strings.ToLower(path.Dir(f.Name) + "\x00" + m[1] + "\x00" + ext)
		groups[key] = append(groups[key], numberedSlot{idx: i, num: num, at: s.Time})
	}
	for _, items := range groups {
		sort.Slice(items, func(i, j int) bool { return items[i].num < items[j].num })
		start := 0
		for i := 1; i <= len(items); i++ {
			if i < len(items) && items[i].num == items[i-1].num+1 {
				continue
			}
			run := items[start:i]
			start = i
			ring := ringSuffix(run)
			if ring == nil {
				continue
			}
			for _, it := range ring {
				slots[it.idx].Auto = true
				slots[it.idx].Label = "自动存档 " + strconv.Itoa(it.num)
			}
		}
	}
}

// autoRingMin 是自动存档环至少要有多少个连续编号才认定。太小容易把玩家连续存的几格当成自动存档。
const autoRingMin = 10

// ringSuffix 在一段连续编号里找最长的、发生过回卷的末尾子段。自动存档环常常紧挨着手动存档位
// （比如手动 27..29 后面跟着自动 30..59），两者连成一个连续区间，所以要从后往前找环形的那一段。
func ringSuffix(run []numberedSlot) []numberedSlot {
	for start := 0; start+autoRingMin <= len(run); start++ {
		if ringWrapped(run[start:]) {
			return run[start:]
		}
	}
	return nil
}

// ringWrapped 判断一段连续编号的存档位，按修改时间排序后是不是发生过回卷。
func ringWrapped(run []numberedSlot) bool {
	n := len(run)
	if n < autoRingMin {
		return false
	}
	lo := run[0].num
	seq := slices.Clone(run)
	sort.SliceStable(seq, func(i, j int) bool { return seq[i].at.Before(seq[j].at) })
	// 最旧的还是 lo，说明还没写满一圈，不能确定是环形自动存档。
	if seq[0].num == lo {
		return false
	}
	at := -1
	for i := range seq {
		if seq[i].num == lo {
			at = i
			break
		}
	}
	if at < 0 {
		return false
	}
	for j := 0; j < n; j++ {
		if seq[(at+j)%n].num != lo+j {
			return false
		}
	}
	return true
}

// pickPrimary 在一个存档位的文件里挑主要文件：优先名字里有 info、save、player、profile 的。
func pickPrimary(files []File) File {
	best := files[0]
	bestScore := primaryScore(best.Name)
	for _, f := range files[1:] {
		s := primaryScore(f.Name)
		if s > bestScore || s == bestScore && f.Name < best.Name {
			best, bestScore = f, s
		}
	}
	return best
}

func primaryScore(name string) int {
	b := strings.ToLower(path.Base(name))
	stem := strings.TrimSuffix(b, path.Ext(b))
	score := 0
	switch {
	case strings.Contains(stem, "info"):
		score += 100
	case strings.Contains(stem, "save") || strings.Contains(stem, "profile"):
		score += 60
	case strings.Contains(stem, "player"):
		score += 50
	case strings.Contains(stem, "data"):
		score += 30
	}
	switch {
	case strings.Contains(stem, "config"), strings.Contains(stem, "setting"):
		score -= 100
	case sidecarRe.MatchString(stem):
		score -= 200 // 附属文件只跟着主存档走，不能当主文件
	}
	return score
}

// labelFromFile 给没有组名的存档位起个名字。
func labelFromFile(primary File, files []File, auto bool) string {
	stem := strings.TrimSuffix(path.Base(primary.Name), path.Ext(primary.Name))
	// Ren'Py 的 -LT1 后缀去掉，auto-1-LT1 → auto-1。
	stem2 := renpySuffix.ReplaceAllString(stem, "")
	// [SAVE]<uuid> 这种：用一小段编号区分，比整串 UUID 好认。
	if strings.HasPrefix(strings.ToUpper(stem), "[SAVE]") {
		rest := []rune(stem[len("[SAVE]"):])
		if auto {
			return "自动存档"
		}
		if len(rest) > 8 {
			rest = rest[:8]
		}
		if len(rest) > 0 {
			return "存档 " + string(rest)
		}
		return "存档"
	}
	if m := trailingNum.FindStringSubmatch(stem2); m != nil {
		label := "存档 " + m[2]
		if auto {
			label = "自动存档 " + m[2]
		}
		return label
	}
	if digitsOnly.MatchString(stem2) {
		if auto {
			return "自动存档 " + stem2
		}
		return "存档 " + stem2
	}
	// auto-1 / autosave2 这种：取 auto 后面的数字。
	if auto {
		if m := regexp.MustCompile(`(?i)auto\s*[_-]?(\d+)`).FindStringSubmatch(stem2); m != nil {
			return "自动存档 " + m[1]
		}
		return "自动存档"
	}
	if len([]rune(stem2)) > 24 {
		stem2 = string([]rune(stem2)[:24]) + "…"
	}
	return stem2
}

// lessLabel 把「存档 2」排在「存档 10」前面：同前缀的数字按大小比。
func lessLabel(a, b string) bool {
	pa, na := splitLabel(a)
	pb, nb := splitLabel(b)
	if pa == pb && na >= 0 && nb >= 0 {
		return na < nb
	}
	// 带数字的排在没数字的前面。
	if (na >= 0) != (nb >= 0) {
		return na >= 0
	}
	return a < b
}

func splitLabel(s string) (string, int) {
	if i := strings.LastIndex(s, " "); i >= 0 {
		if n, err := strconv.Atoi(s[i+1:]); err == nil {
			return s[:i], n
		}
	}
	return s, -1
}
