// Package auth 封装 nest-article 服务端的账号接口和游戏资料比对接口：
// 登录、注册、验证码、用户信息、退出与资料推送。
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
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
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

	GameInfoStatusMatched   = "matched"
	GameInfoStatusConflict  = "conflict"
	GameInfoStatusUnmatched = "unmatched"
	GameInfoStatusCreated   = "created"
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
	UserID     int64  `json:"userId"`
	UserName   string `json:"userName"`
	NickName   string `json:"nickName"`
	Email      string `json:"email"`
	Avatar     string `json:"avatar"`
	CreateTime string `json:"createTime"`
}

type Info struct {
	User        User
	Roles       []string
	Permissions []string
}

// GameInfoPushItem 是推送给远端比对的一款本地游戏资料。
type GameInfoPushItem struct {
	SteamAppID  int      `json:"steamAppId,omitempty"`
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases,omitempty"`
	Source      string   `json:"source,omitempty"`
	Cover       string   `json:"cover,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	ReleaseDate string   `json:"releaseDate,omitempty"`
	Developer   string   `json:"developer,omitempty"`
	Publisher   string   `json:"publisher,omitempty"`
	Genres      string   `json:"genres,omitempty"`
	Languages   string   `json:"languages,omitempty"`
	Description string   `json:"description,omitempty"`
}

// GameInfoPushResult 是远端对一款游戏资料的比对结论。
type GameInfoPushResult struct {
	SteamAppID  int      `json:"steamAppId,omitempty"`
	Name        string   `json:"name"`
	Status      string   `json:"status"` // matched：一致；conflict：有冲突；unmatched：远端未收录；created：已收录进远端
	Enriched    bool     `json:"enriched,omitempty"`
	GameID      int      `json:"gameId,omitempty"`
	MatchedBy   string   `json:"matchedBy,omitempty"`
	RemoteName  string   `json:"remoteName,omitempty"`
	RemoteNames []string `json:"remoteNames,omitempty"`
}

// GameInfoPushSummary 是一批资料比对结果的汇总。
type GameInfoPushSummary struct {
	Total     int `json:"total"`
	Matched   int `json:"matched"`
	Conflict  int `json:"conflict"`
	Unmatched int `json:"unmatched"`
	Created   int `json:"created"`
	Enriched  int `json:"enriched"`
}

// GameInfoPushResponse 是资料比对接口的返回内容。
type GameInfoPushResponse struct {
	Summary GameInfoPushSummary  `json:"summary"`
	Results []GameInfoPushResult `json:"results"`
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
	return c.do(req)
}

func (c *Client) do(req *http.Request) (envelope, []byte, error) {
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

// UploadFile 把图片等文件上传到远端的自定义目录，返回可直接保存的访问地址。
func (c *Client) UploadFile(ctx context.Context, token, storagePath, filename string, data []byte) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", &APIError{Code: CodeUnauthorized, Message: "请先登录账号"}
	}
	if len(data) == 0 {
		return "", &APIError{Code: CodeSuccess, Message: "上传文件为空"}
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("path", storagePath); err != nil {
		return "", err
	}
	header := make(textproto.MIMEHeader)
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(filename)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, escaped))
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename))); ct != "" {
		header.Set("Content-Type", ct)
	}
	part, err := mw.CreatePart(header)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/common/upload", &buf)
	if err != nil {
		return "", &TransportError{Message: "登录服务地址无效，请检查服务设置", Err: err}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "SaveHub")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	env, _, err := c.do(req)
	if err != nil {
		return "", err
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(env.Data, &out); err != nil {
		return "", &APIError{Code: CodeSuccess, Message: "文件上传接口返回的内容无法识别"}
	}
	url := strings.TrimSpace(out.URL)
	if url == "" {
		return "", &APIError{Code: CodeSuccess, Message: "文件上传接口没有返回文件地址"}
	}
	return url, nil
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

// PushGameInfo 把一组本地游戏资料发给 nest-article 比对。远端只读比对，不写库。
func (c *Client) PushGameInfo(ctx context.Context, token string, items []GameInfoPushItem) (GameInfoPushResponse, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return GameInfoPushResponse{}, &APIError{Code: CodeUnauthorized, Message: "请先登录账号"}
	}
	if len(items) == 0 {
		return GameInfoPushResponse{}, &APIError{Code: CodeSuccess, Message: "没有可推送的游戏资料"}
	}
	env, _, err := c.call(ctx, http.MethodPost, "/post/game/info/push", map[string]any{"games": items}, token)
	if err != nil {
		return GameInfoPushResponse{}, err
	}
	var out GameInfoPushResponse
	if err := json.Unmarshal(env.Data, &out); err != nil {
		return GameInfoPushResponse{}, &APIError{Code: CodeSuccess, Message: "资料推送接口返回的内容无法识别"}
	}
	if len(out.Results) != len(items) {
		return GameInfoPushResponse{}, &APIError{Code: CodeSuccess, Message: "资料推送接口返回的结果数量不对"}
	}
	for i := range out.Results {
		switch out.Results[i].Status {
		case GameInfoStatusMatched, GameInfoStatusConflict, GameInfoStatusUnmatched, GameInfoStatusCreated:
		default:
			return GameInfoPushResponse{}, &APIError{Code: CodeSuccess, Message: "资料推送接口返回了未知的比对状态"}
		}
		if strings.TrimSpace(out.Results[i].Name) == "" {
			out.Results[i].Name = items[i].Name
		}
	}
	return out, nil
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
