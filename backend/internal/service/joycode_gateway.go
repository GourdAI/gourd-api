package service

// joycode_gateway.go JoyCode 网关集成：CC 入站转发（forwardJoycodeChatCompletions）、
// CC 回退路径的发送分发分支（sendCCUpstreamForAccountJoycode）与账号连接测试
// （testJoycodeAccountConnection）。
//
// JoyCode 上游是京东 color 网关（https://api-ai.jd.com/api?appid=joycode_ide&...&sign=...）：
// 聊天 functionId=chat_completions，请求/响应均为标准 OpenAI Chat Completions 形态，
// 但 URL 需要每请求现签 HMAC、鉴权头族为 ptKey/loginType/tenant（而非 Bearer），
// 因此不能落通用 raw-CC 管线，照 workbuddy/trae 模式走专用发送管线
// （sendJoycodeUpstreamRequest 内完成签名、头构造与出站）。

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// defaultJoycodeTestModel 账号连接测试的缺省模型（目录里的通用对话模型）。
const defaultJoycodeTestModel = "GLM-5.3-agent"

// joycodeUpstreamErrorBodyLimit 上游错误体读取上限（错误透传只需摘要）。
const joycodeUpstreamErrorBodyLimit int64 = 1 << 20

// joycodeAggregateReadLimit 非流式聚合路径的整流体读取上限（16MB）。
const joycodeAggregateReadLimit int64 = 16 << 20

// forwardJoycodeChatCompletions 服务 /v1/chat/completions 入站的 JoyCode 账号。
// 与 forwardTraeChatCompletions 同构（协议变换/发送/SSE 归一均在发送函数内）。
func (s *OpenAIGatewayService) forwardJoycodeChatCompletions(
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

	SetActualOpenAIUpstreamEndpoint(c, joycodeGatewayPath)

	resp, err := s.sendJoycodeUpstreamRequest(ctx, c, account, upstreamBody, clientStream)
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
		result.UpstreamEndpoint = joycodeGatewayPath
	}
	return result, forwardErr
}

// sendCCUpstreamForAccountJoycode CC 回退路径（/v1/messages、/v1/responses）的
// JoyCode 发送分支：与 workbuddy/qoder/trae 同构，一律走专用协议管线。
func (s *OpenAIGatewayService) sendCCUpstreamForAccountJoycode(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	ccBody []byte,
	clientStream bool,
) (*http.Response, error) {
	return s.sendJoycodeUpstreamRequest(ctx, c, account, ccBody, clientStream)
}

// sendJoycodeUpstreamRequest 构建并发送 JoyCode color 网关聊天请求。
//
// 流程：
//  1. 取凭据（ptKey 必填；无刷新接口，缺失即报错）；
//  2. prepareJoycodeBody 注入 tenant/userId/client/clientVersion 等 body 字段，
//     并强制 stream:true（上游 SSE 形态最稳，非流式由网关聚合，与 workbuddy 同策略）；
//  3. 目标 URL = base + /api?appid&functionId&sign（每请求现签）；
//  4. 出站带 ptKey/loginType/tenant/source-type 头族 + JoyCode UA；
//  5. >=400：读 body（1MB 上限）后回卷原样返回（错误透传语义；无 token 可刷，
//     不做重试）；
//  6. <400：clientStream=true 直接透传上游 SSE（已是标准 CC chunk，含 [DONE]）；
//     false 读取全流聚合为单个 CC JSON 假 resp。
func (s *OpenAIGatewayService) sendJoycodeUpstreamRequest(ctx context.Context, c *gin.Context, account *Account, ccBody []byte, clientStream bool) (*http.Response, error) {
	if account == nil || !account.IsJoycode() {
		return nil, fmt.Errorf("joycode upstream request requires a joycode account")
	}
	creds := account.GetJoycodeCredentials()
	if strings.TrimSpace(creds.PtKey) == "" {
		return nil, fmt.Errorf("joycode account %d missing ptKey credential", account.ID)
	}
	prepared, err := prepareJoycodeBody(ccBody, creds)
	if err != nil {
		return nil, err
	}
	baseURL := account.GetJoycodeBaseURL()
	if strings.TrimSpace(baseURL) == "" {
		return nil, fmt.Errorf("joycode account %d missing base_url", account.ID)
	}
	validatedBase, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid joycode base_url: %w", err)
	}
	targetURL, err := joycodeGatewayURL(validatedBase, joycodeFunctionChatCompletions, time.Now())
	if err != nil {
		return nil, err
	}

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	req, reqErr := http.NewRequestWithContext(upstreamCtx, http.MethodPost, targetURL, bytes.NewReader(prepared))
	releaseUpstreamCtx()
	if reqErr != nil {
		return nil, fmt.Errorf("build joycode upstream request: %w", reqErr)
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	applyJoycodeChatHeaders(req, creds)

	resp, err := s.doOpenAIUpstream(req, proxyURL, account)
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	if resp.StatusCode >= 400 {
		joycodeReadAndRewindBody(resp)
		return resp, nil
	}
	if clientStream {
		resp.Header = resp.Header.Clone()
		resp.Header.Set("Content-Type", "text/event-stream")
		return resp, nil
	}
	// 非流式：上游强制 stream:true，读取全流（有界）聚合为单个 CC JSON 假 resp。
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, joycodeAggregateReadLimit))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read joycode upstream stream: %w", readErr)
	}
	aggregated, aggErr := aggregateJoycodeSSE(bytes.NewReader(raw))
	if aggErr != nil {
		return nil, aggErr
	}
	resp.Body = io.NopCloser(bytes.NewReader(aggregated))
	resp.Header = resp.Header.Clone()
	resp.Header.Set("Content-Type", "application/json")
	resp.StatusCode = http.StatusOK
	resp.Status = "200 OK"
	resp.ContentLength = int64(len(aggregated))
	return resp, nil
}

// prepareJoycodeBody 在入站 CC body 上注入 color 网关要求的公共字段，并强制
// stream:true（非流式语义由网关聚合承接）。原 body 的 model/messages/tools 等
// 字段原样保留（上游就是 OpenAI CC 协议）。
func prepareJoycodeBody(body []byte, creds JoycodeCredentials) ([]byte, error) {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse joycode request body: %w", err)
	}
	if _, ok := payload["tenant"]; !ok {
		payload["tenant"] = creds.Tenant
	}
	if _, ok := payload["userId"]; !ok && strings.TrimSpace(creds.UserID) != "" {
		payload["userId"] = creds.UserID
	}
	payload["orgFullName"] = ""
	payload["client"] = "JoyCode"
	if _, ok := payload["clientVersion"]; !ok {
		payload["clientVersion"] = creds.ClientVersion
	}
	if _, ok := payload["language"]; !ok {
		payload["language"] = "UNKNOWN"
	}
	payload["stream"] = true
	return json.Marshal(payload)
}

// applyJoycodeChatHeaders 构造 JoyCode 聊天出站请求头（与 JoyCode 桌面端/参考
// 实现抓包一致的头族）。ptKey 会进请求头，NormalizeJoycodeCredentials 已去 CRLF。
func applyJoycodeChatHeaders(req *http.Request, creds JoycodeCredentials) {
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("source-type", "joycoder-ide")
	req.Header.Set("ptKey", creds.PtKey)
	loginType := creds.LoginType
	if loginType == "" {
		loginType = "PIN_JD_CLOUD"
	}
	req.Header.Set("loginType", loginType)
	if tenant := strings.TrimSpace(creds.Tenant); tenant != "" && tenant != "JOYCODE" {
		req.Header.Set("tenant", tenant)
	}
	req.Header.Set("User-Agent", defaultJoycodeUserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
}

// joycodeReadAndRewindBody 读取上游错误体（1MB 上限）后把 resp.Body 回卷为
// 可重读副本（上层错误处理链需要再次读取），返回读取到的原始字节。
func joycodeReadAndRewindBody(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, joycodeUpstreamErrorBodyLimit))
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return body
}

// joycodeTruncateForError 错误消息里的上游 body 摘要（截断到 200 字符）。
func joycodeTruncateForError(s string) string {
	s = strings.TrimSpace(s)
	const maxLen = 200
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// aggregateJoycodeSSE 把上游 CC SSE 流聚合为单个 chat.completion JSON：
// 拼接 choices[].delta.content / reasoning_content / tool_calls（按 index 对齐），
// 透传最后一帧的 usage / model / id / created。流内 error 帧（{"error":{...}}）
// 转为错误返回（上游业务拒绝形态是 HTTP 200 + 流内 error）。
func aggregateJoycodeSSE(reader io.Reader) ([]byte, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	var (
		content         strings.Builder
		reasoning       strings.Builder
		model           string
		id              string
		created         int64
		finishReason    string
		usage           json.RawMessage
		toolCalls       = map[int]map[string]any{}
		toolCallOrder   []int
		sawData         bool
		nonDataLines    []string
	)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			if line != "" && len(nonDataLines) < 20 {
				nonDataLines = append(nonDataLines, line)
			}
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		sawData = true
		if errData := gjson.Parse(data); errData.Get("error").Exists() {
			code := errData.Get("error.code").String()
			msg := errData.Get("error.message").String()
			if msg == "" {
				msg = errData.Get("error.msg").String()
			}
			return nil, fmt.Errorf("joycode upstream error: code=%s message=%s", code, msg)
		}
		if v := gjson.Parse(data); true {
			if m := v.Get("model").String(); m != "" {
				model = m
			}
			if mid := v.Get("id").String(); mid != "" {
				id = mid
			}
			if cr := v.Get("created").Value(); cr != nil {
				if f, ok := cr.(float64); ok {
					created = int64(f)
				}
			}
			if u := v.Get("usage"); u.Exists() && u.Raw != "" {
				usage = json.RawMessage(u.Raw)
			}
			for _, choice := range v.Get("choices").Array() {
				if fr := choice.Get("finish_reason").String(); fr != "" {
					finishReason = fr
				}
				delta := choice.Get("delta")
				if txt := delta.Get("content").String(); txt != "" {
					content.WriteString(txt)
				}
				if rc := delta.Get("reasoning_content").String(); rc != "" {
					reasoning.WriteString(rc)
				}
				for _, tc := range delta.Get("tool_calls").Array() {
					idxF := tc.Get("index").Value()
					idx := 0
					if f, ok := idxF.(float64); ok {
						idx = int(f)
					}
					entry, ok := toolCalls[idx]
					if !ok {
						entry = map[string]any{}
						toolCalls[idx] = entry
						toolCallOrder = append(toolCallOrder, idx)
					}
					if tcID := tc.Get("id").String(); tcID != "" {
						entry["id"] = tcID
					}
					if tcType := tc.Get("type").String(); tcType != "" {
						entry["type"] = tcType
					}
					fn := tc.Get("function")
					if name := fn.Get("name").String(); name != "" {
						entry["function"] = map[string]any{"name": name, "arguments": ""}
					}
					if args := fn.Get("arguments").String(); args != "" {
						existing, _ := entry["function"].(map[string]any)
						if existing == nil {
							existing = map[string]any{"name": ""}
						}
						prior, _ := existing["arguments"].(string)
						existing["arguments"] = prior + args
						entry["function"] = existing
					}
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read joycode stream: %w", err)
	}
	// 上游业务拒绝可能是 HTTP 200 + 裸 JSON 错误体（无 data: 前缀，实测
	// AI_GRAY_ACCESS_DENIED / 6001 均为此形态），必须透传真实错误码。
	if msg := joycodeBareJSONErrorMessage(nonDataLines); msg != "" {
		return nil, fmt.Errorf("%s", msg)
	}
	if !sawData {
		return nil, fmt.Errorf("joycode upstream stream contained no data frames")
	}

	message := map[string]any{"role": "assistant", "content": content.String()}
	if reasoning.Len() > 0 {
		message["reasoning_content"] = reasoning.String()
	}
	if len(toolCallOrder) > 0 {
		calls := make([]map[string]any, 0, len(toolCallOrder))
		for _, idx := range toolCallOrder {
			calls = append(calls, toolCalls[idx])
		}
		message["tool_calls"] = calls
	}
	completion := map[string]any{
		"id":      id,
		"object":  "chat.completion",
		"created": created,
		"model":   model,
		"choices": []map[string]any{{
			"index":         0,
			"message":       message,
			"finish_reason": finishReason,
		}},
	}
	if len(usage) > 0 {
		completion["usage"] = json.RawMessage(usage)
	}
	return json.Marshal(completion)
}

// joycodeBareJSONErrorMessage 从非 data: 行中识别上游裸 JSON 错误体
// （HTTP 200 + {"error":{"code":"AI_GRAY_ACCESS_DENIED",...}}，无 SSE 前缀）。
// 命中返回带错误码的可读消息；未命中返回空串（调用方维持原有报错语义）。
func joycodeBareJSONErrorMessage(lines []string) string {
	joined := strings.TrimSpace(strings.Join(lines, "\n"))
	if joined == "" || !strings.HasPrefix(joined, "{") {
		return ""
	}
	parsed := gjson.Parse(joined)
	errNode := parsed.Get("error")
	if !errNode.Exists() || !errNode.IsObject() {
		return ""
	}
	code := errNode.Get("code").String()
	msg := errNode.Get("message").String()
	if msg == "" {
		msg = errNode.Get("msg").String()
	}
	if code == "" && msg == "" {
		return ""
	}
	return fmt.Sprintf("JoyCode API error: code=%s message=%s", code, msg)
}

// testJoycodeAccountConnection 测试 JoyCode 账号连通性：向 color 网关发送最小
// 聊天请求（chat_completions functionId + 签名 + ptKey 头族），流式读取上游
// SSE 直到 [DONE]。无 token 刷新语义（ptKey 过期只能重新导出）。
func (s *AccountTestService) testJoycodeAccountConnection(c *gin.Context, account *Account, modelID string, prompt string) error {
	ctx := c.Request.Context()

	testModelID := strings.TrimSpace(modelID)
	if testModelID == "" {
		testModelID = defaultJoycodeTestModel
	}
	testModelID = account.GetMappedModel(testModelID)

	creds := account.GetJoycodeCredentials()
	if strings.TrimSpace(creds.PtKey) == "" {
		return s.sendErrorAndEnd(c, "No JoyCode ptKey credential available")
	}
	baseURL := account.GetJoycodeBaseURL()
	if strings.TrimSpace(baseURL) == "" {
		return s.sendErrorAndEnd(c, "JoyCode base URL is not configured")
	}
	normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Invalid base URL: %s", err.Error()))
	}

	testPayload, marshalErr := json.Marshal(createOpenAIChatCompletionsTestPayload(testModelID, prompt))
	if marshalErr != nil {
		return s.sendErrorAndEnd(c, "Failed to build JoyCode request")
	}
	testBody, prepareErr := prepareJoycodeBody(testPayload, creds)
	if prepareErr != nil {
		return s.sendErrorAndEnd(c, "Failed to build JoyCode request")
	}
	targetURL, err := joycodeGatewayURL(normalizedBaseURL, joycodeFunctionChatCompletions, time.Now())
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Failed to build JoyCode request: %s", err.Error()))
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.Flush()

	s.sendEvent(c, TestEvent{Type: "test_start", Model: testModelID})
	s.sendEvent(c, TestEvent{Type: "status", Text: "正在通过 JoyCode color 网关测试连接"})

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	req, reqErr := http.NewRequestWithContext(upstreamCtx, http.MethodPost, targetURL, bytes.NewReader(testBody))
	releaseUpstreamCtx()
	if reqErr != nil {
		return s.sendErrorAndEnd(c, "Failed to create JoyCode request")
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	applyJoycodeChatHeaders(req, creds)

	resp, err := s.doOpenAIAccountTestUpstream(req, proxyURL, account, true)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("JoyCode API request failed: %s", err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, joycodeUpstreamErrorBodyLimit))
		bodyText := joycodeTruncateForError(string(body))
		return s.sendErrorAndEnd(c, fmt.Sprintf("JoyCode API returned %d: %s", resp.StatusCode, bodyText))
	}
	return s.processJoycodeTestStream(c, resp.Body, testModelID)
}

// processJoycodeTestStream 读取 JoyCode 上游 SSE：逐帧透出 content delta，
// 收到 [DONE] 判定连接成功；流内 error 帧原样上报。
// 上游业务拒绝还可能是 HTTP 200 + 裸 JSON 错误体（无 data: 前缀，实测
// AI_GRAY_ACCESS_DENIED / 6001 均为此形态），必须解析并透传真实错误，
// 不能吞成「expected SSE JSON data」。
func (s *AccountTestService) processJoycodeTestStream(c *gin.Context, body io.Reader, modelID string) error {
	reader := bufio.NewReader(body)
	seenJSON := false
	var nonDataLines []string

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				if finalLine := strings.TrimSpace(line); finalLine != "" {
					if !sseDataPrefix.MatchString(finalLine) && len(nonDataLines) < 20 {
						nonDataLines = append(nonDataLines, finalLine)
					}
				}
				if msg := joycodeBareJSONErrorMessage(nonDataLines); msg != "" {
					return s.sendErrorAndEnd(c, msg)
				}
				if seenJSON {
					return s.sendErrorAndEnd(c, "JoyCode stream ended before [DONE]")
				}
				return s.sendErrorAndEnd(c, "Invalid JoyCode response: expected SSE JSON data")
			}
			return s.sendErrorAndEnd(c, fmt.Sprintf("JoyCode stream read error: %s", err.Error()))
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !sseDataPrefix.MatchString(line) {
			if len(nonDataLines) < 20 {
				nonDataLines = append(nonDataLines, line)
			}
			continue
		}
		jsonStr := sseDataPrefix.ReplaceAllString(line, "")
		if jsonStr == "[DONE]" {
			s.sendEvent(c, TestEvent{Type: "status", Text: "已通过 JoyCode chat_completions 验证"})
			s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
			return nil
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(jsonStr), &data); err != nil {
			return s.sendErrorAndEnd(c, "Invalid JoyCode response: expected JSON data")
		}
		seenJSON = true
		if errData, ok := data["error"].(map[string]any); ok {
			errorMsg := "JoyCode upstream returned an error"
			if msg, ok := errData["message"].(string); ok && msg != "" {
				errorMsg = msg
			}
			return s.sendErrorAndEnd(c, fmt.Sprintf("JoyCode API error: %s", errorMsg))
		}
		choices, ok := data["choices"].([]any)
		if !ok {
			continue
		}
		for _, choiceValue := range choices {
			choice, ok := choiceValue.(map[string]any)
			if !ok {
				continue
			}
			delta, ok := choice["delta"].(map[string]any)
			if !ok {
				continue
			}
			if text, ok := delta["content"].(string); ok && text != "" {
				s.sendEvent(c, TestEvent{Type: "content", Text: text})
			}
		}
	}
}

