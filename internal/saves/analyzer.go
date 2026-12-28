package saves

import (
	"path"
	"sort"
	"strings"
)

// group 是分析过程中按规则归好的一组文件，最终变成一个存档位。
type group struct {
	key   string
	label string
	auto  bool
	files []File
}

// analyzer 保存一次 Analyze 的中间状态。各条规则按顺序认领候选文件：
// 越靠前的规则越具体，后面没被认领的文件继续传给下一条规则。
type analyzer struct {
	cands  []File
	other  []File
	used   map[string]bool
	groups map[string]*group
	order  []string
}

// newAnalyzer 先按噪音、空占位和候选规则过滤一遍快照文件。
func newAnalyzer(files []File) *analyzer {
	a := &analyzer{used: map[string]bool{}, groups: map[string]*group{}}
	// Rockstar 的游戏档案目录（GTA V、RDR2 的 Profiles\<SteamID>\）里有个没有扩展名的 Player 文件，
	// 是玩家档案/配置，不是剧情存档。只在同目录有 cloudsavedata.dat 时按这个方式处理。
	rockstarProfile := map[string]bool{}
	for _, f := range files {
		if strings.EqualFold(path.Base(f.Name), "cloudsavedata.dat") {
			rockstarProfile[path.Dir(f.Name)] = true
		}
	}
	for _, f := range files {
		base := path.Base(f.Name)
		switch {
		// 0 字节的文件是占位或残留（比如游戏里还没用到的空存档位只有一份空的标题文件），
		// 不能拿来证明「这里有一个存档」。
		case f.Size == 0:
			continue
		// 只存了设置的文件（如只含音量的 SaveFile.es3）不是存档位。
		case f.ConfigOnly:
			a.other = append(a.other, f)
		case strings.EqualFold(base, "player") && path.Ext(base) == "" && rockstarProfile[path.Dir(f.Name)]:
			a.other = append(a.other, f)
		// 图片里附带了存档数据（缩略图 + 存档尾巴）的，图片本身就是存档，不受图片扩展名影响。
		case f.Embedded && !inNoiseDir(f.Name):
			a.cands = append(a.cands, f)
		case isNoise(f) || !isCandidate(f):
			a.other = append(a.other, f)
		default:
			a.cands = append(a.cands, f)
		}
	}
	sort.Slice(a.cands, func(i, j int) bool { return a.cands[i].Name < a.cands[j].Name })
	return a
}

// fileSlotKey 是单文件存档位的稳定 key。
func fileSlotKey(f File) string {
	return "file:" + strings.ToLower(f.Name)
}

// add 把一个文件归进某个存档位分组，并标记为已被认领。
func (a *analyzer) add(key, label string, auto bool, f File) {
	g := a.groups[key]
	if g == nil {
		g = &group{key: key, label: label, auto: auto}
		a.groups[key] = g
		a.order = append(a.order, key)
	}
	g.files = append(g.files, f)
	if auto {
		g.auto = true
	}
	a.used[f.Name] = true
}

// putOther 把文件放回「其他文件」，后面的规则不再看它。
func (a *analyzer) putOther(files ...File) {
	for _, f := range files {
		a.other = append(a.other, f)
		a.used[f.Name] = true
	}
}

// fileParts 拆出相对路径的目录（带尾 /）、去掉扩展名的文件名和扩展名。
func fileParts(f File) (dir, stem, ext string) {
	i := strings.LastIndex(f.Name, "/")
	dir, base := "", f.Name
	if i >= 0 {
		dir, base = f.Name[:i+1], f.Name[i+1:]
	}
	ext = strings.ToLower(path.Ext(base))
	stem = base[:len(base)-len(path.Ext(base))]
	return dir, stem, ext
}
