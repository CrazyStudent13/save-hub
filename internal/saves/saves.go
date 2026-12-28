// Package saves 把一份快照里的文件整理成「游戏里的存档」：哪些文件是一个存档位，哪些只是配置、日志、缓存。
//
// 只看文件名、路径和修改时间，不针对某一款游戏写规则。游戏的存档布局千差万别，
// 这里做的是常见规律的归纳：认不出就老实放回「其他文件」，不硬凑成存档。
package saves

import (
	"sort"
	"strings"
	"time"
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

// Analyze 把快照文件整理成存档位和其他文件。
func Analyze(files []File) Layout {
	a := newAnalyzer(files)
	for _, rule := range layoutRules {
		rule(a)
	}
	a.sortOther()
	slots := a.buildSlots()
	markAutoRings(slots, a.cands)
	dedupeLabels(slots)
	sort.SliceStable(slots, func(i, j int) bool { return lessLabel(slots[i].Label, slots[j].Label) })
	return Layout{Slots: slots, Other: a.other}
}

func (a *analyzer) buildSlots() []Slot {
	var slots []Slot
	for _, k := range a.order {
		g := a.groups[k]
		if len(g.files) == 0 {
			continue
		}
		// 有组名用组名，没有就按主文件起名。
		primary := pickPrimary(g.files)
		label := g.label
		if label == "" {
			label = labelFromFile(primary, g.auto)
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
	return slots
}

func (a *analyzer) sortOther() {
	sort.Slice(a.other, func(i, j int) bool { return a.other[i].Name < a.other[j].Name })
}

// dedupeLabels 先给撞名的位置用主文件名，主文件名也撞名时（同一款游戏有多个
// 存档目录，里面放着同名文件）再带上所在目录名。
func dedupeLabels(slots []Slot) {
	seen := map[string]int{}
	for i := range slots {
		seen[strings.ToLower(slots[i].Label)]++
	}
	for i := range slots {
		if seen[strings.ToLower(slots[i].Label)] > 1 {
			_, stem, _ := fileParts(File{Name: slots[i].Primary})
			slots[i].Label = stem
		}
	}
	seen = map[string]int{}
	for i := range slots {
		seen[strings.ToLower(slots[i].Label)]++
	}
	for i := range slots {
		if seen[strings.ToLower(slots[i].Label)] <= 1 {
			continue
		}
		dir, _, _ := fileParts(File{Name: slots[i].Primary})
		dir = strings.TrimSuffix(dir, "/")
		if dir != "" {
			slots[i].Label += "（" + dir + "）"
		}
	}
}
