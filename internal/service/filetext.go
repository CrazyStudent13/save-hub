package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 文字预览只看文件开头这么多，免得碰到大文件把界面拖慢。
const (
	previewBytes int64 = 256 << 10
	previewChars       = 1200
)

// SnapshotFileText 是一份备份里某个文件能认出来的文字。
type SnapshotFileText struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"` // 文件比较大或者文字很长，还有没展示完的
}

// SnapshotFileText 抓一份备份里某个文件开头能认出来的文字，给界面在弹窗里显示。
// 只读，不碰游戏里的存档；认不出文字时 Text 为空，不算错。
func (s *Service) SnapshotFileText(gameID string, snapshotID string, name string) (SnapshotFileText, error) {
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return SnapshotFileText{}, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	snap, ok := g.Snapshot(snapshotID)
	if !ok {
		return SnapshotFileText{}, fmt.Errorf("%w：快照 %s", store.ErrNotFound, snapshotID)
	}
	dir := s.store.SnapshotDir(snap.ID)
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return SnapshotFileText{}, errors.New("备份文件不见了，看不了里面有什么")
	}
	if err != nil {
		return SnapshotFileText{}, fmt.Errorf("读取备份失败：%w", err)
	}
	text, truncated, err := archive.PreviewFile(dir, name, previewBytes, previewChars)
	if errors.Is(err, archive.ErrEntryNotFound) {
		return SnapshotFileText{}, fmt.Errorf("这份备份里没有 %s", name)
	}
	if err != nil {
		return SnapshotFileText{}, fmt.Errorf("读取这个文件失败：%w", err)
	}
	return SnapshotFileText{Text: text, Truncated: truncated}, nil
}
