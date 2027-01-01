package scan

import (
	"os"
	"path/filepath"
	"strings"
)

// 逸剑风云决（Wandering Sword）的手动存档固定为 0.sav 到 59.sav，共 60 个存档位；
// JHSaveConfig.sav 里的 SaveGameList 也固定维护 60 项。
// Unreal Engine 本身没有统一的存档位上限，这里只按主程序认这一款游戏。
const wanderingSwordSlotLimit = 60

func unrealSlotLimit(installDir string) int {
	if !isDir(installDir) {
		return 0
	}
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		switch strings.ToLower(e.Name()) {
		case "jh.exe", "jh-win64-shipping.exe":
			return wanderingSwordSlotLimit
		}
	}
	if fileExists(filepath.Join(installDir, "Wandering_Sword", "Binaries", "Win64", "JH-Win64-Shipping.exe")) {
		return wanderingSwordSlotLimit
	}
	return 0
}
