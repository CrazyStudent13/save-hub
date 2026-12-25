package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadReturnsZeroValuesWhenFileIsMissing(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatalf("missing settings file should not be an error: %v", err)
	}
	if s != (Settings{}) {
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
	if s != (Settings{}) {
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
	if got != want {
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
	if got := Locate(local); got.Path != filepath.Join(local, "SaveHub", FileName) || !got.Writable {
		t.Errorf("Locate() = %+v, want %s and writable", got, filepath.Join(local, "SaveHub", FileName))
	}
	if got := DefaultDataDir(local); got != filepath.Join(local, "SaveHub") {
		t.Errorf("DefaultDataDir() = %q", got)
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
