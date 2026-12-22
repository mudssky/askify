import { type CSSProperties, type ReactNode, useEffect } from 'react'
import { createPortal } from 'react-dom'
import { MOTION_EXIT_NORMAL_MS, useAnimatedPresence } from './useAnimatedPresence'

export interface DrawerShellProps {
  open: boolean
  onClose: () => void
  children: ReactNode
  side?: 'right' | 'left'
  ariaLabel?: string
  ariaLabelledBy?: string
  zIndexClass?: string
  backdropStyle?: CSSProperties
  panelClassName?: string
  panelStyle?: CSSProperties
  closeOnBackdrop?: boolean
  closeOnEscape?: boolean
  escapeCapture?: boolean
  portal?: boolean
}

/**
 * 统一侧滑抽屉外壳原语：
 * - 语义化遮罩 `<button>` 位于面板下层，支持左/右出屉与 50vw ↔ 100vw 动态宽度平滑切换；
 * - 内置 `useAnimatedPresence` 与 `data-motion-surface="drawer-backdrop" / "drawer-panel"` 统一进退场微动效。
 */
export function DrawerShell({
  open,
  onClose,
  children,
  side = 'right',
  ariaLabel,
  ariaLabelledBy,
  zIndexClass = 'z-50',
  backdropStyle,
  panelClassName = '',
  panelStyle,
  closeOnBackdrop = true,
  closeOnEscape = true,
  escapeCapture = true,
  portal = false,
}: DrawerShellProps) {
  const { mounted, state: motionState } = useAnimatedPresence(open, MOTION_EXIT_NORMAL_MS)

  useEffect(() => {
    if (!open || !closeOnEscape) {
      return
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      }
    }
    window.addEventListener('keydown', onKeyDown, escapeCapture)
    return () => window.removeEventListener('keydown', onKeyDown, escapeCapture)
  }, [open, closeOnEscape, escapeCapture, onClose])

  if (!mounted) {
    return null
  }

  const alignClass = side === 'left' ? 'justify-start' : 'justify-end'

  const content = (
    <div
      data-motion-surface="drawer-backdrop"
      data-motion-state={motionState}
      className={`fixed inset-0 ${zIndexClass} flex ${alignClass}`}
      style={{ background: 'rgba(10, 12, 16, 0.38)', ...backdropStyle }}
    >
      {closeOnBackdrop && (
        <button
          type="button"
          tabIndex={-1}
          aria-label={ariaLabel ?? 'Close drawer'}
          onClick={onClose}
          className="absolute inset-0 h-full w-full cursor-default border-0 bg-transparent p-0"
        />
      )}
      <div
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        data-motion-surface="drawer-panel"
        data-motion-state={motionState}
        data-drawer-side={side}
        className={`relative z-10 flex h-full flex-col ${panelClassName}`}
        style={panelStyle}
      >
        {children}
      </div>
    </div>
  )

  if (portal && typeof document !== 'undefined') {
    return createPortal(content, document.body)
  }
  return content
}
