import { detectOfficeSubkind, detectTableSubkind, parseDelimitedText } from './artifacts'

/**
 * 缩略图渲染分派模式：
 * - cover: 显式静态封面图（预留未来后端/客户端持久化缩略图槽位，优先级最高）
 * - image: 图片产物原图预览（object-contain 完整显示，避免居中裁切隐身）
 * - video: 视频首帧预览（视口懒加载 + #t=0.1 避开黑帧）
 * - markdown / code / table: 纯 DOM 迷你文档/代码/3×4 表格卡（支持内联与 4KB 懒加载摘录）
 * - url: 纯前端域名+路径+摘要链接卡（零外站请求）
 * - fallback: 图标 + 扩展名色标 + 摘要兜底卡（覆盖 HTML/PDF/Office/Excel/Audio/3D/其他）
 */
export type ArtifactThumbMode =
  'cover' | 'image' | 'video' | 'markdown' | 'code' | 'table' | 'url' | 'fallback'

/**
 * 缩略图组件接受的最小产物元数据契约，便于在产物库、任务关联与对比弹窗等处复用。
 */
export interface ArtifactThumbSource {
  kind: string
  title?: string
  description?: string
  filename?: string
  mime?: string
  size?: number
  ref_type?: string
  ref?: string
  content?: string
  preview_url?: string
  thumbnail_url?: string
  updated_at?: string
}

export interface MarkdownThumbPreview {
  heading: string
  lines: string[]
}

export interface TableThumbPreview {
  headers: string[]
  rows: string[][]
  totalCols: number
  truncatedCols: number
}

export interface UrlThumbMeta {
  host: string
  path: string
  protocol: string
}

export const EXCERPT_MAX_BYTES = 4096
const EXCERPT_CACHE_LIMIT = 200
const EXCERPT_MAX_CONCURRENCY = 4

const excerptCache = new Map<string, string>()
const inflightRequests = new Map<string, Promise<string>>()
let activeFetches = 0
const waitQueue: Array<() => void> = []

/**
 * 根据产物类型与可用字段决定缩略图渲染模式。
 * 约束：二进制表格（.xlsx/.xls）不走文本摘录，自动落入 fallback。
 */
export function resolveArtifactThumbMode(
  source: ArtifactThumbSource,
  overrideThumbnailUrl?: string,
): ArtifactThumbMode {
  const coverUrl = (overrideThumbnailUrl ?? source.thumbnail_url ?? '').trim()
  if (coverUrl) {
    return 'cover'
  }

  const kind = (source.kind || '').toLowerCase()
  const hasPreviewUrl = Boolean(source.preview_url?.trim())
  const hasInlineContent = Boolean(source.content?.trim())

  if (kind === 'image' && hasPreviewUrl) {
    return 'image'
  }
  if (kind === 'video' && hasPreviewUrl) {
    return 'video'
  }
  if (kind === 'markdown' && (hasInlineContent || hasPreviewUrl)) {
    return 'markdown'
  }
  if (kind === 'code' && (hasInlineContent || hasPreviewUrl)) {
    return 'code'
  }
  if (kind === 'table' && (hasInlineContent || hasPreviewUrl)) {
    const subkind = detectTableSubkind(source.filename || source.title, source.mime)
    if (subkind === 'csv' || subkind === 'tsv') {
      return 'table'
    }
    return 'fallback'
  }
  if ((kind === 'url' || source.ref_type === 'url') && (source.preview_url || source.ref)) {
    return 'url'
  }
  return 'fallback'
}

/**
 * 判断该缩略图是否需要从服务端按需拉取前 4KB 文本摘录（仅文件型 markdown/code/csv/tsv）。
 */
export function needsExcerptFetch(source: ArtifactThumbSource, mode: ArtifactThumbMode): boolean {
  if (mode !== 'markdown' && mode !== 'code' && mode !== 'table') {
    return false
  }
  if (source.content && source.content.trim() !== '') {
    return false
  }
  return Boolean(source.preview_url?.trim())
}

/**
 * 构造摘录缓存键：包含 updated_at 确保产物原地重推（含 ref_type=path）后自动失效刷新。
 */
export function buildExcerptCacheKey(source: ArtifactThumbSource): string {
  const url = (source.preview_url ?? '').trim()
  const updated = (source.updated_at ?? '').trim()
  return `${url}|${updated}`
}

/**
 * 为视频首帧预览拼接 #t=0.1，尽量避开第 0 帧纯黑画面。
 */
export function buildVideoPosterSrc(url: string): string {
  const trimmed = url.trim()
  if (!trimmed || trimmed.includes('#')) {
    return trimmed
  }
  return `${trimmed}#t=0.1`
}

/**
 * 提取高辨识度的大写格式/扩展名徽标（如 HTML、PDF、DOCX、XLSX、TSX、GLB）。
 */
export function extractFormatBadge(source: ArtifactThumbSource): string {
  const name = (source.filename || source.title || '').trim()
  const dotIdx = name.lastIndexOf('.')
  if (dotIdx > 0 && dotIdx < name.length - 1) {
    const ext = name.slice(dotIdx + 1).replace(/[^a-zA-Z0-9]/g, '')
    if (ext.length >= 1 && ext.length <= 6) {
      return ext.toUpperCase()
    }
  }
  const kind = (source.kind || '').toLowerCase()
  if (kind === 'office') {
    const sub = detectOfficeSubkind(source.filename || source.title, source.mime)
    if (sub !== 'legacy') {
      return sub.toUpperCase()
    }
  }
  if (kind === 'table') {
    return detectTableSubkind(source.filename || source.title, source.mime).toUpperCase()
  }
  return kind ? kind.toUpperCase() : 'FILE'
}

function stripMarkdownFrontmatter(raw: string): string {
  const normalized = raw.replace(/^\uFEFF/, '').replace(/\r\n/g, '\n')
  if (!normalized.startsWith('---\n')) {
    return normalized
  }
  const endIdx = normalized.indexOf('\n---', 4)
  if (endIdx < 0) {
    return normalized
  }
  return normalized.slice(endIdx + 4).trimStart()
}

function cleanMarkdownInline(line: string): string {
  return line
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/__([^_]+)__/g, '$1')
    .replace(/\*([^*]+)\*/g, '$1')
    .replace(/~~([^~]+)~~/g, '$1')
    .replace(/^\s*>\s?/, '')
    .replace(/^\s*[-*+]\s+/, '• ')
    .replace(/\s+/g, ' ')
    .trim()
}

/**
 * 从 Markdown 文本中提取迷你文档卡的首标题与前若干行摘要（过滤 frontmatter、围栏与分隔线）。
 */
export function extractMarkdownPreview(raw: string, maxLines = 4): MarkdownThumbPreview {
  const body = stripMarkdownFrontmatter(raw)
  const rawLines = body.split('\n')
  let heading = ''
  const lines: string[] = []
  let inFence = false

  for (const rawLine of rawLines) {
    const trimmed = rawLine.trim()
    if (!trimmed) {
      continue
    }
    if (/^```|^~~~/.test(trimmed)) {
      inFence = !inFence
      continue
    }
    if (/^[-*_]{3,}$/.test(trimmed)) {
      continue
    }
    if (!inFence && /^#{1,6}\s+/.test(trimmed)) {
      const text = cleanMarkdownInline(trimmed.replace(/^#{1,6}\s+/, ''))
      if (!text) {
        continue
      }
      if (!heading && lines.length === 0) {
        heading = text.slice(0, 72)
        continue
      }
      lines.push(text.slice(0, 84))
    } else {
      const cleaned = cleanMarkdownInline(trimmed)
      if (cleaned) {
        lines.push(cleaned.slice(0, 84))
      }
    }
    if (lines.length >= maxLines) {
      break
    }
  }

  return { heading, lines }
}

/**
 * 从源码文本中提取前 N 行用于迷你代码预览（跳过开头纯空行并标准化制表符缩进）。
 */
export function extractCodePreviewLines(raw: string, maxLines = 6, maxCols = 68): string[] {
  const normalized = raw.replace(/^\uFEFF/, '').replace(/\r\n/g, '\n')
  const rawLines = normalized.split('\n')
  let start = 0
  while (start < rawLines.length && rawLines[start].trim() === '') {
    start += 1
  }
  const out: string[] = []
  for (let i = start; i < rawLines.length && out.length < maxLines; i += 1) {
    const expanded = rawLines[i].replace(/\t/g, '  ')
    out.push(expanded.length > maxCols ? `${expanded.slice(0, maxCols - 1)}…` : expanded)
  }
  return out
}

/**
 * 从 CSV/TSV 摘录中解析紧凑的 3×4 迷你表格预览；若 4KB 截断落在末行中间则丢弃残行避免错列。
 */
export function extractTablePreview(
  raw: string,
  hintFilename?: string,
  maxCols = 3,
  maxRows = 3,
): TableThumbPreview {
  let text = raw.replace(/^\uFEFF/, '')
  const trimmedEnd = text.trimEnd()
  if (trimmedEnd.length >= EXCERPT_MAX_BYTES - 32) {
    const lastNewline = trimmedEnd.lastIndexOf('\n')
    if (lastNewline > 0) {
      text = trimmedEnd.slice(0, lastNewline)
    }
  }
  const parsed = parseDelimitedText(text, hintFilename)
  const totalCols = parsed.headers.length
  if (totalCols === 0) {
    return { headers: [], rows: [], totalCols: 0, truncatedCols: 0 }
  }
  const headers = parsed.headers.slice(0, maxCols)
  const rows = parsed.rows.slice(0, maxRows).map((r) => r.slice(0, maxCols))
  return {
    headers,
    rows,
    totalCols,
    truncatedCols: Math.max(0, totalCols - maxCols),
  }
}

/**
 * 安全解析外链 URL 为域名 + 路径摘要，供链接预览卡纯前端渲染（不触发外站请求）。
 */
export function parseUrlPreviewMeta(rawUrl?: string): UrlThumbMeta {
  const trimmed = (rawUrl ?? '').trim()
  if (!trimmed) {
    return { host: '', path: '', protocol: '' }
  }
  try {
    const parsed = new URL(trimmed)
    const path = `${parsed.pathname}${parsed.search}`.replace(/^\/$/, '')
    return {
      host: parsed.host,
      path: path || '/',
      protocol: parsed.protocol.replace(/:$/, '').toUpperCase(),
    }
  } catch {
    return { host: trimmed, path: '', protocol: 'URL' }
  }
}

function setExcerptCache(key: string, value: string): void {
  if (excerptCache.has(key)) {
    excerptCache.delete(key)
  }
  excerptCache.set(key, value)
  if (excerptCache.size > EXCERPT_CACHE_LIMIT) {
    const oldest = excerptCache.keys().next().value
    if (oldest !== undefined) {
      excerptCache.delete(oldest)
    }
  }
}

/**
 * 读取已缓存的摘录文本（同步命中避免组件二次闪烁）。
 */
export function getCachedArtifactExcerpt(cacheKey: string): string | undefined {
  const hit = excerptCache.get(cacheKey)
  if (hit !== undefined) {
    // LRU 刷新访问顺序
    excerptCache.delete(cacheKey)
    excerptCache.set(cacheKey, hit)
  }
  return hit
}

/**
 * 清空摘录内存缓存（供测试隔离使用）。
 */
export function clearArtifactExcerptCache(): void {
  excerptCache.clear()
  inflightRequests.clear()
}

async function acquireFetchSlot(): Promise<void> {
  if (activeFetches < EXCERPT_MAX_CONCURRENCY) {
    activeFetches += 1
    return
  }
  await new Promise<void>((resolve) => {
    waitQueue.push(resolve)
  })
  activeFetches += 1
}

function releaseFetchSlot(): void {
  activeFetches = Math.max(0, activeFetches - 1)
  const next = waitQueue.shift()
  if (next) {
    next()
  }
}

async function readBoundedText(resp: Response, maxBytes: number): Promise<string> {
  const reader = resp.body?.getReader?.()
  if (!reader) {
    const full = await resp.text()
    return full.slice(0, maxBytes)
  }

  const chunks: Uint8Array[] = []
  let received = 0
  try {
    while (received < maxBytes) {
      const { done, value } = await reader.read()
      if (done || !value) {
        break
      }
      const remaining = maxBytes - received
      if (value.byteLength > remaining) {
        chunks.push(value.subarray(0, remaining))
        received += remaining
        break
      }
      chunks.push(value)
      received += value.byteLength
    }
  } finally {
    // 读满上限后主动取消剩余流，避免下载大文件全量载荷
    void reader.cancel().catch(() => {})
  }

  const merged = new Uint8Array(received)
  let offset = 0
  for (const chunk of chunks) {
    merged.set(chunk, offset)
    offset += chunk.byteLength
  }
  const decoded = new TextDecoder('utf-8', { fatal: false }).decode(merged)
  // 去掉 4KB 边界截断多字节 UTF-8 字符末尾可能产生的替换符
  return decoded.replace(/\uFFFD+$/, '')
}

/**
 * 限流 + 截断读取文本类产物前 4KB 摘录（优先发 Range 头，兼容不支持 Range 的后端并自动取消多余流）。
 * 若检测到 NUL 字节（疑似二进制）或请求失败则返回空字符串并交由兜底卡渲染。
 */
export async function fetchArtifactTextExcerpt(
  url: string,
  cacheKey: string,
  maxBytes = EXCERPT_MAX_BYTES,
): Promise<string> {
  const cached = getCachedArtifactExcerpt(cacheKey)
  if (cached !== undefined) {
    return cached
  }
  const existing = inflightRequests.get(cacheKey)
  if (existing) {
    return existing
  }

  const task = (async () => {
    await acquireFetchSlot()
    try {
      const resp = await fetch(url, {
        credentials: 'same-origin',
        headers: {
          Range: `bytes=0-${Math.max(0, maxBytes - 1)}`,
        },
      })
      if (!resp.ok && resp.status !== 206) {
        return ''
      }
      const text = await readBoundedText(resp, maxBytes)
      // 简单二进制保护：含 NUL 字节时不渲染乱码
      if (text.includes('\u0000')) {
        setExcerptCache(cacheKey, '')
        return ''
      }
      setExcerptCache(cacheKey, text)
      return text
    } catch {
      return ''
    } finally {
      releaseFetchSlot()
      inflightRequests.delete(cacheKey)
    }
  })()

  inflightRequests.set(cacheKey, task)
  return task
}
