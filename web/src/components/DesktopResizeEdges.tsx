import type { CSSProperties } from 'react'
import type { DesktopMainWindowResizeAction } from '../lib/api'

interface DesktopResizeEdgesProps {
  /** 仅在 Windows/Linux 无框且非最大化桌面主窗启用；macOS 使用系统原生缩放边缘。 */
  enabled: boolean
  onStartResize: (action: DesktopMainWindowResizeAction) => void
}

const EDGE_THICKNESS = 5
const CORNER_SIZE = 12

const RESIZE_ZONES: Array<{
  action: DesktopMainWindowResizeAction
  cursor: CSSProperties['cursor']
  style: CSSProperties
}> = [
  // 四条边（避开四角 12px，避免与对角缩放争夺命中）
  {
    action: 'resize:n-resize',
    cursor: 'ns-resize',
    style: { top: 0, left: CORNER_SIZE, right: CORNER_SIZE, height: EDGE_THICKNESS },
  },
  {
    action: 'resize:s-resize',
    cursor: 'ns-resize',
    style: { bottom: 0, left: CORNER_SIZE, right: CORNER_SIZE, height: EDGE_THICKNESS },
  },
  {
    action: 'resize:w-resize',
    cursor: 'ew-resize',
    style: { left: 0, top: CORNER_SIZE, bottom: CORNER_SIZE, width: EDGE_THICKNESS },
  },
  {
    action: 'resize:e-resize',
    cursor: 'ew-resize',
    style: { right: 0, top: CORNER_SIZE, bottom: CORNER_SIZE, width: EDGE_THICKNESS },
  },
  // 四个角（12×12px 优先命中，支持对角拖拽调节窗口大小）
  {
    action: 'resize:nw-resize',
    cursor: 'nwse-resize',
    style: { top: 0, left: 0, width: CORNER_SIZE, height: CORNER_SIZE },
  },
  {
    action: 'resize:ne-resize',
    cursor: 'nesw-resize',
    style: { top: 0, right: 0, width: CORNER_SIZE, height: CORNER_SIZE },
  },
  {
    action: 'resize:sw-resize',
    cursor: 'nesw-resize',
    style: { bottom: 0, left: 0, width: CORNER_SIZE, height: CORNER_SIZE },
  },
  {
    action: 'resize:se-resize',
    cursor: 'nwse-resize',
    style: { bottom: 0, right: 0, width: CORNER_SIZE, height: CORNER_SIZE },
  },
]

/**
 * Windows/Linux 无框桌面主窗 8 方向原生缩放热区：
 * 鼠标移至四条边或四个角时自动切换标准双箭头缩放光标，左键按下经回环网关触发 Win32 原生边框缩放。
 */
export function DesktopResizeEdges({ enabled, onStartResize }: DesktopResizeEdgesProps) {
  if (!enabled) return null

  return (
    <>
      {RESIZE_ZONES.map((zone) => (
        <button
          key={zone.action}
          type="button"
          tabIndex={-1}
          aria-hidden="true"
          data-desktop-resize={zone.action}
          onPointerDown={(event) => {
            if (event.button !== 0) return
            event.preventDefault()
            event.stopPropagation()
            onStartResize(zone.action)
          }}
          style={{
            position: 'fixed',
            zIndex: 70,
            border: 0,
            padding: 0,
            margin: 0,
            background: 'transparent',
            outline: 'none',
            cursor: zone.cursor,
            touchAction: 'none',
            ...zone.style,
          }}
        />
      ))}
    </>
  )
}
