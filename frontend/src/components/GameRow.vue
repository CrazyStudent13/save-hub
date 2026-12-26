<script setup lang="ts">
// 列表里的一行游戏：平铺和分类树两种模式都用它。分类标签只在右侧详情里显示，行上不占位置。
import { snapshotIn } from '../api'
import type { Game } from '../api'

defineProps<{ game: Game; selectedId: string | null }>()
defineEmits<{
  select: [id: string]
  menu: [game: Game, x: number, y: number]
}>()

// 已用掉的插槽数，显示成「2/3」这样的进度。
function used(game: Game): number {
  return game.slots.filter((slot) => snapshotIn(game, slot.id)).length
}

// 悬停提示里带上名字、分类和安装状态，行太窄看不全的时候有用。
function rowTitle(game: Game): string {
  const cats = game.categories.length ? `\n分类：${game.categories.join('、')}` : ''
  const state = game.installed ? '本地已安装' : '本地未安装'
  return `${game.name}${cats}\n状态：${state}\n${game.path}`
}
</script>

<template>
  <li
    class="game-item"
    :class="{ selected: game.id === selectedId, missing: !game.installed }"
    :title="rowTitle(game)"
    @click="$emit('select', game.id)"
    @contextmenu.prevent="$emit('menu', game, $event.clientX, $event.clientY)"
  >
    <span v-if="game.running.length" class="running-dot" title="检测到游戏可能正在运行" />
    <img v-if="game.iconUrl" class="game-icon" :src="game.iconUrl" alt="" loading="lazy" />
    <span v-else class="game-icon placeholder" aria-hidden="true">{{ game.name.slice(0, 1).toUpperCase() }}</span>
    <span class="game-name">{{ game.name }}</span>
    <span v-if="!game.trusted" class="badge" title="扫描时没找到明确的存档特征，请自己确认这确实是存档目录">未确认</span>
    <span class="game-count">{{ used(game) }}/{{ game.slots.length }}</span>
  </li>
</template>
