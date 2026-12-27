package summary

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"strings"
	"testing"
)

// 写一个最小的 UE SaveGame：头、类名、几个属性、None 收尾。
func gvasBytes(props func(*bytes.Buffer)) []byte {
	var b bytes.Buffer
	b.WriteString("GVAS")
	writeI32 := func(v int32) {
		var x [4]byte
		binary.LittleEndian.PutUint32(x[:], uint32(v))
		b.Write(x[:])
	}
	wf := func(s string) {
		writeI32(int32(len(s) + 1))
		b.WriteString(s)
		b.WriteByte(0)
	}
	writeI32(2)                        // SaveGameFileVersion
	writeI32(522)                      // PackageFileVersion
	b.Write([]byte{4, 0, 26, 0, 2, 0}) // 4.26.2
	writeI32(0)                        // changelist
	wf("++UE4+Release-4.26")
	writeI32(3) // CustomVersionFormat
	writeI32(0) // 不要自定义版本
	wf("/Script/Test.TestSaveGame")
	writeI32(0) // 类名后面那个零字节对齐
	propsBuf := &bytes.Buffer{}
	props(propsBuf)
	b.Write(propsBuf.Bytes())
	wf("None")
	return b.Bytes()
}

func TestGVASReadsTopLevelFields(t *testing.T) {
	data := gvasBytes(func(b *bytes.Buffer) {
		f32 := func(v int32) []byte {
			var x [4]byte
			binary.LittleEndian.PutUint32(x[:], uint32(v))
			return x[:]
		}
		str := func(s string) []byte {
			var x bytes.Buffer
			var l [4]byte
			binary.LittleEndian.PutUint32(l[:], uint32(len(s)+1))
			x.Write(l[:])
			x.WriteString(s)
			x.WriteByte(0)
			return x.Bytes()
		}
		wf := func(s string) {
			var l [4]byte
			binary.LittleEndian.PutUint32(l[:], uint32(len(s)+1))
			b.Write(l[:])
			b.WriteString(s)
			b.WriteByte(0)
		}
		write := func(name, typ string, data []byte, extra func()) {
			wf(name)
			wf(typ)
			var l [4]byte
			binary.LittleEndian.PutUint32(l[:], uint32(len(data)))
			b.Write(l[:])
			b.Write([]byte{0, 0, 0, 0})
			if extra != nil {
				extra()
			}
			b.WriteByte(0)
			b.Write(data)
		}
		write("Money", "IntProperty", f32(500000), nil)
		write("MapName", "StrProperty", str("LV_25_P"), nil)
		write("Quests", "ArrayProperty", append(f32(20), []byte{1, 2, 3, 4}...), func() { wf("StructProperty") })
		write("DifficultyMode", "EnumProperty", str("EDifficultyMode::Hell"), func() { wf("EDifficultyMode") })
	})
	res := Parse(data, false)
	if res.Format != FormatGVAS || res.Root == nil {
		t.Fatalf("format = %q root = %v note = %q", res.Format, res.Root, res.Note)
	}
	if res.Root.Value != "TestSaveGame" || res.Root.Count != 4 {
		t.Fatalf("root = %+v", res.Root)
	}
	names := map[string]Node{}
	for _, c := range res.Root.Children {
		names[c.Name] = c
	}
	if n := names["Money"]; n.Kind != Scalar || n.Value != "500000" {
		t.Errorf("Money = %+v", n)
	}
	if n := names["MapName"]; n.Kind != Text || n.Value != "LV_25_P" {
		t.Errorf("MapName = %+v", n)
	}
	if n := names["Quests"]; n.Kind != List || n.Count != 20 {
		t.Errorf("Quests = %+v", n)
	}
	if n := names["DifficultyMode"]; n.Kind != Text || n.Value != "EDifficultyMode::Hell" {
		t.Errorf("DifficultyMode = %+v", n)
	}
	// 概况里：钱、地图、任务数（数组不算金额/位置的同组）都能露出来。
	if len(res.Brief) == 0 {
		t.Errorf("brief should pick money/map/quests")
	}
}

// 文件前面带小头、后面是 zlib 流的（UE 压缩存档），要能解开再读。
func TestGVASInsideZlibWrapper(t *testing.T) {
	inner := gvasBytes(func(b *bytes.Buffer) {
		var l [4]byte
		binary.LittleEndian.PutUint32(l[:], 500)
		f := func(name, typ string, data []byte) {
			for _, s := range []string{name, typ} {
				var x [4]byte
				binary.LittleEndian.PutUint32(x[:], uint32(len(s)+1))
				b.Write(x[:])
				b.WriteString(s)
				b.WriteByte(0)
			}
			binary.LittleEndian.PutUint32(l[:], uint32(len(data)))
			b.Write(l[:])
			b.Write([]byte{0, 0, 0, 0, 0})
			b.Write(data)
		}
		f("Money", "IntProperty", l[:])
	})
	var packed bytes.Buffer
	zw := zlib.NewWriter(&packed)
	zw.Write(inner)
	zw.Close()
	// 压缩流前面加 12 字节小头。
	raw := append([]byte{14, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, packed.Bytes()...)
	res := Parse(raw, false)
	if res.Format != FormatGVAS || res.Root == nil {
		t.Fatalf("packed: format = %q root = %v note = %q", res.Format, res.Root, res.Note)
	}
	if !strings.Contains(res.Root.Value, "TestSaveGame") {
		t.Errorf("root value = %q", res.Root.Value)
	}
}
