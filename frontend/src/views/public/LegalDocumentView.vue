<template>
  <div class="min-h-screen bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white">
    <PublicHeader :site-name="siteName" :site-logo="siteLogo" destination="/login" :action="t('home.login')" />
    <main class="mx-auto w-[calc(100%-32px)] max-w-[1088px] py-6 sm:w-[calc(100%-64px)] lg:py-14">
      <div v-if="loading" class="flex min-h-[320px] items-center justify-center">
        <div class="h-8 w-8 animate-spin rounded-full border-b-2 border-primary-600"></div>
      </div>

      <section
        v-else-if="loadError"
        class="rounded-lg border border-red-200 bg-red-50 p-6 text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-200"
      >
        <h1 class="text-lg font-semibold">{{ t('legal.loadFailed') }}</h1>
        <p class="mt-2 text-sm">{{ t('legal.retryLater') }}</p>
      </section>

      <section
        v-else-if="!currentDocument"
        class="rounded-lg border border-gray-200 bg-white p-6 dark:border-dark-700 dark:bg-dark-900"
      >
        <div class="flex items-start gap-3">
          <span class="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-800 dark:text-dark-300">
            <Icon name="document" size="sm" />
          </span>
          <div>
            <h1 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('legal.notFound') }}</h1>
            <p class="mt-2 text-sm leading-6 text-gray-600 dark:text-dark-300">
              {{ t('legal.notFoundDescription') }}
            </p>
          </div>
        </div>
      </section>

      <div v-else class="grid items-start gap-5 lg:grid-cols-[240px_minmax(0,1fr)] lg:gap-12">
        <nav :aria-label="t('entry.contents')" class="min-w-0 px-1 lg:sticky lg:top-12 lg:max-h-[calc(100vh-96px)] lg:overflow-auto lg:px-0">
          <div class="flex min-h-9 items-center gap-2.5 text-sm font-medium text-primary-700 dark:text-primary-300">
            <Icon :name="documentIcon" class="shrink-0" />
            {{ documentTypeLabel }}
          </div>
          <div v-if="sections.length" class="mt-3 flex gap-1 overflow-x-auto border-t border-gray-200 pt-3 lg:flex-col dark:border-dark-700">
            <button
              v-for="(section, index) in sections"
              :key="index"
              type="button"
              class="min-h-[38px] shrink-0 whitespace-nowrap pr-4 text-left text-sm text-gray-700 hover:underline lg:whitespace-normal lg:[overflow-wrap:anywhere] dark:text-dark-200"
              @click="goToSection(section)"
            >
              {{ section.textContent }}
            </button>
          </div>
        </nav>
        <article class="card min-w-0 p-5 sm:p-8 lg:p-11">
          <header class="mb-7 border-b border-gray-200 pb-6 dark:border-dark-700">
            <h1 class="text-[26px] font-bold leading-tight tracking-[-.02em] [overflow-wrap:anywhere] lg:text-[32px] lg:leading-[44px]">
              {{ currentDocument.title }}
            </h1>
            <p v-if="updatedAt" class="mt-3 text-sm text-gray-500 dark:text-dark-400">
              {{ t('legal.updatedAt', { date: updatedAt }) }}
            </p>
          </header>
          <div v-if="hasContent" ref="documentBody" class="legal-document-content" v-html="renderedHtml"></div>
          <p v-else class="py-14 text-center text-sm text-gray-500 dark:text-dark-400">{{ t('legal.empty') }}</p>
        </article>
      </div>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import PublicHeader from '@/components/public/PublicHeader.vue'
import { getLocale } from '@/i18n'
import { sanitizeUrl } from '@/utils/url'
import { useAppStore } from '@/stores/app'
import type { LoginAgreementDocument } from '@/types'
import zhAdminCompliance from '../../../../docs/legal/admin-compliance.zh.md?raw'
import enAdminCompliance from '../../../../docs/legal/admin-compliance.en.md?raw'

type LegalDocumentIcon = 'document' | 'shield' | 'globe' | 'cog'

const route = useRoute()
const { t } = useI18n()
const appStore = useAppStore()
const settings = computed(() => appStore.cachedPublicSettings)
const loading = ref(!settings.value)
const loadError = ref(false)

marked.setOptions({
  breaks: true,
  gfm: true,
})

const documentId = computed(() => String(route.params.documentId || ''))
const isAdminComplianceDocument = computed(() => documentId.value === 'admin-compliance')
const documents = computed(() => settings.value?.login_agreement_documents ?? [])
const siteName = computed(() => settings.value?.site_name || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(settings.value?.site_logo || '', {
  allowRelative: true,
  allowDataUrl: true,
}))
const updatedAt = computed(() =>
  isAdminComplianceDocument.value ? '' : settings.value?.login_agreement_updated_at || ''
)
const documentTypeLabel = computed(() =>
  isAdminComplianceDocument.value ? t('legal.adminCompliance') : t('legal.loginAgreement')
)

const currentDocument = computed<LoginAgreementDocument | null>(() => {
  if (isAdminComplianceDocument.value) {
    return {
      id: 'admin-compliance',
      title: t('adminCompliance.title'),
      content_md: getLocale() === 'zh' ? zhAdminCompliance : enAdminCompliance
    }
  }
  const id = documentId.value
  if (!id) {
    return null
  }
  return documents.value.find((doc) => doc.id === id) ?? null
})

const hasContent = computed(() => Boolean(currentDocument.value?.content_md?.trim()))

const renderedHtml = computed(() => {
  const content = currentDocument.value?.content_md?.trim() || ''
  if (!content) {
    return ''
  }
  const html = marked.parse(content) as string
  return DOMPurify.sanitize(html)
})

const documentBody = ref<HTMLElement>()
const sections = shallowRef<HTMLElement[]>([])

// Build navigation from the sanitized document, preserving author-defined fragments.
watch([documentBody, renderedHtml], () => {
  sections.value = Array.from(documentBody.value?.querySelectorAll<HTMLElement>('h2') ?? [])
    .filter((heading) => heading.textContent?.trim())
}, { flush: 'post' })

function goToSection(heading: HTMLElement) {
  heading.tabIndex = -1
  heading.focus({ preventScroll: true })
  heading.scrollIntoView({ block: 'start' })
}

const documentIcon = computed<LegalDocumentIcon>(() => {
  if (isAdminComplianceDocument.value) return 'shield'
  const title = currentDocument.value?.title || ''
  if (title.includes('政策') || title.includes('隐私')) {
    return 'shield'
  }
  if (title.includes('国家') || title.includes('地区')) {
    return 'globe'
  }
  if (title.includes('特定')) {
    return 'cog'
  }
  return 'document'
})

onMounted(async () => {
  loadError.value = false
  const loadedSettings = await appStore.fetchPublicSettings()
  if (!loadedSettings) {
    loadError.value = true
  }
  loading.value = false
})
</script>

<style scoped>
.legal-document-content {
  font-size: 15px;
  line-height: 29px;
  overflow-wrap: anywhere;
  color: inherit;
}

.legal-document-content :deep(h1) {
  @apply mb-3.5 mt-8 text-2xl font-bold leading-9 first:mt-0;
}

.legal-document-content :deep(h2) {
  @apply mb-4 mt-7 scroll-mt-8 text-xl font-semibold leading-[30px];
}

.legal-document-content :deep(h3) {
  @apply mb-2 mt-6 text-lg font-semibold;
}

.legal-document-content :deep(h4) {
  @apply mb-2 mt-5 text-lg font-semibold;
}

.legal-document-content :deep(p) {
  @apply mb-4 text-gray-700 dark:text-dark-200;
}

.legal-document-content :deep(a) {
  @apply text-primary-600 underline underline-offset-4 hover:text-primary-700 dark:text-primary-300 dark:hover:text-primary-200;
}

.legal-document-content :deep(ul) {
  @apply mb-4 list-disc pl-6;
}

.legal-document-content :deep(ol) {
  @apply mb-4 list-decimal pl-6;
}

.legal-document-content :deep(li) {
  @apply mb-1 text-gray-700 dark:text-dark-200;
}

.legal-document-content :deep(blockquote) {
  @apply my-5 border-l-4 border-gray-300 pl-4 text-gray-600 dark:border-dark-600 dark:text-dark-300;
}

.legal-document-content :deep(code) {
  @apply rounded bg-gray-100 px-1.5 py-0.5 font-mono text-sm dark:bg-dark-800;
}

.legal-document-content :deep(pre) {
  @apply my-5 overflow-x-auto rounded-lg bg-gray-950 p-4 text-gray-100;
}

.legal-document-content :deep(pre code) {
  @apply bg-transparent p-0 text-inherit;
}

.legal-document-content :deep(table) {
  @apply my-5 block w-full overflow-x-auto border-collapse;
}

.legal-document-content :deep(th) {
  @apply border border-gray-300 bg-gray-50 px-3 py-2 text-left font-semibold dark:border-dark-600 dark:bg-dark-800;
}

.legal-document-content :deep(td) {
  @apply border border-gray-300 px-3 py-2 dark:border-dark-600;
}

.legal-document-content :deep(img) {
  @apply my-5 h-auto max-w-full rounded-lg;
}

.legal-document-content :deep(hr) {
  @apply my-7 border-gray-200 dark:border-dark-700;
}
</style>
