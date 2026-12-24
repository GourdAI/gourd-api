//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// 假上游（HTTPUpstream 契约，不出真实网络）
// ---------------------------------------------------------------------------

type joycodeLoginUpstream struct {
	handler func(*http.Request) (*http.Response, error)

	mu     sync.Mutex
	ptKeys []string
}

func (u *joycodeLoginUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.mu.Lock()
	u.ptKeys = append(u.ptKeys, req.Header.Get("ptKey"))
	u.mu.Unlock()
	return u.handler(req)
}

func (u *joycodeLoginUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, concurrency)
}

func (u *joycodeLoginUpstream) lastPtKey() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.ptKeys) == 0 {
		return ""
	}
	return u.ptKeys[len(u.ptKeys)-1]
}

func joycodeLoginJSON(code int, body string) *http.Response {
	return &http.Response{
		StatusCode: code,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newJoycodeLoginTestService(handler func(*http.Request) (*http.Response, error)) (*JoycodeLoginService, *joycodeLoginUpstream) {
	upstream := &joycodeLoginUpstream{handler: handler}
	cfg := &config.Config{Security: config.SecurityConfig{
		URLAllowlist: config.URLAllowlistConfig{Enabled: false, AllowInsecureHTTP: true},
	}}
	return NewJoycodeLoginService(upstream, cfg), upstream
}

// 未登录初始化：userInfo 返回 401 + data.loginUrl。
func joycodeLoginInitHandler(req *http.Request) (*http.Response, error) {
	if req.Header.Get("ptKey") == "" {
		return joycodeLoginJSON(http.StatusUnauthorized,
			`{"code":401,"data":{"loginUrl":"https://joycode.jd.com/portal/login","loginType":"PIN_JD_CLOUD"}}`), nil
	}
	return joycodeLoginJSON(http.StatusOK,
		`{"code":0,"data":{"userId":"u-1","tenant":"tenant_1","realName":"张三","mobile":"13800000000","colorBaseUrl":"https://api-ai.jd.com/"}}`), nil
}

// registerPending 直接登记一个进行中的会话（绕开 StartLogin 的端口监听，便于单测）。
func registerPending(s *JoycodeLoginService, loginID string, port int, ttl time.Duration) *joycodeLoginPending {
	s.mu.Lock()
	defer s.mu.Unlock()
	session := &joycodeLoginPending{
		LoginURL:     "https://joycode.jd.com/portal/login",
		Deadline:     time.Now().Add(ttl),
		AuthKey:      "AUTHKEY-1",
		CallbackPort: port,
	}
	s.pending[loginID] = session
	return session
}

// ---------------------------------------------------------------------------
// P2：PollLogin 必须在持锁时快照会话字段（与回调 goroutine 无数据竞争）
// ---------------------------------------------------------------------------

// TestJoycodePollLoginConcurrentCallback 回归：PollLogin 与 HandleCallback 并发时，
// PollLogin 读取的 Completed/Credentials/VerifyErr 必须是持锁快照，不能在锁外读共享指针。
// 修复前该用例在 -race 下报数据竞争。
func TestJoycodePollLoginConcurrentCallback(t *testing.T) {
	t.Parallel()
	svc, _ := newJoycodeLoginTestService(joycodeLoginInitHandler)
	registerPending(svc, "login-1", 0, time.Minute)

	query := url.Values{}
	query.Set("pt_key", "PTKEY-VALUE")
	query.Set("authKey", "AUTHKEY-1")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		svc.HandleCallback("login-1", query)
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_, _ = svc.PollLogin(context.Background(), "login-1")
		}
	}()
	wg.Wait()

	// 回调已完成 → 最终一次轮询必须拿到凭据（会话一次性消费）。
	result, err := svc.PollLogin(context.Background(), "login-1")
	require.NoError(t, err)
	require.Equal(t, "completed", result.Status)
	require.NotNil(t, result.Credentials)
	require.Equal(t, "PTKEY-VALUE", result.Credentials.PtKey)
	require.Equal(t, "u-1", result.Credentials.UserID)

	// 二次轮询：会话已被消费 → 404。
	_, err = svc.PollLogin(context.Background(), "login-1")
	require.Error(t, err)
	require.Equal(t, http.StatusNotFound, infraerrors.Code(err))
}

// ---------------------------------------------------------------------------
// P3：会话过期必须连同回调监听一起释放（否则端口池泄漏）
// ---------------------------------------------------------------------------

// TestJoycodeSubmitCallbackExpiredReleasesListener 回归：SubmitCallback 命中过期会话时，
// 只删会话不关监听会把端口泄漏到端口池耗尽。
func TestJoycodeSubmitCallbackExpiredReleasesListener(t *testing.T) {
	t.Parallel()
	svc, _ := newJoycodeLoginTestService(joycodeLoginInitHandler)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	port := listener.Addr().(*net.TCPAddr).Port

	session := registerPending(svc, "login-expired", port, -time.Second)
	svc.mu.Lock()
	svc.listeners[port] = listener
	svc.mu.Unlock()

	_, err = svc.SubmitCallback(context.Background(), "login-expired", "http://127.0.0.1:1/?pt_key=PTKEY")
	require.Error(t, err)
	require.Equal(t, http.StatusGone, infraerrors.Code(err))

	svc.mu.Lock()
	_, sessionStillThere := svc.pending["login-expired"]
	_, listenerStillThere := svc.listeners[port]
	svc.mu.Unlock()
	require.False(t, sessionStillThere, "过期会话必须被删除")
	require.False(t, listenerStillThere, "过期会话的回调监听必须一并释放（端口池防泄漏）")
	require.NotNil(t, session)
}

// TestJoycodePollLoginExpiredReleasesListener 回归：PollLogin 命中过期会话同样要释放监听。
func TestJoycodePollLoginExpiredReleasesListener(t *testing.T) {
	t.Parallel()
	svc, _ := newJoycodeLoginTestService(joycodeLoginInitHandler)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	port := listener.Addr().(*net.TCPAddr).Port

	registerPending(svc, "login-expired-poll", port, -time.Second)
	svc.mu.Lock()
	svc.listeners[port] = listener
	svc.mu.Unlock()

	_, err = svc.PollLogin(context.Background(), "login-expired-poll")
	require.Error(t, err)
	require.Equal(t, http.StatusGone, infraerrors.Code(err))

	svc.mu.Lock()
	_, listenerStillThere := svc.listeners[port]
	svc.mu.Unlock()
	require.False(t, listenerStillThere, "PollLogin 过期也必须释放回调监听")
}

// TestJoycodeGcReleasesListener 回归：gcLocked 清理过期会话时必须关闭监听。
func TestJoycodeGcReleasesListener(t *testing.T) {
	t.Parallel()
	svc, _ := newJoycodeLoginTestService(joycodeLoginInitHandler)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	port := listener.Addr().(*net.TCPAddr).Port

	registerPending(svc, "login-gc", port, -time.Second)
	svc.mu.Lock()
	svc.listeners[port] = listener
	svc.gcLocked()
	_, sessionStillThere := svc.pending["login-gc"]
	_, listenerStillThere := svc.listeners[port]
	svc.mu.Unlock()

	require.False(t, sessionStillThere)
	require.False(t, listenerStillThere, "gc 必须一并释放过期会话的回调监听")
}

// ---------------------------------------------------------------------------
// 回调安全边界：authKey 校验 / 会话存在性
// ---------------------------------------------------------------------------

func TestJoycodeHandleCallbackRejectsBadAuthKey(t *testing.T) {
	t.Parallel()
	svc, upstream := newJoycodeLoginTestService(joycodeLoginInitHandler)
	registerPending(svc, "login-1", 0, time.Minute)

	query := url.Values{}
	query.Set("pt_key", "PTKEY-VALUE")
	query.Set("authKey", "WRONG")
	result := svc.HandleCallback("login-1", query)

	require.Equal(t, http.StatusForbidden, result.Status)
	require.False(t, result.OK)
	require.Empty(t, upstream.lastPtKey(), "authKey 不匹配时不得拿 pt_key 去上游校验")

	// 会话仍处于 pending，凭据未被写入。
	svc.mu.Lock()
	session := svc.pending["login-1"]
	svc.mu.Unlock()
	require.False(t, session.Completed)
	require.Nil(t, session.Credentials)
}

func TestJoycodeHandleCallbackUnknownSession(t *testing.T) {
	t.Parallel()
	svc, _ := newJoycodeLoginTestService(joycodeLoginInitHandler)

	query := url.Values{}
	query.Set("pt_key", "PTKEY-VALUE")
	query.Set("authKey", "AUTHKEY-1")
	result := svc.HandleCallback("login-unknown", query)

	require.Equal(t, http.StatusNotFound, result.Status)
	require.False(t, result.OK)
}

// ---------------------------------------------------------------------------
// 回调凭据校验：userInfo 401 → 会话记录 VerifyErr，轮询直接上抛（不再空转）
// ---------------------------------------------------------------------------

func TestJoycodeHandleCallbackInvalidPtKeyRecordsVerifyErr(t *testing.T) {
	t.Parallel()
	svc, _ := newJoycodeLoginTestService(func(req *http.Request) (*http.Response, error) {
		return joycodeLoginJSON(http.StatusUnauthorized, `{"code":401,"msg":"not login"}`), nil
	})
	registerPending(svc, "login-bad", 0, time.Minute)

	query := url.Values{}
	query.Set("pt_key", "EXPIRED-PTKEY")
	query.Set("authKey", "AUTHKEY-1")
	result := svc.HandleCallback("login-bad", query)
	require.Equal(t, http.StatusBadGateway, result.Status)
	require.False(t, result.OK)

	_, err := svc.PollLogin(context.Background(), "login-bad")
	require.Error(t, err)
	require.Contains(t, err.Error(), "ptKey rejected by joycode")
}

// ---------------------------------------------------------------------------
// 粘贴兜底解析
// ---------------------------------------------------------------------------

func TestJoycodeParseCallbackCredential(t *testing.T) {
	t.Parallel()

	ptKey, loginType, tenant, err := joycodeParseCallbackCredential(
		"http://127.0.0.1:39200/?pt_key=PTKEY-1&loginType=PIN_JD_CLOUD&tenant=tenant_1&authKey=AUTHKEY-1")
	require.NoError(t, err)
	require.Equal(t, "PTKEY-1", ptKey)
	require.Equal(t, "PIN_JD_CLOUD", loginType)
	require.Equal(t, "tenant_1", tenant)

	// 裸 query 串同样可解析。
	ptKey, _, _, err = joycodeParseCallbackCredential("pt_key=PTKEY-2")
	require.NoError(t, err)
	require.Equal(t, "PTKEY-2", ptKey)

	// 缺 pt_key → 报错（不消耗会话，允许重贴）。
	_, _, _, err = joycodeParseCallbackCredential("http://127.0.0.1:39200/?foo=bar")
	require.Error(t, err)

	// CRLF 注入防护。
	_, _, _, err = joycodeParseCallbackCredential("pt_key=PTKEY%0d%0aX-Injected%3A1")
	require.Error(t, err)
}

// ---------------------------------------------------------------------------
// P1：ptKey 必须列入敏感凭据清单（管理端响应不得明文回显登录态）
// ---------------------------------------------------------------------------

// TestJoycodePtKeyIsSensitiveCredential 回归：ptKey 等同密码，纳入清单后
// RedactCredentials 才会剥离并在 credentials_status 暴露 has_ptkey。
func TestJoycodePtKeyIsSensitiveCredential(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"ptKey", "pt_key", "PT-KEY"} {
		require.Truef(t, IsSensitiveCredentialKey(key), "%s 必须被判定为敏感凭据", key)
	}
	// 身份类非敏感键不得被误伤。
	for _, key := range []string{"tenant", "userId", "loginType", "base_url", "client_version"} {
		require.Falsef(t, IsSensitiveCredentialKey(key), "%s 是身份元数据，不应被脱敏", key)
	}
}

// ---------------------------------------------------------------------------
// 凭据归一化
// ---------------------------------------------------------------------------

func TestNormalizeJoycodeCredentials(t *testing.T) {
	t.Parallel()

	creds := map[string]any{"pt_key": "PTKEY-1"}
	require.NoError(t, NormalizeJoycodeCredentials(creds))
	require.Equal(t, "PTKEY-1", creds["ptKey"])
	require.Equal(t, "PIN_JD_CLOUD", creds["loginType"])
	require.Equal(t, "JOYCODE", creds["tenant"])
	_, hasAlias := creds["pt_key"]
	require.False(t, hasAlias, "别名键必须被归一删除")

	// ptKey 缺失 → 400。
	err := NormalizeJoycodeCredentials(map[string]any{"loginType": "PIN_JD_CLOUD"})
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))

	// 无 joycode 专属键 → no-op（混合平台批量路径安全）。
	other := map[string]any{"api_key": "sk-x"}
	require.NoError(t, NormalizeJoycodeCredentials(other))
	require.Equal(t, map[string]any{"api_key": "sk-x"}, other)

	// CRLF 注入必须被剥离（ptKey 会进请求头）。
	injected := map[string]any{"ptKey": "PTKEY\r\nX-Injected: 1"}
	require.NoError(t, NormalizeJoycodeCredentials(injected))
	require.Equal(t, "PTKEYX-Injected: 1", injected["ptKey"])
}

// ---------------------------------------------------------------------------
// 网关签名 / URL
// ---------------------------------------------------------------------------

func TestJoycodeGatewayURLSignsEveryRequest(t *testing.T) {
	t.Parallel()

	now := time.UnixMilli(1796984263000)
	query, sign := joycodeSign(joycodeFunctionChatCompletions, now)
	require.Equal(t, "appid=joycode_ide&functionId=chat_completions&t=1796984263000", query)
	require.Len(t, sign, 64, "HMAC-SHA256 hex")

	// 同 functionId + 同毫秒 → 签名稳定；换 functionId → 签名变化。
	_, sameSign := joycodeSign(joycodeFunctionChatCompletions, now)
	require.Equal(t, sign, sameSign)
	_, otherSign := joycodeSign(joycodeFunctionModelList, now)
	require.NotEqual(t, sign, otherSign)

	target, err := joycodeGatewayURL("https://api-ai.jd.com/", joycodeFunctionChatCompletions, now)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(target, "https://api-ai.jd.com/api?"), target)
	require.Contains(t, target, "&sign="+sign)

	// base_url 为空 → 400。
	_, err = joycodeGatewayURL("  ", joycodeFunctionChatCompletions, now)
	require.Error(t, err)
	require.Equal(t, http.StatusBadRequest, infraerrors.Code(err))
}

// ---------------------------------------------------------------------------
// 非流式 SSE 聚合
// ---------------------------------------------------------------------------

func TestAggregateJoycodeSSE(t *testing.T) {
	t.Parallel()

	stream := strings.Join([]string{
		`data: {"id":"c1","model":"GLM-5.3-agent","created":100,"choices":[{"index":0,"delta":{"content":"你"}}]}`,
		`data: {"choices":[{"index":0,"delta":{"content":"好","reasoning_content":"想"}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"tc1","type":"function","function":{"name":"f","arguments":"{\"a\":"}}]},"finish_reason":null}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":9}}`,
		`data: [DONE]`,
	}, "\n\n")

	aggregated, err := aggregateJoycodeSSE(bytes.NewReader([]byte(stream)))
	require.NoError(t, err)
	require.JSONEq(t, `{
		"id":"c1","object":"chat.completion","created":100,"model":"GLM-5.3-agent",
		"choices":[{"index":0,"finish_reason":"tool_calls","message":{
			"role":"assistant","content":"你好","reasoning_content":"想",
			"tool_calls":[{"id":"tc1","type":"function","function":{"name":"f","arguments":"{\"a\":1}"}}]}}],
		"usage":{"total_tokens":9}}`, string(aggregated))
}

func TestAggregateJoycodeSSEErrors(t *testing.T) {
	t.Parallel()

	// 流内 error 帧（HTTP 200 + error）必须转为错误，不能当成功。
	_, err := aggregateJoycodeSSE(bytes.NewReader([]byte(`data: {"error":{"code":"RATE_LIMIT","message":"too fast"}}`)))
	require.Error(t, err)
	require.Contains(t, err.Error(), "too fast")

	// 空流 → 报错，不得返回空 completion。
	_, err = aggregateJoycodeSSE(bytes.NewReader([]byte("data: [DONE]")))
	require.Error(t, err)
	require.Contains(t, err.Error(), "no data frames")
}

// ---------------------------------------------------------------------------
// body 注入
// ---------------------------------------------------------------------------

func TestPrepareJoycodeBodyForcesStreamAndIdentity(t *testing.T) {
	t.Parallel()

	creds := JoycodeCredentials{Tenant: "tenant_1", UserID: "u-1", ClientVersion: "2.7.5"}
	prepared, err := prepareJoycodeBody([]byte(`{"model":"GLM-5.3-agent","messages":[{"role":"user","content":"hi"}],"stream":false}`), creds)
	require.NoError(t, err)
	body := string(prepared)
	require.Contains(t, body, `"stream":true`, "上游强制流式，非流式由网关聚合")
	require.Contains(t, body, `"client":"JoyCode"`)
	require.Contains(t, body, `"tenant":"tenant_1"`)
	require.Contains(t, body, `"userId":"u-1"`)
	require.Contains(t, body, `"clientVersion":"2.7.5"`)
	require.Contains(t, body, `"messages"`, "原始 messages 必须保留")

	_, err = prepareJoycodeBody([]byte(`not-json`), creds)
	require.Error(t, err)
}

// ---------------------------------------------------------------------------
// 出站头：tenant 缺省 JOYCODE 时不发 tenant 头
// ---------------------------------------------------------------------------

func TestApplyJoycodeChatHeaders(t *testing.T) {
	t.Parallel()

	req, err := http.NewRequest(http.MethodPost, "https://api-ai.jd.com/api", nil)
	require.NoError(t, err)
	applyJoycodeChatHeaders(req, JoycodeCredentials{PtKey: "PTKEY-1", LoginType: "", Tenant: "JOYCODE"})

	require.Equal(t, "PTKEY-1", req.Header.Get("ptKey"))
	require.Equal(t, "PIN_JD_CLOUD", req.Header.Get("loginType"))
	require.Equal(t, "joycoder-ide", req.Header.Get("source-type"))
	require.Empty(t, req.Header.Get("tenant"), "缺省 JOYCODE 不发 tenant 头")

	req2, err := http.NewRequest(http.MethodPost, "https://api-ai.jd.com/api", nil)
	require.NoError(t, err)
	applyJoycodeChatHeaders(req2, JoycodeCredentials{PtKey: "PTKEY-2", Tenant: "tenant_1"})
	require.Equal(t, "tenant_1", req2.Header.Get("tenant"))
}

// ---------------------------------------------------------------------------
// ptKey → userId 推导
// ---------------------------------------------------------------------------

func TestJoycodeUserIDFromPtKey(t *testing.T) {
	t.Parallel()

	// ptKey = base64("<ts>|<tenant>|<loginType>|<userId>|<secret>")
	raw := "1796984263000|tenant_1|PIN_JD_CLOUD|18709867326|secret"
	encoded := base64StdNoPad(raw)
	require.Equal(t, "18709867326", joycodeUserIDFromPtKey(encoded))

	require.Empty(t, joycodeUserIDFromPtKey(""))
	require.Empty(t, joycodeUserIDFromPtKey("!!!not-base64!!!"))
}

func base64StdNoPad(s string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out strings.Builder
	data := []byte(s)
	for i := 0; i < len(data); i += 3 {
		var chunk [3]byte
		n := copy(chunk[:], data[i:])
		out.WriteByte(alphabet[chunk[0]>>2])
		out.WriteByte(alphabet[(chunk[0]&0x03)<<4|chunk[1]>>4])
		if n > 1 {
			out.WriteByte(alphabet[(chunk[1]&0x0f)<<2|chunk[2]>>6])
		}
		if n > 2 {
			out.WriteByte(alphabet[chunk[2]&0x3f])
		}
	}
	return out.String()
}

// ---------------------------------------------------------------------------
// StartLogin：上游 loginUrl 自带 query 时，追加 IDE 回跳参数必须用 &（双问号回归）
// ---------------------------------------------------------------------------

// TestJoycodeStartLoginAppendsParamsToURLWithQuery 回归：上游签发的 loginUrl 可能
// 自带 query（如 ?returnUrl=...）。直接拼 "?" 会产出双问号，把 ideAppName 并进
// 上一个参数的值里，门户识别不到 IDE 回跳参数就不会 302 到回调端口。
func TestJoycodeStartLoginAppendsParamsToURLWithQuery(t *testing.T) {
	t.Parallel()
	svc, _ := newJoycodeLoginTestService(func(req *http.Request) (*http.Response, error) {
		return joycodeLoginJSON(http.StatusUnauthorized,
			`{"code":401,"data":{"loginUrl":"https://joycode.jd.com/portal/login?returnUrl=%2Fhome","loginType":"PIN_JD_CLOUD"}}`), nil
	})
	result, err := svc.StartLogin(context.Background())
	require.NoError(t, err)
	require.NotContains(t, result.LoginURL, "??")
	parsed, parseErr := url.Parse(result.LoginURL)
	require.NoError(t, parseErr)
	q := parsed.Query()
	require.Equal(t, "/home", q.Get("returnUrl"))
	require.Equal(t, "JoyCode", q.Get("ideAppName"))
	require.Equal(t, "ide", q.Get("fromIde"))
	require.Equal(t, "0", q.Get("redirect"))
	// 会话与回调监听（若启用）必须已同锁登记：反查端口能立即找到会话。
	if result.CallbackPort > 0 {
		require.Equal(t, result.LoginID, svc.loginIDByCallbackPort(result.CallbackPort))
	}
	require.NoError(t, svc.CancelLogin(result.LoginID))
}
