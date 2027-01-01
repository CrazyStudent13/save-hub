//go:build windows

package trash

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"
)

// 这个测试会往回收站里放一个测试目录，所以默认不跑；设 SAVEHUB_RECYCLE_TEST=1 才跑。
// 跑完回收站里会多一个 savehub-trash-test 目录，可以直接清掉。
func TestRecycleMovesDirToBin(t *testing.T) {
	if os.Getenv("SAVEHUB_RECYCLE_TEST") == "" {
		t.Skip("会往回收站里放一个测试目录，设 SAVEHUB_RECYCLE_TEST=1 才跑")
	}
	dir := t.TempDir()
	inner := filepath.Join(dir, "savehub-trash-test")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inner, "slot1.dat"), []byte("save"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := recycleBinItems(inner)
	if err != nil {
		t.Fatalf("query bin before: %v", err)
	}
	if err := Bin.Available(inner); err != nil {
		t.Fatalf("Available: %v", err)
	}
	if err := Bin.Recycle(inner); err != nil {
		t.Fatalf("Recycle: %v", err)
	}
	if _, err := os.Stat(inner); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the dir is still on disk after recycling: %v", err)
	}
	after, err := recycleBinItems(inner)
	if err != nil {
		t.Fatalf("query bin after: %v", err)
	}
	if after <= before {
		t.Errorf("recycle bin items: %d before, %d after; want it to grow by the recycled dir", before, after)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("the parent dir should now be empty: %v %v", entries, err)
	}

	// 相对路径不收：SHFileOperation 会把它理解成别的位置。
	if err := Bin.Recycle(filepath.Join("relative", "dir")); err == nil {
		t.Error("a relative path should be refused")
	}
}

// 回收站接口走 MAX_PATH：超过 259 个字符的路径在预检时就要被拒，不能直接删。
func TestRecycleRefusesTooLongPath(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("a", 300))
	if len(long) < 260 {
		t.Fatalf("test path is too short to exercise the limit: %d chars", len(long))
	}
	for name, call := range map[string]func() error{
		"Available": func() error { return Bin.Available(long) },
		"Recycle":   func() error { return Bin.Recycle(long) },
	} {
		err := call()
		if err == nil {
			t.Errorf("%s on a too-long path should fail", name)
			continue
		}
		if errors.Is(err, ErrUnavailable) {
			t.Errorf("%s on a too-long path = %v, want a length error, not ErrUnavailable", name, err)
		}
		if !strings.Contains(err.Error(), "太长") {
			t.Errorf("%s error %q should say the path is too long", name, err)
		}
	}
	if _, err := os.Stat(long); err == nil {
		t.Error("the too-long path should never be touched")
	}
}

// SHQUERYRBINFO 的显式填充保证字段位置和 C 一致：两边都是 24 字节。
func TestShQueryRBInfoLayout(t *testing.T) {
	var info shQueryRBInfo
	if got := unsafe.Sizeof(info); got != 24 {
		t.Errorf("sizeof(SHQUERYRBINFO) = %d, want 24", got)
	}
	if got := unsafe.Offsetof(info.Items); got != 16 {
		t.Errorf("offset of i64NumItems = %d, want 16", got)
	}
}

// 不存在的盘没有回收站：要报成 ErrUnavailable，调用方才知道该停下来。
func TestAvailableOnMissingDrive(t *testing.T) {
	root := ""
	for c := 'Z'; c >= 'D'; c-- {
		candidate := string(rune(c)) + `:\`
		if _, err := os.Stat(candidate); err != nil {
			root = candidate
			break
		}
	}
	if root == "" {
		t.Skip("no free drive letter to test with")
	}
	err := Bin.Available(filepath.Join(root, "somewhere", "save"))
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("Available on %s = %v, want ErrUnavailable", root, err)
	}
}
