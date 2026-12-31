package store

import (
	"fmt"
	"os"

	"github.com/CrazyStudent13/save-hub/internal/archive"
)

// migrate 把旧版的库存搬到现在的样子。
//
// 版本变化：
//   - v2 → v3：一份备份从 zip 包改成文件夹 <id>/；旧包先核对哈希，解开，索引写成功后才删旧包。
//   - v3 → v4：界面不再摆很多「存档位」。每款游戏只留一个装着当前备份的存档位，其他放过的
//     备份都转成留底；空存档位和它们自己起的名字都去掉。界面上的「存档」改成直接列出
//     当前备份里的每个文件。
//   - v4 → v5：只是游戏多了个 launchExe 字段（玩家指定的启动程序）。旧内容原样保留，不用搬，
//     也不用重写快照侧车，只把索引版本号写上去。
//
// 顺序：先把磁盘上的快照准备好（解旧包），再整理存档位；侧车元数据和新索引都写成功之后，
// 才删旧 zip。中途停下来不丢：旧 zip 还在、索引还是旧的，下次打开会重来。
// oldVersion 是打开时索引里记的版本。已经是当前版本的库只顺手清掉上次没删掉的旧 zip。
func (s *Store) migrate(oldVersion int) error {
	if oldVersion > libraryVersion {
		return nil
	}
	if oldVersion >= libraryVersion {
		// 迁移早就完成了：旧 zip 和文件夹都在的，说明上次索引写完后没来得及删，补删一下。
		for _, g := range s.lib.Games {
			for _, snap := range g.Snapshots {
				zipPath := s.legacyZipPath(snap.ID)
				if isRegularFile(zipPath) && isDir(s.SnapshotDir(snap.ID)) {
					os.Remove(zipPath)
				}
			}
		}
		return nil
	}

	next, err := cloneLibrary(s.lib)
	if err != nil {
		return err
	}
	var zipsToDelete []string
	if oldVersion < 3 {
		// 旧版一份备份是一个 zip 包：解成文件夹，并按新格式重算内容哈希。
		for gi := range next.Games {
			g := &next.Games[gi]
			for si := range g.Snapshots {
				snap := &g.Snapshots[si]
				zipPath := s.legacyZipPath(snap.ID)
				dirPath := s.SnapshotDir(snap.ID)
				zipThere := isRegularFile(zipPath)
				dirThere := isDir(dirPath)
				if !dirThere && zipThere {
					// 旧的 zip 先核对：文件内容的哈希必须和旧索引里记的一样，不然这本就是一份坏备份。
					hash, err := archive.FileHash(zipPath)
					if err != nil || hash != snap.Hash {
						continue
					}
					tmp, err := os.MkdirTemp(s.SnapshotsDir(), tempPrefix+"migrate-*")
					if err != nil {
						return fmt.Errorf("迁移旧备份失败：%w", err)
					}
					if err := archive.ExtractZip(zipPath, tmp); err != nil {
						os.RemoveAll(tmp)
						continue
					}
					if err := os.Rename(tmp, dirPath); err != nil {
						os.RemoveAll(tmp)
						continue
					}
					dirThere = true
				}
				if !dirThere {
					continue
				}
				stats, err := archive.InspectDir(dirPath)
				if err != nil {
					continue
				}
				snap.Hash, snap.Size, snap.FileCount = stats.Hash, stats.Size, stats.FileCount
				if zipThere {
					zipsToDelete = append(zipsToDelete, zipPath)
				}
			}
		}
	}
	if oldVersion < 4 {
		// 每款游戏只留一个存档位，装「当前备份」；其他存档位里放过的备份转成留底。
		for gi := range next.Games {
			g := &next.Games[gi]
			current, hasCurrent := g.CurrentSnapshot()
			if hasCurrent {
				for si := range g.Snapshots {
					snap := &g.Snapshots[si]
					if snap.SlotID == "" || snap.ID == current.ID {
						continue
					}
					snap.SlotID = ""
					snap.Origin = OriginReplaced
				}
				slot, ok := g.Slot(current.SlotID)
				if !ok {
					slot = Slot{ID: current.SlotID, Name: SlotName(1)}
				}
				g.Slots = []Slot{slot}
			} else if len(g.Slots) > 0 {
				g.Slots = []Slot{g.Slots[0]}
			} else {
				g.Slots = []Slot{{ID: NewID(), Name: SlotName(1)}}
			}
		}
	}
	if oldVersion >= 4 {
		// v4 → v5 只是游戏新增了 launchExe 字段：旧内容原样保留，快照侧车也不用重写，
		// 只把版本号写进索引。
		next.Version = libraryVersion
		if err := writeJSON(IndexPath(s.root), next); err != nil {
			return err
		}
		s.lib = next
		return nil
	}
	next.Version = libraryVersion
	// 侧车先写：它和索引里的快照必须对得上。索引写成功，库才算迁完；之后才删旧 zip。
	for gi := range next.Games {
		g := &next.Games[gi]
		for si := range g.Snapshots {
			snap := g.Snapshots[si]
			if !isDir(s.SnapshotDir(snap.ID)) {
				continue
			}
			slot, hasSlot := g.Slot(snap.SlotID)
			if err := writeJSON(s.metaPath(snap.ID), newSidecar(g, slot, hasSlot, snap)); err != nil {
				return err
			}
		}
	}
	if err := writeJSON(IndexPath(s.root), next); err != nil {
		return err
	}
	s.lib = next
	for _, p := range zipsToDelete {
		os.Remove(p)
	}
	return nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func isRegularFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}
