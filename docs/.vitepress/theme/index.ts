import type { Theme } from 'vitepress'
import DefaultTheme from 'vitepress/theme'
import ReleaseOverview from './components/ReleaseOverview.vue'
import './custom.css'

export default {
  extends: DefaultTheme,
  enhanceApp({ app }) {
    // 发布记录页的版本一览；数据由 releases/releases.data.js 提供。
    app.component('ReleaseOverview', ReleaseOverview)
  },
} satisfies Theme
