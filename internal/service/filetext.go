package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/store"
	"github.com/CrazyStudent13/save-hub/internal/summary"
)

// 文字预览只看文件开头这么多，免得碰到大文件把界面拖慢。
const (
	previewBytes int64 = 256 << 10
	previewChars       = 1200
)

// 摘要最多读文件开头这么多：结构化的存档绝大多数只有几 MB，这个上限够认出格式、读出主要内容。
const summaryBytes int64 = 16 << 20

// SnapshotFileText 是一份备份里某个文件能认出来的文字。
type SnapshotFileText struct {
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"` // 文件比较大或者文字很长，还有没展示完的
}

// SnapshotFileText 抓一份备份里某个文件开头能认出来的文字，给界面在弹窗里显示。
// 只读，不碰游戏里的存档；认不出文字时 Text 为空，不算错。
func (s *Service) SnapshotFileText(gameID string, snapshotID string, name string) (SnapshotFileText, error) {
	dir, err := s.snapshotDir(gameID, snapshotID)
	if err != nil {
		return SnapshotFileText{}, err
	}
	text, truncated, err := archive.PreviewFile(dir, name, previewBytes, previewChars)
	if err != nil {
		return SnapshotFileText{}, s.fileReadError(name, err)
	}
	return SnapshotFileText{Text: text, Truncated: truncated}, nil
}

// SnapshotFileSummary 是一份备份里某个文件的摘要。
type SnapshotFileSummary struct {
	Format string          `json:"format"` // json、ini、text、dotnet；认不出时为空
	Root   *summary.Node   `json:"root"`   // 「字段 → 值」的树；认不出格式时为空
	Note   string          `json:"note"`   // 要说明的事，比如文件后面有认不出的内容；没有就空
	Brief  []summary.Brief `json:"brief"`  // 概况：挑出来像进度的顶层字段，最多几项
	Hidden int             `json:"hidden"` // 没放进概况的顶层字段数
}

// SnapshotFileSummary 读一份备份里某个文件，按它的格式整理成摘要，给人挑备份的时候看个大概。
// 只读，不碰游戏里的存档。认不出格式不算错：Format 为空、Note 里说明，界面可以退回去看原始文字。
func (s *Service) SnapshotFileSummary(gameID string, snapshotID string, name string) (SnapshotFileSummary, error) {
	dir, err := s.snapshotDir(gameID, snapshotID)
	if err != nil {
		return SnapshotFileSummary{}, err
	}
	data, more, err := archive.ReadFileHead(dir, name, summaryBytes)
	if err != nil {
		return SnapshotFileSummary{}, s.fileReadError(name, err)
	}
	res := summary.Parse(data, more)
	brief := res.Brief
	if brief == nil {
		brief = []summary.Brief{}
	}
	return SnapshotFileSummary{Format: res.Format, Root: res.Root, Note: res.Note, Brief: brief, Hidden: res.Hidden}, nil
}

// snapshotDir 找到一份备份所在的文件夹：游戏和备份都得在，文件夹也得真的在。
func (s *Service) snapshotDir(gameID string, snapshotID string) (string, error) {
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return "", fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	snap, ok := g.Snapshot(snapshotID)
	if !ok {
		return "", fmt.Errorf("%w：快照 %s", store.ErrNotFound, snapshotID)
	}
	dir := s.store.SnapshotDir(g, snap.ID)
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return "", errors.New("备份文件不见了，看不了里面有什么")
	}
	if err != nil {
		return "", fmt.Errorf("读取备份失败：%w", err)
	}
	return dir, nil
}

// fileReadError 把读备份里某个文件的错换成给人看的话。
func (s *Service) fileReadError(name string, err error) error {
	if errors.Is(err, archive.ErrEntryNotFound) {
		return fmt.Errorf("这份备份里没有 %s", name)
	}
	return fmt.Errorf("读取这个文件失败：%w", err)
}
