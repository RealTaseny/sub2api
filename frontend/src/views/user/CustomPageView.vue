<template>
  <AppLayout>
    <div class="custom-page-layout">
      <div class="card relative flex-1 min-h-0 overflow-hidden">
        <div v-if="loading" class="flex h-full items-center justify-center py-12">
          <div
            class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"
          ></div>
        </div>

        <div
          v-else-if="!menuItem"
          class="flex h-full items-center justify-center p-10 text-center"
        >
          <div class="max-w-md">
            <div
              class="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-full bg-gray-100 dark:bg-dark-700"
            >
              <Icon name="link" size="lg" class="text-gray-400" />
            </div>
            <h3 class="text-lg font-semibold text-gray-900 dark:text-white">
              {{ t('customPage.notFoundTitle') }}
            </h3>
            <p class="mt-2 text-sm text-gray-500 dark:text-dark-400">
              {{ t('customPage.notFoundDesc') }}
            </p>
          </div>
        </div>

        <!-- Markdown mode with TOC -->
        <div v-else-if="isMarkdownMode" class="relative flex h-full min-w-0 overflow-hidden" @keydown.esc="hideContents">
          <button
            v-if="tocItems.length && tocVisible"
            type="button"
            class="absolute inset-0 z-10 bg-gray-900/15 md:hidden"
            tabindex="-1"
            :aria-label="t('common.close')"
            @click="hideContents"
          ></button>
          <!-- TOC Sidebar -->
          <aside
            v-show="tocVisible && tocItems.length"
            id="doc-contents"
            class="toc-sidebar"
            :aria-label="t('customPage.tableOfContents')"
          >
            <div class="toc-header">
              <span class="toc-title">{{ t('customPage.tableOfContents') }}</span>
              <button ref="closeButton" type="button" class="toc-close-btn" :aria-label="t('common.close')" @click="hideContents">
                <svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 18l-6-6 6-6"/></svg>
              </button>
            </div>
            <nav class="toc-nav">
              <a
                v-for="item in tocItems"
                :key="item.id"
                :href="'#' + item.id"
                class="toc-item"
                :class="[
                  `toc-level-${item.level}`,
                  { 'toc-active': activeHeadingId === item.id }
                ]"
                :title="item.text"
                :aria-current="activeHeadingId === item.id ? 'location' : undefined"
                @click.prevent="scrollToHeading(item.id)"
              >
                {{ item.text }}
              </a>
            </nav>
          </aside>

          <!-- TOC Toggle Button (when collapsed) -->
          <button
            v-show="!tocVisible && tocItems.length > 0"
            ref="contentsButton"
            type="button"
            class="toc-toggle-btn"
            aria-controls="doc-contents"
            @click="showContents"
          >
            <svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h18M3 6h18M3 18h18"/></svg>
            <span class="ml-1 text-xs">{{ t('customPage.tableOfContents') }}</span>
          </button>

          <!-- Content -->
          <div
            ref="markdownContainer"
            class="markdown-page-content h-full min-w-0 flex-1 overflow-auto p-5 md:px-10 md:py-[38px] xl:px-[58px]"
            :class="{ '!pt-16': !tocVisible && tocItems.length }"
            :inert="tocVisible && tocItems.length > 0 && narrow"
            tabindex="0"
            role="region"
            :aria-label="menuItem.label || t('customPage.title')"
            v-html="renderedHtml"
            @scroll="onContentScroll"
          ></div>
        </div>

        <!-- URL not configured -->
        <div v-else-if="!isValidUrl" class="flex h-full items-center justify-center p-10 text-center">
          <div class="max-w-md">
            <div
              class="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-full bg-gray-100 dark:bg-dark-700"
            >
              <Icon name="link" size="lg" class="text-gray-400" />
            </div>
            <h3 class="text-lg font-semibold text-gray-900 dark:text-white">
              {{ t('customPage.notConfiguredTitle') }}
            </h3>
            <p class="mt-2 text-sm text-gray-500 dark:text-dark-400">
              {{ t('customPage.notConfiguredDesc') }}
            </p>
          </div>
        </div>

        <!-- Iframe embed mode -->
        <div v-else ref="embedShell" class="custom-embed-shell">
          <a
            v-if="!menuItem?.hide_open_button"
            ref="openButton"
            :href="embeddedUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="btn btn-secondary btn-sm custom-open-fab"
            :style="openButtonPosition ? { left: `${openButtonPosition.x}px`, top: `${openButtonPosition.y}px`, right: 'auto' } : undefined"
            @pointerdown="startButtonDrag"
            @pointermove="moveButtonDrag"
            @pointerup="endButtonDrag"
            @pointercancel="endButtonDrag"
            @lostpointercapture="endButtonDrag"
            @dragstart.prevent
            @click="handleOpenButtonClick"
          >
            <Icon name="externalLink" size="sm" class="mr-1.5" :stroke-width="2" />
            {{ t('customPage.openInNewTab') }}
          </a>
          <iframe
            :src="embeddedUrl"
            :title="menuItem.label || t('customPage.title')"
            class="custom-embed-frame"
            allowfullscreen
          ></iframe>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useResizeObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { buildApiUrl } from '@/api/client'
import { buildEmbeddedUrl, detectTheme } from '@/utils/embedded-url'
import { marked } from 'marked'
import DOMPurify from 'dompurify'

interface TocItem {
  id: string
  text: string
  level: number
}

const { t, locale } = useI18n()
const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()
const adminSettingsStore = useAdminSettingsStore()

const loading = ref(false)
const pageTheme = ref<'light' | 'dark'>('light')
const renderedHtml = ref('')
const markdownContainer = ref<HTMLElement | null>(null)
const tocItems = ref<TocItem[]>([])
const narrow = ref(typeof window !== 'undefined' && window.innerWidth < 768)
const tocVisible = ref(!narrow.value)
const closeButton = ref<HTMLButtonElement | null>(null)
const contentsButton = ref<HTMLButtonElement | null>(null)

function updateDocumentLayout() {
  const next = window.innerWidth < 768
  if (narrow.value === next) return
  narrow.value = next
  tocVisible.value = !next
}

function hideContents() {
  if (!tocVisible.value) return
  tocVisible.value = false
  nextTick(() => contentsButton.value?.focus())
}

function showContents() {
  tocVisible.value = true
  nextTick(() => closeButton.value?.focus())
}

const activeHeadingId = ref('')
let themeObserver: MutationObserver | null = null
let markdownRequestVersion = 0

const embedShell = ref<HTMLElement | null>(null)
const openButton = ref<HTMLAnchorElement | null>(null)
const openButtonPosition = ref<{ x: number; y: number } | null>(null)
let buttonDrag: { pointerId: number; startX: number; startY: number; x: number; y: number } | null = null
let suppressButtonClick = false

function setOpenButtonPosition(x: number, y: number) {
  const shell = embedShell.value
  const button = openButton.value
  if (!shell || !button) return
  openButtonPosition.value = {
    x: Math.max(0, Math.min(x, shell.clientWidth - button.offsetWidth)),
    y: Math.max(0, Math.min(y, shell.clientHeight - button.offsetHeight)),
  }
}

function startButtonDrag(event: PointerEvent) {
  if (event.button !== 0 || !event.isPrimary || !openButton.value) return
  const button = openButton.value
  suppressButtonClick = false
  buttonDrag = {
    pointerId: event.pointerId, startX: event.clientX, startY: event.clientY,
    x: button.offsetLeft, y: button.offsetTop,
  }
  // Capture keeps receiving moves when the pointer crosses the embedded iframe.
  button.setPointerCapture(event.pointerId)
}

function moveButtonDrag(event: PointerEvent) {
  if (!buttonDrag || event.pointerId !== buttonDrag.pointerId) return
  const dx = event.clientX - buttonDrag.startX
  const dy = event.clientY - buttonDrag.startY
  if (!suppressButtonClick && Math.hypot(dx, dy) < 4) return
  suppressButtonClick = true
  setOpenButtonPosition(buttonDrag.x + dx, buttonDrag.y + dy)
  event.preventDefault()
}

function endButtonDrag(event: PointerEvent) {
  if (!buttonDrag || event.pointerId !== buttonDrag.pointerId) return
  buttonDrag = null
  if (openButton.value?.hasPointerCapture(event.pointerId)) {
    openButton.value.releasePointerCapture(event.pointerId)
  }
}

function handleOpenButtonClick(event: MouseEvent) {
  if (suppressButtonClick && event.detail !== 0) event.preventDefault()
  suppressButtonClick = false
}

useResizeObserver([embedShell, openButton], () => {
  if (openButtonPosition.value) {
    setOpenButtonPosition(openButtonPosition.value.x, openButtonPosition.value.y)
  }
})

const menuItemId = computed(() => route.params.id as string)

const menuItem = computed(() => {
  const id = menuItemId.value
  const publicItems = appStore.cachedPublicSettings?.custom_menu_items ?? []
  const found = publicItems.find((item) => item.id === id) ?? null
  if (found) return found
  if (authStore.isAdmin) {
    return adminSettingsStore.customMenuItems.find((item) => item.id === id) ?? null
  }
  return null
})

const markdownSlug = computed(() => {
  const item = menuItem.value
  if (!item) return ''
  if (item.page_slug) return item.page_slug
  if (item.url?.startsWith('md:')) return item.url.slice(3)
  return ''
})

const isMarkdownMode = computed(() => !!markdownSlug.value)

const embeddedUrl = computed(() => {
  if (!menuItem.value || isMarkdownMode.value) return ''
  return buildEmbeddedUrl(
    menuItem.value.url,
    authStore.user?.id,
    authStore.token,
    pageTheme.value,
    locale.value,
  )
})

const isValidUrl = computed(() => {
  if (isMarkdownMode.value) return false
  const url = embeddedUrl.value
  return url.startsWith('http://') || url.startsWith('https://')
})

function generateHeadingId(text: string, index: number): string {
  const base = text
    .toLowerCase()
    .replace(/[^\w一-鿿]+/g, '-')
    .replace(/^-+|-+$/g, '')
  return base ? `${base}-${index}` : `heading-${index}`
}

function isRelativeMarkdownAsset(src: string): boolean {
  const trimmed = src.trim()
  if (!trimmed || /^[a-z][a-z0-9+.-]*:/i.test(trimmed) || trimmed.startsWith('//') || trimmed.startsWith('/')) {
    return false
  }
  const [pathPart] = trimmed.split(/([?#].*)/, 2)
  return pathPart
    .split('/')
    .filter((part) => part && part !== '.')
    .every((part) => part !== '..' && !part.includes('\\'))
}

function buildPageImageUrl(slug: string, src: string): string {
  const trimmed = src.trim()
  const [pathPart, suffix = ''] = trimmed.split(/([?#].*)/, 2)
  const encodedPath = pathPart
    .split('/')
    .filter((part) => part && part !== '.')
    .map((part) => encodeURIComponent(part))
    .join('/')
  return buildApiUrl(`/pages/${encodeURIComponent(slug)}/images/${encodedPath}${suffix}`)
}

async function fetchAndRenderMarkdown(slug: string) {
  const version = ++markdownRequestVersion
  loading.value = true
  tocItems.value = []
  activeHeadingId.value = ''
  try {
    const resp = await fetch(buildApiUrl(`/pages/${encodeURIComponent(slug)}`), {
      headers: authStore.token ? { Authorization: `Bearer ${authStore.token}` } : {},
    })
    if (version !== markdownRequestVersion) return
    if (!resp.ok) {
      renderedHtml.value = `<p class="text-red-500">${t('common.pageNotFound')}</p>`
      return
    }
    let raw = await resp.text()
    if (version !== markdownRequestVersion) return

    raw = raw.replace(
      /!\[([^\]]*)\]\(([^)]+)\)/g,
      (match, alt, src) => isRelativeMarkdownAsset(src) ? `![${alt}](${buildPageImageUrl(slug, src)})` : match
    )

    const html = marked.parse(raw) as string
    const sanitized = DOMPurify.sanitize(html, {
      ADD_TAGS: ['iframe'],
      ADD_ATTR: ['allowfullscreen', 'frameborder', 'src'],
    })

    // Inject IDs into headings and build TOC
    const toc: TocItem[] = []
    let headingIndex = 0
    const withIds = sanitized.replace(
      /<(h[1-4])[^>]*>(.*?)<\/h[1-4]>/gi,
      (_, tag: string, content: string) => {
        const level = parseInt(tag[1])
        const text = content.replace(/<[^>]+>/g, '').trim()
        const id = generateHeadingId(text, headingIndex++)
        toc.push({ id, text, level })
        return `<${tag} id="${id}">${content}</${tag}>`
      }
    )

    renderedHtml.value = withIds
    tocItems.value = toc
    activeHeadingId.value = toc[0]?.id || ''
  } catch {
    if (version === markdownRequestVersion) {
      renderedHtml.value = '<p class="text-red-500">Failed to load page</p>'
    }
  } finally {
    if (version === markdownRequestVersion) {
      loading.value = false
      await nextTick()
      await nextTick()
      if (version === markdownRequestVersion) injectCopyButtons()
    }
  }
}

function scrollToHeading(id: string) {
  const container = markdownContainer.value
  if (!container) return
  const el = container.querySelector(`#${CSS.escape(id)}`)
  if (el) {
    const top = el.getBoundingClientRect().top - container.getBoundingClientRect().top + container.scrollTop
    container.scrollTo({
      top: Math.max(0, top - (narrow.value ? 64 : 24)),
      behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth'
    })
    activeHeadingId.value = id
    if (narrow.value) {
      tocVisible.value = false
      nextTick(() => container.focus({ preventScroll: true }))
    }
  }
}

let scrollRafId = 0
function onContentScroll() {
  if (scrollRafId) return
  scrollRafId = requestAnimationFrame(() => {
    scrollRafId = 0
    const container = markdownContainer.value
    if (!container || tocItems.value.length === 0) return

    const containerRect = container.getBoundingClientRect()
    let current = ''

    for (const item of tocItems.value) {
      const el = container.querySelector(`#${CSS.escape(item.id)}`) as HTMLElement | null
      if (el) {
        const elRect = el.getBoundingClientRect()
        if (elRect.top - containerRect.top <= 100) {
          current = item.id
        }
      }
    }
    activeHeadingId.value = current
  })
}

function injectCopyButtons() {
  const container = markdownContainer.value
  if (!container) return

  container.querySelectorAll('pre').forEach((pre) => {
    if (pre.querySelector('.copy-btn')) return
    const codeElement = pre.querySelector('code')
    if (codeElement) codeElement.tabIndex = 0
    const code = codeElement?.textContent ?? pre.textContent ?? ''
    const language = codeElement?.className.match(/(?:^|\s)language-([\w-]+)/)?.[1]
    if (language) {
      const label = document.createElement('span')
      label.className = 'language-name'
      label.textContent = language
      pre.prepend(label)
    }
    const btn = document.createElement('button')
    btn.type = 'button'
    btn.className = 'copy-btn'
    btn.textContent = t('customPage.copyCode')
    btn.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(code)
        btn.textContent = t('customPage.copiedCode')
        setTimeout(() => { btn.textContent = t('customPage.copyCode') }, 2000)
      } catch {
        btn.textContent = t('customPage.copyCodeFailed')
        setTimeout(() => { btn.textContent = t('customPage.copyCode') }, 2000)
      }
    })
    pre.style.position = 'relative'
    pre.appendChild(btn)
  })
}

watch(markdownSlug, (slug) => {
  if (slug) {
    fetchAndRenderMarkdown(slug)
  } else {
    markdownRequestVersion++
    loading.value = false
    renderedHtml.value = ''
    tocItems.value = []
  }
}, { immediate: true })

onMounted(async () => {
  pageTheme.value = detectTheme()
  window.addEventListener('resize', updateDocumentLayout)

  if (typeof document !== 'undefined') {
    themeObserver = new MutationObserver(() => {
      pageTheme.value = detectTheme()
    })
    themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['class'],
    })
  }

  if (appStore.publicSettingsLoaded) return
  loading.value = true
  try {
    await appStore.fetchPublicSettings()
  } finally {
    loading.value = false
  }
})

onUnmounted(() => {
  window.removeEventListener('resize', updateDocumentLayout)
  if (scrollRafId) cancelAnimationFrame(scrollRafId)
  markdownRequestVersion++
  if (themeObserver) {
    themeObserver.disconnect()
    themeObserver = null
  }
})
</script>

<style scoped>
.custom-page-layout {
  @apply flex min-h-[360px] flex-col;
  height: calc(100dvh - 212px);
}

@media (max-width: 1023px) {
  .custom-page-layout {
    height: calc(100dvh - 166px);
  }
}

.toc-sidebar {
  @apply flex h-full w-[228px] shrink-0 flex-col overflow-hidden border-r bg-gray-50 p-4 dark:bg-dark-900;
}

@media (max-width: 767px) {
  .toc-sidebar {
    @apply absolute inset-y-0 left-0 z-20 max-w-[82%] shadow-xl;
  }
}

.toc-header {
  @apply mb-3 flex items-center justify-between;
}

.toc-title {
  @apply text-sm font-semibold;
}

.toc-close-btn {
  @apply rounded-lg p-2 text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-white;
}

.toc-nav {
  @apply flex-1 space-y-1 overflow-y-auto;
}

.toc-item {
  @apply block truncate rounded-lg px-3 py-2 text-sm text-gray-600 transition-colors hover:bg-white hover:text-gray-900 dark:text-dark-300 dark:hover:bg-dark-800 dark:hover:text-white;
}

.toc-item.toc-active {
  @apply bg-white font-semibold text-primary-700 dark:bg-dark-700 dark:text-primary-300;
}

.toc-level-2 { padding-left: 26px; }
.toc-level-3 { padding-left: 40px; }
.toc-level-4 { padding-left: 54px; }

.toc-toggle-btn {
  @apply absolute left-3 top-3 z-10 flex items-center rounded-lg border bg-white px-3 py-2 text-sm text-gray-600 transition-colors hover:text-gray-900 dark:bg-dark-700 dark:text-dark-300 dark:hover:text-white;
}

.custom-embed-shell {
  @apply relative h-full w-full overflow-hidden bg-gray-50 dark:bg-dark-900;
}

.custom-open-fab {
  @apply absolute right-3 top-3 z-10 w-max max-w-full touch-none select-none transition-colors;
  @apply shadow-sm backdrop-blur supports-[backdrop-filter]:bg-white/80 dark:supports-[backdrop-filter]:bg-dark-800/80;
}

.custom-embed-frame {
  display: block;
  margin: 0;
  width: 100%;
  height: 100%;
  border: 0;
  border-radius: 0;
  box-shadow: none;
  background: transparent;
}
</style>

<style>
.markdown-page-content {
  @apply text-[15px] leading-7 text-gray-700 dark:text-gray-300;
  overflow-wrap: anywhere;
}

.markdown-page-content :is(h1, h2, h3, h4) {
  @apply mb-4 mt-7 font-semibold text-gray-900 first:mt-0 dark:text-white;
}

.markdown-page-content h1 { @apply text-3xl; }
.markdown-page-content h2 { @apply text-[21px]; }
.markdown-page-content h3 { @apply text-lg; }
.markdown-page-content h4 { @apply text-base; }
.markdown-page-content p { @apply mb-4; }
.markdown-page-content ul { @apply mb-4 list-disc pl-6; }
.markdown-page-content ol { @apply mb-4 list-decimal pl-6; }
.markdown-page-content li { @apply mb-1; }
.markdown-page-content a { @apply font-medium text-primary-700 underline dark:text-primary-300; }
.markdown-page-content blockquote { @apply my-4 border-l-2 pl-4 text-gray-600 dark:text-dark-300; }
.markdown-page-content img { @apply my-4 h-auto max-w-full rounded-lg; }
.markdown-page-content table { @apply my-4 w-full border-collapse; }
.markdown-page-content th { @apply border bg-gray-50 px-3 py-2 text-left font-semibold dark:bg-dark-700; }
.markdown-page-content td { @apply border px-3 py-2; }
.markdown-page-content code { @apply rounded bg-gray-100 px-1.5 py-0.5 font-mono text-sm dark:bg-dark-700; }
.markdown-page-content pre { @apply relative my-5 rounded-[14px] border bg-white px-[18px] pb-[18px] pt-12 shadow-sm dark:bg-dark-900; }
.markdown-page-content pre code { @apply block overflow-x-auto bg-transparent p-0 text-inherit; }
.markdown-page-content hr { @apply my-6; }
.markdown-page-content .language-name { @apply absolute left-[18px] top-3 text-[13px] text-gray-500 dark:text-dark-400; }
.markdown-page-content .copy-btn {
  @apply absolute right-2.5 top-2.5 rounded-lg px-2.5 py-1.5 font-sans text-xs text-primary-700 transition-colors hover:bg-primary-50 hover:text-primary-800 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-white;
}
</style>
