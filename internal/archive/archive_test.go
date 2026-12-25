package archive

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, p, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		got[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestPackDirRoundTrip(t *testing.T) {
	src := t.TempDir()
	stamp := time.Now().Add(-72 * time.Hour).Truncate(time.Second)
	writeFile(t, filepath.Join(src, "save.dat"), "main", 0o644)
	writeFile(t, filepath.Join(src, "sub", "slot1.json"), `{"a":1}`, 0o644)
	writeFile(t, filepath.Join(src, "sub", "空のフォルダ", "日本語.sav"), "unicode name", 0o644)
	// 只读文件也要能打包，解出来还是只读。
	writeFile(t, filepath.Join(src, "locked.cfg"), "ro", 0o444)
	want := readTree(t, src)
	for p := range want {
		if err := os.Chtimes(filepath.Join(src, filepath.FromSlash(p)), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	stats, err := PackDir(src, &buf, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if stats.FileCount != len(want) {
		t.Errorf("FileCount = %d, want %d", stats.FileCount, len(want))
	}
	var total int64
	for _, c := range want {
		total += int64(len(c))
	}
	if stats.Size != total {
		t.Errorf("Size = %d, want %d", stats.Size, total)
	}
	if stats.ArchiveSize != int64(buf.Len()) || stats.ArchiveSize == 0 {
		t.Errorf("ArchiveSize = %d, buf has %d bytes", stats.ArchiveSize, buf.Len())
	}
	if len(stats.Hash) != 64 {
		t.Errorf("Hash = %q, want 64 hex chars", stats.Hash)
	}

	dest := filepath.Join(t.TempDir(), "out")
	if err := Extract(writeZip(t, buf.Bytes()), dest); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, dest)
	if len(got) != len(want) {
		t.Fatalf("extracted %d files, want %d: %v", len(got), len(want), got)
	}
	for p, c := range want {
		if got[p] != c {
			t.Errorf("%s: content = %q, want %q", p, got[p], c)
		}
		info, err := os.Stat(filepath.Join(dest, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		if d := info.ModTime().Sub(stamp); d > 2*time.Second || d < -2*time.Second {
			t.Errorf("%s: mtime differs by %v", p, d)
		}
	}
	ro, err := os.Stat(filepath.Join(dest, "locked.cfg"))
	if err != nil {
		t.Fatal(err)
	}
	if ro.Mode().Perm()&0o222 != 0 {
		t.Errorf("locked.cfg should still be read-only, mode %v", ro.Mode())
	}
}

func writeZip(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "save.zip")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPackDirIsDeterministic(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "a.dat"), "aaa", 0o644)
	writeFile(t, filepath.Join(src, "b", "c.dat"), "ccc", 0o644)

	var first, second bytes.Buffer
	s1, err := PackDir(src, &first, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := PackDir(src, &second, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if s1.Hash != s2.Hash {
		t.Errorf("same directory packed twice gave different hashes: %s vs %s", s1.Hash, s2.Hash)
	}

	writeFile(t, filepath.Join(src, "a.dat"), "changed!", 0o644)
	var third bytes.Buffer
	s3, err := PackDir(src, &third, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if s3.Hash == s1.Hash {
		t.Error("content change did not change the hash")
	}
}

func TestPackDirOverLimit(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "a.dat"), string(make([]byte, 600)), 0o644)
	writeFile(t, filepath.Join(src, "b.dat"), string(make([]byte, 600)), 0o644)

	_, err := PackDir(src, &bytes.Buffer{}, 1024)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if _, err := PackDir(src, &bytes.Buffer{}, 1200); err != nil {
		t.Fatalf("exactly at the limit should pass, got %v", err)
	}
}

func TestPackDirSkipsLinks(t *testing.T) {
	src := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.txt"), "must not be packed", 0o644)
	link := filepath.Join(src, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	writeFile(t, filepath.Join(src, "real.dat"), "real", 0o644)

	var buf bytes.Buffer
	stats, err := PackDir(src, &buf, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if stats.FileCount != 1 {
		t.Errorf("FileCount = %d, want 1 (the link must be skipped)", stats.FileCount)
	}
	dest := filepath.Join(t.TempDir(), "out")
	if err := Extract(writeZip(t, buf.Bytes()), dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "link")); err == nil {
		t.Error("the symlink was reproduced on extract")
	}
}

func TestExtractRejectsEscapingPaths(t *testing.T) {
	for _, name := range []string{"../evil.txt", "a/../../evil.txt", "/abs.txt", "C:/evil.txt", "a\\evil.txt", "a:b"} {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create(name)
		w.Write([]byte("x"))
		zw.Close()

		dest := filepath.Join(t.TempDir(), "out")
		if err := Extract(writeZip(t, buf.Bytes()), dest); err == nil {
			t.Errorf("entry %q was accepted", name)
		}
	}
}

func TestFileHash(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	// sha256("abc")
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	got, err := FileHash(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("FileHash = %s, want %s", got, want)
	}
}

func TestFormatSize(t *testing.T) {
	cases := map[int64]string{
		0:          "0 B",
		1023:       "1023 B",
		1024:       "1.0 KB",
		1536:       "1.5 KB",
		41_600_000: "39.67 MB",
		200 << 20:  "200.00 MB",
		3 << 30:    "3.00 GB",
	}
	for in, want := range cases {
		if got := FormatSize(in); got != want {
			t.Errorf("FormatSize(%d) = %q, want %q", in, got, want)
		}
	}
}
