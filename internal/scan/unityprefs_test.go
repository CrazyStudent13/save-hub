package scan

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// app.info 里的公司和产品名对上了就能接上安装目录，文件夹名不必和产品名一样。
// 同时有普通副本和备份副本时，优先用不在「备份」目录里的那份。
func TestAttachUnityPrefsInstallDir(t *testing.T) {
	f := fake(t)
	normal := "Games/Normal/MonitorRole"
	backup := "游戏备份/黄油/监视器扮演"
	for _, dir := range []string{normal, backup} {
		f.put(dir + "/Uraroji.exe")
		writeText(t, f.at(dir+"/Uraroji_Data/app.info"), "DefaultCompany\r\nURJJ\r\n")
	}
	guesses := []DirGuess{
		{Path: f.at(backup), Exes: []string{"uraroji"}},
		{Path: f.at(normal), Exes: []string{"uraroji"}},
	}

	cands := []Candidate{
		{
			Name:        "URJJ",
			Path:        f.at("LocalLow/DefaultCompany/URJJ"),
			RegistryKey: `Software\DefaultCompany\URJJ`,
		},
		{
			// 目录名不同、app.info 也对不上：不能乱接一个安装目录。
			Name:        "Unrelated",
			Path:        f.at("LocalLow/Other/Other"),
			RegistryKey: `Software\Other\Other`,
		},
		{
			// 安装目录已经认出来的候选不动。
			Name:        "Already",
			Path:        f.at("LocalLow/DefaultCompany/URJJ"),
			RegistryKey: `Software\DefaultCompany\URJJ`,
			InstallDir:  f.at(normal),
		},
	}
	attachUnityPrefsInstallDirs(cands, guesses)

	got := cands[0]
	if got.InstallDir != f.at(normal) {
		t.Errorf("InstallDir = %q, want the non-backup copy %q", got.InstallDir, f.at(normal))
	}
	if !got.Trusted {
		t.Error("a matching app.info should make the candidate trusted")
	}
	if windows := topLevelGameExes(f.at(normal)); !slices.Equal(got.ExeNames, windows) {
		t.Errorf("ExeNames = %v, want the top-level game exes %v", got.ExeNames, windows)
	}
	if !slices.Contains(got.ExeNames, "uraroji.exe") || !slices.Contains(got.InstallExes, "uraroji.exe") {
		t.Errorf("ExeNames = %v, InstallExes = %v, want uraroji.exe", got.ExeNames, got.InstallExes)
	}
	if cands[1].InstallDir != "" {
		t.Errorf("an unrelated registry game got InstallDir %q", cands[1].InstallDir)
	}
	if cands[2].InstallDir != f.at(normal) {
		t.Errorf("an existing InstallDir was changed to %q", cands[2].InstallDir)
	}
}

// 只有备份目录里的副本时也认，注册表存档只有一份，能对上就用它。
func TestAttachUnityPrefsInstallDirBackupOnly(t *testing.T) {
	f := fake(t)
	backup := "游戏备份/黄油/监视器扮演"
	f.put(backup + "/Uraroji.exe")
	writeText(t, f.at(backup+"/Uraroji_Data/app.info"), "DefaultCompany\nURJJ\n")

	cands := []Candidate{{
		Name:        "URJJ",
		Path:        f.at("LocalLow/DefaultCompany/URJJ"),
		RegistryKey: `Software\DefaultCompany\URJJ`,
	}}
	attachUnityPrefsInstallDirs(cands, []DirGuess{{Path: f.at(backup), Exes: []string{"uraroji"}}})
	if cands[0].InstallDir != f.at(backup) {
		t.Errorf("InstallDir = %q, want the backup copy %q", cands[0].InstallDir, f.at(backup))
	}
}

func TestReadUnityAppInfo(t *testing.T) {
	f := fake(t)
	writeText(t, f.at("app.info"), "\uFEFFDefaultCompany\r\nURJJ\r\nignored\r\n")
	company, product, ok := readUnityAppInfo(f.at("app.info"))
	if !ok || company != "DefaultCompany" || product != "URJJ" {
		t.Errorf("readUnityAppInfo = (%q, %q, %v)", company, product, ok)
	}
	if _, _, ok := readUnityAppInfo(filepath.Join(f.dir, "missing")); ok {
		t.Error("a missing app.info should not be recognised")
	}
}

// 只有备份副本时，多个副本里选游戏主程序更新的那份。
func TestAttachUnityPrefsInstallDirPrefersNewerCopy(t *testing.T) {
	f := fake(t)
	older := "游戏备份/旧副本/MonitorRole"
	newer := "游戏备份/新副本/MonitorRole"
	for _, dir := range []string{older, newer} {
		f.put(dir + "/Uraroji.exe")
		writeText(t, f.at(dir+"/Uraroji_Data/app.info"), "DefaultCompany\nURJJ\n")
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(f.at(older+"/Uraroji.exe"), old, old); err != nil {
		t.Fatal(err)
	}
	cands := []Candidate{{
		Name:        "URJJ",
		Path:        f.at("LocalLow/DefaultCompany/URJJ"),
		RegistryKey: `Software\DefaultCompany\URJJ`,
	}}
	guesses := []DirGuess{
		{Path: f.at(older), Exes: []string{"uraroji"}},
		{Path: f.at(newer), Exes: []string{"uraroji"}},
	}
	attachUnityPrefsInstallDirs(cands, guesses)
	if cands[0].InstallDir != f.at(newer) {
		t.Errorf("InstallDir = %q, want the newer copy %q", cands[0].InstallDir, f.at(newer))
	}
}

// 安装目录里其实有文件存档时，不能继续把 LocalLow 候选当成注册表存档。
func TestLocateInInstallClearsRegistryWhenFileSaveExists(t *testing.T) {
	f := fake(t)
	install := "Games/Mirror"
	f.put(install + "/Mirror.exe")
	f.put(install + "/save/slot1.sav")
	local := "LocalLow/DefaultCompany/Mirror"
	f.put(local + "/output_log.txt")
	cands := []Candidate{{
		Name:        "Mirror",
		Path:        f.at(local),
		Kind:        "unity",
		Trusted:     true,
		RegistryKey: `Software\DefaultCompany\Mirror`,
		InstallDir:  f.at(install),
	}}
	LocateInInstall(cands)
	if cands[0].RegistryKey != "" {
		t.Errorf("RegistryKey = %q, want cleared when the install has file saves", cands[0].RegistryKey)
	}
	if cands[0].Path != f.at(install+"/save") {
		t.Errorf("Path = %q, want the install save folder", cands[0].Path)
	}
}
