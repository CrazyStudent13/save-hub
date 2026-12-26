<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import GameDetail from './components/GameDetail.vue'
import GameList from './components/GameList.vue'
import ModalDialog from './components/ModalDialog.vue'
import SettingsDialog, { type SettingsPage } from './components/SettingsDialog.vue'
import CategoryManager from './components/CategoryManager.vue'
import CategoryMenu from './components/CategoryMenu.vue'
import ContextMenu, { type MenuItem } from './components/ContextMenu.vue'
import { initTheme } from './theme'
import { Service, errText, formatSize, normalizeGame } from './api'
import type { CategoryView, Game, SettingsView, Slot, SnapshotView, StorageInfo } from './api'

const games = ref<Game[]>([])
const selectedId = ref<string | null>(null)
const query = ref('')
const busy = ref(false)
const loadError = ref('')
const storage = ref<StorageInfo | null>(null)
const settingsOpen = ref(false)
const settingsPage = ref<SettingsPage>('storage')
const settings = ref<SettingsView | null>(null)

// ---- 筛选 ----
const categories = ref<CategoryView[]>([])
// null 是全部分类，空串是未分类，其他是分类名。
const catFilter = ref<string | null>(null)
// null 是全部状态；installed、uninstalled、unknown 和 Go 侧的 InstallState 一致。
const statusFilter = ref<string | null>(null)
const catMgrOpen = ref(false)
// 列表行上右键弹出的菜单和它里面的「设置分类」面板。
const rowMenu = ref<{ x: number; y: number; game: Game } | null>(null)
const rowCatMenu = ref<{ x: number; y: number; game: Game } | null>(null)

const selected = computed(() => games.value.find((g) => g.id === selectedId.value) ?? null)
// 没挂任何分类的游戏数，按全库算。
const uncategorizedCount = computed(() => games.value.filter((g) => !g.categories.length).length)
// 三种安装状态的数量，按全库算，给筛选下拉用。
function countInstallState(state: string): number {
  return games.value.filter((g) => g.installState === state).length
}
const installedCount = computed(() => countInstallState('installed'))
const uninstalledCount = computed(() => countInstallState('uninstalled'))
const unknownCount = computed(() => countInstallState('unknown'))

// 状态、分类和搜索框一起作用后的列表，左侧显示的就是它。
const shownGames = computed(() => {
  const matched = games.value.filter((g) => {
    if (statusFilter.value !== null && g.installState !== statusFilter.value) return false
    if (catFilter.value === null) return true
    if (catFilter.value === '') return g.categories.length === 0
    return g.categories.includes(catFilter.value)
  })
  const q = query.value.trim().toLowerCase()
  if (!q) return matched
  return matched.filter(
    (g) =>
      g.name.toLowerCase().includes(q) ||
      g.path.toLowerCase().includes(q) ||
      g.categories.some((c) => c.toLowerCase().includes(q)),
  )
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
  // 出错的原因要用户读懂，多留一会儿。
  toast.timer = setTimeout(() => (toast.text = ''), kind === 'error' ? 8000 : 4000)
}

// ---- 对话框 ----
type AskOptions = {
  title: string
  message?: string
  confirmText?: string
  danger?: boolean
  inputLabel?: string
  value?: string
  placeholder?: string
  required?: boolean
}

const dialog = reactive({
  open: false,
  title: '',
  message: '',
  confirmText: '确定',
  danger: false,
  inputLabel: '',
  placeholder: '',
  value: '',
  required: false,
})
let answerDialog: ((value: string | null) => void) | null = null

// ask 弹出对话框等用户回应：点「确定」得到输入的值（确认框是空串），取消得到 null。
function ask(options: AskOptions): Promise<string | null> {
  Object.assign(
    dialog,
    { message: '', confirmText: '确定', danger: false, inputLabel: '', placeholder: '', value: '', required: false },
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

async function start() {
  busy.value = true
  try {
    await Promise.all([load(), reloadCategories()])
    loadError.value = ''
  } catch (err) {
    loadError.value = errText(err)
  } finally {
    busy.value = false
  }
}

// run 包住每一个要动数据的操作：进行中禁用按钮，做完刷新列表；失败时把 Go 那边写的原因告诉用户。
// action 返回一句话就弹出来提示用户。只认字符串：绑定函数返回的是 Promise 对象，不能当成文字弹出来。
async function run(action: () => Promise<unknown>) {
  if (busy.value) return
  busy.value = true
  try {
    const message = await action()
    await load()
    if (typeof message === 'string' && message) notify(message)
  } catch (err) {
    notify(errText(err), 'error')
  } finally {
    busy.value = false
  }
}

function slotName(game: Game, slotId: string): string {
  return game.slots.find((slot) => slot.id === slotId)?.name ?? '插槽'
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
  if (dialog.open || settingsOpen.value || catMgrOpen.value || rowMenu.value || rowCatMenu.value) return
  const list = shownGames.value
  if (!list.length) return
  e.preventDefault()
  const at = list.findIndex((g) => g.id === selectedId.value)
  const next =
    e.key === 'ArrowDown' ? Math.min(at + 1, list.length - 1) : Math.max(at - 1, 0)
  selectedId.value = list[at === -1 ? 0 : next].id
}

// 键盘监听挂在 window 上：点过的列表行不是可聚焦的元素，焦点还在 body 上，事件不会经过 .app。
onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  initTheme()
  start()
  runningTimer = setInterval(() => {
    if (!document.hidden) pollRunning()
  }, runningPollMs)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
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
  await run(async () => {
    const result = await Service.Refresh()
    return result.added ? `重新嗅探完毕，新发现 ${result.added} 款游戏` : '重新嗅探完毕，没有新发现'
  })
}

async function onAddGame() {
  await run(async () => {
    const path = await Service.PickFolder()
    if (!path) return
    const game = normalizeGame(await Service.AddGame(path))
    selectedId.value = game.id
    return `已添加「${game.name}」`
  })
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

// 外观之类的改动只要把设置本身刷新一遍就行，不用动游戏列表。
function refreshSettings() {
  loadSettings().catch((err) => notify(errText(err), 'error'))
}

// 存放位置换过之后：照新启动一次的规矩重新嗅探一遍，再刷新列表和设置。
async function onStorageChanged() {
  busy.value = true
  try {
    // 嗅探失败不拦着后面的刷新，列表照常读新位置。
    await Service.Refresh().catch((err) => notify(errText(err), 'error'))
    await load()
    loadError.value = ''
    settings.value = await Service.GetSettings()
  } catch (err) {
    notify(errText(err), 'error')
  } finally {
    busy.value = false
  }
}

// ---- 游戏级操作 ----
// 启动游戏只是把进程拉起来，不动库里的数据；拉起来之后再刷新一遍，运行状态的小红点就能亮。
async function onLaunch(game: Game) {
  await run(async () => {
    await Service.LaunchGame(game.id)
    return `已尝试启动「${game.name}」，游戏窗口可能要等几秒才出来`
  })
}

async function onRenameGame(game: Game) {
  const name = await ask({ title: '重命名游戏', inputLabel: '名称', value: game.name, required: true })
  if (name === null || name === game.name) return
  await run(() => Service.RenameGame(game.id, name))
}

async function onSetExe(game: Game) {
  const value = await ask({
    title: '设置游戏进程名',
    message:
      'SaveHub 靠进程名判断游戏是不是在运行。填游戏主程序的名字，多个用逗号分开，没写 .exe 的会自动补上。\n留空则不再按进程名判断。',
    inputLabel: '进程名',
    value: game.exeNames.join(', '),
    placeholder: '例如 hollow_knight.exe',
  })
  if (value === null || value === game.exeNames.join(', ')) return
  await run(() => Service.SetExeNames(game.id, value))
}

// 手动指定安装目录：嗅探猜不出安装位置的游戏，用户自己指一次，
// 之后「装没装」的判断和「启动」按钮就以它为准。
async function onSetInstallDir(game: Game) {
  await run(async () => {
    const path = await Service.PickInstallDir()
    if (!path) return
    await Service.SetInstallDir(game.id, path)
    return `已把「${game.name}」的安装目录设为 ${path}`
  })
}

async function onRemoveGame(game: Game) {
  const count = game.snapshots.length
  const answer = await ask({
    title: '移除游戏',
    message: count
      ? `「${game.name}」还有 ${count} 份存档。移除游戏会把这些存档一并删掉，删掉就找不回来了。`
      : `不再在列表里显示「${game.name}」？之后仍可以用「添加游戏」手动加回来。`,
    confirmText: count ? '移除并删除存档' : '移除',
    danger: true,
  })
  if (answer === null) return
  await run(async () => {
    await Service.RemoveGame(game.id, count > 0)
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

// 列表行上右键弹出的菜单里都有什么。
function rowMenuItems(game: Game): MenuItem[] {
  return [
    {
      label: '设置分类…',
      action: () => {
        if (rowMenu.value) rowCatMenu.value = { x: rowMenu.value.x, y: rowMenu.value.y, game }
      },
    },
    { label: '重命名…', action: () => onRenameGame(game) },
    {
      label: '打开目录',
      disabled: !game.present,
      action: () => run(() => Service.OpenPath(game.path)),
    },
    { label: '移除…', danger: true, action: () => onRemoveGame(game) },
  ]
}

// ---- 插槽 ----
async function onBackup(game: Game, slotId: string) {
  await run(async () => {
    const result = await Service.Backup(game.id, slotId)
    if (result.status === 'unchanged') return '本地存档和插槽里的一样，没有重复备份'
    if (result.running?.length) {
      return `已备份到「${slotName(game, slotId)}」。注意游戏可能正在运行，这份存档可能不完整`
    }
    return `已备份到「${slotName(game, slotId)}」`
  })
}

async function onAddSlot(game: Game) {
  await run(() => Service.AddSlot(game.id))
}

async function onRenameSlot(game: Game, slot: Slot) {
  const name = await ask({ title: '重命名插槽', inputLabel: '插槽名', value: slot.name, required: true })
  if (name === null || name === slot.name) return
  await run(() => Service.RenameSlot(game.id, slot.id, name))
}

async function onRemoveSlot(game: Game, slot: Slot) {
  await run(() => Service.RemoveSlot(game.id, slot.id))
}

// ---- 快照 ----
async function onRestore(game: Game, snap: SnapshotView) {
  const where = snap.slotId ? `插槽「${slotName(game, snap.slotId)}」里的存档` : '这份留底'
  const answer = await ask({
    title: '恢复存档',
    message: `用${where}（${snap.time}）覆盖本地存档？\n本地当前的存档会先自动留一份底，不会丢。`,
    confirmText: '恢复',
    danger: true,
  })
  if (answer === null) return
  await run(async () => {
    const result = await Service.Restore(game.id, snap.id)
    return (result.warning || '已恢复') + (result.keptId ? '，原来的存档已自动留底' : '')
  })
}

async function onDeleteSnapshot(game: Game, snap: SnapshotView) {
  const where = snap.slotId ? `插槽「${slotName(game, snap.slotId)}」里的存档` : '这份留底'
  const answer = await ask({
    title: '删除存档',
    message: `删除${where}（${snap.time}）？删除后无法恢复。`,
    confirmText: '删除',
    danger: true,
  })
  if (answer === null) return
  await run(() => Service.DeleteSnapshot(game.id, snap.id))
}

async function onClearKept(game: Game) {
  const count = game.snapshots.filter((s) => !s.slotId).length
  const answer = await ask({
    title: '清空留底',
    message: `删除「${game.name}」的全部 ${count} 份留底？插槽里的存档不受影响。删除后无法恢复。`,
    confirmText: '清空',
    danger: true,
  })
  if (answer === null) return
  await run(() => Service.ClearKept(game.id))
}
</script>

<template>
  <div class="app">
    <header class="toolbar">
      <span class="brand">SaveHub</span>
      <span v-if="storage?.count" class="toolbar-meta" :title="`存储目录：${storage.root}`">
        {{ storage.count }} 份存档 · {{ formatSize(storage.used) }}
      </span>
      <span class="toolbar-spacer" />
      <span v-if="busy" class="busy"><span class="spinner" aria-hidden="true" />处理中…</span>
      <button :disabled="busy" title="重新在本机找一遍存档目录" @click="onRefresh">重新嗅探</button>
      <button :disabled="busy" @click="onAddGame">添加游戏</button>
      <span class="toolbar-divider" />
      <button class="icon" title="账号和云端备份" @click="openSettings('account')">
        <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="8" cy="5.2" r="2.7" />
          <path d="M2.8 13.6c.5-2.6 2.6-4 5.2-4s4.7 1.4 5.2 4" />
        </svg>
      </button>
      <button class="icon" title="设置" @click="openSettings('storage')">
        <svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round">
          <circle cx="8" cy="8" r="2.4" />
          <circle cx="8" cy="8" r="4.6" />
          <path d="M8 1.4v2M8 12.6v2M1.4 8h2M12.6 8h2M3.3 3.3l1.4 1.4M11.3 11.3l1.4 1.4M3.3 12.7l1.4-1.4M11.3 4.7l1.4-1.4" />
        </svg>
      </button>
    </header>

    <main class="body" :class="{ resizing: dragging }" :style="{ '--sidebar-width': sidebarWidth + 'px' }">
      <GameList
        v-model:query="query"
        v-model:filter="catFilter"
        v-model:status="statusFilter"
        :games="shownGames"
        :total="games.length"
        :categories="categories"
        :uncategorized="uncategorizedCount"
        :installed-count="installedCount"
        :uninstalled-count="uninstalledCount"
        :unknown-count="unknownCount"
        :selected-id="selectedId"
        @select="selectedId = $event"
        @manage-categories="catMgrOpen = true"
        @menu="(game, x, y) => (rowMenu = { x, y, game })"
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

      <section class="content">
        <div v-if="loadError" class="page-message">
          <h2>存档库打不开</h2>
          <p>{{ loadError }}</p>
          <button @click="start">重试</button>
        </div>

        <GameDetail
          v-else-if="selected"
          :game="selected"
          :busy="busy"
          :categories="categories"
          @backup="(slotId) => selected && onBackup(selected, slotId)"
          @restore="(snap) => selected && onRestore(selected, snap)"
          @delete-snapshot="(snap) => selected && onDeleteSnapshot(selected, snap)"
          @launch="selected && onLaunch(selected)"
          @rename-game="selected && onRenameGame(selected)"
          @set-exe="selected && onSetExe(selected)"
          @set-install-dir="selected && onSetInstallDir(selected)"
          @remove-game="selected && onRemoveGame(selected)"
          @change-categories="(names) => selected && onSetCategories(selected, names)"
          @add-slot="selected && onAddSlot(selected)"
          @rename-slot="(slot) => selected && onRenameSlot(selected, slot)"
          @remove-slot="(slot) => selected && onRemoveSlot(selected, slot)"
          @clear-kept="selected && onClearKept(selected)"
          @open-path="(path) => run(() => Service.OpenPath(path))"
        />

        <div v-else class="page-message">
          <h2>{{ busy ? '正在整理…' : games.length ? '没有匹配的游戏' : '还没有游戏' }}</h2>
          <p v-if="!busy && !games.length">
            没有在本机找到存档目录。可以重新找一遍，或者手动指定存档所在的文件夹。
          </p>
          <div v-if="!busy && !games.length" class="page-actions">
            <button class="primary" @click="onRefresh">重新嗅探</button>
            <button @click="onAddGame">添加游戏</button>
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
      :confirm-text="dialog.confirmText"
      :danger="dialog.danger"
      :input-label="dialog.inputLabel"
      :placeholder="dialog.placeholder"
      :required="dialog.required"
      @confirm="closeDialog(dialog.value)"
      @cancel="closeDialog(null)"
    />

    <SettingsDialog
      v-if="settingsOpen"
      v-model:page="settingsPage"
      :settings="settings"
      @close="settingsOpen = false"
      @changed="onStorageChanged"
      @saved="refreshSettings"
      @error="(message) => notify(message, 'error')"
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
