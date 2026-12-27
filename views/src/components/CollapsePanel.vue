<script setup lang="ts">
// 可展开/收起的一块内容：标题旁边有明确的按钮，展开后底部再放一个「收起」，
// 列表很长时不用滚回顶部。默认开合由 defaultOpen 决定。
import { ref } from 'vue'

const props = withDefaults(
  defineProps<{
    title: string
    note?: string
    defaultOpen?: boolean
  }>(),
  { note: '', defaultOpen: false },
)

const open = ref(props.defaultOpen)
</script>

<template>
  <section class="collapse-panel" :class="{ open }">
    <div class="collapse-head">
      <span class="collapse-title">
        {{ title }}<span v-if="note" class="muted">{{ note }}</span>
      </span>
      <button
        type="button"
        class="collapse-toggle"
        :aria-expanded="open"
        :title="open ? `收起「${title}」` : `展开「${title}」`"
        @click="open = !open"
      >
        {{ open ? '收起' : '展开' }}
      </button>
    </div>
    <template v-if="open">
      <div class="collapse-body"><slot /></div>
      <div class="collapse-foot">
        <button type="button" class="collapse-toggle" @click="open = false">收起</button>
      </div>
    </template>
  </section>
</template>
