package scan

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	nscripterDefaultSlots  = 9
	nscripterMaxSlots      = 999
	maxNScripterScriptSize = 32 << 20
)

// NScripter / ONScripter 按优先顺序读取的顶层脚本文件名，和 ONScripter 的查找顺序一致。
var nscripterScriptNames = []string{
	"0.txt",
	"00.txt",
	"nscr_sec.dat",
	"nscript.dat",
	"pscript.dat",
	"0.utf",
	"0.utf.txt",
	"nscript.txt",
}

var (
	nscripterSavenumberRe  = regexp.MustCompile(`(?i)^savenumber(?:[ \t]+|:)[ \t]*([0-9]+)\b`)
	nscripterSaveCommandRe = regexp.MustCompile(`(?i)\b(?:savegame2?|savefileexist|getsavestr|savetime)\b`)
	nscripterRmenuSaveRe   = regexp.MustCompile(`(?i)^rmenu\b[^\n]*,[ \t]*save[ \t]*(?:,|$)`)
	nscripterSystemSaveRe  = regexp.MustCompile(`(?i)\bsystemcall[ \t]+save\b`)
)

// isNScripterInstall 判断安装目录顶层有没有能读懂的 NScripter 脚本。
func isNScripterInstall(installDir string) bool {
	_, ok := readNScripterScript(installDir)
	return ok
}

func nscripterSlotLimit(installDir string) int {
	script, ok := readNScripterScript(installDir)
	if !ok {
		return 0
	}
	return parseNScripterSlotLimit(script)
}

// readNScripterScript 按引擎的顺序找第一个能解出定义区的脚本，返回解码后的文本。
func readNScripterScript(installDir string) (string, bool) {
	if !isDir(installDir) {
		return "", false
	}
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return "", false
	}
	files := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		files[strings.ToLower(e.Name())] = filepath.Join(installDir, e.Name())
	}
	for _, name := range nscripterScriptNames {
		p, ok := files[name]
		if !ok {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.Size() <= 0 || info.Size() > maxNScripterScriptSize {
			continue
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		script := strings.TrimPrefix(string(decodeNScripterScript(name, raw)), "\ufeff")
		if !looksLikeNScripterScript(script) {
			continue
		}
		return script, true
	}
	return "", false
}

func decodeNScripterScript(name string, data []byte) []byte {
	switch strings.ToLower(name) {
	case "nscript.dat", "pscript.dat":
		out := make([]byte, len(data))
		for i, b := range data {
			out[i] = b ^ 0x84
		}
		return out
	case "nscr_sec.dat":
		key := [...]byte{0x79, 0x57, 0x0d, 0x80, 0x04}
		out := make([]byte, len(data))
		for i, b := range data {
			out[i] = b ^ key[i%len(key)]
		}
		return out
	default:
		return data
	}
}

// looksLikeNScripterScript 要求脚本里有 *define 和 game，避免把碰巧同名的文本当成脚本。
func looksLikeNScripterScript(script string) bool {
	seenDefine, seenGame, inDefine := false, false, false
	for _, raw := range strings.Split(script, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		fields := strings.Fields(strings.ToLower(line))
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "*define":
			seenDefine, inDefine = true, true
		case "game":
			if inDefine {
				seenGame, inDefine = true, false
			}
		}
	}
	return seenDefine && seenGame
}

func parseNScripterSlotLimit(script string) int {
	inDefine := false
	explicit, explicitValid, explicitLimit := false, true, 0
	usesSave := false
	for _, raw := range strings.Split(script, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		low := strings.ToLower(line)
		fields := strings.Fields(low)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == "*define" {
			inDefine = true
			continue
		}
		if inDefine && fields[0] == "game" {
			inDefine = false
			continue
		}
		if inDefine && isNScripterSavenumberLine(low) {
			explicit = true
			explicitValid = false
			if m := nscripterSavenumberRe.FindStringSubmatch(low); m != nil {
				if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= nscripterMaxSlots {
					explicitValid, explicitLimit = true, n
				}
			}
			continue
		}
		if nscripterRmenuSaveRe.MatchString(low) ||
			nscripterSaveCommandRe.MatchString(low) ||
			nscripterSystemSaveRe.MatchString(low) {
			usesSave = true
		}
	}
	if explicit {
		if explicitValid {
			return explicitLimit
		}
		return 0
	}
	if usesSave {
		return nscripterDefaultSlots
	}
	return 0
}

func isNScripterSavenumberLine(low string) bool {
	if !strings.HasPrefix(low, "savenumber") {
		return false
	}
	if len(low) == len("savenumber") {
		return true
	}
	switch low[len("savenumber")] {
	case ' ', '\t', ':':
		return true
	}
	return false
}
