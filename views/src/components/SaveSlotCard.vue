<script setup lang="ts">
// 一个存档位卡片：名字、时间、文件数、大小；有 AI 解读就贴在卡片里。
import { ref, watch } from 'vue'
import { formatSize } from '../api'
import type { SaveSlotView } from '../api'

const props = defineProps<{ slot: SaveSlotView; busy: boolean; running: string[]; analyzing: boolean }>()
const emit = defineEmits<{ restore: []; analyze: [] }>()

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
          :disabled="busy || running.length > 0"
          :title="running.length ? '游戏正在运行，先退出游戏' : `只把「${slot.label}」放回游戏，别的不动`"
          @click="emit('restore')"
        >
          恢复
        </button>
        <button
          v-if="slot.analysis"
          :disabled="busy"
          :aria-expanded="openAnalysis"
          :title="openAnalysis ? '收起这个存档位的 AI 解读，结果还留着' : '把收起的 AI 解读再显示出来'"
          @click="openAnalysis = !openAnalysis"
        >
          {{ openAnalysis ? '收起解读' : '展开解读' }}
        </button>
        <button
          :disabled="busy || analyzing"
          :title="slot.analysis ? '重新让 AI 解读这个存档位' : '让 AI 概括这个存档位打到什么程度了'"
          @click="analyze"
        >
          {{ analyzing ? '解读中…' : slot.analysis ? '重新解读' : 'AI 解读' }}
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
