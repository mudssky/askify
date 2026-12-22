import { type CSSProperties, type ReactNode, useEffect } from 'react'
import { createPortal } from 'react-dom'
import { MOTION_EXIT_NORMAL_MS, useAnimatedPresence } from './useAnimatedPresence'

export interface ModalShellProps {
  open: boolean
  onClose: () => void
  children: ReactNode
  ariaLabel?: string
  ariaLabelledBy?: string
  zIndexClass?: string
  backdropClassName?: string
  backdropStyle?: CSSProperties
  panelClassName?: string
  panelStyle?: CSSProperties
  closeOnBackdrop?: boolean
  closeOnEscape?: boolean
  escapeCapture?: boolean
  portal?: boolean
}

/**
 * 统一模态框外壳原语：
 * - 语义化遮罩 `<button>` 位于面板下层（同级兄弟节点），天然免去 `stopPropagation` 与静态元素点击 a11y 告警；
 * - 内置 `useAnimatedPresence` 与 `data-motion-surface="modal-backdrop" / "modal-panel"` 统一进退场微动效。
 */
export function ModalShell({
  open,
  onClose,
  children,
  ariaLabel,
  ariaLabelledBy,
  zIndexClass = 'z-50',
  backdropClassName = 'flex items-center justify-center p-4',
  backdropStyle,
  panelClassName = '',
  panelStyle,
  closeOnBackdrop = true,
  closeOnEscape = true,
  escapeCapture = true,
  portal = false,
}: ModalShellProps) {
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

  const content = (
    <div
      data-motion-surface="modal-backdrop"
      data-motion-state={motionState}
      className={`fixed inset-0 ${zIndexClass} ${backdropClassName}`}
      style={{ background: 'rgba(10, 12, 16, 0.45)', ...backdropStyle }}
    >
      {closeOnBackdrop && (
        <button
          type="button"
          tabIndex={-1}
          aria-label={ariaLabel ?? 'Close dialog'}
          onClick={onClose}
          className="absolute inset-0 h-full w-full cursor-default border-0 bg-transparent p-0"
        />
      )}
      <div
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        data-motion-surface="modal-panel"
        data-motion-state={motionState}
        className={`relative z-10 ${panelClassName}`}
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
