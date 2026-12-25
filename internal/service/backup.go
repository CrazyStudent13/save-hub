package service

import (
	"fmt"
	"os"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 备份结果。
const (
	StatusSaved     = "saved"     // 已存入插槽
	StatusUnchanged = "unchanged" // 本地存档和插槽里原有的一模一样，没有重复存
)

// BackupResult 是一次备份的结果。
type BackupResult struct {
	Status     string   `json:"status"`
	SnapshotID string   `json:"snapshotId"`
	Running    []string `json:"running"` // 备份时游戏在运行的话，提醒用户这份存档可能不完整
}

// Backup 把游戏当前的本地存档打进 slotID 这个插槽。插槽里原有的快照不删，转为留底。
//
// 备份只读本地目录，所以游戏在运行时也放行，但会在结果里带上线索，
// 让界面提醒用户：游戏可能正写到一半，这份存档不一定是完整的。
func (s *Service) Backup(gameID string, slotID string) (BackupResult, error) {
	if err := s.beginOp(); err != nil {
		return BackupResult{}, err
	}
	defer s.endOp()

	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return BackupResult{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	if _, ok := g.Slot(slotID); !ok {
		return BackupResult{}, fmt.Errorf("%w：插槽 %s", store.ErrNotFound, slotID)
	}
	if info, err := os.Stat(g.Path); err != nil || !info.IsDir() {
		return BackupResult{}, fmt.Errorf("存档目录不存在：%s", g.Path)
	}
	procs, _ := s.loadProcs()
	res := BackupResult{Running: s.running(g, procs)}

	tmp, stats, err := s.pack(g)
	if err != nil {
		return BackupResult{}, err
	}
	// 本地存档和插槽里的一模一样就不重复存了，免得把一样的存档顶进留底。
	if cur, ok := g.SnapshotInSlot(slotID); ok && cur.Hash == stats.Hash {
		os.Remove(tmp)
		res.Status, res.SnapshotID = StatusUnchanged, cur.ID
		return res, nil
	}
	snap, err := s.store.AddSnapshot(gameID, slotID, newSnapshot(store.OriginBackup, stats), tmp)
	if err != nil {
		os.Remove(tmp)
		return BackupResult{}, err
	}
	res.Status, res.SnapshotID = StatusSaved, snap.ID
	return res, nil
}

// pack 把游戏的本地存档打成一个临时压缩包，放在存储目录里。调用方负责删掉它。
func (s *Service) pack(g store.Game) (string, archive.Stats, error) {
	tmp, err := s.store.TempFile()
	if err != nil {
		return "", archive.Stats{}, err
	}
	stats, err := archive.PackDir(g.Path, tmp, MaxSourceBytes)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", archive.Stats{}, fmt.Errorf("打包存档失败：%w", err)
	}
	return tmp.Name(), stats, nil
}

func newSnapshot(origin string, stats archive.Stats) store.Snapshot {
	return store.Snapshot{
		Origin:      origin,
		Size:        stats.Size,
		ArchiveSize: stats.ArchiveSize,
		FileCount:   stats.FileCount,
		Hash:        stats.Hash,
	}
}
