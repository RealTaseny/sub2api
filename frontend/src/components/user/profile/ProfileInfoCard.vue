<template>
  <div class="space-y-4 sm:space-y-5">
    <section
      data-testid="profile-overview-hero"
      class="card flex min-h-[184px] min-w-0 flex-col justify-center gap-4 p-[18px] sm:min-h-[136px] sm:p-7 xl:flex-row xl:items-center xl:gap-8"
    >
      <div class="flex min-w-0 flex-1 items-center gap-3.5 sm:gap-6">
        <div
          class="flex h-[52px] w-[52px] shrink-0 items-center justify-center overflow-hidden rounded-full bg-primary-600 text-xl font-semibold text-white sm:h-[72px] sm:w-[72px] sm:text-[32px]"
        >
          <img v-if="avatarUrl" :src="avatarUrl" :alt="displayName" class="h-full w-full object-cover" />
          <span v-else>{{ avatarInitial }}</span>
        </div>
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <h2 :title="displayName" class="truncate text-lg font-semibold sm:text-[23px] sm:leading-8">
              {{ displayName }}
            </h2>
            <span class="badge badge-gray">
              {{ user?.role === 'admin' ? t('profile.administrator') : t('profile.user') }}
            </span>
            <span
              class="badge"
              :class="user?.status === 'active' ? 'badge-success' : 'badge-danger'"
            >
              <span aria-hidden="true" class="h-1.5 w-1.5 shrink-0 rounded-full bg-current"></span>
              {{ user?.status === 'active' ? t('common.active') : t('common.disabled') }}
            </span>
          </div>
          <p class="mt-1 truncate text-[13px] text-gray-500 dark:text-dark-400 sm:text-sm" :title="primaryEmailDisplay">
            {{ primaryEmailDisplay }}
          </p>
        </div>
      </div>
      <dl class="grid grid-cols-3 gap-2 border-t border-gray-200 dark:border-dark-700 pt-4 sm:gap-6 xl:w-1/2 xl:border-0 xl:pt-0">
        <div data-testid="profile-overview-metric-balance">
          <dt class="text-xs text-gray-500 dark:text-dark-400 sm:text-[13px]">{{ t('profile.accountBalance') }}</dt>
          <dd class="mt-1 break-words text-base font-semibold tabular-nums max-[378px]:text-[13px] sm:text-[22px]">
            {{ formatCurrency(user?.balance || 0) }}
          </dd>
        </div>
        <div data-testid="profile-overview-metric-concurrency">
          <dt class="text-xs text-gray-500 dark:text-dark-400 sm:text-[13px]">{{ t('profile.concurrencyLimit') }}</dt>
          <dd class="mt-1 text-base font-semibold tabular-nums max-[378px]:text-[13px] sm:text-[22px]">{{ user?.concurrency || 0 }}</dd>
        </div>
        <div data-testid="profile-overview-metric-member-since">
          <dt class="text-xs text-gray-500 dark:text-dark-400 sm:text-[13px]">{{ t('profile.memberSince') }}</dt>
          <dd class="mt-1 text-base font-semibold tabular-nums max-[378px]:text-[13px] sm:text-[22px]">{{ memberSinceLabel }}</dd>
        </div>
      </dl>
    </section>

    <slot name="navigation" />

    <div v-show="showDetails" class="grid items-start gap-5 xl:grid-cols-[minmax(0,42fr)_minmax(0,58fr)]">
      <div data-testid="profile-main-column" class="min-w-0 space-y-5">
        <section data-testid="profile-basics-panel" class="card space-y-5 p-[18px] sm:p-6 xl:min-h-[438px]">
          <div>
            <h3 class="text-[17px] font-semibold">{{ t('profile.basicsTitle') }}</h3>
            <p class="mt-2 text-[13px] text-gray-500 dark:text-dark-400">{{ t('profile.basicsDescription') }}</p>
          </div>
          <ProfileAvatarCard :user="user" embedded />
          <div class="border-t pt-5">
            <ProfileEditForm :initial-username="user?.username || ''" embedded />
          </div>
        </section>

        <section v-if="sourceHints.length" class="card space-y-3 p-[18px] sm:p-6">
          <h3 class="text-[17px] font-semibold">{{ t('profile.linkedProfileSources') }}</h3>
          <p class="text-[13px] text-gray-500 dark:text-dark-400">
            {{ t('profile.linkedProfileSourcesDescription') }}
          </p>
          <p
            v-for="hint in sourceHints"
            :key="hint.key"
            class="flex items-start gap-2 text-sm text-gray-700 dark:text-gray-300"
          >
            <Icon name="link" size="sm" class="mt-0.5 shrink-0 text-primary-600 dark:text-primary-300" />
            {{ hint.text }}
          </p>
        </section>
      </div>
      <div data-testid="profile-side-column" class="min-w-0">
        <section data-testid="profile-auth-bindings-panel" class="card p-[18px] sm:p-6">
          <ProfileIdentityBindingsSection
            :user="user"
            :linuxdo-enabled="linuxdoEnabled"
            :dingtalk-enabled="dingtalkEnabled"
            :oidc-enabled="oidcEnabled"
            :oidc-provider-name="oidcProviderName"
            :wechat-enabled="wechatEnabled"
            :wechat-open-enabled="wechatOpenEnabled"
            :wechat-mp-enabled="wechatMpEnabled"
            embedded
            compact
          />
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { formatDateLocalInput } from '@/utils/format'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import ProfileAvatarCard from '@/components/user/profile/ProfileAvatarCard.vue'
import ProfileEditForm from '@/components/user/profile/ProfileEditForm.vue'
import ProfileIdentityBindingsSection from '@/components/user/profile/ProfileIdentityBindingsSection.vue'
import type { User, UserAuthBindingStatus, UserAuthProvider, UserProfileSourceContext } from '@/types'

const props = withDefaults(defineProps<{
  user: User | null
  showDetails?: boolean
  linuxdoEnabled?: boolean
  dingtalkEnabled?: boolean
  oidcEnabled?: boolean
  oidcProviderName?: string
  wechatEnabled?: boolean
  wechatOpenEnabled?: boolean
  wechatMpEnabled?: boolean
}>(), {
  showDetails: true,
  linuxdoEnabled: false,
  dingtalkEnabled: false,
  oidcEnabled: false,
  oidcProviderName: 'OIDC',
  wechatEnabled: false,
  wechatOpenEnabled: undefined,
  wechatMpEnabled: undefined,
})

const { t } = useI18n()

function normalizeBindingStatus(binding: boolean | UserAuthBindingStatus | undefined): boolean | null {
  if (typeof binding === 'boolean') {
    return binding
  }
  if (!binding) {
    return null
  }
  if (typeof binding.bound === 'boolean') {
    return binding.bound
  }
  return Boolean(binding.provider_subject || binding.issuer || binding.provider_key)
}

function isEmailBound(user: User | null | undefined): boolean {
  if (typeof user?.email_bound === 'boolean') {
    return user.email_bound
  }

  const nested = user?.auth_bindings?.email ?? user?.identity_bindings?.email
  const normalized = normalizeBindingStatus(nested)
  return normalized ?? false
}

const avatarUrl = computed(() => props.user?.avatar_url?.trim() || '')
const displayName = computed(() => props.user?.username?.trim() || props.user?.email?.trim() || t('profile.user'))
const primaryEmailDisplay = computed(() => {
  const email = props.user?.email?.trim() || ''
  if (!email) {
    return ''
  }
  if (email.endsWith('.invalid') && !isEmailBound(props.user)) {
    return ''
  }
  return email
})
const avatarInitial = computed(() => displayName.value.charAt(0).toUpperCase() || 'U')
const memberSinceLabel = computed(() => {
  const raw = props.user?.created_at?.trim()
  if (!raw) {
    return '-'
  }

  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) {
    return '-'
  }

  return formatDateLocalInput(date)
})

const providerLabels = computed<Record<UserAuthProvider, string>>(() => ({
  email: t('profile.authBindings.providers.email'),
  linuxdo: t('profile.authBindings.providers.linuxdo'),
  dingtalk: t('profile.authBindings.providers.dingtalk'),
  oidc: t('profile.authBindings.providers.oidc', { providerName: props.oidcProviderName }),
  wechat: t('profile.authBindings.providers.wechat'),
  github: 'GitHub',
  google: 'Google'
}))

function formatCurrency(value: number): string {
  return `$${value.toFixed(2)}`
}

function normalizeProvider(value: string): UserAuthProvider | null {
  const normalized = value.trim().toLowerCase()
  if (
    normalized === 'email' ||
    normalized === 'linuxdo' ||
    normalized === 'dingtalk' ||
    normalized === 'wechat' ||
    normalized === 'github' ||
    normalized === 'google'
  ) {
    return normalized
  }
  if (normalized === 'oidc' || normalized.startsWith('oidc:') || normalized.startsWith('oidc/')) {
    return 'oidc'
  }
  return null
}

function readObjectString(source: Record<string, unknown>, ...keys: string[]): string {
  for (const key of keys) {
    const value = source[key]
    if (typeof value === 'string' && value.trim()) {
      return value.trim()
    }
  }
  return ''
}

function resolveThirdPartySource(
  rawSource: string | UserProfileSourceContext | null | undefined
): { provider: UserAuthProvider; label: string } | null {
  if (!rawSource) {
    return null
  }

  if (typeof rawSource === 'string') {
    const provider = normalizeProvider(rawSource)
    if (!provider || provider === 'email') {
      return null
    }
    return {
      provider,
      label: providerLabels.value[provider]
    }
  }

  const sourceRecord = rawSource as Record<string, unknown>
  const provider = normalizeProvider(
    readObjectString(sourceRecord, 'provider', 'source', 'provider_type', 'auth_provider')
  )
  if (!provider || provider === 'email') {
    return null
  }

  const explicitLabel = readObjectString(
    sourceRecord,
    'provider_label',
    'label',
    'provider_name',
    'providerName'
  )

  return {
    provider,
    label: explicitLabel || providerLabels.value[provider]
  }
}

const sourceHints = computed(() => {
  const currentUser = props.user
  if (!currentUser) {
    return []
  }

  const hints: Array<{ key: string; text: string }> = []
  const avatarSource = resolveThirdPartySource(
    currentUser.profile_sources?.avatar ?? currentUser.avatar_source
  )
  const usernameSource = resolveThirdPartySource(
    currentUser.profile_sources?.username ??
      currentUser.profile_sources?.display_name ??
      currentUser.profile_sources?.nickname ??
      currentUser.display_name_source ??
      currentUser.username_source ??
      currentUser.nickname_source
  )

  if (avatarSource) {
    hints.push({
      key: 'avatar',
      text: t('profile.authBindings.source.avatar', { providerName: avatarSource.label })
    })
  }

  if (usernameSource) {
    hints.push({
      key: 'username',
      text: t('profile.authBindings.source.username', { providerName: usernameSource.label })
    })
  }

  return hints
})
</script>
