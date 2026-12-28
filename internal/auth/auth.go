// Package auth 封装 nest-article 服务端的账号接口：登录、注册、验证码、用户信息与退出。
// 这里只管 HTTP 协议和结果解析，不保存会话；会话和设置由 service 层管理。
package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultBaseURL 是本机 nest-article 服务的默认接口地址。
	DefaultBaseURL = "http://localhost:8081/api"
	// DefaultTimeout 是单次请求的超时时间，和 Client 端默认值一致。
	DefaultTimeout = 10 * time.Second

	CodeSuccess         = 200
	CodeUnauthorized    = 401
	CodeAccountExists   = 602
	CodeAccountDisabled = 603
	CodeUserRestricted  = 604
)

const maxResponseBytes = 4 << 20

// APIError 是服务端返回的业务错误信封 { code, msg, data }。
type APIError struct {
	Code    int
	Message string
	Data    json.RawMessage
}

func (e *APIError) Error() string {
	return e.Message
}

// DisabledDetails 取出账号停用错误里带的停用时间和原因。
func (e *APIError) DisabledDetails() (stopTime, stopReason string) {
	if len(e.Data) == 0 {
		return "", ""
	}
	var d struct {
		StopTime   json.RawMessage `json:"stopTime"`
		StopReason string          `json:"stopReason"`
	}
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return "", ""
	}
	stopReason = strings.TrimSpace(d.StopReason)
	raw := strings.TrimSpace(string(d.StopTime))
	if raw != "" && raw != "null" {
		var s string
		if err := json.Unmarshal(d.StopTime, &s); err == nil {
			stopTime = strings.TrimSpace(s)
		}
	}
	return stopTime, stopReason
}

// TransportError 表示请求没有到达服务端，或者连接超时等网络层错误。
type TransportError struct {
	Message string
	Err     error
}

func (e *TransportError) Error() string { return e.Message }
func (e *TransportError) Unwrap() error { return e.Err }

// NormalizeBaseURL 校验并整理登录服务地址：空串用默认地址，只填主机时自动补上 /api。
func NormalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultBaseURL, nil
	}
	if strings.ContainsAny(raw, " \t\r\n") {
		return "", errors.New("服务地址要填 http:// 或 https:// 开头的完整地址")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("服务地址要填 http:// 或 https:// 开头的完整地址")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("服务地址不要带查询参数或锚点")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	path := strings.TrimRight(u.Path, "/")
	if path == "" {
		path = "/api"
	}
	u.Path = path
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/"), nil
}

type envelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

// Client 是账号接口的 HTTP 客户端，本身不保存登录状态。
type Client struct {
	baseURL string
	http    *http.Client
}

// NewClient 创建一个指向 baseURL 的账号接口客户端。baseURL 应已包含 /api 前缀。
func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: DefaultTimeout},
	}
}

type LoginInput struct {
	Username string
	Password string
	Code     string
	UUID     string
}

type RegisterInput struct {
	Username  string
	Password  string
	Email     string
	EmailCode string
	Code      string
	UUID      string
}

type Captcha struct {
	Enabled bool
	Image   string // 可直接放进 <img src> 的 SVG data URI；未开启时为空
	UUID    string
}

type RegisterConfig struct {
	EmailRegisterEnabled bool
}

type User struct {
	UserID   int64  `json:"userId"`
	UserName string `json:"userName"`
	NickName string `json:"nickName"`
	Email    string `json:"email"`
	Avatar   string `json:"avatar"`
}

type Info struct {
	User        User
	Roles       []string
	Permissions []string
}

func (c *Client) call(ctx context.Context, method, path string, payload any, token string) (envelope, []byte, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return envelope{}, nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return envelope{}, nil, &TransportError{Message: "登录服务地址无效，请检查服务设置", Err: err}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "SaveHub")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return envelope{}, nil, transportError(c.baseURL, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return envelope{}, nil, transportError(c.baseURL, err)
	}

	var env envelope
	parseErr := json.Unmarshal(data, &env)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if parseErr == nil && env.Code != 0 {
			msg := strings.TrimSpace(env.Msg)
			if msg == "" {
				msg = fmt.Sprintf("请求失败（HTTP %d）", resp.StatusCode)
			}
			return env, data, &APIError{Code: env.Code, Message: msg, Data: env.Data}
		}
		if resp.StatusCode == http.StatusNotFound {
			return env, data, &APIError{Code: resp.StatusCode, Message: "登录服务接口不存在（HTTP 404），请检查服务地址"}
		}
		return env, data, &APIError{Code: resp.StatusCode, Message: fmt.Sprintf("登录服务返回错误（HTTP %d）", resp.StatusCode)}
	}
	if parseErr != nil {
		return envelope{}, data, &APIError{Code: resp.StatusCode, Message: "登录服务返回了无法识别的内容"}
	}
	if env.Code != CodeSuccess {
		msg := strings.TrimSpace(env.Msg)
		if msg == "" {
			msg = "请求失败"
		}
		return env, data, &APIError{Code: env.Code, Message: msg, Data: env.Data}
	}
	return env, data, nil
}

func transportError(baseURL string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &TransportError{Message: "连接登录服务超时，请检查服务地址后重试", Err: err}
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return &TransportError{Message: "连接登录服务超时，请检查服务地址后重试", Err: err}
	}
	return &TransportError{
		Message: fmt.Sprintf("连不上登录服务（%s），请确认服务地址和本地后端已启动", baseURL),
		Err:     err,
	}
}

func (c *Client) Login(ctx context.Context, in LoginInput) (string, error) {
	payload := map[string]any{
		"username": strings.TrimSpace(in.Username),
		"password": in.Password,
	}
	if in.Code != "" {
		payload["code"] = in.Code
	}
	if in.UUID != "" {
		payload["uuid"] = in.UUID
	}
	env, _, err := c.call(ctx, http.MethodPost, "/login", payload, "")
	if err != nil {
		return "", err
	}
	var data struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil || strings.TrimSpace(data.Token) == "" {
		return "", &APIError{Code: CodeSuccess, Message: "登录服务没有返回登录凭证"}
	}
	return data.Token, nil
}

func (c *Client) Register(ctx context.Context, in RegisterInput) error {
	payload := map[string]any{
		"username": strings.TrimSpace(in.Username),
		"password": in.Password,
	}
	if email := strings.TrimSpace(in.Email); email != "" {
		payload["email"] = email
	}
	if code := strings.TrimSpace(in.EmailCode); code != "" {
		payload["emailCode"] = code
	}
	if code := strings.TrimSpace(in.Code); code != "" {
		payload["code"] = code
	}
	if uuid := strings.TrimSpace(in.UUID); uuid != "" {
		payload["uuid"] = uuid
	}
	_, _, err := c.call(ctx, http.MethodPost, "/register", payload, "")
	return err
}

func (c *Client) GetInfo(ctx context.Context, token string) (Info, error) {
	_, raw, err := c.call(ctx, http.MethodGet, "/getInfo", nil, token)
	if err != nil {
		return Info{}, err
	}
	var body struct {
		User        User              `json:"user"`
		Roles       []json.RawMessage `json:"roles"`
		Permissions []string          `json:"permissions"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return Info{}, &APIError{Code: CodeSuccess, Message: "登录服务返回的用户信息无法识别"}
	}
	if body.User.UserName == "" && body.User.NickName == "" && body.User.UserID == 0 {
		return Info{}, &APIError{Code: CodeSuccess, Message: "登录服务没有返回用户信息"}
	}
	roles := make([]string, 0, len(body.Roles))
	for _, rawRole := range body.Roles {
		var key string
		if err := json.Unmarshal(rawRole, &key); err == nil {
			if key != "" {
				roles = append(roles, key)
			}
			continue
		}
		var obj struct {
			RoleKey string `json:"roleKey"`
		}
		if err := json.Unmarshal(rawRole, &obj); err == nil && obj.RoleKey != "" {
			roles = append(roles, obj.RoleKey)
		}
	}
	perms := body.Permissions
	if perms == nil {
		perms = []string{}
	}
	return Info{User: body.User, Roles: roles, Permissions: perms}, nil
}

func (c *Client) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	_, _, err := c.call(ctx, http.MethodPost, "/logout", map[string]any{}, token)
	return err
}

func (c *Client) Captcha(ctx context.Context, username string, register bool) (Captcha, error) {
	query := url.Values{}
	query.Set("username", username)
	if register {
		query.Set("type", "register")
	}
	env, _, err := c.call(ctx, http.MethodGet, "/captchaImage?"+query.Encode(), nil, "")
	if err != nil {
		return Captcha{}, err
	}
	var data struct {
		Enabled bool   `json:"captchaEnabled"`
		Img     string `json:"img"`
		UUID    string `json:"uuid"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return Captcha{}, &APIError{Code: CodeSuccess, Message: "验证码数据无法识别"}
	}
	return Captcha{Enabled: data.Enabled, Image: svgDataURI(data.Img), UUID: data.UUID}, nil
}

func (c *Client) RegisterConfig(ctx context.Context) (RegisterConfig, error) {
	env, _, err := c.call(ctx, http.MethodGet, "/register/config", nil, "")
	if err != nil {
		return RegisterConfig{}, err
	}
	var data struct {
		EmailRegisterEnabled bool `json:"emailRegisterEnabled"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return RegisterConfig{}, &APIError{Code: CodeSuccess, Message: "注册配置无法识别"}
	}
	return RegisterConfig{EmailRegisterEnabled: data.EmailRegisterEnabled}, nil
}

func (c *Client) SendEmailCode(ctx context.Context, email string) error {
	_, _, err := c.call(ctx, http.MethodPost, "/register/emailCode", map[string]any{"email": strings.TrimSpace(email)}, "")
	return err
}

func svgDataURI(img string) string {
	s := strings.TrimSpace(img)
	if s == "" || strings.HasPrefix(s, "data:") {
		return s
	}
	if strings.HasPrefix(s, "<svg") {
		return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(s))
	}
	return s
}
