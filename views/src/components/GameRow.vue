<script setup lang="ts">
// 列表里的一行游戏：平铺和分类树两种模式都用它。分类标签只在右侧详情里显示，行上不占位置。
import { computed } from 'vue'
import { currentSnapshotIn, gameInfoSourceLabel, platformLabel } from '../api'
import { gameDisplayName } from '../displayLanguage'
import type { Game } from '../api'
import UiIcon from './UiIcon.vue'

const props = defineProps<{ game: Game; selectedId: string | null }>()
defineEmits<{
  select: [id: string]
  menu: [game: Game, x: number, y: number]
}>()

const infoSource = computed(() => gameInfoSourceLabel(props.game))

// 认得出游戏内上限时把「已用/上限」跟在标题后面，写成「标题（5/20）」。
function slotRatio(game: Game): string {
  const snap = currentSnapshotIn(game)
  if (!snap || snap.missing || game.playMode === 'online' || game.slotLimit <= 0) return ''
  return `${game.slotCount}/${game.slotLimit}`
}

// 认不出上限时右边照旧显示当前备份里有几个文件，还没有备份就说未备份。
function backupLabel(game: Game): string {
  const snap = currentSnapshotIn(game)
  if (!snap) return '未备份'
  return `${snap.fileCount} 个文件`
}

// 安装状态的说法。没找到安装目录的不说死是没装：卸载游戏不会删存档，只是确实找不到它在哪。
const stateText: Record<string, string> = {
  installed: '本地已安装',
  uninstalled: '本地未安装（安装目录已经不在了）',
  unknown: '没找到游戏的安装目录，可能已经卸载',
}

function stateLabel(game: Game): string {
  return stateText[game.installState] ?? '不清楚装没装'
}

// 「未确认」的意思和去掉它的办法，写在悬停提示里。
const unconfirmedTitle =
  '扫描时没找到明确的存档特征，请自己确认这确实是存档目录。\n能从右侧的「启动」按钮启动起来，就会自动确认。'

const pushStatusText: Record<string, string> = {
  matched: '远端资料一致',
  conflict: '远端资料冲突',
  created: '远端已收录',
  unmatched: '远端未收录',
}

// 列表行上已同步小图标的悬停提示：状态和时间。
function uploadTitle(game: Game): string {
  const push = game.infoPush
  if (!push) return ''
  const when = push.time ? `（${push.time}）` : ''
  const status = pushStatusText[push.status] ?? push.status
  return `已同步资料到远端：${status}${when}`
}

// 悬停提示里带上名字、分类和安装状态，行太窄看不全的时候有用。
function rowTitle(game: Game): string {
  const lines = [gameDisplayName(game)]
  const source = platformLabel[game.platform] ?? (game.source === 'manual' ? '手动添加' : '来源未识别')
  lines.push(`来源：${source}`)
  const infoSource = gameInfoSourceLabel(game)
  if (infoSource) lines.push(`信息来源：${infoSource}（游戏资料来自${infoSource}，可信度较高）`)
  if (game.categories.length) lines.push(`分类：${game.categories.join('、')}`)
  if (game.playMode === 'online') lines.push('联机方式：网游（在线游戏，进度主要保存在服务器）')
  else if (game.playMode === 'hybrid') lines.push('联机方式：单机为主，带在线模式（本地仍有单机存档）')
  else lines.push('联机方式：纯单机')
  lines.push(`状态：${stateLabel(game)}`)
  if (game.running.length) {
    lines.push('游戏可能正在运行。退出游戏之前不能恢复存档；这时备份出来的存档可能不完整')
  }
  if (game.infoPush) lines.push(uploadTitle(game))
  if (!game.uploadable && game.uploadBlockReason) lines.push(`不能同步到远端：${game.uploadBlockReason}`)
  lines.push(
    game.registryKey
      ? `注册表存档位置：HKCU\\${game.registryKey}（Unity PlayerPrefs）`
      : `原始存档位置：${game.path}`,
  )
  return lines.join('\n')
}
</script>

<template>
  <li
    class="game-item"
    :class="{
      selected: game.id === selectedId,
      missing: game.installState !== 'installed',
      running: game.running.length > 0,
    }"
    :data-game-id="game.id"
    :aria-current="game.id === selectedId ? 'true' : undefined"
    :title="rowTitle(game)"
    @click="$emit('select', game.id)"
    @contextmenu.prevent="$emit('menu', game, $event.clientX, $event.clientY)"
  >
    <img v-if="game.iconUrl" class="game-icon" :src="game.iconUrl" alt="" loading="lazy" />
    <span v-else class="game-icon placeholder" aria-hidden="true">{{ gameDisplayName(game).slice(0, 1).toUpperCase() }}</span>
    <span class="game-title">
      <span class="game-name">{{ gameDisplayName(game) }}</span>
      <span v-if="slotRatio(game)" class="game-slot-ratio">（{{ slotRatio(game) }}）</span>
      <!-- 照 Steam 的写法。名字和后缀分开放：名字再长也是它先截断，「正在运行」始终露出来。 -->
      <span v-if="game.running.length" class="running-suffix">- 正在运行</span>
    </span>
    <span v-if="!game.trusted" class="badge" :title="unconfirmedTitle">未确认</span>
    <span
      v-if="infoSource"
      class="badge source"
      :title="`信息来源：${infoSource}（游戏资料来自${infoSource}，可信度较高，与个人库冲突时以${infoSource}为准）`"
    >{{ infoSource }}</span>
    <span
      v-if="game.playMode === 'online'"
      class="badge"
      title="联机方式：网游。进度主要保存在服务器，本地目录通常只有设置和缓存"
    >网游</span>
    <span v-if="game.infoPush" class="uploaded-mark" :title="uploadTitle(game)">
      <UiIcon name="upload" />
    </span>
    <span v-if="!slotRatio(game)" class="game-count">{{ backupLabel(game) }}</span>
  </li>
</template>
