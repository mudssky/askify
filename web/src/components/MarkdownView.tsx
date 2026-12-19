import { useState, type ReactNode } from 'react'
import { Check, Copy } from 'lucide-react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

interface MarkdownViewProps {
  content: string
  className?: string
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
    try {
      await navigator.clipboard.writeText(codeText)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    } catch {
      // ignore clipboard errors in insecure context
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
 * 统一 Markdown 渲染器（基于 react-markdown + remark-gfm），
 * 样式全部消费 --ab-* 语义变量，带代码块语言头与一键复制，天然适配三套皮肤。
 */
export function MarkdownView({ content, className = '' }: MarkdownViewProps) {
  return (
    <div className={`ab-markdown ${className}`}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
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
                language = match[1]
              }
              if (typeof props.children === 'string') {
                codeText = props.children.replace(/\n$/, '')
              } else if (Array.isArray(props.children)) {
                codeText = props.children.join('').replace(/\n$/, '')
              }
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
