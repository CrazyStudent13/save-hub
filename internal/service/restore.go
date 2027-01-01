package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// RestoreResult 是一次恢复的结果。
type RestoreResult struct {
	KeptID  string `json:"keptId"`  // 恢复前自动留的那份底；本地原本没有存档时为空
	Warning string `json:"warning"` // 恢复成功了，但有事要告诉用户
}

// 替换目录时临时用的后缀，都在存档目录旁边，保证和它同一个盘。
const (
	stagingSuffix = ".savehub-staging"
	oldSuffix     = ".savehub-old"
)

// Restore 用一份快照覆盖游戏的本地存档目录。
//
// 顺序是固定的，任何一步失败都不会让本地存档停在半新半旧的状态：
//
//  1. 游戏在运行就拦下。
//  2. 校验备份里的文件和记录的校验值对得上。
//  3. 把本地当前的存档留一份底。留不了就中止，本地存档一个字节都不动。
//  4. 把备份复制到旁边的临时目录。
//  5. 原目录挪开、临时目录顶上；顶不上就把原目录挪回来。
func (s *Service) Restore(gameID string, snapshotID string) (RestoreResult, error) {
	var res RestoreResult
	if err := s.beginOp(); err != nil {
		return res, err
	}
	defer s.endOp()

	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return res, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	snap, ok := g.Snapshot(snapshotID)
	if !ok {
		return res, fmt.Errorf("%w：快照 %s", store.ErrNotFound, snapshotID)
	}
	if g.RegistryKey != "" {
		return s.restoreRegistry(g, snap)
	}
	target := g.Path
	for _, p := range g.SavePaths() {
		if err := s.checkSaveDir(p); err != nil {
			return res, err
		}
	}
	if paths := g.SavePaths(); len(paths) > 0 {
		target = paths[0]
	}

	// 1. 游戏在运行就拦下。它退出时会把内存里的进度写回去，把刚恢复的存档冲掉。
	procs, _ := s.loadProcs()
	if hits := s.running(g, procs); len(hits) > 0 {
		return res, fmt.Errorf("%w：%s。请先退出游戏再恢复", ErrGameRunning, strings.Join(hits, "、"))
	}

	// 2. 校验备份。
	if err := s.checkSnapshot(g, snap); err != nil {
		return res, err
	}

	maps, err := s.snapshotRootMaps(g, snap)
	if err != nil {
		return res, fmt.Errorf("已中止，本地存档没有改动：%w", err)
	}
	if len(snap.Roots) > 0 {
		return s.restoreMultiRoots(g, snap, maps)
	}
	target = maps[0].target

	// 3. 留底。
	if info, err := os.Stat(target); err == nil {
		if !info.IsDir() {
			return res, fmt.Errorf("存档位置现在不是一个文件夹：%s", target)
		}
		keptID, err := s.keepCurrent(g)
		if err != nil {
			return res, fmt.Errorf("已中止，本地存档没有改动：%w", err)
		}
		res.KeptID = keptID
	}

	// 4. 复制到旁边的临时目录。
	staging, old := target+stagingSuffix, target+oldSuffix
	os.RemoveAll(staging)
	os.RemoveAll(old)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return res, fmt.Errorf("已中止，本地存档没有改动：%w", err)
	}
	if _, err := archive.CopyDir(s.store.SnapshotDir(g, snap.ID), staging, MaxSourceBytes); err != nil {
		os.RemoveAll(staging)
		return res, fmt.Errorf("读取备份失败，已中止，本地存档没有改动：%w", err)
	}

	// 5. 换入。
	hadOld := dirExists(target)
	if hadOld {
		if err := s.rename(target, old); err != nil {
			os.RemoveAll(staging)
			return res, fmt.Errorf("挪不开现有的存档目录，可能有程序正在使用它。已中止，本地存档没有改动：%w", err)
		}
	}
	if err := s.rename(staging, target); err != nil {
		os.RemoveAll(staging)
		if !hadOld {
			return res, fmt.Errorf("恢复失败，本地存档没有改动：%w", err)
		}
		if rbErr := s.rename(old, target); rbErr != nil {
			return res, fmt.Errorf("恢复失败，原存档目录也没能挪回去（%v）。原存档暂存在 %s，另有一份在「留底」里", err, old)
		}
		return res, fmt.Errorf("恢复失败，已回滚到原来的存档：%w", err)
	}
	// 旧的这会儿才删。删不干净不影响结果，只是留下一些占地方的东西。
	if hadOld {
		if err := os.RemoveAll(old); err != nil {
			res.Warning = fmt.Sprintf("已恢复，但旧的存档目录没能删干净：%s", old)
		}
	}
	return res, nil
}

// snapshotRootMap 是快照里的一个根目录前缀和当前游戏存档目录的对应关系。
type snapshotRootMap struct {
	prefix string // 空表示旧快照的扁平布局
	source string // 快照里这个根目录的文件位置
	target string // 当前游戏对应的本地存档目录
}

func (m snapshotRootMap) resolve(name string) (string, bool) {
	if m.prefix == "" {
		return name, true
	}
	prefix := m.prefix + "/"
	if strings.HasPrefix(name, prefix) {
		rel := strings.TrimPrefix(name, prefix)
		if rel != "" {
			return rel, true
		}
	}
	return "", false
}

func resolveSnapshotFile(maps []snapshotRootMap, name string) (snapshotRootMap, string, bool) {
	for _, m := range maps {
		if rel, ok := m.resolve(name); ok {
			return m, rel, true
		}
	}
	return snapshotRootMap{}, "", false
}

func (s *Service) snapshotRootMaps(g store.Game, snap store.Snapshot) ([]snapshotRootMap, error) {
	paths := g.SavePaths()
	if len(paths) == 0 {
		return nil, errors.New("游戏没有存档目录")
	}
	snapDir := s.store.SnapshotDir(g, snap.ID)
	if len(snap.Roots) == 0 {
		return []snapshotRootMap{{source: snapDir, target: paths[0]}}, nil
	}
	seenIndex := map[int]bool{}
	seenPrefix := map[string]bool{}
	maps := make([]snapshotRootMap, 0, len(snap.Roots))
	for _, root := range snap.Roots {
		if root.Index < 0 || root.Index >= len(paths) {
			return nil, fmt.Errorf("备份记录的存档目录位置对不上当前游戏：%d", root.Index)
		}
		if seenIndex[root.Index] {
			return nil, errors.New("备份记录的存档目录位置有重复")
		}
		seenIndex[root.Index] = true
		prefix := strings.TrimSpace(root.Prefix)
		if prefix == "" || prefix == "." || prefix == ".." ||
			strings.ContainsAny(prefix, `/\:`) || strings.ContainsRune(prefix, 0) {
			return nil, fmt.Errorf("备份记录的存档目录前缀不对：%q", root.Prefix)
		}
		key := strings.ToLower(prefix)
		if seenPrefix[key] {
			return nil, fmt.Errorf("备份记录的存档目录前缀有重复：%s", prefix)
		}
		seenPrefix[key] = true
		maps = append(maps, snapshotRootMap{
			prefix: prefix,
			source: filepath.Join(snapDir, prefix),
			target: paths[root.Index],
		})
	}
	if len(maps) == 0 {
		return nil, errors.New("备份没有记录任何存档目录")
	}
	return maps, nil
}

func anyRestoreTargetPresent(paths []string) (bool, error) {
	present := false
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			return false, fmt.Errorf("存档位置现在不是一个文件夹：%s", p)
		}
		present = true
	}
	return present, nil
}

// restoreMultiRoots 把多目录快照按记录的索引放回各个存档目录，全部成功后一起收尾；
// 中途失败会把已经换入的目录撤掉、被挪开的原目录挪回原处。
func (s *Service) restoreMultiRoots(g store.Game, snap store.Snapshot, maps []snapshotRootMap) (RestoreResult, error) {
	var res RestoreResult
	present, err := anyRestoreTargetPresent(g.SavePaths())
	if err != nil {
		return res, err
	}
	if present {
		keptID, err := s.keepCurrent(g)
		if err != nil {
			return res, fmt.Errorf("已中止，本地存档没有改动：%w", err)
		}
		res.KeptID = keptID
	}

	stagingPaths := make([]string, len(maps))
	for i, m := range maps {
		staging := m.target + stagingSuffix
		old := m.target + oldSuffix
		stagingPaths[i] = staging
		os.RemoveAll(staging)
		os.RemoveAll(old)
		if err := os.MkdirAll(filepath.Dir(m.target), 0o755); err != nil {
			for j := 0; j <= i; j++ {
				os.RemoveAll(stagingPaths[j])
			}
			return res, fmt.Errorf("已中止，本地存档没有改动：%w", err)
		}
		if _, err := archive.CopyDir(m.source, staging, MaxSourceBytes); err != nil {
			for j := 0; j <= i; j++ {
				os.RemoveAll(stagingPaths[j])
			}
			return res, fmt.Errorf("读取备份失败，已中止，本地存档没有改动：%w", err)
		}
	}
	cleanupStaging := func() {
		for _, p := range stagingPaths {
			if p != "" {
				os.RemoveAll(p)
			}
		}
	}

	type placement struct {
		target string
		old    string
		hadOld bool
	}
	var placed []placement
	rollbackPlaced := func() []error {
		var errs []error
		for i := len(placed) - 1; i >= 0; i-- {
			p := placed[i]
			if err := os.RemoveAll(p.target); err != nil {
				errs = append(errs, fmt.Errorf("新恢复的存档目录 %s 没能撤掉（%v）", p.target, err))
				if p.hadOld {
					errs = append(errs, fmt.Errorf("原来的存档目录暂存在 %s，另有一份在「留底」里", p.old))
				}
				continue
			}
			if p.hadOld {
				if err := s.rename(p.old, p.target); err != nil {
					errs = append(errs, fmt.Errorf("原来的存档目录 %s 没能挪回去（%v），它暂存在 %s，另有一份在「留底」里", p.target, err, p.old))
				}
			}
		}
		return errs
	}

	for i, m := range maps {
		target := m.target
		staging := stagingPaths[i]
		old := target + oldSuffix
		hadOld := dirExists(target)
		if hadOld {
			if err := s.rename(target, old); err != nil {
				cleanupStaging()
				rbErrs := rollbackPlaced()
				if len(rbErrs) > 0 {
					joined := errors.Join(append([]error{err}, rbErrs...)...)
					return res, fmt.Errorf("恢复失败，%w：%w", errNotRolledBack, joined)
				}
				return res, fmt.Errorf("挪不开现有的存档目录，可能有程序正在使用它。已中止，本地存档没有改动：%w", err)
			}
		}
		if err := s.rename(staging, target); err != nil {
			cleanupStaging()
			var errs []error
			if hadOld {
				if rbErr := s.rename(old, target); rbErr != nil {
					errs = append(errs, fmt.Errorf("原存档目录也没能挪回去（%v）。原存档暂存在 %s，另有一份在「留底」里", rbErr, old))
				}
			}
			errs = append(errs, rollbackPlaced()...)
			if len(errs) > 0 {
				joined := errors.Join(append([]error{err}, errs...)...)
				return res, fmt.Errorf("恢复失败，%w：%w", errNotRolledBack, joined)
			}
			if !hadOld && len(placed) == 0 {
				return res, fmt.Errorf("恢复失败，本地存档没有改动：%w", err)
			}
			return res, fmt.Errorf("恢复失败，已回滚到原来的存档：%w", err)
		}
		stagingPaths[i] = ""
		placed = append(placed, placement{target: target, old: old, hadOld: hadOld})
	}
	for _, p := range placed {
		if !p.hadOld {
			continue
		}
		if err := os.RemoveAll(p.old); err != nil {
			res.Warning = fmt.Sprintf("已恢复，但旧的存档目录没能删干净：%s", p.old)
			break
		}
	}
	return res, nil
}

// checkSnapshot 确认一份快照的目录还在、里面文件的内容和记录的校验值对得上。
// 整份恢复和单独恢复都先过这一关。
func (s *Service) checkSnapshot(g store.Game, snap store.Snapshot) error {
	dir := s.store.SnapshotDir(g, snap.ID)
	stats, err := archive.InspectDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("备份文件不见了：%s", dir)
	}
	if err != nil {
		return fmt.Errorf("读取备份失败：%w", err)
	}
	if stats.Hash != snap.Hash {
		return errors.New("备份里的文件和记录的校验值对不上，可能已经损坏。为安全起见没有恢复")
	}
	return nil
}

// keepCurrent 把游戏此刻的本地存档存进留底，返回快照 ID。
// 目录里一个文件都没有就不留——没什么可丢的。
func (s *Service) keepCurrent(g store.Game) (string, error) {
	copied, err := s.copySave(g)
	if err != nil {
		return "", fmt.Errorf("恢复前留底失败：%w", err)
	}
	if copied.stats.FileCount == 0 {
		os.RemoveAll(copied.dir)
		return "", nil
	}
	kept, err := s.store.AddSnapshot(g.ID, "", newSnapshot(store.OriginPreRestore, copied.stats, copied.roots), copied.dir)
	if err != nil {
		os.RemoveAll(copied.dir)
		return "", fmt.Errorf("恢复前留底失败：%w", err)
	}
	// 留底满了会淘汰最旧的，被淘汰那几份的 AI 解读缓存跟着走。
	s.pruneAICache(g.ID)
	return kept.ID, nil
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
