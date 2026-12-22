import { type CSSProperties, type ReactNode, type RefObject, useEffect, useRef } from 'react'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence } from './useAnimatedPresence'

export type PopoverOrigin = 'top-left' | 'top-right' | 'bottom-left' | 'bottom-right'

export interface PopoverShellProps {
  open: boolean
  onClose: () => void
  children: ReactNode
  anchorRef?: RefObject<HTMLElement | null>
  align?: 'left' | 'right'
  origin?: PopoverOrigin
  className?: string
  style?: CSSProperties
  closeOnEscape?: boolean
}

/**
 * 统一浮层/下拉菜单外壳原语：
 * - 自动处理外部点击与 Esc 收起；
 * - 内置 `useAnimatedPresence` 与 `data-motion-surface="popover-panel"` 统一锚点进退场微动效。
 */
export function PopoverShell({
  open,
  onClose,
  children,
  anchorRef,
  align = 'left',
  origin,
  className = '',
  style,
  closeOnEscape = true,
}: PopoverShellProps) {
  const panelRef = useRef<HTMLDivElement>(null)
  const { mounted, state: motionState } = useAnimatedPresence(open, MOTION_EXIT_FAST_MS)

  useEffect(() => {
    if (!open) {
      return
    }
    const onPointerDown = (e: MouseEvent) => {
      const target = e.target as Node | null
      if (!target) {
        return
      }
      if (panelRef.current?.contains(target)) {
        return
      }
      if (anchorRef?.current?.contains(target)) {
        return
      }
      onClose()
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (closeOnEscape && e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      }
    }
    document.addEventListener('mousedown', onPointerDown)
    window.addEventListener('keydown', onKeyDown, true)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      window.removeEventListener('keydown', onKeyDown, true)
    }
  }, [open, onClose, anchorRef, closeOnEscape])

  if (!mounted) {
    return null
  }

  const alignClass = align === 'right' ? 'right-0' : 'left-0'
  const resolvedOrigin: PopoverOrigin = origin ?? (align === 'right' ? 'top-right' : 'top-left')

  return (
    <div
      ref={panelRef}
      data-motion-surface="popover-panel"
      data-motion-state={motionState}
      data-popover-align={align}
      data-popover-origin={resolvedOrigin}
      className={`absolute top-full z-40 mt-1 ${alignClass} ${className}`}
      style={style}
    >
      {children}
    </div>
  )
}
