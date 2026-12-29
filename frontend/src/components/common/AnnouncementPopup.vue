<template>
  <BaseDialog
    :show="!!displayedAnnouncement"
    :title="displayedAnnouncement?.title || ''"
    width="announcement"
    :close-on-escape="preview"
    :show-close-button="preview"
    :z-index="120"
    @close="handleDismiss"
  >
    <AnnouncementContent v-if="displayedAnnouncement" :announcement="displayedAnnouncement" />
    <template #footer>
      <button type="button" class="btn btn-primary" data-testid="announcement-popup-dismiss" @click="handleDismiss">
        {{ preview ? t('common.close') : t('announcements.markRead') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAnnouncementStore } from '@/stores/announcements'
import type { Announcement, UserAnnouncement } from '@/types'
import BaseDialog from './BaseDialog.vue'
import AnnouncementContent from './AnnouncementContent.vue'

type PreviewAnnouncement = Pick<Announcement | UserAnnouncement, 'title' | 'content' | 'created_at'>

const props = withDefaults(defineProps<{
  announcement?: PreviewAnnouncement | null
  preview?: boolean
}>(), {
  announcement: null,
  preview: false,
})

const emit = defineEmits<{
  close: []
}>()

const { t } = useI18n()
const announcementStore = useAnnouncementStore()
const displayedAnnouncement = computed(() => (
  props.preview ? props.announcement : announcementStore.currentPopup
))

function handleDismiss() {
  if (props.preview) {
    emit('close')
    return
  }
  announcementStore.dismissPopup()
}
</script>
