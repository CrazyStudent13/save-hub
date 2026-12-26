// 启动游戏：让用户能当场验证一款游戏到底装没装——启动得起来就是装了。
package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

// LaunchGame 启动一款游戏。Steam 游戏走 steam:// 协议，让 Steam 自己处理 DRM 和更新；
// 其他游戏在安装目录里挑一个最像主程序的 exe 直接运行。
// 启动成功后把游戏标成已确认：能从自己的安装目录启动起来，就说明这确实是装着的游戏，
// 界面不用再拿「未确认」提醒。启动失败时什么都不会改。
func (s *Service) LaunchGame(gameID string) error {
	if err := s.store.Err(); err != nil {
		return err
	}
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	if g.SteamAppID != "" {
		if s.openURL == nil {
			return errors.New("没有接上系统的打开方式")
		}
		// 协议交给系统后就算启动成功；Steam 没装时这里会报错，原样告诉用户。
		if err := s.openURL("steam://rungameid/" + g.SteamAppID); err != nil {
			return err
		}
		s.confirmLaunched(g)
		return nil
	}
	if g.InstallDir == "" {
		return errors.New("不知道这款游戏装在哪里，启动不了")
	}
	exe, err := pickLauncherExe(g.InstallDir, g.Name)
	if err != nil {
		return err
	}
	if err := s.startProc(exe, g.InstallDir); err != nil {
		return err
	}
	s.confirmLaunched(g)
	return nil
}

// confirmLaunched 在游戏启动之后把它标成已确认。已经确认过的不再写盘。
// 游戏都已经启动了，这个标记只是界面上的提示，写不进去也不该报成启动失败。
func (s *Service) confirmLaunched(g store.Game) {
	if g.Trusted {
		return
	}
	_ = s.store.ConfirmGame(g.ID)
}

// pickLauncherExe 在安装目录的顶层挑一个最像游戏主程序的 exe：跳过名字带
// uninstall、crash、setup、redist 的安装器和杂项；和游戏名对得上的优先，
// 对不上就取最大的那个——主程序通常也是顶层最大的 exe。
func pickLauncherExe(dir, gameName string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("读不了安装目录 %s：%w", dir, err)
	}
	type cand struct {
		path  string
		size  int64
		score int // 名字和游戏对得上的排前面
	}
	var cands []cand
	want := compactName(gameName)
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		base := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
		if strings.Contains(base, "uninstall") || strings.Contains(base, "crash") ||
			strings.Contains(base, "setup") || strings.Contains(base, "redist") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		score := 0
		if have := compactName(base); want != "" && have != "" {
			if have == want {
				score = 2
			} else if strings.Contains(have, want) || strings.Contains(want, have) {
				score = 1
			}
		}
		cands = append(cands, cand{path: filepath.Join(dir, e.Name()), size: info.Size(), score: score})
	}
	if len(cands) == 0 {
		return "", errors.New("在安装目录里没找到能启动的程序")
	}
	slices.SortStableFunc(cands, func(a, b cand) int {
		if a.score != b.score {
			return b.score - a.score
		}
		if a.size != b.size {
			if a.size < b.size {
				return 1
			}
			return -1
		}
		return strings.Compare(a.path, b.path)
	})
	return cands[0].path, nil
}

// compactName 把名字压成小写字母和数字，游戏名和 exe 名比对时用：
// 「Dark Land Chronicle」和「DarkLandChronicle」就算对上了。
func compactName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// startProcess 把 exe 拉起来。启动了就不等它结束——游戏一跑几个小时，等着没有意义。
func startProcess(exePath, dir string) error {
	cmd := exec.Command(exePath)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动不了：%w", err)
	}
	go cmd.Wait()
	return nil
}
