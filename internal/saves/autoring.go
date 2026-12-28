package saves

import (
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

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
