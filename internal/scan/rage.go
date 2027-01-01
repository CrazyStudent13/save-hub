package scan

import (
	"os"
	"strings"
)

// GTA V（传承版和增强版）和 Red Dead Redemption 2 都有 15 个手动存档位，
// 自动存档单独占一格，不算在手动上限里。
const rageManualSlotLimit = 15

// rageSlotLimit 只按代表作的主程序认：RAGE 引擎还有 GTA IV、Max Payne 3 等，
// 存档位数量并不一样，不能见到 RAGE 特征就套用 15。
func rageSlotLimit(installDir string) int {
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
		case "gta5.exe", "gta5_enhanced.exe", "playgta5.exe", "rdr2.exe", "playrdr2.exe":
			return rageManualSlotLimit
		}
	}
	return 0
}
