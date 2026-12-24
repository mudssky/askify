import {
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  Code2,
  ExternalLink,
  Eye,
  GripHorizontal,
  Maximize2,
  Minimize2,
  Pin,
  PinOff,
  X,
} from 'lucide-react'
import {
  type CSSProperties,
  type ReactNode,
  type PointerEvent as ReactPointerEvent,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import {
  clampHudDragCoords,
  type FullscreenSwitchSlide,
  type HudDockPosition,
  isTopHudDock,
  loadFullscreenHudPrefs,
  saveFullscreenHudPrefs,
  snapHudDock,
  stepFullscreenIndex,
} from '../lib/fullscreenHud'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence } from './ui'

export interface FullscreenHudProps {
  title: string
  items?: FullscreenSwitchSlide[]
  activeIndex?: number
  onSelectIndex?: (index: number) => void
  /** 可选：全屏内直接勾选/采纳当前查看的方案 */
  onPickCurrent?: () => void
  currentPicked?: boolean
  /** 可选：全屏内切换「渲染 ↔ 源码」视图（零顶栏挤压） */
  showSource?: boolean
  onToggleSource?: () => void
  supportsNativeFullscreen?: boolean
  nativeFullscreen?: boolean
  onToggleNativeFullscreen?: () => void
  newTabUrl?: string
  /** 可选：嵌入胶囊内的自定义快捷操作（如公开无壳页的详情/切换外壳按钮） */
  extraActions?: ReactNode
  /** 当外部弹出层打开时保持展开，不自动收起 */
  keepExpanded?: boolean
  onClose?: () => void
  closeLabel?: string
  /** 是否监听全局 ←/→ 与 [ / ] 快捷键切换方案（默认开启） */
  enableKeyboardNav?: boolean
}

function getDockPositionStyle(dock: HudDockPosition, collapsed: boolean): CSSProperties {
  const edgeGap = collapsed ? 0 : 10
  const sideGap = 12
  switch (dock) {
    case 'top-center':
      return { top: edgeGap, left: '50%', transform: 'translateX(-50%)' }
    case 'top-left':
      return { top: edgeGap, left: sideGap }
    case 'top-right':
      return { top: edgeGap, right: sideGap }
    case 'bottom-center':
      return { bottom: edgeGap, left: '50%', transform: 'translateX(-50%)' }
    case 'bottom-left':
      return { bottom: edgeGap, left: sideGap }
    case 'bottom-right':
      return { bottom: edgeGap, right: sideGap }
  }
}

/**
 * 方案 C 全屏沉浸悬浮控制条（RustDesk 风格）：
 * 1. 默认停靠顶部居中（彻底让开网页右上角按钮重灾区）；
 * 2. 进入全屏短暂展示后自动收起为贴边半透明小拉条，鼠标悬停边缘或点击即刻滑出，支持图钉常驻；
 * 3. 支持拖拽任意移动并在松手后自动吸附到 6 个边缘停靠位（本地持久化），拖拽期间挂载透明遮罩防止 iframe 吞事件；
 * 4. 多方案场景内置「‹ 当前方案 1/N ▾ ›」快速切换器与快捷键（←/→ 或 [/]），保持沉浸不退全屏。
 */
export function FullscreenHud({
  title,
  items,
  activeIndex = 0,
  onSelectIndex,
  onPickCurrent,
  currentPicked = false,
  showSource = false,
  onToggleSource,
  supportsNativeFullscreen = false,
  nativeFullscreen = false,
  onToggleNativeFullscreen,
  newTabUrl,
  extraActions,
  keepExpanded = false,
  onClose,
  closeLabel,
  enableKeyboardNav = true,
}: FullscreenHudProps) {
  const { t } = useTranslation()
  const [prefs, setPrefs] = useState(() => loadFullscreenHudPrefs())
  const [expanded, setExpanded] = useState(true)
  const [menuOpen, setMenuOpen] = useState(false)
  const menuPresence = useAnimatedPresence(menuOpen && Boolean(items), MOTION_EXIT_FAST_MS)
  const [dragPos, setDragPos] = useState<{ x: number; y: number } | null>(null)

  const hudRef = useRef<HTMLDivElement | null>(null)
  const hoveringRef = useRef(false)
  const collapseTimerRef = useRef<number | null>(null)
  const dragMetaRef = useRef<{
    pointerId: number
    offsetX: number
    offsetY: number
    width: number
    height: number
  } | null>(null)

  const totalItems = items?.length ?? 0
  const hasSwitcher = totalItems > 1 && Boolean(onSelectIndex)
  const safeIndex = totalItems > 0 ? Math.min(Math.max(0, activeIndex), totalItems - 1) : 0
  const currentSlide = totalItems > 0 ? items?.[safeIndex] : undefined
  const displayTitle = currentSlide?.label || title
  const topDock = isTopHudDock(prefs.dock)

  const clearCollapseTimer = useCallback(() => {
    if (collapseTimerRef.current !== null) {
      window.clearTimeout(collapseTimerRef.current)
      collapseTimerRef.current = null
    }
  }, [])

  const scheduleCollapse = useCallback(
    (delayMs: number) => {
      clearCollapseTimer()
      if (prefs.pinned || menuOpen || keepExpanded || dragPos !== null) {
        return
      }
      collapseTimerRef.current = window.setTimeout(() => {
        if (!hoveringRef.current) {
          setExpanded(false)
        }
      }, delayMs)
    },
    [clearCollapseTimer, dragPos, keepExpanded, menuOpen, prefs.pinned],
  )

  // 刚进入全屏时短暂展开 1.6 秒提示操作位置，随后自动收起为贴边拉条
  useEffect(() => {
    if (prefs.pinned || keepExpanded) {
      setExpanded(true)
      clearCollapseTimer()
      return
    }
    setExpanded(true)
    scheduleCollapse(1600)
    return clearCollapseTimer
  }, [clearCollapseTimer, keepExpanded, prefs.pinned, scheduleCollapse])

  // 切换菜单或外部弹层关闭且未固定时恢复自动收起节奏
  useEffect(() => {
    if (
      !menuOpen &&
      !keepExpanded &&
      expanded &&
      !prefs.pinned &&
      !hoveringRef.current &&
      dragPos === null
    ) {
      scheduleCollapse(650)
    }
  }, [dragPos, expanded, keepExpanded, menuOpen, prefs.pinned, scheduleCollapse])

  const handleStep = useCallback(
    (delta: number) => {
      if (!hasSwitcher || !onSelectIndex) {
        return
      }
      onSelectIndex(stepFullscreenIndex(safeIndex, delta, totalItems))
    },
    [hasSwitcher, onSelectIndex, safeIndex, totalItems],
  )

  // 全局键盘支持：← / → 或 [ / ] 在全屏内直接切方案；Esc 先关下拉再退全屏
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) {
        return
      }
      const target = e.target as HTMLElement | null
      const inEditable = Boolean(
        target &&
          (target.tagName === 'INPUT' ||
            target.tagName === 'TEXTAREA' ||
            target.tagName === 'SELECT' ||
            target.isContentEditable),
      )
      if (e.key === 'Escape') {
        if (menuOpen) {
          e.preventDefault()
          e.stopPropagation()
          setMenuOpen(false)
          return
        }
        return
      }
      if (!enableKeyboardNav || !hasSwitcher || inEditable) {
        return
      }
      if (e.key === 'ArrowLeft' || e.key === '[') {
        e.preventDefault()
        e.stopPropagation()
        handleStep(-1)
      } else if (e.key === 'ArrowRight' || e.key === ']') {
        e.preventDefault()
        e.stopPropagation()
        handleStep(1)
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [enableKeyboardNav, handleStep, hasSwitcher, menuOpen])

  const togglePinned = () => {
    const nextPinned = !prefs.pinned
    const nextPrefs = { ...prefs, pinned: nextPinned }
    setPrefs(nextPrefs)
    saveFullscreenHudPrefs(nextPrefs)
    if (nextPinned) {
      clearCollapseTimer()
      setExpanded(true)
    }
  }

  const handleCollapseNow = () => {
    clearCollapseTimer()
    setMenuOpen(false)
    if (prefs.pinned) {
      const nextPrefs = { ...prefs, pinned: false }
      setPrefs(nextPrefs)
      saveFullscreenHudPrefs(nextPrefs)
    }
    hoveringRef.current = false
    setExpanded(false)
  }

  const handleDragStart = (e: ReactPointerEvent<HTMLButtonElement>) => {
    if (e.button !== 0) {
      return
    }
    const hudEl = hudRef.current
    if (!hudEl) {
      return
    }
    e.preventDefault()
    clearCollapseTimer()
    setMenuOpen(false)
    const rect = hudEl.getBoundingClientRect()
    dragMetaRef.current = {
      pointerId: e.pointerId,
      offsetX: e.clientX - rect.left,
      offsetY: e.clientY - rect.top,
      width: rect.width,
      height: rect.height,
    }
    e.currentTarget.setPointerCapture(e.pointerId)
    setDragPos({ x: rect.left, y: rect.top })
  }

  const handleDragMove = (e: ReactPointerEvent<HTMLButtonElement>) => {
    const meta = dragMetaRef.current
    if (!meta || meta.pointerId !== e.pointerId) {
      return
    }
    const clamped = clampHudDragCoords(
      e.clientX - meta.offsetX,
      e.clientY - meta.offsetY,
      meta.width,
      meta.height,
      window.innerWidth,
      window.innerHeight,
    )
    setDragPos(clamped)
  }

  const handleDragEnd = (e: ReactPointerEvent<HTMLButtonElement>) => {
    const meta = dragMetaRef.current
    if (!meta || meta.pointerId !== e.pointerId) {
      return
    }
    dragMetaRef.current = null
    const clamped = clampHudDragCoords(
      e.clientX - meta.offsetX,
      e.clientY - meta.offsetY,
      meta.width,
      meta.height,
      window.innerWidth,
      window.innerHeight,
    )
    const nextDock = snapHudDock(
      clamped.x + meta.width / 2,
      clamped.y + meta.height / 2,
      window.innerWidth,
      window.innerHeight,
    )
    setDragPos(null)
    const nextPrefs = { ...prefs, dock: nextDock }
    setPrefs(nextPrefs)
    saveFullscreenHudPrefs(nextPrefs)
  }

  const isCollapsed = !expanded && !prefs.pinned && dragPos === null

  const containerStyle: CSSProperties = dragPos
    ? {
        top: dragPos.y,
        left: dragPos.x,
      }
    : getDockPositionStyle(prefs.dock, isCollapsed)

  return (
    <>
      {/* 拖拽期间挂载透明事件遮罩，防止经过 iframe 上方时丢帧或误触发内部交互 */}
      {dragPos !== null && <div className="fixed inset-0 z-[59] cursor-grabbing" />}

      <div
        ref={hudRef}
        role="toolbar"
        aria-label={displayTitle}
        className="fixed z-[60] max-w-[calc(100vw-24px)]"
        style={containerStyle}
        onMouseEnter={() => {
          hoveringRef.current = true
          clearCollapseTimer()
          setExpanded(true)
        }}
        onMouseLeave={() => {
          hoveringRef.current = false
          scheduleCollapse(650)
        }}
      >
        {isCollapsed ? (
          <button
            type="button"
            onClick={() => {
              clearCollapseTimer()
              setExpanded(true)
            }}
            title={t('media.hudExpandTitle')}
            aria-label={t('media.hudExpandTitle')}
            className={`group inline-flex h-5 items-center gap-1.5 border px-3 text-[0.68rem] shadow-md backdrop-blur-md opacity-65 transition-all duration-150 hover:opacity-100 ${
              topDock ? 'rounded-b-full border-t-0' : 'rounded-t-full border-b-0'
            }`}
            style={{
              borderColor: 'var(--askify-border)',
              background: 'color-mix(in srgb, var(--askify-surface) 90%, transparent)',
              color: 'var(--askify-muted)',
            }}
          >
            <span
              className="h-1 w-6 rounded-full transition-colors group-hover:opacity-100"
              style={{ background: 'var(--askify-accent)', opacity: 0.7 }}
            />
            {hasSwitcher && (
              <span className="font-mono-tabular font-medium">
                {safeIndex + 1}/{totalItems}
              </span>
            )}
            {topDock ? <ChevronDown className="h-3 w-3" /> : <ChevronUp className="h-3 w-3" />}
          </button>
        ) : (
          <div
            className="relative inline-flex max-w-full flex-wrap items-center gap-1 rounded-full border px-2 py-1 text-xs shadow-lg backdrop-blur-md"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'color-mix(in srgb, var(--askify-surface) 92%, transparent)',
              color: 'var(--askify-text)',
            }}
          >
            {/* 拖拽停靠把手 */}
            <button
              type="button"
              onPointerDown={handleDragStart}
              onPointerMove={handleDragMove}
              onPointerUp={handleDragEnd}
              onPointerCancel={handleDragEnd}
              title={t('media.hudDragTitle')}
              aria-label={t('media.hudDragTitle')}
              className="inline-flex h-6 w-5 cursor-grab items-center justify-center rounded-full transition-opacity hover:opacity-100 active:cursor-grabbing"
              style={{ color: 'var(--askify-muted)', opacity: 0.75 }}
            >
              <GripHorizontal className="h-3.5 w-3.5" />
            </button>

            {/* 多方案 / 候选切换器（全屏内直接切换，不中断沉浸） */}
            {hasSwitcher ? (
              <div className="relative inline-flex items-center gap-0.5">
                <button
                  type="button"
                  onClick={() => handleStep(-1)}
                  title={t('media.hudPrevItem')}
                  aria-label={t('media.hudPrevItem')}
                  className="inline-flex h-6 w-6 items-center justify-center rounded-full transition-colors hover:opacity-85"
                  style={{ background: 'var(--askify-raised)', color: 'var(--askify-text)' }}
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  onClick={() => setMenuOpen((v) => !v)}
                  aria-expanded={menuOpen}
                  title={displayTitle}
                  className="inline-flex h-6 max-w-[230px] items-center gap-1.5 rounded-full border px-2.5 text-[0.74rem] font-medium transition-opacity hover:opacity-90"
                  style={{
                    borderColor: menuOpen ? 'var(--askify-accent)' : 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <span className="truncate">{displayTitle}</span>
                  <span
                    className="font-mono-tabular shrink-0 text-[0.7rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {safeIndex + 1}/{totalItems}
                  </span>
                  <ChevronDown
                    className="h-3 w-3 shrink-0"
                    style={{ color: 'var(--askify-muted)' }}
                  />
                </button>
                <button
                  type="button"
                  onClick={() => handleStep(1)}
                  title={t('media.hudNextItem')}
                  aria-label={t('media.hudNextItem')}
                  className="inline-flex h-6 w-6 items-center justify-center rounded-full transition-colors hover:opacity-85"
                  style={{ background: 'var(--askify-raised)', color: 'var(--askify-text)' }}
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </button>

                {menuPresence.mounted && items && (
                  <div
                    role="menu"
                    data-motion-surface="popover-panel"
                    data-motion-state={menuPresence.state}
                    data-popover-origin={topDock ? 'top-left' : 'bottom-left'}
                    className={`absolute left-0 z-[70] max-h-[55vh] w-72 max-w-[calc(100vw-32px)] overflow-y-auto rounded-xl border p-1.5 shadow-xl ${
                      topDock ? 'top-full mt-2' : 'bottom-full mb-2'
                    }`}
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                    }}
                  >
                    {items.map((slide, idx) => {
                      const active = idx === safeIndex
                      return (
                        <button
                          key={slide.id}
                          type="button"
                          role="menuitem"
                          onClick={() => {
                            onSelectIndex?.(idx)
                            setMenuOpen(false)
                          }}
                          className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors"
                          style={{
                            background: active ? 'var(--askify-accent-soft)' : 'transparent',
                            color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                            fontWeight: active ? 600 : 400,
                          }}
                        >
                          <span className="min-w-0 truncate">
                            <span
                              className="font-mono-tabular mr-1.5 text-[0.7rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {idx + 1}.
                            </span>
                            {slide.label}
                          </span>
                          <span className="inline-flex shrink-0 items-center gap-1">
                            {slide.badge && (
                              <span
                                className="text-[0.7rem]"
                                style={{ color: 'var(--askify-accent)' }}
                              >
                                {slide.badge}
                              </span>
                            )}
                            {slide.selected && (
                              <Check
                                className="h-3.5 w-3.5"
                                style={{ color: 'var(--askify-accent)' }}
                              />
                            )}
                          </span>
                        </button>
                      )
                    })}
                  </div>
                )}
              </div>
            ) : (
              <span
                className="hidden max-w-[200px] truncate px-1.5 text-[0.74rem] font-medium sm:inline"
                style={{ color: 'var(--askify-muted)' }}
                title={displayTitle}
              >
                {displayTitle}
              </span>
            )}

            {/* 可选：在全屏中直接选定当前方案 */}
            {onPickCurrent && (
              <button
                type="button"
                onClick={onPickCurrent}
                className="inline-flex h-6 items-center gap-1 rounded-full border px-2 text-[0.74rem] font-medium transition-opacity hover:opacity-90"
                style={{
                  borderColor: currentPicked ? 'var(--askify-accent)' : 'var(--askify-control)',
                  background: currentPicked ? 'var(--askify-accent)' : 'var(--askify-raised)',
                  color: currentPicked ? 'var(--askify-accent-fg)' : 'var(--askify-text)',
                }}
              >
                <Check className="h-3 w-3" />
                <span>{currentPicked ? t('media.hudPickedOption') : t('media.hudPickOption')}</span>
              </button>
            )}

            <span
              className="mx-0.5 hidden h-3.5 w-px sm:inline-block"
              style={{ background: 'var(--askify-border)' }}
            />

            {onToggleSource && (
              <button
                type="button"
                onClick={onToggleSource}
                title={showSource ? t('prototype.rendered') : t('prototype.source')}
                aria-label={showSource ? t('prototype.rendered') : t('prototype.source')}
                className="inline-flex h-6 items-center gap-1 rounded-full px-2 text-[0.74rem] font-medium transition-colors hover:opacity-85"
                style={{
                  background: showSource ? 'var(--askify-accent-soft)' : 'transparent',
                  color: showSource ? 'var(--askify-accent)' : 'var(--askify-text)',
                }}
              >
                {showSource ? <Eye className="h-3.5 w-3.5" /> : <Code2 className="h-3.5 w-3.5" />}
                <span>{showSource ? t('prototype.rendered') : t('prototype.source')}</span>
              </button>
            )}

            {extraActions}

            {supportsNativeFullscreen && onToggleNativeFullscreen && (
              <button
                type="button"
                onClick={onToggleNativeFullscreen}
                title={
                  nativeFullscreen
                    ? t('media.exitNativeFullscreen')
                    : t('media.enterNativeFullscreen')
                }
                aria-label={
                  nativeFullscreen
                    ? t('media.exitNativeFullscreen')
                    : t('media.enterNativeFullscreen')
                }
                className="inline-flex h-6 items-center gap-1 rounded-full px-2 text-[0.74rem] transition-colors hover:opacity-85"
                style={{
                  background: nativeFullscreen ? 'var(--askify-accent-soft)' : 'transparent',
                  color: nativeFullscreen ? 'var(--askify-accent)' : 'var(--askify-text)',
                }}
              >
                {nativeFullscreen ? (
                  <Minimize2 className="h-3.5 w-3.5" />
                ) : (
                  <Maximize2 className="h-3.5 w-3.5" />
                )}
                <span className="hidden lg:inline">
                  {nativeFullscreen
                    ? t('media.exitNativeFullscreen')
                    : t('media.enterNativeFullscreen')}
                </span>
              </button>
            )}

            {newTabUrl && (
              <a
                href={newTabUrl}
                target="_blank"
                rel="noopener noreferrer"
                title={t('prototype.openNewTab')}
                className="inline-flex h-6 items-center gap-1 rounded-full px-2 text-[0.74rem] transition-colors hover:opacity-85"
                style={{ color: 'var(--askify-accent)' }}
              >
                <ExternalLink className="h-3.5 w-3.5" />
                <span className="hidden lg:inline">{t('media.newTab')}</span>
              </a>
            )}

            {/* 图钉常驻 / 取消固定 */}
            <button
              type="button"
              onClick={togglePinned}
              title={prefs.pinned ? t('media.hudUnpinTitle') : t('media.hudPinTitle')}
              aria-label={prefs.pinned ? t('media.hudUnpinTitle') : t('media.hudPinTitle')}
              className="inline-flex h-6 w-6 items-center justify-center rounded-full transition-colors hover:opacity-85"
              style={{
                background: prefs.pinned ? 'var(--askify-accent-soft)' : 'transparent',
                color: prefs.pinned ? 'var(--askify-accent)' : 'var(--askify-muted)',
              }}
            >
              {prefs.pinned ? <PinOff className="h-3.5 w-3.5" /> : <Pin className="h-3.5 w-3.5" />}
            </button>

            {/* 一键立即收起 */}
            <button
              type="button"
              onClick={handleCollapseNow}
              title={t('media.hudCollapseTitle')}
              aria-label={t('media.hudCollapseTitle')}
              className="inline-flex h-6 w-6 items-center justify-center rounded-full transition-colors hover:opacity-85"
              style={{ color: 'var(--askify-muted)' }}
            >
              {topDock ? (
                <ChevronUp className="h-3.5 w-3.5" />
              ) : (
                <ChevronDown className="h-3.5 w-3.5" />
              )}
            </button>

            {/* 退出全屏（仅传入 onClose 时显示） */}
            {onClose && (
              <button
                type="button"
                onClick={onClose}
                title={closeLabel ?? t('media.exitFullscreenEsc')}
                aria-label={closeLabel ?? t('media.exitFullscreenEsc')}
                className="inline-flex h-6 items-center gap-1 rounded-full border px-2 text-[0.74rem] font-medium transition-opacity hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              >
                <X className="h-3.5 w-3.5" />
                <span>{closeLabel ?? t('media.exitFullscreenEsc')}</span>
              </button>
            )}
          </div>
        )}
      </div>
    </>
  )
}
