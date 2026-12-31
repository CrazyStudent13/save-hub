<script setup lang="ts">
// 「添加游戏」：把游戏文件夹从资源管理器拖进虚线框（拖主程序 exe 进来也行，Go 侧会换成它所在的文件夹），
// 程序认出启动程序，点「添加」就加进库。不让玩家手输路径：框上不摆按钮，只靠提示引导；
// 框本身仍能点开系统的选文件夹对话框，给没法拖的人留条路。
// 存档目录不在这里填：程序按引擎的通用规矩先挑一个，挑不到先按游戏目录算，之后在详情页用「改位置…」改。
// 真正写库的在父组件里，这里只收集意图。
import { computed, nextTick, onMounted, ref } from 'vue'
import DialogFrame from './DialogFrame.vue'
import UiIcon from './UiIcon.vue'
import { Service, errText, type GameFolderInfo } from '../api'

const props = defineProps<{
  initial: string // 打开时就带着的游戏文件夹（从主窗口拖进来的）
  busy: boolean
}>()
const emit = defineEmits<{ close: []; confirm: [choice: { folder: string; launchExe: string }] }>()

const folder = ref('')
const info = ref<GameFolderInfo | null>(null)
const inspecting = ref(false)
const error = ref('')
const launchExe = ref('')
let inspectSeq = 0 // 只认最后一次查看的结果，免得先发后到的把新的盖掉

onMounted(async () => {
  await nextTick()
  if (props.initial) await setFolder(props.initial)
})

// setFolder 是给了一个游戏文件夹（拖进来、选了文件夹）：填进去，看看里面有什么。
async function setFolder(path: string) {
  folder.value = path
  info.value = null
  error.value = ''
  const seq = ++inspectSeq
  inspecting.value = true
  try {
    const result = await Service.InspectGameFolder(path)
    if (seq !== inspectSeq) return
    folder.value = result.dir
    info.value = result
    launchExe.value = result.launchExe
  } catch (err) {
    if (seq === inspectSeq) error.value = errText(err)
  } finally {
    if (seq === inspectSeq) inspecting.value = false
  }
}

defineExpose({ setFolder })

async function browseFolder() {
  // 已经选过一个文件夹时，从它的上一级开始找，换起来方便。
  const start = folder.value ? folder.value.replace(/[\\/][^\\/]+[\\/]?$/, '') : ''
  const path = await Service.PickGameFolder(start)
  if (path) await setFolder(path)
}

const exes = computed(() => info.value?.exes ?? [])

function submit() {
  const i = info.value
  if (!i) return
  emit('confirm', { folder: i.dir, launchExe: launchExe.value })
}
</script>

<template>
  <DialogFrame title="添加游戏" width="500px" @close="emit('close')">
    <div class="modal-body add-game">
      <!-- 投放目标：拖到这个框上的文件由 Wails 的运行时交给 Go，Go 再转回 App.vue，由它调用 setFolder。
           框本身也能点（键盘 Tab 到它按回车也行），走系统的选择文件夹对话框，给没法拖的人留条路。 -->
      <div
        class="drop-zone"
        role="button"
        tabindex="0"
        aria-label="选择游戏文件夹"
        data-file-drop-target="add-game"
        @click="browseFolder"
        @keydown.enter.prevent="browseFolder"
        @keydown.space.prevent="browseFolder"
      >
        <UiIcon name="folder-plus" class="drop-zone-icon" />
        <template v-if="folder">
          <span class="drop-zone-path" :title="folder">{{ folder }}</span>
          <span class="drop-zone-text">拖别的文件夹到这里可以换一个</span>
        </template>
        <template v-else>
          <span class="drop-zone-text drop-zone-main">把游戏文件夹拖到这里</span>
          <span class="drop-zone-text">拖游戏的主程序（exe）也可以</span>
        </template>
      </div>

      <p v-if="inspecting" class="modal-note">正在看这个文件夹里有什么…</p>
      <p v-else-if="error" class="modal-note">{{ error }}</p>

      <template v-else-if="info">
        <label v-if="exes.length" class="modal-field">
          <span>启动程序{{ info.guess ? '（名字和游戏对不上，按大小猜的，不对就换一个）' : '' }}</span>
          <select v-model="launchExe">
            <option v-for="exe in exes" :key="exe" :value="exe">{{ exe }}</option>
          </select>
        </label>
        <p v-else class="modal-note">这个文件夹的顶层没有能启动的程序：加进来以后不能从这里启动，只能备份。</p>
      </template>

      <form @submit.prevent="submit">
        <div class="modal-actions">
          <button type="button" @click="emit('close')">取消</button>
          <button type="submit" class="primary" :disabled="busy || inspecting || !info">添加</button>
        </div>
      </form>
    </div>
  </DialogFrame>
</template>
