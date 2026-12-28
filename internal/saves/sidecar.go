package saves

import (
	"regexp"
	"strconv"
)

// 附属数据文件：Pixel Crushers 等存档系统把一格存档拆成主文件和 External Save Data_N。
// 这类文件不能单独算存档位，只能和同一秒写的主存档合并；没有主存档的就放进其他文件。
var sidecarRe = regexp.MustCompile(`(?i)^external[ _-]*save[ _-]*data(?:[ _-]*\d+)?$`)

// ruleSidecars 配对主存档和附属文件：同目录、同一秒修改的主存档和 External Save Data_N
// 合成一个存档位；找不到主存档的孤儿附属文件放回其他文件，不能单独当一格存档。
func ruleSidecars(a *analyzer) {
	mains := map[string][]File{}
	sidecars := map[string][]File{}
	secKey := func(f File) string {
		dir, _, _ := fileParts(f)
		return dir + "\x00" + strconv.FormatInt(f.Modified.Unix(), 10)
	}
	for _, f := range a.cands {
		if a.used[f.Name] {
			continue
		}
		_, stem, _ := fileParts(f)
		if sidecarRe.MatchString(stem) {
			sidecars[secKey(f)] = append(sidecars[secKey(f)], f)
		} else {
			mains[secKey(f)] = append(mains[secKey(f)], f)
		}
	}
	for key, side := range sidecars {
		main := mains[key]
		if len(main) == 0 {
			a.putOther(side...)
			continue
		}
		auto := anyAuto(main) || anyAuto(side)
		// 组名按主存档起，不能拿附属文件名（External Save Data_2 → 存档 2）。
		label := labelFromFile(pickPrimary(main), auto)
		for _, f := range append(main, side...) {
			a.add("pair:"+key, label, auto, f)
		}
	}
}
