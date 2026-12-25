//go:build !windows

package scan

import (
	"os"
	"path/filepath"
)

// DefaultRoots 在非 Windows 平台只给出按惯例拼出来的位置。Mac 的支持放到后面做，
// 现在 LocalLow 这类目录留空，嗅探自然什么都找不到。
func DefaultRoots() Roots {
	home, _ := os.UserHomeDir()
	return Roots{
		Home:      home,
		Roaming:   envOr("XDG_CONFIG_HOME", filepath.Join(home, ".config")),
		Local:     envOr("XDG_DATA_HOME", filepath.Join(home, ".local", "share")),
		Documents: filepath.Join(home, "Documents"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// exeHint 在非 Windows 平台猜不出进程名。
func exeHint(string) []string {
	return nil
}
