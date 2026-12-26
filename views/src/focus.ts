// 把 Tab 键约束在一个容器里：焦点走到头就绕回来，弹窗用。挂在容器的 keydown 上。
import type { Ref } from 'vue'

export function trapFocus(container: Ref<HTMLElement | null>) {
  return function onKeydown(e: KeyboardEvent) {
    if (e.key !== 'Tab') return
    const root = container.value
    if (!root) return
    const focusable = Array.from(
      root.querySelectorAll<HTMLElement>('button, input, select, textarea, a[href], [tabindex]:not([tabindex="-1"])'),
    ).filter((el) => !('disabled' in el && el.disabled) && el.offsetParent !== null)
    if (!focusable.length) {
      e.preventDefault()
      root.focus()
      return
    }
    const first = focusable[0]
    const last = focusable[focusable.length - 1]
    const at = document.activeElement
    if (e.shiftKey && (at === first || at === root)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && at === last) {
      e.preventDefault()
      first.focus()
    }
  }
}
