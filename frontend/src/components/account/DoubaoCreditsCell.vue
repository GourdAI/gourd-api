<template>
  <div
    v-if="visible"
    data-test="doubao-credits"
    class="min-w-[200px] space-y-1"
  >
    <!-- 额度 / 连续签到天数 -->
    <div class="flex flex-wrap items-center gap-1.5">
      <span
        data-test="doubao-credits-amount"
        class="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] font-medium leading-4 text-gray-700 dark:text-gray-200"
        :title="t('admin.accounts.doubao.credits')"
      >
        <span class="text-gray-500 dark:text-gray-400">{{ t('admin.accounts.doubao.credits') }}</span>
        <span class="font-semibold tabular-nums">{{ formattedAmount }}</span>
      </span>
      <span
        v-if="continuousDaysLabel"
        data-test="doubao-continuous-days"
        class="text-[10px] leading-4 text-gray-400 dark:text-gray-500"
      >
        {{ continuousDaysLabel }}
      </span>
    </div>

    <!-- 操作行：查询 + 签到（今日已签到时禁用签到按钮并显示已签到态）。 -->
    <div class="flex flex-wrap items-center gap-1.5">
      <button
        type="button"
        data-test="doubao-credits-refresh"
        class="inline-flex items-center gap-0.5 whitespace-nowrap rounded px-1.5 py-0.5 text-[10px] font-medium leading-4 text-blue-600 transition-colors hover:bg-blue-50 disabled:cursor-not-allowed disabled:opacity-50 dark:text-blue-400 dark:hover:bg-blue-900/30"
        :disabled="loading"
        @click="handleProbe()"
      >
        <svg
          class="h-2.5 w-2.5"
          :class="{ 'animate-spin': loading }"
          fill="none"
          stroke="currentColor"
          viewBox="0 0 24 24"
        >
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="2"
            d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"
          />
        </svg>
        {{ t('admin.accounts.doubao.credits') }}
      </button>
      <button
        type="button"
        data-test="doubao-checkin"
        class="inline-flex items-center gap-0.5 whitespace-nowrap rounded px-1.5 py-0.5 text-[10px] font-medium leading-4 text-emerald-600 transition-colors hover:bg-emerald-50 disabled:cursor-not-allowed disabled:opacity-50 dark:text-emerald-400 dark:hover:bg-emerald-900/30"
        :disabled="checkinLoading || checkedInToday"
        @click="handleCheckin()"
      >
        <svg
          v-if="checkinLoading"
          class="h-2.5 w-2.5 animate-spin"
          fill="none"
          stroke="currentColor"
          viewBox="0 0 24 24"
        >
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="2"
            d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"
          />
        </svg>
        {{ t('admin.accounts.doubao.checkin') }}
      </button>
      <span
        v-if="checkedInToday"
        data-test="doubao-checkin-status"
        class="text-[10px] leading-4 text-emerald-600 dark:text-emerald-400"
      >
        {{ t('admin.accounts.doubao.checkedInToday') }}
      </span>
    </div>

    <div
      v-if="errorText"
      data-test="doubao-credits-error"
      class="truncate text-[10px] leading-4 text-red-600 dark:text-red-400"
      :title="errorText"
    >
      {{ truncatedError }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { DoubaoCreditsResult } from '@/api/admin/doubao'
import type { Account, DoubaoCreditsSnapshot } from '@/types'

const props = defineProps<{
  account: Account
}>()

const { t } = useI18n()

const visible = computed(() => props.account.platform === 'doubao')

const loading = ref(false)
const checkinLoading = ref(false)
const errorText = ref('')
const data = ref<DoubaoCreditsResult | null>(null)
/** 本次签到结果的本地覆盖（优先于 extra 快照）。 */
const localCheckinStatus = ref('')

const todayLocalDate = () => {
  const now = new Date()
  const month = String(now.getMonth() + 1).padStart(2, '0')
  const day = String(now.getDate()).padStart(2, '0')
  return `${now.getFullYear()}-${month}-${day}`
}

// 后端查询/签到后落盘的 extra 快照（免探测渲染）。
const snapshot = computed<DoubaoCreditsResult | null>(() => {
  const raw = (props.account.extra as Record<string, unknown> | undefined)?.doubao_credits
  if (!raw || typeof raw !== 'object') return null
  const snap = raw as DoubaoCreditsSnapshot
  if (typeof snap.total_amount !== 'number') return null
  return {
    success: true,
    total_amount: snap.total_amount,
    checked_in_today: snap.checked_in_today === true,
    continuous_days: typeof snap.continuous_days === 'number' ? snap.continuous_days : 0,
    last_checkin_date: snap.last_checkin_date,
    today_checkin_status: snap.today_checkin_status,
    checked_at: snap.checked_at
  }
})

// extra.doubao_checkin 是仅当日有效的签到回执，作为 checked_in_today 缺失时的兜底。
const snapshotCheckinStatus = computed(() => {
  const raw = (props.account.extra as Record<string, unknown> | undefined)?.doubao_checkin
  if (!raw || typeof raw !== 'object') return ''
  const snap = raw as { date?: string; status?: string }
  if (typeof snap.date !== 'string' || snap.date !== todayLocalDate()) return ''
  return typeof snap.status === 'string' ? snap.status : ''
})

const resolved = computed<DoubaoCreditsResult | null>(() => data.value || snapshot.value)

const formattedAmount = computed(() => {
  const value = resolved.value?.total_amount
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  return value.toLocaleString('en-US', { maximumFractionDigits: 2 })
})

const continuousDaysLabel = computed(() => {
  const days = resolved.value?.continuous_days
  if (typeof days !== 'number' || days <= 0) return ''
  return t('admin.accounts.doubao.continuousDays', { days })
})

const checkinStatus = computed(() => {
  if (localCheckinStatus.value) return localCheckinStatus.value
  const r = resolved.value
  if (r?.checked_in_today === true) return 'already'
  if (typeof r?.today_checkin_status === 'string' && r.today_checkin_status) {
    return r.today_checkin_status
  }
  return snapshotCheckinStatus.value
})

const checkedInToday = computed(() => {
  const status = checkinStatus.value
  return status === 'ok' || status === 'already'
})

const truncatedError = computed(() =>
  errorText.value.length > 80 ? `${errorText.value.slice(0, 80)}...` : errorText.value
)

const extractErrorMessage = (e: unknown): string => {
  const err = e as {
    message?: string
    reason?: string
    response?: { data?: { message?: string; error?: string } }
  }
  return (
    err?.message ||
    err?.reason ||
    err?.response?.data?.message ||
    err?.response?.data?.error ||
    t('common.error')
  )
}

const handleProbe = async () => {
  if (loading.value) return
  loading.value = true
  errorText.value = ''
  try {
    const result = await adminAPI.doubao.queryDoubaoCredits(props.account.id)
    if (result.success === false) {
      // 上游探测失败：保留已渲染的快照，只显示错误行（对齐 trae/workbuddy 口径）。
      errorText.value = result.error || t('common.error')
      return
    }
    data.value = result
  } catch (e) {
    // 失败时保留已渲染的快照（仅显示错误行）。
    errorText.value = extractErrorMessage(e)
  } finally {
    loading.value = false
  }
}

const handleCheckin = async () => {
  if (checkinLoading.value) return
  checkinLoading.value = true
  errorText.value = ''
  try {
    const result = await adminAPI.doubao.checkinDoubaoAccount(props.account.id)
    localCheckinStatus.value = result.status
    if (result.status === 'fail' || result.status === 'skipped') {
      errorText.value = result.detail || t('common.error')
    } else {
      // 签到后重新查询权威读数（总额、连续天数、今日状态）。
      await handleProbe()
    }
  } catch (e) {
    localCheckinStatus.value = 'fail'
    errorText.value = extractErrorMessage(e)
  } finally {
    checkinLoading.value = false
  }
}

onMounted(() => {
  if (!visible.value) return
  void handleProbe()
})

// 列表复用组件：切换账号必须复位全部本地态，否则串号。
watch(
  () => props.account.id,
  () => {
    data.value = null
    errorText.value = ''
    loading.value = false
    checkinLoading.value = false
    localCheckinStatus.value = ''
  }
)
</script>
