package scan

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// SteamLocalizedNames 从本机 Steam 的 appinfo 缓存里读出指定 AppID 的多语言游戏名。
// 返回 appid → 语言代码 → 标题；读不到或格式不认识的 AppID 不放进结果。
// 只读本地缓存，不联网；Steam 没装或缓存还没生成时返回空。
func SteamLocalizedNames(steamRoot string, appIDs []string) map[string]map[string]string {
	out := map[string]map[string]string{}
	if steamRoot == "" {
		return out
	}
	seen := map[string]bool{}
	for _, id := range appIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		n, err := strconv.ParseUint(id, 10, 32)
		if err != nil {
			continue
		}
		shard := steamShardIndex(uint32(n))
		path := filepath.Join(steamRoot, "appcache", "appinfo", fmt.Sprintf("appinfo_%02x.vdf", shard))
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		names, err := steamNamesInShard(data, id)
		if err != nil || len(names) == 0 {
			continue
		}
		out[id] = names
	}
	return out
}

// steamShardIndex 是 Steam appinfo 分片号：AppID 经过 MurmurHash3 finalizer 后取低 8 位。
func steamShardIndex(appID uint32) byte {
	h := appID
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return byte(h)
}

// steamNamesInShard 从一份 appinfo_XX.vdf 里找指定 AppID 的游戏名。
func steamNamesInShard(data []byte, appID string) (map[string]string, error) {
	if len(data) < 44 {
		return nil, errors.New("appinfo 分片太短")
	}
	u32 := func(off int) uint32 { return binary.LittleEndian.Uint32(data[off : off+4]) }
	magic := u32(0)
	if magic>>8 != 0x075644 || magic&0xff != 42 {
		return nil, fmt.Errorf("不认识的 appinfo 版本：0x%08x", magic)
	}
	appCount := int(u32(16))
	indexSize := int(u32(20))
	stringCount := int(u32(24))
	stringTableSize := int(u32(28))
	dataSize := int(u32(32))
	indexStart := 44
	stringStart := indexStart + indexSize
	dataStart := stringStart + stringTableSize
	if indexSize < 0 || stringTableSize < 0 || dataSize < 0 ||
		stringStart < indexStart || dataStart < stringStart || dataStart+dataSize > len(data) {
		return nil, errors.New("appinfo 分片长度不对")
	}

	keys, err := steamStringTable(data[stringStart:dataStart], stringCount)
	if err != nil {
		return nil, err
	}

	pos := indexStart
	for i := 0; i < appCount; i++ {
		if pos+16 > len(data) {
			return nil, errors.New("appinfo 索引被截断")
		}
		id := binary.LittleEndian.Uint32(data[pos : pos+4])
		dataOffset := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		entrySize := int(binary.LittleEndian.Uint32(data[pos+8 : pos+12]))
		summarySize := int(binary.LittleEndian.Uint32(data[pos+12 : pos+16]))
		next := pos + 16 + summarySize
		if summarySize < 0 || next <= pos || next > len(data) {
			return nil, errors.New("appinfo 索引条目长度不对")
		}
		if strconv.FormatUint(uint64(id), 10) == appID {
			start := dataStart + dataOffset
			end := start + entrySize
			if dataOffset < 0 || entrySize < 20 || start < dataStart || end > dataStart+dataSize || end > len(data) {
				return nil, errors.New("appinfo 数据条目长度不对")
			}
			// 数据条目前面 20 字节是 binary VDF 的 SHA-1。
			return steamLocalizedFromVDF(data[start+20:end], keys)
		}
		pos = next
	}
	return nil, errors.New("appinfo 分片里没有这个 AppID")
}

// steamStringTable 读 Steam appinfo 的字符串表：一串以 0 结尾的 UTF-8 字符串，没有计数前缀。
func steamStringTable(region []byte, count int) ([]string, error) {
	keys := make([]string, 0, count)
	pos := 0
	for i := 0; i < count; i++ {
		if pos >= len(region) {
			return nil, errors.New("字符串表被截断")
		}
		n := bytes.IndexByte(region[pos:], 0)
		if n < 0 {
			return nil, errors.New("字符串表末尾没有结束符")
		}
		keys = append(keys, string(region[pos:pos+n]))
		pos += n + 1
	}
	return keys, nil
}

type steamKVReader struct {
	data []byte
	pos  int
	keys []string
}

func (r *steamKVReader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, errors.New("VDF 数据被截断")
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *steamKVReader) readKey() (string, error) {
	if r.pos+4 > len(r.data) {
		return "", errors.New("VDF 键被截断")
	}
	idx := int(int32(binary.LittleEndian.Uint32(r.data[r.pos : r.pos+4])))
	r.pos += 4
	if idx < 0 || idx >= len(r.keys) {
		return "", fmt.Errorf("VDF 键下标越界：%d", idx)
	}
	return r.keys[idx], nil
}

func (r *steamKVReader) readString() (string, error) {
	if r.pos >= len(r.data) {
		return "", errors.New("VDF 字符串被截断")
	}
	n := bytes.IndexByte(r.data[r.pos:], 0)
	if n < 0 {
		return "", errors.New("VDF 字符串末尾没有结束符")
	}
	s := strings.ToValidUTF8(string(r.data[r.pos:r.pos+n]), "\uFFFD")
	r.pos += n + 1
	return s, nil
}

func (r *steamKVReader) skip(n int) error {
	if n < 0 || r.pos+n > len(r.data) {
		return errors.New("VDF 值被截断")
	}
	r.pos += n
	return nil
}

// skipValue 跳过不关心的值。类型编号和 Steam 的 binary VDF 一致。
func (r *steamKVReader) skipValue(t byte) error {
	switch t {
	case 1: // String
		_, err := r.readString()
		return err
	case 2, 3, 4, 6: // Int32、Float32、Pointer、Color
		return r.skip(4)
	case 5: // WideString：Steam 写的是 int32 字符数（含结尾的 0）
		if r.pos+4 > len(r.data) {
			return errors.New("VDF 宽字符串长度被截断")
		}
		n := int(int32(binary.LittleEndian.Uint32(r.data[r.pos : r.pos+4])))
		r.pos += 4
		if n < 0 {
			return errors.New("VDF 宽字符串长度为负")
		}
		return r.skip(n * 2)
	case 7, 10: // UInt64、Int64
		return r.skip(8)
	case 9: // BinaryBlob
		if r.pos+4 > len(r.data) {
			return errors.New("VDF 二进制块长度被截断")
		}
		n := int(binary.LittleEndian.Uint32(r.data[r.pos : r.pos+4]))
		r.pos += 4
		return r.skip(n)
	default:
		return fmt.Errorf("不认识的 VDF 值类型：%d", t)
	}
}

// steamLocalizedFromVDF 从一个 App 的 binary VDF 里取出 common/name 和 common/name_localized。
// 中文游戏的 common/name 才是中文全名（比如 葬花·暗黑桃花源），name_localized 里可能只有英文；
// 缺简体中文标题且 common/name 是中文时拿它兜底。
func steamLocalizedFromVDF(vdf []byte, keys []string) (map[string]string, error) {
	r := &steamKVReader{data: vdf, keys: keys}
	names := map[string]string{}
	var defaultName string
	t, err := r.readByte()
	if err != nil {
		return nil, err
	}
	if t == 8 || t == 11 {
		return names, nil
	}
	key, err := r.readKey()
	if err != nil {
		return nil, err
	}
	if t != 0 {
		return nil, fmt.Errorf("VDF 根不是对象（类型 %d）", t)
	}
	if err := r.readObject([]string{key}, names, &defaultName); err != nil {
		return nil, err
	}
	// ValveKeyValue 读根对象后还要求一个结束标记。
	t, err = r.readByte()
	if err != nil {
		return nil, err
	}
	if t != 8 && t != 11 {
		return nil, errors.New("VDF 根对象后面还有多余数据")
	}
	for lang, title := range names {
		title = strings.TrimSpace(title)
		if title == "" {
			delete(names, lang)
		} else {
			names[lang] = title
		}
	}
	defaultName = strings.TrimSpace(defaultName)
	if defaultName != "" && names["schinese"] == "" && hasHan(defaultName) && !hasKana(defaultName) {
		names["schinese"] = defaultName
	}
	return names, nil
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func hasKana(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			return true
		}
	}
	return false
}

func (r *steamKVReader) readObject(path []string, names map[string]string, defaultName *string) error {
	for {
		t, err := r.readByte()
		if err != nil {
			return err
		}
		if t == 8 || t == 11 {
			return nil
		}
		key, err := r.readKey()
		if err != nil {
			return err
		}
		if t == 0 {
			if err := r.readObject(append(path, key), names, defaultName); err != nil {
				return err
			}
			continue
		}
		if t == 1 {
			value, err := r.readString()
			if err != nil {
				return err
			}
			if len(path) >= 2 && path[len(path)-2] == "common" && path[len(path)-1] == "name_localized" {
				names[key] = value
			} else if len(path) >= 1 && path[len(path)-1] == "common" && key == "name" {
				*defaultName = value
			}
			continue
		}
		if err := r.skipValue(t); err != nil {
			return err
		}
	}
}
