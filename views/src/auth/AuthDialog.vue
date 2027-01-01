<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import DialogFrame from '../components/DialogFrame.vue'
import CaptchaField from './CaptchaField.vue'
import { useActionLock } from '../actionLock'
import {
  auth,
  authServiceConfigVisible,
  fetchCaptcha,
  fetchRegisterConfig,
  login,
  register,
  sendEmailCode,
} from './useAuth'
import { authDialog } from './useAuthDialog'
import {
  EMAIL_CODE_RE,
  EMAIL_RE,
  PASSWORD_HINT,
  cleanEmail,
  isPasswordComplexEnough,
  passwordStrength,
  stripNonDigits,
  stripSpaces,
} from './validation'
import type { AuthRegisterInput } from '../api'

const emit = defineEmits<{
  close: []
  notice: [message: string]
  error: [message: string]
  'open-account': []
}>()

const ACCOUNT_EXISTS_CODE = 602
const ACCOUNT_DISABLED_CODE = 603
const ACCOUNT_EXISTS_HINTS = ['注册账号已存在', '该邮箱已被其他账号使用', '该账号已注册']

const mode = computed(() => authDialog.mode)
const title = computed(() => (mode.value === 'login' ? '登录 SaveHub' : '注册 SaveHub'))
const serviceLabel = computed(() => {
  try {
    return new URL(auth.baseUrl).host
  } catch {
    return auth.baseUrl
  }
})

type FormField = 'email' | 'password' | 'confirm' | 'emailCode'

const form = reactive({
  email: '',
  password: '',
  confirm: '',
  emailCode: '',
})
const touched = reactive<Record<FormField, boolean>>({
  email: false,
  password: false,
  confirm: false,
  emailCode: false,
})
const blocked = ref<{ time: string; reason: string } | null>(null)
const { locked: submitting, run: runSubmit } = useActionLock()
const remember = ref(false)
const emailInput = ref<HTMLInputElement | null>(null)
const passwordInput = ref<HTMLInputElement | null>(null)

const captcha = reactive({
  enabled: false,
  image: '',
  uuid: '',
  code: '',
  codeTouched: false,
})
const { locked: captchaLoading, run: runCaptchaRefresh } = useActionLock()

const registerConfig = reactive({
  ready: false,
  emailRegisterEnabled: false,
  failed: false,
  message: '',
})
const configLoading = ref(false)
let registerConfigTask: Promise<boolean> | null = null

const registerCaptcha = reactive({
  image: '',
  uuid: '',
  code: '',
  codeTouched: false,
})
const { locked: registerCaptchaLoading, run: runRegisterCaptchaRefresh } = useActionLock()

const { locked: sendingCode, run: runSendEmailCode } = useActionLock()
const cooldown = ref(0)
let cooldownTimer: ReturnType<typeof setInterval> | null = null

const errors = computed<Record<FormField, string>>(() => ({
  email: !form.email.trim()
    ? '请输入邮箱'
    : EMAIL_RE.test(form.email.trim())
      ? ''
      : '邮箱格式不正确',
  password: !form.password
    ? '请输入密码'
    : form.password.length < 6
      ? '密码长度不能少于 6 位'
      : mode.value === 'register' && !isPasswordComplexEnough(form.password)
        ? '需包含数字、字母、特殊字符中的至少两类'
        : '',
  confirm:
    mode.value !== 'register'
      ? ''
      : !form.confirm
        ? '请再次输入密码'
        : form.confirm !== form.password
          ? '两次输入的密码不一致'
          : '',
  emailCode:
    mode.value !== 'register' || !registerConfig.ready || !registerConfig.emailRegisterEnabled
      ? ''
      : !form.emailCode.trim()
        ? '请输入邮箱验证码'
        : !EMAIL_CODE_RE.test(form.emailCode.trim())
          ? '验证码为 6 位数字'
          : '',
}))

function fieldError(field: FormField): string {
  return touched[field] ? errors.value[field] : ''
}

function stripInvalidEmailChars() {
  const cleaned = cleanEmail(form.email)
  if (cleaned !== form.email) form.email = cleaned
}

function stripSpacesField(field: 'password' | 'confirm') {
  const cleaned = stripSpaces(form[field])
  if (cleaned !== form[field]) form[field] = cleaned
}

function stripDigitsField() {
  const cleaned = stripNonDigits(form.emailCode)
  if (cleaned !== form.emailCode) form.emailCode = cleaned
}

function blockSpaceKey(event: KeyboardEvent) {
  if (event.key === ' ') event.preventDefault()
}

function trimField(field: FormField) {
  if (/^\s|\s$/.test(form[field])) form[field] = form[field].trim()
}

function onBlur(field: FormField) {
  trimField(field)
  touched[field] = true
}

const strength = computed(() => passwordStrength(form.password))
const strengthLabel = computed(() => ['太短了', '弱', '中', '强'][strength.value] ?? '')
function strengthBarClass(n: number) {
  return { on: strength.value >= n, [`lv-${strength.value}`]: strength.value >= n }
}

function resetCaptcha() {
  captcha.code = ''
  captcha.codeTouched = false
}

async function refreshCaptcha(keepVisibleOnError = false) {
  await runCaptchaRefresh(async () => {
    const info = await fetchCaptcha(form.email.trim(), false)
    if (info.failed) {
      if (keepVisibleOnError || captcha.enabled) {
        captcha.enabled = true
        captcha.image = ''
        captcha.uuid = ''
      }
      resetCaptcha()
      return
    }
    captcha.enabled = info.enabled
    captcha.image = info.image
    captcha.uuid = info.uuid
    resetCaptcha()
  })
}

async function refreshRegisterCaptcha() {
  await runRegisterCaptchaRefresh(async () => {
    const info = await fetchCaptcha(form.email.trim(), true)
    registerCaptcha.image = info.image
    registerCaptcha.uuid = info.uuid
    registerCaptcha.code = ''
    registerCaptcha.codeTouched = false
  })
}

// 正在读取时复用同一次请求，避免重复发接口或并发调用被当成失败。
function refreshRegisterConfig(reportError = false): Promise<boolean> {
  if (registerConfigTask) return registerConfigTask
  configLoading.value = true
  registerConfigTask = (async () => {
    try {
      const config = await fetchRegisterConfig()
      if (config.failed) {
        registerConfig.ready = false
        registerConfig.emailRegisterEnabled = false
        registerConfig.failed = true
        registerConfig.message = config.message || '注册方式加载失败，请稍后重试'
        if (reportError) emit('error', registerConfig.message)
        return false
      }
      registerConfig.emailRegisterEnabled = config.emailRegisterEnabled
      registerConfig.failed = false
      registerConfig.message = ''
      registerConfig.ready = true
      if (!registerConfig.emailRegisterEnabled) {
        await refreshRegisterCaptcha()
      }
      return true
    } finally {
      configLoading.value = false
      registerConfigTask = null
    }
  })()
  return registerConfigTask
}

function stopCooldown() {
  if (cooldownTimer) {
    clearInterval(cooldownTimer)
    cooldownTimer = null
  }
  cooldown.value = 0
}

function startCooldown(seconds: number) {
  stopCooldown()
  cooldown.value = seconds
  cooldownTimer = setInterval(() => {
    cooldown.value -= 1
    if (cooldown.value <= 0) stopCooldown()
  }, 1000)
}

function handleSendEmailCode() {
  return runSendEmailCode(async () => {
    touched.email = true
    if (errors.value.email) {
      emit('error', errors.value.email)
      return
    }
    const failure = await sendEmailCode(form.email.trim())
    if (failure) {
      emit('error', failure.message || '验证码发送失败，请稍后重试')
      return
    }
    emit('notice', '验证码已发送，请查收邮件')
    startCooldown(60)
  })
}

function resetForm() {
  form.email = ''
  form.password = ''
  form.confirm = ''
  form.emailCode = ''
  touched.email = false
  touched.password = false
  touched.confirm = false
  touched.emailCode = false
  blocked.value = null
  remember.value = false
  captcha.enabled = false
  captcha.image = ''
  captcha.uuid = ''
  resetCaptcha()
  stopCooldown()
  registerConfig.ready = false
  registerConfig.emailRegisterEnabled = false
  registerConfig.failed = false
  registerConfig.message = ''
  registerCaptcha.image = ''
  registerCaptcha.uuid = ''
  registerCaptcha.code = ''
  registerCaptcha.codeTouched = false
}

function applyRemembered() {
  const saved = auth.remembered
  if (!saved) return
  form.email = saved.username
  form.password = saved.password
  remember.value = true
}

function switchMode() {
  if (submitting.value) return
  authDialog.mode = authDialog.mode === 'login' ? 'register' : 'login'
  resetForm()
  if (authDialog.mode === 'login') {
    applyRemembered()
    void refreshCaptcha()
  } else {
    void refreshRegisterConfig(true)
  }
  void nextTick(() => emailInput.value?.focus())
}

async function doSubmit() {
  if (mode.value === 'register' && !registerConfig.ready) {
    const ok = await refreshRegisterConfig()
    if (!ok) {
      emit('error', registerConfig.message || '注册方式加载失败，请稍后重试')
      return
    }
  }

  touched.email = true
  touched.password = true
  touched.confirm = true
  touched.emailCode = true

  const firstError =
    errors.value.email || errors.value.password || errors.value.confirm || errors.value.emailCode
  if (firstError) {
    emit('error', firstError)
    return
  }

  if (mode.value === 'register') {
    if (!registerConfig.emailRegisterEnabled && !registerCaptcha.code.trim()) {
      registerCaptcha.codeTouched = true
      emit('error', '请输入验证码')
      return
    }
    const username = form.email.trim()
    const input: AuthRegisterInput = registerConfig.emailRegisterEnabled
      ? {
          username,
          password: form.password,
          email: username,
          emailCode: form.emailCode.trim(),
          code: '',
          uuid: '',
        }
      : {
          username,
          password: form.password,
          email: username,
          emailCode: '',
          code: registerCaptcha.code.trim(),
          uuid: registerCaptcha.uuid,
        }
    const failure = await register(input)
    if (!failure) {
      authDialog.mode = 'login'
      resetForm()
      form.email = username
      void refreshCaptcha()
      emit('notice', '注册成功，请登录')
      void nextTick(() => passwordInput.value?.focus())
      return
    }
    const isAccountExists =
      failure.code === ACCOUNT_EXISTS_CODE ||
      ACCOUNT_EXISTS_HINTS.some((hint) => failure.message.includes(hint))
    emit(
      'error',
      isAccountExists ? '该邮箱已注册，请直接登录' : failure.message || '注册失败，请稍后重试',
    )
    if (!registerConfig.emailRegisterEnabled) {
      // 图片验证码一次性使用，失败后需要换一张。
      await refreshRegisterCaptcha()
    }
    return
  }

  if (captcha.enabled && !captcha.code.trim()) {
    captcha.codeTouched = true
    emit('error', '请输入验证码')
    return
  }

  blocked.value = null
  const failure = await login({
    username: form.email.trim(),
    password: form.password,
    code: captcha.enabled ? captcha.code.trim() : '',
    uuid: captcha.enabled ? captcha.uuid : '',
    remember: remember.value,
  })
  if (!failure) {
    emit('notice', '登录成功')
    emit('close')
    return
  }
  if (failure.code === ACCOUNT_DISABLED_CODE) {
    blocked.value = { time: failure.stopTime || '', reason: failure.stopReason || '' }
    return
  }
  const errMsg = failure.message || '登录失败，请稍后重试'
  emit('error', errMsg)
  // 登录失败会累计错误次数，重取验证码状态；报错提到验证码时，拉取失败也保留重试入口。
  await refreshCaptcha(errMsg.includes('验证码'))
}

function handleSubmit() {
  return runSubmit(doSubmit)
}

onMounted(() => {
  resetForm()
  if (mode.value === 'login') {
    applyRemembered()
    void refreshCaptcha()
  } else {
    void refreshRegisterConfig(true)
  }
  void nextTick(() => emailInput.value?.focus())
})

onBeforeUnmount(() => {
  stopCooldown()
})
</script>

<template>
  <DialogFrame
    :title="title"
    :dismissible="mode === 'login'"
    width="400px"
    variant="auth-dialog"
    @close="emit('close')"
  >
    <form class="auth-body" novalidate @submit.prevent="handleSubmit">
      <div v-if="blocked" class="auth-blocked" role="alert">
        <p class="auth-blocked-title">账号已被停用</p>
        <p v-if="blocked.time">停用时间：{{ blocked.time }}</p>
        <p v-if="blocked.reason">停用原因：{{ blocked.reason }}</p>
        <p>如有疑问，请联系管理员申诉。</p>
      </div>

      <div class="auth-field">
        <input
          ref="emailInput"
          v-model="form.email"
          :class="{ invalid: !!fieldError('email') }"
          type="email"
          maxlength="50"
          placeholder="请输入邮箱"
          aria-label="邮箱"
          autocomplete="off"
          spellcheck="false"
          @input="stripInvalidEmailChars"
          @compositionend="stripInvalidEmailChars"
          @keydown="blockSpaceKey"
          @blur="onBlur('email')"
        />
        <p v-if="fieldError('email')" class="auth-tip">{{ errors.email }}</p>
      </div>

      <div class="auth-field">
        <input
          ref="passwordInput"
          v-model="form.password"
          :class="{ invalid: !!fieldError('password') }"
          type="password"
          maxlength="20"
          :placeholder="mode === 'register' ? '请设置登录密码' : '请输入登录密码'"
          aria-label="密码"
          autocomplete="off"
          @input="stripSpacesField('password')"
          @compositionend="stripSpacesField('password')"
          @keydown="blockSpaceKey"
          @blur="onBlur('password')"
        />
        <div v-if="mode === 'register' && form.password" class="auth-strength">
          <div class="auth-strength-bars">
            <span v-for="n in 3" :key="n" class="auth-strength-bar" :class="strengthBarClass(n)" />
          </div>
          <span class="auth-strength-label" :class="`strength-${strength}`">{{ strengthLabel }}</span>
        </div>
        <p v-if="mode === 'register' && !fieldError('password')" class="auth-hint">
          {{ PASSWORD_HINT }}
        </p>
        <p v-if="fieldError('password')" class="auth-tip">{{ errors.password }}</p>
      </div>

      <div v-if="mode === 'login'" class="auth-options">
        <label class="auth-remember">
          <input v-model="remember" type="checkbox" />
          <span>30 天内记住密码</span>
        </label>
        <button type="button" class="auth-switch" :disabled="submitting" @click="switchMode">
          注册
        </button>
      </div>

      <CaptchaField
        v-if="mode === 'login' && captcha.enabled"
        v-model="captcha.code"
        v-model:touched="captcha.codeTouched"
        :image="captcha.image"
        :loading="captchaLoading"
        @refresh="refreshCaptcha()"
      />

      <div v-if="mode === 'register'" class="auth-field">
        <input
          v-model="form.confirm"
          :class="{ invalid: !!fieldError('confirm') }"
          type="password"
          maxlength="20"
          placeholder="请再次输入密码"
          aria-label="确认密码"
          autocomplete="off"
          @input="stripSpacesField('confirm')"
          @compositionend="stripSpacesField('confirm')"
          @keydown="blockSpaceKey"
          @blur="onBlur('confirm')"
        />
        <p v-if="fieldError('confirm')" class="auth-tip">{{ errors.confirm }}</p>
      </div>

      <div v-if="mode === 'register' && !registerConfig.ready" class="auth-config-row">
        <template v-if="registerConfig.failed">
          <span class="auth-hint" :title="registerConfig.message">注册方式加载失败</span>
          <button
            type="button"
            class="auth-inline-btn"
            :disabled="configLoading"
            @click="refreshRegisterConfig(true)"
          >
            {{ configLoading ? '重试中…' : '重试' }}
          </button>
        </template>
        <span v-else class="auth-hint">正在读取注册方式…</span>
      </div>

      <CaptchaField
        v-if="mode === 'register' && registerConfig.ready && !registerConfig.emailRegisterEnabled"
        v-model="registerCaptcha.code"
        v-model:touched="registerCaptcha.codeTouched"
        :image="registerCaptcha.image"
        :loading="registerCaptchaLoading"
        @refresh="refreshRegisterCaptcha()"
      />

      <div
        v-if="mode === 'register' && registerConfig.ready && registerConfig.emailRegisterEnabled"
        class="auth-field"
      >
        <div class="auth-code-wrap">
          <input
            v-model="form.emailCode"
            :class="{ invalid: !!fieldError('emailCode') }"
            type="text"
            maxlength="6"
            placeholder="请输入邮箱验证码"
            aria-label="邮箱验证码"
            autocomplete="off"
            @input="stripDigitsField"
            @compositionend="stripDigitsField"
            @keydown="blockSpaceKey"
            @blur="onBlur('emailCode')"
          />
          <button
            type="button"
            class="auth-send-code"
            :disabled="submitting || sendingCode || cooldown > 0"
            @click="handleSendEmailCode"
          >
            {{ cooldown > 0 ? `${cooldown}s 后重发` : sendingCode ? '发送中…' : '获取验证码' }}
          </button>
        </div>
        <p v-if="fieldError('emailCode')" class="auth-tip">{{ errors.emailCode }}</p>
      </div>

      <button class="primary auth-submit" type="submit" :disabled="submitting">
        {{ submitting ? (mode === 'login' ? '登录中…' : '注册中…') : mode === 'login' ? '登录' : '注册' }}
      </button>
    </form>

    <footer v-if="authServiceConfigVisible || mode === 'register'" class="auth-foot">
      <button
        v-if="authServiceConfigVisible"
        type="button"
        class="auth-foot-btn"
        :title="`当前登录服务：${auth.baseUrl}（点击修改）`"
        :disabled="submitting"
        @click="emit('open-account')"
      >
        登录服务：{{ serviceLabel }}
      </button>
      <button
        v-if="mode === 'register'"
        type="button"
        class="auth-foot-btn accent"
        title="已有账号？去登录"
        :disabled="submitting"
        @click="switchMode"
      >
        登录
      </button>
    </footer>
  </DialogFrame>
</template>
