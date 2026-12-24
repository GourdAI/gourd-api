package service

// deveco_login_service.go DevEco 浏览器授权登录（对齐官方 DevEco Code CLI 流程，纯服务端）。
//
// 官方流程（逆向自 deveco-code plugin/deveco/login-service.ts + local-auth-server.ts）：
//  1. CLI 在 127.0.0.1:10101 起临时 HTTP 服务，生成 CSRF nonce（state），打开浏览器：
//     {base}/console/DevEcoIDE/apply?port=10101&appid=1008&code=<state>；
//  2. 用户在华为页面完成登录后，门户 302 到
//     http://127.0.0.1:<port>/callback?tempToken=...&siteId=1&code=<state>（siteId=1 为 CN）；
//  3. CLI 用 tempToken 换长期 jwtToken：
//     GET {base}/authrouter/auth/api/temptoken/check?tempToken=..&site=CN&version=1.0.0&appid=1008
//     （200 响应体即裸 jwtToken 串）；
//  4. jwtToken 校验/换票：GET {base}/authrouter/auth/api/jwToken/check
//     （header refresh=true + jwtToken）→ {status, userInfo:{accessToken, refreshToken, nationalCode, realName}}。
//
// 本服务的凭据回收有两条路（对齐 JoyCode/Trae 范式）：
//
//  A. 自动回调（半自动·免粘贴）：StartLogin 生成 state 并挑空闲端口起临时监听，
//     授权 URL 的 port 参数指向该端口；用户完成华为登录后门户 302 到
//     http://127.0.0.1:<port>/callback?...，浏览器把它打到部署侧映射的同端口
//     （docker -p 127.0.0.1:<port>:<port>），本服务截获 → 校验 code(state) →
//     tempToken 换 jwtToken → jwToken/check 验证 → 会话置 completed；前端轮询
//     PollLogin 拿凭据自动回填。
//  B. 粘贴兜底（任意部署位置可用）：用户把浏览器地址栏整串粘贴回来（SubmitCallback），
//     从 URL 提取 tempToken/siteId 走同一换票链。
//
// 产出凭据 = accessToken + refreshToken + jwtToken + userId/userName + expires_at，
// 与 NormalizeDevEcoCredentials 规范一致；jwtToken 30 天有效，accessToken 30 分钟
// 短票可随时经 jwtToken 刷新（见 deveco_token.go）。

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
	// devecoLoginPendingTTL 一次登录会话的有效期（与 JoyCode 同口径 10 分钟）。
	devecoLoginPendingTTL = 10 * time.Minute
	// devecoLoginTimeout 单次上游调用上限。
	devecoLoginTimeout = 15 * time.Second
	// devecoLoginTempTokenTimeout tempToken 换 jwtToken 的超时（客户端同款 10 分钟窗口内的单次调用）。
	devecoLoginTempTokenTimeout = 30 * time.Second
	// devecoLoginMaxBody 上游响应读取上限。
	devecoLoginMaxBody int64 = 1 << 20
	// devecoLoginCallbackHost 自动回调监听地址（容器部署必须绑 0.0.0.0，
	// 安全边界由 compose 侧把端口映射限制在 127.0.0.1 + state 校验兜底）。
	devecoLoginCallbackHost = "0.0.0.0"
	// devecoCallbackConnDeadline 单个回调连接的处理上限：必须覆盖同步换票链路
	// （tempToken 30s + jwToken/check 15s + 余量），否则旧版 10s deadline 会在
	// 换票完成前掐断连接，浏览器侧表现为 ERR_EMPTY_RESPONSE。
	devecoCallbackConnDeadline = 60 * time.Second
	// devecoCallbackSuccessRedirect 登录成功后浏览器 302 到的提示锚点（相对地址，
	// 落在回调端口本地服务上，无需真实页面；浏览器显示 Location 后即停留在该页）。
	devecoCallbackSuccessRedirect = "/callback?done=1"
	// devecoLoginCallbackPortBase / devecoLoginCallbackPortSpan 自动回调端口池：
	// 与 JoyCode/Trae 共用同一段池（TCP 端口互斥不会撞）。
	devecoLoginCallbackPortBase = 39200
	devecoLoginCallbackPortSpan = 100
)

var devecoLoginUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36 deveco-code/" + defaultDevEcoClientVersion

// DevEcoLoginService DevEco 浏览器授权登录会话管理。
type DevEcoLoginService struct {
	httpUpstream HTTPUpstream
	cfg          *config.Config

	mu      sync.Mutex
	pending map[string]*devecoLoginPending
	// listeners 是已启动的自动回调监听器（port → listener），用于 GC 时一并关闭。
	listeners map[int]net.Listener
}

// devecoLoginPending 一次进行中的登录会话。
type devecoLoginPending struct {
	LoginURL string
	Deadline time.Time
	// State 是本次会话的 CSRF nonce（门户回调原样带回 code 参数）。
	State string
	// CallbackPort 是本次会话的自动回调端口（0 = 未启用自动回调）。
	CallbackPort int
	// Completed 在收到合法回调并换票验证后置位；PollLogin 据此返回凭据。
	Completed bool
	// Credentials 是验证通过后的完整凭据。
	Credentials *DevEcoLoginCredentials
	// VerifyErr 是回调凭据校验失败的原因（非空时 PollLogin 直接报错，不再重试）。
	VerifyErr error
}

// NewDevEcoLoginService 构造登录服务。
func NewDevEcoLoginService(httpUpstream HTTPUpstream, cfg *config.Config) *DevEcoLoginService {
	return &DevEcoLoginService{
		httpUpstream: httpUpstream,
		cfg:          cfg,
		pending:      map[string]*devecoLoginPending{},
		listeners:    map[int]net.Listener{},
	}
}

// DevEcoLoginStartResult StartLogin 的返回值。
// NeedsPaste 恒为 true（粘贴兜底始终可用）；CallbackPort > 0 表示自动回调已就绪。
type DevEcoLoginStartResult struct {
	LoginID      string `json:"login_id"`
	LoginURL     string `json:"login_url"`
	ExpiresAt    int64  `json:"expires_at"`
	NeedsPaste   bool   `json:"needs_paste"`
	CallbackPort int    `json:"callback_port,omitempty"`
	State        string `json:"state,omitempty"`
}

// DevEcoLoginCredentials 登录完成后的凭据（键名与 NormalizeDevEcoCredentials 规范一致）。
type DevEcoLoginCredentials struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken,omitempty"`
	JWTToken     string `json:"jwtToken"`
	UserID       string `json:"userId,omitempty"`
	UserName     string `json:"userName,omitempty"`
	// ExpiresAt accessToken 过期时刻（epoch 毫秒，前端/后端据此提前刷新）。
	ExpiresAtMs int64  `json:"expires_at"`
	RealName    string `json:"real_name,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
}

// DevEcoLoginResult SubmitCallback/PollLogin 的载荷。
type DevEcoLoginResult struct {
	Status      string                  `json:"status"` // completed | pending
	Credentials *DevEcoLoginCredentials `json:"credentials,omitempty"`
}

// StartLogin 发起一次浏览器授权登录：拼官方授权 URL，登记会话。
// 同时生成 state、挑选空闲回调端口并启动临时监听（自动回调路径）；监听启动失败
// 不阻断登录（降级为纯粘贴模式，CallbackPort=0）。
func (s *DevEcoLoginService) StartLogin(ctx context.Context) (*DevEcoLoginStartResult, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, infraerrors.New(http.StatusInternalServerError, "DEVECO_LOGIN_NOT_CONFIGURED", "deveco login service is not configured")
	}
	s.mu.Lock()
	s.gcLocked()
	s.mu.Unlock()

	loginID := "deveco-login-" + doubaoRandomHex(12)
	state := doubaoRandomHex(16)
	deadline := time.Now().Add(devecoLoginPendingTTL)

	// 自动回调：挑空闲端口并启动临时监听。
	callbackPort := 0
	var callbackListener net.Listener
	if port, listener, listenErr := s.startCallbackListener(); listenErr == nil {
		callbackPort = port
		callbackListener = listener
	}
	portLabel := strconv.Itoa(devecoDefaultLoginPort)
	if callbackPort > 0 {
		portLabel = strconv.Itoa(callbackPort)
	}
	loginURL := fmt.Sprintf("%s%s?port=%s&appid=%s&code=%s",
		DefaultDevEcoBaseURL, devecoLoginApplyPath, portLabel, devecoAppID, state)

	s.mu.Lock()
	if callbackListener != nil {
		s.listeners[callbackPort] = callbackListener
	}
	s.pending[loginID] = &devecoLoginPending{
		LoginURL:     loginURL,
		Deadline:     deadline,
		State:        state,
		CallbackPort: callbackPort,
	}
	s.mu.Unlock()
	// 会话与监听器都已登记，现在才启动 accept 循环：回跳到达时 loginIDByCallbackPort 必能命中。
	if callbackListener != nil {
		go s.serveCallback(callbackListener, callbackPort)
	}
	return &DevEcoLoginStartResult{
		LoginID:      loginID,
		LoginURL:     loginURL,
		ExpiresAt:    deadline.Unix(),
		NeedsPaste:   true,
		CallbackPort: callbackPort,
		State:        state,
	}, nil
}

// PollLogin 轮询一次登录结果：completed → 返回凭据（一次性消费）；pending → 继续等；
// 会话不存在/已过期 → 404/410。回调校验失败（VerifyErr）直接上抛。
func (s *DevEcoLoginService) PollLogin(ctx context.Context, loginID string) (*DevEcoLoginResult, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, infraerrors.New(http.StatusInternalServerError, "DEVECO_LOGIN_NOT_CONFIGURED", "deveco login service is not configured")
	}
	loginID = strings.TrimSpace(loginID)
	if loginID == "" {
		return nil, infraerrors.New(http.StatusBadRequest, "DEVECO_LOGIN_ID_REQUIRED", "login_id is required")
	}
	s.mu.Lock()
	session, found := s.pending[loginID]
	expired := found && time.Now().After(session.Deadline)
	if expired {
		s.releaseSessionLocked(loginID, session)
	}
	var (
		verifyErr   error
		completed   bool
		credentials *DevEcoLoginCredentials
	)
	if found && !expired && session != nil {
		verifyErr = session.VerifyErr
		completed = session.Completed
		credentials = session.Credentials
	}
	s.mu.Unlock()
	if expired {
		return nil, infraerrors.New(http.StatusGone, "DEVECO_LOGIN_EXPIRED", "login session expired, restart login")
	}
	if !found {
		return nil, infraerrors.New(http.StatusNotFound, "DEVECO_LOGIN_NOT_FOUND", "login session not found (service restarted or already completed), restart login")
	}
	if verifyErr != nil {
		return nil, verifyErr
	}
	if !completed || credentials == nil {
		return &DevEcoLoginResult{Status: "pending"}, nil
	}
	s.finishSession(loginID, session)
	return &DevEcoLoginResult{Status: "completed", Credentials: credentials}, nil
}

// releaseSessionLocked 删除会话并关闭其自动回调监听（调用方需持有 s.mu）。
func (s *DevEcoLoginService) releaseSessionLocked(loginID string, session *devecoLoginPending) {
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
func (s *DevEcoLoginService) finishSession(loginID string, session *devecoLoginPending) {
	s.mu.Lock()
	s.releaseSessionLocked(loginID, session)
	s.mu.Unlock()
}

// SubmitCallback 处理用户粘贴回来的回调 URL：取 tempToken/siteId/code → 换票验证 → 回传凭据。
// 会话一次性消费（成功即删除）；URL 里没有 tempToken 时不消耗会话（允许重贴）。
func (s *DevEcoLoginService) SubmitCallback(ctx context.Context, loginID, pastedURL string) (*DevEcoLoginResult, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, infraerrors.New(http.StatusInternalServerError, "DEVECO_LOGIN_NOT_CONFIGURED", "deveco login service is not configured")
	}
	loginID = strings.TrimSpace(loginID)
	if loginID == "" {
		return nil, infraerrors.New(http.StatusBadRequest, "DEVECO_LOGIN_ID_REQUIRED", "login_id is required")
	}
	s.mu.Lock()
	session, found := s.pending[loginID]
	expired := found && time.Now().After(session.Deadline)
	if expired {
		s.releaseSessionLocked(loginID, session)
	}
	s.mu.Unlock()
	if expired {
		return nil, infraerrors.New(http.StatusGone, "DEVECO_LOGIN_EXPIRED", "login session expired, restart login")
	}
	if !found {
		return nil, infraerrors.New(http.StatusNotFound, "DEVECO_LOGIN_NOT_FOUND", "login session not found (service restarted or already completed), restart login")
	}
	tempToken, siteID, callbackCode, err := devecoParseCallbackCredentials(pastedURL)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadRequest, "DEVECO_LOGIN_CALLBACK_INVALID", "%v", err)
	}
	// 安全：粘贴路径同样必须校验 state（code），否则任意 tempToken 都能绑定本次会话。
	if strings.TrimSpace(callbackCode) == "" || callbackCode != session.State {
		return nil, infraerrors.New(http.StatusForbidden, "DEVECO_LOGIN_STATE_MISMATCH", "callback state does not match login session")
	}
	if siteID != "1" {
		return nil, infraerrors.Newf(http.StatusBadRequest, "DEVECO_LOGIN_UNSUPPORTED_REGION", "unsupported site %q (only CN siteId=1 is supported)", siteID)
	}
	creds, verifyErr := s.completeLogin(ctx, tempToken)
	if verifyErr != nil {
		return nil, verifyErr
	}
	s.finishSession(loginID, session)
	return &DevEcoLoginResult{Status: "completed", Credentials: creds}, nil
}

// devecoCallbackResult 自动回调处理结果（供单测断言，不落 HTTP）。
type devecoCallbackResult struct {
	Status  int    `json:"status"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// HandleCallback 处理打到自动回调端口的浏览器回跳（GET /callback?tempToken=..&siteId=1&code=..）。
// 校验 code 与会话 state 匹配后走 tempToken 换票链，成功后把会话置为 completed。
// 门户回跳不带 login_id，因此 loginID 由调用方（serveCallback）按回调端口反查。
func (s *DevEcoLoginService) HandleCallback(loginID string, query url.Values) devecoCallbackResult {
	if s == nil {
		return devecoCallbackResult{Status: http.StatusInternalServerError, Message: "service not available"}
	}
	tempToken := strings.TrimSpace(query.Get("tempToken"))
	if tempToken == "" {
		return devecoCallbackResult{Status: http.StatusBadRequest, Message: "missing tempToken"}
	}
	if quit := strings.TrimSpace(query.Get("quit")); quit != "" {
		return devecoCallbackResult{Status: http.StatusForbidden, Message: "login cancelled by user"}
	}
	s.mu.Lock()
	session, found := s.pending[loginID]
	var state string
	expired := found && time.Now().After(session.Deadline)
	if expired {
		s.releaseSessionLocked(loginID, session)
		found = false
	}
	if found {
		state = session.State
	}
	s.mu.Unlock()
	if expired {
		return devecoCallbackResult{Status: http.StatusGone, Message: "login session expired"}
	}
	if !found {
		return devecoCallbackResult{Status: http.StatusNotFound, Message: "login session not found or expired"}
	}
	if state == "" || query.Get("code") != state {
		return devecoCallbackResult{Status: http.StatusForbidden, Message: "state mismatch"}
	}
	if siteID := strings.TrimSpace(query.Get("siteId")); siteID != "1" {
		return devecoCallbackResult{Status: http.StatusBadRequest, Message: "unsupported or missing siteId: " + siteID}
	}
	creds, verifyErr := s.completeLogin(context.Background(), tempToken)
	if verifyErr != nil {
		s.mu.Lock()
		if session, ok := s.pending[loginID]; ok {
			session.VerifyErr = verifyErr
		}
		s.mu.Unlock()
		return devecoCallbackResult{Status: http.StatusBadGateway, Message: verifyErr.Error()}
	}
	s.mu.Lock()
	if session, ok := s.pending[loginID]; ok {
		session.Completed = true
		session.Credentials = creds
		session.VerifyErr = nil
	}
	s.mu.Unlock()
	return devecoCallbackResult{Status: http.StatusOK, OK: true, Message: "login completed"}
}

// completeLogin tempToken → jwtToken → jwToken/check 验证，产出完整凭据。
func (s *DevEcoLoginService) completeLogin(ctx context.Context, tempToken string) (*DevEcoLoginCredentials, error) {
	jwtToken, err := s.exchangeTempToken(ctx, tempToken)
	if err != nil {
		return nil, err
	}
	check, err := s.checkJWTToken(ctx, jwtToken, false)
	if err != nil {
		return nil, err
	}
	if check.NationalCode != "" && check.NationalCode != "CN" {
		return nil, infraerrors.Newf(http.StatusForbidden, "DEVECO_LOGIN_UNSUPPORTED_REGION",
			"account region %s is not supported (DevEco built-in models are CN-only)", check.NationalCode)
	}
	return &DevEcoLoginCredentials{
		AccessToken:  check.AccessToken,
		RefreshToken: check.RefreshToken,
		JWTToken:     jwtToken,
		UserID:       devecoJWTUserID(jwtToken),
		UserName:     devecoJWTUserName(jwtToken),
		ExpiresAtMs:  time.Now().Add(DevEcoAccessTokenTTL).UnixMilli(),
		RealName:     strconv.FormatBool(check.IsRealName),
		CountryCode:  check.NationalCode,
	}, nil
}

// devecoParseCallbackCredentials 从粘贴的回调 URL 提取 tempToken / siteId / code(state)。
// code 用于与会话 state 比对（防 CSRF）；官方回跳形如
// /callback?tempToken=..&siteId=1&code=<state>。
func devecoParseCallbackCredentials(pastedURL string) (tempToken, siteID, code string, err error) {
	trimmed := strings.TrimSpace(pastedURL)
	if trimmed == "" {
		return "", "", "", fmt.Errorf("callback url is empty")
	}
	parsed, parseErr := url.Parse(trimmed)
	if parseErr != nil {
		return "", "", "", fmt.Errorf("invalid callback url: %w", parseErr)
	}
	query := parsed.Query()
	tempToken = strings.TrimSpace(query.Get("tempToken"))
	if tempToken == "" {
		return "", "", "", fmt.Errorf("missing tempToken in callback url")
	}
	return tempToken, strings.TrimSpace(query.Get("siteId")), strings.TrimSpace(query.Get("code")), nil
}

// startCallbackListener 从端口池挑一个空闲端口并监听（不启动 serve goroutine——
// 必须在会话登记到 pending 之后再启动，避免快速回跳先于会话注册到达而丢登录）。
func (s *DevEcoLoginService) startCallbackListener() (int, net.Listener, error) {
	for port := devecoLoginCallbackPortBase; port < devecoLoginCallbackPortBase+devecoLoginCallbackPortSpan; port++ {
		listener, err := net.Listen("tcp", devecoLoginCallbackHost+":"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		return port, listener, nil
	}
	return 0, nil, fmt.Errorf("no free callback port in %d-%d",
		devecoLoginCallbackPortBase, devecoLoginCallbackPortBase+devecoLoginCallbackPortSpan-1)
}

// serveCallback 在回调端口上循环处理浏览器回跳请求（GET 或 POST /callback?...）。
// 华为门户实测用 POST + application/x-www-form-urlencoded body 回传参数（官方
// local-auth-server.ts 同时支持 GET 与 POST），因此两种都必须接。
func (s *DevEcoLoginService) serveCallback(listener net.Listener, port int) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go s.handleCallbackConn(conn, port)
	}
}

// handleCallbackConn 处理单个回调连接。
//
// 关键约束（ERR_EMPTY_RESPONSE 根因）：无论请求方法/路径/解析结果如何，都必须
// 给浏览器写一个完整 HTTP 响应，绝不能静默 return —— 否则浏览器拿到空连接，
// 显示「localhost 未发送任何数据 / ERR_EMPTY_RESPONSE」。换票（tempToken→jwtToken
// →jwToken/check）是同步上游调用，可能超过旧的 10s deadline 导致连接被掐断，
// 因此这里用 devecoCallbackConnDeadline（覆盖最长换票链路 30s+15s+余量）。
func (s *DevEcoLoginService) handleCallbackConn(conn net.Conn, port int) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(devecoCallbackConnDeadline))

	req, err := http.ReadRequest(bufio.NewReader(conn))
	if err != nil {
		// 连请求行都读不出来（预连接/探测/畸形包）：回一个 400，绝不静默关闭。
		writeDevEcoCallbackResponse(conn, http.StatusBadRequest, devecoCallbackHTML(devecoCallbackResult{
			Status: http.StatusBadRequest, Message: "malformed callback request",
		}), false)
		return
	}

	// 安全：只处理官方约定的 /callback 路径，其它路径一律 404（仍要回包）。
	if req.URL.Path != "/callback" {
		writeDevEcoCallbackResponse(conn, http.StatusNotFound, devecoCallbackHTML(devecoCallbackResult{
			Status: http.StatusNotFound, Message: "not found",
		}), false)
		return
	}

	query, _ := url.ParseQuery(req.URL.RawQuery)
	// 成功后的 302 落地页（/callback?done=1）：不再走换票，直接渲染成功提示，
	// 避免浏览器跟随跳转时被当成"缺少 tempToken"的失败回调。
	if query.Get("done") == "1" {
		writeDevEcoCallbackResponse(conn, http.StatusOK, devecoCallbackHTML(devecoCallbackResult{
			Status: http.StatusOK, OK: true, Message: "login completed",
		}), false)
		return
	}
	// 华为门户实测走 POST + form body；与官方 local-auth-server.ts 一致：
	// body 参数优先于 URL query（body 非空时用 body，否则用 query）。
	if req.Method == http.MethodPost {
		formValues, readErr := devecoReadCallbackForm(req)
		if readErr != nil {
			writeDevEcoCallbackResponse(conn, http.StatusBadRequest, devecoCallbackHTML(devecoCallbackResult{
				Status: http.StatusBadRequest, Message: "invalid callback body: " + readErr.Error(),
			}), false)
			return
		}
		if len(formValues) > 0 {
			query = formValues
		}
	} else if req.Method != http.MethodGet {
		writeDevEcoCallbackResponse(conn, http.StatusMethodNotAllowed, devecoCallbackHTML(devecoCallbackResult{
			Status: http.StatusMethodNotAllowed, Message: "method not allowed",
		}), false)
		return
	}

	loginID := s.loginIDByCallbackPort(port)
	result := s.HandleCallback(loginID, query)
	writeDevEcoCallbackResponse(conn, result.Status, devecoCallbackHTML(result), result.OK)
}

// devecoReadCallbackForm 读取 POST body 并解析为 form 值。
// 只接受官方约定的 x-www-form-urlencoded，按 Content-Length 限流，防止恶意超大 body。
func devecoReadCallbackForm(req *http.Request) (url.Values, error) {
	contentType := strings.ToLower(strings.TrimSpace(req.Header.Get("Content-Type")))
	if contentType != "" && !strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		return nil, fmt.Errorf("unsupported content-type %q", contentType)
	}
	if req.ContentLength <= 0 {
		return url.Values{}, nil
	}
	if req.ContentLength > devecoLoginMaxBody {
		return nil, fmt.Errorf("callback body too large (%d bytes)", req.ContentLength)
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, devecoLoginMaxBody))
	if err != nil {
		return nil, fmt.Errorf("read callback body: %w", err)
	}
	return url.ParseQuery(string(body))
}

// writeDevEcoCallbackResponse 统一回写回调响应。
// 成功时按官方范式 302 跳到成功提示页（浏览器能直接看到结果，不留空白）；
// 失败时按状态码回 200 + 提示页（浏览器仍能渲染原因），避免用户只看到错误码页。
func writeDevEcoCallbackResponse(conn net.Conn, status int, body string, ok bool) {
	if ok {
		resp := &http.Response{
			StatusCode:    http.StatusFound,
			Proto:         "HTTP/1.1",
			ProtoMajor:    1,
			ProtoMinor:    1,
			Header:        http.Header{},
			Body:          io.NopCloser(strings.NewReader(body)),
			ContentLength: int64(len(body)),
		}
		resp.Header.Set("Location", devecoCallbackSuccessRedirect)
		resp.Header.Set("Content-Type", "text/html; charset=utf-8")
		resp.Header.Set("Cache-Control", "no-store")
		_ = resp.Write(conn)
		return
	}
	// 失败页统一用 200 渲染，保证浏览器有可见内容（真正的处理状态已通过
	// 后端会话 GetVerifyErr/PollLogin 暴露给管理台）。
	resp := &http.Response{
		StatusCode:    http.StatusOK,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{},
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
	}
	resp.Header.Set("Content-Type", "text/html; charset=utf-8")
	resp.Header.Set("Cache-Control", "no-store")
	_ = resp.Write(conn)
	_ = status // 状态码仅用于内部语义，浏览器侧统一渲染提示页
}

// loginIDByCallbackPort 反查占用某回调端口的登录会话。
func (s *DevEcoLoginService) loginIDByCallbackPort(port int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for loginID, session := range s.pending {
		if session != nil && session.CallbackPort == port {
			return loginID
		}
	}
	return ""
}

// devecoCallbackHTML 回调成功/失败时回给浏览器的极简提示页。
func devecoCallbackHTML(result devecoCallbackResult) string {
	if result.OK {
		return "<!doctype html><html><head><meta charset=\"utf-8\"><title>DevEco 登录</title></head>" +
			"<body style=\"font-family:sans-serif;padding:40px;text-align:center\">" +
			"<h2>DevEco 登录成功</h2><p>凭据已自动回填到管理台，可以关闭本窗口。</p></body></html>"
	}
	return "<!doctype html><html><head><meta charset=\"utf-8\"><title>DevEco 登录</title></head>" +
		"<body style=\"font-family:sans-serif;padding:40px;text-align:center\">" +
		"<h2>DevEco 登录未完成</h2><p>" + devecoEscapeCallbackText(result.Message) + "</p>" +
		"<p>请回到管理台重试，或把浏览器地址栏链接粘贴回来完成登录。</p></body></html>"
}

func devecoEscapeCallbackText(s string) string {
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
func (s *DevEcoLoginService) CancelLogin(loginID string) error {
	if s == nil {
		return infraerrors.New(http.StatusInternalServerError, "DEVECO_LOGIN_NOT_CONFIGURED", "deveco login service is not configured")
	}
	loginID = strings.TrimSpace(loginID)
	if loginID == "" {
		return infraerrors.New(http.StatusBadRequest, "DEVECO_LOGIN_ID_REQUIRED", "login_id is required")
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

// gcLocked 清理过期会话及其自动回调监听（调用方需持有 s.mu）。
func (s *DevEcoLoginService) gcLocked() {
	now := time.Now()
	for id, p := range s.pending {
		if now.After(p.Deadline) {
			s.releaseSessionLocked(id, p)
		}
	}
}

// exchangeTempToken tempToken 换长期 jwtToken（200 响应体即裸 jwtToken 串）。
func (s *DevEcoLoginService) exchangeTempToken(ctx context.Context, tempToken string) (string, error) {
	target := fmt.Sprintf("%s%s?tempToken=%s&site=CN&version=1.0.0&appid=%s",
		DefaultDevEcoBaseURL, devecoTempTokenCheckPath, url.QueryEscape(tempToken), devecoAppID)
	validated, err := cnValidateProbeURL(s.cfg, target)
	if err != nil {
		return "", infraerrors.Newf(http.StatusForbidden, "DEVECO_LOGIN_URL_REJECTED", "%v", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, devecoLoginTempTokenTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, validated, nil)
	if err != nil {
		return "", infraerrors.Newf(http.StatusInternalServerError, "DEVECO_LOGIN_REQUEST_FAILED", "%v", err)
	}
	req.Header.Set("User-Agent", devecoLoginUserAgent)
	req.Header.Set("Accept", "text/plain, */*")

	resp, err := s.httpUpstream.Do(req, "", 0, 1)
	if err != nil {
		return "", infraerrors.Newf(http.StatusBadGateway, "DEVECO_LOGIN_UPSTREAM_FAILED", "tempToken check request failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, devecoLoginMaxBody))
	if err != nil {
		return "", infraerrors.Newf(http.StatusBadGateway, "DEVECO_LOGIN_UPSTREAM_READ_FAILED", "%v", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", infraerrors.Newf(http.StatusBadGateway, "DEVECO_LOGIN_TEMP_TOKEN_REJECTED",
			"tempToken check returned %d: %s", resp.StatusCode, devecoTruncateForError(string(body)))
	}
	jwtToken := strings.TrimSpace(string(body))
	if len(strings.Split(jwtToken, ".")) != 3 {
		return "", infraerrors.New(http.StatusBadGateway, "DEVECO_LOGIN_INVALID_JWT", "auth server returned an invalid jwtToken")
	}
	return jwtToken, nil
}

// devecoTokenCheckInfo jwToken/check 响应中登录所需的字段。
type devecoTokenCheckInfo struct {
	AccessToken  string
	RefreshToken string
	IsRealName   bool
	NationalCode string
}

// checkJWTToken 调 jwToken/check 验证 jwtToken（refresh=false 不轮换）。
func (s *DevEcoLoginService) checkJWTToken(ctx context.Context, jwtToken string, refresh bool) (*devecoTokenCheckInfo, error) {
	target := DefaultDevEcoBaseURL + devecoJWTCheckPath
	validated, err := cnValidateProbeURL(s.cfg, target)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusForbidden, "DEVECO_LOGIN_URL_REJECTED", "%v", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, devecoLoginTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, validated, nil)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusInternalServerError, "DEVECO_LOGIN_REQUEST_FAILED", "%v", err)
	}
	req.Header.Set("User-Agent", devecoLoginUserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("refresh", strconv.FormatBool(refresh))
	req.Header.Set("jwtToken", jwtToken)

	resp, err := s.httpUpstream.Do(req, "", 0, 1)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "DEVECO_LOGIN_UPSTREAM_FAILED", "jwtToken check request failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, devecoLoginMaxBody))
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "DEVECO_LOGIN_UPSTREAM_READ_FAILED", "%v", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, infraerrors.Newf(http.StatusBadGateway, "DEVECO_LOGIN_JWT_REJECTED",
			"jwtToken check returned %d: %s", resp.StatusCode, devecoTruncateForError(string(body)))
	}
	var payload struct {
		Status   bool `json:"status"`
		UserInfo *struct {
			AccessToken  string `json:"accessToken"`
			RefreshToken string `json:"refreshToken"`
			RealName     any    `json:"realName"`
			NationalCode string `json:"nationalCode"`
		} `json:"userInfo"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "DEVECO_LOGIN_INVALID_RESPONSE", "parse jwtToken check response: %v", err)
	}
	if !payload.Status || payload.UserInfo == nil || strings.TrimSpace(payload.UserInfo.AccessToken) == "" {
		return nil, infraerrors.New(http.StatusBadGateway, "DEVECO_LOGIN_JWT_REJECTED", "auth server rejected the jwtToken")
	}
	return &devecoTokenCheckInfo{
		AccessToken:  strings.TrimSpace(payload.UserInfo.AccessToken),
		RefreshToken: strings.TrimSpace(payload.UserInfo.RefreshToken),
		IsRealName:   fmt.Sprintf("%v", payload.UserInfo.RealName) == "true",
		NationalCode: strings.TrimSpace(strings.ToUpper(payload.UserInfo.NationalCode)),
	}, nil
}