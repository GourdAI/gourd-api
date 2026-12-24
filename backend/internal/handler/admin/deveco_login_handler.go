package admin

// deveco_login_handler.go DevEco 浏览器授权登录的管理端点：
//   - POST /api/v1/admin/deveco/oauth/auth-url → 拿官方登录地址（服务端登记会话，
//     并启动临时回调监听做半自动免粘贴回收）
//   - POST /api/v1/admin/deveco/oauth/poll     → 轮询登录结果（自动回调收齐后返回凭据）
//   - POST /api/v1/admin/deveco/oauth/submit   → 提交粘贴回来的回调 URL（兜底路径）
//   - POST /api/v1/admin/deveco/oauth/cancel   → 放弃一次登录会话
//
// 凭据回收有两条路（与官方 DevEco Code CLI 流程对齐）：
//  A. 自动回调（半自动·免粘贴）：StartLogin 生成 state 并监听回调端口（端口池
//     39200-39299，部署侧按 127.0.0.1 端口映射到容器）；用户在浏览器完成华为登录后
//     门户 302 到 http://127.0.0.1:<port>/callback?tempToken=..&siteId=1&code=..，
//     前端轮询 poll 拿到凭据自动回填。
//  B. 粘贴兜底（任意部署位置可用）：用户把浏览器地址栏整串粘贴回来（submit），
//     与 Trae/JoyCode 浏览器登录同一范式。
//
// 契约对齐 JoycodeLoginHandler：成功 response.Success 包装，service 的 infraerrors
// HTTP 码原样透传（会话不存在 404 / 已过期 410 / 上游故障 502）。

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// DevEcoLoginHandler 处理 DevEco 浏览器授权登录。
type DevEcoLoginHandler struct {
	loginService *service.DevEcoLoginService
}

// NewDevEcoLoginHandler 构造 handler；service 由 wire 注入。
func NewDevEcoLoginHandler(loginService *service.DevEcoLoginService) *DevEcoLoginHandler {
	return &DevEcoLoginHandler{loginService: loginService}
}

// DevEcoLoginSubmitRequest 提交回调 URL / 轮询登录结果的请求体。
type DevEcoLoginSubmitRequest struct {
	LoginID     string `json:"login_id"`
	CallbackURL string `json:"callback_url"`
}

// devecoLoginCredentialsPayload 把 service 凭据转成前端可直接 merge 的 credentials。
func devecoLoginCredentialsPayload(creds *service.DevEcoLoginCredentials) gin.H {
	out := gin.H{}
	if creds == nil {
		return out
	}
	put := func(key, value string) {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out[key] = trimmed
		}
	}
	put("accessToken", creds.AccessToken)
	put("refreshToken", creds.RefreshToken)
	put("jwtToken", creds.JWTToken)
	put("userId", creds.UserID)
	put("userName", creds.UserName)
	put("realName", creds.RealName)
	if creds.ExpiresAtMs > 0 {
		out["expires_at"] = creds.ExpiresAtMs
	}
	return out
}

// GenerateAuthURL 生成浏览器授权地址。
// POST /api/v1/admin/deveco/oauth/auth-url
func (h *DevEcoLoginHandler) GenerateAuthURL(c *gin.Context) {
	result, err := h.loginService.StartLogin(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// Submit 用粘贴的回调 URL 完成登录，回传可直接落库的 credentials。
// POST /api/v1/admin/deveco/oauth/submit
func (h *DevEcoLoginHandler) Submit(c *gin.Context) {
	var req DevEcoLoginSubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.loginService.SubmitCallback(c.Request.Context(), req.LoginID, req.CallbackURL)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"status": result.Status, "credentials": devecoLoginCredentialsPayload(result.Credentials)})
}

// Poll 轮询一次登录结果（自动回调路径）：浏览器完成华为登录后，门户 302 到
// 回调端口被服务端截获并校验，本端点返回 completed + 凭据；未完成时返回
// status=pending（前端继续轮询）。
// POST /api/v1/admin/deveco/oauth/poll
func (h *DevEcoLoginHandler) Poll(c *gin.Context) {
	var req DevEcoLoginSubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.loginService.PollLogin(c.Request.Context(), req.LoginID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"status": result.Status, "credentials": devecoLoginCredentialsPayload(result.Credentials)})
}

// Cancel 放弃一次登录会话。POST /api/v1/admin/deveco/oauth/cancel
func (h *DevEcoLoginHandler) Cancel(c *gin.Context) {
	var req DevEcoLoginSubmitRequest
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