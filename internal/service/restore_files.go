package service

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/archive"
	"github.com/CrazyStudent13/save-hub/internal/store"
)

// SnapshotFile 是一份备份里的一个文件，给「单独恢复」挑选用。
type SnapshotFile struct {
	Name     string `json:"name"`     // 备份里的相对路径，斜杠分隔
	Size     int64  `json:"size"`     // 字节数
	Modified string `json:"modified"` // 备份时这个文件的修改时间
}

// SnapshotFiles 列出一份备份里的全部文件。留底里的也可以列：它和存档位里的是同一种包。
func (s *Service) SnapshotFiles(gameID string, snapshotID string) ([]SnapshotFile, error) {
	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return nil, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	snap, ok := g.Snapshot(snapshotID)
	if !ok {
		return nil, fmt.Errorf("%w：快照 %s", store.ErrNotFound, snapshotID)
	}
	entries, err := archive.List(s.store.SnapshotDir(g, snap.ID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("备份文件不见了，列不出里面有什么")
	}
	if err != nil {
		return nil, err
	}
	files := make([]SnapshotFile, 0, len(entries))
	for _, e := range entries {
		// 压缩包里记的是世界标准时间，给人看的要换成本地时间，不然差出几个小时。
		files = append(files, SnapshotFile{Name: e.Name, Size: e.Size, Modified: e.Modified.Local().Format(TimeLayout)})
	}
	return files, nil
}

// 中途失败时的两种局面，决定怎么跟用户说。errUntouched 是动手前就停了，本地一个字节都没动；
// errNotRolledBack 是有文件没能回到原来的样子，要把位置告诉用户。
var (
	errUntouched     = errors.New("已中止，本地存档没有改动")
	errNotRolledBack = errors.New("没能回到原来的样子")
)

// swap 记一次做完的文件换入，撤销时用。
type swap struct {
	rel    string // 备份包里的相对路径
	target string // 存档目录里的位置
	aside  string // 原来的文件挪到了哪儿；本地原本没有这个文件时为空
}

// RestoreFiles 把备份里名为 files 的那几个文件放回游戏的本地存档目录，别的不动。
// 很多游戏是一个存档位一个文件，靠它就能单独恢复游戏里的某一个存档位。
//
// 顺序和 Restore 一样，任何一步失败都不会让本地存档停在半新半旧的状态：
//
//  1. 游戏在运行就拦下。
//  2. 校验备份，并认一下要的文件都在里面。
//  3. 把本地此刻的整套存档留一份底。留不了就中止，本地存档一个字节都不动。
//  4. 要的文件复制到旁边的临时目录。
//  5. 一个一个换入：原文件挪开、新的顶上。中途失败，已经换好的全部换回来。
func (s *Service) RestoreFiles(gameID string, snapshotID string, files []string) (RestoreResult, error) {
	var res RestoreResult
	if len(files) == 0 {
		return res, errors.New("没有选中要恢复的文件")
	}
	if err := s.beginOp(); err != nil {
		return res, err
	}
	defer s.endOp()

	g, ok := s.store.Library().Find(gameID)
	if !ok {
		return res, fmt.Errorf("%w：游戏 %s", store.ErrNotFound, gameID)
	}
	snap, ok := g.Snapshot(snapshotID)
	if !ok {
		return res, fmt.Errorf("%w：快照 %s", store.ErrNotFound, snapshotID)
	}
	if g.RegistryKey != "" {
		return res, errors.New("注册表存档按整套恢复，请在备份存档上使用全部恢复")
	}
	paths := g.SavePaths()
	for _, p := range paths {
		if err := s.checkSaveDir(p); err != nil {
			return res, err
		}
	}

	// 1. 游戏在运行就拦下。它退出时会把内存里的进度写回去，把刚放回的文件冲掉。
	procs, _ := s.loadProcs()
	if hits := s.running(g, procs); len(hits) > 0 {
		return res, fmt.Errorf("%w：%s。请先退出游戏再恢复", ErrGameRunning, strings.Join(hits, "、"))
	}

	// 2. 校验备份，认文件。
	if err := s.checkSnapshot(g, snap); err != nil {
		return res, err
	}
	snapDir := s.store.SnapshotDir(g, snap.ID)
	entries, err := archive.List(snapDir)
	if err != nil {
		return res, err
	}
	picks := make([]archive.Entry, 0, len(files))
	for _, name := range files {
		if slices.ContainsFunc(picks, func(e archive.Entry) bool { return e.Name == name }) {
			continue
		}
		if at := slices.IndexFunc(entries, func(e archive.Entry) bool { return e.Name == name }); at >= 0 {
			picks = append(picks, entries[at])
		} else {
			return res, fmt.Errorf("这份备份里没有 %s", name)
		}
	}
	maps, err := s.snapshotRootMaps(g, snap)
	if err != nil {
		return res, fmt.Errorf("%w：%w", errUntouched, err)
	}
	plans := make([]restorePick, 0, len(picks))
	for _, pick := range picks {
		root, localRel, ok := resolveSnapshotFile(maps, pick.Name)
		if !ok {
			return res, fmt.Errorf("%w：这份备份里的文件位置对不上当前游戏：%s", errUntouched, pick.Name)
		}
		plans = append(plans, restorePick{pick: pick, root: root, localRel: localRel})
	}
	patches, err := planRPGGlobalPatches(snapDir, entries, plans)
	if err != nil {
		return res, fmt.Errorf("%w：%w", errUntouched, err)
	}

	// 3. 留底。留的是此刻的整套存档，所以想整套退回动手前也做得到。
	present, err := anyRestoreTargetPresent(paths)
	if err != nil {
		return res, err
	}
	if present {
		keptID, err := s.keepCurrent(g)
		if err != nil {
			return res, fmt.Errorf("%w：%w", errUntouched, fmt.Errorf("恢复前留底失败：%w", err))
		}
		res.KeptID = keptID
	}

	// 4. 要的文件复制到旁边的临时目录，和存档目录在同一个盘，换入时改名就是瞬间的。
	var stageRoots []string
	addStageRoot := func(root string) {
		if !slices.Contains(stageRoots, root) {
			stageRoots = append(stageRoots, root)
		}
	}
	for _, plan := range plans {
		addStageRoot(plan.root.target)
	}
	for _, patch := range patches {
		addStageRoot(patch.targetRoot)
	}
	stagings := map[string]string{}
	cleanupStaging := func() {
		for _, root := range stageRoots {
			os.RemoveAll(root + stagingSuffix)
		}
	}
	for _, root := range stageRoots {
		staging := root + stagingSuffix
		stagings[root] = staging
		os.RemoveAll(staging)
		if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
			cleanupStaging()
			return res, fmt.Errorf("%w：%w", errUntouched, err)
		}
	}
	type restoreOp struct {
		name   string
		target string
		staged string
	}
	ops := make([]restoreOp, 0, len(plans)+len(patches))
	for _, plan := range plans {
		staging := stagings[plan.root.target]
		if _, err := archive.CopyFile(snapDir, plan.pick.Name, staging); err != nil {
			cleanupStaging()
			return res, fmt.Errorf("%w：%w", errUntouched, fmt.Errorf("读取备份失败：%w", err))
		}
		ops = append(ops, restoreOp{
			name:   plan.pick.Name,
			target: filepath.Join(plan.root.target, filepath.FromSlash(plan.localRel)),
			staged: filepath.Join(staging, filepath.FromSlash(plan.pick.Name)),
		})
	}
	for _, patch := range patches {
		staging := stagings[patch.targetRoot]
		staged := filepath.Join(staging, filepath.FromSlash(patch.snapName))
		if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
			cleanupStaging()
			return res, fmt.Errorf("%w：%w", errUntouched, err)
		}
		if err := os.WriteFile(staged, patch.data, 0o644); err != nil {
			cleanupStaging()
			return res, fmt.Errorf("%w：%w", errUntouched, err)
		}
		ops = append(ops, restoreOp{
			name:   patch.snapName,
			target: filepath.Join(patch.targetRoot, filepath.FromSlash(patch.localRel)),
			staged: staged,
		})
	}

	// 5. 换入。abort 收走临时目录，把已经换好的按相反顺序换回去，再按局面说明原因。
	var done []swap
	abort := func(cause error) (RestoreResult, error) {
		cleanupStaging()
		var stuck []error
		for i := len(done) - 1; i >= 0; i-- {
			if err := undoSwap(s.rename, done[i]); err != nil {
				stuck = append(stuck, err)
			}
		}
		switch {
		case len(stuck) > 0:
			return RestoreResult{}, fmt.Errorf("%w：%w", errNotRolledBack, errors.Join(append([]error{cause}, stuck...)...))
		case errors.Is(cause, errUntouched), errors.Is(cause, errNotRolledBack):
			return RestoreResult{}, cause
		default:
			return RestoreResult{}, fmt.Errorf("恢复失败，已回滚到原来的存档：%w", cause)
		}
	}
	for _, op := range ops {
		sw := swap{rel: op.name, target: op.target}
		if err := os.MkdirAll(filepath.Dir(sw.target), 0o755); err != nil {
			return abort(fmt.Errorf("%w：%w", errUntouched, err))
		}
		if _, err := os.Stat(sw.target); err == nil {
			sw.aside = sw.target + oldSuffix
			os.RemoveAll(sw.aside) // 上一次没清掉的残渣
			if err := s.rename(sw.target, sw.aside); err != nil {
				return abort(fmt.Errorf("%w：挪不开现有的 %s，可能有程序正在使用它：%w", errUntouched, op.name, err))
			}
		}
		if err := s.rename(op.staged, sw.target); err != nil {
			cause := fmt.Errorf("没能把 %s 放进去：%w", op.name, err)
			if sw.aside != "" {
				if rbErr := s.rename(sw.aside, sw.target); rbErr != nil {
					cause = fmt.Errorf("%w：原来的 %s 挪开后没能放回原处（%v），它暂存在 %s，另有一份在「留底」里",
						errNotRolledBack, op.name, rbErr, sw.aside)
				}
			}
			return abort(cause)
		}
		done = append(done, sw)
	}

	// 旧的这会儿才删。删不干净不影响结果，只是留下一些占地方的东西。
	cleanupStaging()
	for _, sw := range done {
		if sw.aside != "" {
			if err := os.RemoveAll(sw.aside); err != nil {
				res.Warning = fmt.Sprintf("已恢复，但旧文件没能删干净：%s", sw.aside)
				break
			}
		}
	}
	return res, nil
}

// undoSwap 撤销一次做完的换入：挪开的旧文件放回原处；本地原本没有这个文件的话，把新放进去的删掉。
// 撤销不了时说明旧文件还在旁边哪儿，留底里也有一份。
func undoSwap(rename func(oldpath, newpath string) error, sw swap) error {
	if sw.aside == "" {
		if err := os.Remove(sw.target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("新放进去的 %s 没能撤掉（%v）", sw.rel, err)
		}
		return nil
	}
	if err := rename(sw.aside, sw.target); err != nil {
		return fmt.Errorf("原来的 %s 没能挪回去（%v），它暂存在 %s，另有一份在「留底」里", sw.rel, err, sw.aside)
	}
	return nil
}
