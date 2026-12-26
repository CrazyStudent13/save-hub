// 主题：把设置里的偏好换算成实际主题，写在根元素的 data-theme 上。
// style.css 里的深色变量只在 [data-theme='dark'] 时生效，跟系统的那一档由这里监听变化。
import { Service } from '../bindings/github.com/CrazyStudent13/save-hub/internal/service'

export type ThemePref = 'system' | 'light' | 'dark'

// 值和 Go 侧 config 的主题常量一致。
export const THEME_OPTIONS: { value: ThemePref; label: string }[] = [
  { value: 'system', label: '跟随系统' },
  { value: 'light', label: '浅色' },
  { value: 'dark', label: '深色' },
]

const media = window.matchMedia('(prefers-color-scheme: dark)')
let pref: ThemePref = 'system'

function isPref(v: string): v is ThemePref {
  return v === 'system' || v === 'light' || v === 'dark'
}

function effective(p: ThemePref): 'light' | 'dark' {
  if (p === 'system') return media.matches ? 'dark' : 'light'
  return p
}

function apply() {
  document.documentElement.dataset.theme = effective(pref)
}

// 系统切换深浅色时，只有「跟随系统」这一档会变。
media.addEventListener('change', apply)

// 启动时先按系统上一次的情况落一个值，免得内容画出来之后还闪一下别的颜色；
// 再把设置里记的偏好取回来。
export function initTheme() {
  apply()
  Service.GetSettings()
    .then((s) => {
      if (isPref(s.theme)) pref = s.theme
      apply()
    })
    .catch(() => {})
}

// setTheme 换偏好：先让界面立刻变，再交给 Go 侧保存。
export async function setTheme(next: ThemePref) {
  pref = next
  apply()
  await Service.SetTheme(next)
}
