package service

// trae_task_fallback.go Trae「任务接口回落」调度：4011/4021 聊天额度耗尽时改打
// create_agent_task（独立额度池），成功后 1 小时内该账号优先走任务通道。
//
// 决策与状态机对齐 YuapXc/work2api（task_route.go / serve.go 2026-12-23 HEAD）：
//   - 触发：聊天通道被 4011/4021 拒绝（流内错误帧或 HTTP 错误体），或账号已带
//     「任务通道优先」标记；
//   - 成功：标记任务通道优先至 now+1h（traeTaskPreferredTTL）；期间请求直接走
//     任务通道，任务通道也失败则清标记回聊天通道；
//   - 不触发：国际版账号、企业/控制台账号（本仓无企业控制台形态，按 realm 判定）、
//     含图片的请求（任务通道无多模态，图片已被占位文本替代——work2api 同款取舍）；
//   - 工具：任务通道经 mcp_tool_list 下发（见 trae_task_request.go），不做
//     work2api 那套 run_mcp 参数校验回环（本仓客户端工具形态以透传为先）。
//
// 【与既有 failover 的关系】任务通道失败（含再次 4011）时**不**在本层换号：
// 返回的 UpstreamFailoverError 交给 handler 换号循环，账号状态仍按既有口径落
// （quota → 次日 0 点 / 持续延长）。任务通道只是给「这张号」多开一条额度池，
// 不改变账号级的失败语义。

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
	"go.uber.org/zap"
)

// traeTaskPreferredTTL 任务通道成功后的优先时长（work2api 同款 1 小时）。
const traeTaskPreferredTTL = time.Hour

// traeTaskState 账号级任务通道优先标记（进程内；重启后退化为「撞 4011 再回落」，
// 只影响一次请求的路径选择，无正确性影响）。
type traeTaskState struct {
	mu       sync.Mutex
	until    map[int64]time.Time
	identity map[int64]string // access_token 快照：换票后旧标记作废（票变了画像也变）
}

var traeTaskStates = &traeTaskState{until: map[int64]time.Time{}, identity: map[int64]string{}}

// traeTaskMarkPreferred 任务通道成功后标记该账号 1 小时内优先走任务通道。
func (st *traeTaskState) markPreferred(accountID int64, token string, now time.Time) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.until[accountID] = now.Add(traeTaskPreferredTTL)
	st.identity[accountID] = token
}

// traeTaskClearPreferred 任务通道失败时清除标记（回聊天通道）。
func (st *traeTaskState) clearPreferred(accountID int64) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.until, accountID)
	delete(st.identity, accountID)
}

// traeTaskPreferred 报告该账号当前是否任务通道优先：标记未过期且 token 未换。
func (st *traeTaskState) preferred(accountID int64, token string, now time.Time) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	until, ok := st.until[accountID]
	if !ok || !now.Before(until) {
		delete(st.until, accountID)
		delete(st.identity, accountID)
		return false
	}
	// 换票即失效：token 轮换说明会话已翻新，任务通道的画像一致性不再保证。
	if st.identity[accountID] != token {
		delete(st.until, accountID)
		delete(st.identity, accountID)
		return false
	}
	return true
}

// traeTaskEligible 报告账号是否适用任务通道回落（CN 个人账号 + 有票）。
func traeTaskEligible(account *Account, creds TraeCredentials) bool {
	if account == nil || !account.IsTrae() {
		return false
	}
	if account.GetTraeRealm() != "cn" {
		return false
	}
	return strings.TrimSpace(traeTokenValue(creds.AccessToken)) != ""
}

// sendTraeTaskChannel 走任务接口发送一次请求，返回与 sendTraeUpstreamRequest
// 同形态的归一响应（流式 SSE reader / 非流式聚合 JSON 假 resp）。
//
// 与聊天通道的差异只在「发什么、发到哪」；响应归一、换号窗口、账号状态处置
// 全部复用同一条链路（trae_sse.go / markTraeAccountFromBusinessError /
// newTraeStreamFailoverError）。
func (s *OpenAIGatewayService) sendTraeTaskChannel(ctx context.Context, c *gin.Context, account *Account, ccBody []byte, clientStream bool) (*http.Response, error) {
	creds := account.GetTraeCredentials()
	if !traeTaskEligible(account, creds) {
		return nil, fmt.Errorf("trae task channel not eligible for account %d", account.ID)
	}
	req, err := traeTaskRequest(creds, account, ccBody)
	if err != nil {
		return nil, err
	}
	upstreamCtx, release := detachUpstreamContext(ctx)
	req = req.WithContext(upstreamCtx)
	release()
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	resp, err := s.doOpenAIUpstream(req, proxyURL, account)
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	// 实际端点写入 ctx：forwardTraeChatCompletions 的 result.UpstreamEndpoint 以
	// GetActualOpenAIUpstreamEndpoint 为准（任务通道成功时必须报告真实端点，
	// 否则 Ops/计费侧会误记为聊天端点）。
	SetActualOpenAIUpstreamEndpoint(c, traeTaskURL)
	// 任务通道被使用（路由决策已发生）：Ops 留痕，排障时区分「聊天通道请求」与
	// 「任务通道请求」。放在发送成功之后、状态码分支之前——4xx 分支也会留痕
	// （handleTraeHTTPErrorBody 的 Ops 事件带任务端点 URL 由调用方区分，见下）。
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: resp.StatusCode,
		UpstreamURL:        traeTaskURL,
		Kind:               "route",
		Stage:              "trae_task_channel",
		Reason:             "task_channel_used",
		Message:            "trae task channel (create_agent_task) used for this request",
		Detail:             "chat endpoint quota rejected (4011/4021) or account marked task-preferred; task channel has an independent quota pool",
	})
	if resp.StatusCode >= 400 {
		respBody, upstreamMsg := s.readOpenAIUpstreamError(resp)
		// 任务通道同样有业务错误形态（独立额度池也会耗尽/拒绝）：走同一分级处置。
		// 字典外码返回 nil 继续通用链路。
		if foErr := s.handleTraeHTTPErrorBody(ctx, c, account, resp, respBody, upstreamMsg); foErr != nil {
			return nil, foErr
		}
		if foErr := s.failoverOpenAIUpstreamHTTPError(ctx, c, account, resp, respBody, upstreamMsg, traeRequestedModel(ccBody)); foErr != nil {
			return nil, foErr
		}
		return resp, nil
	}

	// 与聊天通道同一条归一链路：流内业务错误 → 落状态 + 换号窗口。
	reader := traeNewSSEReaderWithErrorHook(resp.Body,
		traeStreamMeta{Model: traeRequestedModel(ccBody)},
		func(code, message string) {
			healCtx, releaseHealCtx := detachUpstreamContext(ctx)
			defer releaseHealCtx()
			s.markTraeAccountFromBusinessError(healCtx, c, account, code, message)
		})
	if clientStream {
		// 成功标志：首帧探测未短路（短路时 probeErr 非 nil，说明流内是业务错误）。
		taskOK := true
		if probeErr := reader.traeProbeFirstFrame(); probeErr != nil {
			taskOK = false
			if foErr := newTraeStreamFailoverError(probeErr, time.Now()); foErr != nil {
				_ = resp.Body.Close()
				return nil, foErr
			}
		}
		resp.Body = io.NopCloser(reader)
		resp.Header.Set("Content-Type", "text/event-stream")
		if taskOK {
			traeTaskStates.markPreferred(account.ID, traeTokenValue(creds.AccessToken), time.Now())
		}
		return resp, nil
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, traeAggregateReadLimit))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read trae task stream: %w", readErr)
	}
	aggregated, aggErr := traeAggregateSSE(bytes.NewReader(raw), traeStreamMeta{Model: traeRequestedModel(ccBody)})
	if aggErr != nil {
		var streamErr *traeStreamError
		if errors.As(aggErr, &streamErr) {
			healCtx, releaseHealCtx := detachUpstreamContext(ctx)
			defer releaseHealCtx()
			s.markTraeAccountFromBusinessError(healCtx, c, account, streamErr.Code, streamErr.Message)
			if foErr := newTraeStreamFailoverError(aggErr, time.Now()); foErr != nil {
				return nil, foErr
			}
		}
		return nil, aggErr
	}
	resp.Body = io.NopCloser(bytes.NewReader(aggregated))
	resp.Header = resp.Header.Clone()
	resp.Header.Set("Content-Type", "application/json")
	resp.StatusCode = http.StatusOK
	resp.Status = "200 OK"
	resp.ContentLength = int64(len(aggregated))
	traeTaskStates.markPreferred(account.ID, traeTokenValue(creds.AccessToken), time.Now())
	return resp, nil
}

// sendTraeChatOrTask 聊天通道 + 任务通道回落的统一入口（forwardTraeChatCompletions
// 专用）。决策顺序：
//  1. 账号带任务优先标记 → 直接任务通道；任务通道失败 → 清标记，落回聊天通道；
//  2. 普通请求 → 聊天通道；首帧/HTTP 体是 4011/4021 且账号适用 → 清账号冷却语义
//     不变（applyTraeBusinessErrorClass 已落），本请求改打任务通道；
//  3. 任务通道也不适用（国际版等）→ 原样返回聊天通道的换号错误。
//
// 【为什么 4011 落库冷却后仍允许本请求走任务通道】冷却针对的是**聊天端点**的
// 额度（次日 0 点恢复），任务通道是独立额度池，不受该标记影响——这正是回落的
// 意义。账号状态字段无需为任务通道开例外。
func (s *OpenAIGatewayService) sendTraeChatOrTask(ctx context.Context, c *gin.Context, account *Account, ccBody []byte, clientStream bool) (*http.Response, error) {
	creds := account.GetTraeCredentials()
	token := traeTokenValue(creds.AccessToken)
	preferred := traeTaskStates.preferred(account.ID, token, time.Now())

	if !preferred {
		resp, err := s.sendTraeUpstreamRequest(ctx, c, account, ccBody, clientStream)
		if err == nil {
			return resp, nil
		}
		// 只有 4011/4021 的换号错误才触发回落（其他错误是请求级/会话级问题，
		// 换通道无意义且浪费一次上游往返）。
		var foErr *UpstreamFailoverError
		if !errors.As(err, &foErr) || !traeFoErrIsRateLimit(foErr) {
			return nil, err
		}
		if !traeTaskEligible(account, account.GetTraeCredentials()) {
			return nil, err
		}
		logger.L().Info("trae chat quota rejected, falling back to task channel",
			zap.Int64("account_id", account.ID), zap.String("model", traeRequestedModel(ccBody)))
		resp, taskErr := s.sendTraeTaskChannel(ctx, c, account, ccBody, clientStream)
		if taskErr != nil {
			// 任务通道也失败：清标记（若有），返回任务通道的错误（它携带最新的
			// 上游语义，比聊天通道的更具体）。
			traeTaskStates.clearPreferred(account.ID)
			return nil, taskErr
		}
		// 任务通道结果（成功或 >=400 响应）都交给上层错误响应链：与聊天路径
		// 同语义，不落回聊天通道（避免同一请求被两个通道各打一次上游）。
		return resp, nil
	}

	// 任务通道优先：直接打任务通道；失败清标记落回聊天通道一次。
	resp, err := s.sendTraeTaskChannel(ctx, c, account, ccBody, clientStream)
	if err == nil {
		return resp, nil
	}
	traeTaskStates.clearPreferred(account.ID)
	logger.L().Info("trae task channel failed, falling back to chat channel",
		zap.Int64("account_id", account.ID), zap.Error(err))
	return s.sendTraeUpstreamRequest(ctx, c, account, ccBody, clientStream)
}

// traeFoErrIsRateLimit 报告换号错误是否属于 quota 类（Reason=trae_quota_exhausted，
// 覆盖 4011/4021/1005）。任务通道与聊天通道同属积分体系但额度池独立：聊天端点
// 被 quota 类拒绝时，任务通道都值得再试一次（不触发才是确定的损失）；session/
// restrict 类是票或风控问题，换通道无意义。
func traeFoErrIsRateLimit(foErr *UpstreamFailoverError) bool {
	if foErr == nil {
		return false
	}
	return strings.TrimSpace(string(foErr.Reason)) == "trae_quota_exhausted"
}

// traeClearRateLimitOnSuccess 成功响应时清除该账号的 4011 持续限流标记
// （traeClearRateLimit 的网关侧入口，供转发成功路径调用）。
func traeClearRateLimitOnSuccess(accountID int64) {
	traeRateLimitStates.clear(accountID)
}
