import { Check, Code2, Copy, Eye, Maximize2, RotateCcw, X, ZoomIn, ZoomOut } from 'lucide-react'
import { renderAsync } from 'pele/lazy'
import {
  isValidElement,
  type ReactNode,
  type PointerEvent as ReactPointerEvent,
  type WheelEvent as ReactWheelEvent,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import ReactMarkdown from 'react-markdown'
import rehypeHighlight from 'rehype-highlight'
import rehypeKatex from 'rehype-katex'
import rehypeRaw from 'rehype-raw'
import rehypeSanitize from 'rehype-sanitize'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import 'katex/dist/katex.min.css'
import { copyToClipboard } from '../lib/clipboard'
import {
  GITLAB_SANITIZE_SCHEMA,
  type MarkdownFlavor,
  preprocessGitLabMarkdown,
} from '../lib/markdown'

interface MarkdownViewProps {
  content: string
  className?: string
  flavor?: MarkdownFlavor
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

function clampScale(next: number): number {
  return Math.max(0.4, Math.min(4, Number(next.toFixed(2))))
}

function MermaidLightbox({
  svg,
  naturalWidth,
  naturalHeight,
  onClose,
}: {
  svg: string
  naturalWidth: number
  naturalHeight: number
  onClose: () => void
}) {
  const [scale, setScale] = useState(1.25)
  const [offset, setOffset] = useState({ x: 0, y: 0 })
  const [dragging, setDragging] = useState(false)
  const dragOriginRef = useRef({ x: 0, y: 0, ox: 0, oy: 0 })

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      } else if (e.key === '+' || e.key === '=') {
        e.preventDefault()
        setScale((s) => clampScale(s + 0.25))
      } else if (e.key === '-') {
        e.preventDefault()
        setScale((s) => clampScale(s - 0.25))
      } else if (e.key === '0') {
        e.preventDefault()
        setScale(1)
        setOffset({ x: 0, y: 0 })
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [onClose])

  const handleWheel = (e: ReactWheelEvent<HTMLDivElement>) => {
    e.preventDefault()
    const delta = e.deltaY < 0 ? 0.18 : -0.18
    setScale((s) => clampScale(s + delta))
  }

  const handlePointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) {
      return
    }
    setDragging(true)
    e.currentTarget.setPointerCapture(e.pointerId)
    dragOriginRef.current = {
      x: e.clientX,
      y: e.clientY,
      ox: offset.x,
      oy: offset.y,
    }
  }

  const handlePointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!dragging) {
      return
    }
    const { x, y, ox, oy } = dragOriginRef.current
    setOffset({
      x: ox + (e.clientX - x),
      y: oy + (e.clientY - y),
    })
  }

  const handlePointerUp = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!dragging) {
      return
    }
    setDragging(false)
    e.currentTarget.releasePointerCapture(e.pointerId)
  }

  const handleReset = () => {
    setScale(1)
    setOffset({ x: 0, y: 0 })
  }

  return (
    <div
      className="fixed inset-0 z-50 flex flex-col"
      style={{ background: 'rgba(10, 12, 16, 0.72)' }}
      onClick={onClose}
    >
      <div
        className="flex items-center justify-between gap-3 border-b px-4 py-2.5 text-xs"
        style={{
          background: 'var(--askify-surface)',
          borderColor: 'var(--askify-border)',
          color: 'var(--askify-text)',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-2.5">
          <span
            className="font-mono-tabular font-semibold"
            style={{ color: 'var(--askify-accent)' }}
          >
            Mermaid 大图查看（Pele）
          </span>
          {naturalWidth > 0 && naturalHeight > 0 && (
            <span
              className="font-mono-tabular hidden text-[0.79rem] sm:inline"
              style={{ color: 'var(--askify-muted)' }}
            >
              {Math.round(naturalWidth)} × {Math.round(naturalHeight)}
            </span>
          )}
          <span
            className="hidden text-[0.79rem] md:inline"
            style={{ color: 'var(--askify-muted)' }}
          >
            滚轮缩放 · 拖拽平移 · 双击重置 · Esc 关闭
          </span>
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => setScale((s) => clampScale(s - 0.25))}
            className="inline-flex h-7 w-7 items-center justify-center rounded border"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            title="缩小 (-)"
          >
            <ZoomOut className="h-3.5 w-3.5" />
          </button>
          <span className="font-mono-tabular min-w-[46px] text-center text-[0.82rem]">
            {Math.round(scale * 100)}%
          </span>
          <button
            type="button"
            onClick={() => setScale((s) => clampScale(s + 0.25))}
            className="inline-flex h-7 w-7 items-center justify-center rounded border"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            title="放大 (+)"
          >
            <ZoomIn className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={handleReset}
            className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.82rem]"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            title="重置视图 (0)"
          >
            <RotateCcw className="h-3 w-3" />
            <span>重置</span>
          </button>
          <button
            type="button"
            onClick={onClose}
            className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.82rem]"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            title="关闭 (Esc)"
          >
            <X className="h-3.5 w-3.5" />
            <span>关闭</span>
          </button>
        </div>
      </div>

      <div
        className="relative flex flex-1 items-center justify-center overflow-hidden select-none"
        style={{
          background: 'var(--askify-canvas-well)',
          cursor: dragging ? 'grabbing' : 'grab',
        }}
        onClick={(e) => e.stopPropagation()}
        onWheel={handleWheel}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerUp}
        onDoubleClick={handleReset}
      >
        <div
          className="askify-pele-canvas pele rounded-xl border p-6"
          style={{
            background: 'var(--askify-surface)',
            borderColor: 'var(--askify-border)',
            transform: `translate(${offset.x}px, ${offset.y}px) scale(${scale})`,
            transformOrigin: 'center center',
            transition: dragging ? 'none' : 'transform 120ms ease-out',
          }}
          dangerouslySetInnerHTML={{ __html: svg }}
        />
      </div>
    </div>
  )
}

function MermaidBlock({ code }: { code: string }) {
  const [svg, setSvg] = useState('')
  const [dims, setDims] = useState({ width: 0, height: 0 })
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [showSource, setShowSource] = useState(false)
  const [copied, setCopied] = useState(false)
  const [inlineScale, setInlineScale] = useState(1)
  const [lightboxOpen, setLightboxOpen] = useState(false)

  // 使用 Obsidian 官方 pele/lazy 按图表类型懒加载渲染 SVG；配色全部通过 --pele-* CSS 变量联动三套皮肤
  useEffect(() => {
    let cancelled = false
    setErrorMsg(null)
    const rootStyle =
      typeof window !== 'undefined' ? getComputedStyle(document.documentElement) : null
    const sansFont =
      rootStyle?.getPropertyValue('--askify-font-sans').trim() ||
      '"IBM Plex Sans", "PingFang SC", "Microsoft YaHei", system-ui, sans-serif'
    const monoFont =
      rootStyle?.getPropertyValue('--askify-font-mono').trim() ||
      '"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace'
    renderAsync(code, {
      responsive: false,
      fontFamily: sansFont,
      fontFamilyMono: monoFont,
      fontSize: 14,
      padding: 16,
    })
      .then((res) => {
        if (!cancelled) {
          setSvg(res.svg)
          setDims({ width: res.width, height: res.height })
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setErrorMsg(err instanceof Error ? err.message : 'Mermaid 图表解析失败')
        }
      })

    return () => {
      cancelled = true
    }
  }, [code])

  const scaledStyle = useMemo(() => {
    if (dims.width <= 0 || dims.height <= 0) {
      return undefined
    }
    return {
      width: `${Math.round(dims.width * inlineScale)}px`,
      minWidth: `${Math.round(dims.width * inlineScale)}px`,
    }
  }, [dims.width, dims.height, inlineScale])

  const handleCopy = async () => {
    const ok = await copyToClipboard(code, '已复制 Mermaid 源码')
    if (ok) {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    }
  }

  return (
    <>
      <div
        className="my-3 overflow-hidden rounded-lg border"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div
          className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-1.5 text-[0.79rem]"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <span
            className="font-mono-tabular uppercase tracking-wide"
            style={{ color: 'var(--askify-muted)' }}
          >
            mermaid · pele
          </span>

          <div className="flex items-center gap-1.5">
            {!showSource && !errorMsg && svg && (
              <>
                <button
                  type="button"
                  onClick={() => setInlineScale((s) => clampScale(s - 0.25))}
                  className="inline-flex h-5 w-5 items-center justify-center rounded transition-colors hover:opacity-80"
                  style={{ color: 'var(--askify-muted)' }}
                  title="缩小图表"
                >
                  <ZoomOut className="h-3 w-3" />
                </button>
                <button
                  type="button"
                  onClick={() => setInlineScale(1)}
                  className="font-mono-tabular rounded px-1 py-0.5 text-[0.75rem] transition-colors hover:opacity-80"
                  style={{ color: 'var(--askify-muted)' }}
                  title="点击重置 100%"
                >
                  {Math.round(inlineScale * 100)}%
                </button>
                <button
                  type="button"
                  onClick={() => setInlineScale((s) => clampScale(s + 0.25))}
                  className="inline-flex h-5 w-5 items-center justify-center rounded transition-colors hover:opacity-80"
                  style={{ color: 'var(--askify-muted)' }}
                  title="放大图表"
                >
                  <ZoomIn className="h-3 w-3" />
                </button>
                <button
                  type="button"
                  onClick={() => setLightboxOpen(true)}
                  className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-medium transition-colors hover:opacity-80"
                  style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
                  title="全屏灯箱放大（支持滚轮缩放与拖拽平移）"
                >
                  <Maximize2 className="h-3 w-3" />
                  <span>放大查看</span>
                </button>
              </>
            )}

            <button
              type="button"
              onClick={() => setShowSource((v) => !v)}
              className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors hover:opacity-80"
              style={{ color: 'var(--askify-muted)' }}
            >
              {showSource ? <Eye className="h-3 w-3" /> : <Code2 className="h-3 w-3" />}
              <span>{showSource ? '图表' : '源码'}</span>
            </button>
            <button
              type="button"
              onClick={() => void handleCopy()}
              className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors hover:opacity-80"
              style={{ color: copied ? 'var(--askify-positive)' : 'var(--askify-muted)' }}
            >
              {copied ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
              <span>{copied ? '已复制' : '复制'}</span>
            </button>
          </div>
        </div>

        {showSource || errorMsg ? (
          <div className="p-3">
            {errorMsg && (
              <p className="mb-2 text-xs" style={{ color: 'var(--askify-negative)' }}>
                图表语法解析异常：{errorMsg}
              </p>
            )}
            <pre className="!my-0 !border-0 !bg-transparent !p-0">
              <code>{code}</code>
            </pre>
          </div>
        ) : svg ? (
          <div className="overflow-auto p-4" style={{ background: 'var(--askify-surface)' }}>
            <div
              role="button"
              tabIndex={0}
              title="点击弹出全屏灯箱放大并拖拽平移"
              onClick={() => setLightboxOpen(true)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault()
                  setLightboxOpen(true)
                }
              }}
              className="askify-pele-canvas pele mx-auto cursor-zoom-in transition-[width] duration-150"
              style={scaledStyle}
              dangerouslySetInnerHTML={{ __html: svg }}
            />
          </div>
        ) : (
          <div className="p-4 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
            正在加载 Pele 图表引擎…
          </div>
        )}
      </div>

      {lightboxOpen && svg && (
        <MermaidLightbox
          svg={svg}
          naturalWidth={dims.width}
          naturalHeight={dims.height}
          onClose={() => setLightboxOpen(false)}
        />
      )}
    </>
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
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
    >
      <div
        className="flex items-center justify-between border-b px-3 py-1 text-[0.79rem]"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <span
          className="font-mono-tabular uppercase tracking-wide"
          style={{ color: 'var(--askify-muted)' }}
        >
          {language || 'code'}
        </span>
        <button
          type="button"
          onClick={() => void handleCopy()}
          className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors hover:opacity-80"
          style={{ color: copied ? 'var(--askify-positive)' : 'var(--askify-muted)' }}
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
 * 统一 Markdown 渲染器（GFM 表格/任务列表 + KaTeX 数学公式 + Obsidian pele 懒加载图表含缩放/全屏灯箱 + rehype-highlight 代码高亮），
 * 100% 离线打包，样式跟随 --askify-* 三套皮肤语义变量。
 * 仅当 flavor="gitlab" 时启用 GitLab 注释清理与安全 HTML 折叠块（<details>/<summary>）渲染，默认完全保持原管道不变。
 */
export function MarkdownView({ content, className = '', flavor = 'default' }: MarkdownViewProps) {
  const isGitLab = flavor === 'gitlab'
  const preparedContent = useMemo(
    () => (isGitLab ? preprocessGitLabMarkdown(content) : content),
    [content, isGitLab],
  )
  const rehypePlugins = useMemo(
    () =>
      isGitLab
        ? [
            rehypeRaw,
            [rehypeSanitize, GITLAB_SANITIZE_SCHEMA] as [
              typeof rehypeSanitize,
              typeof GITLAB_SANITIZE_SCHEMA,
            ],
            rehypeKatex,
            [rehypeHighlight, { ignoreMissing: true, plainText: ['mermaid'] }] as [
              typeof rehypeHighlight,
              { ignoreMissing: boolean; plainText: string[] },
            ],
          ]
        : [
            rehypeKatex,
            [rehypeHighlight, { ignoreMissing: true, plainText: ['mermaid'] }] as [
              typeof rehypeHighlight,
              { ignoreMissing: boolean; plainText: string[] },
            ],
          ],
    [isGitLab],
  )

  return (
    <div className={`askify-markdown ${className}`}>
      <ReactMarkdown
        remarkPlugins={[remarkGfm, remarkMath]}
        rehypePlugins={rehypePlugins}
        components={{
          a: ({ href, children }) => (
            <a href={href} target="_blank" rel="noreferrer">
              {children}
            </a>
          ),
          table: ({ children }) => (
            <div className="askify-md-table-wrap">
              <table>{children}</table>
            </div>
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
        {preparedContent}
      </ReactMarkdown>
    </div>
  )
}
