import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const {
  startDoubaoQRLoginMock,
  pollDoubaoQRLoginMock,
  cancelDoubaoQRLoginMock,
} = vi.hoisted(() => ({
  startDoubaoQRLoginMock: vi.fn(),
  pollDoubaoQRLoginMock: vi.fn(),
  cancelDoubaoQRLoginMock: vi.fn(),
}))

// 与 CreateAccountModal.trae.spec.ts 同口径：只 mock 聚合入口，避免拽入其它 admin 模块。
vi.mock('@/api/admin', () => ({
  adminAPI: {
    doubao: {
      startDoubaoQRLogin: startDoubaoQRLoginMock,
      pollDoubaoQRLogin: pollDoubaoQRLoginMock,
      cancelDoubaoQRLogin: cancelDoubaoQRLoginMock,
      queryDoubaoCredits: vi.fn(),
      checkinDoubaoAccount: vi.fn(),
    },
  },
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

import DoubaoQRLogin from '../DoubaoQRLogin.vue'

const CREDENTIALS = { cookie: 'sid=abc; uid=1', sessionid: 'sess-1234', uid: 'u-999' }

/** 让已 resolve 的 Promise 链全部落地（不依赖计时器）。 */
const settle = () => Promise.resolve().then(() => Promise.resolve())

function mountPanel(show = true) {
  return mount(DoubaoQRLogin, { props: { show } })
}

describe('DoubaoQRLogin', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    startDoubaoQRLoginMock.mockReset().mockResolvedValue({
      session_id: 'session-1',
      qrcode_base64: 'iVBORw0KGgo=',
      expires_in: 300,
    })
    pollDoubaoQRLoginMock.mockReset().mockResolvedValue({ status: 'waiting_scan' })
    cancelDoubaoQRLoginMock.mockReset().mockResolvedValue(undefined)
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('start → poll confirmed → emit credentials + close', async () => {
    pollDoubaoQRLoginMock
      .mockResolvedValueOnce({ status: 'waiting_scan' })
      .mockResolvedValueOnce({ status: 'scanned' })
      .mockResolvedValueOnce({ status: 'confirmed', credentials: CREDENTIALS })

    const wrapper = mountPanel()
    await settle()
    expect(startDoubaoQRLoginMock).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-testid="doubao-qr-image"]').attributes('src')).toBe(
      'data:image/png;base64,iVBORw0KGgo='
    )

    await vi.advanceTimersByTimeAsync(4500)
    await settle()
    expect(pollDoubaoQRLoginMock).toHaveBeenCalledTimes(3)
    expect(wrapper.emitted('credentials')).toEqual([[CREDENTIALS]])
    expect(wrapper.emitted('close')).toBeTruthy()
    // confirmed 会话已被后端消费，不应再 cancel。
    expect(cancelDoubaoQRLoginMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('expired 显示 message 与重试按钮', async () => {
    pollDoubaoQRLoginMock.mockResolvedValue({
      status: 'expired',
      message: '二维码已过期，请重试',
    })

    const wrapper = mountPanel()
    await settle()
    await vi.advanceTimersByTimeAsync(1500)
    await settle()

    expect(wrapper.text()).toContain('二维码已过期，请重试')
    const retry = wrapper.get('[data-testid="doubao-qr-retry"]')
    expect(retry.text()).toBe('admin.accounts.doubao.retry')
    expect(cancelDoubaoQRLoginMock).toHaveBeenCalledWith('session-1')

    // 点击重试：释放旧会话后重新 start。
    await retry.trigger('click')
    await settle()
    expect(startDoubaoQRLoginMock).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('close 调 cancel 并清理轮询 interval', async () => {
    const wrapper = mountPanel()
    await settle()
    await wrapper.get('[data-testid="doubao-qr-close"]').trigger('click')
    expect(cancelDoubaoQRLoginMock).toHaveBeenCalledWith('session-1')
    expect(wrapper.emitted('close')).toBeTruthy()

    // 关闭后不再轮询。
    const pollCount = pollDoubaoQRLoginMock.mock.calls.length
    await vi.advanceTimersByTimeAsync(6000)
    await settle()
    expect(pollDoubaoQRLoginMock).toHaveBeenCalledTimes(pollCount)
    wrapper.unmount()
  })
})
