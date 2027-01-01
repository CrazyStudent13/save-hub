<script setup lang="ts">
// 给游戏挑分类的小面板：带勾选框，勾上或取消立刻通过 change 告诉父组件，不用点保存。
// 面板用固定定位，位置由父组件给（按钮下面或者鼠标位置），超出窗口边缘时往里收。
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import type { CategoryView } from '../api'

const props = defineProps<{ x: number; y: number; options: CategoryView[]; selected: string[] }>()
const emit = defineEmits<{ close: []; change: [names: string[]] }>()

const panel = ref<HTMLElement | null>(null)
const checked = ref<string[]>([...props.selected])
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

function toggle(name: string, on: boolean) {
  checked.value = on ? [...checked.value, name] : checked.value.filter((c) => c !== name)
  emit('change', [...checked.value])
}

// 靠近窗口右缘和底缘时往里收，免得面板被截掉一截。
function placement() {
  const height = props.options.length ? props.options.length * 28 + 16 : 60
  return {
    left: Math.min(props.x, window.innerWidth - 250) + 'px',
    top: Math.max(8, Math.min(props.y, window.innerHeight - height - 24)) + 'px',
  }
}

// 双击按钮时第二次按下会落在刚弹出的遮罩上，别把它当成点外面关掉。
function onMaskMouseDown(e: MouseEvent) {
  if (e.detail > 1) return
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div class="pop-mask" @mousedown.self="onMaskMouseDown" @contextmenu.prevent="emit('close')">
      <div
        ref="panel"
        class="pop"
        role="menu"
        aria-label="设置分类"
        tabindex="-1"
        :style="placement()"
        @keydown.esc="emit('close')"
      >
        <div v-if="!options.length" class="pop-hint">还没有分类，先点「管理分类」建一个。</div>
        <label v-for="c in options" :key="c.name" class="pop-row">
          <input
            type="checkbox"
            :checked="checked.includes(c.name)"
            @change="toggle(c.name, ($event.target as HTMLInputElement).checked)"
          />
          <span class="pop-name">{{ c.name }}</span>
          <span class="pop-count">{{ c.count }}</span>
        </label>
      </div>
    </div>
  </Teleport>
</template>
