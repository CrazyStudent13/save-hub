//go:build !windows

package scan

// uninstallDirs 只在 Windows 上有（注册表是 Windows 的东西），别的平台返回空。
func uninstallDirs() map[string]string {
	return nil
}
