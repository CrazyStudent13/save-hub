//go:build !windows

package service

// diskFree 在 Windows 以外的平台先不查，返回 -1 表示不知道。Mac 的支持放到后面做。
func diskFree(string) int64 { return -1 }
