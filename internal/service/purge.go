package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/scan"
	"github.com/CrazyStudent13/save-hub/internal/store"
	"github.com/CrazyStudent13/save-hub/internal/trash"
	"github.com/CrazyStudent13/save-hub/internal/unityprefs"
)

// PurgeGameResult 是彻底删除一款游戏后的结果。
type PurgeGameResult struct {
	DeletedDirs      []string `json:"deletedDirs"`      // 放进回收站的本地存档目录（存在过的）
	CleanedParents   []string `json:"cleanedParents"`   // 顺带删掉的空上级目录
	RemovedSnapshots int      `json:"removedSnapshots"` // 一并删掉的备份存档数
	RemovedRegistry  bool     `json:"removedRegistry"`  // 是否删掉了注册表存档
}

// PurgeGame 彻底删除一款游戏：本地存档目录和额外目录放进回收站（删错了能还原），注册表存档
// 没有回收站、直接删；再删掉 SaveHub 里的备份存档、图标、AI 缓存和游戏记录。不删除游戏安装目录。
// 删本地文件前先拦住正在运行的游戏；中途失败时保留游戏记录，方便用户处理后再试。
func (s *Service) PurgeGame(gameID string) (PurgeGameResult, error) {
	var res PurgeGameResult
	if err := s.store.Err(); err != nil {
		return res, err
	}
	if err := s.beginOp(); err != nil {
		return res, err
	}
	defer s.endOp()

	lib := s.store.Library()
	g, ok := lib.Find(gameID)
	if !ok {
		return res, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	procs, _ := s.loadProcs()
	if hits := s.running(g, procs); len(hits) > 0 {
		return res, fmt.Errorf("%w：%s。请先退出游戏再清理", ErrGameRunning, strings.Join(hits, "、"))
	}

	targets := make([]string, 0, 1+len(g.ExtraPaths))
	for _, p := range g.SavePaths() {
		info, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return PurgeGameResult{}, fmt.Errorf("检查本地存档目录失败：%w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return PurgeGameResult{}, fmt.Errorf("存档目录 %s 是符号链接，为避免误删已中止", p)
		}
		if !info.IsDir() {
			continue
		}
		if err := s.checkPurgeTarget(lib, g, p); err != nil {
			return PurgeGameResult{}, err
		}
		targets = append(targets, p)
	}

	// 本地存档目录放进回收站，删错了还能还原；SaveHub 自己的备份才是直接删。
	// 先确认每个目录都放得进回收站再动手：放到一半才发现哪个盘没有回收站，就只剩一半了。
	for _, p := range targets {
		if err := s.recycleBin.Available(p); err != nil {
			if errors.Is(err, trash.ErrUnavailable) {
				return PurgeGameResult{}, fmt.Errorf(
					"%w，为了安全什么都没删。要清理的话，请在资源管理器里手动删除：%s", err, strings.Join(targets, "、"))
			}
			return PurgeGameResult{}, err
		}
	}

	for _, p := range targets {
		if err := s.recycleBin.Recycle(p); err != nil {
			if len(res.DeletedDirs) > 0 {
				return res, fmt.Errorf("本地存档目录 %s 没有放进回收站：%w；这次已经放进回收站的还有：%s",
					p, err, strings.Join(res.DeletedDirs, "、"))
			}
			return res, fmt.Errorf("本地存档目录 %s 没有放进回收站：%w", p, err)
		}
		res.DeletedDirs = append(res.DeletedDirs, p)
		res.CleanedParents = append(res.CleanedParents, s.cleanEmptyParents(p, g.InstallDir)...)
	}
	if g.RegistryKey != "" {
		info, err := unityprefs.Inspect(g.RegistryKey)
		if err != nil {
			return PurgeGameResult{}, fmt.Errorf("读取注册表存档失败：%w", err)
		}
		if info.Present {
			if err := unityprefs.Delete(g.RegistryKey); err != nil {
				return PurgeGameResult{}, fmt.Errorf("删除注册表存档失败：%w", err)
			}
			res.RemovedRegistry = true
		}
	}

	res.RemovedSnapshots = len(g.Snapshots)
	if err := s.store.RemoveGame(g.ID, true); err != nil {
		return PurgeGameResult{}, fmt.Errorf("删除游戏记录失败：%w", err)
	}
	s.removeGameArtifacts(g.ID)
	return res, nil
}

// checkPurgeTarget 在真正删目录前做保护：存档目录不能碰到系统目录、自己的存储或安装目录，
// 也不能和库里别的游戏的存档目录重叠，免得把别的游戏或系统文件一起删掉。
func (s *Service) checkPurgeTarget(lib store.Library, g store.Game, target string) error {
	if err := s.checkSaveDir(target); err != nil {
		return fmt.Errorf("不能删除 %s：%w", target, err)
	}
	if g.InstallDir != "" {
		if scan.NormPath(target) == scan.NormPath(g.InstallDir) || within(target, g.InstallDir) {
			return fmt.Errorf("%s 是游戏安装目录或包含安装目录，不能当作存档目录清空", target)
		}
	}
	for _, other := range lib.Games {
		if other.ID == g.ID {
			continue
		}
		for _, p := range other.SavePaths() {
			if overlaps(target, p) {
				return fmt.Errorf("存档目录 %s 和「%s」的存档目录重叠，为避免误删已中止", target, other.Name)
			}
		}
	}
	return nil
}

// cleanEmptyParents 从存档目录的上级开始，清掉已经空掉的父目录（例如 LocalLow 下的厂商目录）。
// 只清理系统目录边界以内的空目录，不碰系统目录本身，也不越过边界清理其他位置；
// 遇到游戏安装目录就停，免得把建在安装目录里的存档目录删掉后又把安装目录本身清掉。
func (s *Service) cleanEmptyParents(dir, installDir string) []string {
	var stop string
	if installDir != "" {
		stop = scan.NormPath(installDir)
	}
	var cleaned []string
	for parent := filepath.Dir(dir); s.insideSystemRoot(parent); parent = filepath.Dir(parent) {
		if stop != "" && (scan.NormPath(parent) == stop || within(parent, installDir)) {
			break
		}
		entries, err := os.ReadDir(parent)
		if err != nil || len(entries) != 0 {
			break
		}
		if err := os.Remove(parent); err != nil {
			break
		}
		cleaned = append(cleaned, parent)
	}
	return cleaned
}

func (s *Service) insideSystemRoot(dir string) bool {
	if dir == "" || filepath.Dir(dir) == dir {
		return false
	}
	norm := scan.NormPath(dir)
	for _, root := range s.systemRoots() {
		if root != "" && norm == scan.NormPath(root) {
			return false
		}
	}
	for _, root := range s.systemRoots() {
		if root != "" && within(root, dir) {
			return true
		}
	}
	return false
}

func (s *Service) removeGameArtifacts(gameID string) {
	_ = os.Remove(filepath.Join(s.store.IconsDir(), gameID+".png"))
	_ = os.RemoveAll(filepath.Join(s.store.Root(), "ai", gameID))
}
