/**
 * Admin DevEco Code (华为开源鸿蒙 AI Agent) API endpoints.
 *
 * 浏览器授权登录（半自动·免粘贴）：发起登录后服务端生成 state 并启动临时回调监听
 * （端口池 39200-39299，部署侧按 127.0.0.1 端口映射到容器）；用户在华为账号页面
 * 完成登录后，门户 302 到 http://127.0.0.1:<port>/callback?tempToken=..&siteId=1&code=..
 * 被服务端截获校验并换票，前端轮询 poll 拿到凭据自动回填。粘贴回调（submit）作为
 * 兜底保留，任意部署位置都可用。
 */

import { apiClient } from '../client'

/** 发起登录：返回官方登录地址与会话信息（callback_port>0 表示自动回调已就绪）。 */
export interface DevEcoAuthUrlResult {
  login_id: string
  login_url: string
  expires_at?: number
  needs_paste?: boolean
  callback_port?: number
  state?: string
}

/** 提交回调/轮询的成功结果：凭据键名与后端 NormalizeDevEcoCredentials 规范一致。 */
export interface DevEcoLoginSubmitResult {
  status: 'completed' | 'pending'
  credentials?: Record<string, unknown>
}

/** 发起一次浏览器授权登录（后端登记会话并返回官方登录地址）。 */
export async function startDevEcoOAuthLogin(): Promise<DevEcoAuthUrlResult> {
  const { data } = await apiClient.post<DevEcoAuthUrlResult>('/admin/deveco/oauth/auth-url', {})
  return data
}

/** 提交用户粘贴回来的回调 URL，由后端校验并回传凭据（兜底路径）。 */
export async function submitDevEcoOAuthCallback(payload: {
  login_id: string
  callback_url: string
}): Promise<DevEcoLoginSubmitResult> {
  const { data } = await apiClient.post<DevEcoLoginSubmitResult>('/admin/deveco/oauth/submit', payload)
  return data
}

/** 轮询一次登录结果：自动回调收齐后返回 completed + 凭据；未完成时 status=pending。 */
export async function pollDevEcoOAuthLogin(payload: {
  login_id: string
}): Promise<DevEcoLoginSubmitResult> {
  const { data } = await apiClient.post<DevEcoLoginSubmitResult>('/admin/deveco/oauth/poll', payload)
  return data
}

/** 放弃登录会话（关弹窗/切平台时调用，失败可静默忽略）。 */
export async function cancelDevEcoOAuthLogin(loginId: string): Promise<void> {
  await apiClient.post('/admin/deveco/oauth/cancel', { login_id: loginId })
}

export default {
  startDevEcoOAuthLogin,
  submitDevEcoOAuthCallback,
  pollDevEcoOAuthLogin,
  cancelDevEcoOAuthLogin,
}
