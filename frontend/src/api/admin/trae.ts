/**
 * Admin Trae API endpoints
 * Handles Trae IDE proxy (字节 Trae) credit queries and daily check-ins for administrators.
 *
 * 探测口径：所有上游探测失败都以 HTTP 200 + success:false + error 返回（与 workbuddy 一致），
 * 调用方必须以 body.success 判成败，不能依赖 HTTP 状态码。
 */

import { apiClient, LONG_RUNNING_ACTION_TIMEOUT_MS } from '../client'

/** Trae 双域：国内 cn / 国际 global。 */
export type TraeRealm = 'cn' | 'global'

/** 权益包明细（对应后端 TraeCreditsPackage）。 */
export interface TraeCreditsPackage {
  entitlement_id?: string
  kind?: 'checkin' | 'plan' | 'other'
  /** 注意：Trae 积分为浮点数（与 WorkBuddy 的整数积分不同）。 */
  limit: number
  used: number
  remain: number
  expire_at?: number
  expired?: boolean
}

/** 积分查询结果（对应后端 TraeCreditsResult）。 */
export interface TraeCreditsResult {
  success: boolean
  realm: TraeRealm | string
  /** 上游 status 接口口径的当前总积分。 */
  credits: number
  /** 未过期权益包聚合剩余。 */
  remain: number
  used: number
  size: number
  packs: number
  /** 签到入口是否可用。 */
  checkable: boolean
  /** 今日是否已签到（上游权威读数）。 */
  checked_in: boolean
  packages?: TraeCreditsPackage[]
  fetched_at: number
  today_checkin_status?: 'ok' | 'already' | 'fail' | 'skipped'
  /** access token 到期时刻（epoch 秒，缺省=未知）：列表页告警读数。 */
  token_expires_at?: number
  /** refresh token 到期时刻（epoch 秒）：过期后无法自动续期，必须重登。 */
  refresh_expires_at?: number
  error?: string
}

/** 签到后刷新的权威余额快照（对应后端 TraeCreditsSnapshot，字段可能缺省）。 */
export interface TraeCreditsSnapshot {
  credits?: number
  remain?: number
  used?: number
  size?: number
  packs?: number
  packages?: TraeCreditsPackage[]
  fetched_at?: number
  realm?: string
  checkable?: boolean
  checked_in?: boolean
  token_expires_at?: number
  refresh_expires_at?: number
}

/** 签到结果（对应后端 TraeCheckinResult）。 */
export interface TraeCheckinResult {
  success: boolean
  status: 'ok' | 'already' | 'fail' | 'skipped'
  detail?: string
  /**
   * status 口径的当前总积分，即官方「每日签到奖励额」，**不是账户余额**。
   * 余额必须取 credits_snapshot.remain：把本字段写进 remain 会把几千的
   * 权益包余额覆盖成奖励额（如 100）。
   */
  credits: number
  has_credits?: boolean
  /** 签到成功后刷新的权威余额快照；缺省=刷新未成功，需回落重新查询。 */
  credits_snapshot?: TraeCreditsSnapshot
  realm?: string
  checked_at: number
}

/** 换票请求（refresh_token → 新 access_token / refresh_token）。 */
export interface TraeExchangeTokenRequest {
  realm: TraeRealm | string
  refresh_token: string
  client_id?: string
  proxy_id?: number
}

/** 换票结果（对应后端 TraeExchangeResult；refresh_token 为轮换后的新值）。 */
export interface TraeExchangeResult {
  success: boolean
  realm: string
  access_token?: string
  refresh_token?: string
  expires_at?: number
  refresh_expires_at?: number
  uid?: string
  nickname?: string
  base_url?: string
  billing_base_url?: string
  oauth_base_url?: string
  credentials?: Record<string, unknown>
  error?: string
}

/**
 * 浏览器登录会话（auth-url 响应）。回调回收有两条路（对齐 JoyCode 免粘贴范式）：
 *  A. 自动回调（callback_port>0）：授权 URL 的 auth_callback_url 指向部署侧从端口池
 *     39200-39299 启动的临时监听；浏览器回跳 http://127.0.0.1:<port>/authorize?...
 *     经 docker 127.0.0.1 端口映射进容器被截获换票，前端轮询 poll 拿凭据自动回填。
 *  B. 粘贴兜底（needs_paste 恒为 true）：Trae 授权页把回调限定为 127.0.0.1（上游前端
 *     正则硬校验）——从另一台机器访问管理台时回跳落在浏览器本机，服务端收不到，
 *     用户把地址栏整串复制回来（submit）即可，粘贴路径照常可用。
 */
export interface TraeAuthUrlResult {
  login_id: string
  login_url: string
  /** 回调地址前缀（形如 http://127.0.0.1:xxxx/authorize），用于粘贴框 placeholder 提示。 */
  callback_url_prefix: string
  /** 会话到期时刻（epoch 秒），驱动前端倒计时。 */
  expires_at: number
  /**
   * 本次登录使用的设备标识。上游对每账号的设备数有硬上限（官方文案：每个账号最多
   * 可在 3 台设备上保持登录状态，错误码 20401），所以「同一流程内重试」必须把它
   * 传回去复用，不能每重试一次就换一个新设备号。
   */
  device_id?: string
  machine_id?: string
  needs_paste: boolean
  /** >0 表示自动回调监听已就绪：前端据此走「轮询等凭据自动回填」；0 = 只能粘贴兜底。 */
  callback_port?: number
}

/** poll / submit 的返回（poll 在 pending 阶段只有 status，credentials 缺省）。 */
export interface TraeLoginSubmitResult {
  status: 'completed' | 'pending'
  credentials?: Record<string, string>
  account_name?: string
}

/** 发起浏览器登录（生成授权链接与会话）。 */
export async function startTraeOAuthLogin(payload: {
  realm: TraeRealm
  client_id?: string
  proxy_id?: number
  /** 复用的设备号（8~24 位纯数字）；缺省时后端新生成。见 TraeAuthUrlResult.device_id。 */
  device_id?: string
  /** 复用的机器码（UUID 或 32hex 形态均可）。 */
  machine_id?: string
}): Promise<TraeAuthUrlResult> {
  const { data } = await apiClient.post<TraeAuthUrlResult>('/admin/trae/oauth/auth-url', payload)
  return data
}

/**
 * 提交用户粘贴回来的回调地址，由后端换票并回填凭据。
 * 错误码语义：400 TRAE_LOGIN_CALLBACK_INVALID / TRAE_LOGIN_TRACE_MISMATCH /
 * TRAE_LOGIN_NO_CODE / TRAE_LOGIN_CALLBACK_ERROR（链接贴错、不完整或被上游拒绝）、
 * 410 TRAE_LOGIN_EXPIRED（会话过期，需重新发起）、404 TRAE_LOGIN_NOT_FOUND（会话
 * 不存在：服务重启或已被消费）、502 TRAE_LOGIN_GUIDANCE_FAILED /
 * TRAE_LOGIN_EXCHANGE_FAILED（上游故障）。
 */
export async function submitTraeOAuthCallback(payload: {
  login_id: string
  callback_url: string
}): Promise<TraeLoginSubmitResult> {
  const { data } = await apiClient.post<TraeLoginSubmitResult>('/admin/trae/oauth/submit', payload)
  return data
}

/**
 * 轮询自动回调结果（前端每 ~2.5s 调一次）：status=completed 时一次性返回凭据；
 * pending 表示用户尚未完成浏览器登录；404/410 表示会话已结束（调用方应停轮询）。
 */
export async function pollTraeOAuthLogin(payload: {
  login_id: string
}): Promise<TraeLoginSubmitResult> {
  const { data } = await apiClient.post<TraeLoginSubmitResult>('/admin/trae/oauth/poll', payload)
  return data
}

/** 放弃登录会话（关弹窗/切平台时调用，失败可静默忽略）。 */
export async function cancelTraeOAuthLogin(loginId: string): Promise<void> {
  await apiClient.post('/admin/trae/oauth/cancel', { login_id: loginId })
}

/** 查询账号剩余积分（后端同时落 extra 快照，列表页下次加载可直接渲染）。 */
export async function queryTraeCredits(id: number): Promise<TraeCreditsResult> {
  const { data } = await apiClient.get<TraeCreditsResult>(
    `/admin/trae/accounts/${id}/credits`
  )
  return data
}

/** 手动签到（幂等：今天已签到返回 status=already，仍是成功语义）。 */
export async function checkinTraeAccount(id: number): Promise<TraeCheckinResult> {
  // 后端签到编排撞 9074 限流会等 60s 重试（总上限 420s），全局 30s 超时会在
  // 限流时必然本地 abort 并误报网络错误，故单独放宽到长耗时上限。
  const { data } = await apiClient.post<TraeCheckinResult>(
    `/admin/trae/accounts/${id}/checkin`,
    undefined,
    { timeout: LONG_RUNNING_ACTION_TIMEOUT_MS }
  )
  return data
}

/** 用 refresh_token 换取新的 access_token / refresh_token（后者必须覆盖旧值）。 */
export async function exchangeTraeToken(
  payload: TraeExchangeTokenRequest
): Promise<TraeExchangeResult> {
  const { data } = await apiClient.post<TraeExchangeResult>(
    '/admin/trae/oauth/exchange-token',
    payload
  )
  return data
}

export default {
  queryTraeCredits,
  checkinTraeAccount,
  exchangeTraeToken,
  startTraeOAuthLogin,
  submitTraeOAuthCallback,
  pollTraeOAuthLogin,
  cancelTraeOAuthLogin,
}
