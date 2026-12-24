import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'

const {
  updateAccountMock,
  checkMixedChannelRiskMock,
  startJoycodeOAuthLoginMock,
  submitJoycodeOAuthCallbackMock,
  pollJoycodeOAuthLoginMock,
  cancelJoycodeOAuthLoginMock,
} = vi.hoisted(() => ({
  updateAccountMock: vi.fn(),
  checkMixedChannelRiskMock: vi.fn(),
  startJoycodeOAuthLoginMock: vi.fn(),
  submitJoycodeOAuthCallbackMock: vi.fn(),
  pollJoycodeOAuthLoginMock: vi.fn(),
  cancelJoycodeOAuthLoginMock: vi.fn(),
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn(),
  }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    get isSimpleMode() {
      return true
    },
  }),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      update: updateAccountMock,
      checkMixedChannelRisk: checkMixedChannelRiskMock,
    },
    settings: {
      getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false, providers: [] }),
      getSettings: vi.fn().mockResolvedValue({}),
    },
    tlsFingerprintProfiles: {
      list: vi.fn().mockResolvedValue([]),
    },
    joycode: {
      startJoycodeOAuthLogin: startJoycodeOAuthLoginMock,
      submitJoycodeOAuthCallback: submitJoycodeOAuthCallbackMock,
      pollJoycodeOAuthLogin: pollJoycodeOAuthLoginMock,
      cancelJoycodeOAuthLogin: cancelJoycodeOAuthLoginMock,
    },
  },
}))

vi.mock('@/api/admin/accounts', () => ({
  getAntigravityDefaultModelMapping: vi.fn().mockResolvedValue([]),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

import EditAccountModal from '../EditAccountModal.vue'

const BaseDialogStub = defineComponent({
  name: 'BaseDialog',
  props: { show: { type: Boolean, default: false } },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>',
})

function buildJoycodeAccount(id: number, name: string) {
  return {
    id,
    name,
    notes: '',
    platform: 'joycode',
    type: 'apikey',
    credentials: {
      base_url: 'https://api-ai.jd.com',
      ptKey: 'ptkey-existing',
      loginType: 'PIN_JD_CLOUD',
      tenant: 'JOYCODE',
      userId: '18709867326',
    },
    credentials_status: {},
    extra: {},
    proxy_id: null,
    concurrency: 1,
    priority: 1,
    rate_multiplier: 1,
    status: 'active',
    group_ids: [],
    expires_at: null,
    auto_pause_on_expired: false,
  } as any
}

function mountModal(account: ReturnType<typeof buildJoycodeAccount>) {
  return mount(EditAccountModal, {
    props: { show: true, account, proxies: [], groups: [] },
    global: {
      stubs: {
        BaseDialog: BaseDialogStub,
        Select: true,
        Icon: true,
        ProxySelector: true,
        GroupSelector: true,
        ModelWhitelistSelector: true,
        QuotaLimitCard: true,
      },
    },
  })
}

describe('EditAccountModal JoyCode browser login', () => {
  beforeEach(() => {
    updateAccountMock.mockReset().mockResolvedValue({})
    checkMixedChannelRiskMock.mockReset().mockResolvedValue({ has_risk: false })
    startJoycodeOAuthLoginMock.mockReset().mockResolvedValue({
      login_id: 'joycode-login-edit-1',
      login_url: 'https://joycode.jd.com/portal/login?state=edit',
      expires_at: Math.floor(Date.now() / 1000) + 600,
      needs_paste: true,
    })
    submitJoycodeOAuthCallbackMock.mockReset().mockResolvedValue({
      status: 'completed',
      credentials: {
        ptKey: 'ptkey-edit-new',
        loginType: 'PIN_JD_CLOUD',
        tenant: 'JOYCODE',
        userId: '18709867326',
        base_url: 'https://api-ai.jd.com',
      },
    })
    cancelJoycodeOAuthLoginMock.mockReset().mockResolvedValue(undefined)
    pollJoycodeOAuthLoginMock.mockReset().mockResolvedValue({ status: 'pending' })
  })

  it('renders the joycode browser-login card instead of the generic API Key field', async () => {
    const wrapper = mountModal(buildJoycodeAccount(4301, 'joy-a'))
    await flushPromises()

    // JoyCode 专属区块必须存在；通用 API Key 输入不得出现
    expect(wrapper.find('[data-testid="edit-joycode-oauth-login"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="edit-joycode-ptkey"]').exists()).toBe(true)
    const inputs = wrapper.findAll('input')
    const apiKeyLabel = wrapper.text()
    expect(apiKeyLabel).toContain('admin.accounts.joycode.oauth.title')
    expect(inputs.some((i) => i.attributes('placeholder') === 'sk-ant-...')).toBe(false)
  })

  it('submits oauth credentials under credentials.ptKey and keeps generic api_key absent', async () => {
    const openSpy = vi
      .spyOn(window, 'open')
      .mockReturnValue({ opener: {} } as unknown as Window)
    const wrapper = mountModal(buildJoycodeAccount(4302, 'joy-b'))
    await flushPromises()

    await wrapper.get('[data-testid="edit-joycode-oauth-login"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="edit-joycode-oauth-url"]').exists()).toBe(true)

    await wrapper
      .get('[data-testid="edit-joycode-oauth-callback"]')
      .setValue('http://127.0.0.1:54321/?pt_key=ptkey-pasted')
    await wrapper.get('[data-testid="edit-joycode-oauth-submit"]').trigger('click')
    await flushPromises()

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()

    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload).toBeDefined()
    expect(payload.credentials.ptKey).toBe('ptkey-edit-new')
    expect(payload.credentials.api_key).toBeUndefined()
    expect(payload.credentials.base_url).toBe('https://api-ai.jd.com')
    expect(payload.credentials.tenant).toBe('JOYCODE')

    openSpy.mockRestore()
  })

  it('saves without touching ptKey when the field is left empty (keep existing)', async () => {
    const wrapper = mountModal(buildJoycodeAccount(4303, 'joy-c'))
    await flushPromises()

    // 不发起登录、不填 ptKey，直接保存：留空=沿用，不得报缺凭据
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()

    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload).toBeDefined()
    // 留空=沿用：随 credentials 原样带回现有 ptKey，不写入 api_key
    expect(payload.credentials.ptKey).toBe('ptkey-existing')
    expect(payload.credentials.api_key).toBeUndefined()
    expect(payload.credentials.base_url).toBe('https://api-ai.jd.com')
  })

  it("does not leak a previous account's oauth extras into this account's save payload", async () => {
    const openSpy = vi
      .spyOn(window, 'open')
      .mockReturnValue({ opener: {} } as unknown as Window)
    const wrapper = mountModal(buildJoycodeAccount(4304, 'joy-d'))
    await flushPromises()

    await wrapper.get('[data-testid="edit-joycode-oauth-login"]').trigger('click')
    await flushPromises()
    await wrapper
      .get('[data-testid="edit-joycode-oauth-callback"]')
      .setValue('http://127.0.0.1:54321/?pt_key=ptkey-d')
    await wrapper.get('[data-testid="edit-joycode-oauth-submit"]').trigger('click')
    await flushPromises()

    // 切换到另一个 joycode 账号后直接保存（不重新发起登录）：extras/ptKey 不得残留
    await wrapper.setProps({ account: buildJoycodeAccount(4305, 'joy-e') })
    await flushPromises()
    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()

    const payload = updateAccountMock.mock.calls.at(-1)?.[1]
    expect(payload).toBeDefined()
    // 账号 D 登录签发的 ptKey 不得残留；只保留账号 E 自己的现有凭据
    expect(payload.credentials.ptKey).toBe('ptkey-existing')
    expect(payload.credentials.api_key).toBeUndefined()

    openSpy.mockRestore()
  })

  it('polls for auto-callback credentials when callback_port is present (no paste needed)', async () => {
    vi.useFakeTimers()
    try {
      startJoycodeOAuthLoginMock.mockResolvedValue({
        login_id: 'joycode-login-edit-auto',
        login_url: 'https://joycode.jd.com/portal/login?authPort=39200',
        expires_at: Math.floor(Date.now() / 1000) + 600,
        needs_paste: true,
        callback_port: 39200,
      })
      pollJoycodeOAuthLoginMock.mockResolvedValue({
        status: 'completed',
        credentials: {
          ptKey: 'ptkey-auto',
          loginType: 'PIN_JD_CLOUD',
          tenant: 'JOYCODE',
          userId: '18709867326',
          base_url: 'https://api-ai.jd.com',
        },
      })
      const openSpy = vi
        .spyOn(window, 'open')
        .mockReturnValue({ opener: {} } as unknown as Window)
      const wrapper = mountModal(buildJoycodeAccount(4306, 'joy-auto'))
      await flushPromises()

      await wrapper.get('[data-testid="edit-joycode-oauth-login"]').trigger('click')
      await flushPromises()

      // 自动回调就绪 → 显示「等待自动回填」提示，粘贴兜底区默认折叠
      expect(wrapper.find('[data-testid="edit-joycode-oauth-autowait"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="edit-joycode-oauth-callback"]').exists()).toBe(false)
      // 但必须留手动出路（远程访问时门户回跳浏览器本机，服务端永远收不到）
      expect(wrapper.find('[data-testid="edit-joycode-oauth-fallback-toggle"]').exists()).toBe(true)

      // 轮询一拍后拿到凭据 → 自动回填 ptKey
      await vi.advanceTimersByTimeAsync(2500)
      await flushPromises()
      expect(pollJoycodeOAuthLoginMock).toHaveBeenCalledWith({ login_id: 'joycode-login-edit-auto' })
      const ptKeyInput = wrapper.find('[data-testid="edit-joycode-ptkey"]')
      expect(ptKeyInput.exists()).toBe(true)
      expect((ptKeyInput.element as HTMLInputElement).value).toBe('ptkey-auto')

      await wrapper.get('form#edit-account-form').trigger('submit.prevent')
      await flushPromises()
      const payload = updateAccountMock.mock.calls[0]?.[1]
      expect(payload.credentials.ptKey).toBe('ptkey-auto')
      expect(payload.credentials.api_key).toBeUndefined()

      openSpy.mockRestore()
    } finally {
      vi.useRealTimers()
    }
  })

  it('keeps a manual paste escape hatch reachable while auto-callback is waiting', async () => {
    vi.useFakeTimers()
    try {
      startJoycodeOAuthLoginMock.mockResolvedValue({
        login_id: 'joycode-login-edit-manual',
        login_url: 'https://joycode.jd.com/portal/login?authPort=39201',
        expires_at: Math.floor(Date.now() / 1000) + 600,
        needs_paste: true,
        callback_port: 39201,
      })
      pollJoycodeOAuthLoginMock.mockResolvedValue({ status: 'pending' })
      const openSpy = vi
        .spyOn(window, 'open')
        .mockReturnValue({ opener: {} } as unknown as Window)
      const wrapper = mountModal(buildJoycodeAccount(4307, 'joy-manual'))
      await flushPromises()

      await wrapper.get('[data-testid="edit-joycode-oauth-login"]').trigger('click')
      await flushPromises()

      // 远程访问管理台时门户固定回跳浏览器本机 127.0.0.1，服务端收不到回调；
      // 若没有手动出口，用户只能干等到会话过期。
      await wrapper.get('[data-testid="edit-joycode-oauth-fallback-toggle"]').trigger('click')
      await flushPromises()
      expect(wrapper.find('[data-testid="edit-joycode-oauth-callback"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="edit-joycode-oauth-submit"]').exists()).toBe(true)

      // 手动兜底与自动轮询共用同一个会话，粘贴提交同样能完成登录
      await wrapper
        .get('[data-testid="edit-joycode-oauth-callback"]')
        .setValue('http://127.0.0.1:39201/?pt_key=ptkey-pasted-manual')
      await wrapper.get('[data-testid="edit-joycode-oauth-submit"]').trigger('click')
      await flushPromises()

      await wrapper.get('form#edit-account-form').trigger('submit.prevent')
      await flushPromises()
      const payload = updateAccountMock.mock.calls[0]?.[1]
      expect(payload.credentials.ptKey).toBe('ptkey-edit-new')

      openSpy.mockRestore()
    } finally {
      vi.useRealTimers()
    }
  })

  it('stops polling and surfaces the reason when auto-callback credential verification fails', async () => {
    vi.useFakeTimers()
    try {
      startJoycodeOAuthLoginMock.mockResolvedValue({
        login_id: 'joycode-login-edit-fail',
        login_url: 'https://joycode.jd.com/portal/login?authPort=39202',
        expires_at: Math.floor(Date.now() / 1000) + 600,
        needs_paste: true,
        callback_port: 39202,
      })
      pollJoycodeOAuthLoginMock.mockRejectedValue(
        Object.assign(new Error('ptKey rejected by joycode'), {
          status: 400,
          reason: 'JOYCODE_LOGIN_PTKEY_INVALID',
        })
      )
      const openSpy = vi
        .spyOn(window, 'open')
        .mockReturnValue({ opener: {} } as unknown as Window)
      const wrapper = mountModal(buildJoycodeAccount(4308, 'joy-fail'))
      await flushPromises()

      await wrapper.get('[data-testid="edit-joycode-oauth-login"]').trigger('click')
      await flushPromises()

      await vi.advanceTimersByTimeAsync(2500)
      await flushPromises()
      expect(pollJoycodeOAuthLoginMock).toHaveBeenCalledTimes(1)

      // 失败后必须停轮询（不再空转）、停掉转圈提示、渲染出原因、展开粘贴兜底
      await vi.advanceTimersByTimeAsync(25000)
      await flushPromises()
      expect(pollJoycodeOAuthLoginMock).toHaveBeenCalledTimes(1)
      expect(wrapper.find('[data-testid="edit-joycode-oauth-autowait"]').exists()).toBe(false)
      expect(wrapper.find('[data-testid="edit-joycode-oauth-poll-error"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="edit-joycode-oauth-callback"]').exists()).toBe(true)

      openSpy.mockRestore()
    } finally {
      vi.useRealTimers()
    }
  })

  it('drops stale plaintext ptKey/api_key copies from legacy credentials on save', async () => {
    const account = buildJoycodeAccount(4309, 'joy-legacy')
    // 历史数据：脱敏清单收紧前落库的明文凭据（api_key 副本 + snake_case pt_key）
    account.credentials.api_key = 'ptkey-legacy-copy'
    account.credentials.pt_key = 'ptkey-legacy-snake'
    account.credentials_status = { has_ptKey: true }
    const wrapper = mountModal(account)
    await flushPromises()

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()

    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload).toBeDefined()
    // 唯一真源是 credentials.ptKey；旧副本不得随 spread 原样带回
    expect(payload.credentials.ptKey).toBe('ptkey-existing')
    expect(payload.credentials.api_key).toBeUndefined()
    expect(payload.credentials.pt_key).toBeUndefined()
  })

  it('cancels the pending login session when the modal is closed', async () => {
    const openSpy = vi
      .spyOn(window, 'open')
      .mockReturnValue({ opener: {} } as unknown as Window)
    const wrapper = mountModal(buildJoycodeAccount(4310, 'joy-close'))
    await flushPromises()

    await wrapper.get('[data-testid="edit-joycode-oauth-login"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="edit-joycode-oauth-url"]').exists()).toBe(true)

    // 关闭弹窗：必须通知后端放弃会话（释放回调监听端口），并清空登录态
    await wrapper.setProps({ show: false })
    await flushPromises()
    expect(cancelJoycodeOAuthLoginMock).toHaveBeenCalledWith('joycode-login-edit-1')

    // 重新打开：不得残留旧授权链接（否则「浏览器登录」按钮被永久隐藏）
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.find('[data-testid="edit-joycode-oauth-url"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="edit-joycode-oauth-login"]').exists()).toBe(true)

    openSpy.mockRestore()
  })

  it('does not write auto-callback credentials back after the modal was closed', async () => {
    vi.useFakeTimers()
    try {
      startJoycodeOAuthLoginMock.mockResolvedValue({
        login_id: 'joycode-login-edit-late',
        login_url: 'https://joycode.jd.com/portal/login?authPort=39203',
        expires_at: Math.floor(Date.now() / 1000) + 600,
        needs_paste: true,
        callback_port: 39203,
      })
      // 回调已完成：即使弹窗已关，poll 仍可能一次性消费并返回凭据
      pollJoycodeOAuthLoginMock.mockResolvedValue({
        status: 'completed',
        credentials: { ptKey: 'ptkey-late', tenant: 'JOYCODE' },
      })
      const openSpy = vi
        .spyOn(window, 'open')
        .mockReturnValue({ opener: {} } as unknown as Window)
      const wrapper = mountModal(buildJoycodeAccount(4311, 'joy-late'))
      await flushPromises()

      await wrapper.get('[data-testid="edit-joycode-oauth-login"]').trigger('click')
      await flushPromises()
      await wrapper.setProps({ show: false })
      await flushPromises()

      // 迟到的轮询结果不得写回表单
      await vi.advanceTimersByTimeAsync(2500)
      await flushPromises()

      await wrapper.setProps({ show: true })
      await flushPromises()
      const ptKeyInput = wrapper.find('[data-testid="edit-joycode-ptkey"]')
      expect((ptKeyInput.element as HTMLInputElement).value).toBe('')

      // 直接保存：沿用现有 ptKey，迟到凭据不得混入
      await wrapper.get('form#edit-account-form').trigger('submit.prevent')
      await flushPromises()
      const payload = updateAccountMock.mock.calls.at(-1)?.[1]
      expect(payload.credentials.ptKey).toBe('ptkey-existing')

      openSpy.mockRestore()
    } finally {
      vi.useRealTimers()
    }
  })

  it('falls back to the joycode color gateway when base_url is cleared or missing', async () => {
    const account = buildJoycodeAccount(4312, 'joy-nobase')
    delete account.credentials.base_url
    const wrapper = mountModal(account)
    await flushPromises()

    // 账号缺 base_url：编辑框必须回填 JoyCode 官方默认，而不是上一账号残留
    const baseInput = wrapper.find('[data-testid="edit-base-url"]')
    if (baseInput.exists()) {
      expect((baseInput.element as HTMLInputElement).value).toBe('https://api-ai.jd.com')
    }

    await wrapper.get('form#edit-account-form').trigger('submit.prevent')
    await flushPromises()
    const payload = updateAccountMock.mock.calls[0]?.[1]
    expect(payload.credentials.base_url).toBe('https://api-ai.jd.com')
  })
})
