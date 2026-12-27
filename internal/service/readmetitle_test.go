package service

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

func writeReadmeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadmeLocalizedTitles(t *testing.T) {
	root := t.TempDir()
	outer := filepath.Join(root, "[PC]示例游戏安装目录")
	install := filepath.Join(outer, "游戏启动在这里面")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	writeReadmeFile(t, outer, "readme_cns.txt", "\uFEFF■ 官方简体标题 (Multi Language) Ver 1.05 2024/03/01\n----------------------------------------\n■前言\n正文")
	writeReadmeFile(t, outer, "readme_cnt.txt", "\uFEFF■ 官方繁體標題 (Multi Language) Ver 1.05 2024/03/01\n----------------------------------------\n")
	writeReadmeFile(t, outer, "readme_en.txt", "\uFEFF■ Official English Title (Multi Language) Ver 1.05 2024/03/01\n")
	writeReadmeFile(t, outer, "readme_jp.txt", "■ 公式日本語タイトル Ver 2.00\n")
	writeReadmeFile(t, outer, "readme_kr.txt", "■ 공식 한국어 제목 (Multi Language) Ver 1.05 2024/03/01\n")
	writeReadmeFile(t, outer, "readme.txt", "■ 没有语言后缀的标题\n")

	got := readmeLocalizedTitles(install)
	want := map[string]string{
		"schinese": "官方简体标题",
		"tchinese": "官方繁體標題",
		"english":  "Official English Title",
		"japanese": "公式日本語タイトル",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("readmeLocalizedTitles = %v, want %v", got, want)
	}
}

func TestReadmeLanguageCodes(t *testing.T) {
	cases := map[string]string{
		"readme_cns.txt":    "schinese",
		"Readme_zh-CN.md":   "schinese",
		"readme_zh_TW.txt":  "tchinese",
		"readme_en.txt":     "english",
		"readme_jpn.txt":    "japanese",
		"readme_kr.txt":     "",
		"readme.txt":        "",
		"readme_fr.txt":     "",
		"notes_cns.txt":     "",
		"readme_cns.pdf":    "",
		"readme_english.md": "english",
	}
	for file, want := range cases {
		if got := readmeLanguage(file); got != want {
			t.Errorf("readmeLanguage(%q) = %q, want %q", file, got, want)
		}
	}
}

func TestExtractReadmeTitle(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"注释行和分隔线后面的标题", "//---------------------------------------\n// 示例游戏 副标题（完整版）\n// 使用说明书 version 1.3.7\n//---------------------------------------\n", "示例游戏 副标题（完整版）"},
		{"英文标题和语言版本标注", "■ Official Title (Multi Language) Ver 1.05 2024/03/01\n", "Official Title"},
		{"中文标题和版本号", "■ 示例游戏 Ver1.2\n", "示例游戏"},
		{"栏目名开头就不取正文", "// 使用说明书\n// 真正的标题\n", ""},
		{"前言开头不把正文当标题", "前言\n正文\n", ""},
		{"只有标题", "■ 只有标题", "只有标题"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractReadmeTitle(tc.text); got != tc.want {
				t.Errorf("extractReadmeTitle(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

// 游戏自带的多语言 readme 优先于安装目录名；Steam 已有标题再优先于 readme。
func TestGameLocalizedNamesPrefersReadmeOverInstallFolder(t *testing.T) {
	root := t.TempDir()
	outer := filepath.Join(root, "[PC]目录兜底标题Ver1.05")
	install := filepath.Join(outer, "游戏启动在这里面")
	writeReadmeFile(t, outer, "readme_cns.txt", "■ 官方简体标题 (Multi Language) Ver 1.05\n")
	writeReadmeFile(t, outer, "readme_cnt.txt", "■ 官方繁體標題 (Multi Language) Ver 1.05\n")
	writeReadmeFile(t, outer, "readme_en.txt", "■ Official Title (Multi Language) Ver 1.05\n")

	g := store.Game{Name: "Some English Name", InstallDir: install}
	got := gameLocalizedNames(g)
	if got["schinese"] != "官方简体标题" || got["tchinese"] != "官方繁體標題" || got["english"] != "Official Title" {
		t.Errorf("localized names = %v, want the bundled readme titles", got)
	}
	if got["schinese"] == "目录兜底标题" {
		t.Error("the install folder fallback should not win over the bundled readme")
	}

	g.LocalizedNames = map[string]string{"schinese": "Steam 中文标题"}
	got = gameLocalizedNames(g)
	if got["schinese"] != "Steam 中文标题" {
		t.Errorf("schinese = %q, the stored Steam title should win", got["schinese"])
	}
	if got["tchinese"] != "官方繁體標題" || got["english"] != "Official Title" {
		t.Errorf("localized names = %v, missing titles should still come from the readme", got)
	}

	edited := store.Game{Name: "Some English Name", InstallDir: install, NameEdited: true}
	if got := gameLocalizedNames(edited); len(got) != 0 {
		t.Errorf("edited game names = %v, want no derived titles", got)
	}
}
