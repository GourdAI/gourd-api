package admin

// doubao_handler.go 豆包工作扫码登录 + 额度/签到管理端点：
//   - POST /api/v1/admin/doubao/qr/start                 创建扫码会话
//   - GET  /api/v1/admin/doubao/qr/poll?session_id=xxx  轮询扫码状态
//   - POST /api/v1/admin/doubao/qr/cancel               取消扫码会话
//   - GET  /api/v1/admin/doubao/accounts/:id/credits    查询体验额度/签到状态
//   - POST /api/v1/admin/doubao/accounts/:id/checkin    手动签到（幂等）
//
// 结构对齐 TraeCreditsHandler（路径参数解析 + response.Success 包装 +
// response.ErrorFrom 透传 errors）。上游探测/网络失败一律 200 + success=false，
// 只有「账号不存在/平台不符/服务未启用」才用 HTTP 错误码。

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// DoubaoHandler 处理豆包扫码登录、额度查询与手动签到。
type DoubaoHandler struct {
	qr      *service.DoubaoQRLoginService
	credits *service.DoubaoCreditsService
}

// NewDoubaoHandler 构造 handler；两个 service 均由 wire 注入。
func NewDoubaoHandler(
	qr *service.DoubaoQRLoginService,
	credits *service.DoubaoCreditsService,
) *DoubaoHandler {
	return &DoubaoHandler{qr: qr, credits: credits}
}

// QRStart 创建一次扫码登录会话，返回二维码 base64（裸 PNG）。
// POST /api/v1/admin/doubao/qr/start
func (h *DoubaoHandler) QRStart(c *gin.Context) {
	if h == nil || h.qr == nil {
		response.BadRequest(c, "doubao qr login service is not enabled")
		return
	}
	result, err := h.qr.Start(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// QRPoll 轮询扫码状态；confirmed 时返回可入库的会话凭据。
// GET /api/v1/admin/doubao/qr/poll?session_id=xxx
func (h *DoubaoHandler) QRPoll(c *gin.Context) {
	if h == nil || h.qr == nil {
		response.BadRequest(c, "doubao qr login service is not enabled")
		return
	}
	sessionID := strings.TrimSpace(c.Query("session_id"))
	if sessionID == "" {
		response.BadRequest(c, "session_id is required")
		return
	}
	result, err := h.qr.Poll(c.Request.Context(), sessionID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

type doubaoQRCancelRequest struct {
	SessionID string `json:"session_id"`
}

// QRCancel 取消扫码会话（前端关闭弹窗时调用，允许 best-effort 失败）。
// POST /api/v1/admin/doubao/qr/cancel
func (h *DoubaoHandler) QRCancel(c *gin.Context) {
	var req doubaoQRCancelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		req.SessionID = strings.TrimSpace(c.Query("session_id"))
	}
	if h != nil && h.qr != nil && strings.TrimSpace(req.SessionID) != "" {
		h.qr.Cancel(strings.TrimSpace(req.SessionID))
	}
	response.Success(c, gin.H{"cancelled": true})
}

// QueryCredits 查询账号体验额度与当日签到状态（并落 extra 快照）。
// GET /api/v1/admin/doubao/accounts/:id/credits
func (h *DoubaoHandler) QueryCredits(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	if h == nil || h.credits == nil {
		response.BadRequest(c, "doubao credits service is not enabled")
		return
	}
	result, err := h.credits.QueryCredits(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// Checkin 手动触发账号签到（幂等：今天已签到返回 status=already，仍是成功语义）。
// POST /api/v1/admin/doubao/accounts/:id/checkin
func (h *DoubaoHandler) Checkin(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	if h == nil || h.credits == nil {
		response.BadRequest(c, "doubao credits service is not enabled")
		return
	}
	result, err := h.credits.Checkin(c.Request.Context(), accountID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
