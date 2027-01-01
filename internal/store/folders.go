package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// maxFolderRunes 是游戏文件夹名最多的字数。留出余量，别让整个路径顶到 Windows 的长度上限。
const maxFolderRunes = 60

// dataFolderName 给游戏定 snapshots 下放它快照的文件夹名：用游戏名，去掉文件名里不许的字符。
// 名字不能用（空、Windows 保留名、长得像快照编号、和临时文件夹一个开头）就用 game-<游戏 ID> 顶，
// 这样它永远不会和快照编号混在一起。
// taken 是同一个位置里已经被别的游戏占用的文件夹名（不分大小写）；重名时后面加 (2)、(3)。
func dataFolderName(g Game, taken map[string]bool) string {
	base := sanitizeFolderName(g.Name)
	if base == "" || reservedName(base) || IsID(base) || strings.HasPrefix(strings.ToLower(base), tempPrefix) {
		base = "game-" + g.ID
	}
	name := base
	for n := 2; taken[folderKey(name)]; n++ {
		name = fmt.Sprintf("%s (%d)", base, n)
	}
	return name
}

// folderKey 是比较文件夹名用的键：Windows 和 macOS 默认都不分大小写。
func folderKey(name string) string { return strings.ToLower(name) }

// CleanFolderName 把一个名字整理成能当文件夹用的名字：不许的字符换成空格、并掉连续空白、
// 去掉两头的空白和点、超长截断。整理完不能用（空、Windows 保留名）返回空串，调用方自己换名字。
func CleanFolderName(name string) string {
	name = sanitizeFolderName(name)
	if reservedName(name) {
		return ""
	}
	return name
}

// sanitizeFolderName 把名字整理成 Windows 和 macOS 都能用的文件夹名。
func sanitizeFolderName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, name)
	// 连续的空白并成一个；两头的空白和点去掉，Windows 不认结尾的点。
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Trim(name, " .")
	if utf8.RuneCountInString(name) > maxFolderRunes {
		name = strings.Trim(string([]rune(name)[:maxFolderRunes]), " .")
	}
	return name
}

// reservedName 判断是不是 Windows 不让当文件名的名字，带扩展名的写法（CON.txt）也算。
func reservedName(name string) bool {
	if name == "CONIN$" || name == "CONOUT$" {
		return true
	}
	stem := strings.ToUpper(name)
	if i := strings.Index(stem, "."); i >= 0 {
		stem = stem[:i]
	}
	switch stem {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '1' && stem[3] <= '9' {
		return true
	}
	return false
}

// IsID 判断 name 是不是一个 ID（16 位小写十六进制）：快照编号和游戏编号都是这个样子。
func IsID(name string) bool {
	if len(name) != 16 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// SnapshotPath 返回 root 下游戏 g 的快照 id 应该在的目录。还没定过文件夹名的游戏
// （从没存过备份）按旧版的平铺位置算。
func SnapshotPath(root string, g Game, id string) string {
	return filepath.Join(root, snapshotsDir, g.DataFolder, id)
}

// MetaPath 返回 root 下快照 id 的元数据文件，和快照目录配对。
func MetaPath(root string, g Game, id string) string {
	return SnapshotPath(root, g, id) + ".json"
}

// 旧版（v5 及以前）快照平铺在 snapshots 下。这两个位置只给迁移、兼容读取和清理用。
func flatSnapshotPath(root, id string) string { return filepath.Join(root, snapshotsDir, id) }
func flatZipPath(root, id string) string      { return flatSnapshotPath(root, id) + ".zip" }

// SnapshotDir 返回一份快照的目录：里面的文件就是当时存档目录里的文件。
// 快照放在这款游戏自己的存放位置里；新位置优先，还没挪进游戏文件夹的旧快照仍在平铺位置，
// 就返回那里；两边都没有时返回新位置，调用方照旧按「丢失」处理。
func (s *Store) SnapshotDir(g Game, id string) string {
	root := s.rootOf(g)
	nested := SnapshotPath(root, g, id)
	if g.DataFolder == "" || isDir(nested) {
		return nested
	}
	flat := flatSnapshotPath(root, id)
	if isDir(flat) {
		return flat
	}
	return nested
}

// TempDirFor 新建一个临时文件夹，用来接从游戏 g 的本地存档复制出来的东西。
// 建在这款游戏下次备份要去的那个位置的 snapshots 目录里：之后 AddSnapshot 把它改名换进
// 正式位置时就在同一个盘上（跨盘改名会失败）。调用方负责删掉它。
func (s *Store) TempDirFor(g Game) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	if s.readOnly != nil {
		return "", s.readOnly
	}
	s.mu.Lock()
	root, err := targetRoot(&s.lib, s.root, g)
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, snapshotsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("存放位置 %s 打不开：%w", root, err)
	}
	return os.MkdirTemp(dir, tempPrefix+"*")
}

// RemoveSnapshotFiles 删掉 root 下一份快照的目录和元数据，新旧两处位置都清，
// 顺带清掉旧版留下的 zip 包。返回第一处删不掉的地方；删不掉的留着当孤儿文件，不影响索引。
func RemoveSnapshotFiles(root string, g Game, id string) error {
	for _, p := range []string{
		SnapshotPath(root, g, id),
		MetaPath(root, g, id),
		flatSnapshotPath(root, id),
		flatSnapshotPath(root, id) + ".json",
		flatZipPath(root, id),
	} {
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	return nil
}

// removeFiles 删掉游戏 g 的一份快照在它自己存放位置里的文件。
func (s *Store) removeFiles(g Game, id string) {
	_ = RemoveSnapshotFiles(s.rootOf(g), g, id)
}
