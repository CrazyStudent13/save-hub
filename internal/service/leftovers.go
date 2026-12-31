package service

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

// CleanLeftovers 收拾上次没来得及收拾的东西，只在启动时调一次：
//   - 复制到一半的临时文件夹：程序在备份、留底或迁移旧库做到一半时被杀掉会留下来；
//   - 已经不属于任何一份备份的 AI 解读缓存；
//   - 已经不在库里的游戏的图标。
//
// 只删这三类：它们要么是明确的临时文件，要么是丢了也能重新生成出来的缓存。备份本身哪怕
// 索引里没有记录也不碰——索引出过岔子的时候，那可能就是用户仅剩的一份，宁可占点地方。
// 调用方保证此刻没有备份或恢复在进行（main.go 在确认自己是唯一的实例之后、窗口出来之前调）。
//
//wails:ignore
func (s *Service) CleanLeftovers() {
	// 库是更新版本建的时只读，连临时文件和缓存也不动。
	if err := s.store.ReadOnly(); err != nil {
		return
	}
	if err := s.store.Err(); err != nil {
		return
	}
	s.store.CleanTempDirs()
	lib := s.store.Library()
	s.cleanAICaches(lib)
	s.cleanIcons(lib)
}

// cleanAICaches 把 AI 解读缓存目录收拾一遍：游戏已经不在库里的，整个文件夹删掉；
// 还在的游戏只删不属于它现有备份的那些。缓存丢了只是要重新解读一遍，不丢存档。
func (s *Service) cleanAICaches(lib store.Library) {
	root := filepath.Join(s.store.Root(), "ai")
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !isGameID(e.Name()) {
			continue // 不是按游戏 ID 命名的东西不动
		}
		dir := filepath.Join(root, e.Name())
		g, ok := lib.Find(e.Name())
		if !ok {
			os.RemoveAll(dir)
			continue
		}
		if e.IsDir() {
			removeDeadAICache(dir, liveCacheFiles(g))
		}
	}
}

// cleanIcons 删掉已经不在库里的游戏的图标。图标是提取出来的缓存，下次嗅探会重新提。
func (s *Service) cleanIcons(lib store.Library) {
	dir := s.store.IconsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		id, isPNG := strings.CutSuffix(e.Name(), ".png")
		if e.IsDir() || !isPNG || !isGameID(id) {
			continue
		}
		if _, found := lib.Find(id); !found {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// pruneAICache 在一款游戏的备份变少之后调：删掉它已经不存在的备份的 AI 解读缓存。
// 备份删了、被留底轮换顶掉了，对应的解读结果就没处用了。
func (s *Service) pruneAICache(gameID string) {
	if !isGameID(gameID) {
		return
	}
	dir := filepath.Join(s.store.Root(), "ai", gameID)
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		os.RemoveAll(dir)
		return
	}
	removeDeadAICache(dir, liveCacheFiles(g))
}

// liveCacheFiles 是一款游戏现有的备份各自对应的缓存文件名。
func liveCacheFiles(g store.Game) map[string]bool {
	files := make(map[string]bool, len(g.Snapshots))
	for _, snap := range g.Snapshots {
		files[snap.ID+".json"] = true
	}
	return files
}

// removeDeadAICache 删掉 dir 里不属于 live 的缓存文件。写到一半的 .tmp 按它对应的缓存算。
func removeDeadAICache(dir string, live map[string]bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".tmp")
		if strings.HasSuffix(name, ".json") && !live[name] {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	// 里面已经什么都没有的话，游戏的缓存文件夹也顺手收走；还有别的东西就删不掉，不用管。
	os.Remove(dir)
}

// isGameID 判断是不是游戏 ID 的样子：16 位小写十六进制，和 store.NewID 生成的一样。
func isGameID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
