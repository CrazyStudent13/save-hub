<script setup lang="ts">
// 公用的弹窗外框：上面一行是标题加右上角的关闭叉，下面整块都是内容，交给用它的地方。
// 遮罩点击、Esc、Tab 约束都在这里统一处理。
import { nextTick, onMounted, ref } from 'vue'
import { trapFocus } from '../focus'

defineProps<{ title: string; width?: string }>()
const emit = defineEmits<{ close: [] }>()

const frame = ref<HTMLElement | null>(null)
const onTrap = trapFocus(frame)

// 弹出来先把焦点放进框里，Esc 才有着落；里面要聚焦输入框的话由内容自己来。
onMounted(async () => {
  await nextTick()
  frame.value?.focus()
})
</script>

<template>
  <Teleport to="body">
    <div class="modal-mask" @mousedown.self="emit('close')">
      <div
        ref="frame"
        class="modal"
        role="dialog"
        aria-modal="true"
        :aria-label="title"
        tabindex="-1"
        :style="width ? { width } : undefined"
        @keydown="onTrap"
        @keydown.esc="emit('close')"
      >
        <header class="modal-head">
          <h3>{{ title }}</h3>
          <button class="icon" title="关闭" @click="emit('close')">
            <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round">
              <path d="M3.5 3.5l9 9M12.5 3.5l-9 9" />
            </svg>
          </button>
        </header>
        <slot />
      </div>
    </div>
  </Teleport>
</template>
