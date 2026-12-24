package service

// workbuddy_client.go WorkBuddy 上游客户端：chat 出站发送与 token 刷新
// （移植自 workbuddy2api/internal/upstream/client.go 的 ChatStreamContext / RefreshToken，
// 发送模式对齐 sub2api 的 sendCCUpstreamRequest：detachUpstreamContext、
// WithHTTPUpstreamProfile(HTTPUpstreamProfileOpenAI)、doOpenAIUpstream、
// handleOpenAIUpstreamTransportError）。
//
// 上游只支持流式：请求体恒被 PrepareWorkbuddyBody 强制 stream:true；
// clientStream=false（客户端要非流式）时网关读取全流聚合为单个 CC JSON 响应。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	// workbuddyTokenRefreshSkewMax 预刷新窗口的**上限**：access_token 距过期不足该时长时先刷新。
	//
	// 【为何按天而不按分钟】WorkBuddy 的 access_token 寿命约 45 天（实测 exp 距 iat
	// 精确 45 天）。在旧的 10min 窗口下，token 只在「即将过期的那 10 分钟」会被请求路径
	// 补刷；若那段时间没有流量（夜间/低峰），或恰好遇上上游抖动而刷新失败，token 会直接
	// 过期，下一个请求就撞 401（2026-10-24 全量 401 事件）。抬到 24h 后，只要当天有任何
	// 一次请求就会把 token 提前换新，且换后 exp 推后 45 天，不会反复刷。
	//
	// 【为何是「上限」而不是固定值】若上游某天只发短寿命 token（例如 expiresIn=3600），
	// 固定 24h 窗口会变成「刚刚刷完就又认为需要刷」→ 每个请求都打一次 refresh endpoint，
	// 形成刷新风暴（会把上游限流/风控惹毛，反而制造新的 401）。
	// 因此实际窗口统一经 workbuddyEffectiveRefreshSkew 夹逼到「寿命的 1/4」。
	workbuddyTokenRefreshSkewMax = 24 * time.Hour

	// workbuddyTokenRefreshSkewFallback 无法从 token 推出寿命时（非 JWT / 缺 iat）的
	// 保守预刷新窗口。保持改造前的 10min 语义：无寿命信息时宁可不提前刷，
	// 也不能因猜测而制造刷新风暴。
	workbuddyTokenRefreshSkewFallback = 10 * time.Minute

	// workbuddyRefreshTimeout 单次 refresh 网络调用的总时长上限。
	workbuddyRefreshTimeout = 30 * time.Second

	// workbuddyRefreshExpiresInMax refresh 响应 expiresIn/refreshExpiresIn 的量级上限
	// （10 年，纯防御值：超限视为上游脏数据，不落库，防止 NeedsRefresh 永假导致 token 永不刷新）。
	workbuddyRefreshExpiresInMax = 10 * 365 * 24 * time.Hour

	// workbuddyRefreshRotationWindow 后台强制轮换窗口：距 refresh_token 寿命终点不足
	// 该时长时，即便 access_token 还很新鲜也要主动换票一次。
	//
	// 【为什么必须有这个窗口（2026-12-21 批量 401 事件）】上游对 refresh_token 有独立
	// 寿命（实测 refreshExpiresIn≈29 天），且「长期不用/同账号他处重登」都会导致被上游
	// 撤销（12153 refresh token revoked）。旧实现只按 access_token 的 expires_at 判刷新：
	// 45 天寿命的 access_token 剩余 11 天时窗口才打开，而 refresh_token 可能只剩几天，
	// 且无流量账号根本没人触发预刷新 —— 直到某天第一次去续，才发现票已被撤销，只能重登。
	// 有了这个窗口：只要后台刷新周期还在跑，refresh_token 会在寿命终点前被主动轮换，
	// 轮换同时把 access_token 续新 45 天，两个寿命被锁在同一节奏上。
	//
	// 取 24h 与 workbuddyTokenRefreshSkewMax 同量级：足够在正常刷新周期（分钟级）里
	// 命中多次，又不至于让刚轮换完的票立刻又满足条件（轮换后 refreshExpiresAt 推后
	// 约 29 天，远超本窗口）。
	workbuddyRefreshRotationWindow = 24 * time.Hour

	// workbuddyRefreshExpiresInDefault 上游未下发 refreshExpiresIn 时，对 refresh_token
	// 寿命的保守估算（21 天 < 实测 CN 值≈29 天）：宁可比真实寿命早换票，不可晚 ——
	// 晚换的代价是 12153 revoked 后只能人工重登。仅用于「上游确认轮换了 refresh_token
	// 但没告诉寿命」的场景；存量账号（从未轮换过、也没有 refreshExpiresIn 样本）不落
	// 该字段，维持「未知」语义，由 revoked 哨兵兜底标 error。
	workbuddyRefreshExpiresInDefault = 21 * 24 * time.Hour

	// workbuddyUpstreamErrorBodyLimit 上游错误体读取上限（错误透传只需摘要）。
	workbuddyUpstreamErrorBodyLimit int64 = 1 << 20

	// workbuddyAggregateReadLimit 非流式聚合路径的整流体读取上限
	// （16MB 已远超最大输出上限对应的文本量）。
	workbuddyAggregateReadLimit int64 = 16 << 20
)

// workbuddyRefreshLocks 同一账号并发刷新互斥（按 account ID）。
// 请求路径的预刷新与 401 重试刷新共用：锁内双检（token 快照变化即认为他人已完成），
// 同一账号并发刷新只做一次。
var workbuddyRefreshLocks sync.Map // key: int64(accountID), value: *contextMutex

// workbuddyRefreshLock 返回账号级刷新锁（不存在则惰性创建）。
func workbuddyRefreshLock(accountID int64) *contextMutex {
	actual, _ := workbuddyRefreshLocks.LoadOrStore(accountID, newContextMutex())
	mu, ok := actual.(*contextMutex)
	if !ok {
		mu = newContextMutex()
		workbuddyRefreshLocks.Store(accountID, mu)
	}
	return mu
}

// workbuddyEffectiveRefreshSkew 计算该凭据实际生效的提前刷新窗口。
//
// 规则：
//  1. 能从 token 的 iat/exp 推出寿命 L（L > 0）⇒ 窗口 = min(24h, L/4)，下限 10min；
//  2. 推不出寿命（非 JWT / 缺 iat / 数据非法）⇒ 10min（保守旧行为）。
//
// 为何是 L/4：保证「刚刷完的新 token 不会被立即再刷」——只要 L > 4×窗口就不会风暴，
// 而 L/4 天然满足。对真实的 45 天 token：L/4 ≈ 11 天 > 24h ⇒ 取 24h（设计意图）；
// 对假设的 1h token：L/4 = 15min ⇒ 取 15min，刷完后剩 1h > 15min，不风暴。
//
// 回归背景（2026-10-25 实测）：固定 24h 曾把「expiresIn=3600 的刷新响应」误判为
// 立刻又该刷，导致一次签到请求连打两次 refresh，被既有用例
// TestWorkBuddyCheckin401RefreshesAndRetriesOnce（断言 refreshCalls==1，实际 2）当场抓到。
// 本函数就是这个回归的防线，不要把窗口改回固定值。
func workbuddyEffectiveRefreshSkew(creds WorkbuddyCredentials) time.Duration {
	if lifetime := workbuddyCredentialLifetime(creds); lifetime > 0 {
		quarter := lifetime / 4
		if quarter < workbuddyTokenRefreshSkewFallback {
			return workbuddyTokenRefreshSkewFallback
		}
		if quarter < workbuddyTokenRefreshSkewMax {
			return quarter
		}
		return workbuddyTokenRefreshSkewMax
	}
	return workbuddyTokenRefreshSkewFallback
}

// workbuddyCredentialLifetime 从 token 的 iat/exp 估算总寿命；不可知时返回 0。
// 用 token 自带寿命而不是 expires_at：后者是可能被 refresh 响应改写过的派生值，
// 而 iat/exp 是签发时就固定的，不受本地回写影响。
func workbuddyCredentialLifetime(creds WorkbuddyCredentials) time.Duration {
	claims, ok := workbuddyParseJWTClaims(creds.AccessToken)
	if !ok || claims.Iat <= 0 || claims.Exp <= claims.Iat {
		return 0
	}
	return time.Duration(claims.Exp-claims.Iat) * time.Second
}

// workbuddyTokenNeedsRefresh 报告凭据是否需要刷新：
//   - access_token 为空 → 必须刷新；
//   - refreshExpiresAt 为正且距过期不足 workbuddyRefreshRotationWindow → 必须刷新
//     （refresh_token 自身寿命驱动的强制轮换，见常量注释的 2026-12-21 事件）；
//   - expires_at 缺失/非正 → 不主动刷新（无过期信息时避免把有效 token 刷掉）；
//     （补充：读取路径已用 JWT exp 兜底，因此这里只在 token 根本不是 JWT 时才走到，
//     见 workbuddy_jwt.go）
//   - 距过期不足「有效窗口」→ 刷新（见 workbuddyEffectiveRefreshSkew，最长 24h）。
func workbuddyTokenNeedsRefresh(creds WorkbuddyCredentials, now time.Time) bool {
	if strings.TrimSpace(creds.AccessToken) == "" {
		return true
	}
	if creds.RefreshExpiresAt > 0 && now.Add(workbuddyRefreshRotationWindow).Unix() >= creds.RefreshExpiresAt {
		return true
	}
	if creds.ExpiresAt <= 0 {
		return false
	}
	return now.Add(workbuddyEffectiveRefreshSkew(creds)).Unix() >= creds.ExpiresAt
}

// workbuddyRefreshFailureError 把 refresh 端点的拒绝响应（HTTP >=400 或 200 + 业务码）
// 归一为错误。12153（refresh token revoked）额外包上哨兵 errWorkbuddyRefreshTokenRevoked，
// 让后台刷新链把它识别为不可自愈（isNonRetryableRefreshError），直接标 error + 告警，
// 而不是对已死的票反复重试（2026-12-21 批量 401 事件）。
// 四条刷新路径共用，判定口径一致。
func workbuddyRefreshFailureError(statusCode int, raw []byte, env *workbuddyRefreshResponse) error {
	if env != nil {
		if env.Code == workbuddyCodeRefreshTokenRevoked {
			return fmt.Errorf("workbuddy token refresh failed: code=%d msg=%s: %w",
				env.Code, strings.TrimSpace(env.Msg), errWorkbuddyRefreshTokenRevoked)
		}
		if env.Code != 0 {
			return fmt.Errorf("workbuddy token refresh failed: code=%d msg=%s",
				env.Code, strings.TrimSpace(env.Msg))
		}
	}
	return fmt.Errorf("workbuddy token refresh failed: HTTP %d: %s",
		statusCode, workbuddyTruncateForError(string(raw)))
}

// applyWorkbuddyRefreshEnvelope 把一次 refresh 响应的 token 相关字段写进新凭据 map
// （调用方先 shallowCopyMap 旧凭据，保留 model_mapping / realm / uid 等无关字段）。
//
// 【为什么收敛成单一函数】网关 / 后台刷新器 / 账号测试 / 积分签到四条刷新路径
// 历史上各自复制了一份写回逻辑，已经出现过 expires_at 兜底口径互相漂移的问题
// （见各调用点注释）。refreshExpiresIn → refresh_expires_at 是第五份要同步的语义，
// 再复制就是第五次漂移机会 —— 统一从这里走。
//
// 写回优先级（与 2026-10-25 实测教训一致）：
//   - expires_at：expiresIn（上游明文）优先 → 新 token 的 JWT exp 兜底 → 都无则删旧值
//     （旧值描述的是已被换掉的旧 token，留着会让「刚刷完就被认为不需刷」）；
//   - refresh_token：仅在新值非空时覆盖（上游轮换语义）；
//   - refresh_expires_at：refreshExpiresIn 优先 → 上游未下发时按「轮换时刻 + 默认寿命」
//     估算（见 workbuddyRefreshExpiresInDefault），保证强制轮换窗口对存量账号也能生效。
func applyWorkbuddyRefreshEnvelope(next map[string]any, env workbuddyRefreshResponse, now time.Time) {
	next["access_token"] = env.Data.AccessToken
	if rt := strings.TrimSpace(env.Data.RefreshToken); rt != "" {
		next["refresh_token"] = rt
	}
	if env.Data.ExpiresIn > 0 && time.Duration(env.Data.ExpiresIn)*time.Second < workbuddyRefreshExpiresInMax {
		next["expires_at"] = now.Add(time.Duration(env.Data.ExpiresIn) * time.Second).Unix()
	} else if exp := workbuddyJWTExpiry(env.Data.AccessToken); exp > 0 {
		next["expires_at"] = exp
	} else {
		delete(next, "expires_at")
	}
	// refresh_expires_at：refresh_token 自身的到期时刻（epoch 秒）。上游明文
	// refreshExpiresIn 优先；上游轮换了 refresh_token 但没给寿命时，按默认寿命从
	// 「本次轮换时刻」估算 —— refresh_token 只会在轮换时换票，所以「刚轮换完 +
	// 默认寿命」就是当前这张票的最优估计。上游没轮换（未下发新 refreshToken）且
	// 没给寿命时不落该字段，维持「未知」语义。超量级（脏数据）不落。
	rotatedRefreshToken := strings.TrimSpace(env.Data.RefreshToken) != ""
	if env.Data.RefreshExpiresIn > 0 && time.Duration(env.Data.RefreshExpiresIn)*time.Second < workbuddyRefreshExpiresInMax {
		next["refresh_expires_at"] = now.Add(time.Duration(env.Data.RefreshExpiresIn) * time.Second).Unix()
	} else if rotatedRefreshToken {
		next["refresh_expires_at"] = now.Add(workbuddyRefreshExpiresInDefault).Unix()
	}
	if d := strings.TrimSpace(env.Data.Domain); d != "" {
		next["domain"] = d
	}
}

// sendWorkbuddyUpstreamRequest 构建并发送 WorkBuddy chat 上游请求。
//
// 流程：
//  1. 取凭据；access_token 为空或临近过期且有 refresh_token → 先刷新；
//  2. PrepareWorkbuddyBody 变换 body（强制 stream、协议归一、global 兜底 system）；
//  3. 目标 URL = 账号 base_url + /v2/chat/completions（经 validateUpstreamBaseURL 校验）；
//  4. 分离上游 context + OpenAI HTTP profile + 全套 workbuddy 头（会话头族从 gin.Context 透传）；
//  5. >=400：读 body（1MB 上限）后回卷；401 且有 refresh_token → 刷新一次后重试一次
//     （重试仍失败原样返回 resp 交由上层处理）；非 401 直接返回；
//  6. <400：clientStream=true 包装规范化 SSE 流；false 读取全流聚合为 CC JSON 假 resp。
func (s *OpenAIGatewayService) sendWorkbuddyUpstreamRequest(ctx context.Context, c *gin.Context, account *Account, ccBody []byte, clientStream bool) (*http.Response, error) {
	if account == nil || !account.IsWorkbuddy() {
		return nil, fmt.Errorf("workbuddy upstream request requires a workbuddy account")
	}
	realm := account.GetWorkbuddyRealm()
	creds := account.GetWorkbuddyCredentials()
	// 1) 预刷新：临近过期先换 token（失败且无可用 token 时中止；有旧 token 则宽容放行，
	//    上游若拒绝会走 401 重试路径）。
	if workbuddyTokenNeedsRefresh(creds, time.Now()) && strings.TrimSpace(creds.RefreshToken) != "" {
		if err := s.refreshWorkbuddyToken(ctx, account); err != nil {
			logger.L().Warn("workbuddy pre-flight token refresh failed",
				zap.Int64("account_id", account.ID), zap.Error(err))
			creds = account.GetWorkbuddyCredentials()
			if strings.TrimSpace(creds.AccessToken) == "" {
				return nil, fmt.Errorf("workbuddy account %d has no usable access token: %w", account.ID, err)
			}
		} else {
			creds = account.GetWorkbuddyCredentials()
		}
	}
	// 2) body 变换：realm 归一化 + uid 兜底。【注意】prompt_cache_key 注入已于 2026-11-01
	//    剔除，当前 PrepareWorkbuddyBody 只读 creds.Realm 与 creds.SanitizeFingerprints，
	//    不再读 UID —— 保留兜底是为了后续消费点不得拿到空 uid，而不是为了派生身份值
	//    （拿 uid 派生任何出站恒定值正是本次剔除的形态，见 workbuddyStableUID 注释）。
	payloadCreds := creds
	payloadCreds.Realm = realm
	if strings.TrimSpace(payloadCreds.UID) == "" {
		payloadCreds.UID = workbuddyStableUID(payloadCreds, account)
	}
	prepared := PrepareWorkbuddyBody(ccBody, payloadCreds)
	// 3) 目标 URL：账号 base_url + chat 路径，出站前经安全校验。
	baseURL := account.GetWorkbuddyBaseURL()
	if strings.TrimSpace(baseURL) == "" {
		return nil, fmt.Errorf("workbuddy account %d missing base_url", account.ID)
	}
	validatedBase, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid workbuddy base_url: %w", err)
	}
	targetURL := strings.TrimRight(validatedBase, "/") + workbuddyChatPath

	// 会话头族元数据：入站透传优先 → body 显式值 → 按会话/轮锚点派生稳定值。
	// 本函数内多次出站（401 重试）复用同一份 meta ⇒ 会话/轮身份不轮换。
	// account 参与派生只为账号隔离（换号得到不同 cid），不是为了恒定。
	meta := resolveWorkbuddyChatMeta(c, account, prepared)
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	buildRequest := func(current WorkbuddyCredentials) (*http.Request, error) {
		upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
		upstreamReq, reqErr := http.NewRequestWithContext(upstreamCtx, http.MethodPost, targetURL, bytes.NewReader(prepared))
		releaseUpstreamCtx()
		if reqErr != nil {
			return nil, fmt.Errorf("build workbuddy upstream request: %w", reqErr)
		}
		upstreamReq = upstreamReq.WithContext(WithHTTPUpstreamProfile(upstreamReq.Context(), HTTPUpstreamProfileOpenAI))
		applyWorkbuddyChatHeaders(upstreamReq, current, account, realm, meta)
		return upstreamReq, nil
	}
	// 4) 首次发送。
	upstreamReq, err := buildRequest(creds)
	if err != nil {
		return nil, err
	}
	resp, err := s.doOpenAIUpstream(upstreamReq, proxyURL, account)
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	// 5) >=400 错误路径。
	if resp.StatusCode >= 400 {
		workbuddyReadAndRewindBody(resp)
		if resp.StatusCode == http.StatusUnauthorized && strings.TrimSpace(creds.RefreshToken) != "" {
			// 401：刷新一次 token 后重建请求重试一次。
			if refreshErr := s.refreshWorkbuddyToken(ctx, account); refreshErr != nil {
				// 刷新失败分两种处置：
				//  - refresh_token 已被上游撤销（12153 哨兵）：票已死、不可自愈，必须直接
				//    标 error + 告警停调度，不能只 Warn 后把 401 原样透传——否则上层 ratelimit
				//    拿到的是 openresty 的 HTML 401 页（顶层无 JSON code），12153 判据落空，
				//    账号落到「临时冷却等自愈」分支，冷却结束又撞同一张死票，形成盲打循环
				//    （2026-12-22 账号 46/47 从 13:13 盲打到 18:19 的直接原因）。
				//  - 其它刷新失败（网络抖动 / 上游 5xx）：保持原样透传 401，交由上层按临时错误处理。
				if isWorkbuddyRefreshTokenRevokedError(refreshErr) {
					logger.L().Error("workbuddy refresh token revoked, marking account error",
						zap.Int64("account_id", account.ID), zap.Error(refreshErr))
					if s.rateLimitService != nil {
						s.rateLimitService.handleAuthError(ctx, account,
							"WorkBuddy 401: refresh token revoked by upstream (code 12153), re-login required")
					} else if s.accountRepo != nil {
						_ = s.accountRepo.SetError(ctx, account.ID,
							"WorkBuddy 401: refresh token revoked by upstream (code 12153), re-login required")
					}
					return resp, nil
				}
				logger.L().Warn("workbuddy 401 retry token refresh failed",
					zap.Int64("account_id", account.ID), zap.Error(refreshErr))
				return resp, nil
			}
			refreshed := account.GetWorkbuddyCredentials()
			retryReq, buildErr := buildRequest(refreshed)
			if buildErr != nil {
				logger.L().Warn("workbuddy 401 retry request build failed",
					zap.Int64("account_id", account.ID), zap.Error(buildErr))
				return resp, nil
			}
			retryResp, retryErr := s.doOpenAIUpstream(retryReq, proxyURL, account)
			if retryErr != nil {
				return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, retryErr, false)
			}
			if retryResp.StatusCode >= 400 {
				// 重试仍失败：读 body 后回卷，原样返回交由上层处理（错误透传语义）。
				workbuddyReadAndRewindBody(retryResp)
				return retryResp, nil
			}
			// 重试成功：替换 resp 后落入下方成功路径，与首次成功同样执行 SSE 规范化
			// （流式）/ 整流体聚合（非流式）。早期实现在此直接 return，导致重试成功的
			// 非流式请求把原始 SSE 文本当 JSON 回给客户端、流式请求绕过规范化保障。
			resp = retryResp
		} else {
			return resp, nil
		}
	}
	// 6) <400 成功路径。
	if clientStream {
		// 流式：包装为规范化 SSE 流（Content-Type 提示下游按 SSE 透传）。
		// 注入错误帧处置回调：WorkBuddy 的主要拒绝形态是 HTTP 200 + 流内 error 帧，
		// 不进这里的话，账号被上游限额后面板仍显示「正常」、调度持续选用。
		reader := newWorkbuddySSEReaderWithHook(resp.Body, s.workbuddyStreamErrorHandler(ctx, c, account))
		// 【交付观察器】回调只管「落账号状态」与 Ops 事件挂靠，而 appendOpsUpstreamError
		// 不会自己建 ops_error_logs 行，也不是 SLA 失败。没有这一层，带内错误仍被
		// streamRawChatCompletions 当成成功（面板显示「成功」）——与 Qoder 同构缺陷。
		resp.Body = io.NopCloser(newWorkbuddySSEDeliveryReader(reader, func() {
			// reader 的 ErrFrameCode 已由 upstreamErrFrameDelivered 排除本地兜底帧；
			// 这里再传一次值，由标记函数的同一道闸门收敛（两处共用一套判据）。
			s.workbuddyMarkDeliveredInBandError(c, account, reader.errFrameCode, reader.errFrameMessage)
		}))
		resp.Header = resp.Header.Clone()
		resp.Header.Set("Content-Type", "text/event-stream")
		return resp, nil
	}
	// 非流式：读取全流（有界）聚合为单个 CC JSON 响应，构造假 resp 返回。
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, workbuddyAggregateReadLimit))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read workbuddy upstream stream: %w", readErr)
	}
	// 与流式共用同一个处置回调：非流式客户端只能在这条路上看到上游的流内 error 帧，
	// 不接就会出现「流式能冷却、非流式不能」的不对称半成品。
	aggregated, usage, aggErr := aggregateWorkbuddySSEWithHook(bytes.NewReader(raw), s.workbuddyStreamErrorHandler(ctx, c, account))
	if aggErr != nil {
		return nil, aggErr
	}
	// 【非流式也要计入 SLA 失败】流式路径靠 workbuddySSEDeliveryReader 在交付点补记
	// MarkOpsStreamFailure，非流式没有那个交付点（聚合在内存里就结束了）。不补这一道时，
	// 「上游 200 + 只有 error 帧」的非流式请求会落一份 HTTP 200 + 空 content 的响应，
	// 而 Ops 侧只有一条挂靠的 upstream 事件、**不算请求失败**——运营面板仍然把它当成功。
	// 本机探针实测（修复前）：status=200 object=chat.completion content="" opsMarked(SLA)=false。
	//
	// 语义边界：只改可观测性，**不改响应体形态**（仍回空 content 的 200；要改成错误响应
	// 属对外协议变更，需单独决策）。客户端断开时不记，口径同流式路径。
	if frameCode, frameMsg, ok := workbuddyInBandFailureFromAggregate(raw); ok {
		s.workbuddyMarkDeliveredInBandError(c, account, frameCode, frameMsg)
	}
	// usage 已内嵌于聚合 JSON（body.usage，含补全的 total_tokens），由上层解析；
	// 此处返回值供测试与后续集成使用。
	_ = usage
	resp.Body = io.NopCloser(bytes.NewReader(aggregated))
	resp.Header = resp.Header.Clone()
	resp.Header.Set("Content-Type", "application/json")
	resp.StatusCode = http.StatusOK
	resp.Status = "200 OK"
	resp.ContentLength = int64(len(aggregated))
	return resp, nil
}

// workbuddyReadAndRewindBody 读取上游错误体（1MB 上限）后把 resp.Body 回卷为
// 可重读副本（上层错误处理链需要再次读取），返回读取到的原始字节。
func workbuddyReadAndRewindBody(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, workbuddyUpstreamErrorBodyLimit))
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return body
}

// workbuddyRefreshResponse refresh 接口的响应信封：
// {code, msg, data:{accessToken, refreshToken, expiresIn, refreshExpiresIn, domain}}。
//
// refreshExpiresIn（refresh_token 自身剩余寿命，秒）是 2026-12-21 批量 401 事件的
// 关键缺口：旧信封只解析 expiresIn，refresh_token 的寿命完全不可见，无法在它被上游
// 撤销/过期前主动轮换（见 workbuddyRefreshRotationWindow 注释）。
type workbuddyRefreshResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		AccessToken      string `json:"accessToken"`
		RefreshToken     string `json:"refreshToken"`
		ExpiresIn        int64  `json:"expiresIn"`
		RefreshExpiresIn int64  `json:"refreshExpiresIn"`
		Domain           string `json:"domain"`
	} `json:"data"`
}

// refreshWorkbuddyToken 刷新账号 access token 并写回凭据。
//
// 并发控制：按账号 ID 的锁 + 锁内双检（锁等待期间 access_token 快照变化 → 认为
// 另一 goroutine 已完成刷新，直接返回；与现有 refresher 的「并发刷新只做一次」一致）。
//
// 成功时更新 account.Credentials（access_token/refresh_token/expires_at/domain，
// 缺省字段保留旧值）并通过 persistAccountCredentials 写库；写库失败返回错误，
// 但内存凭据已更新（请求路径可继续使用新 token）。
func (s *OpenAIGatewayService) refreshWorkbuddyToken(ctx context.Context, account *Account) error {
	if account == nil || !account.IsWorkbuddy() {
		return fmt.Errorf("workbuddy token refresh requires a workbuddy account")
	}
	snapshot := strings.TrimSpace(account.GetWorkbuddyCredentials().AccessToken)
	lock := workbuddyRefreshLock(account.ID)
	if err := lock.Lock(ctx); err != nil {
		return err
	}
	defer lock.Unlock()
	// 锁内双检：token 快照已被他人改写 → 并发刷新已完成，本次不重复刷新。
	if strings.TrimSpace(account.GetWorkbuddyCredentials().AccessToken) != snapshot {
		return nil
	}
	creds := account.GetWorkbuddyCredentials()
	refreshToken := strings.TrimSpace(creds.RefreshToken)
	if refreshToken == "" {
		return fmt.Errorf("workbuddy account %d has no refresh token", account.ID)
	}
	baseURL := account.GetWorkbuddyBaseURL()
	if strings.TrimSpace(baseURL) == "" {
		return fmt.Errorf("workbuddy account %d missing base_url", account.ID)
	}
	validatedBase, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return fmt.Errorf("invalid workbuddy base_url: %w", err)
	}
	targetURL := strings.TrimRight(validatedBase, "/") + workbuddyRefreshPath

	reqCtx, cancel := context.WithTimeout(ctx, workbuddyRefreshTimeout)
	defer cancel()
	// 【2026-12-23 真机对齐】请求体恒为 `{}`：5.9.3 真机 refresh 请求体是 2 字节 `{}`
	// （Content-Length: 2），不是空 body。旧实现 nil reader → Content-Length: 0，
	// 与客户端不同（workbuddy2api-panel doRefresh 同款修正）。
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, strings.NewReader("{}"))
	if err != nil {
		return fmt.Errorf("build workbuddy refresh request: %w", err)
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	applyWorkbuddyRefreshHeaders(req, creds, account, account.GetWorkbuddyRealm())
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	resp, err := s.doOpenAIUpstream(req, proxyURL, account)
	if err != nil {
		return fmt.Errorf("workbuddy token refresh transport error: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, workbuddyUpstreamErrorBodyLimit))
	if err != nil {
		return fmt.Errorf("read workbuddy refresh response: %w", err)
	}
	if resp.StatusCode >= 400 {
		var env workbuddyRefreshResponse
		_ = json.Unmarshal(raw, &env)
		return workbuddyRefreshFailureError(resp.StatusCode, raw, &env)
	}
	var env workbuddyRefreshResponse
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("parse workbuddy refresh response: %w", err)
	}
	if env.Code != 0 {
		return workbuddyRefreshFailureError(resp.StatusCode, raw, &env)
	}
	if strings.TrimSpace(env.Data.AccessToken) == "" {
		return fmt.Errorf("workbuddy token refresh failed: no accessToken in response — re-login required")
	}
	// 写回：先更新内存凭据（请求路径立即可用），再持久化到账号库。
	// token 相关字段的写回优先级统一收敛在 applyWorkbuddyRefreshEnvelope（四条刷新
	// 路径共用），此处不再各自复制。
	next := shallowCopyMap(account.Credentials)
	applyWorkbuddyRefreshEnvelope(next, env, time.Now())
	account.Credentials = next
	if err := persistAccountCredentials(ctx, s.accountRepo, account, account.Credentials); err != nil {
		return fmt.Errorf("persist workbuddy credentials: %w", err)
	}
	return nil
}

// workbuddyTruncateForError 错误消息里的上游 body 摘要（截断到 200 字符，
// 与仓库错误透传链路的既有口径一致）。
func workbuddyTruncateForError(s string) string {
	s = strings.TrimSpace(s)
	const maxLen = 200
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// workbuddyIsEmptyStreamError 报告错误是否为「上游空流」（无有效 SSE 帧）——
// 供上层在非流式聚合路径把空流记为 502 upstream_parse 观测。
func workbuddyIsEmptyStreamError(err error) bool {
	return errors.Is(err, errWorkbuddyEmptyStream)
}
