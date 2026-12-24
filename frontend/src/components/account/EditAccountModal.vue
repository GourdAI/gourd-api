<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accounts.editAccount')"
    width="wide"
    @close="handleClose"
  >
    <form
      v-if="account"
      id="edit-account-form"
      @submit.prevent="handleSubmit"
      class="space-y-5"
    >
      <div>
        <label class="input-label">{{ t('common.name') }}</label>
        <input v-model="form.name" type="text" required class="input" data-tour="edit-account-form-name" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.accounts.notes') }}</label>
        <textarea
          v-model="form.notes"
          rows="3"
          class="input"
          :placeholder="t('admin.accounts.notesPlaceholder')"
        ></textarea>
        <p class="input-hint">{{ t('admin.accounts.notesHint') }}</p>
      </div>

      <!-- API Key fields (only for apikey type) -->
      <div v-if="account.type === 'apikey'" class="space-y-4">
        <div v-if="(!isCNApiKeyAccount || editApiProtocol !== 'adaptive') && account.platform !== 'doubao'">
          <label class="input-label">{{ t('admin.accounts.baseUrl') }}</label>
          <input
            v-model="editBaseUrl"
            type="text"
            class="input"
            :placeholder="
              account.platform === 'openai'
                ? 'https://api.openai.com'
                : account.platform === 'gemini'
                  ? 'https://generativelanguage.googleapis.com'
                  : account.platform === 'antigravity'
                    ? 'https://cloudcode-pa.googleapis.com'
                    : account.platform === 'grok'
                      ? 'https://api.x.ai/v1'
                    : account.platform === 'workbuddy'
                      ? 'https://copilot.tencent.com'
                      : account.platform === 'qoder'
                        ? 'https://gateway.qoder.com.cn'
                        : account.platform === 'trae'
                          ? 'https://api.trae.cn'
                          : account.platform === 'joycode'
                            ? 'https://api-ai.jd.com'
                            : account.platform === 'deveco'
                              ? 'https://cn.devecostudio.huawei.com'
                              : 'https://api.anthropic.com'
            "
          />
          <p v-if="baseUrlHint" class="input-hint">{{ baseUrlHint }}</p>
          <GrokBaseUrlPresets
            v-if="account.platform === 'grok'"
            class="mt-2"
            @select="editBaseUrl = $event"
          />
          <CnBaseUrlPresets
            v-if="isCNApiKeyAccount && account.platform !== 'opencode_go'"
            class="mt-2"
            :platform="cnPresetPlatform"
            :mode="editAccountMode"
            :protocol="editApiProtocol"
            :current-url="editBaseUrl"
            @select="onCnPresetSelect"
          />
        </div>
        <div v-else>
          <label class="input-label">{{ t('admin.accounts.cnProviders.apiProtocol.endpoints') }}</label>
          <div class="mt-2 space-y-3">
            <div v-for="item in editAdaptiveProtocolOptions" :key="item.value">
              <label class="mb-1 block text-xs font-medium text-gray-600 dark:text-gray-400">
                {{ t(`admin.accounts.cnProviders.apiProtocol.${item.labelKey}`) }}
              </label>
              <input v-model="editAdaptiveBaseUrls[item.value]" type="text" class="input" />
            </div>
          </div>
          <p v-if="!cnSupportsNativeResponses(account.platform)" class="input-hint">
            {{ t('admin.accounts.cnProviders.apiProtocol.responsesFallbackDesc') }}
          </p>
        </div>
        <!-- OpenCode Zen vs GO -->
        <div v-if="isCNApiKeyAccount && account.platform === 'opencode_go'">
          <label class="input-label">{{ t('admin.accounts.cnProviders.accountMode.title') }}</label>
          <div class="mt-2 grid grid-cols-1 gap-3 sm:grid-cols-2">
            <button
              type="button"
              @click="editOpenCodeAccountMode = 'zen'"
              :class="[
                'flex items-center gap-3 rounded-lg border-2 p-3 text-left transition-all',
                editOpenCodeAccountMode === 'zen'
                  ? 'border-amber-500 bg-amber-50 dark:bg-amber-900/20'
                  : 'border-gray-200 hover:border-gray-400 dark:border-dark-600 dark:hover:border-gray-600'
              ]"
            >
              <div
                :class="[
                  'flex h-8 w-8 shrink-0 items-center justify-center rounded-lg',
                  editOpenCodeAccountMode === 'zen' ? 'bg-amber-500 text-white' : 'bg-gray-100 text-gray-500 dark:bg-dark-600 dark:text-gray-400'
                ]"
              >
                <Icon name="creditCard" size="sm" />
              </div>
              <div>
                <span class="block text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.accounts.opencodeGo.accountMode.zen') }}</span>
                <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.opencodeGo.accountMode.zenDesc') }}</span>
              </div>
            </button>
            <button
              type="button"
              @click="editOpenCodeAccountMode = 'go'"
              :class="[
                'flex items-center gap-3 rounded-lg border-2 p-3 text-left transition-all',
                editOpenCodeAccountMode === 'go'
                  ? 'border-amber-500 bg-amber-50 dark:bg-amber-900/20'
                  : 'border-gray-200 hover:border-gray-400 dark:border-dark-600 dark:hover:border-gray-600'
              ]"
            >
              <div
                :class="[
                  'flex h-8 w-8 shrink-0 items-center justify-center rounded-lg',
                  editOpenCodeAccountMode === 'go' ? 'bg-amber-500 text-white' : 'bg-gray-100 text-gray-500 dark:bg-dark-600 dark:text-gray-400'
                ]"
              >
                <Icon name="bolt" size="sm" />
              </div>
              <div>
                <span class="block text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.accounts.opencodeGo.accountMode.go') }}</span>
                <span class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.opencodeGo.accountMode.goDesc') }}</span>
              </div>
            </button>
          </div>
        </div>
        <!-- Account Mode Selection (CN providers) -->
        <div v-if="isCNApiKeyAccount && account.platform !== 'opencode_go'">
          <label class="input-label">{{ t('admin.accounts.cnProviders.accountMode.title') }}</label>
          <div class="mt-2 flex flex-wrap gap-2">
            <button
              v-for="opt in cnAccountModeOptions"
              :key="opt.value"
              type="button"
              :class="[
                'rounded-lg border-2 px-3 py-1.5 text-xs transition-all',
                editAccountMode === opt.value
                  ? 'border-primary-500 bg-primary-50 font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                  : 'border-gray-200 text-gray-700 hover:border-gray-400 dark:border-dark-600 dark:text-gray-300 dark:hover:border-gray-600'
              ]"
              @click="editAccountMode = opt.value"
            >
              {{ t(`admin.accounts.cnProviders.accountMode.${opt.labelKey}`) }}
            </button>
          </div>
          <p class="input-hint">{{ t(`admin.accounts.cnProviders.accountMode.${editAccountMode}Desc`) }}</p>
        </div>
        <!-- API Protocol Selection (CN providers / OpenCode) -->
        <div v-if="isCNApiKeyAccount">
          <label class="input-label">{{ t('admin.accounts.cnProviders.apiProtocol.title') }}</label>
          <div class="mt-2 flex flex-wrap gap-2">
            <button
              v-for="opt in cnProtocolOptions"
              :key="opt.value"
              type="button"
              :class="[
                'rounded-lg border-2 px-3 py-1.5 text-xs transition-all',
                editApiProtocol === opt.value
                  ? 'border-primary-500 bg-primary-50 font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                  : 'border-gray-200 text-gray-700 hover:border-gray-400 dark:border-dark-600 dark:text-gray-300 dark:hover:border-gray-600'
              ]"
              @click="editApiProtocol = opt.value"
            >
              {{ t(`admin.accounts.cnProviders.apiProtocol.${opt.labelKey}`) }}
            </button>
          </div>
          <p class="input-hint">{{ t(`admin.accounts.cnProviders.apiProtocol.${cnProtocolDescKey}Desc`) }}</p>
        </div>
        <OpenCodeGoProtocolRulesEditor
          v-if="account.platform === 'opencode_go' && editApiProtocol === 'adaptive'"
          v-model:rows="editOpenCodeGoProtocolRules"
          :plan="editOpenCodeAccountMode"
        />
        <!-- Zhipu 团队版 Coding Plan：组织/项目 ID（可选，填写后用量查询走团队版端点） -->
        <div v-if="account.platform === 'zhipu' && editAccountMode === 'coding'">
          <div class="flex items-center">
            <label class="input-label">{{ t('admin.accounts.cnProviders.zhipuTeam.title') }}</label>
            <HelpTooltip trigger="click" width-class="w-80">
              <p class="mb-1 font-medium">{{ t('admin.accounts.cnProviders.zhipuTeam.help.title') }}</p>
              <ol class="list-decimal space-y-1 pl-4">
                <li>{{ t('admin.accounts.cnProviders.zhipuTeam.help.step1') }}</li>
                <li>{{ t('admin.accounts.cnProviders.zhipuTeam.help.step2') }}</li>
                <li>{{ t('admin.accounts.cnProviders.zhipuTeam.help.step3') }}</li>
                <li>{{ t('admin.accounts.cnProviders.zhipuTeam.help.step4') }}</li>
              </ol>
              <p class="mt-2 break-all rounded bg-black/20 p-1.5 font-mono text-[11px] leading-relaxed">
                {{ t('admin.accounts.cnProviders.zhipuTeam.help.example') }}
              </p>
            </HelpTooltip>
          </div>
          <div class="mt-2 grid gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">{{ t('admin.accounts.cnProviders.zhipuTeam.organization') }}</label>
              <input v-model="editZhipuOrganization" type="text" class="input" :placeholder="t('admin.accounts.cnProviders.zhipuTeam.organizationPlaceholder')" />
            </div>
            <div>
              <label class="input-label">{{ t('admin.accounts.cnProviders.zhipuTeam.project') }}</label>
              <input v-model="editZhipuProject" type="text" class="input" :placeholder="t('admin.accounts.cnProviders.zhipuTeam.projectPlaceholder')" />
            </div>
          </div>
          <p class="input-hint mt-2">{{ t('admin.accounts.cnProviders.zhipuTeam.hint') }}</p>
        </div>
        <!-- WorkBuddy：双域 APIKey 凭据（留空的密钥字段沿用现有值） -->
        <template v-if="account.platform === 'workbuddy'">
          <div>
            <label class="input-label">{{ t('admin.accounts.workbuddy.realm.label') }}</label>
            <select v-model="editWorkbuddyRealm" class="input" data-testid="edit-workbuddy-realm">
              <option v-for="opt in WORKBUDDY_REALM_OPTIONS" :key="opt.value" :value="opt.value">
                {{ t(`admin.accounts.workbuddy.realm.${opt.labelKey}`) }}
              </option>
            </select>
            <p class="input-hint">{{ t('admin.accounts.workbuddy.realm.hint') }}</p>
          </div>
          <!-- WorkBuddy OAuth 设备授权登录：生成授权链接 → 浏览器登录 → 自动轮询回填凭据 -->
          <div
            class="rounded-lg border border-violet-200 bg-violet-50 p-4 dark:border-violet-700 dark:bg-violet-900/20"
          >
            <div class="flex items-start gap-3">
              <div
                class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-lg bg-violet-500"
              >
                <Icon name="link" size="sm" class="text-white" />
              </div>
              <div class="flex-1">
                <h4 class="font-medium text-violet-900 dark:text-violet-200">
                  {{ t('admin.accounts.workbuddy.oauthLogin') }}
                </h4>
                <p class="mt-1 text-xs text-violet-700 dark:text-violet-300">
                  {{ t('admin.accounts.workbuddy.oauthLoginHint') }}
                </p>

                <button
                  v-if="!workbuddyOAuthUrl"
                  type="button"
                  class="btn btn-primary mt-3 text-sm"
                  data-testid="edit-workbuddy-oauth-login"
                  :disabled="workbuddyOAuth.loading.value"
                  @click="handleWorkBuddyOAuthLogin"
                >
                  <svg
                    v-if="workbuddyOAuth.loading.value"
                    class="-ml-1 mr-2 h-4 w-4 animate-spin"
                    fill="none"
                    viewBox="0 0 24 24"
                  >
                    <circle
                      class="opacity-25"
                      cx="12"
                      cy="12"
                      r="10"
                      stroke="currentColor"
                      stroke-width="4"
                    ></circle>
                    <path
                      class="opacity-75"
                      fill="currentColor"
                      d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
                    ></path>
                  </svg>
                  <Icon v-else name="link" size="sm" class="mr-2" />
                  {{
                    workbuddyOAuth.loading.value
                      ? t('admin.accounts.workbuddy.oauthGenerating')
                      : t('admin.accounts.workbuddy.oauthLogin')
                  }}
                </button>

                <div v-else class="mt-3 space-y-2">
                  <div class="flex items-center gap-2">
                    <input
                      :value="workbuddyOAuthUrl"
                      readonly
                      type="text"
                      class="input flex-1 bg-white font-mono text-xs dark:bg-dark-700"
                      data-testid="edit-workbuddy-oauth-url"
                    />
                    <button
                      type="button"
                      class="btn btn-secondary text-sm"
                      data-testid="edit-workbuddy-oauth-copy"
                      @click="copyWorkBuddyAuthUrl"
                    >
                      {{ t('admin.accounts.workbuddy.oauthCopy') }}
                    </button>
                  </div>
                  <p class="text-xs text-violet-700 dark:text-violet-300">
                    {{ t('admin.accounts.workbuddy.oauthOpenHint') }}
                  </p>
                  <p
                    v-if="workbuddyOAuth.polling.value"
                    class="flex items-center gap-2 text-xs text-violet-700 dark:text-violet-300"
                    data-testid="edit-workbuddy-oauth-polling"
                  >
                    <span
                      class="inline-block h-2 w-2 animate-pulse rounded-full bg-violet-500"
                    ></span>
                    {{ t('admin.accounts.workbuddy.oauthWaiting') }}
                  </p>
                  <p
                    v-if="workbuddyOAuthMessage"
                    class="text-xs"
                    :class="
                      workbuddyOAuthSucceeded
                        ? 'text-green-600 dark:text-green-400'
                        : 'text-amber-600 dark:text-amber-400'
                    "
                    data-testid="edit-workbuddy-oauth-status"
                  >
                    {{ workbuddyOAuthMessage }}
                  </p>
                  <button
                    v-if="!workbuddyOAuth.polling.value && !workbuddyOAuthSucceeded"
                    type="button"
                    class="text-xs text-violet-600 underline hover:text-violet-700 dark:text-violet-400"
                    data-testid="edit-workbuddy-oauth-retry"
                    @click="handleWorkBuddyOAuthLogin"
                  >
                    {{ t('admin.accounts.workbuddy.oauthRetry') }}
                  </button>
                </div>
              </div>
            </div>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.workbuddy.accessToken') }}</label>
            <input
              v-model="editWorkbuddyAccessToken"
              type="password"
              class="input font-mono"
              autocomplete="new-password"
              data-1p-ignore
              data-lpignore="true"
              data-bwignore="true"
              data-testid="edit-workbuddy-access-token"
              :placeholder="t('admin.accounts.leaveEmptyToKeep')"
            />
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.workbuddy.refreshToken') }}</label>
            <input
              v-model="editWorkbuddyRefreshToken"
              type="password"
              class="input font-mono"
              autocomplete="new-password"
              data-1p-ignore
              data-lpignore="true"
              data-bwignore="true"
              data-testid="edit-workbuddy-refresh-token"
              :placeholder="t('admin.accounts.leaveEmptyToKeep')"
            />
          </div>
          <p class="input-hint">{{ t('admin.accounts.workbuddy.tokensHint') }}</p>
          <div>
            <label class="input-label">{{ t('admin.accounts.workbuddy.uid') }}</label>
            <input
              v-model="editWorkbuddyUid"
              type="text"
              class="input font-mono"
              :placeholder="t('admin.accounts.workbuddy.optionalPlaceholder')"
            />
          </div>
          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">{{ t('admin.accounts.workbuddy.enterpriseId') }}</label>
              <input
                v-model="editWorkbuddyEnterpriseId"
                type="text"
                class="input font-mono"
                :placeholder="t('admin.accounts.workbuddy.optionalPlaceholder')"
              />
            </div>
            <div>
              <label class="input-label">{{ t('admin.accounts.workbuddy.deviceToken') }}</label>
              <input
                v-model="editWorkbuddyDeviceToken"
                type="password"
                class="input font-mono"
                autocomplete="new-password"
                data-1p-ignore
                data-lpignore="true"
                data-bwignore="true"
                :placeholder="t('admin.accounts.leaveEmptyToKeep')"
              />
            </div>
          </div>
        </template>
        <!-- Qoder：双域 chat 网关凭据（留空的密钥字段沿用现有值） -->
        <template v-if="account.platform === 'qoder'">
          <div>
            <label class="input-label">{{ t('admin.accounts.qoder.realm.label') }}</label>
            <select v-model="editQoderRealm" class="input" data-testid="edit-qoder-realm">
              <option v-for="opt in QODER_REALM_OPTIONS" :key="opt.value" :value="opt.value">
                {{ t(`admin.accounts.qoder.realm.${opt.labelKey}`) }}
              </option>
            </select>
            <p class="input-hint">{{ t('admin.accounts.qoder.realm.hint') }}</p>
          </div>
          <!-- Qoder OAuth 设备授权登录：生成登录链接 → 浏览器登录 → 自动轮询回填凭据 -->
          <div
            class="rounded-lg border border-purple-200 bg-purple-50 p-4 dark:border-purple-700 dark:bg-purple-900/20"
          >
            <div class="flex items-start gap-3">
              <div
                class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-lg bg-purple-500"
              >
                <Icon name="link" size="sm" class="text-white" />
              </div>
              <div class="flex-1">
                <h4 class="font-medium text-purple-900 dark:text-purple-200">
                  {{ t('admin.accounts.qoder.oauthLogin') }}
                </h4>
                <p class="mt-1 text-xs text-purple-700 dark:text-purple-300">
                  {{ t('admin.accounts.qoder.oauthHowTo') }}
                </p>

                <button
                  v-if="!qoderOAuthUrl"
                  type="button"
                  class="btn btn-primary mt-3 text-sm"
                  data-testid="edit-qoder-oauth-login"
                  :disabled="qoderOAuth.loading.value"
                  @click="handleQoderOAuthLogin"
                >
                  <svg
                    v-if="qoderOAuth.loading.value"
                    class="-ml-1 mr-2 h-4 w-4 animate-spin"
                    fill="none"
                    viewBox="0 0 24 24"
                  >
                    <circle
                      class="opacity-25"
                      cx="12"
                      cy="12"
                      r="10"
                      stroke="currentColor"
                      stroke-width="4"
                    ></circle>
                    <path
                      class="opacity-75"
                      fill="currentColor"
                      d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
                    ></path>
                  </svg>
                  <Icon v-else name="link" size="sm" class="mr-2" />
                  {{
                    qoderOAuth.loading.value
                      ? t('admin.accounts.qoder.oauthPending')
                      : t('admin.accounts.qoder.oauthLogin')
                  }}
                </button>

                <div v-else class="mt-3 space-y-2">
                  <div class="flex items-center gap-2">
                    <input
                      :value="qoderOAuthUrl"
                      readonly
                      type="text"
                      class="input flex-1 bg-white font-mono text-xs dark:bg-dark-700"
                      data-testid="edit-qoder-oauth-url"
                    />
                    <a
                      :href="qoderOAuthUrl"
                      target="_blank"
                      rel="noopener noreferrer"
                      class="btn btn-secondary text-sm"
                      data-testid="edit-qoder-oauth-open"
                    >
                      {{ t('admin.accounts.qoder.oauthLogin') }}
                    </a>
                  </div>
                  <p
                    v-if="qoderOAuth.polling.value"
                    class="flex items-center gap-2 text-xs text-purple-700 dark:text-purple-300"
                    data-testid="edit-qoder-oauth-polling"
                  >
                    <span
                      class="inline-block h-2 w-2 animate-pulse rounded-full bg-purple-500"
                    ></span>
                    {{ t('admin.accounts.qoder.oauthPending') }}
                  </p>
                  <p
                    v-if="qoderOAuthMessage"
                    class="text-xs"
                    :class="
                      qoderOAuthSucceeded
                        ? 'text-green-600 dark:text-green-400'
                        : 'text-amber-600 dark:text-amber-400'
                    "
                    data-testid="edit-qoder-oauth-status"
                  >
                    {{ qoderOAuthMessage }}
                  </p>
                  <button
                    v-if="!qoderOAuth.polling.value && !qoderOAuthSucceeded"
                    type="button"
                    class="text-xs text-purple-600 underline hover:text-purple-700 dark:text-purple-400"
                    data-testid="edit-qoder-oauth-retry"
                    @click="handleQoderOAuthLogin"
                  >
                    {{ t('admin.accounts.qoder.oauthTimeout') }}
                  </button>
                </div>
              </div>
            </div>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.qoder.accessTokenLabel') }}</label>
            <input
              v-model="editQoderAccessToken"
              type="password"
              class="input font-mono"
              autocomplete="new-password"
              data-1p-ignore
              data-lpignore="true"
              data-bwignore="true"
              :placeholder="t('admin.accounts.leaveEmptyToKeep')"
            />
            <p class="input-hint">{{ t('admin.accounts.qoder.accessTokenHint') }}</p>
            <p class="input-hint">{{ t('admin.accounts.qoder.patHint') }}</p>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.qoder.refreshTokenLabel') }}</label>
            <input
              v-model="editQoderRefreshToken"
              type="password"
              class="input font-mono"
              autocomplete="new-password"
              data-1p-ignore
              data-lpignore="true"
              data-bwignore="true"
              :placeholder="t('admin.accounts.leaveEmptyToKeep')"
            />
            <p class="input-hint">{{ t('admin.accounts.qoder.refreshTokenHint') }}</p>
          </div>
          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">{{ t('admin.accounts.qoder.uidLabel') }}</label>
              <input
                v-model="editQoderUid"
                type="text"
                class="input font-mono"
                :placeholder="t('admin.accounts.qoder.uidHint')"
              />
            </div>
            <div>
              <label class="input-label">{{ t('admin.accounts.qoder.nicknameLabel') }}</label>
              <input
                v-model="editQoderNickname"
                type="text"
                class="input font-mono"
                :placeholder="t('admin.accounts.qoder.nicknameHint')"
              />
            </div>
          </div>
        </template>
        <!-- 豆包工作：扫码登录自动回填凭据；Cookie 也允许手工粘贴作为兜底 -->
        <template v-if="account.platform === 'doubao'">
          <div class="rounded-lg border border-amber-200 bg-amber-50 p-4 dark:border-amber-700 dark:bg-amber-900/20">
            <h4 class="font-medium text-amber-900 dark:text-amber-200">
              {{ t('admin.accounts.doubao.title') }}
            </h4>
            <p class="mt-1 text-xs text-amber-700 dark:text-amber-300">
              {{ t('admin.accounts.doubao.qrHint') }}
            </p>
            <button
              type="button"
              class="mt-3 rounded bg-amber-600 px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-amber-700"
              data-testid="edit-doubao-qr-login"
              @click="showDoubaoQR = true"
            >
              {{ t('admin.accounts.doubao.qrLogin') }}
            </button>
          </div>
          <div v-if="editDoubaoCookie.trim()">
            <label class="input-label">{{ t('admin.accounts.doubao.cookie') }}</label>
            <input
              :value="editDoubaoCookieMasked"
              type="text"
              readonly
              class="input font-mono"
              data-testid="edit-doubao-cookie-masked"
            />
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.doubao.sessionid') }}</label>
            <input
              :value="editDoubaoSessionid"
              type="text"
              readonly
              class="input font-mono"
              data-testid="edit-doubao-sessionid"
            />
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.doubao.uid') }}</label>
            <input
              :value="editDoubaoUid"
              type="text"
              readonly
              class="input font-mono"
              data-testid="edit-doubao-uid"
            />
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.doubao.cookie') }}</label>
            <input
              v-model="editDoubaoCookieManual"
              type="password"
              class="input font-mono"
              data-testid="edit-doubao-cookie-manual"
            />
          </div>
        </template>
        <!-- Trae：双域固定协议凭据（密钥类字段留空=沿用现有值） -->
        <template v-else-if="account.platform === 'trae'">
          <div>
            <label class="input-label">{{ t('admin.accounts.trae.realm.label') }}</label>
            <select v-model="editTraeRealm" class="input" data-testid="edit-trae-realm">
              <option v-for="opt in TRAE_REALM_OPTIONS" :key="opt.value" :value="opt.value">
                {{ t(`admin.accounts.trae.realm.${opt.labelKey}`) }}
              </option>
            </select>
            <p class="input-hint">{{ t('admin.accounts.trae.realm.hint') }}</p>
          </div>
          <!-- Trae 浏览器登录：新标签授权 → 粘回地址栏整串 → 提交换票（回调只打本机，后端收不到，故无轮询） -->
          <div
            class="rounded-lg border border-cyan-200 bg-cyan-50 p-4 dark:border-cyan-700 dark:bg-cyan-900/20"
          >
            <div class="flex items-start gap-3">
              <div
                class="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-lg bg-cyan-500"
              >
                <Icon name="link" size="sm" class="text-white" />
              </div>
              <div class="flex-1">
                <h4 class="font-medium text-cyan-900 dark:text-cyan-200">
                  {{ t('admin.accounts.trae.oauth.title') }}
                </h4>
                <p class="mt-1 text-xs text-cyan-700 dark:text-cyan-300">
                  {{ t('admin.accounts.trae.oauth.steps') }}
                </p>

                <button
                  v-if="!traeOAuthUrl"
                  type="button"
                  class="btn btn-primary mt-3 text-sm"
                  data-testid="edit-trae-oauth-login"
                  :disabled="traeOAuth.loading.value"
                  @click="handleTraeOAuthLogin"
                >
                  <svg
                    v-if="traeOAuth.loading.value"
                    class="-ml-1 mr-2 h-4 w-4 animate-spin"
                    fill="none"
                    viewBox="0 0 24 24"
                  >
                    <circle
                      class="opacity-25"
                      cx="12"
                      cy="12"
                      r="10"
                      stroke="currentColor"
                      stroke-width="4"
                    ></circle>
                    <path
                      class="opacity-75"
                      fill="currentColor"
                      d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
                    ></path>
                  </svg>
                  <Icon v-else name="link" size="sm" class="mr-2" />
                  {{
                    traeOAuth.loading.value
                      ? t('admin.accounts.trae.oauth.generating')
                      : t('admin.accounts.trae.oauth.login')
                  }}
                </button>

                <div v-else class="mt-3 space-y-2">
                  <div class="flex items-center gap-2">
                    <input
                      :value="traeOAuthUrl"
                      readonly
                      type="text"
                      class="input min-w-0 flex-1 bg-white font-mono text-xs dark:bg-dark-700"
                      data-testid="edit-trae-oauth-url"
                    />
                    <a
                      :href="traeOAuthUrl"
                      target="_blank"
                      rel="noopener noreferrer"
                      class="btn btn-secondary text-sm"
                      data-testid="edit-trae-oauth-open"
                    >
                      {{ t('admin.accounts.trae.oauth.openLink') }}
                    </a>
                    <button
                      type="button"
                      class="btn btn-secondary text-sm"
                      data-testid="edit-trae-oauth-copy"
                      @click="copyTraeAuthUrl"
                    >
                      {{ t('admin.accounts.trae.oauth.copy') }}
                    </button>
                  </div>
                  <!-- 自动回调就绪：等待用户在浏览器完成登录，凭据自动回填（对齐 JoyCode 体验）。
                       自动回调已确认失败（autoFailed）时不再显示转圈——否则用户会盯着一个
                       永远不会结束的加载态。 -->
                  <div
                    v-if="
                      traeOAuth.callbackPort.value > 0 &&
                      !traeOAuth.autoCompleted.value &&
                      !traeOAuth.autoFailed.value
                    "
                    class="flex items-center gap-2 rounded border border-blue-200 bg-blue-50 px-3 py-2 dark:border-blue-800 dark:bg-blue-900/20"
                    data-testid="edit-trae-oauth-autowait"
                  >
                    <svg
                      class="h-4 w-4 shrink-0 animate-spin text-blue-600 dark:text-blue-400"
                      fill="none"
                      viewBox="0 0 24 24"
                    >
                      <circle
                        class="opacity-25"
                        cx="12"
                        cy="12"
                        r="10"
                        stroke="currentColor"
                        stroke-width="4"
                      ></circle>
                      <path
                        class="opacity-75"
                        fill="currentColor"
                        d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
                      ></path>
                    </svg>
                    <p class="text-xs text-blue-700 dark:text-blue-300">
                      {{ t('admin.accounts.trae.oauth.autoWaiting') }}
                    </p>
                    <span
                      v-if="traeOAuth.sessionActive.value"
                      class="ml-auto font-mono text-xs text-cyan-700 dark:text-cyan-300"
                      data-testid="edit-trae-oauth-countdown"
                    >
                      {{ traeOAuth.countdownText.value }}
                    </span>
                  </div>
                  <!-- 兜底：自动回调未就绪 / 已确认失败 / 用户手动展开时显示粘贴入口。
                       自动回调就绪时默认折叠（主路径是自动回填），但必须留手动出路：
                       管理台从另一台机器访问时，授权页固定回跳浏览器本机 127.0.0.1，
                       服务端永远收不到回调，不给出口用户会干转到会话过期。 -->
                  <button
                    v-if="
                      traeOAuth.callbackPort.value > 0 &&
                      !traeOAuth.autoCompleted.value &&
                      !traeOAuth.autoFailed.value &&
                      !traeOAuth.manualFallbackOpen.value
                    "
                    type="button"
                    class="text-xs text-cyan-600 underline hover:text-cyan-700 dark:text-cyan-400"
                    data-testid="edit-trae-oauth-fallback-toggle"
                    @click="traeOAuth.manualFallbackOpen.value = true"
                  >
                    {{ t('admin.accounts.trae.oauth.fallbackToggle') }}
                  </button>
                  <template
                    v-if="
                      !traeOAuth.autoCompleted.value &&
                      (traeOAuth.callbackPort.value <= 0 ||
                        traeOAuth.autoFailed.value ||
                        traeOAuth.manualFallbackOpen.value)
                    "
                  >
                    <!-- 回调只打到用户本机端口（没人监听），页面报「无法访问此网站」属正常现象 -->
                    <p class="text-xs text-cyan-700 dark:text-cyan-300">
                      {{ t('admin.accounts.trae.oauth.unreachableNote') }}
                    </p>
                    <div class="flex items-center justify-between gap-2">
                      <label class="input-label mb-0">
                        {{ t('admin.accounts.trae.oauth.callbackLabel') }}
                      </label>
                      <span
                        v-if="traeOAuth.sessionActive.value"
                        class="font-mono text-xs text-cyan-700 dark:text-cyan-300"
                        data-testid="edit-trae-oauth-countdown-fallback"
                      >
                        {{ t('admin.accounts.trae.oauth.countdownLabel') }}
                        {{ traeOAuth.countdownText.value }}
                      </span>
                    </div>
                    <textarea
                      v-model="traeCallbackUrl"
                      rows="3"
                      class="input font-mono text-xs"
                      data-testid="edit-trae-oauth-callback"
                      :placeholder="traeCallbackPlaceholder"
                    ></textarea>
                    <div class="flex items-center gap-2">
                      <button
                        type="button"
                        class="btn btn-primary text-sm"
                        data-testid="edit-trae-oauth-submit"
                        :disabled="
                          !traeCallbackUrl.trim() || traeOAuth.submitting.value || traeOAuth.expired.value
                        "
                        @click="handleTraeOAuthSubmit"
                      >
                        {{
                          traeOAuth.submitting.value
                            ? t('admin.accounts.trae.oauth.submitting')
                            : t('admin.accounts.trae.oauth.submit')
                        }}
                      </button>
                      <button
                        type="button"
                        class="text-xs text-cyan-600 underline hover:text-cyan-700 dark:text-cyan-400"
                        data-testid="edit-trae-oauth-retry"
                        @click="handleTraeOAuthLogin"
                      >
                        {{ t('admin.accounts.trae.oauth.restart') }}
                      </button>
                    </div>
                  </template>
                  <p
                    v-if="traeOAuthMessage"
                    class="text-xs"
                    :class="
                      traeOAuthSucceeded
                        ? 'text-green-600 dark:text-green-400'
                        : 'text-amber-600 dark:text-amber-400'
                    "
                    data-testid="edit-trae-oauth-status"
                  >
                    {{ traeOAuthMessage }}
                  </p>
                  <!-- 轮询阶段产生的错误（回调换票被拒等）只写在 composable 的 error 里，
                       不经过 traeOAuthMessage；不显式渲染用户就看不到失败原因。 -->
                  <p
                    v-else-if="traeOAuth.error.value"
                    class="text-xs text-amber-600 dark:text-amber-400"
                    data-testid="edit-trae-oauth-poll-error"
                  >
                    {{ traeOAuth.error.value }}
                  </p>
                </div>
              </div>
            </div>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.trae.accessToken') }}</label>
            <textarea
              v-model="editTraeAccessToken"
              rows="3"
              class="input font-mono"
              autocomplete="new-password"
              data-testid="edit-trae-access-token"
              :placeholder="t('admin.accounts.trae.tokenPlaceholder')"
            ></textarea>
            <p class="input-hint">{{ t('admin.accounts.trae.accessTokenHint') }}</p>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.trae.refreshToken') }}</label>
            <div class="flex items-start gap-2">
              <input
                v-model="editTraeRefreshToken"
                type="password"
                class="input flex-1 font-mono min-w-0"
                autocomplete="new-password"
                data-testid="edit-trae-refresh-token"
                :placeholder="t('admin.accounts.trae.tokenPlaceholder')"
              />
              <!-- 换票：用 refresh_token 换取新的 access_token（轮换后的 refresh_token 覆盖旧值） -->
              <button
                type="button"
                class="btn btn-secondary whitespace-nowrap text-xs"
                data-testid="edit-trae-exchange-token"
                :disabled="traeExchangeLoading"
                :title="t('admin.accounts.trae.exchangeTokenTooltip')"
                @click="handleTraeExchangeToken"
              >
                {{
                  traeExchangeLoading
                    ? t('admin.accounts.trae.exchangeTokenLoading')
                    : t('admin.accounts.trae.exchangeToken')
                }}
              </button>
            </div>
            <p class="input-hint">{{ t('admin.accounts.trae.tokensHint') }}</p>
            <!-- 凭据到期时间（只读）：由换票响应回填；refreshToken 过期后无法自动续期，
                 必须重新登录 Trae 取新凭据，故必须可见。 -->
            <p
              v-if="editTraeExpiresAt || editTraeRefreshExpiresAt"
              data-testid="trae-expires-at"
              class="input-hint"
            >
              {{ t('admin.accounts.trae.expiresAt') }}: {{ formatTraeEpoch(editTraeExpiresAt) }}
              <span v-if="editTraeRefreshExpiresAt" class="text-gray-400">
                · {{ t('admin.accounts.trae.refreshTokenExpiresAt') }}:
                {{ formatTraeEpoch(editTraeRefreshExpiresAt) }}
              </span>
              <span v-if="traeCredentialExpired" class="font-medium text-red-500">
                · {{ t('admin.accounts.trae.tokenExpired') }}
              </span>
            </p>
          </div>
          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <label class="input-label">{{ t('admin.accounts.trae.uid') }}</label>
              <input
                v-model="editTraeUid"
                type="text"
                class="input font-mono"
                data-testid="edit-trae-uid"
                :placeholder="t('admin.accounts.trae.optionalPlaceholder')"
              />
            </div>
            <div>
              <label class="input-label">{{ t('admin.accounts.trae.deviceId') }}</label>
              <input
                v-model="editTraeDeviceId"
                type="text"
                class="input font-mono"
                data-testid="edit-trae-device-id"
                :placeholder="t('admin.accounts.trae.optionalPlaceholder')"
              />
            </div>
            <div>
              <label class="input-label">{{ t('admin.accounts.trae.machineId') }}</label>
              <input
                v-model="editTraeMachineId"
                type="text"
                class="input font-mono"
                data-testid="edit-trae-machine-id"
                :placeholder="t('admin.accounts.trae.optionalPlaceholder')"
              />
            </div>
            <div>
              <label class="input-label">{{ t('admin.accounts.trae.ideVersionCode') }}</label>
              <input
                v-model="editTraeIdeVersionCode"
                type="text"
                class="input font-mono"
                data-testid="edit-trae-ide-version-code"
                :placeholder="t('admin.accounts.trae.optionalPlaceholder')"
              />
              <p class="input-hint">{{ t('admin.accounts.trae.ideVersionCodeHint') }}</p>
            </div>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.trae.billingBaseUrlLabel') }}</label>
            <input
              v-model="editTraeBillingBaseUrl"
              type="text"
              class="input font-mono"
              data-testid="edit-trae-billing-base-url"
              :placeholder="t('admin.accounts.trae.optionalPlaceholder')"
            />
            <p class="input-hint">{{ t('admin.accounts.trae.billingBaseUrlHint') }}</p>
          </div>
        </template>
        <!-- JoyCode：浏览器登录授权自动回填 ptKey；也允许手工粘贴作为兜底（与创建弹窗一致） -->
        <template v-else-if="account.platform === 'joycode'">
          <div
            class="rounded-lg border border-red-200 bg-red-50 p-4 dark:border-red-700 dark:bg-red-900/20"
          >
            <div class="flex items-start gap-3">
              <div class="flex-1">
                <h4 class="font-medium text-red-900 dark:text-red-200">
                  {{ t('admin.accounts.joycode.oauth.title') }}
                </h4>
                <p class="mt-1 text-xs text-red-700 dark:text-red-300">
                  {{ t('admin.accounts.joycode.oauth.steps') }}
                </p>

                <button
                  v-if="!joycodeOAuthUrl"
                  type="button"
                  class="btn btn-primary mt-3 text-sm"
                  data-testid="edit-joycode-oauth-login"
                  :disabled="joycodeOAuth.loading.value"
                  @click="handleJoycodeOAuthLogin"
                >
                  <svg
                    v-if="joycodeOAuth.loading.value"
                    class="-ml-1 mr-2 h-4 w-4 animate-spin"
                    fill="none"
                    viewBox="0 0 24 24"
                  >
                    <circle
                      class="opacity-25"
                      cx="12"
                      cy="12"
                      r="10"
                      stroke="currentColor"
                      stroke-width="4"
                    ></circle>
                    <path
                      class="opacity-75"
                      fill="currentColor"
                      d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
                    ></path>
                  </svg>
                  <Icon v-else name="link" size="sm" class="mr-2" />
                  {{
                    joycodeOAuth.loading.value
                      ? t('admin.accounts.joycode.oauth.generating')
                      : t('admin.accounts.joycode.oauth.login')
                  }}
                </button>

                <div v-else class="mt-3 space-y-2">
                  <div class="flex items-center gap-2">
                    <input
                      :value="joycodeOAuthUrl"
                      readonly
                      type="text"
                      class="input min-w-0 flex-1 bg-white font-mono text-xs dark:bg-dark-700"
                      data-testid="edit-joycode-oauth-url"
                    />
                    <a
                      :href="joycodeOAuthUrl"
                      target="_blank"
                      rel="noopener noreferrer"
                      class="btn btn-secondary text-sm"
                      data-testid="edit-joycode-oauth-open"
                    >
                      {{ t('admin.accounts.joycode.oauth.openLink') }}
                    </a>
                  </div>
                  <!-- 自动回调就绪：等待用户在浏览器完成登录，凭据自动回填（对齐 WorkBuddy 体验）。
                       自动回调已确认失败（autoFailed）时不再显示转圈——否则用户会盯着一个
                       永远不会结束的加载态。 -->
                  <div
                    v-if="joycodeOAuth.callbackPort.value > 0 && !joycodeOAuth.autoCompleted.value && !joycodeOAuth.autoFailed.value"
                    class="flex items-center gap-2 rounded border border-blue-200 bg-blue-50 px-3 py-2 dark:border-blue-800 dark:bg-blue-900/20"
                    data-testid="edit-joycode-oauth-autowait"
                  >
                    <svg class="h-4 w-4 shrink-0 animate-spin text-blue-600 dark:text-blue-400" fill="none" viewBox="0 0 24 24">
                      <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
                      <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
                    </svg>
                    <p class="text-xs text-blue-700 dark:text-blue-300">
                      {{ t('admin.accounts.joycode.oauth.autoWaiting') }}
                    </p>
                    <span
                      v-if="joycodeOAuth.sessionActive.value"
                      class="ml-auto font-mono text-xs text-red-700 dark:text-red-300"
                      data-testid="edit-joycode-oauth-countdown"
                    >
                      {{ joycodeOAuth.countdownText.value }}
                    </span>
                  </div>
                  <!-- 兜底：自动回调未就绪 / 已确认失败 / 用户手动展开时显示粘贴入口。
                       自动回调就绪时默认折叠（主路径是自动回填），但必须留手动出路：
                       管理台从另一台机器访问时，门户固定回跳浏览器本机 127.0.0.1，
                       服务端永远收不到回调，不给出口用户会干转到会话过期。 -->
                  <button
                    v-if="joycodeOAuth.callbackPort.value > 0 && !joycodeOAuth.autoCompleted.value && !joycodeOAuth.autoFailed.value && !joycodeOAuth.manualFallbackOpen.value"
                    type="button"
                    class="text-xs text-red-600 underline hover:text-red-700 dark:text-red-400"
                    data-testid="edit-joycode-oauth-fallback-toggle"
                    @click="joycodeOAuth.manualFallbackOpen.value = true"
                  >
                    {{ t('admin.accounts.joycode.oauth.fallbackToggle') }}
                  </button>
                  <template
                    v-if="
                      !joycodeOAuth.autoCompleted.value &&
                      (joycodeOAuth.callbackPort.value <= 0 ||
                        joycodeOAuth.autoFailed.value ||
                        joycodeOAuth.manualFallbackOpen.value)
                    "
                  >
                    <p class="text-xs text-red-700 dark:text-red-300">
                      {{ t('admin.accounts.joycode.oauth.unreachableNote') }}
                    </p>
                    <div class="flex items-center justify-between gap-2">
                      <label class="input-label mb-0">
                        {{ t('admin.accounts.joycode.oauth.callbackLabel') }}
                      </label>
                      <span
                        v-if="joycodeOAuth.sessionActive.value"
                        class="font-mono text-xs text-red-700 dark:text-red-300"
                        data-testid="edit-joycode-oauth-countdown-fallback"
                      >
                        {{ t('admin.accounts.joycode.oauth.countdownLabel') }}
                        {{ joycodeOAuth.countdownText.value }}
                      </span>
                    </div>
                    <textarea
                      v-model="joycodeCallbackUrl"
                      rows="3"
                      class="input font-mono text-xs"
                      data-testid="edit-joycode-oauth-callback"
                      placeholder="http://127.0.0.1:xxxxx/?pt_key=..."
                    ></textarea>
                    <div class="flex items-center gap-2">
                      <button
                        type="button"
                        class="btn btn-primary text-sm"
                        data-testid="edit-joycode-oauth-submit"
                        :disabled="!joycodeCallbackUrl.trim() || joycodeOAuth.submitting.value || joycodeOAuth.expired.value"
                        @click="handleJoycodeOAuthSubmit"
                      >
                        {{
                          joycodeOAuth.submitting.value
                            ? t('admin.accounts.joycode.oauth.submitting')
                            : t('admin.accounts.joycode.oauth.submit')
                        }}
                      </button>
                      <button
                        type="button"
                        class="text-xs text-red-600 underline hover:text-red-700 dark:text-red-400"
                        data-testid="edit-joycode-oauth-retry"
                        @click="handleJoycodeOAuthLogin"
                      >
                        {{ t('admin.accounts.joycode.oauth.restart') }}
                      </button>
                    </div>
                  </template>
                  <p
                    v-if="joycodeOAuthMessage"
                    class="text-xs"
                    :class="joycodeOAuthSucceeded ? 'text-green-600 dark:text-green-400' : 'text-amber-600 dark:text-amber-400'"
                    data-testid="edit-joycode-oauth-status"
                  >
                    {{ joycodeOAuthMessage }}
                  </p>
                  <!-- 轮询阶段产生的错误（凭据校验被拒等）只写在 composable 的 error 里，
                       不经过 joycodeOAuthMessage；不显式渲染用户就看不到失败原因。 -->
                  <p
                    v-else-if="joycodeOAuth.error.value"
                    class="text-xs text-amber-600 dark:text-amber-400"
                    data-testid="edit-joycode-oauth-poll-error"
                  >
                    {{ joycodeOAuth.error.value }}
                  </p>
                </div>
              </div>
            </div>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.joycode.ptKey') }}</label>
            <input
              v-model="editApiKey"
              type="password"
              class="input font-mono"
              autocomplete="new-password"
              data-1p-ignore
              data-lpignore="true"
              data-bwignore="true"
              data-testid="edit-joycode-ptkey"
              :placeholder="t('admin.accounts.leaveEmptyToKeep')"
            />
            <p class="input-hint">{{ t('admin.accounts.leaveEmptyToKeep') }}</p>
          </div>
        </template>
        <template v-else-if="account.platform === 'deveco'">
          <div
            class="rounded-lg border border-blue-200 bg-blue-50 p-4 dark:border-blue-700 dark:bg-blue-900/20"
          >
            <div class="flex items-start gap-3">
              <div class="flex-1">
                <h4 class="font-medium text-blue-900 dark:text-blue-200">
                  {{ t('admin.accounts.deveco.oauth.title') }}
                </h4>
                <p class="mt-1 text-xs text-blue-700 dark:text-blue-300">
                  {{ t('admin.accounts.deveco.oauth.steps') }}
                </p>

                <button
                  v-if="!devecoOAuthUrl"
                  type="button"
                  class="btn btn-primary mt-3 text-sm"
                  data-testid="edit-deveco-oauth-login"
                  :disabled="devecoOAuth.loading.value"
                  @click="handleDevEcoOAuthLogin"
                >
                  <svg
                    v-if="devecoOAuth.loading.value"
                    class="-ml-1 mr-2 h-4 w-4 animate-spin"
                    fill="none"
                    viewBox="0 0 24 24"
                  >
                    <circle
                      class="opacity-25"
                      cx="12"
                      cy="12"
                      r="10"
                      stroke="currentColor"
                      stroke-width="4"
                    ></circle>
                    <path
                      class="opacity-75"
                      fill="currentColor"
                      d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
                    ></path>
                  </svg>
                  <Icon v-else name="link" size="sm" class="mr-2" />
                  {{
                    devecoOAuth.loading.value
                      ? t('admin.accounts.deveco.oauth.generating')
                      : t('admin.accounts.deveco.oauth.login')
                  }}
                </button>

                <div v-else class="mt-3 space-y-2">
                  <div class="flex items-center gap-2">
                    <input
                      :value="devecoOAuthUrl"
                      readonly
                      type="text"
                      class="input min-w-0 flex-1 bg-white font-mono text-xs dark:bg-dark-700"
                      data-testid="edit-deveco-oauth-url"
                    />
                    <a
                      :href="devecoOAuthUrl"
                      target="_blank"
                      rel="noopener noreferrer"
                      class="btn btn-secondary text-sm"
                      data-testid="edit-deveco-oauth-open"
                    >
                      {{ t('admin.accounts.deveco.oauth.openLink') }}
                    </a>
                  </div>
                  <!-- 自动回调就绪：等待用户在浏览器完成登录，凭据自动回填（对齐 WorkBuddy 体验）。
                       自动回调已确认失败（autoFailed）时不再显示转圈——否则用户会盯着一个
                       永远不会结束的加载态。 -->
                  <div
                    v-if="devecoOAuth.callbackPort.value > 0 && !devecoOAuth.autoCompleted.value && !devecoOAuth.autoFailed.value"
                    class="flex items-center gap-2 rounded border border-blue-200 bg-blue-50 px-3 py-2 dark:border-blue-800 dark:bg-blue-900/20"
                    data-testid="edit-deveco-oauth-autowait"
                  >
                    <svg class="h-4 w-4 shrink-0 animate-spin text-blue-600 dark:text-blue-400" fill="none" viewBox="0 0 24 24">
                      <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
                      <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
                    </svg>
                    <p class="text-xs text-blue-700 dark:text-blue-300">
                      {{ t('admin.accounts.deveco.oauth.autoWaiting') }}
                    </p>
                    <span
                      v-if="devecoOAuth.sessionActive.value"
                      class="ml-auto font-mono text-xs text-blue-700 dark:text-blue-300"
                      data-testid="edit-deveco-oauth-countdown"
                    >
                      {{ devecoOAuth.countdownText.value }}
                    </span>
                  </div>
                  <!-- 兜底：自动回调未就绪 / 已确认失败 / 用户手动展开时显示粘贴入口。
                       自动回调就绪时默认折叠（主路径是自动回填），但必须留手动出路：
                       管理台从另一台机器访问时，门户固定回跳浏览器本机 127.0.0.1，
                       服务端永远收不到回调，不给出口用户会干转到会话过期。 -->
                  <button
                    v-if="devecoOAuth.callbackPort.value > 0 && !devecoOAuth.autoCompleted.value && !devecoOAuth.autoFailed.value && !devecoOAuth.manualFallbackOpen.value"
                    type="button"
                    class="text-xs text-blue-600 underline hover:text-blue-700 dark:text-blue-400"
                    data-testid="edit-deveco-oauth-fallback-toggle"
                    @click="devecoOAuth.manualFallbackOpen.value = true"
                  >
                    {{ t('admin.accounts.deveco.oauth.fallbackToggle') }}
                  </button>
                  <template
                    v-if="
                      !devecoOAuth.autoCompleted.value &&
                      (devecoOAuth.callbackPort.value <= 0 ||
                        devecoOAuth.autoFailed.value ||
                        devecoOAuth.manualFallbackOpen.value)
                    "
                  >
                    <p class="text-xs text-blue-700 dark:text-blue-300">
                      {{ t('admin.accounts.deveco.oauth.unreachableNote') }}
                    </p>
                    <div class="flex items-center justify-between gap-2">
                      <label class="input-label mb-0">
                        {{ t('admin.accounts.deveco.oauth.callbackLabel') }}
                      </label>
                      <span
                        v-if="devecoOAuth.sessionActive.value"
                        class="font-mono text-xs text-blue-700 dark:text-blue-300"
                        data-testid="edit-deveco-oauth-countdown-fallback"
                      >
                        {{ t('admin.accounts.deveco.oauth.countdownLabel') }}
                        {{ devecoOAuth.countdownText.value }}
                      </span>
                    </div>
                    <textarea
                      v-model="devecoCallbackUrl"
                      rows="3"
                      class="input font-mono text-xs"
                      data-testid="edit-deveco-oauth-callback"
                      placeholder="http://127.0.0.1:xxxxx/?tempToken=..."
                    ></textarea>
                    <div class="flex items-center gap-2">
                      <button
                        type="button"
                        class="btn btn-primary text-sm"
                        data-testid="edit-deveco-oauth-submit"
                        :disabled="!devecoCallbackUrl.trim() || devecoOAuth.submitting.value || devecoOAuth.expired.value"
                        @click="handleDevEcoOAuthSubmit"
                      >
                        {{
                          devecoOAuth.submitting.value
                            ? t('admin.accounts.deveco.oauth.submitting')
                            : t('admin.accounts.deveco.oauth.submit')
                        }}
                      </button>
                      <button
                        type="button"
                        class="text-xs text-blue-600 underline hover:text-blue-700 dark:text-blue-400"
                        data-testid="edit-deveco-oauth-retry"
                        @click="handleDevEcoOAuthLogin"
                      >
                        {{ t('admin.accounts.deveco.oauth.restart') }}
                      </button>
                    </div>
                  </template>
                  <p
                    v-if="devecoOAuthMessage"
                    class="text-xs"
                    :class="devecoOAuthSucceeded ? 'text-green-600 dark:text-green-400' : 'text-amber-600 dark:text-amber-400'"
                    data-testid="edit-deveco-oauth-status"
                  >
                    {{ devecoOAuthMessage }}
                  </p>
                  <!-- 轮询阶段产生的错误（凭据校验被拒等）只写在 composable 的 error 里，
                       不经过 devecoOAuthMessage；不显式渲染用户就看不到失败原因。 -->
                  <p
                    v-else-if="devecoOAuth.error.value"
                    class="text-xs text-amber-600 dark:text-amber-400"
                    data-testid="edit-deveco-oauth-poll-error"
                  >
                    {{ devecoOAuth.error.value }}
                  </p>
                </div>
              </div>
            </div>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.deveco.accessToken') }}</label>
            <input
              v-model="editApiKey"
              type="password"
              class="input font-mono"
              autocomplete="new-password"
              data-1p-ignore
              data-lpignore="true"
              data-bwignore="true"
              data-testid="edit-deveco-access-token"
              :placeholder="t('admin.accounts.leaveEmptyToKeep')"
            />
            <p class="input-hint">{{ t('admin.accounts.leaveEmptyToKeep') }}</p>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.deveco.jwtToken') }}</label>
            <input
              v-model="editDevEcoJwtToken"
              type="password"
              class="input font-mono"
              autocomplete="new-password"
              data-testid="edit-deveco-jwt-token"
              :placeholder="t('admin.accounts.deveco.jwtTokenPlaceholder')"
            />
            <p class="input-hint">{{ t('admin.accounts.leaveEmptyToKeep') }}</p>
          </div>
        </template>
        <div v-else-if="account.platform !== 'workbuddy'">
          <label class="input-label">{{ t('admin.accounts.apiKey') }}</label>
          <input
            v-model="editApiKey"
            type="password"
            class="input font-mono"
            autocomplete="new-password"
            data-1p-ignore
            data-lpignore="true"
            data-bwignore="true"
            :placeholder="
              account.platform === 'openai'
                ? 'sk-proj-...'
                : account.platform === 'gemini'
                  ? 'AIza...'
                  : account.platform === 'antigravity'
                    ? 'sk-...'
                    : account.platform === 'grok'
                      ? 'xai-...'
                      : 'sk-ant-...'
            "
          />
          <p class="input-hint">{{ t('admin.accounts.leaveEmptyToKeep') }}</p>
        </div>

        <!-- Model Restriction Section (不适用于 Antigravity) -->
        <div v-if="account.platform !== 'antigravity'" class="border-t border-gray-200 pt-4 dark:border-dark-600">
          <label class="input-label">{{ t('admin.accounts.modelRestriction') }}</label>

          <div
            v-if="isOpenAIModelRestrictionDisabled"
            class="mb-3 rounded-lg bg-amber-50 p-3 dark:bg-amber-900/20"
          >
            <p class="text-xs text-amber-700 dark:text-amber-400">
              {{ t('admin.accounts.openai.modelRestrictionDisabledByPassthrough') }}
            </p>
          </div>

          <template v-else>
            <!-- Mode Toggle -->
            <div class="mb-4 flex gap-2">
              <button
                type="button"
                @click="modelRestrictionMode = 'whitelist'"
                :class="[
                  'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                  modelRestrictionMode === 'whitelist'
                    ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                    : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
                ]"
              >
                <svg
                  class="mr-1.5 inline h-4 w-4"
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"
                  />
                </svg>
                {{ t('admin.accounts.modelWhitelist') }}
              </button>
              <button
                type="button"
                @click="modelRestrictionMode = 'mapping'"
                :class="[
                  'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                  modelRestrictionMode === 'mapping'
                    ? 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-400'
                    : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
                ]"
              >
                <svg
                  class="mr-1.5 inline h-4 w-4"
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M8 7h12m0 0l-4-4m4 4l-4 4m0 6H4m0 0l4 4m-4-4l4-4"
                  />
                </svg>
                {{ t('admin.accounts.modelMapping') }}
              </button>
            </div>

            <!-- Whitelist Mode -->
            <div v-if="modelRestrictionMode === 'whitelist'">
              <ModelWhitelistSelector v-model="allowedModels" :platform="account?.platform || 'anthropic'" :account-id="account?.id" />
              <p class="text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.selectedModels', { count: allowedModels.length }) }}
                <span v-if="allowedModels.length === 0 && modelMappings.length === 0">{{
                  t('admin.accounts.supportsAllModels')
                }}</span>
              </p>
            </div>

            <!-- Mapping Mode -->
            <div v-else>
              <div class="mb-3 rounded-lg bg-purple-50 p-3 dark:bg-purple-900/20">
                <p class="text-xs text-purple-700 dark:text-purple-400">
                  <svg
                    class="mr-1 inline h-4 w-4"
                    fill="none"
                    viewBox="0 0 24 24"
                    stroke="currentColor"
                  >
                    <path
                      stroke-linecap="round"
                      stroke-linejoin="round"
                      stroke-width="2"
                      d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z"
                    />
                  </svg>
                  {{ t('admin.accounts.mapRequestModels') }}
                </p>
              </div>

            <!-- Model Mapping List -->
            <div v-if="modelMappings.length > 0" class="mb-3 space-y-2">
              <div
                v-for="(mapping, index) in modelMappings"
                :key="getModelMappingKey(mapping)"
                class="flex items-center gap-2"
              >
                <input
                  v-model="mapping.from"
                  type="text"
                  class="input flex-1"
                  :placeholder="t('admin.accounts.requestModel')"
                />
                <svg
                  class="h-4 w-4 flex-shrink-0 text-gray-400"
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M14 5l7 7m0 0l-7 7m7-7H3"
                  />
                </svg>
                <input
                  v-model="mapping.to"
                  type="text"
                  class="input flex-1"
                  :placeholder="t('admin.accounts.actualModel')"
                />
                <button
                  type="button"
                  @click="removeModelMapping(index)"
                  class="rounded-lg p-2 text-red-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20"
                >
                  <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                    <path
                      stroke-linecap="round"
                      stroke-linejoin="round"
                      stroke-width="2"
                      d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                    />
                  </svg>
                </button>
              </div>
            </div>

            <button
              type="button"
              @click="addModelMapping"
              class="mb-3 w-full rounded-lg border-2 border-dashed border-gray-300 px-4 py-2 text-gray-600 transition-colors hover:border-gray-400 hover:text-gray-700 dark:border-dark-500 dark:text-gray-400 dark:hover:border-dark-400 dark:hover:text-gray-300"
            >
              <svg
                class="mr-1 inline h-4 w-4"
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
              >
                <path
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  stroke-width="2"
                  d="M12 4v16m8-8H4"
                />
              </svg>
              {{ t('admin.accounts.addMapping') }}
            </button>

              <!-- Quick Add Buttons -->
              <div class="flex flex-wrap gap-2">
                <button
                  v-for="preset in presetMappings"
                  :key="preset.label"
                  type="button"
                  @click="addPresetMapping(preset.from, preset.to)"
                  :class="['rounded-lg px-3 py-1 text-xs transition-colors', preset.color]"
                >
                  + {{ preset.label }}
                </button>
              </div>
            </div>
          </template>
        </div>

        <!-- Pool Mode Section -->
        <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
          <div class="mb-3 flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.poolMode') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.poolModeHint') }}
              </p>
            </div>
            <button
              type="button"
              @click="poolModeEnabled = !poolModeEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                poolModeEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  poolModeEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          <div v-if="poolModeEnabled" class="rounded-lg bg-blue-50 p-3 dark:bg-blue-900/20">
            <p class="text-xs text-blue-700 dark:text-blue-400">
              <Icon name="exclamationCircle" size="sm" class="mr-1 inline" :stroke-width="2" />
              {{ t('admin.accounts.poolModeInfo') }}
            </p>
          </div>
          <div v-if="poolModeEnabled" class="mt-3">
            <label class="input-label">{{ t('admin.accounts.poolModeRetryCount') }}</label>
            <input
              v-model.number="poolModeRetryCount"
              type="number"
              min="0"
              :max="MAX_POOL_MODE_RETRY_COUNT"
              step="1"
              class="input"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{
                t('admin.accounts.poolModeRetryCountHint', {
                  default: DEFAULT_POOL_MODE_RETRY_COUNT,
                  max: MAX_POOL_MODE_RETRY_COUNT
                })
              }}
            </p>
          </div>
          <div v-if="poolModeEnabled" class="mt-3">
            <label class="input-label">{{ t('admin.accounts.poolModeRetryStatusCodes') }}</label>
            <input
              v-model="poolModeRetryStatusCodesInput"
              type="text"
              class="input"
              :placeholder="DEFAULT_POOL_MODE_RETRY_STATUS_CODES.join(', ')"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.poolModeRetryStatusCodesHint', { default: DEFAULT_POOL_MODE_RETRY_STATUS_CODES.join(', ') }) }}
            </p>
          </div>
        </div>

        <!-- Custom Error Codes Section -->
        <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
          <div class="mb-3 flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.customErrorCodes') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.customErrorCodesHint') }}
              </p>
            </div>
            <button
              type="button"
              @click="customErrorCodesEnabled = !customErrorCodesEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                customErrorCodesEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  customErrorCodesEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>

          <div v-if="customErrorCodesEnabled" class="space-y-3">
            <div class="rounded-lg bg-amber-50 p-3 dark:bg-amber-900/20">
              <p class="text-xs text-amber-700 dark:text-amber-400">
                <Icon name="exclamationTriangle" size="sm" class="mr-1 inline" :stroke-width="2" />
                {{ t('admin.accounts.customErrorCodesWarning') }}
              </p>
            </div>

            <!-- Error Code Buttons -->
            <div class="flex flex-wrap gap-2">
              <button
                v-for="code in commonErrorCodes"
                :key="code.value"
                type="button"
                @click="toggleErrorCode(code.value)"
                :class="[
                  'rounded-lg px-3 py-1.5 text-sm font-medium transition-colors',
                  selectedErrorCodes.includes(code.value)
                    ? 'bg-red-100 text-red-700 ring-1 ring-red-500 dark:bg-red-900/30 dark:text-red-400'
                    : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
                ]"
              >
                {{ code.value }} {{ code.label }}
              </button>
            </div>

            <!-- Manual input -->
            <div class="flex items-center gap-2">
              <input
                v-model.number="customErrorCodeInput"
                type="number"
                min="100"
                max="599"
                class="input flex-1"
                :placeholder="t('admin.accounts.enterErrorCode')"
                @keyup.enter="addCustomErrorCode"
              />
              <button type="button" @click="addCustomErrorCode" class="btn btn-secondary px-3">
                <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M12 4v16m8-8H4"
                  />
                </svg>
              </button>
            </div>

            <!-- Selected codes summary -->
            <div class="flex flex-wrap gap-1.5">
              <span
                v-for="code in selectedErrorCodes.sort((a, b) => a - b)"
                :key="code"
                class="inline-flex items-center gap-1 rounded-full bg-red-100 px-2.5 py-0.5 text-sm font-medium text-red-700 dark:bg-red-900/30 dark:text-red-400"
              >
                {{ code }}
                <button
                  type="button"
                  @click="removeErrorCode(code)"
                  class="hover:text-red-900 dark:hover:text-red-300"
                >
                  <Icon name="x" size="sm" :stroke-width="2" />
                </button>
              </span>
              <span v-if="selectedErrorCodes.length === 0" class="text-xs text-gray-400">
                {{ t('admin.accounts.noneSelectedUsesDefault') }}
              </span>
            </div>
          </div>
        </div>

      </div>

      <!-- Grok OAuth client-tool prompt cache opt-in -->
      <div
        v-if="account.platform === 'grok' && account.type === 'oauth'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <label class="input-label mb-0">{{ t('admin.accounts.grokClientToolCache.title') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.grokClientToolCache.hint') }}
            </p>
          </div>
          <Toggle
            v-model="grokClientToolCacheEnabled"
            data-testid="grok-client-tool-cache-toggle"
            :aria-label="t('admin.accounts.grokClientToolCache.title')"
          />
        </div>
      </div>

      <!-- Grok OAuth media generation eligibility override -->
      <div
        v-if="isGrokOAuthAccount"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
        data-testid="grok-media-eligibility-card"
      >
        <div class="space-y-3">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.grokMediaEligibility.title') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.grokMediaEligibility.hint') }}
            </p>
          </div>
          <select
            v-model="grokMediaEligibilityMode"
            class="input"
            data-testid="grok-media-eligibility-mode"
            :disabled="grokMediaEligibilityLoading"
          >
            <option value="auto">{{ t('admin.accounts.grokMediaEligibility.auto') }}</option>
            <option value="enabled">{{ t('admin.accounts.grokMediaEligibility.enabled') }}</option>
            <option value="disabled">{{ t('admin.accounts.grokMediaEligibility.disabled') }}</option>
          </select>
          <p v-if="grokMediaEligibilityLoading" class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.grokMediaEligibility.loading') }}
          </p>
          <p v-else-if="grokMediaEligibilityError" class="text-xs text-red-600 dark:text-red-400">
            {{ grokMediaEligibilityError }}
          </p>
          <div v-else-if="grokMediaEligibilityState" class="rounded-lg bg-gray-50 p-3 text-xs dark:bg-dark-700">
            <span class="font-medium">{{ t('admin.accounts.grokMediaEligibility.current') }}</span>
            <span class="ml-1" data-testid="grok-media-eligibility-status">
              {{ grokMediaEligibilityState.eligible ? t('admin.accounts.grokMediaEligibility.eligible') : t('admin.accounts.grokMediaEligibility.ineligible') }}
              · {{ t(`admin.accounts.grokMediaEligibility.reasons.${grokMediaEligibilityState.reason}`) }}
            </span>
          </div>
          <div
            v-if="grokMediaEligibilityMode === 'enabled'"
            class="rounded-lg bg-amber-50 p-3 dark:bg-amber-900/20"
          >
            <p class="text-xs text-amber-700 dark:text-amber-400">
              <Icon name="exclamationTriangle" size="sm" class="mr-1 inline" :stroke-width="2" />
              {{ t('admin.accounts.grokMediaEligibility.forceEnableWarning') }}
            </p>
          </div>
          <p v-else-if="grokMediaEligibilityMode === 'auto'" class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.grokMediaEligibility.autoHint') }}
          </p>
        </div>
      </div>

      <!-- Grok OAuth Custom Upstream URL (仅改写转发端点，OAuth 授权/刷新不受影响) -->
      <div
        v-if="account.platform === 'grok' && account.type === 'oauth'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="mb-3 flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.grokCustomBaseUrl.title') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.grokCustomBaseUrl.hint') }}
            </p>
          </div>
          <button
            type="button"
            data-testid="grok-custom-base-url-toggle"
            @click="grokOAuthCustomBaseUrlEnabled = !grokOAuthCustomBaseUrlEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              grokOAuthCustomBaseUrlEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                grokOAuthCustomBaseUrlEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
        <div v-if="grokOAuthCustomBaseUrlEnabled" class="space-y-2">
          <input
            v-model="grokOAuthBaseUrl"
            type="text"
            class="input"
            data-testid="grok-custom-base-url-input"
            :placeholder="t('admin.accounts.grokCustomBaseUrl.placeholder')"
          />
          <GrokBaseUrlPresets @select="grokOAuthBaseUrl = $event" />
        </div>
      </div>

      <!-- Header Override Section (eligible API-key platforms + grok OAuth) -->
      <div v-if="headerOverrideCapable" class="border-t border-gray-200 pt-4 dark:border-dark-600">
        <div class="mb-3 flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.headerOverride.title') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.headerOverride.hint') }}
            </p>
          </div>
          <button
            type="button"
            @click="headerOverrideEnabled = !headerOverrideEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              headerOverrideEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                headerOverrideEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>

        <div v-if="headerOverrideEnabled" class="space-y-3">
          <div class="rounded-lg bg-blue-50 p-3 dark:bg-blue-900/20">
            <p class="text-xs text-blue-700 dark:text-blue-400">
              <Icon name="exclamationCircle" size="sm" class="mr-1 inline" :stroke-width="2" />
              {{ t('admin.accounts.headerOverride.info') }}
            </p>
          </div>

          <HeaderOverrideEditor
            :rows="headerOverrideRows"
            @update:rows="headerOverrideRows = $event"
          />
        </div>
      </div>

      <!-- OpenAI/Grok OAuth Model Mapping (OAuth 类型没有 apikey 容器，需要独立的模型映射区域) -->
      <div
        v-if="(account.platform === 'openai' || account.platform === 'grok') && account.type === 'oauth'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <label class="input-label">{{ t('admin.accounts.modelRestriction') }}</label>

        <div
          v-if="isOpenAIModelRestrictionDisabled"
          class="mb-3 rounded-lg bg-amber-50 p-3 dark:bg-amber-900/20"
        >
          <p class="text-xs text-amber-700 dark:text-amber-400">
            {{ t('admin.accounts.openai.modelRestrictionDisabledByPassthrough') }}
          </p>
        </div>

        <template v-else>
          <!-- Mode Toggle -->
          <div class="mb-4 flex gap-2">
            <button
              type="button"
              @click="modelRestrictionMode = 'whitelist'"
              :class="[
                'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                modelRestrictionMode === 'whitelist'
                  ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
              ]"
            >
              {{ t('admin.accounts.modelWhitelist') }}
            </button>
            <button
              type="button"
              @click="modelRestrictionMode = 'mapping'"
              :class="[
                'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                modelRestrictionMode === 'mapping'
                  ? 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-400'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
              ]"
            >
              {{ t('admin.accounts.modelMapping') }}
            </button>
          </div>

          <!-- Whitelist Mode -->
          <div v-if="modelRestrictionMode === 'whitelist'">
            <ModelWhitelistSelector v-model="allowedModels" :platform="account?.platform || 'anthropic'" :account-id="account?.id" />
            <p class="text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.selectedModels', { count: allowedModels.length }) }}
              <span v-if="allowedModels.length === 0 && modelMappings.length === 0">{{
                t('admin.accounts.supportsAllModels')
              }}</span>
            </p>
          </div>

          <!-- Mapping Mode -->
          <div v-else>
            <div class="mb-3 rounded-lg bg-purple-50 p-3 dark:bg-purple-900/20">
              <p class="text-xs text-purple-700 dark:text-purple-400">
                {{ t('admin.accounts.mapRequestModels') }}
              </p>
            </div>

            <div v-if="modelMappings.length > 0" class="mb-3 space-y-2">
              <div
                v-for="(mapping, index) in modelMappings"
                :key="'oauth-' + getModelMappingKey(mapping)"
                class="flex items-center gap-2"
              >
                <input
                  v-model="mapping.from"
                  type="text"
                  class="input flex-1"
                  :placeholder="t('admin.accounts.requestModel')"
                />
                <svg
                  class="h-4 w-4 flex-shrink-0 text-gray-400"
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M14 5l7 7m0 0l-7 7m7-7H3"
                  />
                </svg>
                <input
                  v-model="mapping.to"
                  type="text"
                  class="input flex-1"
                  :placeholder="t('admin.accounts.actualModel')"
                />
                <button
                  type="button"
                  @click="removeModelMapping(index)"
                  class="rounded-lg p-2 text-red-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20"
                >
                  <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                    <path
                      stroke-linecap="round"
                      stroke-linejoin="round"
                      stroke-width="2"
                      d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                    />
                  </svg>
                </button>
              </div>
            </div>

            <button
              type="button"
              @click="addModelMapping"
              class="mb-3 w-full rounded-lg border-2 border-dashed border-gray-300 px-4 py-2 text-gray-600 transition-colors hover:border-gray-400 hover:text-gray-700 dark:border-dark-500 dark:text-gray-400 dark:hover:border-dark-400 dark:hover:text-gray-300"
            >
              + {{ t('admin.accounts.addMapping') }}
            </button>

            <!-- Quick Add Buttons -->
            <div class="flex flex-wrap gap-2">
              <button
                v-for="preset in presetMappings"
                :key="'oauth-' + preset.label"
                type="button"
                @click="addPresetMapping(preset.from, preset.to)"
                :class="['rounded-lg px-3 py-1 text-xs transition-colors', preset.color]"
              >
                + {{ preset.label }}
              </button>
            </div>
          </div>
        </template>
      </div>

      <!-- Upstream fields (only for upstream type) -->
      <div v-if="account.type === 'upstream'" class="space-y-4">
        <div>
          <label class="input-label">{{ t('admin.accounts.upstream.baseUrl') }}</label>
          <input
            v-model="editBaseUrl"
            type="text"
            class="input"
            placeholder="https://cloudcode-pa.googleapis.com"
          />
          <p class="input-hint">{{ t('admin.accounts.upstream.baseUrlHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.upstream.apiKey') }}</label>
          <input
            v-model="editApiKey"
            type="password"
            class="input font-mono"
            placeholder="sk-..."
          />
          <p class="input-hint">{{ t('admin.accounts.leaveEmptyToKeep') }}</p>
        </div>
      </div>

      <!-- Vertex Service Account -->
      <div v-if="(account.platform === 'gemini' || account.platform === 'anthropic') && account.type === 'service_account'" class="space-y-4">
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">Project ID</label>
            <input
              v-model="editVertexProjectId"
              type="text"
              class="input font-mono"
              readonly
              :placeholder="t('admin.accounts.vertexProjectIdPlaceholder')"
            />
            <p class="input-hint">{{ t('admin.accounts.vertexSaJsonEditHint') }}</p>
          </div>
          <div>
            <label class="input-label">Location</label>
            <select
              v-model="editVertexLocation"
              required
              class="input font-mono"
            >
              <optgroup
                v-for="group in VERTEX_LOCATION_OPTIONS"
                :key="group.label"
                :label="group.label"
              >
                <option
                  v-for="option in group.options"
                  :key="option.value"
                  :value="option.value"
                >
                  {{ option.label }}
                </option>
              </optgroup>
            </select>
            <p class="input-hint">{{ t('admin.accounts.vertexLocationHint') }}</p>
          </div>
        </div>

        <!-- Model Restriction Section for Service Account -->
        <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
          <label class="input-label">{{ t('admin.accounts.modelRestriction') }}</label>

          <!-- Mode Toggle -->
          <div class="mb-4 flex gap-2">
            <button
              type="button"
              @click="modelRestrictionMode = 'whitelist'"
              :class="[
                'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                modelRestrictionMode === 'whitelist'
                  ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
              ]"
            >
              <svg
                class="mr-1.5 inline h-4 w-4"
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
              >
                <path
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  stroke-width="2"
                  d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"
                />
              </svg>
              {{ t('admin.accounts.modelWhitelist') }}
            </button>
            <button
              type="button"
              @click="modelRestrictionMode = 'mapping'"
              :class="[
                'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                modelRestrictionMode === 'mapping'
                  ? 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-400'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
              ]"
            >
              <svg
                class="mr-1.5 inline h-4 w-4"
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
              >
                <path
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  stroke-width="2"
                  d="M8 7h12m0 0l-4-4m4 4l-4 4m0 6H4m0 0l4 4m-4-4l4-4"
                />
              </svg>
              {{ t('admin.accounts.modelMapping') }}
            </button>
          </div>

          <!-- Whitelist Mode -->
          <div v-if="modelRestrictionMode === 'whitelist'">
            <ModelWhitelistSelector v-model="allowedModels" :platform="account?.platform || 'anthropic'" :account-id="account?.id" />
            <p class="text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.selectedModels', { count: allowedModels.length }) }}
              <span v-if="allowedModels.length === 0 && modelMappings.length === 0">{{
                t('admin.accounts.supportsAllModels')
              }}</span>
            </p>
          </div>

          <!-- Mapping Mode -->
          <div v-else>
            <div class="mb-3 rounded-lg bg-purple-50 p-3 dark:bg-purple-900/20">
              <p class="text-xs text-purple-700 dark:text-purple-400">
                <svg
                  class="mr-1 inline h-4 w-4"
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z"
                  />
                </svg>
                {{ t('admin.accounts.mapRequestModels') }}
              </p>
            </div>

            <!-- Model Mapping List -->
            <div v-if="modelMappings.length > 0" class="mb-3 space-y-2">
              <div
                v-for="(mapping, index) in modelMappings"
                :key="getModelMappingKey(mapping)"
                class="flex items-center gap-2"
              >
                <input
                  v-model="mapping.from"
                  type="text"
                  class="input flex-1"
                  :placeholder="t('admin.accounts.requestModel')"
                />
                <svg
                  class="h-4 w-4 flex-shrink-0 text-gray-400"
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M14 5l7 7m0 0l-7 7m7-7H3"
                  />
                </svg>
                <input
                  v-model="mapping.to"
                  type="text"
                  class="input flex-1"
                  :placeholder="t('admin.accounts.actualModel')"
                />
                <button
                  type="button"
                  @click="removeModelMapping(index)"
                  class="rounded-lg p-2 text-red-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20"
                >
                  <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                    <path
                      stroke-linecap="round"
                      stroke-linejoin="round"
                      stroke-width="2"
                      d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                    />
                  </svg>
                </button>
              </div>
            </div>

            <button
              type="button"
              @click="addModelMapping"
              class="mb-3 w-full rounded-lg border-2 border-dashed border-gray-300 px-4 py-2 text-gray-600 transition-colors hover:border-gray-400 hover:text-gray-700 dark:border-dark-500 dark:text-gray-400 dark:hover:border-dark-400 dark:hover:text-gray-300"
            >
              <svg
                class="mr-1 inline h-4 w-4"
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
              >
                <path
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  stroke-width="2"
                  d="M12 4v16m8-8H4"
                />
              </svg>
              {{ t('admin.accounts.addMapping') }}
            </button>

            <!-- Quick Add Buttons -->
            <div class="flex flex-wrap gap-2">
              <button
                v-for="preset in presetMappings"
                :key="preset.label"
                type="button"
                @click="addPresetMapping(preset.from, preset.to)"
                :class="['rounded-lg px-3 py-1 text-xs transition-colors', preset.color]"
              >
                + {{ preset.label }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- Bedrock fields (for bedrock type, both SigV4 and API Key modes) -->
      <div v-if="account.type === 'bedrock'" class="space-y-4">
        <!-- SigV4 fields -->
        <template v-if="!isBedrockAPIKeyMode">
          <div>
            <label class="input-label">{{ t('admin.accounts.bedrockAccessKeyId') }}</label>
            <input
              v-model="editBedrockAccessKeyId"
              type="text"
              class="input font-mono"
              placeholder="AKIA..."
            />
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.bedrockSecretAccessKey') }}</label>
            <input
              v-model="editBedrockSecretAccessKey"
              type="password"
              class="input font-mono"
              :placeholder="t('admin.accounts.bedrockSecretKeyLeaveEmpty')"
            />
            <p class="input-hint">{{ t('admin.accounts.bedrockSecretKeyLeaveEmpty') }}</p>
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.bedrockSessionToken') }}</label>
            <input
              v-model="editBedrockSessionToken"
              type="password"
              class="input font-mono"
              :placeholder="t('admin.accounts.bedrockSecretKeyLeaveEmpty')"
            />
            <p class="input-hint">{{ t('admin.accounts.bedrockSessionTokenHint') }}</p>
          </div>
        </template>

        <!-- API Key field -->
        <div v-if="isBedrockAPIKeyMode">
          <label class="input-label">{{ t('admin.accounts.bedrockApiKeyInput') }}</label>
          <input
            v-model="editBedrockApiKeyValue"
            type="password"
            class="input font-mono"
            :placeholder="t('admin.accounts.bedrockApiKeyLeaveEmpty')"
          />
          <p class="input-hint">{{ t('admin.accounts.bedrockApiKeyLeaveEmpty') }}</p>
        </div>

        <!-- Shared: Region -->
        <div>
          <label class="input-label">{{ t('admin.accounts.bedrockRegion') }}</label>
          <input
            v-model="editBedrockRegion"
            type="text"
            class="input"
            placeholder="us-east-1"
          />
          <p class="input-hint">{{ t('admin.accounts.bedrockRegionHint') }}</p>
        </div>

        <!-- Shared: Force Global -->
        <div>
          <label class="flex items-center gap-2 cursor-pointer">
            <input
              v-model="editBedrockForceGlobal"
              type="checkbox"
              class="rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-500"
            />
            <span class="text-sm text-gray-700 dark:text-gray-300">{{ t('admin.accounts.bedrockForceGlobal') }}</span>
          </label>
          <p class="input-hint mt-1">{{ t('admin.accounts.bedrockForceGlobalHint') }}</p>
        </div>

        <!-- Model Restriction for Bedrock -->
        <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
          <label class="input-label">{{ t('admin.accounts.modelRestriction') }}</label>

          <!-- Mode Toggle -->
          <div class="mb-4 flex gap-2">
            <button
              type="button"
              @click="modelRestrictionMode = 'whitelist'"
              :class="[
                'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                modelRestrictionMode === 'whitelist'
                  ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
              ]"
            >
              {{ t('admin.accounts.modelWhitelist') }}
            </button>
            <button
              type="button"
              @click="modelRestrictionMode = 'mapping'"
              :class="[
                'flex-1 rounded-lg px-4 py-2 text-sm font-medium transition-all',
                modelRestrictionMode === 'mapping'
                  ? 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-400'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
              ]"
            >
              {{ t('admin.accounts.modelMapping') }}
            </button>
          </div>

          <!-- Whitelist Mode -->
          <div v-if="modelRestrictionMode === 'whitelist'">
            <ModelWhitelistSelector v-model="allowedModels" platform="anthropic" />
            <p class="text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.selectedModels', { count: allowedModels.length }) }}
              <span v-if="allowedModels.length === 0 && modelMappings.length === 0">{{ t('admin.accounts.supportsAllModels') }}</span>
            </p>
          </div>

          <!-- Mapping Mode -->
          <div v-else class="space-y-3">
            <div v-for="(mapping, index) in modelMappings" :key="getModelMappingKey(mapping)" class="flex items-center gap-2">
              <input v-model="mapping.from" type="text" class="input flex-1" :placeholder="t('admin.accounts.fromModel')" />
              <span class="text-gray-400">→</span>
              <input v-model="mapping.to" type="text" class="input flex-1" :placeholder="t('admin.accounts.toModel')" />
              <button type="button" @click="modelMappings.splice(index, 1)" class="text-red-500 hover:text-red-700">
                <Icon name="trash" size="sm" />
              </button>
            </div>
            <button type="button" @click="modelMappings.push({ from: '', to: '' })" class="btn btn-secondary text-sm">
              + {{ t('admin.accounts.addMapping') }}
            </button>
            <!-- Bedrock Preset Mappings -->
            <div class="flex flex-wrap gap-2">
              <button
                v-for="preset in bedrockPresets"
                :key="preset.from"
                type="button"
                @click="modelMappings.push({ from: preset.from, to: preset.to })"
                :class="['rounded-lg px-3 py-1 text-xs transition-colors', preset.color]"
              >
                + {{ preset.label }}
              </button>
            </div>
          </div>
        </div>

        <!-- Pool Mode Section for Bedrock -->
        <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
          <div class="mb-3 flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.poolMode') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.poolModeHint') }}
              </p>
            </div>
            <button
              type="button"
              @click="poolModeEnabled = !poolModeEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                poolModeEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  poolModeEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          <div v-if="poolModeEnabled" class="rounded-lg bg-blue-50 p-3 dark:bg-blue-900/20">
            <p class="text-xs text-blue-700 dark:text-blue-400">
              <Icon name="exclamationCircle" size="sm" class="mr-1 inline" :stroke-width="2" />
              {{ t('admin.accounts.poolModeInfo') }}
            </p>
          </div>
          <div v-if="poolModeEnabled" class="mt-3">
            <label class="input-label">{{ t('admin.accounts.poolModeRetryCount') }}</label>
            <input
              v-model.number="poolModeRetryCount"
              type="number"
              min="0"
              :max="MAX_POOL_MODE_RETRY_COUNT"
              step="1"
              class="input"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{
                t('admin.accounts.poolModeRetryCountHint', {
                  default: DEFAULT_POOL_MODE_RETRY_COUNT,
                  max: MAX_POOL_MODE_RETRY_COUNT
                })
              }}
            </p>
          </div>
          <div v-if="poolModeEnabled" class="mt-3">
            <label class="input-label">{{ t('admin.accounts.poolModeRetryStatusCodes') }}</label>
            <input
              v-model="poolModeRetryStatusCodesInput"
              type="text"
              class="input"
              :placeholder="DEFAULT_POOL_MODE_RETRY_STATUS_CODES.join(', ')"
            />
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.poolModeRetryStatusCodesHint', { default: DEFAULT_POOL_MODE_RETRY_STATUS_CODES.join(', ') }) }}
            </p>
          </div>
        </div>
      </div>

      <div
        v-if="account.platform === 'antigravity' && account.type === 'oauth'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <label class="input-label">{{ t('admin.accounts.antigravityProjectIdLabel') }}</label>
        <input
          v-model="antigravityProjectId"
          data-testid="antigravity-project-id-input"
          type="text"
          class="input font-mono"
          :placeholder="t('admin.accounts.antigravityProjectIdPlaceholder')"
        />
        <p class="input-hint">{{ t('admin.accounts.antigravityProjectIdHint') }}</p>
      </div>

      <!-- Antigravity model restriction (applies to all antigravity types) -->
      <!-- Antigravity 只支持模型映射模式，不支持白名单模式 -->
      <div v-if="account.platform === 'antigravity'" class="border-t border-gray-200 pt-4 dark:border-dark-600">
        <label class="input-label">{{ t('admin.accounts.modelRestriction') }}</label>

        <!-- Mapping Mode Only (no toggle for Antigravity) -->
        <div>
          <div class="mb-3 rounded-lg bg-purple-50 p-3 dark:bg-purple-900/20">
            <p class="text-xs text-purple-700 dark:text-purple-400">{{ t('admin.accounts.mapRequestModels') }}</p>
          </div>

          <div class="mb-3 flex flex-wrap gap-2">
            <button
              type="button"
              @click="syncAntigravityUpstreamModels"
              :disabled="isSyncingAntigravityUpstream || !account?.id"
              class="rounded-lg border border-emerald-200 px-3 py-1.5 text-sm text-emerald-600 hover:bg-emerald-50 disabled:cursor-not-allowed disabled:opacity-60 dark:border-emerald-800 dark:text-emerald-400 dark:hover:bg-emerald-900/30"
            >
              {{ isSyncingAntigravityUpstream ? t('admin.accounts.syncUpstreamModelsLoading') : t('admin.accounts.syncUpstreamModels') }}
            </button>
          </div>

          <div v-if="antigravityModelMappings.length > 0" class="mb-3 space-y-2">
            <div
              v-for="(mapping, index) in antigravityModelMappings"
              :key="getAntigravityModelMappingKey(mapping)"
              class="space-y-1"
            >
              <div class="flex items-center gap-2">
                <input
                  v-model="mapping.from"
                  type="text"
                  :class="[
                    'input flex-1',
                    !isValidWildcardPattern(mapping.from) ? 'border-red-500 dark:border-red-500' : '',
                    mapping.to.includes('*') ? '' : ''
                  ]"
                  :placeholder="t('admin.accounts.requestModel')"
                />
                <svg class="h-4 w-4 flex-shrink-0 text-gray-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M14 5l7 7m0 0l-7 7m7-7H3" />
                </svg>
                <input
                  v-model="mapping.to"
                  type="text"
                  :class="[
                    'input flex-1',
                    mapping.to.includes('*') ? 'border-red-500 dark:border-red-500' : ''
                  ]"
                  :placeholder="t('admin.accounts.actualModel')"
                />
                <button
                  type="button"
                  @click="removeAntigravityModelMapping(index)"
                  class="rounded-lg p-2 text-red-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20"
                >
                  <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                    <path
                      stroke-linecap="round"
                      stroke-linejoin="round"
                      stroke-width="2"
                      d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16"
                    />
                  </svg>
                </button>
              </div>
              <!-- 校验错误提示 -->
              <p v-if="!isValidWildcardPattern(mapping.from)" class="text-xs text-red-500">
                {{ t('admin.accounts.wildcardOnlyAtEnd') }}
              </p>
              <p v-if="mapping.to.includes('*')" class="text-xs text-red-500">
                {{ t('admin.accounts.targetNoWildcard') }}
              </p>
            </div>
          </div>

          <button
            type="button"
            @click="addAntigravityModelMapping"
            class="mb-3 w-full rounded-lg border-2 border-dashed border-gray-300 px-4 py-2 text-gray-600 transition-colors hover:border-gray-400 hover:text-gray-700 dark:border-dark-500 dark:text-gray-400 dark:hover:border-dark-400 dark:hover:text-gray-300"
          >
            <svg class="mr-1 inline h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4" />
            </svg>
            {{ t('admin.accounts.addMapping') }}
          </button>

          <div class="flex flex-wrap gap-2">
            <button
              v-for="preset in antigravityPresetMappings"
              :key="preset.label"
              type="button"
              @click="addAntigravityPresetMapping(preset.from, preset.to)"
              :class="['rounded-lg px-3 py-1 text-xs transition-colors', preset.color]"
            >
              + {{ preset.label }}
            </button>
          </div>
        </div>
      </div>

      <!-- Temp Unschedulable Rules -->
      <div class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4">
        <div class="mb-3 flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.tempUnschedulable.title') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.tempUnschedulable.hint') }}
            </p>
          </div>
          <button
            type="button"
            @click="tempUnschedEnabled = !tempUnschedEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              tempUnschedEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                tempUnschedEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>

        <div v-if="tempUnschedEnabled" class="space-y-3">
          <div class="rounded-lg bg-blue-50 p-3 dark:bg-blue-900/20">
            <p class="text-xs text-blue-700 dark:text-blue-400">
              <Icon name="exclamationTriangle" size="sm" class="mr-1 inline" :stroke-width="2" />
              {{ t('admin.accounts.tempUnschedulable.notice') }}
            </p>
          </div>

          <div class="flex flex-wrap gap-2">
            <button
              v-for="preset in tempUnschedPresets"
              :key="preset.label"
              type="button"
              @click="addTempUnschedRule(preset.rule)"
              class="rounded-lg bg-gray-100 px-3 py-1.5 text-xs font-medium text-gray-600 transition-colors hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-300 dark:hover:bg-dark-500"
            >
              + {{ preset.label }}
            </button>
          </div>

          <div v-if="tempUnschedRules.length > 0" class="space-y-3">
            <div
              v-for="(rule, index) in tempUnschedRules"
              :key="getTempUnschedRuleKey(rule)"
              class="rounded-lg border border-gray-200 p-3 dark:border-dark-600"
            >
              <div class="mb-2 flex items-center justify-between">
                <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
                  {{ t('admin.accounts.tempUnschedulable.ruleIndex', { index: index + 1 }) }}
                </span>
                <div class="flex items-center gap-2">
                  <button
                    type="button"
                    :disabled="index === 0"
                    @click="moveTempUnschedRule(index, -1)"
                    class="rounded p-1 text-gray-400 transition-colors hover:text-gray-600 disabled:cursor-not-allowed disabled:opacity-40 dark:hover:text-gray-200"
                  >
                    <Icon name="chevronUp" size="sm" :stroke-width="2" />
                  </button>
                  <button
                    type="button"
                    :disabled="index === tempUnschedRules.length - 1"
                    @click="moveTempUnschedRule(index, 1)"
                    class="rounded p-1 text-gray-400 transition-colors hover:text-gray-600 disabled:cursor-not-allowed disabled:opacity-40 dark:hover:text-gray-200"
                  >
                    <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                      <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7" />
                    </svg>
                  </button>
                  <button
                    type="button"
                    @click="removeTempUnschedRule(index)"
                    class="rounded p-1 text-red-500 transition-colors hover:text-red-600"
                  >
                    <Icon name="x" size="sm" :stroke-width="2" />
                  </button>
                </div>
              </div>

              <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label class="input-label">{{ t('admin.accounts.tempUnschedulable.errorCode') }}</label>
                  <input
                    v-model.number="rule.error_code"
                    type="number"
                    min="100"
                    max="599"
                    class="input"
                    :placeholder="t('admin.accounts.tempUnschedulable.errorCodePlaceholder')"
                  />
                </div>
                <div>
                  <label class="input-label">{{ t('admin.accounts.tempUnschedulable.durationMinutes') }}</label>
                  <input
                    v-model.number="rule.duration_minutes"
                    type="number"
                    min="1"
                    class="input"
                    :placeholder="t('admin.accounts.tempUnschedulable.durationPlaceholder')"
                  />
                </div>
                <div class="sm:col-span-2">
                  <label class="input-label">{{ t('admin.accounts.tempUnschedulable.keywords') }}</label>
                  <input
                    v-model="rule.keywords"
                    type="text"
                    class="input"
                    :placeholder="t('admin.accounts.tempUnschedulable.keywordsPlaceholder')"
                  />
                  <p class="input-hint">{{ t('admin.accounts.tempUnschedulable.keywordsHint') }}</p>
                </div>
                <div class="sm:col-span-2">
                  <label class="input-label">{{ t('admin.accounts.tempUnschedulable.description') }}</label>
                  <input
                    v-model="rule.description"
                    type="text"
                    class="input"
                    :placeholder="t('admin.accounts.tempUnschedulable.descriptionPlaceholder')"
                  />
                </div>
              </div>
            </div>
          </div>

          <button
            type="button"
            @click="addTempUnschedRule()"
            class="w-full rounded-lg border-2 border-dashed border-gray-300 px-4 py-2 text-sm text-gray-600 transition-colors hover:border-gray-400 hover:text-gray-700 dark:border-dark-500 dark:text-gray-400 dark:hover:border-dark-400 dark:hover:text-gray-300"
          >
            <svg
              class="mr-1 inline h-4 w-4"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
            >
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 4v16m8-8H4" />
            </svg>
            {{ t('admin.accounts.tempUnschedulable.addRule') }}
          </button>
        </div>
      </div>


      <div
        v-if="supportsAccountSchedulingThresholdOverride"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
        data-testid="account-scheduling-threshold-section"
      >
        <div class="mb-3 flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.accountSchedulingThresholdOverride') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.accountSchedulingThresholdOverrideHint') }}
            </p>
          </div>
          <input
            v-model="accountSchedulingThresholdOverrideEnabled"
            data-testid="account-scheduling-threshold-override-enabled"
            type="checkbox"
            class="h-4 w-4 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
          />
        </div>
        <div v-if="accountSchedulingThresholdOverrideEnabled">
          <label class="input-label">{{ t('admin.accounts.accountSchedulingThresholdOverrideValue') }}</label>
          <input
            v-model.number="accountSchedulingThresholdOverrideValue"
            data-testid="account-scheduling-threshold-override-value"
            type="number"
            min="1"
            max="100"
            class="input"
          />
          <p class="input-hint">{{ t('admin.accounts.accountSchedulingThresholdOverrideDisabledHint') }}</p>
        </div>
      </div>

      <!-- Intercept Warmup Requests (Anthropic/Antigravity) -->
      <div
        v-if="account?.platform === 'anthropic' || account?.platform === 'antigravity'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{
              t('admin.accounts.interceptWarmupRequests')
            }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.interceptWarmupRequestsDesc') }}
            </p>
          </div>
          <button
            type="button"
            @click="interceptWarmupRequests = !interceptWarmupRequests"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              interceptWarmupRequests ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                interceptWarmupRequests ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
      </div>

      <div v-if="!isSparkShadow">
        <label class="input-label">{{ t('admin.accounts.proxy') }}</label>
        <ProxySelector v-model="form.proxy_id" :proxies="proxies" />
      </div>

      <UpstreamRequestIdHeaderField
        v-model="upstreamRequestIdHeader"
        :platform="account.platform"
        :type="account.type"
      />

      <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <div>
          <label class="input-label">{{ t('admin.accounts.concurrency') }}</label>
          <input v-model.number="form.concurrency" type="number" min="1" class="input"
            @input="form.concurrency = Math.max(1, form.concurrency || 1)" />
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.loadFactor') }}</label>
          <input v-model.number="form.load_factor" type="number" min="1"
            class="input" :placeholder="String(form.concurrency || 1)"
            @input="form.load_factor = (form.load_factor &amp;&amp; form.load_factor >= 1) ? form.load_factor : null" />
          <p class="input-hint">{{ t('admin.accounts.loadFactorHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.priority') }}</label>
          <input
            v-model.number="form.priority"
            type="number"
            min="1"
            class="input"
            data-tour="account-form-priority"
          />
          <p class="input-hint">{{ t('admin.accounts.priorityHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.billingRateMultiplier') }}</label>
          <input
            v-model.number="form.rate_multiplier"
            type="number"
            min="0"
            step="0.001"
            class="input disabled:cursor-not-allowed disabled:opacity-60"
            data-testid="account-rate-multiplier"
            :disabled="upstreamBillingRateSyncEnabled"
          />
          <p class="input-hint">
            {{
              t(
                upstreamBillingRateSyncEnabled
                  ? 'admin.accounts.upstreamBilling.syncRateManagedHint'
                  : 'admin.accounts.billingRateMultiplierHint'
              )
            }}
          </p>
          <div
            v-if="account?.type === 'apikey'"
            class="mt-3 flex items-center justify-between gap-3"
          >
            <div class="min-w-0">
              <p class="text-xs font-medium text-gray-700 dark:text-gray-200">
                {{ t('admin.accounts.upstreamBilling.syncRate') }}
              </p>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.upstreamBilling.syncRateHint') }}
              </p>
            </div>
            <Toggle
              :model-value="upstreamBillingRateSyncEnabled"
              data-testid="upstream-billing-rate-sync"
              :aria-label="t('admin.accounts.upstreamBilling.syncRate')"
              @update:model-value="handleUpstreamBillingRateSyncChange"
            />
          </div>
        </div>
      </div>
      <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
        <label class="input-label">{{ t('admin.accounts.expiresAt') }}</label>
        <input v-model="expiresAtInput" type="datetime-local" class="input" />
        <div class="mt-2 flex gap-2">
          <button type="button" class="btn btn-secondary btn-sm" @click="form.expires_at = getAccountExpiryTimestamp(1)">
            {{ t('payment.oneMonth') }}
          </button>
          <button type="button" class="btn btn-secondary btn-sm" @click="form.expires_at = getAccountExpiryTimestamp(12)">
            {{ t('payment.oneYear') }}
          </button>
        </div>
        <p class="input-hint">
          {{ t('admin.accounts.expiresAtHint') }}
          {{ t('admin.accounts.expiresAtTimezoneHint', { timezone: browserTimeZone }) }}
        </p>
      </div>

      <!-- OpenAI 自动透传开关（OAuth/API Key） -->
      <div
        v-if="account?.platform === 'openai' && (account?.type === 'oauth' || account?.type === 'setup-token' || account?.type === 'apikey')"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.openai.oauthPassthrough') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.oauthPassthroughDesc') }}
            </p>
          </div>
          <button
            type="button"
            @click="openaiPassthroughEnabled = !openaiPassthroughEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              openaiPassthroughEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                openaiPassthroughEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
      </div>

      <!-- OpenAI Codex namespace 工具摊平（兼容开关，仅 OAuth） -->
      <div
        v-if="account?.platform === 'openai' && account?.type === 'oauth'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.openai.flattenNamespaces') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.flattenNamespacesDesc') }}
            </p>
          </div>
          <button
            type="button"
            data-testid="edit-openai-flatten-namespaces-toggle"
            @click="openaiFlattenNamespacesEnabled = !openaiFlattenNamespacesEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              openaiFlattenNamespacesEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                openaiFlattenNamespacesEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
      </div>

      <!-- OpenAI Codex hosted image_generation bridge policy -->
      <div
        v-if="account?.platform === 'openai' && (account?.type === 'oauth' || account?.type === 'setup-token' || account?.type === 'apikey')"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="overflow-hidden rounded-lg border border-sky-100 bg-sky-50/60 shadow-sm dark:border-sky-900/50 dark:bg-sky-950/20">
          <div class="flex items-start gap-3 px-4 py-3">
            <div class="mt-0.5 flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-white text-sky-600 shadow-sm ring-1 ring-sky-100 dark:bg-dark-800 dark:text-sky-300 dark:ring-sky-900/60">
              <Icon name="sparkles" size="sm" />
            </div>
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <label class="input-label mb-0">{{ t('admin.accounts.openai.codexImageTool') }}</label>
                <span
                  class="rounded-full px-2 py-0.5 text-[11px] font-medium"
                  :class="codexImageToolBadgeClass"
                >
                  {{ codexImageToolBadgeLabel }}
                </span>
              </div>
              <p class="mt-1 text-xs leading-5 text-slate-600 dark:text-slate-300">
                {{ t('admin.accounts.openai.codexImageToolDesc') }}
              </p>
            </div>
          </div>
          <div class="border-t border-sky-100 bg-white/70 p-2 dark:border-sky-900/50 dark:bg-dark-800/70">
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <button
                v-for="option in codexImageToolOptions"
                :key="option.value"
                type="button"
                :data-testid="`codex-image-tool-${option.value}`"
                @click="codexImageToolMode = option.value"
                :class="[
                  'group flex min-h-[62px] items-start gap-2 rounded-md border px-3 py-2 text-left transition-all',
                  codexImageToolMode === option.value
                    ? option.selectedCardClass
                    : 'border-transparent bg-transparent text-slate-600 hover:border-gray-200 hover:bg-gray-50 dark:text-slate-300 dark:hover:border-dark-500 dark:hover:bg-dark-700'
                ]"
              >
                <span
                  :class="[
                    'mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full border transition-colors',
                    codexImageToolMode === option.value
                      ? option.selectedDotClass
                      : 'border-gray-300 text-transparent group-hover:border-gray-400 dark:border-dark-500'
                  ]"
                >
                  <Icon name="check" size="xs" :stroke-width="2" />
                </span>
                <span class="min-w-0">
                  <span class="block text-sm font-medium">{{ option.label }}</span>
                  <span class="mt-0.5 block text-xs leading-4 text-slate-500 dark:text-slate-400">{{ option.description }}</span>
                </span>
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- OpenAI WS Mode 三态（off/ctx_pool/passthrough） -->
      <div
        v-if="account?.platform === 'openai' && (account?.type === 'oauth' || account?.type === 'setup-token' || account?.type === 'apikey')"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.openai.wsMode') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.wsModeDesc') }}
            </p>
            <p v-if="openAIWSModeHintKey" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t(openAIWSModeHintKey) }}
            </p>
          </div>
          <div class="w-52">
            <Select v-model="openaiResponsesWebSocketV2Mode" data-testid="edit-openai-ws-mode-select" :options="openAIWSModeOptions" />
          </div>
        </div>
      </div>

      <!-- OpenAI APIKey Responses API support mode -->
      <div
        v-if="account?.platform === 'openai' && account?.type === 'apikey'"
        class="space-y-4 border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between gap-4">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.openai.responsesMode') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.responsesModeDesc') }}
            </p>
          </div>
          <div class="w-56">
            <Select
              v-model="openAIResponsesMode"
              :options="openAIResponsesModeOptions"
              :disabled="!openAITextGenerationCapabilityEnabled"
              data-testid="openai-responses-mode-select"
            />
          </div>
        </div>
        <div
          v-if="openAITextGenerationCapabilityEnabled"
          class="rounded-lg bg-gray-50 px-3 py-2 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300"
        >
          <span class="font-medium">{{ t(openAIResponsesStatusKey) }}</span>
        </div>
        <div
          v-else
          class="rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:bg-amber-900/20 dark:text-amber-300"
          data-testid="openai-responses-mode-not-applicable"
        >
          {{ t('admin.accounts.openai.responsesModeTextDisabledHint') }}
        </div>
        <div>
          <label class="input-label mb-2 block">{{ t('admin.accounts.openai.endpointCapabilities') }}</label>
          <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <label
              v-for="option in openAIEndpointCapabilityOptions"
              :key="option.value"
              class="flex cursor-pointer items-center gap-2 rounded-lg border border-gray-200 px-3 py-2 text-sm dark:border-dark-600"
            >
              <input
                type="checkbox"
                class="rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-dark-500"
                :data-testid="`openai-endpoint-capability-${option.value}`"
                :checked="openAIEndpointCapabilities.includes(option.value)"
                @change="toggleOpenAIEndpointCapability(option.value, $event)"
              />
              <span class="text-gray-700 dark:text-gray-200">{{ option.label }}</span>
            </label>
          </div>
          <p class="input-hint">{{ t('admin.accounts.openai.endpointCapabilitiesDesc') }}</p>
        </div>
      </div>

      <!-- OpenAI APIKey images: backfill b64_json from url -->
      <div
        v-if="account?.platform === 'openai' && account?.type === 'apikey'"
        class="flex items-center justify-between gap-4 border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div>
          <label class="input-label mb-0">{{ t('admin.accounts.openai.imagesUrlToB64Json') }}</label>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.openai.imagesUrlToB64JsonDesc') }}
          </p>
        </div>
        <button
          type="button"
          data-testid="openai-images-url-to-b64-json-toggle"
          role="switch"
          :aria-checked="openAIImagesUrlToB64JsonEnabled"
          @click="openAIImagesUrlToB64JsonEnabled = !openAIImagesUrlToB64JsonEnabled"
          :class="[
            'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
            openAIImagesUrlToB64JsonEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
          ]"
        >
          <span
            :class="[
              'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
              openAIImagesUrlToB64JsonEnabled ? 'translate-x-5' : 'translate-x-0'
            ]"
          />
        </button>
      </div>

      <!-- WorkBuddy / Trae 凭据为 token 无 api_key，后端不具备探测资格：隐藏开关且不提交该字段 -->
      <div
        v-if="account?.type === 'apikey' && account?.platform !== 'workbuddy' && account?.platform !== 'trae'"
        class="flex items-center justify-between gap-4 border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div>
          <label class="input-label mb-0">{{ t('admin.accounts.upstreamBilling.autoProbe') }}</label>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.upstreamBilling.autoProbeHint') }}
          </p>
        </div>
        <Toggle
          :model-value="upstreamBillingAutoProbeEnabled"
          data-testid="upstream-billing-auto-probe"
          :aria-label="t('admin.accounts.upstreamBilling.autoProbe')"
          @update:model-value="handleUpstreamBillingAutoProbeChange"
        />
      </div>

      <OllamaCloudUsageSettings
        v-if="account?.ollama_cloud_usage?.eligible"
        :account="account"
        @updated="handleOllamaCloudUsageUpdated"
      />

      <!-- Anthropic API Key 自动透传开关 -->
      <div
        v-if="account?.platform === 'anthropic' && account?.type === 'apikey'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.anthropic.apiKeyPassthrough') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.anthropic.apiKeyPassthroughDesc') }}
            </p>
          </div>
          <button
            type="button"
            @click="anthropicPassthroughEnabled = !anthropicPassthroughEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              anthropicPassthroughEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                anthropicPassthroughEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
      </div>

      <div
        v-if="account?.platform === 'anthropic' && account?.type === 'apikey'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between gap-4">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.anthropic.apiKeyAuthScheme') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.anthropic.apiKeyAuthSchemeDesc') }}
            </p>
          </div>
          <select v-model="anthropicAPIKeyAuthScheme" class="input w-52 text-sm">
            <option value="x_api_key">{{ t('admin.accounts.anthropic.apiKeyAuthSchemeXApiKey') }}</option>
            <option value="authorization_bearer">{{ t('admin.accounts.anthropic.apiKeyAuthSchemeBearer') }}</option>
          </select>
        </div>
      </div>

      <!-- Anthropic API Key: Web Search Emulation (hidden when global disabled) -->
      <div
        v-if="account?.platform === 'anthropic' && account?.type === 'apikey' && webSearchGlobalEnabled"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.anthropic.webSearchEmulation') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.anthropic.webSearchEmulationDesc') }}
            </p>
          </div>
          <select v-model="webSearchEmulationMode" class="input w-24 text-sm">
            <option value="default">{{ t('admin.accounts.anthropic.webSearchDefault') }}</option>
            <option value="enabled">{{ t('admin.accounts.anthropic.webSearchEnabled') }}</option>
            <option value="disabled">{{ t('admin.accounts.anthropic.webSearchDisabled') }}</option>
          </select>
        </div>
      </div>

      <!-- 配额控制 (Anthropic apikey/bedrock: 配额限制 + 亲和) -->
      <div
        v-if="account?.platform === 'anthropic' && (account?.type === 'apikey' || account?.type === 'bedrock')"
        class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4"
      >
        <div class="mb-3">
          <h3 class="input-label mb-0 text-base font-semibold">{{ t('admin.accounts.quotaControl.title') }}</h3>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.quotaControl.hint') }}
          </p>
        </div>
        <QuotaLimitCard
          :totalLimit="editQuotaLimit"
          :dailyLimit="editQuotaDailyLimit"
          :weeklyLimit="editQuotaWeeklyLimit"
          :dailyResetMode="editDailyResetMode"
          :dailyResetHour="editDailyResetHour"
          :weeklyResetMode="editWeeklyResetMode"
          :weeklyResetDay="editWeeklyResetDay"
          :weeklyResetHour="editWeeklyResetHour"
          :resetTimezone="editResetTimezone"
          :quotaNotifyGlobalEnabled="quotaNotifyGlobalEnabled"
          :quotaNotifyDailyEnabled="quotaNotifyState.daily.enabled"
          :quotaNotifyDailyThreshold="quotaNotifyState.daily.threshold"
          :quotaNotifyDailyThresholdType="quotaNotifyState.daily.thresholdType"
          :quotaNotifyWeeklyEnabled="quotaNotifyState.weekly.enabled"
          :quotaNotifyWeeklyThreshold="quotaNotifyState.weekly.threshold"
          :quotaNotifyWeeklyThresholdType="quotaNotifyState.weekly.thresholdType"
          :quotaNotifyTotalEnabled="quotaNotifyState.total.enabled"
          :quotaNotifyTotalThreshold="quotaNotifyState.total.threshold"
          :quotaNotifyTotalThresholdType="quotaNotifyState.total.thresholdType"
          @update:totalLimit="editQuotaLimit = $event"
          @update:dailyLimit="editQuotaDailyLimit = $event"
          @update:weeklyLimit="editQuotaWeeklyLimit = $event"
          @update:dailyResetMode="editDailyResetMode = $event"
          @update:dailyResetHour="editDailyResetHour = $event"
          @update:weeklyResetMode="editWeeklyResetMode = $event"
          @update:weeklyResetDay="editWeeklyResetDay = $event"
          @update:weeklyResetHour="editWeeklyResetHour = $event"
          @update:resetTimezone="editResetTimezone = $event"
          @update:quotaNotifyDailyEnabled="quotaNotifyState.daily.enabled = $event"
          @update:quotaNotifyDailyThreshold="quotaNotifyState.daily.threshold = $event"
          @update:quotaNotifyDailyThresholdType="quotaNotifyState.daily.thresholdType = $event"
          @update:quotaNotifyWeeklyEnabled="quotaNotifyState.weekly.enabled = $event"
          @update:quotaNotifyWeeklyThreshold="quotaNotifyState.weekly.threshold = $event"
          @update:quotaNotifyWeeklyThresholdType="quotaNotifyState.weekly.thresholdType = $event"
          @update:quotaNotifyTotalEnabled="quotaNotifyState.total.enabled = $event"
          @update:quotaNotifyTotalThreshold="quotaNotifyState.total.threshold = $event"
          @update:quotaNotifyTotalThresholdType="quotaNotifyState.total.thresholdType = $event"
        />
      </div>
      <!-- 配额控制 (非 Anthropic apikey/bedrock) -->
      <div
        v-else-if="account?.type === 'apikey' || account?.type === 'bedrock'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4"
      >
        <div class="mb-3">
          <h3 class="input-label mb-0 text-base font-semibold">{{ t('admin.accounts.quotaControl.title') }}</h3>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.quotaLimitHint') }}
          </p>
        </div>
        <QuotaLimitCard
          :totalLimit="editQuotaLimit"
          :dailyLimit="editQuotaDailyLimit"
          :weeklyLimit="editQuotaWeeklyLimit"
          :dailyResetMode="editDailyResetMode"
          :dailyResetHour="editDailyResetHour"
          :weeklyResetMode="editWeeklyResetMode"
          :weeklyResetDay="editWeeklyResetDay"
          :weeklyResetHour="editWeeklyResetHour"
          :resetTimezone="editResetTimezone"
          :quotaNotifyGlobalEnabled="quotaNotifyGlobalEnabled"
          :quotaNotifyDailyEnabled="quotaNotifyState.daily.enabled"
          :quotaNotifyDailyThreshold="quotaNotifyState.daily.threshold"
          :quotaNotifyDailyThresholdType="quotaNotifyState.daily.thresholdType"
          :quotaNotifyWeeklyEnabled="quotaNotifyState.weekly.enabled"
          :quotaNotifyWeeklyThreshold="quotaNotifyState.weekly.threshold"
          :quotaNotifyWeeklyThresholdType="quotaNotifyState.weekly.thresholdType"
          :quotaNotifyTotalEnabled="quotaNotifyState.total.enabled"
          :quotaNotifyTotalThreshold="quotaNotifyState.total.threshold"
          :quotaNotifyTotalThresholdType="quotaNotifyState.total.thresholdType"
          @update:totalLimit="editQuotaLimit = $event"
          @update:dailyLimit="editQuotaDailyLimit = $event"
          @update:weeklyLimit="editQuotaWeeklyLimit = $event"
          @update:dailyResetMode="editDailyResetMode = $event"
          @update:dailyResetHour="editDailyResetHour = $event"
          @update:weeklyResetMode="editWeeklyResetMode = $event"
          @update:weeklyResetDay="editWeeklyResetDay = $event"
          @update:weeklyResetHour="editWeeklyResetHour = $event"
          @update:resetTimezone="editResetTimezone = $event"
          @update:quotaNotifyDailyEnabled="quotaNotifyState.daily.enabled = $event"
          @update:quotaNotifyDailyThreshold="quotaNotifyState.daily.threshold = $event"
          @update:quotaNotifyDailyThresholdType="quotaNotifyState.daily.thresholdType = $event"
          @update:quotaNotifyWeeklyEnabled="quotaNotifyState.weekly.enabled = $event"
          @update:quotaNotifyWeeklyThreshold="quotaNotifyState.weekly.threshold = $event"
          @update:quotaNotifyWeeklyThresholdType="quotaNotifyState.weekly.thresholdType = $event"
          @update:quotaNotifyTotalEnabled="quotaNotifyState.total.enabled = $event"
          @update:quotaNotifyTotalThreshold="quotaNotifyState.total.threshold = $event"
          @update:quotaNotifyTotalThresholdType="quotaNotifyState.total.thresholdType = $event"
        />
      </div>

      <!-- OpenAI API 长上下文计费开关 -->
      <div
        v-if="account?.platform === 'openai' && !isSparkShadow && !hideAccountLongContextBilling && (account?.type === 'oauth' || account?.type === 'setup-token' || account?.type === 'apikey')"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between gap-4">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.openai.longContextBilling') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.longContextBillingDesc') }}
            </p>
          </div>
          <button
            type="button"
            data-testid="openai-long-context-billing-toggle"
            role="switch"
            :aria-checked="openAILongContextBillingEnabled"
            @click="openAILongContextBillingEnabled = !openAILongContextBillingEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              openAILongContextBillingEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                openAILongContextBillingEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
      </div>

      <div
        v-if="account?.platform === 'openai' && (account?.type === 'oauth' || account?.type === 'setup-token')"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.openai.codexCLIOnly') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.codexCLIOnlyDesc') }}
            </p>
          </div>
          <button
            type="button"
            @click="codexCLIOnlyEnabled = !codexCLIOnlyEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              codexCLIOnlyEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                codexCLIOnlyEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
        <div
          v-if="codexCLIOnlyEnabled"
          class="mt-4 flex items-center justify-between border-l-2 border-gray-200 pl-4 dark:border-dark-600"
        >
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.openai.codexCLIOnlyAppServer') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.codexCLIOnlyAppServerDesc') }}
            </p>
          </div>
          <button
            type="button"
            @click="codexCLIOnlyAppServerEnabled = !codexCLIOnlyAppServerEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              codexCLIOnlyAppServerEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                codexCLIOnlyAppServerEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
      </div>

      <!-- Codex 指纹收敛模式（仅 OpenAI OAuth） -->
      <div
        v-if="account?.platform === 'openai' && account?.type === 'oauth'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <label class="input-label mb-0">{{ t('admin.accounts.openai.codexFingerprintMode') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.codexFingerprintModeDesc') }}
            </p>
          </div>
          <div class="w-52 flex-shrink-0">
            <Select v-model="codexFingerprintMode" data-testid="edit-codex-fingerprint-mode-select" :options="codexFingerprintModeOptions" />
          </div>
        </div>
      </div>

      <!-- OpenAI 订阅档位手动覆盖（Plus/Pro/Free），仅 OAuth 非影子账号 -->
      <div
        v-if="account?.platform === 'openai' && account?.type === 'oauth' && !isSparkShadow"
        class="border-t border-gray-200 pt-4 dark:border-dark-600"
      >
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <label class="input-label mb-0">{{ t('admin.accounts.openai.planType') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.planTypeDesc') }}
            </p>
          </div>
          <div class="w-44 flex-shrink-0">
            <Select v-model="editPlanType" :options="planTypeOptions" />
          </div>
        </div>
      </div>

      <div
        v-if="account?.platform === 'openai' && (account?.type === 'oauth' || account?.type === 'setup-token' || account?.type === 'apikey')"
        class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4"
      >
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{ t('admin.accounts.openai.compactMode') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.openai.compactModeDesc') }}
            </p>
          </div>
          <div class="w-44">
            <Select v-model="openAICompactMode" :options="openAICompactModeOptions" />
          </div>
        </div>
        <div class="rounded-lg bg-gray-50 px-3 py-2 text-xs text-gray-600 dark:bg-dark-700 dark:text-gray-300">
          <span class="font-medium">{{ t(openAICompactStatusKey) }}</span>
          <span
            v-if="account?.extra?.openai_compact_checked_at"
            class="ml-2 text-gray-500 dark:text-gray-400"
          >
            {{ t('admin.accounts.openai.compactLastChecked') }}:
            {{ formatDateTime(new Date(String(account.extra.openai_compact_checked_at))) }}
          </span>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.openai.compactModelMapping') }}</label>
          <p class="input-hint">{{ t('admin.accounts.openai.compactModelMappingDesc') }}</p>
          <div v-if="openAICompactModelMappings.length > 0" class="mb-3 space-y-2">
            <div
              v-for="(mapping, index) in openAICompactModelMappings"
              :key="getOpenAICompactModelMappingKey(mapping)"
              class="flex items-center gap-2"
            >
              <input
                v-model="mapping.from"
                type="text"
                class="input flex-1"
                :placeholder="t('admin.accounts.fromModel')"
              />
              <span class="text-gray-400">→</span>
              <input
                v-model="mapping.to"
                type="text"
                class="input flex-1"
                :placeholder="t('admin.accounts.toModel')"
              />
              <button type="button" @click="removeOpenAICompactModelMapping(index)" class="text-red-500 hover:text-red-700">
                <Icon name="trash" size="sm" />
              </button>
            </div>
          </div>
          <button type="button" @click="addOpenAICompactModelMapping" class="btn btn-secondary text-sm">
            + {{ t('admin.accounts.addMapping') }}
          </button>
        </div>
      </div>

      <div>
        <div class="flex items-center justify-between">
          <div>
            <label class="input-label mb-0">{{
              t('admin.accounts.autoPauseOnExpired')
            }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.autoPauseOnExpiredDesc') }}
            </p>
          </div>
          <button
            type="button"
            @click="autoPauseOnExpired = !autoPauseOnExpired"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              autoPauseOnExpired ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                autoPauseOnExpired ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
      </div>

      <div
        v-if="account?.platform === 'openai'"
        class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4"
      >
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <label class="input-label mb-0">{{ t('admin.accounts.autoPause5hDisabled') }}</label>
            <button
              type="button"
              @click="autoPause5hDisabled = !autoPause5hDisabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                autoPause5hDisabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
              data-testid="auto-pause-5h-disabled"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  autoPause5hDisabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          <p class="input-hint">{{ t('admin.accounts.autoPauseDisabledHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.autoPause5hThreshold') }}</label>
          <input
            v-model.number="autoPause5hThreshold"
            type="number"
            min="0"
            max="100"
            step="0.1"
            class="input"
            :disabled="autoPause5hDisabled"
            data-testid="auto-pause-5h-threshold"
          />
          <p class="input-hint">{{ t('admin.accounts.autoPauseThresholdHint') }}</p>
        </div>
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <label class="input-label mb-0">{{ t('admin.accounts.autoPause7dDisabled') }}</label>
            <button
              type="button"
              @click="autoPause7dDisabled = !autoPause7dDisabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                autoPause7dDisabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
              data-testid="auto-pause-7d-disabled"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  autoPause7dDisabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          <p class="input-hint">{{ t('admin.accounts.autoPauseDisabledHint') }}</p>
        </div>
        <div>
          <label class="input-label">{{ t('admin.accounts.autoPause7dThreshold') }}</label>
          <input
            v-model.number="autoPause7dThreshold"
            type="number"
            min="0"
            max="100"
            step="0.1"
            class="input"
            :disabled="autoPause7dDisabled"
            data-testid="auto-pause-7d-threshold"
          />
          <p class="input-hint">{{ t('admin.accounts.autoPauseThresholdHint') }}</p>
        </div>
      </div>

      <div
        v-if="account?.platform === 'openai' && account?.type === 'oauth' && !isSparkShadow"
        class="space-y-4 border-t border-gray-200 pt-4 dark:border-dark-600"
        data-testid="auto-reset-credit-settings"
      >
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <label class="input-label mb-0">{{ t('admin.accounts.autoResetCredit.title') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.autoResetCredit.hint') }}
            </p>
          </div>
          <button
            type="button"
            data-testid="auto-reset-credit-enabled"
            @click="autoResetCreditEnabled = !autoResetCreditEnabled"
            :class="[
              'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              autoResetCreditEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
            ]"
          >
            <span
              :class="[
                'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                autoResetCreditEnabled ? 'translate-x-5' : 'translate-x-0'
              ]"
            />
          </button>
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">{{ t('admin.accounts.autoResetCredit.threshold5h') }}</label>
            <input
              v-model.number="autoResetCredit5hThreshold"
              type="number"
              min="0.1"
              max="100"
              step="0.1"
              class="input"
              :disabled="!autoResetCreditEnabled"
              data-testid="auto-reset-credit-5h-threshold"
            />
          </div>
          <div>
            <label class="input-label">{{ t('admin.accounts.autoResetCredit.threshold7d') }}</label>
            <input
              v-model.number="autoResetCredit7dThreshold"
              type="number"
              min="0.1"
              max="100"
              step="0.1"
              class="input"
              :disabled="!autoResetCreditEnabled"
              data-testid="auto-reset-credit-7d-threshold"
            />
          </div>
        </div>
        <p class="input-hint">{{ t('admin.accounts.autoResetCredit.thresholdHint') }}</p>
      </div>

      <!-- 配额控制 (Anthropic OAuth/SetupToken: 亲和 + 窗口费用 + 会话 + RPM 等) -->
      <div
        v-if="account?.platform === 'anthropic' && (account?.type === 'oauth' || account?.type === 'setup-token')"
        class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4"
      >
        <div class="mb-3">
          <h3 class="input-label mb-0 text-base font-semibold">{{ t('admin.accounts.quotaControl.title') }}</h3>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.accounts.quotaControl.hint') }}
          </p>
        </div>

        <!-- Window Cost Limit -->
        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-600">
          <div class="mb-3 flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.windowCost.label') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.quotaControl.windowCost.hint') }}
              </p>
            </div>
            <button
              type="button"
              @click="windowCostEnabled = !windowCostEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                windowCostEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  windowCostEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>

          <div v-if="windowCostEnabled" class="grid grid-cols-2 gap-4">
            <div>
              <label class="input-label">{{ t('admin.accounts.quotaControl.windowCost.limit') }}</label>
              <div class="relative">
                <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">$</span>
                <input
                  v-model.number="windowCostLimit"
                  type="number"
                  min="0"
                  step="1"
                  class="input pl-7"
                  :placeholder="t('admin.accounts.quotaControl.windowCost.limitPlaceholder')"
                />
              </div>
              <p class="input-hint">{{ t('admin.accounts.quotaControl.windowCost.limitHint') }}</p>
            </div>
            <div>
              <label class="input-label">{{ t('admin.accounts.quotaControl.windowCost.stickyReserve') }}</label>
              <div class="relative">
                <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">$</span>
                <input
                  v-model.number="windowCostStickyReserve"
                  type="number"
                  min="0"
                  step="1"
                  class="input pl-7"
                  :placeholder="t('admin.accounts.quotaControl.windowCost.stickyReservePlaceholder')"
                />
              </div>
              <p class="input-hint">{{ t('admin.accounts.quotaControl.windowCost.stickyReserveHint') }}</p>
            </div>
          </div>
        </div>

        <!-- Session Limit -->
        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-600">
          <div class="mb-3 flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.sessionLimit.label') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.quotaControl.sessionLimit.hint') }}
              </p>
            </div>
            <button
              type="button"
              @click="sessionLimitEnabled = !sessionLimitEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                sessionLimitEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  sessionLimitEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>

          <div v-if="sessionLimitEnabled" class="grid grid-cols-2 gap-4">
            <div>
              <label class="input-label">{{ t('admin.accounts.quotaControl.sessionLimit.maxSessions') }}</label>
              <input
                v-model.number="maxSessions"
                type="number"
                min="1"
                step="1"
                class="input"
                :placeholder="t('admin.accounts.quotaControl.sessionLimit.maxSessionsPlaceholder')"
              />
              <p class="input-hint">{{ t('admin.accounts.quotaControl.sessionLimit.maxSessionsHint') }}</p>
            </div>
            <div>
              <label class="input-label">{{ t('admin.accounts.quotaControl.sessionLimit.idleTimeout') }}</label>
              <div class="relative">
                <input
                  v-model.number="sessionIdleTimeout"
                  type="number"
                  min="1"
                  step="1"
                  class="input pr-12"
                  :placeholder="t('admin.accounts.quotaControl.sessionLimit.idleTimeoutPlaceholder')"
                />
                <span class="absolute right-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">{{ t('common.minutes') }}</span>
              </div>
              <p class="input-hint">{{ t('admin.accounts.quotaControl.sessionLimit.idleTimeoutHint') }}</p>
            </div>
          </div>
        </div>

        <!-- RPM Limit -->
        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-600">
          <div class="mb-3 flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.rpmLimit.label') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.quotaControl.rpmLimit.hint') }}
              </p>
            </div>
            <button
              type="button"
              @click="rpmLimitEnabled = !rpmLimitEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                rpmLimitEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  rpmLimitEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>

          <div v-if="rpmLimitEnabled" class="space-y-4">
            <div>
              <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.baseRpm') }}</label>
              <input
                v-model.number="baseRpm"
                type="number"
                min="1"
                max="1000"
                step="1"
                class="input"
                :placeholder="t('admin.accounts.quotaControl.rpmLimit.baseRpmPlaceholder')"
              />
              <p class="input-hint">{{ t('admin.accounts.quotaControl.rpmLimit.baseRpmHint') }}</p>
            </div>

            <div>
              <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.strategy') }}</label>
              <div class="flex gap-2">
                <button
                  type="button"
                  @click="rpmStrategy = 'tiered'"
                  :class="[
                    'flex-1 rounded-lg px-3 py-2 text-sm font-medium transition-all',
                    rpmStrategy === 'tiered'
                      ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                      : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
                  ]"
                >
                  <div class="text-center">
                    <div>{{ t('admin.accounts.quotaControl.rpmLimit.strategyTiered') }}</div>
                    <div class="mt-0.5 text-[10px] opacity-70">{{ t('admin.accounts.quotaControl.rpmLimit.strategyTieredHint') }}</div>
                  </div>
                </button>
                <button
                  type="button"
                  @click="rpmStrategy = 'sticky_exempt'"
                  :class="[
                    'flex-1 rounded-lg px-3 py-2 text-sm font-medium transition-all',
                    rpmStrategy === 'sticky_exempt'
                      ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                      : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
                  ]"
                >
                  <div class="text-center">
                    <div>{{ t('admin.accounts.quotaControl.rpmLimit.strategyStickyExempt') }}</div>
                    <div class="mt-0.5 text-[10px] opacity-70">{{ t('admin.accounts.quotaControl.rpmLimit.strategyStickyExemptHint') }}</div>
                  </div>
                </button>
              </div>
            </div>

            <div v-if="rpmStrategy === 'tiered'">
              <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.stickyBuffer') }}</label>
              <input
                v-model.number="rpmStickyBuffer"
                type="number"
                min="1"
                step="1"
                class="input"
                :placeholder="t('admin.accounts.quotaControl.rpmLimit.stickyBufferPlaceholder')"
              />
              <p class="input-hint">{{ t('admin.accounts.quotaControl.rpmLimit.stickyBufferHint') }}</p>
            </div>

          </div>

          <!-- 用户消息限速模式（独立于 RPM 开关，始终可见） -->
          <div class="mt-4">
            <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.userMsgQueue') }}</label>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400 mb-2">
              {{ t('admin.accounts.quotaControl.rpmLimit.userMsgQueueHint') }}
            </p>
            <div class="flex space-x-2">
              <button type="button" v-for="opt in umqModeOptions" :key="opt.value"
                @click="userMsgQueueMode = opt.value"
                :class="[
                  'px-3 py-1.5 text-sm rounded-md border transition-colors',
                  userMsgQueueMode === opt.value
                    ? 'bg-primary-600 text-white border-primary-600'
                    : 'bg-white dark:bg-dark-700 text-gray-700 dark:text-gray-300 border-gray-300 dark:border-dark-500 hover:bg-gray-50 dark:hover:bg-dark-600'
                ]">
                {{ opt.label }}
              </button>
            </div>
          </div>
        </div>

        <!-- Session ID Masking -->
        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-600">
          <div class="flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.sessionIdMasking.label') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.quotaControl.sessionIdMasking.hint') }}
              </p>
            </div>
            <button
              type="button"
              @click="sessionIdMaskingEnabled = !sessionIdMaskingEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                sessionIdMaskingEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  sessionIdMaskingEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
        </div>

        <!-- Cache TTL Override -->
        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-600">
          <div class="flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.cacheTTLOverride.label') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.quotaControl.cacheTTLOverride.hint') }}
              </p>
            </div>
            <button
              type="button"
              @click="cacheTTLOverrideEnabled = !cacheTTLOverrideEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                cacheTTLOverrideEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  cacheTTLOverrideEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          <div v-if="cacheTTLOverrideEnabled" class="mt-3">
            <label class="input-label text-xs">{{ t('admin.accounts.quotaControl.cacheTTLOverride.target') }}</label>
            <select
              v-model="cacheTTLOverrideTarget"
              class="mt-1 block w-full rounded-md border border-gray-300 bg-white px-3 py-2 text-sm shadow-sm focus:border-primary-500 focus:outline-none focus:ring-1 focus:ring-primary-500 dark:border-dark-500 dark:bg-dark-700 dark:text-white"
            >
              <option value="5m">5m</option>
              <option value="1h">1h</option>
            </select>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              {{ t('admin.accounts.quotaControl.cacheTTLOverride.targetHint') }}
            </p>
          </div>
        </div>

        <!-- Custom Base URL Relay -->
        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-600">
          <div class="flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.customBaseUrl.label') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.quotaControl.customBaseUrl.hint') }}
              </p>
            </div>
            <button
              type="button"
              @click="customBaseUrlEnabled = !customBaseUrlEnabled"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                customBaseUrlEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  customBaseUrlEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          <div v-if="customBaseUrlEnabled" class="mt-3">
            <input
              v-model="customBaseUrl"
              type="text"
              class="input"
              :placeholder="t('admin.accounts.quotaControl.customBaseUrl.urlHint')"
            />
          </div>
        </div>
      </div>

      <!-- TLS Fingerprint（全平台有效，防封加固） -->
      <div
        data-testid="edit-tls-fingerprint"
        class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4"
      >
        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-600">
          <div class="flex items-center justify-between">
            <div>
              <label class="input-label mb-0">{{ t('admin.accounts.quotaControl.tlsFingerprint.label') }}</label>
              <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
                {{ t('admin.accounts.quotaControl.tlsFingerprint.hint') }}
              </p>
              <!-- 三态来源说明：开关显示的是「真实生效值」，必须告知它是账号覆盖还是平台默认。 -->
              <p
                data-testid="edit-tls-fingerprint-state"
                class="mt-1 text-xs"
                :class="tlsFingerprintIsInherit ? 'text-gray-400 dark:text-gray-500' : 'text-primary-600 dark:text-primary-400'"
              >
                <template v-if="tlsFingerprintIsInherit">
                  {{ tlsFingerprintPlatformDefault
                    ? t('admin.accounts.quotaControl.tlsFingerprint.inheritOn')
                    : t('admin.accounts.quotaControl.tlsFingerprint.inheritOff') }}
                </template>
                <template v-else>{{ t('admin.accounts.quotaControl.tlsFingerprint.explicitOverride') }}</template>
              </p>
            </div>
            <button
              type="button"
              data-testid="edit-tls-fingerprint-toggle"
              @click="toggleTlsFingerprint"
              :class="[
                'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
                tlsFingerprintEnabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
              ]"
            >
              <span
                :class="[
                  'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                  tlsFingerprintEnabled ? 'translate-x-5' : 'translate-x-0'
                ]"
              />
            </button>
          </div>
          <!-- 取消覆盖：回到「跟随平台默认」。仅在当前已显式表态时提供。 -->
          <div v-if="!tlsFingerprintIsInherit" class="mt-2">
            <button
              type="button"
              data-testid="edit-tls-fingerprint-reset-inherit"
              class="text-xs text-gray-500 underline decoration-dotted hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200"
              @click="resetTlsFingerprintToDefault"
            >
              {{ t('admin.accounts.quotaControl.tlsFingerprint.resetToPlatformDefault') }}
            </button>
          </div>
          <!-- Profile selector -->
          <div v-if="tlsFingerprintEnabled" class="mt-3">
            <select v-model="tlsFingerprintProfileId" class="input">
              <option :value="null">{{ t('admin.accounts.quotaControl.tlsFingerprint.defaultProfile') }}</option>
              <option v-if="tlsFingerprintProfiles.length > 0" :value="-1">{{ t('admin.accounts.quotaControl.tlsFingerprint.randomProfile') }}</option>
              <option v-for="p in tlsFingerprintProfiles" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
          </div>
        </div>
      </div>

      <div class="border-t border-gray-200 pt-4 dark:border-dark-600">
        <div>
          <label class="input-label">{{ t('common.status') }}</label>
          <Select v-model="form.status" :options="statusOptions" />
        </div>

        <!-- Mixed Scheduling (only for antigravity accounts, read-only in edit mode) -->
        <div v-if="account?.platform === 'antigravity'" class="flex items-center gap-2">
          <label class="flex cursor-not-allowed items-center gap-2 opacity-60">
            <input
              type="checkbox"
              v-model="mixedScheduling"
              disabled
              class="h-4 w-4 cursor-not-allowed rounded border-gray-300 text-primary-500 focus:ring-primary-500 dark:border-dark-500"
            />
            <span class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accounts.mixedScheduling') }}
            </span>
          </label>
          <div class="group relative">
            <span
              class="inline-flex h-4 w-4 cursor-help items-center justify-center rounded-full bg-gray-200 text-xs text-gray-500 hover:bg-gray-300 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500"
            >
              ?
            </span>
            <!-- Tooltip（向下显示避免被弹窗裁剪） -->
            <div
              class="pointer-events-none absolute left-0 top-full z-[100] mt-1.5 w-72 rounded bg-gray-900 px-3 py-2 text-xs text-white opacity-0 transition-opacity group-hover:opacity-100 dark:bg-gray-700"
            >
              {{ t('admin.accounts.mixedSchedulingTooltip') }}
              <div
                class="absolute bottom-full left-3 border-4 border-transparent border-b-gray-900 dark:border-b-gray-700"
              ></div>
            </div>
          </div>
        </div>
        <div v-if="account?.platform === 'antigravity'" class="mt-3 flex items-center gap-2">
          <label class="flex cursor-pointer items-center gap-2">
            <input
              type="checkbox"
              v-model="allowOverages"
              class="h-4 w-4 rounded border-gray-300 text-primary-500 focus:ring-primary-500 dark:border-dark-500"
            />
            <span class="text-sm font-medium text-gray-700 dark:text-gray-300">
              {{ t('admin.accounts.allowOverages') }}
            </span>
          </label>
          <div class="group relative">
            <span
              class="inline-flex h-4 w-4 cursor-help items-center justify-center rounded-full bg-gray-200 text-xs text-gray-500 hover:bg-gray-300 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500"
            >
              ?
            </span>
            <div
              class="pointer-events-none absolute left-0 top-full z-[100] mt-1.5 w-72 rounded bg-gray-900 px-3 py-2 text-xs text-white opacity-0 transition-opacity group-hover:opacity-100 dark:bg-gray-700"
            >
              {{ t('admin.accounts.allowOveragesTooltip') }}
              <div
                class="absolute bottom-full left-3 border-4 border-transparent border-b-gray-900 dark:border-b-gray-700"
              ></div>
            </div>
          </div>
        </div>
      </div>

      <!-- Group Selection - 仅标准模式显示 -->
      <GroupSelector
        v-model="form.group_ids"
        :groups="selectableGroups"
        :platform="account?.platform === 'doubao' ? undefined : account?.platform"
        :mixed-scheduling="mixedScheduling"
        data-tour="account-form-groups"
      />

    </form>

    <template #footer>
      <div v-if="account" class="flex justify-end gap-3">
        <button @click="handleClose" type="button" class="btn btn-secondary">
          {{ t('common.cancel') }}
        </button>
        <button
          type="submit"
          form="edit-account-form"
          :disabled="submitting"
          class="btn btn-primary"
          data-tour="account-form-submit"
        >
          <svg
            v-if="submitting"
            class="-ml-1 mr-2 h-4 w-4 animate-spin"
            fill="none"
            viewBox="0 0 24 24"
          >
            <circle
              class="opacity-25"
              cx="12"
              cy="12"
              r="10"
              stroke="currentColor"
              stroke-width="4"
            ></circle>
            <path
              class="opacity-75"
              fill="currentColor"
              d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"
            ></path>
          </svg>
          {{ submitting ? t('admin.accounts.updating') : t('common.update') }}
        </button>
      </div>
    </template>
  </BaseDialog>

  <!-- Mixed Channel Warning Dialog -->
  <ConfirmDialog
    :show="showMixedChannelWarning"
    :title="t('admin.accounts.mixedChannelWarningTitle')"
    :message="mixedChannelWarningMessageText"
    :confirm-text="t('common.confirm')"
    :cancel-text="t('common.cancel')"
    :danger="true"
    @confirm="handleMixedChannelConfirm"
    @cancel="handleMixedChannelCancel"
  />

  <!-- 豆包工作扫码登录（自包含面板，确认后回填凭据） -->
  <DoubaoQRLogin
    :show="showDoubaoQR"
    @close="showDoubaoQR = false"
    @credentials="applyDoubaoCredentials"
  />
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, nextTick, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'

import { adminAPI } from '@/api/admin'
import { useQuotaNotifyState } from '@/composables/useQuotaNotifyState'
import type {
  Account,
  Proxy,
  AdminGroup,
  Group,
  CheckMixedChannelResponse,
  OpenAICompactMode,
  OpenAIResponsesMode,
  OpenAIEndpointCapability,
  OllamaCloudUsageState,
  GrokMediaEligibilityMode,
  GrokMediaEligibilityState
} from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Select from '@/components/common/Select.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import UpstreamRequestIdHeaderField from '@/components/account/UpstreamRequestIdHeaderField.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import ProxySelector from '@/components/common/ProxySelector.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import ModelWhitelistSelector from '@/components/account/ModelWhitelistSelector.vue'
import QuotaLimitCard from '@/components/account/QuotaLimitCard.vue'
import GrokBaseUrlPresets from '@/components/account/GrokBaseUrlPresets.vue'
import CnBaseUrlPresets from '@/components/account/CnBaseUrlPresets.vue'
import OpenCodeGoProtocolRulesEditor from '@/components/account/OpenCodeGoProtocolRulesEditor.vue'
import HeaderOverrideEditor from '@/components/account/HeaderOverrideEditor.vue'
import OllamaCloudUsageSettings from '@/components/account/OllamaCloudUsageSettings.vue'
import DoubaoQRLogin from '@/components/account/DoubaoQRLogin.vue'
import { useWorkBuddyOAuth } from '@/composables/useWorkBuddyOAuth'
import { useQoderOAuth } from '@/composables/useQoderOAuth'
import { useTraeOAuth } from '@/composables/useTraeOAuth'
import { useJoycodeOAuth } from '@/composables/useJoycodeOAuth'
import { useDevEcoOAuth } from '@/composables/useDevEcoOAuth'
import { useClipboard } from '@/composables/useClipboard'
import type { WorkBuddyTokenInfo } from '@/api/admin/workbuddy'
import {
  applyAntigravityProjectID,
  applyHeaderOverride,
  applyInterceptWarmup,
  applyOpenCodeGoProtocolRules,
  applyPlanType,
  buildPlanTypeOptions,
  buildWorkbuddyCredentials,
  buildQoderCredentials,
  buildTraeCredentials,
  buildDoubaoCredentials,
  cloneOpenCodeGoProtocolRules,
  defaultOpenCodeProtocolRules,
  defaultWorkBuddyBaseUrl,
  defaultQoderBaseUrl,
  defaultTraeBaseUrl,
  resolveTraeRealm,
  parseOpenCodeGoProtocolRules,
  readPlanType,
  resolveOpenCodeAccountMode,
  resolveWorkBuddyRealm,
  resolveQoderRealm,
  isCustomGrokBaseUrl,
  isHeaderOverrideCapable,
  isUpstreamBillingProbeCapable,
  splitHeaderOverridesObject,
  validateHeaderOverrideRows,
  validateDoubaoCredentials,
  cnSupportsNativeResponses,
  defaultCNAdaptiveBaseUrls,
  defaultCNBaseUrl,
  isCNProviderPlatform,
  HEADER_OVERRIDE_ENABLED_CREDENTIAL_KEY,
  HEADER_OVERRIDES_CREDENTIAL_KEY,
  QODER_REALM_OPTIONS,
  TRAE_REALM_OPTIONS,
  WORKBUDDY_REALM_OPTIONS,
  type CnAccountMode,
  type CnApiProtocol,
  type CnNativeApiProtocol,
  type CnProviderPlatform,
  type HeaderOverrideRow,
  type OpenCodeAccountMode,
  type OpenCodeGoProtocolRule,
  type QoderRealm,
  type TraeRealm,
  type WorkBuddyRealm
} from '@/components/account/credentialsBuilder'
import {
  formatDateTime,
  formatDateTimeLocalInput,
  getBrowserTimeZone,
  parseDateTimeLocalInput
} from '@/utils/format'
import { createStableObjectKeyResolver } from '@/utils/stableObjectKey'
import { extractApiErrorMessage } from '@/utils/apiError'
import { getAccountExpiryTimestamp } from '@/components/account/accountExpiry'
import { allSelectedGroupsEnableLongContextPricing } from '@/components/account/longContextBilling'
import { VERTEX_LOCATION_OPTIONS } from '@/constants/account'
import {
  OPENAI_WS_MODE_CTX_POOL,
  OPENAI_WS_MODE_OFF,
  OPENAI_WS_MODE_PASSTHROUGH,
  OPENAI_WS_MODE_HTTP_BRIDGE,
  isOpenAIWSModeEnabled,
  resolveOpenAIWSModeHintKey,
  type OpenAIWSMode,
  resolveOpenAIWSModeFromExtra
} from '@/utils/openaiWsMode'
import {
  getPresetMappingsByPlatform,
  commonErrorCodes,
  buildModelMappingObject,
  splitModelMappingObject,
  isValidWildcardPattern
} from '@/composables/useModelWhitelist'

interface Props {
  show: boolean
  account: Account | null
  proxies: Proxy[]
  groups: AdminGroup[]
}

const props = defineProps<Props>()
const emit = defineEmits<{
  close: []
  updated: [account: Account]
}>()

const { t } = useI18n()
const appStore = useAppStore()
const browserTimeZone = getBrowserTimeZone()

const selectableGroups = computed(() => {
  const groups = new Map<number, Group>(props.groups.map(group => [group.id, group]))
  const assignedIds = new Set(props.account?.group_ids ?? [])
  for (const group of props.account?.groups ?? []) {
    if (assignedIds.has(group.id) && !groups.has(group.id)) {
      groups.set(group.id, group)
    }
  }
  return Array.from(groups.values())
})

// Spark 影子账号(parent_account_id 非空):代理恒继承母账号,不可独立编辑(外审 B/P1),
// 故隐藏代理选择器。
const isSparkShadow = computed(() => props.account?.parent_account_id != null)

const hideAccountLongContextBilling = computed(() => {
  return allSelectedGroupsEnableLongContextPricing(form.group_ids, props.groups)
})

const handleOllamaCloudUsageUpdated = (state: OllamaCloudUsageState) => {
  if (props.account) emit('updated', { ...props.account, ollama_cloud_usage: state })
}

// Platform-specific hint for Base URL
const baseUrlHint = computed(() => {
  if (!props.account) return t('admin.accounts.baseUrlHint')
  if (props.account.platform === 'openai') return t('admin.accounts.openai.baseUrlHint')
  if (props.account.platform === 'gemini') return t('admin.accounts.gemini.baseUrlHint')
  if (props.account.platform === 'grok') return ''
  if (props.account.platform === 'qoder') return t('admin.accounts.qoder.baseUrlHint')
  if (props.account.platform === 'trae') return t('admin.accounts.trae.baseUrlHint')
  return t('admin.accounts.baseUrlHint')
})

const antigravityPresetMappings = computed(() => getPresetMappingsByPlatform('antigravity'))
const bedrockPresets = computed(() => getPresetMappingsByPlatform('bedrock'))

// Model mapping type
interface ModelMapping {
  from: string
  to: string
}

interface TempUnschedRuleForm {
  error_code: number | null
  keywords: string
  duration_minutes: number | null
  description: string
}

// State
const submitting = ref(false)
const editBaseUrl = ref('https://api.anthropic.com')
const editApiKey = ref('')

// ── 国产供应商（Kimi / Zhipu / DeepSeek）account_mode / api_protocol 编辑 ──
// account_mode 决定额度/余额监控路径，api_protocol 决定转发端点与格式；
// 二者均可修正（早期创建的账号可能存错默认值），切换时重置 base_url 预置。
const isCNApiKeyAccount = computed(
  () =>
    props.account?.type === 'apikey' &&
    (isCNProviderPlatform(props.account.platform) || props.account.platform === 'opencode_go')
)
// CnBaseUrlPresets 的 platform prop 是平台字面量联合类型，模板里不能写
// `as` 断言（其中的 `|` 会被 eslint 误判为 Vue2 filter 语法），经此 computed 传递。
const cnPresetPlatform = computed<CnProviderPlatform>(() => {
  const platform = props.account?.platform
  if (isCNProviderPlatform(platform ?? '')) {
    return platform as CnProviderPlatform
  }
  return 'kimi'
})
const adaptivePresetPlatform = computed<CnProviderPlatform | 'opencode_go'>(() => {
  if (props.account?.platform === 'opencode_go') return 'opencode_go'
  return cnPresetPlatform.value
})
const editApiProtocol = ref<CnApiProtocol>('adaptive')
const editOpenCodeGoProtocolRules = ref<OpenCodeGoProtocolRule[]>(cloneOpenCodeGoProtocolRules())
const editAccountMode = ref<CnAccountMode>('payg')
const editOpenCodeAccountMode = ref<OpenCodeAccountMode>('go')
// ── WorkBuddy（双域 APIKey 网关）凭据字段 ──
const editWorkbuddyAccessToken = ref('')
const editWorkbuddyRefreshToken = ref('')
const editWorkbuddyRealm = ref<WorkBuddyRealm>('cn')
const editWorkbuddyUid = ref('')
const editWorkbuddyEnterpriseId = ref('')
const editWorkbuddyDeviceToken = ref('')
// ── Qoder（双域 chat 网关）凭据字段 ──
const editQoderAccessToken = ref('')
const editQoderRefreshToken = ref('')
const editQoderRealm = ref<QoderRealm>('cn')
const editQoderUid = ref('')
const editQoderNickname = ref('')
// ── 豆包工作凭据字段（扫码登录自动回填；cookie 手工输入为兜底） ──
const editDoubaoCookie = ref('')
const editDoubaoCookieManual = ref('')
const editDoubaoSessionid = ref('')
const editDoubaoUid = ref('')
const editDoubaoWebId = ref('')
const editDoubaoTeaUuid = ref('')
const showDoubaoQR = ref(false)
/** 脱敏展示：只显示「已获取 • sessionid=xxxx」。后端/表单里仍保留完整 cookie。 */
const editDoubaoCookieMasked = computed(() => {
  if (!editDoubaoCookie.value.trim()) return ''
  const sid = editDoubaoSessionid.value.trim()
  return `${t('admin.accounts.doubao.loginSuccess')} • sessionid=${sid.slice(0, 4) || '****'}`
})
const applyDoubaoCredentials = (credentials: { cookie: string; sessionid: string; uid: string; web_id?: string; tea_uuid?: string }) => {
  if (credentials.cookie) editDoubaoCookie.value = String(credentials.cookie)
  if (credentials.sessionid) editDoubaoSessionid.value = String(credentials.sessionid)
  if (credentials.uid) editDoubaoUid.value = String(credentials.uid)
  // 扫码下发的真实 WebView 指纹必须原样保留，签到接口会优先使用。
  if (credentials.web_id) editDoubaoWebId.value = String(credentials.web_id)
  if (credentials.tea_uuid) editDoubaoTeaUuid.value = String(credentials.tea_uuid)
  editDoubaoCookieManual.value = ''
  appStore.showSuccess(t('admin.accounts.doubao.loginSuccess'))
}
// ── Trae（字节 Trae IDE 代理）凭据字段 ──
const editTraeAccessToken = ref('')
const editTraeRefreshToken = ref('')
const editTraeRealm = ref<TraeRealm>('cn')
const editTraeUid = ref('')
const editTraeDeviceId = ref('')
const editTraeMachineId = ref('')
const editTraeBillingBaseUrl = ref('')
const editTraeIdeVersionCode = ref('')
// 凭据到期时刻（epoch 秒，null=未知）。refreshToken 过期后无法自动续期，
// 必须能在编辑页看到并修正（换票会重算）。
const editTraeExpiresAt = ref<number | null>(null)
const editTraeRefreshExpiresAt = ref<number | null>(null)

/** 只读展示用的本地时间串（0/空 → 未知）。 */
const formatTraeEpoch = (value: number | null): string =>
  typeof value === 'number' && value > 0
    ? new Date(value > 1e12 ? value / 1000 : value * 1000).toLocaleString()
    : '-'

/** 凭据是否已不可自动恢复（refreshToken 过期，或 access 过期且无 refreshToken）。 */
const traeCredentialExpired = computed(() => {
  const now = Date.now() / 1000
  const norm = (value: number | null) =>
    typeof value === 'number' && value > 0 ? (value > 1e12 ? value / 1000 : value) : null
  const refresh = norm(editTraeRefreshExpiresAt.value)
  const access = norm(editTraeExpiresAt.value)
  if (refresh !== null && refresh <= now) return true
  if (access !== null && access <= now && refresh === null) return true
  return false
})
// ── Trae 换票（refresh_token → 新 access_token / 轮换后的 refresh_token）──
const traeExchangeLoading = ref(false)
const handleTraeExchangeToken = async () => {
  if (traeExchangeLoading.value) return
  const refreshToken = editTraeRefreshToken.value.trim()
  if (!refreshToken) {
    appStore.showError(t('admin.accounts.trae.exchangeTokenMissingRefresh'))
    return
  }
  traeExchangeLoading.value = true
  try {
    const result = await adminAPI.trae.exchangeTraeToken({
      realm: editTraeRealm.value,
      refresh_token: refreshToken,
      proxy_id: typeof form.proxy_id === 'number' ? form.proxy_id : undefined
    })
    if (!result.success) {
      appStore.showError(result.error || t('admin.accounts.trae.exchangeTokenFailed'))
      return
    }
    if (result.access_token) editTraeAccessToken.value = String(result.access_token)
    // 轮换后的 refresh_token 必须覆盖旧值（旧值已失效）。
    if (result.refresh_token) editTraeRefreshToken.value = String(result.refresh_token)
    if (result.uid) editTraeUid.value = String(result.uid)
    if (result.realm) editTraeRealm.value = resolveTraeRealm(result.realm)
    // 到期时刻同步回填：不回填则凭据里没有 expires_at，列表页的到期告警与后端的
    // 「提前换票」判定都拿不到数据（refreshToken 过期 = 账号静默不可用）。
    if (typeof result.expires_at === 'number' && result.expires_at > 0) {
      editTraeExpiresAt.value = result.expires_at
    }
    if (typeof result.refresh_expires_at === 'number' && result.refresh_expires_at > 0) {
      editTraeRefreshExpiresAt.value = result.refresh_expires_at
    }
    appStore.showSuccess(t('admin.accounts.trae.exchangeTokenSuccess'))
  } catch (e) {
    const err = e as {
      message?: string
      reason?: string
      response?: { data?: { message?: string; error?: string } }
    }
    appStore.showError(
      err?.message ||
        err?.reason ||
        err?.response?.data?.message ||
        err?.response?.data?.error ||
        t('admin.accounts.trae.exchangeTokenFailed')
    )
  } finally {
    traeExchangeLoading.value = false
  }
}
// ── Trae 浏览器登录（新标签授权；callback_port>0 时轮询自动收凭据，免粘贴；镜像创建弹窗）──
const traeOAuth = useTraeOAuth((credentials, accountName) => {
  // 自动回调收齐（轮询拿到凭据）：直接回填，无需用户粘贴。
  applyTraeOAuthCredentials(credentials, accountName)
})
const traeOAuthUrl = computed(() => traeOAuth.loginUrl.value)
const traeOAuthMessage = ref('')
const traeOAuthSucceeded = ref(false)
// 浏览器登录凭据里不属于独立输入框的键（nickname / device_public_key / login_host /
// login_region / oauth_base_url / ide_version …）原样保留，提交时合并进 credentials。
const traeOAuthExtraCredentials = ref<Record<string, string>>({})
// 粘贴框双向绑定到 composable 的 pastedUrl（410 过期时由 composable 清空）。
const traeCallbackUrl = computed({
  get: () => traeOAuth.pastedUrl.value,
  set: (value: string) => {
    traeOAuth.pastedUrl.value = value
  }
})
// placeholder：优先用后端回传的回调前缀（含真实端口），缺省回落 i18n 形式示例。
const traeCallbackPlaceholder = computed(() =>
  traeOAuth.callbackUrlPrefix.value
    ? `${traeOAuth.callbackUrlPrefix.value}?...`
    : t('admin.accounts.trae.oauth.callbackPlaceholder')
)
const resetTraeOAuthState = () => {
  traeOAuth.resetState()
  traeOAuthMessage.value = ''
  traeOAuthSucceeded.value = false
  traeOAuthExtraCredentials.value = {}
}
// 由独立输入框承载的凭据键（snake_case，与后端 NormalizeTraeCredentials 一致）；
// 不在此列表里的键一律当 extras 透传，避免丢掉上游设备信息。
const TRAE_OAUTH_MANAGED_KEYS: readonly string[] = [
  'access_token',
  'refresh_token',
  'uid',
  'device_id',
  'machine_id',
  'expires_at',
  'refresh_expires_at',
  'realm'
]
const applyTraeOAuthCredentials = (
  credentials: Record<string, string>,
  accountName: string
) => {
  const next: Record<string, unknown> = { ...credentials }
  // 浏览器登录签发全新令牌对：直接赋值回填，不走「留空=沿用」逻辑。
  if (next.access_token) editTraeAccessToken.value = String(next.access_token)
  if (next.refresh_token) editTraeRefreshToken.value = String(next.refresh_token)
  if (next.uid) editTraeUid.value = String(next.uid)
  if (next.device_id) editTraeDeviceId.value = String(next.device_id)
  if (next.machine_id) editTraeMachineId.value = String(next.machine_id)
  if (next.realm) editTraeRealm.value = resolveTraeRealm(next.realm)
  const readEpoch = (value: unknown): number | null => {
    const parsed = typeof value === 'number' ? value : Number(typeof value === 'string' ? value : '')
    return Number.isFinite(parsed) && parsed > 0 ? parsed : null
  }
  const expiresAt = readEpoch(next.expires_at)
  if (expiresAt) editTraeExpiresAt.value = expiresAt
  const refreshExpiresAt = readEpoch(next.refresh_expires_at)
  if (refreshExpiresAt) editTraeRefreshExpiresAt.value = refreshExpiresAt
  const extras: Record<string, string> = {}
  for (const [key, value] of Object.entries(next)) {
    if (TRAE_OAUTH_MANAGED_KEYS.includes(key)) continue
    if (typeof value === 'string' && value.trim()) extras[key] = value
  }
  traeOAuthExtraCredentials.value = extras
  // 账号名：仅当现名为空时自动回填（编辑态通常已有名字，不会覆盖）。
  const resolvedName = accountName || String(next.nickname || '')
  if (!form.name.trim() && resolvedName) {
    form.name = resolvedName
  }
  traeOAuthSucceeded.value = true
  traeOAuthMessage.value = t('admin.accounts.trae.oauth.success')
  appStore.showSuccess(traeOAuthMessage.value)
}
// Trae 浏览器登录：申请授权链接 → 新标签打开（被拦截时降级展示可点链接 + 复制）。
const handleTraeOAuthLogin = async () => {
  // in-flight guard：并发两个会话会互相覆盖 login_id，后粘回者必报 TRACE_MISMATCH。
  if (traeOAuth.loading.value) return
  traeOAuth.resetState()
  traeOAuthMessage.value = ''
  traeOAuthSucceeded.value = false
  traeOAuthExtraCredentials.value = {}
  // 必须把表单里已有的设备号传回去复用：Trae 对每账号设备数有硬上限（官方文案
  // 「每个账号最多可在 3 台设备上保持登录状态」，错误码 20401），而本弹窗是给
  // **已有账号**重新登录——若不传，resetState 后会话内无设备号，后端会每次 mint
  // 新的，重登几次就把 3 个槽占完、账号从此登录不进来。
  const ok = await traeOAuth.startLogin(editTraeRealm.value, form.proxy_id, {
    device_id: editTraeDeviceId.value.trim(),
    machine_id: editTraeMachineId.value.trim()
  })
  // 关闭弹窗后不得再弹新标签页（用户已经放弃了这次登录）。
  if (!ok || !props.show) return
  if (traeOAuthUrl.value) {
    // 不能把 noopener 写进 feature 串：规范要求此时 window.open 恒返回 null，
    // 「弹窗被拦截」会永远误报。改为打开后手动断开 opener，兼顾安全与检测。
    const opened = window.open(traeOAuthUrl.value, '_blank')
    if (opened) {
      opened.opener = null
    } else {
      traeOAuthMessage.value = t('admin.accounts.trae.oauth.popupBlocked')
    }
  }
}
const copyTraeAuthUrl = () => {
  if (traeOAuthUrl.value) {
    copyToClipboard(traeOAuthUrl.value, t('admin.accounts.trae.oauth.copySuccess'))
  }
}
// 提交粘回的回调地址：后端据此提取 code 换票。
const handleTraeOAuthSubmit = async () => {
  traeOAuthMessage.value = ''
  const result = await traeOAuth.submitCallback(traeCallbackUrl.value)
  // 提交在途时用户关了弹窗：结果不得再写回已重置的表单。
  if (!props.show) return
  if (!result) {
    traeOAuthMessage.value =
      traeOAuth.error.value || t('admin.accounts.trae.oauth.submitFailed')
    appStore.showError(traeOAuthMessage.value)
    return
  }
  applyTraeOAuthCredentials(result.credentials, result.accountName)
}
// ── JoyCode 浏览器登录（新标签授权；callback_port>0 时轮询自动收凭据，免粘贴；镜像创建弹窗）──
const joycodeOAuth = useJoycodeOAuth((credentials) => {
  // 自动回调收齐（轮询拿到凭据）：直接回填，无需用户粘贴。
  applyJoycodeOAuthCredentials(credentials)
})
const joycodeOAuthUrl = computed(() => joycodeOAuth.loginUrl.value)
const joycodeOAuthMessage = ref('')
const joycodeOAuthSucceeded = ref(false)
// 浏览器登录拿到的额外凭据（loginType / tenant / userId / base_url / real_name…），
// 提交时合并进 credentials（ptKey 由独立输入框承载）。
const joycodeOAuthExtraCredentials = ref<Record<string, string>>({})
// 粘贴框双向绑定到 composable 的 pastedUrl（410 过期时由 composable 清空）。
const joycodeCallbackUrl = computed({
  get: () => joycodeOAuth.pastedUrl.value,
  set: (value: string) => {
    joycodeOAuth.pastedUrl.value = value
  }
})
const resetJoycodeOAuthState = () => {
  joycodeOAuth.resetState()
  joycodeOAuthMessage.value = ''
  joycodeOAuthSucceeded.value = false
  joycodeOAuthExtraCredentials.value = {}
}
// 由独立输入框承载的凭据键；不在此列表里的键一律当 extras 透传入库。
const JOYCODE_OAUTH_MANAGED_KEYS: readonly string[] = ['ptKey']
const applyJoycodeOAuthCredentials = (credentials: Record<string, string>) => {
  // 自动回调在途时用户可能已关闭弹窗/切换账号（cancelLogin 只能取消尚未完成的
  // 会话；回调若已先到，poll 仍会一次性消费并走到这里）：结果不得写回表单，
  // 否则上一个账号的 ptKey/extras 会混进下一次保存。与提交路径的 show 守卫同口径。
  if (!props.show || !props.account || props.account.platform !== 'joycode') return
  const next: Record<string, unknown> = { ...credentials }
  // 浏览器登录签发全新 ptKey：直接赋值回填，不走「留空=沿用」逻辑。
  if (next.ptKey) editApiKey.value = String(next.ptKey)
  const extras: Record<string, string> = {}
  for (const [key, value] of Object.entries(next)) {
    if (JOYCODE_OAUTH_MANAGED_KEYS.includes(key)) continue
    if (typeof value === 'string' && value.trim()) extras[key] = value
  }
  joycodeOAuthExtraCredentials.value = extras
  joycodeOAuthSucceeded.value = true
  joycodeOAuthMessage.value = t('admin.accounts.joycode.oauth.success')
  appStore.showSuccess(joycodeOAuthMessage.value)
}
// JoyCode 浏览器登录：申请官方登录地址 → 新标签打开（被拦截时降级展示可点链接）。
const handleJoycodeOAuthLogin = async () => {
  // in-flight guard：并发两个会话会互相覆盖 login_id。
  if (joycodeOAuth.loading.value) return
  joycodeOAuth.resetState()
  joycodeOAuthMessage.value = ''
  joycodeOAuthSucceeded.value = false
  joycodeOAuthExtraCredentials.value = {}
  const ok = await joycodeOAuth.startLogin()
  // 关闭弹窗后不得再弹新标签页（用户已经放弃了这次登录）。
  if (!ok || !props.show) return
  if (joycodeOAuthUrl.value) {
    // 不能把 noopener 写进 feature 串：规范要求此时 window.open 恒返回 null。
    const opened = window.open(joycodeOAuthUrl.value, '_blank')
    if (opened) {
      opened.opener = null
    } else {
      joycodeOAuthMessage.value = t('admin.accounts.joycode.oauth.popupBlocked')
    }
  }
}
// 提交粘回的回调地址：后端据此提取 pt_key 并调 userInfo 校验（本机无监听、页面报错属正常）。
const handleJoycodeOAuthSubmit = async () => {
  joycodeOAuthMessage.value = ''
  const result = await joycodeOAuth.submitCallback(joycodeCallbackUrl.value)
  // 提交在途时用户关了弹窗：表单已被重置，结果不得再写回。
  if (!props.show) return
  if (!result) {
    joycodeOAuthMessage.value =
      joycodeOAuth.error.value || t('admin.accounts.joycode.oauth.submitFailed')
    appStore.showError(joycodeOAuthMessage.value)
    return
  }
  applyJoycodeOAuthCredentials(result.credentials)
}

const devecoOAuth = useDevEcoOAuth((credentials) => {
  // 自动回调收齐（轮询拿到凭据）：直接回填，无需用户粘贴。
  applyDevEcoOAuthCredentials(credentials)
})
const devecoOAuthUrl = computed(() => devecoOAuth.loginUrl.value)
const editDevEcoJwtToken = ref('')
const devecoOAuthMessage = ref('')
const devecoOAuthSucceeded = ref(false)
// 浏览器登录拿到的额外凭据（loginType / tenant / userId / base_url / real_name…），
// 提交时合并进 credentials（accessToken 由独立输入框承载）。
const devecoOAuthExtraCredentials = ref<Record<string, string>>({})
// 粘贴框双向绑定到 composable 的 pastedUrl（410 过期时由 composable 清空）。
const devecoCallbackUrl = computed({
  get: () => devecoOAuth.pastedUrl.value,
  set: (value: string) => {
    devecoOAuth.pastedUrl.value = value
  }
})
const resetDevEcoOAuthState = () => {
  devecoOAuth.resetState()
  devecoOAuthMessage.value = ''
  devecoOAuthSucceeded.value = false
  devecoOAuthExtraCredentials.value = {}
}
// 由独立输入框承载的凭据键；不在此列表里的键一律当 extras 透传入库。
const DEVECO_OAUTH_MANAGED_KEYS: readonly string[] = ['accessToken', 'jwtToken']
const applyDevEcoOAuthCredentials = (credentials: Record<string, unknown>) => {
  // 自动回调在途时用户可能已关闭弹窗/切换账号（cancelLogin 只能取消尚未完成的
  // 会话；回调若已先到，poll 仍会一次性消费并走到这里）：结果不得写回表单，
  // 否则上一个账号的 accessToken/extras 会混进下一次保存。与提交路径的 show 守卫同口径。
  if (!props.show || !props.account || props.account.platform !== 'deveco') return
  const next: Record<string, unknown> = { ...credentials }
  // 浏览器登录签发全新 accessToken：直接赋值回填，不走「留空=沿用」逻辑。
  if (next.accessToken) editApiKey.value = String(next.accessToken)
  if (next.jwtToken) editDevEcoJwtToken.value = String(next.jwtToken)
  const extras: Record<string, string> = {}
  for (const [key, value] of Object.entries(next)) {
    if (DEVECO_OAUTH_MANAGED_KEYS.includes(key)) continue
    if (typeof value === 'string' && value.trim()) extras[key] = value
    if (typeof value === 'number' && Number.isFinite(value)) extras[key] = String(value)
  }
  devecoOAuthExtraCredentials.value = extras
  devecoOAuthSucceeded.value = true
  devecoOAuthMessage.value = t('admin.accounts.deveco.oauth.success')
  appStore.showSuccess(devecoOAuthMessage.value)
}
// JoyCode 浏览器登录：申请官方登录地址 → 新标签打开（被拦截时降级展示可点链接）。
const handleDevEcoOAuthLogin = async () => {
  // in-flight guard：并发两个会话会互相覆盖 login_id。
  if (devecoOAuth.loading.value) return
  devecoOAuth.resetState()
  devecoOAuthMessage.value = ''
  devecoOAuthSucceeded.value = false
  devecoOAuthExtraCredentials.value = {}
  const ok = await devecoOAuth.startLogin()
  // 关闭弹窗后不得再弹新标签页（用户已经放弃了这次登录）。
  if (!ok || !props.show) return
  if (devecoOAuthUrl.value) {
    // 不能把 noopener 写进 feature 串：规范要求此时 window.open 恒返回 null。
    const opened = window.open(devecoOAuthUrl.value, '_blank')
    if (opened) {
      opened.opener = null
    } else {
      devecoOAuthMessage.value = t('admin.accounts.deveco.oauth.popupBlocked')
    }
  }
}
// 提交粘回的回调地址：后端据此提取 pt_key 并调 userInfo 校验（本机无监听、页面报错属正常）。
const handleDevEcoOAuthSubmit = async () => {
  devecoOAuthMessage.value = ''
  const result = await devecoOAuth.submitCallback(devecoCallbackUrl.value)
  // 提交在途时用户关了弹窗：表单已被重置，结果不得再写回。
  if (!props.show) return
  if (!result) {
    devecoOAuthMessage.value =
      devecoOAuth.error.value || t('admin.accounts.deveco.oauth.submitFailed')
    appStore.showError(devecoOAuthMessage.value)
    return
  }
  applyDevEcoOAuthCredentials(result.credentials)
}
// realm 切换时放弃当前会话（login_id 与 realm 绑定，粘回旧域链接会换错凭据）。
watch(editTraeRealm, () => {
  if (props.account?.platform !== 'trae' || syncingForm.value) return
  if (traeOAuth.loginId.value) {
    // 会话已作废：同步通知后端释放（取消失败静默，会话 15 分钟后自然过期）。
    void traeOAuth.cancelLogin()
    resetTraeOAuthState()
  }
})
// Trae realm 变更时同步默认 base url（用户自定义地址不覆盖）。
watch(editTraeRealm, (realm, previousRealm) => {
  if (props.account?.platform !== 'trae' || syncingForm.value) return
  if (!editBaseUrl.value.trim() || editBaseUrl.value === defaultTraeBaseUrl(previousRealm)) {
    editBaseUrl.value = defaultTraeBaseUrl(realm)
  }
})
// ── WorkBuddy OAuth 设备授权登录 ──
const workbuddyOAuth = useWorkBuddyOAuth()
const workbuddyOAuthUrl = computed(() => workbuddyOAuth.authUrl.value)
const workbuddyOAuthMessage = ref('')
const workbuddyOAuthSucceeded = ref(false)
const resetWorkBuddyOAuthState = () => {
  workbuddyOAuth.resetState()
  workbuddyOAuthMessage.value = ''
  workbuddyOAuthSucceeded.value = false
}
const applyWorkBuddyOAuthToken = (token: WorkBuddyTokenInfo) => {
  // 直接赋值回填（OAuth 获取的是完整新凭据，不走「留空=沿用」逻辑）。
  if (token.access_token) editWorkbuddyAccessToken.value = String(token.access_token)
  if (token.refresh_token) editWorkbuddyRefreshToken.value = String(token.refresh_token)
  if (token.uid) editWorkbuddyUid.value = String(token.uid)
  if (token.enterprise_id) editWorkbuddyEnterpriseId.value = String(token.enterprise_id)
  workbuddyOAuthSucceeded.value = true
  workbuddyOAuthMessage.value = t('admin.accounts.workbuddy.oauthSuccess')
  appStore.showSuccess(workbuddyOAuthMessage.value)
}
const handleWorkBuddyOAuthLogin = async () => {
  resetWorkBuddyOAuthState()
  const ok = await workbuddyOAuth.generateAuthUrl(editWorkbuddyRealm.value, form.proxy_id)
  if (!ok) return
  workbuddyOAuth.startPolling(
    {
      onCompleted: (token) => applyWorkBuddyOAuthToken(token),
      onTimeout: () => {
        workbuddyOAuthMessage.value = t('admin.accounts.workbuddy.oauthTimeout')
      },
      onError: () => {
        workbuddyOAuthMessage.value = t('admin.accounts.workbuddy.oauthWaiting')
      },
    },
    { realm: editWorkbuddyRealm.value, proxyId: form.proxy_id }
  )
}
const { copyToClipboard } = useClipboard()
const copyWorkBuddyAuthUrl = () => {
  if (workbuddyOAuthUrl.value) {
    copyToClipboard(
      workbuddyOAuthUrl.value,
      t('admin.accounts.workbuddy.oauthCopySuccess')
    )
  }
}
// realm 切换时放弃当前授权链接与轮询（state 与 realm 绑定，避免兑换错域）。
watch(editWorkbuddyRealm, () => {
  if (props.account?.platform !== 'workbuddy') return
  resetWorkBuddyOAuthState()
})
// 组件卸载时清理 WorkBuddy / Qoder OAuth 轮询定时器。
onBeforeUnmount(() => {
  workbuddyOAuth.stopPolling()
  qoderOAuth.stopPolling()
  // Trae 浏览器登录：停倒计时定时器并放弃会话（失败静默）。
  traeOAuth.stopCountdown()
  void traeOAuth.cancelLogin()
  // JoyCode 浏览器登录：同口径停轮询/倒计时并放弃会话——否则回调监听端口
  // 与轮询定时器要挂到 10 分钟 TTL 才释放。
  void joycodeOAuth.cancelLogin()
  void devecoOAuth.cancelLogin()
})
// ── Qoder OAuth 设备授权登录 ──
const qoderOAuth = useQoderOAuth()
const qoderOAuthUrl = computed(() => qoderOAuth.loginUrl.value)
const qoderOAuthMessage = ref('')
const qoderOAuthSucceeded = ref(false)
const resetQoderOAuthState = () => {
  qoderOAuth.resetState()
  qoderOAuthMessage.value = ''
  qoderOAuthSucceeded.value = false
}
const applyQoderOAuthCredentials = (credentials: Record<string, string>) => {
  // 直接赋值回填（OAuth 获取的是完整新凭据，不走「留空=沿用」逻辑）。
  if (credentials.access_token) editQoderAccessToken.value = String(credentials.access_token)
  if (credentials.refresh_token) editQoderRefreshToken.value = String(credentials.refresh_token)
  if (credentials.uid) editQoderUid.value = String(credentials.uid)
  qoderOAuthSucceeded.value = true
  qoderOAuthMessage.value = t('admin.accounts.qoder.oauthSuccess')
  appStore.showSuccess(qoderOAuthMessage.value)
}
const handleQoderOAuthLogin = async () => {
  resetQoderOAuthState()
  const ok = await qoderOAuth.generateAuthUrl(editQoderRealm.value)
  if (!ok) return
  if (qoderOAuthUrl.value) {
    window.open(qoderOAuthUrl.value, '_blank', 'noopener,noreferrer')
  }
  qoderOAuth.startPolling(
    {
      onCompleted: (credentials) => applyQoderOAuthCredentials(credentials),
      onTimeout: () => {
        qoderOAuthMessage.value = t('admin.accounts.qoder.oauthTimeout')
      },
      onError: () => {
        qoderOAuthMessage.value = t('admin.accounts.qoder.oauthPending')
      },
    },
    { realm: editQoderRealm.value }
  )
}
// Qoder realm 切换时放弃当前授权链接与轮询（login_id 与 realm 绑定，避免兑换错域）。
watch(editQoderRealm, () => {
  if (props.account?.platform !== 'qoder') return
  resetQoderOAuthState()
})
function currentOpenCodeOrCNMode(): CnAccountMode | OpenCodeAccountMode {
  return props.account?.platform === 'opencode_go' ? editOpenCodeAccountMode.value : editAccountMode.value
}
// 智谱团队版 Coding Plan：组织/项目 ID，写入 credentials 供额度探测切换团队端点
const editZhipuOrganization = ref('')
const editZhipuProject = ref('')
const editAdaptiveBaseUrls = ref<Record<CnNativeApiProtocol, string>>({
  chat_completions: '',
  anthropic: '',
  responses: ''
})
// 回填窗口标志：syncFormFromAccount 会同步改写 editAccountMode / editApiProtocol，
// 而 watcher（pre-flush）在同步代码执行完之后才触发——若不抑制，会把刚恢复的
// 存储版 base_url（可能是用户自定义/中转地址）覆盖为官方预设并在下次保存时持久化。
// nextTick 后解除，此后用户主动切换模式/协议仍正常联动重置。
const syncingForm = ref(false)
const cnAccountModeOptions = computed<Array<{ value: CnAccountMode; labelKey: 'payg' | 'coding' }>>(
  () => {
    // DeepSeek 无 coding 套餐（与创建弹窗一致），仅保留按量付费。
    if (props.account?.platform === 'deepseek') {
      return [{ value: 'payg', labelKey: 'payg' }]
    }
    return [
      { value: 'payg', labelKey: 'payg' },
      { value: 'coding', labelKey: 'coding' }
    ]
  }
)
const cnProtocolOptions = computed<Array<{ value: CnApiProtocol; labelKey: string }>>(() => {
  const opts: Array<{ value: CnApiProtocol; labelKey: string }> = [
    { value: 'adaptive', labelKey: 'adaptive' },
    { value: 'chat_completions', labelKey: 'chatCompletions' },
    { value: 'anthropic', labelKey: 'anthropic' }
  ]
  if (cnSupportsNativeResponses(props.account?.platform ?? '')) {
    opts.push({ value: 'responses', labelKey: 'responses' })
  }
  return opts
})
const editAdaptiveProtocolOptions = computed<Array<{ value: CnNativeApiProtocol; labelKey: string }>>(() => {
  const opts: Array<{ value: CnNativeApiProtocol; labelKey: string }> = [
    { value: 'chat_completions', labelKey: 'chatCompletions' },
    { value: 'anthropic', labelKey: 'anthropic' }
  ]
  if (cnSupportsNativeResponses(props.account?.platform ?? '')) opts.push({ value: 'responses', labelKey: 'responses' })
  return opts
})
watch(editApiProtocol, (protocol, previousProtocol) => {
  if (!isCNApiKeyAccount.value || syncingForm.value) return
  if (protocol === 'adaptive') {
    const defaults = defaultCNAdaptiveBaseUrls(adaptivePresetPlatform.value, currentOpenCodeOrCNMode())
    for (const item of editAdaptiveProtocolOptions.value) {
      if (!editAdaptiveBaseUrls.value[item.value]) editAdaptiveBaseUrls.value[item.value] = defaults[item.value]
    }
    if (previousProtocol !== 'adaptive' && editBaseUrl.value.trim()) {
      editAdaptiveBaseUrls.value[previousProtocol] = editBaseUrl.value.trim()
    }
    editBaseUrl.value = editAdaptiveBaseUrls.value.chat_completions
    return
  }
  if (previousProtocol === 'adaptive') {
    editBaseUrl.value = editAdaptiveBaseUrls.value[protocol] ||
      defaultCNBaseUrl(props.account!.platform, currentOpenCodeOrCNMode(), protocol)
    return
  }
  editBaseUrl.value = defaultCNBaseUrl(props.account!.platform, currentOpenCodeOrCNMode(), protocol)
})
watch(editAccountMode, (mode, previousMode) => {
  if (!isCNApiKeyAccount.value || syncingForm.value) return
  if (props.account?.platform === 'opencode_go') return
  // deepseek 无 coding 套餐：防御性回退（UI 已隐藏该选项）。
  const effectiveMode = props.account!.platform === 'deepseek' && mode === 'coding' ? 'payg' : mode
  if (effectiveMode !== mode) {
    editAccountMode.value = effectiveMode
    return
  }
  if (editApiProtocol.value === 'adaptive') {
    const previousDefaults = defaultCNAdaptiveBaseUrls(adaptivePresetPlatform.value, previousMode)
    const nextDefaults = defaultCNAdaptiveBaseUrls(adaptivePresetPlatform.value, mode)
    for (const item of editAdaptiveProtocolOptions.value) {
      if (!editAdaptiveBaseUrls.value[item.value] || editAdaptiveBaseUrls.value[item.value] === previousDefaults[item.value]) {
        editAdaptiveBaseUrls.value[item.value] = nextDefaults[item.value]
      }
    }
    editBaseUrl.value = editAdaptiveBaseUrls.value.chat_completions
    return
  }
  editBaseUrl.value = defaultCNBaseUrl(props.account!.platform, mode, editApiProtocol.value)
})
watch(editOpenCodeAccountMode, (mode, previousMode) => {
  if (!isCNApiKeyAccount.value || props.account?.platform !== 'opencode_go' || syncingForm.value) return
  if (editApiProtocol.value === 'adaptive') {
    const previousDefaults = defaultCNAdaptiveBaseUrls('opencode_go', previousMode)
    const nextDefaults = defaultCNAdaptiveBaseUrls('opencode_go', mode)
    for (const item of editAdaptiveProtocolOptions.value) {
      if (!editAdaptiveBaseUrls.value[item.value] || editAdaptiveBaseUrls.value[item.value] === previousDefaults[item.value]) {
        editAdaptiveBaseUrls.value[item.value] = nextDefaults[item.value]
      }
    }
    editBaseUrl.value = editAdaptiveBaseUrls.value.chat_completions
  } else {
    editBaseUrl.value = defaultCNBaseUrl('opencode_go', mode, editApiProtocol.value)
  }
  const previousRules = JSON.stringify(defaultOpenCodeProtocolRules(previousMode))
  if (JSON.stringify(editOpenCodeGoProtocolRules.value) === previousRules) {
    editOpenCodeGoProtocolRules.value = cloneOpenCodeGoProtocolRules(defaultOpenCodeProtocolRules(mode))
  }
})
// WorkBuddy realm 变更时同步默认 base url（用户自定义地址不覆盖）。
watch(editWorkbuddyRealm, (realm, previousRealm) => {
  if (props.account?.platform !== 'workbuddy' || syncingForm.value) return
  if (!editBaseUrl.value.trim() || editBaseUrl.value === defaultWorkBuddyBaseUrl(previousRealm)) {
    editBaseUrl.value = defaultWorkBuddyBaseUrl(realm)
  }
})
const cnProtocolDescKey = computed(
  () => cnProtocolOptions.value.find(o => o.value === editApiProtocol.value)?.labelKey ?? 'chatCompletions'
)
// 点击预设端点：回填 base url 与对应模式/协议。
function onCnPresetSelect(preset: { mode: CnAccountMode; protocol: CnApiProtocol; url: string }) {
  editAccountMode.value = preset.mode
  editApiProtocol.value = preset.protocol
  editBaseUrl.value = preset.url
}
// Bedrock credentials
const editBedrockAccessKeyId = ref('')
const editBedrockSecretAccessKey = ref('')
const editBedrockSessionToken = ref('')
const editBedrockRegion = ref('')
const editBedrockForceGlobal = ref(false)
const editBedrockApiKeyValue = ref('')
const editVertexProjectId = ref('')
const editVertexClientEmail = ref('')
const editVertexLocation = ref('us-central1')
const isBedrockAPIKeyMode = computed(() =>
  props.account?.type === 'bedrock' &&
  (props.account?.credentials as Record<string, unknown>)?.auth_mode === 'apikey'
)
const modelMappings = ref<ModelMapping[]>([])
const openAICompactModelMappings = ref<ModelMapping[]>([])
const modelRestrictionMode = ref<'whitelist' | 'mapping'>('whitelist')
const allowedModels = ref<string[]>([])
const DEFAULT_POOL_MODE_RETRY_COUNT = 3
const MAX_POOL_MODE_RETRY_COUNT = 10
const DEFAULT_POOL_MODE_RETRY_STATUS_CODES = [401, 403, 429]
const GROK_CLIENT_TOOL_CACHE_EXTRA_KEY = 'grok_client_tool_cache_enabled'
const poolModeEnabled = ref(false)
const poolModeRetryCount = ref(DEFAULT_POOL_MODE_RETRY_COUNT)
const poolModeRetryStatusCodesInput = ref('')

function parsePoolModeRetryStatusCodes(input: string): number[] {
  if (!input || !input.trim()) return []
  const seen = new Set<number>()
  const out: number[] = []
  for (const token of input.split(/[,\s]+/)) {
    const trimmed = token.trim()
    if (!trimmed) continue
    const n = Number(trimmed)
    if (!Number.isFinite(n) || !Number.isInteger(n)) continue
    if (n < 100 || n > 599) continue
    if (seen.has(n)) continue
    seen.add(n)
    out.push(n)
  }
  return out.sort((a, b) => a - b)
}

function formatPoolModeRetryStatusCodes(value: unknown): string {
  if (!Array.isArray(value)) return ''
  const out: number[] = []
  const seen = new Set<number>()
  for (const v of value) {
    const n = typeof v === 'string' ? Number(v.trim()) : Number(v)
    if (!Number.isFinite(n) || !Number.isInteger(n)) continue
    if (n < 100 || n > 599) continue
    if (seen.has(n)) continue
    seen.add(n)
    out.push(n)
  }
  return out.sort((a, b) => a - b).join(', ')
}
const customErrorCodesEnabled = ref(false)
const selectedErrorCodes = ref<number[]>([])
const customErrorCodeInput = ref<number | null>(null)
const headerOverrideEnabled = ref(false)
const headerOverrideRows = ref<HeaderOverrideRow[]>([])

const headerOverrideCapable = computed(
  () => !!props.account && isHeaderOverrideCapable(props.account.platform, props.account.type)
)

// Grok OAuth 自定义上游地址（仅转发端点；OAuth 授权/令牌刷新不受影响）
const grokOAuthCustomBaseUrlEnabled = ref(false)
const grokOAuthBaseUrl = ref('')
// Grok Free OAuth accounts use client-tool prompt caching by default. Keep an
// explicit false in the account extra as the opt-out signal.
const grokClientToolCacheEnabled = ref(true)
const isGrokOAuthAccount = computed(
  () => props.account?.platform === 'grok' && props.account?.type === 'oauth'
)
const grokMediaEligibilityMode = ref<GrokMediaEligibilityMode>('auto')
const grokMediaEligibilityInitialMode = ref<GrokMediaEligibilityMode>('auto')
const grokMediaEligibilityState = ref<GrokMediaEligibilityState | null>(null)
const grokMediaEligibilityLoading = ref(false)
const grokMediaEligibilityError = ref('')
let grokMediaEligibilityRequestVersion = 0

const modeFromGrokMediaExtra = (extra: Record<string, unknown> | undefined): GrokMediaEligibilityMode => {
  if (extra?.grok_media_eligible === true) return 'enabled'
  if (extra?.grok_media_eligible === false) return 'disabled'
  return 'auto'
}

const loadGrokMediaEligibility = async (accountID: number): Promise<GrokMediaEligibilityState | null> => {
  if (!isGrokOAuthAccount.value || typeof adminAPI.accounts.getGrokMediaEligibility !== 'function') {
    return null
  }
  const requestVersion = ++grokMediaEligibilityRequestVersion
  grokMediaEligibilityLoading.value = true
  grokMediaEligibilityError.value = ''
  try {
    const state = await adminAPI.accounts.getGrokMediaEligibility(accountID)
    if (requestVersion !== grokMediaEligibilityRequestVersion) return null
    grokMediaEligibilityState.value = state
    grokMediaEligibilityMode.value = state.mode
    grokMediaEligibilityInitialMode.value = state.mode
    return state
  } catch (error: any) {
    if (requestVersion !== grokMediaEligibilityRequestVersion) return null
    grokMediaEligibilityError.value = error?.message || t('admin.accounts.grokMediaEligibility.loadFailed')
    return null
  } finally {
    if (requestVersion === grokMediaEligibilityRequestVersion) {
      grokMediaEligibilityLoading.value = false
    }
  }
}

const interceptWarmupRequests = ref(false)
const autoPauseOnExpired = ref(false)
const autoPause5hThreshold = ref<number | null>(null)
const autoPause7dThreshold = ref<number | null>(null)
const autoPause5hDisabled = ref(false)
const autoPause7dDisabled = ref(false)
const autoResetCreditEnabled = ref(false)
const autoResetCredit5hThreshold = ref(100)
const autoResetCredit7dThreshold = ref(100)
const upstreamBillingAutoProbeEnabled = ref(false)
const upstreamBillingRateSyncEnabled = ref(false)
const mixedScheduling = ref(false) // For antigravity accounts: enable mixed scheduling
// 上游ID：直接上游声明请求标识的响应头名，留空不记录。
const upstreamRequestIdHeader = ref('')
const readUpstreamRequestIdHeader = (extra: unknown): string => {
  const value = (extra as Record<string, unknown> | undefined)?.upstream_request_id_header
  return typeof value === 'string' ? value : ''
}
const allowOverages = ref(false) // For antigravity accounts: enable AI Credits overages
const antigravityProjectId = ref('')
const antigravityModelRestrictionMode = ref<'whitelist' | 'mapping'>('whitelist')
const antigravityWhitelistModels = ref<string[]>([])
const antigravityModelMappings = ref<ModelMapping[]>([])
const isSyncingAntigravityUpstream = ref(false)
const tempUnschedEnabled = ref(false)
const accountSchedulingThresholdOverrideEnabled = ref(false)
const accountSchedulingThresholdOverrideValue = ref(100)
const ACCOUNT_SCHEDULING_THRESHOLD_CREDENTIAL_KEY = 'account_scheduling_threshold'
const supportsAccountSchedulingThresholdOverride = computed(() =>
  supportsAccountSchedulingThresholdOverridePlatform(props.account?.platform)
)
const tempUnschedRules = ref<TempUnschedRuleForm[]>([])
const getModelMappingKey = createStableObjectKeyResolver<ModelMapping>('edit-model-mapping')
const getOpenAICompactModelMappingKey = createStableObjectKeyResolver<ModelMapping>('edit-openai-compact-model-mapping')
const getAntigravityModelMappingKey = createStableObjectKeyResolver<ModelMapping>('edit-antigravity-model-mapping')
const getTempUnschedRuleKey = createStableObjectKeyResolver<TempUnschedRuleForm>('edit-temp-unsched-rule')

const showMixedChannelWarning = ref(false)
const mixedChannelWarningDetails = ref<{ groupName: string; currentPlatform: string; otherPlatform: string } | null>(
  null
)
const mixedChannelWarningRawMessage = ref('')
const mixedChannelWarningAction = ref<(() => Promise<void>) | null>(null)
const antigravityMixedChannelConfirmed = ref(false)

// Quota control state (Anthropic OAuth/SetupToken only)
const windowCostEnabled = ref(false)
const windowCostLimit = ref<number | null>(null)
const windowCostStickyReserve = ref<number | null>(null)
const sessionLimitEnabled = ref(false)
const maxSessions = ref<number | null>(null)
const sessionIdleTimeout = ref<number | null>(null)
const rpmLimitEnabled = ref(false)
const baseRpm = ref<number | null>(null)
const rpmStrategy = ref<'tiered' | 'sticky_exempt'>('tiered')
const rpmStickyBuffer = ref<number | null>(null)
const userMsgQueueMode = ref('')
const umqModeOptions = computed(() => [
  { value: '', label: t('admin.accounts.quotaControl.rpmLimit.umqModeOff') },
  { value: 'throttle', label: t('admin.accounts.quotaControl.rpmLimit.umqModeThrottle') },
  { value: 'serialize', label: t('admin.accounts.quotaControl.rpmLimit.umqModeSerialize') },
])
// TLS 指纹伪装三态（防封加固语义修正）：
//   tlsFingerprintOverride —— 管理员表态：null=跟随平台默认，true/false=显式覆盖。
//   tlsFingerprintPlatformDefault —— 该平台级默认是否开启（后端 tls_fingerprint_platform_default）。
// 开关显示的是「真实生效值」而非「是否表态」：WorkBuddy/Trae/Qoder 平台默认开启，
// 旧实现只看 enable_tls_fingerprint===true，导致这些账号永远显示 OFF 而实际在伪装。
const tlsFingerprintOverride = ref<boolean | null>(null)
const tlsFingerprintPlatformDefault = ref(false)
const tlsFingerprintEnabled = computed(
  () => tlsFingerprintOverride.value ?? tlsFingerprintPlatformDefault.value,
)
const tlsFingerprintIsInherit = computed(() => tlsFingerprintOverride.value === null)
const toggleTlsFingerprint = () => {
  // 拨开关即表态：从「跟随默认」变为与当前生效值相反的显式覆盖。
  tlsFingerprintOverride.value = !tlsFingerprintEnabled.value
}
const resetTlsFingerprintToDefault = () => {
  tlsFingerprintOverride.value = null
}
const tlsFingerprintProfileId = ref<number | null>(null)
const tlsFingerprintProfiles = ref<{ id: number; name: string }[]>([])
const sessionIdMaskingEnabled = ref(false)
const cacheTTLOverrideEnabled = ref(false)
const cacheTTLOverrideTarget = ref<string>('5m')
const customBaseUrlEnabled = ref(false)
const customBaseUrl = ref('')

// OpenAI 自动透传开关（OAuth/API Key）
const openaiPassthroughEnabled = ref(false)
// OpenAI Codex namespace 工具摊平兼容开关（仅 OAuth），缺省关闭即原样保留
const openaiFlattenNamespacesEnabled = ref(false)
const openAILongContextBillingEnabled = ref(false)
// OpenAI 订阅档位（Plus / Pro 20x / Pro 5x / Business Standard / Business Premium / Free）手动覆盖值,
// 存于 credentials.plan_type;'' 表示清空/自动识别
const editPlanType = ref<string>('')
const openAICompactMode = ref<OpenAICompactMode>('auto')
const openAIResponsesMode = ref<OpenAIResponsesMode>('auto')
// Images 非流式响应缺 b64_json 时由网关下载 url 回填（仅 OpenAI API Key）。
const openAIImagesUrlToB64JsonEnabled = ref(false)
const openAIEndpointCapabilities = ref<OpenAIEndpointCapability[]>(['chat_completions', 'embeddings'])
const openaiOAuthResponsesWebSocketV2Mode = ref<OpenAIWSMode>(OPENAI_WS_MODE_OFF)
const openaiAPIKeyResponsesWebSocketV2Mode = ref<OpenAIWSMode>(OPENAI_WS_MODE_OFF)
const codexCLIOnlyEnabled = ref(false)
const codexCLIOnlyAppServerEnabled = ref(false)
type CodexFingerprintMode = 'off' | 'device' | 'session' | 'full'
const codexFingerprintMode = ref<CodexFingerprintMode>('off')
type CodexImageToolMode = 'inherit' | 'enabled' | 'disabled' | 'block'
const codexImageToolMode = ref<CodexImageToolMode>('inherit')
type AnthropicAPIKeyAuthScheme = 'x_api_key' | 'authorization_bearer'
const anthropicPassthroughEnabled = ref(false)
const anthropicAPIKeyAuthScheme = ref<AnthropicAPIKeyAuthScheme>('x_api_key')
const webSearchEmulationMode = ref('default')
const webSearchGlobalEnabled = ref(false)
const {
  globalEnabled: quotaNotifyGlobalEnabled,
  state: quotaNotifyState,
  loadGlobalState: loadQuotaNotifyGlobal,
  loadFromExtra: loadQuotaNotifyFromExtra,
  writeToExtra: writeQuotaNotifyToExtra,
  reset: resetQuotaNotify,
} = useQuotaNotifyState()

// Load global feature states once
adminAPI.settings.getWebSearchEmulationConfig().then(cfg => {
  webSearchGlobalEnabled.value = cfg?.enabled === true && (cfg?.providers?.length ?? 0) > 0
}).catch(() => { webSearchGlobalEnabled.value = false })

loadQuotaNotifyGlobal()
const editQuotaLimit = ref<number | null>(null)
const editQuotaDailyLimit = ref<number | null>(null)
const editQuotaWeeklyLimit = ref<number | null>(null)
const editDailyResetMode = ref<'rolling' | 'fixed' | null>(null)
const editDailyResetHour = ref<number | null>(null)
const editWeeklyResetMode = ref<'rolling' | 'fixed' | null>(null)
const editWeeklyResetDay = ref<number | null>(null)
const editWeeklyResetHour = ref<number | null>(null)
const editResetTimezone = ref<string | null>(null)
const codexFingerprintModeOptions = computed(() => [
  { value: 'off' as CodexFingerprintMode, label: t('admin.accounts.openai.codexFingerprintOff') },
  { value: 'device' as CodexFingerprintMode, label: t('admin.accounts.openai.codexFingerprintDevice') },
  { value: 'session' as CodexFingerprintMode, label: t('admin.accounts.openai.codexFingerprintSession') },
  { value: 'full' as CodexFingerprintMode, label: t('admin.accounts.openai.codexFingerprintFull') },
])

const openAIWSModeOptions = computed(() => [
  { value: OPENAI_WS_MODE_OFF, label: t('admin.accounts.openai.wsModeOff') },
  { value: OPENAI_WS_MODE_CTX_POOL, label: t('admin.accounts.openai.wsModeCtxPool') },
  { value: OPENAI_WS_MODE_PASSTHROUGH, label: t('admin.accounts.openai.wsModePassthrough') },
  { value: OPENAI_WS_MODE_HTTP_BRIDGE, label: t('admin.accounts.openai.wsModeHttpBridge') }
])
const openaiResponsesWebSocketV2Mode = computed({
  get: () => {
    if (props.account?.type === 'apikey') {
      return openaiAPIKeyResponsesWebSocketV2Mode.value
    }
    return openaiOAuthResponsesWebSocketV2Mode.value
  },
  set: (mode: OpenAIWSMode) => {
    if (props.account?.type === 'apikey') {
      openaiAPIKeyResponsesWebSocketV2Mode.value = mode
      return
    }
    openaiOAuthResponsesWebSocketV2Mode.value = mode
  }
})
const openAIWSModeHintKey = computed(() =>
  resolveOpenAIWSModeHintKey(openaiResponsesWebSocketV2Mode.value)
)
const codexImageToolOptions = computed<Array<{
  value: CodexImageToolMode
  label: string
  description: string
  selectedCardClass: string
  selectedDotClass: string
}>>(() => [
  {
    value: 'inherit',
    label: t('admin.accounts.openai.codexImageToolInherit'),
    description: t('admin.accounts.openai.codexImageToolInheritDesc'),
    selectedCardClass: 'border-sky-300 bg-sky-50 text-sky-900 shadow-sm ring-1 ring-sky-200 dark:border-sky-700 dark:bg-sky-900/25 dark:text-sky-100 dark:ring-sky-800',
    selectedDotClass: 'border-sky-500 bg-sky-500 text-white'
  },
  {
    value: 'enabled',
    label: t('admin.accounts.openai.codexImageToolEnabled'),
    description: t('admin.accounts.openai.codexImageToolEnabledDesc'),
    selectedCardClass: 'border-emerald-300 bg-emerald-50 text-emerald-900 shadow-sm ring-1 ring-emerald-200 dark:border-emerald-700 dark:bg-emerald-900/25 dark:text-emerald-100 dark:ring-emerald-800',
    selectedDotClass: 'border-emerald-500 bg-emerald-500 text-white'
  },
  {
    value: 'disabled',
    label: t('admin.accounts.openai.codexImageToolDisabled'),
    description: t('admin.accounts.openai.codexImageToolDisabledDesc'),
    selectedCardClass: 'border-amber-300 bg-amber-50 text-amber-900 shadow-sm ring-1 ring-amber-200 dark:border-amber-700 dark:bg-amber-900/25 dark:text-amber-100 dark:ring-amber-800',
    selectedDotClass: 'border-amber-500 bg-amber-500 text-white'
  },
  {
    value: 'block',
    label: t('admin.accounts.openai.codexImageToolBlock'),
    description: t('admin.accounts.openai.codexImageToolBlockDesc'),
    selectedCardClass: 'border-rose-300 bg-rose-50 text-rose-900 shadow-sm ring-1 ring-rose-200 dark:border-rose-700 dark:bg-rose-900/25 dark:text-rose-100 dark:ring-rose-800',
    selectedDotClass: 'border-rose-500 bg-rose-500 text-white'
  }
])
const codexImageToolBadgeLabel = computed(() => {
  switch (codexImageToolMode.value) {
    case 'enabled':
      return t('admin.accounts.openai.codexImageToolBadgeEnabled')
    case 'disabled':
      return t('admin.accounts.openai.codexImageToolBadgeDisabled')
    case 'block':
      return t('admin.accounts.openai.codexImageToolBadgeBlock')
    default:
      return t('admin.accounts.openai.codexImageToolBadgeInherit')
  }
})
const codexImageToolBadgeClass = computed(() => {
  switch (codexImageToolMode.value) {
    case 'enabled':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
    case 'disabled':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
    case 'block':
      return 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300'
    default:
      return 'bg-slate-100 text-slate-600 dark:bg-dark-600 dark:text-slate-300'
  }
})
const openAICompactModeOptions = computed(() => [
  { value: 'auto', label: t('admin.accounts.openai.compactModeAuto') },
  { value: 'force_on', label: t('admin.accounts.openai.compactModeForceOn') },
  { value: 'force_off', label: t('admin.accounts.openai.compactModeForceOff') }
])
// OpenAI 订阅档位手动覆盖选项(清空 + Plus/Pro/Free;别名/自定义值友好显示且保留 canonical)
const planTypeOptions = computed(() =>
  buildPlanTypeOptions(editPlanType.value, t('admin.accounts.openai.planTypeClear'))
)
const openAIResponsesModeOptions = computed(() => [
  { value: 'auto', label: t('admin.accounts.openai.responsesModeAuto') },
  { value: 'force_responses', label: t('admin.accounts.openai.responsesModeForceResponses') },
  { value: 'force_chat_completions', label: t('admin.accounts.openai.responsesModeForceChatCompletions') }
])
const openAITextEndpointCapabilityLabel = computed(() => {
  if (openAIResponsesMode.value === 'force_responses') {
    return t('admin.accounts.openai.capabilityResponses')
  }
  if (openAIResponsesMode.value === 'force_chat_completions') {
    return t('admin.accounts.openai.capabilityChatCompletions')
  }
  const extra = props.account?.extra as Record<string, unknown> | undefined
  if (extra?.openai_responses_supported === true) {
    return t('admin.accounts.openai.capabilityResponsesAuto')
  }
  if (extra?.openai_responses_supported === false) {
    return t('admin.accounts.openai.capabilityChatCompletionsAuto')
  }
  return t('admin.accounts.openai.capabilityTextAuto')
})
const openAIEndpointCapabilityOptions = computed<{ value: OpenAIEndpointCapability; label: string }[]>(() => [
  { value: 'chat_completions', label: openAITextEndpointCapabilityLabel.value },
  { value: 'embeddings', label: t('admin.accounts.openai.capabilityEmbeddings') }
])
const openAITextGenerationCapabilityEnabled = computed(() =>
  openAIEndpointCapabilities.value.includes('chat_completions')
)

const normalizeOpenAIEndpointCapabilities = (values: OpenAIEndpointCapability[]) => {
  const allowed: OpenAIEndpointCapability[] = ['chat_completions', 'embeddings']
  const selected = allowed.filter((value) => values.includes(value))
  return selected.length > 0 ? selected : allowed
}

const readOpenAIEndpointCapabilities = (credentials?: Record<string, unknown>): OpenAIEndpointCapability[] => {
  const raw = credentials?.openai_capabilities
  if (Array.isArray(raw)) {
    return normalizeOpenAIEndpointCapabilities(
      raw.filter((value): value is OpenAIEndpointCapability =>
        value === 'chat_completions' || value === 'embeddings'
      )
    )
  }
  if (raw !== null && typeof raw === 'object') {
    const capabilityMap = raw as Record<string, unknown>
    return normalizeOpenAIEndpointCapabilities(
      openAIEndpointCapabilityOptions.value
        .map((option) => option.value)
        .filter((value) => capabilityMap[value] === true)
    )
  }
  return ['chat_completions', 'embeddings']
}

const toggleOpenAIEndpointCapability = (capability: OpenAIEndpointCapability, event?: Event) => {
  if (openAIEndpointCapabilities.value.includes(capability)) {
    if (openAIEndpointCapabilities.value.length <= 1) {
      const input = event?.target as HTMLInputElement | null
      if (input) input.checked = true
      return
    }
    openAIEndpointCapabilities.value = openAIEndpointCapabilities.value.filter(
      (value) => value !== capability
    )
    if (!openAITextGenerationCapabilityEnabled.value) {
      openAIResponsesMode.value = 'auto'
    }
    return
  }
  openAIEndpointCapabilities.value = normalizeOpenAIEndpointCapabilities([
    ...openAIEndpointCapabilities.value,
    capability
  ])
}

const applyOpenAIEndpointCapabilities = (credentials: Record<string, unknown>) => {
  const capabilities = normalizeOpenAIEndpointCapabilities(openAIEndpointCapabilities.value)
  if (capabilities.length === 2) {
    delete credentials.openai_capabilities
    return
  }
  credentials.openai_capabilities = capabilities
}
const normalizeOpenAIResponsesMode = (mode: unknown): OpenAIResponsesMode => {
  if (mode === 'force_responses' || mode === 'force_chat_completions') {
    return mode
  }
  return 'auto'
}
const isOpenAIModelRestrictionDisabled = computed(() =>
  props.account?.platform === 'openai' && openaiPassthroughEnabled.value
)
const openAIResponsesStatusKey = computed(() => {
  if (openAIResponsesMode.value === 'force_responses') {
    return 'admin.accounts.openai.responsesStatusForcedResponses'
  }
  if (openAIResponsesMode.value === 'force_chat_completions') {
    return 'admin.accounts.openai.responsesStatusForcedChatCompletions'
  }
  const extra = props.account?.extra as Record<string, unknown> | undefined
  if (extra?.openai_responses_supported === true) {
    return 'admin.accounts.openai.responsesStatusAutoSupported'
  }
  if (extra?.openai_responses_supported === false) {
    return 'admin.accounts.openai.responsesStatusAutoUnsupported'
  }
  return 'admin.accounts.openai.responsesStatusAutoUnknown'
})
const openAICompactStatusKey = computed(() => {
  const extra = props.account?.extra as Record<string, unknown> | undefined
  if (!props.account || props.account.platform !== 'openai') return ''
  const mode = typeof extra?.openai_compact_mode === 'string' ? extra.openai_compact_mode : 'auto'
  if (mode === 'force_on') return 'admin.accounts.openai.compactSupported'
  if (mode === 'force_off') return 'admin.accounts.openai.compactUnsupported'
  if (typeof extra?.openai_compact_supported === 'boolean') {
    return extra.openai_compact_supported
      ? 'admin.accounts.openai.compactSupported'
      : 'admin.accounts.openai.compactUnsupported'
  }
  return 'admin.accounts.openai.compactAuto'
})

// Computed: current preset mappings based on platform
const presetMappings = computed(() => getPresetMappingsByPlatform(props.account?.platform || 'anthropic'))
const tempUnschedPresets = computed(() => [
  {
    label: t('admin.accounts.tempUnschedulable.presets.overloadLabel'),
    rule: {
      error_code: 529,
      keywords: 'overloaded, too many',
      duration_minutes: 60,
      description: t('admin.accounts.tempUnschedulable.presets.overloadDesc')
    }
  },
  {
    label: t('admin.accounts.tempUnschedulable.presets.rateLimitLabel'),
    rule: {
      error_code: 429,
      keywords: 'rate limit, too many requests',
      duration_minutes: 10,
      description: t('admin.accounts.tempUnschedulable.presets.rateLimitDesc')
    }
  },
  {
    label: t('admin.accounts.tempUnschedulable.presets.unavailableLabel'),
    rule: {
      error_code: 503,
      keywords: 'unavailable, maintenance',
      duration_minutes: 30,
      description: t('admin.accounts.tempUnschedulable.presets.unavailableDesc')
    }
  }
])

// Computed: default base URL based on platform
const defaultBaseUrl = computed(() => {
  if (props.account?.platform === 'openai') return 'https://api.openai.com'
  if (props.account?.platform === 'gemini') return 'https://generativelanguage.googleapis.com'
  if (props.account?.platform === 'grok') return 'https://api.x.ai/v1'
  if (props.account?.platform === 'workbuddy') return defaultWorkBuddyBaseUrl(editWorkbuddyRealm.value)
  if (props.account?.platform === 'qoder') return defaultQoderBaseUrl(editQoderRealm.value)
  if (props.account?.platform === 'trae') return defaultTraeBaseUrl(editTraeRealm.value)
  // JoyCode：清空 base_url 输入框提交时回落到京东 color 网关，
  // 不能落到 anthropic 默认值（会被拼出错误端点直接调用失败）。
  if (props.account?.platform === 'joycode') return 'https://api-ai.jd.com'
  if (props.account?.platform === 'deveco') return 'https://cn.devecostudio.huawei.com'
  // CN 供应商：按当前模式/协议回落到官方预设（清空输入框提交时使用），
  // 不能落到 anthropic 默认值（会被当 CC base 拼出错误端点）。
  if (
    props.account?.platform === 'kimi' ||
    props.account?.platform === 'zhipu' ||
    props.account?.platform === 'deepseek' ||
    props.account?.platform === 'opencode_go'
  ) {
    return defaultCNBaseUrl(props.account.platform, currentOpenCodeOrCNMode(), editApiProtocol.value)
  }
  return 'https://api.anthropic.com'
})

const mixedChannelWarningMessageText = computed(() => {
  if (mixedChannelWarningDetails.value) {
    return t('admin.accounts.mixedChannelWarning', mixedChannelWarningDetails.value)
  }
  return mixedChannelWarningRawMessage.value
})

const form = reactive({
  name: '',
  notes: '',
  proxy_id: null as number | null,
  concurrency: 1,
  load_factor: null as number | null,
  priority: 1,
  rate_multiplier: 1,
  status: 'active' as 'active' | 'inactive' | 'error',
  group_ids: [] as number[],
  expires_at: null as number | null
})

const handleUpstreamBillingRateSyncChange = (enabled: boolean) => {
  upstreamBillingRateSyncEnabled.value = enabled
  if (enabled) {
    upstreamBillingAutoProbeEnabled.value = true
  }
}

const handleUpstreamBillingAutoProbeChange = (enabled: boolean) => {
  upstreamBillingAutoProbeEnabled.value = enabled
  if (!enabled) {
    upstreamBillingRateSyncEnabled.value = false
  }
}

const statusOptions = computed(() => {
  const options = [
    { value: 'active', label: t('common.active') },
    { value: 'inactive', label: t('common.inactive') }
  ]
  if (form.status === 'error') {
    options.push({ value: 'error', label: t('admin.accounts.status.error') })
  }
  return options
})

const expiresAtInput = computed({
  get: () => formatDateTimeLocal(form.expires_at),
  set: (value: string) => {
    form.expires_at = parseDateTimeLocal(value)
  }
})

// Watchers
const normalizePoolModeRetryCount = (value: number) => {
  if (!Number.isFinite(value)) {
    return DEFAULT_POOL_MODE_RETRY_COUNT
  }
  const normalized = Math.trunc(value)
  if (normalized < 0) {
    return 0
  }
  if (normalized > MAX_POOL_MODE_RETRY_COUNT) {
    return MAX_POOL_MODE_RETRY_COUNT
  }
  return normalized
}

const loadModelRestrictionFromMapping = (rawMapping?: Record<string, unknown>) => {
  const parsed = splitModelMappingObject(rawMapping)
  allowedModels.value = parsed.allowedModels
  modelMappings.value = parsed.modelMappings
  modelRestrictionMode.value =
    parsed.modelMappings.length > 0 && parsed.allowedModels.length === 0
      ? 'mapping'
      : 'whitelist'
}

const buildModelRestrictionMapping = () =>
  buildModelMappingObject('combined', allowedModels.value, modelMappings.value)

const applyOpenAIModelMappingCredentials = (credentials: Record<string, unknown>) => {
  const shouldApplyModelMapping = !openaiPassthroughEnabled.value

  if (shouldApplyModelMapping) {
    const modelMapping = buildModelRestrictionMapping()
    if (modelMapping) {
      credentials.model_mapping = modelMapping
    } else {
      delete credentials.model_mapping
    }
  } else if (!credentials.model_mapping) {
    delete credentials.model_mapping
  }

  const compactModelMapping = buildModelMappingObject('mapping', [], openAICompactModelMappings.value)
  if (compactModelMapping) {
    credentials.compact_model_mapping = compactModelMapping
  } else {
    delete credentials.compact_model_mapping
  }
}

const syncFormFromAccount = (newAccount: Account | null) => {
  if (!newAccount) {
    return
  }
  // 进入回填窗口：抑制 CN 模式/协议 watcher 联动重置 base_url（见 syncingForm 注释）。
  syncingForm.value = true
  void nextTick(() => {
    syncingForm.value = false
  })
  // 切换到另一账号时清空 JoyCode 浏览器登录会话与 extras，防止上一账号的
  // ptKey/extras 混入本账号的保存载荷（与 Trae 的隔离口径一致）。
  if (joycodeOAuth.loginId.value) {
    void joycodeOAuth.cancelLogin()
  }
  resetJoycodeOAuthState()
  if (devecoOAuth.loginId.value) {
    void devecoOAuth.cancelLogin()
  }
  resetDevEcoOAuthState()
  antigravityMixedChannelConfirmed.value = false
  showMixedChannelWarning.value = false
  mixedChannelWarningDetails.value = null
  mixedChannelWarningRawMessage.value = ''
  mixedChannelWarningAction.value = null
  form.name = newAccount.name
  form.notes = newAccount.notes || ''
  form.proxy_id = newAccount.proxy_id
  form.concurrency = newAccount.concurrency
  form.load_factor = newAccount.load_factor ?? null
  form.priority = newAccount.priority
  form.rate_multiplier = newAccount.rate_multiplier ?? 1
  form.status = (newAccount.status === 'active' || newAccount.status === 'inactive' || newAccount.status === 'error')
    ? newAccount.status
    : 'active'
  form.group_ids = newAccount.group_ids || []
  form.expires_at = newAccount.expires_at ?? null

  // Load intercept warmup requests setting (applies to all account types)
  const credentials = newAccount.credentials as Record<string, unknown> | undefined
  interceptWarmupRequests.value = credentials?.intercept_warmup_requests === true
  autoPauseOnExpired.value = newAccount.auto_pause_on_expired === true
  editVertexProjectId.value = ''
  editVertexClientEmail.value = ''
  editVertexLocation.value = 'us-central1'
  antigravityProjectId.value =
    newAccount.platform === 'antigravity' &&
    newAccount.type === 'oauth' &&
    typeof credentials?.antigravity_project_id === 'string'
      ? credentials.antigravity_project_id.trim()
      : ''

  // Load mixed scheduling setting (only for antigravity accounts)
  mixedScheduling.value = false
  allowOverages.value = false
	const extra = newAccount.extra as Record<string, unknown> | undefined
	mixedScheduling.value = extra?.mixed_scheduling === true
	allowOverages.value = extra?.allow_overages === true
	upstreamRequestIdHeader.value = readUpstreamRequestIdHeader(extra)
	openAIImagesUrlToB64JsonEnabled.value = extra?.images_url_to_b64_json === true
	autoPause5hThreshold.value = typeof extra?.auto_pause_5h_threshold === 'number' ? extra.auto_pause_5h_threshold * 100 : null
	autoPause7dThreshold.value = typeof extra?.auto_pause_7d_threshold === 'number' ? extra.auto_pause_7d_threshold * 100 : null
	autoPause5hDisabled.value = extra?.auto_pause_5h_disabled === true
	autoPause7dDisabled.value = extra?.auto_pause_7d_disabled === true
	autoResetCreditEnabled.value = extra?.auto_reset_credit_enabled === true
	autoResetCredit5hThreshold.value =
		typeof extra?.auto_reset_credit_5h_threshold === 'number' ? extra.auto_reset_credit_5h_threshold * 100 : 100
	autoResetCredit7dThreshold.value =
		typeof extra?.auto_reset_credit_7d_threshold === 'number' ? extra.auto_reset_credit_7d_threshold * 100 : 100
	upstreamBillingAutoProbeEnabled.value = extra?.upstream_billing_probe_enabled === true
  upstreamBillingRateSyncEnabled.value =
    upstreamBillingAutoProbeEnabled.value && extra?.upstream_billing_rate_sync_enabled === true

  // Load OpenAI passthrough toggle (OpenAI OAuth/SetupToken/API Key)
  openaiPassthroughEnabled.value = false
  openaiFlattenNamespacesEnabled.value = false
  openAILongContextBillingEnabled.value = false
  editPlanType.value = ''
  openAICompactMode.value = 'auto'
  openAIResponsesMode.value = 'auto'
  openAIEndpointCapabilities.value = ['chat_completions', 'embeddings']
  openAICompactModelMappings.value = []
  openaiOAuthResponsesWebSocketV2Mode.value = OPENAI_WS_MODE_OFF
  openaiAPIKeyResponsesWebSocketV2Mode.value = OPENAI_WS_MODE_OFF
  codexCLIOnlyEnabled.value = false
  codexCLIOnlyAppServerEnabled.value = false
  codexFingerprintMode.value = 'off'
  codexImageToolMode.value = 'inherit'
  anthropicPassthroughEnabled.value = false
  anthropicAPIKeyAuthScheme.value = 'x_api_key'
  webSearchEmulationMode.value = 'default'
  if (newAccount.platform === 'openai' && (newAccount.type === 'oauth' || newAccount.type === 'setup-token' || newAccount.type === 'apikey')) {
    openaiPassthroughEnabled.value = extra?.openai_passthrough === true || extra?.openai_oauth_passthrough === true
    openaiFlattenNamespacesEnabled.value =
      newAccount.type === 'oauth' && extra?.openai_responses_flatten_namespaces === true
    const longContextBillingValue = extra?.openai_long_context_billing_enabled
    openAILongContextBillingEnabled.value = longContextBillingValue === true
    // plan_type 手动覆盖仅 OAuth 有实际调度语义(IsOpenAIChatGPTSubscription 要求 oauth),故只对 oauth 回填
    editPlanType.value = newAccount.type === 'oauth'
      ? readPlanType(newAccount.credentials as Record<string, unknown> | undefined)
      : ''
    openAICompactMode.value = (extra?.openai_compact_mode as OpenAICompactMode) || 'auto'
    if (newAccount.type === 'apikey') {
      openAIResponsesMode.value = normalizeOpenAIResponsesMode(extra?.openai_responses_mode)
      openAIEndpointCapabilities.value = readOpenAIEndpointCapabilities(
        newAccount.credentials as Record<string, unknown> | undefined
      )
      if (!openAITextGenerationCapabilityEnabled.value) {
        openAIResponsesMode.value = 'auto'
      }
    }
    const codexImageGenerationBridgeValue = typeof extra?.codex_image_generation_bridge === 'boolean'
      ? extra.codex_image_generation_bridge
      : extra?.codex_image_generation_bridge_enabled
    if (extra?.codex_image_generation_explicit_tool_policy === 'strip') {
      codexImageToolMode.value = 'block'
    } else if (codexImageGenerationBridgeValue === true) {
      codexImageToolMode.value = 'enabled'
    } else if (codexImageGenerationBridgeValue === false) {
      codexImageToolMode.value = 'disabled'
    }
    openaiOAuthResponsesWebSocketV2Mode.value = resolveOpenAIWSModeFromExtra(extra, {
      modeKey: 'openai_oauth_responses_websockets_v2_mode',
      enabledKey: 'openai_oauth_responses_websockets_v2_enabled',
      fallbackEnabledKeys: ['responses_websockets_v2_enabled', 'openai_ws_enabled'],
      defaultMode: OPENAI_WS_MODE_OFF
    })
    openaiAPIKeyResponsesWebSocketV2Mode.value = resolveOpenAIWSModeFromExtra(extra, {
      modeKey: 'openai_apikey_responses_websockets_v2_mode',
      enabledKey: 'openai_apikey_responses_websockets_v2_enabled',
      fallbackEnabledKeys: ['responses_websockets_v2_enabled', 'openai_ws_enabled'],
      defaultMode: OPENAI_WS_MODE_OFF
    })
    if (newAccount.type === 'oauth' || newAccount.type === 'setup-token') {
      codexCLIOnlyEnabled.value = extra?.codex_cli_only === true
      codexCLIOnlyAppServerEnabled.value =
        extra?.codex_cli_only_allow_app_server === true
    }
    if (newAccount.type === 'oauth') {
      const fpMode = extra?.codex_fingerprint_mode as string | undefined
      // 缺省/非法值按 off 呈现，与后端 GetCodexFingerprintMode 的 opt-in 语义一致（#5610）
      codexFingerprintMode.value = (['off', 'device', 'session', 'full'].includes(fpMode || '')
        ? fpMode as CodexFingerprintMode
        : 'off')
    }
    const credentials = newAccount.credentials as Record<string, unknown> | undefined
    const compactMappings = credentials?.compact_model_mapping as Record<string, string> | undefined
    if (compactMappings && typeof compactMappings === 'object') {
      openAICompactModelMappings.value = Object.entries(compactMappings).map(([from, to]) => ({ from, to }))
    }
  }
  if (newAccount.platform === 'anthropic' && newAccount.type === 'apikey') {
    anthropicPassthroughEnabled.value = extra?.anthropic_passthrough === true
    anthropicAPIKeyAuthScheme.value = extra?.anthropic_apikey_auth_scheme === 'authorization_bearer'
      ? 'authorization_bearer'
      : 'x_api_key'
    // 三态：string "default"/"enabled"/"disabled"，向后兼容旧 bool
    const wsVal = extra?.web_search_emulation
    if (wsVal === 'enabled' || wsVal === 'disabled') {
      webSearchEmulationMode.value = wsVal
    } else if (wsVal === true) {
      webSearchEmulationMode.value = 'enabled'
    } else {
      webSearchEmulationMode.value = 'default'
    }
  }

  // Load quota limit for apikey/bedrock accounts (bedrock quota is also loaded in its own branch above)
  if (newAccount.type === 'apikey' || newAccount.type === 'bedrock') {
    const quotaVal = extra?.quota_limit as number | undefined
    editQuotaLimit.value = (quotaVal && quotaVal > 0) ? quotaVal : null
    const dailyVal = extra?.quota_daily_limit as number | undefined
    editQuotaDailyLimit.value = (dailyVal && dailyVal > 0) ? dailyVal : null
    const weeklyVal = extra?.quota_weekly_limit as number | undefined
    editQuotaWeeklyLimit.value = (weeklyVal && weeklyVal > 0) ? weeklyVal : null
    // Load quota reset mode config
    editDailyResetMode.value = (extra?.quota_daily_reset_mode as 'rolling' | 'fixed') || null
    editDailyResetHour.value = (extra?.quota_daily_reset_hour as number) ?? null
    editWeeklyResetMode.value = (extra?.quota_weekly_reset_mode as 'rolling' | 'fixed') || null
    editWeeklyResetDay.value = (extra?.quota_weekly_reset_day as number) ?? null
    editWeeklyResetHour.value = (extra?.quota_weekly_reset_hour as number) ?? null
    editResetTimezone.value = (extra?.quota_reset_timezone as string) || null
    // Load quota notify config
    loadQuotaNotifyFromExtra(extra)
  } else {
    editQuotaLimit.value = null
    editQuotaDailyLimit.value = null
    editQuotaWeeklyLimit.value = null
    editDailyResetMode.value = null
    editDailyResetHour.value = null
    editWeeklyResetMode.value = null
    editWeeklyResetDay.value = null
    editWeeklyResetHour.value = null
    editResetTimezone.value = null
    resetQuotaNotify()
  }

  // Load antigravity model mapping (Antigravity 只支持映射模式)
  if (newAccount.platform === 'antigravity') {
    const credentials = newAccount.credentials as Record<string, unknown> | undefined

    // Antigravity 始终使用映射模式
    antigravityModelRestrictionMode.value = 'mapping'
    antigravityWhitelistModels.value = []

    // 从 model_mapping 读取映射配置
    const rawAgMapping = credentials?.model_mapping as Record<string, string> | undefined
    if (rawAgMapping && typeof rawAgMapping === 'object') {
      const entries = Object.entries(rawAgMapping)
      // 无论是白名单样式(key===value)还是真正的映射，都统一转换为映射列表
      antigravityModelMappings.value = entries.map(([from, to]) => ({ from, to }))
    } else {
      // 兼容旧数据：从 model_whitelist 读取，转换为映射格式
      const rawWhitelist = credentials?.model_whitelist
      if (Array.isArray(rawWhitelist) && rawWhitelist.length > 0) {
        antigravityModelMappings.value = rawWhitelist
          .map((v) => String(v).trim())
          .filter((v) => v.length > 0)
          .map((m) => ({ from: m, to: m }))
      } else {
        antigravityModelMappings.value = []
      }
    }
  } else {
    antigravityModelRestrictionMode.value = 'mapping'
    antigravityWhitelistModels.value = []
    antigravityModelMappings.value = []
  }

  // Load quota control settings (Anthropic OAuth/SetupToken only)
  loadQuotaControlSettings(newAccount)

  loadTempUnschedRules(credentials)
  loadAccountSchedulingThresholdOverride(newAccount.platform, credentials)

  // Load header override state for eligible account platforms/types
  headerOverrideEnabled.value = false
  headerOverrideRows.value = []
  if (newAccount.credentials && isHeaderOverrideCapable(newAccount.platform, newAccount.type)) {
    const overrideCreds = newAccount.credentials as Record<string, unknown>
    headerOverrideEnabled.value = overrideCreds[HEADER_OVERRIDE_ENABLED_CREDENTIAL_KEY] === true
    headerOverrideRows.value = splitHeaderOverridesObject(
      overrideCreds[HEADER_OVERRIDES_CREDENTIAL_KEY]
    )
  }

  // Load Grok OAuth custom upstream URL state（存储的官方地址视同未定制）
  grokOAuthCustomBaseUrlEnabled.value = false
  grokOAuthBaseUrl.value = ''
  const grokClientToolCacheSetting =
    newAccount.platform === 'grok' && newAccount.type === 'oauth'
      ? newAccount.extra?.[GROK_CLIENT_TOOL_CACHE_EXTRA_KEY]
      : undefined
  grokClientToolCacheEnabled.value =
    newAccount.platform === 'grok' &&
    newAccount.type === 'oauth' &&
    (grokClientToolCacheSetting === undefined || grokClientToolCacheSetting === true)
  grokMediaEligibilityMode.value = modeFromGrokMediaExtra(extra)
  grokMediaEligibilityInitialMode.value = grokMediaEligibilityMode.value
  grokMediaEligibilityState.value = null
  grokMediaEligibilityError.value = ''
  if (newAccount.platform === 'grok' && newAccount.type === 'oauth') {
    void loadGrokMediaEligibility(newAccount.id)
  } else {
    grokMediaEligibilityRequestVersion++
  }
  if (newAccount.platform === 'grok' && newAccount.type === 'oauth' && newAccount.credentials) {
    const grokCreds = newAccount.credentials as Record<string, unknown>
    if (isCustomGrokBaseUrl(grokCreds.base_url)) {
      grokOAuthCustomBaseUrlEnabled.value = true
      grokOAuthBaseUrl.value = (grokCreds.base_url as string).trim()
    }
  }

  // Initialize API Key fields for apikey type
  if (newAccount.type === 'apikey' && newAccount.credentials) {
    const credentials = newAccount.credentials as Record<string, unknown>
    // 国产供应商：读取 account_mode 与 api_protocol 作为可编辑初始值
    // （编辑弹窗允许修正两者，用于修复早期存错默认值的账号）。
    if (isCNProviderPlatform(newAccount.platform) || newAccount.platform === 'opencode_go') {
      if (newAccount.platform === 'opencode_go') {
        editOpenCodeAccountMode.value = resolveOpenCodeAccountMode(credentials.account_mode)
      } else {
        editAccountMode.value = credentials.account_mode === 'coding' ? 'coding' : 'payg'
      }
      const storedProtocol = credentials.api_protocol
      editApiProtocol.value =
        storedProtocol === 'adaptive' ||
        storedProtocol === 'chat_completions' ||
        storedProtocol === 'anthropic' ||
        storedProtocol === 'responses'
          ? storedProtocol
          : 'chat_completions'
      if (!cnSupportsNativeResponses(newAccount.platform) && editApiProtocol.value === 'responses') {
        editApiProtocol.value = 'chat_completions'
      }
      const adaptiveDefaults = defaultCNAdaptiveBaseUrls(newAccount.platform, currentOpenCodeOrCNMode())
      const storedBaseUrls = (credentials.api_base_urls as Record<string, unknown> | undefined) || {}
      const legacyBaseUrl = typeof credentials.base_url === 'string' ? credentials.base_url.trim() : ''
      const storedChatBaseUrl = typeof storedBaseUrls.chat_completions === 'string'
        ? storedBaseUrls.chat_completions.trim()
        : ''
      const storedAnthropicBaseUrl = typeof storedBaseUrls.anthropic === 'string'
        ? storedBaseUrls.anthropic.trim()
        : ''
      const storedResponsesBaseUrl = typeof storedBaseUrls.responses === 'string'
        ? storedBaseUrls.responses.trim()
        : ''
      const nextAdaptiveBaseUrls: Record<CnNativeApiProtocol, string> = {
        chat_completions: storedChatBaseUrl || adaptiveDefaults.chat_completions,
        anthropic: storedAnthropicBaseUrl || adaptiveDefaults.anthropic,
        responses: storedResponsesBaseUrl || adaptiveDefaults.responses
      }
      const legacyProtocol: CnNativeApiProtocol = editApiProtocol.value === 'anthropic'
        ? 'anthropic'
        : editApiProtocol.value === 'responses'
          ? 'responses'
          : 'chat_completions'
      const storedLegacyBaseUrl = legacyProtocol === 'anthropic'
        ? storedAnthropicBaseUrl
        : legacyProtocol === 'responses'
          ? storedResponsesBaseUrl
          : storedChatBaseUrl
      if (legacyBaseUrl && !storedLegacyBaseUrl) {
        nextAdaptiveBaseUrls[legacyProtocol] = legacyBaseUrl
      }
      editAdaptiveBaseUrls.value = nextAdaptiveBaseUrls
      // 智谱团队版 Coding Plan：回填组织/项目 ID
      if (newAccount.platform === 'zhipu') {
        editZhipuOrganization.value = typeof credentials.zhipu_organization === 'string' ? credentials.zhipu_organization : ''
        editZhipuProject.value = typeof credentials.zhipu_project === 'string' ? credentials.zhipu_project : ''
      }
      if (newAccount.platform === 'opencode_go') {
        editOpenCodeGoProtocolRules.value =
          parseOpenCodeGoProtocolRules(credentials.protocol_rules) ??
          cloneOpenCodeGoProtocolRules(defaultOpenCodeProtocolRules(editOpenCodeAccountMode.value))
      }
    }
    // WorkBuddy：回填区域/UID/企业 ID；密钥类字段留空（响应已脱敏，留空=沿用）。
    if (newAccount.platform === 'workbuddy') {
      editWorkbuddyRealm.value = resolveWorkBuddyRealm(credentials.realm)
      editWorkbuddyUid.value = typeof credentials.uid === 'string' ? credentials.uid : ''
      editWorkbuddyEnterpriseId.value =
        typeof credentials.enterprise_id === 'string' ? credentials.enterprise_id : ''
      editWorkbuddyAccessToken.value = ''
      editWorkbuddyRefreshToken.value = ''
      editWorkbuddyDeviceToken.value = ''
    }
    // Qoder：回填区域/UID/昵称；密钥类字段留空（响应已脱敏，留空=沿用）。
    if (newAccount.platform === 'qoder') {
      editQoderRealm.value = resolveQoderRealm(credentials.realm)
      editQoderUid.value = typeof credentials.uid === 'string' ? credentials.uid : ''
      editQoderNickname.value = typeof credentials.nickname === 'string' ? credentials.nickname : ''
      editQoderAccessToken.value = ''
      editQoderRefreshToken.value = ''
    }
    // Trae：回填区域/UID/设备标识；密钥类字段留空（响应已脱敏，留空=沿用）。
    if (newAccount.platform === 'trae') {
      editTraeRealm.value = resolveTraeRealm(credentials.realm)
      editTraeUid.value = typeof credentials.uid === 'string' ? credentials.uid : ''
      editTraeDeviceId.value = typeof credentials.device_id === 'string' ? credentials.device_id : ''
      editTraeMachineId.value = typeof credentials.machine_id === 'string' ? credentials.machine_id : ''
      editTraeBillingBaseUrl.value =
        typeof credentials.billing_base_url === 'string' ? credentials.billing_base_url : ''
      editTraeIdeVersionCode.value =
        typeof credentials.ide_version_code === 'string' ? credentials.ide_version_code : ''
      // 到期时刻回填（epoch 秒，兼容字符串形态）。
      const readEpoch = (value: unknown): number | null => {
        const parsed = typeof value === 'number' ? value : Number(typeof value === 'string' ? value : '')
        return Number.isFinite(parsed) && parsed > 0 ? parsed : null
      }
      editTraeExpiresAt.value = readEpoch(credentials.expires_at ?? credentials.expiresAt)
      editTraeRefreshExpiresAt.value = readEpoch(
        credentials.refresh_expires_at ?? credentials.refreshExpiredAt
      )
      editTraeAccessToken.value = ''
      editTraeRefreshToken.value = ''
    }
    // 豆包工作：回填非敏感的 sessionid / uid；cookie 响应已脱敏，留空=沿用。
    if (newAccount.platform === 'doubao') {
      editDoubaoSessionid.value = typeof credentials.sessionid === 'string' ? credentials.sessionid : ''
      editDoubaoUid.value = typeof credentials.uid === 'string' ? credentials.uid : ''
      editDoubaoWebId.value = typeof credentials.web_id === 'string' ? credentials.web_id : ''
      editDoubaoTeaUuid.value = typeof credentials.tea_uuid === 'string' ? credentials.tea_uuid : ''
      editDoubaoCookie.value = ''
      editDoubaoCookieManual.value = ''
    }
    // JoyCode：ptKey 已加入后端敏感键清单，响应脱敏后不再回显（有
    // credentials_status.has_ptKey 状态位），编辑框一律留空=沿用现有值。
    // base_url 缺失时由下方 platformDefaultUrl 回落到 JoyCode 官方 color 网关。
    if (newAccount.platform === 'joycode') {
      editApiKey.value = ''
    }
    if (newAccount.platform === 'deveco') {
      editApiKey.value = ''
      editDevEcoJwtToken.value = ''
    }
    const platformDefaultUrl =
      newAccount.platform === 'openai'
        ? 'https://api.openai.com'
        : newAccount.platform === 'gemini'
          ? 'https://generativelanguage.googleapis.com'
          : newAccount.platform === 'grok'
            ? 'https://api.x.ai/v1'
            : newAccount.platform === 'kimi' ||
                newAccount.platform === 'zhipu' ||
                newAccount.platform === 'deepseek' ||
                newAccount.platform === 'opencode_go'
              ? defaultCNBaseUrl(newAccount.platform, currentOpenCodeOrCNMode(), editApiProtocol.value)
              : newAccount.platform === 'workbuddy'
                ? defaultWorkBuddyBaseUrl(editWorkbuddyRealm.value)
                : newAccount.platform === 'qoder'
                  ? defaultQoderBaseUrl(editQoderRealm.value)
                  : newAccount.platform === 'trae'
                    ? defaultTraeBaseUrl(editTraeRealm.value)
                    : newAccount.platform === 'joycode'
                      ? 'https://api-ai.jd.com'
                      : newAccount.platform === 'deveco'
                        ? 'https://cn.devecostudio.huawei.com'
                      : 'https://api.anthropic.com'
    editBaseUrl.value = isCNApiKeyAccount.value && editApiProtocol.value === 'adaptive'
      ? editAdaptiveBaseUrls.value.chat_completions
      : (credentials.base_url as string) || platformDefaultUrl

    // Load model mappings and detect mode
    loadModelRestrictionFromMapping(credentials.model_mapping as Record<string, unknown> | undefined)

    // Load pool mode
    poolModeEnabled.value = credentials.pool_mode === true
    poolModeRetryCount.value = normalizePoolModeRetryCount(
      Number(credentials.pool_mode_retry_count ?? DEFAULT_POOL_MODE_RETRY_COUNT)
    )
    poolModeRetryStatusCodesInput.value = formatPoolModeRetryStatusCodes(credentials.pool_mode_retry_status_codes)

    // Load custom error codes
    customErrorCodesEnabled.value = credentials.custom_error_codes_enabled === true
    const existingErrorCodes = credentials.custom_error_codes as number[] | undefined
    if (existingErrorCodes && Array.isArray(existingErrorCodes)) {
      selectedErrorCodes.value = [...existingErrorCodes]
    } else {
      selectedErrorCodes.value = []
    }

  } else if (newAccount.type === 'bedrock' && newAccount.credentials) {
    const bedrockCreds = newAccount.credentials as Record<string, unknown>
    const authMode = (bedrockCreds.auth_mode as string) || 'sigv4'
    editBedrockRegion.value = (bedrockCreds.aws_region as string) || ''
    editBedrockForceGlobal.value = (bedrockCreds.aws_force_global as string) === 'true'

    if (authMode === 'apikey') {
      editBedrockApiKeyValue.value = ''
    } else {
      editBedrockAccessKeyId.value = (bedrockCreds.aws_access_key_id as string) || ''
      editBedrockSecretAccessKey.value = ''
      editBedrockSessionToken.value = ''
    }

    // Load pool mode for bedrock
    poolModeEnabled.value = bedrockCreds.pool_mode === true
    const retryCount = bedrockCreds.pool_mode_retry_count
    poolModeRetryCount.value = (typeof retryCount === 'number' && retryCount >= 0) ? retryCount : DEFAULT_POOL_MODE_RETRY_COUNT
    poolModeRetryStatusCodesInput.value = formatPoolModeRetryStatusCodes(bedrockCreds.pool_mode_retry_status_codes)

    // Load quota limits for bedrock
    const bedrockExtra = (newAccount.extra as Record<string, unknown>) || {}
    editQuotaLimit.value = typeof bedrockExtra.quota_limit === 'number' ? bedrockExtra.quota_limit : null
    editQuotaDailyLimit.value = typeof bedrockExtra.quota_daily_limit === 'number' ? bedrockExtra.quota_daily_limit : null
    editQuotaWeeklyLimit.value = typeof bedrockExtra.quota_weekly_limit === 'number' ? bedrockExtra.quota_weekly_limit : null
    // Load quota notify for bedrock
    loadQuotaNotifyFromExtra(bedrockExtra)

    // Load model mappings for bedrock
    loadModelRestrictionFromMapping(bedrockCreds.model_mapping as Record<string, unknown> | undefined)
  } else if (newAccount.type === 'upstream' && newAccount.credentials) {
    const credentials = newAccount.credentials as Record<string, unknown>
    editBaseUrl.value = (credentials.base_url as string) || ''
  } else if ((newAccount.platform === 'gemini' || newAccount.platform === 'anthropic') && newAccount.type === 'service_account' && newAccount.credentials) {
    const credentials = newAccount.credentials as Record<string, unknown>
    editVertexProjectId.value = (credentials.project_id as string) || ''
    editVertexClientEmail.value = (credentials.client_email as string) || ''
    editVertexLocation.value = (credentials.location as string) || (credentials.vertex_location as string) || 'us-central1'

    // Load model mappings for service_account
    loadModelRestrictionFromMapping(credentials.model_mapping as Record<string, unknown> | undefined)
  } else {
    const platformDefaultUrl =
      newAccount.platform === 'openai'
        ? 'https://api.openai.com'
        : newAccount.platform === 'gemini'
          ? 'https://generativelanguage.googleapis.com'
          : newAccount.platform === 'grok'
            ? 'https://api.x.ai/v1'
            : 'https://api.anthropic.com'
    editBaseUrl.value = platformDefaultUrl

    // Load model mappings for OpenAI/Grok OAuth accounts
    if ((newAccount.platform === 'openai' || newAccount.platform === 'grok') && newAccount.credentials) {
      const oauthCredentials = newAccount.credentials as Record<string, unknown>
      loadModelRestrictionFromMapping(oauthCredentials.model_mapping as Record<string, unknown> | undefined)
    } else {
      modelRestrictionMode.value = 'whitelist'
      modelMappings.value = []
      allowedModels.value = []
    }
    poolModeEnabled.value = false
    poolModeRetryCount.value = DEFAULT_POOL_MODE_RETRY_COUNT
    poolModeRetryStatusCodesInput.value = ''
    customErrorCodesEnabled.value = false
    selectedErrorCodes.value = []
  }
  editApiKey.value = ''
  // 无论切到哪个账号，都先丢弃上一个账号遗留的 WorkBuddy OAuth 会话：
  // authUrl / state / 轮询定时器 / 绿字提示都属于**上一个账号**。不丢弃会同时造成两个
  // 用户可见的故障（2026-10 实测）：
  //   1) 模板区渲染条件是 `v-if="!workbuddyOAuthUrl"`，残留的 authUrl 会把「通过 OAuth
  //      登录获取凭据」按钮**永久隐藏**，用户只剩一个「复制」按钮 —— 无法为新账号换号；
  //   2) 「OAuth 授权成功，凭据已自动回填」绿字与当前账号无关，而 token 输入框是空的，
  //      看上去就是「说回填了却没回填」。
  // 注意：这里必须无条件调用（不能像 Trae 那样额外区分平台），因为残留的 authUrl
  // 本身与平台无关——只要弹窗还开着，上一次会话就必须作废。
  resetWorkBuddyOAuthState()
  // 非 WorkBuddy 账号：清空 WorkBuddy 字段，避免切换账号时残留。
  if (newAccount.platform !== 'workbuddy') {
    editWorkbuddyAccessToken.value = ''
    editWorkbuddyRefreshToken.value = ''
    editWorkbuddyRealm.value = 'cn'
    editWorkbuddyUid.value = ''
    editWorkbuddyEnterpriseId.value = ''
    editWorkbuddyDeviceToken.value = ''
  }
  // Qoder 的 login_id 与 realm 绑定，同样属于旧账号：换账号必须丢弃轮询与链接。
  resetQoderOAuthState()
  // 非 Qoder 账号：清空 Qoder 字段，避免切换账号时残留。
  if (newAccount.platform !== 'qoder') {
    editQoderAccessToken.value = ''
    editQoderRefreshToken.value = ''
    editQoderRealm.value = 'cn'
    editQoderUid.value = ''
    editQoderNickname.value = ''
  }
  // 无论切到哪个账号，都先丢弃上一个账号遗留的浏览器登录态：loginUrl / 粘贴框
  // 属于旧账号；extra 凭据（device_private_key 等）若残留会被合并进本次保存，
  // 把当前 Trae 账号的凭据静默改坏。
  void traeOAuth.cancelLogin()
  resetTraeOAuthState()
  // 非 Trae 账号：清空 Trae 字段，避免切换账号时残留。
  if (newAccount.platform !== 'trae') {
    editTraeAccessToken.value = ''
    editTraeRefreshToken.value = ''
    editTraeRealm.value = 'cn'
    editTraeUid.value = ''
    editTraeDeviceId.value = ''
    editTraeMachineId.value = ''
    editTraeBillingBaseUrl.value = ''
    editTraeIdeVersionCode.value = ''
    editTraeExpiresAt.value = null
    editTraeRefreshExpiresAt.value = null
  }
}

async function loadTLSProfiles() {
  try {
    const profiles = await adminAPI.tlsFingerprintProfiles.list()
    tlsFingerprintProfiles.value = profiles.map(p => ({ id: p.id, name: p.name }))
  } catch {
    tlsFingerprintProfiles.value = []
  }
}

watch(
  [() => props.show, () => props.account],
  ([show, newAccount], [wasShow, previousAccount]) => {
    if (!show) {
      // 关闭弹窗必须放弃进行中的浏览器登录会话：否则后端回调监听端口与
      // 前端轮询/倒计时定时器要空挂到 10 分钟 TTL；且残留的 loginUrl 会让
      // 下次打开时「浏览器登录」按钮被隐藏（渲染条件 !joycodeOAuthUrl）。
      if (wasShow) {
        void joycodeOAuth.cancelLogin()
        void devecoOAuth.cancelLogin()
        resetJoycodeOAuthState()
        resetDevEcoOAuthState()
      }
      return
    }
    if (!newAccount) {
      return
    }
    if (!wasShow || newAccount !== previousAccount) {
      syncFormFromAccount(newAccount)
      loadTLSProfiles()
    }
  },
  { immediate: true }
)

// Model mapping helpers
const addModelMapping = () => {
  modelMappings.value.push({ from: '', to: '' })
}

const removeModelMapping = (index: number) => {
  modelMappings.value.splice(index, 1)
}

const addPresetMapping = (from: string, to: string) => {
  const exists = modelMappings.value.some((m) => m.from === from)
  if (exists) {
    appStore.showInfo(t('admin.accounts.mappingExists', { model: from }))
    return
  }
  modelMappings.value.push({ from, to })
}

const addAntigravityModelMapping = () => {
  antigravityModelMappings.value.push({ from: '', to: '' })
}

const addOpenAICompactModelMapping = () => {
  openAICompactModelMappings.value.push({ from: '', to: '' })
}

const removeOpenAICompactModelMapping = (index: number) => {
  openAICompactModelMappings.value.splice(index, 1)
}

const removeAntigravityModelMapping = (index: number) => {
  antigravityModelMappings.value.splice(index, 1)
}

const addAntigravityPresetMapping = (from: string, to: string) => {
  const exists = antigravityModelMappings.value.some((m) => m.from === from)
  if (exists) {
    appStore.showInfo(t('admin.accounts.mappingExists', { model: from }))
    return
  }
  antigravityModelMappings.value.push({ from, to })
}

const syncAntigravityUpstreamModels = async () => {
  if (!props.account?.id || isSyncingAntigravityUpstream.value) return

  isSyncingAntigravityUpstream.value = true
  try {
    const result = await adminAPI.accounts.syncUpstreamModels(props.account.id)
    const upstreamModels = result.models.map((model) => model.trim()).filter(Boolean)
    if (upstreamModels.length === 0) {
      appStore.showInfo(t('admin.accounts.syncUpstreamModelsEmpty'))
      return
    }

    let addedCount = 0
    for (const model of upstreamModels) {
      const exists = antigravityModelMappings.value.some((mapping) => mapping.from === model)
      if (!exists) {
        antigravityModelMappings.value.push({ from: model, to: model })
        addedCount += 1
      }
    }

    const warnings = result.warnings ?? []
    const hasPartialMetadata = warnings.some(
      (warning) => warning.code === 'upstream_model_metadata_partial'
    )
    const hasIncompleteMetadata = warnings.some(
      (warning) => warning.code === 'upstream_model_metadata_incomplete'
    )
    if (hasIncompleteMetadata) {
      appStore.showWarning(t('admin.accounts.syncUpstreamModelsMetadataIncomplete'))
      return
    }
    if (addedCount > 0) {
      appStore.showSuccess(t('admin.accounts.syncUpstreamModelsSuccess', { count: addedCount, total: upstreamModels.length }))
    } else {
      appStore.showInfo(t('admin.accounts.syncUpstreamModelsNoChanges', { count: upstreamModels.length }))
    }
    if (hasPartialMetadata) {
      appStore.showWarning(t('admin.accounts.syncUpstreamModelsMetadataPartial'))
    }
  } catch (error) {
    // apiClient 拦截器 reject 的是普通对象（非 Error 实例），这里必须统一提取，
    // 否则后端真实原因会被默认文案掩盖。
    const message = extractApiErrorMessage(error, t('admin.accounts.syncUpstreamModelsFailed'))
    appStore.showError(t('admin.accounts.syncUpstreamModelsError', { message }))
  } finally {
    isSyncingAntigravityUpstream.value = false
  }
}

// Error code toggle helper
const toggleErrorCode = (code: number) => {
  const index = selectedErrorCodes.value.indexOf(code)
  if (index === -1) {
    // Adding code - check for 429/529 warning
    if (code === 429) {
      if (!confirm(t('admin.accounts.customErrorCodes429Warning'))) {
        return
      }
    } else if (code === 529) {
      if (!confirm(t('admin.accounts.customErrorCodes529Warning'))) {
        return
      }
    }
    selectedErrorCodes.value.push(code)
  } else {
    selectedErrorCodes.value.splice(index, 1)
  }
}

// Add custom error code from input
const addCustomErrorCode = () => {
  const code = customErrorCodeInput.value
  if (code === null || code < 100 || code > 599) {
    appStore.showError(t('admin.accounts.invalidErrorCode'))
    return
  }
  if (selectedErrorCodes.value.includes(code)) {
    appStore.showInfo(t('admin.accounts.errorCodeExists'))
    return
  }
  // Check for 429/529 warning
  if (code === 429) {
    if (!confirm(t('admin.accounts.customErrorCodes429Warning'))) {
      return
    }
  } else if (code === 529) {
    if (!confirm(t('admin.accounts.customErrorCodes529Warning'))) {
      return
    }
  }
  selectedErrorCodes.value.push(code)
  customErrorCodeInput.value = null
}

// Remove error code
const removeErrorCode = (code: number) => {
  const index = selectedErrorCodes.value.indexOf(code)
  if (index !== -1) {
    selectedErrorCodes.value.splice(index, 1)
  }
}

const addTempUnschedRule = (preset?: TempUnschedRuleForm) => {
  if (preset) {
    tempUnschedRules.value.push({ ...preset })
    return
  }
  tempUnschedRules.value.push({
    error_code: null,
    keywords: '',
    duration_minutes: 30,
    description: ''
  })
}

const removeTempUnschedRule = (index: number) => {
  tempUnschedRules.value.splice(index, 1)
}

const moveTempUnschedRule = (index: number, direction: number) => {
  const target = index + direction
  if (target < 0 || target >= tempUnschedRules.value.length) return
  const rules = tempUnschedRules.value
  const current = rules[index]
  rules[index] = rules[target]
  rules[target] = current
}

const buildTempUnschedRules = (rules: TempUnschedRuleForm[]) => {
  const out: Array<{
    error_code: number
    keywords: string[]
    duration_minutes: number
    description: string
  }> = []

  for (const rule of rules) {
    const errorCode = Number(rule.error_code)
    const duration = Number(rule.duration_minutes)
    const keywords = splitTempUnschedKeywords(rule.keywords)
    if (!Number.isFinite(errorCode) || errorCode < 100 || errorCode > 599) {
      continue
    }
    if (!Number.isFinite(duration) || duration <= 0) {
      continue
    }
    if (keywords.length === 0) {
      continue
    }
    out.push({
      error_code: Math.trunc(errorCode),
      keywords,
      duration_minutes: Math.trunc(duration),
      description: rule.description.trim()
    })
  }

  return out
}

const applyTempUnschedConfig = (credentials: Record<string, unknown>) => {
  if (!tempUnschedEnabled.value) {
    delete credentials.temp_unschedulable_enabled
    delete credentials.temp_unschedulable_rules
    return true
  }

  const rules = buildTempUnschedRules(tempUnschedRules.value)
  if (rules.length === 0) {
    appStore.showError(t('admin.accounts.tempUnschedulable.rulesInvalid'))
    return false
  }

  credentials.temp_unschedulable_enabled = true
  credentials.temp_unschedulable_rules = rules
  return true
}


function supportsAccountSchedulingThresholdOverridePlatform(platform: Account['platform'] | undefined) {
  return platform === 'openai' || platform === 'anthropic' || platform === 'grok'
}

function normalizeAccountSchedulingThresholdOverride(value: unknown): number | null {
  if (value === null || value === undefined || value === '') {
    return null
  }
  const numeric = Number(value)
  if (!Number.isFinite(numeric)) {
    return null
  }
  const integer = Math.trunc(numeric)
  if (integer < 1 || integer > 100) {
    return null
  }
  return integer
}

function clampAccountSchedulingThresholdOverride(value: unknown): number {
  return Math.min(100, Math.max(1, Math.trunc(Number(value) || 100)))
}

function loadAccountSchedulingThresholdOverride(
  platform: Account['platform'] | undefined,
  credentials: Record<string, unknown> | undefined
) {
  if (!supportsAccountSchedulingThresholdOverridePlatform(platform)) {
    accountSchedulingThresholdOverrideEnabled.value = false
    accountSchedulingThresholdOverrideValue.value = 100
    return
  }
  const value = normalizeAccountSchedulingThresholdOverride(
    credentials?.[ACCOUNT_SCHEDULING_THRESHOLD_CREDENTIAL_KEY]
  )
  accountSchedulingThresholdOverrideEnabled.value = value !== null
  accountSchedulingThresholdOverrideValue.value = value ?? 100
}

const applyAccountSchedulingThresholdOverridePatch = (
  credentials: Record<string, unknown>,
  currentCredentials: Record<string, unknown>,
  platform: Account['platform'] | undefined = props.account?.platform
) => {
  if (!supportsAccountSchedulingThresholdOverridePlatform(platform)) {
    return
  }
  const current = normalizeAccountSchedulingThresholdOverride(
    currentCredentials[ACCOUNT_SCHEDULING_THRESHOLD_CREDENTIAL_KEY]
  )
  if (!accountSchedulingThresholdOverrideEnabled.value) {
    if (current !== null) {
      credentials[ACCOUNT_SCHEDULING_THRESHOLD_CREDENTIAL_KEY] = null
    }
    return
  }
  const next = clampAccountSchedulingThresholdOverride(accountSchedulingThresholdOverrideValue.value)
  if (current !== next) {
    credentials[ACCOUNT_SCHEDULING_THRESHOLD_CREDENTIAL_KEY] = next
  }
}

function loadTempUnschedRules(credentials?: Record<string, unknown>) {
  tempUnschedEnabled.value = credentials?.temp_unschedulable_enabled === true
  const rawRules = credentials?.temp_unschedulable_rules
  if (!Array.isArray(rawRules)) {
    tempUnschedRules.value = []
    return
  }

  tempUnschedRules.value = rawRules.map((rule) => {
    const entry = rule as Record<string, unknown>
    return {
      error_code: toPositiveNumber(entry.error_code),
      keywords: formatTempUnschedKeywords(entry.keywords),
      duration_minutes: toPositiveNumber(entry.duration_minutes),
      description: typeof entry.description === 'string' ? entry.description : ''
    }
  })
}

// Load quota control settings (Anthropic OAuth/SetupToken only)
// 注意：TLS 指纹开关已改为全平台生效，其回填在平台门控之前完成。
function loadQuotaControlSettings(account: Account) {
  // Reset all quota control state first
  windowCostEnabled.value = false
  windowCostLimit.value = null
  windowCostStickyReserve.value = null
  sessionLimitEnabled.value = false
  maxSessions.value = null
  sessionIdleTimeout.value = null
  rpmLimitEnabled.value = false
  baseRpm.value = null
  rpmStrategy.value = 'tiered'
  rpmStickyBuffer.value = null
  userMsgQueueMode.value = ''
  tlsFingerprintOverride.value = null
  tlsFingerprintPlatformDefault.value = false
  tlsFingerprintProfileId.value = null
  sessionIdMaskingEnabled.value = false
  cacheTTLOverrideEnabled.value = false
  cacheTTLOverrideTarget.value = '5m'
  customBaseUrlEnabled.value = false
  customBaseUrl.value = ''

  // TLS 指纹伪装（全平台有效，防封加固）：必须在平台门控 early return 之前回填，
  // 否则非 Anthropic 账号打开弹窗时开关状态无法正确显示。
  // 三态回填：后端 tls_fingerprint_state 区分「未表态」与「显式关闭」，旧实现只看
  // enable_tls_fingerprint===true，于是 WorkBuddy/Trae/Qoder（平台默认开启）永远显示 OFF。
  tlsFingerprintOverride.value =
    account.tls_fingerprint_state === 'explicit_on'
      ? true
      : account.tls_fingerprint_state === 'explicit_off'
        ? false
        : null
  tlsFingerprintPlatformDefault.value = account.tls_fingerprint_platform_default === true
  tlsFingerprintProfileId.value = account.tls_fingerprint_profile_id ?? null

  // Remaining quota control settings only apply to Anthropic accounts
  if (account.platform !== 'anthropic') {
    return
  }

  // Window cost / session limit only apply to Anthropic OAuth/SetupToken accounts
  if (account.type !== 'oauth' && account.type !== 'setup-token') {
    return
  }

  // Load from extra field (via backend DTO fields)
  if (account.window_cost_limit != null && account.window_cost_limit > 0) {
    windowCostEnabled.value = true
    windowCostLimit.value = account.window_cost_limit
    windowCostStickyReserve.value = account.window_cost_sticky_reserve ?? 10
  }

  if (account.max_sessions != null && account.max_sessions > 0) {
    sessionLimitEnabled.value = true
    maxSessions.value = account.max_sessions
    sessionIdleTimeout.value = account.session_idle_timeout_minutes ?? 5
  }

  // RPM limit
  if (account.base_rpm != null && account.base_rpm > 0) {
    rpmLimitEnabled.value = true
    baseRpm.value = account.base_rpm
    rpmStrategy.value = (account.rpm_strategy as 'tiered' | 'sticky_exempt') || 'tiered'
    rpmStickyBuffer.value = account.rpm_sticky_buffer ?? null
  }

  // UMQ mode（独立于 RPM 加载，防止编辑无 RPM 账号时丢失已有配置）
  userMsgQueueMode.value = account.user_msg_queue_mode ?? ''

  // Load session ID masking setting
  if (account.session_id_masking_enabled === true) {
    sessionIdMaskingEnabled.value = true
  }

  // Load cache TTL override setting
  if (account.cache_ttl_override_enabled === true) {
    cacheTTLOverrideEnabled.value = true
    cacheTTLOverrideTarget.value = account.cache_ttl_override_target || '5m'
  }

  // Load custom base URL setting
  if (account.custom_base_url_enabled === true) {
    customBaseUrlEnabled.value = true
    customBaseUrl.value = account.custom_base_url || ''
  }
}

function formatTempUnschedKeywords(value: unknown) {
  if (Array.isArray(value)) {
    return value
      .filter((item): item is string => typeof item === 'string')
      .map((item) => item.trim())
      .filter((item) => item.length > 0)
      .join(', ')
  }
  if (typeof value === 'string') {
    return value
  }
  return ''
}

const splitTempUnschedKeywords = (value: string) => {
  return value
    .split(/[,;]/)
    .map((item) => item.trim())
    .filter((item) => item.length > 0)
}

function toPositiveNumber(value: unknown) {
  const num = Number(value)
  if (!Number.isFinite(num) || num <= 0) {
    return null
  }
  return Math.trunc(num)
}

const needsMixedChannelCheck = () => props.account?.platform === 'antigravity' || props.account?.platform === 'anthropic'

const buildMixedChannelDetails = (resp?: CheckMixedChannelResponse) => {
  const details = resp?.details
  if (!details) {
    return null
  }
  return {
    groupName: details.group_name || 'Unknown',
    currentPlatform: details.current_platform || 'Unknown',
    otherPlatform: details.other_platform || 'Unknown'
  }
}

const clearMixedChannelDialog = () => {
  showMixedChannelWarning.value = false
  mixedChannelWarningDetails.value = null
  mixedChannelWarningRawMessage.value = ''
  mixedChannelWarningAction.value = null
}

const openMixedChannelDialog = (opts: {
  response?: CheckMixedChannelResponse
  message?: string
  onConfirm: () => Promise<void>
}) => {
  mixedChannelWarningDetails.value = buildMixedChannelDetails(opts.response)
  mixedChannelWarningRawMessage.value =
    opts.message || opts.response?.message || t('admin.accounts.failedToUpdate')
  mixedChannelWarningAction.value = opts.onConfirm
  showMixedChannelWarning.value = true
}

const withAntigravityConfirmFlag = (payload: Record<string, unknown>) => {
  if (needsMixedChannelCheck() && antigravityMixedChannelConfirmed.value) {
    return {
      ...payload,
      confirm_mixed_channel_risk: true
    }
  }
  const cloned = { ...payload }
  delete cloned.confirm_mixed_channel_risk
  return cloned
}

const ensureAntigravityMixedChannelConfirmed = async (onConfirm: () => Promise<void>): Promise<boolean> => {
  if (!needsMixedChannelCheck()) {
    return true
  }
  if (antigravityMixedChannelConfirmed.value) {
    return true
  }
  if (!props.account) {
    return false
  }

  try {
    const result = await adminAPI.accounts.checkMixedChannelRisk({
      platform: props.account.platform,
      group_ids: form.group_ids,
      account_id: props.account.id
    })
    if (!result.has_risk) {
      return true
    }
    openMixedChannelDialog({
      response: result,
      onConfirm: async () => {
        antigravityMixedChannelConfirmed.value = true
        await onConfirm()
      }
    })
    return false
  } catch (error: any) {
    appStore.showError(error.message || t('admin.accounts.failedToUpdate'))
    return false
  }
}

const formatDateTimeLocal = formatDateTimeLocalInput
const parseDateTimeLocal = parseDateTimeLocalInput

// Methods
const handleClose = () => {
  antigravityMixedChannelConfirmed.value = false
  clearMixedChannelDialog()
  // 关闭弹窗时彻底丢弃 WorkBuddy / Qoder 的 OAuth 会话（authUrl / state / 轮询 / 提示）。
  // WHY 不能只 stopPolling：authUrl 存在 pinia 之外的 composable 实例里，而 handleClose 后
  // 组件**不卸载**（只是 show=false），下次打开另一个账号时残留的 authUrl 会让
  // `v-if="!workbuddyOAuthUrl"` 把登录按钮藏起来——用户只看到一个失效的旧链接。
  resetWorkBuddyOAuthState()
  resetQoderOAuthState()
  // 关闭弹窗时放弃 Trae 浏览器登录会话（取消失败静默）。
  void traeOAuth.cancelLogin()
  emit('close')
}

const persistGrokMediaEligibility = async (accountID: number, updatedAccount: Account): Promise<Account> => {
  if (
    !isGrokOAuthAccount.value ||
    grokMediaEligibilityMode.value === grokMediaEligibilityInitialMode.value ||
    typeof adminAPI.accounts.updateGrokMediaEligibility !== 'function'
  ) {
    return updatedAccount
  }

  try {
    const state = await adminAPI.accounts.updateGrokMediaEligibility(accountID, grokMediaEligibilityMode.value)
    grokMediaEligibilityState.value = state
    grokMediaEligibilityInitialMode.value = state.mode
    const nextExtra = { ...((updatedAccount.extra as Record<string, unknown> | undefined) || {}) }
    if (state.mode === 'auto') {
      delete nextExtra.grok_media_eligible
    } else {
      nextExtra.grok_media_eligible = state.mode === 'enabled'
    }
    updatedAccount.extra = nextExtra
  } catch (error: any) {
    appStore.showError(t('admin.accounts.grokMediaEligibility.partialSave'))
    try {
      const state = await loadGrokMediaEligibility(accountID)
      if (state) {
        const nextExtra = { ...((updatedAccount.extra as Record<string, unknown> | undefined) || {}) }
        if (state.mode === 'auto') delete nextExtra.grok_media_eligible
        else nextExtra.grok_media_eligible = state.mode === 'enabled'
        updatedAccount.extra = nextExtra
      }
    } catch {
      // The original save result remains useful even when the refresh fails.
    }
  }
  return updatedAccount
}

const submitUpdateAccount = async (accountID: number, updatePayload: Record<string, unknown>) => {
  submitting.value = true
  try {
    let updatedAccount = await adminAPI.accounts.update(accountID, withAntigravityConfirmFlag(updatePayload))
    updatedAccount = await persistGrokMediaEligibility(accountID, updatedAccount)
    appStore.showSuccess(t('admin.accounts.accountUpdated'))
    emit('updated', updatedAccount)
    handleClose()
  } catch (error: any) {
    if (error.status === 409 && error.error === 'mixed_channel_warning' && needsMixedChannelCheck()) {
      openMixedChannelDialog({
        message: error.message,
        onConfirm: async () => {
          antigravityMixedChannelConfirmed.value = true
          await submitUpdateAccount(accountID, updatePayload)
        }
      })
      return
    }
    appStore.showError(error.message || t('admin.accounts.failedToUpdate'))
  } finally {
    submitting.value = false
  }
}

const handleSubmit = async () => {
  if (!props.account) return
  const accountID = props.account.id

  if (form.status !== 'active' && form.status !== 'inactive' && form.status !== 'error') {
    appStore.showError(t('admin.accounts.pleaseSelectStatus'))
    return
  }
	if (autoResetCreditEnabled.value) {
		const thresholds = [autoResetCredit5hThreshold.value, autoResetCredit7dThreshold.value]
		if (thresholds.some((value) => !Number.isFinite(value) || value < 0.1 || value > 100)) {
			appStore.showError(t('admin.accounts.autoResetCredit.thresholdInvalid'))
			return
		}
	}

  const updatePayload: Record<string, unknown> = { ...form }
  try {
    // 后端期望 proxy_id: 0 表示清除代理，而不是 null
    if (updatePayload.proxy_id === null) {
      updatePayload.proxy_id = 0
    }
    if (form.expires_at === null) {
      updatePayload.expires_at = 0
    }
    // load_factor: 空值/NaN/0/负数 时发送 0（后端约定 <= 0 = 清除）
    const lf = form.load_factor
    if (lf == null || Number.isNaN(lf) || lf <= 0) {
      updatePayload.load_factor = 0
    }
    updatePayload.auto_pause_on_expired = autoPauseOnExpired.value
    if (props.account.type === 'apikey') {
      // 探测资格与后端 IsUpstreamBillingProbeIdentity 共用同一判定：不合格平台
      // （如 WorkBuddy，凭据为 token 无 api_key）不提交该字段，避免 400 拒绝更新。
      if (isUpstreamBillingProbeCapable(props.account.platform, props.account.type)) {
        updatePayload.upstream_billing_probe_enabled = upstreamBillingAutoProbeEnabled.value
        updatePayload.upstream_billing_rate_sync_enabled = upstreamBillingRateSyncEnabled.value
      }
      if (upstreamBillingRateSyncEnabled.value) {
        delete updatePayload.rate_multiplier
      }
    }

    // For apikey type, handle credentials update
    if (props.account.type === 'apikey') {
      const currentCredentials = (props.account.credentials as Record<string, unknown>) || {}
      const newBaseUrl = editBaseUrl.value.trim() || defaultBaseUrl.value
      const shouldApplyModelMapping = !(props.account.platform === 'openai' && openaiPassthroughEnabled.value)

      // Always update credentials for apikey type to handle model mapping changes
      const newCredentials: Record<string, unknown> = {
        ...currentCredentials,
        base_url: newBaseUrl
      }
      if (props.account.platform === 'joycode') {
        // ptKey 是敏感键（脱敏响应里只有 has_ptKey 状态位）。历史数据可能残留
        // 与 ptKey 并存的旧 api_key 副本 / snake_case pt_key 副本；这些副本会随
        // spread 原样提交、且不受「留空=沿用」与轮换语义约束（轮换只写 ptKey，
        // api_key 副本永不变），必须剥掉。明文 ptKey 本身保留（旧数据兜底：
        // 「留空=沿用」直接带回原值），由下方分支按需覆盖，唯一真源是 ptKey。
        delete newCredentials.api_key
        delete newCredentials.pt_key
      }

      // 国产供应商：模式与协议写入凭据（决定额度/余额探测与转发端点/格式）。
      if (isCNApiKeyAccount.value) {
        newCredentials.account_mode = currentOpenCodeOrCNMode()
        newCredentials.api_protocol = editApiProtocol.value
        if (editApiProtocol.value === 'adaptive') {
          const defaults = defaultCNAdaptiveBaseUrls(adaptivePresetPlatform.value, currentOpenCodeOrCNMode())
          const protocolBaseUrls: Record<string, string> = {}
          for (const item of editAdaptiveProtocolOptions.value) {
            protocolBaseUrls[item.value] = (editAdaptiveBaseUrls.value[item.value] || defaults[item.value]).trim()
          }
          newCredentials.api_base_urls = protocolBaseUrls
          newCredentials.base_url = protocolBaseUrls.chat_completions
        } else {
          delete newCredentials.api_base_urls
        }
        if (props.account.platform === 'opencode_go') {
          applyOpenCodeGoProtocolRules(newCredentials, editOpenCodeGoProtocolRules.value, 'edit')
        }
        // 智谱团队版 Coding Plan：组织/项目 ID 写入凭据（非空才写，清空即移除回落个人版路径）
        if (props.account.platform === 'zhipu') {
          const org = editZhipuOrganization.value.trim()
          const project = editZhipuProject.value.trim()
          if (org) {
            newCredentials.zhipu_organization = org
            if (project) newCredentials.zhipu_project = project
            else delete newCredentials.zhipu_project
          } else {
            delete newCredentials.zhipu_organization
            delete newCredentials.zhipu_project
          }
        }
      }

      if (props.account.platform === 'workbuddy') {
        // WorkBuddy：双域 APIKey 凭据（snake_case，与后端约定一致）。
        // 密钥类字段留空沿用现有值；uid / enterprise_id 清空时显式删除（全量替换语义）。
        const hasExistingWorkbuddyToken =
          Boolean(props.account.credentials_status?.has_access_token) ||
          Boolean(props.account.credentials_status?.has_refresh_token) ||
          Boolean(currentCredentials.access_token || currentCredentials.refresh_token)
        if (
          !editWorkbuddyAccessToken.value.trim() &&
          !editWorkbuddyRefreshToken.value.trim() &&
          !hasExistingWorkbuddyToken
        ) {
          appStore.showError(t('admin.accounts.workbuddy.credentialsRequired'))
          return
        }
        Object.assign(
          newCredentials,
          buildWorkbuddyCredentials({
            accessToken: editWorkbuddyAccessToken.value,
            refreshToken: editWorkbuddyRefreshToken.value,
            realm: editWorkbuddyRealm.value,
            uid: editWorkbuddyUid.value,
            enterpriseId: editWorkbuddyEnterpriseId.value,
            deviceToken: editWorkbuddyDeviceToken.value,
            baseUrl: newBaseUrl
          })
        )
        if (!editWorkbuddyUid.value.trim()) delete newCredentials.uid
        if (!editWorkbuddyEnterpriseId.value.trim()) delete newCredentials.enterprise_id
      } else if (props.account.platform === 'qoder') {
        // Qoder：双域 chat 凭据（snake_case，与后端约定一致）。
        // 密钥类字段留空沿用现有值；uid / nickname 清空时显式删除（全量替换语义）。
        const hasExistingQoderToken =
          Boolean(props.account.credentials_status?.has_access_token) ||
          Boolean(props.account.credentials_status?.has_refresh_token) ||
          Boolean(currentCredentials.access_token || currentCredentials.refresh_token)
        if (!editQoderAccessToken.value.trim() && !hasExistingQoderToken) {
          appStore.showError(t('admin.accounts.qoder.credentialsRequired'))
          return
        }
        Object.assign(
          newCredentials,
          buildQoderCredentials({
            accessToken: editQoderAccessToken.value,
            refreshToken: editQoderRefreshToken.value,
            expiresAt: '',
            deviceToken: '',
            uid: editQoderUid.value,
            realm: editQoderRealm.value,
            baseUrl: newBaseUrl,
            nickname: editQoderNickname.value
          })
        )
        if (!editQoderUid.value.trim()) delete newCredentials.uid
        if (!editQoderNickname.value.trim()) delete newCredentials.nickname
      } else if (props.account.platform === 'trae') {
        // Trae：双域固定协议凭据（snake_case，与后端约定一致）。
        // 密钥类字段留空沿用现有值；access_token / refresh_token 与现有值合计至少一个。
        const hasExistingTraeToken =
          Boolean(props.account.credentials_status?.has_access_token) ||
          Boolean(props.account.credentials_status?.has_refresh_token) ||
          Boolean(currentCredentials.access_token || currentCredentials.refresh_token) ||
          // 编辑已有账号时 token 被后端脱敏、credentials_status 也可能因旧版本后端/缓存
          // 缺失；此时用非敏感凭据痕迹兜底，避免"明明登录过却要重填 token"。
          // 若账号是真正空白的（无 token 状态位、无凭据痕迹），仍要求至少填一个。
          Boolean(
            currentCredentials.uid ||
            currentCredentials.device_id ||
            currentCredentials.machine_id ||
            currentCredentials.expires_at ||
            currentCredentials.refresh_expires_at
          )
        if (
          !editTraeAccessToken.value.trim() &&
          !editTraeRefreshToken.value.trim() &&
          !hasExistingTraeToken
        ) {
          appStore.showError(t('admin.accounts.trae.credentialsRequired'))
          return
        }
        Object.assign(
          newCredentials,
          // 先透传浏览器登录拿到的额外凭据键，再由表单字段覆盖同名值（合并不整体覆盖）。
          traeOAuthExtraCredentials.value,
          buildTraeCredentials({
            accessToken: editTraeAccessToken.value,
            refreshToken: editTraeRefreshToken.value,
            realm: editTraeRealm.value,
            uid: editTraeUid.value,
            deviceId: editTraeDeviceId.value,
            machineId: editTraeMachineId.value,
            baseUrl: newBaseUrl,
            billingBaseUrl: editTraeBillingBaseUrl.value,
            ideVersionCode: editTraeIdeVersionCode.value,
            expiresAt: editTraeExpiresAt.value,
            refreshExpiresAt: editTraeRefreshExpiresAt.value
          })
        )
        if (!editTraeUid.value.trim()) delete newCredentials.uid
        if (!editTraeDeviceId.value.trim()) delete newCredentials.device_id
        if (!editTraeMachineId.value.trim()) delete newCredentials.machine_id
        if (!editTraeBillingBaseUrl.value.trim()) delete newCredentials.billing_base_url
        if (!editTraeIdeVersionCode.value.trim()) delete newCredentials.ide_version_code
      } else if (props.account.platform === 'doubao') {
        // 豆包工作：cookie 脱敏后无法回显，留空沿用现有值；手工输入或扫码回填才覆盖。
        const hasExistingDoubaoCookie =
          Boolean(props.account.credentials_status?.has_cookie) ||
          Boolean(currentCredentials.cookie) ||
          Boolean(currentCredentials.sessionid)
        const cookie = editDoubaoCookieManual.value.trim() || editDoubaoCookie.value.trim()
        if (
          !validateDoubaoCredentials(cookie, editDoubaoSessionid.value) &&
          !hasExistingDoubaoCookie
        ) {
          appStore.showError(t('admin.accounts.doubao.cookie'))
          return
        }
        Object.assign(
          newCredentials,
          buildDoubaoCredentials({
            cookie,
            sessionid: editDoubaoSessionid.value,
            uid: editDoubaoUid.value,
            web_id: editDoubaoWebId.value,
            tea_uuid: editDoubaoTeaUuid.value
          })
        )
        if (!editDoubaoUid.value.trim()) delete newCredentials.uid
      } else if (props.account.platform === 'joycode') {
        // JoyCode：ptKey 走专属键（后端 NormalizeJoycodeCredentials 归一 loginType/tenant/userId）。
        // 浏览器登录签发的全新凭据（extras + ptKey）优先；否则手工输入的新 ptKey 覆盖；
        // 两者皆空且账号已有 ptKey 时沿用现有值。
        // ptKey 已加入敏感键清单：编辑响应不再回显原文，存在性以 has_ptKey 状态位为准
        // （兼容旧数据里可能残留的明文键）。
        const hasExistingJoycodePtKey =
          props.account.credentials_status?.has_ptKey ??
          Boolean(currentCredentials.ptKey || currentCredentials.pt_key)
        if (joycodeOAuthExtraCredentials.value && Object.keys(joycodeOAuthExtraCredentials.value).length > 0) {
          Object.assign(newCredentials, joycodeOAuthExtraCredentials.value)
        }
        if (editApiKey.value.trim()) {
          newCredentials.ptKey = editApiKey.value.trim()
        } else if (!hasExistingJoycodePtKey) {
          appStore.showError(t('admin.accounts.joycode.credentialsRequired'))
          return
        }
        if (!String(newCredentials.ptKey || '').trim()) {
          appStore.showError(t('admin.accounts.joycode.credentialsRequired'))
          return
        }
        joycodeOAuthExtraCredentials.value = {}
      } else if (props.account.platform === 'deveco') {
        // DevEco：accessToken / jwtToken 都是敏感键（脱敏响应只留 has_accessToken / has_jwtToken
        // 状态位，兼容 snake_case 与旧数据明文）。留空即沿用现有值——显式删除敏感副本，
        // 让后端 MergePreservingSensitiveCreds 保留原票；只有新输入或浏览器回填才覆盖。
        const status = props.account.credentials_status || {}
        const hasExistingAccessToken =
          status.has_accessToken ?? status.has_access_token ??
          Boolean(currentCredentials.accessToken || currentCredentials.access_token)
        const hasExistingJwtToken =
          status.has_jwtToken ?? status.has_jwt_token ??
          Boolean(currentCredentials.jwtToken || currentCredentials.jwt_token)
        delete newCredentials.accessToken
        delete newCredentials.access_token
        delete newCredentials.jwtToken
        delete newCredentials.jwt_token
        // 浏览器登录回填的 extras（refreshToken/userId/expires_at 等）优先合并。
        if (devecoOAuthExtraCredentials.value && Object.keys(devecoOAuthExtraCredentials.value).length > 0) {
          Object.assign(newCredentials, devecoOAuthExtraCredentials.value)
        }
        if (editApiKey.value.trim()) {
          newCredentials.accessToken = editApiKey.value.trim()
        }
        if (editDevEcoJwtToken.value.trim()) {
          newCredentials.jwtToken = editDevEcoJwtToken.value.trim()
        }
        // 两者都没有新值，且账号里也不存在任何可用凭据 → 报错。
        if (!hasExistingAccessToken && !hasExistingJwtToken &&
            !newCredentials.accessToken && !newCredentials.jwtToken) {
          appStore.showError(t('admin.accounts.deveco.credentialsRequired'))
          return
        }
        devecoOAuthExtraCredentials.value = {}
      } else {
        // Handle API key
        // 后端响应已脱敏：currentCredentials 不会再包含 api_key 原文。
        // 用户填入新值则覆盖；留空时优先看 credentials_status.has_api_key；
        // 若后端尚未升级（无 credentials_status），回退读旧结构 currentCredentials.api_key。
        // 两者都无才报错。
        const hasExistingApiKey =
          props.account.credentials_status?.has_api_key ?? Boolean(currentCredentials.api_key)
        if (editApiKey.value.trim()) {
          newCredentials.api_key = editApiKey.value.trim()
        } else if (!hasExistingApiKey) {
          appStore.showError(t('admin.accounts.apiKeyIsRequired'))
          return
        }
      }

      // Add model mapping if configured（OpenAI 开启自动透传时保留现有映射，不再编辑）
      if (shouldApplyModelMapping) {
        const modelMapping = buildModelRestrictionMapping()
        if (modelMapping) {
          newCredentials.model_mapping = modelMapping
        } else {
          delete newCredentials.model_mapping
        }
      } else if (currentCredentials.model_mapping) {
        newCredentials.model_mapping = currentCredentials.model_mapping
      }
      if (props.account.platform === 'openai') {
        applyOpenAIEndpointCapabilities(newCredentials)
        const compactModelMapping = buildModelMappingObject('mapping', [], openAICompactModelMappings.value)
        if (compactModelMapping) {
          newCredentials.compact_model_mapping = compactModelMapping
        } else {
          delete newCredentials.compact_model_mapping
        }
      }

      // Add pool mode if enabled
      if (poolModeEnabled.value) {
        newCredentials.pool_mode = true
        newCredentials.pool_mode_retry_count = normalizePoolModeRetryCount(poolModeRetryCount.value)
        const parsedRetryStatusCodes = parsePoolModeRetryStatusCodes(poolModeRetryStatusCodesInput.value)
        if (parsedRetryStatusCodes.length > 0) {
          newCredentials.pool_mode_retry_status_codes = parsedRetryStatusCodes
        } else {
          delete newCredentials.pool_mode_retry_status_codes
        }
      } else {
        delete newCredentials.pool_mode
        delete newCredentials.pool_mode_retry_count
        delete newCredentials.pool_mode_retry_status_codes
      }

      // Add custom error codes if enabled
      if (customErrorCodesEnabled.value) {
        newCredentials.custom_error_codes_enabled = true
        newCredentials.custom_error_codes = [...selectedErrorCodes.value]
      } else {
        delete newCredentials.custom_error_codes_enabled
        delete newCredentials.custom_error_codes
      }

      // Add header override if enabled for this API-key platform
      if (isHeaderOverrideCapable(props.account.platform, 'apikey')) {
        if (headerOverrideEnabled.value) {
          const headerError = validateHeaderOverrideRows(headerOverrideRows.value)
          if (headerError) {
            appStore.showError(t(`admin.accounts.headerOverride.${headerError}`))
            return
          }
        }
        applyHeaderOverride(newCredentials, headerOverrideEnabled.value, headerOverrideRows.value, 'edit')
      }

      // Add intercept warmup requests setting
      applyInterceptWarmup(newCredentials, interceptWarmupRequests.value, 'edit')
      applyAccountSchedulingThresholdOverridePatch(newCredentials, currentCredentials)
      if (!applyTempUnschedConfig(newCredentials)) {
        return
      }

      updatePayload.credentials = newCredentials
    } else if (props.account.type === 'upstream') {
      const currentCredentials = (props.account.credentials as Record<string, unknown>) || {}
      const newCredentials: Record<string, unknown> = { ...currentCredentials }

      newCredentials.base_url = editBaseUrl.value.trim()

      if (editApiKey.value.trim()) {
        newCredentials.api_key = editApiKey.value.trim()
      }

      // Add intercept warmup requests setting
      applyInterceptWarmup(newCredentials, interceptWarmupRequests.value, 'edit')

      applyAccountSchedulingThresholdOverridePatch(newCredentials, currentCredentials)
      if (!applyTempUnschedConfig(newCredentials)) {
        return
      }

      updatePayload.credentials = newCredentials
    } else if ((props.account.platform === 'gemini' || props.account.platform === 'anthropic') && props.account.type === 'service_account') {
      const currentCredentials = (props.account.credentials as Record<string, unknown>) || {}
      const newCredentials: Record<string, unknown> = { ...currentCredentials }

      if (!editVertexProjectId.value.trim()) {
        appStore.showError(t('admin.accounts.vertexSaJsonMissingProjectId'))
        return
      }
      if (!editVertexClientEmail.value.trim()) {
        appStore.showError(t('admin.accounts.vertexSaJsonMissingClientEmail'))
        return
      }
      if (!editVertexLocation.value.trim()) {
        appStore.showError(t('admin.accounts.vertexLocationRequired'))
        return
      }

      // SA JSON 已脱敏不再随 credentials 返回，存在性优先读 credentials_status。
      // 若后端尚未升级（无 credentials_status），回退读旧结构 service_account_json / service_account。
      const credentialsStatus = props.account.credentials_status
      const hasExistingServiceAccountJson = credentialsStatus
        ? Boolean(
            credentialsStatus.has_service_account_json || credentialsStatus.has_service_account
          )
        : Boolean(currentCredentials.service_account_json || currentCredentials.service_account)
      if (!hasExistingServiceAccountJson) {
        appStore.showError(t('admin.accounts.vertexSaJsonRequired'))
        return
      }
      newCredentials.project_id = editVertexProjectId.value.trim()
      newCredentials.client_email = editVertexClientEmail.value.trim()
      newCredentials.location = editVertexLocation.value.trim()
      newCredentials.tier_id = 'vertex'

      // Add model mapping if configured
      const modelMapping = buildModelRestrictionMapping()
      if (modelMapping) {
        newCredentials.model_mapping = modelMapping
      } else {
        delete newCredentials.model_mapping
      }

      applyInterceptWarmup(newCredentials, interceptWarmupRequests.value, 'edit')
      applyAccountSchedulingThresholdOverridePatch(newCredentials, currentCredentials)
      if (!applyTempUnschedConfig(newCredentials)) {
        return
      }

      updatePayload.credentials = newCredentials
    } else if (props.account.type === 'bedrock') {
      const currentCredentials = (props.account.credentials as Record<string, unknown>) || {}
      const newCredentials: Record<string, unknown> = { ...currentCredentials }

      newCredentials.aws_region = editBedrockRegion.value.trim()
      if (editBedrockForceGlobal.value) {
        newCredentials.aws_force_global = 'true'
      } else {
        delete newCredentials.aws_force_global
      }

      if (isBedrockAPIKeyMode.value) {
        // API Key mode: only update api_key if user provided new value
        if (editBedrockApiKeyValue.value.trim()) {
          newCredentials.api_key = editBedrockApiKeyValue.value.trim()
        }
      } else {
        // SigV4 mode
        newCredentials.aws_access_key_id = editBedrockAccessKeyId.value.trim()
        if (editBedrockSecretAccessKey.value.trim()) {
          newCredentials.aws_secret_access_key = editBedrockSecretAccessKey.value.trim()
        }
        if (editBedrockSessionToken.value.trim()) {
          newCredentials.aws_session_token = editBedrockSessionToken.value.trim()
        }
      }

      // Pool mode
      if (poolModeEnabled.value) {
        newCredentials.pool_mode = true
        newCredentials.pool_mode_retry_count = normalizePoolModeRetryCount(poolModeRetryCount.value)
        const parsedRetryStatusCodes = parsePoolModeRetryStatusCodes(poolModeRetryStatusCodesInput.value)
        if (parsedRetryStatusCodes.length > 0) {
          newCredentials.pool_mode_retry_status_codes = parsedRetryStatusCodes
        } else {
          delete newCredentials.pool_mode_retry_status_codes
        }
      } else {
        delete newCredentials.pool_mode
        delete newCredentials.pool_mode_retry_count
        delete newCredentials.pool_mode_retry_status_codes
      }

      // Model mapping
      const modelMapping = buildModelRestrictionMapping()
      if (modelMapping) {
        newCredentials.model_mapping = modelMapping
      } else {
        delete newCredentials.model_mapping
      }

      applyInterceptWarmup(newCredentials, interceptWarmupRequests.value, 'edit')
      applyAccountSchedulingThresholdOverridePatch(newCredentials, currentCredentials)
      if (!applyTempUnschedConfig(newCredentials)) {
        return
      }

      updatePayload.credentials = newCredentials
    } else {
      // For oauth/setup-token types, only update intercept_warmup_requests if changed
      const currentCredentials = (props.account.credentials as Record<string, unknown>) || {}
      const newCredentials: Record<string, unknown> = { ...currentCredentials }

      applyInterceptWarmup(newCredentials, interceptWarmupRequests.value, 'edit')
      applyAccountSchedulingThresholdOverridePatch(newCredentials, currentCredentials)
      if (!applyTempUnschedConfig(newCredentials)) {
        return
      }

      updatePayload.credentials = newCredentials
    }

    // OpenAI/Grok OAuth: persist model mapping to credentials
    if ((props.account.platform === 'openai' || props.account.platform === 'grok') && props.account.type === 'oauth') {
      const currentCredentials = isSparkShadow.value
        ? {}
        : (updatePayload.credentials as Record<string, unknown>) ||
          ((props.account.credentials as Record<string, unknown>) || {})
      const newCredentials: Record<string, unknown> = { ...currentCredentials }
      if (props.account.platform === 'openai') {
        applyOpenAIModelMappingCredentials(newCredentials)
      } else {
        const modelMapping = buildModelRestrictionMapping()
        if (modelMapping) {
          newCredentials.model_mapping = modelMapping
        } else {
          delete newCredentials.model_mapping
        }
      }

      updatePayload.credentials = newCredentials
    }

    // Grok OAuth: 自定义上游地址 + 请求头覆写。base_url 仅改写转发端点，
    // OAuth 授权与令牌刷新链路不读取该值；关闭开关即恢复默认官方网关。
    if (props.account.platform === 'grok' && props.account.type === 'oauth') {
      const currentCredentials =
        (updatePayload.credentials as Record<string, unknown>) ||
        ((props.account.credentials as Record<string, unknown>) || {})
      const newCredentials: Record<string, unknown> = { ...currentCredentials }

      if (grokOAuthCustomBaseUrlEnabled.value) {
        const trimmedBaseUrl = grokOAuthBaseUrl.value.trim()
        if (!trimmedBaseUrl) {
          appStore.showError(t('admin.accounts.grokCustomBaseUrl.required'))
          return
        }
        if (!/^https?:\/\//i.test(trimmedBaseUrl)) {
          appStore.showError(t('admin.accounts.grokCustomBaseUrl.invalid'))
          return
        }
        newCredentials.base_url = trimmedBaseUrl
      } else {
        delete newCredentials.base_url
      }

      if (headerOverrideEnabled.value) {
        const headerError = validateHeaderOverrideRows(headerOverrideRows.value)
        if (headerError) {
          appStore.showError(t(`admin.accounts.headerOverride.${headerError}`))
          return
        }
      }
      applyHeaderOverride(newCredentials, headerOverrideEnabled.value, headerOverrideRows.value, 'edit')

      updatePayload.credentials = newCredentials

      const newExtra: Record<string, unknown> = {
        ...((props.account.extra as Record<string, unknown>) || {})
      }
      // Persist both states so a disabled account remains opted out when the
      // backend applies the default-enabled policy to missing values.
      newExtra[GROK_CLIENT_TOOL_CACHE_EXTRA_KEY] = grokClientToolCacheEnabled.value
      updatePayload.extra = newExtra
    }

    // OpenAI: 手动覆盖订阅档位 plan_type（Plus / Pro 20x / Pro 5x / Business Standard / Business Premium / Free）。
    // 仅 OAuth 非影子账号：
    // 影子账号凭据由母账号管理(且后端会 sanitize),setup-token 无订阅调度语义。
    if (props.account.platform === 'openai' && props.account.type === 'oauth' && !isSparkShadow.value) {
      const currentCredentials = (updatePayload.credentials as Record<string, unknown>) ||
        ((props.account.credentials as Record<string, unknown>) || {})
      updatePayload.credentials = applyPlanType({ ...currentCredentials }, editPlanType.value)
    }

    // Antigravity: persist model mapping to credentials (applies to all antigravity types)
    // Antigravity 只支持映射模式
    if (props.account.platform === 'antigravity') {
      const currentCredentials = (updatePayload.credentials as Record<string, unknown>) ||
        ((props.account.credentials as Record<string, unknown>) || {})
      const newCredentials: Record<string, unknown> = { ...currentCredentials }
      if (props.account.type === 'oauth') {
        applyAntigravityProjectID(newCredentials, antigravityProjectId.value, 'edit')
      }

      // 移除旧字段
      delete newCredentials.model_whitelist
      delete newCredentials.model_mapping

      // 只使用映射模式
      const antigravityModelMapping = buildModelMappingObject(
        'mapping',
        [],
        antigravityModelMappings.value
      )
      if (antigravityModelMapping) {
        newCredentials.model_mapping = antigravityModelMapping
      }

      updatePayload.credentials = newCredentials
    }

    // For antigravity accounts, handle mixed_scheduling and allow_overages in extra
    if (props.account.platform === 'antigravity') {
      const currentExtra = (props.account.extra as Record<string, unknown>) || {}
      const newExtra: Record<string, unknown> = { ...currentExtra }
      if (mixedScheduling.value) {
        newExtra.mixed_scheduling = true
      } else {
        delete newExtra.mixed_scheduling
      }
      if (allowOverages.value) {
        newExtra.allow_overages = true
      } else {
        delete newExtra.allow_overages
      }
      updatePayload.extra = newExtra
    }

    // For Anthropic OAuth/SetupToken accounts, handle quota control settings in extra
    if (props.account.platform === 'anthropic' && (props.account.type === 'oauth' || props.account.type === 'setup-token')) {
      const currentExtra = (updatePayload.extra as Record<string, unknown>) || (props.account.extra as Record<string, unknown>) || {}
      const newExtra: Record<string, unknown> = { ...currentExtra }

      // Window cost limit settings
      if (windowCostEnabled.value && windowCostLimit.value != null && windowCostLimit.value > 0) {
        newExtra.window_cost_limit = windowCostLimit.value
        newExtra.window_cost_sticky_reserve = windowCostStickyReserve.value ?? 10
      } else {
        delete newExtra.window_cost_limit
        delete newExtra.window_cost_sticky_reserve
      }

      // Session limit settings
      if (sessionLimitEnabled.value && maxSessions.value != null && maxSessions.value > 0) {
        newExtra.max_sessions = maxSessions.value
        newExtra.session_idle_timeout_minutes = sessionIdleTimeout.value ?? 5
      } else {
        delete newExtra.max_sessions
        delete newExtra.session_idle_timeout_minutes
      }

      // RPM limit settings
      if (rpmLimitEnabled.value) {
        const DEFAULT_BASE_RPM = 15
        newExtra.base_rpm = (baseRpm.value != null && baseRpm.value > 0)
          ? baseRpm.value
          : DEFAULT_BASE_RPM
        newExtra.rpm_strategy = rpmStrategy.value
        if (rpmStickyBuffer.value != null && rpmStickyBuffer.value > 0) {
          newExtra.rpm_sticky_buffer = rpmStickyBuffer.value
        } else {
          delete newExtra.rpm_sticky_buffer
        }
      } else {
        delete newExtra.base_rpm
        delete newExtra.rpm_strategy
        delete newExtra.rpm_sticky_buffer
      }

      // UMQ mode（独立于 RPM 保存）
      if (userMsgQueueMode.value) {
        newExtra.user_msg_queue_mode = userMsgQueueMode.value
      } else {
        delete newExtra.user_msg_queue_mode
      }
      delete newExtra.user_msg_queue_enabled  // 清理旧字段

      // Session ID masking setting
      if (sessionIdMaskingEnabled.value) {
        newExtra.session_id_masking_enabled = true
      } else {
        delete newExtra.session_id_masking_enabled
      }

      // Cache TTL override setting
      if (cacheTTLOverrideEnabled.value) {
        newExtra.cache_ttl_override_enabled = true
        newExtra.cache_ttl_override_target = cacheTTLOverrideTarget.value
      } else {
        delete newExtra.cache_ttl_override_enabled
        delete newExtra.cache_ttl_override_target
      }

      // Custom base URL relay setting
      if (customBaseUrlEnabled.value && customBaseUrl.value.trim()) {
        newExtra.custom_base_url_enabled = true
        newExtra.custom_base_url = customBaseUrl.value.trim()
      } else {
        delete newExtra.custom_base_url_enabled
        delete newExtra.custom_base_url
      }

      updatePayload.extra = newExtra
    }

    // For Anthropic API Key accounts, handle passthrough mode + web search emulation in extra
    if (props.account.platform === 'anthropic' && props.account.type === 'apikey') {
      const currentExtra = (updatePayload.extra as Record<string, unknown>) || (props.account.extra as Record<string, unknown>) || {}
      const newExtra: Record<string, unknown> = { ...currentExtra }
      if (anthropicPassthroughEnabled.value) {
        newExtra.anthropic_passthrough = true
      } else {
        delete newExtra.anthropic_passthrough
      }
      if (anthropicAPIKeyAuthScheme.value === 'authorization_bearer') {
        newExtra.anthropic_apikey_auth_scheme = 'authorization_bearer'
      } else {
        delete newExtra.anthropic_apikey_auth_scheme
      }
      if (webSearchEmulationMode.value === 'default') {
        delete newExtra.web_search_emulation
      } else {
        newExtra.web_search_emulation = webSearchEmulationMode.value
      }
      updatePayload.extra = newExtra
    }

    // For OpenAI OAuth/SetupToken/API Key accounts, handle passthrough mode in extra
    if (props.account.platform === 'openai' && (props.account.type === 'oauth' || props.account.type === 'setup-token' || props.account.type === 'apikey')) {
      const currentExtra = (props.account.extra as Record<string, unknown>) || {}
      const newExtra: Record<string, unknown> = { ...currentExtra }
      const hadCodexCLIOnlyEnabled = currentExtra.codex_cli_only === true
      if (props.account.type === 'oauth' || props.account.type === 'setup-token') {
        newExtra.openai_oauth_responses_websockets_v2_mode = openaiOAuthResponsesWebSocketV2Mode.value
        newExtra.openai_oauth_responses_websockets_v2_enabled = isOpenAIWSModeEnabled(openaiOAuthResponsesWebSocketV2Mode.value)
      } else if (props.account.type === 'apikey') {
        newExtra.openai_apikey_responses_websockets_v2_mode = openaiAPIKeyResponsesWebSocketV2Mode.value
        newExtra.openai_apikey_responses_websockets_v2_enabled = isOpenAIWSModeEnabled(openaiAPIKeyResponsesWebSocketV2Mode.value)
      }
      delete newExtra.responses_websockets_v2_enabled
      delete newExtra.openai_ws_enabled
      if (openaiPassthroughEnabled.value) {
        newExtra.openai_passthrough = true
      } else {
        delete newExtra.openai_passthrough
        delete newExtra.openai_oauth_passthrough
      }
      // 缺省即保留 namespace，不写空值，避免 extra 里堆积默认项
      if (props.account.type === 'oauth' && openaiFlattenNamespacesEnabled.value) {
        newExtra.openai_responses_flatten_namespaces = true
      } else {
        delete newExtra.openai_responses_flatten_namespaces
      }
      if (isSparkShadow.value) {
        delete newExtra.openai_long_context_billing_enabled
      } else {
        newExtra.openai_long_context_billing_enabled = openAILongContextBillingEnabled.value
      }
      if (openAICompactMode.value === 'auto') {
        delete newExtra.openai_compact_mode
      } else {
        newExtra.openai_compact_mode = openAICompactMode.value
      }
		if (props.account.type === 'apikey') {
        if (!openAITextGenerationCapabilityEnabled.value || openAIResponsesMode.value === 'auto') {
          delete newExtra.openai_responses_mode
        } else {
          newExtra.openai_responses_mode = openAIResponsesMode.value
        }
        if (openAIImagesUrlToB64JsonEnabled.value) {
          newExtra.images_url_to_b64_json = true
        } else {
          delete newExtra.images_url_to_b64_json
        }
		}
		if (autoPause5hThreshold.value != null && autoPause5hThreshold.value > 0) {
			newExtra.auto_pause_5h_threshold = autoPause5hThreshold.value / 100
		} else {
			delete newExtra.auto_pause_5h_threshold
		}
		if (autoPause7dThreshold.value != null && autoPause7dThreshold.value > 0) {
			newExtra.auto_pause_7d_threshold = autoPause7dThreshold.value / 100
		} else {
			delete newExtra.auto_pause_7d_threshold
		}
		if (autoPause5hDisabled.value) {
			newExtra.auto_pause_5h_disabled = true
		} else {
			delete newExtra.auto_pause_5h_disabled
		}
		if (autoPause7dDisabled.value) {
			newExtra.auto_pause_7d_disabled = true
		} else {
			delete newExtra.auto_pause_7d_disabled
		}
		if (props.account.type === 'oauth' && !isSparkShadow.value) {
			newExtra.auto_reset_credit_enabled = autoResetCreditEnabled.value
			newExtra.auto_reset_credit_5h_threshold = autoResetCredit5hThreshold.value / 100
			newExtra.auto_reset_credit_7d_threshold = autoResetCredit7dThreshold.value / 100
		}
		// 运行态只允许后端服务更新，账号编辑不得回写旧状态。
		delete newExtra.codex_auto_reset_credit_state

		delete newExtra.codex_image_generation_bridge_enabled
      switch (codexImageToolMode.value) {
        case 'enabled':
        case 'disabled':
          newExtra.codex_image_generation_bridge = codexImageToolMode.value === 'enabled'
          delete newExtra.codex_image_generation_explicit_tool_policy
          break
        case 'block':
          newExtra.codex_image_generation_explicit_tool_policy = 'strip'
          delete newExtra.codex_image_generation_bridge
          break
        default:
          delete newExtra.codex_image_generation_bridge
          delete newExtra.codex_image_generation_explicit_tool_policy
      }

      if (props.account.type === 'oauth' || props.account.type === 'setup-token') {
        if (codexCLIOnlyEnabled.value) {
          newExtra.codex_cli_only = true
        } else if (hadCodexCLIOnlyEnabled) {
          // 关闭时显式写 false，避免 extra 为空被后端忽略导致旧值无法清除
          newExtra.codex_cli_only = false
        } else {
          delete newExtra.codex_cli_only
        }
        // Claude Code 插件放行已迁移到全局 codex_cli_only_whitelist，编辑时清理废弃账号级快捷字段。
        delete newExtra.codex_cli_only_allowed_clients
        if (codexCLIOnlyEnabled.value && codexCLIOnlyAppServerEnabled.value) {
          newExtra.codex_cli_only_allow_app_server = true
        } else {
          delete newExtra.codex_cli_only_allow_app_server
        }
      }

      // 指纹收敛模式：默认 off（不写入）；device/session/full 是显式 opt-in，
      // 必须落键，否则管理员的选择会被后端当作"未设置"而回落到 off（#5610）。
      if (props.account.type === 'oauth') {
        if (codexFingerprintMode.value !== 'off') {
          newExtra.codex_fingerprint_mode = codexFingerprintMode.value
        } else {
          delete newExtra.codex_fingerprint_mode
        }
      }

      updatePayload.extra = newExtra
    }

    // For apikey/bedrock accounts, handle quota_limit in extra
    if (props.account.type === 'apikey' || props.account.type === 'bedrock') {
      const currentExtra = (updatePayload.extra as Record<string, unknown>) ||
        (props.account.extra as Record<string, unknown>) || {}
      const newExtra: Record<string, unknown> = { ...currentExtra }
      // 上游倍率自动探测对全部 API-key 平台开放（Gourd API 上游即可应答），
      // Bedrock 凭证无静态 Key 不参与。
      if (props.account.type === 'apikey') {
        delete newExtra.upstream_billing_probe_enabled
        delete newExtra.upstream_billing_rate_sync_enabled
      }
      // Total quota
      if (editQuotaLimit.value != null && editQuotaLimit.value > 0) {
        newExtra.quota_limit = editQuotaLimit.value
      } else {
        delete newExtra.quota_limit
      }
      // Daily quota
      if (editQuotaDailyLimit.value != null && editQuotaDailyLimit.value > 0) {
        newExtra.quota_daily_limit = editQuotaDailyLimit.value
      } else {
        delete newExtra.quota_daily_limit
        delete newExtra.quota_daily_used
        delete newExtra.quota_daily_start
      }
      // Weekly quota
      if (editQuotaWeeklyLimit.value != null && editQuotaWeeklyLimit.value > 0) {
        newExtra.quota_weekly_limit = editQuotaWeeklyLimit.value
      } else {
        delete newExtra.quota_weekly_limit
        delete newExtra.quota_weekly_used
        delete newExtra.quota_weekly_start
      }
      // Quota reset mode config
      if (editDailyResetMode.value === 'fixed') {
        newExtra.quota_daily_reset_mode = 'fixed'
        newExtra.quota_daily_reset_hour = editDailyResetHour.value ?? 0
      } else {
        delete newExtra.quota_daily_reset_mode
        delete newExtra.quota_daily_reset_hour
      }
      if (editWeeklyResetMode.value === 'fixed') {
        newExtra.quota_weekly_reset_mode = 'fixed'
        newExtra.quota_weekly_reset_day = editWeeklyResetDay.value ?? 1
        newExtra.quota_weekly_reset_hour = editWeeklyResetHour.value ?? 0
      } else {
        delete newExtra.quota_weekly_reset_mode
        delete newExtra.quota_weekly_reset_day
        delete newExtra.quota_weekly_reset_hour
      }
      if (editDailyResetMode.value === 'fixed' || editWeeklyResetMode.value === 'fixed') {
        newExtra.quota_reset_timezone = editResetTimezone.value || 'UTC'
      } else {
        delete newExtra.quota_reset_timezone
      }
      // Quota notify config
      writeQuotaNotifyToExtra(newExtra, 'update')
      updatePayload.extra = newExtra
    }

    // 上游ID头名只在改动时写回 extra，避免用弹窗打开时的快照覆盖运行态键。
    const nextUpstreamRequestIdHeader = upstreamRequestIdHeader.value.trim()
    if (nextUpstreamRequestIdHeader !== readUpstreamRequestIdHeader(props.account.extra)) {
      const currentExtra = (updatePayload.extra as Record<string, unknown>) || (props.account.extra as Record<string, unknown>) || {}
      const newExtra: Record<string, unknown> = { ...currentExtra }
      if (nextUpstreamRequestIdHeader) {
        newExtra.upstream_request_id_header = nextUpstreamRequestIdHeader
      } else {
        delete newExtra.upstream_request_id_header
      }
      updatePayload.extra = newExtra
    }

    // TLS 指纹伪装（全平台有效，防封加固）：独立于平台写入 extra。
    //
    // 【本次修正的语义坑】旧实现在关闭时 delete enable_tls_fingerprint（删键），而
    // WorkBuddy/Trae/Qoder 是「平台级默认开启」，删键等于退回未表态 → 继续跟随默认 →
    // 仍然伪装。管理员拨到 OFF 却关不掉。现在：显式 OFF 写 false（压过平台默认），
    // 只有「恢复跟随平台默认」才删键。
    //
    // 必须放在所有平台专属 extra 块之后，避免被后续块以旧快照覆盖；仅在管理员实际改动
    // 时写回，避免用弹窗打开时的快照覆盖其他平台 extra 中的运行态键。
    {
      const currentOverride =
        props.account.tls_fingerprint_state === 'explicit_on'
          ? true
          : props.account.tls_fingerprint_state === 'explicit_off'
            ? false
            : null
      const currentProfileId = props.account.tls_fingerprint_profile_id ?? null
      const nextOverride = tlsFingerprintOverride.value
      const nextProfileId = tlsFingerprintProfileId.value ?? null
      const overrideChanged = nextOverride !== currentOverride
      // 模板只在「实际会伪装」时有意义；取消伪装时一并清除，避免下次开启静默生效。
      const profileChanged = nextProfileId !== currentProfileId
      if (overrideChanged || (tlsFingerprintEnabled.value && profileChanged)) {
        const currentExtra = (updatePayload.extra as Record<string, unknown>) || (props.account.extra as Record<string, unknown>) || {}
        const newExtra: Record<string, unknown> = { ...currentExtra }
        if (nextOverride === null) {
          // 跟随平台默认：删键（后端按「未表态」解析）
          delete newExtra.enable_tls_fingerprint
        } else {
          newExtra.enable_tls_fingerprint = nextOverride
        }
        if (tlsFingerprintEnabled.value && nextProfileId !== null) {
          newExtra.tls_fingerprint_profile_id = nextProfileId
        } else {
          delete newExtra.tls_fingerprint_profile_id
        }
        updatePayload.extra = newExtra
      }
    }

    const canContinue = await ensureAntigravityMixedChannelConfirmed(async () => {
      await submitUpdateAccount(accountID, updatePayload)
    })
    if (!canContinue) {
      return
    }

    await submitUpdateAccount(accountID, updatePayload)
  } catch (error: any) {
    appStore.showError(error.message || t('admin.accounts.failedToUpdate'))
  }
}

// Handle mixed channel warning confirmation
const handleMixedChannelConfirm = async () => {
  const action = mixedChannelWarningAction.value
  if (!action) {
    clearMixedChannelDialog()
    return
  }
  clearMixedChannelDialog()
  submitting.value = true
  try {
    await action()
  } finally {
    submitting.value = false
  }
}

const handleMixedChannelCancel = () => {
  clearMixedChannelDialog()
}
</script>
