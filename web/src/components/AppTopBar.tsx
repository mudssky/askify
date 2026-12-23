import {
  ArrowLeft,
  ArrowRight,
  Bell,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  ExternalLink,
  Keyboard,
  Languages,
  ListFilter,
  MoreHorizontal,
  PictureInPicture2,
  RefreshCw,
  RotateCw,
  Search,
  Server,
  Settings,
  Sparkles,
  Trash2,
  Volume2,
  VolumeX,
  Wifi,
  WifiOff,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { DesktopMainWindowAction } from '../lib/api'
import { formatCompactCount } from '../lib/formatCount'
import type { AppLocale, DesktopStatus, NavRailState, RoutingMode } from '../lib/types'
import { AskifyMark } from './AskifyMark'
import { SidebarStateIcon } from './SidebarStateIcon'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence } from './ui'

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
  noticeUnreadCount: number
  noticeDrawerOpen: boolean
  quietHoursActive?: boolean
  onToggleNoticeDrawer: () => void
  onOpenShortcuts: () => void
  sseConnected: boolean
  onReleaseMemory: () => void
  onCheckUpdate: () => void
  onSwitchProfile?: (name: string) => void
  switchingProfile?: boolean
  onOpenSettings: () => void
  locale: AppLocale
  onChangeLocale: (next: AppLocale) => void
}

export function isInteractiveTarget(target: EventTarget | null): boolean {
  // 必须判断 Element（而非 HTMLElement），否则点击按钮内的 <svg>/<path>/<rect>（SVGElement）会被误判成标题栏空白并触发窗口拖拽。
  if (!(target instanceof Element)) {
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
  noticeUnreadCount,
  noticeDrawerOpen,
  quietHoursActive = false,
  onToggleNoticeDrawer,
  onOpenShortcuts,
  sseConnected,
  onReleaseMemory,
  onCheckUpdate,
  onSwitchProfile,
  switchingProfile = false,
  onOpenSettings,
  locale,
  onChangeLocale,
}: AppTopBarProps) {
  const { t } = useTranslation()
  const [menuOpen, setMenuOpen] = useState(false)
  const [profileMenuOpen, setProfileMenuOpen] = useState(false)
  const menuPresence = useAnimatedPresence(menuOpen, MOTION_EXIT_FAST_MS)
  const profileMenuPresence = useAnimatedPresence(profileMenuOpen, MOTION_EXIT_FAST_MS)
  const menuRef = useRef<HTMLDivElement>(null)
  const profileMenuRef = useRef<HTMLDivElement>(null)

  const desktopProfiles = isDesktopShell ? (desktopStatus?.profiles ?? []) : []
  const showProfileSwitcher = desktopProfiles.length >= 2 && Boolean(onSwitchProfile)
  const activeProfileItem =
    desktopProfiles.find((p) => p.active) ??
    desktopProfiles.find((p) => p.name === desktopStatus?.active_profile)

  const framelessDesktop = isDesktopShell && Boolean(desktopStatus?.frameless_main)
  const isMacFrameless = framelessDesktop && desktopStatus?.platform === 'darwin'
  const showWinCaptionButtons = framelessDesktop && desktopStatus?.platform !== 'darwin'

  useEffect(() => {
    if (!menuOpen && !profileMenuOpen) {
      return
    }
    const handleOutside = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setMenuOpen(false)
      }
      if (profileMenuRef.current && !profileMenuRef.current.contains(e.target as Node)) {
        setProfileMenuOpen(false)
      }
    }
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setMenuOpen(false)
        setProfileMenuOpen(false)
      }
    }
    window.addEventListener('mousedown', handleOutside)
    window.addEventListener('keydown', handleKey)
    return () => {
      window.removeEventListener('mousedown', handleOutside)
      window.removeEventListener('keydown', handleKey)
    }
  }, [menuOpen, profileMenuOpen])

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

  const navStateLabel = t(`settingsView.theme.nav.${navState}`)
  const pendingFormatted = formatCompactCount(pendingCount)

  return (
    <header
      onMouseDown={handleHeaderMouseDown}
      onDoubleClick={handleHeaderDoubleClick}
      className={`relative z-30 flex h-[40px] shrink-0 select-none items-center justify-between gap-2 ${
        isMacFrameless ? 'pl-[76px] pr-2.5' : showWinCaptionButtons ? 'pl-2.5 pr-0' : 'px-2.5'
      }`}
      style={{ background: 'var(--askify-ground)' }}
    >
      {/* 左侧集群：Brand（2A 固定仅留徽标零位移）+ 侧栏三态切换 + 通用历史后退/前进 + 刷新 + 队列 */}
      <div className="flex min-w-0 shrink-0 items-center gap-1.5">
        <div className="mr-0.5 flex items-center pr-0.5">
          <AskifyMark className="h-6 w-6 shrink-0" />
        </div>

        <button
          type="button"
          onClick={onCycleNavState}
          title={`${t('topBar.sidebar')}：${navStateLabel} · ${t('topBar.toggleNavTitle')} (Ctrl/Cmd+B)`}
          aria-label={t('topBar.toggleNavAria')}
          data-nav-state={navState}
          className="inline-flex h-[26px] w-[26px] shrink-0 items-center justify-center rounded-md border transition-colors hover:opacity-90"
          style={iconBtnStyle}
        >
          <SidebarStateIcon state={navState} />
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
            title={t('topBar.backTitle')}
            aria-label={t('topBar.backAria')}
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
            title={t('topBar.forwardTitle')}
            aria-label={t('common.forward')}
            className="inline-flex h-full w-[26px] items-center justify-center transition-colors hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-35"
            style={{ color: canGoForward ? 'var(--askify-text)' : 'var(--askify-muted)' }}
          >
            <ArrowRight className="h-3.5 w-3.5" />
          </button>
        </div>

        <button
          type="button"
          onClick={onRefresh}
          title={t('topBar.refreshTitle')}
          aria-label={t('topBar.refreshTitle')}
          className="inline-flex h-[26px] w-[26px] items-center justify-center rounded-md border transition-colors hover:opacity-90"
          style={iconBtnStyle}
        >
          <RotateCw className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} />
        </button>

        {showQueueButton && (
          <button
            type="button"
            onClick={onToggleQueue}
            title={t('topBar.toggleQueueTitle')}
            className="inline-flex h-[26px] items-center gap-1.5 rounded-md border px-2 text-xs transition-colors"
            style={{
              borderColor: queueOpen ? 'transparent' : 'var(--askify-border)',
              background: queueOpen ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
              color: queueOpen ? 'var(--askify-accent)' : 'var(--askify-text)',
              fontWeight: queueOpen ? 600 : 500,
            }}
          >
            <ListFilter className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">{t('topBar.queue')}</span>
            <span
              className="font-mono-tabular rounded-full px-1.5 py-0 text-[0.74rem]"
              title={pendingFormatted.full}
              style={{
                background: pendingCount > 0 ? 'var(--askify-accent)' : 'var(--askify-raised)',
                color: pendingCount > 0 ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
              }}
            >
              {pendingFormatted.display}
            </span>
          </button>
        )}
      </div>

      {/* 中间集群：上下文面包屑胶囊 + 一键复制 Web 链接 + 浏览器打开 + Ctrl+K 跳转 */}
      <div className="flex min-w-0 flex-1 items-center justify-center gap-1.5 overflow-hidden px-1">
        <div
          data-no-drag="true"
          className="flex h-[26px] min-w-0 max-w-[540px] items-center gap-1 rounded-md border px-2 text-[0.8572rem] leading-none"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-muted)',
          }}
        >
          <nav
            aria-label={t('topBar.breadcrumbAria')}
            className="flex min-w-0 items-center gap-1 overflow-hidden"
          >
            {breadcrumbs.map((seg, idx) => {
              const isLast = idx === breadcrumbs.length - 1
              return (
                <span
                  key={`${seg.label}-${seg.mono ? 'm' : 't'}`}
                  className="inline-flex min-w-0 items-center gap-1 leading-none"
                >
                  {idx > 0 && <ChevronRight className="h-3 w-3 shrink-0 opacity-45" />}
                  {seg.onClick && !isLast ? (
                    <button
                      type="button"
                      onClick={seg.onClick}
                      className={`inline-flex h-5 items-center truncate rounded px-1 leading-none transition-colors hover:underline ${
                        seg.mono ? 'font-mono-tabular' : ''
                      }`}
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {seg.label}
                    </button>
                  ) : (
                    <span
                      className={`inline-flex h-5 items-center truncate leading-none ${
                        seg.mono ? 'font-mono-tabular' : ''
                      }`}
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
                ? t('topBar.copyRemoteLinkTitle', { url: publicWebUrl })
                : t('topBar.copyLinkTitle', { url: publicWebUrl })
            }
            aria-label={t('topBar.copyLinkAria')}
            className="inline-flex h-5 shrink-0 items-center gap-1 rounded px-1.5 text-[0.8572rem] leading-none transition-colors hover:opacity-90"
            style={{
              background: copiedRecently ? 'var(--askify-positive-bg)' : 'transparent',
              color: copiedRecently ? 'var(--askify-positive)' : 'var(--askify-muted)',
            }}
          >
            {copiedRecently ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
            <span className="hidden xl:inline">
              {copiedRecently ? t('common.copied') : t('topBar.copyLink')}
            </span>
          </button>

          {isDesktopShell && (
            <button
              type="button"
              onClick={onOpenInBrowser}
              title={t('topBar.openBrowserTitle', { url: publicWebUrl })}
              aria-label={t('topBar.openBrowserAria')}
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
          title={t('topBar.commandPaletteTitle')}
          aria-label={t('topBar.commandPaletteAria')}
          className="hidden h-[26px] shrink-0 items-center gap-1.5 rounded-md border px-2 text-[0.8572rem] leading-none transition-colors hover:opacity-90 md:inline-flex"
          style={iconBtnStyle}
        >
          <Search className="h-3 w-3" />
          <span className="hidden lg:inline">{t('topBar.jump')}</span>
          <kbd className="font-mono-tabular text-[0.7858rem] opacity-75">Ctrl+K</kbd>
        </button>
      </div>

      {/* 右侧集群：多实例切换 + 弹窗处理 + 决策路由 + 静音 + ? + SSE 状态 + 更多菜单 + 原生矢量窗口按钮 */}
      <div className="flex h-full shrink-0 items-center gap-1.5">
        {showProfileSwitcher && (
          <div ref={profileMenuRef} className="relative" data-no-drag="true">
            <button
              type="button"
              disabled={switchingProfile}
              onClick={() => {
                setProfileMenuOpen((v) => !v)
                setMenuOpen(false)
              }}
              aria-expanded={profileMenuOpen}
              title={t('topBar.switchProfileTitle')}
              className="inline-flex h-[26px] max-w-[136px] items-center gap-1 rounded-md border px-2 text-[0.76rem] font-medium transition-colors hover:opacity-90 disabled:opacity-50"
              style={{
                borderColor: profileMenuOpen ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: profileMenuOpen ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                color: profileMenuOpen ? 'var(--askify-accent)' : 'var(--askify-text)',
              }}
            >
              <Server className="h-3 w-3 shrink-0" style={{ color: 'var(--askify-accent)' }} />
              <span className="truncate">
                {activeProfileItem?.label || activeProfileItem?.name || t('topBar.profileFallback')}
              </span>
              <ChevronDown className="h-3 w-3 shrink-0 opacity-70" />
            </button>
            {profileMenuPresence.mounted && (
              <div
                role="menu"
                data-motion-surface="popover-panel"
                data-motion-state={profileMenuPresence.state}
                data-popover-origin="top-right"
                className="absolute right-0 top-full z-50 mt-1.5 w-60 rounded-lg border p-1 shadow-lg"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div
                  className="px-2 py-1 text-[0.72rem] font-medium"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('topBar.switchProfileMenuTitle')}
                </div>
                {desktopProfiles.map((prof) => (
                  <button
                    key={prof.name}
                    type="button"
                    role="menuitem"
                    disabled={switchingProfile}
                    onClick={() => {
                      setProfileMenuOpen(false)
                      if (!prof.active) {
                        onSwitchProfile?.(prof.name)
                      }
                    }}
                    className="flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors hover:opacity-90 disabled:opacity-50"
                    style={{
                      background: prof.active ? 'var(--askify-accent-soft)' : 'transparent',
                      color: prof.active ? 'var(--askify-accent)' : 'var(--askify-text)',
                    }}
                  >
                    <span className="min-w-0 flex-1">
                      <span className="block truncate font-medium">{prof.label || prof.name}</span>
                      <span
                        className="font-mono-tabular block truncate text-[0.7rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {prof.server}
                      </span>
                    </span>
                    {prof.active && <Check className="h-3.5 w-3.5 shrink-0" />}
                  </button>
                ))}
                <div className="my-1 h-px" style={{ background: 'var(--askify-border)' }} />
                <button
                  type="button"
                  role="menuitem"
                  onClick={() => {
                    setProfileMenuOpen(false)
                    onOpenSettings()
                  }}
                  className="flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-xs transition-colors hover:opacity-85"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <Settings className="h-3.5 w-3.5" />
                  <span>{t('topBar.manageProfiles')}</span>
                </button>
              </div>
            )}
          </div>
        )}

        {isDesktopShell && pendingCount > 0 && (
          <button
            type="button"
            onClick={onOpenPopup}
            title={t('topBar.openPopupTitle')}
            className="inline-flex h-[26px] items-center gap-1 rounded-md border px-2 text-[0.78rem] font-medium transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-accent)',
              background: 'var(--askify-accent-soft)',
              color: 'var(--askify-accent)',
            }}
          >
            <PictureInPicture2 className="h-3.5 w-3.5" />
            <span className="hidden lg:inline">
              {t('topBar.popupBtn', { count: pendingCount })}
            </span>
          </button>
        )}

        <div
          className="hidden h-[26px] items-center rounded-md border p-0.5 text-[0.78rem] sm:inline-flex"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          title={t('topBar.routingModeTitle')}
        >
          {(
            [
              ['manual', t('topBar.routing.manual')],
              ['auto', t('topBar.routing.auto')],
              ['supervisor', t('topBar.routing.supervisor')],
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
          title={soundEnabled ? t('topBar.soundOnTitle') : t('topBar.soundOffTitle')}
          aria-label={soundEnabled ? t('topBar.muteSoundAria') : t('topBar.unmuteSoundAria')}
          className="inline-flex h-[26px] w-[26px] items-center justify-center rounded-md border transition-colors"
          style={{
            borderColor: 'var(--askify-border)',
            background: soundEnabled ? 'var(--askify-surface)' : 'var(--askify-raised)',
            color: soundEnabled ? 'var(--askify-accent)' : 'var(--askify-muted)',
          }}
        >
          {soundEnabled ? <Volume2 className="h-3.5 w-3.5" /> : <VolumeX className="h-3.5 w-3.5" />}
        </button>

        {(() => {
          const unreadFmt = formatCompactCount(noticeUnreadCount)
          const titleText =
            noticeUnreadCount > 0
              ? quietHoursActive
                ? t('noticeCenter.bellTitleUnreadQuiet', { count: unreadFmt.full })
                : t('noticeCenter.bellTitleUnread', { count: unreadFmt.full })
              : quietHoursActive
                ? t('noticeCenter.bellTitleQuiet')
                : t('noticeCenter.bellTitle')
          return (
            <button
              type="button"
              data-notice-bell-trigger="true"
              onClick={onToggleNoticeDrawer}
              title={titleText}
              aria-label={titleText}
              aria-expanded={noticeDrawerOpen}
              className="relative inline-flex h-[26px] min-w-[26px] items-center justify-center gap-1 rounded-md border px-1.5 transition-colors hover:opacity-90"
              style={{
                borderColor: noticeDrawerOpen
                  ? 'var(--askify-accent)'
                  : noticeUnreadCount > 0
                    ? 'color-mix(in srgb, var(--askify-accent) 45%, var(--askify-border))'
                    : 'var(--askify-border)',
                background: noticeDrawerOpen
                  ? 'var(--askify-accent-soft)'
                  : 'var(--askify-surface)',
                color:
                  noticeDrawerOpen || noticeUnreadCount > 0
                    ? 'var(--askify-accent)'
                    : 'var(--askify-muted)',
              }}
            >
              <Bell className="h-3.5 w-3.5 shrink-0" />
              {noticeUnreadCount > 0 && (
                <span
                  className="font-mono-tabular text-[11px] font-semibold leading-none"
                  style={{ color: 'var(--askify-accent)' }}
                >
                  {unreadFmt.display}
                </span>
              )}
              {quietHoursActive && (
                <span
                  className="absolute -right-0.5 -top-0.5 h-2 w-2 rounded-full"
                  style={{
                    background: 'var(--askify-warning)',
                    boxShadow: '0 0 0 1.5px var(--askify-surface)',
                  }}
                />
              )}
            </button>
          )
        })()}

        <button
          type="button"
          onClick={onOpenShortcuts}
          title={t('topBar.shortcutsTitle')}
          aria-label={t('topBar.shortcutsAria')}
          className="inline-flex h-[26px] items-center gap-1 rounded-md border px-1.5 text-[0.76rem] transition-colors"
          style={iconBtnStyle}
        >
          <Keyboard className="h-3.5 w-3.5" />
          <kbd className="font-mono-tabular hidden sm:inline">?</kbd>
        </button>

        <button
          type="button"
          onClick={() => onChangeLocale(locale === 'zh-CN' ? 'en' : 'zh-CN')}
          title={locale === 'zh-CN' ? t('common.switchToEn') : t('common.switchToZh')}
          aria-label={locale === 'zh-CN' ? t('common.switchToEn') : t('common.switchToZh')}
          className="inline-flex h-[26px] items-center gap-1 rounded-md border px-1.5 text-[0.75rem] font-medium transition-colors"
          style={iconBtnStyle}
        >
          <Languages className="h-3.5 w-3.5" />
          <span className="font-mono-tabular hidden sm:inline">
            {locale === 'zh-CN' ? t('topBar.localeShortZh') : t('topBar.localeShortEn')}
          </span>
        </button>

        <span
          className="font-mono-tabular inline-flex h-[26px] items-center gap-1 rounded-md border px-1.5 text-[0.75rem]"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: sseConnected ? 'var(--askify-positive)' : 'var(--askify-muted)',
          }}
          title={sseConnected ? t('topBar.sseConnectedTitle') : t('topBar.sseReconnectingTitle')}
        >
          {sseConnected ? <Wifi className="h-3 w-3" /> : <WifiOff className="h-3 w-3" />}
          <span className="hidden xl:inline">
            {sseConnected ? t('topBar.sseLive') : t('topBar.sseReconnecting')}
          </span>
        </span>

        {/* 更多 / 桌面应用菜单 */}
        <div ref={menuRef} className="relative" data-no-drag="true">
          <button
            type="button"
            onClick={() => setMenuOpen((v) => !v)}
            title={t('topBar.menuTitle')}
            aria-label={t('topBar.menuTitle')}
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

          {menuPresence.mounted && (
            <div
              data-motion-surface="popover-panel"
              data-motion-state={menuPresence.state}
              data-popover-origin="top-right"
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
                  {t('topBar.menuCopyLink')}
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
                  {t('topBar.menuOpenBrowser')}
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
                  {t('topBar.menuCommandPalette')}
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
                {t('topBar.menuReload')}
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
                    {t('topBar.menuRebuildWindow')}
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
                    {t('topBar.menuReleaseMemory')}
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
                    {t('topBar.menuCheckUpdate')}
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
                {t('topBar.menuSettings')}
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
              title={t('topBar.windowMinimise')}
              aria-label={t('topBar.windowMinimise')}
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
              title={windowMaximised ? t('topBar.windowRestore') : t('topBar.windowMaximise')}
              aria-label={windowMaximised ? t('topBar.windowRestore') : t('topBar.windowMaximise')}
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
              title={t('topBar.windowClose')}
              aria-label={t('topBar.windowClose')}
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
