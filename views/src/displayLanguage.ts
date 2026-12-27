// 游戏名称的显示语言。改名按钮改过的名字优先，其次是当前语言的标题，最后回退到扫描名。
import { ref, watch } from 'vue'
import Pinyin from 'tiny-pinyin'
import type { Game } from './api'

const STORAGE_KEY = 'savehub.nameLanguage'
export const DEFAULT_NAME_LANGUAGE = 'schinese'

// 目前只开放这四种名称语言；本地缓存里别的语言标题仍然保留，以后可以再加进来。
export const NAME_LANGUAGES = ['schinese', 'tchinese', 'japanese', 'english']

export const languageLabel: Record<string, string> = {
  schinese: '简体中文',
  tchinese: '繁體中文',
  japanese: '日本語',
  english: 'English',
}

function readStoredLanguage(): string {
  try {
    const stored = localStorage.getItem(STORAGE_KEY)
    if (stored && NAME_LANGUAGES.includes(stored)) return stored
  } catch {
    // 读不到就用默认值。
  }
  return DEFAULT_NAME_LANGUAGE
}

export const nameLanguage = ref(readStoredLanguage())
export function setNameLanguage(value: string | null) {
  nameLanguage.value = value && NAME_LANGUAGES.includes(value) ? value : DEFAULT_NAME_LANGUAGE
}
watch(nameLanguage, (value) => {
  try {
    localStorage.setItem(STORAGE_KEY, value)
  } catch {
    // 存不了就只在这次运行里生效。
  }
})

// 界面上显示的游戏名：用户改过名字就用改过的，否则取当前语言标题，缺了回退到扫描名。
export function gameDisplayName(game: Game): string {
  if (game.nameEdited) return game.name
  return game.localizedNames?.[nameLanguage.value] || game.name
}

const pinyinReady = Pinyin.isSupported()
const nameCollator = new Intl.Collator('en', { sensitivity: 'base', numeric: true })

// 列表排序统一按 A-Z：中文转成拼音（不标声调），英文原样小写，日文等其它字符交给排序器兜底。
function sortText(name: string): string {
  const romanized = pinyinReady ? Pinyin.convertToPinyin(name, '', true) : name
  return romanized.toLowerCase()
}

export function compareGameNames(a: Game, b: Game): number {
  return nameCollator.compare(sortText(gameDisplayName(a)), sortText(gameDisplayName(b)))
}

// 搜索用：显示名、扫描名和所有语言的标题都能搜到。
export function gameNameSearchText(game: Game): string {
  return [gameDisplayName(game), game.name, ...Object.values(game.localizedNames ?? {})]
    .join('\n')
    .toLowerCase()
}

// 有这四种语言的本地化标题时才显示语言下拉；四个选项固定，缺标题的游戏回退到扫描名。
export function languageOptionsForGames(games: Game[]): { value: string; label: string }[] {
  const hasTitles = games.some((game) =>
    NAME_LANGUAGES.some((code) => (game.localizedNames?.[code] ?? '').trim() !== ''),
  )
  if (!hasTitles) return []
  return NAME_LANGUAGES.map((code) => ({ value: code, label: languageLabel[code] ?? code }))
}
