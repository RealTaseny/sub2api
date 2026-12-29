<template>
  <div class="table-page-layout">
    <!-- 固定区域：操作按钮 -->
    <div v-if="$slots.actions" class="layout-section-fixed">
      <slot name="actions" />
    </div>

    <!-- 固定区域：搜索和过滤器 -->
    <div v-if="$slots.filters" class="layout-section-fixed">
      <slot name="filters" />
    </div>

    <!-- 滚动区域：表格 -->
    <div class="layout-section-scrollable">
      <div class="card table-scroll-container">
        <slot name="table" />
      </div>
    </div>

    <!-- 固定区域：分页器 -->
    <div v-if="$slots.pagination" class="layout-section-fixed">
      <slot name="pagination" />
    </div>
  </div>
</template>

<style scoped>
.table-page-layout {
  @apply flex min-w-0 flex-col gap-4;
}
.layout-section-fixed {
  @apply min-w-0 shrink-0;
}
.layout-section-scrollable,
.table-scroll-container {
  @apply flex min-h-0 min-w-0 flex-col;
}
.table-scroll-container {
  @apply overflow-hidden;
}
.table-scroll-container :deep(.table-wrapper) {
  @apply isolate flex-auto overflow-x-auto overflow-y-auto;
}
.table-scroll-container :deep(table) {
  @apply min-w-max w-full;
}
.table-scroll-container :deep(th) {
  @apply h-[42px] border-b border-gray-200 py-2 text-[13px] font-medium text-gray-500 dark:border-dark-700 dark:text-dark-300;
}
.table-scroll-container :deep(tr[data-row-id] > td) {
  @apply h-[58px] py-2.5 text-sm text-gray-700 dark:text-gray-300;
}
/* Limit long lists without stretching shorter tables to fill the viewport. */
@media (min-width: 1024px) {
  .table-page-layout {
    max-height: max(480px, calc(100dvh - 212px));
  }
}
@media (max-width: 767px) {
  .table-scroll-container {
    @apply overflow-visible border-none bg-transparent shadow-none;
  }
}
</style>
