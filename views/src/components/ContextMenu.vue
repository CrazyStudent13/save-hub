<script setup lang="ts">
// 右键菜单：在给定的位置摆一列按钮。点哪里都关，点中的项通过 pick 告诉父组件。
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'

export type MenuItem = { label: string; danger?: boolean; disabled?: boolean; title?: string; action: () => void }

const props = defineProps<{ x: number; y: number; items: MenuItem[] }>()
const emit = defineEmits<{ close: [] }>()

const panel = ref<HTMLElement | null>(null)
const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null

onMounted(async () => {
  await nextTick()
  panel.value?.focus()
})

onBeforeUnmount(() => {
  const prev = previousFocus
  if (!prev || !prev.isConnected) return
  void nextTick(() => {
    if (document.querySelector('.modal-mask, .pop-mask')) return
    prev.focus({ preventScroll: true })
  })
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' || e.key === 'Tab') {
    e.preventDefault()
    emit('close')
    return
  }
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' && e.key !== 'Home' && e.key !== 'End') return
  const list = Array.from(panel.value?.querySelectorAll<HTMLButtonElement>('.menu-item:not(:disabled)') ?? [])
  if (!list.length) return
  e.preventDefault()
  const at = list.indexOf(document.activeElement as HTMLButtonElement)
  let next: number
  if (e.key === 'Home') next = 0
  else if (e.key === 'End') next = list.length - 1
  else if (at === -1) next = e.key === 'ArrowDown' ? 0 : list.length - 1
  else next = (at + (e.key === 'ArrowDown' ? 1 : -1) + list.length) % list.length
  list[next].focus()
}

function pick(item: MenuItem) {
  if (item.disabled) return
  // 先执行动作再关：有的动作要看菜单在哪（比如「设置分类」要在原地接着弹勾选面板）。
  item.action()
  emit('close')
}

// 双击按钮时第二次按下会落在刚弹出的遮罩上，别把它当成点外面关掉。
function onMaskMouseDown(e: MouseEvent) {
  if (e.detail > 1) return
  emit('close')
}

// 靠近窗口右缘和底缘时往里收，免得面板被截掉一截。
function placement() {
  return {
    left: Math.min(props.x, window.innerWidth - 190) + 'px',
    top: Math.max(8, Math.min(props.y, window.innerHeight - props.items.length * 30 - 16)) + 'px',
  }
}
</script>

<template>
  <Teleport to="body">
    <div class="pop-mask" @mousedown.self="onMaskMouseDown" @contextmenu.prevent="emit('close')">
      <div
        ref="panel"
        class="pop"
        role="menu"
        tabindex="-1"
        :style="placement()"
        @keydown="onKeydown"
      >
        <button
          v-for="item in items"
          :key="item.label"
          class="menu-item"
          :class="{ danger: item.danger }"
          :disabled="item.disabled"
          :title="item.title"
          role="menuitem"
          @click="pick(item)"
        >
          {{ item.label }}
        </button>
      </div>
    </div>
  </Teleport>
</template>
