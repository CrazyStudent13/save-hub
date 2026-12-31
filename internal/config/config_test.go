package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadReturnsZeroValuesWhenFileIsMissing(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatalf("missing settings file should not be an error: %v", err)
	}
	if !reflect.DeepEqual(s, Settings{}) {
		t.Errorf("Load() = %+v, want zero values", s)
	}
}

func TestLoadReportsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "已损坏") {
		t.Errorf("Load() error = %v, want it to say the file is corrupt", err)
	}
	if !reflect.DeepEqual(s, Settings{}) {
		t.Errorf("Load() = %+v, want zero values next to the error", s)
	}
}

func TestSaveThenLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", FileName)
	want := Settings{DataDir: `E:\SaveHub`, Theme: ThemeDark}
	// 父目录还不存在，Save 要自己建。
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temporary file should be gone after Save, stat err = %v", err)
	}
}

func TestUnknownThemeFallsBackToSystem(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, []byte(`{"theme":"neon"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.EffectiveTheme() != ThemeSystem {
		t.Errorf("theme = %q, want %q", got.EffectiveTheme(), ThemeSystem)
	}
	if err := Save(path, Settings{Theme: "neon"}); err != nil {
		t.Fatal(err)
	}
	if got, _ = Load(path); got.Theme != ThemeSystem {
		t.Errorf("Save() kept theme %q, want it normalised to %q", got.Theme, ThemeSystem)
	}
	if (Settings{}).EffectiveTheme() != ThemeSystem {
		t.Errorf("an empty theme should mean %q", ThemeSystem)
	}
}

func TestLocateFollowsEnvironment(t *testing.T) {
	t.Setenv(EnvConfigDir, "")
	t.Setenv(EnvDataDir, "")

	local := filepath.Join(t.TempDir(), "Local")
	// 没有环境变量时走的是便携目录或老位置，取决于 exe 旁边写不写得进去，
	// 这里只锁住「设置和库在同一个目录」这个关系。
	if got := Locate(local); got.Path != filepath.Join(DefaultDataDir(local), FileName) || !got.Writable {
		t.Errorf("Locate() = %+v, want %s and writable", got, filepath.Join(DefaultDataDir(local), FileName))
	}

	// 指定了配置目录：设置文件挪过去，默认的存档库也跟着隔离到它下面。
	config := filepath.Join(t.TempDir(), "config")
	t.Setenv(EnvConfigDir, config)
	if got := Locate(local); got.Path != filepath.Join(config, FileName) || !got.Writable {
		t.Errorf("Locate() = %+v, want %s and writable", got, filepath.Join(config, FileName))
	}
	if got := DefaultDataDir(local); got != filepath.Join(config, "data") {
		t.Errorf("DefaultDataDir() = %q, want it under the config dir", got)
	}

	// 写死了存档库：设置不再落盘，免得开发时改了真实的设置。
	t.Setenv(EnvDataDir, filepath.Join(t.TempDir(), "data"))
	if got := Locate(local); got.Writable {
		t.Error("Locate().Writable = true, want false when SAVEHUB_DATA_DIR is set")
	}
}

func TestBaseDirPriority(t *testing.T) {
	local := filepath.Join("C:", "Users", "x", "AppData", "Local")
	cases := []struct {
		env, portable, want string
	}{
		{"", "", filepath.Join(local, "SaveHub")}, // 都没有：老位置兜底
		{"", `E:\app\data`, `E:\app\data`},        // 便携目录
		{`D:\config`, `E:\app\data`, `D:\config`}, // 环境变量最优先
		{`D:\config`, "", `D:\config`},            // 只有环境变量
	}
	for _, c := range cases {
		if got := baseDir(c.env, c.portable, local); got != c.want {
			t.Errorf("baseDir(%q, %q, ...) = %q, want %q", c.env, c.portable, got, c.want)
		}
	}
}

func TestSeedPortableCopiesAnOldLibraryOnce(t *testing.T) {
	portable := filepath.Join(t.TempDir(), "app", "data")
	legacy := filepath.Join(t.TempDir(), "Local", "SaveHub")
	if err := os.MkdirAll(filepath.Join(legacy, "snapshots"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(legacy, libraryName), []byte(`{"version":1}`), 0o644)
	os.WriteFile(filepath.Join(legacy, "snapshots", "abc.zip"), []byte("zip"), 0o644)
	os.WriteFile(filepath.Join(legacy, FileName), []byte(`{"theme":"dark"}`), 0o644)

	SeedPortable(portable, legacy)

	// 库、快照、设置都复制了过来，老目录原样保留。
	if data, err := os.ReadFile(filepath.Join(portable, libraryName)); err != nil || string(data) != `{"version":1}` {
		t.Errorf("seeded library = %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(portable, "snapshots", "abc.zip")); err != nil || string(data) != "zip" {
		t.Errorf("seeded snapshot = %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(portable, FileName)); err != nil || string(data) != `{"theme":"dark"}` {
		t.Errorf("seeded settings = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(legacy, libraryName)); err != nil {
		t.Errorf("the legacy library should be left in place: %v", err)
	}

	// 再来一遍（目标已经有库）不能覆盖。
	os.WriteFile(filepath.Join(portable, libraryName), []byte(`{"version":2}`), 0o644)
	SeedPortable(portable, legacy)
	if data, _ := os.ReadFile(filepath.Join(portable, libraryName)); string(data) != `{"version":2}` {
		t.Errorf("a second seed overwrote the library: %q", data)
	}
}

func TestSeedPortableSkipsEmptySources(t *testing.T) {
	portable := filepath.Join(t.TempDir(), "app", "data")
	// 来源没有库（全新安装）：什么都不建。
	SeedPortable(portable, filepath.Join(t.TempDir(), "Local", "SaveHub"))
	if _, err := os.Stat(filepath.Join(portable, libraryName)); !os.IsNotExist(err) {
		t.Error("no library should be seeded when the legacy dir has none")
	}
}

// 库已经按设置搬去别处的老用户，老位置只剩设置文件；种子要把设置带过来，
// 不然便携模式找不到设置，会把「库在别处」这件事忘掉。
func TestSeedPortableCarriesSettingsWhenLibraryMovedAway(t *testing.T) {
	portable := filepath.Join(t.TempDir(), "app", "data")
	legacy := filepath.Join(t.TempDir(), "Local", "SaveHub")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(legacy, FileName), []byte(`{"dataDir":"D:\\Savehub"}`), 0o644)

	SeedPortable(portable, legacy)

	if data, err := os.ReadFile(filepath.Join(portable, FileName)); err != nil || string(data) != `{"dataDir":"D:\\Savehub"}` {
		t.Errorf("seeded settings = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(portable, libraryName)); !os.IsNotExist(err) {
		t.Error("no library should be seeded when the legacy dir has none")
	}

	// 目标已经有库（比如先扫出了一份）时，设置同样要补上，库则不能动。
	other := filepath.Join(t.TempDir(), "app2", "data")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(other, libraryName), []byte(`{"version":1}`), 0o644)
	SeedPortable(other, legacy)
	if data, err := os.ReadFile(filepath.Join(other, FileName)); err != nil || string(data) != `{"dataDir":"D:\\Savehub"}` {
		t.Errorf("seeded settings = %q, %v", data, err)
	}
	if data, _ := os.ReadFile(filepath.Join(other, libraryName)); string(data) != `{"version":1}` {
		t.Errorf("the scanned library should be left alone: %q", data)
	}
}

func TestResolveDataDirPrecedence(t *testing.T) {
	local := filepath.Join(t.TempDir(), "Local")
	t.Setenv(EnvConfigDir, "")
	t.Setenv(EnvDataDir, "")
	settings := Locate(local).Path

	if dir, fixed := ResolveDataDir(local); dir != DefaultDataDir(local) || fixed {
		t.Errorf("ResolveDataDir() = %q, %v; want the default and not fixed", dir, fixed)
	}

	// 设置里记了位置：用它。
	chosen := filepath.Join(t.TempDir(), "chosen")
	if err := Save(settings, Settings{DataDir: chosen}); err != nil {
		t.Fatal(err)
	}
	if dir, fixed := ResolveDataDir(local); dir != chosen || fixed {
		t.Errorf("ResolveDataDir() = %q, %v; want the chosen %q and not fixed", dir, fixed, chosen)
	}

	// 环境变量写死：压过设置，并且告诉界面不能改。
	forced := filepath.Join(t.TempDir(), "forced")
	t.Setenv(EnvDataDir, forced)
	if dir, fixed := ResolveDataDir(local); dir != forced || !fixed {
		t.Errorf("ResolveDataDir() = %q, %v; want %q and fixed", dir, fixed, forced)
	}

	// 设置文件损坏：不拦着启动，按默认位置来。
	t.Setenv(EnvDataDir, "")
	if err := os.WriteFile(settings, []byte("oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	if dir, fixed := ResolveDataDir(local); dir != DefaultDataDir(local) || fixed {
		t.Errorf("ResolveDataDir() = %q, %v; want the default when settings are corrupt", dir, fixed)
	}
}
