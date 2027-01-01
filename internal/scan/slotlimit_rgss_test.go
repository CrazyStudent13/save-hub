package scan

import (
	"bytes"
	"compress/zlib"
	"testing"
)

type testRGSScript struct {
	title string
	code  string
}

func encodeRubyFixnum(n int) []byte {
	if n == 0 {
		return []byte{0}
	}
	if n > 0 && n <= 122 {
		return []byte{byte(n + 5)}
	}
	var le []byte
	for v := n; v > 0; v >>= 8 {
		le = append(le, byte(v))
	}
	out := []byte{byte(len(le))}
	return append(out, le...)
}

func encodeRubyString(s string, withIVar bool) []byte {
	b := []byte{'"'}
	b = append(b, encodeRubyFixnum(len(s))...)
	b = append(b, s...)
	if !withIVar {
		return b
	}
	out := []byte{'I'}
	out = append(out, b...)
	out = append(out, encodeRubyFixnum(1)...)
	out = append(out, ':')
	out = append(out, encodeRubyFixnum(1)...)
	out = append(out, 'E', 'T')
	return out
}

func encodeRubyScriptsArchive(t *testing.T, scripts []testRGSScript) []byte {
	t.Helper()
	out := []byte{4, 8, '['}
	out = append(out, encodeRubyFixnum(len(scripts))...)
	for i, s := range scripts {
		out = append(out, '[')
		out = append(out, encodeRubyFixnum(3)...)
		out = append(out, 'i')
		out = append(out, encodeRubyFixnum(i+1)...)
		out = append(out, encodeRubyString(s.title, true)...)
		var compressed bytes.Buffer
		zw := zlib.NewWriter(&compressed)
		if _, err := zw.Write([]byte(s.code)); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		out = append(out, encodeRubyString(compressed.String(), true)...)
	}
	return out
}

func writeRGSSScripts(t *testing.T, f fakeHome, dir, ext string, scripts []testRGSScript) {
	t.Helper()
	writeText(t, f.at(dir+"/Data/Scripts."+ext), string(encodeRubyScriptsArchive(t, scripts)))
}

func TestSaveSlotLimitRPGMakerVXAceScripts(t *testing.T) {
	f := fake(t)
	writeRGSSScripts(t, f, "Ace", "rvdata2", []testRGSScript{
		{title: "DataManager", code: `module DataManager
  def self.savefile_max
    return 16
  end
end`},
		{title: "Scene_File", code: `class Scene_File
  def visible_max
    return 4
  end
  def item_max
    DataManager.savefile_max
  end
  def create_savefile_windows
    @savefile_windows = Array.new(item_max) do |i|
      Window_SaveFile.new(savefile_height, i)
    end
  end
end`},
	})
	if got := SaveSlotLimit(KindRPGMaker, f.at("Ace")); got != 16 {
		t.Errorf("VX Ace scripts = %d, want 16", got)
	}
}

func TestSaveSlotLimitRPGMakerLegacyLoop(t *testing.T) {
	f := fake(t)
	writeRGSSScripts(t, f, "XP", "rxdata", []testRGSScript{
		{title: "Scene_File", code: `class Scene_File
  def main
    @savefile_windows = []
    for i in 0..3
      @savefile_windows.push(Window_SaveFile.new(0, i))
    end
  end
end`},
	})
	if got := SaveSlotLimit(KindRPGMaker, f.at("XP")); got != 4 {
		t.Errorf("XP scene loop = %d, want 4", got)
	}

	writeRGSSScripts(t, f, "VX", "rvdata", []testRGSScript{
		{title: "Scene_File", code: `class Scene_File
  def create_savefile_windows
    @savefile_windows = []
    for i in 0...6
      @savefile_windows.push(Window_SaveFile.new(savefile_height, i))
    end
  end
end`},
	})
	if got := SaveSlotLimit(KindRPGMaker, f.at("VX")); got != 6 {
		t.Errorf("VX exclusive loop = %d, want 6", got)
	}
}

func TestSaveSlotLimitRPGMakerRGSSOverrides(t *testing.T) {
	f := fake(t)
	writeRGSSScripts(t, f, "Override", "rvdata2", []testRGSScript{
		{title: "DataManager", code: `module DataManager
  def self.savefile_max
    return 16
  end
end`},
		{title: "MoreSaves", code: `module DataManager
  def self.savefile_max
    return 30
  end
end`},
	})
	if got := SaveSlotLimit(KindRPGMaker, f.at("Override")); got != 30 {
		t.Errorf("later RGSS override = %d, want 30", got)
	}

	writeRGSSScripts(t, f, "Dynamic", "rvdata2", []testRGSScript{
		{title: "DataManager", code: `module DataManager
  def self.savefile_max
    return 16
  end
end`},
		{title: "Dynamic", code: `module DataManager
  def self.savefile_max
    return $game_variables[1]
  end
end`},
	})
	if got := SaveSlotLimit(KindRPGMaker, f.at("Dynamic")); got != 0 {
		t.Errorf("dynamic RGSS override = %d, want 0", got)
	}

	writeRGSSScripts(t, f, "Comments", "rvdata2", []testRGSScript{
		{title: "DataManager", code: `module DataManager
  def self.savefile_max
    return 16
  end
end`},
		{title: "Commented", code: `# def self.savefile_max
#   return 99
# end
=begin
def self.savefile_max
  return 88
end
=end
`},
	})
	if got := SaveSlotLimit(KindRPGMaker, f.at("Comments")); got != 16 {
		t.Errorf("commented RGSS override = %d, want 16", got)
	}

	writeText(t, f.at("Broken/Data/Scripts.rvdata2"), "not a marshal archive")
	if got := SaveSlotLimit(KindRPGMaker, f.at("Broken")); got != 0 {
		t.Errorf("broken RGSS archive = %d, want 0", got)
	}
}
