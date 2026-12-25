package service

import (
	"os"
	"slices"
	"testing"

	"github.com/CrazyStudent13/save-hub/internal/config"
)

func TestSettingsStartEmptyOnTheDefaultLocation(t *testing.T) {
	f := newFixture(t)
	got := f.svc.GetSettings()
	if got.Theme != config.ThemeSystem || !got.DataDirIsDefault || got.DataDirFixed || !got.SettingsWritable {
		t.Errorf("GetSettings() = %+v, want system theme on the default, changeable location", got)
	}
	if got.DataDir != f.svc.store.Root() || got.SettingsError != "" || got.StorageError != "" || got.Version != Version {
		t.Errorf("GetSettings() = %+v, want the data dir %s and no errors", got, f.svc.store.Root())
	}
	if got.Storage.Root != got.DataDir || got.Storage.Count != 0 {
		t.Errorf("storage = %+v, want it to describe the data dir with nothing in it yet", got.Storage)
	}
}

func TestSetThemeIsSavedAndOnlyTouchesTheme(t *testing.T) {
	f := newFixture(t)
	// 设置文件里已经记了一个存档库的位置，设主题不能把它弄丢。
	if err := config.Save(f.env.SettingsPath, config.Settings{DataDir: `E:\SaveHub`}); err != nil {
		t.Fatal(err)
	}
	f.svc = New(f.svc.store, f.roots, f.env)
	var notified []bool
	f.svc.SetThemeHooks(func() bool { return true }, func(dark bool) { notified = append(notified, dark) })

	if err := f.svc.SetTheme("neon"); err == nil {
		t.Error("SetTheme should refuse a theme it does not know")
	}
	for _, theme := range []string{config.ThemeLight, config.ThemeDark} {
		if err := f.svc.SetTheme(theme); err != nil {
			t.Fatalf("SetTheme(%s): %v", theme, err)
		}
	}

	saved, err := config.Load(f.env.SettingsPath)
	if err != nil || saved.DataDir != `E:\SaveHub` || saved.Theme != config.ThemeDark {
		t.Errorf("settings on disk = %+v, %v; want the data dir kept and the theme saved", saved, err)
	}
	if got := f.svc.GetSettings(); got.Theme != config.ThemeDark || got.SettingsError != "" {
		t.Errorf("GetSettings() = %+v, want the dark theme and no error", got)
	}
	// 浅色不是深色，深色是深色，每次都通知到了。
	if !slices.Equal(notified, []bool{false, true}) {
		t.Errorf("theme change notifications = %v, want [false true]", notified)
	}
}

func TestSystemThemeIsFollowedOnlyWhenSetTo(t *testing.T) {
	f := newFixture(t)
	systemDark := false
	var notified []bool
	f.svc.SetThemeHooks(func() bool { return systemDark }, func(dark bool) { notified = append(notified, dark) })

	f.svc.SystemThemeChanged()
	if f.svc.IsDark() {
		t.Error("IsDark = true while the system is light")
	}
	systemDark = true
	f.svc.SystemThemeChanged()
	if !f.svc.IsDark() {
		t.Error("IsDark = false after the system switched to dark")
	}

	// 固定成浅色之后，系统怎么变都不管；切回跟随系统才继续跟。
	if err := f.svc.SetTheme(config.ThemeLight); err != nil {
		t.Fatal(err)
	}
	systemDark = false
	f.svc.SystemThemeChanged()
	if err := f.svc.SetTheme(config.ThemeSystem); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(notified, []bool{false, true, false, false}) {
		t.Errorf("theme change notifications = %v, want [false true false false]", notified)
	}
}

func TestSettingsStayInMemoryWhenTheyCannotBeSaved(t *testing.T) {
	f := newFixture(t)
	// 相当于用 SAVEHUB_DATA_DIR 启动：设置不能落盘。
	f.svc.env.SettingsWritable = false

	if err := f.svc.SetTheme(config.ThemeDark); err != nil {
		t.Fatalf("SetTheme: %v", err)
	}
	got := f.svc.GetSettings()
	if got.Theme != config.ThemeDark || got.SettingsWritable {
		t.Errorf("GetSettings() = %+v, want the dark theme kept in memory only", got)
	}
	if _, err := os.Stat(f.env.SettingsPath); !os.IsNotExist(err) {
		t.Errorf("no settings file should be written, stat err = %v", err)
	}
}

func TestCorruptSettingsAreReportedNextToDefaults(t *testing.T) {
	f := newFixture(t)
	f.write(f.env.SettingsPath, "{ not json")
	svc := New(f.svc.store, f.roots, f.env)

	got := svc.GetSettings()
	if got.SettingsError == "" || got.Theme != config.ThemeSystem {
		t.Errorf("GetSettings() = %+v, want the corruption reported and the default theme", got)
	}
	// 改一次主题，文件就被一份好的替掉了。
	if err := svc.SetTheme(config.ThemeLight); err != nil {
		t.Fatal(err)
	}
	if got := svc.GetSettings(); got.SettingsError != "" || got.Theme != config.ThemeLight {
		t.Errorf("GetSettings() = %+v, want a clean file and the light theme", got)
	}
}

func TestLinksAreHandedOutAndOpenedByName(t *testing.T) {
	f := newFixture(t)
	var opened string
	f.svc.SetURLOpener(func(url string) error {
		opened = url
		return nil
	})

	// 「关于」页从设置里拿到网址显示，点的时候按名字让 Go 侧打开，界面不自己拼网址。
	got := f.svc.GetSettings()
	if got.Site != links["site"] || got.Repo != links["repo"] {
		t.Errorf("GetSettings() links = %q, %q; want %q, %q", got.Site, got.Repo, links["site"], links["repo"])
	}
	for key := range links {
		if err := f.svc.OpenLink(key); err != nil || opened != links[key] {
			t.Errorf("OpenLink(%q) opened %q, err %v; want %q", key, opened, err, links[key])
		}
	}
	// 别的网址不认，免得界面能随便让程序打开什么。
	if err := f.svc.OpenLink("https://example.invalid"); err == nil {
		t.Error("OpenLink should refuse an address that is not one of its own")
	}

	// 没接上浏览器时报错，不悄悄吞掉。
	bare := New(f.svc.store, f.roots, f.env)
	if err := bare.OpenLink("site"); err == nil {
		t.Error("OpenLink should report that no browser is wired up")
	}
}
