<script setup lang="ts">
// 列表里的一行游戏：平铺和分类树两种模式都用它。
import { snapshotIn } from '../api'
import type { CategoryView, Game } from '../api'

defineProps<{ game: Game; categories: CategoryView[]; selectedId: string | null }>()
defineEmits<{
  select: [id: string]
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
  <li
    class="game-item"
    :class="{ selected: game.id === selectedId }"
    :title="rowTitle(game)"
    @click="$emit('select', game.id)"
    @contextmenu.prevent="$emit('menu', game, $event.clientX, $event.clientY)"
  >
    <span v-if="game.running.length" class="running-dot" title="检测到游戏可能正在运行" />
    <img v-if="game.iconUrl" class="game-icon" :src="game.iconUrl" alt="" loading="lazy" />
    <span v-else class="game-icon placeholder" aria-hidden="true">{{ game.name.slice(0, 1).toUpperCase() }}</span>
    <span class="game-name">{{ game.name }}</span>
    <span v-for="c in chips(game, categories)" :key="c" class="chip">{{ c }}</span>
    <span v-if="game.categories.length > 2" class="chip" :title="game.categories.join('、')">
      +{{ game.categories.length - 2 }}
    </span>
    <span v-if="!game.present" class="badge" title="存档目录不存在，游戏可能已卸载">目录不存在</span>
    <span v-if="!game.trusted" class="badge">未确认</span>
    <span class="game-count">{{ used(game) }}/{{ game.slots.length }}</span>
  </li>
</template>
