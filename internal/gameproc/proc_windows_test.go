//go:build windows

package gameproc

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadSeesThisProcess(t *testing.T) {
	tbl, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	own := strings.ToLower(filepath.Base(self))

	if got := tbl.Running([]string{strings.ToUpper(own)}, nil, ""); len(got) == 0 {
		t.Errorf("the test process itself (%s) should be found running", own)
	}
	// 自己的进程没提权，路径应该拿得到，安装目录规则也要能命中。
	if got := tbl.Running([]string{"definitely-not-running.exe"}, nil, filepath.Dir(self)); len(got) == 0 {
		t.Errorf("the test process should be matched by its own directory %s", filepath.Dir(self))
	}
	if got := tbl.Running([]string{strings.ToUpper(own)}, nil, filepath.Join(filepath.Dir(self), "nowhere")); len(got) == 0 {
		t.Error("exe-name rule should work independently of a non-matching install dir")
	}
}

func TestLocked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Player.log")
	if err := os.WriteFile(path, []byte("log"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Locked([]string{path}); len(got) != 0 {
		t.Fatalf("a file nobody has open was reported locked: %v", got)
	}

	h, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if got := Locked([]string{path}); !slices.Equal(got, []string{path}) {
		t.Fatalf("a file held open was not reported locked: %v", got)
	}
}

func TestLockedIgnoresMissingFiles(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.log")
	if got := Locked([]string{missing}); got != nil {
		t.Errorf("a missing file must not count as locked: %v", got)
	}
}
