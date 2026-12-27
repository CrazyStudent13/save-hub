<script setup lang="ts">
// 可展开/收起的一块内容：整行标题就是开关，左边箭头表示开合，悬停有文字说明；
// 展开后底部再放一个收起的箭头，列表很长时不用滚回顶部。默认开合由 defaultOpen 决定。
import { ref } from 'vue'
import UiIcon from './UiIcon.vue'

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
    <button
      type="button"
      class="collapse-head"
      :aria-expanded="open"
      :title="open ? `收起「${title}」` : `展开「${title}」`"
      @click="open = !open"
    >
      <UiIcon :name="open ? 'chevron-down' : 'chevron-right'" />
      <span class="collapse-title">
        {{ title }}<span v-if="note" class="muted">{{ note }}</span>
      </span>
    </button>
    <template v-if="open">
      <div class="collapse-body"><slot /></div>
      <div class="collapse-foot">
        <button
          type="button"
          class="icon"
          :title="`收起「${title}」`"
          :aria-label="`收起「${title}」`"
          @click="open = false"
        >
          <UiIcon name="chevron-up" />
        </button>
      </div>
    </template>
  </section>
</template>
