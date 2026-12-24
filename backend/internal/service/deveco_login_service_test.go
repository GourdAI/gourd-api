package service

// deveco_login_service_test.go DevEco 自动回调登录的回归测试。
//
// 重点覆盖本轮修复的 ERR_EMPTY_RESPONSE 根因：华为门户用 POST +
// application/x-www-form-urlencoded body 回传参数，旧实现只认 GET 且解析失败
// 静默 return（浏览器拿到空连接）。本测试确保：
//  1. POST form body 回调能被解析并完成换票、置会话 completed；
//  2. 任意请求（GET/POST/畸形/其它路径）都能读到完整 HTTP 响应，绝不空响应。

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
)

// devecoTestHTTPUpstream 按 URL 路径返回构造好的上游响应，避免真打华为。
type devecoTestHTTPUpstream struct {
	mu       sync.Mutex
	jwtToken string
	calls    []string
}

func (m *devecoTestHTTPUpstream) Do(req *http.Request, proxyURL string, accountID int64, conc int) (*http.Response, error) {
	m.mu.Lock()
	m.calls = append(m.calls, req.URL.Path)
	m.mu.Unlock()

	switch {
	case strings.Contains(req.URL.Path, "temptoken"):
		// tempToken 换 jwtToken：200 裸 jwt 串（三段式）。
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(m.jwtToken)),
		}, nil
	case strings.Contains(req.URL.Path, "jwToken"):
		payload := map[string]any{
			"status": true,
			"userInfo": map[string]any{
				"accessToken":  "test-access-token",
				"refreshToken": "test-refresh-token",
				"realName":     true,
				"nationalCode": "CN",
			},
		}
		body, _ := json.Marshal(payload)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(string(body))),
		}, nil
	default:
		return &http.Response{
			StatusCode: http.StatusNotFound,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}
}

func (m *devecoTestHTTPUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, conc int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	return m.Do(req, proxyURL, accountID, conc)
}

// devecoTestJWT 生成一个三段式 jwt（payload 带 userId/userName），供换票校验通过。
func devecoTestJWT() string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"userId":"u-1","userName":"tester","exp":9999999999}`))
	return header + "." + payload + ".signature"
}

// newDevECOTestServiceWithSession 构造已登记一个 pending 会话的服务，返回 state / loginID 与端口。
func newDevECOTestServiceWithSession(t *testing.T, port int) (*DevEcoLoginService, string, string) {
	t.Helper()
	up := &devecoTestHTTPUpstream{jwtToken: devecoTestJWT()}
	svc := NewDevEcoLoginService(up, (*config.Config)(nil))
	state := "state-" + strings.Repeat("a", 16)
	loginID := "deveco-login-test"
	svc.pending[loginID] = &devecoLoginPending{
		LoginURL:     "http://example.invalid/callback",
		Deadline:     time.Now().Add(time.Minute),
		State:        state,
		CallbackPort: port,
	}
	return svc, loginID, state
}

// sendCallbackRaw 通过 net.Pipe 发送原始 HTTP 请求并返回完整响应文本。
func sendCallbackRaw(t *testing.T, svc *DevEcoLoginService, port int, raw string) string {
	t.Helper()
	client, server := net.Pipe()
	done := make(chan string, 1)
	go func() {
		svc.handleCallbackConn(server, port)
		server.Close()
		done <- ""
	}()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := client.Write([]byte(raw)); err != nil {
		t.Fatalf("write request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(client), nil)
	if err != nil {
		t.Fatalf("expected a complete HTTP response (got empty connection / ERR_EMPTY_RESPONSE equivalent): %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	client.Close()
	<-done
	return resp.Status + "\n" + string(body)
}

// TestDevEcoCallbackPostForm 验证 POST + form body 回调能解析并完成登录（核心回归）。
func TestDevEcoCallbackPostForm(t *testing.T) {
	const port = 45001
	svc, loginID, state := newDevECOTestServiceWithSession(t, port)
	form := "code=" + state + "&tempToken=tk-1&siteId=1"
	raw := "POST /callback HTTP/1.1\r\nHost: localhost:" + itoa(port) + "\r\n" +
		"Content-Type: application/x-www-form-urlencoded\r\n" +
		"Content-Length: " + itoa(len(form)) + "\r\n\r\n" + form
	out := sendCallbackRaw(t, svc, port, raw)
	if !strings.Contains(out, "302 Found") {
		t.Fatalf("expected 302 redirect on success, got: %s", out)
	}
	session := svc.pending[loginID]
	if session == nil || !session.Completed || session.Credentials == nil {
		t.Fatalf("expected session completed with credentials, got %+v", session)
	}
	if session.Credentials.AccessToken != "test-access-token" {
		t.Fatalf("unexpected access token: %s", session.Credentials.AccessToken)
	}
}

// TestDevEcoCallbackAlwaysResponds 验证任意请求都有 HTTP 响应，不再空响应。
func TestDevEcoCallbackAlwaysResponds(t *testing.T) {
	const port = 45002
	cases := []struct {
		name string
		raw  string
	}{
		{"get callback", "GET /callback?code=bad&tempToken=tk&siteId=1 HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"post callback", "POST /callback HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"other path", "GET /favicon.ico HTTP/1.1\r\nHost: x\r\n\r\n"},
		{"malformed", "GARBAGE\r\n\r\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _ := newDevECOTestServiceWithSession(t, port)
			out := sendCallbackRaw(t, svc, port, tc.raw)
			if out == "" {
				t.Fatal("empty response")
			}
		})
	}
}

// itoa 避免引入 strconv（测试内简单整数转换）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
