import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import { extractApiErrorMessage } from '@/utils/apiError'

/** 会话兜底有效期（毫秒）：后端未回 expires_at 时按 10 分钟计（与后端会话 TTL 同口径）。 */
export const DEVECO_OAUTH_SESSION_TTL_MS = 10 * 60 * 1000
/** 倒计时刷新间隔（毫秒）：只用于渲染 mm:ss，不参与任何请求判定。 */
export const DEVECO_OAUTH_COUNTDOWN_TICK_MS = 1000
/** 自动回调轮询间隔（毫秒）：对齐 WorkBuddy 轮询节奏。 */
export const DEVECO_OAUTH_POLL_INTERVAL_MS = 2500

/** submitCallback / 轮询的成功结果：凭据（键名与后端 NormalizeDevEcoCredentials 规范一致）。 */
export type DevEcoOAuthSubmitResult = {
  credentials: Record<string, unknown>
}

/**
 * DevEco Code 浏览器授权登录 composable（半自动·免粘贴，对齐 useWorkBuddyOAuth 体验）。
 *
 * 凭据回收有两条路：
 *  A. 自动回调（callbackPort>0 时）：发起登录后服务端生成 authKey 并启动临时回调
 *     监听（端口池 39200-39299，部署侧按 127.0.0.1 端口映射到容器）；用户在浏览器
 *     完成华为账号登录后，门户 302 到 http://127.0.0.1:<port>/?tempToken=..&siteId=1&code=.. 被服务端截获
 *     校验，本 composable 每 2.5s 轮询后端 poll 端点，拿到凭据自动回填（succeeded）。
 *  B. 粘贴兜底（needsPaste，恒为 true）：用户把浏览器地址栏整串粘贴回来 submit，
 *     与 Trae 浏览器登录同一范式，任意部署位置都可用。
 *
 * 会话 10 分钟过期，用 expires_at 驱动倒计时；超时后提示重新发起并禁用提交。
 */
export function useDevEcoOAuth(
  onSucceeded?: (credentials: Record<string, unknown>) => void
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
   * 自动回调这条路是否已确认失败（凭据校验被拒等）。为 true 时组件必须把
   * 粘贴兜底展开成可见——否则用户只剩一个永远转圈的加载态。
   */
  const autoFailed = ref(false)
  /**
   * 用户手动展开粘贴兜底（自动回调就绪时默认折叠，避免干扰主路径；
   * 远程访问管理台时门户固定回跳浏览器本机 127.0.0.1，自动回调必然收不到，
   * 必须留一条手动出路）。
   */
  const manualFallbackOpen = ref(false)
  // 用户粘回的浏览器地址栏整串（组件侧 v-model，410 时由本 composable 清空）。
  const pastedUrl = ref('')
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

  /** 会话是否仍有效（已发起且未过期）。 */
  const sessionActive = computed(() => Boolean(loginId.value) && remainingMs.value > 0)
  /** 会话是否已过期（发起过且倒计时归零）——用于禁用提交并提示重新发起。 */
  const expired = computed(() => Boolean(loginId.value) && remainingMs.value <= 0)
  /** 剩余时间 mm:ss。 */
  const countdownText = computed(() => {
    const total = Math.max(0, Math.ceil(remainingMs.value / 1000))
    const minutes = Math.floor(total / 60)
    const seconds = total % 60
    return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
  })

  const tick = () => {
    remainingMs.value = Math.max(0, expiresAtMs.value - Date.now())
    if (remainingMs.value === 0) {
      clearCountdown()
      clearPolling()
      error.value = t('admin.accounts.deveco.oauth.expired')
    }
  }

  const startCountdown = () => {
    clearCountdown()
    tick()
    if (remainingMs.value > 0) {
      countdownTimer = setInterval(tick, DEVECO_OAUTH_COUNTDOWN_TICK_MS)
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
        const response = await adminAPI.deveco.pollDevEcoOAuthLogin({
          login_id: loginId.value,
        })
        if (response.status === 'completed' && response.credentials) {
          clearPolling()
          clearCountdown()
          autoCompleted.value = true
          const credentials = response.credentials
          // 成功后会话作废：清空 login_id / 粘贴框，避免多余 cancel 与重复提交。
          loginId.value = ''
          remainingMs.value = 0
          pastedUrl.value = ''
          if (onSucceeded) onSucceeded(credentials)
        }
        // status=pending：用户尚未在浏览器完成登录，继续等。
      } catch (err: any) {
        // 会话不存在/已过期（404/410）→ 停轮询（错误信息走既有 error 展示）。
        const status = Number((err as { status?: number })?.status)
        const reason = (err as { reason?: string })?.reason
        const sessionGone =
          status === 410 ||
          status === 404 ||
          reason === 'DEVECO_LOGIN_EXPIRED' ||
          reason === 'DEVECO_LOGIN_NOT_FOUND'
        if (sessionGone) {
          clearPolling()
          clearCountdown()
          remainingMs.value = 0
          error.value = extractApiErrorMessage(err, t('admin.accounts.deveco.oauth.expired'))
          return
        }
        // 回调凭据校验失败（tempToken/state 被拒等）：后端已把会话标成终态错误，继续轮询
        // 只会拿到同一个错误空转到超时。立即停轮询并上抛，让用户看到原因并改走
        // 粘贴兜底（此时自动回调这条路已确认走不通）。
        // 注意：不能清 remainingMs —— 会话本身仍然有效，粘贴兜底还要用它提交。
        clearPolling()
        autoFailed.value = true
        error.value = extractApiErrorMessage(err, t('admin.accounts.deveco.oauth.autoFailed'))
      }
    }, DEVECO_OAUTH_POLL_INTERVAL_MS)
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
    pastedUrl.value = ''
    loading.value = false
    submitting.value = false
    error.value = ''
    expiresAtMs.value = 0
    remainingMs.value = 0
  }

  /** 发起一次浏览器登录。 */
  const startLogin = async (): Promise<boolean> => {
    // in-flight guard：快速连点会建出第二个会话并覆盖 login_id（先建会话泄漏）。
    if (loading.value) return false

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
    pastedUrl.value = ''
    expiresAtMs.value = 0
    remainingMs.value = 0

    try {
      const response = await adminAPI.deveco.startDevEcoOAuthLogin()
      loginUrl.value = response.login_url || ''
      loginId.value = response.login_id || ''
      callbackPort.value = Number(response.callback_port) || 0
      // 会话过期时刻由后端签发（epoch 秒）；缺省或异常值时回落 TTL 兜底。
      const issued = Number(response.expires_at)
      expiresAtMs.value =
        Number.isFinite(issued) && issued > 0 ? issued * 1000 : Date.now() + DEVECO_OAUTH_SESSION_TTL_MS
      startCountdown()
      // 自动回调就绪 → 轮询等凭据；否则只能靠粘贴兜底。
      startPolling()
      return Boolean(loginId.value)
    } catch (err: any) {
      error.value = extractApiErrorMessage(err, t('admin.accounts.deveco.oauth.startFailed'))
      appStore.showError(error.value)
      return false
    } finally {
      loading.value = false
    }
  }

  /**
   * 提交用户粘贴回来的回调地址，由后端校验。
   * - 成功 → { credentials }（会话即结束：停表并清空 login_id）
   * - 失败 → null（error 已填充；410 会话过期会同时清空粘贴框并置为过期态）
   */
  const submitCallback = async (callbackUrl?: string): Promise<DevEcoOAuthSubmitResult | null> => {
    // in-flight guard：重复提交时第二个请求会因会话已被一次性消费而拿到 404。
    if (submitting.value) return null
    const url = (callbackUrl ?? pastedUrl.value).trim()
    if (!url) {
      error.value = t('admin.accounts.deveco.oauth.callbackMissing')
      return null
    }
    if (!loginId.value) {
      error.value = t('admin.accounts.deveco.oauth.sessionMissing')
      return null
    }
    if (remainingMs.value <= 0) {
      error.value = t('admin.accounts.deveco.oauth.expired')
      return null
    }

    submitting.value = true
    error.value = ''
    try {
      const response = await adminAPI.deveco.submitDevEcoOAuthCallback({
        login_id: loginId.value,
        callback_url: url,
      })
      const credentials = response.credentials || {}
      if (response.status !== 'completed' || Object.keys(credentials).length === 0) {
        error.value = t('admin.accounts.deveco.oauth.submitFailed')
        return null
      }
      // 成功后会话作废：停表停轮询并清空 login_id / 粘贴框，避免多余 cancel 与重复提交。
      clearCountdown()
      clearPolling()
      autoCompleted.value = true
      remainingMs.value = 0
      loginId.value = ''
      pastedUrl.value = ''
      return { credentials }
    } catch (err: any) {
      error.value = extractApiErrorMessage(err, t('admin.accounts.deveco.oauth.submitFailed'))
      // 410 过期 / 404 服务重启或已被消费：粘贴的链接再贴也没用，清空粘贴框并停表。
      const status = Number((err as { status?: number })?.status)
      const reason = (err as { reason?: string })?.reason
      const sessionGone =
        status === 410 ||
        status === 404 ||
        reason === 'DEVECO_LOGIN_EXPIRED' ||
        reason === 'DEVECO_LOGIN_NOT_FOUND'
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

  /** 放弃登录会话（关闭弹窗 / 切换平台 / 组件卸载时调用）。失败静默吞掉。 */
  const cancelLogin = async (): Promise<void> => {
    const currentLoginId = loginId.value
    clearCountdown()
    clearPolling()
    if (!currentLoginId) return
    loginId.value = ''
    remainingMs.value = 0
    try {
      await adminAPI.deveco.cancelDevEcoOAuthLogin(currentLoginId)
    } catch {
      // 静默：会话自然过期，取消失败无需打扰用户。
    }
  }

  return {
    // state
    loginUrl,
    loginId,
    callbackPort,
    autoCompleted,
    autoFailed,
    manualFallbackOpen,
    pastedUrl,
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
    stopCountdown: clearCountdown,
    stopPolling: clearPolling,
  }
}