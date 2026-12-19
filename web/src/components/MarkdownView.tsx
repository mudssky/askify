import { useEffect, useId, useState, type ReactNode } from 'react'
import { Check, Code2, Copy, Eye } from 'lucide-react'
import ReactMarkdown from 'react-markdown'
import rehypeKatex from 'rehype-katex'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import 'katex/dist/katex.min.css'
import { copyToClipboard } from '../lib/clipboard'

interface MarkdownViewProps {
  content: string
  className?: string
}

function MermaidBlock({ code }: { code: string }) {
  const uniqueId = useId().replace(/[^a-zA-Z0-9_-]/g, '')
  const [svg, setSvg] = useState('')
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [showSource, setShowSource] = useState(false)
  const [copied, setCopied] = useState(false)
  const [themeKey, setThemeKey] = useState(
    () => (typeof document !== 'undefined' ? document.body.getAttribute('data-theme') : 'sheet') || 'sheet',
  )

  // 跟随工作台三套皮肤切换重新着色 Mermaid 图表
  useEffect(() => {
    if (typeof document === 'undefined') {
      return
    }
    const observer = new MutationObserver(() => {
      setThemeKey(document.body.getAttribute('data-theme') || 'sheet')
    })
    observer.observe(document.body, { attributes: true, attributeFilter: ['data-theme'] })
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    let cancelled = false
    setErrorMsg(null)
    import('mermaid')
      .then(async (mod) => {
        const mermaid = mod.default
        mermaid.initialize({
          startOnLoad: false,
          securityLevel: 'strict',
          theme: themeKey === 'darkroom' ? 'dark' : themeKey === 'sepia' ? 'neutral' : 'default',
        })
        const { svg: rendered } = await mermaid.render(`ab-mermaid-${uniqueId}-${Date.now()}`, code)
        if (!cancelled) {
          setSvg(rendered)
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setErrorMsg(err instanceof Error ? err.message : 'Mermaid 渲染失败')
        }
      })

    return () => {
      cancelled = true
    }
  }, [code, themeKey, uniqueId])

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
      ) : svg ? (
        <div
          className="flex justify-center overflow-x-auto p-4"
          dangerouslySetInnerHTML={{ __html: svg }}
        />
      ) : (
        <div className="p-4 text-center text-xs" style={{ color: 'var(--ab-muted)' }}>
          正在渲染 Mermaid 图表…
        </div>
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
 * 统一 Markdown 渲染器（GFM 表格/任务列表 + KaTeX 数学公式 + 懒加载 Mermaid 图表 + 代码复制），
 * 100% 离线打包，样式跟随 --ab-* 三套皮肤语义变量。
 */
export function MarkdownView({ content, className = '' }: MarkdownViewProps) {
  return (
    <div className={`ab-markdown ${className}`}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkMath]}
        rehypePlugins={[rehypeKatex]}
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
            if (child && typeof child === 'object' && 'props' in child) {
              const props = child.props as { className?: string; children?: ReactNode }
              const match = /language-([^\s]+)/.exec(props.className ?? '')
              if (match) {
                language = match[1].toLowerCase()
              }
              if (typeof props.children === 'string') {
                codeText = props.children.replace(/\n$/, '')
              } else if (Array.isArray(props.children)) {
                codeText = props.children.join('').replace(/\n$/, '')
              }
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
