<script setup lang="ts">
const code = defineModel<string>({ required: true })
const touched = defineModel<boolean>('touched', { required: true })

const props = defineProps<{
  image: string
  loading: boolean
}>()

const emit = defineEmits<{
  refresh: []
}>()

function refresh() {
  if (props.loading) return
  emit('refresh')
}
</script>

<template>
  <div class="auth-field">
    <div class="auth-captcha-row">
      <input
        v-model="code"
        :class="{ invalid: touched && !code.trim() }"
        type="text"
        maxlength="5"
        placeholder="请输入验证码"
        aria-label="验证码"
        autocomplete="off"
        @blur="touched = true"
      />
      <img
        v-if="image"
        class="auth-captcha-img"
        :src="image"
        alt="验证码"
        title="看不清？点击刷新"
        @click="refresh"
      />
      <div
        v-else
        class="auth-captcha-img auth-captcha-retry"
        :title="loading ? '验证码加载中' : '验证码加载失败，点击重试'"
        @click="refresh"
      >
        {{ loading ? '加载中…' : '加载失败，点击重试' }}
      </div>
    </div>
    <p v-if="touched && !code.trim()" class="auth-tip">请输入验证码</p>
  </div>
</template>
