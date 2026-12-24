//go:build unit

package service

// qoder_resource_limit_retry_test.go 回归：10605 RESOURCE_LIMIT（免费额度排队/
// 模型资源池空，subCode=RESOURCE_LIMIT / serviceAvailable=false）必须在**同一账号**
// 上等待上游 retryAfterSeconds 后重发一次，而不是立刻写 5min 冷却 + 把 429 甩给
// 客户端——大多数 SDK 不会在 5min 后主动重试，用户看到的就是「有积分却全报错」。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// resourceLimitRecordingRepo 在既有 qoderStateRecordingRepo 之上补 SetModelRateLimit
// 记录（它继承的 repo stub 对该方法会 panic）。
type resourceLimitRecordingRepo struct {
	qoderStateRecordingRepo
	modelCalls []modelNotFoundRateLimitCall
}

func (r *resourceLimitRecordingRepo) SetModelRateLimit(_ context.Context, _ int64, scope string, resetAt time.Time, reason ...string) error {
	call := modelNotFoundRateLimitCall{scope: scope, resetAt: resetAt}
	if len(reason) > 0 {
		call.reason = reason[0]
	}
	r.modelCalls = append(r.modelCalls, call)
	return nil
}

// qoderResourceLimitInnerQModelLatest 与用户 2026-11-17 报障原文同构：
// 三层嵌套、retryAfterSeconds=60、modelKey=qmodel_latest。
func qoderResourceLimitInnerQModelLatest() string {
	return `{"isQueued":true,"modelKey":"qmodel_latest","queueCount":1,` +
		`"queueType":"p4","retryAfterSeconds":60,"serviceAvailable":true,` +
		`"subCode":"RESOURCE_LIMIT","waitTime":60}`
}

func qoderResourceLimitBodyQModelLatest() string {
	return `{"code":"10605","message":` + strconv.Quote(qoderResourceLimitInnerQModelLatest()) +
		`,"subCode":"RESOURCE_LIMIT"}`
}

// withQoderInBandRetrySleep 注入零等待，并还原全局 hook（t.Cleanup）。
func withQoderInBandRetrySleep(t *testing.T, fn func(context.Context, time.Duration) bool) {
	t.Helper()
	orig := qoderInBandRetrySleep
	qoderInBandRetrySleep = fn
	t.Cleanup(func() { qoderInBandRetrySleep = orig })
}

// qoderRawUpstreamDynamic 按调用次数产出 SSE 体的假上游（验证「首帧错→重发成功」）。
func qoderRawUpstreamDynamic(t *testing.T, body func() string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "agent_chat_generation") {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, body())
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestQoderResourceLimitWait_NestedThreeLayer(t *testing.T) {
	// 三层嵌套的 retryAfterSeconds 住在中层 message 的内层串里，必须下钻取到 60。
	require.Equal(t, 60*time.Second,
		qoderResourceLimitWait(nil, qoderResourceLimitBodyQModelLatest()))
	// 结构化值优先；夹逼到 [5s, 60s]。
	require.Equal(t, 60*time.Second, qoderResourceLimitWait(qoderIntPtrTest(600), qoderResourceLimitBodyQModelLatest()))
	require.Equal(t, 5*time.Second, qoderResourceLimitWait(qoderIntPtrTest(0), ""))
	require.Equal(t, 30*time.Second, qoderResourceLimitWait(nil, "not json"))
}

func TestQoderSendResourceLimit_RetriesSameAccountThenCooldown(t *testing.T) {
	// 首帧 RESOURCE_LIMIT、第二帧正文正常：外层应等待后同号重发一次并成功。
	var upstreamCalls int32
	server := qoderRawUpstreamDynamic(t, func() string {
		if atomic.AddInt32(&upstreamCalls, 1) == 1 {
			return qoderEnvelopeFrame(t, qoderResourceLimitBodyQModelLatest(), 403) + "data: [DONE]\n\n"
		}
		return qoderEnvelopeFrame(t, qoderContentFrameInner, 200) + "data: [DONE]\n\n"
	})
	repo := &resourceLimitRecordingRepo{}
	svc := newWorkbuddyTestService(&workbuddyTestUpstream{client: server.Client()}, repo)

	var waited []time.Duration
	withQoderInBandRetrySleep(t, func(_ context.Context, d time.Duration) bool {
		waited = append(waited, d)
		return true
	})

	resp, err := svc.sendQoderUpstreamRequest(context.Background(), newWorkbuddyTestGinContext(),
		qoderFailoverAccount(9601, server.URL), qoderFailoverTestCCBody(true), true)
	require.NoError(t, err, "等待重发后应拿到正常响应")
	require.NotNil(t, resp)
	require.Equal(t, int32(2), atomic.LoadInt32(&upstreamCalls), "必须真的重发一次上游请求")
	require.Equal(t, []time.Duration{60 * time.Second}, waited, "等待时长取上游 retryAfterSeconds")
	tempCalls, _, _, _, _ := repo.snapshot()
	require.Zero(t, tempCalls, "重试成功的请求不得留下模型冷却")
}

func TestQoderSendResourceLimit_ExhaustedWritesModelCooldownAndStop(t *testing.T) {
	var upstreamCalls int32
	server := qoderRawUpstreamDynamic(t, func() string {
		atomic.AddInt32(&upstreamCalls, 1)
		return qoderEnvelopeFrame(t, qoderResourceLimitBodyQModelLatest(), 403) + "data: [DONE]\n\n"
	})
	repo := &resourceLimitRecordingRepo{}
	svc := newWorkbuddyTestService(&workbuddyTestUpstream{client: server.Client()}, repo)

	var waits int
	withQoderInBandRetrySleep(t, func(_ context.Context, _ time.Duration) bool {
		waits++
		return true
	})

	resp, err := svc.sendQoderUpstreamRequest(context.Background(), newWorkbuddyTestGinContext(),
		qoderFailoverAccount(9602, server.URL), qoderFailoverTestCCBody(true), true)
	require.Nil(t, resp)
	require.Equal(t, int32(2), atomic.LoadInt32(&upstreamCalls), "首次 + 1 次重试，共 2 次上游请求")
	require.Equal(t, 1, waits, "只等待一次（限窗预算）")

	var foErr *UpstreamFailoverError
	require.ErrorAs(t, err, &foErr)
	require.False(t, foErr.ShouldRetryNextAccount(), "资源限流换号无效，预算耗尽后应 Stop")
	require.Equal(t, http.StatusTooManyRequests, foErr.StatusCode)
	require.Equal(t, "300", foErr.ResponseHeaders.Get("Retry-After"), "回填 5min 模型冷却")

	require.Len(t, repo.modelCalls, 1, "预算耗尽后才写模型级冷却")
	require.Equal(t, "qmodel_latest", repo.modelCalls[0].scope)
	require.Zero(t, repo.tempCalls, "资源限流只写模型冷却，不做账号级停调")
}

func TestQoderSendResourceLimit_ClientGoneDuringWaitStopsImmediately(t *testing.T) {
	var upstreamCalls int32
	server := qoderRawUpstreamDynamic(t, func() string {
		atomic.AddInt32(&upstreamCalls, 1)
		return qoderEnvelopeFrame(t, qoderResourceLimitBodyQModelLatest(), 403) + "data: [DONE]\n\n"
	})
	repo := &resourceLimitRecordingRepo{}
	svc := newWorkbuddyTestService(&workbuddyTestUpstream{client: server.Client()}, repo)
	withQoderInBandRetrySleep(t, func(_ context.Context, _ time.Duration) bool {
		return false // 客户端在等待期间断开
	})

	resp, err := svc.sendQoderUpstreamRequest(context.Background(), newWorkbuddyTestGinContext(),
		qoderFailoverAccount(9603, server.URL), qoderFailoverTestCCBody(true), true)
	require.Nil(t, resp)
	require.Equal(t, int32(1), atomic.LoadInt32(&upstreamCalls), "客户端断开后不得再发重试请求")
	require.Error(t, err)
}
