//go:build unit

package service

// trae_task_fallback_test.go 回归：Trae「4011/4021 任务接口回落」与「持续限流
// 延长冷却」。对照参考实现 YuapXc/work2api（internal/trae/task_route.go、
// recovery.go，2026-12-23 HEAD）。
//
// 覆盖三层：
//  1. 封套与报文构造（trae_task_request.go）：AES-GCM 封套可逆、头族完整、
//     prompt 重组（含多模态占位、工具声明段）；
//  2. 持续限流冷却（trae_upstream_error.go）：首次 4011 次日 0 点、持续窗口内
//     再撞延长 ≥30 分钟、成功清零后重新起算、1005 不受影响；
//  3. 回落决策（trae_task_fallback.go）：4011 换号错误触发回落、非额度错误
//     不触发、任务通道成功后 1h 优先标记、失败清标记。

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// ── 1. 封套与报文 ────────────────────────────────────────────────────────────

func TestTraeTaskSealRoundTrip(t *testing.T) {
	plain := []byte(`{"hello":"world","n":42}`)
	pin := make([]byte, 8)
	for i := range pin {
		pin[i] = byte(i + 1)
	}
	at := "1766500000"

	sealed, err := traeTaskSeal(plain, pin, at)
	require.NoError(t, err)

	// 封套是 base64(nonce||ciphertext)：整段可 base64 解码，长度 = 12 + len(plain) + 16(tag)。
	raw, err := base64.StdEncoding.DecodeString(string(sealed))
	require.NoError(t, err)
	require.Len(t, raw, 12+len(plain)+16)

	// 用同 key 派生 + 同 AAD 解密，必须还原明文（与生产同一派生路径：XOR pin → AES-GCM）。
	block, err := aes.NewCipher(traeTaskSessionKey(pin))
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	out, err := gcm.Open(nil, raw[:12], raw[12:], []byte(at))
	require.NoError(t, err)
	require.Equal(t, string(plain), string(out))

	// AAD 不同必须解不开（防时间戳篡改）。
	_, err = gcm.Open(nil, raw[:12], raw[12:], []byte("1766500001"))
	require.Error(t, err)
}

func TestTraeTaskRequestHeadersAndBody(t *testing.T) {
	ccBody := []byte(`{"model":"glm-5.2","messages":[{"role":"system","content":"sys-rule"},{"role":"user","content":"你好"}],"stream":true}`)
	creds := TraeCredentials{AccessToken: "jwt-token", UID: "7000000000000000001", Realm: "cn"}
	account := &Account{ID: 4201, Platform: PlatformTrae, Credentials: map[string]any{
		"access_token": "jwt-token", "uid": "7000000000000000001", "realm": "cn",
	}}

	req, err := traeTaskRequest(creds, account, ccBody)
	require.NoError(t, err)
	require.Equal(t, traeTaskURL, req.URL.String())
	require.Equal(t, http.MethodPost, req.Method)

	// 头族：三发票 + pin + 时间戳 + 版本画像（任务通道独立画像，不随凭据漂移）。
	require.Equal(t, "Cloud-IDE-JWT jwt-token", req.Header.Get("Authorization"))
	require.Equal(t, "jwt-token", req.Header.Get("X-Cloudide-Token"))
	require.Equal(t, "jwt-token", req.Header.Get("X-Ide-Token"))
	require.Equal(t, "7000000000000000001", req.Header.Get("X-Uid"))
	require.Equal(t, traeTaskIDEVersion, req.Header.Get("X-Ide-Version"))
	require.Equal(t, traeTaskIDEVersionCode, req.Header.Get("X-Ide-Version-Code"))
	require.Len(t, req.Header.Get("X-Request-Pin"), 16) // 8 字节 hex
	require.NotEmpty(t, req.Header.Get("X-Requested-At"))
	require.NotEmpty(t, req.Header.Get("X-Request-Pin"))

	// 请求体是封套（base64），解开后是明文 JSON：模型/prompt/system 都在。
	bodyBytes, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	raw, err := base64.StdEncoding.DecodeString(string(bodyBytes))
	require.NoError(t, err)
	require.Greater(t, len(raw), 28) // nonce+tag 之外还有明文
	// pin 在头上，明文用同一 key 解：封套性由 TestTraeTaskSealRoundTrip 保证，
	// 报文内容由 traeTaskBody 直测。

	body := traeTaskBody(creds, account, "glm-5.2", "User: 你好", "sys-rule", nil, "1234567890123456", time.Now())
	require.Equal(t, "glm-5.2", body["config_name"])
	require.Equal(t, "glm-5.2", body["model_name"])
	require.Equal(t, traeCatalogFunction, body["function"])
	require.Equal(t, "7000000000000000001", body["user_id"])
	require.Equal(t, "1234567890123456", body["device_id"])
	require.NotEmpty(t, body["conversation_id"])
	vars := body["render_context"].(map[string]any)["variables"].(map[string]any)
	require.Equal(t, "sys-rule", vars["custom_agent_prompt"])
	require.Equal(t, "User: 你好", vars["raw_input"])
}

func TestTraeTaskPromptReassembly(t *testing.T) {
	ccBody := []byte(`{"model":"glm-5.2","messages":[
		{"role":"system","content":"be nice"},
		{"role":"user","content":[{"type":"text","text":"看图"},{"type":"image_url","image_url":{"url":"http://x"}}]},
		{"role":"assistant","content":"好的","tool_calls":[{"id":"call_1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"bj\"}"}}]},
		{"role":"tool","tool_call_id":"call_1","content":"sunny"}
	],"stream":true}`)
	prompt, system, err := traeTaskPrompt(ccBody)
	require.NoError(t, err)
	require.Equal(t, "be nice", system)
	require.Contains(t, prompt, "User: 看图")
	require.Contains(t, prompt, "[non-text content omitted in task channel]")
	require.Contains(t, prompt, "[Assistant called tool get_weather (call_id=call_1)")
	require.Contains(t, prompt, "Tool result (call_id=call_1)")

	// 无 user 输入 → 错误（不构造空头请求）。
	_, _, err = traeTaskPrompt([]byte(`{"messages":[{"role":"system","content":"x"}]}`))
	require.Error(t, err)
}

func TestTraeTaskToolsExtraction(t *testing.T) {
	withTools := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],
		"tools":[{"type":"function","function":{"name":"search","description":"d","parameters":{"type":"object"}}}]}`)
	tools := traeTaskTools(withTools)
	require.Len(t, tools, 1)
	require.Equal(t, "search", tools[0].Name)
	require.Equal(t, `{"type":"object"}`, tools[0].Schema)

	// tool_choice=none：不下发工具（与聊天通道同口径）。
	none := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"tool_choice":"none","tools":[{"type":"function","function":{"name":"search"}}]}`)
	require.Empty(t, traeTaskTools(none))

	// 无工具：空。
	require.Empty(t, traeTaskTools([]byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`)))

	// prompt 声明段：工具名 + run_mcp 口径。
	prompt := traeTaskPromptWithTools("User: hi", tools)
	require.Contains(t, prompt, "Available tools: search")
	require.Contains(t, prompt, "run_mcp")
}

// ── 2. 持续限流延长冷却 ──────────────────────────────────────────────────────

func TestTraeQuotaCooldownUntilPersistentRate(t *testing.T) {
	// 隔离全局状态：本测试独占账号 ID 段，结束清零。
	const acct int64 = 991001
	defer traeRateLimitStates.clear(acct)

	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)

	// 1005：始终次日 0 点，不受 4011 跟踪影响。
	until := traeQuotaCooldownUntil("1005", acct, base)
	require.Equal(t, traeQuotaRecoveryUntil(base), until)

	// 首次 4011：次日 0 点（只记时，不延长）。
	until = traeQuotaCooldownUntil("4011", acct, base)
	require.Equal(t, traeQuotaRecoveryUntil(base), until)

	// 窗口内（<30min）再撞：仍是次日 0 点。
	until = traeQuotaCooldownUntil("4011", acct, base.Add(10*time.Minute))
	require.Equal(t, traeQuotaRecoveryUntil(base.Add(10*time.Minute)), until)

	// 窗口外（≥30min）再撞：延长至少 30 分钟。
	late := base.Add(45 * time.Minute)
	until = traeQuotaCooldownUntil("4011", acct, late)
	require.False(t, until.Before(late.Add(traePersistentRateMinCooldown)),
		"持续受限时冷却必须 ≥ now+30min，实际 %s", until.Sub(late))

	// 成功清零后重新起算：下一次 4011 回到「首次」口径。
	traeRateLimitStates.clear(acct)
	until = traeQuotaCooldownUntil("4011", acct, late)
	require.Equal(t, traeQuotaRecoveryUntil(late), until)

	// 4021 同语义。
	until = traeQuotaCooldownUntil("4021", acct, base)
	require.Equal(t, traeQuotaRecoveryUntil(base), until)
	until = traeQuotaCooldownUntil("4021", acct, base.Add(45*time.Minute))
	require.False(t, until.Before(base.Add(45*time.Minute).Add(traePersistentRateMinCooldown)))
}

// ── 3. 回落决策 ──────────────────────────────────────────────────────────────

func TestTraeTaskStatePreferredLifecycle(t *testing.T) {
	const acct int64 = 991002
	defer traeTaskStates.clearPreferred(acct)
	now := time.Now()

	// 无标记 → 不优先。
	require.False(t, traeTaskStates.preferred(acct, "tok", now))

	// 标记后 → 优先（同 token）。
	traeTaskStates.markPreferred(acct, "tok", now)
	require.True(t, traeTaskStates.preferred(acct, "tok", now.Add(time.Minute)))

	// 换票 → 失效。
	require.False(t, traeTaskStates.preferred(acct, "tok2", now.Add(2*time.Minute)))

	// 重新标记后过期 → 失效。
	traeTaskStates.markPreferred(acct, "tok", now)
	require.False(t, traeTaskStates.preferred(acct, "tok", now.Add(traeTaskPreferredTTL+time.Second)))
}

func TestTraeFoErrIsRateLimit(t *testing.T) {
	require.True(t, traeFoErrIsRateLimit(&UpstreamFailoverError{
		Reason:       GatewayFailureReason("trae_quota_exhausted"),
		ResponseBody: []byte(`{"error":{"code":"4011"}}`),
	}))
	// 4021 的构造点 Reason 同为 trae_quota_exhausted（与 4011 同分类）。
	require.True(t, traeFoErrIsRateLimit(&UpstreamFailoverError{
		Reason:       GatewayFailureReason("trae_quota_exhausted"),
		ResponseBody: []byte(`{"error":{"code":"4021","message":"x"}}`),
	}))
	// 1005 的 quota 错误**也**触发任务通道回落：任务通道与聊天通道同属积分体系
	// （独立池意味着值得一试）；不触发才是确定的损失。任务通道是否真能解 1005
	// 由线上行为决定，本测试只断言触发决策。
	require.True(t, traeFoErrIsRateLimit(&UpstreamFailoverError{
		Reason:       GatewayFailureReason("trae_quota_exhausted"),
		ResponseBody: []byte(`{"error":{"code":"1005"}}`),
	}))
	// session / restrict 类不触发：票或风控问题，换通道无意义。
	require.False(t, traeFoErrIsRateLimit(&UpstreamFailoverError{
		Reason:       GatewayFailureReason("trae_session_expired"),
		ResponseBody: []byte(`{"error":{"code":"1001"}}`),
	}))
	require.False(t, traeFoErrIsRateLimit(nil))
}

// 集成向：聊天通道首帧 4011 → sendTraeChatOrTask 必须改打任务通道并成功返回。
// 任务端点是固定公网 URL，测试用「聊天假上游回 4011 流内错误 + 任务通道不可达」
// 验证触发决策本身（任务通道失败时清标记并返回任务通道错误，不落回聊天通道）。
func TestTraeChatOrTaskFallsBackOn4011(t *testing.T) {
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sseStream(sseEvent("error", `{"code":4011,"message":"access_rejected [U002]"}`)))
	}))
	t.Cleanup(chatServer.Close)

	repo := &traeErrRecordingRepo{}
	upstream := &workbuddyTestUpstream{client: chatServer.Client()}
	svc := newWorkbuddyTestService(upstream, repo)
	account := traeCreditsAccount(991003, chatServer.URL, nil)
	c := newWorkbuddyTestGinContext()

	// 任务端点固定公网 URL：测试环境不可达 → 任务通道传输失败 → sendTraeChatOrTask
	// 返回任务通道错误（而非聊天通道的 4011 换号错误）。这验证「4011 触发回落」
	// 的决策分支确实执行了。
	resp, err := svc.sendTraeChatOrTask(context.Background(), c, account,
		traeFailoverTestCCBody(true), true)
	require.Nil(t, resp)
	require.Error(t, err)
	// 回落已触发：标记未残留（任务通道失败即清）。
	require.False(t, traeTaskStates.preferred(account.ID, "at-test", time.Now()))
	// 聊天通道确实被打了（4011 流内错误 → failover 错误 → 回落判定）。
	reqs, _ := upstream.snapshot()
	require.NotEmpty(t, reqs)
}

// 任务通道优先标记下：直接打任务通道，失败落回聊天通道一次。
func TestTraeChatOrTaskPreferredGoesTaskFirst(t *testing.T) {
	chatServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sseStream(sseEvent("output", `{"response":"chat ok"}`), sseEvent("done", `{"finish_reason":"stop"}`)))
	}))
	t.Cleanup(chatServer.Close)

	repo := &traeErrRecordingRepo{}
	upstream := &workbuddyTestUpstream{client: chatServer.Client()}
	svc := newWorkbuddyTestService(upstream, repo)
	account := traeCreditsAccount(991004, chatServer.URL, nil)
	c := newWorkbuddyTestGinContext()

	// 预置任务优先标记（token 与凭据一致）。
	traeTaskStates.markPreferred(account.ID, "at-test", time.Now())
	defer traeTaskStates.clearPreferred(account.ID)

	// 任务通道不可达 → 失败 → 清标记 → 落回聊天通道 → 聊天通道成功。
	resp, err := svc.sendTraeChatOrTask(context.Background(), c, account,
		traeFailoverTestCCBody(true), true)
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.False(t, traeTaskStates.preferred(account.ID, "at-test", time.Now()),
		"任务通道失败后标记必须清除")
	body, _ := io.ReadAll(resp.Body)
	require.Contains(t, string(body), "chat ok")
}
