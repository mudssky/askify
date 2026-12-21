import { lazy, Suspense } from 'react'
import type { MarkdownFlavor } from '../lib/markdown'

export interface MarkdownViewProps {
  content: string
  className?: string
  flavor?: MarkdownFlavor
}

const LazyMarkdownRenderer = lazy(() =>
  import('./MarkdownRenderer').then((mod) => ({ default: mod.MarkdownView })),
)

/**
 * 轻量懒加载外壳：将 react-markdown / rehype-highlight / KaTeX / Pele 图表引擎
 * 拆离主入口首包，仅在真正需要渲染 Markdown 时按需加载。
 */
export function MarkdownView({ content, className = '', flavor = 'default' }: MarkdownViewProps) {
  return (
    <Suspense
      fallback={
        <div
          className={`askify-markdown whitespace-pre-wrap text-xs ${className}`}
          style={{ color: 'var(--askify-muted)' }}
        >
          {content}
        </div>
      }
    >
      <LazyMarkdownRenderer content={content} className={className} flavor={flavor} />
    </Suspense>
  )
}
