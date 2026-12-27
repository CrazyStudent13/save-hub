import { createContentLoader } from 'vitepress'

const versionPattern = /^v(\d+)\.(\d+)\.(\d+)$/

function toDateString(value) {
  if (value instanceof Date && !Number.isNaN(value.getTime())) {
    return value.toISOString().slice(0, 10)
  }
  return typeof value === 'string' ? value.trim() : ''
}

function parseVersion(version) {
  const match = versionPattern.exec(version)
  if (!match) return null
  return { major: Number(match[1]), minor: Number(match[2]), patch: Number(match[3]) }
}

// 给「发布记录」页的版本一览提供数据。与左侧时间线一样，只读 docs/releases/v*.md。
export default createContentLoader('releases/v*.md', {
  transform(raw) {
    return raw
      .map((page) => {
        const version = String(page.frontmatter.title ?? '')
        const parsed = parseVersion(version)
        const date = toDateString(page.frontmatter.date)
        const summary =
          typeof page.frontmatter.summary === 'string' ? page.frontmatter.summary.trim() : ''
        if (!parsed || !date || !summary) {
          throw new Error(
            `发布记录 ${page.url} 缺少必要的 frontmatter（title 为 vX.Y.Z，并包含 date、summary）`,
          )
        }
        return { version, ...parsed, date, summary, url: page.url }
      })
      .sort((a, b) => b.major - a.major || b.minor - a.minor || b.patch - a.patch)
  },
})
