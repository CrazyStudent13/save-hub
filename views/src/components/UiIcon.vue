<script setup lang="ts">
// 详情页用的小图标：统一 16 格、1.4 线宽，颜色跟着文字走。
// 只做展示，按钮的文字说明放在按钮自己的 title / aria-label 上。
defineProps<{
  name:
    | 'chevron-right'
    | 'chevron-down'
    | 'chevron-up'
    | 'copy'
    | 'globe'
    | 'folder'
    | 'folder-plus'
    | 'more'
    | 'pencil'
    | 'restore'
    | 'restore-file'
    | 'sparkle'
    | 'trash'
    | 'upload'
}>()
</script>

<template>
  <svg
    class="ui-icon"
    viewBox="0 0 16 16"
    width="16"
    height="16"
    fill="none"
    stroke="currentColor"
    stroke-width="1.4"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
    focusable="false"
  >
    <path v-if="name === 'chevron-right'" d="M6 3.5 10.5 8 6 12.5" />
    <path v-else-if="name === 'chevron-down'" d="M3.5 6 8 10.5 12.5 6" />
    <path v-else-if="name === 'chevron-up'" d="M3.5 10.5 8 6 12.5 10.5" />
    <template v-else-if="name === 'copy'">
      <rect x="5.5" y="5.5" width="7.5" height="8" rx="1.2" />
      <path d="M10.5 5.5V4.2c0-.7-.5-1.2-1.2-1.2H4.2c-.7 0-1.2.5-1.2 1.2v6.2c0 .7.5 1.2 1.2 1.2h1.3" />
    </template>
    <template v-else-if="name === 'globe'">
      <circle cx="8" cy="8" r="6" />
      <path d="M2 8h12" />
      <path d="M8 2c2 1.8 3 3.8 3 6s-1 4.2-3 6c-2-1.8-3-3.8-3-6s1-4.2 3-6z" />
    </template>
    <path
      v-else-if="name === 'folder'"
      d="M2 4.6c0-.6.5-1.1 1.1-1.1h3.1l1.3 1.4h5.4c.6 0 1.1.5 1.1 1.1v5.4c0 .6-.5 1.1-1.1 1.1H3.1c-.6 0-1.1-.5-1.1-1.1z"
    />
    <template v-else-if="name === 'folder-plus'">
      <path d="M2 4.6c0-.6.5-1.1 1.1-1.1h3.1l1.3 1.4h5.4c.6 0 1.1.5 1.1 1.1v5.4c0 .6-.5 1.1-1.1 1.1H3.1c-.6 0-1.1-.5-1.1-1.1z" />
      <path d="M8 6.9v3.6M6.2 8.7h3.6" />
    </template>
    <template v-else-if="name === 'more'">
      <circle cx="3.4" cy="8" r="1" fill="currentColor" stroke="none" />
      <circle cx="8" cy="8" r="1" fill="currentColor" stroke="none" />
      <circle cx="12.6" cy="8" r="1" fill="currentColor" stroke="none" />
    </template>
    <path v-else-if="name === 'pencil'" d="M11.3 2.6a2 2 0 0 1 2.8 2.8L5.6 13.9l-3.8 1 1-3.8z" />
    <template v-else-if="name === 'restore'">
      <path d="M2.8 6.6h6.6a3.3 3.3 0 0 1 0 6.6H6.4" />
      <path d="M5 4 2.6 6.6 5 9.2" />
    </template>
    <template v-else-if="name === 'restore-file'">
      <path d="M4 2.4h4.8l3 3v8.2H4z" />
      <path d="M8.8 2.4v3h3" />
      <path d="M8 7.2v4" />
      <path d="M6.2 9.5 8 11.3l1.8-1.8" />
    </template>
    <template v-else-if="name === 'sparkle'">
      <path d="M6.6 1.8 7.7 6.1 12 7.2 7.7 8.3 6.6 12.6 5.5 8.3 1.2 7.2 5.5 6.1z" />
      <path d="M12.4 2v2.6M11.1 3.3h2.6" />
    </template>
    <template v-else-if="name === 'trash'">
      <path d="M2.8 4.4h10.4" />
      <path d="M6.1 4.4V2.9h3.8v1.5" />
      <path d="M4.2 4.4l.6 8.6h6.4l.6-8.6" />
      <path d="M6.7 6.9v3.7M9.3 6.9v3.7" />
    </template>
    <template v-else-if="name === 'upload'">
      <path d="M8 2.6v7.2" />
      <path d="M5.4 5.2 8 2.6l2.6 2.6" />
      <path d="M2.6 10.4v1.4c0 .9.7 1.6 1.6 1.6h7.6c.9 0 1.6-.7 1.6-1.6v-1.4" />
    </template>
  </svg>
</template>
