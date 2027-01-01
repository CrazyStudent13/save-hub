package scan

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// AI6WIN 的手动存档固定是 001..100，101..120 分别是快速和自动存档。
const ai6WinManualSlotLimit = 100

// isAI6WinInstall 判断安装目录是不是 AI6WIN 游戏。emotedriver.dll 是引擎自带组件；
// 没有它时要求同时出现 FileInfo.xml 和 .arc 资源包，并在 FileInfo.xml 里看到引擎标记。
func isAI6WinInstall(dir string) bool {
	if !isDir(dir) {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	infoPath := ""
	hasArc := false
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		low := strings.ToLower(e.Name())
		if low == "emotedriver.dll" {
			return true
		}
		if low == "fileinfo.xml" {
			infoPath = filepath.Join(dir, e.Name())
		}
		if strings.HasSuffix(low, ".arc") {
			hasArc = true
		}
	}
	if infoPath == "" || !hasArc {
		return false
	}
	data, err := os.ReadFile(infoPath)
	if err != nil {
		return false
	}
	return bytes.Contains(data, []byte("<GameFile>")) || bytes.Contains(data, []byte("<ScriptArchive>"))
}

func ai6WinSlotLimit(installDir string) int {
	if isAI6WinInstall(installDir) {
		return ai6WinManualSlotLimit
	}
	return 0
}
