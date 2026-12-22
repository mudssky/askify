import hljs from 'highlight.js/lib/core'
import bash from 'highlight.js/lib/languages/bash'
import c from 'highlight.js/lib/languages/c'
import cpp from 'highlight.js/lib/languages/cpp'
import css from 'highlight.js/lib/languages/css'
import diff from 'highlight.js/lib/languages/diff'
import go from 'highlight.js/lib/languages/go'
import ini from 'highlight.js/lib/languages/ini'
import java from 'highlight.js/lib/languages/java'
import javascript from 'highlight.js/lib/languages/javascript'
import json from 'highlight.js/lib/languages/json'
import markdown from 'highlight.js/lib/languages/markdown'
import python from 'highlight.js/lib/languages/python'
import rust from 'highlight.js/lib/languages/rust'
import sql from 'highlight.js/lib/languages/sql'
import typescript from 'highlight.js/lib/languages/typescript'
import xml from 'highlight.js/lib/languages/xml'
import yaml from 'highlight.js/lib/languages/yaml'
import { Check, Copy, WrapText } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { extractFileExtension } from '../../lib/artifacts'
import { copyToClipboard } from '../../lib/clipboard'

let registered = false
function ensureLanguagesRegistered() {
  if (registered) {
    return
  }
  registered = true
  hljs.registerLanguage('bash', bash)
  hljs.registerLanguage('sh', bash)
  hljs.registerLanguage('c', c)
  hljs.registerLanguage('cpp', cpp)
  hljs.registerLanguage('css', css)
  hljs.registerLanguage('diff', diff)
  hljs.registerLanguage('patch', diff)
  hljs.registerLanguage('go', go)
  hljs.registerLanguage('ini', ini)
  hljs.registerLanguage('toml', ini)
  hljs.registerLanguage('java', java)
  hljs.registerLanguage('javascript', javascript)
  hljs.registerLanguage('js', javascript)
  hljs.registerLanguage('json', json)
  hljs.registerLanguage('markdown', markdown)
  hljs.registerLanguage('python', python)
  hljs.registerLanguage('py', python)
  hljs.registerLanguage('rust', rust)
  hljs.registerLanguage('rs', rust)
  hljs.registerLanguage('sql', sql)
  hljs.registerLanguage('typescript', typescript)
  hljs.registerLanguage('ts', typescript)
  hljs.registerLanguage('xml', xml)
  hljs.registerLanguage('html', xml)
  hljs.registerLanguage('yaml', yaml)
  hljs.registerLanguage('yml', yaml)
}

export function inferHighlightLang(filename?: string, mime?: string): string | undefined {
  const ext = extractFileExtension(filename)
  switch (ext) {
    case '.go':
      return 'go'
    case '.ts':
    case '.tsx':
      return 'typescript'
    case '.js':
    case '.jsx':
    case '.mjs':
    case '.cjs':
      return 'javascript'
    case '.json':
      return 'json'
    case '.py':
      return 'python'
    case '.rs':
      return 'rust'
    case '.sh':
    case '.bash':
    case '.zsh':
      return 'bash'
    case '.yaml':
    case '.yml':
      return 'yaml'
    case '.toml':
    case '.ini':
      return 'ini'
    case '.css':
    case '.scss':
    case '.less':
      return 'css'
    case '.sql':
      return 'sql'
    case '.xml':
    case '.svg':
    case '.html':
    case '.htm':
      return 'xml'
    case '.diff':
    case '.patch':
      return 'diff'
    case '.java':
    case '.kt':
      return 'java'
    case '.c':
    case '.h':
      return 'c'
    case '.cc':
    case '.cpp':
    case '.hpp':
      return 'cpp'
    case '.md':
    case '.markdown':
      return 'markdown'
  }
  const lowerMime = (mime ?? '').toLowerCase()
  if (lowerMime.includes('json')) {
    return 'json'
  }
  if (lowerMime.includes('javascript')) {
    return 'javascript'
  }
  if (lowerMime.includes('css')) {
    return 'css'
  }
  if (lowerMime.includes('markdown')) {
    return 'markdown'
  }
  if (lowerMime.includes('html') || lowerMime.includes('xml') || lowerMime.includes('svg')) {
    return 'xml'
  }
  return undefined
}

interface CodeViewerProps {
  content: string
  filename?: string
  mime?: string
  compact?: boolean
  fillHeight?: boolean
}

/**
 * 懒加载代码语法高亮查看器：
 * - 仅加载 highlight.js 核心 + 常用研发语言，支持 .diff/.patch 高亮与 JSON 一键格式化美化；
 * - 仅在打开 code 产物时才异步加载本 chunk，零首屏开销。
 */
export function CodeViewer({
  content,
  filename,
  mime,
  compact = false,
  fillHeight = false,
}: CodeViewerProps) {
  const { t } = useTranslation()
  ensureLanguagesRegistered()

  const lang = useMemo(() => inferHighlightLang(filename, mime), [filename, mime])
  const isJson = lang === 'json'
  const [prettyJson, setPrettyJson] = useState(isJson)
  const [wrapLines, setWrapLines] = useState(false)
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    void content
    setPrettyJson(lang === 'json')
  }, [lang, content])

  const displayContent = useMemo(() => {
    if (!isJson || !prettyJson) {
      return content
    }
    try {
      return JSON.stringify(JSON.parse(content), null, 2)
    } catch {
      return content
    }
  }, [content, isJson, prettyJson])

  const lineCount = useMemo(
    () => (displayContent ? displayContent.split(/\r?\n/).length : 0),
    [displayContent],
  )

  const highlightedHTML = useMemo(() => {
    // 超大代码文件（> 250KB）跳过高亮以避免主线程卡顿
    if (displayContent.length > 250_000) {
      return null
    }
    try {
      if (lang && hljs.getLanguage(lang)) {
        return hljs.highlight(displayContent, { language: lang, ignoreIllegals: true }).value
      }
      return hljs.highlightAuto(displayContent).value
    } catch {
      return null
    }
  }, [displayContent, lang])

  const handleCopy = () => {
    void copyToClipboard(displayContent, t('viewers.code.copiedToast')).then((ok) => {
      if (!ok) {
        return
      }
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    })
  }

  return (
    <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
      <div
        className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-1.5 text-[0.75rem]"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div
          className="font-mono-tabular flex items-center gap-2"
          style={{ color: 'var(--askify-muted)' }}
        >
          <span>{lang ? lang.toUpperCase() : 'TEXT'}</span>
          <span>·</span>
          <span>{t('viewers.code.lines', { count: lineCount })}</span>
        </div>
        <div className="flex items-center gap-1.5">
          {isJson && (
            <button
              type="button"
              onClick={() => setPrettyJson((v) => !v)}
              className="rounded border px-2 py-0.5 text-[0.72rem] transition-colors"
              style={{
                borderColor: prettyJson ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: prettyJson ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                color: prettyJson ? 'var(--askify-accent)' : 'var(--askify-muted)',
              }}
            >
              {prettyJson ? t('viewers.code.jsonPretty') : t('viewers.code.jsonRaw')}
            </button>
          )}
          <button
            type="button"
            onClick={() => setWrapLines((v) => !v)}
            className="inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[0.72rem] transition-colors"
            style={{
              borderColor: wrapLines ? 'var(--askify-accent)' : 'var(--askify-border)',
              background: wrapLines ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
              color: wrapLines ? 'var(--askify-accent)' : 'var(--askify-muted)',
            }}
            title={t('viewers.code.toggleWrap')}
          >
            <WrapText className="h-3 w-3" />
            {t('viewers.code.wrap')}
          </button>
          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[0.72rem] transition-colors"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: copied ? 'var(--askify-positive)' : 'var(--askify-text)',
            }}
          >
            {copied ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
            {copied ? t('common.copied') : t('common.copy')}
          </button>
        </div>
      </div>

      <div
        className={`askify-code-hl overflow-auto p-3 ${
          fillHeight ? 'min-h-0 flex-1' : compact ? 'max-h-72' : 'max-h-[520px]'
        }`}
        style={{ background: 'var(--askify-raised)' }}
      >
        <pre
          className={`font-mono-tabular m-0 text-xs leading-relaxed ${
            wrapLines ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'
          }`}
          style={{ color: 'var(--askify-text)' }}
        >
          {highlightedHTML !== null ? (
            <code
              className="hljs"
              // highlight.js 对输入代码会执行 HTML 实体转义，此处仅包含 hljs <span> 标记
              dangerouslySetInnerHTML={{ __html: highlightedHTML }}
            />
          ) : (
            <code>{displayContent}</code>
          )}
        </pre>
      </div>
    </div>
  )
}
