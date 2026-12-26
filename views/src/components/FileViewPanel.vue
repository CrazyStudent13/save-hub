<script setup lang="ts">
// 一个文件点开之后的内容：按格式整理的摘要。认不出格式时说明一声，可以退回去看原始文字。
// 主界面的文件行和「单独恢复」的弹窗都用它。
import SaveSummary from './SaveSummary.vue'
import type { FileView } from '../api'

defineProps<{ view: FileView }>()
const emit = defineEmits<{ raw: [] }>()
</script>

<template>
  <div class="file-view">
    <p v-if="view.state === 'idle' || view.state === 'loading'" class="file-note">正在整理…</p>
    <p v-else-if="view.state === 'error'" class="file-note error">{{ view.error }}</p>
    <SaveSummary v-else-if="view.summary?.root" :summary="view.summary" />
    <template v-else>
      <p class="file-note">{{ view.summary?.note || '认不出这个文件的格式' }}</p>
      <button v-if="!view.rawWanted" class="link" @click="emit('raw')">看原始文字</button>
      <template v-else>
        <p v-if="view.textState === 'idle' || view.textState === 'loading'" class="file-note">正在认字…</p>
        <p v-else-if="view.textState === 'error'" class="file-note error">{{ view.textError }}</p>
        <p v-else-if="!view.text" class="file-note">这个文件里没有能认出来的文字。</p>
        <template v-else>
          <pre class="file-text">{{ view.text }}</pre>
          <p v-if="view.textMore" class="file-note">内容太多，只显示了开头一部分。</p>
        </template>
      </template>
    </template>
  </div>
</template>
