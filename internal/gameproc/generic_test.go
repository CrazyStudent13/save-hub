package gameproc

import "testing"

func TestGenericExe(t *testing.T) {
	cases := map[string]bool{
		// 崩溃上报
		"crashpad_handler.exe":        true,
		"chrome_crashpad_handler.exe": true,
		"unitycrashhandler64.exe":     true,
		"crashreportclient.exe":       true,
		"crash_handler.exe":           true,
		// 安装包、卸载器、运行库
		"social-club-setup.exe":            true,
		"vulkanrt-1.1.108.0-installer.exe": true,
		"vc_redist.x64.exe":                true,
		"unins000.exe":                     true,
		"dxsetup.exe":                      true,
		"oalinst.exe":                      true,
		// 通用的外壳和运行时
		"launcher.exe": true,
		"rpg_rt.exe":   true,
		"nw.exe":       true,
		"update.exe":   true,
		"ffmpeg.exe":   true,
		"node.exe":     true,
		// 游戏自己的程序
		"rdr2.exe":                    false,
		"playrdr2.exe":                false,
		"rockstar-games-launcher.exe": false,
		"minecraftlauncher.exe":       false,
		"crashbandicoot.exe":          false,
		"hollow_knight.exe":           false,
	}
	for name, want := range cases {
		if got := GenericExe(name); got != want {
			t.Errorf("GenericExe(%q) = %v, want %v", name, got, want)
		}
	}
	if !GenericExe(" Game.EXE ") {
		t.Error("GenericExe should ignore case and surrounding blanks")
	}
	if GenericExe("") {
		t.Error("an empty name is not a generic program")
	}
}
