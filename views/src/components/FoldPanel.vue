<script setup lang="ts">
// 设置页里的折叠板：标题栏点一下展开或收起，内容放在默认插槽里。同步页和存储页共用，样式保持一致。
// hint 是标题旁问号的悬停说明：解释性的话放这里，不占页面空间。
defineProps<{
  title: string
  hint?: string
}>()
const expanded = defineModel<boolean>('expanded', { required: true })

function toggle() {
  expanded.value = !expanded.value
}
</script>

<template>
  <section class="settings-fold">
    <button type="button" class="settings-fold-head" :aria-expanded="expanded" @click="toggle">
      <span class="settings-fold-title">{{ title }}</span>
      <slot name="badge" />
      <span v-if="$slots.summary" class="settings-fold-summary"><slot name="summary" /></span>
      <span v-if="hint" class="settings-fold-hint" :title="hint" @click.stop>?</span>
      <svg
        class="settings-fold-arrow"
        viewBox="0 0 16 16"
        width="14"
        height="14"
        fill="none"
        stroke="currentColor"
        stroke-width="1.5"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path d="M4 6l4 4 4-4" />
      </svg>
    </button>
    <div v-show="expanded" class="settings-fold-body">
      <slot />
    </div>
  </section>
</template>
