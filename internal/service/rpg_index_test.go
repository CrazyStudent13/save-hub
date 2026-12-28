package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/summary"
)

func writeRPG(t *testing.T, path, rawJSON, variant string) {
	t.Helper()
	packed, err := summary.PackRPGMaker([]byte(rawJSON), variant)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, packed, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readRPG(t *testing.T, data []byte) (string, string) {
	t.Helper()
	raw, variant, ok := summary.UnpackRPGMaker(data)
	if !ok {
		t.Fatalf("file is not a readable RPG Maker save: %q", data)
	}
	return string(raw), variant
}

func decodeRPGJSON(t *testing.T, data []byte) ([]any, string) {
	t.Helper()
	raw, variant := readRPG(t, data)
	var arr []any
	if err := json.Unmarshal([]byte(raw), &arr); err != nil {
		t.Fatalf("unmarshal RPG Maker JSON %q: %v", raw, err)
	}
	return arr, variant
}

func decodeRPGGlobalFile(t *testing.T, path string) ([]any, string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return decodeRPGJSON(t, data)
}

type rpgVariant struct {
	name    string
	ext     string
	variant string
}

var rpgVariants = []rpgVariant{
	{"MV", "rpgsave", "MV"},
	{"MZ", "rmmzsave", "MZ"},
}

func TestRestoreFilesUpdatesRPGMakerGlobalForMVAndMZ(t *testing.T) {
	for _, tc := range rpgVariants {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			save := filepath.Join(f.home, "saves", "Knight")
			writeRPG(t, filepath.Join(save, "file1."+tc.ext), `{"title":"slot1-v1"}`, tc.variant)
			writeRPG(t, filepath.Join(save, "file2."+tc.ext), `{"title":"slot2-v1"}`, tc.variant)
			writeRPG(t, filepath.Join(save, "global."+tc.ext),
				`[null,{"title":"slot1-v1"},{"title":"slot2-v1"}]`, tc.variant)
			g := f.add(save)
			back, err := f.svc.SyncBackup(g.ID)
			if err != nil {
				t.Fatal(err)
			}

			writeRPG(t, filepath.Join(save, "file1."+tc.ext), `{"title":"slot1-v2"}`, tc.variant)
			writeRPG(t, filepath.Join(save, "file2."+tc.ext), `{"title":"slot2-v2"}`, tc.variant)
			writeRPG(t, filepath.Join(save, "global."+tc.ext),
				`[null,{"title":"slot1-v2"},{"title":"slot2-v2"},{"title":"slot3-local"}]`, tc.variant)

			res, err := f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"file1." + tc.ext})
			if err != nil {
				t.Fatal(err)
			}
			if res.KeptID == "" {
				t.Fatal("the current save should have been kept first")
			}
			if raw, _ := readRPG(t, mustRead(t, filepath.Join(save, "file1."+tc.ext))); raw != `{"title":"slot1-v1"}` {
				t.Errorf("file1 raw = %q, want snapshot content", raw)
			}
			if raw, _ := readRPG(t, mustRead(t, filepath.Join(save, "file2."+tc.ext))); raw != `{"title":"slot2-v2"}` {
				t.Errorf("file2 raw = %q, want untouched local content", raw)
			}
			global, variant := decodeRPGGlobalFile(t, filepath.Join(save, "global."+tc.ext))
			want := []any{
				nil,
				map[string]any{"title": "slot1-v1"},
				map[string]any{"title": "slot2-v2"},
				map[string]any{"title": "slot3-local"},
			}
			if !reflect.DeepEqual(global, want) {
				t.Errorf("global = %#v, want %#v", global, want)
			}
			if variant != tc.variant {
				t.Errorf("global variant = %q, want %q", variant, tc.variant)
			}

			keptContent := f.snapshotContent(res.KeptID)
			if raw, _ := readRPG(t, []byte(keptContent["global."+tc.ext])); raw != `[null,{"title":"slot1-v2"},{"title":"slot2-v2"},{"title":"slot3-local"}]` {
				t.Errorf("kept global raw = %q, want the local index from before restoring", raw)
			}
			if got := f.get(g.ID).Snapshots; len(got) != 2 {
				t.Errorf("snapshots = %d, want the backup and the kept copy", len(got))
			}
			if got := neighbours(save); len(got) != 1 {
				t.Errorf("the staging dir should be cleaned up, found %v", got)
			}
		})
	}
}

func TestRestoreFilesCreatesMissingRPGMakerGlobal(t *testing.T) {
	for _, tc := range rpgVariants {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			save := filepath.Join(f.home, "saves", "Knight")
			writeRPG(t, filepath.Join(save, "file1."+tc.ext), `{"title":"slot1-v1"}`, tc.variant)
			writeRPG(t, filepath.Join(save, "file2."+tc.ext), `{"title":"slot2-v1"}`, tc.variant)
			writeRPG(t, filepath.Join(save, "global."+tc.ext),
				`[null,{"title":"slot1-v1"},{"title":"slot2-v1"}]`, tc.variant)
			g := f.add(save)
			back, err := f.svc.SyncBackup(g.ID)
			if err != nil {
				t.Fatal(err)
			}

			if err := os.Remove(filepath.Join(save, "global."+tc.ext)); err != nil {
				t.Fatal(err)
			}
			writeRPG(t, filepath.Join(save, "file1."+tc.ext), `{"title":"slot1-v2"}`, tc.variant)
			writeRPG(t, filepath.Join(save, "file2."+tc.ext), `{"title":"slot2-v2"}`, tc.variant)

			if _, err := f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"file2." + tc.ext}); err != nil {
				t.Fatal(err)
			}
			if raw, _ := readRPG(t, mustRead(t, filepath.Join(save, "file1."+tc.ext))); raw != `{"title":"slot1-v2"}` {
				t.Errorf("file1 raw = %q, want untouched local content", raw)
			}
			if raw, _ := readRPG(t, mustRead(t, filepath.Join(save, "file2."+tc.ext))); raw != `{"title":"slot2-v1"}` {
				t.Errorf("file2 raw = %q, want snapshot content", raw)
			}
			global, _ := decodeRPGGlobalFile(t, filepath.Join(save, "global."+tc.ext))
			want := []any{nil, nil, map[string]any{"title": "slot2-v1"}}
			if !reflect.DeepEqual(global, want) {
				t.Errorf("new global = %#v, want %#v", global, want)
			}
		})
	}
}

func TestRestoreFilesAbortsOnCorruptRPGMakerGlobal(t *testing.T) {
	t.Run("bad local global", func(t *testing.T) {
		f := newFixture(t)
		save := filepath.Join(f.home, "saves", "Knight")
		writeRPG(t, filepath.Join(save, "file1.rpgsave"), `{"title":"slot1-v1"}`, "MV")
		writeRPG(t, filepath.Join(save, "global.rpgsave"),
			`[null,{"title":"slot1-v1"}]`, "MV")
		g := f.add(save)
		back, err := f.svc.SyncBackup(g.ID)
		if err != nil {
			t.Fatal(err)
		}

		writeRPG(t, filepath.Join(save, "file1.rpgsave"), `{"title":"slot1-v2"}`, "MV")
		f.write(filepath.Join(save, "global.rpgsave"), "not a save file")

		_, err = f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"file1.rpgsave"})
		if err == nil || !strings.Contains(err.Error(), "读档索引") || !strings.Contains(err.Error(), "没有改动") {
			t.Fatalf("err = %v, want an abort due to the bad local index and no changes", err)
		}
		if raw, _ := readRPG(t, mustRead(t, filepath.Join(save, "file1.rpgsave"))); raw != `{"title":"slot1-v2"}` {
			t.Errorf("file1 was touched: %q", raw)
		}
		if got := f.read(filepath.Join(save, "global.rpgsave")); got != "not a save file" {
			t.Errorf("local global was touched: %q", got)
		}
		if got := f.get(g.ID).Snapshots; len(got) != 1 {
			t.Errorf("snapshots = %d, want just the original backup", len(got))
		}
		if got := neighbours(save); len(got) != 1 {
			t.Errorf("the staging dir should be cleaned up, found %v", got)
		}
	})

	t.Run("bad snapshot global", func(t *testing.T) {
		f := newFixture(t)
		save := filepath.Join(f.home, "saves", "Knight")
		writeRPG(t, filepath.Join(save, "file1.rpgsave"), `{"title":"slot1-v1"}`, "MV")
		writeRPG(t, filepath.Join(save, "global.rpgsave"), `{"not":"an array"}`, "MV")
		g := f.add(save)
		back, err := f.svc.SyncBackup(g.ID)
		if err != nil {
			t.Fatal(err)
		}

		writeRPG(t, filepath.Join(save, "file1.rpgsave"), `{"title":"slot1-v2"}`, "MV")
		writeRPG(t, filepath.Join(save, "global.rpgsave"),
			`[null,{"title":"slot1-v2"}]`, "MV")

		_, err = f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"file1.rpgsave"})
		if err == nil || !strings.Contains(err.Error(), "读档索引格式不对") || !strings.Contains(err.Error(), "没有改动") {
			t.Fatalf("err = %v, want an abort due to the bad snapshot index", err)
		}
		if raw, _ := readRPG(t, mustRead(t, filepath.Join(save, "file1.rpgsave"))); raw != `{"title":"slot1-v2"}` {
			t.Errorf("file1 was touched: %q", raw)
		}
		global, _ := decodeRPGGlobalFile(t, filepath.Join(save, "global.rpgsave"))
		if want := []any{nil, map[string]any{"title": "slot1-v2"}}; !reflect.DeepEqual(global, want) {
			t.Errorf("local global = %#v, want %#v", global, want)
		}
		if got := f.get(g.ID).Snapshots; len(got) != 1 {
			t.Errorf("snapshots = %d, want just the original backup", len(got))
		}
	})
}

func TestRestoreFilesRestoresExplicitlySelectedGlobalWithoutMerge(t *testing.T) {
	f := newFixture(t)
	save := filepath.Join(f.home, "saves", "Knight")
	writeRPG(t, filepath.Join(save, "file1.rpgsave"), `{"title":"slot1-v1"}`, "MV")
	writeRPG(t, filepath.Join(save, "global.rpgsave"),
		`[null,{"title":"slot1-v1"}]`, "MV")
	g := f.add(save)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}

	writeRPG(t, filepath.Join(save, "file1.rpgsave"), `{"title":"slot1-v2"}`, "MV")
	writeRPG(t, filepath.Join(save, "global.rpgsave"),
		`[null,{"title":"slot1-v2"},{"title":"slot2-local"}]`, "MV")

	if _, err := f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"file1.rpgsave", "global.rpgsave"}); err != nil {
		t.Fatal(err)
	}
	global, _ := decodeRPGGlobalFile(t, filepath.Join(save, "global.rpgsave"))
	want := []any{nil, map[string]any{"title": "slot1-v1"}}
	if !reflect.DeepEqual(global, want) {
		t.Errorf("explicitly restored global = %#v, want verbatim snapshot %#v", global, want)
	}
}

func TestRestoreFilesMergesMultipleRPGSlotsInOneGlobal(t *testing.T) {
	f := newFixture(t)
	save := filepath.Join(f.home, "saves", "Knight")
	writeRPG(t, filepath.Join(save, "file1.rpgsave"), `{"title":"slot1-v1"}`, "MV")
	writeRPG(t, filepath.Join(save, "file2.rpgsave"), `{"title":"slot2-v1"}`, "MV")
	writeRPG(t, filepath.Join(save, "global.rpgsave"),
		`[null,{"title":"slot1-v1"},{"title":"slot2-v1"}]`, "MV")
	g := f.add(save)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}

	writeRPG(t, filepath.Join(save, "file1.rpgsave"), `{"title":"slot1-v2"}`, "MV")
	writeRPG(t, filepath.Join(save, "file2.rpgsave"), `{"title":"slot2-v2"}`, "MV")
	writeRPG(t, filepath.Join(save, "global.rpgsave"),
		`[null,{"title":"slot1-v2"},{"title":"slot2-v2"},{"title":"slot3-local"}]`, "MV")

	if _, err := f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"file1.rpgsave", "file2.rpgsave"}); err != nil {
		t.Fatal(err)
	}
	global, _ := decodeRPGGlobalFile(t, filepath.Join(save, "global.rpgsave"))
	want := []any{
		nil,
		map[string]any{"title": "slot1-v1"},
		map[string]any{"title": "slot2-v1"},
		map[string]any{"title": "slot3-local"},
	}
	if !reflect.DeepEqual(global, want) {
		t.Errorf("global = %#v, want %#v", global, want)
	}
}

func TestRestoreFilesLegacyRPGMakerDoesNotTouchGlobal(t *testing.T) {
	f := newFixture(t)
	save := filepath.Join(f.home, "saves", "OldKnight")
	f.write(filepath.Join(save, "Save1.rvdata2"), "save-v1")
	f.write(filepath.Join(save, "global.rvdata2"), "global-v1")
	g := f.add(save)
	back, err := f.svc.SyncBackup(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(save, "Save1.rvdata2"), "save-v2")
	f.write(filepath.Join(save, "global.rvdata2"), "global-v2")

	if _, err := f.svc.RestoreFiles(g.ID, back.SnapshotID, []string{"Save1.rvdata2"}); err != nil {
		t.Fatal(err)
	}
	if got := f.read(filepath.Join(save, "Save1.rvdata2")); got != "save-v1" {
		t.Errorf("Save1.rvdata2 = %q, want save-v1", got)
	}
	if got := f.read(filepath.Join(save, "global.rvdata2")); got != "global-v2" {
		t.Errorf("legacy global.rvdata2 was touched: %q", got)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
