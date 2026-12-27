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
	if err := s.checkSaveDir(target); err != nil {
		return res, err
	}

	// 1. 游戏在运行就拦下。它退出时会把内存里的进度写回去，把刚恢复的存档冲掉。
	procs, _ := s.loadProcs()
	if hits := s.running(g, procs); len(hits) > 0 {
		return res, fmt.Errorf("%w：%s。请先退出游戏再恢复", ErrGameRunning, strings.Join(hits, "、"))
	}

	// 2. 校验备份。
	if err := s.checkSnapshot(snap); err != nil {
		return res, err
	}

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
	if _, err := archive.CopyDir(s.store.SnapshotDir(snap.ID), staging, MaxSourceBytes); err != nil {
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

// checkSnapshot 确认一份快照的目录还在、里面文件的内容和记录的校验值对得上。
// 整份恢复和单独恢复都先过这一关。
func (s *Service) checkSnapshot(snap store.Snapshot) error {
	dir := s.store.SnapshotDir(snap.ID)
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
	tmp, stats, err := s.copySave(g)
	if err != nil {
		return "", fmt.Errorf("恢复前留底失败：%w", err)
	}
	if stats.FileCount == 0 {
		os.RemoveAll(tmp)
		return "", nil
	}
	kept, err := s.store.AddSnapshot(g.ID, "", newSnapshot(store.OriginPreRestore, stats), tmp)
	if err != nil {
		os.RemoveAll(tmp)
		return "", fmt.Errorf("恢复前留底失败：%w", err)
	}
	return kept.ID, nil
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
