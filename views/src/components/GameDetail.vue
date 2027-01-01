<script setup lang="ts">
import { computed, ref } from 'vue'
import { currentSnapshotIn, formatSize, gameInfoSourceLabel, originLabel, platformLabel } from '../api'
import { useActionLock } from '../actionLock'
import { copyText } from '../clipboard'
import { gameDisplayName } from '../displayLanguage'
import type { CategoryView, Game, LocationView, SaveFilesState, SaveLayoutState, SaveSlotView, SnapshotView } from '../api'
import ContextMenu, { type MenuItem } from './ContextMenu.vue'
import FileViewPanel from './FileViewPanel.vue'
import SaveSlotCard from './SaveSlotCard.vue'
import CollapsePanel from './CollapsePanel.vue'
import UiIcon from './UiIcon.vue'

const props = defineProps<{
  game: Game
  busy: boolean
  categories: CategoryView[]
  files: SaveFilesState
  slots: SaveLayoutState
  analyzing: Record<string, boolean>
  locations: LocationView[] // 所有存放位置，用来看这款游戏的位置现在打不打得开
  moveProgress: number | null // 正在把游戏本体搬进游戏位置时的百分比，不搬时为 null
}>()

const isRegistry = computed(() => !!props.game.registryKey)
const savePath = computed(() => (isRegistry.value ? `HKCU\\${props.game.registryKey}` : props.game.path))
const extraSavePaths = computed(() => (isRegistry.value ? [] : props.game.extraPaths))
const saveLocationLabel = computed(() => (isRegistry.value ? '注册表存档位置' : '原始存档位置'))
// 能不能一键搬进游戏位置：有安装目录、不是 Steam 游戏、还没在里面、游戏没在运行、目录还在。
const canMoveInstall = computed(
  () =>
    !!props.game.installDir &&
    !props.game.steamAppId &&
    !props.game.inGamesDir &&
    props.game.running.length === 0 &&
    props.game.installState !== 'uninstalled',
)
const rawSectionTitle = computed(() => (isRegistry.value ? '注册表存档' : '原始存档'))
const localSummary = computed(() => {
  if (!props.game.present) return ''
  const time = props.game.localTime ? ` · 改动于 ${props.game.localTime}` : ''
  const unit = isRegistry.value ? '个注册表值' : '个文件'
  return `本地 ${props.game.localFiles} ${unit} · ${formatSize(props.game.localSize)}${time}`
})

const emit = defineEmits<{
  sync: []
  restore: [snapshot: SnapshotView]
  restoreFile: [file: string] // 只把当前备份存档里的某一个文件放回原始存档
  restoreSlot: [slot: SaveSlotView] // 把一个存档位（可能含多个文件）一起放回原始存档
  analyzeSlot: [key: string] // 让 AI 解读某个存档位
  analyzeAll: [] // 让 AI 依次解读所有还没解读的存档位
  showFileSummary: [file: string] // 展开/收起一个文件的摘要
  showFileRaw: [] // 认不出格式时，退回去看原始文字
  restoreFiles: [snapshot: SnapshotView] // 旧备份存档里挑文件：列出这份备份存档里的文件，挑一个放回去
  deleteSnapshot: [snapshot: SnapshotView]
  launch: []
  renameGame: []
  pushInfo: [] // 把这款游戏的资料推送到远端比对
  setExe: []
  setInstallDir: []
  setLaunchExe: [] // 指定启动程序：记下以后点「启动」都运行哪个 exe
  setSaveDir: [] // 手动指定存档目录：嗅探按引擎猜的位置不对时，用户自己指一次
  moveBackup: [] // 把这款游戏的备份存档挪到别的存放位置
  moveInstall: [] // 把这款游戏的本体一键搬进游戏位置（common）
  removeGame: []
  purgeGame: [] // 清空本地存档和备份，连同游戏记录一起删掉（不卸载游戏）
  clearKept: []
  openPath: [path: string] // 打开一个文件夹：安装目录、原始存档目录，或者某份备份存档的位置
  copied: [name: string] // 游戏名已复制到剪贴板
  error: [message: string]
}>()

// 「更多」收着低频的操作：重命名、推送到远端、安装目录、启动程序、进程名和移除。
const moreMenu = ref<{ x: number; y: number } | null>(null)
const { run: runOpenMore } = useActionLock({ minIntervalMs: 400 })
function openMore(e: MouseEvent) {
  void runOpenMore(() => {
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
    moreMenu.value = { x: rect.left, y: rect.bottom + 4 }
  })
}
const moreItems = computed<MenuItem[]>(() => [
  { label: '重命名…', action: () => emit('renameGame') },
  {
    label: '推送资料到远端',
    disabled: !props.game.uploadable,
    title: props.game.uploadable
      ? '把这款游戏的资料推送到远端比对'
      : props.game.uploadBlockReason || '按当前同步规则不能同步到远端',
    action: () => emit('pushInfo'),
  },
  {
    label: props.game.installDir ? '重新指定安装目录…' : '指定安装目录…',
    action: () => emit('setInstallDir'),
  },
  {
    label: props.game.launchExe ? `启动程序：${props.game.launchExe}…` : '指定启动程序…',
    disabled:
      !!props.game.steamAppId ||
      !props.game.installDir ||
      props.game.installState === 'uninstalled',
    title: props.game.steamAppId
      ? 'Steam 游戏交给 Steam 启动，不用指定'
      : !props.game.installDir
        ? '先指定安装目录'
        : props.game.installState === 'uninstalled'
          ? '安装目录已经不在了，先重新指定安装目录'
          : '选一个以后点「启动」都运行的程序',
    action: () => emit('setLaunchExe'),
  },
  { label: '进程名…', action: () => emit('setExe') },
  { label: '从列表移除…', danger: true, action: () => emit('removeGame') },
])

// ---- 上半部分：游戏 ----
// 安装目录那一行的说法。目录已经不在了要点明，不然用户会以为游戏还装在那儿。
const installLine = computed(() => {
  if (!props.game.installDir) return ''
  const lead = props.game.installState === 'uninstalled' ? '安装目录已经不在了：' : '安装于 '
  return lead + props.game.installDir
})

const launchTitle = computed(() => {
  if (props.game.canLaunch) {
    return props.game.launchExe
      ? `启动这款游戏（运行 ${props.game.launchExe}），顺便确认它是不是真的还装着`
      : '启动这款游戏，顺便确认它是不是真的还装着'
  }
  if (props.game.installState === 'uninstalled') return '安装目录已经不在了，启动不了'
  return '没找到游戏装在哪里，启动不了。先在下面指定安装目录'
})

const purgeAction = computed(() =>
  props.game.installState === 'installed' ? '删除存档与备份' : '清理残留数据',
)

const purgeTitle = computed(() => {
  if (props.game.running.length) {
    return `游戏正在运行（${props.game.running.join('、')}），先退出游戏再${props.game.installState === 'installed' ? '删除' : '清理'}`
  }
  if (props.game.installState === 'installed') {
    return '删除存档与备份：本地存档放进回收站，注册表存档和全部备份直接删除，不卸载游戏'
  }
  return '清理残留数据：本地存档放进回收站，注册表存档和全部备份直接删除，不删游戏安装目录'
})

function openInstallDir() {
  if (props.game.installDir) emit('openPath', props.game.installDir)
}

// ---- 下半部分：存档 ----
// 当前备份存档：SaveHub 存下的一整套备份。界面把这份备份里的每个文件单独列出来，
// 一行一个，点恢复只放回那一个文件。
const current = computed(() => currentSnapshotIn(props.game) ?? null)
// 旧备份存档：不在任何存档位里的备份（被新备份顶替的、恢复前自动留下的）。
const kept = computed(() => props.game.snapshots.filter((s) => !s.slotId))

// 备份存档放在这款游戏自己的文件夹里（后端按它的存放位置算好了 backupDir），
// 打开位置时由前端拼出某个文件或存档位所在的子目录，仍然走原来的 OpenPath。
function joinPath(base: string, ...parts: string[]): string {
  const sep = base.includes('\\') ? '\\' : '/'
  let out = base.replace(/[\\/]+$/, '')
  for (const part of parts) {
    for (const piece of part.split(/[\\/]+/)) {
      if (piece) out += sep + piece
    }
  }
  return out
}

function snapshotFolder(snap: SnapshotView): string {
  return props.game.backupDir && snap.id ? joinPath(props.game.backupDir, snap.id) : ''
}

// 备份里的一个存档位或文件所在的文件夹：取它在快照里的相对路径，去掉文件名。
function snapshotItemFolder(snap: SnapshotView, relPath: string): string {
  const base = snapshotFolder(snap)
  if (!base) return ''
  const cut = Math.max(relPath.lastIndexOf('/'), relPath.lastIndexOf('\\'))
  return cut > 0 ? joinPath(base, relPath.slice(0, cut)) : base
}

const canOpenBackupsFolder = computed(() => !!props.game.backupDir && props.game.snapshots.length > 0)
const backupsOpenTitle = computed(() =>
  canOpenBackupsFolder.value ? '打开这款游戏的备份存档文件夹' : '这款游戏还没有备份存档',
)

function openBackupsFolder() {
  if (canOpenBackupsFolder.value) emit('openPath', props.game.backupDir)
}

function openBackupFolder(snap: SnapshotView) {
  const dir = snapshotFolder(snap)
  if (dir) emit('openPath', dir)
}

// 当前备份存档里的一个存档位或文件：打开它在快照里的所在目录。
function openCurrentItemFolder(relPath: string) {
  const snap = current.value
  if (!snap) return
  const dir = snapshotItemFolder(snap, relPath)
  if (dir) emit('openPath', dir)
}

function openCurrentSlotFolder(slot: SaveSlotView) {
  openCurrentItemFolder(slot.primary)
}

const canOpenCurrentBackup = computed(() => !!current.value && !current.value.missing && !!snapshotFolder(current.value))

function backupOpenTitle(missing: boolean, name: string): string {
  if (missing) return '备份存档文件丢失，打不开位置'
  return `打开${name}的位置`
}

function currentItemOpenTitle(name: string): string {
  if (!current.value || current.value.missing) return '备份存档文件丢失，打不开位置'
  return `打开${name}的备份位置`
}

function slotBackupTitle(slot: SaveSlotView): string {
  return currentItemOpenTitle(`「${slot.label}」`)
}

// 存放位置：这款游戏的备份存档放在哪儿。还没备份过的游戏显示的是下次备份默认去的地方。
const locationMissing = computed(() => props.locations.some((loc) => loc.id === props.game.locationId && loc.missing))
const moveTitle = computed(() =>
  props.game.snapshots.length
    ? '把这款游戏的备份存档挪到别的存放位置'
    : '指定这款游戏以后的备份存档放到哪儿',
)

// 备份不了的情形：目录不在，或者超过单份上限。
const cannotBackup = computed(() => !props.game.present || props.game.tooLarge)
const syncTitle = computed(() => {
  if (cannotBackup.value) return '原始存档不可用，暂时不能备份'
  if (current.value) return '备份原始存档，旧备份会保留'
  return '备份原始存档'
})

const engineLabel: Record<string, string> = {
  unity: 'Unity',
  unreal: '虚幻引擎',
  renpy: "Ren'Py",
  godot: 'Godot',
  'steam-emu': 'Steam 模拟器',
  rpgmaker: 'RPG Maker',
  ai6win: 'AI6WIN',
  nscripter: 'NScripter',
  rage: 'RAGE 引擎',
}

type TagTone = 'platform' | 'engine' | 'single' | 'hybrid' | 'online' | 'warn' | 'muted' | 'source'
type InfoTag = { label: string; title: string; tone: TagTone }

const playModeLabels: Record<string, { label: string; title: string; tone: TagTone }> = {
  online: { label: '网游', title: '联机方式：网游。进度主要保存在服务器，本地目录通常只有设置和缓存', tone: 'online' },
  hybrid: { label: '含联机', title: '联机方式：含联机。买断制单机为主，另带在线模式；本地仍有真实的单机存档', tone: 'hybrid' },
  single: { label: '纯单机', title: '联机方式：纯单机。本地有真实存档，可离线游玩', tone: 'single' },
}

// 系统标签：来源平台、引擎、联机方式和未确认，统一放在详情页顶部的标签区块里。
const infoTags = computed<InfoTag[]>(() => {
  const tags: InfoTag[] = []
  const platform = platformLabel[props.game.platform]
  if (platform) {
    const appID = props.game.platform === 'steam' && props.game.steamAppId ? `，Steam AppID ${props.game.steamAppId}` : ''
    tags.push({ label: platform, title: `来源：${platform}${appID}`, tone: 'platform' })
  } else if (props.game.source === 'manual') {
    tags.push({ label: '手动添加', title: '来源：手动添加，没有识别到官方平台的安装记录', tone: 'muted' })
  } else {
    tags.push({
      label: '来源未识别',
      title: '没有识别到官方平台的安装记录（Steam、Epic、WeGame、Ubisoft 等），可能来自其他渠道或独立安装包；清理前请确认',
      tone: 'warn',
    })
  }
  const infoSource = gameInfoSourceLabel(props.game)
  if (infoSource) {
    tags.push({
      label: `信息来源：${infoSource}`,
      title: `游戏资料来自${infoSource}，可信度较高；与个人库资料冲突时以${infoSource}为准`,
      tone: 'source',
    })
  }
  const push = props.game.infoPush
  if (push) {
    const when = push.time ? `最近一次推送：${push.time}` : '最近一次推送'
    if (push.status === 'matched') {
      tags.push({ label: '远端一致', title: `${when}，远端资料与本地一致`, tone: 'source' })
    } else if (push.status === 'conflict') {
      const remote = push.remoteName ? `，远端名称为「${push.remoteName}」` : ''
      tags.push({ label: '远端冲突', title: `${when}${remote}；推送前的本地原版已保留`, tone: 'warn' })
    } else if (push.status === 'created') {
      tags.push({ label: '远端已收录', title: `${when}，已收录到远端游戏库`, tone: 'source' })
    } else if (push.status === 'unmatched') {
      tags.push({ label: '远端未收录', title: `${when}，远端游戏库暂未收录这款游戏`, tone: 'muted' })
    } else {
      tags.push({ label: push.status, title: when, tone: 'muted' })
    }
  }
  if (!props.game.uploadable) {
    tags.push({
      label: '资料不可同步',
      title: props.game.uploadBlockReason || '按当前同步规则不能同步到远端',
      tone: 'muted',
    })
  }
  const engine = engineLabel[props.game.kind] ?? props.game.kind
  if (engine) tags.push({ label: engine, title: `引擎：${engine}`, tone: 'engine' })
  else tags.push({ label: '引擎未识别', title: '没有识别到明确的引擎特征', tone: 'muted' })
  if (props.game.registryKey) {
    tags.push({
      label: '注册表存档',
      title: `进度保存在 Windows 注册表 HKCU\\${props.game.registryKey}（Unity PlayerPrefs），不在文件里`,
      tone: 'engine',
    })
  }
  const mode = playModeLabels[props.game.playMode] ?? playModeLabels.single
  tags.push({ label: mode.label, title: mode.title, tone: mode.tone })
  if (!props.game.trusted) {
    tags.push({ label: '未确认', title: '嗅探时没有找到明确的引擎特征，请确认这确实是存档目录', tone: 'warn' })
  }
  return tags
})

// 头部的分类标签，按分类总名单的顺序排，和左边分类树里一致。
const gameTags = computed(() =>
  [...props.game.categories].sort(
    (a, b) =>
      props.categories.findIndex((c) => c.name === a) - props.categories.findIndex((c) => c.name === b),
  ),
)

function summary(snap: SnapshotView): string {
  if (props.game.registryKey) return `注册表存档 · ${formatSize(snap.size)}`
  return `${snap.fileCount} 个文件 · ${formatSize(snap.size)}`
}

// 当前备份存档那一行：认出存档位了就显示几个存档，没认出就退回按文件数说。
const currentSummary = computed(() => {
  const c = current.value
  if (!c) return ''
  if (props.game.registryKey) return summary(c)
  // 网游不按存档位统计本地设置/缓存，只报文件数和大小。
  if (props.game.playMode === 'online') return summary(c)
  if (props.slots.state === 'ready' && manualSlots.value.length) {
    return `${manualSlotCount.value} 个存档位 · ${formatSize(c.size)}`
  }
  if (props.slots.state === 'ready' && autoSlots.value.length) {
    return `${autoSlots.value.length} 个自动存档 · ${formatSize(c.size)}`
  }
  return summary(c)
})

const anyAnalyzing = computed(() => Object.values(props.analyzing).some(Boolean))
// 手动存档位和自动存档分开：自动存档是游戏自己轮换保存的，不占玩家看到的存档位数量。
const manualSlots = computed(() => props.slots.slots.filter((s) => !s.auto))
const autoSlots = computed(() => props.slots.slots.filter((s) => s.auto))
// 认得出游戏内上限时显示「已用/上限」，认不出就只显示已用数量。
const manualSlotCount = computed(() => {
  const limit = props.slots.slotLimit ?? 0
  return limit > 0 ? `${manualSlots.value.length}/${limit}` : `${manualSlots.value.length}`
})

const { run: runCopyName } = useActionLock({ minIntervalMs: 400 })

async function copyName() {
  const name = gameDisplayName(props.game)
  if (!name) return
  await runCopyName(async () => {
    if (await copyText(name)) {
      emit('copied', name)
    } else {
      emit('error', '复制游戏名失败，请手动选中名字复制')
    }
  })
}
</script>

<template>
  <article class="detail">
    <!-- 上半部分：游戏本身。启动和打开安装目录都冲着游戏的安装目录去。 -->
    <section class="detail-game">
      <header class="detail-head">
        <div class="detail-title">
          <h1>{{ gameDisplayName(game) }}</h1>
          <button class="icon copy-name" title="复制游戏名" aria-label="复制游戏名" @click="copyName">
            <UiIcon name="copy" />
          </button>
        </div>
        <div class="detail-actions">
          <button :disabled="busy || !game.canLaunch" :title="launchTitle" @click="emit('launch')">启动</button>
          <button
            class="icon"
            :disabled="!game.installDir"
            :title="game.installDir ? '打开安装目录' : '还没有安装目录可以打开'"
            aria-label="打开安装目录"
            @click="openInstallDir"
          >
            <UiIcon name="folder" />
          </button>
          <button
            class="icon"
            :disabled="busy"
            title="更多操作：重命名、推送资料、安装目录、启动程序、进程名、从列表移除"
            aria-label="更多操作"
            @click="openMore"
          >
            <UiIcon name="more" />
          </button>
          <button
            class="icon danger"
            :disabled="busy || game.running.length > 0"
            :title="purgeTitle"
            :aria-label="purgeAction"
            @click="emit('purgeGame')"
          >
            <UiIcon name="trash" />
          </button>
        </div>
      </header>

      <!-- 系统标签和自定义分类各占一行，统一收在标签区块里，不散在标题两边。 -->
      <div class="detail-tags">
        <div class="detail-tags-row">
          <span class="detail-tags-label">标签</span>
          <span
            v-for="tag in infoTags"
            :key="tag.label + tag.title"
            class="tag"
            :class="tag.tone"
            :title="tag.title"
          >{{ tag.label }}</span>
        </div>
        <div v-if="gameTags.length" class="detail-tags-row">
          <span class="detail-tags-label">分类</span>
          <span v-for="c in gameTags" :key="c" class="chip">{{ c }}</span>
        </div>
      </div>

      <div class="install-line">
        <template v-if="game.installDir">
          <span class="install-dir" :title="game.installDir">{{ installLine }}</span>
          <button
            v-if="game.installState === 'uninstalled'"
            :disabled="busy"
            title="游戏换了位置或者重装过的话，重新指定一下安装目录"
            @click="emit('setInstallDir')"
          >
            重新指定…
          </button>
          <button
            v-if="canMoveInstall"
            :disabled="busy"
            title="把整个游戏文件夹搬进游戏位置：先复制、逐文件校验，记录改好之后才删旧文件夹"
            @click="emit('moveInstall')"
          >
            移到游戏位置…
          </button>
          <span v-if="moveProgress !== null" class="muted">正在搬动… {{ moveProgress }}%</span>
        </template>
        <span v-else-if="game.steamAppId" class="muted">通过 Steam 启动。</span>
        <template v-else>
          <span class="muted">没找到游戏装在哪里，可能已经卸载。</span>
          <button
            :disabled="busy"
            title="告诉 SaveHub 游戏装在哪个文件夹，之后就能启动它，列表里也不再是灰的"
            @click="emit('setInstallDir')"
          >
            指定目录…
          </button>
        </template>
      </div>
    </section>

    <ContextMenu
      v-if="moreMenu"
      :x="moreMenu.x"
      :y="moreMenu.y"
      :items="moreItems"
      @close="moreMenu = null"
    />

    <!-- 下半部分一：原始存档。游戏自己目录里的文件，这里只负责看位置和状态。 -->
    <section class="section">
      <div class="section-head">
        <h2>{{ rawSectionTitle }}</h2>
        <div class="row-actions">
          <button class="primary" :disabled="busy || cannotBackup" :title="syncTitle" @click="emit('sync')">
            同步存档
          </button>
          <button
            v-if="!game.registryKey"
            class="icon"
            :disabled="!game.present"
            :title="game.present ? '打开原始存档目录' : '原始存档目录不存在，打不开'"
            aria-label="打开原始存档目录"
            @click="emit('openPath', game.path)"
          >
            <UiIcon name="folder" />
          </button>
        </div>
      </div>
      <div class="save-where">
        <span class="save-where-label">{{ saveLocationLabel }}</span>
        <span class="save-path" :title="savePath">{{ savePath }}</span>
        <button
          v-if="!game.registryKey"
          :disabled="busy"
          title="存档位置认得不对时（比如存档其实在游戏安装目录里），自己指一下真正的文件夹"
          @click="emit('setSaveDir')"
        >
          改位置…
        </button>
        <span v-if="game.present">{{ localSummary }}</span>
      </div>
      <div v-for="extra in extraSavePaths" :key="extra" class="save-where">
        <span class="save-where-label">额外存档位置</span>
        <span class="save-path" :title="extra">{{ extra }}</span>
      </div>
      <div v-if="game.playMode === 'online'" class="banner">
        这是在线游戏（网游）：游戏进度主要保存在服务器，本地目录里的文件多半是设置和缓存。下面只按文件列出备份内容，不按存档位统计，也不提供按存档位的 AI 解读。
      </div>

      <div v-if="game.running.length" class="banner warn">
        检测到游戏可能正在运行（{{ game.running.join('、') }}）。退出游戏之前不能把备份存档恢复到原始存档；
        这时备份出来的内容可能不完整。
      </div>
      <div v-else-if="!game.present" class="banner warn">
        <template v-if="game.registryKey">
          注册表存档不存在，游戏可能还没运行过，或者进度已经被清掉了。恢复备份存档时会把这个注册表位置重新写回来。
        </template>
        <template v-else>
          原始存档目录不存在，游戏可能已经卸载或者换了位置。恢复备份存档时会把它重新写回这个位置。
        </template>
      </div>
      <div v-else-if="game.tooLarge" class="banner warn">
        {{ game.registryKey ? '注册表存档超过了单份 200 MB 的上限，暂时不能备份。' : '原始存档目录超过了单份 200 MB 的上限，暂时不能备份。' }}
      </div>
    </section>

    <!-- 下半部分二：备份存档。SaveHub 存下的整套副本，当前的和旧的都在这里。 -->
    <section class="section">
      <div class="section-head">
        <h2>备份存档</h2>
        <div class="row-actions">
          <button
            class="icon"
            :disabled="!canOpenBackupsFolder"
            :title="backupsOpenTitle"
            aria-label="打开备份存档存放目录"
            @click="openBackupsFolder"
          >
            <UiIcon name="folder" />
          </button>
        </div>
      </div>

      <!-- 存放位置：像 Steam 的库文件夹，每款游戏的备份可以放在不同的地方。 -->
      <div class="save-where">
        <span class="save-where-label">备份存放位置</span>
        <span class="save-path" :title="game.locationPath">{{ game.locationPath }}</span>
        <span v-if="game.locationDefault && !locationMissing" class="badge">默认</span>
        <span v-if="locationMissing" class="badge danger" title="这个存放位置现在打不开，可能盘没插上。放在这里的备份存档暂时用不了">位置打不开</span>
        <button :disabled="busy" :title="moveTitle" @click="emit('moveBackup')">移动到…</button>
      </div>

      <!-- 当前备份存档：整套备份的概况。下面按游戏里的存档位列出来。 -->
      <div v-if="current" class="save-current">
        <div class="save-current-main">
          <span class="save-current-title">当前备份存档</span>
          <span class="save-current-info">{{ current.time }} · {{ currentSummary }}</span>
          <span v-if="current.missing" class="badge danger">备份存档文件丢失</span>
        </div>
        <div class="row-actions">
          <button
            class="icon"
            :disabled="!canOpenCurrentBackup"
            :title="backupOpenTitle(current.missing, '当前备份存档')"
            aria-label="打开当前备份存档的位置"
            @click="openBackupFolder(current)"
          >
            <UiIcon name="folder" />
          </button>
          <button
            class="icon"
            :disabled="busy || current.missing || game.running.length > 0"
            :title="game.running.length ? '游戏正在运行，先退出游戏' : (game.registryKey ? '全部恢复：把当前备份存档整套写回注册表存档位置，覆盖现在的 PlayerPrefs' : '全部恢复：把当前备份存档整套放回原始存档位置，覆盖现在的原始存档')"
            aria-label="全部恢复当前备份存档"
            @click="emit('restore', current)"
          >
            <UiIcon name="restore" />
          </button>
          <button
            class="icon danger"
            :disabled="busy"
            title="删除当前备份存档"
            aria-label="删除当前备份存档"
            @click="emit('deleteSnapshot', current)"
          >
            <UiIcon name="trash" />
          </button>
        </div>
      </div>
      <p v-else class="save-empty muted">
        {{
          game.playMode === 'online'
            ? '还没有备份存档。需要保存本地设置/缓存时可以点「同步存档」，但网游的进度在服务器上。'
            : '还没有备份存档，点「同步存档」备份原始存档。'
        }}
      </p>

      <!-- 当前备份存档按游戏里的存档位列出来：一个存档位可能包含多个文件，摘要优先看它的主文件。 -->
      <div v-if="current && !current.missing" class="save-files">
        <p v-if="game.registryKey" class="save-file-note">
          注册表存档按整套同步和恢复：同步时导出当前的 Unity PlayerPrefs，恢复时整套写回，不按单个文件或存档位操作。
        </p>
        <template v-else>
        <p v-if="game.playMode === 'online'" class="save-file-note">
          这是在线游戏，本地内容不按存档位整理；备份存档里的文件收在下面的「按文件查看」里。
        </p>
        <p v-else-if="slots.state === 'idle' || slots.state === 'loading'" class="save-file-note">正在整理存档…</p>
        <p v-else-if="slots.state === 'error'" class="save-file-note error">{{ slots.error }}</p>
        <template v-else>
          <div v-if="manualSlots.length || autoSlots.length" class="slots-headline">
            <span
              class="muted"
              :title="slots.slotLimit > 0 ? `已用 ${manualSlots.length} 个，游戏内共 ${slots.slotLimit} 个存档位` : undefined"
            >
              {{ manualSlotCount }} 个存档位
              <template v-if="autoSlots.length"> · {{ autoSlots.length }} 个自动存档</template>
            </span>
            <button
              v-if="manualSlots.some((s) => !s.analysis)"
              class="icon"
              :disabled="busy || anyAnalyzing"
              :title="anyAnalyzing ? '正在解读…' : 'AI 解读全部：把所有还没解读的存档位依次交给 AI 解读'"
              aria-label="AI 解读全部"
              @click="emit('analyzeAll')"
            >
              <span v-if="anyAnalyzing" class="spinner" aria-hidden="true" />
              <UiIcon v-else name="sparkle" />
            </button>
          </div>
          <div v-if="manualSlots.length" class="rows save-slot-rows">
            <SaveSlotCard
              v-for="slot in manualSlots"
              :key="slot.key"
              :slot="slot"
              :busy="busy"
              :running="game.running"
              :analyzing="!!analyzing[slot.key]"
              :can-open-backup="canOpenCurrentBackup"
              :open-backup-title="slotBackupTitle(slot)"
              @restore="emit('restoreSlot', slot)"
              @analyze="emit('analyzeSlot', slot.key)"
              @open-backup="openCurrentSlotFolder(slot)"
            />
          </div>
          <p v-else-if="!autoSlots.length" class="save-file-note">
            没有找到像游戏存档的文件。
          </p>

          <CollapsePanel
            v-if="autoSlots.length"
            class="save-auto"
            :title="`自动存档（${autoSlots.length} 个）`"
            note="游戏自动轮换保存的，不算手动存档位"
            :default-open="!manualSlots.length"
          >
            <div class="rows save-slot-rows">
              <SaveSlotCard
                v-for="slot in autoSlots"
                :key="slot.key"
                :slot="slot"
                :busy="busy"
                :running="game.running"
                :analyzing="!!analyzing[slot.key]"
                :can-open-backup="canOpenCurrentBackup"
                :open-backup-title="slotBackupTitle(slot)"
                @restore="emit('restoreSlot', slot)"
                @analyze="emit('analyzeSlot', slot.key)"
                @open-backup="openCurrentSlotFolder(slot)"
              />
            </div>
          </CollapsePanel>

        </template>

        <!-- 按文件查看：保留原来的逐文件恢复和摘要，收起来不占地方。 -->
        <CollapsePanel class="save-byfile" :title="`按文件查看（${files.files.length} 个文件）`">
          <p v-if="files.listState === 'idle' || files.listState === 'loading'" class="save-file-note">
            正在读取备份存档里的文件…
          </p>
          <p v-else-if="files.listState === 'error'" class="save-file-note error">{{ files.listError }}</p>
          <p v-else-if="!files.files.length" class="save-file-note">这份备份存档里没有文件。</p>
          <div v-else class="rows">
            <div v-for="f in files.files" :key="f.name" class="save-file">
              <div class="row save-file-row">
                <div class="row-main">
                  <div class="row-title save-file-name" :title="f.name">{{ f.name }}</div>
                  <div class="row-info">修改于 {{ f.modified }} · {{ formatSize(f.size) }}</div>
                </div>
                <div class="row-actions">
                  <button
                    class="icon"
                    :disabled="!canOpenCurrentBackup"
                    :title="currentItemOpenTitle('「' + f.name + '」')"
                    :aria-label="`打开 ${f.name} 的备份位置`"
                    @click="openCurrentItemFolder(f.name)"
                  >
                    <UiIcon name="folder" />
                  </button>
                  <button
                    class="icon"
                    :disabled="busy"
                    :title="files.open === f.name ? '收起摘要' : '看看这个文件里大概存了什么'"
                    :aria-label="files.open === f.name ? `收起 ${f.name} 的摘要` : `查看 ${f.name} 的摘要`"
                    :aria-expanded="files.open === f.name"
                    @click="emit('showFileSummary', f.name)"
                  >
                    <UiIcon :name="files.open === f.name ? 'chevron-up' : 'chevron-down'" />
                  </button>
                  <button
                    class="icon"
                    :disabled="busy || game.running.length > 0"
                    :title="game.running.length ? '游戏正在运行，先退出游戏' : '恢复：只把这个文件放回原始存档，别的不动'"
                    :aria-label="`恢复 ${f.name}`"
                    @click="emit('restoreFile', f.name)"
                  >
                    <UiIcon name="restore" />
                  </button>
                </div>
              </div>
              <div v-if="files.open === f.name" class="save-file-view">
                <FileViewPanel :view="files.view" @raw="emit('showFileRaw')" />
              </div>
            </div>
          </div>
        </CollapsePanel>
        </template>
      </div>
    </section>

    <section v-if="kept.length" class="section">
      <div class="section-head">
        <h2>
          旧备份存档
          <span class="muted" title="被新的当前备份存档顶替的、恢复原始存档前自动保存的备份存档放在这里，满了从最旧的开始淘汰">
            {{ kept.length }} 份
          </span>
        </h2>
        <button
          class="icon danger"
          :disabled="busy"
          title="清空全部旧备份存档（当前备份存档不受影响）"
          aria-label="清空全部旧备份存档"
          @click="emit('clearKept')"
        >
          <UiIcon name="trash" />
        </button>
      </div>
      <div class="rows">
        <div v-for="snap in kept" :key="snap.id" class="row">
          <div class="row-main">
            <div class="row-info">
              <span class="origin">{{ originLabel[snap.origin] ?? snap.origin }}</span>
              {{ snap.time }} · {{ summary(snap) }}
              <span v-if="snap.missing" class="badge danger">备份存档文件丢失</span>
            </div>
          </div>
          <div class="row-actions">
            <button
              class="icon"
              :disabled="!canOpenBackupsFolder || snap.missing"
              :title="backupOpenTitle(snap.missing, '这份旧备份存档')"
              aria-label="打开这份旧备份存档的位置"
              @click="openBackupFolder(snap)"
            >
              <UiIcon name="folder" />
            </button>
            <button
              class="icon"
              :disabled="busy || snap.missing || game.running.length > 0"
              :title="game.running.length ? '游戏正在运行，先退出游戏' : (game.registryKey ? '全部恢复：把这份旧备份存档整套写回注册表存档位置，覆盖现在的 PlayerPrefs' : '全部恢复：把这份旧备份存档整套放回原始存档位置，覆盖现在的原始存档')"
              aria-label="全部恢复这份旧备份存档"
              @click="emit('restore', snap)"
            >
              <UiIcon name="restore" />
            </button>
            <button
              v-if="!game.registryKey"
              class="icon"
              :disabled="busy || snap.missing"
              title="单独恢复：从这份旧备份存档里挑文件放回原始存档，别的不动"
              aria-label="单独恢复"
              @click="emit('restoreFiles', snap)"
            >
              <UiIcon name="restore-file" />
            </button>
            <button
              class="icon danger"
              :disabled="busy"
              title="删除这份旧备份存档"
              aria-label="删除这份旧备份存档"
              @click="emit('deleteSnapshot', snap)"
            >
              <UiIcon name="trash" />
            </button>
          </div>
        </div>
      </div>
    </section>
  </article>
</template>
