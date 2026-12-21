import { useId } from 'react'

interface AskifyMarkProps {
  className?: string
  title?: string
}

/**
 * Askify 品牌徽标（A2 · 破框飞勾动感版，工作纸青蓝 #1b6c80 + 琥珀金）。
 * 使用组件级唯一 gradient ID，支持同页多实例渲染且无外部图片加载闪烁。
 */
export function AskifyMark({ className = 'h-6 w-6 shrink-0', title }: AskifyMarkProps) {
  const uid = useId().replace(/[^a-zA-Z0-9_-]/g, '')
  const bgId = `askify-mark-bg-${uid}`
  const hiId = `askify-mark-hi-${uid}`
  const goldId = `askify-mark-gold-${uid}`

  return (
    <svg
      viewBox="0 0 128 128"
      xmlns="http://www.w3.org/2000/svg"
      className={className}
      role={title ? 'img' : undefined}
      aria-label={title}
      aria-hidden={title ? undefined : true}
    >
      <defs>
        <linearGradient id={bgId} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#24839b" />
          <stop offset="55%" stopColor="#1b6c80" />
          <stop offset="100%" stopColor="#104452" />
        </linearGradient>
        <linearGradient id={hiId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="rgba(255,255,255,0.22)" />
          <stop offset="46%" stopColor="rgba(255,255,255,0)" />
        </linearGradient>
        <linearGradient id={goldId} x1="0" y1="1" x2="1" y2="0">
          <stop offset="0%" stopColor="#f59e0b" />
          <stop offset="100%" stopColor="#fde68a" />
        </linearGradient>
      </defs>
      <rect x="4" y="4" width="120" height="120" rx="28" fill={`url(#${bgId})`} />
      <rect
        x="4.75"
        y="4.75"
        width="118.5"
        height="118.5"
        rx="27.25"
        fill="none"
        stroke="rgba(255,255,255,0.22)"
        strokeWidth="1.5"
      />
      <rect x="4" y="4" width="120" height="120" rx="28" fill={`url(#${hiId})`} />
      <path
        d="M29 96 L54.5 31.5 C56.2 27.2 61.8 27.2 63.5 31.5 L87 96"
        fill="none"
        stroke="#ffffff"
        strokeWidth="13.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M44 74 L58 87.5 L100 45.5"
        fill="none"
        stroke={`url(#${goldId})`}
        strokeWidth="12"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}
