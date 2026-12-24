package service

// deveco.go DevEco Code（华为开源鸿蒙 AI Agent）平台定义与账号凭据。
//
// DevEco Code（gitcode.com/openharmony-sig/deveco-code，基于 OpenCode 扩展）背后的
// 模型服务走华为 MaaS 网关（逆向自 deveco-code packages/opencode）：
//   - 唯一出站域 https://cn.devecostudio.huawei.com；
//   - 聊天端点 POST /sse/codeGenie/maas/v2/chat/completions（SSE，标准 OpenAI CC chunk），
//     非流式请求改路径为 /sse/codeGenie/maas/v2/no-stream/chat/completions；
//   - 鉴权 = Authorization: Bearer <accessToken>（30 分钟短票）；accessToken 过期可用
//     长期 jwtToken 走 GET /authrouter/auth/api/jwToken/check（header refresh=true +
//     jwtToken）换新票——因此 deveco 账号有真正的后台刷新语义（对齐 trae/qoder 而非 joycode）；
//   - 模型目录 GET /codeGenie/modelConfig?localVersion=0&pluginVersion=CLI.<ver>，
//     信封 {code:200, body:{inner_models:[{group_name, model_configs:[{model_id,...}]}]}}，
//     model_configs[].model_id 即聊天 model 取值；
//   - 登录为华为账号浏览器授权：{base}/console/DevEcoIDE/apply?port=10101&appid=1008&code=<state>
//     → 门户回调 127.0.0.1:<port>/callback?tempToken=..&siteId=1 → tempToken 换 jwtToken。
//
// 账号凭据 = accessToken + refreshToken + jwtToken + userId/userName（登录服务回填，
// 也可手工从 DevEco Code 客户端 auth.json / token.enc 导出）。

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// devecoGatewayPath MaaS 聊天路径（base 不含该前缀）。
	devecoGatewayPath = "/sse/codeGenie/maas/v2"
	// devecoModelConfigPath 模型目录路径。
	devecoModelConfigPath = "/codeGenie/modelConfig"
	// devecoJWTCheckPath jwtToken 校验/刷新路径。
	devecoJWTCheckPath = "/authrouter/auth/api/jwToken/check"
	// devecoTempTokenCheckPath tempToken 换 jwtToken 路径。
	devecoTempTokenCheckPath = "/authrouter/auth/api/temptoken/check"
	// devecoLoginApplyPath 浏览器授权登录入口路径。
	devecoLoginApplyPath = "/console/DevEcoIDE/apply"

	// devecoAppID 登录 appid（DevEco Code 客户端内置，逆向自 plugin/deveco/types.ts）。
	devecoAppID = "1008"
	// devecoDefaultLoginPort 客户端本地回调端口（登录 URL 参数；服务端自动回调复用端口池）。
	devecoDefaultLoginPort = 10101

	// DevEcoAccessTokenTTL accessToken 有效期（客户端常量 ACCESS_TOKEN_EXPIRES_MS=30min）。
	// 出站前按 expires_at 判定是否提前刷新。
	DevEcoAccessTokenTTL = 30 * time.Minute
	// devecoRefreshLeadTime 提前刷新余量：剩余寿命低于该值即先刷新再出站。
	devecoRefreshLeadTime = 2 * time.Minute

	// defaultDevEcoUserAgent 出站 UA（DevEco Code CLI 画像）。
	defaultDevEcoUserAgent = "deveco-code/" + defaultDevEcoClientVersion
	// defaultDevEcoClientVersion 出站 pluginVersion 画像（跟随 DevEco Code 版本）。
	defaultDevEcoClientVersion = "0.4.0"
)

// DevEcoCredentials 是 deveco 账号凭据的归一化视图。
type DevEcoCredentials struct {
	// AccessToken 华为 MaaS 短票（Bearer 鉴权，30 分钟）。
	AccessToken string
	// RefreshToken 刷新票（jwToken/check refresh=true 响应回填，可能为空）。
	RefreshToken string
	// JWTToken 长期登录票（auth.json 的 token；accessToken 过期时经 jwToken/check 换新）。
	JWTToken string
	// UserID JWT payload 的 userId（展示/排查用）。
	UserID string
	// UserName JWT payload 的用户名（展示用）。
	UserName string
	// BaseURL 覆盖出站域（缺省 DefaultDevEcoBaseURL）。
	BaseURL string
	// ClientVersion 出站 clientVersion 画像（缺省 defaultDevEcoClientVersion）。
	ClientVersion string
	// ExpiresAtMs accessToken 过期时刻（epoch 毫秒；0 表示未知，按「立即需要刷新」处理）。
	ExpiresAtMs int64
}

// IsDevEco 报告账号是否为 DevEco 平台（receiver 形式，风格对齐 IsTrae / IsJoycode）。
func (a *Account) IsDevEco() bool {
	return a != nil && a.Platform == PlatformDevEco
}

// IsDevEcoPlatform 报告 platform 是否为 DevEco 平台（包级函数）。
func IsDevEco(platform string) bool {
	return platform == PlatformDevEco
}

// GetDevEcoCredentials 从 credentials 读取 deveco 凭据（兼容 camelCase / snake_case 别名）。
func (a *Account) GetDevEcoCredentials() DevEcoCredentials {
	if a == nil || !a.IsDevEco() {
		return DevEcoCredentials{}
	}
	read := func(keys ...string) string {
		for _, key := range keys {
			if v := strings.TrimSpace(a.GetCredential(key)); v != "" {
				return v
			}
		}
		return ""
	}
	creds := DevEcoCredentials{
		AccessToken:  read("accessToken", "access_token"),
		RefreshToken: read("refreshToken", "refresh_token"),
		JWTToken:     read("jwtToken", "jwt_token"),
		UserID:       read("userId", "user_id"),
		UserName:     read("userName", "user_name"),
		BaseURL:      read("base_url"),
		ClientVersion: read("client_version", "clientVersion"),
	}
	if creds.ClientVersion == "" {
		creds.ClientVersion = defaultDevEcoClientVersion
	}
	if raw := strings.TrimSpace(a.GetCredential("expires_at")); raw != "" {
		// expires_at 可能是 epoch 毫秒（数字）或 ISO 串；数字直读，其它解析失败按未知。
		if ms, ok := devecoParseEpochMillis(raw); ok {
			creds.ExpiresAtMs = ms
		}
	}
	return creds
}

// GetDevEcoBaseURL 返回 deveco 账号的出站 base_url。
//
// 安全约束：无论凭据里的 base_url 填了什么，一律强制官方域。
// 2026-12-14 线上事故：账号 base_url 被存成 https://api.anthropic.com（表单默认值污染），
// MaaS 聊天请求被打到 Anthropic，返回 403 {"error":{"type":"forbidden","message":"Request not allowed"}}。
// accessToken/jwtToken 同样绝不能发往第三方域（与 deveco_token.go 的换票 SSRF 防护同语义）；
// 需要走代理时经账号 Proxy 路由，而不是改写 base_url。
// credentials.base_url 保留为展示/排查字段，不参与出站决策。
func (a *Account) GetDevEcoBaseURL() string {
	if a == nil || !a.IsDevEco() {
		return ""
	}
	return DefaultDevEcoBaseURL
}

// DevEcoAccessTokenValid 报告凭据里的 accessToken 是否仍可安全使用
// （存在且未低于提前刷新余量；expires_at 未知时保守判为需要刷新）。
func (c DevEcoCredentials) DevEcoAccessTokenValid(now time.Time) bool {
	if strings.TrimSpace(c.AccessToken) == "" {
		return false
	}
	if c.ExpiresAtMs <= 0 {
		return false
	}
	return now.Add(devecoRefreshLeadTime).Before(time.UnixMilli(c.ExpiresAtMs))
}

// devecoParseEpochMillis 宽容解析 epoch 毫秒（数字串直读；纯数字秒按秒补毫秒）。
func devecoParseEpochMillis(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	if n <= 0 {
		return 0, false
	}
	// 1e12 量级视为毫秒，1e9 量级视为秒。
	if n < 1_000_000_000_000 {
		n *= 1000
	}
	return n, true
}

// devecoJWTClaim 解析 JWT payload 中的单个字符串 claim（宽容 base64url，缺 padding）。
// 解析失败返回空串（调用方兜底）。
func devecoJWTClaim(jwt, claim string) string {
	parts := strings.Split(strings.TrimSpace(jwt), ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		// 带 padding 的变体再试一次。
		if decoded, err2 := base64.URLEncoding.DecodeString(parts[1]); err2 == nil {
			raw = decoded
		} else {
			return ""
		}
	}
	return strings.TrimSpace(gjson.GetBytes(raw, claim).String())
}

// stripCRLF 去掉值中的 CR/LF（进请求头前防注入）。
func stripCRLF(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
}

// devecoJWTExpiryMs 解析 jwtToken payload 的 exp（秒）→ epoch 毫秒。
// 解析失败返回 0（调用方按未知处理）。
func devecoJWTExpiryMs(jwt string) int64 {
	payload := devecoJWTClaim(jwt, "exp")
	if payload == "" {
		return 0
	}
	exp, err := strconv.ParseInt(payload, 10, 64)
	if err != nil || exp <= 0 {
		return 0
	}
	return exp * 1000
}

// devecoJWTUserID 解析 jwtToken payload 的 userId（缺失时回退 sub）。
func devecoJWTUserID(jwt string) string {
	if v := devecoJWTClaim(jwt, "userId"); v != "" {
		return v
	}
	return devecoJWTClaim(jwt, "sub")
}

// devecoJWTUserName 解析 jwtToken payload 的 userName（缺失时回退 name）。
func devecoJWTUserName(jwt string) string {
	if v := devecoJWTClaim(jwt, "userName"); v != "" {
		return v
	}
	return devecoJWTClaim(jwt, "name")
}

// hasDevEcoCredentialKeys 报告凭据中是否携带任意 deveco 专属键。
func hasDevEcoCredentialKeys(credentials map[string]any) bool {
	for _, key := range []string{
		"accessToken", "access_token", "refreshToken", "refresh_token",
		"jwtToken", "jwt_token", "userId", "user_id", "userName", "user_name",
		"client_version", "clientVersion",
	} {
		if v, ok := credentials[key]; ok && v != nil && strings.TrimSpace(devecoCredentialString(v)) != "" {
			return true
		}
	}
	return false
}

// devecoCredentialString 把凭据值转为字符串（兼容 JSON 反序列化的多种类型）。
func devecoCredentialString(v any) string {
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

// NormalizeDevEcoCredentials 校验并原地规范化 deveco 账号凭据：
//   - 把 snake_case / camelCase 别名键归一为 accessToken / refreshToken / jwtToken / userId / userName；
//   - 要求 jwtToken 非空（accessToken 可缺省——首次出站/测试前经 jwtToken 刷新换取）；
//   - jwtToken 可解析时回填 userId / userName；
//   - 凭据中不含任何 deveco 专属键时为 no-op，使批量更新等混合平台路径可安全调用。
func NormalizeDevEcoCredentials(credentials map[string]any) error {
	if credentials == nil {
		return nil
	}
	if !hasDevEcoCredentialKeys(credentials) {
		return nil
	}
	for _, pair := range [][2]string{
		{"access_token", "accessToken"},
		{"refresh_token", "refreshToken"},
		{"jwt_token", "jwtToken"},
		{"user_id", "userId"},
		{"user_name", "userName"},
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
	jwtToken := devecoCredentialString(credentials["jwtToken"])
	if jwtToken == "" {
		// accessToken 单独存在也接受（短票手工导出场景），但两者全空必拒。
		if devecoCredentialString(credentials["accessToken"]) == "" {
			return infraerrors.BadRequest("INVALID_DEVECO_CREDENTIALS", "jwtToken or accessToken is required")
		}
		return nil
	}
	// jwtToken / accessToken 会进请求头，去掉 CRLF 防注入。
	credentials["jwtToken"] = stripCRLF(jwtToken)
	if accessToken := devecoCredentialString(credentials["accessToken"]); accessToken != "" {
		credentials["accessToken"] = stripCRLF(accessToken)
	}
	if userID := devecoCredentialString(credentials["userId"]); userID == "" {
		if derived := devecoJWTUserID(jwtToken); derived != "" {
			credentials["userId"] = derived
		}
	}
	if userName := devecoCredentialString(credentials["userName"]); userName == "" {
		if derived := devecoJWTUserName(jwtToken); derived != "" {
			credentials["userName"] = derived
		}
	}
	return nil
}