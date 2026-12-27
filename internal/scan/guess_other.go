//go:build !windows

package scan

// DirGuess 和 GuessDirs 只在 Windows 上有：按盘符找目录是 Windows 的玩法。
type DirGuess struct {
	Key  string
	Path string
	Exes []string
}

// GuessDirs 在别的平台返回空。
func GuessDirs() []DirGuess {
	return nil
}
