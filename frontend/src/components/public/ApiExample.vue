<template>
  <section class="terminal-container flex min-w-0 scroll-mt-5 flex-col overflow-hidden rounded-[20px] bg-white text-gray-900 shadow-card dark:bg-dark-800 dark:text-white">
    <header class="flex min-h-[76px] flex-col justify-center gap-1 px-4 pt-2 sm:min-h-[88px] sm:px-6">
      <h2 class="text-[17px] font-bold leading-6 sm:text-xl sm:leading-7">{{ t('entry.quickstart') }}</h2>
      <p class="text-xs leading-[22px] text-gray-500 sm:text-sm dark:text-dark-300">{{ t('home.providers.description') }}</p>
    </header>
    <div class="flex items-center justify-between border-b border-gray-200 dark:border-dark-700 px-4 sm:px-6">
      <div role="tablist" :aria-label="t('entry.language')" class="flex h-[45px] items-stretch gap-5 sm:h-[51px] sm:gap-6">
        <button
          v-for="(tab, index) in languages"
          :id="'example-' + index"
          :key="tab"
          role="tab"
          type="button"
          aria-controls="example-code"
          :aria-selected="tab === language"
          :tabindex="tab === language ? 0 : -1"
          class="border-b-2 text-sm font-medium transition-colors"
          :class="tab === language ? 'border-primary-600 text-primary-700 dark:border-primary-300 dark:text-primary-300' : 'border-transparent text-gray-600 hover:text-gray-900 dark:text-dark-200 dark:hover:text-white'"
          @click="language = tab"
          @keydown.right.prevent="select(index + 1)"
          @keydown.left.prevent="select(index - 1)"
          @keydown.home.prevent="select(0)"
          @keydown.end.prevent="select(languages.length - 1)"
        >
          {{ tab }}
        </button>
      </div>
      <button
        type="button"
        class="-mr-2 inline-flex h-10 w-10 items-center justify-center rounded-lg text-gray-700 hover:bg-gray-100 hover:text-gray-900 dark:text-dark-200 dark:hover:bg-dark-700 dark:hover:text-white"
        :title="t('common.copy')"
        :aria-label="t('common.copy')"
        @click="copyToClipboard(example.join('\n'))"
      >
        <Icon :name="copied ? 'check' : 'copy'" size="sm" />
      </button>
    </div>
    <pre
      id="example-code"
      role="tabpanel"
      tabindex="0"
      :aria-labelledby="'example-' + languages.indexOf(language)"
      class="min-h-[180px] flex-1 overflow-x-auto px-4 py-[13px] font-mono text-[11.5px] leading-[22px] sm:min-h-[211px] sm:px-6 sm:py-[14px] sm:text-sm sm:leading-[26px]"
    ><code><span
      v-for="(line, index) in example"
      :key="index"
      class="block min-w-max"
      :class="{ 'text-[#1856a6] dark:text-primary-300': index > 0 && line.includes('&quot;') }"
    ><span class="mr-3 hidden w-[18px] select-none text-xs text-gray-500 sm:inline-block dark:text-dark-300" aria-hidden="true">{{ index + 1 }}</span>{{ line }}</span></code></pre>
    <div class="flex min-h-[46px] items-center gap-3 border-t border-gray-200 dark:border-dark-700 px-4 font-mono text-[13px] text-gray-700 dark:text-dark-200 sm:min-h-[53px] sm:px-6">
      <span class="text-xs font-medium text-primary-700 dark:text-primary-300">POST</span>
      /v1/responses
      <button
        type="button"
        class="ml-auto inline-flex items-center gap-1.5 rounded px-1 py-2 text-xs hover:text-black dark:hover:text-white"
        :title="baseUrl"
        :aria-label="'SUB2API_URL ' + t('entry.copyBase')"
        @click="copyBase(baseUrl, t('entry.baseCopied'))"
      >
        SUB2API_URL <Icon :name="copiedBase ? 'check' : 'copy'" size="xs" />
      </button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'

defineProps<{ baseUrl: string }>()
const { t } = useI18n()
const { copied, copyToClipboard } = useClipboard()
const { copied: copiedBase, copyToClipboard: copyBase } = useClipboard()
const languages = ['cURL', 'Python', 'Node.js'] as const
const language = ref<(typeof languages)[number]>('cURL')
const snippets = {
  cURL: [
    'curl "$SUB2API_URL/v1/responses" \\',
    '  -H "Authorization: Bearer $SUB2API_KEY" \\',
    '  -H "Content-Type: application/json" \\',
    "  -d '{",
    '    "model": "gpt-5.4",',
    '    "input": "Hello"',
    "  }'"
  ],
  Python: [
    'import os',
    'from openai import OpenAI',
    'api = OpenAI(',
    '    base_url=os.environ["SUB2API_URL"] + "/v1",',
    '    api_key=os.environ["SUB2API_KEY"])',
    'reply = api.responses.create(model="gpt-5.4", input="Hello")',
    'print(reply.output_text)'
  ],
  'Node.js': [
    'import OpenAI from "openai"',
    'const api = new OpenAI({',
    '  baseURL: process.env.SUB2API_URL + "/v1",',
    '  apiKey: process.env.SUB2API_KEY',
    '})',
    'const reply = await api.responses.create({ model: "gpt-5.4", input: "Hello" })',
    'console.log(reply.output_text)'
  ]
}
const example = computed(() => snippets[language.value])

function select(index: number) {
  const next = (index + languages.length) % languages.length
  language.value = languages[next]
  document.getElementById('example-' + next)?.focus()
}
</script>
