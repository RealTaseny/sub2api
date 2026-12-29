<template>
  <article class="min-h-36">
    <time class="mb-4 block border-b pb-4 text-[13px] text-gray-500 dark:text-dark-400">
      {{ formatRelativeWithDateTime(announcement.created_at) }}
    </time>
    <div class="markdown-body prose prose-sm max-w-none dark:prose-invert" v-html="renderedContent" />
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { formatRelativeWithDateTime } from '@/utils/format'
import type { UserAnnouncement } from '@/types'
import '@/styles/announcement-markdown.css'

const props = defineProps<{ announcement: Pick<UserAnnouncement, 'created_at' | 'content'> }>()
const renderedContent = computed(() => DOMPurify.sanitize(
  marked.parse(props.announcement.content || '', { async: false, breaks: true, gfm: true })
))
</script>
