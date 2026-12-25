//go:build !windows

package gameproc

// Load 在非 Windows 平台不做进程枚举，返回空表，等于查不出任何在运行的游戏。
// Mac 的支持放到后面做。
func Load() (*Table, error) {
	return &Table{}, nil
}

// Locked 在非 Windows 平台不做文件占用检查。
func Locked(files []string) []string {
	return nil
}
