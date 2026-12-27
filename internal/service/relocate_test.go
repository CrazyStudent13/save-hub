package service

import (
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 旧条目原来指着只有日志的目录，嗅探后来在安装目录里找到了真正的存档文件夹：
// 刷新时认领旧条目改路径，别多出一个重名游戏。
func TestRelocateAutoGameToInstallSaveDir(t *testing.T) {
	oldPath := `C:\Users\x\AppData\LocalLow\Vendor\Game`
	newPath := `C:\Games\Game\Records`
	lib := store.Library{Games: []store.Game{{
		ID: "g1", Name: "Game", Path: oldPath, Source: store.SourceAuto, InstallDir: `C:\Games\Game`,
		ExeNames: []string{"game.exe"},
	}}}
	c := scan.Candidate{
		Name: "Game", Path: newPath, Kind: "unity", Trusted: true, InstallDir: `C:\Games\Game`,
		ExeNames: []string{"game.exe"}, MovedFrom: []string{oldPath},
	}
	if added := absorbCandidate(&lib, c); added {
		t.Fatalf("should claim the old entry, not add a new game")
	}
	if len(lib.Games) != 1 || lib.Games[0].Path != newPath {
		t.Fatalf("games = %+v, want one game at the new path", lib.Games)
	}
	if lib.Games[0].ID != "g1" || len(lib.Games[0].ExeNames) != 1 {
		t.Errorf("old entry details lost: %+v", lib.Games[0])
	}
}

// 用户移除过的旧目录不能再被加回来。
func TestRelocateHonoursIgnoredOldPath(t *testing.T) {
	oldPath := `C:\Users\x\AppData\LocalLow\Vendor\Game`
	lib := store.Library{Ignored: []string{scan.NormPath(oldPath)}}
	c := scan.Candidate{
		Name: "Game", Path: `C:\Games\Game\Records`, InstallDir: `C:\Games\Game`,
		MovedFrom: []string{oldPath},
	}
	if added := absorbCandidate(&lib, c); added || len(lib.Games) != 0 {
		t.Errorf("ignored old path should not come back: added=%v games=%v", added, lib.Games)
	}
}

// 手动添加的条目不被自动认领。
func TestRelocateDoesNotTakeManualGame(t *testing.T) {
	oldPath := `C:\Games\Game\Records`
	lib := store.Library{Games: []store.Game{{
		ID: "manual", Name: "Game", Path: oldPath, Source: store.SourceManual, InstallDir: `C:\Games\Game`,
	}}}
	c := scan.Candidate{Name: "Game", Path: `C:\Users\x\Other`, MovedFrom: []string{oldPath}}
	if added := absorbCandidate(&lib, c); added {
		// 路径没有匹配的自动条目，又不允许认领手动条目，这里会新增一个，
		// 但不能改动原来那条手动记录。
	}
	// 这里只确认手动条目没被改路径。
	if len(lib.Games) < 1 || lib.Games[0].ID != "manual" || lib.Games[0].Path != oldPath {
		t.Errorf("manual game should stay untouched: %+v", lib.Games)
	}
}
