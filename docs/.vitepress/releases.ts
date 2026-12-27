import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import matter from 'gray-matter'

// 发布记录的唯一来源是 docs/releases/vX.Y.Z.md。
// 左侧时间线和「版本一览」都从这些文件派生，新增版本不需要再改配置或组件。
export interface ReleaseEntry {
  version: string
  major: number
  minor: number
  patch: number
  date: string
  summary: string
}

interface SidebarItem {
  text: string
  link?: string
  collapsed?: boolean
  items?: SidebarItem[]
}

const releaseFilePattern = /^v(\d+)\.(\d+)\.(\d+)\.md$/

function findReleasesDir(): string {
  // 从 docs/ 里跑 npm scripts 时 cwd 是 docs；从仓库根运行 vitepress 时 cwd 是仓库根。
  // 配置被 Vite 打包后 import.meta.url 可能指向临时文件，所以先看 cwd，再看源文件位置。
  const candidates = [
    path.resolve(process.cwd(), 'releases'),
    path.resolve(process.cwd(), 'docs/releases'),
    fileURLToPath(new URL('../releases', import.meta.url)),
  ]
  for (const dir of candidates) {
    if (fs.existsSync(dir) && fs.statSync(dir).isDirectory()) return dir
  }
  throw new Error(`找不到发布记录目录，尝试过：${candidates.join('、')}`)
}

function toDateString(value: unknown): string {
  if (value instanceof Date && !Number.isNaN(value.getTime())) {
    return value.toISOString().slice(0, 10)
  }
  return typeof value === 'string' ? value.trim() : ''
}

export function loadReleases(): ReleaseEntry[] {
  const dir = findReleasesDir()
  const entries: ReleaseEntry[] = []
  for (const name of fs.readdirSync(dir)) {
    const match = releaseFilePattern.exec(name)
    if (!match) continue
    const file = path.join(dir, name)
    const { data } = matter(fs.readFileSync(file, 'utf8'))
    const version = `v${match[1]}.${match[2]}.${match[3]}`
    if (data.title !== version) {
      throw new Error(`docs/releases/${name}：frontmatter 的 title 必须是 ${version}`)
    }
    const date = toDateString(data.date)
    const summary = typeof data.summary === 'string' ? data.summary.trim() : ''
    if (!date || !summary) {
      throw new Error(`docs/releases/${name}：frontmatter 必须包含 date 和 summary`)
    }
    entries.push({
      version,
      major: Number(match[1]),
      minor: Number(match[2]),
      patch: Number(match[3]),
      date,
      summary,
    })
  }
  return entries.sort(
    (a, b) => b.major - a.major || b.minor - a.minor || b.patch - a.patch,
  )
}

// 版本按「主.次」系列分组；有 x.y.0 时作为父项，x.y.z（z > 0）挂在它下面。
export function releaseSidebar(entries: ReleaseEntry[] = loadReleases()): SidebarItem[] {
  const series = new Map<string, ReleaseEntry[]>()
  for (const entry of entries) {
    const key = `${entry.major}.${entry.minor}`
    const list = series.get(key) ?? []
    list.push(entry)
    series.set(key, list)
  }

  const items: SidebarItem[] = []
  for (const list of series.values()) {
    const sorted = [...list].sort((a, b) => a.patch - b.patch)
    const minor = sorted.find((entry) => entry.patch === 0)
    if (!minor) {
      // 没有 x.y.0 时不做父子分组，但仍然逐个列出版本。
      for (const entry of [...sorted].reverse()) {
        items.push({ text: `${entry.version} · ${entry.date}`, link: `/releases/${entry.version}` })
      }
      continue
    }
    const patches = sorted.filter((entry) => entry.patch > 0)
    if (patches.length === 0) {
      items.push({ text: `${minor.version} · ${minor.date}`, link: `/releases/${minor.version}` })
      continue
    }
    items.push({
      text: `v${minor.major}.${minor.minor}.x · ${minor.date}`,
      link: `/releases/${minor.version}`,
      collapsed: true,
      items: patches.map((entry) => ({
        text: `${entry.version} · ${entry.date}`,
        link: `/releases/${entry.version}`,
      })),
    })
  }
  return items
}
