package scan

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

type testRGSSArchiveEntry struct {
	name string
	data []byte
}

func writeBytes(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeU32LE(b *bytes.Buffer, v uint32) {
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], v)
	b.Write(buf[:])
}

func testRGSSData(data []byte, key uint32) []byte {
	out := make([]byte, len(data))
	keyBytes := func(k uint32) [4]byte {
		return [4]byte{byte(k), byte(k >> 8), byte(k >> 16), byte(k >> 24)}
	}
	tempKey := key
	kb := keyBytes(tempKey)
	j := 0
	for i, b := range data {
		if j == 4 {
			j = 0
			tempKey = tempKey*7 + 3
			kb = keyBytes(tempKey)
		}
		out[i] = b ^ kb[j]
		j++
	}
	return out
}

func encodeTestRGSSV1(entries ...testRGSSArchiveEntry) []byte {
	var out bytes.Buffer
	out.WriteString("RGSSAD\x00")
	out.WriteByte(1)
	key := uint32(0xDEADCAFE)
	nextKey := func() uint32 {
		v := key
		key = key*7 + 3
		return v
	}
	for _, e := range entries {
		writeU32LE(&out, uint32(len(e.name))^nextKey())
		for i := 0; i < len(e.name); i++ {
			out.WriteByte(e.name[i] ^ byte(nextKey()))
		}
		writeU32LE(&out, uint32(len(e.data))^nextKey())
		out.Write(testRGSSData(e.data, key))
	}
	return out.Bytes()
}

func encodeTestRGSSV3(seed uint32, entries ...testRGSSArchiveEntry) []byte {
	key := seed*9 + 3
	kb := [4]byte{byte(key), byte(key >> 8), byte(key >> 16), byte(key >> 24)}
	tableSize := 16
	for _, e := range entries {
		tableSize += 16 + len(e.name)
	}
	offset := uint32(12 + tableSize)
	var table, body bytes.Buffer
	for i, e := range entries {
		dataKey := uint32(0x100 + i*7)
		writeU32LE(&table, offset^key)
		writeU32LE(&table, uint32(len(e.data))^key)
		writeU32LE(&table, dataKey^key)
		writeU32LE(&table, uint32(len(e.name))^key)
		for j := 0; j < len(e.name); j++ {
			table.WriteByte(e.name[j] ^ kb[j%4])
		}
		body.Write(testRGSSData(e.data, dataKey))
		offset += uint32(len(e.data))
	}
	for i := 0; i < 4; i++ {
		writeU32LE(&table, key)
	}
	var out bytes.Buffer
	out.WriteString("RGSSAD\x00")
	out.WriteByte(3)
	writeU32LE(&out, seed)
	out.Write(table.Bytes())
	out.Write(body.Bytes())
	return out.Bytes()
}

func TestSaveSlotLimitRPGMakerEncryptedV3(t *testing.T) {
	f := fake(t)
	scripts := encodeRubyScriptsArchive(t, []testRGSScript{{
		title: "DataManager",
		code: `module DataManager
  def self.savefile_max
    return 13
  end
end`,
	}})
	archive := encodeTestRGSSV3(0x12345678,
		testRGSSArchiveEntry{name: `Data\Actors.rvdata2`, data: []byte("actors")},
		testRGSSArchiveEntry{name: `Data\Scripts.rvdata2`, data: scripts},
		testRGSSArchiveEntry{name: `Graphics\Pictures\foo.png`, data: []byte("png")},
	)
	writeBytes(t, f.at("Ace/Game.rgss3a"), archive)
	if got := SaveSlotLimit(KindRPGMaker, f.at("Ace")); got != 13 {
		t.Errorf("encrypted VX Ace scripts = %d, want 13", got)
	}
}

func TestSaveSlotLimitRPGMakerEncryptedV1(t *testing.T) {
	f := fake(t)
	xpScripts := encodeRubyScriptsArchive(t, []testRGSScript{{
		title: "Scene_File",
		code: `class Scene_File
  def main
    @savefile_windows = []
    for i in 0..4
      @savefile_windows.push(Window_SaveFile.new(0, i))
    end
  end
end`,
	}})
	xpArchive := encodeTestRGSSV1(
		testRGSSArchiveEntry{name: `Data\Actors.rxdata`, data: []byte("actors")},
		testRGSSArchiveEntry{name: `Data\Scripts.rxdata`, data: xpScripts},
		testRGSSArchiveEntry{name: `Graphics\Tilesets\001.png`, data: []byte("tiles")},
	)
	writeBytes(t, f.at("XP/Game.rgssad"), xpArchive)
	if got := SaveSlotLimit(KindRPGMaker, f.at("XP")); got != 5 {
		t.Errorf("encrypted XP scripts = %d, want 5", got)
	}

	vxScripts := encodeRubyScriptsArchive(t, []testRGSScript{{
		title: "DataManager",
		code: `module DataManager
  def self.savefile_max
    return 8
  end
end`,
	}})
	vxArchive := encodeTestRGSSV1(
		testRGSSArchiveEntry{name: `Data\Scripts.rvdata`, data: vxScripts},
		testRGSSArchiveEntry{name: `Audio\BGM\Theme.ogg`, data: []byte("ogg")},
	)
	writeBytes(t, f.at("VX/Game.RGSS2A"), vxArchive)
	if got := SaveSlotLimit(KindRPGMaker, f.at("VX")); got != 8 {
		t.Errorf("encrypted VX scripts = %d, want 8", got)
	}
}

func TestSaveSlotLimitRPGMakerEncryptedInvalid(t *testing.T) {
	f := fake(t)
	noScripts := encodeTestRGSSV3(1,
		testRGSSArchiveEntry{name: `Data\Actors.rvdata2`, data: []byte("actors")},
	)
	writeBytes(t, f.at("NoScripts/Game.rgss3a"), noScripts)
	if got := SaveSlotLimit(KindRPGMaker, f.at("NoScripts")); got != 0 {
		t.Errorf("archive without scripts = %d, want 0", got)
	}

	badVersion := append([]byte("RGSSAD\x00"), 2)
	writeBytes(t, f.at("BadVersion/Game.rgss3a"), badVersion)
	if got := SaveSlotLimit(KindRPGMaker, f.at("BadVersion")); got != 0 {
		t.Errorf("unsupported archive version = %d, want 0", got)
	}

	truncated := encodeTestRGSSV3(1, testRGSSArchiveEntry{name: `Data\Scripts.rvdata2`, data: []byte("data")})
	writeBytes(t, f.at("Truncated/Game.rgss3a"), truncated[:len(truncated)-2])
	if got := SaveSlotLimit(KindRPGMaker, f.at("Truncated")); got != 0 {
		t.Errorf("truncated archive = %d, want 0", got)
	}

	badV1 := encodeTestRGSSV1(testRGSSArchiveEntry{name: `Data\Scripts.rxdata`, data: []byte("data")})
	writeBytes(t, f.at("BadV1/Game.rgssad"), badV1[:len(badV1)-3])
	if got := SaveSlotLimit(KindRPGMaker, f.at("BadV1")); got != 0 {
		t.Errorf("truncated v1 archive = %d, want 0", got)
	}
}
