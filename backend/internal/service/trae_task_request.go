package service

// trae_task_request.go Trae「个人任务接口」（create_agent_task）出站构造：
// 请求体拼装 + AES-GCM 加密封装 + 专属头族。
//
// 【为什么需要这条通道】Trae 上游对免费档账号的聊天端点（llm_utils_chat）有每日
// 请求数上限（4011/4021 access_rejected [U002]，官方 docs.trae.ai/ide/error-codes
// 口径「次日再试」）。参考实现 YuapXc/work2api（internal/trae/task_*.go，2026-12-23
// HEAD 实测在维）证实：**个人任务接口是独立额度池**——聊天端点被 4011 拒绝后改用
// create_agent_task 仍可继续服务，成功后 1 小时内优先走任务接口。
//
// 【协议要点（对齐 work2api task_request.go，源自 magpie-community/plugins，MIT）】
//   - 端点：https://api5-normal.mchost.guru/api/agent/v3/create_agent_task（固定，
//     不随账号 base_url——那是中转覆盖，任务接口无对应中转约定）；
//   - 请求体是 **AES-256-GCM 封套**：明文 JSON 用「固定 key 前 8 字节 XOR 随机 pin」
//     派生的会话密钥加密，AAD 为 X-Requested-At 的 unix 秒；密文 = base64(nonce||ct)
//     整段作为请求体，pin 以 hex 放在 X-Request-Pin 头，时间戳放 X-Requested-At；
//   - 响应是 SSE，事件名与聊天通道同族（output/thought/message/tool_call/
//     token_usage/turn_completion/done/error），可复用 trae_sse.go 归一层；
//   - 工具经 mcp_tool_list 以 server_name="client" 下发，prompt 内声明「只能调这些
//     名字、必须经 run_mcp」——上游 agent 会照做（work2api 实测形态）；
//   - 仅 CN 个人账号适用（work2api 同口径：国际版/企业控制台账号不回落）。
//
// 【与聊天通道的关系】只在聊天通道被 4011/4021 拒绝（或账号已被标记持续限流）时
// 启用，见 trae_task_fallback.go 的调度决策；本文件只负责「怎么发」。

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

const (
	// traeTaskURL 个人任务接口（独立额度池，见文件头）。
	traeTaskURL = "https://api5-normal.mchost.guru/api/agent/v3/create_agent_task"
	// traeTaskIDEVersion 任务接口的客户端版本画像：work2api 实测值（TraeCode 通道，
	// 与聊天通道的 ide_version 是两套画像，刻意不同）。
	traeTaskIDEVersion     = "3.4.38"
	traeTaskIDEVersionCode = "20261124"
	// traeTaskSealKey 封套固定密钥（协议常量，随参考实现分发；非用户凭据）。
	traeTaskSealKey = "6195f24ca4d430f8a4833de7db8dac37d148a084e7464a351ffa68585c16b955"
)

// ── 对话重组 ─────────────────────────────────────────────────────────────────

// traeTaskPrompt 把入站 CC 报文重组为任务通道的单段 prompt + system 指令。
// 多轮消息按 work2api 的形态线性展开（User:/Assistant:/Tool result:），图片等
// 非文本内容以占位文本替代（任务通道不支持多模态，见文件头）。
func traeTaskPrompt(ccBody []byte) (prompt, system string, err error) {
	var parsed struct {
		Messages []map[string]any `json:"messages"`
	}
	if err = json.Unmarshal(ccBody, &parsed); err != nil {
		return "", "", err
	}
	var blocks []string
	var sys []string
	for _, msg := range parsed.Messages {
		role := strings.ToLower(strings.TrimSpace(traeMessageStringField(msg, "role")))
		text := traeTaskContentText(msg["content"])
		switch role {
		case "system", "developer":
			if text != "" {
				sys = append(sys, text)
			}
		case "assistant":
			buf := &strings.Builder{}
			buf.WriteString("Assistant:")
			if text != "" {
				buf.WriteString(" " + text)
			}
			if calls, ok := msg["tool_calls"].([]any); ok {
				for _, raw := range calls {
					call, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					id := traeMessageStringField(call, "id")
					name := ""
					args := ""
					if fn, ok := call["function"].(map[string]any); ok {
						name = traeMessageStringField(fn, "name")
						args = traeMessageStringField(fn, "arguments")
					}
					fmt.Fprintf(buf, "\n[Assistant called tool %s (call_id=%s) with arguments: %s]", name, id, args)
				}
			}
			blocks = append(blocks, buf.String())
		case "tool", "function":
			id := traeMessageStringField(msg, "tool_call_id")
			name := traeMessageStringField(msg, "name")
			if name != "" {
				name = ", name=" + name
			}
			blocks = append(blocks, "Tool result (call_id="+id+name+"):\n"+text)
		case "user", "":
			if text != "" {
				blocks = append(blocks, "User: "+text)
			}
		default:
			if text != "" {
				blocks = append(blocks, role+": "+text)
			}
		}
	}
	if len(blocks) == 0 {
		return "", "", fmt.Errorf("trae task: no user input in request messages")
	}
	return strings.Join(blocks, "\n\n"), strings.Join(sys, "\n\n"), nil
}

// traeTaskContentText 取消息 content 的文本形态：字符串原样；多模态数组里 image
// 类部件以占位文本替代（任务通道无多模态），text 部件拼接。
func traeTaskContentText(content any) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			part, ok := item.(map[string]any)
			if !ok {
				continue
			}
			switch kind := traeMessageStringField(part, "type"); kind {
			case "text":
				if text := traeMessageStringField(part, "text"); text != "" {
					parts = append(parts, text)
				}
			case "image_url", "input_audio", "file":
				parts = append(parts, "[non-text content omitted in task channel]")
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

// ── 工具下发 ─────────────────────────────────────────────────────────────────

// traeTaskTool 任务通道的一个客户端工具（mcp_tool_list 条目 + prompt 声明名）。
type traeTaskTool struct {
	Name        string
	Description string
	Schema      string // JSON schema 字符串（缺省空对象）
}

// traeTaskTools 从入站 CC 报文提取工具定义。
// 与聊天通道同源口径：tools[].function.name 为键，parameters 保留原始形态
// （字符串或对象都收，统一转字符串——上游 input_schema 要字符串）。
// tool_choice="none" 时返回空（与聊天通道「工具在手却禁用=参数冲突」的归一
// 同口径，任务通道直接不下发工具）。
func traeTaskTools(ccBody []byte) []traeTaskTool {
	choice := strings.ToLower(strings.TrimSpace(gjson.GetBytes(ccBody, "tool_choice").String()))
	if choice == "none" {
		return nil
	}
	if !traeRequestDeclaresTools(ccBody) {
		return nil
	}
	var payload struct {
		Tools []struct {
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(ccBody, &payload); err != nil {
		return nil
	}
	seen := map[string]bool{}
	var tools []traeTaskTool
	for _, item := range payload.Tools {
		name := strings.TrimSpace(item.Function.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		schema := strings.TrimSpace(string(item.Function.Parameters))
		if schema == "" || schema == "null" {
			schema = `{"type":"object","properties":{}}`
		}
		tools = append(tools, traeTaskTool{Name: name, Description: item.Function.Description, Schema: schema})
	}
	return tools
}

// traeTaskPromptWithTools 在 prompt 末尾追加工具声明段（work2api 同款文案口径：
// 只允许调这些名字、必须经 run_mcp，server_name="client"）。
func traeTaskPromptWithTools(prompt string, tools []traeTaskTool) string {
	if len(tools) == 0 {
		return prompt
	}
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return prompt + "\n\nAvailable tools: " + strings.Join(names, ", ") +
		".\nOnly these can be run in this conversation. Call one through run_mcp, with server_name \"client\" and tool_name exactly as written here. A call to any other name fails, even if an earlier turn made one."
}

// ── 请求构造与封套 ────────────────────────────────────────────────────────────

// traeTaskRequest 构造一次任务接口出站请求：明文报文 → AES-GCM 封套 → 专属头族。
// 返回的 resp.Body 消费方须按 SSE 流读取（复用 trae_sse.go 归一层）。
func traeTaskRequest(creds TraeCredentials, account *Account, ccBody []byte) (*http.Request, error) {
	prompt, system, err := traeTaskPrompt(ccBody)
	if err != nil {
		return nil, err
	}
	tools := traeTaskTools(ccBody)
	prompt = traeTaskPromptWithTools(prompt, tools)
	model := strings.TrimSpace(traeRequestedModel(ccBody))

	deviceID, machineID := traeResolveDeviceIdentity(creds, account)
	token := traeTokenValue(creds.AccessToken)
	now := time.Now()
	at := fmt.Sprint(now.Unix())

	body, err := json.Marshal(traeTaskBody(creds, account, model, prompt, system, tools, deviceID, now))
	if err != nil {
		return nil, err
	}
	pin := make([]byte, 8)
	if _, err := rand.Read(pin); err != nil {
		return nil, err
	}
	sealed, err := traeTaskSeal(body, pin, at)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, traeTaskURL, bytes.NewReader(sealed))
	if err != nil {
		return nil, err
	}
	ideVersion := traeTaskIDEVersion
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "TraeClient/TTNet")
	if token != "" {
		req.Header.Set("Authorization", traeJWTAuthScheme+" "+token)
		req.Header.Set("X-Cloudide-Token", token)
		req.Header.Set("X-Ide-Token", token)
	}
	if uid := strings.TrimSpace(creds.UID); uid != "" {
		req.Header.Set("X-Uid", uid)
	}
	req.Header.Set("X-App-Id", traeAppID)
	req.Header.Set("App-Version", traeTaskIDEVersion)
	req.Header.Set("X-App-Version", traeTaskIDEVersion)
	req.Header.Set("X-Ide-Version", ideVersion)
	req.Header.Set("X-Ide-Version-Code", traeTaskIDEVersionCode)
	req.Header.Set("X-App-Version-Code", traeTaskIDEVersionCode)
	req.Header.Set("X-Ide-Version-Type", defaultTraeIDEVersionType)
	req.Header.Set("X-Plugin-Channel", "stable_cn")
	req.Header.Set("Package-Type", "stable_cn")
	req.Header.Set("X-Device-Id", deviceID)
	req.Header.Set("X-Machine-Id", machineID)
	req.Header.Set("X-Device-Type", traeEffective(creds.DeviceType, defaultTraeDeviceType))
	req.Header.Set("X-Device-Cpu", defaultTraeDeviceCPU)
	req.Header.Set("X-OS-Version", traeEffective(creds.OSVersion, defaultTraeOSVersion))
	req.Header.Set("X-Device-Brand", traeEffective(creds.DeviceBrand, defaultTraeDeviceBrand))
	req.Header.Set("Request-Traffic-Type", defaultTraeRequestTraffic)
	req.Header.Set("X-User-Region", "CN")
	req.Header.Set("X-Harness", "1")
	req.Header.Set("X-Bridge-Transport", "aha")
	req.Header.Set("X-Agent-Host-Type", "0")
	req.Header.Set("X-Lgw-Req-Sdk-Type", "3")
	trace := traeRandomHex(16)
	req.Header.Set("X-Custom-Trace-Id", trace)
	req.Header.Set("Traceparent", "00-"+trace+"-"+traeRandomHex(8)+"-01")
	req.Header.Set("X-Request-Pin", hex.EncodeToString(pin))
	req.Header.Set("X-Requested-At", at)
	req.Header.Set("X-Requested-At-Ms", fmt.Sprint(now.UnixMilli()))
	return req, nil
}

// traeTaskBody 任务接口明文报文（字段形态对齐 work2api taskRequest body，
// 键序稳定化无要求——上游按 JSON 解析）。
func traeTaskBody(creds TraeCredentials, account *Account, model, prompt, system string, tools []traeTaskTool, deviceID string, now time.Time) map[string]any {
	conversation := ""
	if account != nil {
		// 任务通道的会话锚点固定为 "task"：与聊天通道会话隔离（不同端点本就不同池，
		// 锚点分开避免上游侧会话记录串扰），同一账号恒定。
		conversation = traeStableConversationID(account.ID, "task")
	}
	variables := map[string]any{
		"agent_name": "Agent", "agent_type": traeCatalogFunction, "is_solo_mode": true, "is_in_chat_mode": false,
		"finish_tool_name": "finish", "response_can_be_text": true, "native_function_call": true,
		"powered_by": model, "date": now.Format("2006-01-02"), "user_timezone": "Asia/Shanghai",
		"system_type": "Windows", "locale": "zh-cn", "language_settings": "zh-cn",
		"os_version": traeEffective(creds.OSVersion, defaultTraeOSVersion),
		"brand":      "Trae", "unique_user_id": deviceID, "raw_input": prompt, "input": prompt,
		"init_env_enabled": "true", "sandbox_mode_enabled": "true", "enable_todo_list": true,
	}
	if system != "" {
		variables["custom_agent_prompt"] = system
	}
	mcpList := []any{}
	mcpNames := map[string][]string{}
	if len(tools) > 0 {
		entries := make([]any, 0, len(tools))
		for _, tool := range tools {
			entries = append(entries, map[string]string{
				"name": tool.Name, "full_label": "client_" + tool.Name,
				"description": tool.Description, "input_schema": tool.Schema,
			})
		}
		mcpList = append(mcpList, map[string]any{"server_name": "client", "defer_loading_server_name": "client", "tools": entries})
		mcpNames["client"] = append(mcpNames["client"], func() []string {
			names := make([]string, 0, len(tools))
			for _, tool := range tools {
				names = append(names, tool.Name)
			}
			return names
		}()...)
	}
	rawRules := []any{}
	if system != "" {
		rawRules = append(rawRules, map[string]string{"file_path": "SYSTEM_INSTRUCTIONS.md", "content": system, "rule_type": "always_apply"})
	}
	query, _ := json.Marshal([]any{map[string]any{"type": "text", "data": map[string]string{"content": prompt}}})
	body := map[string]any{
		"is_custom_model": false, "provider": "",
		"conversation_id": conversation, "session_id": traeRandomHex(12),
		"user_id": strings.TrimSpace(creds.UID), "device_id": deviceID,
		"ide_version": traeTaskIDEVersion, "plugin_channel": "stable_cn",
		"agent_type": traeCatalogFunction, "function": traeCatalogFunction,
		"config_name": model, "model_name": model, "config_source": 1, "agent_version": "v3",
		"mode_type": 2, "is_solo_mode": true, "session_type": "side_chat", "permission_profile_id": "auto_approval",
		"extra":                              map[string]string{"auth_token": traeTokenValue(creds.AccessToken), "user_scope": "marscode"},
		"query":                              string(query),
		"user_input":                         map[string]any{"id": traeRandomHex(12), "messages": []any{map[string]string{"type": "text", "text_content": prompt}}, "query": string(query)},
		"history_id_list":                    []any{},
		"available_tool_list":                []any{},
		"mcp_tool_list":                      mcpList,
		"mcp_tool_name":                      mcpNames,
		"render_context":                     map[string]any{"variables": variables, "references": map[string]any{}},
		"request_seq":                        1,
		"custom_agent_list":                  []any{},
		"custom_subagent_info":               map[string]any{},
		"extra_config":                       map[string]any{"disable_parallel_agent": true, "enable_todo_list": true, "hooks_configured": false},
		"skill_list":                         []any{},
		"skill_list_changed":                 false,
		"access_type":                        0,
		"is_remote_req":                      false,
		"enable_decouple_model_extra_config": true,
		"history_message_limit":              600,
		"raw_rules":                          rawRules,
	}
	return body
}

// traeTaskSessionKey 由固定密钥与随机 pin 派生会话密钥：固定 key 前 8 字节 XOR pin。
// 封套加解密共用（生产侧 seal 与测试侧 round-trip 校验同一派生路径）。
func traeTaskSessionKey(pin []byte) []byte {
	base, err := hex.DecodeString(traeTaskSealKey)
	if err != nil {
		// 协议常量不可能解码失败；真失败时退化为全零 key 让调用方在 AES 构造处报错。
		base = make([]byte, 32)
	}
	key := make([]byte, len(base))
	copy(key, base)
	for i, v := range pin {
		key[i] ^= v
	}
	return key
}

// traeTaskSeal 封套：固定 key 前 8 字节 XOR pin 派生会话密钥，AES-256-GCM 加密
// （AAD = at），产物 = base64(nonce||密文) 整段。与参考实现 sealTask 逐字节同构
// （nonce 12 字节恰好对齐 base64 块边界，拼接后整段编码——解码方按前 16 字符切
// nonce，与 work2api 注释一致）。
//
// 【与 work2api 的一处刻意差异】work2api 原地复用 plain 的底层数组做密文缓冲
// （Seal(plain[:0], ...)）；本仓 plain 由 json.Marshal 新分配、无共享，直接传 nil
// 让 GCM 自行分配，避免「原地写」这种容易被误改出共享别名 bug 的写法。
func traeTaskSeal(plain, pin []byte, at string) ([]byte, error) {
	block, err := aes.NewCipher(traeTaskSessionKey(pin))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nil, nonce, plain, []byte(at))
	out := make([]byte, 0, len(nonce)+len(ciphertext))
	out = append(out, nonce...)
	out = append(out, ciphertext...)
	encoded := make([]byte, base64.StdEncoding.EncodedLen(len(out)))
	base64.StdEncoding.Encode(encoded, out)
	return encoded, nil
}

// traeRandomHex 返回 n 字节随机数的 hex（失败回落时间派生——本值只做请求关联 id，
// 无安全语义，但不发空头）。
func traeRandomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		sum := sha256.Sum256([]byte(fmt.Sprintf("trae-task-rand:%d", time.Now().UnixNano())))
		if n <= len(sum) {
			buf = sum[:n]
		}
	}
	return hex.EncodeToString(buf)
}
