package service

// deveco_gateway.go DevEco Code 网关集成：CC 入站转发（forwardDevEcoChatCompletions）、
// CC 回退路径的发送分发分支（sendCCUpstreamForAccountDevEco）与账号连接测试
// （testDevEcoAccountConnection）。
//
// DevEco 上游是华为 MaaS 网关（https://cn.devecostudio.huawei.com/sse/codeGenie/maas/v2/chat/completions）：
// 请求/响应均为标准 OpenAI Chat Completions 形态（SSE chunk 含 [DONE]），鉴权为
// Bearer accessToken（30 分钟短票）。与 joycode 的区别：有真正的换票接口
// （jwtToken → jwToken/check refresh=true），因此出站前做「临期/失效即刷新 + 回写凭据」，
// 401 时强刷一次重试（对齐 trae 的自愈语义，而非 joycode 的一次性凭据语义）。

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// defaultDevEcoTestModel 账号连接测试的缺省模型（2026-12-14 实测目录里的通用对话
// 模型；原 glm-5.1 已被官方下线，返回 InvalidModel 403）。
const defaultDevEcoTestModel = "GLM-5.3"

// devecoUpstreamErrorBodyLimit 上游错误体读取上限（错误透传只需摘要）。
const devecoUpstreamErrorBodyLimit int64 = 1 << 20

// devecoAggregateReadLimit 非流式聚合路径的整流体读取上限（16MB）。
const devecoAggregateReadLimit int64 = 16 << 20

// forwardDevEcoChatCompletions 服务 /v1/chat/completions 入站的 DevEco 账号。
// 与 forwardJoycodeChatCompletions 同构（协议变换/发送/SSE 归一均在发送函数内）。
func (s *OpenAIGatewayService) forwardDevEcoChatCompletions(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	body []byte,
	defaultMappedModel string,
) (*OpenAIForwardResult, error) {
	startTime := time.Now()
	beginUpstreamResponseModelObservation(c)

	originalModel := gjson.GetBytes(body, "model").String()
	if originalModel == "" {
		writeChatCompletionsError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return nil, fmt.Errorf("missing model in request")
	}
	clientStream := gjson.GetBytes(body, "stream").Bool()

	billingModel := resolveOpenAIForwardModel(account, originalModel, defaultMappedModel)
	upstreamModel := normalizeOpenAIModelForUpstream(account, billingModel)
	SetOpsUpstreamModel(c, upstreamModel)

	upstreamBody := body
	if upstreamModel != originalModel {
		upstreamBody = ReplaceModelInBody(body, upstreamModel)
	}
	reasoningEffort := extractOpenAIReasoningEffortFromBody(body, upstreamModel, billingModel, originalModel)
	serviceTier := extractOpenAIServiceTierFromBody(upstreamBody)

	SetActualOpenAIUpstreamEndpoint(c, devecoGatewayPath)

	resp, err := s.sendDevEcoUpstreamRequest(ctx, c, account, upstreamBody, clientStream)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		respBody, upstreamMsg := s.readOpenAIUpstreamError(resp)
		if foErr := s.failoverOpenAIUpstreamHTTPError(ctx, c, account, resp, respBody, upstreamMsg, upstreamModel); foErr != nil {
			return nil, foErr
		}
		return s.handleChatCompletionsErrorResponse(resp, c, account, billingModel)
	}

	var result *OpenAIForwardResult
	var forwardErr error
	if clientStream {
		result, forwardErr = s.streamRawChatCompletions(c, resp, account, originalModel, billingModel, upstreamModel, reasoningEffort, serviceTier, startTime, len(body))
	} else {
		result, forwardErr = s.bufferRawChatCompletions(c, resp, account, originalModel, billingModel, upstreamModel, reasoningEffort, serviceTier, startTime)
	}
	if result != nil {
		result.UpstreamEndpoint = devecoGatewayPath
	}
	return result, forwardErr
}

// sendCCUpstreamForAccountDevEco CC 回退路径（/v1/messages、/v1/responses）的
// DevEco 发送分支：与 joycode/workbuddy/trae 同构，一律走专用发送管线。
func (s *OpenAIGatewayService) sendCCUpstreamForAccountDevEco(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	ccBody []byte,
	clientStream bool,
) (*http.Response, error) {
	return s.sendDevEcoUpstreamRequest(ctx, c, account, ccBody, clientStream)
}

// sendDevEcoUpstreamRequest 构建并发送 DevEco MaaS 聊天请求。
//
// 流程：
//  1. 取凭据并保证 accessToken 有效（缺失/临期 → ensureDevEcoAccessToken 刷新回写；
//     刷新失败但 accessToken 仍在 → 带着旧票出站，让上游 401 说话）；
//  2. 目标 URL = base + /sse/codeGenie/maas/v2/chat/completions；
//     clientStream=false 时改路径为 .../no-stream/chat/completions（客户端同款约定，
//     与 joycode 的「强制流式再聚合」不同——上游原生支持非流式路径）；
//  3. 出站带 Authorization: Bearer + lang + Chat-Id 头族；
//  4. 401：强刷一次 accessToken 重试（token 轮换自愈）；其它 >=400 读 body 回卷返回；
//  5. <400：clientStream 直接透传上游 SSE；false 原样透传 JSON。
func (s *OpenAIGatewayService) sendDevEcoUpstreamRequest(ctx context.Context, c *gin.Context, account *Account, ccBody []byte, clientStream bool) (*http.Response, error) {
	if account == nil || !account.IsDevEco() {
		return nil, fmt.Errorf("deveco upstream request requires a deveco account")
	}
	creds := account.GetDevEcoCredentials()
	if err := s.ensureDevEcoAccessToken(account, &creds, false); err != nil {
		// 刷新失败不阻断：只要手里还有旧 accessToken 就继续（可能只是刷新端点抖动）。
		if strings.TrimSpace(creds.AccessToken) == "" {
			return nil, fmt.Errorf("deveco account %d has no usable accessToken: %w", account.ID, err)
		}
	}
	baseURL := account.GetDevEcoBaseURL()
	if strings.TrimSpace(baseURL) == "" {
		return nil, fmt.Errorf("deveco account %d missing base_url", account.ID)
	}
	validatedBase, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid deveco base_url: %w", err)
	}
	targetURL := devecoChatURL(validatedBase, clientStream)

	resp, err := s.doDevEcoChatRequest(ctx, account, creds, targetURL, ccBody)
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		// token 可能被上游提前作废：强刷一次重试。
		if refreshErr := s.ensureDevEcoAccessToken(account, &creds, true); refreshErr == nil && strings.TrimSpace(creds.AccessToken) != "" {
			_ = resp.Body.Close()
			resp, err = s.doDevEcoChatRequest(ctx, account, creds, targetURL, ccBody)
			if err != nil {
				return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
			}
		}
	}
	if resp.StatusCode >= 400 {
		devecoReadAndRewindBody(resp)
		return resp, nil
	}
	if clientStream {
		resp.Header = resp.Header.Clone()
		resp.Header.Set("Content-Type", "text/event-stream")
		return resp, nil
	}
	resp.Header = resp.Header.Clone()
	resp.Header.Set("Content-Type", "application/json")
	return resp, nil
}

// doDevEcoChatRequest 发送一次 MaaS 聊天请求（Bearer 鉴权 + DevEco 头族）。
func (s *OpenAIGatewayService) doDevEcoChatRequest(ctx context.Context, account *Account, creds DevEcoCredentials, targetURL string, body []byte) (*http.Response, error) {
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	req, reqErr := http.NewRequestWithContext(upstreamCtx, http.MethodPost, targetURL, bytes.NewReader(body))
	releaseUpstreamCtx()
	if reqErr != nil {
		return nil, fmt.Errorf("build deveco upstream request: %w", reqErr)
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	applyDevEcoChatHeaders(req, creds)
	return s.doOpenAIUpstream(req, proxyURL, account)
}

// devecoChatURL 拼装 MaaS 聊天 URL：流式 /chat/completions，非流式 /no-stream/chat/completions
// （DevEco 客户端同款约定，逆向自 auth-plugin.ts 的 URL 改写）。
func devecoChatURL(baseURL string, stream bool) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if stream {
		return base + devecoGatewayPath + "/chat/completions"
	}
	return base + devecoGatewayPath + "/no-stream/chat/completions"
}

// applyDevEcoChatHeaders 构造 DevEco MaaS 出站请求头（与 DevEco Code 客户端一致的头族）。
// token 会进请求头，NormalizeDevEcoCredentials 已去 CRLF。
func applyDevEcoChatHeaders(req *http.Request, creds DevEcoCredentials) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(creds.AccessToken))
	req.Header.Set("lang", "zh-CN")
	req.Header.Set("Chat-Id", devecoNewChatID())
	req.Header.Set("User-Agent", defaultDevEcoUserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
}

// devecoReadAndRewindBody 读取上游错误体（1MB 上限）后把 resp.Body 回卷为
// 可重读副本（上层错误处理链需要再次读取），返回读取到的原始字节。
func devecoReadAndRewindBody(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, devecoUpstreamErrorBodyLimit))
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return body
}

// devecoTruncateForError 错误消息里的上游 body 摘要（截断到 200 字符）。
func devecoTruncateForError(s string) string {
	s = strings.TrimSpace(s)
	const maxLen = 200
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// testDevEcoAccountConnection 测试 DevEco 账号连通性：先保证 accessToken 有效
// （必要时经 jwtToken 换票），再向 MaaS 网关发送最小非流式聊天请求验证凭据。
func (s *AccountTestService) testDevEcoAccountConnection(c *gin.Context, account *Account, modelID string, prompt string) error {
	ctx := c.Request.Context()

	testModelID := strings.TrimSpace(modelID)
	if testModelID == "" {
		testModelID = defaultDevEcoTestModel
	}
	testModelID = account.GetMappedModel(testModelID)

	creds := account.GetDevEcoCredentials()
	if strings.TrimSpace(creds.JWTToken) == "" && strings.TrimSpace(creds.AccessToken) == "" {
		return s.sendErrorAndEnd(c, "No DevEco credential available")
	}
	baseURL := account.GetDevEcoBaseURL()
	if strings.TrimSpace(baseURL) == "" {
		return s.sendErrorAndEnd(c, "DevEco base URL is not configured")
	}
	normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Invalid base URL: %s", err.Error()))
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.Flush()

	s.sendEvent(c, TestEvent{Type: "test_start", Model: testModelID})
	s.sendEvent(c, TestEvent{Type: "status", Text: "正在通过 DevEco MaaS 网关测试连接"})

	// 测试前先换票：accessToken 缺失/临期时用 jwtToken 刷新（顺带验证长期票有效性）。
	if refreshErr := s.ensureDevEcoAccessTokenForTest(ctx, account, &creds); refreshErr != nil {
		if strings.TrimSpace(creds.AccessToken) == "" {
			return s.sendErrorAndEnd(c, fmt.Sprintf("DevEco token refresh failed: %s", refreshErr.Error()))
		}
		s.sendEvent(c, TestEvent{Type: "status", Text: "换票失败，使用现有 accessToken 继续测试"})
	}

	// 测试走 no-stream 端点：body 里的 stream 必须为 false，否则上游直接 400
	// （"No-Stream Chat request for Model Service error: argument stream is true"）。
	// 通用测试 payload 构造器固定 stream:true（面向强制流式的平台），此处显式覆盖。
	testPayloadMap := createOpenAIChatCompletionsTestPayload(testModelID, prompt)
	testPayloadMap["stream"] = false
	testPayload, marshalErr := json.Marshal(testPayloadMap)
	if marshalErr != nil {
		return s.sendErrorAndEnd(c, "Failed to build DevEco request")
	}
	targetURL := devecoChatURL(normalizedBaseURL, false)

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	req, reqErr := http.NewRequestWithContext(upstreamCtx, http.MethodPost, targetURL, bytes.NewReader(testPayload))
	releaseUpstreamCtx()
	if reqErr != nil {
		return s.sendErrorAndEnd(c, "Failed to create DevEco request")
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	applyDevEcoChatHeaders(req, creds)

	resp, err := s.doOpenAIAccountTestUpstream(req, proxyURL, account, true)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("DevEco API request failed: %s", err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized {
		// 强刷一次重试（token 轮换自愈）。
		if refreshErr := s.forceDevEcoTokenRefreshForTest(ctx, account, &creds); refreshErr == nil {
			upstreamCtx2, release2 := detachUpstreamContext(ctx)
			req2, _ := http.NewRequestWithContext(upstreamCtx2, http.MethodPost, targetURL, bytes.NewReader(testPayload))
			release2()
			req2 = req2.WithContext(WithHTTPUpstreamProfile(req2.Context(), HTTPUpstreamProfileOpenAI))
			applyDevEcoChatHeaders(req2, creds)
			resp2, err2 := s.doOpenAIAccountTestUpstream(req2, proxyURL, account, true)
			if err2 != nil {
				return s.sendErrorAndEnd(c, fmt.Sprintf("DevEco API request failed: %s", err2.Error()))
			}
			defer func() { _ = resp2.Body.Close() }()
			resp = resp2
		}
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, devecoUpstreamErrorBodyLimit))
		bodyText := devecoTruncateForError(string(body))
		return s.sendErrorAndEnd(c, fmt.Sprintf("DevEco API returned %d: %s", resp.StatusCode, bodyText))
	}

	// 非流式路径直接回 JSON chat.completion：校验结构并透出内容摘要。
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, devecoAggregateReadLimit))
	if readErr != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("read DevEco response: %s", readErr.Error()))
	}
	content := extractDevEcoCompletionContent(raw)
	if content == "" {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Invalid DevEco response: %s", devecoTruncateForError(string(raw))))
	}
	s.sendEvent(c, TestEvent{Type: "content", Text: content})
	s.sendEvent(c, TestEvent{Type: "status", Text: "已通过 DevEco MaaS no-stream 验证"})
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}

// extractDevEcoCompletionContent 从非流式 chat.completion JSON 提取正文摘要。
func extractDevEcoCompletionContent(raw []byte) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return ""
	}
	var completion struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &completion); err != nil {
		return ""
	}
	if completion.Error != nil && completion.Error.Message != "" {
		return ""
	}
	if len(completion.Choices) == 0 {
		return ""
	}
	const maxLen = 300
	content := strings.TrimSpace(completion.Choices[0].Message.Content)
	if len(content) > maxLen {
		return content[:maxLen] + "..."
	}
	return content
}

// devecoNewChatID 生成 32 位 hex 的 Chat-Id（对齐 DevEco 客户端
// crypto.randomUUID().replace(/-/g, "") 的形态）。
func devecoNewChatID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("%d", time.Now().UnixNano())
}