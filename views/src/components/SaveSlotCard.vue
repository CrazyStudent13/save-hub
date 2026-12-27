<script setup lang="ts">
// 一个存档位卡片：名字、时间、文件数、大小；有 AI 解读就贴在卡片里。
import { ref, watch } from 'vue'
import { formatSize } from '../api'
import type { SaveSlotView } from '../api'
import UiIcon from './UiIcon.vue'

const props = defineProps<{
  slot: SaveSlotView
  busy: boolean
  running: string[]
  analyzing: boolean
  canOpenBackup: boolean
  openBackupTitle: string
}>()
const emit = defineEmits<{ restore: []; analyze: []; openBackup: [] }>()

const confidenceLabel: Record<string, string> = { high: '高', medium: '中', low: '低' }

// AI 解读结果可以单独收起/再展开；换到别的存档位时重新展开。
const openAnalysis = ref(true)
watch(
  () => props.slot.key,
  () => {
    openAnalysis.value = true
  },
)
function analyze() {
  openAnalysis.value = true
  emit('analyze')
}
</script>

<template>
  <div class="save-slot">
    <div class="row save-slot-row">
      <div class="row-main">
        <div class="save-slot-title">
          <span class="save-slot-label">{{ slot.label }}</span>
          <span class="save-slot-meta">
            修改于 {{ slot.time }} · {{ slot.fileCount }} 个文件 · {{ formatSize(slot.size) }}
          </span>
        </div>
      </div>
      <div class="row-actions">
        <button
          class="icon"
          :disabled="!canOpenBackup"
          :title="openBackupTitle"
          :aria-label="`打开「${slot.label}」的备份位置`"
          @click="emit('openBackup')"
        >
          <UiIcon name="folder" />
        </button>
        <button
          v-if="slot.analysis"
          class="icon"
          :disabled="busy"
          :aria-expanded="openAnalysis"
          :aria-label="openAnalysis ? '收起解读' : '展开解读'"
          :title="openAnalysis ? '收起这个存档位的 AI 解读，结果还留着' : '把收起的 AI 解读再显示出来'"
          @click="openAnalysis = !openAnalysis"
        >
          <UiIcon :name="openAnalysis ? 'chevron-up' : 'chevron-down'" />
        </button>
        <button
          class="icon"
          :disabled="busy || analyzing"
          :aria-label="slot.analysis ? '重新解读' : 'AI 解读'"
          :title="slot.analysis ? '重新让 AI 解读这个存档位' : '让 AI 概括这个存档位打到什么程度了'"
          @click="analyze"
        >
          <span v-if="analyzing" class="spinner" aria-hidden="true" />
          <UiIcon v-else name="sparkle" />
        </button>
        <button
          class="icon"
          :disabled="busy || running.length > 0"
          :aria-label="`恢复「${slot.label}」到原始存档`"
          :title="running.length ? '游戏正在运行，先退出游戏' : `恢复：只把「${slot.label}」放回原始存档位置，别的不动`"
          @click="emit('restore')"
        >
          <UiIcon name="restore" />
        </button>
      </div>
    </div>
    <!-- 摘要正文占满整行放在标题下面，按钮留在上面标题行的右上角。 -->
    <div v-if="slot.analysis && openAnalysis" class="ai-card">
      <div class="ai-title">{{ slot.analysis.title }}</div>
      <div v-if="slot.analysis.items?.length" class="ai-items">
        <span v-for="(it, i) in slot.analysis.items" :key="i" class="ai-item">
          <span class="ai-item-label">{{ it.label }}</span>
          <span class="ai-item-value">{{ it.value }}</span>
        </span>
      </div>
      <p v-if="slot.analysis.summary" class="ai-summary">{{ slot.analysis.summary }}</p>
      <p class="ai-foot">
        AI 解读 · {{ slot.analysis.time || '—' }} · 把握：{{
          confidenceLabel[slot.analysis.confidence] ?? slot.analysis.confidence
        }}
        <span v-if="slot.analysis.notes" :title="slot.analysis.notes"> · 有说明</span>
      </p>
    </div>
  </div>
</template>
