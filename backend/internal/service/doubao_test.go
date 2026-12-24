package service

// doubao_test.go 豆包工作接入的协议级单测：
//   - 凭据归一化 / 清理（cookie 是账号凭据，不能被 Sanitize 抹掉）
//   - 设备指纹派生的确定性与活动接口 URL 参数
//   - 签到状态机：ok / already / skipped / 会话失效 / 无活动
//   - 扫码状态机：csrf → qrcode → new → scanned → confirmed → redirect 收集 cookie
//
// 全部用进程内 fake，不打真实网络。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/stretchr/testify/require"
)

// ---- fakes ----------------------------------------------------------------

// doubaoStubAccountRepo 嵌入接口，只覆盖豆包链路实际用到的方法。
type doubaoStubAccountRepo struct {
	AccountRepository
	account *Account
	extras  map[string]any
	mu      sync.Mutex
}

func (r *doubaoStubAccountRepo) GetByID(_ context.Context, _ int64) (*Account, error) {
	return r.account, nil
}

func (r *doubaoStubAccountRepo) UpdateExtra(_ context.Context, _ int64, updates map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.extras == nil {
		r.extras = make(map[string]any)
	}
	for k, v := range updates {
		r.extras[k] = v
	}
	return nil
}

func (r *doubaoStubAccountRepo) snapshot(key string) (any, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.extras[key]
	return v, ok
}

// doubaoStubUpstream 按请求路径分派响应，并记录最后一次请求供断言。
type doubaoStubUpstream struct {
	mu       sync.Mutex
	handler  func(req *http.Request) (*http.Response, error)
	requests []*http.Request
	bodies   []string
}

func (u *doubaoStubUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	u.mu.Lock()
	u.requests = append(u.requests, req)
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		u.bodies = append(u.bodies, string(raw))
	} else {
		u.bodies = append(u.bodies, "")
	}
	h := u.handler
	u.mu.Unlock()
	return h(req)
}

func (u *doubaoStubUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, concurrency)
}

func (u *doubaoStubUpstream) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.requests)
}

func (u *doubaoStubUpstream) last() (*http.Request, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.requests) == 0 {
		return nil, ""
	}
	i := len(u.requests) - 1
	return u.requests[i], u.bodies[i]
}

func doubaoJSONResponse(status int, body string, setCookies ...string) *http.Response {
	h := http.Header{}
	for _, c := range setCookies {
		h.Add("Set-Cookie", c)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newDoubaoAccount(cookie string) *Account {
	return &Account{
		ID:          42,
		Platform:    domain.PlatformDoubao,
		Status:      "active",
		Credentials: map[string]any{"cookie": cookie},
		Extra:       map[string]any{},
	}
}

// ---- 凭据归一化 ------------------------------------------------------------

func TestNormalizeDoubaoCredentials_FromFullCookie(t *testing.T) {
	creds := map[string]any{"cookie": "ttwid=1; sessionid=abc123; uid=9988; sid_tt=xyz"}
	require.NoError(t, NormalizeDoubaoCredentials(creds))
	require.Equal(t, "abc123", creds["sessionid"])
	require.Equal(t, "9988", creds["uid"])
	require.Contains(t, creds["cookie"], "sessionid=abc123")
}

func TestNormalizeDoubaoCredentials_CamelCaseAliases(t *testing.T) {
	creds := map[string]any{
		"cookieString": "sessionid=abc; uid=7",
		"sessionId":    "abc",
		"userId":       "7",
		"webId":        "760000000000000001",
		"teaUuid":      "1234567890123456",
	}
	require.NoError(t, NormalizeDoubaoCredentials(creds))
	require.Equal(t, "sessionid=abc; uid=7", creds["cookie"])
	require.Equal(t, "abc", creds["sessionid"])
	require.Equal(t, "7", creds["uid"])
	require.Equal(t, "760000000000000001", creds["web_id"])
	require.Equal(t, "1234567890123456", creds["tea_uuid"])
	for _, camel := range []string{"cookieString", "sessionId", "userId", "webId", "teaUuid"} {
		require.NotContains(t, creds, camel)
	}
}

func TestNormalizeDoubaoCredentials_RejectsCookieWithoutSessionID(t *testing.T) {
	require.Error(t, NormalizeDoubaoCredentials(map[string]any{"cookie": "ttwid=1; uid=7"}))
	require.Error(t, NormalizeDoubaoCredentials(map[string]any{"sessionid": "abc", "cookie": "ttwid=1"}))
}

func TestNormalizeDoubaoCredentials_NoOpForOtherPlatforms(t *testing.T) {
	creds := map[string]any{"api_key": "sk-foo", "base_url": "https://example.com"}
	require.NoError(t, NormalizeDoubaoCredentials(creds))
	require.Len(t, creds, 2)
	require.Equal(t, "sk-foo", creds["api_key"])
}

func TestNormalizeDoubaoCredentials_StripsCRLF(t *testing.T) {
	creds := map[string]any{"cookie": "sessionid=abc\r\nX-Injected: 1"}
	require.NoError(t, NormalizeDoubaoCredentials(creds))
	require.NotContains(t, creds["cookie"], "\r")
	require.NotContains(t, creds["cookie"], "\n")
}

func TestGetDoubaoCookie_FallsBackToSessionID(t *testing.T) {
	a := &Account{Credentials: map[string]any{"sessionid": "only-sid"}}
	require.Equal(t, "sessionid=only-sid", a.GetDoubaoCookie())
	require.Empty(t, (&Account{}).GetDoubaoCookie())
}

// ---- 凭据清理 --------------------------------------------------------------

func TestDoubaoCredentials_SurviveSanitizeAndRedact(t *testing.T) {
	creds := map[string]any{
		"cookie":    "sessionid=abc; sid_tt=def",
		"sessionid": "abc",
		"password":  "should-be-stripped",
	}
	require.NoError(t, NormalizeDoubaoCredentials(creds))
	SanitizeStoredCredentials(domain.PlatformDoubao, creds)
	require.Contains(t, creds, "cookie", "doubao cookie must be persisted")
	require.NotContains(t, creds, "password")

	// 回显给前端时完整 cookie 必须命中敏感键清单（dto 层据此脱敏）。
	require.True(t, IsSensitiveCredentialKey("cookie"))
	require.True(t, IsSensitiveCredentialKey("sid_tt"))
	require.Equal(t, "abc", creds["sessionid"], "sanitize must not mutate other keys")
}

// ---- 设备指纹 / 活动接口 URL ------------------------------------------------

func TestDoubaoDeviceIDs_DeterministicAndDistinct(t *testing.T) {
	w1, t1 := doubaoDeviceIDs("uid-a")
	w2, t2 := doubaoDeviceIDs("uid-a")
	w3, _ := doubaoDeviceIDs("uid-b")
	require.Equal(t, w1, w2)
	require.Equal(t, t1, t2)
	require.NotEqual(t, w1, w3)
	require.Len(t, w1, 10) // "76" + sha256 前 8 字节各取一位数字（对齐 doubaoClient.js）
	require.Len(t, t1, 16)
	require.True(t, strings.HasPrefix(w1, "76"))
}

func TestDoubaoActivityQuery_CarriesDesktopFingerprint(t *testing.T) {
	a := &Account{Credentials: map[string]any{"uid": "9988"}}
	q := doubaoActivityQuery(a)
	for key, want := range map[string]string{
		"version_code":    "20800",
		"device_platform": "web",
		"web_platform":    "desktop",
		"aid":             "497858",
		"real_aid":        "497858",
		"pc_version":      "2.32.6",
		"language":        "zh",
	} {
		require.Equal(t, want, q.Get(key), key)
	}
	require.NotEmpty(t, q.Get("web_id"))
	require.NotEmpty(t, q.Get("tea_uuid"))
	require.Contains(t, q.Encode(), "use-olympus-account=1")
}

func TestDoubaoActivityQuery_PrefersRealLoginDeviceIDs(t *testing.T) {
	a := &Account{Credentials: map[string]any{
		"uid": "9988", "web_id": "real-web", "tea_uuid": "real-tea",
	}}
	q := doubaoActivityQuery(a)
	require.Equal(t, "real-web", q.Get("web_id"))
	require.Equal(t, "real-tea", q.Get("tea_uuid"))
}

// ---- 额度查询 / 签到状态机 --------------------------------------------------

const doubaoDetailBody = `{"code":0,"message":"success","data":{"progress":{"total_amount":8800},"tasks":[{"task_kind":"daily_signin","daily_checkin":{"checked_in_today":false,"continuous_days":5,"last_checkin_date":"2026-11-14","reward":{"reward_amount":200}}}]}}`

const doubaoDetailCheckedBody = `{"code":0,"data":{"progress":{"total_amount":9000},"tasks":[{"task_kind":"daily_signin","daily_checkin":{"checked_in_today":true,"continuous_days":6,"last_checkin_date":"2026-11-15"}}]}}`

const doubaoCheckinBody = `{"code":0,"data":{"reward_amount":200,"continuous_days":6}}`

func newDoubaoCreditsService(t *testing.T, repo *doubaoStubAccountRepo, upstream *doubaoStubUpstream) *DoubaoCreditsService {
	t.Helper()
	return NewDoubaoCreditsService(repo, nil, upstream, nil)
}

func TestDoubaoQueryCredits_ParsesDetailAndPersistsSnapshot(t *testing.T) {
	account := newDoubaoAccount("sessionid=abc; uid=9988")
	repo := &doubaoStubAccountRepo{account: account}
	upstream := &doubaoStubUpstream{handler: func(req *http.Request) (*http.Response, error) {
		require.Contains(t, req.URL.Path, "/alice/ug/campaign/v3/detail/")
		return doubaoJSONResponse(200, doubaoDetailBody), nil
	}}
	svc := newDoubaoCreditsService(t, repo, upstream)

	result, err := svc.QueryCredits(context.Background(), account.ID)
	require.NoError(t, err)
	require.True(t, result.Success)
	require.Equal(t, float64(8800), result.TotalAmount)
	require.False(t, result.CheckedInToday)
	require.Equal(t, 5, result.ContinuousDays)
	require.Equal(t, "2026-11-14", result.LastCheckinDate)
	require.True(t, result.HasActivity)

	snapRaw, ok := repo.snapshot(doubaoCreditsExtraKey)
	require.True(t, ok)
	snap, ok := snapRaw.(DoubaoCreditsSnapshot)
	require.True(t, ok)
	require.Equal(t, float64(8800), snap.TotalAmount)

	// 指纹请求头与 body。
	req, body := upstream.last()
	require.Equal(t, http.MethodPost, req.Method)
	require.Equal(t, "sessionid=abc; uid=9988", req.Header.Get("Cookie"))
	require.Contains(t, req.Header.Get("User-Agent"), "DoubaoDesktop")
	require.Equal(t, "https://www.doubao.com/pc/agent-explore", req.Header.Get("Referer"))
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &payload))
	require.Equal(t, "pc_incentive_task_mvp_v3", payload["campaign_group_code"])
	q := req.URL.Query()
	require.Equal(t, "497858", q.Get("aid"))
	require.NotEmpty(t, q.Get("web_id"))
}

func TestDoubaoCheckin_ClaimsOnce(t *testing.T) {
	account := newDoubaoAccount("sessionid=abc; uid=9988")
	repo := &doubaoStubAccountRepo{account: account}
	calls := 0
	upstream := &doubaoStubUpstream{handler: func(req *http.Request) (*http.Response, error) {
		calls++
		switch {
		case strings.Contains(req.URL.Path, "/v3/detail/"):
			return doubaoJSONResponse(200, doubaoDetailBody), nil
		case strings.Contains(req.URL.Path, "/landing/checkin"):
			require.Equal(t, http.MethodPost, req.Method)
			return doubaoJSONResponse(200, doubaoCheckinBody), nil
		default:
			return doubaoJSONResponse(404, "unexpected path"), nil
		}
	}}
	svc := newDoubaoCreditsService(t, repo, upstream)

	result := svc.CheckinForAccount(context.Background(), account)
	require.Equal(t, DoubaoCheckinStatusOK, result.Status)
	require.True(t, result.Success)
	require.Equal(t, float64(200), result.ClaimedAmount)
	require.Equal(t, 6, result.ContinuousDays)
	require.Equal(t, float64(8800), result.TotalAmount)
	// detail(状态) + checkin(领取) + detail(刷新) = 3 次
	require.Equal(t, 3, calls)

	// 领取请求体必须是 scene，不是 campaign_group_code。
	var found bool
	for i, r := range upstream.requests {
		if strings.Contains(r.URL.Path, "/landing/checkin") {
			var payload map[string]any
			require.NoError(t, json.Unmarshal([]byte(upstream.bodies[i]), &payload))
			require.Equal(t, "pc_incentive_task_mvp_v3", payload["scene"])
			found = true
		}
	}
	require.True(t, found)

	snapRaw, ok := repo.snapshot(doubaoCheckinExtraKey)
	require.True(t, ok)
	snap, ok := snapRaw.(DoubaoCheckinSnapshot)
	require.True(t, ok)
	require.Equal(t, DoubaoCheckinStatusOK, snap.Status)
	require.True(t, doubaoCheckinAlreadyDoneToday(account) || snap.Date == doubaoTodayString())
}

func TestDoubaoCheckin_AlreadyCheckedInShortCircuits(t *testing.T) {
	account := newDoubaoAccount("sessionid=abc")
	repo := &doubaoStubAccountRepo{account: account}
	upstream := &doubaoStubUpstream{handler: func(_ *http.Request) (*http.Response, error) {
		return doubaoJSONResponse(200, doubaoDetailCheckedBody), nil
	}}
	svc := newDoubaoCreditsService(t, repo, upstream)

	result := svc.CheckinForAccount(context.Background(), account)
	require.Equal(t, DoubaoCheckinStatusAlready, result.Status)
	require.Equal(t, 1, upstream.count(), "must not call claim when already checked in")
}

func TestDoubaoCheckin_IdempotentResponseIsAlready(t *testing.T) {
	account := newDoubaoAccount("sessionid=abc")
	repo := &doubaoStubAccountRepo{account: account}
	upstream := &doubaoStubUpstream{handler: func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "/landing/checkin") {
			return doubaoJSONResponse(200, `{"code":0,"data":{"idempotent":true}}`), nil
		}
		return doubaoJSONResponse(200, doubaoDetailBody), nil
	}}
	svc := newDoubaoCreditsService(t, repo, upstream)

	result := svc.CheckinForAccount(context.Background(), account)
	require.Equal(t, DoubaoCheckinStatusAlready, result.Status)
	require.True(t, result.Success)
}

func TestDoubaoCheckin_NoActivityIsSkipped(t *testing.T) {
	account := newDoubaoAccount("sessionid=abc")
	repo := &doubaoStubAccountRepo{account: account}
	upstream := &doubaoStubUpstream{handler: func(_ *http.Request) (*http.Response, error) {
		return doubaoJSONResponse(200, `{"code":0,"data":{"progress":{"total_amount":0},"tasks":[]}}`), nil
	}}
	svc := newDoubaoCreditsService(t, repo, upstream)

	result := svc.CheckinForAccount(context.Background(), account)
	require.Equal(t, DoubaoCheckinStatusSkipped, result.Status)
	require.Equal(t, 1, upstream.count())
}

func TestDoubaoCheckin_ExpiredSession(t *testing.T) {
	account := newDoubaoAccount("sessionid=expired")
	repo := &doubaoStubAccountRepo{account: account}
	upstream := &doubaoStubUpstream{handler: func(_ *http.Request) (*http.Response, error) {
		return doubaoJSONResponse(200, `{"code":710012001,"message":"登录已过期"}`), nil
	}}
	svc := newDoubaoCreditsService(t, repo, upstream)

	result := svc.CheckinForAccount(context.Background(), account)
	require.Equal(t, DoubaoCheckinStatusFail, result.Status)
	require.False(t, result.Success)
	require.Contains(t, result.Detail, "session expired")
}

func TestDoubaoCheckin_MissingCookie(t *testing.T) {
	account := newDoubaoAccount("")
	repo := &doubaoStubAccountRepo{account: account}
	upstream := &doubaoStubUpstream{handler: func(_ *http.Request) (*http.Response, error) {
		t.Fatal("must not hit upstream without credentials")
		return nil, nil
	}}
	svc := newDoubaoCreditsService(t, repo, upstream)

	result := svc.CheckinForAccount(context.Background(), account)
	require.Equal(t, DoubaoCheckinStatusFail, result.Status)
	require.Equal(t, 0, upstream.count())
}

func TestDoubaoQueryCredits_RejectsOtherPlatform(t *testing.T) {
	repo := &doubaoStubAccountRepo{account: &Account{ID: 1, Platform: PlatformTrae}}
	svc := NewDoubaoCreditsService(repo, nil, &doubaoStubUpstream{handler: func(_ *http.Request) (*http.Response, error) {
		return doubaoJSONResponse(200, "{}"), nil
	}}, nil)
	_, err := svc.QueryCredits(context.Background(), 1)
	require.Error(t, err)
}

// ---- 扫码状态机 ------------------------------------------------------------

func TestDoubaoQRLogin_StateMachineToConfirmed(t *testing.T) {
	pollCount := 0
	upstream := &doubaoStubUpstream{handler: func(req *http.Request) (*http.Response, error) {
		p := req.URL.Path
		switch {
		case p == "/" || p == "":
			return doubaoJSONResponse(200, "<html></html>", "ttwid=base; Path=/"), nil
		case strings.Contains(p, "/csrf_token/"):
			return doubaoJSONResponse(200, `{"data":{"passport_csrf_token":"csrf-tok"},"message":"success"}`,
				"passport_csrf_token=csrf-tok; Path=/"), nil
		case strings.Contains(p, "/get_qrcode/"):
			require.Equal(t, "csrf-tok", req.Header.Get("x-tt-passport-csrf-token"))
			return doubaoJSONResponse(200, `{"message":"success","data":{"error_code":0,"token":"qr-tok","qrcode":"data:image/png;base64,QUJD","expire_time":0}}`), nil
		case strings.Contains(p, "/check_qrconnect/"):
			pollCount++
			switch pollCount {
			case 1:
				return doubaoJSONResponse(200, `{"message":"success","data":{"error_code":0,"status":"new"}}`), nil
			case 2:
				return doubaoJSONResponse(200, `{"message":"success","data":{"error_code":0,"status":"scanned"}}`), nil
			default:
				return doubaoJSONResponse(200, `{"message":"success","data":{"error_code":0,"status":"confirmed","redirect_url":"https://www.doubao.com/passport/web/callback/"}}`), nil
			}
		case strings.Contains(p, "/passport/web/callback"):
			return doubaoJSONResponse(200, "ok",
				"sessionid=logged-in-sid; Path=/",
				"sid_tt=sid-tt-value; Path=/",
				"uid=9988; Path=/"), nil
		default:
			return doubaoJSONResponse(404, "unexpected "+p), nil
		}
	}}
	svc := NewDoubaoQRLoginService(nil, upstream, nil)

	start, err := svc.Start(context.Background())
	require.NoError(t, err)
	require.NotEmpty(t, start.SessionID)
	require.Equal(t, "QUJD", start.QRCodeBase64, "data URI prefix must be stripped")
	require.Greater(t, start.ExpiresIn, 0)

	r1, err := svc.Poll(context.Background(), start.SessionID)
	require.NoError(t, err)
	require.Equal(t, DoubaoQRStatusWaiting, r1.Status)
	require.Nil(t, r1.Credentials)

	r2, err := svc.Poll(context.Background(), start.SessionID)
	require.NoError(t, err)
	require.Equal(t, DoubaoQRStatusScanned, r2.Status)

	r3, err := svc.Poll(context.Background(), start.SessionID)
	require.NoError(t, err)
	require.Equal(t, DoubaoQRStatusOK, r3.Status)
	require.NotNil(t, r3.Credentials)
	require.Equal(t, "logged-in-sid", r3.Credentials.SessionID)
	require.Equal(t, "9988", r3.Credentials.UID)
	require.Contains(t, r3.Credentials.Cookie, "sessionid=logged-in-sid")
	require.Contains(t, r3.Credentials.Cookie, "sid_tt=sid-tt-value")

	// 结果可回放（前端网络重试不重复跟随 redirect）。
	r4, err := svc.Poll(context.Background(), start.SessionID)
	require.NoError(t, err)
	require.Equal(t, DoubaoQRStatusOK, r4.Status)
	require.Equal(t, r3.Credentials.SessionID, r4.Credentials.SessionID)

	svc.Cancel(start.SessionID)
	r5, err := svc.Poll(context.Background(), start.SessionID)
	require.NoError(t, err)
	require.Equal(t, DoubaoQRStatusExpired, r5.Status)

	// 拿到的凭据能直接过归一化并入库。
	creds := map[string]any{
		"cookie": r3.Credentials.Cookie, "sessionid": r3.Credentials.SessionID, "uid": r3.Credentials.UID,
	}
	require.NoError(t, NormalizeDoubaoCredentials(creds))
}

func TestDoubaoQRLogin_ExpiredAndUnknownSession(t *testing.T) {
	upstream := &doubaoStubUpstream{handler: func(req *http.Request) (*http.Response, error) {
		switch {
		case req.URL.Path == "/":
			return doubaoJSONResponse(200, "ok", "ttwid=base; Path=/"), nil
		case strings.Contains(req.URL.Path, "/csrf_token/"):
			return doubaoJSONResponse(200, `{"data":{"passport_csrf_token":"csrf"}}`), nil
		case strings.Contains(req.URL.Path, "/get_qrcode/"):
			return doubaoJSONResponse(200, `{"message":"success","data":{"error_code":0,"token":"qr","qrcode":"QUJD"}}`), nil
		default:
			return doubaoJSONResponse(200, `{"message":"success","data":{"error_code":0,"status":"expired","description":"二维码已过期"}}`), nil
		}
	}}
	svc := NewDoubaoQRLoginService(nil, upstream, nil)
	start, err := svc.Start(context.Background())
	require.NoError(t, err)
	result, err := svc.Poll(context.Background(), start.SessionID)
	require.NoError(t, err)
	require.Equal(t, DoubaoQRStatusExpired, result.Status)

	unknown, err := svc.Poll(context.Background(), "does-not-exist")
	require.NoError(t, err)
	require.Equal(t, DoubaoQRStatusExpired, unknown.Status)
}

func TestDoubaoQRStart_FailsOnUpstreamError(t *testing.T) {
	upstream := &doubaoStubUpstream{handler: func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "/get_qrcode/") {
			return doubaoJSONResponse(200, `{"message":"error","data":{"error_code":22,"description":"非法应用"}}`), nil
		}
		return doubaoJSONResponse(200, `{"data":{"passport_csrf_token":"csrf"}}`, "ttwid=x; Path=/"), nil
	}}
	svc := NewDoubaoQRLoginService(nil, upstream, nil)
	_, err := svc.Start(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "get_qrcode failed")
}

// ---- 错峰调度配置 ----------------------------------------------------------

func TestDoubaoCheckinHours_DefaultsAndNormalization(t *testing.T) {
	require.Equal(t, []int{9, 21}, doubaoCheckinHours(nil))
	require.Equal(t, []int{8, 9}, doubaoCheckinHours(&config.Config{
		Gateway: config.GatewayConfig{
			Doubao: config.GatewayDoubaoConfig{CheckinHours: []int{9, 8, 9, 99, -1}},
		},
	}))
	require.Nil(t, doubaoCheckinHours(&config.Config{
		Gateway: config.GatewayConfig{
			Doubao: config.GatewayDoubaoConfig{CheckinHours: []int{99}},
		},
	}))
}

func TestDoubaoCheckinAlreadyDoneToday_SnapshotGate(t *testing.T) {
	a := &Account{Extra: map[string]any{}}
	require.False(t, doubaoCheckinAlreadyDoneToday(a))
	a.Extra[doubaoCheckinExtraKey] = DoubaoCheckinSnapshot{Date: doubaoTodayString(), Status: DoubaoCheckinStatusOK}
	require.True(t, doubaoCheckinAlreadyDoneToday(a))
	a.Extra[doubaoCheckinExtraKey] = DoubaoCheckinSnapshot{Date: "2000-01-01", Status: DoubaoCheckinStatusOK}
	require.False(t, doubaoCheckinAlreadyDoneToday(a))
	a.Extra[doubaoCheckinExtraKey] = DoubaoCheckinSnapshot{Date: doubaoTodayString(), Status: DoubaoCheckinStatusFail}
	require.False(t, doubaoCheckinAlreadyDoneToday(a))
}

// 确保 URL 编码后的平台参数与抓包一致（use-olympus-account 带连字符）。
func TestDoubaoActivityQuery_EncodedParams(t *testing.T) {
	q := doubaoActivityQuery(nil)
	_, err := url.ParseQuery(q.Encode())
	require.NoError(t, err)
	require.Equal(t, "1", q.Get("use-olympus-account"))
	require.Equal(t, "desktop", q.Get("web_platform"))
}
