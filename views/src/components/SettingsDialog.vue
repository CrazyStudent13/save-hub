<script setup lang="ts">
// 设置窗口：左边选页，右边是内容。「账号」和「设置」两个入口打开的都是它，只是落在不同的页上。
// 更改存放位置的整个过程都做在「存储」页里：选文件夹、检查、问清楚、换，不再叠一层弹窗。
import { computed, ref, watch } from 'vue'
import icon from '../../../build/appicon.svg'
import { MODE_MIGRATE, MODE_SWITCH, Service, errText, formatSize } from '../api'
import type { DataDirCheck, SettingsView } from '../api'
import { setTheme, THEME_OPTIONS, type ThemePref } from '../theme'
import { nameLanguage, setNameLanguage } from '../displayLanguage'
import DialogFrame from './DialogFrame.vue'
import FilterDropdown from './FilterDropdown.vue'

export type SettingsPage = 'storage' | 'appearance' | 'ai' | 'account' | 'about'

const pages: { id: SettingsPage; label: string }[] = [
  { id: 'storage', label: '存储' },
  { id: 'appearance', label: '外观' },
  { id: 'ai', label: 'AI' },
  { id: 'account', label: '账号' },
  { id: 'about', label: '关于' },
]

const props = defineProps<{
  settings: SettingsView | null
  languageOptions: { value: string; label: string }[]
}>()
const page = defineModel<SettingsPage>('page', { required: true })
const emit = defineEmits<{ close: []; changed: []; saved: []; error: [message: string] }>()

function openLink(key: 'site' | 'repo') {
  Service.OpenLink(key).catch((err: unknown) => emit('error', errText(err)))
}

// ---- AI 页 ----
// 内置的 AI 解读用 OpenAI 兼容的 /chat/completions 接口。这里只管保存配置，调用在 Go 侧。
const aiBaseUrl = ref('')
const aiApiKey = ref('')
const aiModel = ref('')
const aiSaving = ref(false)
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
  aiSaving.value = true
  aiNotice.value = ''
  try {
    await Service.SetAISettings(aiBaseUrl.value, aiApiKey.value, aiModel.value)
    aiNotice.value = '已保存'
    emit('saved')
  } catch (err) {
    emit('error', errText(err))
  } finally {
    aiSaving.value = false
  }
}

// ---- 存储页 ----
const storage = computed(() => props.settings?.storage)
const storageSummary = computed(() => {
  const s = storage.value
  if (!s) return ''
  const parts = [`${s.count} 份存档 · 占用 ${formatSize(s.used)}`]
  if (s.free >= 0) parts.push(`所在磁盘剩余 ${formatSize(s.free)}`)
  return parts.join('，')
})

// 位置能改的条件：不是启动时指定的，而且设置文件写得进去。
const canChangeDir = computed(() => !!props.settings && !props.settings.dataDirFixed && props.settings.settingsWritable)
// 现在的库打不开时搬不了，只能直接换到新位置。
const canMigrate = computed(() => !!storage.value)

const working = ref(false)
const picked = ref<DataDirCheck | null>(null) // 用户选了、还没确认的位置
const choice = ref<string>(MODE_MIGRATE)
const failure = ref('')
const notice = ref('')

function resetChoice() {
  picked.value = null
  failure.value = ''
}

// 选文件夹，接着检查那个位置。合不合格由 Go 那边判断，这里只管把结果摆出来。
async function pickDir() {
  resetChoice()
  notice.value = ''
  working.value = true
  try {
    const path = await Service.PickDataDir()
    if (!path) return
    picked.value = await Service.CheckDataDir(path)
    // 有存档可搬时默认搬过去，否则默认从空开始。
    choice.value = canMigrate.value && storage.value?.count ? MODE_MIGRATE : MODE_SWITCH
  } catch (err) {
    failure.value = errText(err)
  } finally {
    working.value = false
  }
}

async function confirmChange() {
  if (!picked.value) return
  working.value = true
  failure.value = ''
  try {
    const result = await Service.ChangeDataDir(picked.value.path, choice.value)
    notice.value = result.moved ? '备份已经搬到新位置。' : '已经换到新的位置。'
    if (result.warning) notice.value += result.warning
    picked.value = null
    emit('changed')
  } catch (err) {
    failure.value = errText(err)
  } finally {
    working.value = false
  }
}

function openDir() {
  const dir = props.settings?.dataDir
  if (dir) Service.OpenPath(dir).catch((err: unknown) => emit('error', errText(err)))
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

async function onThemePick(value: ThemePref) {
  if (value === themePref.value) return
  themePref.value = value
  try {
    await setTheme(value)
    emit('saved')
  } catch (err) {
    emit('error', errText(err))
  }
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
    <div class="settings-body">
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
              <div class="setting-group">
                <div class="setting-label">存放位置</div>
                <div class="setting-value">
                  <div v-if="settings?.storageError" class="setting-error selectable">
                    {{ settings.storageError }}
                  </div>
                  <template v-else>
                    <div class="setting-path selectable">{{ settings?.dataDir }}</div>
                    <div class="setting-hint">{{ storageSummary }}</div>
                  </template>

                  <div class="setting-actions">
                    <button :disabled="working || !canChangeDir" @click="pickDir">更改位置…</button>
                    <button :disabled="working || !settings?.dataDir" @click="openDir">打开文件夹</button>
                  </div>
                  <p v-if="settings?.dataDirFixed" class="setting-hint">
                    这个位置是启动时指定的，不能在这里更改。
                  </p>
                  <p v-else-if="settings && !settings.settingsWritable" class="setting-hint">
                    设置文件写不进去，换了位置下次启动也记不住，所以不能更改。
                  </p>

                  <p v-if="failure" class="setting-error">{{ failure }}</p>
                  <p v-else-if="working" class="setting-hint">正在处理…</p>
                  <p v-else-if="notice" class="setting-hint">{{ notice }}</p>

                  <div v-if="picked" class="choice">
                    <div class="choice-path selectable">{{ picked.path }}</div>

                    <template v-if="picked.problems?.length">
                      <p>这个位置不能用：</p>
                      <ul class="choice-problems">
                        <li v-for="problem in picked.problems" :key="problem">{{ problem }}</li>
                      </ul>
                      <div class="setting-actions">
                        <button :disabled="working" @click="resetChoice">知道了</button>
                      </div>
                    </template>

                    <template v-else-if="picked.hasLibrary">
                      <p>
                        那里已经有一个存档库：{{ picked.gameCount }} 款游戏，{{ picked.snapshotCount }}
                        份存档。改用它之后，现在这个库里的东西原地留着，不会被删。
                      </p>
                      <div class="setting-actions">
                        <button class="primary" :disabled="working" @click="confirmChange">改用这个库</button>
                        <button :disabled="working" @click="resetChoice">取消</button>
                      </div>
                    </template>

                    <template v-else>
                      <p v-if="!picked.empty">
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
                    <input v-model="aiBaseUrl" type="text" placeholder="https://api.deepseek.com/v1" spellcheck="false" />
                  </label>
                  <label class="ai-field">
                    API Key
                    <input v-model="aiApiKey" type="password" placeholder="sk-…" autocomplete="off" spellcheck="false" />
                  </label>
                  <label class="ai-field">
                    模型
                    <input v-model="aiModel" type="text" placeholder="deepseek-chat" spellcheck="false" />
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

            <template v-else-if="page === 'account'">
              <div class="setting-group">
                <div class="setting-label">账号</div>
                <div class="setting-value">
                  <p>账号登录和云端备份还在开发中。现在的备份都存在这台电脑上，不需要登录。</p>
                  <div class="setting-actions">
                    <button disabled title="还在开发中">登录</button>
                  </div>
                </div>
              </div>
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
