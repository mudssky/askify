import { type CSSProperties, type ReactNode, type RefObject, useEffect, useRef } from 'react'

export interface PopoverShellProps {
  open: boolean
  onClose: () => void
  children: ReactNode
  anchorRef?: RefObject<HTMLElement | null>
  align?: 'left' | 'right'
  className?: string
  style?: CSSProperties
  closeOnEscape?: boolean
}

/**
 * 统一浮层/下拉菜单外壳原语：
 * - 自动处理外部点击与 Esc 收起；
 * - 暴露 `data-motion-surface="popover-panel"` 供全产品微动效体系统一挂载。
 */
export function PopoverShell({
  open,
  onClose,
  children,
  anchorRef,
  align = 'left',
  className = '',
  style,
  closeOnEscape = true,
}: PopoverShellProps) {
  const panelRef = useRef<HTMLDivElement>(null)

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

  if (!open) {
    return null
  }

  const alignClass = align === 'right' ? 'right-0' : 'left-0'

  return (
    <div
      ref={panelRef}
      data-motion-surface="popover-panel"
      data-popover-align={align}
      className={`absolute top-full z-40 mt-1 ${alignClass} ${className}`}
      style={style}
    >
      {children}
    </div>
  )
}
