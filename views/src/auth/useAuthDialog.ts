import { reactive } from 'vue'

export type AuthMode = 'login' | 'register'

export const authDialog = reactive<{ open: boolean; mode: AuthMode }>({
  open: false,
  mode: 'login',
})

export function openAuthDialog(mode: AuthMode = 'login') {
  authDialog.mode = mode
  authDialog.open = true
}

export function closeAuthDialog() {
  authDialog.open = false
}
