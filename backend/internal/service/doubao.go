package service

// doubao.go 豆包工作（Doubao Work）账号凭据。
//
// 与 workbuddy / qoder / trae 的区别：豆包工作没有公开的 OAuth / API Key 协议，
// 登录态由 doubao.com 的会话 Cookie 表达（扫码登录后从 Set-Cookie 收集）。
// 本平台只用于「账号管理 + 每日签到 + 额度展示」，不参与聊天转发/模型调度，
// 因此凭据里没有 base_url / access_token 之类字段。

import (
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// DefaultDoubaoBaseURL 豆包签到/登录唯一出站域。
const DefaultDoubaoBaseURL = "https://www.doubao.com"

// doubaoCampaignGroupCode 豆包 PC 激励活动签到场景码（CreditDaddy issue #32 抓包实测）。
const doubaoCampaignGroupCode = "pc_incentive_task_mvp_v3"

// doubaoRequiredCookieKeys 会话 cookie 中必须存在的字段（用于判定登录是否有效）。
var doubaoRequiredCookieKeys = []string{"sessionid"}

// DoubaoCredentials 扫码登录后入库的凭据快照。
type DoubaoCredentials struct {
	Cookie    string `json:"cookie"`
	SessionID string `json:"sessionid"`
	UID       string `json:"uid,omitempty"`
	WebID     string `json:"web_id,omitempty"`
	TeaUUID   string `json:"tea_uuid,omitempty"`
	DeviceID  string `json:"device_id,omitempty"`
}

// GetDoubaoCredentials 从账号 credentials map 读出豆包凭据。
func (a *Account) GetDoubaoCredentials() DoubaoCredentials {
	if a == nil {
		return DoubaoCredentials{}
	}
	return DoubaoCredentials{
		Cookie:    a.GetCredential("cookie"),
		SessionID: a.GetCredential("sessionid"),
		UID:       a.GetCredential("uid"),
		WebID:     a.GetCredential("web_id"),
		TeaUUID:   a.GetCredential("tea_uuid"),
		DeviceID:  a.GetCredential("device_id"),
	}
}

// GetDoubaoCookie 返回可直接用于请求的 Cookie 头。
// 优先使用完整 cookie 串；旧数据只有 sessionid 时拼出最小可用的会话头。
func (a *Account) GetDoubaoCookie() string {
	creds := a.GetDoubaoCredentials()
	if strings.TrimSpace(creds.Cookie) != "" {
		return strings.TrimSpace(creds.Cookie)
	}
	if strings.TrimSpace(creds.SessionID) != "" {
		return "sessionid=" + strings.TrimSpace(creds.SessionID)
	}
	return ""
}

// NormalizeDoubaoCredentials 校验并原地规范化 doubao 账号凭据：
//   - 兼容驼峰键（sessionId / userId / webId / teaUuid / cookieString）；
//   - 从完整 cookie 串里自动补出 sessionid / uid（前端只贴 cookie 也能用）；
//   - 要求 cookie 或 sessionid 至少一项非空，且 cookie 中必须含 sessionid；
//   - 不含任何豆包专属键时为 no-op，使批量更新等混合平台路径可安全调用。
func NormalizeDoubaoCredentials(credentials map[string]any) error {
	if credentials == nil {
		return nil
	}
	known := []string{
		"cookie", "cookieString", "sessionid", "sessionId", "uid", "userId",
		"web_id", "webId", "tea_uuid", "teaUuid", "device_id", "deviceId",
		"passport_csrf_token", "sid_tt", "ttwid",
	}
	has := false
	for _, k := range known {
		if v, ok := credentials[k]; ok && v != nil && strings.TrimSpace(fmt.Sprint(v)) != "" {
			has = true
			break
		}
	}
	if !has {
		return nil
	}
	for _, pair := range [][2]string{
		{"cookieString", "cookie"},
		{"sessionId", "sessionid"},
		{"userId", "uid"},
		{"webId", "web_id"},
		{"teaUuid", "tea_uuid"},
		{"deviceId", "device_id"},
	} {
		if raw, ok := credentials[pair[0]]; ok {
			delete(credentials, pair[0])
			if raw != nil {
				credentials[pair[1]] = raw
			}
		}
	}
	cookie := strings.TrimSpace(credentialString(credentials["cookie"]))
	sessionID := strings.TrimSpace(credentialString(credentials["sessionid"]))
	if cookie != "" && sessionID == "" {
		sessionID = doubaoCookieValue(cookie, "sessionid")
		if sessionID != "" {
			credentials["sessionid"] = sessionID
		}
	}
	if cookie == "" && sessionID != "" {
		cookie = "sessionid=" + sessionID
		credentials["cookie"] = cookie
	}
	if cookie == "" {
		return errors.BadRequest("INVALID_DOUBAO_CREDENTIALS", "doubao account requires a session cookie")
	}
	for _, key := range doubaoRequiredCookieKeys {
		if doubaoCookieValue(cookie, key) == "" {
			return errors.BadRequest("INVALID_DOUBAO_CREDENTIALS", "doubao cookie is missing "+key)
		}
	}
	if strings.TrimSpace(credentialString(credentials["uid"])) == "" {
		if uid := doubaoCookieValue(cookie, "uid"); uid != "" {
			credentials["uid"] = uid
		}
	}
	// 校验通过的 cookie/sessionid 统一去掉 CRLF，避免请求头被注入。
	// 注意 sessionid 在 cookie 缺失时会被拼进 Cookie 头，必须与 cookie 同等对待。
	stripCRLF := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r == '\r' || r == '\n' {
				return -1
			}
			return r
		}, s)
	}
	cookie = stripCRLF(cookie)
	if rawSID, ok := credentials["sessionid"]; ok && rawSID != nil {
		credentials["sessionid"] = stripCRLF(credentialString(rawSID))
	}
	credentials["cookie"] = cookie
	return nil
}

func credentialString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// doubaoCookieValue 从 Cookie 头里取指定键的值（不依赖 net/http，避免解析开销）。
func doubaoCookieValue(cookie, key string) string {
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		idx := strings.IndexByte(part, '=')
		if idx <= 0 || strings.TrimSpace(part[:idx]) != key {
			continue
		}
		return strings.TrimSpace(part[idx+1:])
	}
	return ""
}
