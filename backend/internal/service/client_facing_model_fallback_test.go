//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// workbuddy / Qoder / Trae 三个渠道的 /v1/responses 与 /v1/messages 入站都走
// raw-CC 降级：上游只提供 chat completions，网关负责按目标协议重建响应。
// 重建时原本用 originalModel（渠道映射后的模型 ID）填充 model，会把内部代号
// 泄漏给客户端。这里验证重建后的响应一律回显入口模型，且计费/ops 字段不变。
const fallbackEntryModel = "public-entry-model"
const fallbackMappedModel = "channel-mapped-model"
const fallbackUpstreamModel = "qmodel_latest"

func clientFacingFallbackTestContext(t *testing.T, path string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader([]byte(`{}`)))
	// 模拟 handler setOpsRequestContext：在渠道映射前写入入站模型。
	c.Request = c.Request.WithContext(
		context.WithValue(c.Request.Context(), ctxkey.Model, fallbackEntryModel))
	return c, rec
}

func clientFacingFallbackCCJSON() string {
	return `{"id":"chatcmpl_1","object":"chat.completion","model":"` + fallbackUpstreamModel + `","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`
}

func clientFacingFallbackCCStream() string {
	return strings.Join([]string{
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","model":"` + fallbackUpstreamModel + `","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`,
		"",
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","model":"` + fallbackUpstreamModel + `","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":null}]}`,
		"",
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","model":"` + fallbackUpstreamModel + `","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		"",
		`data: {"id":"chatcmpl_1","object":"chat.completion.chunk","model":"` + fallbackUpstreamModel + `","choices":[],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`,
		"",
		"data: [DONE]",
		"",
	}, "\n")
}

func clientFacingFallbackResponse(t *testing.T, stream bool) *http.Response {
	t.Helper()
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(clientFacingFallbackCCJSON())),
	}
	if stream {
		resp.Header.Set("Content-Type", "text/event-stream")
		resp.Body = io.NopCloser(strings.NewReader(clientFacingFallbackCCStream()))
	}
	return resp
}

func TestFallbackChatCompletionsAsResponses_EchoesEntryModel(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}

	// 非流式：Responses 响应顶层 model 回显入口模型。
	nonStreamCtx, nonStreamRec := clientFacingFallbackTestContext(t, "/v1/responses")
	result, err := svc.bufferChatCompletionsAsResponses(nonStreamCtx,
		clientFacingFallbackResponse(t, false), fallbackMappedModel,
		nil, nil, false, nil,
		fallbackMappedModel, fallbackUpstreamModel, nil, nil, time.Now())
	require.NoError(t, err)
	require.Equal(t, fallbackEntryModel, gjson.Get(nonStreamRec.Body.String(), "model").String())
	require.NotContains(t, nonStreamRec.Body.String(), fallbackUpstreamModel)
	require.NotContains(t, nonStreamRec.Body.String(), fallbackMappedModel)
	require.Equal(t, fallbackMappedModel, result.Model, "计费/ops 字段不受客户端改写影响")

	// 流式：response.created / response.completed 等事件的 response.model 全部回显入口模型。
	streamCtx, streamRec := clientFacingFallbackTestContext(t, "/v1/responses")
	streamResult, err := svc.streamChatCompletionsAsResponses(streamCtx,
		clientFacingFallbackResponse(t, true), fallbackMappedModel,
		nil, nil, false, nil, fallbackMappedModel, fallbackUpstreamModel, nil, nil, time.Now())
	require.NoError(t, err)
	wire := streamRec.Body.String()
	require.Contains(t, wire, `"model":"`+fallbackEntryModel+`"`)
	require.NotContains(t, wire, fallbackUpstreamModel)
	require.NotContains(t, wire, fallbackMappedModel)
	require.Contains(t, wire, "data: [DONE]")
	require.Equal(t, fallbackMappedModel, streamResult.Model)
}

func TestFallbackChatCompletionsAsAnthropic_EchoesEntryModel(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}

	// 非流式：Anthropic message 顶层 model 回显入口模型。
	nonStreamCtx, nonStreamRec := clientFacingFallbackTestContext(t, "/v1/messages")
	result, err := svc.bufferChatCompletionsAsAnthropic(nonStreamCtx,
		clientFacingFallbackResponse(t, false), fallbackMappedModel,
		fallbackMappedModel, fallbackUpstreamModel, nil, nil, time.Now())
	require.NoError(t, err)
	require.Equal(t, fallbackEntryModel, gjson.Get(nonStreamRec.Body.String(), "model").String())
	require.NotContains(t, nonStreamRec.Body.String(), fallbackUpstreamModel)
	require.NotContains(t, nonStreamRec.Body.String(), fallbackMappedModel)
	require.Equal(t, fallbackMappedModel, result.Model, "计费/ops 字段不受客户端改写影响")

	// 流式：message_start 的 message.model 回显入口模型。
	streamCtx, streamRec := clientFacingFallbackTestContext(t, "/v1/messages")
	streamResult, err := svc.streamChatCompletionsAsAnthropic(streamCtx,
		clientFacingFallbackResponse(t, true), fallbackMappedModel,
		fallbackMappedModel, fallbackUpstreamModel, nil, nil, time.Now())
	require.NoError(t, err)
	wire := streamRec.Body.String()
	require.Contains(t, wire, `"model":"`+fallbackEntryModel+`"`)
	require.NotContains(t, wire, fallbackUpstreamModel)
	require.NotContains(t, wire, fallbackMappedModel)
	require.Equal(t, fallbackMappedModel, streamResult.Model)
}

func TestFallbackChatCompletions_NoContextFallsBackToMappedModel(t *testing.T) {
	// 无请求上下文（内部调用/单测）：降级重建必须带非空 model，否则
	// bridge 会回落到上游自报的 qmodel_latest，反而泄漏内部代号。
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig()}
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader([]byte(`{}`)))

	result, err := svc.bufferChatCompletionsAsResponses(c,
		clientFacingFallbackResponse(t, false), fallbackMappedModel,
		nil, nil, false, nil, fallbackMappedModel, fallbackUpstreamModel, nil, nil, time.Now())
	require.NoError(t, err)
	require.Equal(t, fallbackMappedModel, gjson.Get(rec.Body.String(), "model").String())
	require.NotContains(t, rec.Body.String(), fallbackUpstreamModel)
	require.Equal(t, fallbackMappedModel, result.Model)
}

// 明确断言三渠道账号确实命中 raw-CC 降级（shouldForward...==true），
// 保证本文件覆盖的重建函数就是三个渠道实际走的出口。
func TestFallbackChatCompletions_ThreePlatformsRouteToFallback(t *testing.T) {
	t.Parallel()
	for _, platform := range []string{PlatformWorkbuddy, PlatformQoder, PlatformTrae} {
		account := rawChatCompletionsTestAccount()
		account.Platform = platform
		require.True(t, shouldForwardOpenAIResponsesViaRawChatCompletions(account), platform)
	}
}
