// Package config 管理应用的设置文件。
//
// 设置文件固定放在一个位置，不跟着存档库一起搬：「存档库放在哪」本身就记在这里，
// 搬完之后还得靠它把库找回来。文件就是一个 JSON：
//
//	<配置目录>/settings.json
//
// 配置目录按下面的顺序决定：SAVEHUB_CONFIG_DIR（开发和测试隔离用）；
// exe 旁边的 data 目录（便携模式，应用自己的东西都在那，不占 C 盘）；
// 实在写不进去（比如装在受保护的 Program Files）就退回 Local\SaveHub。
//
//	SAVEHUB_DATA_DIR    直接指定存档库的位置，优先于设置；这时不读写设置文件
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// 环境变量。
const (
	EnvConfigDir = "SAVEHUB_CONFIG_DIR"
	EnvDataDir   = "SAVEHUB_DATA_DIR"
)

// FileName 是设置文件的名字。
const FileName = "settings.json"

// dataDirName 是便携模式下放在 exe 旁边的目录名，应用自己的东西都在里面。
const dataDirName = "data"

// libraryName 是存档库索引的文件名，判断一个目录是不是已经有库用。
const libraryName = "library.json"

// 主题。
const (
	ThemeSystem = "system" // 跟随系统
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Settings 是设置文件的内容。字段都允许为空，空就是默认值。
type Settings struct {
	DataDir  string      `json:"dataDir"`         // 存档库的位置；空表示默认位置
	GamesDir string      `json:"gamesDir"`        // 游戏位置：集中放游戏文件夹的地方；空表示还没设置
	Theme    string      `json:"theme"`           // ThemeSystem、ThemeLight、ThemeDark；空或认不出的按 ThemeSystem
	AI       AI          `json:"ai"`              // 内置 AI 解读用的接口配置
	Auth     Auth        `json:"auth,omitzero"`   // 账号登录的服务地址和会话凭证
	Upload   UploadRules `json:"upload,omitzero"` // 游戏信息同步规则里可配置的部分
}

// 游戏信息同步允许的来源类别。目前只有 Steam 游戏，以后要放开别的来源时在这里加常量。
const UploadSourceSteam = "steam"

// UploadRules 是游戏信息同步规则里可配置的部分。固定规则（必须登录、只同步本机已安装的游戏、
// 资料完整性）不在这里，始终生效。
type UploadRules struct {
	Sources []string `json:"sources"` // 允许上传的来源类别；nil 表示没配置过，默认允许 Steam
}

// ValidUploadSource 判断来源类别是不是已知的一种。
func ValidUploadSource(source string) bool {
	return source == UploadSourceSteam
}

// EffectiveSources 返回实际生效的允许来源类别。没配置过时默认只允许 Steam。
// 空数组表示用户把来源都关掉了，和没配置过区分开。
func (u UploadRules) EffectiveSources() []string {
	if u.Sources == nil {
		return []string{UploadSourceSteam}
	}
	out := make([]string, 0, len(u.Sources))
	for _, source := range u.Sources {
		if ValidUploadSource(source) && !slices.Contains(out, source) {
			out = append(out, source)
		}
	}
	return out
}

// Auth 是账号登录用的配置。Token 是登录后服务端发回的会话凭证，只存在本机设置文件里。
type Auth struct {
	BaseURL    string           `json:"baseUrl,omitempty"`    // 登录服务地址；空表示默认的本地服务
	Token      string           `json:"token,omitempty"`      // 当前登录会话；空表示未登录
	Remembered *RememberedLogin `json:"remembered,omitempty"` // 用户勾选记住密码时保存的登录信息
}

// RememberedLogin 是本机记住的登录信息，只在本机设置文件里，过期后自动清除。
type RememberedLogin struct {
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	ExpiresAt int64  `json:"expiresAt,omitempty"` // Unix 秒
}

// AI 是 AI 解读的接口配置：任何 OpenAI 兼容的 /chat/completions 服务都行。
type AI struct {
	BaseURL string `json:"baseUrl"` // 接口地址；空表示用默认服务
	APIKey  string `json:"apiKey"`  // 接口密钥；空表示还没配
	Model   string `json:"model"`   // 模型名；空表示用默认模型
}

// 默认的 AI 服务：DeepSeek 的 OpenAI 兼容接口。
const (
	DefaultAIBaseURL = "https://api.deepseek.com/v1"
	DefaultAIModel   = "deepseek-chat"
)

// Effective 返回实际生效的配置：地址和模型没填就用默认值。
func (a AI) Effective() AI {
	if strings.TrimSpace(a.BaseURL) == "" {
		a.BaseURL = DefaultAIBaseURL
	}
	if strings.TrimSpace(a.Model) == "" {
		a.Model = DefaultAIModel
	}
	return a
}

// ValidTheme 判断 theme 是不是一个合法的主题。
func ValidTheme(theme string) bool {
	return theme == ThemeSystem || theme == ThemeLight || theme == ThemeDark
}

// EffectiveTheme 返回实际生效的主题：合法就原样返回，否则跟随系统。
func (s Settings) EffectiveTheme() string {
	if ValidTheme(s.Theme) {
		return s.Theme
	}
	return ThemeSystem
}

// Location 说明设置文件在哪、能不能写。
type Location struct {
	Path     string // 设置文件的完整路径
	Writable bool   // false 表示由 SAVEHUB_DATA_DIR 写死了存档库，设置只读、不落盘
}

// portableDirOnce 只探测一次：exe 目录能不能写在整个进程里不会有变化。
var portableDirOnce = sync.OnceValue(func() string {
	exeDir := AppDir()
	if exeDir == "" || !writable(exeDir) {
		return ""
	}
	return filepath.Join(exeDir, dataDirName)
})

// AppDir 返回应用程序 exe 所在的目录；拿不到时返回空。
func AppDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if abs, err := filepath.Abs(filepath.Dir(exe)); err == nil {
		return abs
	}
	return ""
}

// writable 试着在 dir 里建一个临时文件，判断写不写得进去。
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".savehub-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// baseDir 决定配置目录：环境变量指定的优先，其次 exe 旁边的便携目录，最后退回系统的
// Local 应用数据目录。分开写是为了能单独测这个优先级。
func baseDir(envConfigDir, portableDir, local string) string {
	if envConfigDir != "" {
		return envConfigDir
	}
	if portableDir != "" {
		return portableDir
	}
	return filepath.Join(local, "SaveHub")
}

// SeedPortable 第一次在 exe 旁边建自己的目录时，把老的默认目录里的设置和存档库原样复制过来，
// 应用不用从头再扫一遍，老目录原样保留当备份。目标已有的东西不覆盖；来源没有、或者出错，都不动任何东西。
func SeedPortable(portableDir, legacyDir string) {
	if sameDir(portableDir, legacyDir) {
		return
	}
	// 设置和库分开看：库可能早就按设置搬去了别处，老位置只剩设置文件，
	// 而里面正记着库的新位置，不把它带过来，便携模式就会把自己的库忘掉。
	if _, err := os.Stat(filepath.Join(portableDir, FileName)); err != nil {
		copySeedFile(filepath.Join(legacyDir, FileName), filepath.Join(portableDir, FileName))
	}
	if _, err := os.Stat(filepath.Join(portableDir, libraryName)); err == nil {
		return // 目标已经有库了
	}
	if _, err := os.Stat(filepath.Join(legacyDir, libraryName)); err != nil {
		return // 来源没有库（全新安装）
	}
	if err := os.MkdirAll(filepath.Join(portableDir, "snapshots"), 0o755); err != nil {
		return
	}
	copySeedFile(filepath.Join(legacyDir, libraryName), filepath.Join(portableDir, libraryName))
	seedDir(filepath.Join(legacyDir, "snapshots"), filepath.Join(portableDir, "snapshots"))
}

// copySeedFile 复制单个文件，失败就留着不复制：种子复制是锦上添花，不拦着启动。
func copySeedFile(src, dest string) {
	data, err := os.ReadFile(src)
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(dest), 0o755)
	os.WriteFile(dest, data, 0o644)
}

// seedDir 把 src 下能读的文件都复制到 dest。
func seedDir(src, dest string) {
	entries, err := os.ReadDir(src)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		copySeedFile(filepath.Join(src, e.Name()), filepath.Join(dest, e.Name()))
	}
}

func sameDir(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// Locate 返回设置文件的位置。local 是系统的 Local 应用数据目录，只在便携模式用不了时兜底。
func Locate(local string) Location {
	dir := baseDir(os.Getenv(EnvConfigDir), portableDirOnce(), local)
	return Location{
		Path:     filepath.Join(dir, FileName),
		Writable: os.Getenv(EnvDataDir) == "",
	}
}

// DefaultDataDir 返回存档库的默认位置：配置目录本身就是库的根（便携模式下是 exe 旁边的
// data 目录）；指定了配置目录时库在它下面的 data，和旧版的目录结构一致。
func DefaultDataDir(local string) string {
	if env := os.Getenv(EnvConfigDir); env != "" {
		return filepath.Join(env, "data")
	}
	return baseDir("", portableDirOnce(), local)
}

// Load 读设置文件。文件不存在时返回零值，不算错误。
// 内容损坏时连同零值一起返回错误，由调用方决定是报给界面还是拿默认值继续。
func Load(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("读取设置文件失败：%w", err)
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, fmt.Errorf("设置文件 %s 已损坏：%w", path, err)
	}
	if !ValidTheme(s.Theme) {
		s.Theme = ThemeSystem
	}
	return s, nil
}

// Save 写设置文件。先写临时文件再改名，写到一半出错也不会盖掉原来那份。
func Save(path string, s Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建设置目录失败：%w", err)
	}
	if !ValidTheme(s.Theme) {
		s.Theme = ThemeSystem
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写设置文件失败：%w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("写设置文件失败：%w", err)
	}
	return nil
}

// ResolveDataDir 决定存档库的位置，优先级从高到低：SAVEHUB_DATA_DIR、设置里的 dataDir、默认位置。
// fixed 为 true 表示是环境变量写死的，界面不让改。设置文件损坏时按默认位置处理，不拦着启动。
func ResolveDataDir(local string) (dir string, fixed bool) {
	if env := os.Getenv(EnvDataDir); env != "" {
		return env, true
	}
	if s, err := Load(Locate(local).Path); err == nil && s.DataDir != "" {
		return s.DataDir, false
	}
	return DefaultDataDir(local), false
}
