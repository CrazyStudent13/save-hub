package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"", DefaultBaseURL, true},
		{"   ", DefaultBaseURL, true},
		{"http://localhost:8081", "http://localhost:8081/api", true},
		{"http://localhost:8081/", "http://localhost:8081/api", true},
		{"HTTP://localhost:8081/api/", "http://localhost:8081/api", true},
		{"https://savehub.example.com/custom/", "https://savehub.example.com/custom", true},
		{"localhost:8081", "", false},
		{"ftp://localhost:8081/api", "", false},
		{"http://localhost:8081/api?a=1", "", false},
		{"http://localhost:8081/api#x", "", false},
		{"http://localhost:8081/api with space", "", false},
	}
	for _, c := range cases {
		got, err := NormalizeBaseURL(c.raw)
		if c.ok {
			if err != nil || got != c.want {
				t.Errorf("NormalizeBaseURL(%q) = %q, %v; want %q", c.raw, got, err, c.want)
			}
			continue
		}
		if err == nil {
			t.Errorf("NormalizeBaseURL(%q) = %q; want error", c.raw, got)
		}
	}
}

func TestLoginRequestAndResponse(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &gotBody); err != nil {
			t.Errorf("request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"msg":"登录成功","data":{"token":"tok-1"}}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	token, err := client.Login(context.Background(), LoginInput{
		Username: " user@example.com ",
		Password: "secret",
		Code:     "1234",
		UUID:     "uuid-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if token != "tok-1" {
		t.Errorf("token = %q", token)
	}
	if gotPath != "/login" || gotAuth != "" {
		t.Errorf("path = %q auth = %q", gotPath, gotAuth)
	}
	if gotBody["username"] != "user@example.com" || gotBody["password"] != "secret" ||
		gotBody["code"] != "1234" || gotBody["uuid"] != "uuid-1" {
		t.Errorf("body = %v", gotBody)
	}

	// 没有验证码时不要往请求里塞空字段。
	gotBody = nil
	if _, err := client.Login(context.Background(), LoginInput{Username: "a@b.co", Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	if _, hasCode := gotBody["code"]; hasCode {
		t.Errorf("empty code should be omitted: %v", gotBody)
	}
	if _, hasUUID := gotBody["uuid"]; hasUUID {
		t.Errorf("empty uuid should be omitted: %v", gotBody)
	}
}

func TestLoginMissingTokenIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"msg":"登录成功","data":{}}`))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL).Login(context.Background(), LoginInput{Username: "a", Password: "b"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !strings.Contains(apiErr.Message, "登录凭证") {
		t.Fatalf("err = %v, want missing token error", err)
	}
}

func TestBusinessErrorEnvelopeOnNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":603,"msg":"账号已停用","data":{"stopTime":"2026-12-01T08:30:00.000Z","stopReason":"违规"}}`))
	}))
	defer srv.Close()

	_, err := NewClient(srv.URL).Login(context.Background(), LoginInput{Username: "a", Password: "b"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want APIError", err)
	}
	if apiErr.Code != CodeAccountDisabled || apiErr.Message != "账号已停用" {
		t.Errorf("apiErr = %+v", apiErr)
	}
	stopTime, stopReason := apiErr.DisabledDetails()
	if stopTime != "2026-12-01T08:30:00.000Z" || stopReason != "违规" {
		t.Errorf("details = %q, %q", stopTime, stopReason)
	}
}

func TestDisabledDetailsToleratesNull(t *testing.T) {
	e := &APIError{Data: json.RawMessage(`{"stopTime":null,"stopReason":" "}`)}
	stopTime, stopReason := e.DisabledDetails()
	if stopTime != "" || stopReason != "" {
		t.Errorf("details = %q, %q, want empty", stopTime, stopReason)
	}
}

func TestLoginBusinessErrorOn200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":500,"msg":"账号或密码错误","data":null}`))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL).Login(context.Background(), LoginInput{Username: "a", Password: "b"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 500 || apiErr.Message != "账号或密码错误" {
		t.Fatalf("err = %v", err)
	}
}

func TestHTTP404WithoutEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL).RegisterConfig(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !strings.Contains(apiErr.Message, "接口不存在") {
		t.Fatalf("err = %v, want 404 message", err)
	}
}

func TestUploadFileMultipartRequestAndResponse(t *testing.T) {
	var gotMethod, gotPath, gotAuth, gotContentType string
	var gotStoragePath, gotFilename, gotFileType string
	var gotData []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
			return
		}
		gotStoragePath = r.FormValue("path")
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("form file: %v", err)
			return
		}
		defer file.Close()
		gotFilename = header.Filename
		gotFileType = header.Header.Get("Content-Type")
		gotData, _ = io.ReadAll(file)
		_, _ = w.Write([]byte(`{"code":200,"msg":"ok","data":{"url":"/profile/game/icon/icon_1.png","fileName":"/profile/game/icon/icon_1.png"}}`))
	}))
	defer srv.Close()

	url, err := NewClient(srv.URL).UploadFile(context.Background(), "tok-up", "game/icon", "icon.png", []byte("pngegg"))
	if err != nil {
		t.Fatal(err)
	}
	if url != "/profile/game/icon/icon_1.png" {
		t.Errorf("url = %q", url)
	}
	if gotMethod != http.MethodPost || gotPath != "/common/upload" || gotAuth != "Bearer tok-up" {
		t.Errorf("method = %q path = %q auth = %q", gotMethod, gotPath, gotAuth)
	}
	if !strings.HasPrefix(gotContentType, "multipart/form-data; boundary=") {
		t.Errorf("content-type = %q", gotContentType)
	}
	if gotStoragePath != "game/icon" || gotFilename != "icon.png" || gotFileType != "image/png" || string(gotData) != "pngegg" {
		t.Errorf("path = %q filename = %q type = %q data = %q", gotStoragePath, gotFilename, gotFileType, gotData)
	}
}

func TestUploadFileRejectsEmptyInputAndMissingURL(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"code":200,"msg":"ok","data":{}}`))
	}))
	defer srv.Close()
	client := NewClient(srv.URL)
	if _, err := client.UploadFile(context.Background(), "", "game/icon", "a.png", []byte("x")); err == nil {
		t.Fatal("empty token should be rejected")
	}
	if _, err := client.UploadFile(context.Background(), "tok", "game/icon", "a.png", nil); err == nil {
		t.Fatal("empty data should be rejected")
	}
	if calls != 0 {
		t.Fatalf("invalid input should not hit server, calls = %d", calls)
	}
	if _, err := client.UploadFile(context.Background(), "tok", "game/icon", "a.png", []byte("x")); err == nil || !strings.Contains(err.Error(), "没有返回文件地址") {
		t.Fatalf("err = %v, want missing url error", err)
	}
}

func TestUnreadableSuccessResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>not json</html>`))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL).RegisterConfig(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !strings.Contains(apiErr.Message, "无法识别") {
		t.Fatalf("err = %v", err)
	}
}

func TestTransportErrorMentionsAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	_, err := NewClient(url).RegisterConfig(context.Background())
	var transErr *TransportError
	if !errors.As(err, &transErr) {
		t.Fatalf("err = %v, want TransportError", err)
	}
	if !strings.Contains(transErr.Message, url) {
		t.Errorf("message = %q, should mention %s", transErr.Message, url)
	}
}

func TestRegisterSendsOnlyProvidedFields(t *testing.T) {
	var gotBody map[string]any
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &gotBody)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"code":602,"msg":"该账号已注册，请直接登录"}`))
	}))
	defer srv.Close()

	err := NewClient(srv.URL).Register(context.Background(), RegisterInput{
		Username: "user@example.com",
		Password: "abc123",
		Email:    "user@example.com",
		Code:     "abcd",
		UUID:     "u-1",
	})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != CodeAccountExists || !strings.Contains(apiErr.Message, "已注册") {
		t.Fatalf("err = %v", err)
	}
	if gotPath != "/register" || gotBody["username"] != "user@example.com" || gotBody["email"] != "user@example.com" ||
		gotBody["code"] != "abcd" || gotBody["uuid"] != "u-1" {
		t.Errorf("path = %q body = %v", gotPath, gotBody)
	}
	if _, has := gotBody["emailCode"]; has {
		t.Errorf("empty emailCode should be omitted: %v", gotBody)
	}

	gotBody = nil
	_ = NewClient(srv.URL).Register(context.Background(), RegisterInput{
		Username: "user@example.com", Password: "abc123", Email: "user@example.com", EmailCode: "123456",
	})
	if gotBody["emailCode"] != "123456" {
		t.Errorf("body = %v", gotBody)
	}
	if _, has := gotBody["code"]; has {
		t.Errorf("empty code should be omitted: %v", gotBody)
	}
}

func TestGetInfoParsesRolesAndPermissions(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{
			"code":200,"msg":"操作成功",
			"user":{"userId":7,"userName":"alice","nickName":"小 A","email":"a@b.co","avatar":"/a.png","createTime":"2026-12-28T06:23:45.000Z","password":"hidden"},
			"roles":["admin",{"roleKey":"user"}],
			"permissions":["a:b"]
		}`))
	}))
	defer srv.Close()

	info, err := NewClient(srv.URL).GetInfo(context.Background(), "tok-9")
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer tok-9" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if info.User.UserID != 7 || info.User.UserName != "alice" || info.User.NickName != "小 A" || info.User.Email != "a@b.co" || info.User.Avatar != "/a.png" || info.User.CreateTime != "2026-12-28T06:23:45.000Z" {
		t.Errorf("user = %+v", info.User)
	}
	if len(info.Roles) != 2 || info.Roles[0] != "admin" || info.Roles[1] != "user" {
		t.Errorf("roles = %v", info.Roles)
	}
	if len(info.Permissions) != 1 || info.Permissions[0] != "a:b" {
		t.Errorf("permissions = %v", info.Permissions)
	}
}

func TestGetInfoMissingUserIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"msg":"ok","roles":[],"permissions":[]}`))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL).GetInfo(context.Background(), "tok")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !strings.Contains(apiErr.Message, "用户信息") {
		t.Fatalf("err = %v", err)
	}
}

func TestGetInfoUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":401,"msg":"认证失败，无法访问系统资源"}`))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL).GetInfo(context.Background(), "bad")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != CodeUnauthorized {
		t.Fatalf("err = %v", err)
	}
}

func TestLogout(t *testing.T) {
	calls := 0
	var gotAuth string
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"code":200,"msg":"操作成功"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	if err := client.Logout(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("empty token should not call the server, calls = %d", calls)
	}
	if err := client.Logout(context.Background(), "tok"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || gotPath != "/logout" || gotAuth != "Bearer tok" {
		t.Errorf("calls = %d path = %q auth = %q", calls, gotPath, gotAuth)
	}
}

func TestCaptchaConvertsSvgToDataURI(t *testing.T) {
	var gotQuery string
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><text>x</text></svg>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if strings.Contains(r.URL.RawQuery, "type=register") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 200, "msg": "ok",
				"data": map[string]any{"captchaEnabled": true, "img": svg, "uuid": "u1"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 200, "msg": "ok",
			"data": map[string]any{"captchaEnabled": false, "img": "", "uuid": ""},
		})
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	notEnabled, err := client.Captcha(context.Background(), "a@b.co", false)
	if err != nil {
		t.Fatal(err)
	}
	if notEnabled.Enabled || notEnabled.Image != "" {
		t.Errorf("login captcha = %+v", notEnabled)
	}
	if !strings.Contains(gotQuery, "username=a%40b.co") || strings.Contains(gotQuery, "type=") {
		t.Errorf("login query = %q", gotQuery)
	}

	reg, err := client.Captcha(context.Background(), "a@b.co", true)
	if err != nil {
		t.Fatal(err)
	}
	if !reg.Enabled || reg.UUID != "u1" {
		t.Errorf("register captcha = %+v", reg)
	}
	want := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
	if reg.Image != want {
		t.Errorf("image = %q, want %q", reg.Image, want)
	}
	if !strings.Contains(gotQuery, "type=register") {
		t.Errorf("register query = %q", gotQuery)
	}
}

func TestCaptchaKeepsDataURI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"msg":"ok","data":{"captchaEnabled":true,"img":"data:image/png;base64,AAA","uuid":"u"}}`))
	}))
	defer srv.Close()
	got, err := NewClient(srv.URL).Captcha(context.Background(), "u", true)
	if err != nil {
		t.Fatal(err)
	}
	if got.Image != "data:image/png;base64,AAA" {
		t.Errorf("image = %q", got.Image)
	}
}

func TestRegisterConfigAndEmailCode(t *testing.T) {
	var email string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/register/config":
			_, _ = w.Write([]byte(`{"code":200,"msg":"操作成功","data":{"emailRegisterEnabled":false}}`))
		case "/register/emailCode":
			data, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(data, &body)
			email, _ = body["email"].(string)
			_, _ = w.Write([]byte(`{"code":200,"msg":"操作成功"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	cfg, err := client.RegisterConfig(context.Background())
	if err != nil || cfg.EmailRegisterEnabled {
		t.Errorf("config = %+v err = %v", cfg, err)
	}
	if err := client.SendEmailCode(context.Background(), " a@b.co "); err != nil {
		t.Fatal(err)
	}
	if email != "a@b.co" {
		t.Errorf("email = %q", email)
	}
}

func TestPushGameInfoRequestAndResponse(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	var gotBody struct {
		Games []GameInfoPushItem `json:"games"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &gotBody); err != nil {
			t.Errorf("request body: %v", err)
		}
		_, _ = w.Write([]byte(`{"code":200,"msg":"操作成功","data":{"summary":{"total":1,"matched":0,"conflict":1,"unmatched":0,"enriched":1},"results":[{"steamAppId":1245620,"name":"艾尔登法环","status":"conflict","enriched":true,"gameId":88,"matchedBy":"steamAppId","remoteName":"Elden Ring","remoteNames":["Elden Ring","ELDEN RING"]}]}}`))
	}))
	defer srv.Close()

	items := []GameInfoPushItem{{
		SteamAppID:  1245620,
		Name:        "艾尔登法环",
		Aliases:     []string{"ELDEN RING"},
		Source:      "steam",
		Cover:       "https://cdn.example/cover.jpg",
		Icon:        "/profile/game/icon/elden_1.png",
		ReleaseDate: "2022-02-24",
		Developer:   "FromSoftware",
		Publisher:   "Bandai Namco",
		Genres:      "动作,角色扮演",
		Languages:   "简体中文,英语",
		Description: "简介",
	}}
	resp, err := NewClient(srv.URL).PushGameInfo(context.Background(), "tok-1", items)
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/post/game/info/push" || gotAuth != "Bearer tok-1" {
		t.Errorf("method = %q path = %q auth = %q", gotMethod, gotPath, gotAuth)
	}
	if len(gotBody.Games) != 1 || gotBody.Games[0].SteamAppID != 1245620 ||
		gotBody.Games[0].Name != "艾尔登法环" || gotBody.Games[0].Source != "steam" ||
		len(gotBody.Games[0].Aliases) != 1 || gotBody.Games[0].Aliases[0] != "ELDEN RING" ||
		gotBody.Games[0].Cover != items[0].Cover || gotBody.Games[0].Icon != "/profile/game/icon/elden_1.png" ||
		gotBody.Games[0].ReleaseDate != "2022-02-24" ||
		gotBody.Games[0].Developer != "FromSoftware" || gotBody.Games[0].Publisher != "Bandai Namco" ||
		gotBody.Games[0].Genres != "动作,角色扮演" || gotBody.Games[0].Languages != "简体中文,英语" ||
		gotBody.Games[0].Description != "简介" {
		t.Errorf("body games = %+v", gotBody.Games)
	}
	if resp.Summary.Total != 1 || resp.Summary.Conflict != 1 || resp.Summary.Enriched != 1 || len(resp.Results) != 1 {
		t.Fatalf("response = %+v", resp)
	}
	got := resp.Results[0]
	if got.Status != GameInfoStatusConflict || !got.Enriched || got.GameID != 88 || got.MatchedBy != "steamAppId" ||
		got.RemoteName != "Elden Ring" || len(got.RemoteNames) != 2 {
		t.Errorf("result = %+v", got)
	}
}

func TestPushGameInfoAcceptsCreatedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"msg":"操作成功","data":{"summary":{"total":1,"created":1},"results":[{"steamAppId":42,"name":"新游戏","status":"created","gameId":9,"remoteName":"新游戏"}]}}`))
	}))
	defer srv.Close()

	resp, err := NewClient(srv.URL).PushGameInfo(context.Background(), "tok", []GameInfoPushItem{{SteamAppID: 42, Name: "新游戏"}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Summary.Created != 1 || resp.Results[0].Status != GameInfoStatusCreated || resp.Results[0].GameID != 9 {
		t.Errorf("response = %+v", resp)
	}
}

func TestPushGameInfoValidationAndFallback(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"code":200,"msg":"ok","data":{"summary":{"total":1,"matched":1},"results":[{"status":"matched","name":""}]}}`))
	}))
	defer srv.Close()
	client := NewClient(srv.URL)

	if _, err := client.PushGameInfo(context.Background(), "", []GameInfoPushItem{{Name: "A"}}); err == nil {
		t.Fatal("empty token should be rejected")
	}
	if _, err := client.PushGameInfo(context.Background(), "tok", nil); err == nil {
		t.Fatal("empty items should be rejected")
	}
	if calls != 0 {
		t.Fatalf("invalid input should not hit server, calls = %d", calls)
	}

	resp, err := client.PushGameInfo(context.Background(), "tok", []GameInfoPushItem{{Name: "Fallback Name"}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Results[0].Name != "Fallback Name" {
		t.Errorf("empty result name should fall back to item name, got %q", resp.Results[0].Name)
	}

	// 返回条数对不上或状态不认识时要报错，不能当成一次成功的推送。
	for _, body := range []string{
		`{"code":200,"msg":"ok","data":{"summary":{},"results":[]}}`,
		`{"code":200,"msg":"ok","data":{"summary":{},"results":[{"name":"A","status":"weird"}]}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		_, err := NewClient(srv.URL).PushGameInfo(context.Background(), "tok", []GameInfoPushItem{{Name: "A"}})
		srv.Close()
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Errorf("body %s: err = %v, want APIError", body, err)
		}
	}
}
