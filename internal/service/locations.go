package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// 主位置之外还能添加别的存放位置（像 Steam 的库文件夹），每款游戏的备份放在其中一个里。
// 这里的检查和「更改位置…」共用一套（见 storage.go 的 checkStoragePath）。

// storageRoots 返回所有存放位置的根目录：主位置在前，后面是添加过的。
func (s *Service) storageRoots() []string {
	roots := []string{}
	if root := s.store.Root(); root != "" {
		roots = append(roots, root)
	}
	for _, loc := range s.store.Library().Locations {
		roots = append(roots, loc.Path)
	}
	return roots
}

// CheckLocation 检查 path 能不能添加成一个新的存放位置，顺带报上是否为空和剩余空间。
// problems 里是拒绝的理由，界面照着提示就行。
func (s *Service) CheckLocation(path string) (DataDirCheck, error) {
	c := s.checkStoragePath(path)
	if info, err := os.Stat(c.Path); err != nil || !info.IsDir() {
		return c, nil
	}
	// 一个文件夹只能是一个库的家：里面已经有索引的，再当别的存放位置用会分不清谁是谁。
	if _, err := store.ReadIndex(c.Path); err == nil {
		c.Problems = append(c.Problems, "这里面已经有一个存档库，不能再当别的存放位置用；想改用它，用「更改位置…」")
	} else if !errors.Is(err, os.ErrNotExist) {
		c.Problems = append(c.Problems, "那里的存档库索引已经损坏，换个文件夹，或者先把 library.json 挪走")
	}
	return c, nil
}

// AddLocation 把 path 添加成一个新的存放位置。只记进名单，不在那儿建任何东西，
// 第一次有游戏的备份放进去时才建 snapshots 文件夹。返回加了之后所有位置的概况。
func (s *Service) AddLocation(path string) (StorageInfo, error) {
	if err := s.beginOp(); err != nil {
		return StorageInfo{}, err
	}
	defer s.endOp()
	check, err := s.CheckLocation(path)
	if err != nil {
		return StorageInfo{}, err
	}
	if len(check.Problems) > 0 {
		return StorageInfo{}, errors.New(strings.Join(check.Problems, "；"))
	}
	if _, err := s.store.AddLocation(check.Path); err != nil {
		return StorageInfo{}, err
	}
	return s.Storage()
}

// RemoveLocation 把一个存放位置从名单里去掉。不删那儿的任何文件，以后还能再添回来；
// 还有游戏的备份放在里面时不让移除。
func (s *Service) RemoveLocation(id string) (StorageInfo, error) {
	if err := s.beginOp(); err != nil {
		return StorageInfo{}, err
	}
	defer s.endOp()
	if err := s.store.RemoveLocation(id); err != nil {
		return StorageInfo{}, err
	}
	return s.Storage()
}

// SetDefaultLocation 让新游戏的备份以后默认存到 id（空串是主位置）。已经存好的备份不动。
func (s *Service) SetDefaultLocation(id string) (StorageInfo, error) {
	if err := s.beginOp(); err != nil {
		return StorageInfo{}, err
	}
	defer s.endOp()
	if err := s.store.SetDefaultLocation(id); err != nil {
		return StorageInfo{}, err
	}
	return s.Storage()
}

// MoveResult 是把一款游戏的备份存档挪到别的存放位置之后的样子。
type MoveResult struct {
	Moved   int         `json:"moved"`   // 搬过去的备份份数；还没有备份的游戏是 0
	Warning string      `json:"warning"` // 挪成功了，但有旧位置的文件没删干净之类的事
	Storage StorageInfo `json:"storage"`
}

// MoveGame 把游戏 gameID 的备份存档挪到存放位置 locationID（空串是主位置）。顺序固定，
// 任何一步失败，原来的备份都照常可用：
//
//  1. 挪的期间不接备份、恢复和别的挪动。
//  2. 目标位置要能用：盘没插上就在这一步报出来。
//  3. 每一份备份复制过去并校验。
//  4. 记录改成新位置。记录写成功之后，才删旧位置里的文件。
//
// 还没有备份的游戏只记下以后存到哪儿。
func (s *Service) MoveGame(gameID, locationID string) (MoveResult, error) {
	res := MoveResult{}
	if err := s.beginChange(); err != nil {
		return res, err
	}
	defer s.endChange()
	if err := s.store.ReadOnly(); err != nil {
		return res, err
	}
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return res, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	target, ok := s.store.LocationPath(locationID)
	if !ok {
		return res, fmt.Errorf("%w：存放位置 %s", store.ErrNotFound, locationID)
	}
	if g.Location == locationID {
		return res, errors.New("这款游戏的备份已经存放在这个位置了")
	}
	from, _ := s.store.LocationPath(g.Location)

	// 在目标位置给它起个没被占用的文件夹名；还没有备份的游戏等第一次备份时再起。
	folder := ""
	if len(g.Snapshots) > 0 {
		folder = s.store.FolderNameFor(g, locationID)
		if err := os.MkdirAll(filepath.Join(target, "snapshots"), 0o755); err != nil {
			return res, fmt.Errorf("存放位置 %s 打不开：%w", target, err)
		}
	}
	moved := store.Game{Location: locationID, DataFolder: folder}

	var written []string
	if folder != "" {
		// 失败时连游戏文件夹一起收走，别在新位置留空壳。
		written = append(written, filepath.Join(target, "snapshots", folder))
	}
	fail := func(err error) (MoveResult, error) {
		removeAll(written)
		return res, err
	}
	for _, snap := range g.Snapshots {
		src := s.store.SnapshotDir(g, snap.ID)
		if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
			// 备份早就不在了，界面上本来就标着「丢失」。记录照改，不替用户做决定。
			continue
		}
		dst := store.SnapshotPath(target, moved, snap.ID)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return fail(fmt.Errorf("存放位置 %s 打不开：%w", target, err))
		}
		written = append(written, dst)
		stats, err := archive.CopyDir(src, dst, MaxSourceBytes)
		if err != nil {
			return fail(fmt.Errorf("复制 %s 失败：%w", snap.ID, err))
		}
		if stats.Hash != snap.Hash {
			return fail(fmt.Errorf("%s 复制过去之后校验对不上，没有挪", snap.ID))
		}
		res.Moved++
		srcMeta := store.MetaPath(from, g, snap.ID)
		if _, err := os.Stat(srcMeta); err != nil {
			srcMeta = filepath.Join(from, "snapshots", snap.ID+".json") // 还没挪进游戏文件夹的旧布局
			if _, err := os.Stat(srcMeta); err != nil {
				continue
			}
		}
		dstMeta := store.MetaPath(target, moved, snap.ID)
		if err := copyFile(srcMeta, dstMeta); err != nil {
			return fail(fmt.Errorf("复制 %s 失败：%w", filepath.Base(srcMeta), err))
		}
		written = append(written, dstMeta)
	}

	if err := s.store.SetGameLocation(gameID, locationID, folder); err != nil {
		removeAll(written)
		return res, err
	}

	// 记录已经指向新位置，旧位置里的文件才删。删不干净只提醒：它们只是副本，不影响使用。
	var left error
	for _, snap := range g.Snapshots {
		if err := store.RemoveSnapshotFiles(from, g, snap.ID); err != nil && left == nil {
			left = err
		}
	}
	if g.DataFolder != "" {
		os.Remove(filepath.Join(from, "snapshots", g.DataFolder)) // 空了就顺手收走，不空留着
	}
	if left != nil {
		res.Warning = fmt.Sprintf("备份已经挪到新位置，旧位置 %s 里的文件没删干净，可以手动删除：%v", from, left)
	}
	res.Storage, _ = s.Storage()
	return res, nil
}
