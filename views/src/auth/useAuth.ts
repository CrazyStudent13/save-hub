import { computed, reactive } from 'vue'
import { Service, errText } from '../api'
import type {
  AuthCaptchaView,
  AuthFailure,
  AuthLoginInput,
  AuthRememberedLogin,
  AuthRegisterConfigView,
  AuthRegisterInput,
  AuthState,
  AuthUser,
} from '../api'

// 和 internal/auth.DefaultBaseURL 保持一致；拿到 Go 返回的状态后会被实际值覆盖。
const INITIAL_BASE_URL = 'http://localhost:8081/api'

// 登录服务地址配置只在开发调试时出现；正式包（vite --mode production）隐藏入口，固定用内置地址。
export const authServiceConfigVisible = import.meta.env.MODE === 'development'

export const auth = reactive({
  baseUrl: INITIAL_BASE_URL,
  defaultBaseUrl: INITIAL_BASE_URL,
  signedIn: false,
  user: null as AuthUser | null,
  remembered: null as AuthRememberedLogin | null,
  ready: false,
})

export const authDisplayName = computed(() => {
  const user = auth.user
  if (!user) return ''
  return (user.nickName || user.userName || user.email || '').trim()
})

export function resolveAuthAvatarUrl(baseUrl: string, avatar: string): string {
  const raw = avatar.trim()
  if (!raw) return ''
  if (/^https?:\/\//i.test(raw)) return raw
  if (/^[a-z][a-z0-9+.-]*:/i.test(raw)) return ''
  let base: URL
  try {
    base = new URL(baseUrl)
  } catch {
    return ''
  }
  if (raw.startsWith('//')) return `${base.protocol}${raw}`
  return `${base.origin}${raw.startsWith('/') ? '' : '/'}${raw}`
}

export const authAvatarUrl = computed(() =>
  resolveAuthAvatarUrl(auth.baseUrl, auth.user?.avatar ?? ''),
)

function applyState(state: AuthState | null | undefined) {
  if (!state) return
  if (state.defaultBaseUrl) auth.defaultBaseUrl = state.defaultBaseUrl
  auth.baseUrl = state.baseUrl || auth.defaultBaseUrl
  auth.user = state.user ? { ...state.user, roles: state.user.roles ?? [] } : null
  auth.remembered = state.remembered ? { ...state.remembered } : null
  auth.signedIn = !!state.signedIn && !!auth.user
}

function failure(message: string): AuthFailure {
  return { code: 0, message, stopTime: '', stopReason: '' }
}

let initPromise: Promise<void> | null = null

export function initAuth(): Promise<void> {
  if (!initPromise) {
    initPromise = (async () => {
      try {
        applyState(await Service.GetAuthState())
        applyState(await Service.RestoreAuth())
      } catch {
        // 启动恢复失败不打扰用户，等真正登录时再报原因。
      } finally {
        auth.ready = true
      }
    })()
  }
  return initPromise
}

export async function refreshAuth(): Promise<void> {
  try {
    applyState(await Service.GetAuthState())
  } catch {
    // 刷新失败时保持当前界面状态。
  }
}

export async function login(input: AuthLoginInput): Promise<AuthFailure | null> {
  try {
    const result = await Service.AuthLogin(input)
    applyState(result?.state)
    return result?.error ?? null
  } catch (err) {
    return failure(errText(err))
  }
}

export async function register(input: AuthRegisterInput): Promise<AuthFailure | null> {
  try {
    const result = await Service.AuthRegister(input)
    return result?.error ?? null
  } catch (err) {
    return failure(errText(err))
  }
}

export async function sendEmailCode(email: string): Promise<AuthFailure | null> {
  try {
    const result = await Service.AuthSendEmailCode(email)
    return result?.error ?? null
  } catch (err) {
    return failure(errText(err))
  }
}

export async function fetchRegisterConfig(): Promise<AuthRegisterConfigView> {
  try {
    const result = await Service.AuthRegisterConfig()
    return {
      emailRegisterEnabled: !!result?.emailRegisterEnabled,
      failed: !!result?.failed,
      message: result?.message ?? '',
    }
  } catch (err) {
    return { emailRegisterEnabled: false, failed: true, message: errText(err) }
  }
}

export async function fetchCaptcha(username: string, register = false): Promise<AuthCaptchaView> {
  try {
    const result = await Service.AuthCaptcha(username, register)
    return {
      enabled: !!result?.enabled,
      image: result?.image ?? '',
      uuid: result?.uuid ?? '',
      failed: !!result?.failed,
      message: result?.message ?? '',
    }
  } catch (err) {
    return { enabled: false, image: '', uuid: '', failed: true, message: errText(err) }
  }
}

export async function setBaseUrl(raw: string): Promise<void> {
  await Service.SetAuthBaseURL(raw)
  applyState(await Service.GetAuthState())
}

export async function logout(): Promise<void> {
  await Service.AuthLogout()
  applyState(await Service.GetAuthState())
}
