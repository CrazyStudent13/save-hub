//go:build windows

package scan

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	shell32                  = windows.NewLazySystemDLL("shell32.dll")
	ole32                    = windows.NewLazySystemDLL("ole32.dll")
	procSHGetKnownFolderPath = shell32.NewProc("SHGetKnownFolderPath")
	procCoTaskMemFree        = ole32.NewProc("CoTaskMemFree")
)

// Windows「已知文件夹」的 ID。
var (
	folderLocalLow   = mustGUID("{A520A1A4-1780-4FF6-BD18-167343320F02}")
	folderRoaming    = mustGUID("{3EB685DB-65F9-4CF6-A03A-E3EF65729F3D}")
	folderLocal      = mustGUID("{F1B32785-6FBA-4FCF-9D55-7B8E7F157091}")
	folderDocuments  = mustGUID("{FDD39AD0-238F-46AF-ADB4-6C85480369C7}")
	folderSavedGames = mustGUID("{4C5C32FF-BB9D-43B0-B5B4-2D72E54EAAA4}")
)

func mustGUID(s string) *windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return &g
}

// DefaultRoots 定位嗅探要用的系统目录。
func DefaultRoots() Roots {
	home, _ := os.UserHomeDir()
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	return Roots{
		Home:          home,
		LocalLow:      knownFolder(folderLocalLow, filepath.Join(home, "AppData", "LocalLow")),
		Roaming:       knownFolder(folderRoaming, os.Getenv("APPDATA")),
		Local:         knownFolder(folderLocal, os.Getenv("LOCALAPPDATA")),
		Documents:     knownFolder(folderDocuments, filepath.Join(home, "Documents")),
		SavedGames:    knownFolder(folderSavedGames, filepath.Join(home, "Saved Games")),
		Steam:         steamDir(),
		EpicManifests: epicManifestsDir(),
	}
}

// knownFolder 向系统问「已知文件夹」在哪。这些位置会被 OneDrive 之类的挪走
// （「文档」最常见），拼环境变量不一定对，所以直接问。
func knownFolder(id *windows.GUID, fallback string) string {
	var ptr *uint16
	ret, _, _ := procSHGetKnownFolderPath.Call(uintptr(unsafe.Pointer(id)), 0, 0, uintptr(unsafe.Pointer(&ptr)))
	if ret != 0 || ptr == nil {
		return fallback
	}
	path := windows.UTF16PtrToString(ptr)
	_, _, _ = procCoTaskMemFree.Call(uintptr(unsafe.Pointer(ptr)))
	return path
}

// steamDir 从注册表里找 Steam 的安装目录，没装返回空。
func steamDir() string {
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetStringValue("SteamPath"); err == nil && isDir(v) {
			return filepath.Clean(v)
		}
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetStringValue("InstallPath"); err == nil && isDir(v) {
			return filepath.Clean(v)
		}
	}
	return ""
}

// epicManifestsDir 从 ProgramData 找回 Epic Games Launcher 的安装清单目录，没有就返回空。
func epicManifestsDir() string {
	root := os.Getenv("ProgramData")
	if root == "" {
		return ""
	}
	dir := filepath.Join(root, "Epic", "EpicGamesLauncher", "Data", "Manifests")
	if isDir(dir) {
		return dir
	}
	return ""
}

// exeHint 按 Unity 的惯例猜进程名：游戏的可执行文件通常和产品同名。
func exeHint(product string) []string {
	return []string{strings.ToLower(product + ".exe")}
}
