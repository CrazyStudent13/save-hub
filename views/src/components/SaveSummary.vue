<script setup lang="ts">
// 一份存档文件的摘要：默认只看「概况」几行（按字段名挑的像进度的项），想细看再点「全部内容」展开完整树。
// 纯文本默认只给开头几行，也一样能展开全部。
import { computed, ref, watch } from 'vue'
import { formatLabel } from '../api'
import type { SnapshotFileSummary } from '../api'
import SummaryNode from './SummaryNode.vue'

const props = defineProps<{ summary: SnapshotFileSummary }>()

const root = computed(() => props.summary.root)
// 纯文本（JSON 里根就是一个字符串、数字的也算）：没有字段名，按行给。
const textRoot = computed(() => root.value?.kind === 'text' || root.value?.kind === 'scalar')
const brief = computed(() => props.summary.brief ?? [])
const hidden = computed(() => props.summary.hidden ?? 0)

// 默认是概况；换一个文件就收回去。
const showAll = ref(false)
watch(
  () => props.summary,
  () => {
    showAll.value = false
  },
)

// 纯文本概况：开头几行。
const briefLineCount = 5
const textLines = computed(() => {
  const lines = (root.value?.value ?? '').split('\n')
  if (lines.length && lines[lines.length - 1] === '') lines.pop()
  return lines
})
const briefText = computed(() => textLines.value.slice(0, briefLineCount).join('\n'))
const moreLines = computed(() => Math.max(0, (root.value?.count ?? 0) - briefLineCount))
const hiddenText = computed(() => (root.value?.kind === 'list' ? `还有 ${hidden.value} 项` : `还有 ${hidden.value} 个字段`))

function briefValue(b: { kind: string; value?: string; count?: number }): string {
  if (b.kind === 'list' || b.kind === 'object') return `${b.count ?? 0} 项`
  if (b.kind === 'text' && !b.value) return '""'
  return b.value ?? ''
}
</script>

<template>
  <div class="summary">
    <div class="summary-head">
      <span class="summary-format">{{ formatLabel[summary.format] ?? summary.format }}</span>
      <span v-if="!textRoot && root?.value" class="summary-type">{{ root.value }}</span>
      <span v-if="!textRoot && root?.count" class="summary-count">{{ root.count }} 项</span>
    </div>
    <p v-if="summary.note" class="file-note">{{ summary.note }}</p>
    <template v-if="root">
      <template v-if="textRoot">
        <template v-if="!showAll">
          <pre class="file-text">{{ briefText }}</pre>
          <p v-if="moreLines" class="file-note">还有 {{ moreLines }} 行</p>
        </template>
        <template v-else>
          <pre class="file-text">{{ root.value }}</pre>
          <p v-if="root.more" class="file-note">还有 {{ root.more }} 行没显示。</p>
        </template>
        <div v-if="moreLines || root.more" class="summary-foot">
          <button class="link" @click="showAll = !showAll">{{ showAll ? '收起' : '全部内容' }}</button>
        </div>
      </template>
      <template v-else>
        <template v-if="!showAll">
          <div v-if="brief.length" class="summary-tree">
            <div v-for="(b, i) in brief" :key="i" class="sum-leaf">
              <span class="sum-name">{{ b.name }}</span>
              <span class="sum-value">{{ briefValue(b) }}</span>
            </div>
          </div>
          <p v-else class="file-note">
            {{ root.kind === 'list' ? '顶层是一个列表，看不出哪项是进度。' : root.children?.length ? '没挑出像进度的字段。' : '里面没有内容。' }}
          </p>
          <div class="summary-foot">
            <span v-if="hidden > 0" class="file-note">{{ hiddenText }}</span>
            <span class="file-note">按字段名挑的，未必准</span>
            <button class="link" @click="showAll = true">全部内容</button>
          </div>
        </template>
        <template v-else>
          <div class="summary-tree">
            <SummaryNode v-for="(n, i) in root.children ?? []" :key="i" :node="n" />
          </div>
          <p v-if="root.more" class="file-note">还有 {{ root.more }} 项没列出。</p>
          <p v-else-if="!root.children?.length" class="file-note">里面没有内容。</p>
          <div class="summary-foot">
            <button class="link" @click="showAll = false">收起</button>
          </div>
        </template>
      </template>
    </template>
  </div>
</template>
