package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/saves"
	"github.com/CrazyStudent13/save-hub/internal/summary"
)

type restorePick struct {
	pick     archive.Entry
	root     snapshotRootMap
	localRel string
}

type rpgGlobalPatch struct {
	snapName   string // 快照里的相对路径
	localRel   string // 当前存档根目录下的相对路径
	targetRoot string
	data       []byte
}

type rpgGlobalGroup struct {
	snapName   string
	localRel   string
	targetRoot string
	variant    string
	slots      []int
}

// planRPGGlobalPatches 为选中的 RPG Maker MV/MZ 存档位准备对应的 global.* 读档索引更新。
// 只改选中槽位在本机索引里的那一项，其他槽位保持本机原样；快照或本机索引读不出来时
// 在动手前报错，本地存档保持原样。
func planRPGGlobalPatches(snapDir string, entries []archive.Entry, picks []restorePick) ([]rpgGlobalPatch, error) {
	entryByLower := make(map[string]string, len(entries))
	for _, e := range entries {
		entryByLower[strings.ToLower(e.Name)] = e.Name
	}
	explicit := make(map[string]bool, len(picks))
	for _, p := range picks {
		explicit[strings.ToLower(p.pick.Name)] = true
	}

	groups := map[string]*rpgGlobalGroup{}
	for _, p := range picks {
		slot, ext, ok := saves.RPGMakerModernSlot(p.localRel)
		if !ok {
			continue
		}
		snapDirPart := path.Dir(p.pick.Name)
		globalSnap := "global." + ext
		if snapDirPart != "." && snapDirPart != "" {
			globalSnap = path.Join(snapDirPart, globalSnap)
		}
		actual, exists := entryByLower[strings.ToLower(globalSnap)]
		if !exists {
			continue
		}
		if explicit[strings.ToLower(actual)] {
			continue
		}
		localDir := path.Dir(p.localRel)
		localGlobal := "global." + ext
		if localDir != "." && localDir != "" {
			localGlobal = path.Join(localDir, localGlobal)
		}
		key := strings.ToLower(actual)
		g := groups[key]
		if g == nil {
			variant := "MZ"
			if ext == "rpgsave" {
				variant = "MV"
			}
			g = &rpgGlobalGroup{
				snapName:   actual,
				localRel:   localGlobal,
				targetRoot: p.root.target,
				variant:    variant,
			}
			groups[key] = g
		}
		g.slots = append(g.slots, slot)
	}

	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	patches := make([]rpgGlobalPatch, 0, len(keys))
	for _, key := range keys {
		g := groups[key]
		data, err := buildRPGGlobalPatch(snapDir, g)
		if err != nil {
			return nil, err
		}
		patches = append(patches, rpgGlobalPatch{
			snapName:   g.snapName,
			localRel:   g.localRel,
			targetRoot: g.targetRoot,
			data:       data,
		})
	}
	return patches, nil
}

func buildRPGGlobalPatch(snapDir string, g *rpgGlobalGroup) ([]byte, error) {
	snapData, err := os.ReadFile(filepath.Join(snapDir, filepath.FromSlash(g.snapName)))
	if err != nil {
		return nil, fmt.Errorf("读取备份里的 %s 失败：%w", g.snapName, err)
	}
	snapArr, err := unpackRPGGlobalArray(snapData)
	if err != nil {
		return nil, fmt.Errorf("备份里的 %s 读档索引格式不对：%w", g.snapName, err)
	}

	localPath := filepath.Join(g.targetRoot, filepath.FromSlash(g.localRel))
	var localArr []json.RawMessage
	localData, err := os.ReadFile(localPath)
	switch {
	case err == nil:
		localArr, err = unpackRPGGlobalArray(localData)
		if err != nil {
			return nil, fmt.Errorf("当前的 %s 读档索引格式不对：%w", g.localRel, err)
		}
	case errors.Is(err, os.ErrNotExist):
		// 本地还没有读档索引：新建一个数组，只放这次恢复的槽位。
	default:
		return nil, fmt.Errorf("读取当前的 %s 失败：%w", g.localRel, err)
	}

	maxSlot := -1
	for _, slot := range g.slots {
		if slot > maxSlot {
			maxSlot = slot
		}
	}
	if maxSlot >= 0 && len(localArr) <= maxSlot {
		extended := make([]json.RawMessage, maxSlot+1)
		copy(extended, localArr)
		localArr = extended
	}
	for _, slot := range g.slots {
		if slot < 0 {
			continue
		}
		if slot < len(snapArr) {
			localArr[slot] = slices.Clone(snapArr[slot])
		} else {
			localArr[slot] = nil
		}
	}
	raw, err := json.Marshal(localArr)
	if err != nil {
		return nil, fmt.Errorf("生成 %s 读档索引失败：%w", g.localRel, err)
	}
	packed, err := summary.PackRPGMaker(raw, g.variant)
	if err != nil {
		return nil, fmt.Errorf("压缩 %s 读档索引失败：%w", g.localRel, err)
	}
	return packed, nil
}

func unpackRPGGlobalArray(data []byte) ([]json.RawMessage, error) {
	raw, _, ok := summary.UnpackRPGMaker(data)
	if !ok {
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) > 0 && trimmed[0] == '[' && json.Valid(trimmed) {
			raw = trimmed
			ok = true
		}
	}
	if !ok {
		return nil, errors.New("不是能解开的 RPG Maker 存档")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, errors.New("内容不是数组")
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(trimmed, &arr); err != nil {
		return nil, err
	}
	return arr, nil
}
