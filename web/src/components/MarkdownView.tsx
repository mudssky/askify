import { isValidElement, useMemo, useState, type ReactNode } from 'react'
import { renderMermaidSVG } from 'beautiful-mermaid'
import { Check, Code2, Copy, Eye } from 'lucide-react'
import ReactMarkdown from 'react-markdown'
import rehypeHighlight from 'rehype-highlight'
import rehypeKatex from 'rehype-katex'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import 'katex/dist/katex.min.css'
import { copyToClipboard } from '../lib/clipboard'

interface MarkdownViewProps {
  content: string
  className?: string
}

/**
 * 递归提取 React 子树中的纯文本，确保经 rehype-highlight 拆分 span 后的代码块依然能准确一键复制。
 */
function extractPlainText(node: ReactNode): string {
  if (typeof node === 'string' || typeof node === 'number') {
    return String(node)
  }
  if (Array.isArray(node)) {
    return node.map(extractPlainText).join('')
  }
  if (isValidElement<{ children?: ReactNode }>(node)) {
    return extractPlainText(node.props.children)
  }
  return ''
}

function MermaidBlock({ code }: { code: string }) {
  const [showSource, setShowSource] = useState(false)
  const [copied, setCopied] = useState(false)

  // 使用 beautiful-mermaid 同步渲染零 DOM 依赖 SVG，直接绑定 --ab-* CSS 变量实时跟随三套皮肤换色
  const { svg, errorMsg } = useMemo(() => {
    try {
      const rendered = renderMermaidSVG(code, {
        bg: 'var(--ab-surface)',
        fg: 'var(--ab-text)',
        accent: 'var(--ab-accent)',
        line: 'var(--ab-muted)',
        surface: 'var(--ab-raised)',
        border: 'var(--ab-control)',
        muted: 'var(--ab-muted)',
        transparent: true,
        font: 'IBM Plex Sans, PingFang SC, system-ui, sans-serif',
      })
      return { svg: rendered, errorMsg: null as string | null }
    } catch (err: unknown) {
      return {
        svg: '',
        errorMsg: err instanceof Error ? err.message : 'Mermaid 语法解析失败',
      }
    }
  }, [code])

  const handleCopy = async () => {
    const ok = await copyToClipboard(code, '已复制 Mermaid 源码')
    if (ok) {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    }
  }

  return (
    <div
      className="my-3 overflow-hidden rounded-lg border"
      style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
    >
      <div
        className="flex items-center justify-between border-b px-3 py-1 text-[11px]"
        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
      >
        <span className="font-mono-tabular uppercase tracking-wide" style={{ color: 'var(--ab-muted)' }}>
          mermaid
        </span>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setShowSource((v) => !v)}
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors hover:opacity-80"
            style={{ color: 'var(--ab-muted)' }}
          >
            {showSource ? <Eye className="h-3 w-3" /> : <Code2 className="h-3 w-3" />}
            <span>{showSource ? '图表' : '源码'}</span>
          </button>
          <button
            type="button"
            onClick={() => void handleCopy()}
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors hover:opacity-80"
            style={{ color: copied ? 'var(--ab-positive)' : 'var(--ab-muted)' }}
          >
            {copied ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
            <span>{copied ? '已复制' : '复制'}</span>
          </button>
        </div>
      </div>

      {showSource || errorMsg ? (
        <div className="p-3">
          {errorMsg && (
            <p className="mb-2 text-xs" style={{ color: 'var(--ab-negative)' }}>
              图表语法解析异常：{errorMsg}
            </p>
          )}
          <pre className="!my-0 !border-0 !bg-transparent !p-0">
            <code>{code}</code>
          </pre>
        </div>
      ) : (
        <div
          className="ab-mermaid-svg flex justify-center overflow-x-auto p-4"
          dangerouslySetInnerHTML={{ __html: svg }}
        />
      )}
    </div>
  )
}

function CodeBlock({
  language,
  codeText,
  children,
}: {
  language: string
  codeText: string
  children: ReactNode
}) {
  const [copied, setCopied] = useState(false)

  const handleCopy = async () => {
    const ok = await copyToClipboard(codeText, '已复制代码块到剪贴板')
    if (ok) {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    }
  }

  return (
    <div
      className="my-3 overflow-hidden rounded-lg border"
      style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
    >
      <div
        className="flex items-center justify-between border-b px-3 py-1 text-[11px]"
        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
      >
        <span className="font-mono-tabular uppercase tracking-wide" style={{ color: 'var(--ab-muted)' }}>
          {language || 'code'}
        </span>
        <button
          type="button"
          onClick={() => void handleCopy()}
          className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors hover:opacity-80"
          style={{ color: copied ? 'var(--ab-positive)' : 'var(--ab-muted)' }}
        >
          {copied ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
          <span>{copied ? '已复制' : '复制'}</span>
        </button>
      </div>
      <pre className="!my-0 !rounded-none !border-0 !bg-transparent">{children}</pre>
    </div>
  )
}

/**
 * 统一 Markdown 渲染器（GFM 表格/任务列表 + KaTeX 数学公式 + beautiful-mermaid 轻量图表 + rehype-highlight 语法高亮），
 * 100% 离线打包，样式跟随 --ab-* 三套皮肤语义变量。
 */
export function MarkdownView({ content, className = '' }: MarkdownViewProps) {
  return (
    <div className={`ab-markdown ${className}`}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkMath]}
        rehypePlugins={[
          rehypeKatex,
          [rehypeHighlight, { ignoreMissing: true, plainText: ['mermaid'] }],
        ]}
        components={{
          a: ({ href, children }) => (
            <a href={href} target="_blank" rel="noreferrer">
              {children}
            </a>
          ),
          pre: ({ children }) => {
            const child = Array.isArray(children) ? children[0] : children
            let language = ''
            let codeText = ''
            if (isValidElement<{ className?: string; children?: ReactNode }>(child)) {
              const match = /language-([^\s]+)/.exec(child.props.className ?? '')
              if (match) {
                language = match[1].toLowerCase()
              }
              codeText = extractPlainText(child.props.children).replace(/\n$/, '')
            }
            if (language === 'mermaid' && codeText.trim()) {
              return <MermaidBlock code={codeText} />
            }
            return (
              <CodeBlock language={language} codeText={codeText}>
                {children}
              </CodeBlock>
            )
          },
        }}
      >
        {content}
      </ReactMarkdown>
    </div>
  )
}
