package saves

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// layoutRules 是存档位归组规则，按顺序执行：越靠前的规则越具体，先认领文件；
// 后面的规则只处理前面没认领的文件。新增引擎或布局时加一条规则再登记到这里。
var layoutRules = []func(*analyzer){
	ruleSlotDirs,
	ruleEmbeddedImages,
	ruleRPGMaker,
	ruleAI6Win,
	ruleWolfRPG,
	ruleSidecars,
	ruleNumberedGroups,
	ruleSameStem,
	ruleSaveNumbered,
	ruleTrailingNumbers,
	ruleTimeGroups,
}

// ruleSlotDirs 处理文件在「数字命名的存档文件夹」里的情况（Records/1/…、Saves/02/…、
// autosave/3/…）：一个文件夹为一个存档位。比如 TheCensorer 的 Records/1/Record.dat、
// Records/1/RecordTitle.dat 是同一个存档。
func ruleSlotDirs(a *analyzer) {
	dirGroups := map[string][]File{}
	var dirOrder []string
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		dir, _, _ := fileParts(f)
		if dir == "" {
			continue
		}
		segs := strings.Split(strings.TrimSuffix(dir, "/"), "/")
		last := strings.ToLower(segs[len(segs)-1])
		// 一长串纯数字通常是 SteamID 之类的用户目录，不是存档位编号。
		m := slotDirRe.FindStringSubmatch(last)
		if m == nil || digitsOnly.MatchString(last) && len(last) > 4 {
			continue
		}
		if _, ok := dirGroups[dir]; !ok {
			dirOrder = append(dirOrder, dir)
		}
		dirGroups[dir] = append(dirGroups[dir], f)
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
		auto = auto || anyAuto(fs)
		key := "dir:" + strings.ToLower(dir)
		for _, f := range fs {
			a.add(key, label, auto, f)
		}
	}
}

// ruleEmbeddedImages 处理图片里附带存档数据的情况（比如柚子社的 BMP 缩略图 + KSD 存档）：
// 一张图片就是一个存档位。这种文件的扩展名是图片，但名字往往也带编号，不能按「同编号合并」处理。
func ruleEmbeddedImages(a *analyzer) {
	for _, f := range a.cands {
		if !f.Embedded || a.used[f.Name] {
			continue
		}
		_, stem, _ := fileParts(f)
		a.add(fileSlotKey(f), "", autoName(stem), f)
	}
}

// ruleNumberedGroups 处理 <名字><存档号>_<子号>.<扩展名>：同一个存档号的文件归为一个存档位。
func ruleNumberedGroups(a *analyzer) {
	slotNums := map[string][]File{}
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		_, stem, _ := fileParts(f)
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
		auto := anyAuto(fs)
		label := "存档 " + slot
		if auto {
			label = "自动存档 " + slot
		}
		key := "slot:" + slot
		for _, f := range fs {
			a.add(key, label, auto, f)
		}
	}
}

// ruleSameStem 把同目录同一个名字、扩展名不同的文件合成一个存档位。
func ruleSameStem(a *analyzer) {
	stemGroups := map[string][]File{}
	var stemOrder []string
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		dir, stem, _ := fileParts(f)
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
		auto := anyAuto(fs)
		for _, f := range fs {
			a.add(key, "", auto, f)
		}
	}
}

// ruleSaveNumbered 处理名字以 save / 存档 收尾再直接跟编号的存档（PlayerSave1.bin、
// Save01.sav、AutoSave2.sav）：一个文件就是一格，按编号命名，避免同秒写入被并成一格。
// 编号前的词带 auto / quick 的算自动存档。
func ruleSaveNumbered(a *analyzer) {
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		_, stem, _ := fileParts(f)
		m := numberedSave.FindStringSubmatch(stem)
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		auto := autoName(m[1])
		label := "存档 " + strconv.Itoa(n)
		if auto {
			label = "自动存档 " + strconv.Itoa(n)
		}
		a.add(fileSlotKey(f), label, auto, f)
	}
}

// ruleTrailingNumbers 处理文件名是编号（0.sav）或末尾带编号（…_27.sav）的文件：
// 一个文件就是一个存档位。
func ruleTrailingNumbers(a *analyzer) {
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		_, stem, _ := fileParts(f)
		clean := renpySuffix.ReplaceAllString(stem, "")
		if digitsOnly.MatchString(clean) || trailingNum.MatchString(clean) {
			a.add(fileSlotKey(f), "", autoName(stem), f)
		}
	}
}

// ruleTimeGroups 处理剩下的文件：同目录、同一秒内改动、同为自动/手动的一组
// （比如 savedata.ini + inventory.sav）。
func ruleTimeGroups(a *analyzer) {
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		dir, stem, _ := fileParts(f)
		auto := autoName(stem)
		key := "time:" + dir + strconv.FormatInt(f.Modified.Truncate(time.Second).Unix(), 10) + ":false"
		// 同目录的自动存档文件常常拆成两个、改名时还会差几秒（Atelier 的 autosave.ini +
		// inventory_auto.sav 相差 18 秒），没编号的自动存档按目录并成一个自动存档位。
		if auto {
			key = "auto:" + dir
		}
		a.add(key, "", auto, f)
	}
}
