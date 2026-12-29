<script setup lang="ts">
import { ref, watch } from 'vue'
import { errText } from '../api'
import { auth, authDisplayName, authServiceConfigVisible, logout, setBaseUrl } from './useAuth'

const emit = defineEmits<{
  notice: [message: string]
  error: [message: string]
}>()

const baseInput = ref(auth.baseUrl)
const saving = ref(false)
const loggingOut = ref(false)

watch(
  () => auth.baseUrl,
  (value) => {
    baseInput.value = value
  },
  { immediate: true },
)

async function saveBase() {
  if (saving.value) return
  saving.value = true
  const wasSignedIn = auth.signedIn
  try {
    await setBaseUrl(baseInput.value)
    baseInput.value = auth.baseUrl
    emit(
      'notice',
      wasSignedIn && !auth.signedIn
        ? '登录服务地址已保存，原登录状态已清除，请重新登录'
        : '登录服务地址已保存',
    )
  } catch (err) {
    emit('error', errText(err))
  } finally {
    saving.value = false
  }
}

function fillDefault() {
  baseInput.value = auth.defaultBaseUrl
}

async function onLogout() {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    await logout()
    emit('notice', '已退出登录')
  } catch (err) {
    emit('error', errText(err))
  } finally {
    loggingOut.value = false
  }
}
</script>

<template>
  <div class="setting-group">
    <div class="setting-label">账号</div>
    <div class="setting-value">
      <template v-if="!auth.ready">
        <p class="setting-hint">正在确认登录状态…</p>
      </template>
      <template v-else-if="auth.signedIn">
        <div class="account-row">
          <div class="account-name selectable">{{ authDisplayName || '已登录' }}</div>
          <button :disabled="loggingOut" @click="onLogout">
            {{ loggingOut ? '登出中…' : '登出' }}
          </button>
        </div>
      </template>
      <template v-else>
        <p class="setting-hint">未登录。请从右上角账号入口登录或注册。</p>
      </template>
    </div>
  </div>

  <div v-if="authServiceConfigVisible" class="setting-group">
    <div class="setting-label">登录服务</div>
    <div class="setting-value">
      <div class="account-service-row">
        <input
          v-model="baseInput"
          type="text"
          :placeholder="auth.defaultBaseUrl"
          aria-label="登录服务地址"
          spellcheck="false"
          @keydown.enter="saveBase"
        />
        <button :disabled="saving" @click="saveBase">{{ saving ? '保存中…' : '保存' }}</button>
        <button
          :disabled="saving || baseInput === auth.defaultBaseUrl"
          title="填入默认登录服务地址"
          @click="fillDefault"
        >
          恢复默认
        </button>
      </div>
      <p class="setting-hint">
        默认 {{ auth.defaultBaseUrl }}。只填主机地址会自动补上 /api；更换服务地址会退出当前账号并清除本机记住的密码。
      </p>
    </div>
  </div>
</template>
