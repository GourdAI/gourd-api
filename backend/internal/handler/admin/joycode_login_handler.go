package admin

// joycode_login_handler.go JoyCode 浏览器授权登录的管理端点：
//   - POST /api/v1/admin/joycode/oauth/auth-url → 拿官方登录地址（服务端登记会话，
//     并启动临时回调监听做半自动免粘贴回收）
//   - POST /api/v1/admin/joycode/oauth/poll     → 轮询登录结果（自动回调收齐后返回凭据）
//   - POST /api/v1/admin/joycode/oauth/submit   → 提交粘贴回来的回调 URL（兜底路径）
//   - POST /api/v1/admin/joycode/oauth/cancel   → 放弃一次登录会话
//
// 凭据回收有两条路（与官方桌面端逐参数对齐）：
//  A. 自动回调（半自动·免粘贴）：StartLogin 生成 authKey 并监听回调端口（端口池
//     39200-39299，部署侧按 127.0.0.1 端口映射到容器）；用户在浏览器完成京东登录后
//     门户 302 到 http://127.0.0.1:<port>/?pt_key=...，前端轮询 poll 拿到凭据自动回填。
//  B. 粘贴兜底（任意部署位置可用）：用户把浏览器地址栏整串粘贴回来（submit），
//     与 Trae 浏览器登录同一范式。
//
// 契约对齐 TraeLoginHandler：成功 response.Success 包装，service 的 infraerrors
// HTTP 码原样透传（会话不存在 404 / 已过期 410 / 上游故障 502）。

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// JoycodeLoginHandler 处理 JoyCode 浏览器授权登录。
type JoycodeLoginHandler struct {
	loginService *service.JoycodeLoginService
}

// NewJoycodeLoginHandler 构造 handler；service 由 wire 注入。
func NewJoycodeLoginHandler(loginService *service.JoycodeLoginService) *JoycodeLoginHandler {
	return &JoycodeLoginHandler{loginService: loginService}
}

// JoycodeLoginSubmitRequest 提交回调 URL / 轮询登录结果的请求体。
type JoycodeLoginSubmitRequest struct {
	LoginID     string `json:"login_id"`
	CallbackURL string `json:"callback_url"`
}

// joycodeLoginCredentialsPayload 把 service 凭据转成前端可直接 merge 的 credentials。
func joycodeLoginCredentialsPayload(creds *service.JoycodeLoginCredentials) gin.H {
	out := gin.H{}
	if creds == nil {
		return out
	}
	put := func(key, value string) {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out[key] = trimmed
		}
	}
	put("ptKey", creds.PtKey)
	put("loginType", creds.LoginType)
	put("tenant", creds.Tenant)
	put("userId", creds.UserID)
	put("base_url", creds.BaseURL)
	put("realName", creds.RealName)
	put("mobile", creds.Mobile)
	return out
}

// GenerateAuthURL 生成浏览器授权地址。
// POST /api/v1/admin/joycode/oauth/auth-url
func (h *JoycodeLoginHandler) GenerateAuthURL(c *gin.Context) {
	result, err := h.loginService.StartLogin(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// Submit 用粘贴的回调 URL 完成登录，回传可直接落库的 credentials。
// POST /api/v1/admin/joycode/oauth/submit
func (h *JoycodeLoginHandler) Submit(c *gin.Context) {
	var req JoycodeLoginSubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.loginService.SubmitCallback(c.Request.Context(), req.LoginID, req.CallbackURL)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"status": result.Status, "credentials": joycodeLoginCredentialsPayload(result.Credentials)})
}

// Poll 轮询一次登录结果（自动回调路径）：浏览器完成京东登录后，门户 302 到
// 回调端口被服务端截获并校验，本端点返回 completed + 凭据；未完成时返回
// status=pending（前端继续轮询）。会话不存在/已过期按 service 错误码透传。
// POST /api/v1/admin/joycode/oauth/poll
func (h *JoycodeLoginHandler) Poll(c *gin.Context) {
	var req JoycodeLoginSubmitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	result, err := h.loginService.PollLogin(c.Request.Context(), req.LoginID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"status": result.Status, "credentials": joycodeLoginCredentialsPayload(result.Credentials)})
}

// Cancel 放弃一次登录会话。POST /api/v1/admin/joycode/oauth/cancel
func (h *JoycodeLoginHandler) Cancel(c *gin.Context) {
	var req JoycodeLoginSubmitRequest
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