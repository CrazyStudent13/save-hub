<script setup lang="ts">
// 设置窗口：左边选页，右边是内容。「账号」和「设置」两个入口打开的都是它，只是落在不同的页上。
// 更改存放位置的整个过程都做在「存储」页里：选文件夹、检查、问清楚、换，不再叠一层弹窗。
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import icon from '../../../build/appicon.svg'
import { MODE_MIGRATE, MODE_SWITCH, Service, errText, formatSize } from '../api'
import type { DataDirCheck, SettingsView } from '../api'
import { setTheme, THEME_OPTIONS, type ThemePref } from '../theme'
import { trapFocus } from '../focus'

export type SettingsPage = 'storage' | 'appearance' | 'account' | 'about'

const pages: { id: SettingsPage; label: string }[] = [
  { id: 'storage', label: '存储' },
  { id: 'appearance', label: '外观' },
  { id: 'account', label: '账号' },
  { id: 'about', label: '关于' },
]

const props = defineProps<{ settings: SettingsView | null }>()
const page = defineModel<SettingsPage>('page', { required: true })
const emit = defineEmits<{ close: []; changed: []; saved: []; error: [message: string] }>()

const dialog = ref<HTMLElement | null>(null)
const onTrap = trapFocus(dialog)

// 弹出来就把焦点放进窗口里，Esc 和 Tab 才有着落。
onMounted(async () => {
  await nextTick()
  dialog.value?.focus()
})

function openLink(key: 'site' | 'repo') {
  Service.OpenLink(key).catch((err: unknown) => emit('error', errText(err)))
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
  <Teleport to="body">
    <div class="settings-mask" @mousedown.self="emit('close')">
      <div
        ref="dialog"
        class="settings"
        role="dialog"
        aria-modal="true"
        aria-label="设置"
        tabindex="-1"
        @keydown.esc="emit('close')"
        @keydown="onTrap"
      >
        <header class="settings-head">
          <h3>设置</h3>
          <button class="icon" title="关闭" @click="emit('close')">
            <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round">
              <path d="M3.5 3.5l9 9M12.5 3.5l-9 9" />
            </svg>
          </button>
        </header>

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
                  <div class="choice-options">
                    <label v-for="option in THEME_OPTIONS" :key="option.value">
                      <input
                        type="radio"
                        :value="option.value"
                        :checked="themePref === option.value"
                        @change="onThemePick(option.value)"
                      />
                      <span>{{ option.label }}</span>
                    </label>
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

        <footer class="settings-foot">
          <button @click="emit('close')">关闭</button>
        </footer>
      </div>
    </div>
  </Teleport>
</template>
