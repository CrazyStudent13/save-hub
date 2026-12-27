<template>
  <div v-if="!groups.length" class="release-empty">还没有发布记录。</div>
  <div v-else class="release-table" role="table" aria-label="版本一览">
    <div class="rt-head" role="row">
      <span class="rt-arrow-col"></span>
      <span class="rt-version">版本</span>
      <span class="rt-date">发布日期</span>
      <span class="rt-subject">版本主题</span>
      <span class="rt-tags">版本标签</span>
    </div>

    <template v-for="group in groups" :key="group.key">
      <!-- 中版本行：有 patch 时可展开小版本行 -->
      <div
        class="rt-row"
        :class="{ 'is-expandable': group.patches.length > 0, 'is-open': isOpen(group.key) }"
        :role="group.patches.length > 0 ? 'button' : undefined"
        :aria-expanded="group.patches.length > 0 ? isOpen(group.key) : undefined"
        :tabindex="group.patches.length > 0 ? 0 : undefined"
        @click="toggle(group)"
        @keydown.enter="toggle(group)"
      >
        <span class="rt-arrow-col">
          <i v-if="group.patches.length > 0" class="rt-chevron" :class="{ open: isOpen(group.key) }"></i>
        </span>
        <span class="rt-version">
          <a :href="withBase(group.minor.url)" @click.stop>{{ group.minor.version }}</a>
        </span>
        <span class="rt-date">{{ group.minor.date }}</span>
        <span class="rt-subject">{{ group.minor.summary }}</span>
        <span class="rt-tags"><code>{{ latestTag(group) }}</code></span>
      </div>

      <!-- 展开面板：小版本行，和父行共用列布局 -->
      <div v-if="group.patches.length > 0 && isOpen(group.key)" class="rt-panel">
        <div v-for="patch in group.patches" :key="patch.version" class="rt-row rt-patch">
          <span class="rt-arrow-col"></span>
          <span class="rt-version">
            <a :href="withBase(patch.url)" @click.stop>{{ patch.version }}</a>
          </span>
          <span class="rt-date">{{ patch.date }}</span>
          <span class="rt-subject">{{ patch.summary }}</span>
          <span class="rt-tags"><code>{{ patch.version }}</code></span>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, reactive } from 'vue'
import { withBase } from 'vitepress'

const props = defineProps({
  releases: {
    type: Array,
    required: true,
  },
})

// 同一「主.次」系列归为一组；补丁版本展开显示在父行下面。
const groups = computed(() => {
  const bySeries = new Map()
  for (const release of props.releases) {
    const key = `${release.major}.${release.minor}`
    const list = bySeries.get(key) ?? []
    list.push(release)
    bySeries.set(key, list)
  }
  return [...bySeries.entries()].map(([key, list]) => {
    const sorted = [...list].sort((a, b) => a.patch - b.patch)
    const minor = sorted.find((release) => release.patch === 0) ?? sorted[0]
    return {
      key,
      minor,
      patches: sorted.filter((release) => release.version !== minor.version),
    }
  })
})

const expanded = reactive(new Set())
const isOpen = (key) => expanded.has(key)
const toggle = (group) => {
  if (group.patches.length === 0) return
  if (expanded.has(group.key)) expanded.delete(group.key)
  else expanded.add(group.key)
}

// 与 nest-article 的版本一览一致：标签列只显示系列内最新的版本；正式发布时再给对应提交打 Git 标签。
const latestTag = (group) =>
  group.patches.length > 0 ? group.patches[group.patches.length - 1].version : group.minor.version
</script>

<style scoped>
.release-empty {
  margin: 16px 0;
  color: var(--vp-c-text-2);
}

.release-table {
  margin: 16px 0;
  border: 1px solid var(--vp-c-divider);
  border-radius: 6px;
  overflow-x: auto;
}

.rt-head,
.rt-row {
  display: grid;
  grid-template-columns: 32px 84px 104px minmax(0, 1fr) minmax(96px, auto);
  align-items: center;
  gap: 8px;
  padding: 10px 16px 10px 6px;
  min-width: 520px;
}

.rt-head {
  background-color: var(--vp-c-bg-soft);
  border-bottom: 1px solid var(--vp-c-divider);
  font-size: 13px;
  font-weight: 600;
  color: var(--vp-c-text-2);
}

.rt-row {
  border-bottom: 1px solid var(--vp-c-divider);
  font-size: 14px;
  color: var(--vp-c-text-1);
  transition: background-color 0.2s;
}

.rt-row.is-expandable {
  cursor: pointer;
  user-select: none;
}

.rt-row.is-expandable:hover {
  background-color: var(--vp-c-bg-soft);
}

.rt-row.is-open {
  border-bottom-color: transparent;
}

.rt-arrow-col {
  display: flex;
  justify-content: center;
}

.rt-chevron {
  width: 6px;
  height: 6px;
  border-right: 1.5px solid var(--vp-c-text-3);
  border-bottom: 1.5px solid var(--vp-c-text-3);
  transform: rotate(-45deg);
  transition: transform 0.2s;
}

.rt-chevron.open {
  transform: rotate(45deg);
}

.rt-version {
  font-weight: 600;
  white-space: nowrap;
}

.rt-version a {
  color: var(--vp-c-brand-1);
  text-decoration: none;
}

.rt-date {
  white-space: nowrap;
  color: var(--vp-c-text-2);
}

.rt-subject {
  line-height: 1.6;
}

.rt-tags {
  white-space: nowrap;
  display: flex;
  align-items: center;
  gap: 6px;
}

.rt-tags code {
  font-size: 12px;
  padding: 1px 6px;
  border-radius: 4px;
  background-color: var(--vp-c-bg-soft);
  border: 1px solid var(--vp-c-divider);
  color: var(--vp-c-text-2);
}

.rt-panel {
  background-color: var(--vp-c-bg-soft);
  border-bottom: 1px solid var(--vp-c-divider);
  padding: 4px 0;
}

.rt-row.rt-patch {
  border-bottom: none;
  font-size: 13px;
  color: var(--vp-c-text-2);
  padding-top: 6px;
  padding-bottom: 6px;
}
</style>
