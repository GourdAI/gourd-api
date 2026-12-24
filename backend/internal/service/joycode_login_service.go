package service

// joycode_login_service.go JoyCode 浏览器授权登录（对齐官方 JoyCode 桌面端流程，纯服务端）。
//
// 官方流程（2026-12-10 逆向 joycode-desktop main.js + joycode.jd.com 登录页 bundle 实测）：
//  1. 初始化：GET https://joycode-api.jd.com/api/saas/user/v2/userInfo（ptKey/loginType 头留空）
//     → 401 响应体 data.loginUrl（https://joycode.jd.com/portal/login）+ data.loginType（PIN_JD_CLOUD）。
//  2. 用户在浏览器打开 loginUrl 完成京东登录授权；门户页检测到 IDE 回跳参数后，
//     302 到 http://127.0.0.1:<port>/?pt_key=...&authPort=&authKey=&ideAppName=JoyCode&fromIde=ide&...
//     （回调端口是桌面端临时监听的）。
//  3. 桌面端从回调 URL 取 pt_key，再调 userInfo（带 ptKey/loginType/tenant 头）验证并补
//     userId/tenant/colorBaseUrl 后落盘 auth.json。
//
// 本服务的凭据回收有两条路（与官方桌面端逐参数对齐）：
//
//  A. 自动回调（半自动·免粘贴，需部署在本机/已映射端口）：StartLogin 生成 authKey 并
//     拼出带 ideAppName/fromIde/authPort/authKey 的完整授权 URL；用户在浏览器完成京东
//     登录后门户 302 到 http://127.0.0.1:<authPort>/?pt_key=...，浏览器把它打到部署侧
//     映射的同端口（docker -p 127.0.0.1:<authPort>:<authPort>），本服务在该端口临时
//     监听收回调 → 校验 authKey → userInfo 验证 → 会话置 completed；前端轮询
//     PollLogin 拿到凭据自动回填（对齐 WorkBuddy 的「浏览器登录 → 轮询拿凭据」体验）。
//  B. 粘贴兜底（任意部署位置可用）：用户把浏览器地址栏整串粘贴回来（SubmitCallback），
//     与 Trae 浏览器登录同一范式。
//
// ptKey 无刷新接口（auth.json 里 refresh_token 与 access_token 同值），过期需重新走本登录。

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// joycodeLoginAPIBase 登录初始化/身份校验的 SaaS API 域（与聊天 color 网关分离）。
	joycodeLoginAPIBase = "https://joycode-api.jd.com"
	// joycodeLoginUserInfoPath userInfo 契约路径（登录初始化 + 凭据校验共用）。
	joycodeLoginUserInfoPath = "/api/saas/user/v2/userInfo"
	// joycodeLoginPendingTTL 一次登录会话的有效期。
	joycodeLoginPendingTTL = 10 * time.Minute
	// joycodeLoginTimeout 单次上游调用上限。
	joycodeLoginTimeout = 15 * time.Second
	// joycodeLoginMaxBody userInfo 响应读取上限。
	joycodeLoginMaxBody int64 = 1 << 20
	// joycodeLoginCallbackHost 自动回调监听地址。容器部署必须绑 0.0.0.0：
	// Docker 端口映射把宿主机回环流量 DNAT 到容器 eth0 地址，绑 127.0.0.1 时
	// 宿主机浏览器（门户 302 的回跳目标）会连不上。安全边界由 compose 侧把
	// 端口映射限制在 127.0.0.1 + authKey 校验兜底。
	// JoyCode 门户对 ideAppName=JoyCode&fromIde=ide 的授权固定 302 到 127.0.0.1（与
	// 官方桌面端一致），浏览器访问的是宿主机回环；容器内必须监听 0.0.0.0 才能收到。
	joycodeLoginCallbackHost = "0.0.0.0"
	// joycodeLoginCallbackPortBase / joycodeLoginCallbackPortSpan 自动回调端口池：
	// 从 base 开始向后找空闲端口（部署侧需按同范围做 127.0.0.1 端口映射）。
	joycodeLoginCallbackPortBase = 39200
	joycodeLoginCallbackPortSpan = 100
)

var joycodeLoginUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36 JoyCode/" + defaultJoycodeClientVersion

// JoycodeLoginService JoyCode 浏览器授权登录会话管理。
type JoycodeLoginService struct {
	httpUpstream HTTPUpstream
	cfg          *config.Config

	mu      sync.Mutex
	pending map[string]*joycodeLoginPending
	// listeners 是已启动的自动回调监听器（port → listener），用于 GC 时一并关闭。
	listeners map[int]net.Listener
}

// joycodeLoginPending 一次进行中的登录会话。
type joycodeLoginPending struct {
	LoginURL string
	Deadline time.Time
	// AuthKey 是本次会话的回跳校验密钥（门户 302 原样带回，桌面端同款校验）。
	AuthKey string
	// CallbackPort 是本次会话的自动回调端口（0 = 未启用自动回调）。
	CallbackPort int
	// CallbackURL 是收回调后拼出的完整回调 URL（供前端展示/排查）。
	CallbackURL string
	// Completed 在收到合法回调并通过 userInfo 校验后置位；PollLogin 据此返回凭据。
	Completed bool
	// Credentials 是校验通过后的完整凭据。
	Credentials *JoycodeLoginCredentials
	// VerifyErr 是回调凭据校验失败的原因（非空时 PollLogin 直接报错，不再重试）。
	VerifyErr error
}

// NewJoycodeLoginService 构造登录服务。
func NewJoycodeLoginService(httpUpstream HTTPUpstream, cfg *config.Config) *JoycodeLoginService {
	return &JoycodeLoginService{
		httpUpstream: httpUpstream,
		cfg:          cfg,
		pending:      map[string]*joycodeLoginPending{},
		listeners:    map[int]net.Listener{},
	}
}

// JoycodeLoginStartResult StartLogin 的返回值。
// NeedsPaste 恒为 true（粘贴兜底始终可用）；CallbackPort > 0 表示自动回调已就绪，
// 前端可据此走「轮询等回调」的半自动体验。
type JoycodeLoginStartResult struct {
	LoginID      string `json:"login_id"`
	LoginURL     string `json:"login_url"`
	LoginType    string `json:"login_type"`
	Tenant       string `json:"tenant,omitempty"`
	ExpiresAt    int64  `json:"expires_at"`
	NeedsPaste   bool   `json:"needs_paste"`
	CallbackPort int    `json:"callback_port,omitempty"`
	AuthKey      string `json:"auth_key,omitempty"`
}

// JoycodeLoginCredentials 登录完成后的凭据（键名与 NormalizeJoycodeCredentials 规范一致）。
type JoycodeLoginCredentials struct {
	PtKey     string `json:"ptKey"`
	LoginType string `json:"loginType,omitempty"`
	Tenant    string `json:"tenant,omitempty"`
	UserID    string `json:"userId,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
	RealName  string `json:"real_name,omitempty"`
	Mobile    string `json:"mobile,omitempty"`
}

// JoycodeLoginResult SubmitCallback 的完成态载荷。
type JoycodeLoginResult struct {
	Status      string                    `json:"status"` // completed
	Credentials *JoycodeLoginCredentials  `json:"credentials,omitempty"`
}

// StartLogin 发起一次浏览器授权登录：初始化拿官方 loginUrl，登记会话。
// 同时生成 authKey、挑选空闲回调端口并启动临时监听（自动回调路径）；监听启动
// 失败不阻断登录（降级为纯粘贴模式，CallbackPort=0）。
func (s *JoycodeLoginService) StartLogin(ctx context.Context) (*JoycodeLoginStartResult, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, infraerrors.New(http.StatusInternalServerError, "JOYCODE_LOGIN_NOT_CONFIGURED", "joycode login service is not configured")
	}
	s.mu.Lock()
	s.gcLocked()
	s.mu.Unlock()
	loginURL, loginType, err := s.fetchLoginInfo(ctx)
	if err != nil {
		return nil, err
	}
	loginID := "joycode-login-" + doubaoRandomHex(12)
	authKey := doubaoRandomHex(24)
	deadline := time.Now().Add(joycodeLoginPendingTTL)

	// 自动回调：挑空闲端口并启动临时监听（对齐官方桌面端的 authPort/authKey 机制）。
	// 监听登记与会话登记必须在同一次持锁内完成：分两步时，先起的 serveCallback
	// goroutine 可能在会话挂进 pending 之前就收到浏览器回跳（loginIDByCallbackPort
	// 查不到会话 → 404），或登记前的空窗被并发 GC 误判。
	callbackPort := 0
	var callbackListener net.Listener
	if port, listener, listenErr := s.startCallbackListener(); listenErr == nil {
		callbackPort = port
		callbackListener = listener
	}

	// 授权 URL 拼上 IDE 回跳参数（与官方桌面端 qke() 逐参数一致）：门户检测到
	// ideAppName=JoyCode&fromIde=ide 后，登录完成才 302 到 127.0.0.1:<port>。
	callbackPortLabel := ""
	if callbackPort > 0 {
		callbackPortLabel = strconv.Itoa(callbackPort)
	}
	// loginUrl 由上游签发，可能自带 query（如 ?returnUrl=...）：此时追加参数
	// 必须用 &，直接拼 "?" 会产出双问号、把后续参数并进上一个参数的值里。
	sep := "?"
	if strings.Contains(loginURL, "?") {
		sep = "&"
	}
	loginURLWithParams := loginURL + sep + "ideAppName=JoyCode&fromIde=ide&redirect=0"
	if callbackPort > 0 {
		loginURLWithParams += "&authPort=" + callbackPortLabel + "&authKey=" + authKey
	}

	s.mu.Lock()
	if callbackListener != nil {
		s.listeners[callbackPort] = callbackListener
	}
	s.pending[loginID] = &joycodeLoginPending{
		LoginURL:     loginURLWithParams,
		Deadline:     deadline,
		AuthKey:      authKey,
		CallbackPort: callbackPort,
	}
	s.mu.Unlock()
	return &JoycodeLoginStartResult{
		LoginID:      loginID,
		LoginURL:     loginURLWithParams,
		LoginType:    loginType,
		ExpiresAt:    deadline.Unix(),
		NeedsPaste:   true,
		CallbackPort: callbackPort,
		AuthKey:      authKey,
	}, nil
}

// PollLogin 轮询一次登录结果（前端每 ~2.5s 调一次，对齐 WorkBuddy 轮询体验）：
//   - completed → 返回凭据（会话一次性消费）；
//   - pending   → 用户尚未在浏览器完成登录（或回调校验仍在途）；
//   - 会话不存在/已过期 → 404/410（前端停轮询）。
//
// 回调凭据校验失败（VerifyErr 非空）时直接上抛该错误，避免前端空转到超时。
func (s *JoycodeLoginService) PollLogin(ctx context.Context, loginID string) (*JoycodeLoginResult, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, infraerrors.New(http.StatusInternalServerError, "JOYCODE_LOGIN_NOT_CONFIGURED", "joycode login service is not configured")
	}
	loginID = strings.TrimSpace(loginID)
	if loginID == "" {
		return nil, infraerrors.New(http.StatusBadRequest, "JOYCODE_LOGIN_ID_REQUIRED", "login_id is required")
	}
	s.mu.Lock()
	session, found := s.pending[loginID]
	expired := found && time.Now().After(session.Deadline)
	if expired {
		s.releaseSessionLocked(loginID, session)
	}
	// 会话字段（Completed / Credentials / VerifyErr）由回调 goroutine 在
	// HandleCallback 里写入，必须在持锁时快照，否则与回调并发时构成数据竞争。
	var (
		verifyErr   error
		completed   bool
		credentials *JoycodeLoginCredentials
	)
	if found && !expired && session != nil {
		verifyErr = session.VerifyErr
		completed = session.Completed
		credentials = session.Credentials
	}
	s.mu.Unlock()
	if expired {
		return nil, infraerrors.New(http.StatusGone, "JOYCODE_LOGIN_EXPIRED", "login session expired, restart login")
	}
	if !found {
		return nil, infraerrors.New(http.StatusNotFound, "JOYCODE_LOGIN_NOT_FOUND", "login session not found (service restarted or already completed), restart login")
	}
	if verifyErr != nil {
		return nil, verifyErr
	}
	if !completed || credentials == nil {
		return &JoycodeLoginResult{Status: "pending"}, nil
	}
	// 一次性消费：成功即停监听并删会话。
	s.finishSession(loginID, session)
	return &JoycodeLoginResult{Status: "completed", Credentials: credentials}, nil
}

// releaseSessionLocked 删除会话并关闭其自动回调监听（调用方需持有 s.mu）。
func (s *JoycodeLoginService) releaseSessionLocked(loginID string, session *joycodeLoginPending) {
	delete(s.pending, loginID)
	if session == nil || session.CallbackPort <= 0 {
		return
	}
	if listener, ok := s.listeners[session.CallbackPort]; ok {
		delete(s.listeners, session.CallbackPort)
		_ = listener.Close()
	}
}

// finishSession 结束一次登录会话（停自动回调监听 + 删除会话），幂等。
func (s *JoycodeLoginService) finishSession(loginID string, session *joycodeLoginPending) {
	s.mu.Lock()
	s.releaseSessionLocked(loginID, session)
	s.mu.Unlock()
}

// SubmitCallback 处理用户粘贴回来的回调 URL：取 pt_key → userInfo 验证并补身份 → 回传凭据。
// 会话一次性消费（成功即删除）；URL 里没有 pt_key 时不消耗会话（允许重贴）。
func (s *JoycodeLoginService) SubmitCallback(ctx context.Context, loginID, pastedURL string) (*JoycodeLoginResult, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, infraerrors.New(http.StatusInternalServerError, "JOYCODE_LOGIN_NOT_CONFIGURED", "joycode login service is not configured")
	}
	loginID = strings.TrimSpace(loginID)
	if loginID == "" {
		return nil, infraerrors.New(http.StatusBadRequest, "JOYCODE_LOGIN_ID_REQUIRED", "login_id is required")
	}
	s.mu.Lock()
	session, found := s.pending[loginID]
	expired := found && time.Now().After(session.Deadline)
	if expired {
		// 必须连同回调监听一起释放：只删会话会把监听端口泄漏到下一次 StartLogin
		// 的 gc（gcLocked 只扫 pending），端口池会被耗尽。
		s.releaseSessionLocked(loginID, session)
	}
	s.mu.Unlock()
	if expired {
		return nil, infraerrors.New(http.StatusGone, "JOYCODE_LOGIN_EXPIRED", "login session expired, restart login")
	}
	if !found {
		return nil, infraerrors.New(http.StatusNotFound, "JOYCODE_LOGIN_NOT_FOUND", "login session not found (service restarted or already completed), restart login")
	}
	ptKey, loginType, tenant, err := joycodeParseCallbackCredential(pastedURL)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadRequest, "JOYCODE_LOGIN_CALLBACK_INVALID", "%v", err)
	}
	creds, verifyErr := s.verifyCredential(ctx, ptKey, loginType, tenant)
	if verifyErr != nil {
		return nil, verifyErr
	}
	// 会话一次性消费（含停掉自动回调监听）。
	s.finishSession(loginID, session)
	return &JoycodeLoginResult{Status: "completed", Credentials: creds}, nil
}

// joycodeCallbackResult 自动回调处理结果（供单测断言，不落 HTTP）。
type joycodeCallbackResult struct {
	Status  int    `json:"status"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// HandleCallback 处理打到自动回调端口的浏览器回跳（GET /?pt_key=...&authKey=...）。
// 校验 authKey 与会话匹配后，用 pt_key 调 userInfo 验证并补齐凭据，成功后把会话置为
// completed（前端轮询即取到凭据）。门户回跳只带 pt_key/authKey 等参数、不带 login_id，
// 因此 loginID 由调用方（serveCallback）按回调端口反查。
// 返回给浏览器的页面只是「可以关闭本窗口」的提示，不参与后续流程。
func (s *JoycodeLoginService) HandleCallback(loginID string, query url.Values) joycodeCallbackResult {
	if s == nil {
		return joycodeCallbackResult{Status: http.StatusInternalServerError, Message: "service not available"}
	}
	ptKey := strings.TrimSpace(query.Get("pt_key"))
	if ptKey == "" {
		return joycodeCallbackResult{Status: http.StatusBadRequest, Message: "missing pt_key"}
	}
	s.mu.Lock()
	session, found := s.pending[loginID]
	var authKey string
	if found {
		authKey = session.AuthKey
	}
	s.mu.Unlock()
	if !found {
		return joycodeCallbackResult{Status: http.StatusNotFound, Message: "login session not found or expired"}
	}
	if authKey == "" || query.Get("authKey") != authKey {
		return joycodeCallbackResult{Status: http.StatusForbidden, Message: "authKey mismatch"}
	}
	// 回调凭据校验：复用 SubmitCallback 同一套 verifyCredential + 凭据补齐逻辑。
	loginType := strings.TrimSpace(query.Get("loginType"))
	tenant := strings.TrimSpace(query.Get("tenant"))
	creds, verifyErr := s.verifyCredential(context.Background(), ptKey, loginType, tenant)
	if verifyErr != nil {
		s.mu.Lock()
		if session, ok := s.pending[loginID]; ok {
			session.VerifyErr = verifyErr
		}
		s.mu.Unlock()
		return joycodeCallbackResult{Status: http.StatusBadGateway, Message: verifyErr.Error()}
	}
	s.mu.Lock()
	if session, ok := s.pending[loginID]; ok {
		session.Completed = true
		session.Credentials = creds
		session.VerifyErr = nil
	}
	s.mu.Unlock()
	return joycodeCallbackResult{Status: http.StatusOK, OK: true, Message: "login completed"}
}

// startCallbackListener 从端口池挑一个空闲端口并启动临时回调监听（后台 goroutine
// 处理请求）。全部端口被占或系统不允许监听时返回错误（调用方降级为纯粘贴模式）。
func (s *JoycodeLoginService) startCallbackListener() (int, net.Listener, error) {
	for port := joycodeLoginCallbackPortBase; port < joycodeLoginCallbackPortBase+joycodeLoginCallbackPortSpan; port++ {
		listener, err := net.Listen("tcp", joycodeLoginCallbackHost+":"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		go s.serveCallback(listener, port)
		return port, listener, nil
	}
	return 0, nil, fmt.Errorf("no free callback port in %d-%d",
		joycodeLoginCallbackPortBase, joycodeLoginCallbackPortBase+joycodeLoginCallbackPortSpan-1)
}

// serveCallback 在回调端口上循环处理浏览器回跳请求。门户回跳是 GET /?pt_key=...，
// 浏览器附带的 favicon 等杂散请求直接忽略。listener 被 Close 后循环自然退出。
func (s *JoycodeLoginService) serveCallback(listener net.Listener, port int) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go s.handleCallbackConn(conn, port)
	}
}

func (s *JoycodeLoginService) handleCallbackConn(conn net.Conn, port int) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	req, err := http.ReadRequest(bufio.NewReader(conn))
	if err != nil || req.Method != http.MethodGet {
		return
	}
	query, _ := url.ParseQuery(req.URL.RawQuery)
	loginID := s.loginIDByCallbackPort(port)
	result := s.HandleCallback(loginID, query)
	body := joycodeCallbackHTML(result)
	resp := &http.Response{
		StatusCode:    result.Status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{},
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
	}
	resp.Header.Set("Content-Type", "text/html; charset=utf-8")
	_ = resp.Write(conn)
}

// loginIDByCallbackPort 反查占用某回调端口的登录会话（门户回跳不带 login_id）。
func (s *JoycodeLoginService) loginIDByCallbackPort(port int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for loginID, session := range s.pending {
		if session != nil && session.CallbackPort == port {
			return loginID
		}
	}
	return ""
}

// joycodeCallbackHTML 回调成功/失败时回给浏览器的极简提示页。
func joycodeCallbackHTML(result joycodeCallbackResult) string {
	if result.OK {
		return "<!doctype html><html><head><meta charset=\"utf-8\"><title>JoyCode 登录</title></head>" +
			"<body style=\"font-family:sans-serif;padding:40px;text-align:center\">" +
			"<h2>JoyCode 登录成功</h2><p>凭据已自动回填到管理台，可以关闭本窗口。</p></body></html>"
	}
	return "<!doctype html><html><head><meta charset=\"utf-8\"><title>JoyCode 登录</title></head>" +
		"<body style=\"font-family:sans-serif;padding:40px;text-align:center\">" +
		"<h2>JoyCode 登录未完成</h2><p>" + joycodeEscapeCallbackText(result.Message) + "</p>" +
		"<p>请回到管理台重试，或把浏览器地址栏链接粘贴回来完成登录。</p></body></html>"
}

func joycodeEscapeCallbackText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CancelLogin 主动结束一次登录会话（幂等；同时停掉自动回调监听）。
func (s *JoycodeLoginService) CancelLogin(loginID string) error {
	if s == nil {
		return infraerrors.New(http.StatusInternalServerError, "JOYCODE_LOGIN_NOT_CONFIGURED", "joycode login service is not configured")
	}
	loginID = strings.TrimSpace(loginID)
	if loginID == "" {
		return infraerrors.New(http.StatusBadRequest, "JOYCODE_LOGIN_ID_REQUIRED", "login_id is required")
	}
	s.mu.Lock()
	session := s.pending[loginID]
	delete(s.pending, loginID)
	var listener net.Listener
	if session != nil && session.CallbackPort > 0 {
		listener = s.listeners[session.CallbackPort]
		delete(s.listeners, session.CallbackPort)
	}
	s.mu.Unlock()
	if listener != nil {
		_ = listener.Close()
	}
	return nil
}

// gcLocked 清理过期会话及其自动回调监听（调用方需持有 s.mu；Start 顺带调用，避免常驻 goroutine）。
//
// 注意：这里不做「监听还在但会话已不存在」的孤儿清扫——StartLogin 是先注册监听
// 再挂会话，两步之间并发进来的 StartLogin 会把刚注册、尚未挂会话的监听误关。
func (s *JoycodeLoginService) gcLocked() {
	now := time.Now()
	for id, p := range s.pending {
		if now.After(p.Deadline) {
			s.releaseSessionLocked(id, p)
		}
	}
}

// fetchLoginInfo 复刻桌面端 prepareLogin：GET userInfo（鉴权头留空），
// 401 响应体里取官方 loginUrl / loginType。
func (s *JoycodeLoginService) fetchLoginInfo(ctx context.Context) (loginURL, loginType string, err error) {
	target := joycodeLoginAPIBase + joycodeLoginUserInfoPath
	validated, err := cnValidateProbeURL(s.cfg, target)
	if err != nil {
		return "", "", infraerrors.Newf(http.StatusForbidden, "JOYCODE_LOGIN_URL_REJECTED", "%v", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, joycodeLoginTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, validated, nil)
	if err != nil {
		return "", "", infraerrors.Newf(http.StatusInternalServerError, "JOYCODE_LOGIN_REQUEST_FAILED", "%v", err)
	}
	req.Header.Set("User-Agent", joycodeLoginUserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("ptKey", "")
	req.Header.Set("loginType", "")
	resp, err := s.httpUpstream.Do(req, "", 0, 1)
	if err != nil {
		return "", "", infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_TRANSPORT_FAILED", "%v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, joycodeLoginMaxBody))
	if err != nil {
		return "", "", infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_READ_FAILED", "%v", err)
	}
	var parsed struct {
		Code int    `json:"code"`
		Data struct {
			LoginURL  string `json:"loginUrl"`
			LoginType string `json:"loginType"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", "", infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_BAD_RESPONSE", "parse userInfo: %v", err)
	}
	// 未登录（code=401 或 HTTP 401）正是预期路径：loginUrl 在 data 里。
	if strings.TrimSpace(parsed.Data.LoginURL) == "" {
		return "", "", infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_NO_LOGIN_URL",
			"userInfo did not return loginUrl (http=%d body=%s)", resp.StatusCode, joycodeTruncate(string(raw), 200))
	}
	parsedURL, parseErr := url.Parse(parsed.Data.LoginURL)
	if parseErr != nil || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") {
		return "", "", infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_BAD_LOGIN_URL", "invalid loginUrl %q", parsed.Data.LoginURL)
	}
	lType := strings.TrimSpace(parsed.Data.LoginType)
	if lType == "" {
		lType = "PIN_JD_CLOUD"
	}
	return parsed.Data.LoginURL, lType, nil
}

// verifyCredential 复刻桌面端 remoteIdentityClient：带 ptKey 调 userInfo，
// 验证凭据有效并补齐 userId / tenant / colorBaseUrl。
func (s *JoycodeLoginService) verifyCredential(ctx context.Context, ptKey, loginType, tenant string) (*JoycodeLoginCredentials, error) {
	target := joycodeLoginAPIBase + joycodeLoginUserInfoPath
	validated, err := cnValidateProbeURL(s.cfg, target)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusForbidden, "JOYCODE_LOGIN_URL_REJECTED", "%v", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, joycodeLoginTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, validated, nil)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusInternalServerError, "JOYCODE_LOGIN_REQUEST_FAILED", "%v", err)
	}
	req.Header.Set("User-Agent", joycodeLoginUserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("ptKey", ptKey)
	if strings.TrimSpace(loginType) == "" {
		loginType = "PIN_JD_CLOUD"
	}
	req.Header.Set("loginType", loginType)
	if t := strings.TrimSpace(tenant); t != "" {
		req.Header.Set("tenant", t)
	}
	resp, err := s.httpUpstream.Do(req, "", 0, 1)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_TRANSPORT_FAILED", "%v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, joycodeLoginMaxBody))
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_READ_FAILED", "%v", err)
	}
	var parsed struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			UserID       string `json:"userId"`
			RealName     string `json:"realName"`
			Mobile       string `json:"mobile"`
			Tenant       string `json:"tenant"`
			ColorBaseURL string `json:"colorBaseUrl"`
			MasterBase   string `json:"masterBaseUrl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_BAD_RESPONSE", "parse userInfo: %v", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || parsed.Code == 401 {
		return nil, infraerrors.New(http.StatusBadRequest, "JOYCODE_LOGIN_PTKEY_INVALID",
			"ptKey rejected by joycode (login failed or already expired); please login again in the browser")
	}
	if parsed.Code != 0 || strings.TrimSpace(parsed.Data.UserID) == "" {
		return nil, infraerrors.Newf(http.StatusBadGateway, "JOYCODE_LOGIN_VERIFY_FAILED",
			"userInfo verify failed (http=%d code=%d msg=%s)", resp.StatusCode, parsed.Code, joycodeTruncate(parsed.Msg, 120))
	}
	creds := &JoycodeLoginCredentials{
		PtKey:     ptKey,
		LoginType: loginType,
		Tenant:    firstNonEmptyJoycode(credsTenant(parsed.Data.Tenant, tenant)),
		UserID:    strings.TrimSpace(parsed.Data.UserID),
		RealName:  strings.TrimSpace(parsed.Data.RealName),
		Mobile:    strings.TrimSpace(parsed.Data.Mobile),
	}
	if cb := strings.TrimSpace(parsed.Data.ColorBaseURL); cb != "" {
		creds.BaseURL = strings.TrimRight(cb, "/")
	}
	return creds, nil
}

// joycodeParseCallbackCredential 从粘贴回来的回调 URL 提取 pt_key / loginType / tenant。
// 兼容两种形态：完整 URL（http://127.0.0.1:<port>/?pt_key=...）或裸 query 串。
func joycodeParseCallbackCredential(pasted string) (ptKey, loginType, tenant string, err error) {
	trimmed := strings.TrimSpace(pasted)
	if trimmed == "" {
		return "", "", "", fmt.Errorf("pasted URL is empty")
	}
	rawQuery := trimmed
	if idx := strings.IndexByte(trimmed, '?'); idx >= 0 {
		rawQuery = trimmed[idx+1:]
	} else if strings.Contains(trimmed, "pt_key=") {
		rawQuery = trimmed
	} else if idx := strings.IndexByte(trimmed, '#'); idx >= 0 {
		rawQuery = trimmed[:idx]
	}
	values, parseErr := url.ParseQuery(rawQuery)
	if parseErr != nil {
		return "", "", "", fmt.Errorf("cannot parse pasted URL as query string")
	}
	ptKey = strings.TrimSpace(values.Get("pt_key"))
	if ptKey == "" {
		ptKey = strings.TrimSpace(values.Get("ptKey"))
	}
	if ptKey == "" {
		return "", "", "", fmt.Errorf("no pt_key in pasted URL — copy the FULL address-bar URL of the 127.0.0.1 callback page")
	}
	if strings.ContainsAny(ptKey, "\r\n") {
		return "", "", "", fmt.Errorf("pt_key contains invalid characters")
	}
	loginType = strings.TrimSpace(values.Get("loginType"))
	if loginType == "" {
		loginType = strings.TrimSpace(values.Get("login_type"))
	}
	tenant = strings.TrimSpace(values.Get("tenant"))
	return ptKey, loginType, tenant, nil
}

func credsTenant(primary, fallback string) string {
	if v := strings.TrimSpace(primary); v != "" {
		return v
	}
	return strings.TrimSpace(fallback)
}

func firstNonEmptyJoycode(v string) string { return strings.TrimSpace(v) }

func joycodeTruncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}