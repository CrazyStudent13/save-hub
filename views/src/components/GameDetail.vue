<script setup lang="ts">
import { computed, ref } from 'vue'
import { currentSnapshotIn, formatSize, originLabel } from '../api'
import type { CategoryView, Game, SaveFilesState, SaveLayoutState, SaveSlotView, SnapshotView } from '../api'
import CategoryMenu from './CategoryMenu.vue'
import ContextMenu, { type MenuItem } from './ContextMenu.vue'
import FileViewPanel from './FileViewPanel.vue'
import SaveSlotCard from './SaveSlotCard.vue'
import CollapsePanel from './CollapsePanel.vue'

const props = defineProps<{
  game: Game
  busy: boolean
  categories: CategoryView[]
  files: SaveFilesState
  slots: SaveLayoutState
  analyzing: Record<string, boolean>
}>()

const emit = defineEmits<{
  sync: []
  restore: [snapshot: SnapshotView]
  restoreFile: [file: string] // 只把当前备份里的某一个文件放回游戏
  restoreSlot: [slot: SaveSlotView] // 把一个存档位（可能含多个文件）一起放回游戏
  analyzeSlot: [key: string] // 让 AI 解读某个存档位
  analyzeAll: [] // 让 AI 依次解读所有还没解读的存档位
  showFileSummary: [file: string] // 展开/收起一个文件的摘要
  showFileRaw: [] // 认不出格式时，退回去看原始文字
  restoreFiles: [snapshot: SnapshotView] // 留底里挑文件：列出这份备份里的文件，挑一个放回去
  deleteSnapshot: [snapshot: SnapshotView]
  launch: []
  renameGame: []
  setExe: []
  setInstallDir: []
  removeGame: []
  clearKept: []
  openPath: [path: string] // 打开一个文件夹：上半部分传游戏的安装目录，下半部分传存档目录
  changeCategories: [names: string[]]
}>()

// 「分类」按钮弹出的勾选面板，位置在按钮下面。
const catMenu = ref<{ x: number; y: number } | null>(null)
function openCatMenu(e: MouseEvent) {
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
  catMenu.value = { x: rect.left, y: rect.bottom + 4 }
}

// 「更多」收着低频的操作：安装目录、进程名和移除。
const moreMenu = ref<{ x: number; y: number } | null>(null)
function openMore(e: MouseEvent) {
  const rect = (e.currentTarget as HTMLElement).getBoundingClientRect()
  moreMenu.value = { x: rect.left, y: rect.bottom + 4 }
}
const moreItems = computed<MenuItem[]>(() => [
  {
    label: props.game.installDir ? '重新指定安装目录…' : '指定安装目录…',
    action: () => emit('setInstallDir'),
  },
  { label: '进程名…', action: () => emit('setExe') },
  { label: '移除…', danger: true, action: () => emit('removeGame') },
])

// ---- 上半部分：游戏 ----
// 安装目录那一行的说法。目录已经不在了要点明，不然用户会以为游戏还装在那儿。
const installLine = computed(() => {
  if (!props.game.installDir) return ''
  const lead = props.game.installState === 'uninstalled' ? '安装目录已经不在了：' : '安装于'
  return lead + props.game.installDir
})

const launchTitle = computed(() => {
  if (props.game.canLaunch) return '启动这款游戏，顺便确认它是不是真的还装着'
  if (props.game.installState === 'uninstalled') return '安装目录已经不在了，启动不了'
  return '没找到游戏装在哪里，启动不了。先在下面指定安装目录'
})

function openInstallDir() {
  if (props.game.installDir) emit('openPath', props.game.installDir)
}

// ---- 下半部分：存档 ----
// 当前备份：一份整套备份。界面把这份备份里的每个文件单独列出来，一行一个，点恢复只放回那一个文件。
const current = computed(() => currentSnapshotIn(props.game) ?? null)
// 留底：不在任何存档位里的备份（被新备份顶替的、恢复前自动留下的）。
const kept = computed(() => props.game.snapshots.filter((s) => !s.slotId))

// 备份不了的情形：目录不在，或者超过单份上限。
const cannotBackup = computed(() => !props.game.present || props.game.tooLarge)
const syncTitle = computed(() => {
  if (cannotBackup.value) return '存档目录不存在或者超过上限，不能备份'
  if (current.value) return '把游戏此刻的全部存档存进当前备份，旧的当前备份会进留底'
  return '把游戏此刻的全部存档存成当前备份'
})

const engineLabel: Record<string, string> = {
  unity: 'Unity',
  unreal: '虚幻引擎',
  renpy: "Ren'Py",
  godot: 'Godot',
  'steam-emu': 'Steam 模拟器',
  rpgmaker: 'RPG Maker',
}

// 头部的分类标签，按分类总名单的顺序排，和左边分类树里一致。
const gameTags = computed(() =>
  [...props.game.categories].sort(
    (a, b) =>
      props.categories.findIndex((c) => c.name === a) - props.categories.findIndex((c) => c.name === b),
  ),
)

function summary(snap: SnapshotView): string {
  return `${snap.fileCount} 个文件 · ${formatSize(snap.size)}`
}

// 当前备份那一行：认出存档位了就显示几个存档，没认出就退回按文件数说。
const currentSummary = computed(() => {
  const c = current.value
  if (!c) return ''
  // 网游不按存档位统计本地设置/缓存，只报文件数和大小。
  if (props.game.playMode === 'online') return summary(c)
  if (props.slots.state === 'ready' && manualSlots.value.length) {
    return `${manualSlots.value.length} 个存档位 · ${formatSize(c.size)}`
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
</script>

<template>
  <article class="detail">
    <!-- 上半部分：游戏本身。启动、打开目录都是冲着游戏的安装目录去的。 -->
    <section class="detail-game">
      <header class="detail-head">
        <div class="detail-title">
          <h1>
            {{ game.name }}
            <span v-if="!game.trusted" class="badge" title="嗅探时没有找到明确的引擎特征，请确认这确实是存档目录">未确认</span>
            <span
              v-if="game.playMode === 'online'"
              class="badge"
              title="联机方式：网游。进度主要保存在服务器，本地目录通常只有设置和缓存"
            >网游</span>
            <span
              v-else-if="game.playMode === 'hybrid'"
              class="badge"
              title="联机方式：含联机。买断制单机为主，另带在线模式；本地仍有真实的单机存档"
            >含联机</span>
            <span v-else class="badge" title="联机方式：纯单机。本地有真实存档，可离线游玩">纯单机</span>
          </h1>
          <div class="detail-meta">
            <span v-if="game.kind">{{ engineLabel[game.kind] ?? game.kind }}</span>
            <span v-if="game.steamAppId">Steam {{ game.steamAppId }}</span>
          </div>
          <div v-if="gameTags.length" class="detail-tags">
            <span v-for="c in gameTags" :key="c" class="chip">{{ c }}</span>
          </div>
        </div>
        <div class="detail-actions">
          <button :disabled="busy || !game.canLaunch" :title="launchTitle" @click="emit('launch')">启动</button>
          <button :disabled="!game.installDir" title="在文件管理器里打开游戏的安装目录" @click="openInstallDir">
            打开目录
          </button>
          <button :disabled="busy" @click="emit('renameGame')">重命名</button>
          <button :disabled="busy" title="给这款游戏挂上分类标签" @click="openCatMenu">分类</button>
          <button :disabled="busy" title="安装目录、进程名、移除" @click="openMore">更多</button>
        </div>
      </header>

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

    <CategoryMenu
      v-if="catMenu"
      :x="catMenu.x"
      :y="catMenu.y"
      :options="categories"
      :selected="game.categories"
      @close="catMenu = null"
      @change="(names) => emit('changeCategories', names)"
    />

    <!-- 下半部分：存档。打开目录打开的是存档目录，备份和恢复都在这里。 -->
    <section class="section">
      <div class="section-head">
        <h2>存档</h2>
        <div class="row-actions">
          <button class="primary" :disabled="busy || cannotBackup" :title="syncTitle" @click="emit('sync')">
            同步存档
          </button>
          <button :disabled="!game.present" title="在文件管理器里打开存档目录" @click="emit('openPath', game.path)">
            打开目录
          </button>
        </div>
      </div>
      <div class="save-where">
        <span class="save-path" :title="game.path">{{ game.path }}</span>
        <span v-if="game.present">
          本地 {{ game.localFiles }} 个文件 · {{ formatSize(game.localSize) }}
          <template v-if="game.localTime"> · 改动于 {{ game.localTime }}</template>
        </span>
      </div>
      <div v-if="game.playMode === 'online'" class="banner">
        这是在线游戏（网游）：游戏进度主要保存在服务器，本地目录里的文件多半是设置和缓存。下面只按文件列出本地内容，不按存档位统计，也不提供按存档位的 AI 解读。
      </div>

      <div v-if="game.running.length" class="banner warn">
        检测到游戏可能正在运行（{{ game.running.join('、') }}）。退出游戏之前不能恢复存档；
        这时备份出来的存档可能不完整。
      </div>
      <div v-else-if="!game.present" class="banner warn">
        存档目录不存在，游戏可能已经卸载或者换了位置。恢复存档时会把它重新写回这个位置。
      </div>
      <div v-else-if="game.tooLarge" class="banner warn">
        存档目录超过了单份 200 MB 的上限，暂时不能备份。
      </div>

      <!-- 当前备份：整套备份的概况。下面按游戏里的存档位列出来，没认出的文件收在「其他文件」里。 -->
      <div v-if="current" class="save-current">
        <div class="save-current-main">
          <span class="save-current-title">当前备份</span>
          <span class="save-current-info">{{ current.time }} · {{ currentSummary }}</span>
          <span v-if="current.missing" class="badge danger">备份文件丢失</span>
        </div>
        <div class="row-actions">
          <button
            :disabled="busy || current.missing || game.running.length > 0"
            :title="game.running.length ? '游戏正在运行，先退出游戏' : '把当前备份整套放回游戏，覆盖现在的全部存档'"
            @click="emit('restore', current)"
          >
            全部恢复
          </button>
          <button :disabled="busy" @click="emit('deleteSnapshot', current)">删除</button>
        </div>
      </div>
      <p v-else class="save-empty muted">
        {{
          game.playMode === 'online'
            ? '还没有备份。需要保存本地设置/缓存时可以点「同步存档」，但网游的进度在服务器上。'
            : '还没有备份。点「同步存档」把游戏现在的存档存进来。'
        }}
      </p>

      <!-- 当前备份按游戏里的存档位列出来：一个存档位可能包含多个文件，摘要优先看它的主文件。 -->
      <div v-if="current && !current.missing" class="save-files">
        <p v-if="game.playMode === 'online'" class="save-file-note">
          这是在线游戏，本地内容不按存档位整理；原始文件收在下面的「按文件查看」里。
        </p>
        <p v-else-if="slots.state === 'idle' || slots.state === 'loading'" class="save-file-note">正在整理存档…</p>
        <p v-else-if="slots.state === 'error'" class="save-file-note error">{{ slots.error }}</p>
        <template v-else>
          <div v-if="manualSlots.length || autoSlots.length" class="slots-headline">
            <span class="muted">
              识别出 {{ manualSlots.length }} 个存档位
              <template v-if="autoSlots.length"> · 另有 {{ autoSlots.length }} 个自动存档</template>
            </span>
            <button
              v-if="manualSlots.some((s) => !s.analysis)"
              :disabled="busy || anyAnalyzing"
              title="把所有还没解读的存档位依次交给 AI 解读"
              @click="emit('analyzeAll')"
            >
              {{ anyAnalyzing ? '正在解读…' : 'AI 解读全部' }}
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
              @restore="emit('restoreSlot', slot)"
              @analyze="emit('analyzeSlot', slot.key)"
            />
          </div>
          <p v-else-if="!autoSlots.length" class="save-file-note">
            没有找到像游戏存档的文件。配置、日志等都在下面的「其他文件」里。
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
                @restore="emit('restoreSlot', slot)"
                @analyze="emit('analyzeSlot', slot.key)"
              />
            </div>
          </CollapsePanel>

          <CollapsePanel
            v-if="slots.other.length"
            class="save-other"
            :title="`其他文件（${slots.other.length} 个，配置、日志、缓存等）`"
          >
            <div class="other-list">
              <span
                v-for="f in slots.other"
                :key="f.name"
                class="other-file"
                :title="`修改于 ${f.modified} · ${formatSize(f.size)}`"
              >{{ f.name }}</span>
            </div>
          </CollapsePanel>
        </template>

        <!-- 按文件查看：保留原来的逐文件恢复和摘要，收起来不占地方。 -->
        <CollapsePanel class="save-byfile" :title="`按文件查看（${files.files.length} 个文件）`">
          <p v-if="files.listState === 'idle' || files.listState === 'loading'" class="save-file-note">
            正在读取备份里的文件…
          </p>
          <p v-else-if="files.listState === 'error'" class="save-file-note error">{{ files.listError }}</p>
          <p v-else-if="!files.files.length" class="save-file-note">这份备份里没有文件。</p>
          <div v-else class="rows">
            <div v-for="f in files.files" :key="f.name" class="save-file">
              <div class="row save-file-row">
                <div class="row-main">
                  <div class="row-title save-file-name" :title="f.name">{{ f.name }}</div>
                  <div class="row-info">修改于 {{ f.modified }} · {{ formatSize(f.size) }}</div>
                </div>
                <div class="row-actions">
                  <button
                    :disabled="busy || game.running.length > 0"
                    :title="game.running.length ? '游戏正在运行，先退出游戏' : '只把这个存档文件放回游戏，别的不动'"
                    @click="emit('restoreFile', f.name)"
                  >
                    恢复
                  </button>
                  <button
                    :disabled="busy"
                    :title="files.open === f.name ? '收起摘要' : '看看这个文件里大概存了什么'"
                    :aria-expanded="files.open === f.name"
                    @click="emit('showFileSummary', f.name)"
                  >
                    {{ files.open === f.name ? '收起' : '摘要' }}
                  </button>
                </div>
              </div>
              <div v-if="files.open === f.name" class="save-file-view">
                <FileViewPanel :view="files.view" @raw="emit('showFileRaw')" />
              </div>
            </div>
          </div>
        </CollapsePanel>
      </div>
    </section>

    <section v-if="kept.length" class="section">
      <div class="section-head">
        <h2>
          留底
          <span class="muted" title="被新备份顶替的、恢复前自动留下的存档放在这里，满了从最旧的开始淘汰">
            {{ kept.length }} 份
          </span>
        </h2>
        <button :disabled="busy" @click="emit('clearKept')">清空</button>
      </div>
      <div class="rows">
        <div v-for="snap in kept" :key="snap.id" class="row">
          <div class="row-main">
            <div class="row-info">
              <span class="origin">{{ originLabel[snap.origin] ?? snap.origin }}</span>
              {{ snap.time }} · {{ summary(snap) }}
              <span v-if="snap.missing" class="badge danger">备份文件丢失</span>
            </div>
          </div>
          <div class="row-actions">
            <button
              :disabled="busy || snap.missing || game.running.length > 0"
              :title="game.running.length ? '游戏正在运行，先退出游戏' : '把这份备份整套放回游戏，覆盖现在的全部存档'"
              @click="emit('restore', snap)"
            >
              全部恢复
            </button>
            <button
              :disabled="busy || snap.missing"
              title="看看这份备份里有哪些文件，挑一个放回游戏，别的不动"
              @click="emit('restoreFiles', snap)"
            >
              单独恢复…
            </button>
            <button :disabled="busy" @click="emit('deleteSnapshot', snap)">删除</button>
          </div>
        </div>
      </div>
    </section>
  </article>
</template>
