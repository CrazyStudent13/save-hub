package service

import (
	"fmt"
	"os"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/store"
	"github.com/CrazyStudent13/save-hub/internal/unityprefs"
)

// saveSourceAvailable 检查这款游戏此刻的存档来源在不在。文件存档看目录，
// 注册表存档看 HKCU 的 PlayerPrefs 键。
func (s *Service) saveSourceAvailable(g store.Game) error {
	if g.RegistryKey != "" {
		info, err := unityprefs.Inspect(g.RegistryKey)
		if err != nil {
			return fmt.Errorf("读取注册表存档失败：%w", err)
		}
		if !info.Present {
			return fmt.Errorf("注册表存档不存在：HKCU\\%s", g.RegistryKey)
		}
		return nil
	}
	paths := g.SavePaths()
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			return nil
		}
	}
	if len(paths) <= 1 {
		return fmt.Errorf("存档目录不存在：%s", g.Path)
	}
	return fmt.Errorf("存档目录不存在：%s", strings.Join(paths, "、"))
}

// restoreRegistry 把一份快照整套写回 Unity PlayerPrefs 的注册表键。
// 和文件恢复一样，先拦下正在运行的游戏、核对备份、写入前把当前注册表存档留一份底。
// 调用方已经拿了操作锁并带上了错误前缀。
func (s *Service) restoreRegistry(g store.Game, snap store.Snapshot) (RestoreResult, error) {
	var res RestoreResult
	procs, _ := s.loadProcs()
	if hits := s.running(g, procs); len(hits) > 0 {
		return res, fmt.Errorf("%w：%s。请先退出游戏再恢复", ErrGameRunning, strings.Join(hits, "、"))
	}
	if err := s.checkSnapshot(g, snap); err != nil {
		return res, err
	}
	info, err := unityprefs.Inspect(g.RegistryKey)
	if err != nil {
		return res, fmt.Errorf("读取当前注册表存档失败：%w", err)
	}
	if info.Present {
		keptID, err := s.keepCurrent(g)
		if err != nil {
			return res, fmt.Errorf("已中止，本地存档没有改动：恢复前留底失败：%w", err)
		}
		res.KeptID = keptID
	}
	if err := unityprefs.RestoreSnapshot(g.RegistryKey, s.store.SnapshotDir(g, snap.ID)); err != nil {
		return res, fmt.Errorf("恢复注册表存档失败：%w", err)
	}
	return res, nil
}
