package service

// joycode.go JoyCode（京东 AI 编程助手）平台定义与账号凭据。
//
// JoyCode 桌面端（joycode.jd.com）背后的模型服务走京东内部 "color gateway"：
//   - 单一出站域 https://api-ai.jd.com，路径固定为 /api；
//   - 路由靠 query 参数 functionId（chat_completions / joycode_modelList / ...）；
//   - 鉴权 = 请求头 ptKey（JoyCode 客户端登录态，base64 不透明串）+ loginType + tenant，
//     外加 query 上的 HMAC-SHA256 签名（appid=joycode_ide，签名串 "appid&functionId&t"，
//     密钥硬编码于 JoyCode 客户端，见 joycodeSign）；
//   - 聊天响应是标准 OpenAI Chat Completions SSE chunk（含 tool_calls / reasoning_content），
//     stream:false 时返回单个 CC JSON。
//
// 与 trae / qoder 的区别：无 token 刷新接口（ptKey 过期只能重新从客户端导出），
// 因此账号类型为 API Key（凭据即登录态快照），不做后台刷新与 401 换票重试。

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// joycodeGatewayPath color 网关固定路径。
	joycodeGatewayPath = "/api"
	// joycodeGatewayAppID 网关 appid（JoyCode IDE 客户端标识，逆向自 joycode-desktop）。
	joycodeGatewayAppID = "joycode_ide"
	// joycodeGatewayHMACKey color 网关签名密钥（JoyCode 客户端内置，逆向自 2.7.5 / joycoder-editor）。
	joycodeGatewayHMACKey = "0691a3f0b37b4a85aeb63ad0fc7db3ed"
	// joycodeFunctionChatCompletions 聊天 functionId。
	joycodeFunctionChatCompletions = "chat_completions"
	// joycodeFunctionModelList 模型目录 functionId。
	joycodeFunctionModelList = "joycode_modelList"

	// defaultJoycodeClientVersion 出站 body 的 clientVersion（跟随 JoyCode 桌面端版本画像）。
	defaultJoycodeClientVersion = "2.7.5"
	// defaultJoycodeUserAgent 出站 UA（JoyCode 桌面端 Electron UA，逆向自参考实现抓包）。
	defaultJoycodeUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) " +
		"JoyCode/2.7.5 Chrome/133.0.0.0 Electron/35.2.0 Safari/537.36"
)

// DefaultJoycodeModelIDs 是 JoyCode 当前目录的默认模型 ID（2026-12 实测 modelList
// 返回的全部 chatApiModel；实测均可对话）。供 /v1/models 在尚未同步上游列表时回退，
// 以及账号白名单预填。目录会随 JoyCode 运营变化，靠「同步上游模型」矫正。
func DefaultJoycodeModelIDs() []string {
	return []string{
		"GLM-5.3-agent",
		"Kimi-K3.1-agent",
		"DeepSeek-V4.1-Flash-1017-agent",
		"Qwen-3.8-Max-agent",
		"MiniMax-M3-agent",
	}
}

// IsJoycode 报告账号是否为 JoyCode 平台（receiver 形式，风格对齐 IsTrae / IsQoderPlatform）。
func (a *Account) IsJoycode() bool {
	return a != nil && a.Platform == PlatformJoycode
}

// JoycodeCredentials 是 joycode 账号凭据的归一化视图。
type JoycodeCredentials struct {
	// PtKey JoyCode 客户端登录态（base64 不透明串，解出 "<ts>|<tenant>|<loginType>|<userId>|<secret>"）。
	PtKey string
	// LoginType 登录类型头（PIN_JD_CLOUD / N_PIN_PC 等），缺省 PIN_JD_CLOUD。
	LoginType string
	// Tenant 租户标识（如 tenant_18709867326_p），缺省 "JOYCODE"。
	Tenant string
	// UserID 用户 ID（出站 body 的 userId 字段），缺省从 ptKey 第 4 段推导。
	UserID string
	// BaseURL color 网关 base（缺省 DefaultJoycodeBaseURL）。
	BaseURL string
	// ClientVersion 出站 clientVersion 画像（缺省 defaultJoycodeClientVersion）。
	ClientVersion string
}

// GetJoycodeCredentials 从 credentials 读取 joycode 凭据（兼容 camelCase 别名）。
func (a *Account) GetJoycodeCredentials() JoycodeCredentials {
	if a == nil || !a.IsJoycode() {
		return JoycodeCredentials{}
	}
	read := func(keys ...string) string {
		for _, key := range keys {
			if v := strings.TrimSpace(a.GetCredential(key)); v != "" {
				return v
			}
		}
		return ""
	}
	creds := JoycodeCredentials{
		PtKey:         read("ptKey", "pt_key"),
		LoginType:     read("loginType", "login_type"),
		Tenant:        read("tenant"),
		UserID:        read("userId", "user_id"),
		BaseURL:       read("base_url"),
		ClientVersion: read("client_version", "clientVersion"),
	}
	if creds.LoginType == "" {
		creds.LoginType = "PIN_JD_CLOUD"
	}
	if creds.Tenant == "" {
		creds.Tenant = "JOYCODE"
	}
	if creds.UserID == "" {
		creds.UserID = joycodeUserIDFromPtKey(creds.PtKey)
	}
	if creds.ClientVersion == "" {
		creds.ClientVersion = defaultJoycodeClientVersion
	}
	return creds
}

// GetJoycodeBaseURL 返回 joycode 账号的 color 网关 base_url：
// 优先 credentials.base_url 覆盖，否则返回默认值。
func (a *Account) GetJoycodeBaseURL() string {
	if a == nil || !a.IsJoycode() {
		return ""
	}
	if baseURL := strings.TrimRight(strings.TrimSpace(a.GetCredential("base_url")), "/"); baseURL != "" {
		return baseURL
	}
	return DefaultJoycodeBaseURL
}

// joycodeUserIDFromPtKey 从 ptKey 解出 userId：ptKey 是 base64（无填充）的
// "<ts>|<tenant>|<loginType>|<userId>|<secret>"。解析失败返回空串（调用方兜底）。
func joycodeUserIDFromPtKey(ptKey string) string {
	trimmed := strings.TrimSpace(ptKey)
	if trimmed == "" {
		return ""
	}
	raw, err := joycodeBase64Decode(trimmed)
	if err != nil {
		return ""
	}
	parts := strings.Split(raw, "|")
	if len(parts) < 4 {
		return ""
	}
	return strings.TrimSpace(parts[3])
}

// joycodeBase64Decode 宽容解 base64（自动补 padding，兼容 URL-safe 字母表）。
func joycodeBase64Decode(value string) (string, error) {
	replaced := strings.NewReplacer("-", "+", "_", "/").Replace(value)
	switch len(replaced) % 4 {
	case 2:
		replaced += "=="
	case 3:
		replaced += "="
	}
	decoded, err := base64.StdEncoding.DecodeString(replaced)
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}

// joycodeSign 构造 color 网关的 query 串与 HMAC-SHA256 签名。
// 规范串 = appid + "&" + functionId + "&" + t(毫秒)。
func joycodeSign(functionID string, now time.Time) (query, sign string) {
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(joycodeGatewayHMACKey))
	mac.Write([]byte(joycodeGatewayAppID + "&" + functionID + "&" + ts))
	sign = hex.EncodeToString(mac.Sum(nil))
	query = "appid=" + joycodeGatewayAppID + "&functionId=" + functionID + "&t=" + ts
	return query, sign
}

// joycodeGatewayURL 拼装 color 网关完整 URL（base + /api?query&sign）。
func joycodeGatewayURL(baseURL, functionID string, now time.Time) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		return "", infraerrors.BadRequest("INVALID_JOYCODE_CREDENTIALS", "joycode base_url is required")
	}
	query, sign := joycodeSign(functionID, now)
	return trimmed + joycodeGatewayPath + "?" + query + "&sign=" + sign, nil
}

// hasJoycodeCredentialKeys 报告凭据中是否携带任意 joycode 专属键。
func hasJoycodeCredentialKeys(credentials map[string]any) bool {
	for _, key := range []string{
		"ptKey", "pt_key", "loginType", "login_type",
		"tenant", "userId", "user_id", "client_version", "clientVersion",
	} {
		if v, ok := credentials[key]; ok && v != nil && strings.TrimSpace(joycodeCredentialString(v)) != "" {
			return true
		}
	}
	return false
}

// joycodeCredentialString 把凭据值转为字符串（兼容 JSON 反序列化的多种类型）。
func joycodeCredentialString(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case json.Number:
		return val.String()
	case float64:
		return strconv.FormatInt(int64(val), 10)
	case int64:
		return strconv.FormatInt(val, 10)
	case int:
		return strconv.Itoa(val)
	default:
		return ""
	}
}

// NormalizeJoycodeCredentials 校验并原地规范化 joycode 账号凭据：
//   - 把 camelCase / 别名键（pt_key / login_type / user_id）归一为 ptKey / loginType / userId；
//   - loginType 缺省回填 PIN_JD_CLOUD，tenant 缺省回填 JOYCODE；
//   - userId 缺失时从 ptKey 推导回填；
//   - 要求 ptKey 非空；
//   - 凭据中不含任何 joycode 专属键时为 no-op，使批量更新等混合平台路径可安全调用。
func NormalizeJoycodeCredentials(credentials map[string]any) error {
	if credentials == nil {
		return nil
	}
	if !hasJoycodeCredentialKeys(credentials) {
		return nil
	}
	for _, pair := range [][2]string{
		{"pt_key", "ptKey"},
		{"login_type", "loginType"},
		{"user_id", "userId"},
		{"clientVersion", "client_version"},
	} {
		raw, ok := credentials[pair[0]]
		if !ok {
			continue
		}
		delete(credentials, pair[0])
		if raw != nil {
			credentials[pair[1]] = raw
		}
	}
	ptKey := joycodeCredentialString(credentials["ptKey"])
	if ptKey == "" {
		return infraerrors.BadRequest("INVALID_JOYCODE_CREDENTIALS", "ptKey is required")
	}
	// ptKey 会进请求头，去掉 CRLF 防注入。
	credentials["ptKey"] = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, ptKey)
	if loginType := joycodeCredentialString(credentials["loginType"]); loginType == "" {
		credentials["loginType"] = "PIN_JD_CLOUD"
	}
	if tenant := joycodeCredentialString(credentials["tenant"]); tenant == "" {
		credentials["tenant"] = "JOYCODE"
	}
	if userID := joycodeCredentialString(credentials["userId"]); userID == "" {
		if derived := joycodeUserIDFromPtKey(ptKey); derived != "" {
			credentials["userId"] = derived
		}
	}
	return nil
}