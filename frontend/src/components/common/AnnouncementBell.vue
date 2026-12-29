<template>
  <button
    type="button"
    class="btn-icon btn-ghost relative"
    :aria-label="unreadCount ? t('announcements.newCount', { count: unreadCount }) : t('announcements.title')"
    :title="t('announcements.title')"
    @click="openModal"
  >
    <Icon name="bell" />
    <span v-if="unreadCount" class="absolute right-1.5 top-1.5 h-2 w-2 rounded-full bg-red-500 ring-2 ring-white dark:ring-dark-800" />
  </button>
  <BaseDialog
    :show="isModalOpen"
    :title="t('announcements.title')"
    width="announcement"
    close-on-click-outside
    :z-index="100"
    @close="closeModal"
  >
    <template #header-actions>
      <button
        v-if="unreadCount"
        type="button"
        class="btn btn-sm btn-ghost"
        :disabled="loading"
        @click="markAllAsRead"
      >
        {{ t('announcements.markAllRead') }}
      </button>
    </template>
    <div class="-mx-4 -mb-4 divide-y border-t sm:-mx-6 sm:-mb-6">
      <div v-if="loading" class="flex h-56 items-center justify-center"><span class="spinner" /></div>
      <template v-else-if="announcements.length">
        <button
          v-for="item in announcements"
          :key="item.id"
          type="button"
          class="group relative flex min-h-[66px] w-full items-center gap-3 px-4 py-3 text-left text-sm hover:bg-gray-50 dark:hover:bg-dark-700 sm:px-6"
          @click="openDetail(item)"
        >
          <Icon name="document" class="shrink-0 text-gray-500 dark:text-dark-300" />
          <span class="min-w-0 flex-1 break-words" :class="{ 'font-semibold': !item.read_at }">{{ item.title }}</span>
          <span v-if="!item.read_at" class="badge badge-gray shrink-0">{{ t('announcements.unread') }}</span>
          <time class="hidden text-xs text-gray-500 dark:text-dark-400 sm:block">{{ formatRelativeTime(item.created_at) }}</time>
          <Icon name="chevronRight" size="sm" class="shrink-0 text-gray-500 dark:text-dark-400" />
        </button>
      </template>
      <div v-else class="empty-state min-h-56">
        <span class="mb-2 flex h-12 w-12 items-center justify-center rounded-xl bg-gray-100 dark:bg-dark-700">
          <Icon name="bell" size="lg" class="text-gray-500 dark:text-dark-300" />
        </span>
        <p class="empty-state-title">{{ t('announcements.empty') }}</p>
        <p class="empty-state-description">{{ t('announcements.emptyDescription') }}</p>
      </div>
    </div>
  </BaseDialog>
  <BaseDialog
    :show="!!selectedAnnouncement"
    :title="selectedAnnouncement?.title || ''"
    width="announcement"
    close-on-click-outside
    :z-index="110"
    @close="closeDetail"
  >
    <AnnouncementContent v-if="selectedAnnouncement" :announcement="selectedAnnouncement" />
    <template #footer>
      <span v-if="selectedAnnouncement?.read_at" class="mr-auto text-xs text-gray-500 dark:text-dark-400">
        {{ t('announcements.readStatus') }}
      </span>
      <button class="btn btn-secondary" type="button" @click="closeDetail">{{ t('common.close') }}</button>
      <button
        v-if="selectedAnnouncement && !selectedAnnouncement.read_at"
        type="button"
        class="btn btn-primary"
        @click="markAsReadAndClose(selectedAnnouncement.id)"
      >
        {{ t('announcements.markRead') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { storeToRefs } from 'pinia'
import BaseDialog from './BaseDialog.vue'
import AnnouncementContent from './AnnouncementContent.vue'
import { useAppStore } from '@/stores/app'
import { useAnnouncementStore } from '@/stores/announcements'
import { formatRelativeTime } from '@/utils/format'
import type { UserAnnouncement } from '@/types'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const appStore = useAppStore()
const announcementStore = useAnnouncementStore()

// Use store state (storeToRefs for reactivity)
const { announcements, loading } = storeToRefs(announcementStore)
const unreadCount = computed(() => announcementStore.unreadCount)

// Local modal state
const isModalOpen = ref(false)
const selectedAnnouncement = ref<UserAnnouncement | null>(null)

function openModal() {
  isModalOpen.value = true
}

function closeModal() {
  isModalOpen.value = false
}

function openDetail(announcement: UserAnnouncement) {
  selectedAnnouncement.value = announcement
  if (!announcement.read_at) {
    markAsRead(announcement.id)
  }
}

function closeDetail() {
  selectedAnnouncement.value = null
}

async function markAsRead(id: number) {
  try {
    const marked = await announcementStore.markAsRead(id)
    if (!marked) appStore.showError(t('common.unknownError'))
    return marked
  } catch (err: any) {
    appStore.showError(err?.message || t('common.unknownError'))
    return false
  }
}

async function markAsReadAndClose(id: number) {
  if (!await markAsRead(id)) return
  appStore.showSuccess(t('announcements.markedAsRead'))
  closeDetail()
}

async function markAllAsRead() {
  try {
    await announcementStore.markAllAsRead()
    appStore.showSuccess(t('announcements.allMarkedAsRead'))
  } catch (err: any) {
    appStore.showError(err?.message || t('common.unknownError'))
  }
}
</script>
