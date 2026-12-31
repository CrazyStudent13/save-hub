<script setup lang="ts">
// 右键菜单：在给定的位置摆一列按钮。点哪里都关，点中的项通过 pick 告诉父组件。
import { nextTick, onMounted, ref } from 'vue'

export type MenuItem = { label: string; danger?: boolean; disabled?: boolean; title?: string; action: () => void }

const props = defineProps<{ x: number; y: number; items: MenuItem[] }>()
const emit = defineEmits<{ close: [] }>()

const panel = ref<HTMLElement | null>(null)

onMounted(async () => {
  await nextTick()
  panel.value?.focus()
})

function pick(item: MenuItem) {
  if (item.disabled) return
  // 先执行动作再关：有的动作要看菜单在哪（比如「设置分类」要在原地接着弹勾选面板）。
  item.action()
  emit('close')
}

// 靠近窗口右缘和底缘时往里收，免得面板被截掉一截。
function placement() {
  return {
    left: Math.min(props.x, window.innerWidth - 190) + 'px',
    top: Math.max(8, Math.min(props.y, window.innerHeight - props.items.length * 30 - 16)) + 'px',
  }
}
</script>

<template>
  <Teleport to="body">
    <div class="pop-mask" @mousedown.self="emit('close')" @contextmenu.prevent="emit('close')">
      <div
        ref="panel"
        class="pop"
        role="menu"
        tabindex="-1"
        :style="placement()"
        @keydown.esc="emit('close')"
      >
        <button
          v-for="item in items"
          :key="item.label"
          class="menu-item"
          :class="{ danger: item.danger }"
          :disabled="item.disabled"
          :title="item.title"
          role="menuitem"
          @click="pick(item)"
        >
          {{ item.label }}
        </button>
      </div>
    </div>
  </Teleport>
</template>
