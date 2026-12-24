package service

// trae_upstream_error.go Trae 上游业务错误码字典与账号状态分级处置。
//
// 背景：Trae 上游的**主要拒绝形态不是 HTTP 4xx，而是 HTTP 200 + SSE 流内
// event:error 帧**（模型不在版本表内 4001、额度耗尽 1005、令牌失效 1001、风控
// 4010/4015 全部走这一条）。若归一层只把错误帧转成 CC error 透传，就会出现：
// 账号被上游限额后管理面板仍显示「正常」、调度器持续选用、用户反复撞空回复，
// 且这一整次请求被记为成功并按 0 token 出账。本文件补齐请求路径的落状态处置。
//
// 结构与口径对齐 qoder_upstream_error.go（同仓库内的先例）：分级 → 幂等落状态 →
// 写 Ops 事件；字典外错误码不落账号状态（避免把请求级/环境级问题误标成账号坏了）。
//
// 错误码语义来源：Trae 官方错误码文档（docs.trae.ai/ide/error-codes）与参考实现
// 分类（1005 套餐/额度限制、401 会话失效）。凡不确定的一律归 unknown 不落状态。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// traeUpstreamErrorClass 是 Trae 业务错误码的处置分类。
type traeUpstreamErrorClass string

const (
	traeErrorClassNone     traeUpstreamErrorClass = ""                   // 无码 / code "0"：不是业务错误
	traeErrorClassUnknown  traeUpstreamErrorClass = "unknown"            // 字典外错误码：不落状态
	traeErrorClassQuota    traeUpstreamErrorClass = "quota_exhausted"    // 额度/积分类：次日 0 点自动恢复
	traeErrorClassSession  traeUpstreamErrorClass = "session_expired"    // 令牌/登录态失效：需重新登录
	traeErrorClassRestrict traeUpstreamErrorClass = "account_restricted" // 风控限制：需人工处理
)

// traeSessionRecoveryCooldown 会话类错误（1001/401）叠加 refresh_token 时的冷却时长。
//
// 为何是 10 分钟而不是更长：Trae 后台刷新周期的间隔远大于它，而请求路径的预刷新
// 会在下一次请求时自行换票成功。冷却这么久只是为了避开「同一批并发请求连环撞 401」
// 和「刷新刚成功但缓存未失效」两个窗口；与 rate_limit.oauth_401_cooldown_minutes
// 的默认值（10）保持一致，避免同一平台的两条恢复路径给出不同冷却时长。
const traeSessionRecoveryCooldown = 10 * time.Minute

// traeQuotaErrorCodes 额度/积分类错误码（可自动恢复）。
var traeQuotaErrorCodes = map[string]struct{}{
	"1005": {}, // 套餐/积分额度耗尽（plan or credits limit）
	// 4011/4021：每日 AI 聊天请求数上限（官方 docs.trae.ai/ide/error-codes：
	// "AI Chat usage today has reached the limit, try again tomorrow"，4021 同义）。
	// 【2026-12-24 实测归级】HTTP 403 + {"code":4011,"message":"access_rejected [U002]"}
	// 在 5 个账号上全量复现——票经 ExchangeToken 实测有效、换票成功、账号 active，
	// 纯上游免费额度动作。此前落 unknown → 不落状态、不换号、不出 429，用户看到的是
	// sticky 号上空等 120s 的「一直排队」。归入 quota：次日 0 点恢复 + 换号 + 429 Retry-After。
	"4011": {},
	"4021": {},
}

// traeSessionErrorCodes 登录态类错误码：access token 已不可用，需重新登录换取。
var traeSessionErrorCodes = map[string]struct{}{
	"1001": {}, // 会话失效（本仓库 UG 域实测同码，见 trae_credits_service.go）
	"401":  {}, // HTTP 401 的字符串形态
}

// traeAccountRestrictedErrorCodes 风控/资格类错误码（官方口径需人工处理或等待解除）。
var traeAccountRestrictedErrorCodes = map[string]struct{}{
	"4010": {}, // 检测到风险账号，已自动登出
	"4015": {}, // 账户/IP 存在风险，请求被阻止（官方口径约 24h 自动解除）
}

// classifyTraeBusinessError 把上游业务错误码映射为处置分类。
func classifyTraeBusinessError(code string) traeUpstreamErrorClass {
	c := strings.TrimSpace(code)
	if c == "" || c == "0" {
		return traeErrorClassNone
	}
	if _, ok := traeQuotaErrorCodes[c]; ok {
		return traeErrorClassQuota
	}
	if _, ok := traeSessionErrorCodes[c]; ok {
		return traeErrorClassSession
	}
	if _, ok := traeAccountRestrictedErrorCodes[c]; ok {
		return traeErrorClassRestrict
	}
	return traeErrorClassUnknown
}

// traeQuotaRecoveryUntil 额度类错误的恢复时间：次日 0 点（跟随全局时区）。
// Trae 积分按自然日/自然月重置，与官方「明天再试」口径对齐；到期自动恢复调度，
// 若仍被限额，下一次请求会再次触发标记。
func traeQuotaRecoveryUntil(now time.Time) time.Time {
	return timezone.StartOfDay(now).AddDate(0, 0, 1)
}

// ── 4011/4021 持续限流的冷却延长（对齐 YuapXc/work2api recovery.go classifyRejection）──
//
// 【为什么需要】quota 类默认冷却到次日 0 点，隐含假设「跨天即恢复」。但上游在
// 活动日/风控收紧期可能**连续多天**对同一账号返回 4011（work2api 在真机运营中
// 实测到「持续 ≥30 分钟仍在限流」与「长时间空闲后仍被限」两种形态）。若维持
// 次日 0 点固定冷却，这类账号会在每天 0 点被放回调度 → 立刻再撞 4011 → 再冷却，
// 每天白撞一次并把失败留给用户。
//
// 【机制】进程内按账号跟踪 4011/4021 的首次出现时刻（traeRateLimitStates.since）。
// 首次 4011 只记时不延长；自首次命中起 ≥30 分钟（traePersistentRateWindow）后
// 再次撞 4011 判定「持续受限」，冷却从「次日 0 点」改为「至少再延 30 分钟」
// （取两者较晚值——跨 0 点的场景本就是次日恢复，延长只对「当天内已持续受限」
// 的形态起作用）。成功响应即清除标记（traeClearRateLimit）。
//
// 【为什么不做成管理台开关】work2api 的 trae_long_rate_cooldown 默认关且需开
// 关启用；本仓的口径是「持续性受限必须多冷却」——延长只在已确认持续受限后生效，
// 不改变单日首撞的处置，没有误伤面，不需要开关。
//
// 【为什么只在成功时清零而不做空闲超时重置】work2api 的 RateIdle（长时间空闲后
// 仍限流 → 也判持续）放在管理台开关后面；本仓保守处理：只看 RateSince（首次
// 4011 起持续窗口内仍在 4011），成功响应即清零。空闲后首撞 4011 按「首次」处置
// （次日 0 点冷却），避免低流量账号被误判持续受限。

// traePersistentRateWindow 持续限流判定窗口：首次 4011 后该窗口内再次撞 4011
// 视为「持续受限」。与 work2api 的 30 分钟口径一致。
const traePersistentRateWindow = 30 * time.Minute

// traePersistentRateMinCooldown 持续受限时的最小追加冷却时长（与判定窗口同值）。
const traePersistentRateMinCooldown = 30 * time.Minute

// traeRateLimitState 单账号的 4011/4021 持续限流跟踪（进程内，重启即清零——
// 与账号状态字段不同，本状态只用于「延长冷却」的增量决策，丢失只影响一次判定）。
type traeRateLimitState struct {
	mu    sync.Mutex
	since map[int64]time.Time
}

var traeRateLimitStates = &traeRateLimitState{since: map[int64]time.Time{}}

// traeNoteRateLimit 记录一次 4011/4021 命中，返回该账号是否已处于「持续受限」
// 窗口内（首次命中返回 false 并记时）。
func (st *traeRateLimitState) note(accountID int64, now time.Time) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	first, ok := st.since[accountID]
	if !ok || now.Sub(first) > 24*time.Hour {
		// 无记录或记录过旧（跨天自然重置）：记本次为首次。
		st.since[accountID] = now
		return false
	}
	// 持续判定：首次 4011 起超过判定窗口仍在 4011 → 持续受限。
	return now.Sub(first) >= traePersistentRateWindow
}

// traeClearRateLimit 成功响应时清除该账号的持续限流标记。
func (st *traeRateLimitState) clear(accountID int64) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.since, accountID)
}

// traeQuotaCooldownUntil 按错误码计算 quota 类错误的冷却截止时刻。
//
//   - 4011/4021：默认次日 0 点；若本账号已处于持续限流窗口（traeNoteRateLimit
//     返回 true），再延长至少 traePersistentRateMinCooldown。
//   - 其余（1005 等）：次日 0 点，无延长。
func traeQuotaCooldownUntil(code string, accountID int64, now time.Time) time.Time {
	until := traeQuotaRecoveryUntil(now)
	switch strings.TrimSpace(code) {
	case "4011", "4021":
	default:
		return until
	}
	if !traeRateLimitStates.note(accountID, now) {
		return until
	}
	if extended := now.Add(traePersistentRateMinCooldown); extended.After(until) {
		return extended
	}
	return until
}

// traeBusinessErrorDetail 拼装管理端可见的错误详情（空消息回落 code 文本，上游原文
// 按 rune 限长 200，再追加本仓处置提示）。
//
// 截断与追加的顺序不能倒：hint 自身就有 183 字符，先拼后截会把提示的尾部（恰好是
// 「该怎么做」那半句）削成 `...`；先截上游原文再追加，才能保证提示完整送达。
// 本函数结果是 Ops 事件 Detail / 账号状态 reason 的唯一加工作台，不外发。
func traeBusinessErrorDetail(code, message string) string {
	msg := strings.TrimSpace(message)
	if msg == "" {
		msg = "code " + strings.TrimSpace(code)
	}
	runes := []rune(msg)
	if len(runes) > 200 {
		msg = string(runes[:200]) + "..."
	}
	return msg + traeUpstreamHint(code)
}

// traeOpsBizErrorSeenKey 标记本请求已处置过某 (账号, 业务码)。
//
// 去重必要性：落状态含多次 DB/Redis 往返，而回调运行在 SSE 读流热路径内；上游重发
// 错误帧会让回调触发多次，SetError 又没有 SQL 级幂等守卫，故按请求粒度只处置首帧。
// 帧本身的透传不受影响（对外协议不变），仅「处置」去重。
const traeOpsBizErrorSeenKey = "trae_biz_error_marked"

// traeMarkBizErrorOnce 报告本请求内该 (账号, 业务码) 是否首次处置。
// gin.Context 的 Keys 自带锁，且回调与请求处理同 goroutine，无竞态。
func traeMarkBizErrorOnce(c *gin.Context, accountID int64, code string) bool {
	if c == nil {
		return true
	}
	key := fmt.Sprintf("%d:%s", accountID, code)
	set, _ := c.Get(traeOpsBizErrorSeenKey)
	seen, _ := set.(map[string]struct{})
	if seen == nil {
		seen = map[string]struct{}{}
	}
	if _, dup := seen[key]; dup {
		return false
	}
	seen[key] = struct{}{}
	c.Set(traeOpsBizErrorSeenKey, seen)
	return true
}

// applyTraeBusinessErrorClass 按已解析的分类落账号状态。
//
// ctx 收敛口径与 qoder 同源：本函数会被流式 reader 在下游 Read() 调用栈内同步调用，
// 而调用方给的 ctx 要么是脱离取消链的 WithoutCancel（DB 卡顿会挂住 SSE 转发），要么
// 是会被客户端断开取消的入站 ctx（管理员关掉页面即静默丢标记）。因此统一收敛到仓库
// 既有的账号状态写口径（openAIAccountStateContext = WithoutCancel + 5s 超时）。
func applyTraeBusinessErrorClass(ctx context.Context, repo AccountRepository, account *Account, code string, class traeUpstreamErrorClass, message string) {
	if account == nil || repo == nil || class == traeErrorClassNone || class == traeErrorClassUnknown {
		return
	}
	stateCtx, cancel := openAIAccountStateContext(ctx)
	defer cancel()
	detail := traeBusinessErrorDetail(code, message)
	switch class {
	case traeErrorClassQuota:
		reason := fmt.Sprintf("Trae upstream quota exhausted (code %s): %s", code, detail)
		// 4011/4021 走持续限流感知口径（见 traeQuotaCooldownUntil 注释）：默认次日
		// 0 点，账号已持续受限时再延长至少 30 分钟。Retry-After（两处构造点）与
		// 本截止时刻同源，客户端退避与调度冷却不会出现矛盾。
		until := traeQuotaCooldownUntil(code, account.ID, time.Now())
		if err := repo.SetTempUnschedulable(stateCtx, account.ID, until, reason); err != nil {
			logger.L().Warn("trae quota error set temp unschedulable failed",
				zap.Int64("account_id", account.ID), zap.String("code", code), zap.Error(err))
		}
	case traeErrorClassSession:
		// 【不得永久 SetError（2026-10-27 续期排查）】1001/401 在本平台是「access token
		// 过期或会话失活」，而 Trae 持有可轮换的 refresh_token（apikey 类型但凭据语义与
		// OAuth 同构）。永久 SetError 会写 status=error + schedulable=false，后台刷新器
		// 的候选查询带 `status = 'active'` 条件（account_repo.ListOAuthRefreshCandidatePage）
		// ⇒ 账号再也不会被刷新，只能管理员手工重登 —— 与 Qoder 签到 TOKEN_EXPIRE、
		// WorkBuddy 全量 401 完全同形的坑。
		//
		// 改为临时不可调度：冷却期内不被选中，到期后由后台刷新器或请求路径预刷新自愈。
		// 无 refresh_token 的号确实不可自愈，仍走永久 SetError（否则冷却结束后只是再撞一次）。
		//
		// 【判据必须与 HTTP 401 路径同源（2026-10-30 自查修复）】这里原来只调
		// isRefreshableAPIKeyCredential（内含 Type==APIKey 门），而 401 分支用的是泛化判据。
		// 同一个 Trae 账号、同样撞令牌过期，只因 Type 不同就一个冷却、一个永久下线：
		// 临时探针实测 Type=oauth 在此分支落到 setError=1 / tempUnsched=0。
		// 现在统一走 canSelfHealSessionFailure（= 可自愈类型族 ∧ 真的拿得到票）。
		// 反向护栏：把本行改回 !isRefreshableAPIKeyCredential(account)，
		// TestApplyTraeBusinessErrorClass_SessionOAuthTypeCoolsDown 必须 FAIL。
		if !canSelfHealSessionFailure(account) {
			msg := fmt.Sprintf("Trae upstream rejected the session (code %s, no refresh_token): %s", code, detail)
			if err := repo.SetError(stateCtx, account.ID, msg); err != nil {
				logger.L().Warn("trae session error mark failed",
					zap.Int64("account_id", account.ID), zap.String("code", code), zap.Error(err))
			}
			break
		}
		msg := fmt.Sprintf("Trae session expired (code %s): refresh_token present, cooling down for automatic recovery: %s", code, detail)
		until := time.Now().Add(traeSessionRecoveryCooldown)
		if err := repo.SetTempUnschedulable(stateCtx, account.ID, until, msg); err != nil {
			logger.L().Warn("trae session error set temp unschedulable failed",
				zap.Int64("account_id", account.ID), zap.String("code", code), zap.Error(err))
		}
	case traeErrorClassRestrict:
		msg := fmt.Sprintf("Trae upstream account restricted (code %s): %s", code, detail)
		if err := repo.SetError(stateCtx, account.ID, msg); err != nil {
			logger.L().Warn("trae restricted error mark failed",
				zap.Int64("account_id", account.ID), zap.String("code", code), zap.Error(err))
		}
	}
}

// traeFailoverErrorClass 报告一个流内业务错误是否应让本请求换号重试。
//
// 判定直接复用 classifyTraeBusinessError 的分级（不另建一套口径，避免两处对同一
// 错误码给出矛盾结论）：
//   - quota / session / restrict 都是**这一张号**的局部问题（额度耗尽、票失效、
//     被风控），换号能直接解决 → 换；
//   - unknown（典型 4001）是**请求级/通道级**确定失败：所有 Trae 号共用同一出站
//     function，换号只会把同一个错再打一遍，白耗一次上游往返。
//   - none（无码/code "0"）不是错误 → 不换。
func traeFailoverErrorClass(class traeUpstreamErrorClass) bool {
	switch class {
	case traeErrorClassQuota, traeErrorClassSession, traeErrorClassRestrict:
		return true
	default:
		return false
	}
}

// traeFailoverableBusinessError 报告该流内错误是否值得在「尚未向客户端写出任何
// 字节」的窗口里换号重试（见 traeSSEReader.traeProbeFirstFrame）。
func traeFailoverableBusinessError(err error) bool {
	var streamErr *traeStreamError
	if !errors.As(err, &streamErr) || streamErr == nil {
		return false
	}
	return traeFailoverErrorClass(classifyTraeBusinessError(streamErr.Code))
}

// newTraeStreamFailoverError 把流内业务错误包成换号错误。
//
// 调用前提：本请求尚未向客户端写出任何字节（由 probe 保证），否则换号会重放输出。
// 账号状态与 Ops 事件已由 markTraeAccountFromBusinessError 落过，本函数不再重复记录。
//
// 字段取向（与 handler 消费端对齐，openai_chat_completions.go 的 failover 分支）：
//   - RetryableOnSameAccount=false：1005/1001/4015 对**这张号**是确定态，同账号重试
//     只是多花一次上游往返，直接换号；也因此不会误触发 TempUnscheduleRetryableError。
//   - Stage=Inference（非 AccountAuth）：避开 credentialFailoverClientResponse 把文案
//     改写成与 Trae 无关的 Grok 口径，走 mapUpstreamError 的语义映射。
//   - StatusCode 按分类取 429/401/403，耗尽后下发给客户端的文案与排障语义对齐；
//     ResponseBody 仍携带上游原文（经 sanitize）供错误透传规则匹配与 Ops 记录。
func newTraeStreamFailoverError(err error, now time.Time) *UpstreamFailoverError {
	var streamErr *traeStreamError
	if !errors.As(err, &streamErr) || streamErr == nil {
		return nil
	}
	code := strings.TrimSpace(streamErr.Code)
	class := classifyTraeBusinessError(code)
	if !traeFailoverErrorClass(class) {
		return nil
	}

	statusCode := http.StatusBadGateway
	switch class {
	case traeErrorClassQuota:
		statusCode = http.StatusTooManyRequests
	case traeErrorClassSession:
		statusCode = http.StatusUnauthorized
	case traeErrorClassRestrict:
		statusCode = http.StatusForbidden
	}

	message := sanitizeUpstreamErrorMessage(strings.TrimSpace(streamErr.Message))
	if message == "" {
		message = "Trae upstream returned an in-stream error"
	}
	if code != "" {
		message = message + " (code=" + code + ")"
	}

	headers := http.Header{}
	if class == traeErrorClassQuota {
		// 冷却截止时刻与 SetTempUnschedulable 同源（traeQuotaCooldownUntil：默认次日
		// 0 点，4011/4021 持续受限时延长至少 30 分钟）；上限 7 天由 handler 的
		// isSafeRetryAfter 把关，本值不会超 24h。本函数无账号上下文（调用方构造
		// 换号错误时未必带账号），4011 持续判定按 accountID=0 聚合——同进程内所有
		// 无账号调用共享一条限流时间线，语义上仍是「4011 持续中」。
		if delta := traeQuotaCooldownUntil(code, 0, now).Sub(now); delta > 0 {
			headers.Set("Retry-After", strconv.FormatInt(int64(math.Ceil(delta.Seconds())), 10))
		}
	}

	body, marshalErr := json.Marshal(map[string]any{
		"error": map[string]any{
			"type":    "upstream_error",
			"code":    code,
			"message": message,
		},
	})
	if marshalErr != nil {
		body = []byte(`{"error":{"type":"upstream_error","message":"Trae upstream error"}}`)
	}

	return &UpstreamFailoverError{
		StatusCode:        statusCode,
		ResponseBody:      body,
		ResponseHeaders:   headers,
		Stage:             GatewayFailureStageInference,
		Scope:             GatewayFailureScopeAccount,
		Reason:            GatewayFailureReason("trae_" + string(class)),
		NextAccountAction: NextAccountRetry,
	}
}

// markTraeAccountFromBusinessError 网关请求路径的流内错误处置入口：分级落账号状态
// 并写入 Ops 上游错误事件（管理页与排障可见）。同一请求内重复错误帧只处置一次。
//
// 可观测口径：业务错误的真实传输状态是 HTTP 200（错误藏在流内），故
// UpstreamStatusCode 填 200 而非留 0——留 0 会让
// checkSkipMonitoringForUpstreamEvent 直接早退，管理员配的 skip_monitoring 规则将
// 永久不生效。Kind 用 stream_error，与 gateway_forward.go 对 SSE 流内 error 事件
// 的既有范式一致。字典外码不落账号状态（4001 一类请求级语义，避免误标好号），
// 但仍留 Ops 痕迹，否则面板与错误日志完全不可见。
func (s *OpenAIGatewayService) markTraeAccountFromBusinessError(ctx context.Context, c *gin.Context, account *Account, code, message string) {
	if s == nil || account == nil {
		return
	}
	class := classifyTraeBusinessError(code)
	if class == traeErrorClassNone {
		return
	}
	if !traeMarkBizErrorOnce(c, account.ID, strings.TrimSpace(code)) {
		return
	}
	if class == traeErrorClassUnknown {
		logger.L().Debug("trae upstream business error frame not classified",
			zap.Int64("account_id", account.ID), zap.String("code", strings.TrimSpace(code)))
	} else {
		applyTraeBusinessErrorClass(ctx, s.accountRepo, account, strings.TrimSpace(code), class, message)
	}
	if c == nil {
		return
	}
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: http.StatusOK,
		UpstreamURL:        traeChatPath,
		Kind:               "stream_error",
		Stage:              "trae_upstream_frame",
		Reason:             string(class),
		Message:            fmt.Sprintf("trae upstream business error code=%s", strings.TrimSpace(code)),
		Detail:             traeBusinessErrorDetail(code, message),
	})
}

// ── HTTP 4xx/5xx JSON 错误体形态（2026-12-24 实测新增） ─────────────────────────
//
// 【为什么必须补这一段】4011/4021 首次归级（12-24 上午）只接了「HTTP 200 + 流内
// event:error」路径。同日午后上游把同一拒绝改成了**HTTP 403 + JSON 体**形态
// （{"code":4011,"message":"access_rejected [U002]"}），该路径完全没有 Trae 错误码
// 处置：403 落通用 failover（shouldFailoverUpstreamError 状态集），会逐号重放，但
// 账号不落任何状态（rate limit 规则不认识 4011）、不出 429/Retry-After、无「重登
// 无效」提示——用户侧表现为「重新登录也没用，一直 403」。
//
// 本函数从上游 HTTP 错误体提取 Trae 业务码，与流内形态**同一分级、同一处置**：
// 落账号状态（markTraeAccountFromBusinessError，含按请求去重）并构造与
// newTraeStreamFailoverError 同口径的 UpstreamFailoverError（quota → 429 +
// Retry-After，session → 401，restrict → 403）。字典外码返回 nil，走通用链路。

// traeHTTPErrorBusinessCode 从上游 HTTP 错误体提取 Trae 业务码。
// 实测形态：{"code":4011,"message":"access_rejected [U002]"}（code 为 JSON 数字）；
// 兼容字符串形态与 extractUpstreamErrorCode 的 "error.code" 嵌套形态。
func traeHTTPErrorBusinessCode(body []byte) (code, message string) {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return "", ""
	}
	code = strings.TrimSpace(extractUpstreamErrorCode(body))
	if code == "" {
		if n := gjson.GetBytes(body, "code"); n.Exists() {
			code = n.String()
		}
	}
	message = strings.TrimSpace(extractUpstreamErrorMessage(body))
	return code, message
}

// handleTraeHTTPErrorBody 对 Trae 上游 HTTP >=400 响应做业务码分级处置。
// 返回 nil 表示字典外码（或无码）：调用方继续走通用 failover 链路。
func (s *OpenAIGatewayService) handleTraeHTTPErrorBody(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, body []byte, upstreamMsg string) *UpstreamFailoverError {
	if s == nil || account == nil || !account.IsTrae() || resp == nil {
		return nil
	}
	code, message := traeHTTPErrorBusinessCode(body)
	if code == "" {
		return nil
	}
	class := classifyTraeBusinessError(code)
	if class == traeErrorClassNone {
		return nil
	}
	// 落账号状态与流内路径同源（含按请求去重；上游重发同码只处置一次）。
	if class != traeErrorClassUnknown {
		applyTraeBusinessErrorClass(ctx, s.accountRepo, account, code, class, message)
	} else {
		logger.L().Debug("trae upstream http error code not classified",
			zap.Int64("account_id", account.ID), zap.String("code", code), zap.Int("status", resp.StatusCode))
	}
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: resp.StatusCode,
		UpstreamURL:        traeChatPath,
		Kind:               "http_error",
		Stage:              "trae_upstream_http",
		Reason:             string(class),
		Message:            fmt.Sprintf("trae upstream http error code=%s status=%d", code, resp.StatusCode),
		Detail:             traeBusinessErrorDetail(code, message),
	})

	// failover 口径与 newTraeStreamFailoverError 一致：quota/session/restrict 都是
	// 这张号的局部问题，换号；unknown 不落状态也不换号（请求级语义）。
	if !traeFailoverErrorClass(class) {
		return nil
	}
	statusCode := http.StatusBadGateway
	switch class {
	case traeErrorClassQuota:
		statusCode = http.StatusTooManyRequests
	case traeErrorClassSession:
		statusCode = http.StatusUnauthorized
	case traeErrorClassRestrict:
		statusCode = http.StatusForbidden
	}
	msg := sanitizeUpstreamErrorMessage(strings.TrimSpace(message))
	if msg == "" {
		msg = "Trae upstream rejected the request"
	}
	msg = msg + " (code=" + code + ")"

	headers := http.Header{}
	if class == traeErrorClassQuota {
		// 与 applyTraeBusinessErrorClass 的落库冷却同源（持续限流感知，见
		// traeQuotaCooldownUntil）；本函数内 applyTraeBusinessErrorClass 刚记录过
		// 首次命中，此处再调 note 必然返回 true（持续窗口内），口径一致。
		if delta := traeQuotaCooldownUntil(code, account.ID, time.Now()).Sub(time.Now()); delta > 0 {
			headers.Set("Retry-After", strconv.FormatInt(int64(math.Ceil(delta.Seconds())), 10))
		}
	}
	errBody, marshalErr := json.Marshal(map[string]any{
		"error": map[string]any{
			"type":    "upstream_error",
			"code":    code,
			"message": msg,
		},
	})
	if marshalErr != nil {
		errBody = []byte(`{"error":{"type":"upstream_error","message":"Trae upstream error"}}`)
	}
	return &UpstreamFailoverError{
		StatusCode:        statusCode,
		ResponseBody:      errBody,
		ResponseHeaders:   headers,
		Stage:             GatewayFailureStageInference,
		Scope:             GatewayFailureScopeAccount,
		Reason:            GatewayFailureReason("trae_" + string(class)),
		NextAccountAction: NextAccountRetry,
	}
}
