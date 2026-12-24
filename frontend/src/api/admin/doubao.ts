/**
 * Admin 豆包工作 (Doubao Work) API endpoints.
 *
 * 扫码登录会话由后端持有：start → 每 1.5s 轮询 poll → confirmed 时回填 credentials；
 * 关闭/重试/卸载时必须 cancel，避免遗留会话。签到编排可能较慢（>= 420s），
 * 必须覆盖全局 30s 默认超时。
 */

import { apiClient, LONG_RUNNING_ACTION_TIMEOUT_MS } from '../client'

/** 扫码登录凭据（与后端 confirmed 响应中的 credentials 同构）。
 * web_id/tea_uuid 是字节 WebView 指纹；后端签到/额度接口会优先用扫码拿到的真实值，
 * 缺失时才按 uid 派生，因此必须原样透传，不能被前端丢弃。 */
export interface DoubaoCredentials {
  cookie: string
  sessionid: string
  uid: string
  web_id?: string
  tea_uuid?: string
  device_id?: string
}

/** 发起扫码登录会话。qrcode_base64 是裸 base64 PNG（不含 data: 前缀）。 */
export interface DoubaoQRStartResult {
  session_id: string
  qrcode_base64: string
  expires_in: number
}

export type DoubaoQRStatus = 'waiting_scan' | 'scanned' | 'confirmed' | 'expired' | 'error'

/** 轮询扫码登录状态；confirmed 时 credentials 必带。 */
export interface DoubaoQRPollResult {
  status: DoubaoQRStatus
  message?: string
  credentials?: DoubaoCredentials
}

/** 额度/签到状态查询结果（后端同时落 extra.doubao_credits 快照）。
 * 注意：上游探测失败是 HTTP 200 + success:false + error（与 trae/workbuddy 同口径），
 * 调用方必须先看 success，不能只看 HTTP 状态码。 */
export interface DoubaoCreditsResult {
  success: boolean
  error?: string
  total_amount: number
  checked_in_today: boolean
  continuous_days: number
  last_checkin_date?: string
  reward_amount?: number
  has_activity?: boolean
  /** 后端探测时间戳（Unix 秒，int64），不是 ISO 字符串。 */
  fetched_at?: number
  today_checkin_status?: 'ok' | 'already' | 'fail' | 'skipped'
}

/** 手动签到结果（幂等：今天已签到返回 already，仍是成功语义）。 */
export interface DoubaoCheckinResult {
  success?: boolean
  status: 'ok' | 'already' | 'fail' | 'skipped'
  claimed_amount?: number
  detail?: string
  continuous_days?: number
  total_amount?: number
  /** Unix 秒。 */
  checked_at?: number
}

/** 发起扫码登录，返回会话 ID 与二维码 PNG（裸 base64）。 */
export async function startDoubaoQRLogin(): Promise<DoubaoQRStartResult> {
  const { data } = await apiClient.post<DoubaoQRStartResult>('/admin/doubao/qr/start')
  return data
}

/** 轮询扫码状态（前端每 1.5s 一次，直到 confirmed / expired / error）。 */
export async function pollDoubaoQRLogin(sessionId: string): Promise<DoubaoQRPollResult> {
  const { data } = await apiClient.get<DoubaoQRPollResult>('/admin/doubao/qr/poll', {
    params: { session_id: sessionId }
  })
  return data
}

/** 放弃扫码会话（关弹窗/卸载/重试前调用，失败可静默忽略）。 */
export async function cancelDoubaoQRLogin(sessionId: string): Promise<void> {
  await apiClient.post('/admin/doubao/qr/cancel', { session_id: sessionId })
}

/** 查询账号额度与今日签到状态。 */
export async function queryDoubaoCredits(id: number): Promise<DoubaoCreditsResult> {
  const { data } = await apiClient.get<DoubaoCreditsResult>(`/admin/doubao/accounts/${id}/credits`)
  return data
}

/** 手动签到（后端编排可能等待较久，单独放宽到长耗时上限）。 */
export async function checkinDoubaoAccount(id: number): Promise<DoubaoCheckinResult> {
  const { data } = await apiClient.post<DoubaoCheckinResult>(
    `/admin/doubao/accounts/${id}/checkin`,
    undefined,
    { timeout: LONG_RUNNING_ACTION_TIMEOUT_MS }
  )
  return data
}

export default {
  startDoubaoQRLogin,
  pollDoubaoQRLogin,
  cancelDoubaoQRLogin,
  queryDoubaoCredits,
  checkinDoubaoAccount,
}
