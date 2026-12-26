package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeHome 在临时目录里造一棵假的系统目录树。路径一律用正斜杠，第一段是目录名。
type fakeHome struct {
	t   *testing.T
	dir string
}

func fake(t *testing.T) fakeHome {
	return fakeHome{t: t, dir: t.TempDir()}
}

func (f fakeHome) put(rel string) {
	f.t.Helper()
	p := filepath.Join(f.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fakeHome) mkdir(rel string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Join(f.dir, filepath.FromSlash(rel)), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f fakeHome) at(rel string) string {
	return filepath.Join(f.dir, filepath.FromSlash(rel))
}

func (f fakeHome) roots() Roots {
	return Roots{
		Home:       f.dir,
		LocalLow:   f.at("LocalLow"),
		Roaming:    f.at("Roaming"),
		Local:      f.at("Local"),
		Documents:  f.at("Documents"),
		SavedGames: f.at("Saved Games"),
		Steam:      f.at("Steam"),
	}
}

// key 把候选的绝对路径变回相对临时目录的正斜杠写法，方便和期望值对照。
func (f fakeHome) key(p string) string {
	rel, err := filepath.Rel(f.dir, p)
	if err != nil {
		f.t.Fatalf("candidate outside the fake home: %s", p)
	}
	return filepath.ToSlash(rel)
}

type want struct {
	name    string
	kind    string
	trusted bool
}

// check 断言嗅探结果恰好是想要的这一批，不多不少。
func (f fakeHome) check(cands []Candidate, want map[string]want) {
	f.t.Helper()
	got := map[string]Candidate{}
	for _, c := range cands {
		key := f.key(c.Path)
		if _, dup := got[key]; dup {
			f.t.Errorf("duplicate candidate for %s", key)
		}
		got[key] = c
	}
	for key, w := range want {
		c, ok := got[key]
		if !ok {
			f.t.Errorf("missing %s", key)
			continue
		}
		if c.Name != w.name || c.Kind != w.kind || c.Trusted != w.trusted {
			f.t.Errorf("%s = %q kind %q trusted %v, want %q kind %q trusted %v", key, c.Name, c.Kind, c.Trusted, w.name, w.kind, w.trusted)
		}
		delete(got, key)
	}
	for key := range got {
		f.t.Errorf("unexpected candidate %s (%q)", key, got[key].Name)
	}
}

func (f fakeHome) find(cands []Candidate, key string) Candidate {
	f.t.Helper()
	for _, c := range cands {
		if f.key(c.Path) == key {
			return c
		}
	}
	f.t.Fatalf("no candidate for %s", key)
	return Candidate{}
}

func TestScanWithNoRoots(t *testing.T) {
	got := Scan(Roots{})
	if len(got) != 0 {
		t.Fatalf("Scan with no roots returned %d candidates", len(got))
	}
}

func TestScanFindsGamesBySignature(t *testing.T) {
	f := fake(t)
	// Unity：目录里有 Player.log
	f.put("LocalLow/Team Cherry/Hollow Knight/Player.log")
	f.put("LocalLow/Team Cherry/Hollow Knight/save1.dat")
	f.put("LocalLow/DefaultCompany/SampleGame/Player-prev.log")
	// 没有 Player.log 的，收进来但标成未确认
	f.put("LocalLow/ExampleStudio/示例游戏/data/x.dat")
	// 噪音厂商、空目录、开发残留都不该出现
	f.put("LocalLow/Microsoft/Windows/x.ini")
	f.put("LocalLow/SogouPY.users/00000001/a.dat")
	f.put("LocalLow/Adobe/CRLogs/cr.log")
	f.mkdir("LocalLow/DefaultCompany/My project (1)")
	f.put("LocalLow/DefaultCompany/New Unity Project/Editor.log")

	// Ren'Py、Godot、Steam 模拟器
	f.put("Roaming/RenPy/RenpyExample-1234567890/persistent")
	f.put("Roaming/RenPy/Another Renpy Game/persistent")
	f.put("Roaming/RenPy/tokens/tokens.txt")
	f.put("Roaming/Godot/app_userdata/MyGame/save.json")
	f.put("Roaming/Godot/shader_cache/x.cache")
	f.put("Roaming/Goldberg SteamEmu Saves/0/remote/a.json")
	f.put("Roaming/Goldberg SteamEmu Saves/settings/language.txt")

	// 靠存档特征
	f.put("Roaming/SimpleGame/SaveGame.sav")
	f.put("Roaming/Code/User/settings.json")
	f.put("Roaming/game/Cache/data_0")
	f.put("Local/UnrealExample/Saved/SaveGames/a.sav")
	f.put("Local/UnrealExample/Saved/Logs/x.log")
	f.put("Local/AcmeApp/settings.json")
	f.put("Local/SaveSlotExample/savedgame0.save")
	f.put("Documents/My Games/Cool Game/Players/a.plr")
	f.put("Documents/ExampleSoft/示例文字冒险/SaveData/SaveData1000.asd")
	f.put("Documents/ExampleSoft/示例文字冒险/Screenshot/a.png")
	// 存档子目录全是空的、进度放在 Persistent 文件里的游戏
	f.put("Documents/RpgMakerExample/Persistent")
	f.put("Documents/RpgMakerExample/settings.cfg")
	f.mkdir("Documents/RpgMakerExample/Saves")
	f.mkdir("Documents/RpgMakerExample/QuickSaves")
	f.put("Roaming/ExampleSoft/KiriExample/data_anchor.ksd")
	f.put("Documents/KOOK/123/config/x.json")
	f.put("Saved Games/Hades/Profile/a.json")
	// 带反作弊的网游
	f.put("Local/Hotta/Saved/Logs/x.log")

	cands := Scan(f.roots())
	f.check(cands, map[string]want{
		"LocalLow/Team Cherry/Hollow Knight":       {"Hollow Knight", "unity", true},
		"LocalLow/DefaultCompany/SampleGame":       {"SampleGame", "unity", true},
		"LocalLow/ExampleStudio/示例游戏":              {"示例游戏", "", false},
		"Roaming/RenPy/RenpyExample-1234567890":    {"RenpyExample", "renpy", true},
		"Roaming/RenPy/Another Renpy Game":         {"Another Renpy Game", "renpy", true},
		"Roaming/Godot/app_userdata/MyGame":        {"MyGame", "godot", true},
		"Roaming/Goldberg SteamEmu Saves/0/remote": {"Goldberg 存档 0", "steam-emu", true},
		"Roaming/SimpleGame":                       {"SimpleGame", "", true},
		"Roaming/ExampleSoft/KiriExample":          {"KiriExample", "", true},
		"Local/UnrealExample/Saved":                {"UnrealExample", "unreal", true},
		"Local/SaveSlotExample":                    {"SaveSlotExample", "", true},
		"Documents/My Games/Cool Game":             {"Cool Game", "", true},
		"Documents/ExampleSoft/示例文字冒险/SaveData":    {"示例文字冒险", "", true},
		"Documents/RpgMakerExample":                {"RpgMakerExample", "", true},
		"Saved Games/Hades":                        {"Hades", "", true},
	})

	if got := f.find(cands, "Saved Games/Hades").SteamAppID; got != "1145360" {
		t.Errorf("Hades preset should bring its Steam AppID, got %q", got)
	}
	if got := f.find(cands, "LocalLow/ExampleStudio/示例游戏").ExeNames; runtime.GOOS == "windows" && !slices.Equal(got, []string{"示例游戏.exe"}) {
		t.Errorf("Unity candidate should guess the exe from the folder name, got %v", got)
	}
}

func TestScanPresetWinsOverHeuristic(t *testing.T) {
	f := fake(t)
	// RimWorld 的外层目录带 Player.log，会被 Unity 规则找到；预设指向它里面的 Saves。
	f.put("LocalLow/Ludeon Studios/RimWorld by Ludeon Studios/Player.log")
	f.put("LocalLow/Ludeon Studios/RimWorld by Ludeon Studios/Saves/colony.rws")
	// 空心骑士同时被 Unity 规则和预设找到，预设的名字、进程名、AppID 该保留下来。
	f.put("LocalLow/Team Cherry/Hollow Knight/Player.log")

	cands := Scan(f.roots())
	f.check(cands, map[string]want{
		"LocalLow/Ludeon Studios/RimWorld by Ludeon Studios/Saves": {"RimWorld", "unity", true},
		"LocalLow/Team Cherry/Hollow Knight":                       {"Hollow Knight", "unity", true},
	})

	hk := f.find(cands, "LocalLow/Team Cherry/Hollow Knight")
	if hk.SteamAppID != "367520" || !slices.Contains(hk.ExeNames, "hollow_knight.exe") {
		t.Errorf("preset info lost when merging: %+v", hk)
	}
	// 猜出来的那个进程名也留着：多一个依据没坏处。
	if runtime.GOOS == "windows" && !slices.Contains(hk.ExeNames, "hollow knight.exe") {
		t.Errorf("heuristic exe hint should be kept alongside the preset's: %v", hk.ExeNames)
	}
}

func TestScanSkipsGamesWithEmptyFolders(t *testing.T) {
	f := fake(t)
	f.mkdir("Roaming/RenPy/EmptyGame")
	f.mkdir("Local/EmptyUnreal/Saved/SaveGames")
	f.mkdir("Documents/My Games/Nothing")
	f.check(Scan(f.roots()), nil)
}

func TestScanManagesWholeFolderWhenItHasSeveralSaveDirs(t *testing.T) {
	f := fake(t)
	// 手动存档、快速存档分开放在两个子目录：只管其中一个会漏掉另一个，所以整个文件夹一起管。
	f.put("Documents/RpgMakerExample/Saves/a.save")
	f.put("Documents/RpgMakerExample/QuickSaves/b.save")
	f.put("Documents/RpgMakerExample/settings.cfg")
	f.check(Scan(f.roots()), map[string]want{
		"Documents/RpgMakerExample": {"RpgMakerExample", "", true},
	})
}

// vdfPath 把路径写成 VDF 字符串里的样子：反斜杠要写成两个。
func vdfPath(p string) string {
	return strings.ReplaceAll(p, `\`, `\\`)
}

func TestScanAttachesSteamInstallInfo(t *testing.T) {
	f := fake(t)
	f.put("Local/UnrealExample/Saved/SaveGames/a.sav")
	f.put("Steam/steamapps/appmanifest_9999990.acf") // 故意写坏，读不了的清单应该被跳过
	f.put(`Steam/steamapps/libraryfolders.vdf`)
	f.put("SteamLib/steamapps/appmanifest_1234567890.acf")
	game := "SteamLib/steamapps/common/UnrealExample"
	f.put(game + "/UnrealExample.exe")
	f.put(game + "/Engine/Extras/VC_redist.x64.exe")
	f.put(game + "/docs/readme.txt")
	if err := os.WriteFile(f.at("Steam/steamapps/appmanifest_9999990.acf"), []byte(`"AppState" { "name": "oops" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	library := `"libraryfolders"
{
	// Steam 自己
	"0"
	{
		"path"		"%s"
	}
	/* 另一个库 */
	"1"
	{
		"path"		"%s"
	}
}
`
	if err := os.WriteFile(f.at("Steam/steamapps/libraryfolders.vdf"),
		[]byte(fmt.Sprintf(library, vdfPath(f.at("Steam")), vdfPath(f.at("SteamLib")))), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `"AppState"
{
	"appid"		"1234567890"
	"name"		"UnrealExample"
	"installdir"	"UnrealExample"
}
`
	if err := os.WriteFile(f.at("SteamLib/steamapps/appmanifest_1234567890.acf"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	c := f.find(Scan(f.roots()), "Local/UnrealExample/Saved")
	if c.SteamAppID != "1234567890" {
		t.Errorf("SteamAppID = %q, want 1234567890", c.SteamAppID)
	}
	if want := f.at(game); NormPath(c.InstallDir) != NormPath(want) {
		t.Errorf("InstallDir = %q, want %q", c.InstallDir, want)
	}
	if runtime.GOOS == "windows" {
		if !slices.Contains(c.InstallExes, "unrealexample.exe") {
			t.Errorf("InstallExes %v should include the game's exe", c.InstallExes)
		}
		// 安装目录里翻到的名字不再并进 ExeNames：它们只在拿不到进程路径时才按名字认，
		// 按名字认会被别家软件的同名进程冒充（见 gameproc 的测试）。
		if len(c.ExeNames) != 0 {
			t.Errorf("ExeNames %v should stay empty for a game known only from its save dir", c.ExeNames)
		}
	}
}

func TestScanDoesNotFuzzyMatchSteamNames(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/Acme/Game 2/Player.log")
	f.put("Steam/steamapps/appmanifest_100.acf")
	f.put("Steam/steamapps/common/Game/Game.exe")
	manifest := `"AppState"
{
	"appid"		"100"
	"name"		"Game"
	"installdir"	"Game"
}
`
	if err := os.WriteFile(f.at("Steam/steamapps/appmanifest_100.acf"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	c := f.find(Scan(f.roots()), "LocalLow/Acme/Game 2")
	if c.SteamAppID != "" || c.InstallDir != "" {
		t.Errorf("「Game 2」must not be given the appid and install dir of 「Game」, got %+v", c)
	}
}

func TestScanSkipsCrowdedFolders(t *testing.T) {
	f := fake(t)
	// 按账号开目录的软件：一层里塞满子目录，里面再像存档也不该被当成游戏。
	for i := range maxChildren + 5 {
		f.put(fmt.Sprintf("Documents/Many Accounts/%03d/Saves/x.sav", i))
	}
	f.put("Documents/Small Vendor/Only Game/Saves/y.sav")
	f.check(Scan(f.roots()), map[string]want{
		"Documents/Small Vendor/Only Game/Saves": {"Only Game", "", true},
	})
}

func TestParseVDF(t *testing.T) {
	src := `
// 行注释
"AppState"
{
	"appid"		"440"
	"name"		"Team Fortress 2" /* 块注释 */
	"installdir"	"Team Fortress 2"
	"UserConfig"
	{
		"badge"	"x\\y"
	}
	unquoted	bare_value
}
`
	kv, err := parseVDF([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"AppState/appid":            "440",
		"AppState/name":             "Team Fortress 2",
		"AppState/installdir":       "Team Fortress 2",
		"AppState/UserConfig/badge": `x\y`,
		"AppState/unquoted":         "bare_value",
	}
	for k, v := range want {
		if kv[k] != v {
			t.Errorf("%q = %q, want %q", k, kv[k], v)
		}
	}
}

func TestParseVDFSteamEscapes(t *testing.T) {
	kv, err := parseVDF([]byte(`"path" "D:\\steam" "odd" "a\tb" "q" "say \"hi\"" "nl" "a\nb"`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ key, want string }{
		{"path", `D:\steam`},
		{"odd", `a\tb`}, // \t 不是 Steam 认的转义，反斜杠原样保留
		{"q", `say "hi"`},
		{"nl", "a\nb"},
	} {
		if kv[c.key] != c.want {
			t.Errorf("%q = %q, want %q", c.key, kv[c.key], c.want)
		}
	}
}

func TestParseVDFRejectsBrokenInput(t *testing.T) {
	for _, src := range []string{`"a" { "b" "c"`, `"a" "unterminated`, `"a" }`, `"{`} {
		if _, err := parseVDF([]byte(src)); err == nil {
			t.Errorf("parseVDF(%q) should fail", src)
		}
	}
}

func TestNormPath(t *testing.T) {
	if got := NormPath(filepath.Join("a", "b", "..", "c")); got != NormPath("a/c") {
		t.Errorf("NormPath should clean the path: %q", got)
	}
	same := NormPath(`C:\Games\Save`) == NormPath(`c:/games/save/`)
	if same != (runtime.GOOS == "windows") {
		t.Errorf("case-insensitive on Windows only: got %v on %s", same, runtime.GOOS)
	}
}

func TestExesInStopsAtThreeLevels(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("exe names are a Windows concern")
	}
	dir := t.TempDir()
	for _, rel := range []string{"Top.exe", "a/One.exe", "a/b/Two.exe", "a/b/c/d/Deep.exe"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := ExesIn(dir)
	if !slices.Equal(got, []string{"one.exe", "top.exe", "two.exe"}) {
		t.Errorf("ExesIn = %v, want the three within depth 3 only", got)
	}
}

// TestScanRealMachine 在真机器上跑一遍嗅探并打印结果，用来看规则效果：
//
//	SAVEHUB_REAL_SCAN=1 go test ./internal/scan -run RealMachine -v
//
// 结果取决于这台机器装了什么，所以不做断言。
func TestScanRealMachine(t *testing.T) {
	if os.Getenv("SAVEHUB_REAL_SCAN") == "" {
		t.Skip("set SAVEHUB_REAL_SCAN=1 to scan this machine")
	}
	roots := DefaultRoots()
	t.Logf("roots: %+v", roots)
	for _, c := range Scan(roots) {
		t.Logf("%-5v %-8v %-28q %s  exe=%v found=%v install=%q appid=%s",
			c.Trusted, c.Kind, c.Name, c.Path, c.ExeNames, c.InstallExes, c.InstallDir, c.SteamAppID)
	}
}
