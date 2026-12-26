<script setup lang="ts">
// 通用的对话框：不带输入框时是确认框，带输入框时是填写框。
// 值通过 v-model 传给父组件；点「确定」或按回车触发 confirm，点「取消」、按 Esc、点遮罩或叉触发 cancel。
// inputLabel 加 required 时，输入为空就禁用「确定」。
import { nextTick, onMounted, ref } from 'vue'
import DialogFrame from './DialogFrame.vue'

withDefaults(
  defineProps<{
    title: string
    message?: string
    confirmText?: string
    danger?: boolean
    inputLabel?: string
    placeholder?: string
    required?: boolean
  }>(),
  { confirmText: '确定', danger: false },
)

const value = defineModel<string>({ default: '' })
const emit = defineEmits<{ confirm: []; cancel: [] }>()

const input = ref<HTMLInputElement | null>(null)

// 弹出来就把焦点放进输入框并全选，方便直接改。
onMounted(async () => {
  await nextTick()
  input.value?.focus()
  input.value?.select()
})
</script>

<template>
  <DialogFrame :title="title" @close="emit('cancel')">
    <div class="modal-body">
      <p v-if="message" class="modal-message">{{ message }}</p>
      <form @submit.prevent="emit('confirm')">
        <label v-if="inputLabel" class="modal-field">
          <span>{{ inputLabel }}</span>
          <input ref="input" v-model="value" :placeholder="placeholder" />
        </label>
        <div class="modal-actions">
          <button type="button" @click="emit('cancel')">取消</button>
          <button
            type="submit"
            :class="danger ? 'danger solid' : 'primary'"
            :disabled="!!inputLabel && required && !value.trim()"
          >
            {{ confirmText }}
          </button>
        </div>
      </form>
    </div>
  </DialogFrame>
</template>
