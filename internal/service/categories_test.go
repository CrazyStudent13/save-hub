package service

import (
	"errors"
	"slices"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

func TestCategoriesFlowThroughTheService(t *testing.T) {
	f := newFixture(t)
	quest := f.add(f.newSaveDir("Sample Quest", "v1"))
	racing := f.add(f.newSaveDir("Sample Racing", "v1"))

	if _, err := f.svc.CreateCategory("角色扮演"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateCategory("解谜"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetGameCategories(quest.ID, []string{"解谜", "角色扮演"}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetGameCategories(racing.ID, []string{"角色扮演"}); err != nil {
		t.Fatal(err)
	}

	// 列表按显示顺序给出，带各自的游戏数。
	cats, err := f.svc.ListCategories()
	if err != nil {
		t.Fatal(err)
	}
	want := []CategoryView{{Name: "角色扮演", Count: 2}, {Name: "解谜", Count: 1}}
	if !slices.Equal(cats, want) {
		t.Errorf("ListCategories = %v, want %v", cats, want)
	}

	// 游戏视图里带着分类，顺序按总名单排。
	games, err := f.svc.ListGames()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]GameView{}
	for _, g := range games {
		byName[g.Name] = g
	}
	if got := byName["Sample Quest"].Categories; !slices.Equal(got, []string{"角色扮演", "解谜"}) {
		t.Errorf("quest view categories = %v, want the library order", got)
	}
	if got := byName["Sample Racing"].Categories; !slices.Equal(got, []string{"角色扮演"}) {
		t.Errorf("racing view categories = %v, want [角色扮演]", got)
	}

	// 改名连带视图。
	if err := f.svc.RenameCategory("解谜", "益智"); err != nil {
		t.Fatal(err)
	}
	games, _ = f.svc.ListGames()
	for _, g := range games {
		if g.ID == quest.ID && !slices.Equal(g.Categories, []string{"角色扮演", "益智"}) {
			t.Errorf("quest view categories after rename = %v", g.Categories)
		}
	}

	// 挪动改的是显示顺序：联机往前挪一位，和它前面的互换。
	if _, err := f.svc.CreateCategory("联机"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.MoveCategory("联机", true); err != nil {
		t.Fatal(err)
	}
	cats, _ = f.svc.ListCategories()
	if cats[1].Name != "联机" || cats[2].Name != "益智" {
		t.Errorf("order after the move = %v %v, want 联机 swapped with 益智", cats[1].Name, cats[2].Name)
	}

	// 删除只摘标签。
	if err := f.svc.DeleteCategory("益智"); err != nil {
		t.Fatal(err)
	}
	cats, _ = f.svc.ListCategories()
	if len(cats) != 2 || cats[0].Name != "角色扮演" || cats[0].Count != 2 || cats[1].Name != "联机" || cats[1].Count != 0 {
		t.Errorf("ListCategories after delete = %v, want the two left with correct counts", cats)
	}
	games, _ = f.svc.ListGames()
	for _, g := range games {
		if g.ID == quest.ID && slices.Contains(g.Categories, "益智") {
			t.Error("the deleted category should be off the game")
		}
	}

	// 打不开的存储什么都做不了。
	broken := New(store.Broken(errors.New("存档库索引已损坏")), f.roots, f.env)
	if _, err := broken.ListCategories(); err == nil {
		t.Error("ListCategories should report a broken store")
	}
	if _, err := broken.CreateCategory("x"); err == nil {
		t.Error("CreateCategory should report a broken store")
	}
}
