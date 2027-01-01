package service

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/CrazyStudent13/save-hub/internal/config"
	"github.com/CrazyStudent13/save-hub/internal/scan"
)

// Version 是应用的版本号，和 build/config.yml 里的 info.version 保持一致。
const Version = "1.3.1"

// SettingsView 是给前端看的设置：设置文件的内容，加上存储此刻的概况。
type SettingsView struct {
	DataDir          string       `json:"dataDir"`
	DataDirFixed     bool         `json:"dataDirFixed"`     // 位置由环境变量写死，不能改
	DataDirIsDefault bool         `json:"dataDirIsDefault"` // 还在默认位置上
	SettingsWritable bool         `json:"settingsWritable"` // false 时改动只在本次运行内有效
	SettingsError    string       `json:"settingsError"`    // 设置文件损坏时的原因，正常时为空
	Theme            string       `json:"theme"`
	AIBaseURL        string       `json:"aiBaseUrl"` // AI 接口地址（没配过时显示默认值）
	AIAPIKey         string       `json:"aiApiKey"`  // AI 接口密钥（只在本机设置文件里，给设置页编辑用）
	AIModel          string       `json:"aiModel"`
	UploadSources    []string     `json:"uploadSources"` // 游戏信息同步允许的来源类别
	GamesDir         GamesDirView `json:"gamesDir"`      // 游戏位置：集中放游戏文件夹的地方
	Storage          StorageInfo  `json:"storage"`
	StorageError     string       `json:"storageError"` // 存储打不开时的原因，正常时为空
	Version          string       `json:"version"`
	Site             string       `json:"site"` // 站点和源码的网址，「关于」页用
	Repo             string       `json:"repo"`
}

// GetSettings 返回当前的设置和存储的概况。设置文件读不了、存储打不开时也照常返回，
// 把原因放在对应的字段里，界面据此提示，而不是整个设置窗口打不开。
func (s *Service) GetSettings() SettingsView {
	s.mu.Lock()
	theme, settingsErr := s.settings.EffectiveTheme(), s.settingsEr
	ai := s.settings.AI.Effective()
	uploadSources := s.settings.Upload.EffectiveSources()
	s.mu.Unlock()

	view := SettingsView{
		DataDirFixed:     s.env.DataDirFixed,
		DataDirIsDefault: sameDir(s.store.Root(), s.env.DefaultDataDir),
		SettingsWritable: s.env.SettingsWritable,
		Theme:            theme,
		AIBaseURL:        ai.BaseURL,
		AIAPIKey:         ai.APIKey,
		AIModel:          ai.Model,
		UploadSources:    uploadSources,
		GamesDir:         s.gamesDirView(),
		Version:          Version,
		Site:             links["site"],
		Repo:             links["repo"],
	}
	if settingsErr != nil {
		view.SettingsError = settingsErr.Error()
	}
	if st, err := s.Storage(); err == nil {
		view.DataDir, view.Storage = st.Root, st
	} else {
		view.StorageError = err.Error()
	}
	return view
}

// SetAISettings 保存 AI 解读的接口配置。地址留空用默认服务，模型留空用默认模型；密钥留空等于关掉 AI 解读。
// 设置不能落盘时只在本次运行内有效（和主题一样）。
func (s *Service) SetAISettings(baseURL, apiKey, model string) error {
	ai := config.AI{BaseURL: strings.TrimSpace(baseURL), APIKey: strings.TrimSpace(apiKey), Model: strings.TrimSpace(model)}
	if ai.BaseURL == "" {
		ai.BaseURL = config.DefaultAIBaseURL
	}
	if ai.Model == "" {
		ai.Model = config.DefaultAIModel
	}
	ai.BaseURL = strings.TrimRight(ai.BaseURL, "/")
	u, err := url.Parse(ai.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("接口地址要填 http:// 或 https:// 开头的完整地址")
	}
	if strings.ContainsAny(ai.Model, " \t\r\n") {
		return fmt.Errorf("模型名里不能有空白")
	}
	if s.env.SettingsWritable {
		cur, _ := config.Load(s.env.SettingsPath)
		cur.AI = ai
		if err := config.Save(s.env.SettingsPath, cur); err != nil {
			return err
		}
		s.mu.Lock()
		s.settingsEr = nil
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.settings.AI = ai
	s.mu.Unlock()
	return nil
}

// SetUploadRules 保存游戏信息同步规则里可配置的部分：允许同步的游戏来源类别。
// 固定规则（必须登录、只同步本机已安装的游戏、资料完整性）始终生效，不能在这里关掉。
// 设置不能落盘时只在本次运行内有效（和主题一样）。
func (s *Service) SetUploadRules(sources []string) error {
	clean := make([]string, 0, len(sources))
	for _, source := range sources {
		source = strings.TrimSpace(source)
		if !config.ValidUploadSource(source) {
			return fmt.Errorf("未知的同步来源：%s", source)
		}
		if !slices.Contains(clean, source) {
			clean = append(clean, source)
		}
	}
	slices.Sort(clean)
	upload := config.UploadRules{Sources: clean}
	if s.env.SettingsWritable {
		cur, _ := config.Load(s.env.SettingsPath)
		cur.Upload = upload
		if err := config.Save(s.env.SettingsPath, cur); err != nil {
			return err
		}
		s.mu.Lock()
		s.settingsEr = nil
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.settings.Upload = upload
	s.mu.Unlock()
	return nil
}

// SetTheme 设置主题：system 跟随系统，light、dark 固定。
// 设置不能落盘时只在本次运行内有效。
func (s *Service) SetTheme(theme string) error {
	if !config.ValidTheme(theme) {
		return fmt.Errorf("未知的主题：%s", theme)
	}
	if s.env.SettingsWritable {
		// 只动主题这一个字段，存档库的位置等别的设置原样保留。
		cur, _ := config.Load(s.env.SettingsPath)
		cur.Theme = theme
		if err := config.Save(s.env.SettingsPath, cur); err != nil {
			return err
		}
		s.mu.Lock()
		s.settingsEr = nil
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.settings.Theme = theme
	dark, changed := s.dark(theme), s.themeChanged
	s.mu.Unlock()
	if changed != nil {
		changed(dark)
	}
	return nil
}

// IsDark 返回当前主题此刻是不是深色。启动时窗口还没建好，main.go 用它定窗口的底色。
//
//wails:ignore
func (s *Service) IsDark() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dark(s.settings.EffectiveTheme())
}

// SetThemeHooks 接上和主题有关的两件事：问系统此刻是不是深色，以及主题变了之后要做的事
// （比如改窗口背景色）。由 main.go 接，只给 Go 侧用。
//
//wails:ignore
func (s *Service) SetThemeHooks(systemDark func() bool, changed func(dark bool)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.systemDark, s.themeChanged = systemDark, changed
}

// SystemThemeChanged 在系统的深浅色切换时调用：主题设成跟随系统时，把变化通知出去。
//
//wails:ignore
func (s *Service) SystemThemeChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settings.EffectiveTheme() != config.ThemeSystem {
		return
	}
	if s.themeChanged != nil {
		s.themeChanged(s.dark(config.ThemeSystem))
	}
}

// dark 返回一个主题设置此刻是不是深色。只在锁内调用。
func (s *Service) dark(theme string) bool {
	switch theme {
	case config.ThemeDark:
		return true
	case config.ThemeLight:
		return false
	}
	return s.systemDark != nil && s.systemDark()
}

// sameDir 判断两个路径是不是同一个目录，不区分大小写和斜杠的方向。
func sameDir(a, b string) bool {
	return a != "" && scan.NormPath(a) == scan.NormPath(b)
}
