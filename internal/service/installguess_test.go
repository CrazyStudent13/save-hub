package service

import (
	"path/filepath"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/scan"
)

// 安装目录名和存档目录名对不上时，用安装目录顶层 exe 的名字匹配游戏名。
func TestGuessInstallDirByExe(t *testing.T) {
	install := filepath.Join(`D:\Games`, "游戏启动在这里面")
	guesses := []scan.DirGuess{
		{Key: scan.NormName("游戏启动在这里面"), Path: install, Exes: []string{"runawaygirl", "dxsetup"}},
		{Key: scan.NormName("Other"), Path: filepath.Join(`D:\Games`, "Other"), Exes: []string{"othergame"}},
	}
	if got := guessInstallDirFull("The Runaway Girl And Me", guesses); got != install {
		t.Errorf("guessInstallDirFull = %q, want %q", got, install)
	}

	// 目录名能对上的优先，不被另一个同 exe 名的目录抢走。
	nameMatch := filepath.Join(`D:\Games`, "Name Match")
	guesses = append(guesses, scan.DirGuess{Key: scan.NormName("Name Match"), Path: nameMatch, Exes: []string{"unrelated"}})
	if got := guessInstallDirFull("Name Match", guesses); got != nameMatch {
		t.Errorf("guessInstallDirFull = %q, want the name match %q", got, nameMatch)
	}

	// 同一个 exe 名出现在两个目录里，不猜。
	two := []scan.DirGuess{
		{Path: `D:\a`, Exes: []string{"runawaygirl"}},
		{Path: `D:\b`, Exes: []string{"runawaygirl"}},
	}
	if got := guessInstallDirFull("The Runaway Girl And Me", two); got != "" {
		t.Errorf("ambiguous exe match should be skipped, got %q", got)
	}

	// 通用 exe 名不拿来匹配。
	generic := []scan.DirGuess{{Path: `D:\Programs`, Exes: []string{"game", "launcher", "unins000"}}}
	if got := guessInstallDirFull("Game Launcher", generic); got != "" {
		t.Errorf("generic exe names should be ignored, got %q", got)
	}
}
