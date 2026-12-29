<template>
  <div>
    <h2 class="text-base font-semibold">{{ t('auth.oauthFlow.chooseHowToContinue') }}</h2>
    <p class="mb-5 mt-1.5 text-sm leading-[22px] text-gray-500 dark:text-dark-300">
      {{ email ? t('auth.oauthFlow.suggestedEmail', { email }) : t('auth.oauthFlow.chooseAccountActionHint') }}
    </p>
    <div class="grid gap-3">
      <button
        v-for="option in choices"
        :key="option.key"
        type="button"
        class="btn btn-secondary !min-h-[60px] !justify-start !gap-3 !px-4"
        :data-testid="prefix + '-choice-' + option.key"
        :disabled="disabled"
        @click="option.key === 'bind-existing' ? emit('bind') : emit('create')"
      >
        <Icon :name="option.icon" class="text-primary-600 dark:text-primary-300" />
        {{ t(option.label) }}
        <Icon name="chevronRight" class="ml-auto" size="sm" />
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

defineProps<{ disabled: boolean; email?: string; prefix: string }>()
const emit = defineEmits<{ bind: []; create: [] }>()
const { t } = useI18n()
const choices = [
  { key: 'bind-existing', icon: 'link', label: 'auth.oauthFlow.bindExistingAccount' },
  { key: 'create-account', icon: 'userPlus', label: 'auth.oauthFlow.createNewAccount' }
] as const
</script>
