package scan

// preset 是一款知名游戏的存档位置。
type preset struct {
	name  string
	path  string   // 存档目录；系统目录用 %LOCALLOW% 这样的占位符
	kind  string   // 引擎线索
	exe   []string // 游戏进程名
	steam string   // Steam AppID
}

// presetList 是内置的存档位置预设。先放在应用里，以后改成从服务端拉。
// 只收存档位置确定无疑的；其余游戏靠引擎特征和存档特征去找，或者由用户手动添加。
// 路径以 Windows 为准，Mac 以后做的时候再补。
var presetList = []preset{
	{name: "Balatro", path: `%APPDATA%/Balatro`, exe: []string{"Balatro.exe"}, steam: "2379780"},
	{name: "Baldur's Gate 3", path: `%LOCALAPPDATA%/Larian Studios/Baldur's Gate 3/PlayerProfiles/Public/Savegames/Story`, exe: []string{"bg3.exe", "bg3_dx11.exe"}, steam: "1086940"},
	{name: "Bunny eShop", path: `%LOCALLOW%/NavilaSoftware/Bunny eShop`, kind: "unity", exe: []string{"Bunny eShop.exe"}, steam: "1111460"},
	{name: "Celeste", path: `%LOCALLOW%/Matt Makes Games Inc/Celeste`, kind: "unity", exe: []string{"Celeste.exe"}, steam: "504230"},
	{name: "Cuphead", path: `%LOCALLOW%/StudioMDHR/Cuphead`, kind: "unity", exe: []string{"Cuphead.exe"}, steam: "268910"},
	{name: "Cyberpunk 2077", path: `%DOCUMENTS%/Cyberpunk 2077`, exe: []string{"Cyberpunk2077.exe"}, steam: "1091500"},
	{name: "DARK SOULS III", path: `%APPDATA%/DarkSoulsIII`, exe: []string{"DARKSOULSIII.exe"}, steam: "374320"},
	{name: "Dead Cells", path: `%DOCUMENTS%/Dead Cells`, exe: []string{"deadcells.exe"}, steam: "588650"},
	{name: "DELTARUNE", path: `%LOCALAPPDATA%/DELTARUNE`, exe: []string{"DELTARUNE.exe"}, steam: "1690940"},
	{name: "Elden Ring", path: `%APPDATA%/EldenRing`, exe: []string{"eldenring.exe"}, steam: "1245620"},
	{name: "Factorio", path: `%APPDATA%/Factorio/saves`, exe: []string{"factorio.exe"}, steam: "427520"},
	{name: "Grand Theft Auto V", path: `%DOCUMENTS%/Rockstar Games/GTA V/Profiles`, kind: "rage", exe: []string{"GTA5.exe"}, steam: "271590"},
	{name: "Hades", path: `%SAVEDGAMES%/Hades`, exe: []string{"hades.exe"}, steam: "1145360"},
	{name: "Hollow Knight", path: `%LOCALLOW%/Team Cherry/Hollow Knight`, kind: "unity", exe: []string{"hollow_knight.exe"}, steam: "367520"},
	{name: "Hollow Knight: Silksong", path: `%LOCALLOW%/Team Cherry/Hollow Knight Silksong`, kind: "unity", steam: "1030300"},
	{name: "Lethal Company", path: `%LOCALLOW%/ZeekerssRBLX/Lethal Company`, kind: "unity", exe: []string{"Lethal Company.exe"}, steam: "1966720"},
	{name: "Minecraft", path: `%APPDATA%/.minecraft/saves`},
	{name: "Monster Hunter: World", path: `%DOCUMENTS%/My Games/Monster Hunter World`, exe: []string{"MonsterHunterWorld.exe"}, steam: "582010"},
	{name: "Palworld", path: `%LOCALAPPDATA%/Pal/Saved/SaveGames`, steam: "1623730"},
	{name: "Red Dead Redemption 2", path: `%DOCUMENTS%/Rockstar Games/Red Dead Redemption 2/Profiles`, kind: "rage", exe: []string{"RDR2.exe"}, steam: "1174180"},
	{name: "RimWorld", path: `%LOCALLOW%/Ludeon Studios/RimWorld by Ludeon Studios/Saves`, kind: "unity", exe: []string{"RimWorldWin64.exe"}, steam: "294100"},
	{name: "Sekiro", path: `%APPDATA%/Sekiro`, exe: []string{"sekiro.exe"}, steam: "814380"},
	{name: "Slay the Spire", path: `%LOCALLOW%/Mega Crit/SlayTheSpire`, kind: "unity", exe: []string{"SlayTheSpire.exe"}, steam: "646570"},
	{name: "Stardew Valley", path: `%APPDATA%/StardewValley/Saves`, exe: []string{"Stardew Valley.exe"}, steam: "413150"},
	{name: "Terraria", path: `%DOCUMENTS%/My Games/Terraria`, exe: []string{"Terraria.exe"}, steam: "105600"},
	{name: "The Witcher 3", path: `%DOCUMENTS%/The Witcher 3/gamesaves`, exe: []string{"witcher3.exe"}, steam: "292030"},
	{name: "UNDERTALE", path: `%LOCALAPPDATA%/UNDERTALE`, exe: []string{"UNDERTALE.exe"}, steam: "391540"},
	{name: "Valheim", path: `%LOCALLOW%/IronGate/Valheim`, kind: "unity", exe: []string{"valheim.exe"}, steam: "892970"},
	{name: "Wandering Sword", path: `%LOCALAPPDATA%/Wandering_Sword/Saved`, kind: "unreal", exe: []string{"JH-Win64-Shipping.exe", "JH.exe"}, steam: "1876890"},
	{name: "觅长生", path: `%LOCALLOW%/yusuiInc/觅长生`, kind: "unity", exe: []string{"觅长生.exe"}, steam: "1189490"},
}
