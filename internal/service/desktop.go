package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/store"
)

// StorageInfo 是应用自己的存储目录的概况。Count 和 Used 是所有存放位置加起来的；
// Root 和 Free 说的是主位置（索引所在的地方），每个位置各自的情况在 Locations 里。
// Games 是库里的游戏总数；BaseUsed 是基础数据自己的大小（索引、图标、AI 缓存），
// 不含存档和游戏本体。
type StorageInfo struct {
	Root      string         `json:"root"`
	Count     int            `json:"count"`     // 快照份数，所有位置加起来
	Used      int64          `json:"used"`      // 快照文件总共占的字节，所有位置加起来
	Free      int64          `json:"free"`      // 主位置所在磁盘的剩余字节数，查不到时为 -1
	Notice    string         `json:"notice"`    // 要一直挂着的提醒，比如库是更新版本建的、这次只能看；正常时为空
	Games     int            `json:"games"`     // 库里的游戏总数
	BaseUsed  int64          `json:"baseUsed"`  // 基础数据自己的字节数，不含存档和游戏本体
	Locations []LocationView `json:"locations"` // 所有存放位置，主位置排第一个
}

// LocationView 是一个存放位置的概况。
type LocationView struct {
	ID      string `json:"id"` // 空：主位置（存档库所在的地方）
	Path    string `json:"path"`
	Main    bool   `json:"main"`    // 是不是主位置
	Default bool   `json:"default"` // 新游戏的备份默认存到这儿
	Missing bool   `json:"missing"` // 这个位置现在打不开（盘没插上之类），放在那儿的备份暂时用不了
	Games   int    `json:"games"`   // 把备份放在这里的游戏数
	Count   int    `json:"count"`   // 备份份数
	Used    int64  `json:"used"`    // 备份文件占的字节
	Free    int64  `json:"free"`    // 所在磁盘的剩余字节数，查不到时为 -1
}

// SetFolderPicker 接上系统的「选择文件夹」对话框，参数是对话框的标题和打开时所在的目录。
// Wails 的对话框要等应用启动后才能弹，所以由 main.go 接，这里不直接依赖它。只给 Go 侧用，不暴露给前端。
//
//wails:ignore
func (s *Service) SetFolderPicker(fn func(title, startDir string) (string, error)) {
	s.pickFolder = fn
}

// PickFolder 弹出系统的「选择文件夹」对话框，让用户挑一个游戏的存档目录。用户取消时返回空串。
func (s *Service) PickFolder() (string, error) {
	if s.pickFolder == nil {
		return "", errors.New("没有接上文件夹选择对话框")
	}
	return s.pickFolder("选择存档目录", s.roots.Documents)
}

// PickGameFolder 弹出系统的「选择文件夹」对话框，让用户挑游戏自己的文件夹（「添加游戏」用）。
// startDir 是打开时所在的目录，空串就从游戏位置开始（没设置游戏位置时从用户目录开始）。
// 用户取消时返回空串。
func (s *Service) PickGameFolder(startDir string) (string, error) {
	if s.pickFolder == nil {
		return "", errors.New("没有接上文件夹选择对话框")
	}
	if strings.TrimSpace(startDir) == "" {
		if dir := s.gamesDir(); dir != "" {
			startDir = dir
		} else {
			startDir = s.roots.Home
		}
	}
	return s.pickFolder("选择游戏文件夹", startDir)
}

// links 是界面上能点开的几个网址。「关于」页按名字引用，界面不自己拼网址。
var links = map[string]string{
	"site": "https://savehub.cn",                         // 站点
	"repo": "https://github.com/CrazyStudent13/save-hub", // 源码
}

// SetURLOpener 接上「用默认浏览器打开网址」。由 main.go 接，只给 Go 侧用。
//
//wails:ignore
func (s *Service) SetURLOpener(fn func(url string) error) {
	s.openURL = fn
}

// OpenLink 用默认浏览器打开 links 里的一个网址。
func (s *Service) OpenLink(key string) error {
	url, ok := links[key]
	if !ok {
		return fmt.Errorf("没有这个链接：%s", key)
	}
	if s.openURL == nil {
		return errors.New("没有接上浏览器")
	}
	return s.openURL(url)
}

// OpenPath 在系统的文件管理器里打开一个文件夹。
func (s *Service) OpenPath(path string) error {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return fmt.Errorf("文件夹不存在：%s", path)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("打不开文件夹：%w", err)
	}
	// 文件管理器不随本程序退出，不等它结束。
	go cmd.Wait()
	return nil
}

// Storage 返回所有存放位置的概况：每个位置各占多少、还剩多少，主位置排在第一个；
// 总数和总占用是所有位置加起来的。别的位置打不开（盘没插上）只标出来，不报错。
func (s *Service) Storage() (StorageInfo, error) {
	if err := s.store.Err(); err != nil {
		return StorageInfo{}, err
	}
	lib := s.store.Library()
	info := StorageInfo{Root: s.store.Root(), Free: diskFree(s.store.Root()), Games: len(lib.Games), Locations: []LocationView{}}
	if ro := s.store.ReadOnly(); ro != nil {
		info.Notice = ro.Error()
	}
	// 基础数据自己的大小：主位置里除存档和游戏本体（默认的 common）之外的部分。
	skip := []string{store.SnapshotsPath(s.store.Root())}
	if games := s.gamesDir(); games != "" && within(s.store.Root(), games) {
		skip = append(skip, games)
	}
	info.BaseUsed = dirBytesSkipping(s.store.Root(), skip...)
	main := LocationView{Path: info.Root, Main: true, Default: lib.DefaultLocation == "", Free: info.Free}
	// 主位置的 snapshots 读不到是库本身出了问题，照旧报错。
	count, used, err := countSnapshots(s.store.SnapshotsDir())
	if err != nil {
		return info, err
	}
	main.Count, main.Used = count, used
	info.Locations = append(info.Locations, main)
	for _, loc := range lib.Locations {
		v := LocationView{ID: loc.ID, Path: loc.Path, Default: loc.ID == lib.DefaultLocation}
		if count, used, err := countSnapshots(filepath.Join(loc.Path, "snapshots")); err == nil {
			v.Count, v.Used = count, used
		}
		// 刚添加、还没用过的位置文件夹还不存在：剩余空间按它最近一级存在的上级算。
		if v.Free = diskFree(loc.Path); v.Free < 0 {
			v.Free = diskFree(nearestExisting(loc.Path))
		}
		info.Locations = append(info.Locations, v)
	}
	for _, g := range lib.Games {
		if len(g.Snapshots) == 0 {
			continue
		}
		for i := range info.Locations {
			if info.Locations[i].ID == g.Location {
				info.Locations[i].Games++
			}
		}
	}
	// 放着备份却找不到路径的位置（盘没插上之类）标出来：放在那儿的备份暂时用不了。
	for i := range info.Locations {
		loc := &info.Locations[i]
		if !loc.Main && loc.Games > 0 {
			if _, err := os.Stat(loc.Path); err != nil {
				loc.Missing = true
			}
		}
	}
	for _, v := range info.Locations {
		info.Count += v.Count
		info.Used += v.Used
	}
	return info, nil
}

// countSnapshots 数一个 snapshots 目录里的快照和它们占用的字节数。快照按游戏分文件夹放，
// 数的是每个游戏文件夹下面的；还平铺在外面的旧快照（名字就是 16 位十六进制的编号）也算。
// tmp- 开头的是复制到一半的临时文件夹，不算。
func countSnapshots(dir string) (int, int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, err
	}
	count, used := 0, int64(0)
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "tmp-") {
			continue
		}
		if store.IsID(e.Name()) {
			count++
			used += dirBytes(filepath.Join(dir, e.Name()))
			continue
		}
		gameDir := filepath.Join(dir, e.Name())
		inner, err := os.ReadDir(gameDir)
		if err != nil {
			continue
		}
		for _, snap := range inner {
			if snap.IsDir() && store.IsID(snap.Name()) {
				count++
				used += dirBytes(filepath.Join(gameDir, snap.Name()))
			}
		}
	}
	return count, used, nil
}

// dirBytes 算一个文件夹里全部文件的总字节数。读不到的条目跳过。
func dirBytes(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// dirBytesSkipping 算一个文件夹里全部文件的总字节数，skip 里列出的子目录整个不算。
// 读不到的条目跳过。
func dirBytesSkipping(dir string, skip ...string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			for _, s := range skip {
				if s != "" && sameDir(p, s) {
					return fs.SkipDir
				}
			}
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}
