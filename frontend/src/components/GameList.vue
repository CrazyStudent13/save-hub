<script setup lang="ts">
import { computed, ref } from 'vue'
import FilterDropdown from './FilterDropdown.vue'
import GameRow from './GameRow.vue'
import type { CategoryView, Game } from '../api'

// games 是已经按分类和搜索条件筛过的列表，筛选在 App.vue 里做，选中哪一款也以它为准。
// total 是库里全部游戏数，用来区分「一个游戏都没有」和「筛不出东西来」。
// uncategorized 是没挂任何分类的游戏数（按全库算，不是按筛过的）。
// categories 是分类总名单，筛选下拉和行上的小标签都用它定顺序。
const props = defineProps<{
  games: Game[]
  total: number
  categories: CategoryView[]
  uncategorized: number
  selectedId: string | null
}>()
const query = defineModel<string>('query', { default: '' })
// null 是全部分类；空串是未分类（分类名不可能是空串）；其他值是分类名。
const filter = defineModel<string | null>('filter', { default: null })
defineEmits<{
  select: [id: string]
  manageCategories: []
  menu: [game: Game, x: number, y: number]
}>()

// ---- 分类筛选的选项 ----
const filterOptions = computed(() => [
  { value: null as string | null, label: '全部分类' },
  { value: '' as string | null, label: `未分类（${props.uncategorized}）` },
  ...props.categories.map((c) => ({ value: c.name as string | null, label: `${c.name}（${c.count}）` })),
])

// ---- 显示方式：平铺一份，或者按分类收成可展开收起的树 ----
type ViewMode = 'flat' | 'tree'
const view = ref<ViewMode>(localStorage.getItem('savehub.view') === 'tree' ? 'tree' : 'flat')
function setView(v: ViewMode) {
  view.value = v
  localStorage.setItem('savehub.view', v)
}

// ---- 分类树 ----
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
      <input id="game-search" v-model="query" type="search" placeholder="搜索游戏、路径或分类" aria-label="搜索游戏" />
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
          title="按分类树显示"
          aria-label="按分类树显示"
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
    <div class="sidebar-filter">
      <FilterDropdown v-model="filter" :options="filterOptions" />
      <button class="mini" title="新建、改名、删除分类或调整顺序" @click="$emit('manageCategories')">管理分类</button>
    </div>

    <ul v-if="view === 'flat'" class="game-list">
      <GameRow
        v-for="g in games"
        :key="g.id"
        :game="g"
        :categories="categories"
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
          <span class="tree-chevron" :class="{ open: isOpen(group.name) }">▸</span>
          <span class="tree-name">{{ group.name }}</span>
          <span class="game-count">{{ group.games.length }}</span>
        </button>
        <ul v-if="isOpen(group.name)">
          <GameRow
            v-for="g in group.games"
            :key="group.name + g.id"
            :game="g"
            :categories="categories"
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
