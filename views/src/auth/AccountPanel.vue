<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { errText } from '../api'
import { useActionLock } from '../actionLock'
import { copyText } from '../clipboard'
import UiIcon from '../components/UiIcon.vue'
import { auth, authDisplayName, authServiceConfigVisible, logout, setBaseUrl } from './useAuth'

const emit = defineEmits<{
  notice: [message: string]
  error: [message: string]
}>()

const baseInput = ref(auth.baseUrl)
const { locked: saving, run: runSaveBase } = useActionLock()
const { locked: loggingOut, run: runLogout } = useActionLock()
const { run: runCopyEmail } = useActionLock({ minIntervalMs: 400 })

const email = computed(() => (auth.user?.email ?? '').trim())

async function copyEmail() {
  if (!email.value) return
  await runCopyEmail(async () => {
    if (await copyText(email.value)) {
      emit('notice', '已复制邮箱')
    } else {
      emit('error', '复制邮箱失败，请手动选中邮箱复制')
    }
  })
}

watch(
  () => auth.baseUrl,
  (value) => {
    baseInput.value = value
  },
  { immediate: true },
)

async function saveBase() {
  await runSaveBase(async () => {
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
    }
  })
}

function fillDefault() {
  baseInput.value = auth.defaultBaseUrl
}

async function onLogout() {
  await runLogout(async () => {
    try {
      await logout()
      emit('notice', '已退出登录')
    } catch (err) {
      emit('error', errText(err))
    }
  })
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

  <template v-if="auth.signedIn">
    <div class="setting-group">
      <div class="setting-label">邮箱</div>
      <div class="setting-value">
        <div class="account-info-row">
          <span class="account-info selectable">{{ email || '未绑定' }}</span>
          <button
            v-if="email"
            class="icon account-copy"
            title="复制邮箱"
            aria-label="复制邮箱"
            @click="copyEmail"
          >
            <UiIcon name="copy" />
          </button>
        </div>
      </div>
    </div>
    <div class="setting-group">
      <div class="setting-label">注册时间</div>
      <div class="setting-value">
        <div class="account-info selectable">{{ auth.user?.createTime || '未知' }}</div>
      </div>
    </div>
  </template>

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
