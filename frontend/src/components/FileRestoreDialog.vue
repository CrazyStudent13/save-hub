<script setup lang="ts">
// 单独恢复：列出一份备份里的文件，挑一个放回游戏，别的不动。
// 真正动手的都在父组件里，这里只收集意图。
import { computed, nextTick, ref, watch } from 'vue'
import DialogFrame from './DialogFrame.vue'
import { formatSize } from '../api'
import type { SnapshotFile } from '../api'

const props = defineProps<{
  where: string // 这份备份在哪儿：「存档 3」里的备份，或者这份留底
  time: string
  files: SnapshotFile[]
  state: 'loading' | 'ready' | 'error'
  error: string
  running: string[] // 说明游戏正在运行的线索；空表示没查到在运行
  busy: boolean
  text: string // 选中的文件里能认出来的文字
  textState: 'idle' | 'loading' | 'ready' | 'error'
  textError: string
  textMore: boolean // 文字只显示了开头一部分
}>()
const emit = defineEmits<{ close: []; restore: [file: string]; pick: [file: string] }>()

const filter = ref('')
const selected = ref('') // 选中的文件名；空表示还没选
const list = ref<HTMLElement | null>(null)
const filterInput = ref<HTMLInputElement | null>(null)

// 文件清单到了、筛选框画出来之后，光标放进去：想找哪个文件直接打字。
watch(
  () => props.state,
  async (state) => {
    if (state !== 'ready') return
    await nextTick()
    filterInput.value?.focus()
  },
  { immediate: true },
)

const shown = computed(() => {
  const q = filter.value.trim().toLowerCase()
  if (!q) return props.files
  return props.files.filter((f) => f.name.toLowerCase().includes(q))
})

// 选中一个文件：告诉父组件，好去读它里面能认出来的文字。
function pick(name: string) {
  if (selected.value === name) return
  selected.value = name
  emit('pick', name)
}

// 上下键在文件之间挪选中项，不用鼠标也能挑。
function move(step: number) {
  const items = shown.value
  if (!items.length) return
  const at = items.findIndex((f) => f.name === selected.value)
  const to = at === -1 ? (step > 0 ? 0 : items.length - 1) : Math.min(items.length - 1, Math.max(0, at + step))
  pick(items[to].name)
  nextTick(() => list.value?.querySelector('.picked')?.scrollIntoView({ block: 'nearest' }))
}

const actionTitle = computed(() => {
  if (props.running.length) return '游戏正在运行，先退出游戏'
  if (!selected.value) return '先在上面点选一个文件'
  return `只把 ${selected.value} 放回游戏，别的不动`
})
</script>

<template>
  <DialogFrame title="单独恢复" width="600px" @close="emit('close')">
    <div class="modal-body file-body">
      <p class="modal-message">
        从{{ where }}（{{ time }}）里挑一个文件放回游戏。只会动选中的那一个，别的不动；
        放回之前，现在的整套存档会先自动留底。
      </p>
      <div v-if="running.length" class="banner file-running">
        检测到游戏可能正在运行（{{ running.join('、') }}）。退出游戏之后才能放回。
      </div>

      <p v-if="state === 'loading'" class="file-note">正在读取…</p>
      <p v-else-if="state === 'error'" class="file-note error">{{ error }}</p>
      <p v-else-if="!files.length" class="file-note">这份备份里没有文件。</p>
      <template v-else>
        <input
          ref="filterInput"
          v-model="filter"
          class="file-filter"
          type="text"
          placeholder="按文件名筛选…"
          aria-label="按文件名筛选"
        />
        <div
          ref="list"
          class="rows file-list"
          role="listbox"
          tabindex="0"
          aria-label="备份里的文件"
          @keydown.up.prevent="move(-1)"
          @keydown.down.prevent="move(1)"
        >
          <div
            v-for="f in shown"
            :key="f.name"
            class="row file-row"
            :class="{ picked: selected === f.name }"
            role="option"
            :aria-selected="selected === f.name"
            @click="pick(f.name)"
          >
            <div class="row-main">
              <div class="row-title file-name selectable" :title="f.name">{{ f.name }}</div>
              <div class="row-info">修改于 {{ f.modified }}</div>
            </div>
            <div class="row-info file-size">{{ formatSize(f.size) }}</div>
          </div>
          <p v-if="!shown.length" class="file-note">没有名字里带着「{{ filter.trim() }}」的文件。</p>
        </div>

        <div class="file-preview">
          <div class="file-preview-label">文件里能认出来的文字</div>
          <p v-if="textState === 'idle'" class="file-note">点选一个文件，这里显示它里面能认出来的文字。</p>
          <p v-else-if="textState === 'loading'" class="file-note">正在认字…</p>
          <p v-else-if="textState === 'error'" class="file-note error">{{ textError }}</p>
          <p v-else-if="!text" class="file-note">这个文件里没有能认出来的文字，可能不是文本格式。</p>
          <pre v-else class="file-text">{{ text }}</pre>
        </div>

        <p v-if="textState === 'ready' && text && textMore" class="file-note">内容太多，只显示了开头一部分。</p>

        <p class="file-note file-hint">SaveHub 认不出哪个文件对应游戏里的哪个存档，认不准就按修改时间和上面的文字找。</p>
      </template>

      <!-- 读不到文件、或者本来就没有文件时，没有什么可选，底下的提示和按钮就不摆了。 -->
      <div v-if="state === 'ready' && files.length" class="modal-actions file-actions">
        <span class="file-picked" :title="selected">
          {{ selected ? `已选中 ${selected}` : '在上面点选一个文件' }}
        </span>
        <button
          class="danger solid"
          :disabled="busy || !selected || running.length > 0"
          :title="actionTitle"
          @click="emit('restore', selected)"
        >
          {{ busy ? '正在放回…' : '恢复这个文件' }}
        </button>
      </div>
    </div>
  </DialogFrame>
</template>
