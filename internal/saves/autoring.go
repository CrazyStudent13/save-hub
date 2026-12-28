package saves

import (
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// numberedSlot 是带编号的一个存档位，用来找自动存档的编号分区和环形缓冲。
type numberedSlot struct {
	idx int
	num int
	at  time.Time
}

// markAutoRings 找自动存档位：同一个目录里、名字是同一前缀加编号的存档位
// （多文件存档位按主文件算），有两种情况按自动存档处理：
//  1. 一段连续编号按修改时间顺序写入并发生过回卷（环形自动存档缓冲）；
//  2. 高编号连续段与低编号手动存档之间有明显断档，且写入顺序是连续的编号循环。
//     游戏常把自动存档单独安排在高编号区（比如手动 1..80、自动 81..85），
//     有时还没写满一圈，所以不能只靠回卷判断。
func markAutoRings(slots []Slot, files []File) {
	byName := make(map[string]File, len(files))
	for _, f := range files {
		byName[f.Name] = f
	}
	groups := map[string][]numberedSlot{}
	for i := range slots {
		s := &slots[i]
		if s.Auto || strings.HasPrefix(s.Key, "rpg:") || strings.HasPrefix(s.Key, "ai6win:") {
			continue
		}
		// 一个存档位可能是 .gd + .rst 这种同编号多文件，用主文件判断编号和前缀。
		f, ok := byName[s.Primary]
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
		mark := func(it numberedSlot) {
			slots[it.idx].Auto = true
			slots[it.idx].Label = "自动存档 " + strconv.Itoa(it.num)
		}
		start := 0
		prevMax := -1
		for i := 1; i <= len(items); i++ {
			if i < len(items) && items[i].num == items[i-1].num+1 {
				continue
			}
			run := items[start:i]
			start = i
			if ring := ringSuffix(run); ring != nil {
				for _, it := range ring {
					mark(it)
				}
			} else if prevMax >= 0 && run[0].num-prevMax >= autoBlockGap &&
				len(run) >= autoBlockMin && ringOrdered(run) {
				for _, it := range run {
					mark(it)
				}
			}
			prevMax = run[len(run)-1].num
		}
	}
}

// autoRingMin 是自动存档环至少要有多少个连续编号才认定。太小容易把玩家连续存的几格当成
// 自动存档；自动环常见 5~30 格，并且仍要求写入回卷。
const autoRingMin = 5

// autoBlockGap 是手动编号和独立高编号段之间至少差多少号，才把高编号段当成自动存档区。
// 比如手动存档编到 16、自动存档从 81 开始，中间空了 64 个号。
const autoBlockGap = 20

// autoBlockMin 是独立高编号段至少要有多少格，避免一个编号跳得很远的手动存档被误判。
const autoBlockMin = 3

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

// ringOrdered 判断一段连续编号的存档位，按修改时间从旧到新是不是连续编号的循环排列。
// 升序（81,82,83）和降序（83,82,81）都算，发生回卷时可以从中间某格开始。
func ringOrdered(run []numberedSlot) bool {
	if len(run) < 2 {
		return false
	}
	seq := slices.Clone(run)
	sort.SliceStable(seq, func(i, j int) bool { return seq[i].at.Before(seq[j].at) })
	return cycle(seq, run[0].num, 1) || cycle(seq, run[len(run)-1].num, -1)
}

func cycle(seq []numberedSlot, start, step int) bool {
	at := -1
	for i := range seq {
		if seq[i].num == start {
			at = i
			break
		}
	}
	if at < 0 {
		return false
	}
	for j := range seq {
		if seq[(at+j)%len(seq)].num != start+step*j {
			return false
		}
	}
	return true
}

// ringWrapped 判断一段连续编号的存档位，按修改时间排序后是不是发生过回卷。
func ringWrapped(run []numberedSlot) bool {
	n := len(run)
	if n < autoRingMin {
		return false
	}
	lo, hi := run[0].num, run[n-1].num
	seq := slices.Clone(run)
	sort.SliceStable(seq, func(i, j int) bool { return seq[i].at.Before(seq[j].at) })
	// 最旧的正好在升序或降序的起点，说明还没写满一圈，不能确定是环形自动存档。
	if seq[0].num == lo || seq[0].num == hi {
		return false
	}
	return ringOrdered(run)
}
