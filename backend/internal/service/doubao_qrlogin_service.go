package service

// doubao_qrlogin_service.go 豆包工作扫码登录（纯 HTTP，无客户端、无浏览器）。
//
// 协议（2026-11-15 本机实测 + doubao2api/qr_login.py 开源实现逐行核对）：
//  1. GET  https://www.doubao.com/                        → 收集 ttwid 等基础 cookie
//  2. GET  /passport/safe/csrf_token/?aid=497858          → passport_csrf_token
//  3. GET  /passport/web/get_qrcode/?next=...&aid=497858  → token + base64 PNG
//  4. GET  /passport/web/check_qrconnect/?next=...&token=...&aid=497858
//          status: new → scanned → confirmed（带 redirect_url）
//  5. 跟随 redirect_url（手动逐跳，收集每跳 Set-Cookie）→ sessionid / sid_tt / uid
//
// 全程只走 www.doubao.com，出站前过 cnValidateProbeURL（与网关同一运营者策略）；
// 不依赖本机安装的豆包客户端，也不要求管理员手工复制 Cookie。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	doubaoAID               = "497858"
	doubaoQRNextURL         = "https://www.doubao.com"
	doubaoQRTimeout         = 15 * time.Second
	doubaoQRSessionTTL      = 5 * time.Minute
	doubaoQRMaxRedirectHops = 10
)

var doubaoQRUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36"

// 扫码状态（与前端轮询契约一致）。
const (
	DoubaoQRStatusWaiting = "waiting_scan"
	DoubaoQRStatusScanned = "scanned"
	DoubaoQRStatusOK      = "confirmed"
	DoubaoQRStatusExpired = "expired"
	DoubaoQRStatusError   = "error"
)

// DoubaoQRCredentials 登录成功后回填到账号表单的凭据。
type DoubaoQRCredentials struct {
	Cookie    string `json:"cookie"`
	SessionID string `json:"sessionid"`
	UID       string `json:"uid,omitempty"`
	WebID     string `json:"web_id,omitempty"`
	TeaUUID   string `json:"tea_uuid,omitempty"`
}

// DoubaoQRStartResult Start 的返回值。qrcode_base64 是**裸** base64 PNG（不含 data: 前缀）。
type DoubaoQRStartResult struct {
	SessionID    string `json:"session_id"`
	QRCodeBase64 string `json:"qrcode_base64"`
	ExpiresIn    int    `json:"expires_in"`
}

// DoubaoQRPollResult Poll 的返回值。
type DoubaoQRPollResult struct {
	Status      string               `json:"status"`
	Message     string               `json:"message,omitempty"`
	Credentials *DoubaoQRCredentials `json:"credentials,omitempty"`
}

type doubaoQRSession struct {
	// sessionMu 串行化同一会话的整个 Start/Poll 请求：cookies map 会被
	// 多个并发 Poll（前端网络重试/多标签页）与 redirect 跟随同时读写，
	// 无锁会 data race 且可能把半更新的 Cookie 头发给上游。
	sessionMu sync.Mutex
	csrfToken string
	qrToken   string
	cookies   map[string]string
	createdAt time.Time
	done      *DoubaoQRPollResult
}

// DoubaoQRLoginService 管理扫码登录会话（进程内，带 TTL 清理）。
//
// 多副本部署注意：会话状态在进程内，Poll 必须路由回 Start 的同一实例；
// 单副本部署（本项目默认）无此问题。
type DoubaoQRLoginService struct {
	proxyRepo    ProxyRepository
	httpUpstream HTTPUpstream
	cfg          *config.Config

	mu       sync.Mutex
	sessions map[string]*doubaoQRSession
}

// NewDoubaoQRLoginService 构造扫码登录服务。
func NewDoubaoQRLoginService(
	proxyRepo ProxyRepository,
	httpUpstream HTTPUpstream,
	cfg *config.Config,
) *DoubaoQRLoginService {
	return &DoubaoQRLoginService{
		proxyRepo:    proxyRepo,
		httpUpstream: httpUpstream,
		cfg:          cfg,
		sessions:     make(map[string]*doubaoQRSession),
	}
}

// Start 创建一次扫码登录会话，返回二维码供前端展示。
func (s *DoubaoQRLoginService) Start(ctx context.Context) (*DoubaoQRStartResult, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, errors.New(http.StatusInternalServerError, "DOUBAO_QR_NOT_CONFIGURED", "doubao qr login service is not configured")
	}
	s.gc()
	cookies := make(map[string]string)

	// Step 1: 访问首页拿 ttwid 等基础 cookie（缺失时 csrf/二维码接口会报「非法应用」）。
	if _, _, err := s.doubaoQRGet(ctx, DefaultDoubaoBaseURL+"/", "", cookies, 0); err != nil {
		return nil, fmt.Errorf("doubao qr login warmup: %w", err)
	}

	// Step 2: csrf_token。token 既可能在响应体里，也可能只在 Set-Cookie 里。
	csrfURL := DefaultDoubaoBaseURL + "/passport/safe/csrf_token/?aid=" + doubaoAID
	csrfBody, _, err := s.doubaoQRGet(ctx, csrfURL, "", cookies, 0)
	if err != nil {
		return nil, fmt.Errorf("doubao qr login csrf: %w", err)
	}
	var csrfResp struct {
		Data struct {
			Token string `json:"passport_csrf_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(csrfBody, &csrfResp)
	csrfToken := csrfResp.Data.Token
	if csrfToken == "" {
		csrfToken = firstDoubaoCookie(cookies, "passport_csrf_token", "passport_csrf_token_default")
	}
	if csrfToken == "" {
		return nil, fmt.Errorf("doubao qr login: empty passport_csrf_token")
	}

	// Step 3: 取二维码。
	qrURL := DefaultDoubaoBaseURL + "/passport/web/get_qrcode/?next=" +
		url.QueryEscape(doubaoQRNextURL) + "&aid=" + doubaoAID
	qrBody, _, err := s.doubaoQRGet(ctx, qrURL, csrfToken, cookies, 0)
	if err != nil {
		return nil, fmt.Errorf("doubao qr login get_qrcode: %w", err)
	}
	var qrResp struct {
		Message string `json:"message"`
		Data    struct {
			ErrorCode  int    `json:"error_code"`
			Token      string `json:"token"`
			QRCode     string `json:"qrcode"`
			ExpireTime int64  `json:"expire_time"`
			Desc       string `json:"description"`
		} `json:"data"`
	}
	if err := json.Unmarshal(qrBody, &qrResp); err != nil {
		return nil, fmt.Errorf("doubao qr login parse qrcode: %w", err)
	}
	if qrResp.Data.ErrorCode != 0 || qrResp.Data.Token == "" || qrResp.Data.QRCode == "" {
		return nil, fmt.Errorf("doubao qr login: get_qrcode failed code=%d msg=%s", qrResp.Data.ErrorCode, qrResp.Message)
	}
	// 实测 qrcode 自带 "data:image/png;base64," 前缀；统一剥掉，前端自行拼 data URI。
	b64 := qrResp.Data.QRCode
	if idx := strings.IndexByte(b64, ','); strings.HasPrefix(b64, "data:") && idx >= 0 {
		b64 = b64[idx+1:]
	}
	expiresIn := int(doubaoQRSessionTTL.Seconds())
	if qrResp.Data.ExpireTime > 0 {
		if left := int(qrResp.Data.ExpireTime - time.Now().Unix()); left > 0 && left < expiresIn {
			expiresIn = left
		}
	}
	sessionID := doubaoRandomHex(16)
	s.mu.Lock()
	s.sessions[sessionID] = &doubaoQRSession{
		csrfToken: csrfToken,
		qrToken:   qrResp.Data.Token,
		cookies:   cookies,
		createdAt: time.Now(),
	}
	s.mu.Unlock()
	return &DoubaoQRStartResult{SessionID: sessionID, QRCodeBase64: b64, ExpiresIn: expiresIn}, nil
}

// Poll 查询一次扫码状态。confirmed 时跟随 redirect_url 收集会话 cookie 并返回凭据。
func (s *DoubaoQRLoginService) Poll(ctx context.Context, sessionID string) (*DoubaoQRPollResult, error) {
	if s == nil {
		return &DoubaoQRPollResult{Status: DoubaoQRStatusError, Message: "service unavailable"}, nil
	}
	s.mu.Lock()
	sess := s.sessions[sessionID]
	s.mu.Unlock()
	if sess == nil {
		return &DoubaoQRPollResult{Status: DoubaoQRStatusExpired, Message: "qr session not found or expired"}, nil
	}
	// 整个 Poll 持会话锁：同一二维码的并发轮询串行执行，保护 sess.cookies
	// 与 sess.done（前端重试/多标签页会并发打进来）。
	sess.sessionMu.Lock()
	defer sess.sessionMu.Unlock()
	if time.Since(sess.createdAt) > doubaoQRSessionTTL {
		return &DoubaoQRPollResult{Status: DoubaoQRStatusExpired, Message: "qr code expired"}, nil
	}
	// 已完成的会话直接回放结果（前端网络重试时不再重复跟随 redirect）。
	if sess.done != nil {
		return sess.done, nil
	}

	pollURL := DefaultDoubaoBaseURL + "/passport/web/check_qrconnect/?next=" +
		url.QueryEscape(doubaoQRNextURL) + "&token=" + url.QueryEscape(sess.qrToken) + "&aid=" + doubaoAID
	body, _, err := s.doubaoQRGet(ctx, pollURL, sess.csrfToken, sess.cookies, 0)
	if err != nil {
		return &DoubaoQRPollResult{Status: DoubaoQRStatusError, Message: err.Error()}, nil
	}
	var pollResp struct {
		Message string `json:"message"`
		Data    struct {
			ErrorCode   int    `json:"error_code"`
			Status      string `json:"status"`
			RedirectURL string `json:"redirect_url"`
			Description string `json:"description"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &pollResp); err != nil {
		return &DoubaoQRPollResult{Status: DoubaoQRStatusError, Message: "invalid poll response"}, nil
	}
	if pollResp.Data.ErrorCode != 0 || (pollResp.Message != "" && pollResp.Message != "success") {
		desc := strings.ToLower(pollResp.Data.Description)
		if strings.Contains(desc, "expired") || strings.Contains(desc, "过期") {
			return &DoubaoQRPollResult{Status: DoubaoQRStatusExpired, Message: pollResp.Data.Description}, nil
		}
		// 上游瞬时错误：保持等待语义，前端下一轮继续 poll。
		return &DoubaoQRPollResult{Status: DoubaoQRStatusWaiting, Message: pollResp.Data.Description}, nil
	}

	result := &DoubaoQRPollResult{}
	switch pollResp.Data.Status {
	case "new":
		result.Status = DoubaoQRStatusWaiting
	case "scanned":
		result.Status = DoubaoQRStatusScanned
		result.Message = "scanned, confirm on your phone"
	case "expired":
		result.Status = DoubaoQRStatusExpired
		result.Message = "qr code expired"
	case "confirmed":
		creds, followErr := s.followDoubaoRedirect(ctx, pollResp.Data.RedirectURL, sess.cookies)
		if followErr != nil {
			slog.Warn("doubao qr redirect follow failed", "error", followErr)
		}
		if creds == nil || creds.SessionID == "" {
			result.Status = DoubaoQRStatusError
			result.Message = "login confirmed but sessionid missing; please retry"
			break
		}
		result.Status = DoubaoQRStatusOK
		result.Message = "login success"
		result.Credentials = creds
		// 整个 Poll 已持有 sess.sessionMu，done 字段统一在此锁下读写。
		sess.done = result
	default:
		result.Status = DoubaoQRStatusWaiting
	}
	if result.Status == DoubaoQRStatusExpired {
		s.Cancel(sessionID)
	}
	return result, nil
}

// Cancel 丢弃扫码会话（前端关闭弹窗时调用）。
func (s *DoubaoQRLoginService) Cancel(sessionID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.sessions, sessionID)
	s.mu.Unlock()
}

// followDoubaoRedirect 手动逐跳跟随登录 redirect，收集每一跳的 Set-Cookie。
//
// 不用 net/http 自动重定向：必须拿到中间跳的 Set-Cookie（sessionid 往往在
// 第一跳就下发），且要过出站 URL 白名单策略。
func (s *DoubaoQRLoginService) followDoubaoRedirect(ctx context.Context, redirectURL string, cookies map[string]string) (*DoubaoQRCredentials, error) {
	if strings.TrimSpace(redirectURL) == "" {
		return doubaoQRCredsFromJar(cookies), nil
	}
	current := redirectURL
	for hop := 0; hop < doubaoQRMaxRedirectHops; hop++ {
		_, location, err := s.doubaoQRGet(ctx, current, "", cookies, hop)
		if err != nil {
			return doubaoQRCredsFromJar(cookies), err
		}
		if location == "" {
			break
		}
		base, parseErr := url.Parse(current)
		if parseErr != nil {
			break
		}
		next, resolveErr := base.Parse(location)
		if resolveErr != nil {
			break
		}
		current = next.String()
	}
	return doubaoQRCredsFromJar(cookies), nil
}

// doubaoQRGet 发一次 GET；返回 body、下一跳 Location（仅 3xx）、error。
// 自动把响应 Set-Cookie 合并进 jar，并在每个请求上带全量 Cookie 头。
// hops 参数仅用于给重定向链设置更宽松的超时上限。
func (s *DoubaoQRLoginService) doubaoQRGet(ctx context.Context, rawURL, csrfToken string, jar map[string]string, hops int) ([]byte, string, error) {
	validated, err := cnValidateProbeURL(s.cfg, rawURL)
	if err != nil {
		return nil, "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, doubaoQRTimeout+time.Duration(hops)*time.Second)
	defer cancel()
	// 强制 scheme=https + 豆包官方 host：qr 登录链路不能依赖全局 allowlist 开关，
	// 否则上游 redirect_url 在默认配置（allowlist.enabled=false）下可指向内网（SSRF）。
	if err := validateDoubaoQRURL(validated); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, validated, nil)
	if err != nil {
		return nil, "", err
	}
	req = req.WithContext(WithHTTPUpstreamRedirectsDisabled(req.Context()))
	req.Header.Set("User-Agent", doubaoQRUserAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Referer", "https://www.doubao.com/chat/login")
	req.Header.Set("Origin", "https://www.doubao.com")
	if csrfToken != "" {
		req.Header.Set("x-tt-passport-csrf-token", csrfToken)
	}
	if cookie := doubaoSerializeCookieJar(jar); cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := s.httpUpstream.Do(req, "", 0, 1)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	for _, raw := range resp.Header.Values("Set-Cookie") {
		part := strings.SplitN(raw, ";", 2)[0]
		if idx := strings.IndexByte(part, '='); idx > 0 {
			jar[strings.TrimSpace(part[:idx])] = strings.TrimSpace(part[idx+1:])
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return body, resp.Header.Get("Location"), nil
	}
	if resp.StatusCode >= 400 {
		return body, "", fmt.Errorf("doubao qr HTTP %d: %s", resp.StatusCode, string(body))
	}
	return body, "", nil
}

// validateDoubaoQRURL 对扫码登录链路强制 https + 豆包官方域名。
// 这是独立于 security.url_allowlist 的硬约束：redirect_url 来自上游响应，
// 在默认（白名单关闭）配置下必须防止被导向内网或任意第三方主机。
func validateDoubaoQRURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("doubao qr url parse failed: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("doubao qr url must use https, got %q", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "www.doubao.com", "doubao.com", "passport.doubao.com":
		return nil
	default:
		return fmt.Errorf("doubao qr url host %q is not allowed", host)
	}
}

func doubaoSerializeCookieJar(jar map[string]string) string {
	if len(jar) == 0 {
		return ""
	}
	parts := make([]string, 0, len(jar))
	for k, v := range jar {
		parts = append(parts, k+"="+v)
	}
	// map 顺序不稳定但对 Cookie 头无影响；排序仅为便于排查。
	sortStrings(parts)
	return strings.Join(parts, "; ")
}

func doubaoQRCredsFromJar(jar map[string]string) *DoubaoQRCredentials {
	sessionID := firstDoubaoCookie(jar, "sessionid", "sessionid_ss", "sid_tt")
	if sessionID == "" {
		return nil
	}
	return &DoubaoQRCredentials{
		Cookie:    doubaoSerializeCookieJar(jar),
		SessionID: sessionID,
		UID:       firstDoubaoCookie(jar, "uid", "uid_tt"),
		WebID:     firstDoubaoCookie(jar, "web_id"),
		TeaUUID:   firstDoubaoCookie(jar, "tea_uuid"),
	}
}

func firstDoubaoCookie(jar map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(jar[k]); v != "" {
			return v
		}
	}
	return ""
}

func doubaoRandomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(buf)
}

// gc 清理过期会话（每次 Start 顺带做一次，避免常驻 goroutine）。
func (s *DoubaoQRLoginService) gc() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.sessions {
		if time.Since(sess.createdAt) > doubaoQRSessionTTL {
			delete(s.sessions, id)
		}
	}
}

// sortStrings 就地排序（避免为两行代码引入 sort import 冲突）。
func sortStrings(v []string) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j] < v[j-1]; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}
