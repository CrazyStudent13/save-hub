<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { errText } from '../api'
import { auth, authDisplayName, authServiceConfigVisible, logout, setBaseUrl } from './useAuth'
import { openAuthDialog } from './useAuthDialog'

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

const accountDetails = computed(() => {
  const user = auth.user
  if (!user) return []
  const seen = new Set([authDisplayName.value])
  const lines: string[] = []
  for (const [label, value] of [
    ['账号', user.userName],
    ['邮箱', user.email],
  ] as const) {
    const text = value.trim()
    if (!text || seen.has(text)) continue
    seen.add(text)
    lines.push(`${label}：${text}`)
  }
  return lines
})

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
        <div class="account-summary">
          <div class="account-name selectable">{{ authDisplayName || '已登录' }}</div>
          <div v-for="line in accountDetails" :key="line" class="setting-hint selectable">
            {{ line }}
          </div>
        </div>
        <p class="setting-hint">
          已登录当前账号。云端备份和分享在后续版本接入，本地备份仍保存在这台电脑上。
        </p>
        <div class="setting-actions">
          <button :disabled="loggingOut" @click="onLogout">
            {{ loggingOut ? '退出中…' : '退出登录' }}
          </button>
        </div>
      </template>
      <template v-else>
        <p>登录账号后，后续版本可以把存档备份到云端、分享给其他玩家。本地备份功能不需要登录。</p>
        <div class="setting-actions">
          <button class="primary" @click="openAuthDialog('login')">登录</button>
          <button @click="openAuthDialog('register')">注册</button>
        </div>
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
