package service

// deveco_models.go DevEco 上游模型目录拉取：
// GET {base}/codeGenie/modelConfig?localVersion=0&pluginVersion=CLI.<ver>
// （Bearer accessToken 鉴权）
//
// 响应信封为 {code:200, body:{version, inner_models:[{protocol, group_name,
// group_name_cn, model_configs:[{id, model_id, thinking_mode, context_window,
// output, tool_call_mode, input_modalities, ...}], task_default_model_map}]}}
// （逆向自 deveco-code plugin/deveco-models.ts）。model_configs[].model_id 就是
// 聊天请求体的 model 取值，拉到即可直接用作对外模型 ID。
//
// 过滤纪律（对齐客户端 catalogToProvider）：
//  1. task_default_model_map["blacklist"]（逗号分隔）中的 model_id → 上游排除，不开放；
//  2. model_id 为空 → 丢弃；重复 model_id 后者覆盖前者（与客户端 later-wins 一致）；
//  3. 全被过滤 → 报「上游没有返回可同步模型」，不静默成功。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// DefaultDevEcoModelIDs 是 DevEco 当前目录的默认模型 ID 回退表（2026-12-14 实测
// /codeGenie/modelConfig 目录快照；glm-5.1 已被官方下线，调用返回 InvalidModel 403）。
// 目录随华为运营变化，以「同步上游模型」为准，此表仅供 /v1/models 在尚未同步时
// 回退与账号白名单预填。
func DefaultDevEcoModelIDs() []string {
	return []string{
		"GLM-5.3",
		"DeepSeek-V4.1-Flash-1017",
		"Qwen3_5_397B_A17B_w8a8_single",
	}
}

// parseDevEcoModelCatalog 解析目录响应，返回保持上游顺序的模型 ID 与元数据表。
// 全被过滤时返回空切片（调用方据此报「上游没有返回可同步模型」，不静默成功）。
func parseDevEcoModelCatalog(body []byte) ([]string, map[string]UpstreamModelMetadata, error) {
	code := gjson.GetBytes(body, "code").Int()
	if code != 200 {
		return nil, nil, fmt.Errorf("deveco model catalog returned code=%d (body: %s)", code, devecoTruncateForError(string(body)))
	}
	// blacklist 取自「最后一个携带 task_default_model_map 的 group」（对齐客户端 findLast）。
	var blacklistIDs map[string]bool
	groups := gjson.GetBytes(body, "body.inner_models").Array()
	if len(groups) == 0 {
		return nil, nil, fmt.Errorf("deveco model catalog is empty")
	}
	for i := len(groups) - 1; i >= 0; i-- {
		raw := groups[i].Get("task_default_model_map").Raw
		if raw == "" || raw == "null" {
			continue
		}
		blacklistRaw := gjson.Parse(raw).Get("blacklist").String()
		if blacklistRaw == "" {
			break
		}
		blacklistIDs = map[string]bool{}
		for _, item := range strings.Split(blacklistRaw, ",") {
			if id := strings.TrimSpace(item); id != "" {
				blacklistIDs[id] = true
			}
		}
		break
	}

	modelIDs := make([]string, 0, 64)
	metadata := make(map[string]UpstreamModelMetadata, 64)
	seen := map[string]bool{}

	for _, group := range groups {
		for _, config := range group.Get("model_configs").Array() {
			modelID := strings.TrimSpace(config.Get("model_id").String())
			if modelID == "" || seen[modelID] {
				continue
			}
			if blacklistIDs[modelID] {
				continue
			}
			seen[modelID] = true

			meta := UpstreamModelMetadata{}
			if groupName := strings.TrimSpace(group.Get("group_name_cn").String()); groupName != "" {
				meta.Description = devecoTruncateDescription(groupName)
			} else if groupName := strings.TrimSpace(group.Get("group_name").String()); groupName != "" {
				meta.Description = devecoTruncateDescription(groupName)
			}
			if config.Get("thinking_mode").String() == "on" {
				reasoning := true
				meta.Reasoning = &reasoning
			}
			if ctxWindow := config.Get("context_window").Int(); ctxWindow > 0 {
				meta.ContextWindow = int64(ctxWindow)
			}
			if output := config.Get("output"); output.Exists() {
				if maxTokens := devecoParseOutputLimit(output); maxTokens != nil {
					meta.MaxOutputTokens = *maxTokens
				}
			}
			modelIDs = append(modelIDs, modelID)
			metadata[modelID] = meta
		}
	}
	if len(modelIDs) == 0 {
		return nil, nil, fmt.Errorf("deveco model catalog has no usable models after filtering")
	}
	return modelIDs, metadata, nil
}

// devecoParseOutputLimit 上游 output 字段兼容字符串/数字（客户端同款容错）。
func devecoParseOutputLimit(value gjson.Result) *int64 {
	switch value.Type {
	case gjson.Number:
		n := value.Int()
		if n > 0 {
			return &n
		}
	case gjson.String:
		var n int64
		if _, err := fmt.Sscanf(strings.TrimSpace(value.String()), "%d", &n); err == nil && n > 0 {
			return &n
		}
	}
	return nil
}

// devecoTruncateDescription 描述摘要（截到 500 字符）。
func devecoTruncateDescription(s string) string {
	s = strings.TrimSpace(s)
	const maxLen = 500
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

// fetchDevEcoUpstreamModels 拉取 DevEco 账号当前可用模型目录。
func (s *AccountTestService) fetchDevEcoUpstreamModels(ctx context.Context, account *Account) ([]string, map[string]UpstreamModelMetadata, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, nil, newUpstreamModelSyncConfigError("Upstream HTTP client is not configured", nil)
	}
	creds := account.GetDevEcoCredentials()
	if strings.TrimSpace(creds.JWTToken) == "" && strings.TrimSpace(creds.AccessToken) == "" {
		return nil, nil, newUpstreamModelSyncConfigError("No DevEco credential is available", nil)
	}
	baseURL := account.GetDevEcoBaseURL()
	if strings.TrimSpace(baseURL) == "" {
		return nil, nil, newUpstreamModelSyncConfigError("DevEco base URL is not configured", nil)
	}
	validatedBase, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return nil, nil, newUpstreamModelSyncConfigError("Invalid DevEco base URL", err)
	}
	proxyURL := upstreamModelsProxyURL(account)

	// 目录接口用短票；缺失/临期先换票（顺带验证 jwtToken 有效性）。
	if err := sharedDevEcoTokenRefresher.refresh(account, s.accountRepo, s.httpUpstream, time.Now()); err != nil {
		if !creds.DevEcoAccessTokenValid(time.Now()) {
			return nil, nil, newUpstreamModelSyncUpstreamError("DevEco token refresh failed; re-login may be required", err)
		}
	}
	creds = account.GetDevEcoCredentials()

	targetURL := strings.TrimRight(validatedBase, "/") + devecoModelConfigPath +
		"?localVersion=0&pluginVersion=CLI." + creds.ClientVersion
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if reqErr != nil {
		return nil, nil, newUpstreamModelSyncInternalError("Failed to build DevEco model list request", reqErr)
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(creds.AccessToken))
	req.Header.Set("User-Agent", defaultDevEcoUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, doErr := s.doUpstreamModelsRequest(req, proxyURL, account)
	if doErr != nil {
		return nil, nil, newUpstreamModelSyncUpstreamError("Failed to request DevEco model list", doErr)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, resolveModelsListReadLimit(s.cfg)+1))
	if readErr != nil {
		return nil, nil, newUpstreamModelSyncUpstreamError("Failed to read DevEco model list response", readErr)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		// 短票可能被提前作废：强刷一次重试。
		if refreshErr := sharedDevEcoTokenRefresher.forceRefresh(account, s.accountRepo, s.httpUpstream); refreshErr == nil {
			creds = account.GetDevEcoCredentials()
			req2, _ := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
			if req2 != nil {
				req2 = req2.WithContext(WithHTTPUpstreamProfile(req2.Context(), HTTPUpstreamProfileOpenAI))
				req2.Header.Set("Authorization", "Bearer "+strings.TrimSpace(creds.AccessToken))
				req2.Header.Set("User-Agent", defaultDevEcoUserAgent)
				req2.Header.Set("Accept", "application/json")
				if resp2, err2 := s.doUpstreamModelsRequest(req2, proxyURL, account); err2 == nil {
					defer func() { _ = resp2.Body.Close() }()
					respBody, readErr = io.ReadAll(io.LimitReader(resp2.Body, resolveModelsListReadLimit(s.cfg)+1))
					if readErr == nil {
						resp.StatusCode = resp2.StatusCode
					}
				}
			}
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, newUpstreamModelSyncUpstreamError(
			fmt.Sprintf("DevEco model list returned %d: %s", resp.StatusCode, devecoTruncateForError(string(respBody))), nil)
	}
	modelIDs, metadata, parseErr := parseDevEcoModelCatalog(respBody)
	if parseErr != nil {
		return nil, nil, newUpstreamModelSyncUpstreamError("Failed to parse DevEco model list", parseErr)
	}
	return modelIDs, metadata, nil
}

