import type { NavRailState } from '../lib/types'

interface SidebarStateIconProps {
  state: NavRailState
  className?: string
}

/**
 * 方案 1C（微缩骨架 + 150ms 平滑伸缩 + rail 3 微点 / hidden 纯空框）：
 * 通过固定 16×16 圆角外框内左栏的宽度、柔和填充与极微图标点，直观映射三态侧栏。
 */
export function SidebarStateIcon({
  state,
  className = 'h-[15px] w-[15px]',
}: SidebarStateIconProps) {
  const fillWidth = state === 'hidden' ? 0 : state === 'rail' ? 3.2 : 5.4
  const fillOpacity = state === 'hidden' ? 0 : state === 'rail' ? 0.14 : 0.24
  const dividerX = state === 'hidden' ? 1.75 : state === 'rail' ? 5.15 : 7.35
  const dividerOpacity = state === 'hidden' ? 0 : 1
  const railDotsOpacity = state === 'rail' ? 0.85 : 0
  const expandedLinesOpacity = state === 'expanded' ? 0.65 : 0

  return (
    <svg
      viewBox="0 0 16 16"
      fill="none"
      className={`askify-sidebar-morph ${className}`}
      aria-hidden="true"
    >
      <rect
        className="askify-sidebar-morph-part"
        x="2.1"
        y="2.6"
        width={fillWidth}
        height="10.8"
        rx="1.4"
        fill="currentColor"
        opacity={fillOpacity}
      />
      <line
        className="askify-sidebar-morph-part"
        x1={dividerX}
        y1="2.4"
        x2={dividerX}
        y2="13.6"
        stroke="currentColor"
        strokeWidth="1.35"
        opacity={dividerOpacity}
      />
      <g className="askify-sidebar-morph-part" fill="currentColor" opacity={railDotsOpacity}>
        <circle cx="3.5" cy="5.7" r="0.65" />
        <circle cx="3.5" cy="8" r="0.65" />
        <circle cx="3.5" cy="10.3" r="0.65" />
      </g>
      <g
        className="askify-sidebar-morph-part"
        stroke="currentColor"
        strokeWidth="1.15"
        strokeLinecap="round"
        opacity={expandedLinesOpacity}
      >
        <line x1="3.3" y1="5.7" x2="5.7" y2="5.7" />
        <line x1="3.3" y1="8" x2="5.2" y2="8" />
        <line x1="3.3" y1="10.3" x2="5.5" y2="10.3" />
      </g>
      <rect
        x="1.75"
        y="2.25"
        width="12.5"
        height="11.5"
        rx="2.2"
        stroke="currentColor"
        strokeWidth="1.45"
      />
    </svg>
  )
}
