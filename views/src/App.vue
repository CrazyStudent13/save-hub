<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { Events } from '@wailsio/runtime'
import AddGameDialog from './components/AddGameDialog.vue'
import GameDetail from './components/GameDetail.vue'
import GameList from './components/GameList.vue'
import ModalDialog, { type DialogItem, type DialogOption } from './components/ModalDialog.vue'
import SettingsDialog, { type SettingsPage } from './components/SettingsDialog.vue'
import CategoryManager from './components/CategoryManager.vue'
import CategoryMenu from './components/CategoryMenu.vue'
import ContextMenu, { type MenuItem } from './components/ContextMenu.vue'
import FileRestoreDialog from './components/FileRestoreDialog.vue'
import FilterDropdown from './components/FilterDropdown.vue'
import UiIcon from './components/UiIcon.vue'
import AuthDialog from './auth/AuthDialog.vue'
import { auth, authAvatarUrl, authDisplayName, initAuth, refreshAuth } from './auth/useAuth'
import { authDialog, closeAuthDialog, openAuthDialog } from './auth/useAuthDialog'
import { useActionLock, useActionLockGroup } from './actionLock'
import { initTheme } from './theme'
import { Service, currentSnapshotIn, emptyFileView, errText, formatSize, normalizeGame, platformLabel } from './api'
import {
  compareGameNames,
  gameDisplayName,
  gameNameSearchText,
  languageOptionsForGames,
  nameLanguage,
  setNameLanguage,
} from './displayLanguage'
import type {
  CategoryView,
  FileView,
  Game,
  LaunchResult,
  LocationView,
  SaveLayoutState,
  SaveFilesState,
  SaveSlotView,
  SettingsView,
  SnapshotFile,
  SnapshotView,
  StorageInfo,
} from './api'

const games = ref<Game[]>([])
const selectedId = ref<string | null>(null)
const avatarFailed = ref(false)
watch(authAvatarUrl, () => {
  avatarFailed.value = false
})
const authAvatarInitial = computed(() => {
  const first = Array.from(authDisplayName.value.trim())[0]
  return first ? first.toUpperCase() : '?'
})
const query = ref('')
const { locked: busy, run: withLock } = useActionLock()
// 详情页和弹窗里的小按钮、菜单项：同一个动作两次触发至少隔 500ms，进行中也直接跳过。
const { run: guardAction } = useActionLockGroup(500)
// 打开文件夹会拉起系统窗口，冷却放长一点；连续点会一直顺延，直到停手再点才重新打开。
const { run: guardOpenPath } = useActionLockGroup(1000)
const loadError = ref('')
const storage = ref<StorageInfo | null>(null)
// 所有存放位置，跟着 storage 一起取回来；游戏详情里的「移动到…」要用。
const locations = computed<LocationView[]>(() => storage.value?.locations ?? [])
const settingsOpen = ref(false)
const settingsPage = ref<SettingsPage>('storage')
const settings = ref<SettingsView | null>(null)
const languageOptions = computed(() => languageOptionsForGames(games.value))
const nameLanguageModel = computed<string | null>({
  get: () => nameLanguage.value,
  set: (value) => setNameLanguage(value),
})

// ---- 筛选 ----
const categories = ref<CategoryView[]>([])
// null 是全部分类，空串是未分类，其他是分类名。
const catFilter = ref<string | null>(null)
// null 是全部状态；installed、uninstalled、unknown 和 Go 侧的 InstallState 一致。
const statusFilter = ref<string | null>(null)
// null 是全部联机方式；online、hybrid、single 三种值。它是独立于自定义分类的另一条筛选。
const modeFilter = ref<string | null>(null)
// null 是全部来源；其他值是安装平台键，空串是未识别平台。
const sourceFilter = ref<string | null>(null)
const catMgrOpen = ref(false)
// 列表行上右键弹出的菜单和它里面的「设置分类」面板。
const rowMenu = ref<{ x: number; y: number; game: Game } | null>(null)
const rowCatMenu = ref<{ x: number; y: number; game: Game } | null>(null)

const selected = computed(() => games.value.find((g) => g.id === selectedId.value) ?? null)
// 三种联机方式（网游 / 含联机 / 纯单机）的数量，按全库算，给左侧联机方式筛选用。
const onlineCount = computed(() => games.value.filter((g) => g.playMode === 'online').length)
const hybridCount = computed(() => games.value.filter((g) => g.playMode === 'hybrid').length)
const singleCount = computed(() => games.value.length - onlineCount.value - hybridCount.value)
// 没挂任何自定义分类的游戏数，按全库算。联机方式独立于自定义分类，不占玩家的分类。
const uncategorizedCount = computed(() => games.value.filter((g) => !g.categories.length).length)
// 三种安装状态的数量，按全库算，给筛选下拉用。
function countInstallState(state: string): number {
  return games.value.filter((g) => g.installState === state).length
}
const installedCount = computed(() => countInstallState('installed'))
const uninstalledCount = computed(() => countInstallState('uninstalled'))
const unknownCount = computed(() => countInstallState('unknown'))
// 各安装平台的游戏数，按全库算，给左侧来源筛选用。平台名单本地维护在 api.ts 的 platformLabel；
// 认不出平台的游戏归到空串这一组。
const platformCounts = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = { '': 0 }
  for (const key of Object.keys(platformLabel)) counts[key] = 0
  for (const g of games.value) {
    const key = g.platform && Object.prototype.hasOwnProperty.call(platformLabel, g.platform) ? g.platform : ''
    counts[key]++
  }
  return counts
})

// 选中的来源在库里已经没有游戏（被删除或清理掉）时退回全部来源，避免筛不出东西却看不出原因。
watch(platformCounts, (counts) => {
  if (sourceFilter.value !== null && !counts[sourceFilter.value]) sourceFilter.value = null
})

// 状态、联机方式、分类、来源平台和搜索框一起作用后的列表，左侧显示的就是它。
const shownGames = computed(() => {
  const matched = games.value.filter((g) => {
    if (statusFilter.value !== null && g.installState !== statusFilter.value) return false
    if (modeFilter.value === 'online' && g.playMode !== 'online') return false
    if (modeFilter.value === 'hybrid' && g.playMode !== 'hybrid') return false
    if (modeFilter.value === 'single' && (g.playMode === 'online' || g.playMode === 'hybrid')) return false
    if (sourceFilter.value !== null) {
      const platform = g.platform && Object.prototype.hasOwnProperty.call(platformLabel, g.platform) ? g.platform : ''
      if (platform !== sourceFilter.value) return false
    }
    if (catFilter.value === null) return true
    if (catFilter.value === '') return g.categories.length === 0
    return g.categories.includes(catFilter.value)
  })
  const q = query.value.trim().toLowerCase()
  const filtered = !q
    ? matched
    : matched.filter(
        (g) =>
          gameNameSearchText(g).includes(q) ||
          g.registryKey.toLowerCase().includes(q) ||
          g.path.toLowerCase().includes(q) ||
          playModeText(g).includes(q) ||
          g.categories.some((c) => c.toLowerCase().includes(q)),
      )
  return filtered.slice().sort(compareGameNames)
})

// 三种联机方式的显示名；没列入已知网游/含联机名单的按纯单机处理。
function playModeText(g: Game): string {
  if (g.playMode === 'online') return '网游'
  if (g.playMode === 'hybrid') return '含联机'
  return '纯单机'
}

// 有没有任一条筛选或搜索生效，给「没有匹配的游戏」时候的一键清除用。
const hasActiveFilters = computed(
  () =>
    !!query.value.trim() ||
    statusFilter.value !== null ||
    modeFilter.value !== null ||
    sourceFilter.value !== null ||
    catFilter.value !== null,
)

function clearFilters() {
  query.value = ''
  statusFilter.value = null
  modeFilter.value = null
  sourceFilter.value = null
  catFilter.value = null
}

// 筛选条件变化后，当前选中的游戏不在结果里时改选第一款；没有匹配就清空选中。
watch(shownGames, (list) => {
  if (!selectedId.value || !list.some((g) => g.id === selectedId.value)) {
    selectedId.value = list[0]?.id ?? null
  }
})

// 换了游戏，右边详情回到最上面；不然上一款的滚动位置会带给下一款。
const contentEl = ref<HTMLElement | null>(null)
watch(selectedId, () => {
  if (contentEl.value) contentEl.value.scrollTop = 0
})

async function reloadCategories() {
  categories.value = (await Service.ListCategories()) ?? []
}

// ---- 提示条 ----
const toast = reactive({
  text: '',
  kind: 'info' as 'info' | 'error',
  timer: undefined as ReturnType<typeof setTimeout> | undefined,
})

function notify(text: string, kind: 'info' | 'error' = 'info') {
  clearTimeout(toast.timer)
  toast.text = text
  toast.kind = kind
  // 出错的原因要用户读懂，多留一会儿；带后续操作提示的句子也长，同样多留一会儿。
  toast.timer = setTimeout(() => (toast.text = ''), kind === 'error' ? 8000 : text.length > 24 ? 6500 : 4000)
}

// ---- 对话框 ----
type AskOptions = {
  title: string
  message?: string
  items?: DialogItem[]
  note?: string
  confirmText?: string
  danger?: boolean
  inputLabel?: string
  value?: string
  placeholder?: string
  required?: boolean
  options?: DialogOption[] // 给了就用下拉框让用户从里面选一个，拿到的是选中项的 value
}

const dialog = reactive({
  open: false,
  title: '',
  message: '',
  items: [] as DialogItem[],
  note: '',
  confirmText: '确定',
  danger: false,
  inputLabel: '',
  placeholder: '',
  value: '',
  required: false,
  options: [] as DialogOption[],
})
let answerDialog: ((value: string | null) => void) | null = null

// ask 弹出对话框等用户回应：点「确定」得到输入的值（确认框是空串），取消得到 null。
// 已有对话框时再弹，先把上一个按取消收掉，免得留下永不返回的等待。
function ask(options: AskOptions): Promise<string | null> {
  if (dialog.open) closeDialog(null)
  Object.assign(
    dialog,
    {
      message: '',
      items: [],
      note: '',
      confirmText: '确定',
      danger: false,
      inputLabel: '',
      placeholder: '',
      value: '',
      required: false,
      options: [],
    },
    options,
    { open: true },
  )
  return new Promise((resolve) => {
    answerDialog = resolve
  })
}

function closeDialog(value: string | null) {
  dialog.open = false
  answerDialog?.(value)
  answerDialog = null
}

// ---- 数据 ----
async function load() {
  const list = await Service.ListGames()
  games.value = (list ?? []).map(normalizeGame)
  // 选中的游戏不在可见列表里了（被移除了，或者被搜索条件筛掉了），就改选可见的第一个。
  if (!shownGames.value.some((g) => g.id === selectedId.value)) {
    selectedId.value = shownGames.value[0]?.id ?? null
  }
  storage.value = await Service.Storage()
}

// 启动：先把库里已有的游戏列出来，窗口和列表不用等嗅探。随后紧接着嗅探一遍，新发现的
// 游戏等嗅探完了再补进列表——嗅探要把各个盘的目录翻一遍，放在列表前面会拖慢启动。
async function start() {
  const loaded = await withLock(async () => {
    try {
      await Promise.all([load(), reloadCategories()])
      loadError.value = ''
      return true
    } catch (err) {
      loadError.value = errText(err)
      return false
    }
  })
  if (!loaded) return
  // 存档库打不开或者是只读的就不嗅探了，它要往库里写；只读的原因已经挂在顶上，不用再报一次错。
  if (loadError.value || storage.value?.notice) return
  await run(async () => {
    const result = await Service.Refresh()
    return result.added ? `嗅探到 ${result.added} 款新游戏` : ''
  })
}

// run 包住每一个要动数据的操作：进行中禁用按钮，做完刷新列表；失败时把 Go 那边写的原因告诉用户。
// action 返回一句话就弹出来提示用户。只认字符串：绑定函数返回的是 Promise 对象，不能当成文字弹出来。
// 自己返回做成没做成：有的操作做成了要顺手关掉弹窗。
async function run(action: () => Promise<unknown>): Promise<boolean> {
  const ok = await withLock(async () => {
    try {
      const message = await action()
      await load()
      if (typeof message === 'string' && message) notify(message)
      return true
    } catch (err) {
      notify(errText(err), 'error')
      // 失败也要把列表和存储状态拉回来：清理做到一半失败这类场景，界面上得跟磁盘对得上。
      await load().catch(() => {})
      return false
    }
  })
  return ok ?? false
}

// ---- 列表宽度 ----
// 左边列表的宽度靠中间的分隔条拖：现在的宽度就是最小值，最宽到它的 1.5 倍。
// 拖好的宽度记在本机，下次打开还是这个宽度；双击分隔条恢复默认。
const SIDEBAR_DEFAULT = 260
const SIDEBAR_MAX = 390
const sidebarWidthKey = 'savehub.sidebarWidth'

function clampSidebarWidth(width: number): number {
  return Math.round(Math.min(SIDEBAR_MAX, Math.max(SIDEBAR_DEFAULT, width)))
}

function readSidebarWidth(): number {
  const saved = Number(localStorage.getItem(sidebarWidthKey))
  return Number.isFinite(saved) && saved > 0 ? clampSidebarWidth(saved) : SIDEBAR_DEFAULT
}

const sidebarWidth = ref(readSidebarWidth())
const dragging = ref(false)
let dragStartX = 0
let dragStartWidth = SIDEBAR_DEFAULT

function onDragStart(e: PointerEvent) {
  // 只认鼠标左键，右键留给列表行的菜单。
  if (e.button !== 0) return
  dragging.value = true
  dragStartX = e.clientX
  dragStartWidth = sidebarWidth.value
  // 抓住指针：拖得再快、移出分隔条，事件也一直送到这里。
  try {
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  } catch {
    // 抓不住也能拖，只是鼠标移出分隔条后要跟得上才生效。
  }
}

function onDragMove(e: PointerEvent) {
  if (!dragging.value) return
  sidebarWidth.value = clampSidebarWidth(dragStartWidth + e.clientX - dragStartX)
}

function onDragEnd(e: PointerEvent) {
  if (!dragging.value) return
  dragging.value = false
  ;(e.currentTarget as HTMLElement).releasePointerCapture(e.pointerId)
  localStorage.setItem(sidebarWidthKey, String(sidebarWidth.value))
}

function onSplitterDblClick() {
  sidebarWidth.value = SIDEBAR_DEFAULT
  localStorage.setItem(sidebarWidthKey, String(SIDEBAR_DEFAULT))
}

// ---- 键盘 ----
// ↑/↓ 在可见列表里换选中的游戏；Ctrl+F 跳到搜索框。
// 焦点在输入框里、或有弹窗和面板开着的时候，方向键不动。
function onKeydown(e: KeyboardEvent) {
  if (e.ctrlKey && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'f') {
    e.preventDefault()
    const search = document.getElementById('game-search') as HTMLInputElement | null
    search?.focus()
    search?.select()
    return
  }
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
  const el = e.target as HTMLElement | null
  if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT')) return
  if (
    dialog.open ||
    settingsOpen.value ||
    authDialog.open ||
    catMgrOpen.value ||
    fileRestore.value ||
    rowMenu.value ||
    rowCatMenu.value
  ) {
    return
  }
  const list = shownGames.value
  if (!list.length) return
  e.preventDefault()
  const at = list.findIndex((g) => g.id === selectedId.value)
  const next =
    e.key === 'ArrowDown' ? Math.min(at + 1, list.length - 1) : Math.max(at - 1, 0)
  selectedId.value = list[at === -1 ? 0 : next].id
  void nextTick(scrollSelectedToView)
}

// 键盘换到看不见的行时把它带进列表视野；分类树里同一款可能在多个组里，看到任意一行就够了。
function scrollSelectedToView() {
  const list = document.querySelector('.game-list')
  if (!list || !selectedId.value) return
  const rows = Array.from(
    document.querySelectorAll<HTMLElement>(`.game-item[data-game-id="${CSS.escape(selectedId.value)}"]`),
  )
  if (!rows.length) return
  const view = list.getBoundingClientRect()
  const visible = rows.some((row) => {
    const rect = row.getBoundingClientRect()
    return rect.top >= view.top && rect.bottom <= view.bottom
  })
  if (!visible) rows[0].scrollIntoView({ block: 'nearest' })
}

// 键盘监听挂在 window 上：点过的列表行不是可聚焦的元素，焦点还在 body 上，事件不会经过 .app。
let offFileDrop: (() => void) | undefined
let offInstallMove: (() => void) | undefined
// 把游戏本体搬进游戏位置的进度百分比；不搬时为 null，详情页据此显示或隐藏。
const moveProgress = ref<number | null>(null)
onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  window.addEventListener('dragenter', onDragEnter)
  window.addEventListener('dragleave', onDragLeave)
  window.addEventListener('drop', onFileDragEnd)
  offFileDrop = Events.On('savehub:file-drop', onFileDrop)
  offInstallMove = Events.On('savehub:install-move', (ev: { data?: unknown }) => {
    moveProgress.value = typeof ev.data === 'number' ? ev.data : null
  })
  initTheme()
  start()
  void initAuth()
  runningTimer = setInterval(() => {
    if (!document.hidden) pollRunning()
  }, runningPollMs)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  window.removeEventListener('dragenter', onDragEnter)
  window.removeEventListener('dragleave', onDragLeave)
  window.removeEventListener('drop', onFileDragEnd)
  offFileDrop?.()
  offInstallMove?.()
  clearInterval(runningTimer)
})

// ---- 运行状态 ----
// 「谁在运行」只在整表刷新时才算一遍，游戏从外面启动了或者退出了，列表上的绿色不会自己变。
// 所以定时只查这一件事：Go 侧只看进程表和文件占用，不碰存档目录，很轻；结果直接改到列表上。
// 窗口最小化的时候不打扰；查不了就保持原样，等下一轮。
const runningPollMs = 3000
let runningTimer: ReturnType<typeof setInterval> | undefined

async function pollRunning() {
  try {
    const running = (await Service.RunningGames()) ?? {}
    for (const g of games.value) g.running = running[g.id] ?? []
  } catch {
    // 这一轮查不到就算了，下一轮再试。
  }
}

// ---- 工具栏 ----
async function onRefresh() {
  await guardAction('refresh', () =>
    run(async () => {
      const result = await Service.Refresh()
      return result.added ? `重新嗅探完毕，新发现 ${result.added} 款游戏` : '重新嗅探完毕，没有新发现'
    }),
  )
}

// ---- 添加游戏 ----
// 「添加游戏」弹窗：把游戏文件夹拖进虚线框（或者选一个），确认启动程序，点「添加」才真正写库。
// 存档目录不用玩家填：Go 侧按引擎的通用规矩先挑一个，挑不到先按游戏目录算，所以加完要提醒一句。
const addOpen = ref(false)
const addInitial = ref('') // 打开时就带着的游戏文件夹（从主窗口拖进来的）
const addDialog = ref<InstanceType<typeof AddGameDialog> | null>(null)

function onAddGame() {
  addInitial.value = ''
  addOpen.value = true
}

async function onAddGameConfirm(choice: { folder: string; launchExe: string; saveDir: string }) {
  await run(async () => {
    const res = await Service.AddGameFromFolder(choice.folder, choice.launchExe, choice.saveDir)
    const game = normalizeGame(res.game)
    const name = gameDisplayName(game)
    selectedId.value = game.id
    addOpen.value = false
    if (res.existed) {
      const filled: string[] = []
      if (res.filledInstallDir) filled.push('安装目录')
      if (res.filledLaunchExe) filled.push('启动程序')
      return filled.length
        ? `「${name}」本来就在列表里，补上了${filled.join('和')}`
        : `「${name}」本来就在列表里，没有改动`
    }
    if (res.saveDirFrom === 'folder') {
      return `已添加「${name}」。没找到它的存档目录，先按游戏目录算，不对就在详情页点「改位置…」`
    }
    return `已添加「${name}」`
  })
}

// ---- 拖放 ----
// 从资源管理器拖文件进来：路径先由 Wails 的运行时交给 Go，Go 只留下文件夹和主程序 exe
// （换成它所在的文件夹）再转回来，其他文件会被丢掉（见 main.go）。
// 弹窗开着就交给弹窗填上；没开着就打开弹窗。拖到主区域上时盖一层提示，真正接文件的还是 main。
const fileDrag = ref(false)
let dragDepth = 0

function onFileDrop(ev: { data?: unknown }) {
  const files = (ev.data as { files?: string[] | null } | null | undefined)?.files
  const path = files?.[0]
  if (!path) {
    // 拖进来的全是 exe 以外的文件，Go 那边已经把它们丢掉了。
    notify('请拖游戏文件夹进来，或者游戏的主程序 exe', 'error')
    return
  }
  if (addOpen.value) addDialog.value?.setFolder(path)
  else {
    addInitial.value = path
    addOpen.value = true
  }
}

function onDragEnter(e: DragEvent) {
  if (!e.dataTransfer?.types.includes('Files')) return
  dragDepth++
  fileDrag.value = true
}

function onDragLeave() {
  // 非文件拖拽（拖选文字之类）也会冒出 dragleave：计数别减成负数，减到 0 才收起遮罩。
  if (dragDepth > 0) dragDepth--
  if (dragDepth === 0) fileDrag.value = false
}

function onFileDragEnd() {
  dragDepth = 0
  fileDrag.value = false
}

// ---- 设置 ----
async function loadSettings() {
  settings.value = await Service.GetSettings()
}

function openSettings(page: SettingsPage) {
  settingsPage.value = page
  settingsOpen.value = true
  loadSettings().catch((err) => notify(errText(err), 'error'))
}

function openAccountSettingsFromAuth() {
  closeAuthDialog()
  openSettings('account')
}

// 外观之类的改动只要把设置本身刷新一遍就行，不用动游戏列表。
function refreshSettings() {
  loadSettings().catch((err) => notify(errText(err), 'error'))
}

// 同步规则改了之后，每款游戏「能不能同步资料」的标记跟着变，列表和设置都要刷新。
async function onSyncRulesChanged() {
  try {
    await Promise.all([loadSettings(), load()])
  } catch (err) {
    notify(errText(err), 'error')
  }
}

// 存放位置换过之后：照新启动一次的规矩重新嗅探一遍，再刷新列表和设置。
async function onStorageChanged() {
  await withLock(async () => {
    try {
      // 嗅探失败不拦着后面的刷新，列表照常读新位置。
      await Service.Refresh().catch((err) => notify(errText(err), 'error'))
      await load()
      loadError.value = ''
      settings.value = await Service.GetSettings()
    } catch (err) {
      notify(errText(err), 'error')
    }
  })
}

// ---- 游戏级操作 ----
// 打开文件夹：同一个路径连续点击只打开一次；不同路径互不影响。
function openPath(path: string) {
  return guardOpenPath(`open-path:${path}`, () => run(() => Service.OpenPath(path)))
}

// 启动游戏。Steam 游戏和名字对得上的直接启动。名字对不上、安装目录里又有好几个 exe 时，Go 侧
// 不启动，先把猜的那个交上来：弹框让玩家选，选中的记下来以后都用它。启动可能把游戏标成「已确认」，
// 所以启动过就刷新一遍列表。
async function onLaunch(game: Game) {
  const name = gameDisplayName(game)
  const started = `已尝试启动「${name}」，游戏窗口可能要等几秒才出来`
  await guardAction(`launch:${game.id}`, async () => {
    let result: LaunchResult | undefined
    try {
      result = await withLock(() => Service.LaunchGame(game.id))
    } catch (err) {
      notify(errText(err), 'error')
      return
    }
    if (!result) return
    if (!result.guess) {
      await run(async () => started)
      return
    }
    const choice = await ask({
      title: '启动哪个程序',
      message: `没找到名字和「${name}」对得上的程序，SaveHub 本来会启动「${result.exe}」。确认要运行哪一个：`,
      inputLabel: '启动程序',
      options: (result.exes ?? []).map((exe) => ({ value: exe, label: exe })),
      value: result.exe,
      note: '选中的程序会被记住，以后点「启动」都运行它。要改用「更多操作 → 指定启动程序…」。',
      confirmText: '启动',
    })
    if (choice === null) return
    await run(async () => {
      await Service.SetLaunchExe(game.id, choice)
      await Service.LaunchGame(game.id)
      return `已尝试启动「${name}」（${choice}），游戏窗口可能要等几秒才出来`
    })
  })
}

async function onRenameGame(game: Game) {
  await guardAction(`rename:${game.id}`, async () => {
    const currentName = gameDisplayName(game)
    const name = await ask({ title: '重命名游戏', inputLabel: '名称', value: currentName, required: true })
    if (name === null || name === currentName) return
    await run(() => Service.RenameGame(game.id, name))
  })
}

async function onPushGameInfo(game: Game) {
  if (!auth.signedIn) {
    notify('请先登录账号后再推送资料', 'error')
    return
  }
  const name = gameDisplayName(game)
  const ok = await guardAction(`push-info:${game.id}`, () =>
    run(async () => {
      const res = await Service.PushGameInfo(game.id)
      const filled = res.enriched ? '，已补齐远端空字段' : ''
      if (res.status === 'matched') return `已推送「${name}」：远端资料一致${filled}`
      if (res.status === 'conflict') {
        const remote = res.remoteName ? `，远端名称为「${res.remoteName}」` : ''
        return `已推送「${name}」：与远端资料不一致${remote}${filled}，本地原版已保留`
      }
      if (res.status === 'created') return `已推送「${name}」：已收录到远端游戏库`
      if (res.status === 'unmatched') return `已推送「${name}」：远端游戏库暂未收录`
      return `已推送「${name}」`
    }),
  )
  if (!ok) await refreshAuth()
}

async function onPushSteamLibraryInfo() {
  if (!auth.signedIn) {
    notify('请先登录账号后再同步 Steam 库游戏资料', 'error')
    return
  }
  const ok = await guardAction('push-steam', () =>
    run(async () => {
      const res = await Service.PushSteamLibraryInfo()
      const breakdown: string[] = []
      if (res.skippedNotInstalled) breakdown.push(`未安装 ${res.skippedNotInstalled}`)
      if (res.skippedIncomplete) breakdown.push(`资料不完整 ${res.skippedIncomplete}`)
      const other = res.skipped - res.skippedNotInstalled - res.skippedIncomplete
      if (other > 0) breakdown.push(`其他 ${other}`)
      const detail = breakdown.length ? `（${breakdown.join('，')}）` : ''
      const skipped = res.skipped ? `，跳过 ${res.skipped} 款${detail}` : ''
      return `已同步本机 Steam 库 ${res.total} 款游戏资料：一致 ${res.matched}，冲突 ${res.conflict}，新收录 ${res.created}，未收录 ${res.unmatched}，补齐资料 ${res.enriched}${skipped}`
    }),
  )
  if (!ok) await refreshAuth()
}

async function onSetExe(game: Game) {
  await guardAction(`set-exe:${game.id}`, async () => {
    const value = await ask({
      title: '设置游戏进程名',
      message:
        'SaveHub 靠进程判断游戏是不是在运行：程序在游戏的安装目录里就算，不在的话看名字对不对得上这里填的。\n填游戏主程序的名字，多个用逗号分开，没写 .exe 的会自动补上。留空则只按安装目录判断。',
      inputLabel: '进程名',
      value: game.exeNames.join(', '),
      placeholder: '例如 hollow_knight.exe',
    })
    if (value === null || value === game.exeNames.join(', ')) return
    await run(() => Service.SetExeNames(game.id, value))
  })
}

// 手动指定安装目录：嗅探猜不出安装位置的游戏，用户自己指一次，
// 之后「装没装」的判断和「启动」按钮就以它为准。
async function onSetInstallDir(game: Game) {
  await guardAction(`set-install-dir:${game.id}`, () =>
    run(async () => {
      const path = await Service.PickInstallDir()
      if (!path) return
      await Service.SetInstallDir(game.id, path)
      return `已把「${gameDisplayName(game)}」的安装目录设为 ${path}`
    }),
  )
}

// 指定启动程序：列出安装目录顶层能选的程序让玩家挑，挑中的记下来；选「自动判断」就清掉。
async function onSetLaunchExe(game: Game) {
  const name = gameDisplayName(game)
  await guardAction(`set-launch-exe:${game.id}`, async () => {
    let plan: LaunchResult | undefined
    try {
      plan = await withLock(() => Service.LaunchChoices(game.id))
    } catch (err) {
      notify(errText(err), 'error')
      return
    }
    if (!plan) return
    const answer = await ask({
      title: '指定启动程序',
      message: plan.guess
        ? `没找到名字和「${name}」对得上的程序，现在点「启动」会先问你。`
        : `自动判断会选「${plan.exe}」。`,
      inputLabel: '启动程序',
      options: [
        { value: '', label: '自动判断（名字对得上的优先，其次最大的）' },
        ...(plan.exes ?? []).map((exe) => ({ value: exe, label: exe })),
      ],
      value: plan.picked ? plan.exe : '',
      note: '以后点「启动」都运行选中的程序。',
    })
    if (answer === null) return
    await run(async () => {
      await Service.SetLaunchExe(game.id, answer)
      return answer
        ? `已把「${name}」的启动程序设为 ${answer}`
        : `「${name}」回到自动判断启动程序`
    })
  })
}

// 手动指定存档目录：嗅探按引擎猜的位置不对时（比如存档其实在游戏安装目录里），
// 用户自己指一次，之后的备份和恢复都以它为准。
async function onSetSaveDir(game: Game) {
  await guardAction(`set-save-dir:${game.id}`, () =>
    run(async () => {
      const path = await Service.PickFolder()
      if (!path) return
      await Service.SetGameSaveDir(game.id, path)
      return `已把「${gameDisplayName(game)}」的存档目录设为 ${path}`
    }),
  )
}

// 把游戏本体一键搬进游戏位置（common）：复制、逐文件校验、记录改好之后才删旧文件夹。
// 搬动期间这款游戏不能备份、恢复；进度百分比由 Go 侧经事件推过来，详情页上显示。
async function onMoveInstall(game: Game) {
  const name = gameDisplayName(game)
  await guardAction(`move-install:${game.id}`, async () => {
    if (!settings.value) settings.value = await Service.GetSettings().catch(() => null)
    const target = settings.value?.gamesDir?.path || '游戏位置'
    const answer = await ask({
      title: `把「${name}」搬到游戏位置`,
      message: `整个游戏文件夹会搬进游戏位置（${target}）：先复制、逐文件校验，记录改好之后才删旧文件夹。`,
      note: '搬动期间这款游戏不能备份、恢复，不要关掉 SaveHub。桌面快捷方式会失效；个别游戏把安装路径写死在配置里，搬完可能要重装或修配置。大游戏可能要几分钟。',
      confirmText: '搬过去',
    })
    if (answer === null) return
    moveProgress.value = 0
    try {
      await run(async () => {
        const result = await Service.MoveInstallToGamesDir(game.id)
        const text = `已经把「${name}」搬到 ${result.path}`
        return result.warning ? `${text}。${result.warning}` : `${text}。`
      })
    } finally {
      moveProgress.value = null
    }
  })
}

// 把一款游戏的备份存档挪到别的存放位置。只有一个位置（或者别的都打不开）时，先引导去设置里添加。
async function onMoveBackup(game: Game) {
  const name = gameDisplayName(game)
  await guardAction(`move-backup:${game.id}`, async () => {
    const others = locations.value.filter((loc) => loc.id !== game.locationId && !loc.missing)
    if (!others.length) {
      const go = await ask({
        title: '还没有别的存放位置',
        message:
          locations.value.length > 1
            ? '别的存放位置现在都打不开，先到「设置 → 存储」里看看。'
            : '现在只有一个存放位置。想把这款游戏的备份存档分开放，先添加一个存放位置。',
        confirmText: '去设置',
      })
      if (go !== null) openSettings('storage')
      return
    }
    const count = game.snapshots.length
    const target = await ask({
      title: `移动「${name}」的备份存档`,
      message: '选一个要移动到的存放位置：',
      inputLabel: '存放位置',
      options: others.map((loc) => ({
        value: loc.id,
        label: loc.free >= 0 ? `${loc.path}（剩余 ${formatSize(loc.free)}）` : loc.path,
      })),
      value: others[0].id,
      note: count
        ? `会把 ${count} 份备份存档搬过去，逐份核对无误后才删原位置的文件。移动期间不要关掉 SaveHub。`
        : '这款游戏还没有备份存档，只记下以后存到这里。',
      confirmText: '移动',
    })
    if (target === null) return
    const to = locations.value.find((loc) => loc.id === target)
    await run(async () => {
      const result = await Service.MoveGame(game.id, target)
      const text = result.moved
        ? `已经把「${name}」的 ${result.moved} 份备份存档搬到 ${to?.path ?? ''}`
        : `「${name}」之后的备份存档会存到 ${to?.path ?? ''}`
      return result.warning ? `${text}。${result.warning}` : `${text}。`
    })
  })
}

async function onRemoveGame(game: Game) {
  const count = game.snapshots.length
  const name = gameDisplayName(game)
  await guardAction(`remove-game:${game.id}`, async () => {
    const answer = await ask({
      title: '从列表移除游戏',
      message: count
        ? `移除「${name}」，并删除 SaveHub 里的 ${count} 份备份存档。`
        : `移除「${name}」？`,
      note: '不会删除本地存档，之后可重新添加。',
      confirmText: count ? '移除并删除备份' : '从列表移除',
      danger: true,
    })
    if (answer === null) return
    await run(async () => {
      await Service.RemoveGame(game.id, count > 0)
    })
  })
}

async function onPurgeGame(game: Game) {
  const name = gameDisplayName(game)
  const installed = game.installState === 'installed'
  const items: DialogItem[] = []
  if (game.registryKey) {
    items.push(`注册表存档：HKCU\\${game.registryKey}（注册表没有回收站，直接删除）`)
    if (game.path) items.push({ label: '日志目录：', path: game.path })
  } else {
    if (game.path) items.push({ label: '存档目录：', path: game.path })
    for (const extra of game.extraPaths) items.push({ label: '额外目录：', path: extra })
  }
  items.push(
    game.snapshots.length
      ? `SaveHub 的 ${game.snapshots.length} 份备份、记录与缓存（直接删除）`
      : 'SaveHub 的记录与缓存（直接删除）',
  )
  await guardAction(`purge:${game.id}`, async () => {
    const answer = await ask({
      title: installed ? '删除存档与备份' : '清理残留数据',
      message: installed ? `删除「${name}」的存档和备份：` : `清理「${name}」的残留数据：`,
      items,
      note: installed
        ? '存档目录放进回收站，删错了可以还原；SaveHub 的备份直接删除。只删除存档和备份，不卸载游戏；卸载请到 Steam 等平台。'
        : '只清理残留数据，不删除安装目录。存档目录放进回收站，删错了可以还原；SaveHub 的备份直接删除。',
      confirmText: installed ? '删除存档与备份' : '清理残留',
      danger: true,
    })
    if (answer === null) return
    await run(async () => {
      const res = await Service.PurgeGame(game.id)
      const parts: string[] = []
      if (res.deletedDirs?.length) parts.push(`${res.deletedDirs.length} 个存档目录放进回收站`)
      if (res.removedRegistry) parts.push('删除注册表存档')
      if (res.removedSnapshots) parts.push(`删除 ${res.removedSnapshots} 份备份存档`)
      if (!parts.length) parts.push('删除游戏记录')
      return `${installed ? '已删除存档与备份' : '已清理残留'}「${name}」：${parts.join('，')}`
    })
  })
}

// ---- 分类 ----
// 把 names 按分类总名单的顺序排好（Go 侧存的时候也是这么排的）。
function orderNames(names: string[]): string[] {
  return names
    .slice()
    .sort((a, b) => categories.value.findIndex((c) => c.name === a) - categories.value.findIndex((c) => c.name === b))
}

// 给一款游戏设分类。只改这一款，不做整列表的刷新——分类的事不必把每个存档目录重新统计一遍；
// 但分类的计数（下拉框和面板里带的）要跟着刷新一遍，这个只是读一遍索引，不扫目录。
async function onSetCategories(game: Game, names: string[]) {
  try {
    await Service.SetGameCategories(game.id, names)
    game.categories = orderNames(names)
    await reloadCategories()
  } catch (err) {
    notify(errText(err), 'error')
  }
}

// 分类名单变了之后，把每款游戏挂的名字跟着改一遍。patch 返回 null 表示把这个标签摘掉。
function patchCategories(patch: (names: string[]) => string[]) {
  for (const g of games.value) {
    g.categories = patch(g.categories)
  }
}

async function categoryOp(action: () => Promise<unknown>, patch?: () => void) {
  try {
    await action()
    patch?.()
    await reloadCategories()
  } catch (err) {
    notify(errText(err), 'error')
  }
}

function onCreateCategory(name: string) {
  categoryOp(() => Service.CreateCategory(name))
}

function onRenameCategory(oldName: string, name: string) {
  categoryOp(
    () => Service.RenameCategory(oldName, name),
    () => {
      patchCategories((names) => names.map((n) => (n === oldName ? name : n)))
      if (catFilter.value === oldName) catFilter.value = name
    },
  )
}

function onDeleteCategory(name: string) {
  categoryOp(
    () => Service.DeleteCategory(name),
    () => {
      patchCategories((names) => names.filter((n) => n !== name))
      if (catFilter.value === name) catFilter.value = null
    },
  )
}

function onMoveCategory(name: string, up: boolean) {
  categoryOp(() => Service.MoveCategory(name, up))
}

// 列表行上右键弹出的菜单里都有什么。菜单打开时同时选中这一行，右边详情和菜单说的是同一款游戏。
function onRowMenu(game: Game, x: number, y: number) {
  selectedId.value = game.id
  rowMenu.value = { x, y, game }
}

function rowMenuItems(game: Game): MenuItem[] {
  const items: MenuItem[] = [
    {
      label: '设置分类…',
      action: () => {
        if (rowMenu.value) rowCatMenu.value = { x: rowMenu.value.x, y: rowMenu.value.y, game }
      },
    },
    { label: '重命名…', action: () => onRenameGame(game) },
  ]
  if (!game.registryKey) {
    items.push({
      label: '打开原始存档位置',
      disabled: !game.present,
      action: () => openPath(game.path),
    })
  }
  items.push({ label: '从列表移除…', danger: true, action: () => onRemoveGame(game) })
  return items
}

// ---- 存档 ----
// 同步存档：把游戏此刻的整个存档目录存成当前备份；上一份当前备份会进留底。
async function onSync(game: Game) {
  await guardAction(`sync:${game.id}`, () =>
    run(async () => {
      const result = await Service.SyncBackup(game.id)
      if (result.status === 'unchanged') return '原始存档没有变化，无需重复备份'
      return result.running?.length
        ? '已同步存档，但游戏可能正在运行，备份可能不完整'
        : '已同步存档'
    }),
  )
}

// 当前备份里的文件。主界面的「存档」直接一行一个文件：点恢复只放回那一个文件，点摘要看里面大概存了什么。
const currentSnapshot = computed(() => (selected.value ? currentSnapshotIn(selected.value) ?? null : null))
const saveFiles = reactive<SaveFilesState>({
  files: [],
  listState: 'idle',
  listError: '',
  open: '',
  view: emptyFileView(),
})
// 当前备份按「游戏里的存档位」整理后的样子，以及每个存档位的 AI 解读状态。
const saveSlots = reactive<SaveLayoutState>({ state: 'idle', error: '', slots: [], other: [], slotLimit: 0 })
const analyzing = reactive<Record<string, boolean>>({})
let saveFilesSeq = 0
let saveViewSeq = 0

function clearFileView() {
  saveViewSeq++
  saveFiles.open = ''
  saveFiles.view = emptyFileView()
}

async function loadCurrentFiles() {
  const game = selected.value
  const snap = currentSnapshot.value
  const seq = ++saveFilesSeq
  saveFiles.files = []
  saveFiles.listError = ''
  saveSlots.state = 'idle'
  saveSlots.error = ''
  saveSlots.slots = []
  saveSlots.other = []
  saveSlots.slotLimit = 0
  for (const k of Object.keys(analyzing)) delete analyzing[k]
  clearFileView()
  if (!game || !snap) {
    saveFiles.listState = 'idle'
    return
  }
  if (snap.missing) {
    saveFiles.listState = 'error'
    saveFiles.listError = '备份存档文件丢失，列不出里面的存档'
    saveSlots.state = 'error'
    saveSlots.error = '备份存档文件丢失，列不出里面的存档'
    return
  }
  saveFiles.listState = 'loading'
  saveSlots.state = 'loading'
  try {
    const layout = (await Service.SnapshotSaves(game.id, snap.id)) ?? { slots: [], other: [], slotLimit: 0 }
    if (seq !== saveFilesSeq) return
    saveSlots.slots = (layout.slots ?? []).map((slot) => ({
      ...slot,
      files: slot.files ?? [],
      analysis: slot.analysis ? { ...slot.analysis, items: slot.analysis.items ?? [] } : null,
    }))
    saveSlots.other = layout.other ?? []
    saveSlots.slotLimit = layout.slotLimit ?? 0
    saveSlots.state = 'ready'
  } catch (err) {
    if (seq !== saveFilesSeq) return
    saveSlots.state = 'error'
    saveSlots.error = errText(err)
  }
  try {
    const files = (await Service.SnapshotFiles(game.id, snap.id)) ?? []
    if (seq !== saveFilesSeq) return
    saveFiles.files = files
    saveFiles.listState = 'ready'
  } catch (err) {
    if (seq !== saveFilesSeq) return
    saveFiles.listState = 'error'
    saveFiles.listError = errText(err)
  }
}

// 选中的游戏换了，或者当前备份换了，就去读它里面的文件列表。
watch(
  () =>
    selected.value && currentSnapshot.value
      ? `${selected.value.id}:${currentSnapshot.value.id}:${currentSnapshot.value.missing ? 'missing' : 'ok'}`
      : '',
  () => {
    void loadCurrentFiles()
  },
)

// 点一个文件的「摘要」：按格式整理出「字段 → 值」。认不出格式的，Go 侧会说明一声，不算错。
async function onShowFileSummary(file: string) {
  const game = selected.value
  const snap = currentSnapshot.value
  if (!game || !snap) return
  await guardAction(`summary:${game.id}:${snap.id}:${file}`, async () => {
    if (saveFiles.open === file) {
      clearFileView()
      return
    }
    const seq = ++saveViewSeq
    saveFiles.open = file
    saveFiles.view = { ...emptyFileView(), state: 'loading' }
    try {
      const result = await Service.SnapshotFileSummary(game.id, snap.id, file)
      if (seq !== saveViewSeq || saveFiles.open !== file) return
      saveFiles.view.summary = result ?? null
      saveFiles.view.state = 'ready'
    } catch (err) {
      if (seq !== saveViewSeq || saveFiles.open !== file) return
      saveFiles.view.state = 'error'
      saveFiles.view.error = errText(err)
    }
  })
}

// 认不出格式的文件，用户想看看原始文字。
async function onShowFileRaw() {
  const game = selected.value
  const snap = currentSnapshot.value
  const file = saveFiles.open
  if (!game || !snap || !file) return
  await guardAction(`file-raw:${game.id}:${snap.id}:${file}`, async () => {
    const seq = saveViewSeq
    const view = saveFiles.view
    view.rawWanted = true
    view.text = ''
    view.textMore = false
    view.textState = 'loading'
    view.textError = ''
    try {
      const result = await Service.SnapshotFileText(game.id, snap.id, file)
      if (seq !== saveViewSeq || saveFiles.view !== view) return
      view.text = result?.text ?? ''
      view.textMore = result?.truncated ?? false
      view.textState = 'ready'
    } catch (err) {
      if (seq !== saveViewSeq || saveFiles.view !== view) return
      view.textState = 'error'
      view.textError = errText(err)
    }
  })
}

async function onRestoreSaveFile(game: Game, file: string) {
  const snap = currentSnapshotIn(game)
  if (!snap) return
  await guardAction(`restore-file:${game.id}:${snap.id}:${file}`, async () => {
    const answer = await ask({
      title: '恢复这个存档',
      message: `用备份存档里的「${file}」覆盖原始存档里的同名文件？\n恢复前会先把当前的原始存档自动备份一份，不会丢。`,
      confirmText: '恢复',
      danger: true,
    })
    if (answer === null) return
    await run(async () => {
      const result = await Service.RestoreFiles(game.id, snap.id, [file])
      return (result.warning || `已把「${file}」放回原始存档位置`) + (result.keptId ? '，恢复前的原始存档已自动备份' : '')
    })
  })
}

// AI 解读一个存档位：把结果放回对应卡片；失败时把 Go 那边的原因弹出来。
async function analyzeSlot(gameId: string, snapshotId: string, slotKey: string): Promise<boolean> {
  if (analyzing[slotKey]) return false
  analyzing[slotKey] = true
  try {
    const result = await Service.AnalyzeSlot(gameId, snapshotId, slotKey)
    if (selected.value?.id === gameId && currentSnapshot.value?.id === snapshotId) {
      const slot = saveSlots.slots.find((s) => s.key === slotKey)
      if (slot) slot.analysis = result ? { ...result, items: result.items ?? [] } : null
    }
    return true
  } catch (err) {
    notify(errText(err), 'error')
    return false
  } finally {
    analyzing[slotKey] = false
  }
}

async function onAnalyzeSlot(slotKey: string) {
  const game = selected.value
  const snap = currentSnapshot.value
  if (!game || !snap) return
  await guardAction(`analyze-slot:${game.id}:${slotKey}`, () => analyzeSlot(game.id, snap.id, slotKey))
}

// 一次把所有还没解读的存档位挨个交给 AI（串行，太快容易撞限流）。出错了就停下。
async function onAnalyzeAll() {
  const game = selected.value
  const snap = currentSnapshot.value
  if (!game || !snap) return
  await guardAction(`analyze-all:${game.id}:${snap.id}`, async () => {
    for (const slot of [...saveSlots.slots]) {
      // 整排的「AI 解读全部」只解读手动存档位；自动存档在展开后的卡片上单独点。
      if (slot.auto || slot.analysis) continue
      if (selected.value?.id !== game.id || currentSnapshot.value?.id !== snap.id) return
      if (!(await analyzeSlot(game.id, snap.id, slot.key))) return
    }
  })
}

// 恢复一个存档位：把它名下的全部文件一起放回游戏，别的不动；同样先自动留底。
async function onRestoreSlot(game: Game, slot: SaveSlotView) {
  const snap = currentSnapshotIn(game)
  if (!snap) return
  await guardAction(`restore-slot:${game.id}:${snap.id}:${slot.key}`, async () => {
    const answer = await ask({
      title: '恢复这个存档',
      message: `用备份存档里的「${slot.label}」放回原始存档位置？会把这个存档位的 ${slot.fileCount} 个文件放回原始存档，别的不动。\n恢复前会先把当前的原始存档自动备份一份，不会丢。`,
      confirmText: '恢复',
      danger: true,
    })
    if (answer === null) return
    await run(async () => {
      const result = await Service.RestoreFiles(game.id, snap.id, slot.files)
      return (result.warning || `已把「${slot.label}」放回原始存档位置`) + (result.keptId ? '，恢复前的原始存档已自动备份' : '')
    })
  })
}

// ---- 快照 ----
async function onRestore(game: Game, snap: SnapshotView) {
  const where = snap.slotId ? '当前备份存档' : '这份旧备份存档'
  const target = game.registryKey ? '注册表存档位置' : '原始存档位置'
  const what = game.registryKey ? 'PlayerPrefs' : '原始存档'
  await guardAction(`restore:${game.id}:${snap.id}`, async () => {
    const answer = await ask({
      title: '全部恢复',
      message: `把${where}（${snap.time}）整套放回${target}，覆盖现在的全部${what}？\n恢复前会先把当前的${what}自动备份一份，不会丢。`,
      confirmText: '全部恢复',
      danger: true,
    })
    if (answer === null) return
    await run(async () => {
      const result = await Service.Restore(game.id, snap.id)
      return (
        result.warning ||
        (game.registryKey ? '已全部恢复到注册表存档' : '已全部恢复到原始存档')
      ) + (result.keptId ? '，恢复前的原始存档已自动备份' : '')
    })
  })
}

async function onDeleteSnapshot(game: Game, snap: SnapshotView) {
  const where = snap.slotId ? '当前备份存档' : '这份旧备份存档'
  await guardAction(`delete-snapshot:${game.id}:${snap.id}`, async () => {
    const answer = await ask({
      title: '删除备份存档',
      message: `删除${where}（${snap.time}）？删除后无法恢复。`,
      confirmText: '删除',
      danger: true,
    })
    if (answer === null) return
    await run(() => Service.DeleteSnapshot(game.id, snap.id))
  })
}

async function onClearKept(game: Game) {
  const count = game.snapshots.filter((s) => !s.slotId).length
  await guardAction(`clear-kept:${game.id}`, async () => {
    const answer = await ask({
      title: '清空旧备份存档',
      message: `删除「${gameDisplayName(game)}」的全部 ${count} 份旧备份存档？当前备份存档不受影响。删除后无法恢复。`,
      confirmText: '清空',
      danger: true,
    })
    if (answer === null) return
    await run(() => Service.ClearKept(game.id))
  })
}

// ---- 单独恢复 ----
// 「单独恢复…」的弹窗：列出一份备份里的文件，挑一个放回游戏。打开的时候才去读包里的文件清单。
const fileRestore = ref<{ gameId: string; snap: SnapshotView; where: string } | null>(null)
const fileList = ref<SnapshotFile[]>([])
const fileListState = ref<'loading' | 'ready' | 'error'>('loading')
const fileListError = ref('')
// 弹窗里选中的文件的摘要；认不出格式时退回去看原始文字。点一个文件才去读，只读不写。
const fileView = ref<FileView>(emptyFileView())
let fileViewSeq = 0
// 弹窗开着的时候，游戏还在不在运行要以列表里此刻的状态为准（每三秒会刷新一遍）。
const fileRestoreGame = computed(() => games.value.find((g) => g.id === fileRestore.value?.gameId) ?? null)

function resetFileView() {
  fileViewSeq++
  fileView.value = emptyFileView()
}

async function onPickFile(file: string) {
  const target = fileRestore.value
  if (!target) return
  const seq = ++fileViewSeq
  const stale = () => seq !== fileViewSeq || fileRestore.value?.snap.id !== target.snap.id
  fileView.value = { ...emptyFileView(), state: 'loading' }
  // 后面改的是 fileView.value 本身（响应式代理），改赋进去的那个原始对象界面不会跟着更新。
  const view = fileView.value
  try {
    const result = await Service.SnapshotFileSummary(target.gameId, target.snap.id, file)
    if (stale()) return
    view.summary = result ?? null
    view.state = 'ready'
    if (result?.root) return
    // 认不出格式：这里是为了认文件，直接退回去看原始文字。
    view.rawWanted = true
    view.textState = 'loading'
    const text = await Service.SnapshotFileText(target.gameId, target.snap.id, file)
    if (stale()) return
    view.text = text?.text ?? ''
    view.textMore = text?.truncated ?? false
    view.textState = 'ready'
  } catch (err) {
    if (stale()) return
    if (view.rawWanted) {
      view.textState = 'error'
      view.textError = errText(err)
    } else {
      view.state = 'error'
      view.error = errText(err)
    }
  }
}

async function openFileRestore(game: Game, snap: SnapshotView) {
  await guardAction(`restore-files:${game.id}:${snap.id}`, async () => {
    const where = snap.slotId ? '当前备份存档' : '这份旧备份存档'
    fileRestore.value = { gameId: game.id, snap, where }
    fileList.value = []
    fileListState.value = 'loading'
    fileListError.value = ''
    resetFileView()
    try {
      const files = (await Service.SnapshotFiles(game.id, snap.id)) ?? []
      // 读清单的这会儿用户可能已经关了弹窗，或者换了一份备份。
      if (fileRestore.value?.snap.id === snap.id) {
        fileList.value = files
        fileListState.value = 'ready'
      }
    } catch (err) {
      if (fileRestore.value?.snap.id === snap.id) {
        fileListState.value = 'error'
        fileListError.value = errText(err)
      }
    }
  })
}

function closeFileRestore() {
  fileRestore.value = null
  resetFileView()
}

async function onRestoreFile(file: string) {
  const target = fileRestore.value
  const game = fileRestoreGame.value
  if (!target || !game) return
  await guardAction(`restore-picked:${game.id}:${target.snap.id}:${file}`, async () => {
    const done = await run(async () => {
      const result = await Service.RestoreFiles(game.id, target.snap.id, [file])
      return (result.warning || `已把「${file}」放回原始存档位置`) + (result.keptId ? '，恢复前的原始存档已自动备份' : '')
    })
    // 放回去了就关掉弹窗；没放回去就留着，原因在提示条里，改一改还能再试。
    if (done) closeFileRestore()
  })
}
</script>

<template>
  <div class="app">
    <header class="toolbar">
      <span class="brand">SaveHub</span>
      <span
        v-if="storage?.count"
        class="toolbar-meta"
        :title="`备份存档存放位置：${locations.map((loc) => loc.path).join('、') || storage.root}`"
      >
        {{ storage.count }} 份备份存档 · {{ formatSize(storage.used) }}
      </span>
      <span class="toolbar-spacer" />
      <span v-if="busy" class="busy"><span class="spinner" aria-hidden="true" />处理中…</span>
      <div v-if="languageOptions.length" class="toolbar-language">
        <UiIcon name="globe" class="toolbar-language-icon" />
        <FilterDropdown
          v-model="nameLanguageModel"
          :options="languageOptions"
          aria-label="切换游戏名称的显示语言"
        />
      </div>
      <button :disabled="busy || !!storage?.notice" title="重新在本机找一遍存档目录" @click="onRefresh">重新嗅探</button>
      <button :disabled="busy" title="把没扫到的游戏加进来：拖进游戏文件夹，确认启动程序" @click="onAddGame">添加游戏</button>
      <button
        class="icon"
        :disabled="busy"
        title="同步本机已安装且资料完整的 Steam 游戏资料到远端（需要登录，规则见 设置 → 同步 → 游戏信息同步）"
        aria-label="同步 Steam 游戏资料"
        @click="onPushSteamLibraryInfo"
      >
        <UiIcon name="upload" />
      </button>
      <span class="toolbar-divider" />
      <button
        class="icon"
        :class="{ 'account-signed-in': auth.signedIn }"
        :title="auth.signedIn ? `已登录：${authDisplayName || '账号'}（点击查看账号）` : '登录账号'"
        :aria-label="auth.signedIn ? '查看账号' : '登录账号'"
        @click="auth.signedIn ? openSettings('account') : openAuthDialog('login')"
      >
        <template v-if="auth.signedIn">
          <img
            v-if="authAvatarUrl && !avatarFailed"
            class="account-avatar"
            :src="authAvatarUrl"
            alt=""
            @error="avatarFailed = true"
          />
          <span v-else class="account-avatar account-avatar-fallback" aria-hidden="true">
            {{ authAvatarInitial }}
          </span>
        </template>
        <svg v-else viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="8" cy="5.2" r="2.7" />
          <path d="M2.8 13.6c.5-2.6 2.6-4 5.2-4s4.7 1.4 5.2 4" />
        </svg>
      </button>
      <button class="icon" title="设置" aria-label="设置" @click="openSettings('storage')">
        <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round">
          <circle cx="8" cy="8" r="2.4" />
          <circle cx="8" cy="8" r="4.6" />
          <path d="M8 1.4v2M8 12.6v2M1.4 8h2M12.6 8h2M3.3 3.3l1.4 1.4M11.3 11.3l1.4 1.4M3.3 12.7l1.4-1.4M11.3 4.7l1.4-1.4" />
        </svg>
      </button>
    </header>

    <!-- 库只能看不能改的时候（比如它是更新版本的 SaveHub 建的），把原因一直挂在顶上。 -->
    <div v-if="storage?.notice" class="banner app-notice" role="alert">{{ storage.notice }}</div>

    <!-- data-file-drop-target：拖到主区域上的游戏文件夹会打开「添加游戏」弹窗（路径由 main.go 转回来）。 -->
    <main class="body" :class="{ resizing: dragging }" :style="{ '--sidebar-width': sidebarWidth + 'px' }" data-file-drop-target="library">
      <!-- 有文件拖在窗口上时的提示。它不接鼠标，运行时找投放目标时看到的还是下面的内容。 -->
      <div v-if="fileDrag" class="drop-overlay" aria-hidden="true">松开，把这个游戏加进列表</div>
      <GameList
        v-model:query="query"
        v-model:filter="catFilter"
        v-model:status="statusFilter"
        v-model:mode="modeFilter"
        v-model:source="sourceFilter"
        :games="shownGames"
        :total="games.length"
        :categories="categories"
        :uncategorized="uncategorizedCount"
        :online-count="onlineCount"
        :single-count="singleCount"
        :hybrid-count="hybridCount"
        :platform-counts="platformCounts"
        :installed-count="installedCount"
        :uninstalled-count="uninstalledCount"
        :unknown-count="unknownCount"
        :selected-id="selectedId"
        :can-clear="hasActiveFilters"
        @select="selectedId = $event"
        @manage-categories="catMgrOpen = true"
        @menu="onRowMenu"
        @clear-filters="clearFilters"
      />

      <!-- 分隔条：压在列表的右边框上，拖它改列表宽度，双击恢复默认。 -->
      <div
        class="splitter"
        role="separator"
        aria-orientation="vertical"
        aria-label="调整列表宽度"
        title="拖动调整列表宽度，双击恢复默认"
        @pointerdown="onDragStart"
        @pointermove="onDragMove"
        @pointerup="onDragEnd"
        @pointercancel="onDragEnd"
        @lostpointercapture="dragging = false"
        @dblclick="onSplitterDblClick"
      />

      <section ref="contentEl" class="content">
        <div v-if="loadError" class="page-message">
          <h2>存档库打不开</h2>
          <p>{{ loadError }}</p>
          <button :disabled="busy" @click="start">重试</button>
        </div>

        <GameDetail
          v-else-if="selected"
          :game="selected"
          :busy="busy"
          :categories="categories"
          :files="saveFiles"
          :slots="saveSlots"
          :analyzing="analyzing"
          :locations="locations"
          :move-progress="moveProgress"
          @move-install="selected && onMoveInstall(selected)"
          @sync="selected && onSync(selected)"
          @restore="(snap) => selected && onRestore(selected, snap)"
          @restore-file="(file) => selected && onRestoreSaveFile(selected, file)"
          @restore-slot="(slot) => selected && onRestoreSlot(selected, slot)"
          @analyze-slot="onAnalyzeSlot"
          @analyze-all="onAnalyzeAll"
          @show-file-summary="onShowFileSummary"
          @show-file-raw="onShowFileRaw"
          @restore-files="(snap) => selected && openFileRestore(selected, snap)"
          @delete-snapshot="(snap) => selected && onDeleteSnapshot(selected, snap)"
          @launch="selected && onLaunch(selected)"
          @rename-game="selected && onRenameGame(selected)"
          @push-info="selected && onPushGameInfo(selected)"
          @set-exe="selected && onSetExe(selected)"
          @set-install-dir="selected && onSetInstallDir(selected)"
          @set-launch-exe="selected && onSetLaunchExe(selected)"
          @set-save-dir="selected && onSetSaveDir(selected)"
          @move-backup="selected && onMoveBackup(selected)"
          @remove-game="selected && onRemoveGame(selected)"
          @purge-game="selected && onPurgeGame(selected)"
          @clear-kept="selected && onClearKept(selected)"
          @open-path="openPath"
          @copied="(name) => notify(`已复制游戏名：${name}`)"
          @error="(message) => notify(message, 'error')"
        />

        <div v-else class="page-message">
          <h2>{{ busy ? '正在整理…' : games.length ? '没有匹配的游戏' : '还没有游戏' }}</h2>
          <p v-if="!busy && !games.length">
            没有在本机找到存档目录。可以重新找一遍，或者点「添加游戏」把游戏文件夹拖进来。
          </p>
          <div v-if="!busy && !games.length" class="page-actions">
            <button class="primary" :disabled="busy || !!storage?.notice" @click="onRefresh">重新嗅探</button>
            <button :disabled="busy" @click="onAddGame">添加游戏</button>
          </div>
          <div v-else-if="!busy && games.length && hasActiveFilters" class="page-actions">
            <button @click="clearFilters">清除筛选</button>
          </div>
        </div>
      </section>
    </main>

    <Transition name="toast">
      <div v-if="toast.text" class="toast" :class="toast.kind" :role="toast.kind === 'error' ? 'alert' : 'status'">
        <span v-if="toast.kind === 'error'" aria-hidden="true">⚠ </span>{{ toast.text }}
      </div>
    </Transition>

    <ModalDialog
      v-if="dialog.open"
      v-model="dialog.value"
      :title="dialog.title"
      :message="dialog.message"
      :items="dialog.items"
      :note="dialog.note"
      :confirm-text="dialog.confirmText"
      :danger="dialog.danger"
      :input-label="dialog.inputLabel"
      :placeholder="dialog.placeholder"
      :options="dialog.options"
      :required="dialog.required"
      @open-path="openPath"
      @confirm="closeDialog(dialog.value)"
      @cancel="closeDialog(null)"
    />

    <AddGameDialog
      v-if="addOpen"
      ref="addDialog"
      :initial="addInitial"
      :busy="busy"
      @close="addOpen = false"
      @confirm="onAddGameConfirm"
    />

    <SettingsDialog
      v-if="settingsOpen"
      v-model:page="settingsPage"
      :settings="settings"
      :language-options="languageOptions"
      @close="settingsOpen = false"
      @changed="onStorageChanged"
      @saved="refreshSettings"
      @sync-changed="onSyncRulesChanged"
      @notice="(message) => notify(message)"
      @error="(message) => notify(message, 'error')"
    />

    <AuthDialog
      v-if="authDialog.open"
      @close="closeAuthDialog"
      @notice="(message) => notify(message)"
      @error="(message) => notify(message, 'error')"
      @open-account="openAccountSettingsFromAuth"
    />

    <!-- 单独恢复：从一份备份里挑一个文件放回游戏。游戏被移走了（弹窗里就没有它了）也跟着关。 -->
    <FileRestoreDialog
      v-if="fileRestore && fileRestoreGame"
      :where="fileRestore.where"
      :time="fileRestore.snap.time"
      :files="fileList"
      :state="fileListState"
      :error="fileListError"
      :running="fileRestoreGame.running"
      :busy="busy"
      :view="fileView"
      @close="closeFileRestore"
      @restore="onRestoreFile"
      @pick="onPickFile"
    />

    <ContextMenu v-if="rowMenu" :x="rowMenu.x" :y="rowMenu.y" :items="rowMenuItems(rowMenu.game)" @close="rowMenu = null" />

    <CategoryMenu
      v-if="rowCatMenu"
      :x="rowCatMenu.x"
      :y="rowCatMenu.y"
      :options="categories"
      :selected="rowCatMenu.game.categories"
      @close="rowCatMenu = null"
      @change="(names) => rowCatMenu && onSetCategories(rowCatMenu.game, names)"
    />

    <CategoryManager
      v-if="catMgrOpen"
      :categories="categories"
      @close="catMgrOpen = false"
      @create="onCreateCategory"
      @rename="onRenameCategory"
      @delete="onDeleteCategory"
      @move="onMoveCategory"
    />
  </div>
</template>
