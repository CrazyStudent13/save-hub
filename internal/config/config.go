// Package config 管理应用的设置文件。
//
// 设置文件固定放在一个位置，不跟着存档库一起搬：「存档库放在哪」本身就记在这里，
// 搬完之后还得靠它把库找回来。文件就是一个 JSON：
//
//	<配置目录>/settings.json
//
// 两个环境变量给开发和测试用，把整个应用隔离开，不碰真实数据：
//
//	SAVEHUB_CONFIG_DIR  设置文件放进这个目录，存档库的默认位置也改到它下面的 data
//	SAVEHUB_DATA_DIR    直接指定存档库的位置，优先于设置；这时不读写设置文件
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// 环境变量。
const (
	EnvConfigDir = "SAVEHUB_CONFIG_DIR"
	EnvDataDir   = "SAVEHUB_DATA_DIR"
)

// FileName 是设置文件的名字。
const FileName = "settings.json"

// 主题。
const (
	ThemeSystem = "system" // 跟随系统
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Settings 是设置文件的内容。字段都允许为空，空就是默认值。
type Settings struct {
	DataDir string `json:"dataDir"` // 存档库的位置；空表示默认位置
	Theme   string `json:"theme"`   // ThemeSystem、ThemeLight、ThemeDark；空或认不出的按 ThemeSystem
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

// Locate 返回设置文件的位置。local 是系统的 Local 应用数据目录。
func Locate(local string) Location {
	dir := filepath.Join(local, "SaveHub")
	if env := os.Getenv(EnvConfigDir); env != "" {
		dir = env
	}
	return Location{
		Path:     filepath.Join(dir, FileName),
		Writable: os.Getenv(EnvDataDir) == "",
	}
}

// DefaultDataDir 返回存档库的默认位置。没指定配置目录时是 Local\SaveHub；
// 指定了就在配置目录下面的 data，开发时连默认位置也不会落到真实数据上。
func DefaultDataDir(local string) string {
	if env := os.Getenv(EnvConfigDir); env != "" {
		return filepath.Join(env, "data")
	}
	return filepath.Join(local, "SaveHub")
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
