package scan

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// UnityLocalLowDir 按安装目录里 <游戏>_Data\app.info 记的公司名和产品名，算出这个 Unity 游戏在用户目录里的
// 数据目录：AppData\LocalLow\公司\产品。Unity 游戏默认把存档写在那里，不在游戏文件夹里。
// 有几个 *_Data 时先认和顶层 exe 同名的那个；没有 app.info，或者里面的名字带路径符号时返回空串。
func UnityLocalLowDir(installDir, localLow string) string {
	if installDir == "" || localLow == "" {
		return ""
	}
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return ""
	}
	exes := topLevelExeStems(entries)
	var preferred, others []string
	for _, e := range entries {
		if !e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), "_data") {
			continue
		}
		if slices.Contains(exes, strings.TrimSuffix(strings.ToLower(e.Name()), "_data")) {
			preferred = append(preferred, e.Name())
		} else {
			others = append(others, e.Name())
		}
	}
	slices.Sort(preferred)
	slices.Sort(others)
	for _, d := range append(preferred, others...) {
		company, product, ok := readUnityAppInfo(filepath.Join(installDir, d, "app.info"))
		if !ok || !isPlainName(company) || !isPlainName(product) {
			continue
		}
		return filepath.Join(localLow, company, product)
	}
	return ""
}

// isPlainName 判断 app.info 里的一个名字能不能直接当文件夹名：不能是空的、不能带路径分隔符，
// 也不能是「..」这种相对路径的写法，免得拼到用户目录外面去。
func isPlainName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:`) {
		return false
	}
	return true
}
