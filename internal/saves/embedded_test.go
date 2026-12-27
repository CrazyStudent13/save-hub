package saves

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// smallBMP 造一张 1x1、24 位的合法 BMP，tail 是接在像素数据后面的额外字节。
func smallBMP(tail []byte) []byte {
	b := make([]byte, 54+4+len(tail))
	b[0], b[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(b[2:6], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[10:14], 54)
	binary.LittleEndian.PutUint32(b[14:18], 40)
	binary.LittleEndian.PutUint32(b[18:22], 1)
	binary.LittleEndian.PutUint32(b[22:26], 1)
	binary.LittleEndian.PutUint16(b[26:28], 1)
	binary.LittleEndian.PutUint16(b[28:30], 24)
	copy(b[58:], tail)
	return b
}

func TestHasEmbeddedDataOnBMP(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.bmp")
	if err := os.WriteFile(plain, smallBMP(nil), 0o644); err != nil {
		t.Fatal(err)
	}
	if HasEmbeddedData(plain) {
		t.Error("plain BMP should not have embedded data")
	}
	withTail := filepath.Join(dir, "with-tail.bmp")
	if err := os.WriteFile(withTail, smallBMP(bytes.Repeat([]byte{0xAB}, 512)), 0o644); err != nil {
		t.Fatal(err)
	}
	if !HasEmbeddedData(withTail) {
		t.Error("BMP with a 512-byte tail should have embedded data")
	}
	tiny := filepath.Join(dir, "tiny-tail.bmp")
	if err := os.WriteFile(tiny, smallBMP(bytes.Repeat([]byte{0xAB}, 64)), 0o644); err != nil {
		t.Fatal(err)
	}
	if HasEmbeddedData(tiny) {
		t.Error("BMP with only 64 extra bytes should not count as embedded data")
	}
	if HasEmbeddedData(filepath.Join(dir, "missing.bmp")) {
		t.Error("missing file should not report embedded data")
	}
}

// 千恋万花那种：每格存档是「BMP 缩略图 + 附加的 KSD 数据」，另外还有快速/继续存档和全局数据。
func TestEmbeddedImagesBecomeSlots(t *testing.T) {
	at := func(name string, sec int64) File {
		return File{Name: name, Size: 433031, Modified: time.Unix(1700000000+sec, 0), Embedded: true}
	}
	l := Analyze([]File{
		at("data_0001_01.bmp", 0),
		at("data_0001_02.bmp", 60),
		at("data_quick_01.bmp", 120),
		at("data_continue.bmp", 180),
		// 全局解锁、设置、存档校验文件都不算存档位。
		{Name: "datasu.ksd", Size: 23086},
		{Name: "datasc.ksd", Size: 2935},
		{Name: "savecheck", Size: 44},
		{Name: "data_anchor.ksd", Size: 2381},
		{Name: "senrenbanka.cfu", Size: 780},
	})
	var manual, auto []string
	for _, s := range l.Slots {
		if s.Auto {
			auto = append(auto, s.Label)
		} else {
			manual = append(manual, s.Label)
		}
	}
	if want := []string{"存档 01", "存档 02"}; !equal(manual, want) {
		t.Errorf("manual = %v, want %v", manual, want)
	}
	if want := []string{"自动存档 01", "自动存档"}; !equal(auto, want) {
		t.Errorf("auto = %v, want %v", auto, want)
	}
	if len(l.Other) != 5 {
		t.Errorf("other = %d files (%v), want 5", len(l.Other), l.Other)
	}
}

// 自动存档名字的各种写法：下划线、括号、camelCase、continue；普通单词不能被误认。
func TestAutoNameWords(t *testing.T) {
	yes := []string{"auto-1-LT1", "autosave2", "[SAVE]AUTO", "saveAuto", "data_quick_01", "data_continue", "QuickSave"}
	for _, s := range yes {
		if !autoName(s) {
			t.Errorf("autoName(%q) = false, want true", s)
		}
	}
	no := []string{"automatic", "save_01", "data_0001_01", "continueStory", "game"}
	for _, s := range no {
		if autoName(s) {
			t.Errorf("autoName(%q) = true, want false", s)
		}
	}
}
