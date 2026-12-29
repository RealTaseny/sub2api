<template>
  <div class="metric-strip">
    <slot />
  </div>
</template>

<style scoped>
.metric-strip {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  font-variant-numeric: tabular-nums;
}

@media (max-width: 1220px) {
  .metric-strip { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}

@media (max-width: 639px) {
  .metric-strip { gap: 10px; }
  .metric-strip > :deep(*) { border-radius: 15px; }
}
</style>
