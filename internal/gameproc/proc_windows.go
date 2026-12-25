//go:build windows

package gameproc

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Load 取一份当前的进程快照。
func Load() (*Table, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)

	var t Table
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err := windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		t.procs = append(t.procs, proc{
			Name: strings.ToLower(windows.UTF16ToString(entry.ExeFile[:])),
			Path: imagePath(entry.ProcessID),
		})
	}
	if len(t.procs) == 0 {
		return nil, errors.New("没有取到任何进程")
	}
	return &t, nil
}

// imagePath 取进程可执行文件的完整路径。没权限的进程拿不到，返回空。
func imagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

// Locked 返回 files 里正被别的进程打开着的那些。
// 用来配合引擎的特征判断游戏在不在：Unity 游戏运行期间一直开着 Player.log。
// 文件不存在、没权限都不算占用——只有「别人正开着」才算。
func Locked(files []string) []string {
	var locked []string
	for _, f := range files {
		p, err := windows.UTF16PtrFromString(f)
		if err != nil {
			continue
		}
		// 共享模式给 0：只要还有别的句柄开着这个文件，这次打开就会因共享冲突失败。
		h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
				locked = append(locked, f)
			}
			continue
		}
		windows.CloseHandle(h)
	}
	return locked
}
