package service

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 更换存放位置的两种方式。
const (
	ModeSwitch  = "switch"  // 直接用新位置：那里已经有库就用它，没有就从空开始
	ModeMigrate = "migrate" // 把现有的备份搬过去
)

// 不算「文件夹里有东西」的系统小文件，Windows 会自己在文件夹里放。
var ignorableFiles = []string{"desktop.ini", "Thumbs.db"}

// DataDirCheck 是对一个候选存放位置的检查结果。problems 非空时不能选它。
type DataDirCheck struct {
	Path          string   `json:"path"`
	SameAsCurrent bool     `json:"sameAsCurrent"`
	HasLibrary    bool     `json:"hasLibrary"` // 那里已经有一个存档库
	GameCount     int      `json:"gameCount"`
	SnapshotCount int      `json:"snapshotCount"`
	Empty         bool     `json:"empty"` // 那里现在没有别的文件，或者还不存在
	Free          int64    `json:"free"`  // 所在磁盘的剩余字节数，查不到时为 -1
	Problems      []string `json:"problems"`
}

// ChangeResult 是更换存放位置之后的样子。
type ChangeResult struct {
	Storage StorageInfo `json:"storage"`
	Moved   bool        `json:"moved"`   // 这次把备份搬了过去
	Warning string      `json:"warning"` // 换成功了，但有事要告诉用户
}

// PickDataDir 弹出系统的「选择文件夹」对话框，让用户挑备份的存放位置。用户取消时返回空串。
func (s *Service) PickDataDir() (string, error) {
	if s.pickFolder == nil {
		return "", errors.New("没有接上文件夹选择对话框")
	}
	// 从现在存放位置所在的盘的根目录开始，左边的列表里能直接点到别的盘。
	start := s.store.Root()
	if start == "" {
		start = s.env.DefaultDataDir
	}
	return s.pickFolder("选择备份的存放位置", filepath.VolumeName(start)+string(filepath.Separator))
}

// 存放位置检查的两种角色。基础数据的候选（「更改位置…」）必须是个不相干的文件夹；
// 「存档位置」的候选允许就是基础数据自己或者已添加的某个存放位置，选了就是把备份集中过去。
const (
	checkAsDataDir = iota
	checkAsSavesDir
)

// CheckDataDir 检查 path 能不能当主位置（「更改位置…」用），顺带把它此刻的情况报给界面：
// 那里是不是已经有一个库、是不是空的、还剩多少空间。problems 里是拒绝的理由，界面照着提示就行。
func (s *Service) CheckDataDir(path string) (DataDirCheck, error) {
	c := s.checkStoragePath(path)
	if info, err := os.Stat(c.Path); err != nil || !info.IsDir() {
		return c, nil // 那儿没有文件夹，也就谈不上有没有库
	}
	if lib, err := store.ReadIndex(c.Path); err == nil {
		c.HasLibrary = true
		for _, g := range lib.Games {
			c.GameCount++
			c.SnapshotCount += len(g.Snapshots)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		c.Problems = append(c.Problems, "那里的存档库索引已经损坏，换个文件夹，或者先把 library.json 挪走")
	} else if !c.Empty {
		if _, err := os.Stat(store.SnapshotsPath(c.Path)); err == nil {
			c.Problems = append(c.Problems, "那里已经有一个 snapshots 文件夹却没有存档库，换一个文件夹")
		}
	}
	return c, nil
}

// checkStoragePath 做每个存放位置都要过的检查（按基础数据的候选从严）。
func (s *Service) checkStoragePath(path string) DataDirCheck {
	return s.checkStoragePathAs(path, checkAsDataDir)
}

// checkStoragePathAs 做每个存放位置都要过的检查：路径完整、不是盘符根目录、不和别的存放位置
// 或任何一款游戏的存档目录互相包含、不是系统文件夹、写得进去；顺带报上是否为空和剩余空间。
// role 决定对「就是现有目录之一」的宽严。拒绝的理由都收在 problems 里，不一个个提前返回，
// 界面一次说清。
func (s *Service) checkStoragePathAs(path string, role int) DataDirCheck {
	c := DataDirCheck{Free: -1, Problems: []string{}}
	path = filepath.Clean(strings.TrimSpace(path))
	c.Path = path
	if path == "" || path == "." || !filepath.IsAbs(path) {
		c.Problems = append(c.Problems, "请选择一个完整的路径")
		return c
	}
	if filepath.Dir(path) == path {
		// 盘符根目录直接拒绝，不去试它写不写得进去。
		c.Problems = append(c.Problems, "不能直接放在盘符根目录下，选一个文件夹")
		return c
	}

	// 和现有的存放位置不能重合，也不能互相包含。存档位置的角色放宽两条：
	// 基础数据自己和已添加的位置都可以选（选了就是把备份集中过去）。
	if cur := s.store.Root(); cur != "" {
		if sameDir(path, cur) {
			c.SameAsCurrent = true
			if role == checkAsDataDir {
				c.Problems = append(c.Problems, "这里就是现在存放的位置")
			}
		} else if overlaps(path, cur) {
			c.Problems = append(c.Problems, "它和现在存放的位置互相包含，换一个不相干的文件夹")
		}
	}
	for _, loc := range s.store.Library().Locations {
		if sameDir(path, loc.Path) {
			if role == checkAsDataDir {
				c.Problems = append(c.Problems, fmt.Sprintf("它和添加过的存放位置 %s 互相包含，换一个不相干的文件夹", loc.Path))
			}
			continue
		}
		if overlaps(path, loc.Path) {
			c.Problems = append(c.Problems, fmt.Sprintf("它和添加过的存放位置 %s 互相包含，换一个不相干的文件夹", loc.Path))
		}
	}
	// 和玩家自己设置的游戏位置也不能互相包含：备份放进游戏文件夹里，挪动、删除游戏时
	// 都会出乱子。默认的 common 就在主位置里面，那一片由上面的存放位置检查管着，这里不重复。
	if dir := s.explicitGamesDir(); dir != "" {
		if sameDir(path, dir) || overlaps(path, dir) {
			c.Problems = append(c.Problems, "它和游戏位置互相包含，换一个不相干的文件夹")
		}
	}
	for _, root := range s.systemRoots() {
		if sameDir(path, root) {
			c.Problems = append(c.Problems, "这是系统的文件夹，不适合放备份，选一个自己的文件夹")
		}
	}
	// 存放位置不能和任何一款游戏的存档目录有包含关系，否则备份会把备份自己也打进去。
	for _, g := range s.store.Library().Games {
		for _, p := range g.SavePaths() {
			switch {
			case sameDir(path, p):
				c.Problems = append(c.Problems, fmt.Sprintf("%s 的存档目录就在这里，备份会把备份自己也打进去", g.Name))
			case within(path, p):
				c.Problems = append(c.Problems, fmt.Sprintf("%s 的存档目录在它里面，备份会把备份自己也打进去", g.Name))
			case within(p, path):
				c.Problems = append(c.Problems, fmt.Sprintf("它在 %s 的存档目录里面", g.Name))
			default:
				continue
			}
			break
		}
	}

	info, err := os.Stat(path)
	switch {
	case err == nil && !info.IsDir():
		c.Problems = append(c.Problems, "这个位置是一个文件，不是文件夹")
	case err == nil:
		c.Empty = dirIsEmpty(path)
		c.Free = diskFree(path)
		if err := probeWritable(path); err != nil {
			c.Problems = append(c.Problems, "这个位置写不进去，可能没有权限，或者磁盘写保护了")
		}
	case errors.Is(err, os.ErrNotExist):
		// 文件夹还不存在：建得了建不了，要看它最近一级存在的上级。
		c.Empty = true
		parent := nearestExisting(path)
		c.Free = diskFree(parent)
		if err := probeWritable(parent); err != nil {
			c.Problems = append(c.Problems, "这个位置写不进去，可能没有权限，或者磁盘写保护了")
		}
	default:
		c.Problems = append(c.Problems, fmt.Sprintf("打不开这个位置：%v", err))
	}
	return c
}

// ChangeDataDir 把备份的存放位置换到 path。
//
// mode 是 ModeSwitch 时直接用新位置：那里已经有库就用它，没有就从空开始，原来的备份原地不动。
// mode 是 ModeMigrate 时把现有的备份搬过去，顺序是固定的，任何一步失败原来的库都照常可用：
//
//  1. 再检查一遍新位置。
//  2. 复制索引和全部快照，每一份都校验。
//  3. 打开新位置，记进设置文件。
//  4. 接过新位置，之后才删旧位置里的索引和快照。
func (s *Service) ChangeDataDir(path string, mode string) (ChangeResult, error) {
	if mode != ModeSwitch && mode != ModeMigrate {
		return ChangeResult{}, fmt.Errorf("未知的更换方式：%s", mode)
	}
	if s.env.DataDirFixed || !s.env.SettingsWritable {
		return ChangeResult{}, errors.New("存放位置是启动时指定的，不能在界面里更改")
	}
	if err := s.beginChange(); err != nil {
		return ChangeResult{}, err
	}
	defer s.endChange()

	check, err := s.CheckDataDir(path)
	if err != nil {
		return ChangeResult{}, err
	}
	if len(check.Problems) > 0 {
		return ChangeResult{}, errors.New(strings.Join(check.Problems, "；"))
	}
	old, next := s.store.Root(), check.Path
	res := ChangeResult{}
	var written []string
	if mode == ModeMigrate {
		if err := s.store.Err(); err != nil {
			return res, errors.New("现在的存储打不开，没法搬。可以改成直接切换，或者先解决它")
		}
		if check.HasLibrary {
			return res, errors.New("那个位置已经有一个存档库。想改用它就选直接切换，不然换一个空文件夹")
		}
		written, err = s.migrate(old, next, s.store.Library())
		if err != nil {
			return res, err
		}
		res.Moved = true
	}

	// 先把新位置打开，再把位置记进设置文件。这两步任何一步失败都把搬过去的东西收走，
	// 旧库一个字节都没动过，还在原地照常可用。
	st, err := store.Open(next)
	if err != nil {
		removeAll(written)
		return res, err
	}
	cur, _ := config.Load(s.env.SettingsPath)
	cur.DataDir = next
	if err := config.Save(s.env.SettingsPath, cur); err != nil {
		removeAll(written)
		return res, fmt.Errorf("新位置准备好了，但设置没保存上，所以没有换：%w", err)
	}
	// 接过新位置。这一步不会失败。
	s.store.Adopt(st)
	s.mu.Lock()
	s.settings.DataDir, s.settingsEr = next, nil
	s.mu.Unlock()
	// 新位置旁边的默认游戏位置（common）顺手建好。
	s.ensureGamesDir()

	if res.Moved {
		// 新位置已经完全顶上了，旧位置里的索引和快照才可以删。只删这两样：
		// 旧位置可能还是放设置文件的默认目录。
		if err := removeAll([]string{store.IndexPath(old), store.SnapshotsPath(old)}); err != nil {
			res.Warning = fmt.Sprintf("备份已经搬到新位置，旧位置的文件没删干净，可以手动删除：%s", old)
		}
	}
	res.Storage, _ = s.Storage()
	return res, nil
}

// migrate 把 old 里的快照和索引复制到 next，每一份备份都校验过才算搬完。
// 返回写进 next 的路径，调用方失败时拿它收拾残局。old 一个字节都不动。
// 只搬放在主位置的备份；添加过的别的存放位置里的东西原地不动，跟着索引走。
// 索引最后写：它一到，这个文件夹才是一个完整的库。
func (s *Service) migrate(old, next string, lib store.Library) ([]string, error) {
	if err := os.MkdirAll(store.SnapshotsPath(next), 0o755); err != nil {
		return nil, fmt.Errorf("在新位置建不了文件夹：%w", err)
	}
	var written []string
	fail := func(err error) ([]string, error) {
		removeAll(written)
		return nil, err
	}
	for _, g := range lib.Games {
		if g.Location != "" {
			continue
		}
		gameDir := filepath.Join(store.SnapshotsPath(next), g.DataFolder)
		for _, snap := range g.Snapshots {
			srcSnap := s.store.SnapshotDir(g, snap.ID)
			if _, err := os.Stat(srcSnap); errors.Is(err, os.ErrNotExist) {
				// 备份早就不在了，界面上本来就标着「丢失」。索引照搬，不替用户做决定。
				continue
			}
			dstSnap := store.SnapshotPath(next, g, snap.ID)
			if err := os.MkdirAll(gameDir, 0o755); err != nil {
				return fail(fmt.Errorf("在新位置建不了文件夹：%w", err))
			}
			if len(written) == 0 || written[len(written)-1] != gameDir {
				written = append(written, gameDir) // 失败时连游戏文件夹一起收走，别留空壳
			}
			written = append(written, dstSnap)
			stats, err := archive.CopyDir(srcSnap, dstSnap, MaxSourceBytes)
			if err != nil {
				return fail(fmt.Errorf("复制 %s 失败：%w", snap.ID, err))
			}
			if stats.Hash != snap.Hash {
				return fail(fmt.Errorf("%s 复制过去之后校验对不上，没有搬", snap.ID))
			}
			srcMeta := store.MetaPath(old, g, snap.ID)
			if _, err := os.Stat(srcMeta); err != nil {
				srcMeta = filepath.Join(store.SnapshotsPath(old), snap.ID+".json") // 还没挪进游戏文件夹的旧布局
				if _, err := os.Stat(srcMeta); err != nil {
					continue
				}
			}
			dstMeta := store.MetaPath(next, g, snap.ID)
			if err := copyFile(srcMeta, dstMeta); err != nil {
				return fail(fmt.Errorf("复制 %s 失败：%w", filepath.Base(srcMeta), err))
			}
			written = append(written, dstMeta)
		}
	}
	index := store.IndexPath(next)
	if err := copyFile(store.IndexPath(old), index); err != nil {
		return fail(fmt.Errorf("复制存档库索引失败：%w", err))
	}
	written = append(written, index)
	return written, nil
}

// beginChange 在换存放位置之前调用：换的期间不接备份和恢复，也不接第二次更换。
func (s *Service) beginChange() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changing {
		return errors.New("正在更换存放位置")
	}
	if s.ops > 0 {
		return errors.New("有备份或恢复还没结束，等它结束再换")
	}
	s.changing = true
	return nil
}

func (s *Service) endChange() {
	s.mu.Lock()
	s.changing = false
	s.mu.Unlock()
}

// beginOp 在备份、恢复、清理之前调用：正在换存放位置时不接；库是更新版本建的、只读时也不接，
// 免得清理删到一半才发现库里的记录删不掉。配对调用 endOp。
func (s *Service) beginOp() error {
	if err := s.store.ReadOnly(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changing {
		return errors.New("正在更换备份的存放位置，稍后再试")
	}
	s.ops++
	return nil
}

func (s *Service) endOp() {
	s.mu.Lock()
	s.ops--
	s.mu.Unlock()
}

// systemRoots 是嗅探会看的系统目录。
func (s *Service) systemRoots() []string {
	return []string{s.roots.Home, s.roots.LocalLow, s.roots.Roaming, s.roots.Local, s.roots.Documents, s.roots.SavedGames}
}

// dirIsEmpty 判断文件夹里除了系统自己放的小文件之外有没有东西。
func dirIsEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !slices.Contains(ignorableFiles, strings.ToLower(e.Name())) {
			return false
		}
	}
	return true
}

// nearestExisting 返回 path 和它各级上级里第一个存在的目录，都没有时返回空串。
func nearestExisting(path string) string {
	for dir := path; ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		if filepath.Dir(dir) == dir {
			return ""
		}
	}
}

// probeWritable 在 dir 里建一个临时文件再删掉，试试写不写得进去。
func probeWritable(dir string) error {
	if dir == "" {
		return errors.New("找不到可以写入的位置")
	}
	f, err := os.CreateTemp(dir, ".savehub-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// copyFile 复制一个文件。先写成 .part 再改名，不在目标位置留下写了一半的文件。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst + ".part")
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst + ".part")
		return err
	}
	return os.Rename(dst+".part", dst)
}

// removeAll 删掉一组文件或目录，返回第一处删不掉的地方。已经是空列表时什么都不做。
func removeAll(paths []string) error {
	for _, p := range paths {
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	return nil
}
