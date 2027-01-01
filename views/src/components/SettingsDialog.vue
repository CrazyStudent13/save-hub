<script setup lang="ts">
// 设置窗口：左边选页，右边是内容。「账号」和「设置」两个入口打开的都是它，只是落在不同的页上。
// 存放位置的增删改都做在「存储」页里：选文件夹、检查、问清楚、换，不再叠一层弹窗。
import { computed, nextTick, ref, watch } from 'vue'
import icon from '../../../build/appicon.svg'
import { MODE_MIGRATE, MODE_SWITCH, Service, errText, formatSize } from '../api'
import { useActionLock, useActionLockGroup } from '../actionLock'
import type { DataDirCheck, LocationView, SettingsView } from '../api'
import { setTheme, THEME_OPTIONS, type ThemePref } from '../theme'
import { nameLanguage, setNameLanguage } from '../displayLanguage'
import DialogFrame from './DialogFrame.vue'
import FilterDropdown from './FilterDropdown.vue'
import FoldPanel from './FoldPanel.vue'
import UiIcon from './UiIcon.vue'
import AccountPanel from '../auth/AccountPanel.vue'

export type SettingsPage = 'storage' | 'appearance' | 'ai' | 'sync' | 'account' | 'about'

const pages: { id: SettingsPage; label: string }[] = [
  { id: 'storage', label: '存储' },
  { id: 'appearance', label: '外观' },
  { id: 'ai', label: 'AI' },
  { id: 'sync', label: '同步' },
  { id: 'account', label: '账号' },
  { id: 'about', label: '关于' },
]

const props = defineProps<{
  settings: SettingsView | null
  languageOptions: { value: string; label: string }[]
}>()
const page = defineModel<SettingsPage>('page', { required: true })
const emit = defineEmits<{
  close: []
  changed: []
  saved: []
  syncChanged: []
  notice: [message: string]
  error: [message: string]
}>()

const { run: guardDialogAction } = useActionLockGroup(1000)

function openLink(key: 'site' | 'repo') {
  void guardDialogAction(`open-link:${key}`, () =>
    withWorking(() => Service.OpenLink(key).catch((err: unknown) => emit('error', errText(err)))),
  )
}

// ---- AI 页 ----
// 内置的 AI 解读用 OpenAI 兼容的 /chat/completions 接口。这里只管保存配置，调用在 Go 侧。
const aiBaseUrl = ref('')
const aiApiKey = ref('')
const aiModel = ref('')
const { locked: aiSaving, run: runSaveAI } = useActionLock()
const aiNotice = ref('')
watch(
  () => props.settings,
  (s) => {
    aiBaseUrl.value = s?.aiBaseUrl ?? ''
    aiApiKey.value = s?.aiApiKey ?? ''
    aiModel.value = s?.aiModel ?? ''
  },
  { immediate: true },
)
async function saveAI() {
  await runSaveAI(async () => {
    aiNotice.value = ''
    try {
      await Service.SetAISettings(aiBaseUrl.value, aiApiKey.value, aiModel.value)
      aiNotice.value = '已保存'
      emit('saved')
    } catch (err) {
      emit('error', errText(err))
    }
  })
}

// ---- 同步页 ----
// 分两段折叠板：游戏信息同步（现有规则，列出同步规则和可勾选的平台信息来源）和存档同步（未来功能，先留位置）。
// 同步规则（登录、只同步本机已安装的游戏、资料完整性）固定生效，不能在这里关闭。
const uploadSources = ref<string[]>([])
const { locked: uploadSaving, run: runSaveUploadRules } = useActionLock()
const uploadNotice = ref('')
// 目前只支持 Steam，以后接入其他官方平台时往这里加。
const sourceOptions: { value: string; label: string }[] = [{ value: 'steam', label: 'Steam' }]
const infoExpanded = ref(true)
const saveExpanded = ref(false)
watch(
  () => props.settings?.uploadSources,
  (sources) => {
    uploadSources.value = sources ? [...sources] : ['steam']
  },
  { immediate: true },
)
async function saveUploadRules() {
  await runSaveUploadRules(async () => {
    uploadNotice.value = ''
    try {
      await Service.SetUploadRules(uploadSources.value)
      uploadNotice.value = '已保存'
      emit('syncChanged')
    } catch (err) {
      emit('error', errText(err))
    }
  })
}

// ---- 存储页 ----
// 分三段折叠板：「基础数据」是 SaveHub 自己的记录所在的位置，「游戏位置」是集中放游戏
// 文件夹的地方（只认不搬），「存档位置」列出所有能放备份的位置。这里只读 settings，
// 改动都交给 Go 侧，做完由 App 重新取设置（顺带嗅探一遍）。
const storage = computed(() => props.settings?.storage)
const locations = computed<LocationView[]>(() => storage.value?.locations ?? [])
const gamesDir = computed(() => props.settings?.gamesDir)
const libraryExpanded = ref(true)
const gamesExpanded = ref(true)
const locationsExpanded = ref(true)

// 解释性的话放在折叠板标题旁的问号里（鼠标放上去才显示），页面本身只留要一眼看到的信息。
const libraryHint = '游戏列表、备份记录、图标和 AI 解读缓存都放在这里。'
const gamesDirHint = '集中放游戏文件夹的地方，一个子文件夹算一款游戏；默认是基础数据旁边的 common 文件夹。SaveHub 只认不搬：放进去的游戏下次嗅探时出现在列表里。'
const savesHint = '所有游戏的备份集中放到这里；新游戏存到默认位置，要挪动某款游戏，在它的详情里点「移动到…」。'
// 存档库所在的位置同时也是放备份的位置，列表里不再重复写它的路径（上面一段已经有）。
const mainLocationLabel = '和游戏列表在同一个文件夹'

// 折叠板标题右边的灰色小字：游戏款数、占用和磁盘剩余，收起时也看得到，页面上不再单独占行。
const gamesDirSummary = computed(() => {
  const gd = gamesDir.value
  if (!gd) return ''
  if (gd.missing) return '位置打不开'
  const games = gd.games ? `${gd.games} 款游戏` : '还没有游戏放进来'
  const parts = [games]
  if (gd.used > 0) parts.push(`占用 ${formatSize(gd.used)}`)
  if (gd.free >= 0) parts.push(`剩余 ${formatSize(gd.free)}`)
  return parts.join(' · ')
})

const savesSummary = computed(() => {
  const def = locations.value.find((loc) => loc.default)
  return def ? locationSummary(def) : ''
})

// 基础数据自己的情况：库里的游戏总数和记录（索引、图标、AI 缓存）占的大小，不含存档和游戏本体。
const baseSummary = computed(() => {
  const st = storage.value
  if (!st) return ''
  return `${st.games} 款游戏 · 占用 ${formatSize(st.baseUsed)}`
})

function locationSummary(loc: LocationView): string {
  // 打不开的位置报不了占用和剩余空间，只说有多少游戏的备份放在那儿。
  if (loc.missing) return loc.games ? `${loc.games} 款游戏的备份放在这里` : '还没有游戏的备份放在这里'
  const free = loc.free >= 0 ? `剩余 ${formatSize(loc.free)}` : ''
  if (!loc.count) return free ? `还没有备份存档，${free}` : '还没有备份存档'
  const games = loc.games ? `${loc.games} 款游戏 · ` : ''
  return [`${games}${loc.count} 份存档 · ${formatSize(loc.used)}`, free].filter(Boolean).join('，')
}

// 位置能改的条件：不是启动时指定的，而且设置文件写得进去。
const canChangeDir = computed(() => !!props.settings && !props.settings.dataDirFixed && props.settings.settingsWritable)
// 现在的库打不开时搬不了，只能直接换到新位置。
const canMigrate = computed(() => !!storage.value)

const { locked: working, run: withWorking } = useActionLock()
// 用户选了、还没确认的位置：换主位置（main）、添加新位置（add）或集中存档位置（saves）。
const picked = ref<{ kind: 'main' | 'add' | 'saves'; check: DataDirCheck } | null>(null)
const removing = ref<LocationView | null>(null) // 要移除、还没确认的位置
const choice = ref<string>(MODE_MIGRATE)
const failure = ref('')
const notice = ref('')
// 提示跟着动作所在的折叠板显示：三段各看各的，互不打扰。
type Fold = 'library' | 'games' | 'locations'
const statusFold = ref<Fold>('locations')

function statusOf(fold: Fold): { error: boolean; text: string } {
  if (statusFold.value !== fold) return { error: false, text: '' }
  if (failure.value) return { error: true, text: failure.value }
  if (working.value) return { error: false, text: '正在处理…' }
  return { error: false, text: notice.value }
}
const libraryStatus = computed(() => statusOf('library'))
const gamesStatus = computed(() => statusOf('games'))
const locationsStatus = computed(() => statusOf('locations'))

// 确认区出现在内容最下面，位置多了会被挤出视野：出来时滚到能看见的地方。
const choicePanel = ref<HTMLElement | null>(null)
watch([picked, removing], () => {
  if (!picked.value && !removing.value) return
  nextTick(() => choicePanel.value?.scrollIntoView({ block: 'nearest' }))
})

function resetChoice() {
  picked.value = null
  removing.value = null
  failure.value = ''
}

// 换主位置：选文件夹，接着检查那个位置。合不合格由 Go 那边判断，这里只管把结果摆出来。
async function pickDir() {
  await withWorking(async () => {
    resetChoice()
    notice.value = ''
    statusFold.value = 'library'
    try {
      const path = await Service.PickDataDir()
      if (!path) return
      const check = await Service.CheckDataDir(path)
      picked.value = { kind: 'main', check }
      // 有存档可搬时默认搬过去，否则默认从空开始。
      choice.value = canMigrate.value && storage.value?.count ? MODE_MIGRATE : MODE_SWITCH
    } catch (err) {
      failure.value = errText(err)
    }
  })
}

// 添加位置：同样选文件夹、检查，只是检查的是「能不能当别的存放位置」。
async function pickLocation() {
  await withWorking(async () => {
    resetChoice()
    notice.value = ''
    statusFold.value = 'locations'
    try {
      const path = await Service.PickDataDir()
      if (!path) return
      picked.value = { kind: 'add', check: await Service.CheckLocation(path) }
    } catch (err) {
      failure.value = errText(err)
    }
  })
}

async function confirmChange() {
  await withWorking(async () => {
    const p = picked.value
    if (!p) return
    failure.value = ''
    try {
      const result = await Service.ChangeDataDir(p.check.path, choice.value)
      notice.value = result.moved ? '备份已经搬到新位置。' : '已经换到新的位置。'
      if (result.warning) notice.value += result.warning
      picked.value = null
      emit('changed')
    } catch (err) {
      failure.value = errText(err)
    }
  })
}

async function confirmAdd() {
  await withWorking(async () => {
    const p = picked.value
    if (!p) return
    failure.value = ''
    try {
      await Service.AddLocation(p.check.path)
      notice.value = '已添加。在游戏详情的「备份存档」里点「移动到…」，就能把它的备份存档挪过去。'
      picked.value = null
      emit('changed')
    } catch (err) {
      failure.value = errText(err)
    }
  })
}

function startRemove(loc: LocationView) {
  resetChoice()
  notice.value = ''
  statusFold.value = 'locations'
  removing.value = loc
}

async function confirmRemove() {
  await withWorking(async () => {
    const loc = removing.value
    if (!loc) return
    failure.value = ''
    try {
      await Service.RemoveLocation(loc.id)
      notice.value = '已从列表里移除，那儿的文件没有动。'
      removing.value = null
      emit('changed')
    } catch (err) {
      failure.value = errText(err)
    }
  })
}

async function makeDefault(loc: LocationView) {
  await withWorking(async () => {
    failure.value = ''
    notice.value = ''
    statusFold.value = 'locations'
    try {
      await Service.SetDefaultLocation(loc.id)
      notice.value = `之后新游戏的备份默认存到 ${loc.path}，已经存好的不动。`
      emit('changed')
    } catch (err) {
      failure.value = errText(err)
    }
  })
}

function openPath(path: string) {
  if (!path) return
  void guardDialogAction(`open-path:${path}`, () =>
    withWorking(() =>
      Service.OpenPath(path).catch((err: unknown) => emit('error', errText(err))),
    ),
  )
}

function openLocation(loc: LocationView) {
  openPath(loc.path)
}

function openLibrary() {
  openPath(storage.value?.root ?? '')
}

// 设游戏位置：选文件夹，合格就直接记下（Go 侧检查，不合格报原因）。
// 设好之后 emit('changed')，App 会照新位置嗅探一遍，认出的游戏马上出现在列表里。
async function pickGamesDir() {
  await withWorking(async () => {
    resetChoice()
    notice.value = ''
    statusFold.value = 'games'
    try {
      const path = await Service.PickGamesDir()
      if (!path) return
      await Service.SetGamesDir(path)
      notice.value = '游戏位置设好了，放进去的游戏马上会出现在列表里。'
      emit('changed')
    } catch (err) {
      failure.value = errText(err)
    }
  })
}

function openGamesDir() {
  openPath(gamesDir.value?.path ?? '')
}

// 集中存档位置：选文件夹，接着检查那个位置，确认了才把所有备份搬过去。
async function pickSavesDir() {
  await withWorking(async () => {
    resetChoice()
    notice.value = ''
    statusFold.value = 'locations'
    try {
      const path = await Service.PickDataDir()
      if (!path) return
      picked.value = { kind: 'saves', check: await Service.CheckSavesDir(path) }
    } catch (err) {
      failure.value = errText(err)
    }
  })
}

async function confirmSaves() {
  await withWorking(async () => {
    const p = picked.value
    if (!p) return
    failure.value = ''
    try {
      const result = await Service.ChangeSavesDir(p.check.path)
      notice.value = result.moved ? `备份已经集中到 ${p.check.path}。` : '存档位置没有变化。'
      if (result.warning) notice.value += result.warning
      picked.value = null
      emit('changed')
    } catch (err) {
      // 中途停下时已经搬过去的部分也是新状态，界面照常刷新，原因摆在这一段里。
      failure.value = errText(err)
      picked.value = null
      emit('changed')
    }
  })
}

// ---- 外观页 ----
// 单选框跟着设置走；设置还没取回来时不显示选中项，免得闪一个错的。
const themePref = ref<ThemePref | ''>('')
watch(
  () => props.settings?.theme,
  (theme) => {
    if (theme === 'system' || theme === 'light' || theme === 'dark') themePref.value = theme
  },
  { immediate: true },
)

const { run: runThemePick } = useActionLock()

async function onThemePick(value: ThemePref) {
  if (value === themePref.value) return
  await runThemePick(async () => {
    themePref.value = value
    try {
      await setTheme(value)
      emit('saved')
    } catch (err) {
      emit('error', errText(err))
    }
  })
}

const themeOptions = THEME_OPTIONS.map((option) => ({ value: option.value as string, label: option.label }))
const themeModel = computed<string | null>({
  get: () => themePref.value || null,
  set: (value) => {
    if (value === 'system' || value === 'light' || value === 'dark') void onThemePick(value)
  },
})

const nameLanguageModel = computed<string | null>({
  get: () => nameLanguage.value,
  set: (value) => setNameLanguage(value),
})

// ---- 关于页 ----
const siteHost = computed(() => {
  const site = props.settings?.site
  if (!site) return ''
  try {
    return new URL(site).host
  } catch {
    return site
  }
})
</script>

<template>
  <DialogFrame title="设置" width="640px" @close="emit('close')">
    <div class="settings-body" :class="{ 'sync-page': page === 'sync', 'storage-page': page === 'storage' }">
      <nav class="settings-nav">
        <button
          v-for="p in pages"
          :key="p.id"
          :class="{ active: page === p.id }"
          @click="page = p.id"
        >
          {{ p.label }}
        </button>
      </nav>

          <section class="settings-page">
            <template v-if="page === 'storage'">
              <div v-if="settings?.storageError" class="setting-error selectable">
                {{ settings.storageError }}
              </div>
              <template v-else>
                <!-- 存档库所在的位置：游戏列表、备份记录、图标和 AI 解读缓存都在这里。 -->
                <FoldPanel v-model:expanded="libraryExpanded" title="基础数据" :hint="libraryHint">
                  <template #summary>{{ baseSummary }}</template>
                  <div class="setting-group">
                    <div class="setting-label">存放位置</div>
                    <div class="setting-value">
                      <div class="path-line">
                        <span class="setting-path selectable">{{ storage?.root }}</span>
                        <button
                          class="icon"
                          :disabled="working || !storage?.root"
                          title="打开文件夹"
                          aria-label="打开文件夹"
                          @click="openLibrary"
                        >
                          <UiIcon name="folder" />
                        </button>
                        <button
                          class="icon"
                          :disabled="working || !canChangeDir"
                          title="更改位置…"
                          aria-label="更改位置"
                          @click="pickDir"
                        >
                          <UiIcon name="pencil" />
                        </button>
                      </div>
                      <p v-if="settings?.dataDirFixed" class="setting-hint">
                        这个位置是启动时指定的，不能在这里更改。
                      </p>
                      <p v-else-if="settings && !settings.settingsWritable" class="setting-hint">
                        设置文件写不进去，换了位置下次启动也记不住，所以不能更改。
                      </p>
                      <p
                        v-if="libraryStatus.text"
                        class="setting-hint"
                        :class="{ 'setting-error': libraryStatus.error }"
                      >
                        {{ libraryStatus.text }}
                      </p>

                      <!-- 换主位置的确认区 -->
                      <div v-if="picked?.kind === 'main'" ref="choicePanel" class="choice">
                        <div class="choice-path selectable">{{ picked.check.path }}</div>

                        <template v-if="picked.check.problems?.length">
                          <p>这个位置不能用：</p>
                          <ul class="choice-problems">
                            <li v-for="problem in picked.check.problems" :key="problem">{{ problem }}</li>
                          </ul>
                          <div class="setting-actions">
                            <button :disabled="working" @click="resetChoice">知道了</button>
                          </div>
                        </template>

                        <template v-else-if="picked.check.hasLibrary">
                          <p>
                            那里已经有一个存档库：{{ picked.check.gameCount }} 款游戏，{{
                              picked.check.snapshotCount
                            }}
                            份存档。改用它之后，现在这个库里的东西原地留着，不会被删。
                          </p>
                          <div class="setting-actions">
                            <button class="primary" :disabled="working" @click="confirmChange">改用这个库</button>
                            <button :disabled="working" @click="resetChoice">取消</button>
                          </div>
                        </template>

                        <template v-else>
                          <p v-if="!picked.check.empty">
                            那里已经有别的文件。存档库会和它们放在同一个文件夹里，不会动它们。
                          </p>
                          <div class="choice-options">
                            <label v-if="canMigrate">
                              <input v-model="choice" type="radio" :value="MODE_MIGRATE" />
                              <span>{{
                                storage?.count
                                  ? `把现有的 ${storage.count} 份存档搬过去`
                                  : '把现在的游戏列表带过去'
                              }}</span>
                            </label>
                            <label>
                              <input v-model="choice" type="radio" :value="MODE_SWITCH" />
                              <span>
                                新位置从空开始
                                <template v-if="canMigrate">，现在的存档留在原处，不会被删</template>
                              </span>
                            </label>
                          </div>
                          <div class="setting-actions">
                            <button class="primary" :disabled="working" @click="confirmChange">确定</button>
                            <button :disabled="working" @click="resetChoice">取消</button>
                          </div>
                        </template>
                      </div>
                    </div>
                  </div>
                </FoldPanel>

                <!-- 游戏位置：集中放游戏文件夹的地方，只认不搬。默认在基础数据旁边的 common，永远有值。 -->
                <FoldPanel v-model:expanded="gamesExpanded" title="游戏位置" :hint="gamesDirHint">
                  <template #summary>{{ gamesDirSummary }}</template>
                  <div class="setting-group">
                    <div class="setting-label">存放位置</div>
                    <div class="setting-value">
                      <div class="path-line">
                        <span class="setting-path selectable" :class="{ missing: gamesDir?.missing }">
                          {{ gamesDir?.path }}
                        </span>
                        <button
                          class="icon"
                          :disabled="working"
                          title="打开文件夹"
                          aria-label="打开文件夹"
                          @click="openGamesDir"
                        >
                          <UiIcon name="folder" />
                        </button>
                        <button
                          class="icon"
                          :disabled="working"
                          title="更改位置…"
                          aria-label="更改位置"
                          @click="pickGamesDir"
                        >
                          <UiIcon name="pencil" />
                        </button>
                      </div>
                      <div v-if="gamesDir?.missing" class="setting-error">
                        这个文件夹现在打不开，可能盘没插上。
                      </div>
                      <p
                        v-if="gamesStatus.text"
                        class="setting-hint"
                        :class="{ 'setting-error': gamesStatus.error }"
                      >
                        {{ gamesStatus.text }}
                      </p>
                    </div>
                  </div>
                </FoldPanel>

                <!-- 存档位置：每个位置一段，路径、概况和它的按钮，不加框，和上面的设置项一个样子。默认位置排第一个。 -->
                <FoldPanel v-model:expanded="locationsExpanded" title="存档位置" :hint="savesHint">
                  <template #summary>{{ savesSummary }}</template>
                  <div class="setting-group">
                    <div class="setting-label">位置列表</div>
                    <div class="setting-value">
                      <div class="storage-list">
                        <div v-for="loc in locations" :key="loc.id || 'main'" class="storage-row">
                          <div class="storage-head">
                            <span
                              class="storage-path selectable"
                              :class="{ missing: loc.missing }"
                              :title="loc.path"
                            >
                              {{ loc.main ? mainLocationLabel : loc.path }}
                            </span>
                            <span v-if="loc.default" class="badge">默认</span>
                            <button
                              v-if="!loc.main"
                              class="icon"
                              :disabled="working || !loc.path"
                              title="打开文件夹"
                              aria-label="打开文件夹"
                              @click="openLocation(loc)"
                            >
                              <UiIcon name="folder" />
                            </button>
                            <button
                              v-if="loc.default"
                              class="icon"
                              :disabled="working"
                              title="更改位置…"
                              aria-label="更改位置"
                              @click="pickSavesDir"
                            >
                              <UiIcon name="pencil" />
                            </button>
                          </div>
                          <div v-if="!loc.default" class="setting-hint">{{ locationSummary(loc) }}</div>
                          <div v-if="loc.missing" class="setting-error">这个位置现在打不开，可能盘没插上。</div>
                          <div v-if="!loc.default || !loc.main" class="setting-actions">
                            <button v-if="!loc.default" :disabled="working" @click="makeDefault(loc)">设为默认</button>
                            <button v-if="!loc.main" class="danger" :disabled="working" @click="startRemove(loc)">
                              移除
                            </button>
                          </div>
                        </div>
                      </div>
                      <div class="setting-actions storage-add">
                        <button :disabled="working" @click="pickLocation">添加位置…</button>
                      </div>
                      <p
                        v-if="locationsStatus.text"
                        class="setting-hint"
                        :class="{ 'setting-error': locationsStatus.error }"
                      >
                        {{ locationsStatus.text }}
                      </p>

                      <!-- 添加位置的确认区 -->
                      <div v-if="picked?.kind === 'add'" ref="choicePanel" class="choice">
                        <div class="choice-path selectable">{{ picked.check.path }}</div>
                        <template v-if="picked.check.problems?.length">
                          <p>这个位置不能用：</p>
                          <ul class="choice-problems">
                            <li v-for="problem in picked.check.problems" :key="problem">{{ problem }}</li>
                          </ul>
                          <div class="setting-actions">
                            <button :disabled="working" @click="resetChoice">知道了</button>
                          </div>
                        </template>
                        <template v-else>
                          <p v-if="!picked.check.empty">
                            那里已经有别的文件。游戏的备份存档会放在它的 snapshots
                            文件夹里，按游戏分文件夹，不会动其他文件。
                          </p>
                          <p v-else>现在不会在那儿建任何东西，第一次有游戏的备份放进去时才建文件夹。</p>
                          <div class="setting-actions">
                            <button class="primary" :disabled="working" @click="confirmAdd">添加</button>
                            <button :disabled="working" @click="resetChoice">取消</button>
                          </div>
                        </template>
                      </div>

                      <!-- 集中存档位置的确认区 -->
                      <div v-else-if="picked?.kind === 'saves'" ref="choicePanel" class="choice">
                        <div class="choice-path selectable">{{ picked.check.path }}</div>
                        <template v-if="picked.check.problems?.length">
                          <p>这个位置不能用：</p>
                          <ul class="choice-problems">
                            <li v-for="problem in picked.check.problems" :key="problem">{{ problem }}</li>
                          </ul>
                          <div class="setting-actions">
                            <button :disabled="working" @click="resetChoice">知道了</button>
                          </div>
                        </template>
                        <template v-else>
                          <p>
                            把所有游戏的备份集中到这个文件夹：每一份都复制过去并校验，记录改好之后才删旧文件，
                            其他位置会从名单里去掉。搬的期间不要关闭 SaveHub。
                          </p>
                          <p v-if="picked.check.snapshotCount">现在有 {{ picked.check.snapshotCount }} 份存档要搬。</p>
                          <div class="setting-actions">
                            <button class="primary" :disabled="working" @click="confirmSaves">集中</button>
                            <button :disabled="working" @click="resetChoice">取消</button>
                          </div>
                        </template>
                      </div>

                      <!-- 移除位置的确认区 -->
                      <div v-else-if="removing" ref="choicePanel" class="choice">
                        <div class="choice-path selectable">{{ removing.path }}</div>
                        <p v-if="removing.default">
                          只从这个列表里去掉，不删那儿的任何文件。之后新游戏的备份默认存到存档库所在的文件夹。
                        </p>
                        <p v-else>只从这个列表里去掉，不删那儿的任何文件，以后还能再添加回来。</p>
                        <div class="setting-actions">
                          <button class="primary" :disabled="working" @click="confirmRemove">移除</button>
                          <button :disabled="working" @click="resetChoice">取消</button>
                        </div>
                      </div>
                    </div>
                  </div>
                </FoldPanel>
              </template>
            </template>

            <template v-else-if="page === 'appearance'">
              <div class="setting-group">
                <div class="setting-label">主题</div>
                <div class="setting-value">
                  <div v-if="themePref" class="setting-dropdown">
                    <FilterDropdown v-model="themeModel" :options="themeOptions" aria-label="界面主题" />
                  </div>
                </div>
              </div>
              <div v-if="languageOptions.length" class="setting-group">
                <div class="setting-label">名称语言</div>
                <div class="setting-value">
                  <div class="setting-dropdown">
                    <FilterDropdown
                      v-model="nameLanguageModel"
                      :options="languageOptions"
                      aria-label="游戏名称显示语言"
                    />
                  </div>
                  <p class="setting-hint">
                    游戏列表和详情里显示的名称语言；没有对应标题时回退到原名。你自己改过名的游戏不随这里切换。
                  </p>
                </div>
              </div>
            </template>

            <template v-else-if="page === 'ai'">
              <div class="setting-group">
                <div class="setting-label">AI 解读</div>
                <div class="setting-value">
                  <p>
                    用 AI 把存档里的进度概括成几句话（比如等级、章节、天数）。支持任何 OpenAI 兼容的
                    /chat/completions 接口；不配也照样可以用原来的通用摘要。
                  </p>
                  <label class="ai-field">
                    接口地址
                    <input
                      v-model="aiBaseUrl"
                      type="text"
                      placeholder="https://api.deepseek.com/v1"
                      spellcheck="false"
                      @input="aiNotice = ''"
                    />
                  </label>
                  <label class="ai-field">
                    API Key
                    <input
                      v-model="aiApiKey"
                      type="password"
                      placeholder="sk-…"
                      autocomplete="off"
                      spellcheck="false"
                      @input="aiNotice = ''"
                    />
                  </label>
                  <label class="ai-field">
                    模型
                    <input
                      v-model="aiModel"
                      type="text"
                      placeholder="deepseek-chat"
                      spellcheck="false"
                      @input="aiNotice = ''"
                    />
                  </label>
                  <p class="setting-hint">
                    接口地址和模型留空就用 DeepSeek 默认值；API Key 只保存在本机设置文件里。点「AI 解读」时，会把当前存档位整理出的内容发给这个接口。
                  </p>
                  <div class="setting-actions">
                    <button :disabled="aiSaving" @click="saveAI">{{ aiSaving ? '保存中…' : '保存' }}</button>
                    <span v-if="aiNotice" class="setting-hint">{{ aiNotice }}</span>
                  </div>
                </div>
              </div>
            </template>

            <template v-else-if="page === 'sync'">
              <FoldPanel v-model:expanded="infoExpanded" title="游戏信息同步">
                <p class="settings-section-desc">把游戏的名称、简介、封面等资料同步到站点游戏库。</p>
                <div class="setting-group">
                  <div class="setting-label">同步规则</div>
                  <div class="setting-value">
                    <ul class="sync-rules">
                      <li>必须登录本站账号才能同步。</li>
                      <li>只同步本机确实安装的游戏；找不到安装目录的不能同步。</li>
                      <li>
                        资料必须相对完整：至少一种语言同时有标题和简介；封面、首发日期、开发商、发行商、类型、支持语言这
                        6 项至少填 4 项。
                      </li>
                    </ul>
                    <p class="setting-hint">这些规则固定生效，不能在这里关闭。</p>
                  </div>
                </div>
                <div class="setting-group sync-source-group">
                  <div class="setting-label">信息来源</div>
                  <div class="setting-value">
                    <div class="sync-sources">
                      <label v-for="option in sourceOptions" :key="option.value" class="sync-source">
                        <input
                          v-model="uploadSources"
                          type="checkbox"
                          :value="option.value"
                          @change="uploadNotice = ''"
                        />
                        <span>{{ option.label }}</span>
                      </label>
                    </div>
                    <p class="setting-hint">
                      勾选允许同步信息的平台来源。目前只支持 Steam，非 Steam 游戏暂不能同步；以后支持其他官方平台会加在这里。全部取消后所有游戏都不能同步。
                    </p>
                    <div class="setting-actions">
                      <button :disabled="uploadSaving" @click="saveUploadRules">
                        {{ uploadSaving ? '保存中…' : '保存' }}
                      </button>
                      <span v-if="uploadNotice" class="setting-hint">{{ uploadNotice }}</span>
                    </div>
                  </div>
                </div>
              </FoldPanel>

              <FoldPanel v-model:expanded="saveExpanded" title="存档同步">
                <template #badge><span class="sync-pending">暂未开放</span></template>
                <div class="sync-placeholder">
                  <p>
                    后续会在这里提供玩家存档的上传分享、导入和同步规则。现在本地备份和恢复不受影响，不需要登录或联网。
                  </p>
                </div>
              </FoldPanel>
            </template>

            <template v-else-if="page === 'account'">
              <AccountPanel
                @notice="(message) => emit('notice', message)"
                @error="(message) => emit('error', message)"
              />
            </template>

            <template v-else>
              <div class="about">
                <img class="about-icon" :src="icon" width="56" height="56" alt="" />
                <div>
                  <div class="about-name">SaveHub</div>
                  <div class="muted">版本 {{ settings?.version }}</div>
                </div>
              </div>
              <p class="about-text">
                把游戏存档备份起来，需要的时候恢复回去。第一版的备份都存在本机。
              </p>
              <div class="setting-actions">
                <button v-if="siteHost" @click="openLink('site')">{{ siteHost }}</button>
                <button v-if="settings?.repo" @click="openLink('repo')">源码仓库</button>
              </div>
            </template>
          </section>
    </div>
  </DialogFrame>
</template>
