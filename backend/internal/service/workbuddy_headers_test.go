//go:build unit

package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// workbuddy_headers_test.go WorkBuddy 出站请求头构造的单测。
//
// 【2026-11-01 规格说明】本次账号封禁排查只剔除「官方不发且值恒定」的自造头，
// 并修正若干头值形式。下面几条用例的**期望值与修复前相反**：
//   - X-Machine-ID / X-Session-ID：断言从「必须等于某派生值」翻转为「必须为空」；
//   - X-Product：WorkBuddy → SaaS；X-Auth-Refresh-Source：plugin → workbuddy；
//   - 版本段：5.5.4/2.137.1 → 5.9.3/2.165.0；
//   - Accept-Language：裸单标签 → 浏览器形状（主语言 + q 兜底）；
//   - X-Conversation-ID / X-Conversation-Request-ID：同日两次修正。**终态**为「按会话/
//     轮锚点派生稳定值，会话 ID 带横线 UUID」——中间那一版「每请求随机」已被官方
//     一手源码推翻（翻证见 workbuddy_headers.go 的【翻证记录】），下面相应用例随之翻转；
//   - X-IDE-* / X-Request-ID：默认关，受 usage_identity 控制。
//
// 【刻意保留并有断言】x-codebuddy-request、X-Agent-Purpose、X-Agent-Intent：
// 它们出自官方 app.asar 的 applyGatewayHeaders，不是网关自造；本文件早期曾误删，
// 下面的用例同时钉住「不得再被删」与「不得再被当成剔除项」。
//
// 旧断言把缺陷固化成了契约（同 2026-10 那次「X-Conversation-ID 可缺省」），每条
// 翻转都在注释里写明修复前形态，以便反向护栏能真的失败。

func TestWorkbuddyUAForRealm(t *testing.T) {
	t.Parallel()
	// 版本 2026-12-23 抬到 5.13.1/2.185.0（CN 当前分发包，真机 UA 双证）：
	// 陈旧且全池同一个版本号是静态识别键。
	require.Equal(t, "WorkBuddy/5.13.1 WorkBuddy/5.13.1 CLI/2.185.0", workbuddyUAFor("cn"))
	require.Equal(t, "WorkBuddy/5.13.1 WorkBuddy AI/5.13.1 CLI/2.185.0", workbuddyUAFor("global"))
	require.Equal(t, workbuddyUAFor("cn"), workbuddyUAFor(""), "空 realm 按 CN 处理")
	require.NotContains(t, workbuddyUAFor("cn"), "5.5.4", "不得再送陈旧版本段")
	require.NotContains(t, workbuddyUAFor("cn"), "5.9.3", "不得再送陈旧版本段 5.9.3")
}

func TestWorkbuddyCommonHeadersNoFabricatedIdentity(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 42, Platform: PlatformWorkbuddy}
	creds := WorkbuddyCredentials{UID: "user-abc"}
	req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
	applyWorkbuddyCommonHeaders(req, creds, account, "cn")

	require.Equal(t, "application/json", req.Header.Get("Content-Type"))
	require.Equal(t, "application/json, text/plain, */*", req.Header.Get("Accept"))
	require.Equal(t, "gzip, compress, deflate, br", req.Header.Get("Accept-Encoding"),
		"RPC 链真机四段声明（与官方夹具逐字节一致）")
	// 【2026-12-23 真机对齐】RPC 层（node fetch）真机不发 Origin/Referer/XRW/AL/
	// x-codebuddy-request（chat 专属头由 applyWorkbuddyChatHeaders 补发）。
	require.Empty(t, req.Header.Get("X-Requested-With"), "RPC 层真机不发 X-Requested-With")
	require.Empty(t, req.Header.Get("Origin"), "真机 RPC 层不发 Origin")
	require.Empty(t, req.Header.Get("Referer"), "真机 RPC 层不发 Referer")
	require.Empty(t, req.Header.Get("Accept-Language"), "真机 RPC 层不发 Accept-Language")
	require.Empty(t, req.Header.Get("X-CodeBuddy-Request"), "x-codebuddy-request 仅 chat 携带")
	require.Equal(t, workbuddyUAFor("cn"), req.Header.Get("User-Agent"))
	require.Equal(t, "SaaS", req.Header.Get("X-Product"))
	require.Len(t, req.Header.Get("X-Request-ID"), 32, "X-Request-ID 恒 32 hex 纯随机")
	require.Equal(t, "5.13.1", req.Header.Get("X-Client-Version"))
	require.Equal(t, "windows", req.Header.Get("X-Client-Platform"))
	require.Equal(t, "WorkBuddy", req.Header.Get("X-Client-Product"))

	// 【剔除项】官方不发、且本仓按 uid 派生出永久常量值。
	require.Empty(t, req.Header.Get("X-Machine-ID"),
		"X-Machine-ID 已剔除（修复前是按 uid 派生的永久常量设备号）")
	require.Empty(t, req.Header.Get("X-Session-ID"),
		"X-Session-ID 已剔除（同上，跨重启永不轮换）")
	// 盐串 wb2a: 不得残留在任何出站头值里（wb2a = workbuddy2api 项目名）。
	require.NotContains(t, strings.Join(headerValues(req), "|"), "wb2a",
		"wb2a 盐串不得出现在出站头里")
}

func TestWorkbuddyCommonHeadersAcceptLanguageGlobalShape(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodPost, "https://www.workbuddy.ai/v2/chat/completions", nil)
	applyWorkbuddyCommonHeaders(req, WorkbuddyCredentials{UID: "u"}, &Account{ID: 1, Platform: PlatformWorkbuddy}, "global")
	// 【2026-12-23 真机对齐】RPC 层不发 Accept-Language（真机按操作系统区域，多数请求
	// 根本不带该头；显式送 en-US 反而是与真机不符的指纹）。
	require.Empty(t, req.Header.Get("Accept-Language"), "RPC 层真机不发 Accept-Language")
	// global 的 X-Client-Product 是小写 slug。
	require.Equal(t, "workbuddy-ai", req.Header.Get("X-Client-Product"))
}

// TestWorkbuddyCommonHeadersNotConstantAcrossAccounts 剔除设备头后，跨账号可区分性
// 只剩 X-User-Id（真实 uid）与 Authorization，因此必须确认这两者仍按账号不同。
func TestWorkbuddyCommonHeadersNotConstantAcrossAccounts(t *testing.T) {
	t.Parallel()
	chat := func(uid string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
		applyWorkbuddyChatHeaders(req, WorkbuddyCredentials{AccessToken: "tok-" + uid, UID: uid},
			&Account{ID: 1, Platform: PlatformWorkbuddy}, "cn", workbuddyChatMeta{})
		return req
	}
	a, b := chat("u-a"), chat("u-b")
	require.Equal(t, "u-a", a.Header.Get("X-User-Id"))
	require.Equal(t, "u-b", b.Header.Get("X-User-Id"))
	require.NotEqual(t, a.Header.Get("Authorization"), b.Header.Get("Authorization"))
	require.NotEqual(t, a.Header.Get("X-Conversation-ID"), b.Header.Get("X-Conversation-ID"),
		"两个账号的兜底会话 ID 不得相同")
}

func TestWorkbuddyChatHeadersCN(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 1, Platform: PlatformWorkbuddy}
	creds := WorkbuddyCredentials{
		AccessToken:  "tok-1",
		UID:          "u-1",
		EnterpriseID: "ent-1",
		Domain:       "copilot.tencent.com",
		DeviceToken:  "dev-1",
	}
	req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
	applyWorkbuddyChatHeaders(req, creds, account, "cn", workbuddyChatMeta{ConversationRequestID: "0123456789abcdef0123456789abcdef"})

	// 【2026-12-23 真机对齐】chat 链 Accept 收窄为官方值 application/json（照样收 SSE 流）；
	// chat 是唯一带 XRW / x-codebuddy-request 的业务链（common 层已不再发）。
	require.Equal(t, "application/json", req.Header.Get("Accept"))
	require.Equal(t, "XMLHttpRequest", req.Header.Get("X-Requested-With"))
	require.Equal(t, "1", req.Header.Get("X-CodeBuddy-Request"))
	require.Equal(t, "Bearer tok-1", req.Header.Get("Authorization"))
	require.Equal(t, "u-1", req.Header.Get("X-User-Id"))
	require.Equal(t, "ent-1", req.Header.Get("X-Enterprise-Id"))
	require.Equal(t, "copilot.tencent.com", req.Header.Get("X-Domain"))
	require.Empty(t, req.Header.Get("X-No-Enterprise-Id"))
	require.Empty(t, req.Header.Get("X-No-Department-Info"))

	// X-Product 对齐官方 bundle 值 SaaS（修复前是自造值 "WorkBuddy"）。
	require.Equal(t, "SaaS", req.Header.Get("X-Product"))
	// 官方渠道意图头：保留（本次一度误删）。
	require.Equal(t, "conversation", req.Header.Get("X-Agent-Purpose"),
		"X-Agent-Purpose 是官方头，必须保留")
	require.Equal(t, "craft", req.Header.Get("X-Agent-Intent"),
		"X-Agent-Intent 是官方头，必须保留")
	// 默认（usage_identity=false）不发 X-IDE-* 与 X-Request-ID。
	require.Empty(t, req.Header.Get("X-IDE-Name"), "默认关闭身份声明")
	require.Empty(t, req.Header.Get("X-IDE-Type"), "默认关闭身份声明")
	require.Empty(t, req.Header.Get("X-IDE-Version"), "默认关闭身份声明")
	// 设备风控头来自真实登录抓包，仍「有就用」。
	require.Equal(t, "dev-1", req.Header.Get("X-Device-Token"))
	// 安全红线：chat 请求绝不带 refresh token。
	require.Empty(t, req.Header.Get("X-Refresh-Token"))
	// 三件套与链路族不受开关影响（渠道闸判据）。
	require.NotEmpty(t, req.Header.Get("X-Conversation-ID"))
	require.NotEmpty(t, req.Header.Get("X-Conversation-Request-ID"))
	require.NotEmpty(t, req.Header.Get("X-Conversation-Message-ID"))
	// 【2026-12-23 真机对齐】X-Request-ID 现在是 RPC 层恒发头（真机全链路必带，
	// 32 hex 纯随机），不再受 usage_identity 开关控制。
	require.Len(t, req.Header.Get("X-Request-ID"), 32, "X-Request-ID 为 RPC 层恒发头")
}

func TestWorkbuddyChatHeadersUsageIdentityOn(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 21, Platform: PlatformWorkbuddy}
	creds := WorkbuddyCredentials{AccessToken: "tok", UID: "u-21", UsageIdentity: true}
	req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
	applyWorkbuddyChatHeaders(req, creds, account, "cn", workbuddyChatMeta{})

	require.Equal(t, "WorkBuddy", req.Header.Get("X-IDE-Name"))
	// X-IDE-Type 取官方 bundle 逐字值 WorkBuddy（不取第三方 dsh 插件的 CLI 取舍）。
	require.Equal(t, "WorkBuddy", req.Header.Get("X-IDE-Type"))
	require.Equal(t, workbuddyClientVersion, req.Header.Get("X-IDE-Version"))
	require.NotEmpty(t, req.Header.Get("X-Request-ID"), "开启后用量页才有请求 id 读数")
	require.Equal(t, req.Header.Get("X-Conversation-Message-ID"), req.Header.Get("X-Request-ID"))
	require.Equal(t, "SaaS", req.Header.Get("X-Product"), "X-Product 与开关无关")
}

func TestWorkbuddyChatHeadersCNFallbacks(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 9, Platform: PlatformWorkbuddy}
	req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
	applyWorkbuddyChatHeaders(req, WorkbuddyCredentials{}, account, "cn", workbuddyChatMeta{})

	require.Equal(t, "1", req.Header.Get("X-No-Authorization"))
	require.Equal(t, "1", req.Header.Get("X-No-User-Id"))
	// 【2026-12-23 真机对齐】桌面端个人号 chat 真机不发 X-No-Enterprise-Id /
	// X-No-Department-Info 哨兵（那是 CodeBuddy CLI 的约定）；X-Domain 恒发裸主机名。
	require.Empty(t, req.Header.Get("X-No-Enterprise-Id"), "桌面端形态：只发有值的，不发 CLI 哨兵")
	require.Empty(t, req.Header.Get("X-No-Department-Info"), "桌面端形态：只发有值的，不发 CLI 哨兵")
	require.Equal(t, "www.workbuddy.cn", req.Header.Get("X-Domain"), "X-Domain 恒发裸主机名")
	require.Empty(t, req.Header.Get("Authorization"))
	require.Empty(t, req.Header.Get("X-User-Id"))
	require.Empty(t, req.Header.Get("X-Device-Token"), "无 device token 时不注入该头")
}

func TestWorkbuddyChatHeadersGlobal(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 2, Platform: PlatformWorkbuddy}
	creds := WorkbuddyCredentials{AccessToken: "tok-g", UID: "u-g", EnterpriseID: "ent-should-ignore"}
	req := httptest.NewRequest(http.MethodPost, "https://www.workbuddy.ai/v2/chat/completions", nil)
	applyWorkbuddyChatHeaders(req, creds, account, "global", workbuddyChatMeta{})

	require.Equal(t, workbuddyUAFor("global"), req.Header.Get("User-Agent"))
	// 【2026-12-23 真机对齐】RPC/chat 出站均不发 Origin/Referer/Accept-Language。
	require.Empty(t, req.Header.Get("Origin"))
	require.Empty(t, req.Header.Get("Referer"))
	require.Empty(t, req.Header.Get("Accept-Language"))
	// global：企业/域头只发有值的；X-Domain 缺省回落国际域。
	require.Equal(t, "www.workbuddy.ai", req.Header.Get("X-Domain"))
	// 【2026-12-23 真机对齐】global 不再强制丢弃 enterprise_id（旧行为是写死
	// X-No-Enterprise-Id 哨兵）：只发有值的，与 CN 同口径。
	require.Equal(t, "ent-should-ignore", req.Header.Get("X-Enterprise-Id"))
	require.Empty(t, req.Header.Get("X-No-Enterprise-Id"), "桌面端形态：不发 CLI 哨兵")
}

func TestWorkbuddyConversationHeaderFamily(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 3, Platform: PlatformWorkbuddy}
	creds := WorkbuddyCredentials{AccessToken: "tok", UID: "u-3"}
	convReqID := strings.Repeat("ab", 16) // 32 hex
	req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
	applyWorkbuddyChatHeaders(req, creds, account, "cn", workbuddyChatMeta{
		ConversationID:        "conv-1",
		ConversationRequestID: convReqID,
		TraceID:               "trace-inbound",
	})

	require.Equal(t, "conv-1", req.Header.Get("X-Conversation-ID"))
	require.Equal(t, convReqID, req.Header.Get("X-Conversation-Request-ID"))
	require.Equal(t, convReqID, req.Header.Get("X-Root-Request-ID"))
	require.Equal(t, "trace-inbound", req.Header.Get("X-Trace-ID"))

	messageID := req.Header.Get("X-Conversation-Message-ID")
	require.True(t, workbuddyValidTraceID(messageID), "message ID 必须是 32 hex")
	// 【2026-12-23 真机对齐】X-Request-ID 为 RPC 层恒发头，与 usage_identity 无关。
	require.Len(t, req.Header.Get("X-Request-ID"), 32, "X-Request-ID 为 RPC 层恒发头")
	require.Equal(t, convReqID, req.Header.Get("X-B3-TraceId"))
	require.Equal(t, messageID[:16], req.Header.Get("X-B3-SpanId"))
	require.Equal(t, "1", req.Header.Get("X-B3-Sampled"))
}

func TestWorkbuddyConversationHeaderFamilyInvalidTraceFallback(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 4, Platform: PlatformWorkbuddy}
	creds := WorkbuddyCredentials{AccessToken: "tok", UID: "u-4"}
	req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
	// 非法 B3 TraceId（含横线/超长）→ 回落 messageID（恒 32 hex）。
	applyWorkbuddyChatHeaders(req, creds, account, "cn", workbuddyChatMeta{
		ConversationRequestID: "not-a-hex-trace-id",
	})
	messageID := req.Header.Get("X-Conversation-Message-ID")
	require.Equal(t, messageID, req.Header.Get("X-B3-TraceId"))
	// X-Conversation-ID 无来源 → 仍恒发（国际版渠道校验按存在性拦截，缺头即 400/11128）。
	convID := req.Header.Get("X-Conversation-ID")
	require.NotEmpty(t, convID, "X-Conversation-ID 必须恒发")
	require.Equal(t, 36, len(convID), "兜底会话 ID 必须是带横线 UUID（不是 32 hex）")
	require.Equal(t, "not-a-hex-trace-id", req.Header.Get("X-Trace-ID"))
}

func TestResolveWorkbuddyChatMeta(t *testing.T) {
	t.Parallel()
	// 入站头透传优先。
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("X-Conversation-Request-ID", "inbound-conv-req")
	c.Request.Header.Set("X-Trace-ID", "inbound-trace")
	c.Request.Header.Set("X-Conversation-ID", "inbound-conv")
	meta := resolveWorkbuddyChatMeta(c, nil, []byte(`{"conversationId":"body-conv"}`))
	require.Equal(t, "inbound-conv-req", meta.ConversationRequestID)
	require.Equal(t, "inbound-trace", meta.TraceID)
	require.Equal(t, "inbound-conv", meta.ConversationID)

	// 无入站头 → 生成 32 hex 聚合主键；conversationID 从 body 提取。
	rec2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(rec2)
	c2.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta2 := resolveWorkbuddyChatMeta(c2, nil, []byte(`{"conversationId":"body-conv"}`))
	require.True(t, workbuddyValidTraceID(meta2.ConversationRequestID), "生成的聚合主键必须是 32 hex")
	require.Equal(t, "body-conv", meta2.ConversationID)
	require.Empty(t, meta2.TraceID)

	// 无 gin 上下文也不 panic；无 body 会话字段时留空由注入层随机兜底。
	meta3 := resolveWorkbuddyChatMeta(nil, nil, nil)
	require.True(t, workbuddyValidTraceID(meta3.ConversationRequestID),
		"无锚点时轮级 ID 回落每请求随机 32 hex")
	require.Len(t, meta3.ConversationID, 36,
		"无锚点时会话 ID 也能拿到带横线 UUID 兜底（恒发，不缺头）")
}

// TestResolveWorkbuddyChatMetaConversationIDFromBodyOnly body 带显式会话标识时透传原值。
func TestResolveWorkbuddyChatMetaConversationIDFromBodyOnly(t *testing.T) {
	t.Parallel()
	rec, _ := gin.CreateTestContext(httptest.NewRecorder())
	rec.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	body := []byte(`{"model":"gpt-6-astra","conversation_id":"client-conv","messages":[{"role":"user","content":"hello there"}]}`)
	require.Equal(t, "client-conv", resolveWorkbuddyChatMeta(rec, nil, body).ConversationID)
}

// TestWorkbuddyConversationIDStableAcrossTurns 官方语义：X-Conversation-ID 是会话级
// 身份，同一个聊天窗口内跨轮**必须复用**同一个值。
//
// 【本用例是 2026-11-01 第二次修正的翻转项】上一版它叫
// TestWorkbuddyConversationIDNotDerivedFromContent，断言两轮**不得**相等 —— 那是把
// 我当时错误的结论（引自第三方网关架构受限下的取舍）固化成了契约。
//
// 现行一手依据（官方 npm 包 @tencent-ai/codebuddy-code@2.179.1 的
// dist-server/codebuddy.js）：buildConversationHeaders(i) 逐字为
// [CONVERSATION_ID_HEADER]: i.id —— i.id 是 session 对象的持久字段（可 resume），
// 不是每请求现生成；而 messageId 才是 uuidv7().replace(/-/g,"")。
// 独立印证：sub2api PR #4684（读同一官方包）、9router #4946（350 条实测拓包）。
//
// 反向护栏（注入旧缺陷时本用例必须 FAIL）：把会话 ID 改回每请求随机 32 hex。
func TestWorkbuddyConversationIDStableAcrossTurns(t *testing.T) {
	t.Parallel()
	rec, _ := gin.CreateTestContext(httptest.NewRecorder())
	rec.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	acct := &Account{ID: 31, Platform: PlatformWorkbuddy}
	first := []byte(`{"model":"gpt-6-astra","messages":[{"role":"user","content":"hello there"}]}`)
	followUp := []byte(`{"model":"gpt-6-astra","messages":[{"role":"user","content":"hello there"},{"role":"assistant","content":"hi"},{"role":"user","content":"and then?"}]}`)

	cidOf := func(body []byte) string {
		req := httptest.NewRequest(http.MethodPost, "https://www.workbuddy.ai/v2/chat/completions", nil)
		applyWorkbuddyChatHeaders(req, WorkbuddyCredentials{AccessToken: "t", UID: "u-intl"},
			acct, "global", resolveWorkbuddyChatMeta(rec, acct, body))
		return req.Header.Get("X-Conversation-ID")
	}

	id1, id2 := cidOf(first), cidOf(followUp)
	require.Equal(t, id1, id2, "同一会话的后续轮次必须复用同一会话 ID（官方 session.id 语义）")
	// 形态：带横线 UUID（对齐官方 session.id；实测 main 对话为 v4 形态）。
	require.Len(t, id1, 36, "会话 ID 必须是标准 36 字符 UUID")
	require.Equal(t, 4, strings.Count(id1, "-"), "会话 ID 必须带 4 个连字符（不得去横线）")
	require.False(t, workbuddyValidTraceID(id1), "会话 ID 不再是 32 hex 形态（旧断言已翻转）")

	// 不同首句 = 不同会话，必须换值。
	other := []byte(`{"model":"gpt-6-astra","messages":[{"role":"user","content":"completely different"}]}`)
	require.NotEqual(t, id1, cidOf(other), "不同会话不得共用同一个 cid")
}

// TestWorkbuddyConversationIDAccountScoped 派生必须含账号维度：换号 failover 不得
// 把同一个 cid 换个 Authorization 继续发（magpie：one conversation or turn never
// shows up under two X-User-Ids）。本用例是「稳定但丌串号」两面口径的隔离那一面。
func TestWorkbuddyConversationIDAccountScoped(t *testing.T) {
	t.Parallel()
	rec, _ := gin.CreateTestContext(httptest.NewRecorder())
	rec.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	body := []byte(`{"model":"glm","messages":[{"role":"user","content":"same prompt"}]}`)

	cidOf := func(accountID int64) string {
		acct := &Account{ID: accountID, Platform: PlatformWorkbuddy}
		req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
		applyWorkbuddyChatHeaders(req, WorkbuddyCredentials{AccessToken: "t"},
			acct, "cn", resolveWorkbuddyChatMeta(rec, acct, body))
		return req.Header.Get("X-Conversation-ID")
	}
	require.NotEqual(t, cidOf(7), cidOf(8), "同一段对话在不同账号上不得发同一个会话 ID")
}

// TestWorkbuddyRequestIDStableWithinTurn 轮级 ID：一轮（一次 user send）内多步必须
// 复用同一值，用户说下一句才换。上游**按 X-Conversation-Request-ID 统计一次用户发送**
// （magpie 一手注释），每请求现生成会把一轮 tool 循环放大成 N 次计数。
func TestWorkbuddyRequestIDStableWithinTurn(t *testing.T) {
	t.Parallel()
	rec, _ := gin.CreateTestContext(httptest.NewRecorder())
	rec.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	acct := &Account{ID: 31, Platform: PlatformWorkbuddy}

	idsOf := func(body string) (string, string) {
		req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/chat/completions", nil)
		meta := resolveWorkbuddyChatMeta(rec, acct, []byte(body))
		applyWorkbuddyChatHeaders(req, WorkbuddyCredentials{AccessToken: "t"}, acct, "cn", meta)
		return req.Header.Get("X-Conversation-Request-ID"), req.Header.Get("X-Conversation-Message-ID")
	}

	// 第一轮，以及该轮的 tool 回传（末条用户发言不变）。
	turn1a, msg1a := idsOf(`{"messages":[{"role":"user","content":"do X"}]}`)
	turn1b, msg1b := idsOf(`{"messages":[{"role":"user","content":"do X"},{"role":"assistant","content":"calling"},{"role":"tool","tool_call_id":"1","content":"result"}]}`)
	require.Equal(t, turn1a, turn1b, "一轮内（含 tool 回传）必须复用同一轮级 ID")
	require.NotEqual(t, msg1a, msg1b, "消息级 ID 必须每请求新生成")
	require.True(t, workbuddyValidTraceID(turn1a), "轮级 ID 必须是 32 位无横线 hex（官方文档强制）")

	// 用户说下一句 ⇒ 轮级 ID 必须换。
	turn2, _ := idsOf(`{"messages":[{"role":"user","content":"do X"},{"role":"assistant","content":"done"},{"role":"user","content":"now do Y"}]}`)
	require.NotEqual(t, turn1a, turn2, "新的 user send 必须用新的轮级 ID")
}

// TestWorkbuddyTurnAnchorIgnoresToolResult 轮锚点不得取到工具回传。
// Anthropic 形态下 tool_result 也走 role=user；若拿它做锚点，一轮内每次回传都会
// 造出新轮级 ID（等于把本修正想修的问题又引回来）。
func TestWorkbuddyTurnAnchorIgnoresToolResult(t *testing.T) {
	t.Parallel()
	pureToolResult := []byte(`{"messages":[{"role":"user","content":"go"},{"role":"assistant","content":"c"},{"role":"user","content":[{"type":"tool_result","tool_use_id":"1","content":"ok"}]}]}`)
	require.Equal(t, "go", workbuddyLastUserText(pureToolResult),
		"纯 tool_result 不是用户发言，锚点应回退到上一条真实用户发言")

	moreTool := []byte(`{"messages":[{"role":"user","content":"go"},{"role":"assistant","content":"c"},{"role":"user","content":[{"type":"tool_result","tool_use_id":"2","content":"ok2"}]}]}`)
	require.Equal(t, workbuddyLastUserText(pureToolResult), workbuddyLastUserText(moreTool),
		"同一次发送的不同工具回传不得改变轮锚点")

	// tool_result + 用户附言 ⇒ 取用户文字。
	mixed := []byte(`{"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"1"},{"type":"text","text":"extra note"}]}]}`)
	require.Equal(t, "extra note", workbuddyLastUserText(mixed))

	require.Equal(t, "", workbuddyLastUserText([]byte(`{"messages":[{"role":"tool","content":"x"}]}`)))
}

// TestWorkbuddyFirstUserText 内容提取边界（现仅供诊断，不得再用作身份值）。
func TestWorkbuddyFirstUserText(t *testing.T) {
	t.Parallel()
	require.Equal(t, "hi",
		workbuddyFirstUserText([]byte(`{"messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"}]}`)))
	require.Equal(t, "ab",
		workbuddyFirstUserText([]byte(`{"messages":[{"role":"user","content":[{"type":"text","text":"a"},{"type":"image_url","image_url":{"url":"x"}},{"type":"text","text":"b"}]}]}`)))
	require.Equal(t, "", workbuddyFirstUserText([]byte(`{"messages":[{"role":"system","content":"s"}]}`)))
	require.Equal(t, "", workbuddyFirstUserText(nil))
	require.Equal(t, "", workbuddyFirstUserText([]byte(`not json`)))
}

// TestWorkbuddyConversationHeadersNeverDropsID 直接构造 meta（绕过 resolve）时
// 头族注入层仍兜底，防止未来新增调用点又把头丢掉——11128 那次故障的确切形态。
func TestWorkbuddyConversationHeadersNeverDropsID(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 11, Platform: PlatformWorkbuddy}
	req := httptest.NewRequest(http.MethodPost, "https://www.workbuddy.ai/v2/chat/completions", nil)
	applyWorkbuddyChatHeaders(req, WorkbuddyCredentials{AccessToken: "t", UID: "u-11"}, account, "global", workbuddyChatMeta{})

	convID := req.Header.Get("X-Conversation-ID")
	require.NotEmpty(t, convID, "即使 meta 绕过 resolve 构造，三件套也不得缺项")
	require.NotEmpty(t, req.Header.Get("X-Conversation-Request-ID"))
	require.NotEmpty(t, req.Header.Get("X-Conversation-Message-ID"))
	require.Equal(t, 36, len(convID), "会话 ID 兜底形态：带横线 UUID（对齐官方 session.id）")
}

// TestWorkbuddyConversationIDFallbackNotConstant 无锚点时的兜底不得串起整个账号池。
//
// 为什么单独一条：曾出现过兜底值是 sha256("|") 编译期常量 —— 一旦触发，所有账号
// 发出同一个 X-Conversation-ID。只断言 NotEmpty 的用例对这种缺陷全绿（假绿），故必须
// 直接断言「多次独立兜底彼此不同」。
//
// 【与稳定化的关系】本用例走的是「空 meta 直接注入」（绕过 resolve、无会话锚点）；
// 有锚点时应当稳定复用，那由 TestWorkbuddyConversationIDStableAcrossTurns 钉住。
// 两者不矛盾：有会话才复用，没会话就宁可每请求新随机。
func TestWorkbuddyConversationIDFallbackNotConstant(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 12, Platform: PlatformWorkbuddy}
	seen := make(map[string]struct{}, 8)
	for i := 0; i < 8; i++ {
		req := httptest.NewRequest(http.MethodPost, "https://www.workbuddy.ai/v2/chat/completions", nil)
		applyWorkbuddyChatHeaders(req, WorkbuddyCredentials{AccessToken: "t"}, account, "global", workbuddyChatMeta{})
		cid := req.Header.Get("X-Conversation-ID")
		require.NotEmpty(t, cid)
		require.Equal(t, 36, len(cid), "兜底值必须是带横线 UUID，不是 32 hex")
		seen[cid] = struct{}{}
	}
	require.Len(t, seen, 8, "8 次独立兜底必须得到 8 个不同 ID（跨请求/跨账号隔离）")
	require.NotEqual(t, workbuddyStableConversationID(0, "", ""), workbuddyStableConversationID(0, "", ""),
		"无锚点分支不得退化成常量串（旧形态：sha256 空盐编译期常量）")
}

func TestWorkbuddyResolveConversationID(t *testing.T) {
	t.Parallel()
	require.Equal(t, "c1", workbuddyResolveConversationID([]byte(`{"conversation_id":"c1"}`)))
	require.Equal(t, "c2", workbuddyResolveConversationID([]byte(`{"conversationId":"c2"}`)))
	require.Equal(t, "c3", workbuddyResolveConversationID([]byte(`{"metadata":{"conversation_id":"c3"},"conversationId":"c4"}`)))
	require.Equal(t, "c5", workbuddyResolveConversationID([]byte(`{"metadata":{"conversationId":"c5"}}`)))
	require.Equal(t, "", workbuddyResolveConversationID([]byte(`{"model":"glm"}`)))
	require.Equal(t, "", workbuddyResolveConversationID(nil))
	require.Equal(t, "", workbuddyResolveConversationID([]byte(`not json`)))
}

func TestWorkbuddyRefreshHeaders(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 5, Platform: PlatformWorkbuddy}
	creds := WorkbuddyCredentials{RefreshToken: "rt-1", UID: "u-5", EnterpriseID: "ent-5"}
	req := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/plugin/auth/token/refresh", nil)
	applyWorkbuddyRefreshHeaders(req, creds, account, "cn")

	require.Equal(t, "rt-1", req.Header.Get("X-Refresh-Token"))
	// 【2026-12-23 真机翻证】X-Auth-Refresh-Source 官方客户端逐字为 "plugin"
	// （workbuddy2api-panel 按 5.9.3 真机 idx 556 抓包对齐）；此前送 "workbuddy"
	// 是推理产物，与真机不符。
	require.Equal(t, "plugin", req.Header.Get("X-Auth-Refresh-Source"))
	require.Equal(t, "ent-5", req.Header.Get("X-Enterprise-Id"))
	require.Equal(t, workbuddyUAFor("cn"), req.Header.Get("User-Agent"))
	// 【2026-12-23 真机对齐】refresh 真机不发 x-codebuddy-request（仅 chat 携带）；
	// 但双发票：Authorization: Bearer <旧AT> 与 X-Refresh-Token 并存，且带
	// X-User-Id / X-Domain / X-Request-ID。
	require.Empty(t, req.Header.Get("X-CodeBuddy-Request"), "refresh 真机不发 x-codebuddy-request")
	require.Empty(t, req.Header.Get("Authorization"), "无 access_token 时不发 Authorization")
	require.Equal(t, "u-5", req.Header.Get("X-User-Id"))
	require.Equal(t, "www.workbuddy.cn", req.Header.Get("X-Domain"))
	require.Len(t, req.Header.Get("X-Request-ID"), 32)
	// 带 access_token 时双发。
	req2 := httptest.NewRequest(http.MethodPost, "https://copilot.tencent.com/v2/plugin/auth/token/refresh", nil)
	applyWorkbuddyRefreshHeaders(req2, WorkbuddyCredentials{RefreshToken: "rt-2", AccessToken: "at-2", UID: "u-5"}, account, "cn")
	require.Equal(t, "Bearer at-2", req2.Header.Get("Authorization"))
	require.Equal(t, "rt-2", req2.Header.Get("X-Refresh-Token"))
}

// TestWorkbuddyBillingHeaders 断言 billing 域头族（真机 2026-10-20 双版本抓包 +
// workbuddy2api BillingHeaders 对齐）：UA 为 axios 默认串、带 AT/UID、
// 企业头只发有值的、X-Domain 恒发裸主机名、绝不携带 X-Refresh-Token。
func TestWorkbuddyBillingHeaders(t *testing.T) {
	t.Parallel()
	account := &Account{ID: 5, Platform: PlatformWorkbuddy}
	creds := WorkbuddyCredentials{
		AccessToken:  "at-5",
		RefreshToken: "rt-5",
		UID:          "u-5",
		EnterpriseID: "ent-5",
	}
	req := httptest.NewRequest(http.MethodPost, "https://www.codebuddy.cn/v2/billing/meter/get-user-resource", nil)
	applyWorkbuddyBillingHeaders(req, creds, account, "cn")

	require.Equal(t, "axios/1.16.1", req.Header.Get("User-Agent"), "billing 层真机 UA")
	require.Equal(t, "Bearer at-5", req.Header.Get("Authorization"))
	require.Equal(t, "u-5", req.Header.Get("X-User-Id"))
	require.Equal(t, "ent-5", req.Header.Get("X-Enterprise-Id"))
	require.Equal(t, "ent-5", req.Header.Get("X-Tenant-Id"))
	require.Equal(t, "www.workbuddy.cn", req.Header.Get("X-Domain"))
	require.Empty(t, req.Header.Get("X-Refresh-Token"), "billing 域绝不携带 refresh token")
	require.Empty(t, req.Header.Get("Origin"), "真机 billing 层不发 Origin")
	require.Empty(t, req.Header.Get("Referer"), "真机 billing 层不发 Referer")
	require.Empty(t, req.Header.Get("X-Requested-With"), "billing 真机不发 XRW")

	// 个人号（无企业）：不发 X-Enterprise-Id / X-Tenant-Id，也不发 CLI 哨兵。
	req2 := httptest.NewRequest(http.MethodGet, "https://www.codebuddy.cn/v2/billing/sign_in/query", nil)
	applyWorkbuddyBillingHeaders(req2, WorkbuddyCredentials{AccessToken: "at-5", UID: "u-5"}, account, "cn")
	require.Empty(t, req2.Header.Get("X-Enterprise-Id"))
	require.Empty(t, req2.Header.Get("X-Tenant-Id"))
	require.Empty(t, req2.Header.Get("X-No-Enterprise-Id"), "桌面端形态：不发 CLI 哨兵")
	require.Equal(t, "www.workbuddy.cn", req2.Header.Get("X-Domain"))
}

func TestWorkbuddyNewMessageIDShape(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for i := 0; i < 16; i++ {
		id := workbuddyNewMessageID()
		require.True(t, workbuddyValidTraceID(id), "32 hex 形态")
		require.False(t, seen[id], "不重复")
		seen[id] = true
	}
	require.False(t, workbuddyValidTraceID("short"))
	require.False(t, workbuddyValidTraceID(strings.Repeat("z", 32)))
}

// TestWorkbuddyCredentialsIdentityFlags 两个账号级开关的读取宽容性。
// 关键边界：JSON 原生 bool 必须能读到（GetCredential 会把 bool 归到 default 返回空串），
// 否则前端写 true 也等于没开。
func TestWorkbuddyCredentialsIdentityFlags(t *testing.T) {
	t.Parallel()
	build := func(creds map[string]any) *Account {
		return &Account{ID: 1, Platform: PlatformWorkbuddy, Type: AccountTypeAPIKey, Credentials: creds}
	}
	require.False(t, build(map[string]any{}).GetWorkbuddyCredentials().UsageIdentity, "未设置即默认关")
	require.False(t, build(map[string]any{}).GetWorkbuddyCredentials().SanitizeFingerprints, "未设置即默认关")

	require.True(t, build(map[string]any{"usage_identity": true}).GetWorkbuddyCredentials().UsageIdentity,
		"JSON 原生 bool 必须生效")
	require.True(t, build(map[string]any{"usageIdentity": true}).GetWorkbuddyCredentials().UsageIdentity,
		"camelCase 别名（粘贴上游配置）必须生效")
	require.True(t, build(map[string]any{"usage_identity": "true"}).GetWorkbuddyCredentials().UsageIdentity,
		"字符串形态必须生效")
	require.False(t, build(map[string]any{"usage_identity": "false"}).GetWorkbuddyCredentials().UsageIdentity)

	require.True(t, build(map[string]any{"sanitize_fingerprints": true}).GetWorkbuddyCredentials().SanitizeFingerprints)
	require.True(t, build(map[string]any{"sanitizeFingerprints": "1"}).GetWorkbuddyCredentials().SanitizeFingerprints)
	// 两键互不干扰。
	only := build(map[string]any{"sanitize_fingerprints": true}).GetWorkbuddyCredentials()
	require.True(t, only.SanitizeFingerprints)
	require.False(t, only.UsageIdentity)
}

// headerValues 收集请求头全部值（用于跨头扫描盐串，不含 Authorization 之外的筛选）。
func headerValues(req *http.Request) []string {
	out := make([]string, 0, len(req.Header))
	for _, vals := range req.Header {
		out = append(out, vals...)
	}
	return out
}
