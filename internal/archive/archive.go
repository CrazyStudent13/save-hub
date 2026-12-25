// Package archive 把一个存档目录打成单个 zip 压缩包，并原样解回去。
package archive

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ErrTooLarge 表示待打包的目录超过了大小上限。
var ErrTooLarge = errors.New("存档目录超过大小上限")

// Stats 是一次打包的结果。
type Stats struct {
	Size        int64  // 解压后的总字节数
	ArchiveSize int64  // 压缩包的字节数
	FileCount   int    // 文件数
	Hash        string // 压缩包内容的 SHA-256，十六进制
}

type counter struct{ n int64 }

func (c *counter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

// PackDir 把 dir 下的全部文件（保持相对路径和修改时间）写成 zip 包写到 w。
// 目录本身不占条目，符号链接和目录联接一律跳过。
// 文件总字节数一旦超过 limit 就中止并返回 ErrTooLarge。
func PackDir(dir string, w io.Writer, limit int64) (Stats, error) {
	hasher := sha256.New()
	size := &counter{}
	zw := zip.NewWriter(io.MultiWriter(w, hasher, size))
	var total int64
	count := 0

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
		if total+info.Size() > limit {
			return fmt.Errorf("%w（上限 %s）", ErrTooLarge, FormatSize(limit))
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Method = zip.Deflate
		entry, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			// 只读等属性不该挡住读取，但权限不足时如实报错。
			return fmt.Errorf("读取 %s 失败：%w", rel, err)
		}
		n, copyErr := io.Copy(entry, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		total += n
		count++
		return nil
	})
	if err != nil {
		return Stats{}, err
	}
	if err := zw.Close(); err != nil {
		return Stats{}, err
	}
	return Stats{
		Size:        total,
		ArchiveSize: size.n,
		FileCount:   count,
		Hash:        hex.EncodeToString(hasher.Sum(nil)),
	}, nil
}

// Extract 把 zipPath 解压到 dest 目录（需尚不存在或为空）。
func Extract(zipPath, dest string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开存档包失败：%w", err)
	}
	defer r.Close()

	for _, f := range r.File {
		rel, err := safeRel(f.Name)
		if err != nil {
			return err
		}
		out := filepath.Join(dest, filepath.FromSlash(rel))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := extractFile(f, out); err != nil {
			return fmt.Errorf("写出 %s 失败：%w", rel, err)
		}
	}
	return nil
}

func extractFile(f *zip.File, out string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	dst, err := os.OpenFile(out, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, f.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, rc); err != nil {
		dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	return os.Chtimes(out, f.Modified, f.Modified)
}

// safeRel 拒绝一切可能写到 dest 之外的条目名。
func safeRel(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "\\:\x00") {
		return "", fmt.Errorf("存档包里有非法路径 %q", name)
	}
	if path.IsAbs(name) || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("存档包里有非法路径 %q", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", fmt.Errorf("存档包里有非法路径 %q", name)
		}
	}
	return path.Clean(name), nil
}

// FileHash 返回文件内容的 SHA-256（十六进制）。
func FileHash(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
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
