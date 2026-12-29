<script setup lang="ts">
import { computed, ref } from 'vue'
import FilterDropdown from './FilterDropdown.vue'
import GameRow from './GameRow.vue'
import { infoSourceLabel, type CategoryView, type Game } from '../api'

// games 是已经按状态、联机方式、分类和搜索条件筛过的列表，筛选在 App.vue 里做，选中哪一款也以它为准。
// total 是库里全部游戏数，用来区分「一个游戏都没有」和「筛不出东西来」。
// uncategorized 是没挂任何分类的游戏数（按全库算，不是按筛过的）。
// onlineCount / hybridCount / singleCount 是三种联机方式的计数，按全库算，给联机方式下拉用。
// installedCount / uninstalledCount / unknownCount 是按全库算的三种安装状态数，给状态下拉用。
// infoSourceCounts 是按全库算的各信息来源游戏数，键和 api.ts 的 infoSourceLabel 对应。
// categories 是分类总名单，筛选下拉和分类树都用它定顺序。
const props = defineProps<{
  games: Game[]
  total: number
  categories: CategoryView[]
  uncategorized: number
  onlineCount: number
  singleCount: number
  hybridCount: number
  installedCount: number
  uninstalledCount: number
  unknownCount: number
  infoSourceCounts: Record<string, number>
  selectedId: string | null
}>()
const query = defineModel<string>('query', { default: '' })
// null 是全部分类；空串是未分类（分类名不可能是空串）；其他值是分类名。
const filter = defineModel<string | null>('filter', { default: null })
// null 是全部状态；installed、uninstalled、unknown 和 Go 侧的 InstallState 一致。
const status = defineModel<string | null>('status', { default: null })
// null 是全部联机方式；online、hybrid、single 是三种值，独立于玩家自定义分类。
const mode = defineModel<string | null>('mode', { default: null })
// null 是全部信息来源；其他值是资料字段的来源键，选项跟 api.ts 的 infoSourceLabel 走。
const source = defineModel<string | null>('source', { default: null })
defineEmits<{
  select: [id: string]
  manageCategories: []
  menu: [game: Game, x: number, y: number]
}>()

// ---- 安装状态的选项。侧栏窄，按钮上只放得下简短的说法，带计数的全名在下拉里。 ----
const statusOptions = computed(() => [
  { value: null as string | null, label: '全部状态', short: '状态' },
  { value: 'installed' as string | null, label: `已安装（${props.installedCount}）`, short: '已安装' },
  { value: 'uninstalled' as string | null, label: `未安装（${props.uninstalledCount}）`, short: '未安装' },
  { value: 'unknown' as string | null, label: `未找到安装目录（${props.unknownCount}）`, short: '未找到' },
])

// ---- 联机方式：独立于自定义分类的一条筛选 ----
const modeOptions = computed(() => [
  { value: null as string | null, label: '全部联机方式', short: '联机' },
  { value: 'online' as string | null, label: `网游（${props.onlineCount}）`, short: '网游' },
  { value: 'hybrid' as string | null, label: `含联机（${props.hybridCount}）`, short: '含联机' },
  { value: 'single' as string | null, label: `纯单机（${props.singleCount}）`, short: '纯单机' },
])

// ---- 信息来源筛选：只列本地登记过且有游戏的来源，顺序跟 infoSourceLabel 一致 ----
const sourceOptions = computed(() => [
  { value: null as string | null, label: '全部信息来源', short: '来源' },
  ...Object.entries(props.infoSourceCounts)
    .filter(([, count]) => count > 0)
    .map(([key, count]) => ({
      value: key as string | null,
      label: `${infoSourceLabel[key] ?? key}（${count}）`,
      short: infoSourceLabel[key] ?? key,
    })),
])

// ---- 自定义分类筛选的选项：联机方式不在这里面，另有一条下拉 ----
const filterOptions = computed(() => [
  { value: null as string | null, label: '全部分类', short: '分类' },
  ...props.categories.map((c) => ({
    value: c.name as string | null,
    label: `${c.name}（${c.count}）`,
    short: c.name,
  })),
  { value: '' as string | null, label: `未分类（${props.uncategorized}）`, short: '未分类' },
])

// ---- 显示方式：平铺一份，或者按分类收成可展开收起的树 ----
type ViewMode = 'flat' | 'tree'
const view = ref<ViewMode>(localStorage.getItem('savehub.view') === 'tree' ? 'tree' : 'flat')
function setView(v: ViewMode) {
  view.value = v
  localStorage.setItem('savehub.view', v)
}

// ---- 分类树 ----
// 分类树只放玩家的自定义分类和「未分类」；联机方式是上面的独立筛选，不在这里分组。
// 挂了多个分类的游戏会在每个分类下都出现；没挂分类的收进「未分类」。空的组不显示。
const collapsed = ref<string[]>([])
function toggleGroup(name: string) {
  collapsed.value = collapsed.value.includes(name)
    ? collapsed.value.filter((n) => n !== name)
    : [...collapsed.value, name]
}
function isOpen(name: string): boolean {
  return !collapsed.value.includes(name)
}

const groups = computed(() => {
  const out: { name: string; games: Game[] }[] = []
  for (const c of props.categories) {
    const games = props.games.filter((g) => g.categories.includes(c.name))
    if (games.length) out.push({ name: c.name, games })
  }
  const none = props.games.filter((g) => !g.categories.length)
  if (none.length) out.push({ name: '未分类', games: none })
  return out
})
</script>

<template>
  <aside class="sidebar">
    <div class="sidebar-search">
      <input
        id="game-search"
        v-model="query"
        type="search"
        placeholder="搜索游戏、路径或分类"
        aria-label="搜索游戏"
        title="搜索游戏名、路径、自定义分类或联机方式"
      />
      <div class="view-toggle" role="group" aria-label="列表显示方式">
        <button
          :class="{ active: view === 'flat' }"
          title="平铺显示"
          aria-label="平铺显示"
          @click="setView('flat')"
        >
          <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round">
            <path d="M5.5 4.5h8M5.5 8h8M5.5 11.5h8M2.5 4.5h.01M2.5 8h.01M2.5 11.5h.01" />
          </svg>
        </button>
        <button
          :class="{ active: view === 'tree' }"
          title="按自定义分类分组显示"
          aria-label="按自定义分类分组显示"
          @click="setView('tree')"
        >
          <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round">
            <rect x="5.5" y="1.5" width="5" height="3" rx="0.5" />
            <rect x="1.5" y="11.5" width="5" height="3" rx="0.5" />
            <rect x="9.5" y="11.5" width="5" height="3" rx="0.5" />
            <path d="M8 4.5v2M4 11.5v-3h8v3" stroke-linecap="round" />
          </svg>
        </button>
      </div>
    </div>
    <!-- 四个筛选条件保持一行；管理分类收在分类下拉底部。 -->
    <div class="sidebar-filter">
      <FilterDropdown v-model="status" :options="statusOptions" />
      <FilterDropdown v-model="mode" :options="modeOptions" />
      <FilterDropdown v-model="source" :options="sourceOptions" />
      <FilterDropdown
        v-model="filter"
        :options="filterOptions"
        action-label="管理分类…"
        @action="$emit('manageCategories')"
      />
    </div>

    <ul v-if="view === 'flat'" class="game-list">
      <GameRow
        v-for="g in games"
        :key="g.id"
        :game="g"
        :selected-id="selectedId"
        @select="$emit('select', $event)"
        @menu="(game, x, y) => $emit('menu', game, x, y)"
      />
      <li v-if="!games.length" class="game-list-empty">
        {{ total ? '没有匹配的游戏' : '还没有游戏' }}
      </li>
    </ul>

    <div v-else class="game-list">
      <section v-for="group in groups" :key="group.name" class="tree-group">
        <button class="tree-head" :title="isOpen(group.name) ? '收起' : '展开'" @click="toggleGroup(group.name)">
          <span class="tree-sign">{{ isOpen(group.name) ? '−' : '+' }}</span>
          <span class="tree-name">{{ group.name }}</span>
          <span class="tree-count">({{ group.games.length }})</span>
        </button>
        <ul v-if="isOpen(group.name)">
          <GameRow
            v-for="g in group.games"
            :key="group.name + g.id"
            :game="g"
            :selected-id="selectedId"
            @select="$emit('select', $event)"
            @menu="(game, x, y) => $emit('menu', game, x, y)"
          />
        </ul>
      </section>
      <div v-if="!groups.length" class="game-list-empty">
        {{ total ? '没有匹配的游戏' : '还没有游戏' }}
      </div>
    </div>
  </aside>
</template>
