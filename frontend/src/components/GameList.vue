<script setup lang="ts">
import { snapshotIn } from '../api'
import type { Game } from '../api'

// games 是已经按搜索条件筛过的列表，筛选在 App.vue 里做，选中哪一款也以它为准。
// total 是库里全部游戏数，用来区分「一个游戏都没有」和「搜不到」。
defineProps<{ games: Game[]; total: number; selectedId: string | null }>()
const query = defineModel<string>('query', { default: '' })
defineEmits<{ select: [id: string] }>()

// 已用掉的插槽数，显示成「2/3」这样的进度。
function used(game: Game): number {
  return game.slots.filter((slot) => snapshotIn(game, slot.id)).length
}
</script>

<template>
  <aside class="sidebar">
    <div class="sidebar-search">
      <input v-model="query" type="search" placeholder="搜索游戏或路径" aria-label="搜索游戏" />
    </div>
    <ul class="game-list">
      <li
        v-for="g in games"
        :key="g.id"
        class="game-item"
        :class="{ selected: g.id === selectedId }"
        :title="g.path"
        @click="$emit('select', g.id)"
      >
        <span v-if="g.running.length" class="running-dot" title="检测到游戏可能正在运行" />
        <span class="game-name">{{ g.name }}</span>
        <span v-if="!g.present" class="badge">目录不存在</span>
        <span v-else-if="!g.trusted" class="badge">未确认</span>
        <span class="game-count">{{ used(g) }}/{{ g.slots.length }}</span>
      </li>
      <li v-if="!games.length" class="game-list-empty">
        {{ total ? '没有匹配的游戏' : '还没有游戏' }}
      </li>
    </ul>
  </aside>
</template>
