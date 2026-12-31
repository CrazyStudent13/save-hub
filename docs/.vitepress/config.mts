import { defineConfig } from 'vitepress'
import { releaseSidebar } from './releases'

export default defineConfig({
  title: 'SaveHub 文档',
  description: 'SaveHub 的使用说明、项目进度与发布记录',
  lang: 'zh-CN',

  themeConfig: {
    // VitePress 默认主题的界面文案是英文，这里把常用入口换成中文；不引入自定义 i18n。
    docFooter: { prev: '上一页', next: '下一页' },
    sidebarMenuLabel: '菜单',
    returnToTopLabel: '回到顶部',
    darkModeSwitchLabel: '外观',
    lightModeSwitchTitle: '切换到浅色模式',
    darkModeSwitchTitle: '切换到深色模式',
    skipToContentLabel: '跳到正文',
    outlineTitle: '本页目录',
    nav: [
      { text: '首页', link: '/' },
      { text: '使用', link: '/guide/' },
      { text: '进度', link: '/progress' },
      { text: '发布记录', link: '/releases/' },
      { text: '开发', link: '/development/releasing' },
    ],
    sidebar: {
      '/guide/': [
        {
          text: '使用',
          items: [
            { text: '功能与使用', link: '/guide/' },
            { text: '备份、留底与恢复', link: '/guide/backup-restore' },
            { text: '游戏信息同步', link: '/guide/sync' },
            { text: 'AI 解读与隐私', link: '/guide/ai' },
          ],
        },
      ],
      '/progress': [
        {
          text: '进度',
          items: [{ text: '当前进度', link: '/progress' }],
        },
      ],
      // 时间线由 docs/releases/vX.Y.Z.md 自动生成，新增版本不用改这里。
      '/releases/': [
        {
          text: '发布记录',
          items: releaseSidebar(),
        },
      ],
      '/development/': [
        {
          text: '开发',
          items: [{ text: '发布记录维护', link: '/development/releasing' }],
        },
      ],
    },
    search: {
      provider: 'local',
      options: {
        translations: {
          button: { buttonText: '搜索', buttonAriaLabel: '搜索' },
          modal: {
            displayDetails: '显示详细列表',
            resetButtonTitle: '清除查询',
            backButtonTitle: '关闭搜索',
            noResultsText: '没有找到结果',
            footer: {
              selectText: '选择',
              navigateText: '切换',
              closeText: '关闭',
            },
          },
        },
      },
    },
    socialLinks: [
      { icon: 'github', link: 'https://github.com/CrazyStudent13/save-hub' },
    ],
  },
})
