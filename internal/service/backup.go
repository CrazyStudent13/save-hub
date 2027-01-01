package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/store"
	"github.com/CrazyStudent13/save-hub/internal/unityprefs"
)

// 备份结果。
const (
	StatusSaved     = "saved"     // 已存进当前备份
	StatusUnchanged = "unchanged" // 本地存档和当前备份里的一模一样，没有重复存
)

// BackupResult 是一次备份的结果。
type BackupResult struct {
	Status     string   `json:"status"`
	SnapshotID string   `json:"snapshotId"`
	Running    []string `json:"running"` // 备份时游戏在运行的话，提醒用户这份存档可能不完整
}

// Backup 把游戏当前的本地存档复制进 slotID 这个存档位。界面现在只用「同步存档」，
// 这个方法留给按存档位备份的调用方；存档位里原有的备份不删，转为留底。
//
// 备份只读本地目录，所以游戏在运行时也放行，但会在结果里带上线索，
// 让界面提醒用户：游戏可能正写到一半，这份存档不一定是完整的。
func (s *Service) Backup(gameID string, slotID string) (BackupResult, error) {
	if err := s.beginOp(); err != nil {
		return BackupResult{}, err
	}
	defer s.endOp()

	g, found := s.store.Library().Find(gameID)
	if !found {
		return BackupResult{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	slot, hasSlot := g.Slot(slotID)
	if slotID == "" || !hasSlot {
		return BackupResult{}, fmt.Errorf("%w：存档位 %s", store.ErrNotFound, slotID)
	}
	if err := s.saveSourceAvailable(g); err != nil {
		return BackupResult{}, err
	}
	procs, _ := s.loadProcs()
	return s.backupInto(g, slot, s.running(g, procs))
}

// SyncBackup 是界面上的「同步存档」：把游戏此刻的整个存档目录复制成一份备份，
// 放进这个游戏唯一的那个存档位（当前备份）。原来那份当前备份转为留底；
// 本地存档和当前备份一模一样就不重复存。界面会把这份备份里的文件一个个列出来。
func (s *Service) SyncBackup(gameID string) (BackupResult, error) {
	if err := s.beginOp(); err != nil {
		return BackupResult{}, err
	}
	defer s.endOp()

	g, found := s.store.Library().Find(gameID)
	if !found {
		return BackupResult{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	if err := s.saveSourceAvailable(g); err != nil {
		return BackupResult{}, err
	}
	procs, _ := s.loadProcs()
	hits := s.running(g, procs)

	// 当前备份在哪个存档位就还用哪个；没有当前备份就用现有的存档位，再没有才新建一个。
	slotID := ""
	if cur, ok := g.CurrentSnapshot(); ok {
		slotID = cur.SlotID
	}
	slot, hasSlot := g.Slot(slotID)
	if !hasSlot && len(g.Slots) > 0 {
		slot, hasSlot = g.Slots[0], true
	}
	if !hasSlot {
		added, err := s.store.AddSlot(gameID)
		if err != nil {
			return BackupResult{}, err
		}
		slot = added
	}
	return s.backupInto(g, slot, hits)
}

// backupInto 把当前本地存档存进 slot；和这个存档位里原有的备份内容一样就不重复存。
func (s *Service) backupInto(g store.Game, slot store.Slot, runningHits []string) (BackupResult, error) {
	res := BackupResult{Running: runningHits}
	copied, err := s.copySave(g)
	if err != nil {
		return BackupResult{}, err
	}
	if cur, ok := g.SnapshotInSlot(slot.ID); ok && cur.Hash == copied.stats.Hash && s.snapshotPresent(g, cur.ID) {
		os.RemoveAll(copied.dir)
		res.Status, res.SnapshotID = StatusUnchanged, cur.ID
		return res, nil
	}
	snap, err := s.store.AddSnapshot(g.ID, slot.ID, newSnapshot(store.OriginBackup, copied.stats, copied.roots), copied.dir)
	if err != nil {
		os.RemoveAll(copied.dir)
		return BackupResult{}, err
	}
	// 原来那份当前备份转进了留底；留底满了会淘汰最旧的，被淘汰那几份的 AI 解读缓存跟着走。
	s.pruneAICache(g.ID)
	res.Status, res.SnapshotID = StatusSaved, snap.ID
	return res, nil
}

// snapshotPresent 判断一款游戏的一份快照的文件夹还在不在。
func (s *Service) snapshotPresent(g store.Game, id string) bool {
	info, err := os.Stat(s.store.SnapshotDir(g, id))
	return err == nil && info.IsDir()
}

type copiedSave struct {
	dir   string
	stats archive.Stats
	roots []store.SnapshotRoot
}

// copySave 把游戏的本地存档复制到一个临时快照目录，放在存这款游戏快照的目录里。调用方负责删掉它。
// 单目录游戏保持扁平布局；多目录游戏把每个存在的目录放进以目录名命名的子文件夹，
// 并记下索引映射，恢复时再放回对应的存档目录。
func (s *Service) copySave(g store.Game) (copiedSave, error) {
	dir, err := s.store.TempDirFor(g)
	if err != nil {
		return copiedSave{}, err
	}
	if g.RegistryKey != "" {
		if err := unityprefs.WriteSnapshot(g.RegistryKey, dir); err != nil {
			os.RemoveAll(dir)
			return copiedSave{}, fmt.Errorf("保存注册表存档失败：%w", err)
		}
		stats, err := archive.InspectDir(dir)
		if err != nil {
			os.RemoveAll(dir)
			return copiedSave{}, fmt.Errorf("保存注册表存档失败：%w", err)
		}
		return copiedSave{dir: dir, stats: stats}, nil
	}
	paths := g.SavePaths()
	if len(paths) <= 1 {
		path := g.Path
		if len(paths) == 1 {
			path = paths[0]
		}
		stats, err := archive.CopyDir(path, dir, MaxSourceBytes)
		if err != nil {
			os.RemoveAll(dir)
			return copiedSave{}, fmt.Errorf("保存存档失败：%w", err)
		}
		return copiedSave{dir: dir, stats: stats}, nil
	}
	var roots []store.SnapshotRoot
	usedPrefix := map[string]bool{}
	var total int64
	for i, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			os.RemoveAll(dir)
			return copiedSave{}, fmt.Errorf("保存存档失败：%w", err)
		}
		if !info.IsDir() {
			os.RemoveAll(dir)
			return copiedSave{}, fmt.Errorf("保存存档失败：%s 不是文件夹", p)
		}
		prefix := uniqueRootPrefix(filepath.Base(p), usedPrefix)
		remaining := MaxSourceBytes - total
		limit := remaining
		if limit <= 0 {
			// archive.CopyDir 的 limit=0 表示不限，这里给个 1 字节的探针，
			// 复制后再按剩余额度判断，避免突破总大小上限。
			limit = 1
		}
		part, err := archive.CopyDir(p, filepath.Join(dir, prefix), limit)
		if err != nil {
			os.RemoveAll(dir)
			if errors.Is(err, archive.ErrTooLarge) {
				return copiedSave{}, fmt.Errorf("保存存档失败：%w（上限 %s）", archive.ErrTooLarge, archive.FormatSize(MaxSourceBytes))
			}
			return copiedSave{}, fmt.Errorf("保存存档失败：%w", err)
		}
		if part.Size > remaining {
			os.RemoveAll(dir)
			return copiedSave{}, fmt.Errorf("保存存档失败：%w（上限 %s）", archive.ErrTooLarge, archive.FormatSize(MaxSourceBytes))
		}
		total += part.Size
		roots = append(roots, store.SnapshotRoot{Index: i, Prefix: prefix})
	}
	if len(roots) == 0 {
		os.RemoveAll(dir)
		return copiedSave{}, fmt.Errorf("保存存档失败：%w", os.ErrNotExist)
	}
	stats, err := archive.InspectDir(dir)
	if err != nil {
		os.RemoveAll(dir)
		return copiedSave{}, fmt.Errorf("保存存档失败：%w", err)
	}
	return copiedSave{dir: dir, stats: stats, roots: roots}, nil
}

// uniqueRootPrefix 给快照里的根目录子文件夹起个安全、不重复的名字。
func uniqueRootPrefix(base string, used map[string]bool) string {
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == ".." ||
		strings.ContainsAny(base, `/\:`) || strings.ContainsRune(base, 0) {
		base = "root"
	}
	prefix := base
	for n := 2; used[strings.ToLower(prefix)]; n++ {
		prefix = fmt.Sprintf("%s-%d", base, n)
	}
	used[strings.ToLower(prefix)] = true
	return prefix
}

func newSnapshot(origin string, stats archive.Stats, roots []store.SnapshotRoot) store.Snapshot {
	return store.Snapshot{
		Origin:    origin,
		Size:      stats.Size,
		FileCount: stats.FileCount,
		Hash:      stats.Hash,
		Roots:     roots,
	}
}
