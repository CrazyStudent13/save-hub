<script setup lang="ts">
// 通用的对话框：不带输入框时是确认框，带输入框时是填写框。
// 值通过 v-model 传给父组件；点「确定」或按回车触发 confirm，点「取消」、按 Esc、点遮罩触发 cancel。
import { nextTick, onMounted, ref } from 'vue'

withDefaults(
  defineProps<{
    title: string
    message?: string
    confirmText?: string
    danger?: boolean
    inputLabel?: string
    placeholder?: string
  }>(),
  { confirmText: '确定', danger: false },
)

const value = defineModel<string>({ default: '' })
const emit = defineEmits<{ confirm: []; cancel: [] }>()

const dialog = ref<HTMLElement | null>(null)
const input = ref<HTMLInputElement | null>(null)

// 弹出来就把焦点放进去：有输入框落在输入框里，没有落在对话框上，好让 Esc 生效。
onMounted(async () => {
  await nextTick()
  ;(input.value ?? dialog.value)?.focus()
  input.value?.select()
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    emit('cancel')
  }
}
</script>

<template>
  <Teleport to="body">
    <div class="modal-mask" @keydown="onKeydown" @mousedown.self="emit('cancel')">
      <div ref="dialog" class="modal" role="dialog" aria-modal="true" :aria-label="title" tabindex="-1">
        <h3>{{ title }}</h3>
        <p v-if="message" class="modal-message">{{ message }}</p>
        <form @submit.prevent="emit('confirm')">
          <label v-if="inputLabel" class="modal-field">
            <span>{{ inputLabel }}</span>
            <input ref="input" v-model="value" :placeholder="placeholder" />
          </label>
          <div class="modal-actions">
            <button type="button" @click="emit('cancel')">取消</button>
            <button type="submit" :class="danger ? 'danger solid' : 'primary'">{{ confirmText }}</button>
          </div>
        </form>
      </div>
    </div>
  </Teleport>
</template>
