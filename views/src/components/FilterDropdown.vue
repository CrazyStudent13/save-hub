<script setup lang="ts">
// 自定义的下拉筛选：按钮和弹出的选项都是同一套圆角样式，替代原生的下拉框
// （原生下拉的弹出部分样式改不了，和圆角按钮拼在一起很难看）。
import { computed, nextTick, ref } from 'vue'

// short 是按钮上显示的简短说法（侧栏窄，带计数的全名放不下）；不填就用 label。
export type FilterOption = { value: string | null; label: string; short?: string }

// actionLabel 可选：下拉底部追加一个操作项（比如分类下拉里的「管理分类…」）。
// markActive 用在筛选栏：选了非第一个选项时按钮高亮；设置页里的下拉只显示当前值，不用高亮。
const props = defineProps<{ options: FilterOption[]; actionLabel?: string; ariaLabel?: string; markActive?: boolean }>()
const emit = defineEmits<{ action: [] }>()
const model = defineModel<string | null>({ required: true })

const btn = ref<HTMLElement | null>(null)
const panel = ref<HTMLElement | null>(null)
const open = ref(false)
const pos = ref({ left: 0, top: 0, minWidth: 0 })

const current = computed(() => props.options.find((o) => o.value === model.value) ?? props.options[0])
const active = computed(
  () => !!props.markActive && props.options.length > 0 && model.value !== props.options[0]?.value,
)

function items(): HTMLButtonElement[] {
  return Array.from(panel.value?.querySelectorAll<HTMLButtonElement>('.filter-item') ?? [])
}

function close() {
  if (!open.value) return
  open.value = false
  void nextTick(() => btn.value?.focus())
}

function openPanel() {
  const r = btn.value!.getBoundingClientRect()
  pos.value = { left: r.left, top: r.bottom + 4, minWidth: Math.round(r.width) }
  open.value = true
  // 面板是按内容撑开的，画出来以后才量得到宽高：贴着按钮下缘，超出窗口就往里收。
  void nextTick(() => {
    const el = panel.value
    if (!el) return
    const rect = el.getBoundingClientRect()
    const margin = 8
    let left = r.left
    if (left + rect.width > window.innerWidth - margin) left = window.innerWidth - rect.width - margin
    left = Math.max(margin, left)
    let top = r.bottom + 4
    if (top + rect.height > window.innerHeight - margin) top = r.top - 4 - rect.height
    top = Math.max(margin, top)
    pos.value = { left, top, minWidth: Math.round(r.width) }
    const list = items()
    const first = list.find((item) => item.classList.contains('active')) ?? list[0]
    ;(first ?? el).focus({ preventScroll: true })
  })
}

function toggle() {
  open.value ? close() : openPanel()
}

function onPanelKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' || e.key === 'Tab') {
    e.preventDefault()
    close()
    return
  }
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp' && e.key !== 'Home' && e.key !== 'End') return
  const list = items()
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

function pick(value: string | null) {
  model.value = value
  close()
}

function runAction() {
  open.value = false
  // 先把焦点还到触发按钮，再交给动作（比如打开管理分类弹窗），关掉弹窗后焦点才回得到这里。
  btn.value?.focus()
  emit('action')
}

// 双击按钮时第二次按下会落在刚弹出的遮罩上，别把它当成点外面关掉。
function onMaskMouseDown(e: MouseEvent) {
  if (e.detail > 1) return
  close()
}
</script>

<template>
  <button
    ref="btn"
    class="filter-btn"
    :class="{ active }"
    :aria-label="ariaLabel ?? current?.label"
    :title="ariaLabel ?? current?.label"
    aria-haspopup="menu"
    :aria-expanded="open"
    @click="toggle"
  >
    <span class="filter-label">{{ current?.short ?? current?.label }}</span>
    <svg viewBox="0 0 12 12" width="10" height="10" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
      <path d="M2.5 4.5L6 8l3.5-3.5" />
    </svg>
  </button>

  <Teleport v-if="open" to="body">
    <div class="pop-mask" @mousedown.self="onMaskMouseDown">
      <div
        ref="panel"
        class="pop filter-pop"
        role="menu"
        :aria-label="ariaLabel ?? current?.label"
        tabindex="-1"
        :style="{ left: pos.left + 'px', top: pos.top + 'px', minWidth: pos.minWidth + 'px' }"
        @keydown="onPanelKeydown"
      >
        <button
          v-for="o in options"
          :key="String(o.value)"
          class="filter-item"
          :class="{ active: o.value === model }"
          role="menuitemradio"
          :aria-checked="o.value === model"
          @click="pick(o.value)"
        >
          <span class="filter-check" aria-hidden="true">{{ o.value === model ? '✓' : '' }}</span>
          <span class="filter-label">{{ o.label }}</span>
        </button>
        <button v-if="actionLabel" class="filter-item filter-action" role="menuitem" @click="runAction">
          <span class="filter-check" aria-hidden="true"></span>
          <span class="filter-label">{{ actionLabel }}</span>
        </button>
      </div>
    </div>
  </Teleport>
</template>
