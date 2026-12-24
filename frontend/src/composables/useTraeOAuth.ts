import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import type { TraeRealm } from '@/api/admin/trae'
import { extractApiErrorMessage, extractI18nErrorMessage } from '@/utils/apiError'

/**
 * 会话兜底有效期（毫秒）：后端未回 expires_at 时按 15 分钟计（与后端会话 TTL 同口径）。
 * Trae 浏览器登录会话比 Qoder 短得多——授权链接一次性，过期只能重新发起。
 */
export const TRAE_OAUTH_SESSION_TTL_MS = 15 * 60 * 1000
/** 倒计时刷新间隔（毫秒）：只用于渲染 mm:ss，不参与任何请求判定。 */
export const TRAE_OAUTH_COUNTDOWN_TICK_MS = 1000
/** 自动回调轮询间隔（毫秒）：对齐 JoyCode / WorkBuddy 轮询节奏。 */
export const TRAE_OAUTH_POLL_INTERVAL_MS = 2500

/** submitCallback 的成功结果：凭据（snake_case）+ 后端推导出的账号名。 */
export type TraeOAuthSubmitResult = {
  credentials: Record<string, string>
  accountName: string
}

/**
 * 可复用的登录设备标识（均为上游设备画像的一部分）。
 * 字段存在但值为空串 = 明确不沿用（后端会新生成）；缺字段 = 沿用当前会话回显值。
 */
export type TraeOAuthDeviceIdentity = {
  device_id?: string
  machine_id?: string
}

/**
 * Trae 真 OAuth 浏览器登录 composable（半自动·免粘贴，对齐 useJoycodeOAuth 体验）。
 *
 * 凭据回收有两条路：
 *  A. 自动回调（callbackPort>0 时）：发起登录后服务端从端口池 39200-39299 启动临时
 *     监听（部署侧按 127.0.0.1 端口映射到容器）；用户在浏览器完成 Trae 登录后，
 *     授权页 302 到 http://127.0.0.1:<port>/authorize?... 被服务端截获换票，
 *     本 composable 每 2.5s 轮询后端 poll 端点，拿到凭据自动回填（succeeded）。
 *  B. 粘贴兜底（needsPaste 恒为 true）：Trae 授权页把回调限定为 127.0.0.1（上游前端
 *     正则硬校验）——从另一台机器访问管理台时回跳落在浏览器本机，服务端收不到，
 *     用户把地址栏整串粘回 submit，任意部署位置都可用。
 *
 * 会话 15 分钟过期，用 expires_at 驱动倒计时；超时后提示重新发起并禁用提交。
 */
export function useTraeOAuth(
  onSucceeded?: (credentials: Record<string, string>, accountName: string) => void
) {
  const appStore = useAppStore()
  const { t } = useI18n()

  const loginUrl = ref('')
  const loginId = ref('')
  /** 自动回调端口（>0 表示服务端已启动临时监听，走轮询等凭据自动回填）。 */
  const callbackPort = ref(0)
  /** 是否已自动拿到凭据（组件据此隐藏粘贴兜底区）。 */
  const autoCompleted = ref(false)
  /**
   * 自动回调这条路是否已确认失败（回调换票被拒等）。为 true 时组件必须把
   * 粘贴兜底展开成可见——否则用户只剩一个永远转圈的加载态。
   */
  const autoFailed = ref(false)
  /**
   * 用户手动展开粘贴兜底（自动回调就绪时默认折叠，避免干扰主路径；
   * 远程访问管理台时授权页固定回跳浏览器本机 127.0.0.1，自动回调必然收不到，
   * 必须留一条手动出路）。
   */
  const manualFallbackOpen = ref(false)
  // 回调地址前缀（形如 http://127.0.0.1:xxxx/authorize）：粘贴框 placeholder 提示用。
  const callbackUrlPrefix = ref('')
  /**
   * 本次登录使用的设备标识（后端回显）。「重新发起」时把它传回去复用：
   * Trae 对每账号设备数有硬上限（官方文案「每个账号最多可在 3 台设备上保持登录
   * 状态」，错误码 20401），而每次 startLogin 默认会 mint 全新 device_id + 新密钥对
   * ——重试几次就把 3 个槽占完，之后该账号再也登不上（且无可用的服务端解绑端点）。
   */
  const deviceId = ref('')
  const machineId = ref('')
  // 用户粘回的浏览器地址栏整串（组件侧 v-model，410 时由本 composable 清空）。
  const pastedUrl = ref('')
  const realm = ref<TraeRealm>('cn')
  const loading = ref(false)
  const submitting = ref(false)
  const error = ref('')

  // 会话到期时刻（epoch 毫秒）与倒计时读数；定时器仅驱动倒计时渲染。
  const expiresAtMs = ref(0)
  const remainingMs = ref(0)
  let countdownTimer: ReturnType<typeof setInterval> | null = null
  let pollTimer: ReturnType<typeof setInterval> | null = null

  const clearCountdown = () => {
    if (countdownTimer !== null) {
      clearInterval(countdownTimer)
      countdownTimer = null
    }
  }

  const clearPolling = () => {
    if (pollTimer !== null) {
      clearInterval(pollTimer)
      pollTimer = null
    }
  }

  /** 轮询后端：自动回调收齐后拿凭据（一次性消费）。 */
  const startPolling = () => {
    clearPolling()
    if (!loginId.value || callbackPort.value <= 0) return
    pollTimer = setInterval(async () => {
      // 会话已结束/过期/已自动完成 → 停轮询。
      if (!loginId.value || remainingMs.value <= 0 || autoCompleted.value) {
        clearPolling()
        return
      }
      try {
        const response = await adminAPI.trae.pollTraeOAuthLogin({
          login_id: loginId.value,
        })
        if (response.status === 'completed' && response.credentials) {
          clearPolling()
          clearCountdown()
          autoCompleted.value = true
          const credentials = response.credentials
          // 换票得到的设备号才是与上游 token 真正绑定的值，同步下来供「重新登录」复用。
          if (credentials.device_id) deviceId.value = String(credentials.device_id)
          if (credentials.machine_id) machineId.value = String(credentials.machine_id)
          // 成功后会话作废：清空 login_id / 粘贴框，避免多余 cancel 与重复提交。
          loginId.value = ''
          remainingMs.value = 0
          pastedUrl.value = ''
          if (onSucceeded) onSucceeded(credentials, response.account_name || '')
        }
        // status=pending：用户尚未在浏览器完成登录，继续等。
      } catch (err: any) {
        // 会话不存在/已过期（404/410）→ 停轮询（错误信息走既有 error 展示）。
        const status = Number((err as { status?: number })?.status)
        const reason = (err as { reason?: string })?.reason
        const sessionGone =
          status === 410 ||
          status === 404 ||
          reason === 'TRAE_LOGIN_EXPIRED' ||
          reason === 'TRAE_LOGIN_NOT_FOUND'
        if (sessionGone) {
          clearPolling()
          clearCountdown()
          remainingMs.value = 0
          error.value = extractApiErrorMessage(err, t('admin.accounts.trae.oauth.expired'))
          return
        }
        // 回调换票失败（上游拒绝等）：后端已把会话标成终态错误，继续轮询只会拿到
        // 同一个错误空转到超时。立即停轮询并上抛，让用户改走粘贴兜底。
        // 注意：不能清 remainingMs —— 会话本身仍然有效，粘贴兜底还要用它提交。
        clearPolling()
        autoFailed.value = true
        error.value = extractI18nErrorMessage(
          err,
          t,
          'admin.accounts.trae.oauth.errors',
          t('admin.accounts.trae.oauth.autoFailed')
        )
      }
    }, TRAE_OAUTH_POLL_INTERVAL_MS)
  }

  /** 会话是否仍有效（已发起且未过期）。 */
  const sessionActive = computed(() => Boolean(loginId.value) && remainingMs.value > 0)
  /** 会话是否已过期（发起过且倒计时归零）——用于禁用提交并提示重新发起。 */
  const expired = computed(() => Boolean(loginId.value) && remainingMs.value <= 0)
  /** 剩余时间 mm:ss（倒计时渲染，超过 60 分钟也按分钟累加，不会出现 h 位）。 */
  const countdownText = computed(() => {
    const total = Math.max(0, Math.ceil(remainingMs.value / 1000))
    const minutes = Math.floor(total / 60)
    const seconds = total % 60
    return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
  })

  const tick = () => {
    remainingMs.value = Math.max(0, expiresAtMs.value - Date.now())
    if (remainingMs.value === 0) {
      // 归零即停表：过期后不再空转定时器，提交按钮由 expired 禁用。
      clearCountdown()
      error.value = t('admin.accounts.trae.oauth.expired')
    }
  }

  /** 按 expires_at 启动倒计时（幂等：先清旧表）。 */
  const startCountdown = () => {
    clearCountdown()
    tick()
    if (remainingMs.value > 0) {
      countdownTimer = setInterval(tick, TRAE_OAUTH_COUNTDOWN_TICK_MS)
    }
  }

  const stopCountdown = () => {
    clearCountdown()
  }

  const resetState = () => {
    clearCountdown()
    clearPolling()
    loginUrl.value = ''
    loginId.value = ''
    callbackPort.value = 0
    autoCompleted.value = false
    autoFailed.value = false
    manualFallbackOpen.value = false
    callbackUrlPrefix.value = ''
    pastedUrl.value = ''
    deviceId.value = ''
    machineId.value = ''
    loading.value = false
    submitting.value = false
    error.value = ''
    expiresAtMs.value = 0
    remainingMs.value = 0
  }

  /**
   * 发起一次浏览器登录。
   *
   * @param reuseDevice 显式指定要复用的设备号（形如 {device_id, machine_id}）。
   *   传 null/缺省时：若已有上一次登录回显的 deviceId（同一弹窗内「重新发起」），
   *   自动沿用它——这正是避免撞设备上限的关键默认行为。传 {device_id:''} 可强制新生成。
   */
  const startLogin = async (
    targetRealm: TraeRealm,
    proxyId?: number | null,
    reuseDevice?: TraeOAuthDeviceIdentity | null
  ): Promise<boolean> => {
    // in-flight guard：按钮 disabled 依赖 DOM 异步更新，快速连点仍会进来第二个调用；
    // 并发两个会话会让后到的响应覆盖 login_id（先建会话泄漏，粘回旧链接报 TRACE_MISMATCH）。
    if (loading.value) return false

    // 先算出本次要复用的设备号（必须在清空状态前取，否则会把自己刚回显的值抹掉）。
    const nextDeviceId =
      reuseDevice && 'device_id' in reuseDevice
        ? reuseDevice.device_id || ''
        : deviceId.value
    const nextMachineId =
      reuseDevice && 'machine_id' in reuseDevice
        ? reuseDevice.machine_id || ''
        : machineId.value

    clearCountdown()
    clearPolling()
    loading.value = true
    error.value = ''
    loginUrl.value = ''
    loginId.value = ''
    callbackPort.value = 0
    autoCompleted.value = false
    autoFailed.value = false
    manualFallbackOpen.value = false
    callbackUrlPrefix.value = ''
    pastedUrl.value = ''
    expiresAtMs.value = 0
    remainingMs.value = 0

    try {
      const payload: {
        realm: TraeRealm
        proxy_id?: number
        device_id?: string
        machine_id?: string
      } = { realm: targetRealm }
      if (proxyId) payload.proxy_id = proxyId
      if (nextDeviceId) payload.device_id = nextDeviceId
      if (nextMachineId) payload.machine_id = nextMachineId

      const response = await adminAPI.trae.startTraeOAuthLogin(payload)
      loginUrl.value = response.login_url || ''
      loginId.value = response.login_id || ''
      callbackPort.value = Number(response.callback_port) || 0
      callbackUrlPrefix.value = response.callback_url_prefix || ''
      // 以后端回显为准（不合法/缺省的入参会被后端静默丢弃并新生成，回显才是真值）。
      deviceId.value = response.device_id || nextDeviceId
      machineId.value = response.machine_id || nextMachineId
      realm.value = targetRealm
      // 会话过期时刻由后端签发（epoch 秒）；缺省或异常值时回落 TTL 兜底，
      // 否则倒计时会立刻归零把用户挡在门外。
      const issued = Number(response.expires_at)
      expiresAtMs.value =
        Number.isFinite(issued) && issued > 0 ? issued * 1000 : Date.now() + TRAE_OAUTH_SESSION_TTL_MS
      startCountdown()
      // 自动回调就绪 → 轮询等凭据；否则只能靠粘贴兜底。
      startPolling()
      return Boolean(loginId.value)
    } catch (err: any) {
      error.value = extractApiErrorMessage(err, t('admin.accounts.trae.oauth.startFailed'))
      appStore.showError(error.value)
      return false
    } finally {
      loading.value = false
    }
  }

  /**
   * 提交用户粘贴回来的回调地址，由后端换票。
   * - 成功 → { credentials, accountName }（会话即结束：停表并清空 login_id）
   * - 失败 → null（error 已填充；410 会话过期会同时清空粘贴框并置为过期态）
   */
  const submitCallback = async (
    callbackUrl?: string
  ): Promise<TraeOAuthSubmitResult | null> => {
    // in-flight guard：重复提交时第二个请求会因会话已被一次性消费而拿到 404，
    // 把第一次的「成功」状态覆盖成错误提示并清空粘贴框。
    if (submitting.value) return null
    const url = (callbackUrl ?? pastedUrl.value).trim()
    if (!url) {
      error.value = t('admin.accounts.trae.oauth.callbackMissing')
      return null
    }
    if (!loginId.value) {
      error.value = t('admin.accounts.trae.oauth.sessionMissing')
      return null
    }
    if (remainingMs.value <= 0) {
      error.value = t('admin.accounts.trae.oauth.expired')
      return null
    }

    submitting.value = true
    error.value = ''
    try {
      const response = await adminAPI.trae.submitTraeOAuthCallback({
        login_id: loginId.value,
        callback_url: url
      })
      const credentials = response.credentials || {}
      // 换票得到的设备号才是与上游 token 真正绑定的值（可能是 BoundDeviceID 回显的
      // 上游改写值）。必须同步下来，否则下次「给该账号重新登录」会拿旧值去生成
      // 新设备号，白白多占一个上游设备槽。
      if (credentials.device_id) deviceId.value = String(credentials.device_id)
      if (credentials.machine_id) machineId.value = String(credentials.machine_id)
      // 换票成功后会话作废：停表停轮询并清空 login_id / 粘贴框，避免关闭弹窗时再发一次
      // 多余 cancel，也让提交按钮自动回到禁用态（防用户重复提交同一回调链接）。
      clearCountdown()
      clearPolling()
      autoCompleted.value = true
      remainingMs.value = 0
      loginId.value = ''
      pastedUrl.value = ''
      return {
        credentials,
        accountName: response.account_name || ''
      }
    } catch (err: any) {
      error.value = extractI18nErrorMessage(
        err,
        t,
        'admin.accounts.trae.oauth.errors',
        t('admin.accounts.trae.oauth.submitFailed')
      )
      // 410 TRAE_LOGIN_EXPIRED（会话过期）/ 404 TRAE_LOGIN_NOT_FOUND（服务重启或已被消费）：
      // 粘贴的链接再贴也没用，清空粘贴框并停表，让 UI 明确引导「重新发起登录」。
      const status = Number((err as { status?: number })?.status)
      const reason = (err as { reason?: string })?.reason
      const sessionGone =
        status === 410 ||
        status === 404 ||
        reason === 'TRAE_LOGIN_EXPIRED' ||
        reason === 'TRAE_LOGIN_NOT_FOUND'
      if (sessionGone) {
        clearCountdown()
        remainingMs.value = 0
        pastedUrl.value = ''
      }
      return null
    } finally {
      submitting.value = false
    }
  }

  /**
   * 放弃登录会话（关闭弹窗 / 切换平台 / 组件卸载时调用）。
   * 后端取消失败不影响前端收尾，故整段静默吞掉异常。
   */
  const cancelLogin = async (): Promise<void> => {
    const currentLoginId = loginId.value
    clearCountdown()
    clearPolling()
    if (!currentLoginId) return
    loginId.value = ''
    remainingMs.value = 0
    try {
      await adminAPI.trae.cancelTraeOAuthLogin(currentLoginId)
    } catch {
      // 静默：会话本身 15 分钟后自然过期，取消失败无需打扰用户。
    }
  }

  // 组件侧负责在关闭弹窗 / 卸载时调用 stopCountdown() 与 cancelLogin()（cancelLogin
  // 内部已停轮询；与 useQoderOAuth 让调用方 stopPolling 的纪律保持一致，不在
  // composable 里挂生命周期）。

  return {
    // state
    loginUrl,
    loginId,
    callbackPort,
    autoCompleted,
    autoFailed,
    manualFallbackOpen,
    callbackUrlPrefix,
    pastedUrl,
    deviceId,
    machineId,
    realm,
    loading,
    submitting,
    error,
    remainingMs,
    sessionActive,
    expired,
    countdownText,
    // methods
    resetState,
    startLogin,
    submitCallback,
    cancelLogin,
    stopCountdown,
  }
}
