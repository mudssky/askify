import { defaultSchema, type Options as SanitizeSchema } from 'rehype-sanitize'

export type MarkdownFlavor = 'default' | 'gitlab'

/**
 * GitLab 专用安全白名单 Schema（在 rehype-raw 之后、rehype-katex / rehype-highlight 之前执行）：
 * - 基于 GitHub/rehype-sanitize 默认安全白名单，天然支持 <details> / <summary> / <sub> / <sup> / <kbd> / <br> / <del> / <ins> / GFM 复选框；
 * - 显式放行 remark-math 与代码语言标记所需的 className（language-*、math、math-inline、math-display），确保公式与 Mermaid/高亮链路不受影响；
 * - 严格保留脚本拦截（剥离 <script> / <iframe> / <style> / on* 事件与 javascript: 协议）。
 */
export const GITLAB_SANITIZE_SCHEMA: SanitizeSchema = {
  ...defaultSchema,
  tagNames: Array.from(
    new Set([
      ...(defaultSchema.tagNames ?? []),
      'details',
      'summary',
      'sub',
      'sup',
      'kbd',
      'del',
      'ins',
      'br',
      'input',
    ]),
  ),
  attributes: {
    ...(defaultSchema.attributes ?? {}),
    details: [...((defaultSchema.attributes ?? {}).details ?? []), 'open'],
    code: [
      ...((defaultSchema.attributes ?? {}).code ?? []),
      ['className', /^language-[a-z0-9_+-]+$/i, 'math-inline', 'math-display', 'hljs'],
    ],
    span: [
      ...((defaultSchema.attributes ?? {}).span ?? []),
      ['className', 'math', 'math-inline', 'math-display'],
    ],
    div: [
      ...((defaultSchema.attributes ?? {}).div ?? []),
      ['className', 'math', 'math-inline', 'math-display'],
    ],
  },
  protocols: {
    ...(defaultSchema.protocols ?? {}),
    href: ['http', 'https', 'mailto'],
    src: ['http', 'https'],
  },
}

interface LineProcessState {
  inHtmlComment: boolean
}

/**
 * 在单行非围栏代码文本中，跳过行内反引号代码片段（`...`），剥离 HTML 注释（支持跨行注释状态）。
 */
function stripHtmlCommentsOutsideInlineCode(line: string, state: LineProcessState): string {
  let out = ''
  let i = 0
  const n = line.length

  while (i < n) {
    if (state.inHtmlComment) {
      const endIdx = line.indexOf('-->', i)
      if (endIdx === -1) {
        return out
      }
      state.inHtmlComment = false
      i = endIdx + 3
      continue
    }

    // 跳过行内反引号代码片段，避免误伤文档中展示的 `<!-- comment -->` 示例
    if (line[i] === '`') {
      let tickLen = 1
      while (i + tickLen < n && line[i + tickLen] === '`') {
        tickLen++
      }
      const closer = '`'.repeat(tickLen)
      const closeIdx = line.indexOf(closer, i + tickLen)
      if (closeIdx !== -1) {
        out += line.slice(i, closeIdx + tickLen)
        i = closeIdx + tickLen
        continue
      }
      out += line.slice(i, i + tickLen)
      i += tickLen
      continue
    }

    if (line.startsWith('<!--', i)) {
      const endIdx = line.indexOf('-->', i + 4)
      if (endIdx === -1) {
        state.inHtmlComment = true
        return out
      }
      i = endIdx + 3
      continue
    }

    out += line[i]
    i++
  }

  return out
}

/**
 * 在非围栏代码行中，对行内代码外的文本片段执行正则替换。
 */
function transformOutsideInlineCode(line: string, fn: (segment: string) => string): string {
  let out = ''
  let plainBuf = ''
  let i = 0
  const n = line.length

  const flushPlain = () => {
    if (plainBuf) {
      out += fn(plainBuf)
      plainBuf = ''
    }
  }

  while (i < n) {
    if (line[i] === '`') {
      let tickLen = 1
      while (i + tickLen < n && line[i + tickLen] === '`') {
        tickLen++
      }
      const closer = '`'.repeat(tickLen)
      const closeIdx = line.indexOf(closer, i + tickLen)
      if (closeIdx !== -1) {
        flushPlain()
        out += line.slice(i, closeIdx + tickLen)
        i = closeIdx + tickLen
        continue
      }
    }
    plainBuf += line[i]
    i++
  }

  flushPlain()
  return out
}

/**
 * GitLab Markdown 预处理（仅在 flavor="gitlab" 时调用，不影响其他文档）：
 * 1. 完整跳过围栏代码块（``` / ~~~）与行内代码，不改动任何代码示例；
 * 2. 剥离单行与跨行 HTML 注释（如 <!-- dingtalk-sync:... -->）；
 * 3. 为 <details> / </summary> / </details> 补齐 CommonMark 所需的块级空行，
 *    使折叠块内部紧贴的 GFM 任务清单、列表、表格等都能正常解析为 Markdown。
 */
export function preprocessGitLabMarkdown(raw: string): string {
  if (!raw) {
    return ''
  }

  const normalized = raw.replace(/\r\n?/g, '\n')
  const lines = normalized.split('\n')
  const outLines: string[] = []

  let fenceChar: '`' | '~' | null = null
  let fenceLen = 0
  const commentState: LineProcessState = { inHtmlComment: false }

  for (const line of lines) {
    if (fenceChar !== null) {
      outLines.push(line)
      const trimmed = line.trim()
      if (trimmed.length >= fenceLen && trimmed[0] === fenceChar) {
        let count = 0
        while (count < trimmed.length && trimmed[count] === fenceChar) {
          count++
        }
        if (count >= fenceLen && trimmed.slice(count).trim() === '') {
          fenceChar = null
          fenceLen = 0
        }
      }
      continue
    }

    // 仅在非 HTML 注释状态检测围栏代码开闭
    if (!commentState.inHtmlComment) {
      const fenceMatch = /^\s{0,3}(`{3,}|~{3,})/.exec(line)
      if (fenceMatch) {
        const marker = fenceMatch[1]
        const ch = marker[0] as '`' | '~'
        // CommonMark: 反引号围栏的 info string 不能包含反引号
        if (ch === '~' || !line.slice(fenceMatch[0].length).includes('`')) {
          fenceChar = ch
          fenceLen = marker.length
          outLines.push(line)
          continue
        }
      }
    }

    const hadCommentBefore = commentState.inHtmlComment
    const stripped = stripHtmlCommentsOutsideInlineCode(line, commentState)

    // 整行被 HTML 注释吃掉时，如果原本非空，输出空行以保留段落分隔；若仍在多行注释中且本行无剩余文本则跳过
    if (stripped.trim() === '') {
      if (line.trim() === '' || (!hadCommentBefore && !commentState.inHtmlComment)) {
        outLines.push('')
      }
      continue
    }

    const expanded = transformOutsideInlineCode(stripped, (seg) => {
      let s = seg
      // 拆开粘连的 </details><details>
      s = s.replace(/(<\/details>)\s*(<details\b[^>]*>)/gi, '$1\n\n$2')
      // 确保 <details> 之前有空行（由后续折叠步骤归一）
      s = s.replace(/(^|[^\n])(<details\b[^>]*>)/gi, '$1\n\n$2')
      // 确保 </summary> 之后有空行，以便内部 Markdown（如 - [ ] 任务列表）按标准块解析
      s = s.replace(/(<\/summary>)/gi, '$1\n\n')
      // 确保 </details> 前后有空行，避免吞并前一个列表或紧随的下一个块
      s = s.replace(/(<\/details>)/gi, '\n\n$1\n\n')
      return s
    })

    for (const part of expanded.split('\n')) {
      outLines.push(part)
    }
  }

  // 折叠连续 3 个及以上空行（仅在围栏代码块外部安全折叠）
  const collapsed: string[] = []
  let inFence: '`' | '~' | null = null
  let inFenceLen = 0
  let blankStreak = 0

  for (const line of outLines) {
    if (inFence !== null) {
      collapsed.push(line)
      const trimmed = line.trim()
      if (trimmed.length >= inFenceLen && trimmed[0] === inFence) {
        let count = 0
        while (count < trimmed.length && trimmed[count] === inFence) {
          count++
        }
        if (count >= inFenceLen && trimmed.slice(count).trim() === '') {
          inFence = null
          inFenceLen = 0
        }
      }
      blankStreak = 0
      continue
    }

    const fenceMatch = /^\s{0,3}(`{3,}|~{3,})/.exec(line)
    if (fenceMatch) {
      const marker = fenceMatch[1]
      const ch = marker[0] as '`' | '~'
      if (ch === '~' || !line.slice(fenceMatch[0].length).includes('`')) {
        inFence = ch
        inFenceLen = marker.length
        blankStreak = 0
        collapsed.push(line)
        continue
      }
    }

    if (line.trim() === '') {
      blankStreak++
      if (blankStreak <= 1) {
        collapsed.push('')
      }
    } else {
      blankStreak = 0
      collapsed.push(line)
    }
  }

  return collapsed.join('\n').trim()
}
