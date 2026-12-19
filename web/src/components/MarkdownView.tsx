import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

interface MarkdownViewProps {
  content: string
  className?: string
}

/**
 * 统一 Markdown 渲染器（基于 react-markdown + remark-gfm），
 * 样式全部消费 --ab-* 语义变量，天然适配 sheet / sepia / darkroom 三套皮肤。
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
        }}
      >
        {content}
      </ReactMarkdown>
    </div>
  )
}
