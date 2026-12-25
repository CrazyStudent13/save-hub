//go:build windows

package service

import "golang.org/x/sys/windows"

// diskFree 返回 path 所在磁盘的剩余字节数，查不到时返回 -1。
func diskFree(path string) int64 {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return -1
	}
	var available, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &available, &total, &free); err != nil {
		return -1
	}
	return int64(available)
}
