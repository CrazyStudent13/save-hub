package scan

import (
	"encoding/binary"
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
		Home:          f.dir,
		LocalLow:      f.at("LocalLow"),
		Roaming:       f.at("Roaming"),
		Local:         f.at("Local"),
		Documents:     f.at("Documents"),
		SavedGames:    f.at("Saved Games"),
		Steam:         f.at("Steam"),
		EpicManifests: f.at("EpicManifests"),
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
	if hk.Platform != "" {
		t.Errorf("preset 带的 Steam AppID 只说明身份，没装进 Steam 不该标平台，got %q", hk.Platform)
	}
	// 猜出来的那个进程名也留着：多一个依据没坏处。
	if runtime.GOOS == "windows" && !slices.Contains(hk.ExeNames, "hollow knight.exe") {
		t.Errorf("heuristic exe hint should be kept alongside the preset's: %v", hk.ExeNames)
	}
}

// 新增的存档预设要能展开占位符并带齐身份信息：热门新作和本地确认过路径的游戏。
func TestNewPresetsBringIdentity(t *testing.T) {
	f := fake(t)
	f.put("Roaming/Balatro/1/save.jkr")
	f.put("Roaming/EldenRing/76561198000000000/ER0000.sl2")
	f.put("LocalLow/ZeekerssRBLX/Lethal Company/SaveFile1")
	f.put("LocalLow/NavilaSoftware/Bunny eShop/SaveData/slot1.nvlsav")
	f.put("LocalLow/yusuiInc/觅长生/Avatar0_0.sav")
	f.put("Local/Wandering_Sword/Saved/76561198000000000/SaveGames/0.sav")

	cands := Scan(f.roots())
	checks := []struct {
		key, name, kind, steam string
	}{
		{"Roaming/Balatro", "Balatro", "", "2379780"},
		{"Roaming/EldenRing", "Elden Ring", "", "1245620"},
		{"LocalLow/ZeekerssRBLX/Lethal Company", "Lethal Company", "unity", "1966720"},
		{"LocalLow/NavilaSoftware/Bunny eShop", "Bunny eShop", "unity", "1111460"},
		{"LocalLow/yusuiInc/觅长生", "觅长生", "unity", "1189490"},
		{"Local/Wandering_Sword/Saved", "Wandering Sword", "unreal", "1876890"},
	}
	for _, c := range checks {
		got := f.find(cands, c.key)
		if got.Name != c.name || got.Kind != c.kind || got.SteamAppID != c.steam || !got.Trusted {
			t.Errorf("%s = %+v, want name %q kind %q steam %q trusted", c.key, got, c.name, c.kind, c.steam)
		}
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
	if c.Platform != PlatformSteam {
		t.Errorf("Platform = %q, want %q", c.Platform, PlatformSteam)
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

// 商店名是中文全名、安装目录和 LocalLow 产品目录是简称时，靠 installdir 认到 Steam。
func TestScanMatchesSteamByInstallFolder(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/Vendor/ShortName/Player.log")
	f.put("Steam/steamapps/common/ShortName/ShortName.exe")
	manifest := `"AppState"
{
	"appid"		"1506980"
	"name"		"葬花·暗黑桃花源"
	"installdir"	"ShortName"
}
`
	if err := os.WriteFile(f.at("Steam/steamapps/appmanifest_1506980.acf"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	c := f.find(Scan(f.roots()), "LocalLow/Vendor/ShortName")
	if c.SteamAppID != "1506980" {
		t.Errorf("SteamAppID = %q, want 1506980", c.SteamAppID)
	}
	if c.Platform != PlatformSteam {
		t.Errorf("Platform = %q, want %q", c.Platform, PlatformSteam)
	}
	if want := f.at("Steam/steamapps/common/ShortName"); NormPath(c.InstallDir) != NormPath(want) {
		t.Errorf("InstallDir = %q, want %q", c.InstallDir, want)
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

// TheCensorer 这种：用户目录里只有日志和分析数据，真正的存档在安装目录的 Records/1/Record.dat。
// 存档目录要换成安装目录下的 Records。
func TestInstallDirsSaveFolderReplacesLogsOnlyDir(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/Vendor/TheCensorer/Player.log")
	f.put("LocalLow/Vendor/TheCensorer/Unity/local.x/Analytics/config")
	f.put("Install/Records/1/Record.dat")
	f.put("Install/Records/1/RecordTitle.dat")
	f.put("Install/Records/1/ScreenShot.png")
	f.put("Install/Records/2/Record.dat")
	f.put("Install/Records/2/RecordTitle.dat")
	f.put("Install/Records/UserSettings/UserSetting.dat")
	f.put("Install/TheCensorer_Data/Managed/Assembly-CSharp.dll")

	cands := []Candidate{{
		Name: "TheCensorer", Path: f.at("LocalLow/Vendor/TheCensorer"), Kind: "unity", Trusted: true,
		InstallDir: f.at("Install"),
	}}
	LocateInInstall(cands)
	if got := f.key(cands[0].Path); got != "Install/Records" {
		t.Fatalf("path = %q, want Install/Records", got)
	}
	if len(cands[0].MovedFrom) != 1 || f.key(cands[0].MovedFrom[0]) != "LocalLow/Vendor/TheCensorer" {
		t.Errorf("MovedFrom = %v", cands[0].MovedFrom)
	}
}

// Massage Shop 这种：LocalLow 里只有日志，Easy Save 3 的存档在安装目录
// MassageShop_Data\game_data 两层深处。全CG存档这类套着同样结构的解锁包
// 不是 *_Data 层的目录，不能误认成存档目录。
func TestInstallDirsUnityGameDataReplacesLogsOnlyDir(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/WAKUWAKU/Massage Shop/Player.log")
	for _, name := range []string{"storage_index.es3", "user_data0.es3", "user_data1.es3", "user_data2.es3", "user_data3.es3"} {
		f.put("Install/MassageShop_Data/game_data/" + name)
	}
	f.put("Install/全CG存档/MassageShop_Data/game_data/storage_index.es3")
	f.put("Install/MassageShop_Data/StreamingAssets/data.bundle")

	cands := []Candidate{{
		Name: "Massage Shop", Path: f.at("LocalLow/WAKUWAKU/Massage Shop"), Kind: "unity", Trusted: true,
		InstallDir: f.at("Install"),
	}}
	LocateInInstall(cands)
	if got := f.key(cands[0].Path); got != "Install/MassageShop_Data/game_data" {
		t.Fatalf("path = %q, want Install/MassageShop_Data/game_data", got)
	}
	if len(cands[0].MovedFrom) != 1 || f.key(cands[0].MovedFrom[0]) != "LocalLow/WAKUWAKU/Massage Shop" {
		t.Errorf("MovedFrom = %v, want the LocalLow dir", cands[0].MovedFrom)
	}
}

// Yakuzarogue 这种：LocalLow 里只有日志，真存档在安装目录 Yakuzarogue_Data\GameData
// （GlobalSave.bin + PlayerSave\PlayerSaveN.bin）；引擎数据目录里的 .dat 和解锁包结构不能被误认。
func TestInstallDirsUnityGameDataBinSaves(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/DefaultCompany/Yakuzarogue/Player.log")
	f.put("Install/Yakuzarogue.exe")
	f.put("Install/Yakuzarogue_Data/GameData/GlobalSave.bin")
	for i := 1; i <= 7; i++ {
		f.put(fmt.Sprintf("Install/Yakuzarogue_Data/GameData/PlayerSave/PlayerSave%d.bin", i))
	}
	f.put("Install/Yakuzarogue_Data/il2cpp_data/Metadata/global-metadata.dat")
	f.put("Install/Yakuzarogue_Data/全CG存档/GameData/PlayerSave/PlayerSave1.bin")
	f.put("Install/存档/全CG存档/Yakuzarogue_Data/GameData/PlayerSave/PlayerSave1.bin")
	f.put("Install/存档/存档位置.txt")

	want := f.at("Install/Yakuzarogue_Data/GameData")
	if got := SaveDirsInInstall(f.at("Install")); !slices.Equal(got, []string{want}) {
		t.Fatalf("SaveDirsInInstall = %v, want [%s]", got, want)
	}
	cands := []Candidate{{
		Name: "Yakuzarogue", Path: f.at("LocalLow/DefaultCompany/Yakuzarogue"), Kind: "unity", Trusted: true,
		InstallDir: f.at("Install"),
	}}
	LocateInInstall(cands)
	if got := f.key(cands[0].Path); got != "Install/Yakuzarogue_Data/GameData" {
		t.Fatalf("path = %q, want Install/Yakuzarogue_Data/GameData", got)
	}
	if len(cands[0].MovedFrom) != 1 || f.key(cands[0].MovedFrom[0]) != "LocalLow/DefaultCompany/Yakuzarogue" {
		t.Errorf("MovedFrom = %v", cands[0].MovedFrom)
	}
}

// LocalLow 目录名只是 exe 名、安装目录是中文标题时，用安装目录名当自动条目的名字，
// 免得列表里只显示 Yakuzarogue 这种认不出的英文名。
func TestInstallDirsUnityRenamesFromInstallTitle(t *testing.T) {
	f := fake(t)
	const title = "極道無頼EX女警・鮎川光_処女が変態に変わる分かれ道"
	f.put("LocalLow/DefaultCompany/Yakuzarogue/Player.log")
	f.put("Install/" + title + "/Yakuzarogue.exe")
	f.put("Install/" + title + "/Yakuzarogue_Data/GameData/GlobalSave.bin")
	for i := 1; i <= 7; i++ {
		f.put(fmt.Sprintf("Install/%s/Yakuzarogue_Data/GameData/PlayerSave/PlayerSave%d.bin", title, i))
	}
	cands := []Candidate{{
		Name: "Yakuzarogue", Path: f.at("LocalLow/DefaultCompany/Yakuzarogue"), Kind: "unity", Trusted: true,
		ExeNames: []string{"yakuzarogue.exe"}, InstallDir: f.at("Install/" + title),
	}}
	LocateInInstall(cands)
	if cands[0].Name != title || cands[0].RenameFrom != "Yakuzarogue" {
		t.Fatalf("name = %q, renameFrom = %q, want %q and Yakuzarogue", cands[0].Name, cands[0].RenameFrom, title)
	}
	if got := f.key(cands[0].Path); got != "Install/"+title+"/Yakuzarogue_Data/GameData" {
		t.Errorf("path = %q, want the GameData folder", got)
	}
}

// 安装目录名只是英文或通用目录名时不要改名。
func TestInstallDirsUnityDoesNotRenameToPlainInstallDir(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/DefaultCompany/Yakuzarogue/Player.log")
	f.put("Install/Yakuzarogue.exe")
	f.put("Install/Yakuzarogue_Data/GameData/PlayerSave/PlayerSave1.bin")
	cands := []Candidate{{
		Name: "Yakuzarogue", Path: f.at("LocalLow/DefaultCompany/Yakuzarogue"), Kind: "unity", Trusted: true,
		ExeNames: []string{"yakuzarogue.exe"}, InstallDir: f.at("Install"),
	}}
	LocateInInstall(cands)
	if cands[0].Name != "Yakuzarogue" || cands[0].RenameFrom != "" {
		t.Errorf("name = %q, renameFrom = %q, want it unchanged", cands[0].Name, cands[0].RenameFrom)
	}
}

// 安装目录下同时有 save 和 save_b 时，两个目录都要纳入管理，不能漏掉另一个。
func TestInstallDirsKeepEverySaveFolder(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/Vendor/Game/Player.log")
	for _, name := range []string{"save", "save_b"} {
		for _, file := range []string{"FLAG101", "SaveData101.dat", "sel101"} {
			writeText(t, f.at("Install/"+name+"/"+file), name+file)
		}
	}
	cands := []Candidate{{
		Name: "Game", Path: f.at("LocalLow/Vendor/Game"), InstallDir: f.at("Install"),
	}}
	LocateInInstall(cands)
	want := []string{f.at("Install/save"), f.at("Install/save_b")}
	if got := cands[0].SavePaths(); !slices.Equal(got, want) {
		t.Errorf("SavePaths = %v, want both save and save_b", got)
	}
}

// 用户目录里本来就有存档的，不能因为安装目录里有个 Records 就换走。
func TestInstallDirDoesNotOverrideRealSaves(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/Vendor/Game/Player.log")
	f.put("LocalLow/Vendor/Game/slot1.sav")
	f.put("Install/Records/1/Record.dat")
	cands := []Candidate{{Name: "Game", Path: f.at("LocalLow/Vendor/Game"), InstallDir: f.at("Install")}}
	LocateInInstall(cands)
	if got := f.key(cands[0].Path); got != "LocalLow/Vendor/Game" {
		t.Errorf("path = %q, want it to stay", got)
	}
	if len(cands[0].MovedFrom) != 0 {
		t.Errorf("MovedFrom = %v, want none", cands[0].MovedFrom)
	}
}

func TestInstallDirWithoutSaveContentIsIgnored(t *testing.T) {
	f := fake(t)
	f.put("LocalLow/Vendor/Game/Player.log")
	f.put("Install/Records/readme.txt")
	f.put("Install/Data/GameData.dat")
	cands := []Candidate{{Name: "Game", Path: f.at("LocalLow/Vendor/Game"), InstallDir: f.at("Install")}}
	LocateInInstall(cands)
	if got := f.key(cands[0].Path); got != "LocalLow/Vendor/Game" {
		t.Errorf("path = %q, want it to stay", got)
	}
}

// writeFakeEmbeddedBMP 造一张 1x1 的 BMP，后面接 tail 字节的假存档数据（够长才算附带数据）。
func writeFakeEmbeddedBMP(t *testing.T, p string, tail int) {
	t.Helper()
	b := make([]byte, 54+4+tail)
	b[0], b[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(b[2:6], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[10:14], 54)
	binary.LittleEndian.PutUint32(b[14:18], 40)
	binary.LittleEndian.PutUint32(b[18:22], 1)
	binary.LittleEndian.PutUint32(b[22:26], 1)
	binary.LittleEndian.PutUint16(b[26:28], 1)
	binary.LittleEndian.PutUint16(b[28:30], 24)
	for i := 58; i < len(b); i++ {
		b[i] = byte(i)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// 千恋万花这种：AppData\Roaming\YuzuSoft\SenrenBanka 里只有配置和引擎全局数据，
// 真正的存档在 Steam userdata 的 remote 里，而且每格是「BMP 缩略图 + KSD 存档」。
func TestSteamCloudReplacesConfigOnlyDir(t *testing.T) {
	f := fake(t)
	f.put("Roaming/YuzuSoft/SenrenBanka/data_anchor.ksd")
	f.put("Roaming/YuzuSoft/SenrenBanka/savecheck")
	f.put("Roaming/YuzuSoft/SenrenBanka/senrenbanka.cfu")
	remote := "Steam/userdata/123/1144400/remote"
	writeFakeEmbeddedBMP(t, f.at(remote+"/data_0001_01.bmp"), 512)
	writeFakeEmbeddedBMP(t, f.at(remote+"/data_0001_02.bmp"), 512)
	writeFakeEmbeddedBMP(t, f.at(remote+"/data_quick_01.bmp"), 512)
	f.put(remote + "/datasu.ksd")
	f.put(remote + "/datasc.ksd")
	f.put(remote + "/savecheck")

	cands := []Candidate{{
		Name: "SenrenBanka", Path: f.at("Roaming/YuzuSoft/SenrenBanka"), SteamAppID: "1144400",
	}}
	attachSteamCloud(cands, f.at("Steam"))
	if got := f.key(cands[0].Path); got != remote {
		t.Fatalf("path = %q, want %q", got, remote)
	}
	if len(cands[0].MovedFrom) != 1 || f.key(cands[0].MovedFrom[0]) != "Roaming/YuzuSoft/SenrenBanka" {
		t.Errorf("MovedFrom = %v", cands[0].MovedFrom)
	}
	if !cands[0].Trusted {
		t.Error("relocated candidate should be trusted")
	}
}

// 候选目录里本来就有真实存档的，不能被 Steam 云缓存换走。
func TestSteamCloudDoesNotOverrideRealSaves(t *testing.T) {
	f := fake(t)
	f.put("Local/Vendor/Game/slot1.sav")
	f.put("Steam/userdata/123/1144400/remote/0.sav")
	cands := []Candidate{{Name: "Game", Path: f.at("Local/Vendor/Game"), SteamAppID: "1144400"}}
	attachSteamCloud(cands, f.at("Steam"))
	if got := f.key(cands[0].Path); got != "Local/Vendor/Game" {
		t.Errorf("path = %q, want it to stay", got)
	}
	if len(cands[0].MovedFrom) != 0 {
		t.Errorf("MovedFrom = %v, want none", cands[0].MovedFrom)
	}
}

func TestScanSkipsKnownNonGameFolders(t *testing.T) {
	f := fake(t)
	// Unreal 的崩溃上报器：有 Saved 和日志，但不是游戏。
	f.put("Local/CrashReportClient/Saved/Config/Windows/Engine.ini")
	f.put("Local/CrashReportClient/Saved/Logs/CrashReportClient.log")
	// Live2DViewerEX 是工具，连同控制面板一起跳过。
	f.put("LocalLow/Pavo Studio/Live2DViewerEX/Player.log")
	f.put("LocalLow/Pavo Studio/Live2DViewerEX Control Panel/Player.log")
	// 普通 Unity 游戏照常保留。
	f.put("LocalLow/Studio/RealGame/Player.log")
	f.put("LocalLow/Studio/RealGame/slot1.dat")

	cands := Scan(f.roots())
	f.check(cands, map[string]want{
		"LocalLow/Studio/RealGame": {"RealGame", "unity", true},
	})
}

func TestIsNonGameName(t *testing.T) {
	for _, name := range []string{"CrashReportClient", "Live2DViewerEX", "Live2DViewerEX Control Panel"} {
		if !IsNonGameName(name) {
			t.Errorf("IsNonGameName(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"Dark Land Chronicle The Fallen Elf", "Naraka", "Crash Bandicoot", "Live2D Game"} {
		if IsNonGameName(name) {
			t.Errorf("IsNonGameName(%q) = true, want false", name)
		}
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
		t.Logf("%-5v kind=%-8s platform=%-9s %-28q %s  exe=%v found=%v install=%q appid=%s",
			c.Trusted, c.Kind, c.Platform, c.Name, c.Path, c.ExeNames, c.InstallExes, c.InstallDir, c.SteamAppID)
	}
}

// 合并多个来源的存档目录时保留原有顺序，只把新目录追加到后面。
func TestMergeCandidatePathsKeepsExistingOrder(t *testing.T) {
	got := mergeCandidatePaths("/saves/primary", []string{"/saves/extra-b", "/saves/primary"}, "/saves/extra-c", "/saves/extra-b")
	want := []string{"/saves/extra-b", "/saves/extra-c"}
	if !slices.Equal(got, want) {
		t.Fatalf("merged extra paths = %v, want %v", got, want)
	}
}
