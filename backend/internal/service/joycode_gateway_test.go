//go:build unit

package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// 裸 JSON 错误体识别（HTTP 200 + {"error":{...}}，无 data: 前缀）
// 实测形态：AI_GRAY_ACCESS_DENIED（灰度拦截）/ 6001（模型下线）。
// ---------------------------------------------------------------------------

func TestJoycodeBareJSONErrorMessage(t *testing.T) {
	t.Parallel()

	// 真实抓包形态：单行裸 JSON，无 SSE 前缀。
	msg := joycodeBareJSONErrorMessage([]string{
		`{"error":{"code":"AI_GRAY_ACCESS_DENIED","message":"访问受限，请联系管理员开通"}}`,
	})
	require.Contains(t, msg, "AI_GRAY_ACCESS_DENIED")
	require.Contains(t, msg, "访问受限，请联系管理员开通")

	// 6001：模型不可用或已下线。
	msg = joycodeBareJSONErrorMessage([]string{
		`{"error":{"code":"6001","message":"当前模型不可用或已下线，请切换模型"}}`,
	})
	require.Contains(t, msg, "6001")
	require.Contains(t, msg, "当前模型不可用或已下线")

	// 多行 pretty-printed JSON 也要识别。
	msg = joycodeBareJSONErrorMessage([]string{
		`{`,
		`  "error": {"code": "AI_GRAY_ACCESS_DENIED", "message": "denied"}`,
		`}`,
	})
	require.Contains(t, msg, "AI_GRAY_ACCESS_DENIED")

	// 非错误体：空 / HTML / 无 error 字段 → 空串（维持原报错语义）。
	require.Empty(t, joycodeBareJSONErrorMessage(nil))
	require.Empty(t, joycodeBareJSONErrorMessage([]string{"<html>bad gateway</html>"}))
	require.Empty(t, joycodeBareJSONErrorMessage([]string{`{"choices":[]}`}))
	require.Empty(t, joycodeBareJSONErrorMessage([]string{`{"error":"plain string"}`}))
}

// ---------------------------------------------------------------------------
// 账号测试流：裸 JSON 错误必须透传真实错误码，不能吞成
// "Invalid JoyCode response: expected SSE JSON data"。
// ---------------------------------------------------------------------------

func TestProcessJoycodeTestStreamBareJSONError(t *testing.T) {
	t.Parallel()

	svc := &AccountTestService{}
	ctx, rec := newTestContext()

	body := strings.NewReader(`{"error":{"code":"AI_GRAY_ACCESS_DENIED","message":"访问受限，请联系管理员开通"}}`)
	err := svc.processJoycodeTestStream(ctx, body, "DeepSeek-V4.1-Flash-1017-agent")
	require.Error(t, err)
	require.Contains(t, err.Error(), "AI_GRAY_ACCESS_DENIED")
	require.Contains(t, err.Error(), "访问受限")
	require.NotContains(t, rec.Body.String(), "expected SSE JSON data")
	require.Contains(t, rec.Body.String(), "AI_GRAY_ACCESS_DENIED")
}

func TestProcessJoycodeTestStreamSuccessUnaffected(t *testing.T) {
	t.Parallel()

	svc := &AccountTestService{}
	ctx, rec := newTestContext()

	stream := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"content":"你好"}}]}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
	}, "\n\n") + "\n\n"
	err := svc.processJoycodeTestStream(ctx, strings.NewReader(stream), "GLM-5.3-agent")
	require.NoError(t, err)
	require.Contains(t, rec.Body.String(), `"type":"content"`)
	require.Contains(t, rec.Body.String(), `"type":"test_complete"`)
}

func TestProcessJoycodeTestStreamEmptyBodyStillGenericError(t *testing.T) {
	t.Parallel()

	svc := &AccountTestService{}
	ctx, _ := newTestContext()

	err := svc.processJoycodeTestStream(ctx, strings.NewReader(""), "GLM-5.3-agent")
	require.Error(t, err)
	require.Contains(t, err.Error(), "expected SSE JSON data")
}

// ---------------------------------------------------------------------------
// 非流式聚合：裸 JSON 错误同样必须透传真实错误码。
// ---------------------------------------------------------------------------

func TestAggregateJoycodeSSEBareJSONError(t *testing.T) {
	t.Parallel()

	raw := `{"error":{"code":"AI_GRAY_ACCESS_DENIED","message":"访问受限，请联系管理员开通"}}`
	_, err := aggregateJoycodeSSE(bytes.NewReader([]byte(raw)))
	require.Error(t, err)
	require.Contains(t, err.Error(), "AI_GRAY_ACCESS_DENIED")
	require.Contains(t, err.Error(), "访问受限")
	require.NotContains(t, err.Error(), "no data frames")
}