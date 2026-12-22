import { extractFileExtension } from './artifacts'

export interface SourcePreviewTarget {
  kind: string
  refType?: string
  url?: string
  filename?: string
  note?: string
  mime?: string
  ref?: string
}

const CODE_FILE_EXTS = new Set([
  '.go',
  '.ts',
  '.tsx',
  '.js',
  '.jsx',
  '.mjs',
  '.cjs',
  '.json',
  '.yaml',
  '.yml',
  '.toml',
  '.ini',
  '.py',
  '.rs',
  '.sh',
  '.bash',
  '.zsh',
  '.css',
  '.scss',
  '.less',
  '.sql',
  '.xml',
  '.diff',
  '.patch',
  '.java',
  '.kt',
  '.c',
  '.h',
  '.cc',
  '.cpp',
  '.hpp',
])

function isRemoteHttpRef(refType?: string, url?: string): boolean {
  if (refType === 'url') {
    return true
  }
  const trimmed = (url ?? '').trim().toLowerCase()
  return trimmed.startsWith('http://') || trimmed.startsWith('https://')
}

/**
 * 判断候选物或附件的文件名/MIME/引用是否属于源码类文件（供审阅对比舞台直接走代码高亮）。
 */
export function isCodeFileHint(hint?: string): boolean {
  if (!hint) {
    return false
  }
  for (const part of hint.split(/\s+/)) {
    const ext = extractFileExtension(part)
    if (ext && CODE_FILE_EXTS.has(ext)) {
      return true
    }
  }
  return false
}

/**
 * 判断图片资源是否为可查看 XML 源码的 SVG 矢量图。
 */
export function isSvgSourceHint(filename?: string, mime?: string, ref?: string): boolean {
  if ((mime ?? '').toLowerCase().includes('svg')) {
    return true
  }
  for (const candidate of [filename, ref]) {
    if (!candidate) {
      continue
    }
    for (const part of candidate.split(/\s+/)) {
      if (extractFileExtension(part) === '.svg') {
        return true
      }
    }
  }
  return false
}

/**
 * 统一判断当前预览项是否支持「渲染 ↔ 源码」切换：
 * - Markdown：支持内联与非空文本地址；
 * - HTML / iframe：仅对同源本地路径、Blob 或内联内容开放（外部跨域 URL 不强行 fetch）；
 * - Image：仅对同源 SVG 矢量图开放源码查看。
 */
export function canToggleSourceView(target: SourcePreviewTarget): boolean {
  const kind = target.kind.toLowerCase()
  const hasSource = target.refType === 'inline' || Boolean(target.url)
  if (!hasSource) {
    return false
  }
  if (kind === 'markdown') {
    return true
  }
  if (kind === 'html' || kind === 'iframe') {
    return !isRemoteHttpRef(target.refType, target.url)
  }
  if (kind === 'image') {
    if (isRemoteHttpRef(target.refType, target.url)) {
      return false
    }
    return isSvgSourceHint(
      `${target.filename ?? ''} ${target.note ?? ''}`.trim(),
      target.mime,
      target.ref,
    )
  }
  return false
}

/**
 * 为 CodeViewer 推断带有效后缀的文件名，避免无后缀 Blob ID（如 f-xxx / d-xxx）丢失语法高亮。
 */
export function inferSourceViewerFilename(target: SourcePreviewTarget): string {
  for (const raw of [target.note, target.filename, target.ref]) {
    if (!raw) {
      continue
    }
    for (const part of raw.split(/\s+/)) {
      const ext = extractFileExtension(part)
      if (ext) {
        return part
      }
    }
  }
  const kind = target.kind.toLowerCase()
  if (kind === 'markdown') {
    return 'document.md'
  }
  if (kind === 'html' || kind === 'iframe') {
    return 'index.html'
  }
  if (kind === 'image' && isSvgSourceHint(target.filename, target.mime, target.ref)) {
    return 'graphic.svg'
  }
  return target.filename || target.ref || 'source.txt'
}
