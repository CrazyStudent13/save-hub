package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/CrazyStudent13/save-hub/internal/auth"
	"github.com/CrazyStudent13/save-hub/internal/config"
)

const rememberLoginTTL = 30 * 24 * time.Hour

// AuthState 是账号登录此刻的状态，给工具栏和设置页用。
type AuthState struct {
	BaseURL        string               `json:"baseUrl"`        // 当前生效的登录服务地址
	DefaultBaseURL string               `json:"defaultBaseUrl"` // 内置默认地址，界面用来恢复默认
	SignedIn       bool                 `json:"signedIn"`       // 是否已登录并拿到了用户信息
	User           *AuthUser            `json:"user"`           // 已登录时的用户信息；未登录为 nil
	Remembered     *AuthRememberedLogin `json:"remembered"`     // 30 天内记住的登录信息；没有或已过期为 nil
}

// AuthRememberedLogin 是回填登录框用的已保存账号和密码。
type AuthRememberedLogin struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// AuthUser 是登录后展示的账号信息。
type AuthUser struct {
	UserID     int64    `json:"userId"`
	UserName   string   `json:"userName"`
	NickName   string   `json:"nickName"`
	Email      string   `json:"email"`
	Avatar     string   `json:"avatar"`
	CreateTime string   `json:"createTime"` // 账号注册时间，已转成本地时间
	Roles      []string `json:"roles"`
}

// AuthFailure 是账号操作失败的原因。Code 是服务端业务码，网络或本地校验错误为 0。
type AuthFailure struct {
	Code       int    `json:"code"`
	Message    string `json:"message"`
	StopTime   string `json:"stopTime"`   // 账号停用时的时间
	StopReason string `json:"stopReason"` // 账号停用时的原因
}

type AuthLoginInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Code     string `json:"code"`
	UUID     string `json:"uuid"`
	Remember bool   `json:"remember"`
}

type AuthRegisterInput struct {
	Username  string `json:"username"`
	Password  string `json:"password"`
	Email     string `json:"email"`
	EmailCode string `json:"emailCode"`
	Code      string `json:"code"`
	UUID      string `json:"uuid"`
}

type AuthLoginResult struct {
	State AuthState    `json:"state"`
	Error *AuthFailure `json:"error"`
}

type AuthActionResult struct {
	Error *AuthFailure `json:"error"`
}

type AuthCaptchaView struct {
	Enabled bool   `json:"enabled"`
	Image   string `json:"image"`
	UUID    string `json:"uuid"`
	Failed  bool   `json:"failed"`
	Message string `json:"message"`
}

type AuthRegisterConfigView struct {
	EmailRegisterEnabled bool   `json:"emailRegisterEnabled"`
	Failed               bool   `json:"failed"`
	Message              string `json:"message"`
}

func (s *Service) initAuth() {
	base, err := auth.NormalizeBaseURL(s.settings.Auth.BaseURL)
	if err != nil {
		base = auth.DefaultBaseURL
	}
	s.authBaseURL = base
	s.authToken = strings.TrimSpace(s.settings.Auth.Token)
	remembered := s.settings.Auth.Remembered
	if rememberedLoginValid(remembered, time.Now()) {
		copy := *remembered
		copy.Username = strings.TrimSpace(copy.Username)
		s.authRemember = &copy
		return
	}
	if remembered != nil {
		s.settings.Auth.Remembered = nil
		if s.env.SettingsWritable {
			if cur, err := config.Load(s.env.SettingsPath); err == nil {
				cur.Auth.Remembered = nil
				_ = config.Save(s.env.SettingsPath, cur)
			}
		}
	}
}

func rememberedLoginValid(r *config.RememberedLogin, now time.Time) bool {
	return r != nil && strings.TrimSpace(r.Username) != "" && r.Password != "" && r.ExpiresAt > now.Unix()
}

func (s *Service) authBase() string {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	return s.authBaseURL
}

func (s *Service) authStateLocked() AuthState {
	state := AuthState{
		BaseURL:        s.authBaseURL,
		DefaultBaseURL: auth.DefaultBaseURL,
	}
	if s.authToken != "" && s.authUser != nil {
		user := *s.authUser
		user.Roles = append([]string{}, user.Roles...)
		state.SignedIn = true
		state.User = &user
	}
	if rememberedLoginValid(s.authRemember, time.Now()) {
		state.Remembered = &AuthRememberedLogin{
			Username: strings.TrimSpace(s.authRemember.Username),
			Password: s.authRemember.Password,
		}
	}
	return state
}

// GetAuthState 返回当前账号状态，不访问网络。
func (s *Service) GetAuthState() AuthState {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	return s.authStateLocked()
}

// RestoreAuth 用设置文件里保存的会话向服务端取用户信息，供启动时恢复登录。
// 服务端明确说会话失效（401）时清掉本地 token；网络不通时保留 token，下次还能重试。
func (s *Service) RestoreAuth() AuthState {
	s.authMu.Lock()
	if s.authToken == "" || s.authUser != nil {
		state := s.authStateLocked()
		s.authMu.Unlock()
		return state
	}
	base, token := s.authBaseURL, s.authToken
	s.authMu.Unlock()

	client := auth.NewClient(base)
	info, err := client.GetInfo(context.Background(), token)
	if err != nil {
		var apiErr *auth.APIError
		if errors.As(err, &apiErr) && apiErr.Code == auth.CodeUnauthorized {
			s.authMu.Lock()
			if s.authBaseURL == base && s.authToken == token {
				s.authToken = ""
				s.authUser = nil
				_ = s.saveAuthLocked(s.authConfigLocked())
			}
			state := s.authStateLocked()
			s.authMu.Unlock()
			return state
		}
		s.authMu.Lock()
		state := s.authStateLocked()
		s.authMu.Unlock()
		return state
	}

	s.authMu.Lock()
	if s.authBaseURL == base && s.authToken == token {
		s.authUser = authUserFrom(info)
	}
	state := s.authStateLocked()
	s.authMu.Unlock()
	return state
}

func authUserFrom(info auth.Info) *AuthUser {
	roles := info.Roles
	if roles == nil {
		roles = []string{}
	}
	return &AuthUser{
		UserID:     info.User.UserID,
		UserName:   info.User.UserName,
		NickName:   info.User.NickName,
		Email:      info.User.Email,
		Avatar:     info.User.Avatar,
		CreateTime: formatAuthTime(info.User.CreateTime),
		Roles:      roles,
	}
}

// SetAuthBaseURL 修改登录服务地址。地址变了以后旧会话不再有效，会一起清掉。
func (s *Service) SetAuthBaseURL(raw string) error {
	normalized, err := auth.NormalizeBaseURL(raw)
	if err != nil {
		return err
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if normalized == s.authBaseURL {
		return nil
	}
	cfg := config.Auth{BaseURL: normalized}
	if err := s.saveAuthLocked(cfg); err != nil {
		return err
	}
	s.authBaseURL = normalized
	s.authToken = ""
	s.authUser = nil
	s.authRemember = nil
	return nil
}

func (s *Service) authConfigLocked() config.Auth {
	cfg := config.Auth{BaseURL: s.authBaseURL, Token: s.authToken}
	if rememberedLoginValid(s.authRemember, time.Now()) {
		copy := *s.authRemember
		cfg.Remembered = &copy
	}
	return cfg
}

// saveAuthLocked 把账号配置写进设置文件，同时更新内存里的设置。调用方须持有 authMu。
func (s *Service) saveAuthLocked(cfg config.Auth) error {
	if s.env.SettingsWritable {
		cur, _ := config.Load(s.env.SettingsPath)
		cur.Auth = cfg
		if err := config.Save(s.env.SettingsPath, cur); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.settings.Auth = cfg
	if s.env.SettingsWritable {
		s.settingsEr = nil
	}
	s.mu.Unlock()
	return nil
}

// AuthLogin 登录账号。登录成功后立即取用户信息；信息取不到就不保留这次会话。
func (s *Service) AuthLogin(in AuthLoginInput) AuthLoginResult {
	username := strings.TrimSpace(in.Username)
	if username == "" {
		return AuthLoginResult{State: s.GetAuthState(), Error: &AuthFailure{Message: "请输入邮箱"}}
	}
	if in.Password == "" {
		return AuthLoginResult{State: s.GetAuthState(), Error: &AuthFailure{Message: "请输入密码"}}
	}
	base := s.authBase()
	client := auth.NewClient(base)
	token, err := client.Login(context.Background(), auth.LoginInput{
		Username: username,
		Password: in.Password,
		Code:     strings.TrimSpace(in.Code),
		UUID:     strings.TrimSpace(in.UUID),
	})
	if err != nil {
		return AuthLoginResult{State: s.GetAuthState(), Error: authFailure(err)}
	}
	info, err := client.GetInfo(context.Background(), token)
	if err != nil {
		_ = client.Logout(context.Background(), token)
		return AuthLoginResult{State: s.GetAuthState(), Error: authFailure(err)}
	}

	s.authMu.Lock()
	if s.authBaseURL != base {
		s.authMu.Unlock()
		_ = client.Logout(context.Background(), token)
		return AuthLoginResult{State: s.GetAuthState(), Error: &AuthFailure{Message: "登录服务地址已变更，请重新登录"}}
	}
	s.authToken = token
	s.authUser = authUserFrom(info)
	if in.Remember {
		s.authRemember = &config.RememberedLogin{
			Username:  username,
			Password:  in.Password,
			ExpiresAt: time.Now().Add(rememberLoginTTL).Unix(),
		}
	} else {
		s.authRemember = nil
	}
	_ = s.saveAuthLocked(s.authConfigLocked())
	state := s.authStateLocked()
	s.authMu.Unlock()
	return AuthLoginResult{State: state}
}

// AuthRegister 注册账号。传入的 Email 用于绑定邮箱，验证方式由后端配置决定。
func (s *Service) AuthRegister(in AuthRegisterInput) AuthActionResult {
	err := auth.NewClient(s.authBase()).Register(context.Background(), auth.RegisterInput{
		Username:  strings.TrimSpace(in.Username),
		Password:  in.Password,
		Email:     strings.TrimSpace(in.Email),
		EmailCode: strings.TrimSpace(in.EmailCode),
		Code:      strings.TrimSpace(in.Code),
		UUID:      strings.TrimSpace(in.UUID),
	})
	return AuthActionResult{Error: authFailure(err)}
}

// AuthSendEmailCode 发送注册用的 6 位邮箱验证码。
func (s *Service) AuthSendEmailCode(email string) AuthActionResult {
	client := auth.NewClient(s.authBase())
	return AuthActionResult{Error: authFailure(client.SendEmailCode(context.Background(), strings.TrimSpace(email)))}
}

// AuthRegisterConfig 查询注册是否开启了邮箱验证码。
func (s *Service) AuthRegisterConfig() AuthRegisterConfigView {
	cfg, err := auth.NewClient(s.authBase()).RegisterConfig(context.Background())
	if err != nil {
		f := authFailure(err)
		return AuthRegisterConfigView{Failed: true, Message: f.Message}
	}
	return AuthRegisterConfigView{EmailRegisterEnabled: cfg.EmailRegisterEnabled}
}

// AuthCaptcha 取登录或注册的图片验证码。register 为 true 时是注册验证码。
func (s *Service) AuthCaptcha(username string, register bool) AuthCaptchaView {
	cap, err := auth.NewClient(s.authBase()).Captcha(context.Background(), strings.TrimSpace(username), register)
	if err != nil {
		f := authFailure(err)
		return AuthCaptchaView{Failed: true, Message: f.Message}
	}
	return AuthCaptchaView{Enabled: cap.Enabled, Image: cap.Image, UUID: cap.UUID}
}

// AuthLogout 退出登录。先清掉本地会话再尽力通知服务端作废 token，服务端连不上不影响本地退出。
func (s *Service) AuthLogout() AuthActionResult {
	s.authMu.Lock()
	base, token := s.authBaseURL, s.authToken
	s.authToken = ""
	s.authUser = nil
	_ = s.saveAuthLocked(s.authConfigLocked())
	s.authMu.Unlock()
	if token != "" {
		_ = auth.NewClient(base).Logout(context.Background(), token)
	}
	return AuthActionResult{}
}

func authFailure(err error) *AuthFailure {
	if err == nil {
		return nil
	}
	var apiErr *auth.APIError
	if errors.As(err, &apiErr) {
		f := &AuthFailure{Code: apiErr.Code, Message: strings.TrimSpace(apiErr.Message)}
		if f.Code == auth.CodeAccountDisabled {
			stopTime, stopReason := apiErr.DisabledDetails()
			f.StopTime = formatAuthTime(stopTime)
			f.StopReason = stopReason
		}
		if f.Message == "" {
			f.Message = "请求失败"
		}
		return f
	}
	var transErr *auth.TransportError
	if errors.As(err, &transErr) {
		return &AuthFailure{Message: transErr.Message}
	}
	return &AuthFailure{Message: err.Error()}
}

func formatAuthTime(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Local().Format(TimeLayout)
		}
	}
	return raw
}
