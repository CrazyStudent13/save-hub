package saves

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// embeddedMinTail 是图片内容之后至少多出多少字节才当成「附带了存档数据」。
// 太小的尾巴可能只是对齐或普通元数据，不能当存档。
const embeddedMinTail = 256

// HasEmbeddedData 判断一个图片文件在图片数据之后是否还附带着一块额外数据。
// 有些游戏把每格存档直接接在缩略图后面（比如柚子社 / KiriKiri 的 .bmp 后面接 KSD 存档），
// 这种图片本身就是一格存档，不该因为扩展名是图片就被当成截图滤掉。
// 只看文件头或按块跳到图片结尾，不做图像解码；不是图片或读不了都返回 false。
func HasEmbeddedData(fullPath string) bool {
	switch strings.ToLower(filepath.Ext(fullPath)) {
	case ".bmp":
		return bmpHasTail(fullPath)
	case ".png":
		return pngHasTail(fullPath)
	}
	return false
}

// bmpHasTail 按 BMP 头算出像素数据的结尾，文件比它多出一截就说明后面还接了东西。
// 只处理未压缩的常见 BMP（BI_RGB）；压缩过的算不出大小，返回 false。
func bmpHasTail(fullPath string) bool {
	f, err := os.Open(fullPath)
	if err != nil {
		return false
	}
	defer f.Close()
	var h [54]byte
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return false
	}
	if h[0] != 'B' || h[1] != 'M' {
		return false
	}
	off := int64(binary.LittleEndian.Uint32(h[10:14]))
	w := int64(int32(binary.LittleEndian.Uint32(h[18:22])))
	hgt := int64(int32(binary.LittleEndian.Uint32(h[22:26])))
	bpp := int64(binary.LittleEndian.Uint16(h[28:30]))
	comp := binary.LittleEndian.Uint32(h[30:34])
	if off < 0 || w <= 0 || hgt == 0 || bpp <= 0 || comp != 0 {
		return false
	}
	if hgt < 0 {
		hgt = -hgt
	}
	// 每行按 4 字节对齐。
	row := ((w*bpp + 31) / 32) * 4
	end := off + row*hgt
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Size() >= end+embeddedMinTail
}

// pngHasTail 顺着块走到 IEND，文件在 IEND 之后还多出一截就说明后面接了东西。
func pngHasTail(fullPath string) bool {
	f, err := os.Open(fullPath)
	if err != nil {
		return false
	}
	defer f.Close()
	var sig [8]byte
	if _, err := io.ReadFull(f, sig[:]); err != nil || !bytes.Equal(sig[:], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return false
	}
	var lb [4]byte
	for {
		if _, err := io.ReadFull(f, lb[:]); err != nil {
			return false
		}
		n := int64(binary.BigEndian.Uint32(lb[:]))
		if n > 1<<30 {
			return false
		}
		var typ [4]byte
		if _, err := io.ReadFull(f, typ[:]); err != nil {
			return false
		}
		if _, err := f.Seek(n+4, io.SeekCurrent); err != nil { // 数据 + CRC
			return false
		}
		if !bytes.Equal(typ[:], []byte("IEND")) {
			continue
		}
		pos, err := f.Seek(0, io.SeekCurrent)
		if err != nil {
			return false
		}
		info, err := f.Stat()
		if err != nil {
			return false
		}
		return info.Size()-pos >= embeddedMinTail
	}
}
