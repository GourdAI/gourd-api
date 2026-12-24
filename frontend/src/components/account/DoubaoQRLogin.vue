<template>
  <!-- 自包含扫码登录面板：不依赖 BaseDialog，父级用 show 控制挂载显示。 -->
  <div
    v-if="props.show"
    class="fixed inset-0 z-[70] flex items-center justify-center bg-black/50 p-4"
    role="dialog"
    aria-modal="true"
  >
    <div class="w-full max-w-sm rounded-lg bg-white p-5 shadow-xl dark:bg-dark-700">
      <div class="mb-3 flex items-center justify-between">
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ t('admin.accounts.doubao.title') }}
        </h3>
        <button
          type="button"
          data-testid="doubao-qr-close"
          class="rounded px-2 py-1 text-xs text-gray-500 transition-colors hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-dark-600"
          @click="closePanel"
        >
          {{ t('admin.accounts.doubao.cancel') }}
        </button>
      </div>

      <p class="mb-3 text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.doubao.qrHint') }}
      </p>

      <div v-if="loading" class="flex h-48 items-center justify-center rounded bg-gray-50 text-xs text-gray-500 dark:bg-dark-800 dark:text-gray-400">
        {{ t('common.loading') }}
      </div>
      <div v-else-if="qrcode" class="flex justify-center">
        <img
          data-testid="doubao-qr-image"
          :src="'data:image/png;base64,' + qrcode"
          alt=""
          class="h-48 w-48 rounded border border-gray-200 bg-white p-1 dark:border-dark-600"
        />
      </div>

      <div class="mt-3 min-h-[1rem] text-center text-xs">
        <span v-if="status === 'waiting_scan'" class="text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.doubao.waitingScan') }}
        </span>
        <span v-else-if="status === 'scanned'" class="text-blue-600 dark:text-blue-400">
          {{ t('admin.accounts.doubao.scanned') }}
        </span>
        <span v-else-if="status === 'confirmed'" class="text-emerald-600 dark:text-emerald-400">
          {{ t('admin.accounts.doubao.loginSuccess') }}
        </span>
        <span v-else-if="terminalError" class="text-red-600 dark:text-red-400">
          {{ terminalError }}
        </span>
      </div>

      <div v-if="status === 'expired' || status === 'error'" class="mt-3 flex justify-center">
        <button
          type="button"
          data-testid="doubao-qr-retry"
          class="rounded bg-blue-600 px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-blue-700 disabled:cursor-not-allowed disabled:opacity-50"
          :disabled="loading"
          @click="void startSession()"
        >
          {{ t('admin.accounts.doubao.retry') }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { DoubaoCredentials, DoubaoQRStatus } from '@/api/admin/doubao'

const props = defineProps<{
  show: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'credentials', payload: DoubaoCredentials): void
}>()

const { t } = useI18n()

const POLL_INTERVAL_MS = 1500

const loading = ref(false)
const qrcode = ref('')
const sessionId = ref('')
const status = ref<DoubaoQRStatus | ''>('')
const message = ref('')
let pollTimer: ReturnType<typeof setInterval> | null = null
/** 会话代数：异步请求返回时用它判定是否已被取消/重启，避免旧会话覆盖新状态。 */
let generation = 0

const terminalError = computed(() => {
  if (status.value === 'expired') return message.value || t('admin.accounts.doubao.expired')
  if (status.value === 'error') return message.value || t('common.error')
  return ''
})

const clearTimer = () => {
  if (pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

/** 尽力取消后端会话；失败静默忽略（会话可能已被消费或过期）。 */
const cancelSession = () => {
  const id = sessionId.value
  if (!id) return
  void adminAPI.doubao.cancelDoubaoQRLogin(id).catch(() => {})
}

const stopSession = () => {
  clearTimer()
  cancelSession()
  generation += 1
  sessionId.value = ''
}

/** 确认登录后回填凭据并关闭面板（先 emit，让父级写入表单）。 */
const confirmCredentials = (credentials: DoubaoCredentials) => {
  clearTimer()
  generation += 1
  // confirmed 的会话已被后端消费，无需再 cancel。
  sessionId.value = ''
  status.value = 'confirmed'
  emit('credentials', credentials)
  emit('close')
}

const pollOnce = async (currentGeneration: number) => {
  const id = sessionId.value
  if (!id || currentGeneration !== generation) return
  try {
    const result = await adminAPI.doubao.pollDoubaoQRLogin(id)
    if (currentGeneration !== generation) return
    status.value = result.status
    message.value = result.message || ''
    if (result.status === 'confirmed' && result.credentials) {
      confirmCredentials(result.credentials)
      return
    }
    if (result.status === 'expired' || result.status === 'error') {
      // 终态：停止轮询并释放会话（重试会重新 start）。
      stopSession()
    }
  } catch (e) {
    if (currentGeneration !== generation) return
    status.value = 'error'
    const err = e as { message?: string; response?: { data?: { message?: string; error?: string } } }
    message.value =
      err?.message || err?.response?.data?.message || err?.response?.data?.error || t('common.error')
    stopSession()
  }
}

const startSession = async () => {
  // 重试前释放上一会话（若有）。
  stopSession()
  const currentGeneration = generation
  loading.value = true
  status.value = ''
  message.value = ''
  qrcode.value = ''
  try {
    const result = await adminAPI.doubao.startDoubaoQRLogin()
    if (currentGeneration !== generation || !props.show) {
      // 期间已关闭：立刻取消刚创建的会话。
      if (result.session_id) void adminAPI.doubao.cancelDoubaoQRLogin(result.session_id).catch(() => {})
      return
    }
    sessionId.value = result.session_id
    qrcode.value = result.qrcode_base64
    status.value = 'waiting_scan'
    pollTimer = setInterval(() => {
      void pollOnce(generation)
    }, POLL_INTERVAL_MS)
  } catch (e) {
    if (currentGeneration !== generation) return
    status.value = 'error'
    const err = e as { message?: string; response?: { data?: { message?: string; error?: string } } }
    message.value =
      err?.message || err?.response?.data?.message || err?.response?.data?.error || t('common.error')
  } finally {
    if (currentGeneration === generation) loading.value = false
  }
}

const closePanel = () => {
  stopSession()
  status.value = ''
  qrcode.value = ''
  emit('close')
}

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      void startSession()
    } else {
      stopSession()
      status.value = ''
      qrcode.value = ''
    }
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  // 卸载时必须取消会话并清理 interval，避免遗留轮询。
  stopSession()
})
</script>
