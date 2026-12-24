package service

// joycode_models.go JoyCode 上游模型目录拉取：
// POST {base}/api?appid=joycode_ide&functionId=joycode_modelList&...&sign=...
//
// 响应信封为 {code:0, data:[{label, description, chatApiModel, maxTotalTokens,
// respMaxTokens, features, ...}]}（2026-12 实测）。chatApiModel 就是聊天请求体的
// model 取值（如 "GLM-5.3-agent"），拉到即可直接用作对外模型 ID，无需名字换算。
//
// 过滤纪律：
//  1. isHidden / hidden 为 true → 上游已隐藏，不开放；
//  2. chatApiModel 为空 → 非真实模型条目，丢弃；
//  3. supported_in_api=false（若下发）→ 不可经 API 调用，丢弃。
//
// 与 trae/qoder 不同：JoyCode 没有 token 刷新接口（ptKey 过期只能重新从客户端
// 导出），因此没有预刷新/401 重试分支——401 直接按上游错误上报。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// parseJoycodeModelCatalog 解析目录响应，返回保持上游顺序的模型 ID 与元数据表。
// 全被过滤时返回空切片（调用方据此报「上游没有返回可同步模型」，不静默成功）。
func parseJoycodeModelCatalog(body []byte) ([]string, map[string]UpstreamModelMetadata, error) {
	var envelope struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, nil, fmt.Errorf("parse joycode model catalog: %w (body: %s)", err, joycodeTruncateForError(string(body)))
	}
	if envelope.Code != 0 {
		return nil, nil, fmt.Errorf("joycode model catalog returned code=%d msg=%s", envelope.Code, strings.TrimSpace(envelope.Msg))
	}
	var entries []struct {
		ChatAPIModel       string   `json:"chatApiModel"`
		Label              string   `json:"label"`
		Description        string   `json:"description"`
		IsHidden           *bool    `json:"isHidden"`
		Hidden             *bool    `json:"hidden"`
		SupportedInAPI     *bool    `json:"supported_in_api"`
		MaxTotalTokens     int64    `json:"maxTotalTokens"`
		RespMaxTokens      int64    `json:"respMaxTokens"`
		Features           []string `json:"features"`
		VerificationStatus string   `json:"verificationStatus"`
	}
	if err := json.Unmarshal(envelope.Data, &entries); err != nil {
		return nil, nil, fmt.Errorf("parse joycode model catalog data: %w", err)
	}
	if len(entries) == 0 {
		return nil, nil, fmt.Errorf("joycode model catalog is empty")
	}

	modelIDs := make([]string, 0, len(entries))
	metadata := make(map[string]UpstreamModelMetadata, len(entries))
	seen := map[string]bool{}

	for _, entry := range entries {
		modelID := strings.TrimSpace(entry.ChatAPIModel)
		if modelID == "" || seen[modelID] {
			continue
		}
		if entry.IsHidden != nil && *entry.IsHidden {
			continue
		}
		if entry.Hidden != nil && *entry.Hidden {
			continue
		}
		if entry.SupportedInAPI != nil && !*entry.SupportedInAPI {
			continue
		}
		seen[modelID] = true
		modelIDs = append(modelIDs, modelID)

		meta := UpstreamModelMetadata{
			ID:               modelID,
			DisplayName:      strings.TrimSpace(entry.Label),
			Description:      joycodeTruncateDescription(entry.Description),
			ContextWindow:    entry.MaxTotalTokens,
			MaxContextWindow: entry.MaxTotalTokens,
			MaxOutputTokens:  entry.RespMaxTokens,
			InputModalities:  []string{"text"},
		}
		reasoning := false
		for _, feature := range entry.Features {
			if feature == "reasoning" || feature == "thinking" {
				reasoning = true
				break
			}
		}
		meta.Reasoning = &reasoning
		metadata[modelID] = meta
	}
	return modelIDs, metadata, nil
}

// joycodePricingAliasCatalog 是 JoyCode chatApiModel（"-agent" 后缀命名线）→
// 计费兜底价卡 key 的闭集目录。目录随 JoyCode 运营变化，此表只钉当前已实测的
// 5 个型号；上游改名/上新时同步目录后由管理员补卡，未命中维持「无价」（fail-closed）。
var joycodePricingAliasCatalog = map[string]string{
	"glm-5.3-agent":                  "glm-5.3",
	"kimi-k3.1-agent":                "kimi-k3",
	"deepseek-v4.1-flash-1017-agent": "dfmodel",
	"qwen-3.8-max-agent":             "qmodel_38max",
	"minimax-m3-agent":               "minimax-m3",
}

// normalizeJoycodeModelPricingKey 把 JoyCode 模型名归一为计费价卡 key：
// 闭集命中的返回价卡 key；未命中原样返回（调用方按「查无价」处理，不猜测）。
func normalizeJoycodeModelPricingKey(model string) (string, bool) {
	key, ok := joycodePricingAliasCatalog[strings.ToLower(strings.TrimSpace(model))]
	return key, ok
}

// joycodeTruncateDescription 描述摘要（目录描述可能很长，截到 500 字符）。
func joycodeTruncateDescription(s string) string {
	s = strings.TrimSpace(s)
	const maxLen = 500
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

// fetchJoycodeUpstreamModels 拉取 JoyCode 账号当前可用模型目录。
func (s *AccountTestService) fetchJoycodeUpstreamModels(ctx context.Context, account *Account) ([]string, map[string]UpstreamModelMetadata, error) {
	if s == nil || s.httpUpstream == nil {
		return nil, nil, newUpstreamModelSyncConfigError("Upstream HTTP client is not configured", nil)
	}
	creds := account.GetJoycodeCredentials()
	if strings.TrimSpace(creds.PtKey) == "" {
		return nil, nil, newUpstreamModelSyncConfigError("No JoyCode ptKey credential is available", nil)
	}
	baseURL := account.GetJoycodeBaseURL()
	if strings.TrimSpace(baseURL) == "" {
		return nil, nil, newUpstreamModelSyncConfigError("JoyCode base URL is not configured", nil)
	}
	validatedBase, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return nil, nil, newUpstreamModelSyncConfigError("Invalid JoyCode base URL", err)
	}
	targetURL, err := joycodeGatewayURL(validatedBase, joycodeFunctionModelList, time.Now())
	if err != nil {
		return nil, nil, newUpstreamModelSyncConfigError("Failed to sign JoyCode model list request", err)
	}
	proxyURL := upstreamModelsProxyURL(account)

	bodyBytes, marshalErr := json.Marshal(joycodeModelListBody(creds))
	if marshalErr != nil {
		return nil, nil, newUpstreamModelSyncInternalError("Failed to build JoyCode model list request", marshalErr)
	}
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if reqErr != nil {
		return nil, nil, newUpstreamModelSyncInternalError("Failed to build JoyCode model list request", reqErr)
	}
	req = req.WithContext(WithHTTPUpstreamProfile(req.Context(), HTTPUpstreamProfileOpenAI))
	applyJoycodeChatHeaders(req, creds)
	// 目录接口返回 JSON，不是 SSE：沿用聊天域头族但必须改 Accept。
	req.Header.Set("Accept", "application/json")

	resp, doErr := s.doUpstreamModelsRequest(req, proxyURL, account)
	if doErr != nil {
		return nil, nil, newUpstreamModelSyncUpstreamError("Failed to request JoyCode model list", doErr)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, resolveModelsListReadLimit(s.cfg)+1))
	if readErr != nil {
		return nil, nil, newUpstreamModelSyncUpstreamError("Failed to read JoyCode model list", readErr)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, nil, &UpstreamModelSyncError{
			Kind:       UpstreamModelSyncErrorUpstream,
			Message:    fmt.Sprintf("JoyCode model list returned HTTP %d: %s", resp.StatusCode, joycodeTruncateForError(string(respBody))),
			StatusCode: resp.StatusCode,
			Err:        fmt.Errorf("joycode model list returned HTTP %d", resp.StatusCode),
		}
	}

	modelIDs, metadata, parseErr := parseJoycodeModelCatalog(respBody)
	if parseErr != nil {
		return nil, nil, newUpstreamModelSyncUpstreamError("JoyCode model list response was not usable", parseErr)
	}
	if len(modelIDs) == 0 {
		return nil, nil, newUpstreamModelSyncUpstreamError("JoyCode returned no schedulable models", nil)
	}
	return modelIDs, metadata, nil
}

// joycodeModelListBody 目录请求体：公共字段族与聊天侧一致（上游按同一客户端画像校验）。
func joycodeModelListBody(creds JoycodeCredentials) map[string]any {
	tenant := creds.Tenant
	if tenant == "" {
		tenant = "JOYCODE"
	}
	body := map[string]any{
		"tenant":        tenant,
		"orgFullName":   "",
		"client":        "JoyCode",
		"clientVersion": creds.ClientVersion,
		"language":      "UNKNOWN",
	}
	if userID := strings.TrimSpace(creds.UserID); userID != "" {
		body["userId"] = userID
	}
	return body
}
