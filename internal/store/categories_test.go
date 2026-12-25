package store

import (
	"errors"
	"slices"
	"testing"
)

func TestCategoriesManageTheirReferences(t *testing.T) {
	f := open(t)
	quest := f.game("Sample Quest")
	racing := f.game("Sample Racing")

	// 两个分类，顺序就是创建的顺序。
	rpg, err := f.s.CreateCategory("  角色扮演  ")
	if err != nil || rpg != "角色扮演" {
		t.Fatalf("CreateCategory = %q, %v; want the name trimmed", rpg, err)
	}
	puzzle, err := f.s.CreateCategory("益智解谜")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.s.Library().Categories; !slices.Equal(got, []string{rpg, puzzle}) {
		t.Errorf("categories = %v, want [%s %s]", got, rpg, puzzle)
	}

	// 重复的名字不要。
	if _, err := f.s.CreateCategory(rpg); err == nil {
		t.Error("CreateCategory should refuse a duplicate")
	}

	// 给游戏挂分类：重复的去掉，顺序按总名单排。
	if err := f.s.SetGameCategories(quest.ID, []string{puzzle, rpg, puzzle}); err != nil {
		t.Fatalf("SetGameCategories: %v", err)
	}
	if got := f.get(quest.ID).Categories; !slices.Equal(got, []string{rpg, puzzle}) {
		t.Errorf("quest categories = %v, want [%s %s]", got, rpg, puzzle)
	}

	// 总名单里没有的分类挂不上。
	if err := f.s.SetGameCategories(racing.ID, []string{"没有的分类"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetGameCategories with an unknown name = %v, want ErrNotFound", err)
	}
	if err := f.s.SetGameCategories("no-such-game", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetGameCategories on an unknown game = %v, want ErrNotFound", err)
	}

	// 改名连带游戏里的引用。
	if err := f.s.RenameCategory(puzzle, "解谜"); err != nil {
		t.Fatalf("RenameCategory: %v", err)
	}
	if got := f.get(quest.ID).Categories; !slices.Equal(got, []string{rpg, "解谜"}) {
		t.Errorf("quest categories = %v, want the renamed one kept", got)
	}
	// 改成已有的名字不要。
	if err := f.s.RenameCategory(rpg, "解谜"); err == nil {
		t.Error("RenameCategory should refuse a duplicate")
	}
	// 改成自己的名字可以，等于没改。
	if err := f.s.RenameCategory(rpg, rpg); err != nil {
		t.Errorf("RenameCategory to itself = %v, want no error", err)
	}
	if err := f.s.RenameCategory("没有的分类", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("RenameCategory on an unknown category = %v, want ErrNotFound", err)
	}

	// 挪动：解谜上移到最前面。
	if err := f.s.MoveCategory("解谜", true); err != nil {
		t.Fatalf("MoveCategory: %v", err)
	}
	if got := f.s.Library().Categories; !slices.Equal(got, []string{"解谜", rpg}) {
		t.Errorf("categories = %v, want the moved order", got)
	}
	// 到头了再挪要拒绝。
	if err := f.s.MoveCategory("解谜", true); err == nil {
		t.Error("MoveCategory should refuse to go past the top")
	}
	if err := f.s.MoveCategory(rpg, false); err == nil {
		t.Error("MoveCategory should refuse to go past the bottom")
	}
	if err := f.s.MoveCategory("没有的分类", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("MoveCategory on an unknown category = %v, want ErrNotFound", err)
	}

	// 删除只摘标签，游戏和存档不动。
	if err := f.s.DeleteCategory(rpg); err != nil {
		t.Fatalf("DeleteCategory: %v", err)
	}
	if got := f.s.Library().Categories; !slices.Equal(got, []string{"解谜"}) {
		t.Errorf("categories = %v, want only 解谜 left", got)
	}
	if got := f.get(quest.ID).Categories; !slices.Equal(got, []string{"解谜"}) {
		t.Errorf("quest categories = %v, want the deleted tag gone", got)
	}
	if got := f.get(racing.ID).Categories; len(got) != 0 {
		t.Errorf("racing categories = %v, want none", got)
	}
	if err := f.s.DeleteCategory(rpg); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteCategory twice = %v, want ErrNotFound", err)
	}
}

func TestCategoryListSurvivesAReopen(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	quest, err := s.AddGame(Game{Name: "Sample Quest", Path: "games/quest"})
	if err != nil {
		t.Fatal(err)
	}
	name, err := s.CreateCategory("角色扮演")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetGameCategories(quest.ID, []string{name}); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	lib := reopened.Library()
	if !slices.Equal(lib.Categories, []string{name}) {
		t.Errorf("categories after reopen = %v, want [%s]", lib.Categories, name)
	}
	got, ok := lib.Find(quest.ID)
	if !ok || !slices.Equal(got.Categories, []string{name}) {
		t.Errorf("quest categories after reopen = %v, %v; want [%s]", got.Categories, ok, name)
	}
}
