import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronRight,
  Copy,
  ExternalLink,
  Keyboard,
  Languages,
  ListFilter,
  MoreHorizontal,
  PanelLeft,
  PictureInPicture2,
  RefreshCw,
  RotateCw,
  Search,
  Settings,
  Sparkles,
  Trash2,
  Volume2,
  VolumeX,
  Wifi,
  WifiOff,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { DesktopMainWindowAction } from '../lib/api'
import type { AppLocale, DesktopStatus, NavRailState, RoutingMode } from '../lib/types'

export interface BreadcrumbSegment {
  label: string
  mono?: boolean
  onClick?: () => void
}

interface AppTopBarProps {
  navState: NavRailState
  onCycleNavState: () => void
  canGoBack: boolean
  canGoForward: boolean
  onGoBack: () => void
  onGoForward: () => void
  onRefresh: () => void
  refreshing?: boolean
  showQueueButton: boolean
  queueOpen: boolean
  pendingCount: number
  onToggleQueue: () => void
  breadcrumbs: BreadcrumbSegment[]
  publicWebUrl: string
  mappedToRemote: boolean
  copiedRecently: boolean
  onCopyWebLink: () => void
  onOpenInBrowser: () => void
  onOpenCommandPalette: () => void
  isDesktopShell: boolean
  desktopStatus: DesktopStatus | null
  windowMaximised: boolean
  onWindowAction: (action: DesktopMainWindowAction) => void
  onOpenPopup: () => void
  routingMode: RoutingMode
  savingMode: boolean
  onChangeRoutingMode: (next: RoutingMode) => void
  soundEnabled: boolean
  onToggleSound: () => void
  onOpenShortcuts: () => void
  sseConnected: boolean
  onReleaseMemory: () => void
  onCheckUpdate: () => void
  onOpenSettings: () => void
  locale: AppLocale
  onChangeLocale: (next: AppLocale) => void
}

function isInteractiveTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) {
    return false
  }
  return Boolean(target.closest('button, a, input, select, textarea, [data-no-drag="true"]'))
}

export function AppTopBar({
  navState,
  onCycleNavState,
  canGoBack,
  canGoForward,
  onGoBack,
  onGoForward,
  onRefresh,
  refreshing = false,
  showQueueButton,
  queueOpen,
  pendingCount,
  onToggleQueue,
  breadcrumbs,
  publicWebUrl,
  mappedToRemote,
  copiedRecently,
  onCopyWebLink,
  onOpenInBrowser,
  onOpenCommandPalette,
  isDesktopShell,
  desktopStatus,
  windowMaximised,
  onWindowAction,
  onOpenPopup,
  routingMode,
  savingMode,
  onChangeRoutingMode,
  soundEnabled,
  onToggleSound,
  onOpenShortcuts,
  sseConnected,
  onReleaseMemory,
  onCheckUpdate,
  onOpenSettings,
  locale,
  onChangeLocale,
}: AppTopBarProps) {
  const [menuOpen, setMenuOpen] = useState(false)
  const menuRef = useRef<HTMLDivElement>(null)

  const framelessDesktop = isDesktopShell && Boolean(desktopStatus?.frameless_main)
  const isMacFrameless = framelessDesktop && desktopStatus?.platform === 'darwin'
  const showWinCaptionButtons = framelessDesktop && desktopStatus?.platform !== 'darwin'

  useEffect(() => {
    if (!menuOpen) {
      return
    }
    const handleOutside = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenuOpen(false)
      }
    }
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setMenuOpen(false)
      }
    }
    window.addEventListener('mousedown', handleOutside)
    window.addEventListener('keydown', handleKey)
    return () => {
      window.removeEventListener('mousedown', handleOutside)
      window.removeEventListener('keydown', handleKey)
    }
  }, [menuOpen])

  const handleHeaderMouseDown = (e: React.MouseEvent<HTMLElement>) => {
    if (!framelessDesktop || e.button !== 0 || e.detail > 1) {
      return
    }
    if (isInteractiveTarget(e.target)) {
      return
    }
    onWindowAction('drag')
  }

  const handleHeaderDoubleClick = (e: React.MouseEvent<HTMLElement>) => {
    if (!framelessDesktop) {
      return
    }
    if (isInteractiveTarget(e.target)) {
      return
    }
    onWindowAction('toggle_maximise')
  }

  const iconBtnStyle = {
    borderColor: 'var(--askify-border)',
    background: 'var(--askify-surface)',
    color: 'var(--askify-muted)',
  }

  return (
    <header
      onMouseDown={handleHeaderMouseDown}
      onDoubleClick={handleHeaderDoubleClick}
      className={`relative z-30 flex h-[40px] shrink-0 select-none items-center justify-between gap-2 ${
        isMacFrameless ? 'pl-[76px] pr-2.5' : showWinCaptionButtons ? 'pl-2.5 pr-0' : 'px-2.5'
      }`}
      style={{ background: 'var(--askify-ground)' }}
    >
      {/* 左侧集群：Brand + 侧栏切换 + 通用历史后退/前进 + 刷新 + 队列 */}
      <div className="flex min-w-0 shrink-0 items-center gap-1.5">
        <div className="mr-0.5 flex items-center gap-1.5 pr-0.5">
          <div
            className="font-mono-tabular flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-[0.76rem] font-semibold"
            style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
          >
            ab
          </div>
          {navState === 'expanded' && !isMacFrameless && (
            <span
              className="hidden text-[0.88rem] font-semibold tracking-tight md:inline"
              style={{ color: 'var(--askify-text)' }}
            >
              askify
            </span>
          )}
        </div>

        <button
          type="button"
          onClick={onCycleNavState}
          title="切换侧栏（图标轨 ↔ 完整展开 ↔ 隐藏）"
          aria-label="切换侧栏"
          className="inline-flex h-[26px] items-center gap-1 rounded-md border px-1.5 text-xs transition-colors hover:opacity-90"
          style={iconBtnStyle}
        >
          <PanelLeft className="h-3.5 w-3.5" />
          {navState === 'hidden' && <span className="hidden sm:inline">侧栏</span>}
        </button>

        {/* 通用后退 / 前进导航组 */}
        <div
          className="inline-flex h-[26px] items-center overflow-hidden rounded-md border"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          <button
            type="button"
            disabled={!canGoBack}
            onClick={onGoBack}
            title="后退（Alt+← 或鼠标侧键）"
            aria-label="后退"
            className="inline-flex h-full w-[26px] items-center justify-center transition-colors hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-35"
            style={{ color: canGoBack ? 'var(--askify-text)' : 'var(--askify-muted)' }}
          >
            <ArrowLeft className="h-3.5 w-3.5" />
          </button>
          <span
            className="h-3.5 w-px shrink-0"
            style={{ background: 'var(--askify-border)' }}
            aria-hidden="true"
          />
          <button
            type="button"
            disabled={!canGoForward}
            onClick={onGoForward}
            title="前进（Alt+→ 或鼠标侧键）"
            aria-label="前进"
            className="inline-flex h-full w-[26px] items-center justify-center transition-colors hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-35"
            style={{ color: canGoForward ? 'var(--askify-text)' : 'var(--askify-muted)' }}
          >
            <ArrowRight className="h-3.5 w-3.5" />
          </button>
        </div>

        <button
          type="button"
          onClick={onRefresh}
          title="刷新当前视图数据"
          aria-label="刷新当前视图数据"
          className="inline-flex h-[26px] w-[26px] items-center justify-center rounded-md border transition-colors hover:opacity-90"
          style={iconBtnStyle}
        >
          <RotateCw className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} />
        </button>

        {showQueueButton && (
          <button
            type="button"
            onClick={onToggleQueue}
            title="展开 / 收起推送队列（快捷键 Q）"
            className="inline-flex h-[26px] items-center gap-1.5 rounded-md border px-2 text-xs transition-colors"
            style={{
              borderColor: queueOpen ? 'transparent' : 'var(--askify-border)',
              background: queueOpen ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
              color: queueOpen ? 'var(--askify-accent)' : 'var(--askify-text)',
              fontWeight: queueOpen ? 600 : 500,
            }}
          >
            <ListFilter className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">队列</span>
            <span
              className="font-mono-tabular rounded-full px-1.5 py-0 text-[0.74rem]"
              style={{
                background: pendingCount > 0 ? 'var(--askify-accent)' : 'var(--askify-raised)',
                color: pendingCount > 0 ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
              }}
            >
              {pendingCount}
            </span>
          </button>
        )}
      </div>

      {/* 中间集群：上下文面包屑胶囊 + 一键复制 Web 链接 + 浏览器打开 + Ctrl+K 跳转 */}
      <div className="flex min-w-0 flex-1 items-center justify-center gap-1.5 overflow-hidden px-1">
        <div
          data-no-drag="true"
          className="flex h-[26px] min-w-0 max-w-[540px] items-center gap-1 rounded-md border px-2 text-[0.79rem]"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-muted)',
          }}
        >
          <nav aria-label="当前位置" className="flex min-w-0 items-center gap-1 overflow-hidden">
            {breadcrumbs.map((seg, idx) => {
              const isLast = idx === breadcrumbs.length - 1
              return (
                <span key={`${seg.label}-${idx}`} className="flex min-w-0 items-center gap-1">
                  {idx > 0 && <ChevronRight className="h-3 w-3 shrink-0 opacity-45" />}
                  {seg.onClick && !isLast ? (
                    <button
                      type="button"
                      onClick={seg.onClick}
                      className={`truncate rounded px-1 py-0.5 transition-colors hover:underline ${
                        seg.mono ? 'font-mono-tabular' : ''
                      }`}
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {seg.label}
                    </button>
                  ) : (
                    <span
                      className={`truncate ${seg.mono ? 'font-mono-tabular' : ''}`}
                      style={{
                        color: isLast ? 'var(--askify-text)' : 'var(--askify-muted)',
                        fontWeight: isLast ? 600 : 400,
                      }}
                      title={seg.label}
                    >
                      {seg.label}
                    </span>
                  )}
                </span>
              )
            })}
          </nav>

          <span
            className="mx-0.5 h-3.5 w-px shrink-0"
            style={{ background: 'var(--askify-border)' }}
            aria-hidden="true"
          />

          <button
            type="button"
            onClick={onCopyWebLink}
            title={
              mappedToRemote
                ? `复制可分享 Web 链接（已自动映射远端地址，Ctrl+L）：${publicWebUrl}`
                : `复制当前页面 Web 链接（Ctrl+L）：${publicWebUrl}`
            }
            aria-label="复制当前页面 Web 链接"
            className="inline-flex h-5 shrink-0 items-center gap-1 rounded px-1.5 text-[0.74rem] transition-colors hover:opacity-90"
            style={{
              background: copiedRecently ? 'var(--askify-positive-bg)' : 'transparent',
              color: copiedRecently ? 'var(--askify-positive)' : 'var(--askify-muted)',
            }}
          >
            {copiedRecently ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
            <span className="hidden xl:inline">{copiedRecently ? '已复制' : '复制链接'}</span>
          </button>

          {isDesktopShell && (
            <button
              type="button"
              onClick={onOpenInBrowser}
              title={`在系统默认浏览器中打开：${publicWebUrl}`}
              aria-label="在默认浏览器中打开"
              className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded transition-colors hover:opacity-90"
              style={{ color: 'var(--askify-muted)' }}
            >
              <ExternalLink className="h-3 w-3" />
            </button>
          )}
        </div>

        <button
          type="button"
          onClick={onOpenCommandPalette}
          title="快捷跳转与命令面板（Ctrl+K）"
          aria-label="快捷跳转与命令面板"
          className="hidden h-[26px] shrink-0 items-center gap-1.5 rounded-md border px-2 text-[0.76rem] transition-colors hover:opacity-90 md:inline-flex"
          style={iconBtnStyle}
        >
          <Search className="h-3 w-3" />
          <span className="hidden lg:inline">跳转</span>
          <kbd className="font-mono-tabular text-[0.7rem] opacity-75">Ctrl+K</kbd>
        </button>
      </div>

      {/* 右侧集群：弹窗处理 + 决策路由 + 静音 + ? + SSE 状态 + 更多菜单 + 原生矢量窗口按钮 */}
      <div className="flex h-full shrink-0 items-center gap-1.5">
        {isDesktopShell && pendingCount > 0 && (
          <button
            type="button"
            onClick={onOpenPopup}
            title="将当前待审项（优先提问）直接以桌面居中置顶弹窗打开"
            className="inline-flex h-[26px] items-center gap-1 rounded-md border px-2 text-[0.78rem] font-medium transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-accent)',
              background: 'var(--askify-accent-soft)',
              color: 'var(--askify-accent)',
            }}
          >
            <PictureInPicture2 className="h-3.5 w-3.5" />
            <span className="hidden lg:inline">弹窗 ({pendingCount})</span>
          </button>
        )}

        <div
          className="hidden h-[26px] items-center rounded-md border p-0.5 text-[0.78rem] sm:inline-flex"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          title="切换决策路由模式"
        >
          {(
            [
              ['manual', '人工'],
              ['auto', '自动'],
              ['supervisor', '托管'],
            ] as const
          ).map(([mKey, label]) => {
            const active = routingMode === mKey
            return (
              <button
                key={mKey}
                type="button"
                disabled={savingMode}
                onClick={() => onChangeRoutingMode(mKey)}
                className="rounded px-1.5 py-0.5 leading-none transition-colors"
                style={{
                  background: active ? 'var(--askify-accent-soft)' : 'transparent',
                  color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                  fontWeight: active ? 600 : 400,
                }}
              >
                {label}
              </button>
            )
          })}
        </div>

        <button
          type="button"
          onClick={onToggleSound}
          title={soundEnabled ? '提示音效已开启（点击静音）' : '提示音效已静音（点击开启）'}
          aria-label={soundEnabled ? '静音提示音效' : '开启提示音效'}
          className="inline-flex h-[26px] w-[26px] items-center justify-center rounded-md border transition-colors"
          style={{
            borderColor: 'var(--askify-border)',
            background: soundEnabled ? 'var(--askify-surface)' : 'var(--askify-raised)',
            color: soundEnabled ? 'var(--askify-accent)' : 'var(--askify-muted)',
          }}
        >
          {soundEnabled ? <Volume2 className="h-3.5 w-3.5" /> : <VolumeX className="h-3.5 w-3.5" />}
        </button>

        <button
          type="button"
          onClick={onOpenShortcuts}
          title="快捷键速查（按 ? 键）"
          aria-label="快捷键速查"
          className="inline-flex h-[26px] items-center gap-1 rounded-md border px-1.5 text-[0.76rem] transition-colors"
          style={iconBtnStyle}
        >
          <Keyboard className="h-3.5 w-3.5" />
          <kbd className="font-mono-tabular hidden sm:inline">?</kbd>
        </button>

        <button
          type="button"
          onClick={() => onChangeLocale(locale === 'zh-CN' ? 'en' : 'zh-CN')}
          title={locale === 'zh-CN' ? 'Switch to English' : '切换为简体中文'}
          aria-label={locale === 'zh-CN' ? 'Switch to English' : '切换为简体中文'}
          className="inline-flex h-[26px] items-center gap-1 rounded-md border px-1.5 text-[0.75rem] font-medium transition-colors"
          style={iconBtnStyle}
        >
          <Languages className="h-3.5 w-3.5" />
          <span className="font-mono-tabular hidden sm:inline">
            {locale === 'zh-CN' ? '中' : 'EN'}
          </span>
        </button>

        <span
          className="font-mono-tabular inline-flex h-[26px] items-center gap-1 rounded-md border px-1.5 text-[0.75rem]"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: sseConnected ? 'var(--askify-positive)' : 'var(--askify-muted)',
          }}
          title={sseConnected ? 'SSE 实时通道已连接' : 'SSE 连接断开，正在重连'}
        >
          {sseConnected ? <Wifi className="h-3 w-3" /> : <WifiOff className="h-3 w-3" />}
          <span className="hidden xl:inline">{sseConnected ? '实时' : '重连'}</span>
        </span>

        {/* 更多 / 桌面应用菜单 */}
        <div ref={menuRef} className="relative" data-no-drag="true">
          <button
            type="button"
            onClick={() => setMenuOpen((v) => !v)}
            title="应用与页面操作菜单"
            aria-label="应用与页面操作菜单"
            aria-expanded={menuOpen}
            className="inline-flex h-[26px] w-[26px] items-center justify-center rounded-md border transition-colors hover:opacity-90"
            style={{
              borderColor: menuOpen ? 'var(--askify-accent)' : 'var(--askify-border)',
              background: menuOpen ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
              color: menuOpen ? 'var(--askify-accent)' : 'var(--askify-muted)',
            }}
          >
            <MoreHorizontal className="h-3.5 w-3.5" />
          </button>

          {menuOpen && (
            <div
              className="absolute right-0 top-[32px] z-50 w-[232px] rounded-xl border p-1.5 shadow-xl"
              style={{
                background: 'var(--askify-surface)',
                borderColor: 'var(--askify-border)',
              }}
            >
              <button
                type="button"
                onClick={() => {
                  setMenuOpen(false)
                  onCopyWebLink()
                }}
                className="flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                style={{ color: 'var(--askify-text)' }}
              >
                <span className="flex items-center gap-2">
                  <Copy className="h-3.5 w-3.5 opacity-70" />
                  复制当前 Web 链接
                </span>
                <kbd className="font-mono-tabular text-[0.7rem] opacity-55">Ctrl+L</kbd>
              </button>

              {isDesktopShell && (
                <button
                  type="button"
                  onClick={() => {
                    setMenuOpen(false)
                    onOpenInBrowser()
                  }}
                  className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                  style={{ color: 'var(--askify-text)' }}
                >
                  <ExternalLink className="h-3.5 w-3.5 opacity-70" />
                  在默认浏览器中打开
                </button>
              )}

              <button
                type="button"
                onClick={() => {
                  setMenuOpen(false)
                  onOpenCommandPalette()
                }}
                className="flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                style={{ color: 'var(--askify-text)' }}
              >
                <span className="flex items-center gap-2">
                  <Search className="h-3.5 w-3.5 opacity-70" />
                  快捷跳转与命令
                </span>
                <kbd className="font-mono-tabular text-[0.7rem] opacity-55">Ctrl+K</kbd>
              </button>

              <div className="my-1 h-px" style={{ background: 'var(--askify-border)' }} />

              <button
                type="button"
                onClick={() => {
                  setMenuOpen(false)
                  if (isDesktopShell && framelessDesktop) {
                    onWindowAction('reload')
                  } else {
                    window.location.reload()
                  }
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                style={{ color: 'var(--askify-text)' }}
              >
                <RefreshCw className="h-3.5 w-3.5 opacity-70" />
                重新加载界面
              </button>

              {isDesktopShell && (
                <>
                  <button
                    type="button"
                    onClick={() => {
                      setMenuOpen(false)
                      onWindowAction('rebuild')
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                    style={{ color: 'var(--askify-text)' }}
                  >
                    <RotateCw className="h-3.5 w-3.5 opacity-70" />
                    强制重建主窗口
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setMenuOpen(false)
                      onReleaseMemory()
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                    style={{ color: 'var(--askify-text)' }}
                  >
                    <Trash2 className="h-3.5 w-3.5 opacity-70" />
                    释放后台闲置内存
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setMenuOpen(false)
                      onCheckUpdate()
                    }}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                    style={{ color: 'var(--askify-text)' }}
                  >
                    <Sparkles className="h-3.5 w-3.5 opacity-70" />
                    检查桌面端更新
                  </button>
                </>
              )}

              <div className="my-1 h-px" style={{ background: 'var(--askify-border)' }} />

              <button
                type="button"
                onClick={() => {
                  setMenuOpen(false)
                  onOpenSettings()
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                style={{ color: 'var(--askify-text)' }}
              >
                <Settings className="h-3.5 w-3.5 opacity-70" />
                路由与桌面端设置
              </button>
            </div>
          )}
        </div>

        {/* Windows / Linux 无边框主窗矢量 SVG 窗口控制按钮（1px 像素对齐，绝不用 Unicode 符号） */}
        {showWinCaptionButtons && (
          <div
            data-no-drag="true"
            className="ml-1 inline-flex h-full items-stretch border-l"
            style={{ borderColor: 'var(--askify-border)' }}
          >
            <button
              type="button"
              onClick={() => onWindowAction('minimise')}
              title="最小化"
              aria-label="最小化"
              className="inline-flex h-full w-[42px] items-center justify-center transition-colors hover:bg-black/[0.06] dark:hover:bg-white/[0.08]"
              style={{ color: 'var(--askify-muted)' }}
            >
              <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
                <path
                  d="M1 5.5H9"
                  stroke="currentColor"
                  strokeWidth="1"
                  shapeRendering="crispEdges"
                />
              </svg>
            </button>
            <button
              type="button"
              onClick={() => onWindowAction('toggle_maximise')}
              title={windowMaximised ? '还原窗口' : '最大化'}
              aria-label={windowMaximised ? '还原窗口' : '最大化'}
              className="inline-flex h-full w-[42px] items-center justify-center transition-colors hover:bg-black/[0.06] dark:hover:bg-white/[0.08]"
              style={{ color: 'var(--askify-muted)' }}
            >
              {windowMaximised ? (
                <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
                  <path
                    d="M3 1.5H8.5V7M1.5 3.5H7V8.5H1.5V3.5Z"
                    stroke="currentColor"
                    strokeWidth="1"
                    shapeRendering="crispEdges"
                  />
                </svg>
              ) : (
                <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
                  <rect
                    x="1.5"
                    y="1.5"
                    width="7"
                    height="7"
                    stroke="currentColor"
                    strokeWidth="1"
                    shapeRendering="crispEdges"
                  />
                </svg>
              )}
            </button>
            <button
              type="button"
              onClick={() => onWindowAction('close')}
              title="关闭窗口"
              aria-label="关闭窗口"
              className="inline-flex h-full w-[44px] items-center justify-center transition-colors hover:bg-[#e81123] hover:text-white"
              style={{ color: 'var(--askify-muted)' }}
            >
              <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
                <path
                  d="M1.5 1.5L8.5 8.5M8.5 1.5L1.5 8.5"
                  stroke="currentColor"
                  strokeWidth="1.15"
                  strokeLinecap="square"
                />
              </svg>
            </button>
          </div>
        )}
      </div>
    </header>
  )
}
