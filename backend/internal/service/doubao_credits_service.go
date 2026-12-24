package service

// doubao_credits_service.go 豆包工作体验额度查询 + 每日签到。
//
// 协议（CreditDaddy issue #32 CDP 抓包实测，src/doubaoClient.js v1.6.0 逐行核对）：
//   POST https://www.doubao.com/alice/ug/campaign/v3/detail/
//        body {"campaign_group_code":"pc_incentive_task_mvp_v3"}
//        → data.tasks[].task_kind=="daily_signin" 的签到状态 + data.progress.total_amount
//   POST https://www.doubao.com/alice/ug/campaign/landing/checkin
//        body {"scene":"pc_incentive_task_mvp_v3"}
//        → +200 额度/天；重复领取返回 data.idempotent=true（幂等，归 already）
//
// 关键点：裸 UA 直打会吃「请求非法」，必须带豆包桌面端 webview 指纹（UA + 一串
// URL 平台参数 + 按 uid 稳定派生的 web_id/tea_uuid）；鉴权是纯会话 Cookie，
// 无 a_bogus / msToken 签名。会话失效业务码 710012001。
//
// 与 trae/workbuddy 同构：singleflight 合并同账号并发请求、Extra 落快照供列表免探测、
// 查询与签到共用同一口径、上游失败不抛 Go error 而回填 result.Error。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/sync/singleflight"
)

const (
	doubaoCreditsExtraKey = "doubao_credits"
	doubaoCheckinExtraKey = "doubao_checkin"

	doubaoDetailPath  = "/alice/ug/campaign/v3/detail/"
	doubaoCheckinPath = "/alice/ug/campaign/landing/checkin"

	doubaoLoginInvalidCode = 710012001
	doubaoRequestTimeout   = 30 * time.Second
	doubaoCheckinTimeout   = 420 * time.Second
	doubaoMaxBodyBytes     = 2 << 20
)

const doubaoClientUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) DoubaoDesktop/2.32.6 Chrome/147.0.7727.149 Safari/537.36"

// 签到状态（与前端契约一致）。
const (
	DoubaoCheckinStatusOK      = "ok"
	DoubaoCheckinStatusAlready = "already"
	DoubaoCheckinStatusFail    = "fail"
	DoubaoCheckinStatusSkipped = "skipped"
)

// doubaoCommonParams 活动接口必带的桌面客户端指纹参数（逐字对齐抓包结果）。
var doubaoCommonParams = url.Values{
	"version_code":           {"20800"},
	"language":               {"zh"},
	"device_platform":        {"web"},
	"doubao_device_platform": {"web"},
	"aid":                    {"497858"},
	"real_aid":               {"497858"},
	"pkg_type":               {"release_version"},
	"pc_version":             {"2.32.6"},
	"doubao_pc_version":      {"5.72.66"},
	"samantha_web":           {"1"},
	"web_platform":           {"desktop"},
	"use-olympus-account":    {"1"},
	"web_tab_id":             {"0"},
	"device_id":              {""},
	"region":                 {""},
	"sys_region":             {""},
}

// DoubaoCreditsResult 额度/签到状态查询结果（管理端 + 前端单元格消费）。
type DoubaoCreditsResult struct {
	Success            bool    `json:"success"`
	TotalAmount        float64 `json:"total_amount"`
	CheckedInToday     bool    `json:"checked_in_today"`
	ContinuousDays     int     `json:"continuous_days"`
	LastCheckinDate    string  `json:"last_checkin_date,omitempty"`
	RewardAmount       float64 `json:"reward_amount"`
	HasActivity        bool    `json:"has_activity"`
	FetchedAt          int64   `json:"fetched_at"`
	TodayCheckinStatus string  `json:"today_checkin_status,omitempty"`
	Error              string  `json:"error,omitempty"`
}

// DoubaoCheckinResult 签到结果（状态机：ok/already/fail/skipped）。
type DoubaoCheckinResult struct {
	Success        bool    `json:"success"`
	Status         string  `json:"status"`
	Detail         string  `json:"detail,omitempty"`
	ClaimedAmount  float64 `json:"claimed_amount,omitempty"`
	ContinuousDays int     `json:"continuous_days,omitempty"`
	TotalAmount    float64 `json:"total_amount,omitempty"`
	CheckedAt      int64   `json:"checked_at"`
}

// DoubaoCreditsSnapshot 写入 account.Extra 的额度快照（供列表免探测渲染）。
type DoubaoCreditsSnapshot struct {
	TotalAmount     float64 `json:"total_amount"`
	CheckedInToday  bool    `json:"checked_in_today"`
	ContinuousDays  int     `json:"continuous_days"`
	LastCheckinDate string  `json:"last_checkin_date,omitempty"`
	RewardAmount    float64 `json:"reward_amount,omitempty"`
	CheckedAt       int64   `json:"checked_at"`
}

// DoubaoCheckinSnapshot 写入 account.Extra 的当日签到快照（当日成功后不被失败覆盖）。
type DoubaoCheckinSnapshot struct {
	Date          string  `json:"date"`
	Status        string  `json:"status"`
	CheckedAt     int64   `json:"checked_at"`
	ClaimedAmount float64 `json:"claimed_amount,omitempty"`
}

// DoubaoCreditsService 查询豆包账号额度并执行每日签到。
type DoubaoCreditsService struct {
	accountRepo  AccountRepository
	proxyRepo    ProxyRepository
	httpUpstream HTTPUpstream
	cfg          *config.Config
	flight       singleflight.Group
}

// NewDoubaoCreditsService 构造豆包额度/签到服务。
func NewDoubaoCreditsService(
	accountRepo AccountRepository,
	proxyRepo ProxyRepository,
	httpUpstream HTTPUpstream,
	cfg *config.Config,
) *DoubaoCreditsService {
	return &DoubaoCreditsService{
		accountRepo:  accountRepo,
		proxyRepo:    proxyRepo,
		httpUpstream: httpUpstream,
		cfg:          cfg,
	}
}

// doubaoStatus detail 接口解析结果。
type doubaoStatus struct {
	Authenticated bool
	SessionExpired bool // 仅明确的登录失效码为 true；其他业务码不能诱导重新扫码
	Code          int64
	HasActivity   bool
	CheckedIn     bool
	Continuous    int
	LastDate      string
	RewardAmount  float64
	TotalAmount   float64
	Message       string
}

func (s *DoubaoCreditsService) loadDoubaoAccount(ctx context.Context, accountID int64) (*Account, error) {
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, errors.Newf(http.StatusNotFound, "DOUBAO_ACCOUNT_NOT_FOUND", "account not found: %v", err)
	}
	if account == nil {
		return nil, errors.New(http.StatusNotFound, "DOUBAO_ACCOUNT_NOT_FOUND", "account not found")
	}
	if account.Platform != domain.PlatformDoubao {
		return nil, errors.New(http.StatusBadRequest, "DOUBAO_INVALID_PLATFORM", "account is not a doubao account")
	}
	return account, nil
}

// QueryCredits 查询指定账号额度/签到状态（并落 extra 快照）。同一账号并发查询合并。
func (s *DoubaoCreditsService) QueryCredits(ctx context.Context, accountID int64) (*DoubaoCreditsResult, error) {
	if s == nil || s.accountRepo == nil || s.httpUpstream == nil {
		return nil, errors.New(http.StatusInternalServerError, "DOUBAO_CREDITS_NOT_CONFIGURED", "doubao credits service is not configured")
	}
	account, err := s.loadDoubaoAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	key := "doubao_credits:" + strconv.FormatInt(accountID, 10)
	resultCh := s.flight.DoChan(key, func() (any, error) {
		probeCtx, cancel := context.WithTimeout(context.Background(), doubaoRequestTimeout)
		defer cancel()
		return s.queryCreditsForAccount(probeCtx, account), nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case flightResult := <-resultCh:
		if flightResult.Err != nil {
			return nil, flightResult.Err
		}
		result, ok := flightResult.Val.(*DoubaoCreditsResult)
		if !ok || result == nil {
			return nil, errors.New(http.StatusInternalServerError, "DOUBAO_CREDITS_RESULT_INVALID", "invalid doubao credits result")
		}
		cloned := *result
		return &cloned, nil
	}
}

func (s *DoubaoCreditsService) queryCreditsForAccount(ctx context.Context, account *Account) *DoubaoCreditsResult {
	result := &DoubaoCreditsResult{
		Success:            true,
		FetchedAt:          time.Now().Unix(),
		TodayCheckinStatus: doubaoCheckinStatusToday(account),
	}
	cookie := account.GetDoubaoCookie()
	if strings.TrimSpace(cookie) == "" {
		result.Success = false
		result.Error = "doubao session cookie is missing; please re-login via QR code"
		return result
	}
	st, err := s.fetchDoubaoStatus(ctx, account, cookie)
	if err != nil {
		result.Success = false
		result.Error = err.Error()
		return result
	}
	if !st.Authenticated {
		result.Success = false
		if st.SessionExpired {
			result.Error = fmt.Sprintf("doubao session expired (code %d); please re-login via QR code", st.Code)
		} else {
			result.Error = fmt.Sprintf("doubao upstream error (code %d): %s", st.Code, st.Message)
		}
		return result
	}
	// detail 无签到任务 = 活动下线 / 飞书企业号被排除，不算探测失败。
	result.HasActivity = st.HasActivity
	result.CheckedInToday = st.CheckedIn
	result.ContinuousDays = st.Continuous
	result.LastCheckinDate = st.LastDate
	result.RewardAmount = st.RewardAmount
	result.TotalAmount = st.TotalAmount
	if st.Message != "" {
		result.Error = st.Message
	}
	snapshot := DoubaoCreditsSnapshot{
		TotalAmount:     st.TotalAmount,
		CheckedInToday:  st.CheckedIn,
		ContinuousDays:  st.Continuous,
		LastCheckinDate: st.LastDate,
		RewardAmount:    st.RewardAmount,
		CheckedAt:       time.Now().Unix(),
	}
	if err := s.accountRepo.UpdateExtra(ctx, account.ID, map[string]any{doubaoCreditsExtraKey: snapshot}); err != nil {
		slog.Warn("doubao credits snapshot persist failed", "account_id", account.ID, "error", err)
	}
	return result
}

// Checkin 手动触发指定账号的每日签到（幂等；今日已签到返回 already）。
func (s *DoubaoCreditsService) Checkin(ctx context.Context, accountID int64) (*DoubaoCheckinResult, error) {
	if s == nil || s.accountRepo == nil || s.httpUpstream == nil {
		return nil, errors.New(http.StatusInternalServerError, "DOUBAO_CREDITS_NOT_CONFIGURED", "doubao credits service is not configured")
	}
	account, err := s.loadDoubaoAccount(ctx, accountID)
	if err != nil {
		return nil, err
	}
	return s.CheckinForAccount(ctx, account), nil
}

// CheckinForAccount 对已加载账号执行签到（singleflight 合并；周期任务与手动入口共用）。
func (s *DoubaoCreditsService) CheckinForAccount(ctx context.Context, account *Account) *DoubaoCheckinResult {
	if account == nil {
		return &DoubaoCheckinResult{Status: DoubaoCheckinStatusFail, Detail: "account is nil", CheckedAt: time.Now().Unix()}
	}
	key := "doubao_checkin:" + strconv.FormatInt(account.ID, 10)
	resultCh := s.flight.DoChan(key, func() (any, error) {
		checkinCtx, cancel := context.WithTimeout(context.Background(), doubaoCheckinTimeout)
		defer cancel()
		return s.checkinForAccount(checkinCtx, account), nil
	})
	select {
	case <-ctx.Done():
		return &DoubaoCheckinResult{Status: DoubaoCheckinStatusFail, Detail: ctx.Err().Error(), CheckedAt: time.Now().Unix()}
	case flightResult := <-resultCh:
		if flightResult.Err != nil {
			return &DoubaoCheckinResult{Status: DoubaoCheckinStatusFail, Detail: flightResult.Err.Error(), CheckedAt: time.Now().Unix()}
		}
		result, ok := flightResult.Val.(*DoubaoCheckinResult)
		if !ok || result == nil {
			return &DoubaoCheckinResult{Status: DoubaoCheckinStatusFail, Detail: "invalid doubao checkin result", CheckedAt: time.Now().Unix()}
		}
		cloned := *result
		return &cloned
	}
}

func (s *DoubaoCreditsService) checkinForAccount(ctx context.Context, account *Account) *DoubaoCheckinResult {
	result := &DoubaoCheckinResult{Success: true, CheckedAt: time.Now().Unix()}
	cookie := account.GetDoubaoCookie()
	if strings.TrimSpace(cookie) == "" {
		result.Success = false
		result.Status = DoubaoCheckinStatusFail
		result.Detail = "doubao session cookie is missing; please re-login via QR code"
		return result
	}
	// 先查状态：今日已签直接短路，避免重复打上游（上游虽幂等，但少一次暴露）。
	st, err := s.fetchDoubaoStatus(ctx, account, cookie)
	if err != nil {
		return s.failDoubaoCheckin(result, "doubao status probe failed: "+err.Error())
	}
	if !st.Authenticated {
		if st.SessionExpired {
			return s.failDoubaoCheckin(result, fmt.Sprintf("doubao session expired (code %d); please re-login via QR code", st.Code))
		}
		return s.failDoubaoCheckin(result, fmt.Sprintf("doubao upstream error (code %d): %s", st.Code, st.Message))
	}
	result.TotalAmount = st.TotalAmount
	result.ContinuousDays = st.Continuous
	if st.CheckedIn {
		result.Status = DoubaoCheckinStatusAlready
		result.Detail = "already checked in today"
		s.persistDoubaoCheckinSnapshot(ctx, account, result)
		return result
	}
	if !st.HasActivity {
		result.Status = DoubaoCheckinStatusSkipped
		result.Detail = "no daily_signin task for this account (campaign closed or enterprise account)"
		return result
	}

	// 领取。
	body, err := s.doubaoPost(ctx, account, cookie, doubaoCheckinPath, map[string]any{"scene": doubaoCampaignGroupCode})
	if err != nil {
		return s.failDoubaoCheckin(result, "doubao checkin request failed: "+err.Error())
	}
	var envelope struct {
		Code    json.Number `json:"code"`
		Msg     string      `json:"msg"`
		Message string      `json:"message"`
		Data    struct {
			Idempotent     bool        `json:"idempotent"`
			RewardAmount   json.Number `json:"reward_amount"`
			ContinuousDays json.Number `json:"continuous_days"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return s.failDoubaoCheckin(result, "doubao checkin response parse failed: "+err.Error())
	}
	code, codeErr := envelope.Code.Int64()
	if codeErr != nil {
		// code 缺失/空串/非数字时 Int64() 会返回 0，绝不能当成功处理。
		return s.failDoubaoCheckin(result, "doubao checkin response has invalid or missing code")
	}
	if code == doubaoLoginInvalidCode {
		return s.failDoubaoCheckin(result, "doubao session expired; please re-login via QR code")
	}
	if code != 0 {
		msg := envelope.Msg
		if msg == "" {
			msg = envelope.Message
		}
		return s.failDoubaoCheckin(result, fmt.Sprintf("%s (code %d)", msg, code))
	}
	if envelope.Data.Idempotent {
		result.Status = DoubaoCheckinStatusAlready
		result.Detail = "already checked in today (server idempotent)"
		s.persistDoubaoCheckinSnapshot(ctx, account, result)
		return result
	}
	if amount, parseErr := envelope.Data.RewardAmount.Float64(); parseErr == nil {
		result.ClaimedAmount = amount
	} else {
		result.ClaimedAmount = st.RewardAmount
	}
	if result.ClaimedAmount == 0 {
		result.ClaimedAmount = 200 // 官方每日签到固定 +200
	}
	if days, parseErr := envelope.Data.ContinuousDays.Int64(); parseErr == nil {
		result.ContinuousDays = int(days)
	} else {
		result.ContinuousDays = st.Continuous + 1
	}
	result.Status = DoubaoCheckinStatusOK
	result.Detail = fmt.Sprintf("claimed +%g credits (%d consecutive days)", result.ClaimedAmount, result.ContinuousDays)
	// 签到后刷新一次权威额度读数（与查询端点同口径）。
	if refreshed, refreshErr := s.fetchDoubaoStatus(ctx, account, cookie); refreshErr == nil && refreshed.Authenticated {
		result.TotalAmount = refreshed.TotalAmount
		_ = s.accountRepo.UpdateExtra(ctx, account.ID, map[string]any{doubaoCreditsExtraKey: DoubaoCreditsSnapshot{
			TotalAmount:     refreshed.TotalAmount,
			CheckedInToday:  true,
			ContinuousDays:  result.ContinuousDays,
			LastCheckinDate: doubaoTodayString(),
			RewardAmount:    result.ClaimedAmount,
			CheckedAt:       time.Now().Unix(),
		}})
	}
	s.persistDoubaoCheckinSnapshot(ctx, account, result)
	return result
}

func (s *DoubaoCreditsService) failDoubaoCheckin(result *DoubaoCheckinResult, detail string) *DoubaoCheckinResult {
	result.Success = false
	result.Status = DoubaoCheckinStatusFail
	result.Detail = detail
	slog.Warn("doubao checkin failed", "detail", detail)
	return result
}

func (s *DoubaoCreditsService) persistDoubaoCheckinSnapshot(ctx context.Context, account *Account, result *DoubaoCheckinResult) {
	next := DoubaoCheckinSnapshot{
		Date:          doubaoTodayString(),
		Status:        result.Status,
		CheckedAt:     time.Now().Unix(),
		ClaimedAmount: result.ClaimedAmount,
	}
	if err := s.accountRepo.UpdateExtra(ctx, account.ID, map[string]any{doubaoCheckinExtraKey: next}); err != nil {
		slog.Warn("doubao checkin snapshot persist failed", "account_id", account.ID, "error", err)
	}
}

// doubaoCheckinStatusToday 返回本地快照里的当日签到状态（无快照返回空串）。
func doubaoCheckinStatusToday(account *Account) string {
	if account == nil || account.Extra == nil {
		return ""
	}
	raw, ok := account.Extra[doubaoCheckinExtraKey]
	if !ok {
		return ""
	}
	var snap DoubaoCheckinSnapshot
	switch v := raw.(type) {
	case DoubaoCheckinSnapshot:
		snap = v
	default:
		encoded, err := json.Marshal(raw)
		if err != nil || json.Unmarshal(encoded, &snap) != nil {
			return ""
		}
	}
	if snap.Date != doubaoTodayString() {
		return ""
	}
	return snap.Status
}

// doubaoCheckinAlreadyDoneToday 供错峰调度短路：当日 ok/already 不再重打上游。
func doubaoCheckinAlreadyDoneToday(account *Account) bool {
	status := doubaoCheckinStatusToday(account)
	return status == DoubaoCheckinStatusOK || status == DoubaoCheckinStatusAlready
}

func doubaoTodayString() string {
	return time.Now().Format("2006-01-02")
}

// fetchDoubaoStatus 调 detail 接口解析签到状态与额度。
func (s *DoubaoCreditsService) fetchDoubaoStatus(ctx context.Context, account *Account, cookie string) (*doubaoStatus, error) {
	body, err := s.doubaoPost(ctx, account, cookie, doubaoDetailPath, map[string]any{"campaign_group_code": doubaoCampaignGroupCode})
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Code    json.Number `json:"code"`
		Msg     string      `json:"msg"`
		Message string      `json:"message"`
		Data    struct {
			Progress struct {
				TotalAmount json.Number `json:"total_amount"`
			} `json:"progress"`
			Tasks []struct {
				TaskKind     string `json:"task_kind"`
				DailyCheckin struct {
					CheckedInToday  bool        `json:"checked_in_today"`
					ContinuousDays json.Number `json:"continuous_days"`
					LastCheckin    string      `json:"last_checkin_date"`
					Reward         struct {
						RewardAmount json.Number `json:"reward_amount"`
					} `json:"reward"`
				} `json:"daily_checkin"`
			} `json:"tasks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("parse doubao detail response: %w", err)
	}
	code, codeErr := envelope.Code.Int64()
	if codeErr != nil {
		// code 缺失或非法：不能默认成 0 当成功，也不要误判为登录过期。
		return nil, fmt.Errorf("parse doubao detail response: invalid or missing code")
	}
	st := &doubaoStatus{Code: code, Authenticated: code == 0}
	if code == doubaoLoginInvalidCode {
		st.SessionExpired = true
	}
	if code != 0 {
		st.Message = envelope.Msg
		if st.Message == "" {
			st.Message = envelope.Message
		}
		if st.Message == "" {
			st.Message = fmt.Sprintf("upstream business code %d", code)
		}
		return st, nil
	}
	if amount, err := envelope.Data.Progress.TotalAmount.Float64(); err == nil {
		st.TotalAmount = amount
	}
	for _, task := range envelope.Data.Tasks {
		if task.TaskKind != "daily_signin" {
			continue
		}
		st.HasActivity = true
		st.CheckedIn = task.DailyCheckin.CheckedInToday
		st.LastDate = task.DailyCheckin.LastCheckin
		if days, err := task.DailyCheckin.ContinuousDays.Int64(); err == nil {
			st.Continuous = int(days)
		}
		if amount, err := task.DailyCheckin.Reward.RewardAmount.Float64(); err == nil {
			st.RewardAmount = amount
		}
		break
	}
	return st, nil
}

// doubaoPost 发送一次带桌面指纹的活动接口请求，返回原始 body。
func (s *DoubaoCreditsService) doubaoPost(ctx context.Context, account *Account, cookie, path string, payload any) ([]byte, error) {
	targetURL := DefaultDoubaoBaseURL + path + "?" + doubaoActivityQuery(account).Encode()
	validated, err := cnValidateProbeURL(s.cfg, targetURL)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal doubao request: %w", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, doubaoRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, validated, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Referer", "https://www.doubao.com/pc/agent-explore")
	req.Header.Set("Origin", "https://www.doubao.com")
	req.Header.Set("User-Agent", doubaoClientUA)
	resp, err := s.httpUpstream.Do(req, s.resolveDoubaoProxyURL(ctx, account), account.ID, maxInt(account.Concurrency, 1))
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, doubaoMaxBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("doubao HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

// doubaoActivityQuery 组装指纹参数；web_id/tea_uuid 按 uid 确定性派生（每号一台稳定设备）。
func doubaoActivityQuery(account *Account) url.Values {
	q := url.Values{}
	for k, v := range doubaoCommonParams {
		q[k] = append([]string(nil), v...)
	}
	uid := ""
	if account != nil {
		uid = account.GetCredential("uid")
	}
	webID, teaUUID := doubaoDeviceIDs(uid)
	// 扫码登录时若已拿到真实 web_id/tea_uuid，优先使用上游真实值。
	if account != nil {
		if v := account.GetCredential("web_id"); v != "" {
			webID = v
		}
		if v := account.GetCredential("tea_uuid"); v != "" {
			teaUUID = v
		}
	}
	q.Set("web_id", webID)
	q.Set("tea_uuid", teaUUID)
	return q
}

// doubaoDeviceIDs 与 doubaoClient.js deviceIdsFor 完全同构（sha256("doubao-dev:"+uid)）。
func doubaoDeviceIDs(uid string) (string, string) {
	seed := sha256.Sum256([]byte("doubao-dev:" + uid))
	var webID strings.Builder
	webID.WriteString("76")
	for _, b := range seed[:8] {
		webID.WriteByte(byte('0' + b%10))
	}
	var tea strings.Builder
	for _, b := range seed[8:16] {
		tea.WriteByte(byte('0' + b%10))
	}
	for tea.Len() < 16 {
		tea.WriteByte('7')
	}
	return webID.String(), tea.String()
}

func (s *DoubaoCreditsService) resolveDoubaoProxyURL(ctx context.Context, account *Account) string {
	if account == nil || account.ProxyID == nil {
		return ""
	}
	if account.Proxy != nil {
		return account.Proxy.URL()
	}
	if s != nil && s.proxyRepo != nil {
		if proxy, err := s.proxyRepo.GetByID(ctx, *account.ProxyID); err == nil && proxy != nil {
			account.Proxy = proxy
			return proxy.URL()
		}
	}
	return ""
}
