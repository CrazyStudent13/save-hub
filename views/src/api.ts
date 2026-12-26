// 前端和 Go 侧打交道的唯一入口，外加几个把绑定类型收拾顺手的小工具。
import { Service } from '../bindings/github.com/CrazyStudent13/save-hub/internal/service'
import type {
  BackupResult,
  CategoryView,
  ChangeResult,
  DataDirCheck,
  GameView,
  RestoreResult,
  SettingsView,
  SnapshotFile,
  SnapshotView,
  StorageInfo,
} from '../bindings/github.com/CrazyStudent13/save-hub/internal/service'
import type { Slot } from '../bindings/github.com/CrazyStudent13/save-hub/internal/store/models'

export {
  Service,
  type BackupResult,
  type CategoryView,
  type ChangeResult,
  type DataDirCheck,
  type RestoreResult,
  type SettingsView,
  type Slot,
  type SnapshotFile,
  type SnapshotView,
  type StorageInfo,
}

// 更换存放位置的两种方式。值和 Go 侧的 ModeSwitch、ModeMigrate 一致。
export const MODE_SWITCH = 'switch'
export const MODE_MIGRATE = 'migrate'

// Go 那边的切片在绑定里都带着 null（Go 的 nil 切片会序列化成 null）。
// 界面上到处写 `?.` 太啰嗦，取到数据时统一换成空数组，用这组不带 null 的类型。
export type Game = Omit<
  GameView,
  'exeNames' | 'slots' | 'snapshots' | 'running' | 'categories' | 'iconUrl'
> & {
  exeNames: string[]
  slots: Slot[]
  snapshots: SnapshotView[]
  running: string[]
  categories: string[]
  iconUrl: string // 提取到图标时的地址；空表示没有，界面显示占位符
}

export function normalizeGame(g: GameView): Game {
  return {
    ...g,
    exeNames: g.exeNames ?? [],
    slots: g.slots ?? [],
    snapshots: g.snapshots ?? [],
    running: g.running ?? [],
    categories: g.categories ?? [],
    iconUrl: g.iconUrl ?? '',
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
  'pre-restore': '恢复前自动留底',
  replaced: '被新备份顶替',
}

// 游戏当前的整套备份：放在存档位里的那一份。留底不算。
export function currentSnapshotIn(game: Game): SnapshotView | undefined {
  return game.snapshots.find((s) => s.slotId)
}

// 一个「加载状态」：没开始、正在做、做完了、出错了。
export type LoadState = 'idle' | 'loading' | 'ready' | 'error'

// 当前备份里的文件列表，加上点开看文字的状态。由主界面维护，详情页只管显示。
export interface SaveFilesState {
  files: SnapshotFile[]
  listState: LoadState
  listError: string
  open: string // 展开了文字预览的文件名；空表示没展开
  text: string
  textMore: boolean
  textState: LoadState
  textError: string
}
