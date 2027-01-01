// Package archive 管理一份存档备份：把存档目录原样复制成一份备份、校验内容、
// 列出备份里的文件、取出其中的一个。备份就是一个文件夹，里面直接放着当时的存档文件。
package archive

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ErrTooLarge 表示要备份的目录超过了大小上限。
var ErrTooLarge = errors.New("存档目录超过大小上限")

// ErrEntryNotFound 表示备份里没有这个文件。
var ErrEntryNotFound = errors.New("备份里没有这个文件")

// Stats 是一份存档目录的统计。
type Stats struct {
	Size      int64  // 文件总字节数
	FileCount int    // 文件数
	Hash      string // 内容哈希：相对路径、大小和文件内容一起算的 SHA-256，十六进制；不含修改时间
}

// Entry 是备份里的一个文件。
type Entry struct {
	Name     string    // 备份里的相对路径，斜杠分隔
	Size     int64     // 字节数
	Modified time.Time // 文件当时的修改时间
}

type fileItem struct {
	rel  string // 相对路径，斜杠分隔
	path string
	info fs.FileInfo
}

// collectFiles 按名字顺序列出 dir 里的全部普通文件。符号链接和目录联接不跟。
// limit > 0 时，文件总字节数超过 limit 就返回 ErrTooLarge。
func collectFiles(dir string, limit int64) ([]fileItem, int64, error) {
	if info, err := os.Stat(dir); err != nil {
		return nil, 0, err
	} else if !info.IsDir() {
		return nil, 0, fmt.Errorf("%s 不是文件夹", dir)
	}
	var items []fileItem
	var total int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// 链接和联接不跟：既防止绕出目录，也防止成环。
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if limit > 0 && total+info.Size() > limit {
			return fmt.Errorf("%w（上限 %s）", ErrTooLarge, FormatSize(limit))
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		total += info.Size()
		items = append(items, fileItem{rel: filepath.ToSlash(rel), path: p, info: info})
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	slices.SortFunc(items, func(a, b fileItem) int { return strings.Compare(a.rel, b.rel) })
	return items, total, nil
}

// writeHash 把文件的名字、大小写进哈希，后面接着文件内容。
// 名字里不会有 0；大小用 8 字节定长，内容有多长都由它说了算，同一个目录每次算出来都一样。
func writeHash(h io.Writer, rel string, size int64, content io.Reader) error {
	if _, err := io.WriteString(h, rel); err != nil {
		return err
	}
	if _, err := h.Write([]byte{0}); err != nil {
		return err
	}
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(size))
	if _, err := h.Write(n[:]); err != nil {
		return err
	}
	_, err := io.Copy(h, content)
	return err
}

// InspectDir 只看不复制：算出 dir 里全部文件的大小、文件数和内容哈希。
func InspectDir(dir string) (Stats, error) {
	items, total, err := collectFiles(dir, 0)
	if err != nil {
		return Stats{}, err
	}
	h := sha256.New()
	for _, it := range items {
		f, err := os.Open(it.path)
		if err != nil {
			return Stats{}, fmt.Errorf("读取 %s 失败：%w", it.rel, err)
		}
		err = writeHash(h, it.rel, it.info.Size(), f)
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return Stats{}, err
		}
	}
	return Stats{Size: total, FileCount: len(items), Hash: hex.EncodeToString(h.Sum(nil))}, nil
}

// CopyDir 把 src 里的全部文件（保持相对路径和修改时间）原样复制到 dst。
// 符号链接和目录联接一律跳过。文件总字节数超过 limit 就在动手之前中止并返回 ErrTooLarge。
// 返回的哈希和 InspectDir 对 dst 算出来的一样。
func CopyDir(src, dst string, limit int64) (Stats, error) {
	return CopyTree(src, dst, limit, nil)
}

// CopyTree 把 src 里的全部内容原样复制到 dst：文件保持相对路径、权限和修改时间，
// 空文件夹也照原样建出来（游戏经常有空的存档、mods 文件夹，丢了会出乱子）。
// 符号链接和目录联接一律跳过。limit > 0 时文件总字节数超过 limit 就在动手之前中止
// 并返回 ErrTooLarge。onProgress 不为空时，每复制完一个文件报一次已复制和总字节数。
// 返回的哈希和 InspectDir 对 dst 算出来的一样。复制到一半出错时 dst 会留下搬了一半的
// 东西，清理由调用方负责。
func CopyTree(src, dst string, limit int64, onProgress func(copied, total int64)) (Stats, error) {
	items, total, err := collectFiles(src, limit)
	if err != nil {
		return Stats{}, err
	}
	dirs, err := collectDirs(src)
	if err != nil {
		return Stats{}, err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return Stats{}, err
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(dst, filepath.FromSlash(d)), 0o755); err != nil {
			return Stats{}, err
		}
	}
	h := sha256.New()
	var copied int64
	for _, it := range items {
		out := filepath.Join(dst, filepath.FromSlash(it.rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return Stats{}, err
		}
		in, err := os.Open(it.path)
		if err != nil {
			return Stats{}, fmt.Errorf("读取 %s 失败：%w", it.rel, err)
		}
		dstFile, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, it.info.Mode().Perm())
		if err != nil {
			in.Close()
			return Stats{}, err
		}
		err = writeHash(h, it.rel, it.info.Size(), io.TeeReader(in, dstFile))
		closeDst := dstFile.Close()
		closeIn := in.Close()
		if err == nil {
			err = closeDst
		}
		if err == nil {
			err = closeIn
		}
		if err != nil {
			return Stats{}, err
		}
		// 复制过去的文件保持原来的修改时间，界面上看得见「改动于」。
		mt := it.info.ModTime()
		if err := os.Chtimes(out, mt, mt); err != nil {
			return Stats{}, err
		}
		copied += it.info.Size()
		if onProgress != nil {
			onProgress(copied, total)
		}
	}
	return Stats{Size: total, FileCount: len(items), Hash: hex.EncodeToString(h.Sum(nil))}, nil
}

// collectDirs 按名字顺序列出 dir 里的全部子文件夹（含空文件夹）的相对路径，斜杠分隔。
// 符号链接和目录联接不跟。
func collectDirs(dir string) ([]string, error) {
	var dirs []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// 链接和联接不跟：既防止绕出目录，也防止成环。
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		dirs = append(dirs, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(dirs, strings.Compare)
	return dirs, nil
}

// List 列出 dir 里的全部文件，按名字排序。目录本身不占条目。
func List(dir string) ([]Entry, error) {
	items, _, err := collectFiles(dir, 0)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(items))
	for _, it := range items {
		entries = append(entries, Entry{Name: it.rel, Size: it.info.Size(), Modified: it.info.ModTime()})
	}
	return entries, nil
}

// CopyFile 把 dir 里名为 name 的那个文件按同样的相对路径复制到 dest 下，返回写出的路径。
// name 要和 List 给出来的一模一样。找不到、是目录或者路径不规矩都报错，也不会写到 dest 之外。
func CopyFile(dir, name, dest string) (string, error) {
	rel, err := safeRel(name)
	if err != nil {
		return "", err
	}
	src := filepath.Join(dir, filepath.FromSlash(rel))
	info, err := os.Lstat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrEntryNotFound
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", ErrEntryNotFound
	}
	out := filepath.Join(dest, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	dst, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		in.Close()
		return "", err
	}
	_, copyErr := io.Copy(dst, in)
	closeDst := dst.Close()
	closeIn := in.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeDst != nil {
		return "", closeDst
	}
	if closeIn != nil {
		return "", closeIn
	}
	if err := os.Chtimes(out, info.ModTime(), info.ModTime()); err != nil {
		return "", err
	}
	return out, nil
}

// safeRel 拒绝一切可能跑到 dest 之外的相对路径。
func safeRel(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\\:\x00") {
		return "", fmt.Errorf("备份里有非法路径 %q", name)
	}
	if path.IsAbs(name) || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("备份里有非法路径 %q", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", fmt.Errorf("备份里有非法路径 %q", name)
		}
	}
	rel := path.Clean(name)
	if rel == "." {
		return "", fmt.Errorf("备份里有非法路径 %q", name)
	}
	return rel, nil
}

// FormatSize 把字节数写成带单位的短文本。
func FormatSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
