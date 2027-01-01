package scan

import (
	"os"
	"strings"
)

// unitySlotLimits 是已确认的 Unity 游戏手动存档位上限，按主程序名（小写）登记。
// Unity 引擎本身没有统一上限；目前还没收录具体游戏，以后要加规则直接往这张表里补，
// 不用改 SaveSlotLimit 的分发逻辑。
var unitySlotLimits = map[string]int{}

func unitySlotLimit(installDir string) int {
	if len(unitySlotLimits) == 0 || !isDir(installDir) {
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
		if limit := unitySlotLimits[strings.ToLower(e.Name())]; limit > 0 {
			return limit
		}
	}
	return 0
}
