package scan

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	rgssArchiveHeaderSize     = 8
	rgssArchiveMaxNameLength  = 4096
	rgssArchiveMaxEntries     = 100000
	rgssArchiveMaxScriptBytes = 32 << 20
)

// readRGSSEncryptedScripts 在安装目录根部的 Game.rgssad / Game.rgss2a / Game.rgss3a
// 里找 Data\Scripts.* 并解密出来。找不到或格式认不出时返回 nil。
func readRGSSEncryptedScripts(installDir string) []byte {
	entries, err := os.ReadDir(installDir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".rgssad", ".rgss2a", ".rgss3a":
		default:
			continue
		}
		data, err := readRGSSArchiveScript(filepath.Join(installDir, e.Name()))
		if err == nil && len(data) > 0 {
			return data
		}
	}
	return nil
}

func readRGSSArchiveScript(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	if size < rgssArchiveHeaderSize {
		return nil, errors.New("rgss archive: file too small")
	}
	header := make([]byte, rgssArchiveHeaderSize)
	if _, err := io.ReadFull(f, header); err != nil {
		return nil, err
	}
	if string(header[:6]) != "RGSSAD" || header[6] != 0 {
		return nil, errors.New("rgss archive: bad header")
	}
	switch header[7] {
	case 1:
		return readRGSSArchiveV1(f, size)
	case 3:
		return readRGSSArchiveV3(f, size)
	default:
		return nil, errors.New("rgss archive: unsupported version")
	}
}

func readRGSSArchiveV1(f *os.File, size int64) ([]byte, error) {
	key := uint32(0xDEADCAFE)
	pos := int64(rgssArchiveHeaderSize)
	nextKey := func() uint32 {
		v := key
		key = key*7 + 3
		return v
	}
	for n := 0; n < rgssArchiveMaxEntries && pos+4 <= size; n++ {
		rawLen, err := readRGSSUint32(f, pos)
		if err != nil {
			return nil, err
		}
		pos += 4
		nameLen := rawLen ^ nextKey()
		if nameLen == 0 || nameLen > rgssArchiveMaxNameLength || int64(nameLen)+4 > size-pos {
			return nil, errors.New("rgss archive: bad entry name length")
		}
		name := make([]byte, nameLen)
		if err := readRGSSAt(f, pos, name); err != nil {
			return nil, err
		}
		pos += int64(nameLen)
		for i := range name {
			name[i] ^= byte(nextKey())
		}
		rawSize, err := readRGSSUint32(f, pos)
		if err != nil {
			return nil, err
		}
		pos += 4
		fileSize := rawSize ^ nextKey()
		if int64(fileSize) > size-pos {
			return nil, errors.New("rgss archive: bad entry size")
		}
		if isRGSSScriptsEntry(string(name)) {
			if fileSize > rgssArchiveMaxScriptBytes {
				return nil, errors.New("rgss archive: script archive too large")
			}
			encrypted := make([]byte, fileSize)
			if err := readRGSSAt(f, pos, encrypted); err != nil {
				return nil, err
			}
			return rgssDecryptData(encrypted, key), nil
		}
		pos += int64(fileSize)
	}
	return nil, errors.New("rgss archive: scripts not found")
}

func readRGSSArchiveV3(f *os.File, size int64) ([]byte, error) {
	seed, err := readRGSSUint32(f, rgssArchiveHeaderSize)
	if err != nil {
		return nil, err
	}
	key := seed*9 + 3
	keyBytes := rgssKeyBytes(key)
	pos := int64(rgssArchiveHeaderSize + 4)
	for n := 0; n < rgssArchiveMaxEntries && pos+16 <= size; n++ {
		raw := make([]byte, 16)
		if err := readRGSSAt(f, pos, raw); err != nil {
			return nil, err
		}
		pos += 16
		offset := binary.LittleEndian.Uint32(raw[0:4]) ^ key
		fileSize := binary.LittleEndian.Uint32(raw[4:8]) ^ key
		dataKey := binary.LittleEndian.Uint32(raw[8:12]) ^ key
		nameLen := binary.LittleEndian.Uint32(raw[12:16]) ^ key
		if offset == 0 {
			break
		}
		if nameLen == 0 || nameLen > rgssArchiveMaxNameLength || int64(nameLen) > size-pos {
			return nil, errors.New("rgss archive: bad entry name length")
		}
		name := make([]byte, nameLen)
		if err := readRGSSAt(f, pos, name); err != nil {
			return nil, err
		}
		pos += int64(nameLen)
		for i := range name {
			name[i] ^= keyBytes[i%4]
		}
		if int64(offset)+int64(fileSize) > size {
			return nil, errors.New("rgss archive: bad entry bounds")
		}
		if isRGSSScriptsEntry(string(name)) {
			if fileSize > rgssArchiveMaxScriptBytes {
				return nil, errors.New("rgss archive: script archive too large")
			}
			encrypted := make([]byte, fileSize)
			if err := readRGSSAt(f, int64(offset), encrypted); err != nil {
				return nil, err
			}
			return rgssDecryptData(encrypted, dataKey), nil
		}
	}
	return nil, errors.New("rgss archive: scripts not found")
}

func isRGSSScriptsEntry(name string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(name, `\`, "/"))
	switch normalized {
	case "data/scripts.rxdata", "data/scripts.rvdata", "data/scripts.rvdata2":
		return true
	default:
		return false
	}
}

func rgssKeyBytes(key uint32) [4]byte {
	return [4]byte{byte(key), byte(key >> 8), byte(key >> 16), byte(key >> 24)}
}

func rgssDecryptData(data []byte, key uint32) []byte {
	out := make([]byte, len(data))
	tempKey := key
	keyBytes := rgssKeyBytes(tempKey)
	j := 0
	for i, b := range data {
		if j == 4 {
			j = 0
			tempKey = tempKey*7 + 3
			keyBytes = rgssKeyBytes(tempKey)
		}
		out[i] = b ^ keyBytes[j]
		j++
	}
	return out
}

func readRGSSUint32(f *os.File, pos int64) (uint32, error) {
	var buf [4]byte
	if err := readRGSSAt(f, pos, buf[:]); err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(buf[:]), nil
}

func readRGSSAt(f *os.File, pos int64, buf []byte) error {
	if len(buf) == 0 {
		return nil
	}
	n, err := f.ReadAt(buf, pos)
	if err != nil && n != len(buf) {
		return err
	}
	if n != len(buf) {
		return io.ErrUnexpectedEOF
	}
	return nil
}
