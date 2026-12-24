package domain

// Status constants
const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
	StatusError    = "error"
	StatusUnused   = "unused"
	StatusUsed     = "used"
	StatusExpired  = "expired"
)

// Role constants
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// Platform constants
const (
	PlatformAnthropic   = "anthropic"
	PlatformOpenAI      = "openai"
	PlatformGemini      = "gemini"
	PlatformAntigravity = "antigravity"
	PlatformGrok        = "grok"
	// 国产 OpenAI 兼容供应商（经 OpenAI 网关转发，按 Chat Completions 协议）。
	PlatformKimi     = "kimi"     // Kimi (月之暗面 / Moonshot)
	PlatformZhipu    = "zhipu"    // 智谱 GLM (bigmodel)
	PlatformDeepseek = "deepseek" // DeepSeek
	PlatformMiniMax  = "minimax"  // MiniMax (M 系列)
	// PlatformOpenCodeGo 是 OpenCode 平台（账号类型 Zen 按量 / Go 订阅）。
	// 值保持 opencode_go 以兼容已落库的分组、配额与 Composite 路由 CHECK。
	PlatformOpenCodeGo = "opencode_go"
	// PlatformWorkbuddy 是 WorkBuddy 平台（腾讯 CN copilot.tencent.com / 国际 www.workbuddy.ai），
	// 上游固定为 OpenAI Chat Completions 协议（聊天路径 /v2/chat/completions），账号类型为 API Key。
	PlatformWorkbuddy = "workbuddy"
	// PlatformQoder 是 Qoder 平台（国际 api1.qoder.sh / CN gateway.qoder.com.cn），
	// 上游为自研 COSY 签名协议（聊天路径 /algo/api/v2/service/pro/sse/agent_chat_generation），
	// 账号凭据为 OAuth 设备令牌 / PAT 交换出的会话令牌。
	PlatformQoder = "qoder"
	// PlatformTrae 是 Trae 平台（CN trae-api-cn.mchost.guru / 国际 a0ai-api-sg.byteintlapi.com），
	// 上游为自研 Cloud-IDE-JWT 协议（聊天路径 /api/agent/v3/llm_utils_chat），
	// 账号凭据为 IDE 会话令牌 + OAuth refreshToken，积分与签到走 api.trae.cn UG 域。
	PlatformTrae = "trae"
	// PlatformJoycode 是 JoyCode 平台（京东 AI 编程助手，api-ai.jd.com color 网关），
	// 上游为自研 color gateway 协议：POST {base}/api?appid=joycode_ide&functionId=<fn>&t=<ms>&sign=<HMAC-SHA256>，
	// 签名密钥硬编码于 JoyCode 客户端；聊天 functionId=chat_completions，SSE 响应为
	// 标准 OpenAI Chat Completions chunk 形态。账号凭据为 JoyCode 客户端登录态
	// （ptKey + tenant + userId），无独立刷新接口。
	PlatformJoycode = "joycode"
	// PlatformDoubao 是豆包工作平台：扫码登录取会话 cookie，签到走 www.doubao.com alice/ug 域，不做聊天转发。
	PlatformDoubao = "doubao"
	// PlatformDevEco 是 DevEco Code 平台（华为开源鸿蒙 AI Agent，gitcode.com/openharmony-sig/deveco-code，
	// 基于 OpenCode 扩展）。上游为华为 MaaS 网关：POST {base}/sse/codeGenie/maas/v2/chat/completions
	// （非流式改路径为 /sse/codeGenie/maas/v2/no-stream/chat/completions），鉴权为 Bearer accessToken
	// （30 分钟短票，可用长期 jwtToken 经 authrouter 换新票）。模型目录 GET {base}/codeGenie/modelConfig，
	// 响应为 OpenAI Chat Completions 同构协议。登录为华为账号浏览器授权 → tempToken → jwtToken。
	PlatformDevEco    = "deveco"
	PlatformComposite = "composite"
)

// Account mode constants 区分国产供应商的「按量付费（余额）」与「Coding Plan」两种接入方式。
// 存储于 credentials["account_mode"]，决定 base_url 预设与额度监控方式。
const (
	AccountModePayG   = "payg"   // 按量付费：消耗余额，做余额检测冷却
	AccountModeCoding = "coding" // Coding Plan：滚动用量窗口冷却（5h / weekly）
	AccountModeZen    = "zen"    // OpenCode Zen：按量付费，https://opencode.ai/zen/v1
	AccountModeGo     = "go"     // OpenCode Go：订阅额度窗口，https://opencode.ai/zen/go/v1
)

// API protocol constants 国产供应商的上游 API 协议维度。存储于
// credentials["api_protocol"]，与 account_mode 正交：协议决定转发端点与格式，
// 模式决定额度监控方式。同协议请求零转换直通；跨协议组合才走转换链。
const (
	APIProtocolChatCompletions = "chat_completions" // OpenAI Chat Completions（默认）
	APIProtocolAnthropic       = "anthropic"        // 原生 Anthropic /v1/messages（适配 Claude Code）
	APIProtocolResponses       = "responses"        // OpenAI Responses（deepseek / kimi / minimax 原生端点，适配 Codex）
	APIProtocolAdaptive        = "adaptive"         // 按入站协议优先选择供应商原生端点
)

// Account type constants
const (
	AccountTypeOAuth          = "oauth"           // OAuth类型账号（full scope: profile + inference）
	AccountTypeSetupToken     = "setup-token"     // Setup Token类型账号（inference only scope）
	AccountTypeAPIKey         = "apikey"          // API Key类型账号
	AccountTypeUpstream       = "upstream"        // 上游透传类型账号（通过 Base URL + API Key 连接上游）
	AccountTypeBedrock        = "bedrock"         // AWS Bedrock 类型账号（通过 SigV4 签名或 API Key 连接 Bedrock，由 credentials.auth_mode 区分）
	AccountTypeServiceAccount = "service_account" // Google Service Account 类型账号（用于 Vertex AI）
)

// Redeem type constants
const (
	RedeemTypeBalance      = "balance"
	RedeemTypeConcurrency  = "concurrency"
	RedeemTypeSubscription = "subscription"
	RedeemTypeInvitation   = "invitation"
)

// PromoCode status constants
const (
	PromoCodeStatusActive   = "active"
	PromoCodeStatusDisabled = "disabled"
)

// Admin adjustment type constants
const (
	AdjustmentTypeAdminBalance     = "admin_balance"     // 管理员调整余额
	AdjustmentTypeAdminConcurrency = "admin_concurrency" // 管理员调整并发数
)

// Group subscription type constants
const (
	SubscriptionTypeStandard     = "standard"     // 标准计费模式（按余额扣费）
	SubscriptionTypeSubscription = "subscription" // 订阅模式（按限额控制）
)

// Subscription status constants
const (
	SubscriptionStatusActive    = "active"
	SubscriptionStatusExpired   = "expired"
	SubscriptionStatusSuspended = "suspended"
)

// Subscription quota reset period constants
//
// 语义：额度是「每个窗口发这么多」还是「一辈子就这么多」。
//
//   - none    ：一次性总额池（对齐 new-api amount_total/amount_used），花完为止，
//     有效期到期后剩余作废，不随日/周/月滚动重置。
//   - daily   ：自然日窗口（UTC 00:00 切窗），每窗口发 ResetPeriod 对应的额度；
//     窗口结束后上一窗口的**剩余额度作废**（不累积）。
//   - weekly  ：自然周窗口，周一 00:00(UTC) 切窗。
//   - monthly ：自然月窗口，每月 1 日 00:00(UTC) 切窗。
//
// 实现方式为「窗口起点 + 读时懒归一」，不是定时任务清零，原因：
// 定时任务漏跑会让用户**少**拿额度（同一天莫名不能用），而懒归一漏跑只会让
// 库里多留一会儿陈旧用量；且懒归一能把「清零」和「累加」放在同一个事务/行锁里，
// 避免窗口边界那笔请求被重复计入或抹掉。
const (
	SubscriptionResetPeriodNone    = "none"
	SubscriptionResetPeriodDaily   = "daily"
	SubscriptionResetPeriodWeekly  = "weekly"
	SubscriptionResetPeriodMonthly = "monthly"
)

// AntigravityGemini31ProAgentModel is the upstream route for Gemini 3.1 Pro High.
const AntigravityGemini31ProAgentModel = "gemini-pro-agent"

// DefaultAntigravityModelMapping 是 Antigravity 平台的默认模型映射
// 当账号未配置 model_mapping 时使用此默认值
// 与前端 useModelWhitelist.ts 中的 antigravityDefaultMappings 保持一致
var DefaultAntigravityModelMapping = map[string]string{
	// Claude 白名单
	"claude-fable-5-1":           "claude-fable-5-1",         // 官方模型
	"claude-fable-5":             "claude-fable-5",           // 官方模型
	"claude-opus-4-8":            "claude-opus-4-8",          // 官方模型
	"claude-opus-4-7":            "claude-opus-4-7",          // 官方模型
	"claude-opus-4-6-thinking":   "claude-opus-4-6-thinking", // 官方模型
	"claude-opus-4-6":            "claude-opus-4-6-thinking", // 简称映射
	"claude-opus-4-5-thinking":   "claude-opus-4-6-thinking", // 迁移旧模型
	"claude-sonnet-4-6":          "claude-sonnet-4-6",
	"claude-sonnet-4-5":          "claude-sonnet-4-5", // 显式 canonical 选择透传
	"claude-sonnet-4-5-thinking": "claude-sonnet-4-6", // 迁移旧兼容别名
	// Claude 详细版本 ID 映射
	"claude-opus-4-5-20251101":   "claude-opus-4-6-thinking", // 迁移旧模型
	"claude-sonnet-4-5-20250929": "claude-sonnet-4-6",        // 迁移旧模型
	// Claude Haiku → Sonnet（无 Haiku 支持）
	"claude-haiku-4-5":          "claude-sonnet-4-6",
	"claude-haiku-4-5-20251001": "claude-sonnet-4-6",
	// Gemini 2.5 白名单
	"gemini-2.5-flash":               "gemini-2.5-flash",
	"gemini-2.5-flash-image":         "gemini-2.5-flash-image",
	"gemini-2.5-flash-image-preview": "gemini-2.5-flash-image",
	"gemini-2.5-flash-lite":          "gemini-2.5-flash-lite",
	"gemini-2.5-flash-thinking":      "gemini-2.5-flash-thinking",
	"gemini-2.5-pro":                 "gemini-2.5-pro",
	// Gemini 3 白名单
	"gemini-3-flash":    "gemini-3-flash",
	"gemini-3-pro-high": "gemini-3-pro-high",
	"gemini-3-pro-low":  "gemini-3-pro-low",
	// Gemini 3 preview 映射
	"gemini-3-flash-preview": "gemini-3-flash",
	"gemini-3-pro-preview":   "gemini-3-pro-high",
	// Gemini 3.1 白名单
	AntigravityGemini31ProAgentModel: AntigravityGemini31ProAgentModel,
	"gemini-3.1-pro":                 AntigravityGemini31ProAgentModel,
	"gemini-3.1-pro-high":            AntigravityGemini31ProAgentModel,
	"gemini-3.1-pro-low":             "gemini-3.1-pro-low",
	// Gemini 3.1 preview 映射
	"gemini-3.1-pro-preview": AntigravityGemini31ProAgentModel,
	// Gemini 3.1 image 白名单
	"gemini-3.1-flash-image": "gemini-3.1-flash-image",
	// Gemini 3.1 image preview 映射
	"gemini-3.1-flash-image-preview": "gemini-3.1-flash-image",
	// Gemini 3.6 Flash tiered models
	"gemini-3.6-flash":        "gemini-3.6-flash",
	"gemini-3.6-flash-high":   "gemini-3.6-flash-high",
	"gemini-3.6-flash-low":    "gemini-3.6-flash-low",
	"gemini-3.6-flash-medium": "gemini-3.6-flash-medium",
	"gemini-3.6-flash-tiered": "gemini-3.6-flash-tiered",
	// Gemini 3.7 Flash tiered models
	"gemini-3.7-flash":        "gemini-3.7-flash",
	"gemini-3.7-flash-high":   "gemini-3.7-flash-high",
	"gemini-3.7-flash-low":    "gemini-3.7-flash-low",
	"gemini-3.7-flash-medium": "gemini-3.7-flash-medium",
	"gemini-3.7-flash-tiered": "gemini-3.7-flash-tiered",
	// Gemini 3.8 Flash tiered models
	"gemini-3.8-flash":        "gemini-3.8-flash",
	"gemini-3.8-flash-high":   "gemini-3.8-flash-high",
	"gemini-3.8-flash-low":    "gemini-3.8-flash-low",
	"gemini-3.8-flash-medium": "gemini-3.8-flash-medium",
	"gemini-3.8-flash-tiered": "gemini-3.8-flash-tiered",
	// Gemini 3 image 兼容映射（向 3.1 image 迁移）
	"gemini-3-pro-image":         "gemini-3.1-flash-image",
	"gemini-3-pro-image-preview": "gemini-3.1-flash-image",
	// 其他官方模型
	"gpt-oss-120b-medium":    "gpt-oss-120b-medium",
	"tab_flash_lite_preview": "tab_flash_lite_preview",
}

// DefaultBedrockModelMapping 是 AWS Bedrock 平台的默认模型映射
// 将 Anthropic 标准模型名映射到 Bedrock 模型 ID
// 注意：此处的 "us." 前缀仅为默认值，ResolveBedrockModelID 会根据账号配置的
// aws_region 自动调整为匹配的区域前缀（如 eu.、apac.、jp. 等）
var DefaultBedrockModelMapping = map[string]string{
	// Claude Fable
	"claude-fable-5-1": "anthropic.claude-fable-5-1",
	"claude-fable-5":   "anthropic.claude-fable-5",
	// Claude Opus
	"claude-opus-5":            "us.anthropic.claude-opus-5-v1",
	"claude-opus-4-8":          "us.anthropic.claude-opus-4-8-v1",
	"claude-opus-4-7":          "us.anthropic.claude-opus-4-7-v1",
	"claude-opus-4-6-thinking": "us.anthropic.claude-opus-4-6-v1",
	"claude-opus-4-6":          "us.anthropic.claude-opus-4-6-v1",
	"claude-opus-4-5-thinking": "us.anthropic.claude-opus-4-5-20251101-v1:0",
	"claude-opus-4-5-20251101": "us.anthropic.claude-opus-4-5-20251101-v1:0",
	"claude-opus-4-1":          "us.anthropic.claude-opus-4-1-20250805-v1:0",
	"claude-opus-4-20250514":   "us.anthropic.claude-opus-4-20250514-v1:0",
	// Claude Sonnet
	"claude-sonnet-5":            "us.anthropic.claude-sonnet-5-v1",
	"claude-sonnet-4-6-thinking": "us.anthropic.claude-sonnet-4-6",
	"claude-sonnet-4-6":          "us.anthropic.claude-sonnet-4-6",
	"claude-sonnet-4-5":          "us.anthropic.claude-sonnet-4-5-20250929-v1:0",
	"claude-sonnet-4-5-thinking": "us.anthropic.claude-sonnet-4-5-20250929-v1:0",
	"claude-sonnet-4-5-20250929": "us.anthropic.claude-sonnet-4-5-20250929-v1:0",
	"claude-sonnet-4-20250514":   "us.anthropic.claude-sonnet-4-20250514-v1:0",
	// Claude Haiku
	"claude-haiku-4-5":          "us.anthropic.claude-haiku-4-5-20251001-v1:0",
	"claude-haiku-4-5-20251001": "us.anthropic.claude-haiku-4-5-20251001-v1:0",
}
