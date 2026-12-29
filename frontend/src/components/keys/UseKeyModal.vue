<template>
  <BaseDialog :show="show" :title="t('keys.useKeyModal.title')" width="wide" @close="emit('close')">
    <div v-if="!groupBound" class="space-y-2">
      <h4 class="font-medium">{{ t('keys.useKeyModal.noGroupTitle') }}</h4>
      <p class="text-sm text-gray-500">{{ t('keys.useKeyModal.noGroupDescription') }}</p>
    </div>
    <div v-else class="space-y-5">
      <p class="text-sm leading-relaxed text-gray-600 dark:text-gray-300">{{ t('siwc.sdkHint') }}</p>
      <div v-for="field in config" :key="field.name" class="space-y-1.5">
        <label class="input-label" :for="field.name">{{ field.name }}</label>
        <div class="flex items-center gap-2">
          <input
            :id="field.name"
            readonly
            class="input font-mono text-sm"
            :value="field.masked ? maskApiKey(field.value) : field.value"
          />
          <button
            class="btn btn-secondary"
            :aria-label="t('common.copy') + ' ' + field.name"
            @click="copyToClipboard(field.value)"
          >
            <Icon name="copy" size="sm" />
          </button>
        </div>
      </div>
      <div class="space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="tabs !w-auto max-w-full">
            <button
              v-for="tab in tabs"
              :key="tab"
              type="button"
              class="tab"
              :class="{ 'tab-active': tab === active }"
              :aria-pressed="tab === active"
              @click="active = tab"
            >
              {{ tab }}
            </button>
          </div>
          <button class="btn btn-secondary btn-sm" type="button" :aria-label="t('common.copy')" @click="copyToClipboard(example)">
            <Icon name="copy" size="sm" />
            <span class="hidden sm:inline">{{ t('common.copy') }}</span>
          </button>
        </div>
        <pre
          tabindex="0"
          class="max-h-[45vh] overflow-auto whitespace-pre-wrap rounded-[10px] border bg-gray-50 p-4 text-[13px] leading-6 text-gray-900 dark:bg-dark-950 dark:text-dark-100 [overflow-wrap:anywhere] sm:whitespace-pre"
        ><code>{{ example }}</code></pre>
      </div>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'
import { maskApiKey } from '@/utils/maskApiKey'

const props = defineProps<{ show: boolean; apiKey: string; baseUrl: string; groupBound: boolean }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const config = computed(() => {
  const root = props.baseUrl.trim().replace(/\/+$/, '')
  return [
    { name: 'OPENAI_BASE_URL', value: root.endsWith('/v1') ? root : root + '/v1' },
    { name: 'OPENAI_API_KEY', value: props.apiKey, masked: true }
  ]
})
const tabs = ['cURL', 'SSE', 'Python', 'Node.js'] as const
const active = ref<(typeof tabs)[number]>('cURL')
const example = computed(() => {
  if (active.value === 'SSE')
    return String.raw`curl -N "$OPENAI_BASE_URL/responses" \
  -H "Authorization: Bearer $OPENAI_API_KEY" \
  -H "Accept: text/event-stream" \
  -H "Content-Type: application/json" \
  -d '{"model":"<model-id>","input":"Hello!","stream":true}'

curl -N "$OPENAI_BASE_URL/chat/completions" \
  -H "Authorization: Bearer $OPENAI_API_KEY" \
  -H "Accept: text/event-stream" \
  -H "Content-Type: application/json" \
  -d '{"model":"<model-id>","messages":[{"role":"user","content":"Hello!"}],"stream":true}'`
  if (active.value === 'Python')
    return `from openai import OpenAI

client = OpenAI()
print([model.id for model in client.models.list()])
response = client.responses.create(model="<model-id>", input="Hello!")
print(response.output_text)`
  if (active.value === 'Node.js')
    return `import OpenAI from "openai";

const client = new OpenAI();
const models = await client.models.list();
console.log(models.data.map(model => model.id));
const response = await client.responses.create({
  model: "<model-id>", input: "Hello!"
});
console.log(response.output_text);`
  return String.raw`curl "$OPENAI_BASE_URL/models" \
  -H "Authorization: Bearer $OPENAI_API_KEY"

curl "$OPENAI_BASE_URL/responses" \
  -H "Authorization: Bearer $OPENAI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"<model-id>","input":"Hello!"}'

curl "$OPENAI_BASE_URL/chat/completions" \
  -H "Authorization: Bearer $OPENAI_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"<model-id>","messages":[{"role":"user","content":"Hello!"}]}'`
})
</script>
