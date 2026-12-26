<script setup lang="ts">
// 摘要树上的一个节点。字段和值各占一行；列表和对象默认收起，只给一行概况，点一下展开。
import { computed, ref } from 'vue'
import type { SummaryNode } from '../api'

const props = defineProps<{ node: SummaryNode }>()

// 只有带子项的才折得起。
const open = ref(false)
const children = computed(() => props.node.children ?? [])
const isList = computed(() => props.node.kind === 'list')
const canOpen = computed(() => children.value.length > 0)

// 概况里对这一项的叫法：列表写「列表」，对象写类名（字典写「字典」）。
const kindLabel = computed(() => (isList.value ? '列表' : props.node.value || '对象'))

// 字符串空着时写成 ""，和没有值区分开。
const shown = computed(() => (props.node.kind === 'text' && !props.node.value ? '""' : props.node.value ?? ''))

// 列表里全是数字或字符串时，展开后挨个排成一段，不一行一个。
const flat = computed(() => isList.value && children.value.every((c) => c.kind === 'scalar' || c.kind === 'text'))
</script>

<template>
  <div v-if="node.kind === 'scalar' || node.kind === 'text'" class="sum-leaf">
    <span v-if="node.name" class="sum-name">{{ node.name }}</span>
    <span class="sum-value">{{ shown }}</span>
  </div>

  <div v-else class="sum-branch" :class="{ open }">
    <component
      :is="canOpen ? 'button' : 'div'"
      class="sum-row"
      :class="{ 'sum-row-button': canOpen }"
      :aria-expanded="canOpen ? open : undefined"
      @click="canOpen && (open = !open)"
    >
      <span class="sum-twist" aria-hidden="true">{{ canOpen ? (open ? '▾' : '▸') : '' }}</span>
      <span v-if="node.name" class="sum-name">{{ node.name }}</span>
      <span class="sum-kind">{{ kindLabel }}</span>
      <span class="sum-count">{{ node.count ?? children.length }} 项</span>
      <span v-if="node.preview" class="sum-preview">{{ node.preview }}</span>
      <span v-if="!canOpen && node.more" class="sum-count">没列出</span>
    </component>
    <div v-if="open" class="sum-children">
      <div v-if="flat" class="sum-values">
        <span v-for="(c, i) in children" :key="i" class="sum-value">{{ c.value }}</span>
      </div>
      <template v-else>
        <SummaryNode v-for="(c, i) in children" :key="i" :node="c" />
      </template>
      <div v-if="node.more" class="sum-more">还有 {{ node.more }} 项没列出</div>
    </div>
  </div>
</template>
