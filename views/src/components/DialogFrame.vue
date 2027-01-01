<script setup lang="ts">
// 公用的弹窗外框：上面一行是标题加右上角的关闭叉，下面整块都是内容，交给用它的地方。
// 遮罩点击、Esc、Tab 约束都在这里统一处理。
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { trapFocus } from '../focus'

const props = withDefaults(
  defineProps<{ title: string; width?: string; dismissible?: boolean; variant?: string }>(),
  {
    dismissible: true,
    variant: '',
  },
)
const emit = defineEmits<{ close: [] }>()

const frame = ref<HTMLElement | null>(null)
const onTrap = trapFocus(frame)
const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null

function requestDismiss() {
  if (props.dismissible) emit('close')
}

// 双击按钮时第二次按下会落在刚弹出的遮罩上，别把它当成点遮罩关掉。
function onMaskMouseDown(e: MouseEvent) {
  if (e.detail > 1) return
  requestDismiss()
}

// 弹出来先把焦点放进框里，Esc 才有着落；里面要聚焦输入框的话由内容自己来。
onMounted(async () => {
  await nextTick()
  if (!frame.value || frame.value.contains(document.activeElement)) return
  frame.value.focus()
})

// 关掉以后把焦点还给打开它的那个按钮；后面紧接着弹了新窗口就不抢。
onBeforeUnmount(() => {
  const prev = previousFocus
  if (!prev || !prev.isConnected) return
  void nextTick(() => {
    if (document.querySelector('.modal-mask, .pop-mask')) return
    prev.focus({ preventScroll: true })
  })
})
</script>

<template>
  <Teleport to="body">
    <div class="modal-mask" @mousedown.self="onMaskMouseDown">
      <div
        ref="frame"
        class="modal"
        :class="variant"
        role="dialog"
        aria-modal="true"
        :aria-label="title"
        tabindex="-1"
        :style="width ? { width } : undefined"
        @keydown="onTrap"
        @keydown.esc="requestDismiss"
      >
        <header class="modal-head">
          <h3>{{ title }}</h3>
          <button class="icon" title="关闭" aria-label="关闭" @click="emit('close')">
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
