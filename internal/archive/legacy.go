package archive

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// 这个文件里的东西只给旧版库迁移用：以前一份备份是一个 zip 包，
// 现在备份是文件夹，旧包解开就搬进文件夹，搬完旧包就删掉。

// ExtractZip 把旧版的一份 zip 备份解到 dest 目录（需尚不存在或为空）。
// 只给迁移旧库用。
func ExtractZip(zipPath, dest string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开旧版备份包失败：%w", err)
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
		if err := extractZipFile(f, out); err != nil {
			return fmt.Errorf("写出 %s 失败：%w", rel, err)
		}
	}
	return nil
}

func extractZipFile(f *zip.File, out string) error {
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

// FileHash 返回文件内容的 SHA-256（十六进制）。迁移旧版 zip 备份时，用它核对旧包没坏。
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
