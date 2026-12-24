/**
 * Admin JoyCode (京东 AI 编程助手) API endpoints.
 *
 * 浏览器授权登录（对齐 WorkBuddy 半自动体验）：发起登录后服务端生成 authKey 并
 * 启动临时回调监听（端口池 39200-39299，部署侧按 127.0.0.1 端口映射到容器）；
 * 用户在浏览器完成京东登录后，门户 302 到 http://127.0.0.1:<port>/?pt_key=...
 * 被服务端截获校验，前端轮询 poll 拿到凭据自动回填（免粘贴）。
 * 粘贴回调（submit）作为兜底保留，任意部署位置都可用。
 */

import { apiClient } from '../client'

/** 发起登录：返回官方登录地址与会话信息（callback_port>0 表示自动回调已就绪）。 */
export interface JoycodeAuthUrlResult {
  login_id: string
  login_url: string
  login_type?: string
  tenant?: string
  /** 会话过期时刻（epoch 秒）。 */
  expires_at?: number
  needs_paste?: boolean
  /** 自动回调端口（>0 表示服务端已启动临时监听，前端可轮询等凭据自动回填）。 */
  callback_port?: number
  /** 本次会话的回跳校验密钥（仅用于排查，前端不消费）。 */
  auth_key?: string
}

/** 提交回调/轮询的成功结果：credentials 键名与后端 NormalizeJoycodeCredentials 规范一致。 */
export interface JoycodeLoginSubmitResult {
  status: 'completed' | 'pending'
  credentials?: Record<string, string>
}

/** 发起一次浏览器授权登录（后端登记会话并返回官方登录地址）。 */
export async function startJoycodeOAuthLogin(): Promise<JoycodeAuthUrlResult> {
  const { data } = await apiClient.post<JoycodeAuthUrlResult>('/admin/joycode/oauth/auth-url', {})
  return data
}

/** 提交用户粘贴回来的回调 URL，由后端校验并回传凭据（兜底路径）。 */
export async function submitJoycodeOAuthCallback(payload: {
  login_id: string
  callback_url: string
}): Promise<JoycodeLoginSubmitResult> {
  const { data } = await apiClient.post<JoycodeLoginSubmitResult>('/admin/joycode/oauth/submit', payload)
  return data
}

/** 轮询一次登录结果：自动回调收齐后返回 completed + 凭据；未完成时 status=pending。 */
export async function pollJoycodeOAuthLogin(payload: {
  login_id: string
}): Promise<JoycodeLoginSubmitResult> {
  const { data } = await apiClient.post<JoycodeLoginSubmitResult>('/admin/joycode/oauth/poll', payload)
  return data
}

/** 放弃登录会话（关弹窗/切平台时调用，失败可静默忽略）。 */
export async function cancelJoycodeOAuthLogin(loginId: string): Promise<void> {
  await apiClient.post('/admin/joycode/oauth/cancel', { login_id: loginId })
}

export default {
  startJoycodeOAuthLogin,
  submitJoycodeOAuthCallback,
  pollJoycodeOAuthLogin,
  cancelJoycodeOAuthLogin,
}