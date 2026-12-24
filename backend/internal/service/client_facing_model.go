package service

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// clientFacingChatModel 返回应当写进客户端响应体 `model` 字段的值。
//
// 网关对外是「一个模型入口」：调用方请求什么模型 ID，成功响应里就该回显什么
// 模型 ID。渠道映射、账号映射、平台内部代号（Qoder 的 qmodel_latest / qfmodel、
// Trae 的内部 config_name 等）只用于选号和请求上游，绝不能出现在对客户端的
// 响应里——下游站点会拿响应 model 与请求 model 比对，不一致即判「模型被替换」。
//
// 入口模型只从请求上下文取，优先级：
//  1. ctxkey.RequestedPublicModel：composite 分组下路由中间件会先把 body 的
//     model 改写成上游真实模型（routes/gateway.go compositeTargetPlatformMiddleware），
//     此时 ctxkey.Model 也随之变成上游模型，只有这里保留客户端书写的公开模型名。
//  2. ctxkey.Model：普通链路由 handler 在「渠道映射 ReplaceModelInBody 之前」
//     用 setOpsRequestContext 写入，值即入站 body 的 model。
//
// 两者都取不到时（内部调用、后台任务、单测、将来漏写上下文的新 handler）返回
// fallback，由调用方显式决定兜底语义：
//   - 字节透传出口（streamRawChatCompletions / bufferRawChatCompletions）传 ""，
//     表示「无法确定入口模型就不改写」，避免把渠道映射值或臆造值回显出去。
//   - 协议重建出口（responses/messages raw-CC 降级）传 originalModel，因为这类
//     响应必须携带 model 字段（构造函数在入参为空时会回落到上游自报模型，反而
//     泄漏 qmodel_latest 之类内部代号）；originalModel 是渠道映射后的模型 ID，
//     仅作最后兜底，不是入口模型。
//
// 注意：本函数刻意不回落到 ctxkey.ResolvedUpstreamModel / OpenAIForwardResult.UpstreamModel
// 等上游侧模型——那正是要对外隐藏的值。改写只作用于成功响应的客户端字节，
// observer/计费字段仍读取改写前的原始上游声明，口径不受影响。
func clientFacingChatModel(c *gin.Context, fallback string) string {
	if c != nil && c.Request != nil {
		ctx := c.Request.Context()
		if model, ok := RequestedPublicModelFromContext(ctx); ok {
			return model
		}
		if model, ok := ctx.Value(ctxkey.Model).(string); ok {
			if model = strings.TrimSpace(model); model != "" {
				return model
			}
		}
	}
	return strings.TrimSpace(fallback)
}

// rewriteClientFacingChatModelResponse 把非流式 CC JSON 响应里的 model 回写为
// 客户端入口模型。只在顶层 model / response.model 是字符串且确有变更时改写，
// 非法 JSON / 上游未声明模型时原样返回，避免动到错误响应或原生协议载荷。
//
// 与 replaceModelInSSELine / replaceModelInResponseBody 的区别：那两套是「仅当
// 上游声明恰好等于 mappedModel 时才替换成 originalModel」，用于纠正渠道映射的
// 回显；上游自报意外模型名（Qoder 恒报 auto / qmodel_latest、Trae 内部
// config_name）时精确匹配落空，内部代号会原样透传给客户端。本函数无条件把已
// 声明的 model 改成入口模型，正是为兜住这类场景。代价是客户端侧看不出上游的
// 模型漂移；审计/计费仍由 observer 读取改写前的原始字节，不受影响。
func rewriteClientFacingChatModelResponse(body []byte, clientModel string) []byte {
	clientModel = strings.TrimSpace(clientModel)
	if len(body) == 0 || clientModel == "" || !gjson.ValidBytes(body) {
		return body
	}
	changed := false
	updated := body
	if declared := gjson.GetBytes(body, "model"); declared.Type == gjson.String && declared.Str != clientModel {
		next, err := sjson.SetBytes(updated, "model", clientModel)
		if err == nil {
			updated = next
			changed = true
		}
	}
	// Responses 形状事件把模型放在 response.model；CC 直转出口也可能收到这类帧。
	if declared := gjson.GetBytes(body, "response.model"); declared.Type == gjson.String && declared.Str != clientModel {
		next, err := sjson.SetBytes(updated, "response.model", clientModel)
		if err == nil {
			updated = next
			changed = true
		}
	}
	if !changed {
		return body
	}
	return updated
}

// rewriteClientFacingChatModelSSELine 把 CC SSE `data:` 行里的 model 回写为
// 客户端入口模型。仅处理合法的 CC chunk（`model` 为字符串）；非 data 行、
// `[DONE]`、错误帧、其它事件原样返回，保持帧前缀与空白不变（用
// len(line)-len(payload) 还原前缀，不像 replaceModelInSSELine 那样规范化成
// "data: "，从而不丢 \r / 制表符 / 无空格等原有格式）。
func rewriteClientFacingChatModelSSELine(line, clientModel string) string {
	payload, ok := extractOpenAISSEDataLine(line)
	if !ok {
		return line
	}
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" || trimmed == "[DONE]" {
		return line
	}
	rewrittenPayload := rewriteClientFacingChatModelResponse([]byte(payload), clientModel)
	if string(rewrittenPayload) == payload {
		return line
	}
	prefixLen := len(line) - len(payload)
	if prefixLen < 0 {
		return line
	}
	return line[:prefixLen] + string(rewrittenPayload)
}
