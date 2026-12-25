<script setup lang="ts">
// 管理分类的窗口：新建、改名、删除、上移下移。真正动手的都在父组件里，这里只收集意图。
import { nextTick, onMounted, ref } from 'vue'
import type { CategoryView } from '../api'
import { trapFocus } from '../focus'

const props = defineProps<{ categories: CategoryView[] }>()
const emit = defineEmits<{
  close: []
  create: [name: string]
  rename: [oldName: string, name: string]
  delete: [name: string]
  move: [name: string, up: boolean]
}>()

const dialog = ref<HTMLElement | null>(null)
const onTrap = trapFocus(dialog)
const newName = ref('')
const nameHint = ref('') // 名字为空就点新建时的提示
const newInput = ref<HTMLInputElement | null>(null)
const editing = ref('') // 正在改名的分类；空表示没有
const editName = ref('')
const editInput = ref<HTMLInputElement | null>(null)

onMounted(async () => {
  await nextTick()
  // 一打开就能直接打字建分类。
  newInput.value?.focus()
})

function submitCreate() {
  const name = newName.value.trim()
  if (!name) {
    // 按钮不再置灰：点了没名字就提示一声，把光标放回输入框。
    nameHint.value = '先给分类起个名字'
    newInput.value?.focus()
    return
  }
  emit('create', name)
  newName.value = ''
  nameHint.value = ''
  // 连着建几个的时候不用再点一遍输入框。
  nextTick(() => newInput.value?.focus())
}

function startRename(name: string) {
  editing.value = name
  editName.value = name
  nextTick(() => {
    editInput.value?.focus()
    editInput.value?.select()
  })
}

function submitRename() {
  const name = editName.value.trim()
  if (!name || !editing.value) return
  emit('rename', editing.value, name)
  editing.value = ''
}
</script>

<template>
  <Teleport to="body">
    <div class="modal-mask" @mousedown.self="emit('close')">
      <div
        ref="dialog"
        class="modal categories"
        role="dialog"
        aria-modal="true"
        aria-label="管理分类"
        tabindex="-1"
        @keydown.esc="emit('close')"
        @keydown="onTrap"
      >
        <h3>管理分类</h3>
        <p class="modal-message">删除分类只是把标签从游戏上拿掉，游戏和存档都不受影响。</p>

        <p v-if="!categories.length" class="cat-empty">还没有分类，在下面起个名字建一个，再到游戏上挂。</p>
        <div v-else class="rows">
          <div v-for="(c, i) in categories" :key="c.name" class="row cat-row">
            <template v-if="editing === c.name">
              <input ref="editInput" v-model="editName" @keydown.enter="submitRename" @blur="submitRename" />
            </template>
            <template v-else>
              <div class="row-main">
                <div class="row-title">{{ c.name }}</div>
                <div class="row-info">{{ c.count }} 款游戏</div>
              </div>
              <div class="row-actions">
                <button class="icon" title="上移" :disabled="i === 0" @click="emit('move', c.name, true)">↑</button>
                <button class="icon" title="下移" :disabled="i === categories.length - 1" @click="emit('move', c.name, false)">↓</button>
                <button @click="startRename(c.name)">改名</button>
                <button class="danger" @click="emit('delete', c.name)">删除</button>
              </div>
            </template>
          </div>
        </div>

        <form class="cat-new" @submit.prevent="submitCreate">
          <input ref="newInput" v-model="newName" placeholder="新分类的名字" aria-label="新分类的名字" @input="nameHint = ''" />
          <button type="submit" class="primary">新建</button>
        </form>
        <p v-if="nameHint" class="cat-hint" role="status">{{ nameHint }}</p>

        <div class="modal-actions">
          <button @click="emit('close')">关闭</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
