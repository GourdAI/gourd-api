package service

// qoder_client.go Qoder 上游客户端：chat 出站发送与 PAT → securityOauthToken 交换。
//
// 发送模式对齐 sendWorkbuddyUpstreamRequest：detachUpstreamContext、
// WithHTTPUpstreamProfile(HTTPUpstreamProfileOpenAI)、doOpenAIUpstream、
// handleOpenAIUpstreamTransportError。
//
// Qoder 无独立 token 刷新端点：dt- 设备令牌失效只能报错（重新 OAuth 登录）；
// 持 PAT/刷新令牌（pt-/drt-）且无 securityOauthToken 时先经 jobToken 交换
// （仿 workbuddy 的预刷新模式，账号级锁 + 凭据写回）。
//
// 上游只支持流式：请求体恒被 BuildQoderBody 强制 stream:true；clientStream=false
// 时网关读取全流聚合为单个 CC JSON 响应。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

const (
	// qoderJobTokenExchangeTimeout 单次 jobToken 交换的总时长上限。
	qoderJobTokenExchangeTimeout = 30 * time.Second

	// qoderJobTokenExpiresInMax 交换响应 expires_in 的量级上限（10 年防御值）。
	qoderJobTokenExpiresInMax = 10 * 365 * 24 * time.Hour
)

// qoderJobTokenLocks 同一账号并发交换互斥（按 account ID，模式对齐 workbuddyRefreshLocks）。
var qoderJobTokenLocks sync.Map // key: int64(accountID), value: *contextMutex

// qoderJobTokenLock 返回账号级交换锁（不存在则惰性创建）。
func qoderJobTokenLock(accountID int64) *contextMutex {
	actual, _ := qoderJobTokenLocks.LoadOrStore(accountID, newContextMutex())
	mu, ok := actual.(*contextMutex)
	if !ok {
		mu = newContextMutex()
		qoderJobTokenLocks.Store(accountID, mu)
	}
	return mu
}

// qoderNeedsJobTokenExchange 报告凭据是否需要先做 jobToken 交换：
// access_token 为空且持有 PAT/刷新令牌时必须先换取 securityOauthToken。
// （dt- 设备令牌直用；securityOauthToken 过期无刷新端点，失效即 401 报错。）
func qoderNeedsJobTokenExchange(creds QoderCredentials) bool {
	if strings.TrimSpace(creds.AccessToken) != "" {
		return false
	}
	return strings.TrimSpace(creds.PersonalToken) != "" || strings.TrimSpace(creds.RefreshToken) != ""
}

// qoderUserinfoFetcher 是身份拉取函数签名（生产传 qoderFetchUserinfo，单测注入 stub）。
type qoderUserinfoFetcher func(ctx context.Context, token, userinfoURL string) (*qoderUserinfoResponse, error)

// qoderHealIdentity 出站身份自愈：COSY 会话的 uid 必须为真实账号 ID
// （实测：uid 缺失回落伪值时上游 chat 恒返 105 Login expired，而 userinfo
// 对同一 dt- 仍 200——仅 chat 网关校验 uid）。uid 为空且持可用令牌时
// best-effort 拉 userinfo 回填 uid/nickname 并持久化；任何失败不阻断主流程。
// userinfo URL 随账号端点解析（base_url 自定义中转时同源，单测得以注入假上游）。
func qoderHealIdentity(ctx context.Context, repo AccountRepository, account *Account, creds QoderCredentials, fetch qoderUserinfoFetcher) QoderCredentials {
	if account == nil || strings.TrimSpace(creds.UID) != "" {
		return creds
	}
	token := strings.TrimSpace(creds.AccessToken)
	if token == "" {
		return creds
	}
	if fetch == nil {
		fetch = qoderFetchUserinfo
	}
	eps := resolveQoderEndpoints(account.GetQoderRealm(), account.GetQoderBaseURL())
	ui, err := fetch(ctx, token, eps.UserinfoURL)
	if err != nil || ui == nil || strings.TrimSpace(ui.ID) == "" {
		return creds
	}
	next := shallowCopyMap(account.Credentials)
	next["uid"] = strings.TrimSpace(ui.ID)
	if nick := firstNonEmptyQoder(strings.TrimSpace(ui.Username), strings.TrimSpace(ui.Name)); nick != "" {
		next["nickname"] = nick
	}
	account.Credentials = next
	if perr := persistAccountCredentials(ctx, repo, account, next); perr != nil {
		logger.L().Warn("qoder identity heal persist failed",
			zap.Int64("account_id", account.ID), zap.Error(perr))
	}
	return account.GetQoderCredentials()
}

// qoderResourceLimitRetrySignal 表示本次上游尝试撞到 10605 RESOURCE_LIMIT，且
// 可以在本请求内等待后重发。它由单次尝试函数返回，由外层重试循环消费。
type qoderResourceLimitRetrySignal struct {
	env  *errQoderUpstreamEnvelope
	wait time.Duration
}

// qoderInBandRetrySleep 可注入的等待函数（单测用它避免真的睡 5~60s）。
var qoderInBandRetrySleep = qoderSleepWithContext

func qoderSleepWithContext(ctx context.Context, d time.Duration) bool {
	if ctx == nil {
		ctx = context.Background()
	}
	if d <= 0 {
		return true
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// qoderEnvelopeIsResourceLimit 报告信封错误是否为 10605 的模型级资源限流形态。
func qoderEnvelopeIsResourceLimit(env *errQoderUpstreamEnvelope) bool {
	if env == nil {
		return false
	}
	_, class := resolveQoderBusinessErrorCode(env.Code, env.Message)
	return class == qoderErrorClassQueued && qoderQueuedIsModelResourceLimit(env.Message)
}

// finalizeQoderResourceLimitRetry 等待预算耗尽（或客户端在等待中离开）后的收尾：
// 落 (账号,模型) 5min 冷却，并给出 Stop 型 429 + Retry-After，避免再换号空转。
func (s *OpenAIGatewayService) finalizeQoderResourceLimitRetry(ctx context.Context, c *gin.Context, account *Account, env *errQoderUpstreamEnvelope) error {
	healCtx, releaseHealCtx := detachUpstreamContext(ctx)
	s.markQoderAccountFromBusinessError(healCtx, c, account, env.Code, env.Message, env.RetryAfterSeconds)
	releaseHealCtx()
	if foErr := newQoderStreamFailoverError(env, time.Now()); foErr != nil {
		return &qoderStreamFailoverError{fo: *foErr, env: env}
	}
	return env
}

// sendQoderUpstreamRequest 构建并发送 Qoder chat 上游请求。
//
// 流程：
//  1. 外层最多 2 次尝试（首次 + 1 次同号等待重试），仅针对 10605 RESOURCE_LIMIT；
//  2. 单次尝试：取凭据 → jobToken 交换 → BuildQoderBody → COSY 签名 → 发送 →
//     非 200 回卷 / 200 后按流式或非流式消费；
//  3. 命中 RESOURCE_LIMIT 时先不写模型冷却（否则重试请求会被调度闸门挡下），
//     等待上游 retryAfterSeconds（夹逼到 [5s,60s]）后同号重发；
//  4. 重试仍失败才落 5min 模型冷却并返回 Stop 型 429。
func (s *OpenAIGatewayService) sendQoderUpstreamRequest(ctx context.Context, c *gin.Context, account *Account, ccBody []byte, clientStream bool) (*http.Response, error) {
	for attempt := 0; attempt <= qoderResourceLimitInBandRetryMax; attempt++ {
		resp, err, retry := s.sendQoderUpstreamRequestOnce(ctx, c, account, ccBody, clientStream)
		if retry == nil {
			return resp, err
		}
		if attempt < qoderResourceLimitInBandRetryMax {
			logger.L().Warn("qoder resource limit in-band retry",
				zap.Int64("account_id", account.ID),
				zap.String("model", qoderQueuedModelKey(retry.env.Message)),
				zap.Duration("wait", retry.wait),
				zap.Int("attempt", attempt+1),
				zap.Int("max_attempts", qoderResourceLimitInBandRetryMax+1),
			)
			if qoderInBandRetrySleep(ctx, retry.wait) {
				continue
			}
		}
		// 预算耗尽，或客户端在等待期间断开：统一收尾（冷却 + Stop 429）。
		return nil, s.finalizeQoderResourceLimitRetry(ctx, c, account, retry.env)
	}
	return nil, errors.New("qoder upstream request: unreachable retry loop state")
}

// sendQoderUpstreamRequestOnce 执行单次上游尝试。除 RESOURCE_LIMIT（以 retry
// 信号交回外层循环处置）外，其余错误在本次尝试内按原口径落状态并构造 failover。
func (s *OpenAIGatewayService) sendQoderUpstreamRequestOnce(ctx context.Context, c *gin.Context, account *Account, ccBody []byte, clientStream bool) (*http.Response, error, *qoderResourceLimitRetrySignal) {
	if account == nil || !account.IsQoderPlatform() {
		return nil, fmt.Errorf("qoder upstream request requires a qoder account"), nil
	}
	creds := account.GetQoderCredentials()
	// 1) 预交换：PAT/刷新令牌先换 securityOauthToken（失败且有 dt-/旧 token 则宽容放行）。
	if qoderNeedsJobTokenExchange(creds) {
		if err := s.exchangeQoderJobToken(ctx, account); err != nil {
			logger.L().Warn("qoder pre-flight jobToken exchange failed",
				zap.Int64("account_id", account.ID), zap.Error(err))
			creds = account.GetQoderCredentials()
			if strings.TrimSpace(creds.AccessToken) == "" {
				return nil, fmt.Errorf("qoder account %d has no usable access token: %w", account.ID, err), nil
			}
		} else {
			creds = account.GetQoderCredentials()
		}
	}
	// 1.5) 身份自愈：uid 缺失时拉 userinfo 回填（COSY uid 为登录态校验要素）。
	creds = qoderHealIdentity(ctx, s.accountRepo, account, creds, s.qoderUserinfoFetch)
	securityToken := strings.TrimSpace(creds.AccessToken)
	if securityToken == "" {
		return nil, fmt.Errorf("qoder account %d has no access token (dt- device token or exchanged securityOauthToken required)", account.ID), nil
	}

	// 2) 请求体构造（模板 + 消息转换 + 签名所需的 requestId/modelKey 元数据）。
	modelKey := qoderResolveUpstreamModelKey(account, ccBody)
	userType := qoderResolveUserType(creds)
	prepared, meta, err := BuildQoderBody(ccBody, modelKey, userType)
	if err != nil {
		return nil, err, nil
	}
	// 2.5) 思考强度真实下发：把客户端档位收敛到该模型已取证的档位集合后写进
	// parameters（与 max_tokens 平级）。必须在 COSY 编码/签名**之前**做——签名
	// 覆盖最终 body，注入放在签名后会被上游判 Signature invalid。
	// qoderForwardedEffort 是「真正下发的档位」唯一真源，网关记录侧调同一个函数
	// （见 forwardQoderChatCompletions），两侧口径不可能背离。
	// 不支持思考强度的模型（Qwen3.7 系 / MiniMax / auto）不注入，出站体与改动前
	// 逐字节一致。
	if forwarded := qoderForwardedEffort(modelKey, ccBody); forwarded != "" {
		withEffort, effErr := applyQoderReasoningEffortToJSON(prepared, forwarded)
		if effErr != nil {
			return nil, fmt.Errorf("qoder payload: inject reasoning effort: %w", effErr), nil
		}
		prepared = withEffort
	}
	// 出站体 COSY 编码（Encode=1）：签名与签名体均为编码后形态。
	encodedBody := QoderCosyEncode(prepared)

	// 3) 目标 URL。
	endpoints := resolveQoderEndpoints(account.GetQoderRealm(), account.GetQoderBaseURL())
	validatedBase, err := s.validateUpstreamBaseURL(endpoints.AlgoBase)
	if err != nil {
		return nil, fmt.Errorf("invalid qoder base_url: %w", err), nil
	}
	targetURL := strings.TrimRight(validatedBase, "/") + qoderChatPath + qoderChatQuery

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	buildRequest := func(acceptValue string) (*http.Request, error) {
		upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
		upstreamReq, reqErr := http.NewRequestWithContext(upstreamCtx, http.MethodPost, targetURL, bytes.NewReader([]byte(encodedBody)))
		releaseUpstreamCtx()
		if reqErr != nil {
			return nil, fmt.Errorf("build qoder upstream request: %w", reqErr)
		}
		upstreamReq = upstreamReq.WithContext(WithHTTPUpstreamProfile(upstreamReq.Context(), HTTPUpstreamProfileOpenAI))
		if hErr := applyQoderChatHeaders(upstreamReq, creds, securityToken, meta, []byte(encodedBody), targetURL, acceptValue); hErr != nil {
			return nil, hErr
		}
		return upstreamReq, nil
	}
	// 4) 发送（Qoder 无 401 刷新重试路径：dt- 失效只能报错重新登录）。
	// accept 恒为 text/event-stream：实测上游 agent_chat_generation 端点只接受
	// SSE accept，application/json 会直接 500 Internal Server Error（即使请求体
	// stream:true 也不行）；非流式客户端由下方「读全流聚合为 CC JSON」路径满足。
	upstreamReq, err := buildRequest("text/event-stream")
	if err != nil {
		return nil, err, nil
	}
	resp, err := s.doOpenAIUpstream(upstreamReq, proxyURL, account)
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false), nil
	}
	// 5) >=400 错误路径：读 body 后回卷，原样返回交由上层 failover/透传。
	if resp.StatusCode >= 400 {
		workbuddyReadAndRewindBody(resp)
		return resp, nil, nil
	}
	// 6) 成功路径。sentModel 为实际出站 key，用于把响应 model 从上游占位值
	// "auto" 回写为客户端可识别的真实模型。
	//
	// HTTP 200 + SSE 流内业务错误帧（110 今日额度已用尽等）是 Qoder 上游的主
	// 要拒绝形态——此前只透传 CC error 帧不落账号状态，导致账号被限额后面板
	// 仍显示「正常」、调度器持续选用。此处两条消费路径均接入分级落状态
	// （流式经 reader 回调；非流式在聚合失败/成功帧内检查）。
	if clientStream {
		// suppressCooldown 仅在「首帧预读窗口」内为真：这段窗口里的 RESOURCE_LIMIT
		// 会被外层重发，冷却必须延后到预算耗尽时再写；窗口关闭后（正文已下发、
		// 带内错误无法重发）出现的 RESOURCE_LIMIT 仍按原口径立即写冷却。
		suppressCooldown := false
		reader := newQoderSSEReaderWithErrorHook(resp.Body, modelKey,
			func(code, message string, retryAfterSeconds *int) {
				// RESOURCE_LIMIT 的冷却由外层重试循环在预算耗尽时才写：首帧就写会让
				// 「等待后重试成功」的请求留下一条 5min 的陈旧模型冷却（健康模型被
				// 误伤一轮）。此处只跳过带内写，最终仍由 finalize 补记。
				if suppressCooldown {
					if _, class := resolveQoderBusinessErrorCode(code, message); class == qoderErrorClassQueued && qoderQueuedIsModelResourceLimit(message) {
						return
					}
				}
				// 回调运行于下游读流 goroutine（脱离入站 ctx 取消链），落状态
				// 使用分离 context，避免客户端提前断开时丢标记。
				healCtx, releaseHealCtx := detachUpstreamContext(ctx)
				defer releaseHealCtx()
				s.markQoderAccountFromBusinessError(healCtx, c, account, code, message, retryAfterSeconds)
			})
		// 【同请求换号】预读首帧：上游首帧即「额度耗尽 / 登录失效 / 无访问资格」类
		// 业务错误时，本请求还没向客户端写出任何字节——这是唯一能透明换号的窗口。
		// 不预读的必然结果：错误帧一经写出就把 clientOutputStarted 置真，上层换号
		// 分支就此锁死，本次只能透上游原文，只有下一个请求才被 SetTempUnschedulable
		// 绕开（表现为「有时报错、有时正常」）。
		suppressCooldown = true
		if probeErr := reader.qoderProbeFirstFrame(); probeErr != nil {
			// 10605 RESOURCE_LIMIT 是模型资源池空（与账号无关）：先不落 5min 冷却、
			// 不构造 failover，把等待秒数交给外层循环在同一账号上等一周期后重发。
			// 此刻若写冷却，重试请求会被调度层 model_rate_limited 闸门挡下。
			if qoderEnvelopeIsResourceLimit(reader.bizErr) {
				_ = resp.Body.Close()
				return nil, nil, &qoderResourceLimitRetrySignal{
					env:  reader.bizErr,
					wait: qoderResourceLimitWait(reader.bizErr.RetryAfterSeconds, reader.bizErr.Message),
				}
			}
			if foErr := newQoderStreamFailoverError(probeErr, time.Now()); foErr != nil {
				_ = resp.Body.Close()
				// 与非流式聚合同一个 wrapper：两条路径的 Error() 文本均保留 code 与上游
				// 原文（裸 UpstreamFailoverError 只会给出「upstream error: 429 (failover)」，
				// 同一错误在流式/非流式下留下两种日志会干扰排障），同时两种 errors.As
				// 判据（failover / 信封）都成立。
				return nil, &qoderStreamFailoverError{fo: *foErr, env: reader.bizErr}, nil
			}
		}
		suppressCooldown = false
		// 【先正文后错】预读只能短路「首帧即错」；已产出正文后出错不能换号（会重放
		// 输出），但归一化器恒补 [DONE] 使上层把本次当成功——因此在流读完（错误帧
		// 确实已交付）时补记一次失败。
		// 【不能靠「读不到 EOF」排除客户端断开】raw 路径在客户端断开后仍会继续把
		// 上游排空到 EOF（openai_gateway_chat_completions_raw.go 的 writeLine 只是
		// 不再写出），所以 EOF 不等于「客户端看到了错误」；断开场景由
		// qoderMarkDeliveredInBandError 里的 ctx 取消判定负责拦住。
		resp.Body = io.NopCloser(newQoderSSEDeliveryReader(reader, func() {
			s.qoderMarkDeliveredInBandError(c, account, reader)
		}))
		resp.Header = resp.Header.Clone()
		resp.Header.Set("Content-Type", "text/event-stream")
		return resp, nil, nil
	}
	// 非流式：读取全流（有界）聚合为单个 CC JSON 响应，构造假 resp 返回。
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, workbuddyAggregateReadLimit))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read qoder upstream stream: %w", readErr), nil
	}
	aggregated, usage, aggErr := aggregateQoderSSE(bytes.NewReader(raw), modelKey)
	if aggErr != nil {
		// 空流/信封/业务错误：先按错误码分级落账号状态（与流式路径同口径），
		// 再交由上层错误处理链（对齐 workbuddy 聚合路径语义）。
		var env *errQoderUpstreamEnvelope
		if errors.As(aggErr, &env) {
			// RESOURCE_LIMIT 交给外层等待重试：此处不落冷却（否则重试被闸门挡下）。
			if qoderEnvelopeIsResourceLimit(env) {
				return nil, nil, &qoderResourceLimitRetrySignal{
					env:  env,
					wait: qoderResourceLimitWait(env.RetryAfterSeconds, env.Message),
				}
			}
			healCtx, releaseHealCtx := detachUpstreamContext(ctx)
			s.markQoderAccountFromBusinessError(healCtx, c, account, env.Code, env.Message, env.RetryAfterSeconds)
			releaseHealCtx()
			// 非流式可安全换号：聚合体全在内存，响应尚未开始写出。包成 failover
			// 错误后 handler 会换到下一个 Qoder 号重试，而不是本次直接失败。
			if foErr := newQoderStreamFailoverError(aggErr, time.Now()); foErr != nil {
				// 外层包一个双判据错误：handler 靠 errors.As 取 UpstreamFailoverError 换号，
				// 而既有调用方/测试靠 isQoderUpstreamEnvelopeError 区分「上游业务错」与
				// 「本地读错」，只返裸 failover 错误会让那条判据失效。
				return nil, &qoderStreamFailoverError{fo: *foErr, env: env}, nil
			}
		}
		return nil, aggErr, nil
	}
	_ = usage
	resp.Body = io.NopCloser(bytes.NewReader(aggregated))
	resp.Header = resp.Header.Clone()
	resp.Header.Set("Content-Type", "application/json")
	resp.StatusCode = http.StatusOK
	resp.Status = "200 OK"
	resp.ContentLength = int64(len(aggregated))
	return resp, nil, nil
}

// qoderResolveUpstreamModelKey 从 CC body 提取 model 并映射为 Qoder 模型 key。
// 优先级：凭据模型映射（GetMappedModel）→ 原始 model 值 → 缺省 "auto"。
// 最后统一过 normalizeQoderModelKey 别名归一：映射结果若还是展示名
// （qwen3.8-flash 等），换成官方 key（qfmodel），避免上游静默回落（credits=0）
// 与「模型不一致」告警。
func qoderResolveUpstreamModelKey(account *Account, ccBody []byte) string {
	model := gjson.GetBytes(ccBody, "model").String()
	model = strings.TrimSpace(account.GetMappedModel(model))
	if model == "" {
		return "auto"
	}
	return normalizeQoderModelKey(model)
}

// qoderResolveUserType 解析 aliyun_user_type：个人号固定 personal_standard
// （官方形态；未来企业号接入再按凭据扩展）。
func qoderResolveUserType(creds QoderCredentials) string {
	return "personal_standard"
}

// exchangeQoderJobToken 用 PAT/刷新令牌换取 securityOauthToken 并写回凭据。
// 并发控制：按账号 ID 的锁 + 锁内双检（对齐 refreshWorkbuddyToken 模式）。
func (s *OpenAIGatewayService) exchangeQoderJobToken(ctx context.Context, account *Account) error {
	if account == nil || !account.IsQoderPlatform() {
		return fmt.Errorf("qoder jobToken exchange requires a qoder account")
	}
	snapshot := strings.TrimSpace(account.GetQoderCredentials().AccessToken)
	lock := qoderJobTokenLock(account.ID)
	if err := lock.Lock(ctx); err != nil {
		return err
	}
	defer lock.Unlock()
	// 锁内双检：token 快照已被他人改写 → 并发交换已完成。
	if strings.TrimSpace(account.GetQoderCredentials().AccessToken) != snapshot {
		return nil
	}
	creds := account.GetQoderCredentials()
	token := strings.TrimSpace(creds.PersonalToken)
	if token == "" {
		token = strings.TrimSpace(creds.RefreshToken)
	}
	if token == "" {
		return fmt.Errorf("qoder account %d has no personal token or refresh token", account.ID)
	}
	endpoints := resolveQoderEndpoints(account.GetQoderRealm(), account.GetQoderBaseURL())
	seed := qoderFingerprintSeed(creds.UID, token)
	resp, err := QoderExchangeJobToken(qoderGatewayTransport(s.httpUpstream), endpoints, seed, token)
	if err != nil {
		return err
	}
	// 写回：先更新内存凭据（请求路径立即可用），再持久化到账号库。
	next := shallowCopyMap(account.Credentials)
	next["access_token"] = resp.SecurityOauthToken
	if rt := strings.TrimSpace(resp.RefreshToken); rt != "" {
		next["refresh_token"] = rt
	}
	// jobToken 交换响应无 expires_in：保留既有过期语义（无过期信息不主动刷新）。
	if resp.ID != "" {
		if _, exists := next["uid"]; !exists || strings.TrimSpace(qoderCredentialValueString(next["uid"])) == "" {
			next["uid"] = resp.ID
		}
	}
	if resp.UserType != "" {
		next["user_type"] = resp.UserType
	}
	account.Credentials = next
	if err := persistAccountCredentials(ctx, s.accountRepo, account, account.Credentials); err != nil {
		return fmt.Errorf("persist qoder credentials: %w", err)
	}
	return nil
}

// qoderGatewayTransport 把网关 HTTPUpstream 适配为 jobToken 交换所需的
// http.RoundTripper（复用既有上游传输层与 TLS profile；交换是低频一次性调用）。
func qoderGatewayTransport(upstream HTTPUpstream) http.RoundTripper {
	return &qoderUpstreamRoundTripper{upstream: upstream}
}

// qoderUpstreamRoundTripper 经网关 HTTPUpstream 执行请求的 RoundTripper 适配器。
type qoderUpstreamRoundTripper struct {
	upstream HTTPUpstream
}

// RoundTrip 实现 http.RoundTripper（并发槽位复用 OpenAI profile 缺省值 1）。
func (t *qoderUpstreamRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.upstream.Do(req, "", 0, 1)
}

// qoderJobTokenExpiresAt 交换成功后的过期时间估算（官方未返回 expires_in；
// 保守按 24h 写入 expires_at，供观测与未来刷新策略使用）。
func qoderJobTokenExpiresAt(now time.Time) int64 {
	skew := int64(24 * time.Hour / time.Second)
	if skew >= int64(qoderJobTokenExpiresInMax/time.Second) {
		return 0
	}
	return now.Unix() + skew
}
