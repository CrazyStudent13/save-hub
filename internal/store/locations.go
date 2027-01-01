package store

import (
	"fmt"
	"path/filepath"
	"slices"
)

// Location 是主位置之外的一个存放位置。只放游戏的备份文件夹（snapshots\），索引、图标和
// AI 缓存都还在主位置。路径要不要得由调用方（service）检查，这里只管记。
type Location struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// Location 按 ID 找存放位置。主位置（ID 为空）不在这个名单里，用 Store.Root。
func (l Library) Location(id string) (Location, bool) {
	if id == "" {
		return Location{}, false
	}
	for _, loc := range l.Locations {
		if loc.ID == id {
			return loc, true
		}
	}
	return Location{}, false
}

// AddLocation 往名单里加一个存放位置。
func (s *Store) AddLocation(path string) (Location, error) {
	loc := Location{ID: NewID(), Path: filepath.Clean(path)}
	err := s.Update(func(l *Library) error {
		for _, cur := range l.Locations {
			if folderKey(cur.Path) == folderKey(loc.Path) {
				return fmt.Errorf("%s 已经是存放位置了", loc.Path)
			}
		}
		l.Locations = append(l.Locations, loc)
		return nil
	})
	return loc, err
}

// RemoveLocation 把一个存放位置从名单里去掉，不删那儿的任何文件，以后还能再添回来。
// 还有游戏的备份放在里面时不让移除；它正好是默认位置时，默认位置回到主位置。
func (s *Store) RemoveLocation(id string) error {
	return s.Update(func(l *Library) error {
		at := slices.IndexFunc(l.Locations, func(loc Location) bool { return loc.ID == id })
		if at < 0 {
			return fmt.Errorf("%w：存放位置 %s", ErrNotFound, id)
		}
		using := []string{}
		for _, g := range l.Games {
			if g.Location == id && len(g.Snapshots) > 0 {
				using = append(using, g.Name)
			}
		}
		if len(using) > 0 {
			return fmt.Errorf("还有 %d 款游戏的备份存放在这里（比如 %s），先把它们移到别的位置", len(using), using[0])
		}
		l.Locations = slices.Delete(l.Locations, at, at+1)
		if l.DefaultLocation == id {
			l.DefaultLocation = ""
		}
		return nil
	})
}

// SetDefaultLocation 把新游戏的备份以后默认存到 id；空串是主位置。
func (s *Store) SetDefaultLocation(id string) error {
	return s.Update(func(l *Library) error {
		if _, ok := l.Location(id); id != "" && !ok {
			return fmt.Errorf("%w：存放位置 %s", ErrNotFound, id)
		}
		l.DefaultLocation = id
		return nil
	})
}

// SetGameLocation 记下游戏的备份存放在 locationID（空串是主位置）、文件夹叫 folder。
// 调用方负责先把文件搬好：这里是挪动一款游戏的最后一步。
func (s *Store) SetGameLocation(gameID, locationID, folder string) error {
	return s.Update(func(l *Library) error {
		g := l.game(gameID)
		if g == nil {
			return fmt.Errorf("%w：游戏 %s", ErrNotFound, gameID)
		}
		if _, ok := l.Location(locationID); locationID != "" && !ok {
			return fmt.Errorf("%w：存放位置 %s", ErrNotFound, locationID)
		}
		if takenBy := l.folderTakenBy(folder, locationID, gameID); takenBy != "" {
			return fmt.Errorf("文件夹 %s 已经被 %s 用着", folder, takenBy)
		}
		g.Location, g.DataFolder = locationID, folder
		return nil
	})
}

// folderTakenBy 返回在存放位置 locationID 里已经占用了文件夹 folder 的游戏名；没人用时为空。
func (l Library) folderTakenBy(folder, locationID, skipGame string) string {
	for _, g := range l.Games {
		if g.ID != skipGame && g.Location == locationID && g.DataFolder != "" && folderKey(g.DataFolder) == folderKey(folder) {
			return g.Name
		}
	}
	return ""
}

// takenFoldersIn 列出存放在 locationID 的游戏已经占用的文件夹名（不分大小写）；skip 自己不算。
func takenFoldersIn(l *Library, locationID, skip string) map[string]bool {
	taken := map[string]bool{}
	for _, g := range l.Games {
		if g.ID != skip && g.Location == locationID && g.DataFolder != "" {
			taken[folderKey(g.DataFolder)] = true
		}
	}
	return taken
}

// FolderNameFor 给游戏在存放位置 locationID 里起一个没被占用的文件夹名。
func (s *Store) FolderNameFor(g Game, locationID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return dataFolderName(g, takenFoldersIn(&s.lib, locationID, g.ID))
}

// LocationPath 返回存放位置 id 的根目录；空串是主位置。名单里没有的返回 false。
func (s *Store) LocationPath(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return "", false
	}
	root, err := locationRoot(&s.lib, s.root, Game{Location: id})
	return root, err == nil
}

// locationRoot 返回游戏 g 的备份所在位置的根目录：没特别指定的在主位置（索引所在的目录）。
// 游戏记着一个名单里没有的位置时报错。
func locationRoot(l *Library, main string, g Game) (string, error) {
	if g.Location == "" {
		return main, nil
	}
	for _, loc := range l.Locations {
		if loc.ID == g.Location {
			return loc.Path, nil
		}
	}
	return "", fmt.Errorf("%w：存放位置 %s", ErrNotFound, g.Location)
}

// targetRoot 返回游戏下一次备份要放的位置：它自己的位置，还没定过就用默认位置。
func targetRoot(l *Library, main string, g Game) (string, error) {
	if g.Location == "" {
		g.Location = l.DefaultLocation
	}
	return locationRoot(l, main, g)
}

// RootFor 返回游戏 g 的备份所在位置的根目录。
func (s *Store) RootFor(g Game) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return "", s.err
	}
	return locationRoot(&s.lib, s.root, g)
}

// rootOf 和 RootFor 一样，只是位置找不到了退回主位置，不报错。只给找文件用：找不到就当丢失。
func (s *Store) rootOf(g Game) string {
	root, err := s.RootFor(g)
	if err != nil {
		return s.root
	}
	return root
}
