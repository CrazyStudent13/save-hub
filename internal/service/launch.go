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

// LaunchResult 是一次「启动」的结果：要么已经启动，要么在等玩家选程序。
type LaunchResult struct {
	Launched bool     `json:"launched"` // 这次有没有真的启动
	ViaSteam bool     `json:"viaSteam"` // Steam 游戏：交给 Steam 启动，这时 Exe 为空
	Exe      string   `json:"exe"`      // 已经启动或将要启动的程序，安装目录下的文件名
	Guess    bool     `json:"guess"`    // 没有启动：名字没对上，Exe 是按「顶层最大的 exe」猜的，等玩家确认
	Picked   bool     `json:"picked"`   // Exe 是玩家以前指定过的
	Exes     []string `json:"exes"`     // 安装目录顶层能选的程序，最像主程序的在前，给玩家挑
}

// LaunchGame 启动一款游戏。Steam 游戏走 steam:// 协议，让 Steam 自己处理 DRM 和更新；
// 其他游戏运行安装目录里的一个 exe，挑法见 chooseLauncher：玩家指定过的优先，其次名字和
// 游戏名对得上的，最后才是顶层最大的那个。
//
// 轮到「最大的那个」、而可选的程序又不止一个时，这次不启动：那是猜的，先把猜的那个和清单
// 交给界面，让玩家确认（见 SetLaunchExe）。只有一个可选的程序时不用问。
// 启动成功后把游戏标成已确认：能从自己的安装目录启动起来，就说明这确实是装着的游戏，
// 界面不用再拿「未确认」提醒。没启动或启动失败时什么都不会改。
func (s *Service) LaunchGame(gameID string) (LaunchResult, error) {
	if err := s.store.Err(); err != nil {
		return LaunchResult{}, err
	}
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return LaunchResult{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	if g.SteamAppID != "" {
		if s.openURL == nil {
			return LaunchResult{}, errors.New("没有接上系统的打开方式")
		}
		// 协议交给系统后就算启动成功；Steam 没装时这里会报错，原样告诉用户。
		if err := s.openURL("steam://rungameid/" + g.SteamAppID); err != nil {
			return LaunchResult{}, err
		}
		s.confirmLaunched(g)
		return LaunchResult{Launched: true, ViaSteam: true, Exes: []string{}}, nil
	}
	res, pick, err := s.launchChoice(g)
	if err != nil {
		return LaunchResult{}, err
	}
	if pick.guess {
		return res, nil
	}
	if err := s.startProc(pick.path, g.InstallDir); err != nil {
		return LaunchResult{}, err
	}
	s.confirmLaunched(g)
	res.Launched = true
	return res, nil
}

// LaunchChoices 告诉界面这款游戏现在点「启动」会运行哪个程序、有哪些可选的。不启动，也不改任何东西。
func (s *Service) LaunchChoices(gameID string) (LaunchResult, error) {
	if err := s.store.Err(); err != nil {
		return LaunchResult{}, err
	}
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return LaunchResult{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	if g.SteamAppID != "" {
		return LaunchResult{ViaSteam: true, Exes: []string{}}, nil
	}
	res, _, err := s.launchChoice(g)
	return res, err
}

// SetLaunchExe 记下玩家给这款游戏指定的启动程序：之后点「启动」都运行它。exe 是安装目录下的
// 文件名，得是顶层一个能选的程序（安装器、卸载器这些不行）。传空串清掉，回到自动判断。
func (s *Service) SetLaunchExe(gameID, exe string) error {
	if err := s.store.Err(); err != nil {
		return err
	}
	if err := s.store.ReadOnly(); err != nil {
		return err
	}
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	exe = strings.TrimSpace(exe)
	if exe != "" {
		if g.InstallDir == "" {
			return errors.New("不知道这款游戏装在哪里，指定不了启动程序")
		}
		cands, err := launcherCandidates(g.InstallDir, g.Name)
		if err != nil {
			return err
		}
		matched := ""
		for _, c := range cands {
			if name := filepath.Base(c.path); strings.EqualFold(name, exe) {
				matched = name
				break
			}
		}
		if matched == "" {
			return fmt.Errorf("安装目录顶层没有能启动的 %s", exe)
		}
		exe = matched // 用目录里实际的写法记下来
	}
	return s.store.SetLaunchExe(gameID, exe)
}

// launchChoice 挑出这款游戏点「启动」会运行的程序，不运行。Steam 游戏不走这里。
func (s *Service) launchChoice(g store.Game) (LaunchResult, launcherPick, error) {
	if g.InstallDir == "" {
		return LaunchResult{}, launcherPick{}, errors.New("不知道这款游戏装在哪里，启动不了")
	}
	pick, err := chooseLauncher(g.InstallDir, g.Name, g.LaunchExe)
	if err != nil {
		return LaunchResult{}, launcherPick{}, err
	}
	return LaunchResult{Exe: pick.name, Guess: pick.guess, Picked: pick.picked, Exes: pick.exes}, pick, nil
}

// confirmLaunched 在游戏启动之后把它标成已确认。已经确认过的不再写盘。
// 游戏都已经启动了，这个标记只是界面上的提示，写不进去也不该报成启动失败。
func (s *Service) confirmLaunched(g store.Game) {
	if g.Trusted {
		return
	}
	_ = s.store.ConfirmGame(g.ID)
}

// launcherPick 是安装目录里挑出来要运行的那个程序。
type launcherPick struct {
	name   string   // 文件名：记进库里、给界面看的都是它
	path   string   // 完整路径
	guess  bool     // 名字没对上，是按「顶层最大的 exe」猜的，得让玩家确认
	picked bool     // 玩家指定过的
	exes   []string // 顶层全部能选的程序，最像主程序的在前
}

// chooseLauncher 挑出 dir 里要当主程序运行的那个 exe，顺序是：玩家指定过的（文件还得在）→
// 名字和游戏名对得上的 → 顶层最大的那个。只有落到最后这种、而且可选的不止一个时才算猜。
func chooseLauncher(dir, gameName, picked string) (launcherPick, error) {
	cands, err := launcherCandidates(dir, gameName)
	if err != nil {
		return launcherPick{}, err
	}
	exes := make([]string, 0, len(cands))
	for _, c := range cands {
		exes = append(exes, filepath.Base(c.path))
	}
	if picked != "" {
		for _, c := range cands {
			if name := filepath.Base(c.path); strings.EqualFold(name, picked) {
				return launcherPick{name: name, path: c.path, picked: true, exes: exes}, nil
			}
		}
		// 指定的程序已经不在了（游戏更新换过名字，或者换过安装目录）：回到自动判断。
	}
	best := cands[0]
	return launcherPick{
		name:  filepath.Base(best.path),
		path:  best.path,
		guess: best.score == 0 && len(cands) > 1,
		exes:  exes,
	}, nil
}

// launcherCandidates 列出 dir 顶层能当主程序运行的 exe，最像的排在前面：跳过安装器和杂项
// （按确切的词判断，见 isJunkExe；unins000.exe 这种 Inno Setup 的卸载器也在内）；
// 和游戏名对得上的优先，对不上就按大小排，最大的在前——主程序通常也是顶层最大的 exe。
// 「对得上」指压缩后的名字全名相等，或者互为一部分且短的那个不少于 4 个字符：太短的名字
// （ar、go 这类）太容易碰巧是别的名字的一部分，不算。
func launcherCandidates(dir, gameName string) ([]launcherCand, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("读不了安装目录 %s：%w", dir, err)
	}
	want := compactName(gameName)
	var cands []launcherCand
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		base := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
		if isJunkExe(base) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		cands = append(cands, launcherCand{path: filepath.Join(dir, e.Name()), size: info.Size(), score: nameMatch(compactName(base), want)})
	}
	if len(cands) == 0 {
		return nil, errors.New("在安装目录里没找到能启动的程序")
	}
	slices.SortStableFunc(cands, func(a, b launcherCand) int {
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
	return cands, nil
}

// isJunkExe 判断安装目录顶层一个 exe 是不是安装器、卸载器、崩溃上报器这类不能当主程序启动的杂项。
// base 是去掉扩展名的小写文件名，按确切的词判断而不是见子串就砍：
//   - 卸载器：以 unins 开头（unins000、uninstall、uninstaller、uninst 都在内）；
//   - 崩溃上报器：名字里含 crashreport、crashhandler、crashsender、crashpad、crashdump 之一，
//     只是名字带 crash 的正常主程序（CrashBandicoot.exe 这种）照常保留；
//   - setup、redist 仍按包含算：setup.exe、gamesetup.exe、vcredist_x64.exe 都要跳过。
func isJunkExe(base string) bool {
	if strings.HasPrefix(base, "unins") {
		return true
	}
	for _, word := range []string{"crashreport", "crashhandler", "crashsender", "crashpad", "crashdump"} {
		if strings.Contains(base, word) {
			return true
		}
	}
	return strings.Contains(base, "setup") || strings.Contains(base, "redist")
}

// launcherCand 是安装目录顶层一个能当主程序运行的 exe。
type launcherCand struct {
	path  string
	size  int64
	score int // 名字和游戏对得上的排前面
}

// isGameFolder 判断一个目录是不是游戏自己的文件夹：顶层有能当主程序运行的 exe 就算。
// 绿色版、解压即玩的游戏常把存档也放在这个文件夹里，这种目录既是存档目录又是安装目录。
// 光凭这一点认安装目录是靠得住的：文件夹还在游戏就还在，整个删掉存档也跟着没了，
// 不像普通存档目录那样卸载后还留着（见 installState）。
func isGameFolder(dir string) bool {
	cands, err := launcherCandidates(dir, "")
	return err == nil && len(cands) > 0
}

// gameFolderAmong 在几个存档目录里找出自己就是游戏文件夹的那个，排在前面的优先。没有返回空串。
func gameFolderAmong(paths []string) string {
	for _, p := range paths {
		if p != "" && isGameFolder(p) {
			return p
		}
	}
	return ""
}

// nameMatch 给 exe 名和游戏名的像法打分：2 是全名相等，1 是不少于 4 个字符的一部分，0 是对不上。
// 两边都是 compactName 压过的：只剩小写字母和数字。
func nameMatch(have, want string) int {
	switch {
	case have == "" || want == "":
		return 0
	case have == want:
		return 2
	}
	shorter, longer := have, want
	if len(shorter) > len(longer) {
		shorter, longer = longer, shorter
	}
	if len(shorter) >= 4 && strings.Contains(longer, shorter) {
		return 1
	}
	return 0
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
