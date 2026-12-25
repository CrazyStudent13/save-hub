<script setup lang="ts">
import { snapshotIn } from '../api'
import type { CategoryView, Game } from '../api'

// games 是已经按分类和搜索条件筛过的列表，筛选在 App.vue 里做，选中哪一款也以它为准。
// total 是库里全部游戏数，用来区分「一个游戏都没有」和「筛不出东西来」。
// uncategorized 是没挂任何分类的游戏数（按全库算，不是按筛过的）。
// categories 是分类总名单，筛选下拉和行上的小标签都用它定顺序。
defineProps<{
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

// 已用掉的插槽数，显示成「2/3」这样的进度。
function used(game: Game): number {
  return game.slots.filter((slot) => snapshotIn(game, slot.id)).length
}

// 行上最多显示两个分类标签，多了用 +N 表示；顺序按分类总名单排。
function chips(game: Game, categories: CategoryView[]): string[] {
  return [...game.categories]
    .sort((a, b) => categories.findIndex((c) => c.name === a) - categories.findIndex((c) => c.name === b))
    .slice(0, 2)
}

// 悬停提示里带上名字和分类，行太窄看不全的时候有用。
function rowTitle(game: Game): string {
  const cats = game.categories.length ? `\n分类：${game.categories.join('、')}` : ''
  return `${game.name}${cats}\n${game.path}`
}
</script>

<template>
  <aside class="sidebar">
    <div class="sidebar-search">
      <input id="game-search" v-model="query" type="search" placeholder="搜索游戏、路径或分类" aria-label="搜索游戏" />
    </div>
    <div class="sidebar-filter">
      <select v-model="filter" aria-label="按分类筛选">
        <option :value="null">全部分类</option>
        <option value="">未分类（{{ uncategorized }}）</option>
        <option v-for="c in categories" :key="c.name" :value="c.name">{{ c.name }}（{{ c.count }}）</option>
      </select>
      <button title="新建、改名、删除分类或调整顺序" @click="$emit('manageCategories')">管理分类</button>
    </div>
    <ul class="game-list">
      <li
        v-for="g in games"
        :key="g.id"
        class="game-item"
        :class="{ selected: g.id === selectedId }"
        :title="rowTitle(g)"
        @click="$emit('select', g.id)"
        @contextmenu.prevent="$emit('menu', g, $event.clientX, $event.clientY)"
      >
        <span v-if="g.running.length" class="running-dot" title="检测到游戏可能正在运行" />
        <span class="game-name">{{ g.name }}</span>
        <span v-for="c in chips(g, categories)" :key="c" class="chip">{{ c }}</span>
        <span v-if="g.categories.length > 2" class="chip" :title="g.categories.join('、')">
          +{{ g.categories.length - 2 }}
        </span>
        <span v-if="!g.present" class="badge" title="存档目录不存在，游戏可能已卸载">目录不存在</span>
        <span v-if="!g.trusted" class="badge">未确认</span>
        <span class="game-count">{{ used(g) }}/{{ g.slots.length }}</span>
      </li>
      <li v-if="!games.length" class="game-list-empty">
        {{ total ? '没有匹配的游戏' : '还没有游戏' }}
      </li>
    </ul>
  </aside>
</template>
