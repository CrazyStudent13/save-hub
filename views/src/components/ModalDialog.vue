<script lang="ts">
export type DialogItem = string | { label: string; path: string }
// 下拉框的一个选项：value 是选中后交回去的值，label 是显示出来的字。
export type DialogOption = { value: string; label: string }
</script>

<script setup lang="ts">
// 通用的对话框：不带输入框时是确认框，带输入框时是填写框，带下拉选项时是单选框。
// 值通过 v-model 传给父组件，单选框交回的是选中选项的 value；点「确定」或按回车触发 confirm，
// 点「取消」、按 Esc、点遮罩或叉触发 cancel。
// inputLabel 加 required 时，输入为空就禁用「确定」。
import { nextTick, onMounted, ref } from 'vue'
import DialogFrame from './DialogFrame.vue'

withDefaults(
  defineProps<{
    title: string
    message?: string
    items?: DialogItem[]
    note?: string
    confirmText?: string
    danger?: boolean
    inputLabel?: string
    placeholder?: string
    required?: boolean
    options?: DialogOption[] // 给了选项就用下拉框代替输入框
  }>(),
  { confirmText: '确定', danger: false, items: () => [], note: '', options: () => [] },
)

const value = defineModel<string>({ default: '' })
const emit = defineEmits<{ confirm: []; cancel: []; openPath: [path: string] }>()

const field = ref<HTMLInputElement | HTMLSelectElement | null>(null)

// 弹出来就把焦点放进输入框（下拉框）并全选，方便直接改。
onMounted(async () => {
  await nextTick()
  field.value?.focus()
  if (field.value instanceof HTMLInputElement) field.value.select()
})
</script>

<template>
  <DialogFrame :title="title" :width="items.length ? '540px' : undefined" @close="emit('cancel')">
    <div class="modal-body">
      <p v-if="message" class="modal-message">{{ message }}</p>
      <ul v-if="items.length" class="modal-list">
        <li v-for="(item, index) in items" :key="index">
          <template v-if="typeof item === 'string'">{{ item }}</template>
          <template v-else
            ><span>{{ item.label }}</span><button
              type="button"
              class="modal-path"
              :title="`点击打开文件夹：${item.path}`"
              :aria-label="`打开文件夹：${item.path}`"
              @click="emit('openPath', item.path)"
            >{{ item.path }}</button></template
          >
        </li>
      </ul>
      <p v-if="note" class="modal-note">{{ note }}</p>
      <form @submit.prevent="emit('confirm')">
        <label v-if="inputLabel" class="modal-field">
          <span>{{ inputLabel }}</span>
          <select v-if="options.length" ref="field" v-model="value">
            <option v-for="option in options" :key="option.value" :value="option.value">{{ option.label }}</option>
          </select>
          <input v-else ref="field" v-model="value" :placeholder="placeholder" />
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
