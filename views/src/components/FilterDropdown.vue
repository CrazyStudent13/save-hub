<script setup lang="ts">
// 自定义的下拉筛选：按钮和弹出的选项都是同一套圆角样式，替代原生的下拉框
// （原生下拉的弹出部分样式改不了，和圆角按钮拼在一起很难看）。
import { computed, ref } from 'vue'

// short 是按钮上显示的简短说法（侧栏窄，带计数的全名放不下）；不填就用 label。
export type FilterOption = { value: string | null; label: string; short?: string }

// actionLabel 可选：下拉底部追加一个操作项（比如分类下拉里的「管理分类…」）。
const props = defineProps<{ options: FilterOption[]; actionLabel?: string; ariaLabel?: string }>()
const emit = defineEmits<{ action: [] }>()
const model = defineModel<string | null>({ required: true })

const btn = ref<HTMLElement | null>(null)
const open = ref(false)
const pos = ref({ left: 0, top: 0, width: 0 })

const current = computed(() => props.options.find((o) => o.value === model.value) ?? props.options[0])

function openPanel() {
  const r = btn.value!.getBoundingClientRect()
  // 贴着按钮下缘，快到窗口底就往上收。
  const height = (props.options.length + (props.actionLabel ? 1 : 0)) * 32 + 12
  pos.value = {
    left: r.left,
    top: Math.max(8, Math.min(r.bottom + 4, window.innerHeight - height)),
    width: Math.max(r.width, 160),
  }
  open.value = true
}

function toggle() {
  open.value ? (open.value = false) : openPanel()
}

function pick(value: string | null) {
  model.value = value
  open.value = false
}

function runAction() {
  open.value = false
  emit('action')
}
</script>

<template>
  <button
    ref="btn"
    class="filter-btn"
    :aria-label="ariaLabel ?? current?.label"
    :title="ariaLabel ?? current?.label"
    @click="toggle"
  >
    <span class="filter-label">{{ current?.short ?? current?.label }}</span>
    <svg viewBox="0 0 12 12" width="10" height="10" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
      <path d="M2.5 4.5L6 8l3.5-3.5" />
    </svg>
  </button>

  <Teleport v-if="open" to="body">
    <div class="pop-mask" @mousedown.self="open = false">
      <div class="pop filter-pop" :style="{ left: pos.left + 'px', top: pos.top + 'px', width: pos.width + 'px' }" @keydown.esc="open = false">
        <button
          v-for="o in options"
          :key="String(o.value)"
          class="filter-item"
          :class="{ active: o.value === model }"
          @click="pick(o.value)"
        >
          <span class="filter-check">{{ o.value === model ? '✓' : '' }}</span>
          <span class="filter-label">{{ o.label }}</span>
        </button>
        <button v-if="actionLabel" class="filter-item filter-action" @click="runAction">
          <span class="filter-check"></span>
          <span class="filter-label">{{ actionLabel }}</span>
        </button>
      </div>
    </div>
  </Teleport>
</template>
