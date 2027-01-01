package archive

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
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

func readFileTime(t *testing.T, p string) time.Time {
	t.Helper()
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

func TestCopyDirRoundTrip(t *testing.T) {
	src := t.TempDir()
	stamp := time.Now().Add(-72 * time.Hour).Truncate(time.Second)
	writeFile(t, filepath.Join(src, "save.dat"), "main", 0o644)
	writeFile(t, filepath.Join(src, "sub", "slot1.json"), `{"a":1}`, 0o644)
	writeFile(t, filepath.Join(src, "sub", "空のフォルダ", "日本語.sav"), "unicode name", 0o644)
	// 只读文件也要能备份，复制出来还是只读。
	writeFile(t, filepath.Join(src, "locked.cfg"), "ro", 0o444)
	want := readTree(t, src)
	for p := range want {
		if err := os.Chtimes(filepath.Join(src, filepath.FromSlash(p)), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}

	dest := filepath.Join(t.TempDir(), "out")
	stats, err := CopyDir(src, dest, 1<<20)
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
	if len(stats.Hash) != 64 {
		t.Errorf("Hash = %q, want 64 hex chars", stats.Hash)
	}
	got := readTree(t, dest)
	if len(got) != len(want) {
		t.Fatalf("copied %d files, want %d: %v", len(got), len(want), got)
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

	// 复制出来的哈希要和直接看 src 算出来的一样，恢复前校验靠它。
	again, err := InspectDir(dest)
	if err != nil {
		t.Fatal(err)
	}
	if again != stats {
		t.Errorf("InspectDir(dest) = %+v, want %+v", again, stats)
	}
	fromSrc, err := InspectDir(src)
	if err != nil {
		t.Fatal(err)
	}
	if fromSrc.Hash != stats.Hash || fromSrc.Size != stats.Size || fromSrc.FileCount != stats.FileCount {
		t.Errorf("InspectDir(src) = %+v, want the same as the copy %+v", fromSrc, stats)
	}
}

func TestHashDependsOnContentNotTime(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "a.dat"), "aaa", 0o644)
	writeFile(t, filepath.Join(src, "b", "c.dat"), "ccc", 0o644)
	first, err := InspectDir(src)
	if err != nil {
		t.Fatal(err)
	}
	second, err := InspectDir(src)
	if err != nil {
		t.Fatal(err)
	}
	if first.Hash != second.Hash {
		t.Errorf("same directory twice gave different hashes: %s vs %s", first.Hash, second.Hash)
	}

	// 只改了修改时间、内容没变：算同一份存档，同步时不重复存。
	stamp := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(src, "a.dat"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	timed, err := InspectDir(src)
	if err != nil {
		t.Fatal(err)
	}
	if timed.Hash != first.Hash {
		t.Error("changing only the modified time should not change the hash")
	}

	writeFile(t, filepath.Join(src, "a.dat"), "changed!", 0o644)
	changed, err := InspectDir(src)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Hash == first.Hash {
		t.Error("content change did not change the hash")
	}

	// 挪个文件名也要算另一份。
	if err := os.Rename(filepath.Join(src, "a.dat"), filepath.Join(src, "renamed.dat")); err != nil {
		t.Fatal(err)
	}
	renamed, err := InspectDir(src)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Hash == changed.Hash {
		t.Error("renaming a file did not change the hash")
	}
}

func TestCopyDirOverLimit(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "a.dat"), strings.Repeat("a", 600), 0o644)
	writeFile(t, filepath.Join(src, "b.dat"), strings.Repeat("b", 600), 0o644)

	if _, err := CopyDir(src, filepath.Join(t.TempDir(), "out"), 1024); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if _, err := CopyDir(src, filepath.Join(t.TempDir(), "out"), 1200); err != nil {
		t.Fatalf("exactly at the limit should pass, got %v", err)
	}
}

func TestCopyDirSkipsLinks(t *testing.T) {
	src := t.TempDir()
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.txt"), "must not be copied", 0o644)
	link := filepath.Join(src, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	writeFile(t, filepath.Join(src, "real.dat"), "real", 0o644)

	dest := filepath.Join(t.TempDir(), "out")
	stats, err := CopyDir(src, dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if stats.FileCount != 1 {
		t.Errorf("FileCount = %d, want 1 (the link must be skipped)", stats.FileCount)
	}
	if _, err := os.Stat(filepath.Join(dest, "link")); err == nil {
		t.Error("the symlink was reproduced in the backup")
	}
}

func TestInspectDirMissing(t *testing.T) {
	if _, err := InspectDir(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
}

// List 报出备份里每个文件的大小和修改时间；CopyFile 只复制点名的那一个，子目录照旧，别的文件不动。
func TestListAndCopyFile(t *testing.T) {
	src := t.TempDir()
	stamp := time.Date(2024, 9, 23, 2, 4, 6, 0, time.Local)
	writeFile(t, filepath.Join(src, "save.dat"), "main", 0o644)
	writeFile(t, filepath.Join(src, "sub", "slot.json"), `{"a":1}`, 0o644)
	for _, rel := range []string{"save.dat", filepath.Join("sub", "slot.json")} {
		if err := os.Chtimes(filepath.Join(src, rel), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}

	entries, err := List(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Name != "save.dat" || entries[1].Name != "sub/slot.json" {
		t.Fatalf("entries = %+v, want save.dat and sub/slot.json", entries)
	}
	if entries[0].Size != 4 || entries[1].Size != 7 {
		t.Errorf("sizes = %d and %d, want 4 and 7", entries[0].Size, entries[1].Size)
	}
	if d := entries[0].Modified.Sub(stamp); d > 2*time.Second || d < -2*time.Second {
		t.Errorf("save.dat: modified time differs by %v", d)
	}

	dest := filepath.Join(t.TempDir(), "out")
	out, err := CopyFile(src, "sub/slot.json", dest)
	if err != nil {
		t.Fatal(err)
	}
	got := readTree(t, dest)
	if len(got) != 1 || got["sub/slot.json"] != `{"a":1}` {
		t.Errorf("copied %v, want only sub/slot.json", got)
	}
	if out != filepath.Join(dest, "sub", "slot.json") {
		t.Errorf("CopyFile returned %q", out)
	}
	if d := readFileTime(t, out).Sub(stamp); d > 2*time.Second || d < -2*time.Second {
		t.Errorf("copied file: modified time differs by %v", d)
	}

	// 点错名字、点到目录、路径不规矩，都老老实实说找不到或者不肯干，不往 dest 里写东西。
	for _, name := range []string{"nope.dat", "sub", "slot.json"} {
		if _, err := CopyFile(src, name, filepath.Join(t.TempDir(), "x")); !errors.Is(err, ErrEntryNotFound) {
			t.Errorf("CopyFile(%q) err = %v, want ErrEntryNotFound", name, err)
		}
	}
	for _, name := range []string{"../evil.txt", "/abs.txt", "C:/evil.txt", "a\\evil.txt", "a:b"} {
		if _, err := CopyFile(src, name, filepath.Join(t.TempDir(), "x")); err == nil {
			t.Errorf("CopyFile(%q) should be refused", name)
		}
	}
	if _, err := List(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("listing a missing directory: err = %v, want fs.ErrNotExist", err)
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

// 旧版 zip 备份解压出来给迁移用：内容、子目录照旧，路径不规矩的一律拒绝。
func TestExtractZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{"save.dat": "main", "sub/slot.json": `{"a":1}`} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "out")
	if err := ExtractZip(writeZip(t, buf.Bytes()), dest); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, dest)
	if got["save.dat"] != "main" || got["sub/slot.json"] != `{"a":1}` {
		t.Errorf("extracted %v", got)
	}
}

func TestExtractZipRejectsEscapingPaths(t *testing.T) {
	for _, name := range []string{"../evil.txt", "a/../../evil.txt", "/abs.txt", "C:/evil.txt", "a\\evil.txt", "a:b"} {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, _ := zw.Create(name)
		w.Write([]byte("x"))
		zw.Close()

		dest := filepath.Join(t.TempDir(), "out")
		if err := ExtractZip(writeZip(t, buf.Bytes()), dest); err == nil {
			t.Errorf("entry %q was accepted", name)
		}
	}
}

func TestReadableTextFindsStringsInBinary(t *testing.T) {
	var data []byte
	data = append(data, 0, 1, 'd', 'a', 'y', 's', 0, 0, 'm', 'o', 'n', 'e', 'y', 0x7f, 0)
	data = append(data, []byte("天数 43")...)
	data = append(data, 0, 0, 'x', 0, 'a', 'b', 0xff, 0)
	text, cut := readableText(data, 1000)
	if cut {
		t.Errorf("truncated = true, want false")
	}
	if got := strings.Split(text, "\n"); !slices.Equal(got, []string{"days", "money", "天数 43", "ab"}) {
		t.Errorf("lines = %q", got)
	}
}

func TestReadableTextKeepsPlainTextLines(t *testing.T) {
	text, cut := readableText([]byte("{\n  \"days\": 43,\n  \"money\": 500\n}\n"), 1000)
	if cut {
		t.Errorf("truncated = true, want false")
	}
	if !strings.Contains(text, `"days": 43`) || !strings.Contains(text, `"money": 500`) {
		t.Errorf("text = %q, want the JSON lines", text)
	}
	if strings.Contains(text, "{") || strings.Contains(text, "}") {
		t.Errorf("punctuation-only lines should be dropped: %q", text)
	}
}

func TestReadableTextReadsUTF16(t *testing.T) {
	utf16le := func(bom bool) []byte {
		units := utf16.Encode([]rune("days 43 money 500"))
		var out []byte
		if bom {
			out = append(out, 0xFF, 0xFE)
		}
		for _, u := range units {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], u)
			out = append(out, b[:]...)
		}
		return out
	}
	for _, bom := range []bool{true, false} {
		text, _ := readableText(utf16le(bom), 1000)
		if text != "days 43 money 500" {
			t.Errorf("bom=%v: text = %q", bom, text)
		}
	}
	var be []byte
	be = append(be, 0xFE, 0xFF)
	for _, u := range utf16.Encode([]rune("money 500")) {
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], u)
		be = append(be, b[:]...)
	}
	if text, _ := readableText(be, 1000); text != "money 500" {
		t.Errorf("utf16be: text = %q", text)
	}
}

func TestReadableTextWithoutText(t *testing.T) {
	data := bytes.Repeat([]byte{0x00, 0xFF, 0x01, 0x80}, 64)
	if text, cut := readableText(data, 1000); text != "" || cut {
		t.Errorf("text = %q cut = %v, want empty", text, cut)
	}
}

func TestReadableTextHonoursLimit(t *testing.T) {
	text, cut := readableText([]byte("abcdefghij klmnopqrst"), 5)
	if text != "abcde" || !cut {
		t.Errorf("text = %q cut = %v, want abcde and truncated", text, cut)
	}
	text, cut = readableText([]byte("days 43"), 7)
	if text != "days 43" || cut {
		t.Errorf("text = %q cut = %v, want whole text, not marked truncated", text, cut)
	}
}

func TestPreviewFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "save.dat"), "hello\nworld\n", 0o644)
	writeFile(t, filepath.Join(dir, "big.dat"), strings.Repeat("abcdefghij", 20), 0o644)
	writeFile(t, filepath.Join(dir, "nothing.dat"), string([]byte{0, 1, 2, 3, 0xff, 0xfe}), 0o644)
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	text, cut, err := PreviewFile(dir, "save.dat", 4096, 100)
	if err != nil {
		t.Fatal(err)
	}
	if cut || !strings.Contains(text, "hello") || !strings.Contains(text, "world") {
		t.Errorf("text = %q cut = %v", text, cut)
	}
	if text, _, err := PreviewFile(dir, "nothing.dat", 4096, 100); err != nil || text != "" {
		t.Errorf("nothing.dat: text = %q err = %v, want empty", text, err)
	}
	if text, cut, err := PreviewFile(dir, "big.dat", 10, 100); err != nil || text != "abcdefghij" || !cut {
		t.Errorf("big.dat: text = %q cut = %v err = %v", text, cut, err)
	}
	for _, name := range []string{"nope.dat", "sub"} {
		if _, _, err := PreviewFile(dir, name, 4096, 100); !errors.Is(err, ErrEntryNotFound) {
			t.Errorf("PreviewFile(%q) err = %v, want ErrEntryNotFound", name, err)
		}
	}
	if _, _, err := PreviewFile(filepath.Join(t.TempDir(), "missing"), "save.dat", 4096, 100); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing snapshot: err = %v, want fs.ErrNotExist", err)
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

// CopyTree 补建空文件夹、按文件报进度；CopyDir 的老行为（不建空文件夹）保持不变。
func TestCopyTreeKeepsEmptyDirsAndReportsProgress(t *testing.T) {
	src := t.TempDir()
	writeFile(t, filepath.Join(src, "game.exe"), "exe", 0o644)
	writeFile(t, filepath.Join(src, "save", "slot1.dat"), "v1", 0o644)
	if err := os.MkdirAll(filepath.Join(src, "mods", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "copy")
	var calls int
	var lastCopied, lastTotal int64
	stats, err := CopyTree(src, dst, 0, func(copied, total int64) {
		calls++
		lastCopied, lastTotal = copied, total
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Size != int64(len("exe")+len("v1")) || stats.FileCount != 2 {
		t.Errorf("stats = %+v", stats)
	}
	if got := readTree(t, dst); got["game.exe"] != "exe" || got["save/slot1.dat"] != "v1" {
		t.Errorf("files = %v", got)
	}
	// 空文件夹也建出来了。
	if info, err := os.Stat(filepath.Join(dst, "mods", "empty")); err != nil || !info.IsDir() {
		t.Errorf("the empty folder must be recreated: %v", err)
	}
	// 每个文件报一次，最后一次是全部字节。
	if calls != 2 || lastCopied != stats.Size || lastTotal != stats.Size {
		t.Errorf("progress calls = %d last = %d/%d, want 2 calls ending at %d", calls, lastCopied, lastTotal, stats.Size)
	}
	if stats.Hash == "" {
		t.Error("stats.Hash is empty")
	}
	if same, err := InspectDir(dst); err != nil || same.Hash != stats.Hash {
		t.Errorf("InspectDir(dst) hash = %v %v, want it to match", same.Hash, err)
	}

	// CopyDir 不带进度，其余行为和 CopyTree 一致（备份里的空文件夹也照原样补上，
	// 哈希不含文件夹，校验值不变）。
	dst2 := filepath.Join(t.TempDir(), "copy2")
	old, err := CopyDir(src, dst2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if old.Hash != stats.Hash || old.FileCount != 2 || old.Size != stats.Size {
		t.Errorf("CopyDir stats = %+v", old)
	}
	if info, err := os.Stat(filepath.Join(dst2, "mods", "empty")); err != nil || !info.IsDir() {
		t.Errorf("CopyDir must recreate empty dirs too: %v", err)
	}
}
