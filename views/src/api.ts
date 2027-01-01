// 前端和 Go 侧打交道的唯一入口，外加几个把绑定类型收拾顺手的小工具。
import { Service } from '../bindings/github.com/CrazyStudent13/save-hub/internal/service'
import type {
  AIItem,
  AIProgress,
  AuthActionResult,
  AuthCaptchaView,
  AuthFailure,
  AuthLoginInput,
  AuthLoginResult,
  AuthRegisterConfigView,
  AuthRegisterInput,
  AuthRememberedLogin,
  AuthState,
  AuthUser,
  BackupResult,
  CategoryView,
  ChangeResult,
  DataDirCheck,
  GameFolderInfo,
  GameView,
  InfoPushResult,
  InfoPushView,
  LaunchResult,
  LocationView,
  MoveInstallResult,
  MoveResult,
  RestoreResult,
  SaveSlotView,
  SettingsView,
  SnapshotFile,
  SnapshotFileSummary,
  SnapshotSaveLayout,
  SnapshotView,
  StorageInfo,
} from '../bindings/github.com/CrazyStudent13/save-hub/internal/service'
import type { Slot } from '../bindings/github.com/CrazyStudent13/save-hub/internal/store/models'
import type { Node as SummaryNode } from '../bindings/github.com/CrazyStudent13/save-hub/internal/summary/models'

export {
  Service,
  type AIItem,
  type AIProgress,
  type AuthActionResult,
  type AuthCaptchaView,
  type AuthFailure,
  type AuthLoginInput,
  type AuthLoginResult,
  type AuthRegisterConfigView,
  type AuthRegisterInput,
  type AuthRememberedLogin,
  type AuthState,
  type AuthUser,
  type BackupResult,
  type CategoryView,
  type ChangeResult,
  type DataDirCheck,
  type GameFolderInfo,
  type InfoPushResult,
  type InfoPushView,
  type LaunchResult,
  type LocationView,
  type MoveInstallResult,
  type MoveResult,
  type RestoreResult,
  type SaveSlotView,
  type SettingsView,
  type Slot,
  type SnapshotFile,
  type SnapshotFileSummary,
  type SnapshotSaveLayout,
  type SnapshotView,
  type StorageInfo,
  type SummaryNode,
}

// 摘要认出来的格式对应的说法。值和 Go 侧的 Format 常量一致。
export const formatLabel: Record<string, string> = {
  json: 'JSON',
  ini: '配置文件',
  text: '纯文本',
  dotnet: '.NET 序列化',
  gvas: 'UE 存档',
  ksd: 'KSD/TJS 存档',
  rpgmaker: 'RPG Maker 存档',
}

// 更换存放位置的两种方式。值和 Go 侧的 ModeSwitch、ModeMigrate 一致。
export const MODE_SWITCH = 'switch'
export const MODE_MIGRATE = 'migrate'

// Go 那边的切片在绑定里都带着 null（Go 的 nil 切片会序列化成 null）。
// 界面上到处写 `?.` 太啰嗦，取到数据时统一换成空数组，用这组不带 null 的类型。
export type Game = Omit<
  GameView,
  | 'exeNames'
  | 'extraPaths'
  | 'slots'
  | 'snapshots'
  | 'running'
  | 'categories'
  | 'iconUrl'
  | 'localizedNames'
  | 'infoSources'
  | 'infoPush'
> & {
  exeNames: string[]
  extraPaths: string[]
  slots: Slot[]
  snapshots: SnapshotView[]
  running: string[]
  categories: string[]
  iconUrl: string // 提取到图标时的地址；空表示没有，界面显示占位符
  localizedNames: Record<string, string> // 多语言标题：语言代码 → 标题
  infoSources: Record<string, string> // 各资料字段的来源：字段名 → 来源，如 name: steam
  infoPush: InfoPushView | null // 最近一次向远端推送资料的结果；没推送过为 null
}

export function normalizeGame(g: GameView): Game {
  const localizedNames: Record<string, string> = {}
  for (const [code, title] of Object.entries(g.localizedNames ?? {})) {
    if (title) localizedNames[code] = title
  }
  const infoSources: Record<string, string> = {}
  for (const [field, source] of Object.entries(g.infoSources ?? {})) {
    if (source) infoSources[field] = source
  }
  return {
    ...g,
    exeNames: g.exeNames ?? [],
    extraPaths: g.extraPaths ?? [],
    slots: g.slots ?? [],
    snapshots: g.snapshots ?? [],
    running: g.running ?? [],
    categories: g.categories ?? [],
    iconUrl: g.iconUrl ?? '',
    nameEdited: g.nameEdited ?? false,
    localizedNames,
    infoSources,
    infoPush: g.infoPush ?? null,
  }
}

// Go 返回的错误到这里是 Error，消息就是 Go 那边写的那句中文。
export function errText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

export function formatSize(bytes: number): string {
  if (bytes >= 1 << 30) return (bytes / (1 << 30)).toFixed(2) + ' GB'
  if (bytes >= 1 << 20) return (bytes / (1 << 20)).toFixed(2) + ' MB'
  if (bytes >= 1 << 10) return (bytes / (1 << 10)).toFixed(1) + ' KB'
  return bytes + ' B'
}

// 快照来源对应的说明文字。值和 Go 侧的 Origin 常量一致。
export const originLabel: Record<string, string> = {
  backup: '手动备份',
  'pre-restore': '恢复前自动备份',
  replaced: '被新备份存档顶替',
}

// 游戏安装来源（平台）对应的显示名。值和 Go 侧 scan.Platform* 常量一致。
export const platformLabel: Record<string, string> = {
  steam: 'Steam',
  epic: 'Epic',
  wegame: 'WeGame',
  ubisoft: 'Ubisoft',
  ea: 'EA',
  gog: 'GOG',
  xbox: 'Xbox',
  battlenet: '战网',
  rockstar: 'Rockstar',
  hoyoplay: 'HoYoPlay',
  amazon: 'Amazon Games',
  itch: 'itch.io',
  bethesda: 'Bethesda',
  riot: 'Riot Games',
}

// 左侧来源筛选按钮很窄，选中后只放短名，避免截断；没列出的平台直接用显示名。
export const platformShortLabel: Record<string, string> = {
  wegame: '腾讯',
  ubisoft: '育碧',
  rockstar: 'R星',
  hoyoplay: '米哈游',
  amazon: '亚马逊',
  itch: 'itch',
  bethesda: 'B社',
  riot: 'Riot',
}

// 资料可信来源的显示名，本地维护这份表。值和 Go 侧 store.InfoSource* 常量一致；
// 以后新增可信来源只在这里加一项，徽标和详情页来源标签都会跟着出现。
// Steam 和官方渠道的信息更可信，和个人库资料冲突时以它们为准。
export const infoSourceLabel: Record<string, string> = {
  steam: 'Steam',
  official: '官方',
}

// 游戏名称资料的来源显示名：只有 Steam 和官方渠道这类可信来源才标出来，其他来源返回空串。
export function gameInfoSourceLabel(game: Game): string {
  return infoSourceLabel[game.infoSources?.name ?? ''] ?? ''
}

// 游戏当前的整套备份：放在存档位里的那一份。留底不算。
export function currentSnapshotIn(game: Game): SnapshotView | undefined {
  return game.snapshots.find((s) => s.slotId)
}

// 一个「加载状态」：没开始、正在做、做完了、出错了。
export type LoadState = 'idle' | 'loading' | 'ready' | 'error'

// 点开一个文件之后显示的东西：按格式整理的摘要；认不出格式时退回去看原始文字。
export interface FileView {
  state: LoadState
  error: string
  summary: SnapshotFileSummary | null
  rawWanted: boolean // 认不出格式时，要不要看原始文字
  text: string
  textMore: boolean
  textState: LoadState
  textError: string
}

export function emptyFileView(): FileView {
  return {
    state: 'idle',
    error: '',
    summary: null,
    rawWanted: false,
    text: '',
    textMore: false,
    textState: 'idle',
    textError: '',
  }
}

// 当前备份里的文件列表，加上点开看摘要的状态。由主界面维护，详情页只管显示。
export interface SaveFilesState {
  files: SnapshotFile[]
  listState: LoadState
  listError: string
  open: string // 展开了摘要的文件名；空表示没展开
  view: FileView
}

// 当前备份的存档位布局：文件按「游戏里的存档」归好组，加上辅助文件。
export interface SaveLayoutState {
  state: LoadState
  error: string
  slots: SaveSlotView[]
  other: SnapshotFile[]
  slotLimit: number
}
