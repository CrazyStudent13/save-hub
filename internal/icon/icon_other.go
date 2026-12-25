//go:build !windows

package icon

import "errors"

// Extract 只在 Windows 上支持，别的平台还没有实现。
func Extract(exePath, dest string, size int) error {
	return errors.New("图标提取暂时只在 Windows 上支持")
}
