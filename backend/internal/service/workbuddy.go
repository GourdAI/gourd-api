package service

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// WorkBuddy 是固定协议平台：上游只提供 OpenAI Chat Completions 形态的
// /v2/chat/completions（无 /v1 前缀），账号类型为 API Key，分 CN
// （copilot.tencent.com）与国际（www.workbuddy.ai）双域，由 credentials.realm 选择。
// 存量账号若曾入库裸域 workbuddy.ai，读取侧由 normalizeWorkbuddyStoredBaseURL
// 兜底归一化为 www（裸域会被上游 301 导致 POST 被改写为 GET → 404）。

const (
	workbuddyChatPath    = "/v2/chat/completions"
	workbuddyRefreshPath = "/v2/plugin/auth/token/refresh"

	// billing 域路径（get-user-resource / daily-checkin）。CN 现状固定 /v2 前缀；
	// global 首选无 /v2 前缀（对齐 workbuddy2api client.go 的 R9 结论：国际版 billing
	// 无 /v2），404 时回落 /v2 变体（fallback 逻辑见 workbuddyCreditsRequest）。
	workbuddyBillingMeterPath   = "/billing/meter/get-user-resource"
	workbuddyBillingMeterPathV2 = "/v2/billing/meter/get-user-resource"
	workbuddyCheckinPath        = "/billing/meter/daily-checkin"
	workbuddyCheckinPathV2      = "/v2/billing/meter/daily-checkin"
)

// DefaultWorkbuddyModelIDs 是 WorkBuddy 官方目录的默认模型 ID，
// 供 /v1/models 在尚未同步上游列表时回退，以及账号白名单预填。
//
// 本表是「同步之前的兜底」，不是权威源：上游目录现在由 /v3/config 动态下发
// （见 workbuddy_models.go），“点同步只能拿到老模型”的报障就出在本表长期未跟进。
// 2026-10-13 按本机 WorkBuddy 桌面端缓存（~/.workbuddy/cache/acc-product-config-v3.json，
// agents[name=cli] 共 21 项）只增不删地补齐下面六个国内域真实可调条目：
//   - hy3-x / glm-5.3-flashx：付费变体（上游确实可调，不是占位名）；
//   - kimi-k3-2 / minimax-m3-pay：CN 目录里的真值 ID（“Kimi-K3”/“MiniMax-M3” 只是
//     展示名）。旧的 kimi-k3 / minimax-m3 按「只增不删」保留（删除会动到存量
//     分组/路由配置）；二者在 2026-10-13 的 CN 目录里零命中，是否仍可调用未实测。
//   - step-5-preview / space-bunny：新上线模型。
func DefaultWorkbuddyModelIDs() []string {
	return []string{
		"glm-5.2",
		"glm-5.1",
		"glm-5.3",
		"glm-5.3-flash",
		"glm-5.3-flashx",
		"glm-5v-turbo",
		"kimi-k2.7",
		"kimi-k2.6",
		"kimi-k2.5",
		"kimi-k3",
		"kimi-k3-2",
		"kimi-k2.8-preview",
		"minimax-m3",
		"minimax-m3-pay",
		"hy3",
		"hy3-x",
		"hy3-preview",
		"hy4-preview",
		"hy4-preview-x",
		"deepseek-v4-pro",
		"deepseek-v4-flash",
		"deepseek-v4.1-flash",
		"gpt-6-astra",
		"gpt-5.6-sol",
		"gpt-5.6-terra",
		"gpt-5.6-luna",
		"gpt-5.5",
		"gpt-5.4",
		"gpt-5.3-codex",
		"gemini-3.5-flash",
		"step-5-preview",
		"space-bunny",
		"auto",
	}
}

// IsWorkbuddy 报告账号是否为 WorkBuddy 平台。
func (a *Account) IsWorkbuddy() bool {
	return a != nil && a.Platform == PlatformWorkbuddy
}

// GetWorkbuddyRealm 返回 workbuddy 账号的地域：credentials.realm（"cn"/"global"）
// 优先；缺省时兼容 domain 字段含 workbuddy.ai 判为 global；两者都无法判定时按 "cn"。
func (a *Account) GetWorkbuddyRealm() string {
	if a == nil || !a.IsWorkbuddy() {
		return ""
	}
	return workbuddyRealmFromValues(a.GetCredential("realm"), a.GetCredential("domain"))
}

// workbuddyRealmFromValues 按 realm/domain 原始值判定地域（账号方法与凭据写入侧
// 归一化共用同一口径，防两处漂移）：显式 "global"/"cn" 优先（大小写/空白宽容）；
// 缺省时 domain 含 workbuddy.ai 判 global；否则 cn。
func workbuddyRealmFromValues(realmRaw, domainRaw string) string {
	switch realm := strings.ToLower(strings.TrimSpace(realmRaw)); realm {
	case "global":
		return "global"
	case "cn":
		return "cn"
	}
	if strings.Contains(strings.ToLower(domainRaw), "workbuddy.ai") {
		return "global"
	}
	return "cn"
}

// GetWorkbuddyBillingBaseURL 返回 workbuddy 账号的 billing 域 base_url（积分查询 /
// 每日签到）：优先 credentials.billing_base_url 覆盖；否则按 realm 返回官方默认值
// （CN → www.codebuddy.cn，国际 → www.workbuddy.ai）。存量裸域同样读取侧归一化。
//
// 与 GetWorkbuddyBaseURL（chat 域）刻意分离：CN 账号 chat 走 copilot.tencent.com，
// billing 走 codebuddy.cn（对齐 workbuddy2api 的 ChatBaseCN / BillingBaseCN 双域模型），
// credentials.base_url（chat 自定义中转）不得作用于 billing。
func (a *Account) GetWorkbuddyBillingBaseURL() string {
	if a == nil || !a.IsWorkbuddy() {
		return ""
	}
	if baseURL := strings.TrimSpace(a.GetCredential("billing_base_url")); baseURL != "" {
		return normalizeWorkbuddyStoredBaseURL(baseURL, a.GetWorkbuddyRealm())
	}
	if a.GetWorkbuddyRealm() == "global" {
		return DefaultWorkbuddyGlobalBaseURL
	}
	return DefaultWorkbuddyBillingBaseURL
}

// GetWorkbuddyBaseURL 返回 workbuddy 账号的上游 base_url：优先 credentials.base_url
// 覆盖（自定义中转），否则按 realm 返回 CN / 国际官方默认值。存量裸域（workbuddy.ai）
// 读取侧归一化为 www（见 normalizeWorkbuddyStoredBaseURL）。
func (a *Account) GetWorkbuddyBaseURL() string {
	if a == nil || !a.IsWorkbuddy() {
		return ""
	}
	if baseURL := strings.TrimSpace(a.GetCredential("base_url")); baseURL != "" {
		return normalizeWorkbuddyStoredBaseURL(baseURL, a.GetWorkbuddyRealm())
	}
	if a.GetWorkbuddyRealm() == "global" {
		return DefaultWorkbuddyGlobalBaseURL
	}
	return DefaultWorkbuddyBaseURL
}

// normalizeWorkbuddyStoredBaseURL 归一化存量 workbuddy base_url：realm 为 global 且
// host 精确等于裸域 workbuddy.ai（缺 www）时改写为 www.workbuddy.ai；其余原样返回
// （仅去首尾空白与末尾斜杠）。
//
// 背景（2026-09 国际版 404 事件）：裸域在 APISIX 边缘对 POST 无条件 301（Location
// 指向 www），Go http.Client 默认跟随重定向时会把 POST 改写为 GET 并丢弃请求体，
// 上游只注册了 POST 路由 → 返回 "404 page not found"。前端默认端点已修为带 www；
// 本函数兜底修复前已入库的存量账号。精确 host 匹配保证绝不误伤自定义中转与子域。
func normalizeWorkbuddyStoredBaseURL(raw string, realm string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if realm != "global" {
		return trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return trimmed
	}
	if !strings.EqualFold(parsed.Hostname(), "workbuddy.ai") {
		return trimmed
	}
	host := "www." + strings.ToLower(parsed.Hostname())
	if port := parsed.Port(); port != "" {
		host += ":" + port
	}
	parsed.Host = host
	return strings.TrimRight(parsed.String(), "/")
}

// WorkbuddyCredentials 是 workbuddy 账号凭据的归一化视图。
type WorkbuddyCredentials struct {
	AccessToken  string
	RefreshToken string
	DeviceToken  string
	UID          string
	EnterpriseID string
	Realm        string
	Domain       string
	BaseURL      string
	Nickname     string
	ExpiresAt    int64
	// RefreshExpiresAt refresh_token 自身的到期时刻（epoch 秒，0=未知）。
	// 上游 refresh 响应 refreshExpiresIn 落库而来（applyWorkbuddyRefreshEnvelope）。
	// 用途：距到期不足 workbuddyRefreshRotationWindow 时强制轮换，避免 refresh_token
	// 被上游静默撤销（2026-12-21 批量 401 事件，见 workbuddy_client.go 常量注释）。
	RefreshExpiresAt int64
	// BillingBaseURL billing 域（积分/签到）自定义覆盖；空 = 按 realm 官方默认值。
	BillingBaseURL string
	// UsageIdentity 账号级开关：为真时才向 chat 出站注入 X-IDE-Name/-Type/-Version 与
	// X-Request-ID（上游用量页「使用端 / 请求 id」的读数来源）。
	//
	// 默认关。理由：参考实现逐个二分实测证明这几枚头**不参与任何闸门判定**（只改
	// 显示读数），那么它就是“替账号宣称客户端身份”而不是“让请求通过”。既然无收益
	// 只声明，就不应静默地给全部账号默认开启（2026-11-01 封号排查的结论之一）。
	// 需要该读数的管理员可在凭据里写 usage_identity=true 显式打开。
	UsageIdentity bool
	// SanitizeFingerprints 账号级开关：为真时才对 messages 内容做「指纹脱敏」，
	// 即把 Claude Code / Codex 的官方模板句逐字改写一个词以绕过上游子串审核。
	//
	// 默认关（2026-11-01 从默认开翻转）：那是**主动规避上游内容审核**，而上游已把
	// 这类行为定性为会导致账号级限制（code 11140）。详见 PrepareWorkbuddyBody 注释。
	SanitizeFingerprints bool
}

// GetWorkbuddyCredentials 从 credentials 读取 workbuddy 凭据，同时兼容 snake_case
// （access_token 等）与 camelCase（accessToken 等，用于直接粘贴 workbuddy2api 的 auth 文件字段）。
func (a *Account) GetWorkbuddyCredentials() WorkbuddyCredentials {
	if a == nil || !a.IsWorkbuddy() {
		return WorkbuddyCredentials{}
	}
	read := func(snakeKey, camelKey string) string {
		if v := strings.TrimSpace(a.GetCredential(snakeKey)); v != "" {
			return v
		}
		if camelKey == "" {
			return ""
		}
		return strings.TrimSpace(a.GetCredential(camelKey))
	}
	creds := WorkbuddyCredentials{
		AccessToken:  read("access_token", "accessToken"),
		RefreshToken: read("refresh_token", "refreshToken"),
		DeviceToken:  read("device_token", "deviceToken"),
		UID:          read("uid", ""),
		EnterpriseID: read("enterprise_id", "enterpriseId"),
		Realm:        read("realm", ""),
		Domain:       read("domain", ""),
		BaseURL:      read("base_url", ""),
		Nickname:     read("nickname", ""),

		BillingBaseURL: read("billing_base_url", "billingBaseUrl"),
	}
	// 两个账号级开关。取值形态宽容：JSON 原生 bool（true/false）优先，其次字符串
	// "true"/"1"/"yes"/"on"（手改数据库或粘贴配置时常见）。未设置即 false——
	// 默认不声明身份、不规避审核。
	creds.UsageIdentity = workbuddyCredentialFlag(a, "usage_identity", "usageIdentity")
	creds.SanitizeFingerprints = workbuddyCredentialFlag(a, "sanitize_fingerprints", "sanitizeFingerprints")
	if raw := read("expires_at", "expiresAt"); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			creds.ExpiresAt = v
		}
	}
	if raw := read("refresh_expires_at", "refreshExpiresAt"); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			creds.RefreshExpiresAt = v
		}
	}
	// 【JWT 兜底】凭据没有可用的 expires_at 时，从 access_token 自身的 exp 声明补齐。
	//
	// 为什么需要：前端 buildWorkbuddyCredentials 组装凭据时从不写 expires_at
	// （Qoder 的同名函数写，WorkBuddy 漏了），而 workbuddyTokenNeedsRefresh 的判据是
	// 「ExpiresAt <= 0 → 不主动刷新」。两者叠加会让手工粘贴 token 的账号**永不预刷新**，
	// 只能撞 401；而 401 在 apikey 账号上又是永久 SetError（2026-10-24 全量 401 事件）。
	//
	// 语义边界：只在原始值缺失/非正时才回填，绝不覆盖库里已有的正数——
	// 已经由 refresh 响应写回过 expires_at 的账号，其值是上游明文给的，比 JWT 推导更权威。
	// 解析失败（非 JWT / 无 exp）时保持 0，即维持「未知」语义，不伪造过期时刻。
	if creds.ExpiresAt <= 0 {
		if exp := workbuddyJWTExpiry(creds.AccessToken); exp > 0 {
			creds.ExpiresAt = exp
		}
	}
	// uid 同理：凭据缺失时由 token 的 sub 自证（实测 sub 与 uid 逐字一致），
	// 避免因 uid 为空而退化为 acct-<id> 派生标识（那会让同一账号的设备指纹随凭据补全
	// 前后发生漂移，上游按设备指纹关联时反而是异常信号）。
	if strings.TrimSpace(creds.UID) == "" {
		creds.UID = workbuddyJWTSubject(creds.AccessToken)
	}
	return creds
}

// workbuddyCredentialFlag 读一个账号凭据里的布尔开关，兼容 camelCase 别名。
// 读取次序：原生 bool → 字符串形态（true/1/yes/on，大小写宽容）→ 其余一律 false。
//
// 为何不只用 GetCredential：它把 bool 归到 default 分支返回空串（见 account.go
// GetCredential 的类型 switch），所以 JSON 里写真的 true 会被读成 false。
// 开关的默认值语义很重要（默认关 = 不声明身份、不规避审核），必须能区分
// 「未设置」与「设为 false」以外的写法，这里统一收敛到同一个实现避免两处不一致。
func workbuddyCredentialFlag(a *Account, snakeKey, camelKey string) bool {
	if a == nil {
		return false
	}
	for _, key := range []string{snakeKey, camelKey} {
		if key == "" {
			continue
		}
		raw, ok := a.Credentials[key]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case bool:
			return v
		case string:
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "true", "1", "yes", "on":
				return true
			}
			return false
		case json.Number:
			return v.String() == "1"
		case float64:
			return v == 1
		case int64:
			return v == 1
		case int:
			return v == 1
		}
	}
	return false
}

// workbuddyCredentialValueString 把凭据值转为字符串（兼容 JSON 反序列化的多种数字类型）。
func workbuddyCredentialValueString(v any) string {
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

// hasWorkbuddyCredentialKeys 报告凭据中是否携带任意 workbuddy 专属键（snake 或 camel）。
func hasWorkbuddyCredentialKeys(credentials map[string]any) bool {
	for _, key := range []string{
		"access_token", "accessToken",
		"refresh_token", "refreshToken",
		"expires_at", "expiresAt",
		"refresh_expires_at", "refreshExpiresAt",
		"device_token", "deviceToken",
		"enterprise_id", "enterpriseId",
		"realm", "domain", "uid", "nickname",
		"billing_base_url", "billingBaseUrl",
		// 【故意**不**把 usage_identity / sanitize_fingerprints 加进本清单】
		// 加进来会让「只配一个开关」的增量凭据（批量更新路径、API 直写）也进入下方
		// access_token/refresh_token 必非空的校验 → 直接 400，管理员反而无法设这两个开关
		// （批量路径是 JSONB 顶层 key 合并，不读库里的旧 token）。2026-11-01 自查时
		// 本行曾被我加上，那是一处回归：不拉时开关键经批量路径写入是可用的。
		// 不拉也不丢信息：读取侧 workbuddyCredentialFlag 同时接受 snake 与 camel 两种形。
	} {
		if v, ok := credentials[key]; ok && v != nil {
			return true
		}
	}
	return false
}

// NormalizeWorkbuddyCredentials 校验并原地规范化 workbuddy 账号的 credentials：
//   - 把 workbuddy2api auth 文件的 camelCase 键（accessToken/refreshToken/expiresAt/
//     deviceToken/enterpriseId）归一为 snake_case 存回；
//   - realm 仅允许空 / "cn" / "global"（归一为小写）；
//   - 要求 access_token / refresh_token 至少一个非空；
//   - 写入侧底部归一化：realm 为 global 且 base_url / billing_base_url 主机为裸域
//     workbuddy.ai（缺 www）时改写为 www.workbuddy.ai（裸域会被上游 301 导致
//     POST 被改写为 GET → 404 page not found，2026-09 国际版 404 事件）；
//   - 未识别的键（api_key 等）原样保留、不报错；
//   - 凭据中不含任何 workbuddy 专属键时为 no-op，使批量更新等混合平台路径可安全调用。
func NormalizeWorkbuddyCredentials(credentials map[string]any) error {
	if credentials == nil {
		return nil
	}
	if !hasWorkbuddyCredentialKeys(credentials) {
		return nil
	}
	for _, pair := range [][2]string{
		{"accessToken", "access_token"},
		{"refreshToken", "refresh_token"},
		{"expiresAt", "expires_at"},
		{"refreshExpiresAt", "refresh_expires_at"},
		{"deviceToken", "device_token"},
		{"enterpriseId", "enterprise_id"},
		{"billingBaseUrl", "billing_base_url"},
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
	if raw, ok := credentials["realm"]; ok && raw != nil {
		realm := strings.ToLower(workbuddyCredentialValueString(raw))
		switch realm {
		case "", "cn", "global":
			credentials["realm"] = realm
		default:
			return infraerrors.BadRequest("INVALID_WORKBUDDY_CREDENTIALS", `realm must be empty, "cn", or "global"`)
		}
	}
	// 写入侧归一化：realm 判定与账号侧 GetWorkbuddyRealm 同口径（realm 值优先，
	// 缺省时兼容 domain 含 workbuddy.ai）。精确 host 匹配裸域，不伤自定义中转/子域。
	realm := workbuddyRealmFromValues(
		workbuddyCredentialValueString(credentials["realm"]),
		workbuddyCredentialValueString(credentials["domain"]),
	)
	for _, key := range []string{"base_url", "billing_base_url"} {
		raw, ok := credentials[key]
		if !ok || raw == nil {
			continue
		}
		value := workbuddyCredentialValueString(raw)
		if value == "" {
			continue
		}
		if normalized := normalizeWorkbuddyStoredBaseURL(value, realm); normalized != value {
			credentials[key] = normalized
		}
	}
	accessToken := workbuddyCredentialValueString(credentials["access_token"])
	refreshToken := workbuddyCredentialValueString(credentials["refresh_token"])
	if accessToken == "" && refreshToken == "" {
		return infraerrors.BadRequest("INVALID_WORKBUDDY_CREDENTIALS", "access_token or refresh_token is required")
	}
	return nil
}
