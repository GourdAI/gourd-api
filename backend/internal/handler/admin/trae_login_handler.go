package admin

// trae_login_handler.go Trae 真 OAuth 登录的管理端点：
//   - POST /api/v1/admin/trae/oauth/auth-url → 生成授权 URL（服务端保管 PKCE verifier）
//   - POST /api/v1/admin/trae/oauth/poll     → 轮询自动回调结果（免粘贴，2026-12-13 新增）
//   - POST /api/v1/admin/trae/oauth/submit   → 提交粘贴回来的回调 URL，换票并回传凭据
//   - POST /api/v1/admin/trae/oauth/cancel   → 放弃一次登录会话
//
// 回调回收有两条路（对齐 JoyCode 免粘贴范式）：
//  A. 自动回调（callback_port>0）：授权 URL 的 auth_callback_url 指向部署侧从端口池
//     39200-39299 启动的临时监听；浏览器回跳 http://127.0.0.1:<port>/authorize?...
//     经 docker 127.0.0.1 端口映射进容器被截获换票，前端轮询 poll 拿凭据自动回填。
//  B. 粘贴兜底（任意部署位置可用）：Trae 授权页把回调限定为 127.0.0.1（上游前端正则
//     硬校验）——从**另一台机器**访问管理台时回跳落在浏览器本机，服务端收不到，
//     用户把地址栏整串复制回来（submit）即可，粘贴路径照常可用。
//
// 契约对齐 qoder_oauth_handler：成功 response.Success 包装，service 的 infraerrors
// HTTP 码原样透传（会话不存在 404 / 已过期 410 / 上游故障 502）。

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// TraeLoginHandler 处理 Trae 浏览器授权登录。
type TraeLoginHandler struct {
	loginService *service.TraeLoginService
}

// NewTraeLoginHandler 构造 handler；service 由 wire 注入。
func NewTraeLoginHandler(loginService *service.TraeLoginService) *TraeLoginHandler {
	return &TraeLoginHandler{loginService: loginService}
}

// TraeAuthURLRequest 生成授权 URL 的请求体。
// DeviceID / MachineID：给「已有账号重新登录」用——前端应把当前 credentials 里的
// 设备号传回来，以避免每次重登多占一个上游设备槽（硬上限 3 台，越界后账号不可用）。
type TraeAuthURLRequest struct {
	Realm     string `json:"realm"`
	ClientID  string `json:"client_id"`
	ProxyID   *int64 `json:"proxy_id"`
	DeviceID  string `json:"device_id"`
	MachineID string `json:"machine_id"`
}

// TraeLoginSubmitRequest 提交回调 URL 的请求体。
type TraeLoginSubmitRequest struct {
	LoginID     string `json:"login_id"`
	CallbackURL string `json:"callback_url"`
}

type traeAuthURLResponse struct {
	LoginID      string `json:"login_id"`
	LoginURL     string `json:"login_url"`
	CallbackPref string `json:"callback_url_prefix"`
	ExpiresAt    int64  `json:"expires_at"`
	// DeviceID / MachineID 回显本次登录使用的设备标识，供前端在同一登录流程重试时
	// 传回复用（避免撞上游设备数上限 20401）。
	DeviceID  string `json:"device_id"`
	MachineID string `json:"machine_id"`
	// NeedsPaste 恒为 true：粘贴兜底始终可用（远程访问管理台时回跳落在浏览器
	// 本机，自动回调必然收不到，必须留手动出路）。
	NeedsPaste bool `json:"needs_paste"`
	// CallbackPort > 0 表示自动回调监听已就绪，前端据此走「轮询等凭据自动回填」；
	// 为 0 时只能靠粘贴兜底。
	CallbackPort int `json:"callback_port,omitempty"`
	// AuthKey 是本次会话的回跳校验密钥（端口池上的会话绑定校验，回显供排查）。
	AuthKey string `json:"auth_key,omitempty"`
}

type traeLoginSubmitResponse struct {
	Status      string            `json:"status"`
	Credentials map[string]string `json:"credentials,omitempty"`
	AccountName string            `json:"account_name,omitempty"`
}

// GenerateAuthURL 生成浏览器授权 URL。
// POST /api/v1/admin/trae/oauth/auth-url
func (h *TraeLoginHandler) GenerateAuthURL(c *gin.Context) {
	var req TraeAuthURLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	switch strings.ToLower(strings.TrimSpace(req.Realm)) {
	case "", "cn", "global":
	default:
		response.BadRequest(c, "invalid realm: must be 'cn' or 'global'")
		return
	}
	result, err := h.loginService.StartLoginWithOptions(c.Request.Context(), service.TraeLoginStartOptions{
		Realm:     req.Realm,
		ClientID:  req.ClientID,
		ProxyID:   req.ProxyID,
		DeviceID:  req.DeviceID,
		MachineID: req.MachineID,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, &traeAuthURLResponse{
		LoginID:      result.LoginID,
		LoginURL:     result.LoginURL,
		CallbackPref: result.Callback,
		ExpiresAt:    result.ExpiresAt,
		DeviceID:     result.DeviceID,
		MachineID:    result.MachineID,
		NeedsPaste:   true,
		CallbackPort: result.CallbackPort,
		AuthKey:      result.AuthKey,
	})
}

// Poll 轮询自动回调结果（前端每 ~2.5s 调一次）：completed 回传凭据（一次性消费），
// pending 表示用户尚未完成浏览器登录，404/410 表示会话已结束（前端停轮询）。
// POST /api/v1/admin/trae/oauth/poll
func (h *TraeLoginHandler) Poll(c *gin.Context) {
	var req struct {
		LoginID string `json:"login_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.loginService.PollLogin(req.LoginID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if result.Status != "completed" || result.Credentials == nil {
		response.Success(c, gin.H{"status": result.Status})
		return
	}
	response.Success(c, &traeLoginSubmitResponse{
		Status:      result.Status,
		Credentials: traeLoginCredentials(result.Credentials),
		AccountName: result.AccountName(),
	})
}

// Submit 用粘贴的回调 URL 完成登录，回传可直接落库的 credentials。
// POST /api/v1/admin/trae/oauth/submit
func (h *TraeLoginHandler) Submit(c *gin.Context) {
	var req TraeLoginSubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.loginService.SubmitCallback(c.Request.Context(), req.LoginID, req.CallbackURL)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	resp := &traeLoginSubmitResponse{Status: result.Status}
	if result.Credentials != nil {
		resp.Credentials = traeLoginCredentials(result.Credentials)
		resp.AccountName = result.AccountName()
	}
	response.Success(c, resp)
}

// Cancel 放弃一次登录会话。POST /api/v1/admin/trae/oauth/cancel
func (h *TraeLoginHandler) Cancel(c *gin.Context) {
	var req TraeLoginSubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.loginService.CancelLogin(req.LoginID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"status": "cancelled"})
}

// traeLoginCredentials 把登录凭据折算为账号 credentials 键值（snake_case，
// 空值不落键）。device_private_key 属敏感键，由脱敏清单负责不回显。
func traeLoginCredentials(token *service.TraeLoginCredentials) map[string]string {
	credentials := make(map[string]string, 14)
	put := func(key, value string) {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			credentials[key] = trimmed
		}
	}
	put("realm", token.Realm)
	put("access_token", token.AccessToken)
	put("refresh_token", token.RefreshToken)
	put("uid", token.UID)
	put("nickname", token.Nickname)
	put("device_id", token.DeviceID)
	put("machine_id", token.MachineID)
	put("device_public_key", token.DevicePublicKey)
	put("device_private_key", token.DevicePrivateKey)
	put("login_host", token.LoginHost)
	put("login_region", token.LoginRegion)
	put("oauth_base_url", token.OAuthBaseURL)
	put("ide_version", token.IDEVersion)
	if token.ExpiresAt > 0 {
		credentials["expires_at"] = strconv.FormatInt(token.ExpiresAt, 10)
	}
	if token.RefreshExpireAt > 0 {
		credentials["refresh_expires_at"] = strconv.FormatInt(token.RefreshExpireAt, 10)
	}
	return credentials
}
