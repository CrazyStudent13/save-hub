package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CrazyStudent13/save-hub/internal/auth"
	"github.com/CrazyStudent13/save-hub/internal/config"
)

func jsonReply(w http.ResponseWriter, status int, raw string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(raw))
}

func TestAuthDefaultsAndBaseURLClearsSession(t *testing.T) {
	f := newFixture(t)
	state := f.svc.GetAuthState()
	if state.BaseURL != auth.DefaultBaseURL || state.DefaultBaseURL != auth.DefaultBaseURL ||
		state.SignedIn || state.User != nil {
		t.Fatalf("initial state = %+v", state)
	}

	var logoutAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"登录成功","data":{"token":"tok-1"}}`)
		case "/api/getInfo":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok","user":{"userId":3,"userName":"alice","nickName":"小 A","email":"a@b.co"},"roles":[{"roleKey":"user"}],"permissions":[]}`)
		case "/api/logout":
			logoutAuth = r.Header.Get("Authorization")
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if err := f.svc.SetAuthBaseURL("bad-url"); err == nil {
		t.Fatal("invalid base URL should be rejected")
	}
	if got := f.svc.GetAuthState().BaseURL; got != auth.DefaultBaseURL {
		t.Errorf("invalid URL must not change state, got %q", got)
	}
	hint := srv.URL // 只填主机时自动补上 /api
	if err := f.svc.SetAuthBaseURL(hint); err != nil {
		t.Fatal(err)
	}
	if got := f.svc.GetAuthState().BaseURL; got != srv.URL+"/api" {
		t.Fatalf("BaseURL = %q, want %q", got, srv.URL+"/api")
	}
	if cfg, err := config.Load(f.env.SettingsPath); err != nil || cfg.Auth.BaseURL != srv.URL+"/api" {
		t.Errorf("saved config = %+v err = %v", cfg.Auth, err)
	}

	res := f.svc.AuthLogin(AuthLoginInput{Username: "alice@example.com", Password: "secret"})
	if res.Error != nil || !res.State.SignedIn || res.State.User == nil {
		t.Fatalf("login result = %+v", res)
	}
	if res.State.User.NickName != "小 A" || res.State.User.Email != "a@b.co" ||
		res.State.User.UserID != 3 || len(res.State.User.Roles) != 1 || res.State.User.Roles[0] != "user" {
		t.Errorf("user = %+v", res.State.User)
	}
	if cfg, err := config.Load(f.env.SettingsPath); err != nil || cfg.Auth.Token != "tok-1" || cfg.Auth.BaseURL != srv.URL+"/api" {
		t.Errorf("saved auth = %+v err = %v", cfg.Auth, err)
	}

	// 换地址：旧会话清掉，配置里也不再留旧 token。
	if err := f.svc.SetAuthBaseURL("https://other.example.com/api"); err != nil {
		t.Fatal(err)
	}
	state = f.svc.GetAuthState()
	if state.SignedIn || state.User != nil || state.BaseURL != "https://other.example.com/api" {
		t.Errorf("state after base change = %+v", state)
	}
	if cfg, err := config.Load(f.env.SettingsPath); err != nil || cfg.Auth.Token != "" || cfg.Auth.BaseURL != "https://other.example.com/api" {
		t.Errorf("saved auth after base change = %+v err = %v", cfg.Auth, err)
	}
	if logoutAuth != "" {
		t.Errorf("old token should not be sent to a different address: logoutAuth = %q", logoutAuth)
	}

	// 设置为空串时恢复默认地址。
	if err := f.svc.SetAuthBaseURL("  "); err != nil {
		t.Fatal(err)
	}
	if got := f.svc.GetAuthState().BaseURL; got != auth.DefaultBaseURL {
		t.Errorf("base after clearing = %q", got)
	}
}

func TestAuthLoginRestoreAndLogout(t *testing.T) {
	f := newFixture(t)
	var mu sync.Mutex
	var loginBody map[string]any
	var infoCalls, logoutCalls int
	var logoutAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/login":
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &loginBody)
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"登录成功","data":{"token":"tok-9"}}`)
		case "/api/getInfo":
			infoCalls++
			if r.Header.Get("Authorization") != "Bearer tok-9" {
				jsonReply(w, http.StatusUnauthorized, `{"code":401,"msg":"认证失败"}`)
				return
			}
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok","user":{"userId":1,"userName":"bob","nickName":"Bob","avatar":"/profile/avatar/bob.png"},"roles":["user"],"permissions":[]}`)
		case "/api/logout":
			logoutCalls++
			logoutAuth = r.Header.Get("Authorization")
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	base := srv.URL + "/api"
	if err := f.svc.SetAuthBaseURL(base); err != nil {
		t.Fatal(err)
	}
	res := f.svc.AuthLogin(AuthLoginInput{Username: " bob@example.com ", Password: "secret", Code: "ab12", UUID: "u-1"})
	if res.Error != nil || !res.State.SignedIn {
		t.Fatalf("login = %+v", res)
	}
	if res.State.User == nil || res.State.User.Avatar != "/profile/avatar/bob.png" {
		t.Errorf("login user = %+v", res.State.User)
	}
	mu.Lock()
	if loginBody["username"] != "bob@example.com" || loginBody["password"] != "secret" ||
		loginBody["code"] != "ab12" || loginBody["uuid"] != "u-1" {
		t.Errorf("login body = %v", loginBody)
	}
	mu.Unlock()

	// 重启后先没有用户信息，调用 RestoreAuth 才向服务端确认会话。
	restarted := New(f.svc.store, f.roots, f.env)
	before := restarted.GetAuthState()
	if before.SignedIn || before.User != nil || before.BaseURL != base {
		t.Errorf("before restore = %+v", before)
	}
	after := restarted.RestoreAuth()
	if !after.SignedIn || after.User == nil || after.User.UserName != "bob" || after.User.Avatar != "/profile/avatar/bob.png" {
		t.Fatalf("restored state = %+v", after)
	}
	if infoCalls != 2 {
		t.Errorf("getInfo calls = %d, want login + restore = 2", infoCalls)
	}
	// 已经取到用户信息后不再重复请求。
	again := restarted.RestoreAuth()
	if !again.SignedIn || infoCalls != 2 {
		t.Errorf("second RestoreAuth = %+v, infoCalls = %d", again, infoCalls)
	}

	out := restarted.AuthLogout()
	if out.Error != nil {
		t.Errorf("logout error = %+v", out.Error)
	}
	if state := restarted.GetAuthState(); state.SignedIn || state.User != nil {
		t.Errorf("state after logout = %+v", state)
	}
	mu.Lock()
	if logoutCalls != 1 || logoutAuth != "Bearer tok-9" {
		t.Errorf("logout calls = %d auth = %q", logoutCalls, logoutAuth)
	}
	mu.Unlock()
	if cfg, err := config.Load(f.env.SettingsPath); err != nil || cfg.Auth.Token != "" {
		t.Errorf("token should be cleared from settings: %+v err = %v", cfg.Auth, err)
	}
}

func TestAuthLoginErrorsAreReturnedAsFailure(t *testing.T) {
	f := newFixture(t)
	calls := 0
	handler := func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/login" {
			http.NotFound(w, r)
			return
		}
		jsonReply(w, http.StatusOK, `{"code":500,"msg":"账号或密码错误"}`)
	}
	srv := httptest.NewServer(http.HandlerFunc(handler))
	defer srv.Close()
	if err := f.svc.SetAuthBaseURL(srv.URL + "/api"); err != nil {
		t.Fatal(err)
	}

	res := f.svc.AuthLogin(AuthLoginInput{Username: "", Password: "secret"})
	if res.Error == nil || res.Error.Message != "请输入邮箱" || res.State.SignedIn {
		t.Errorf("empty username = %+v", res)
	}
	if res := f.svc.AuthLogin(AuthLoginInput{Username: "a@b.co", Password: ""}); res.Error == nil || res.Error.Message != "请输入密码" {
		t.Errorf("empty password = %+v", res)
	}
	if calls != 0 {
		t.Errorf("local validation should not call the server, calls = %d", calls)
	}

	res = f.svc.AuthLogin(AuthLoginInput{Username: "a@b.co", Password: "wrong"})
	if res.Error == nil || res.Error.Code != 500 || res.Error.Message != "账号或密码错误" {
		t.Fatalf("business error = %+v", res)
	}
	if res.State.SignedIn {
		t.Errorf("failed login must stay signed out")
	}
	if cfg, _ := config.Load(f.env.SettingsPath); cfg.Auth.Token != "" {
		t.Errorf("failed login must not save a token")
	}
}

func TestAuthLoginDisabledCarriesStopDetails(t *testing.T) {
	f := newFixture(t)
	stop := time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": auth.CodeAccountDisabled,
			"msg":  "账号已停用",
			"data": map[string]any{"stopTime": stop.Format(time.RFC3339), "stopReason": "多次违规"},
		})
	}))
	defer srv.Close()
	if err := f.svc.SetAuthBaseURL(srv.URL + "/api"); err != nil {
		t.Fatal(err)
	}

	res := f.svc.AuthLogin(AuthLoginInput{Username: "a@b.co", Password: "secret"})
	if res.Error == nil || res.Error.Code != auth.CodeAccountDisabled {
		t.Fatalf("error = %+v", res.Error)
	}
	if res.Error.StopReason != "多次违规" {
		t.Errorf("stopReason = %q", res.Error.StopReason)
	}
	if want := stop.Local().Format(TimeLayout); res.Error.StopTime != want {
		t.Errorf("stopTime = %q, want %q", res.Error.StopTime, want)
	}
}

func TestAuthLoginDiscardsSessionWhenGetInfoFails(t *testing.T) {
	f := newFixture(t)
	var logoutAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"登录成功","data":{"token":"tok-bad"}}`)
		case "/api/getInfo":
			jsonReply(w, http.StatusInternalServerError, `{"code":500,"msg":"用户信息读取失败"}`)
		case "/api/logout":
			logoutAuth = r.Header.Get("Authorization")
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok"}`)
		}
	}))
	defer srv.Close()
	if err := f.svc.SetAuthBaseURL(srv.URL + "/api"); err != nil {
		t.Fatal(err)
	}

	res := f.svc.AuthLogin(AuthLoginInput{Username: "a@b.co", Password: "secret"})
	if res.Error == nil || res.Error.Message != "用户信息读取失败" {
		t.Fatalf("error = %+v", res.Error)
	}
	if res.State.SignedIn || logoutAuth != "Bearer tok-bad" {
		t.Errorf("state = %+v logoutAuth = %q", res.State, logoutAuth)
	}
	if cfg, _ := config.Load(f.env.SettingsPath); cfg.Auth.Token != "" {
		t.Errorf("token must not be saved when getInfo fails")
	}
}

func TestAuthRestoreClearsExpiredTokenButKeepsTokenOnNetworkError(t *testing.T) {
	f := newFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/getInfo" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":401,"msg":"认证失败"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	base := srv.URL + "/api"
	if err := config.Save(f.env.SettingsPath, config.Settings{Auth: config.Auth{BaseURL: base, Token: "expired"}}); err != nil {
		t.Fatal(err)
	}
	svc := New(f.svc.store, f.roots, f.env)
	if state := svc.RestoreAuth(); state.SignedIn || state.User != nil {
		t.Errorf("expired token should not sign in: %+v", state)
	}
	if cfg, _ := config.Load(f.env.SettingsPath); cfg.Auth.Token != "" {
		t.Errorf("expired token should be removed from settings, got %q", cfg.Auth.Token)
	}

	// 服务连不上时保留 token，不能误判成会话失效。
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()
	f2 := newFixture(t)
	if err := config.Save(f2.env.SettingsPath, config.Settings{Auth: config.Auth{BaseURL: deadURL + "/api", Token: "keep"}}); err != nil {
		t.Fatal(err)
	}
	svc2 := New(f2.svc.store, f2.roots, f2.env)
	state := svc2.RestoreAuth()
	if state.SignedIn || state.BaseURL != deadURL+"/api" {
		t.Errorf("state = %+v", state)
	}
	if cfg, _ := config.Load(f2.env.SettingsPath); cfg.Auth.Token != "keep" {
		t.Errorf("network error must keep the token for a later retry, got %q", cfg.Auth.Token)
	}
}

func TestAuthRegisterCaptchaConfigAndEmailCode(t *testing.T) {
	f := newFixture(t)
	var mu sync.Mutex
	var registerBody map[string]any
	var captchaQuery, emailCodeBody string
	registerFailsWithExists := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/register/config":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"操作成功","data":{"emailRegisterEnabled":false}}`)
		case "/api/captchaImage":
			captchaQuery = r.URL.RawQuery
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok","data":{"captchaEnabled":true,"img":"<svg></svg>","uuid":"cap-u"}}`)
		case "/api/register":
			data, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(data, &registerBody)
			if registerFailsWithExists {
				jsonReply(w, http.StatusInternalServerError, `{"code":602,"msg":"该账号已注册，请直接登录"}`)
				return
			}
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"操作成功"}`)
		case "/api/register/emailCode":
			data, _ := io.ReadAll(r.Body)
			emailCodeBody = string(data)
			jsonReply(w, http.StatusOK, `{"code":500,"msg":"邮箱验证码注册未开启"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if err := f.svc.SetAuthBaseURL(srv.URL + "/api"); err != nil {
		t.Fatal(err)
	}

	cfg := f.svc.AuthRegisterConfig()
	if cfg.Failed || cfg.EmailRegisterEnabled {
		t.Errorf("config = %+v", cfg)
	}
	cap := f.svc.AuthCaptcha("a@b.co", true)
	if cap.Failed || !cap.Enabled || cap.UUID != "cap-u" || !strings.HasPrefix(cap.Image, "data:image/svg+xml;base64,") {
		t.Errorf("captcha = %+v", cap)
	}
	mu.Lock()
	if !strings.Contains(captchaQuery, "type=register") || !strings.Contains(captchaQuery, "username=a%40b.co") {
		t.Errorf("captcha query = %q", captchaQuery)
	}
	mu.Unlock()

	res := f.svc.AuthRegister(AuthRegisterInput{
		Username: "a@b.co", Password: "abc123", Email: "a@b.co", Code: "AB12", UUID: "cap-u",
	})
	if res.Error != nil {
		t.Fatalf("register error = %+v", res.Error)
	}
	mu.Lock()
	if registerBody["username"] != "a@b.co" || registerBody["password"] != "abc123" ||
		registerBody["email"] != "a@b.co" || registerBody["code"] != "AB12" || registerBody["uuid"] != "cap-u" {
		t.Errorf("register body = %v", registerBody)
	}
	registerFailsWithExists = true
	mu.Unlock()
	res = f.svc.AuthRegister(AuthRegisterInput{Username: "a@b.co", Password: "abc123", Email: "a@b.co", Code: "AB12", UUID: "cap-u"})
	if res.Error == nil || res.Error.Code != auth.CodeAccountExists || !strings.Contains(res.Error.Message, "已注册") {
		t.Errorf("exists error = %+v", res.Error)
	}

	send := f.svc.AuthSendEmailCode("a@b.co")
	if send.Error == nil || send.Error.Code != 500 || send.Error.Message != "邮箱验证码注册未开启" {
		t.Errorf("send code = %+v", send)
	}
	mu.Lock()
	if !strings.Contains(emailCodeBody, `"email":"a@b.co"`) {
		t.Errorf("email code body = %s", emailCodeBody)
	}
	mu.Unlock()

	// 服务端连不上时，配置和验证码都明确标成失败，界面才能显示点击重试。
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()
	if err := f.svc.SetAuthBaseURL(deadURL + "/api"); err != nil {
		t.Fatal(err)
	}
	if cfg := f.svc.AuthRegisterConfig(); !cfg.Failed || cfg.Message == "" {
		t.Errorf("failed config = %+v", cfg)
	}
	if cap := f.svc.AuthCaptcha("a@b.co", false); !cap.Failed || cap.Message == "" {
		t.Errorf("failed captcha = %+v", cap)
	}
}

func TestAuthMemoryOnlyWhenSettingsNotWritable(t *testing.T) {
	f := newFixture(t)
	env := f.env
	env.SettingsWritable = false
	svc := New(f.svc.store, f.roots, env)
	if err := svc.SetAuthBaseURL("http://127.0.0.1:9999"); err != nil {
		t.Fatal(err)
	}
	if state := svc.GetAuthState(); state.BaseURL != "http://127.0.0.1:9999/api" {
		t.Errorf("state = %+v", state)
	}
	if _, err := config.Load(filepath.Join(filepath.Dir(env.SettingsPath), "settings.json")); err != nil {
		t.Fatalf("unexpected settings read error: %v", err)
	}
}

func TestAuthLoginDiscardsSessionWhenBaseChangesMidFlight(t *testing.T) {
	f := newFixture(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var logoutAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"登录成功","data":{"token":"tok-race"}}`)
		case "/api/getInfo":
			close(entered)
			<-release
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok","user":{"userId":1,"userName":"carol"},"roles":[],"permissions":[]}`)
		case "/api/logout":
			logoutAuth = r.Header.Get("Authorization")
			jsonReply(w, http.StatusOK, `{"code":200,"msg":"ok"}`)
		}
	}))
	defer srv.Close()
	if err := f.svc.SetAuthBaseURL(srv.URL + "/api"); err != nil {
		t.Fatal(err)
	}

	done := make(chan AuthLoginResult, 1)
	go func() {
		done <- f.svc.AuthLogin(AuthLoginInput{Username: "carol@example.com", Password: "secret"})
	}()
	<-entered
	if err := f.svc.SetAuthBaseURL("http://127.0.0.1:9998/api"); err != nil {
		t.Fatal(err)
	}
	close(release)
	res := <-done
	if res.Error == nil || !strings.Contains(res.Error.Message, "地址已变更") {
		t.Errorf("result = %+v", res)
	}
	if res.State.SignedIn || f.svc.GetAuthState().SignedIn {
		t.Errorf("stale login must not sign in")
	}
	if logoutAuth != "Bearer tok-race" {
		t.Errorf("stale token should be logged out, got %q", logoutAuth)
	}
}
