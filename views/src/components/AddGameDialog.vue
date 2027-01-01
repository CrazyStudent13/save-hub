<script setup lang="ts">
// 「添加游戏」：把游戏文件夹从资源管理器拖进虚线框（拖主程序 exe 进来也行，Go 侧会换成它所在的文件夹），
// 程序认出启动程序，点「添加」就加进库。不让玩家手输路径：框上不摆按钮，只靠提示引导；
// 框本身仍能点开系统的选文件夹对话框，给没法拖的人留条路。
// 存档目录按引擎的通用规矩给候选：多个就让玩家在这里挑，只有一个就只读说明；
// 一个都找不到时先按游戏文件夹本身算，之后还能在详情页用「改位置…」改。
// 真正写库的在父组件里，这里只收集意图。
import { computed, nextTick, onMounted, ref } from 'vue'
import DialogFrame from './DialogFrame.vue'
import UiIcon from './UiIcon.vue'
import { Service, errText, formatSize, type GameFolderInfo } from '../api'
import { useActionLock } from '../actionLock'

const props = defineProps<{
  initial: string // 打开时就带着的游戏文件夹（从主窗口拖进来的）
  busy: boolean
}>()
const emit = defineEmits<{
  close: []
  confirm: [choice: { folder: string; launchExe: string; saveDir: string }]
}>()

const folder = ref('')
const info = ref<GameFolderInfo | null>(null)
const inspecting = ref(false)
const error = ref('')
const launchExe = ref('')
const saveDir = ref('')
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
  saveDir.value = ''
  const seq = ++inspectSeq
  inspecting.value = true
  try {
    const result = await Service.InspectGameFolder(path)
    if (seq !== inspectSeq) return
    folder.value = result.dir
    info.value = result
    launchExe.value = result.launchExe
    saveDir.value = result.saveDir
  } catch (err) {
    if (seq === inspectSeq) {
      error.value = errText(err)
      info.value = null
      saveDir.value = ''
    }
  } finally {
    if (seq === inspectSeq) inspecting.value = false
  }
}

defineExpose({ setFolder })

// parentFolder 取一个文件夹的上一级，给「选文件夹」对话框当起点。
// 盘符根（F:\）没有上一级，返回空串；F:\Games 的上一级是 F:\，不是 F:。
function parentFolder(path: string): string {
  const trimmed = path.replace(/[\\/]+$/, '')
  const cut = Math.max(trimmed.lastIndexOf('\\'), trimmed.lastIndexOf('/'))
  if (cut < 0) return ''
  const head = trimmed.slice(0, cut)
  const sep = trimmed[cut]
  // 盘符根要留着末尾的斜杠，才是有效的起点目录。
  if (/^[A-Za-z]:$/.test(head)) return head + sep
  return head
}

const { locked: browsing, run: withBrowseLock } = useActionLock()

async function browseFolder() {
  await withBrowseLock(async () => {
    // 已经选过一个文件夹时，从它的上一级开始找，换起来方便。
    const start = folder.value ? parentFolder(folder.value) : ''
    const path = await Service.PickGameFolder(start)
    if (path) await setFolder(path)
  })
}

const exes = computed(() => info.value?.exes ?? [])
const saveDirs = computed(() => info.value?.saveDirs ?? [])

// originLabel 说明存档目录是按哪条规矩找到的。
function originLabel(from: string): string {
  if (from === 'install') return '游戏文件夹里的存档子目录'
  if (from === 'user') return '用户目录里的存档（AppData\\LocalLow）'
  if (from === 'folder') return '没找到存档目录，先按游戏文件夹本身算'
  return from
}

function submit() {
  if (props.busy) return
  const i = info.value
  if (!i) return
  emit('confirm', { folder: i.dir, launchExe: launchExe.value, saveDir: saveDir.value || i.saveDir || '' })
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
        :aria-disabled="browsing"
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

        <!-- 存档目录：多个候选让玩家选；只有一个就只读说明；一个都没找到先按游戏文件夹本身算。 -->
        <template v-if="saveDirs.length > 1">
          <label class="modal-field">
            <span>存档目录</span>
            <select v-model="saveDir">
              <option v-for="d in saveDirs" :key="d.path" :value="d.path">
                {{ originLabel(d.from) }}：{{ d.path }}
              </option>
            </select>
          </label>
        </template>
        <p v-else-if="saveDirs.length === 1" class="modal-note">
          存档目录：<span class="modal-note-path">{{ info.saveDir }}</span>（{{ originLabel(info.saveDirFrom) }}<template
            v-if="info.saveDirBytes > 0 && !info.tooLarge"
          >，约 {{ formatSize(info.saveDirBytes) }}</template>）
        </p>
        <p v-else class="modal-note">
          没找到它的存档目录，先按游戏文件夹本身算；加进来后在详情页点「改位置…」改。
        </p>
        <p v-if="info.tooLarge && saveDir === info.saveDir" class="modal-note">
          存档目录超过 200 MB 上限，这样加进来备份不了；可以先加进来再在详情页点「改位置…」改。
        </p>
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
