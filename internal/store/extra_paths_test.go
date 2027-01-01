package store

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGameSavePathsDedupesAndKeepsOrder(t *testing.T) {
	g := Game{
		Path:       filepath.Join("games", "Knight"),
		ExtraPaths: []string{filepath.Join("games", "Knight-b"), filepath.Join("games", "Knight-a"), filepath.Join("games", "Knight-b"), filepath.Join("games", "Knight"), ""},
	}
	want := []string{filepath.Join("games", "Knight"), filepath.Join("games", "Knight-b"), filepath.Join("games", "Knight-a")}
	if got := g.SavePaths(); !slices.Equal(got, want) {
		t.Fatalf("SavePaths = %v, want %v", got, want)
	}
}

func TestExtraPathsAndSnapshotRootsPersist(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	saveA := filepath.Join(root, "saves", "save")
	saveB := filepath.Join(root, "saves", "save_b")
	saveC := filepath.Join(root, "saves", "save_c")
	g, err := s.AddGame(Game{
		Name:       "TwoDirs",
		Path:       saveA,
		ExtraPaths: []string{" " + saveB + " ", saveB, saveA, saveC},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{saveB, saveC}; !slices.Equal(g.ExtraPaths, want) {
		t.Fatalf("cleaned ExtraPaths = %v, want %v", g.ExtraPaths, want)
	}
	stage, err := s.TempDirFor(g)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "slot1.dat"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	roots := []SnapshotRoot{{Index: 0, Prefix: "save"}, {Index: 2, Prefix: "save_c"}}
	snap, err := s.AddSnapshot(g.ID, g.Slots[0].ID, Snapshot{Origin: OriginBackup, Roots: roots}, stage)
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	loaded, ok := reopened.Library().Find(g.ID)
	if !ok {
		t.Fatal("game disappeared after reopening")
	}
	if want := []string{saveA, saveB, saveC}; !slices.Equal(loaded.SavePaths(), want) {
		t.Fatalf("SavePaths after reopen = %v, want %v", loaded.SavePaths(), want)
	}
	got, ok := loaded.Snapshot(snap.ID)
	if !ok {
		t.Fatal("snapshot disappeared after reopening")
	}
	if !slices.Equal(got.Roots, roots) {
		t.Fatalf("Roots after reopen = %+v, want %+v", got.Roots, roots)
	}
}
