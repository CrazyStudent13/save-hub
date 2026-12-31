//go:build windows

package scan

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// DirGuess 是一次盘符扫描找到的一个目录：Key 是规范化的目录名，Path 是完整路径。
// Exes 是目录顶层的 exe 名（去掉扩展名、小写），用来按主程序名猜安装目录。
type DirGuess struct {
	Key  string
	Path string
	Exes []string
}

// guessSkip 是盘符顶层不往里看的目录：系统自带的，里面不会有游戏。
var guessSkip = map[string]bool{
	"windows":                   true,
	"programdata":               true,
	"$recycle.bin":              true,
	"system volume information": true,
	"recovery":                  true,
	"perflogs":                  true,
}

// 找目录的边界：三层深、一层最多两千个条目、总共最多三万个目录。
const (
	guessDepth       = 3
	maxEntriesPerDir = 2000
	maxGuessDirs     = 30000
)

// GuessDirs 把各个固定磁盘的前三层目录都列出来，给图标提取按名字找安装目录用。
// 只列目录名，不读里面的文件；跳过系统目录和条目特别多的目录，总量设了上限。
func GuessDirs() []DirGuess {
	var out []DirGuess
	index := map[string]int{}
	add := func(p string) {
		key := strings.ToLower(p)
		if _, ok := index[key]; ok {
			return
		}
		index[key] = len(out)
		out = append(out, DirGuess{Key: normName(filepath.Base(p)), Path: p})
	}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if len(out) >= maxGuessDirs {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		if len(entries) > maxEntriesPerDir {
			return // 一层里几千个条目的多半是缓存、游戏库这类大杂烩，不往下看
		}
		if i, ok := index[strings.ToLower(dir)]; ok {
			out[i].Exes = topLevelExeStems(entries)
		}
		if depth >= guessDepth {
			return
		}
		for _, e := range entries {
			if !e.IsDir() || guessSkip[strings.ToLower(e.Name())] {
				continue
			}
			p := filepath.Join(dir, e.Name())
			add(p)
			if len(out) >= maxGuessDirs {
				return
			}
			walk(p, depth+1)
		}
	}
	for _, root := range fixedDriveRoots() {
		walk(root, 0)
		if len(out) >= maxGuessDirs {
			break
		}
	}
	return out
}

// fixedDriveRoots 返回各个本地硬盘的根目录，比如 C:\。只认固定磁盘：U 盘、光驱和映射出来的
// 网络盘没插盘或者掉线的时候，访问一下就可能卡上好几秒，不值得为它们拖慢每一次嗅探。
// 问系统有哪些盘失败时退回到逐个盘符去试。
func fixedDriveRoots() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		mask = 1<<26 - 1
	}
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		if err == nil && windows.GetDriveType(windows.StringToUTF16Ptr(root)) != windows.DRIVE_FIXED {
			continue
		}
		out = append(out, root)
	}
	return out
}
