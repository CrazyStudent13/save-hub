package service

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// maxReadmeBytes 只读游戏自带的小 readme；超大文件不看。
const maxReadmeBytes = 2 << 20

// readmeMetaStart 是 readme 首行标题后面跟着的版本、日期、语言说明。
var readmeMetaStart = regexp.MustCompile(`(?i)\s*(?:\((?:multi[\s_-]?language|english|japanese|korean|chinese|简体中文|繁體中文|中文|多语言|多語言|日本語|한국어)\)|\bver(?:sion)?\.?\s*\d|\bv\.?\s*\d+\.\d+|\b\d{4}[/.-]\d{1,2}[/.-]\d{1,2}\b)`)

// readmeNonTitles 是 readme 标题区里可能出现的栏目名，不是游戏标题。
var readmeNonTitles = map[string]bool{
	"readme": true, "read me": true, "manual": true, "user manual": true,
	"preface": true, "introduction": true, "contents": true, "table of contents": true,
	"instructions": true, "notes": true, "notice": true, "important": true,
	"前言": true, "序言": true, "说明": true, "說明": true, "说明书": true, "說明書": true,
	"使用说明书": true, "使用說明書": true, "注意事项": true, "注意事項": true,
	"目录": true, "目錄": true, "手册": true, "手冊": true,
	"はじめに": true, "説明書": true, "取扱説明書": true, "目次": true,
	"머리말": true, "목차": true, "설명서": true,
}

// readmeLocalizedTitles 从安装目录（以及启动子目录的上一级）的游戏 readme 里读多语言标题。
// 文件按 readme_<语言代码>.txt 命名，如 readme_cns.txt、readme_cnt.txt、readme_en.txt。
// 这里只返回界面支持的四种语言；readme_kr 这类暂不提供选项的忽略。
func readmeLocalizedTitles(installDir string) map[string]string {
	dirs := installTitleDirs(installDir)
	if len(dirs) == 0 {
		return nil
	}
	titles := map[string]string{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			lang := readmeLanguage(e.Name())
			if lang == "" || titles[lang] != "" {
				continue
			}
			title := readReadmeTitle(filepath.Join(dir, e.Name()))
			if title == "" {
				continue
			}
			titles[lang] = title
		}
		if len(titles) == 4 {
			break
		}
	}
	if len(titles) == 0 {
		return nil
	}
	return titles
}

// readmeLanguage 从 readme_zh-CN.txt 这类文件名里取出界面用的语言代码。
func readmeLanguage(fileName string) string {
	low := strings.ToLower(fileName)
	ext := filepath.Ext(low)
	if ext != ".txt" && ext != ".md" {
		return ""
	}
	stem := strings.TrimSuffix(low, ext)
	var rest string
	switch {
	case strings.HasPrefix(stem, "readme"):
		rest = strings.TrimPrefix(stem, "readme")
	case strings.HasPrefix(stem, "read_me"):
		rest = strings.TrimPrefix(stem, "read_me")
	default:
		return ""
	}
	switch strings.Trim(rest, " _-.") {
	case "cns", "cn", "chs", "sc", "zh-cn", "zh_cn", "zhcn", "zh-hans", "zh_hans", "hans", "schinese":
		return "schinese"
	case "cnt", "tw", "cht", "tc", "zh-tw", "zh_tw", "zhtw", "zh-hant", "zh_hant", "hant", "tchinese":
		return "tchinese"
	case "en", "eng", "english":
		return "english"
	case "jp", "ja", "jpn", "japanese":
		return "japanese"
	}
	return ""
}

func readReadmeTitle(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxReadmeBytes {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text, ok := decodeReadmeText(data)
	if !ok {
		return ""
	}
	return extractReadmeTitle(text)
}

// decodeReadmeText 支持 UTF-8（可带 BOM）和带 BOM 的 UTF-16。
func decodeReadmeText(data []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		data = data[3:]
		if !utf8.Valid(data) {
			return "", false
		}
		return string(data), true
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return decodeUTF16(data[2:], binary.LittleEndian), true
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return decodeUTF16(data[2:], binary.BigEndian), true
	default:
		if !utf8.Valid(data) {
			return "", false
		}
		return string(data), true
	}
}

func decodeUTF16(data []byte, order binary.ByteOrder) string {
	if len(data)%2 == 1 {
		data = data[:len(data)-1]
	}
	units := make([]uint16, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		units = append(units, order.Uint16(data[i:i+2]))
	}
	return string(utf16.Decode(units))
}

// extractReadmeTitle 从 readme 开头取游戏标题。跳过空行、分隔线、栏目名和版本日期，
// 到第一个空行就停止，避免把正文第一句当成标题。
func extractReadmeTitle(text string) string {
	lines := strings.Split(text, "\n")
	seen := 0
	for _, raw := range lines {
		line := strings.TrimSpace(strings.TrimPrefix(raw, "\uFEFF"))
		if line == "" {
			if seen > 0 {
				break
			}
			continue
		}
		seen++
		if seen > 12 {
			break
		}
		text, ok := stripLeadingNonText(line)
		if !ok {
			continue
		}
		if loc := readmeMetaStart.FindStringIndex(text); loc != nil {
			text = text[:loc[0]]
		}
		title := strings.Trim(text, " \t-–—=_:：|")
		title = strings.Join(strings.Fields(title), " ")
		n := utf8.RuneCountInString(title)
		if n < 2 || n > 100 {
			continue
		}
		if readmeNonTitles[strings.ToLower(strings.TrimSpace(title))] {
			return "" // 已经到栏目名了，后面的正文不能当标题
		}
		return title
	}
	return ""
}

// stripLeadingNonText 去掉标题前面的 ■、//、#、分隔线这类装饰或注释符号。
func stripLeadingNonText(s string) (string, bool) {
	for i, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return s[i:], true
		}
	}
	return "", false
}
