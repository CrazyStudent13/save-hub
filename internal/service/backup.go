package service

import (
	"fmt"
	"os"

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
	tmp, stats, err := s.copySave(g)
	if err != nil {
		return BackupResult{}, err
	}
	if cur, ok := g.SnapshotInSlot(slot.ID); ok && cur.Hash == stats.Hash && s.snapshotPresent(cur.ID) {
		os.RemoveAll(tmp)
		res.Status, res.SnapshotID = StatusUnchanged, cur.ID
		return res, nil
	}
	snap, err := s.store.AddSnapshot(g.ID, slot.ID, newSnapshot(store.OriginBackup, stats), tmp)
	if err != nil {
		os.RemoveAll(tmp)
		return BackupResult{}, err
	}
	res.Status, res.SnapshotID = StatusSaved, snap.ID
	return res, nil
}

// snapshotPresent 判断一份快照的文件夹还在不在。
func (s *Service) snapshotPresent(id string) bool {
	info, err := os.Stat(s.store.SnapshotDir(id))
	return err == nil && info.IsDir()
}

// copySave 把游戏的本地存档复制到一个临时快照目录，放在存储目录里。调用方负责删掉它。
func (s *Service) copySave(g store.Game) (string, archive.Stats, error) {
	dir, err := s.store.TempDir()
	if err != nil {
		return "", archive.Stats{}, err
	}
	if g.RegistryKey != "" {
		if err := unityprefs.WriteSnapshot(g.RegistryKey, dir); err != nil {
			os.RemoveAll(dir)
			return "", archive.Stats{}, fmt.Errorf("保存注册表存档失败：%w", err)
		}
		stats, err := archive.InspectDir(dir)
		if err != nil {
			os.RemoveAll(dir)
			return "", archive.Stats{}, fmt.Errorf("保存注册表存档失败：%w", err)
		}
		return dir, stats, nil
	}
	stats, err := archive.CopyDir(g.Path, dir, MaxSourceBytes)
	if err != nil {
		os.RemoveAll(dir)
		return "", archive.Stats{}, fmt.Errorf("保存存档失败：%w", err)
	}
	return dir, stats, nil
}

func newSnapshot(origin string, stats archive.Stats) store.Snapshot {
	return store.Snapshot{
		Origin:    origin,
		Size:      stats.Size,
		FileCount: stats.FileCount,
		Hash:      stats.Hash,
	}
}
