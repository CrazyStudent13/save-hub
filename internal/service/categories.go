package service

// CategoryView 是一个分类和挂着它的游戏数。
type CategoryView struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ListCategories 返回全部分类，按界面显示的顺序，带上各自挂着几款游戏。
func (s *Service) ListCategories() ([]CategoryView, error) {
	if err := s.store.Err(); err != nil {
		return nil, err
	}
	lib := s.store.Library()
	counts := make(map[string]int, len(lib.Categories))
	for _, g := range lib.Games {
		for _, name := range g.Categories {
			counts[name]++
		}
	}
	views := make([]CategoryView, 0, len(lib.Categories))
	for _, name := range lib.Categories {
		views = append(views, CategoryView{Name: name, Count: counts[name]})
	}
	return views, nil
}

// CreateCategory 新建一个分类。
func (s *Service) CreateCategory(name string) (string, error) {
	return s.store.CreateCategory(name)
}

// RenameCategory 改分类名，游戏里的引用一起改。
func (s *Service) RenameCategory(oldName, name string) error {
	return s.store.RenameCategory(oldName, name)
}

// DeleteCategory 删掉一个分类。只是把标签去掉，游戏和存档都不动。
func (s *Service) DeleteCategory(name string) error {
	return s.store.DeleteCategory(name)
}

// MoveCategory 把分类往上或往下挪一位。
func (s *Service) MoveCategory(name string, up bool) error {
	return s.store.MoveCategory(name, up)
}

// SetGameCategories 把一款游戏挂的分类换成 names。
func (s *Service) SetGameCategories(gameID string, names []string) error {
	return s.store.SetGameCategories(gameID, names)
}
