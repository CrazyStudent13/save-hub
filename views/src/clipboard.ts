import { Clipboard } from '@wailsio/runtime'

// copyText 把一段文字写进系统剪贴板。桌面应用里先走 Wails 的原生剪贴板；
// 浏览器预览等没有宿主的场景，再退回 Web API 或临时文本框。
export async function copyText(text: string): Promise<boolean> {
  try {
    await Clipboard.SetText(text)
    return true
  } catch {
    // 不在 Wails 宿主里时继续试浏览器接口。
  }
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // 继续试老办法。
  }
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '0'
  area.style.left = '-9999px'
  document.body.appendChild(area)
  const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  area.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  area.remove()
  previous?.focus()
  return ok
}
