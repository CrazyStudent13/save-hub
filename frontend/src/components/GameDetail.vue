<script setup lang="ts">
import { computed, ref } from 'vue'
import { formatSize, originLabel, snapshotIn } from '../api'
import type { CategoryView, Game, Slot, SnapshotView } from '../api'
import CategoryMenu from './CategoryMenu.vue'
import ContextMenu, { type MenuItem } from './ContextMenu.vue'

const props = defineProps<{ game: Game; busy: boolean; categories: CategoryView[] }>()

const emit = defineEmits<{
  backup: [slotId: string]
  restore: [snapshot: SnapshotView]
  deleteSnapshot: [snapshot: SnapshotView]
  launch: []
  renameGame: []
  setExe: []
  setInstallDir: []
  removeGame: []
  addSlot: []
  renameSlot: [slot: Slot]
  removeSlot: [slot: Slot]
  clearKept: []
  openPath: [path: string]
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

// 每个插槽和它里面放着的快照配成一对，模板里不用反复查找。
const slotRows = computed(() =>
  props.game.slots.map((slot) => ({ slot, snap: snapshotIn(props.game, slot.id) })),
)
// 留底：不在任何插槽里的快照。
const kept = computed(() => props.game.snapshots.filter((s) => !s.slotId))

// 备份不了的情形：目录不在，或者超过单份上限。
const cannotBackup = computed(() => !props.game.present || props.game.tooLarge)

const engineLabel: Record<string, string> = {
  unity: 'Unity',
  unreal: '虚幻引擎',
  renpy: "Ren'Py",
  godot: 'Godot',
  'steam-emu': 'Steam 模拟器',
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
</script>

<template>
  <article class="detail">
    <header class="detail-head">
      <div class="detail-title">
        <h1>
          {{ game.name }}
          <span v-if="!game.trusted" class="badge" title="嗅探时没有找到明确的引擎特征，请确认这确实是存档目录">未确认</span>
        </h1>
        <div class="detail-path" :title="game.path">{{ game.path }}</div>
        <div class="detail-meta">
          <span v-if="game.kind">{{ engineLabel[game.kind] ?? game.kind }}</span>
          <span v-if="game.steamAppId">Steam {{ game.steamAppId }}</span>
          <span v-if="game.installDir" class="install-dir" :title="game.installDir">
            安装于 {{ game.installDir }}
          </span>
          <span v-if="game.present">
            本地 {{ game.localFiles }} 个文件 · {{ formatSize(game.localSize) }}
            <template v-if="game.localTime"> · 改动于 {{ game.localTime }}</template>
          </span>
        </div>
        <div v-if="gameTags.length" class="detail-tags">
          <span v-for="c in gameTags" :key="c" class="chip">{{ c }}</span>
        </div>
      </div>
      <div class="detail-actions">
        <button
          :disabled="busy || !game.canLaunch"
          :title="game.canLaunch ? '启动这款游戏，顺便确认它是不是真的还装着' : '没有找到安装信息，不知道怎么启动'"
          @click="emit('launch')"
        >
          启动
        </button>
        <button :disabled="!game.present" title="在文件管理器里打开存档目录" @click="emit('openPath', game.path)">
          打开目录
        </button>
        <button :disabled="busy" @click="emit('renameGame')">重命名</button>
        <button :disabled="busy" title="给这款游戏挂上分类标签" @click="openCatMenu">分类</button>
        <button :disabled="busy" title="进程名、移除" @click="openMore">更多</button>
      </div>
    </header>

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

    <section class="section">
      <div class="section-head">
        <h2>插槽</h2>
        <button :disabled="busy" @click="emit('addSlot')">添加插槽</button>
      </div>
      <div class="rows">
        <div v-for="{ slot, snap } in slotRows" :key="slot.id" class="row">
          <div class="row-main">
            <button class="link row-title" :disabled="busy" :title="slot.name" @click="emit('renameSlot', slot)">
              {{ slot.name }}
            </button>
            <template v-if="snap">
              <div class="row-info">
                {{ snap.time }} · {{ summary(snap) }}
                <span v-if="snap.missing" class="badge danger">压缩包丢失</span>
              </div>
            </template>
            <div v-else class="row-info muted">空插槽</div>
          </div>
          <div class="row-actions">
            <button
              class="primary"
              :disabled="busy || cannotBackup"
              :title="cannotBackup ? '存档目录不存在或者超过上限，不能备份' : '把本地存档备份到这个插槽'"
              @click="emit('backup', slot.id)"
            >
              备份到此处
            </button>
            <template v-if="snap">
              <button
                :disabled="busy || snap.missing || game.running.length > 0"
                :title="game.running.length ? '游戏正在运行，先退出游戏' : '用这份存档覆盖本地存档'"
                @click="emit('restore', snap)"
              >
                恢复
              </button>
              <button :disabled="busy" @click="emit('deleteSnapshot', snap)">删除</button>
            </template>
            <button
              v-else-if="game.slots.length > 1"
              class="icon"
              :disabled="busy"
              title="移除这个空插槽"
              @click="emit('removeSlot', slot)"
            >
              ×
            </button>
          </div>
        </div>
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
              <span v-if="snap.missing" class="badge danger">压缩包丢失</span>
            </div>
          </div>
          <div class="row-actions">
            <button
              :disabled="busy || snap.missing || game.running.length > 0"
              :title="game.running.length ? '游戏正在运行，先退出游戏' : '用这份存档覆盖本地存档'"
              @click="emit('restore', snap)"
            >
              恢复
            </button>
            <button :disabled="busy" @click="emit('deleteSnapshot', snap)">删除</button>
          </div>
        </div>
      </div>
    </section>
  </article>
</template>
