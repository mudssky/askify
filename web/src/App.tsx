import { useRouter } from '@tanstack/react-router'
import {
  ArrowUp,
  CheckCircle2,
  Clock,
  Inbox,
  Layers,
  ListTodo,
  Search,
  Settings,
  Share2,
  Sparkles,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { AppTopBar, type BreadcrumbSegment } from './components/AppTopBar'
import { AskCard } from './components/AskCard'
import { AuthGatePage } from './components/AuthGatePage'
import {
  CelebrationFX,
  type CelebrationKind,
  celebrationLabel,
  pickRandomCelebration,
  pickRandomCheer,
} from './components/CelebrationFX'
import { CommandPaletteModal } from './components/CommandPaletteModal'
import { DecisionBar } from './components/DecisionBar'
import { DesktopResizeEdges } from './components/DesktopResizeEdges'
import { ImageAnnotatorModal } from './components/ImageAnnotatorModal'
import { NoticeCenterDrawer } from './components/NoticeCenterDrawer'
import { NoticeHistoryPanel } from './components/NoticeHistoryPanel'
import { SearchableSelect } from './components/SearchableSelect'
import { SidebarAccountMenu } from './components/SidebarAccountMenu'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence, useAnimatedValue } from './components/ui'
import { getAppLocale, i18n, t as i18nT, setAppLocale } from './i18n'
import {
  filterAnnotationsForAsset,
  reindexAnnotationsByAsset,
  replaceAssetAnnotations,
  resolveCandidateAnnotationRef,
  synthesizeAnnotatedImageFile,
} from './lib/annotations'
import {
  checkDesktopUpdate,
  createArtifact,
  type DesktopMainWindowAction,
  deleteNotice,
  fetchAuthStatus,
  fetchDesktopStatus,
  fetchHealth,
  fetchItems,
  fetchMode,
  fetchNoticeList,
  fetchUserPreferences,
  fetchWorkspaceSyncProgress,
  fetchWorkspaces,
  logoutSession,
  markAllNoticesRead,
  markNoticeRead,
  notifyDesktopMainReady,
  openDesktopExternalURL,
  openDesktopItemPopup,
  patchUserPreferences,
  releaseDesktopMemory,
  replaceUserPreferences,
  resolveCandidateUrl,
  submitFeedback,
  subscribeDesktopEvents,
  subscribeEvents,
  switchDesktopProfile,
  syncDesktopThemeBestEffort,
  triggerDesktopMainWindowAction,
  updateMode,
  uploadBlobFile,
} from './lib/api'
import {
  applyAppearanceToDocument,
  getSystemPrefersDark,
  getSystemPrefersReducedMotion,
  loadAppearanceSettings,
  resolveEffectiveTheme,
  resolveReducedMotion,
  saveAppearanceSettings,
} from './lib/appearance'
import { formatFeedbackSummary, itemStatusMeta, uploadedBlobToMediaAsset } from './lib/ask'
import { copyToClipboard, emitToast, subscribeToast, type ToastMessage } from './lib/clipboard'
import { formatCompactCount } from './lib/formatCount'
import {
  type AppRoute,
  buildAppRoutePath,
  createNavHistory,
  type NavHistoryState,
  parseAppRouteFromLocation,
  pushNavHistory,
  replaceNavHistory,
  resolvePublicWebUrl,
  stepNavHistory,
  type WorkspaceSubTab,
} from './lib/navigation'
import {
  isQuietHoursActiveAt,
  markAllNoticesReadInList,
  removeNoticeInList,
  updateNoticeReadInList,
  upsertNoticeInList,
} from './lib/notices'
import {
  applyRemotePreferences,
  areSyncedPreferencesEqual,
  buildSyncedPreferencesSnapshot,
  hasLocalBootstrapPreferences,
  SHORTCUT_STORAGE_KEY,
  type SyncedPreferencesSnapshot,
} from './lib/preferences'
import { appQueryClient, invalidateQueriesForServerEvent } from './lib/queryClient'
import { setCachedShareDefaults } from './lib/shareDefaults'
import {
  claimSoundEvent,
  loadSoundSettings,
  playSoundCue,
  type SoundSettings,
  saveSoundSettings,
  unlockAudioContext,
} from './lib/sound'
import type {
  AppearanceSettings,
  CanvasWellTone,
  DesktopStatus,
  Feedback,
  HealthStatus,
  ImageAnnotation,
  Item,
  MediaAsset,
  ModeConfig,
  NavRailState,
  RoutingMode,
  SubmitShortcut,
  SyncProgressEvent,
  ThemeName,
  UserPreferencesRecord,
  WorkspaceSummary,
} from './lib/types'
import {
  loadPersistedViewState,
  type MainViewTab,
  resolveDesktopSoftEvent,
  resolveInitialMainTab,
  savePersistedViewState,
} from './lib/viewState'
import { dispatchWebItemNotification, installLaunchQueueHandler } from './lib/web-notify'
import { resolveWindowEntranceClass } from './lib/windowMotion'
import {
  DEFAULT_MODE_CONFIG,
  filterQueueItems,
  parseRuntimeEnv,
  type RuntimeEmbedEnv,
  selectNextItemAfterDecision,
  shouldAutoFocusIncoming,
  sortItemsByQueue,
  upsertItem,
} from './lib/workbench'
import { isSyncProgressRunning, upsertSyncProgressEvent } from './lib/workspace'

const LazyArtifactLibraryView = lazy(() =>
  import('./components/ArtifactLibraryView').then((m) => ({ default: m.ArtifactLibraryView })),
)
const LazyCompareStage = lazy(() =>
  import('./components/CompareStage').then((m) => ({ default: m.CompareStage })),
)
const LazySettingsView = lazy(() =>
  import('./components/SettingsView').then((m) => ({ default: m.SettingsView })),
)
const LazyShortcutModal = lazy(() =>
  import('./components/ShortcutModal').then((m) => ({ default: m.ShortcutModal })),
)
const LazyWorkspaceView = lazy(() =>
  import('./components/WorkspaceView').then((m) => ({ default: m.WorkspaceView })),
)
const LazyShareCenterView = lazy(() =>
  import('./components/ShareCenterView').then((m) => ({ default: m.ShareCenterView })),
)
const LazyObservabilityView = lazy(() =>
  import('./components/ObservabilityView').then((m) => ({ default: m.ObservabilityView })),
)
const LazyProfilePage = lazy(() =>
  import('./components/ProfilePage').then((m) => ({ default: m.ProfilePage })),
)

function StageChunkFallback({ label }: { label?: string }) {
  const { t } = useTranslation()
  return (
    <div
      className="flex min-h-0 flex-1 items-center justify-center text-xs"
      style={{ color: 'var(--askify-muted)' }}
    >
      {label ?? t('app.loadingModule')}
    </div>
  )
}

type MainTab = MainViewTab

function loadSavedSubmitShortcut(): SubmitShortcut {
  try {
    const raw = window.localStorage.getItem(SHORTCUT_STORAGE_KEY)
    if (raw === 'enter' || raw === 'ctrl_enter') {
      return raw
    }
  } catch {
    // ignore storage restriction
  }
  return 'ctrl_enter'
}

export function App() {
  const runtimeEnv = useMemo(() => parseRuntimeEnv(window.location.search), [])
  return <WorkbenchApp runtimeEnv={runtimeEnv} />
}

function WorkbenchApp({ runtimeEnv }: { runtimeEnv: RuntimeEmbedEnv }) {
  const { t } = useTranslation()
  const router = useRouter()
  const [appearance, setAppearance] = useState<AppearanceSettings>(() => loadAppearanceSettings())
  const [systemDark, setSystemDark] = useState<boolean>(() => getSystemPrefersDark())
  const [systemReducedMotion, setSystemReducedMotion] = useState<boolean>(() =>
    getSystemPrefersReducedMotion(),
  )
  const initialUrlRoute = useMemo(
    () => parseAppRouteFromLocation(window.location.pathname, window.location.search),
    [],
  )
  const [urlThemeOverride, setUrlThemeOverride] = useState<ThemeName | null>(
    () => runtimeEnv.initialTheme,
  )
  const [isDesktopShell, setIsDesktopShell] = useState(false)
  const [desktopStatus, setDesktopStatus] = useState<DesktopStatus | null>(null)
  const [switchingProfile, setSwitchingProfile] = useState(false)
  const [windowMaximised, setWindowMaximised] = useState(false)
  const [commandPaletteOpen, setCommandPaletteOpen] = useState(false)
  const [copiedLink, setCopiedLink] = useState(false)
  const [manualRefreshing, setManualRefreshing] = useState(false)
  const effectiveTheme = useMemo(
    () => resolveEffectiveTheme(appearance, systemDark, urlThemeOverride),
    [appearance, systemDark, urlThemeOverride],
  )
  const reducedMotion = useMemo(
    () => resolveReducedMotion(appearance.motion, systemReducedMotion),
    [appearance.motion, systemReducedMotion],
  )
  const [submitShortcut, setSubmitShortcut] = useState<SubmitShortcut>(() =>
    loadSavedSubmitShortcut(),
  )
  const [locale, setLocaleState] = useState(() => getAppLocale())
  const handleChangeLocale = useCallback((next: 'zh-CN' | 'en') => {
    const applied = setAppLocale(next)
    setLocaleState(applied)
  }, [])
  useEffect(() => {
    const onLangChanged = () => setLocaleState(getAppLocale())
    i18n.on('languageChanged', onLangChanged)
    return () => {
      i18n.off('languageChanged', onLangChanged)
    }
  }, [])
  const [soundSettings, setSoundSettings] = useState<SoundSettings>(() => loadSoundSettings())
  // 方案 I 默认：54px 图标轨 + 队列默认收起，支持在外观设置中自定义启动默认侧栏形态
  const [navState, setNavState] = useState<NavRailState>(() => appearance.defaultNavState)
  const [queueOpen, setQueueOpen] = useState(false)
  const initialItemId = initialUrlRoute.itemId ?? runtimeEnv.initialItemId
  const hasExplicitPathRoute = window.location.pathname !== '/' && window.location.pathname !== ''
  const [initialMainTab] = useState<MainTab>(() =>
    resolveInitialMainTab(
      hasExplicitPathRoute
        ? initialUrlRoute.tab
        : (runtimeEnv.initialTab ??
            (initialUrlRoute.wsId
              ? 'workspaces'
              : initialUrlRoute.artifactId
                ? 'artifacts'
                : null)),
      initialItemId,
      loadPersistedViewState(),
    ),
  )
  const [activeTab, setActiveTab] = useState<MainTab>(initialMainTab)
  const [wsRoute, setWsRoute] = useState<{
    wsId?: string
    wsName?: string
    subTab: WorkspaceSubTab
  }>({
    wsId: initialUrlRoute.wsId,
    subTab: initialUrlRoute.wsSub ?? 'tasks',
  })
  const [wsNavTarget, setWsNavTarget] = useState<{
    wsId?: string
    subTab?: WorkspaceSubTab
    seq: number
  }>({
    wsId: initialUrlRoute.wsId,
    subTab: initialUrlRoute.wsSub,
    seq: initialUrlRoute.wsId || initialUrlRoute.wsSub ? 1 : 0,
  })
  const [settingsNavTarget, setSettingsNavTarget] = useState<{
    sectionId?: string
    seq: number
  }>({
    seq: 0,
  })
  const [selectedArtifactId, setSelectedArtifactId] = useState<string | null>(
    initialUrlRoute.artifactId ?? null,
  )
  const [selectedArtifactFolder, setSelectedArtifactFolder] = useState<string | undefined>(
    initialUrlRoute.artifactFolder,
  )
  const [artifactNavTarget, setArtifactNavTarget] = useState<{
    artifactId: string | null
    artifactFolder?: string
    seq: number
  }>({
    artifactId: initialUrlRoute.artifactId ?? null,
    artifactFolder: initialUrlRoute.artifactFolder,
    seq: initialUrlRoute.artifactId || initialUrlRoute.artifactFolder ? 1 : 0,
  })
  const [artifactSyncTick, setArtifactSyncTick] = useState(0)
  const [artifactTotal, setArtifactTotal] = useState(0)
  const [askFocusTarget, setAskFocusTarget] = useState<{
    itemId: string
    questionId: string
  } | null>(null)
  const [navHistory, setNavHistory] = useState<NavHistoryState>(() =>
    createNavHistory({
      tab: initialMainTab,
      itemId: initialMainTab === 'workbench' ? initialItemId : null,
      wsId: initialMainTab === 'workspaces' ? initialUrlRoute.wsId : undefined,
      wsSub: initialMainTab === 'workspaces' ? initialUrlRoute.wsSub : undefined,
      artifactId: initialMainTab === 'artifacts' ? (initialUrlRoute.artifactId ?? null) : null,
      artifactFolder: initialMainTab === 'artifacts' ? initialUrlRoute.artifactFolder : undefined,
    }),
  )
  const [backgroundSuspended, setBackgroundSuspended] = useState(false)
  const [immersive, setImmersive] = useState(false)
  const [hudQuiet, setHudQuiet] = useState(false)

  const [health, setHealth] = useState<HealthStatus | null>(null)
  const [workspaces, setWorkspaces] = useState<WorkspaceSummary[]>([])
  const [workspaceSyncTick, setWorkspaceSyncTick] = useState<{
    version: number
    workspaceIds?: string[]
  }>({ version: 0 })
  const [syncProgressItems, setSyncProgressItems] = useState<SyncProgressEvent[]>([])
  const [mode, setMode] = useState<ModeConfig>(DEFAULT_MODE_CONFIG)
  const [items, setItems] = useState<Item[]>([])
  const [selectedId, setSelectedId] = useState<string | null>(initialItemId)
  const [lastDecidedItem, setLastDecidedItem] = useState<Item | null>(null)
  const [sseConnected, setSseConnected] = useState(false)
  const [uiUpdateAvailable, setUiUpdateAvailable] = useState(false)
  const [loading, setLoading] = useState(true)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  const [queueStatusFilter, setQueueStatusFilter] = useState<'pending' | 'done' | 'all'>('pending')
  const [hostFilter, setHostFilter] = useState('')
  const [searchQuery, setSearchQuery] = useState('')
  const [searchResults, setSearchResults] = useState<Item[] | null>(null)

  // 当前条目的审阅草稿状态
  const [winnerId, setWinnerId] = useState('')
  const [starredIds, setStarredIds] = useState<string[]>([])
  const [eliminatedIds, setEliminatedIds] = useState<string[]>([])
  const [comment, setComment] = useState('')
  const [itemAnnotations, setItemAnnotations] = useState<ImageAnnotation[]>([])
  const [attachSynthesized, setAttachSynthesized] = useState(true)
  const [compareAnnotatorTarget, setCompareAnnotatorTarget] = useState<{
    url: string
    label: string
    assetRef: string
    readOnly: boolean
  } | null>(null)
  const [askComposing, setAskComposing] = useState(false)
  const [canvasTone, setCanvasTone] = useState<CanvasWellTone>(() => appearance.defaultCanvasTone)
  const [submitting, setSubmitting] = useState(false)
  const [savingMode, setSavingMode] = useState(false)
  const [incomingToast, setIncomingToast] = useState<Item | null>(null)
  const [incomingToastHovered, setIncomingToastHovered] = useState(false)
  const [toast, setToast] = useState<ToastMessage | null>(null)
  const [shortcutModalOpen, setShortcutModalOpen] = useState(false)
  const toastPresence = useAnimatedValue(toast, MOTION_EXIT_FAST_MS)
  const incomingPresence = useAnimatedValue(
    !isDesktopShell ? incomingToast : null,
    MOTION_EXIT_FAST_MS,
  )
  const shortcutModalPresence = useAnimatedPresence(shortcutModalOpen)
  const [historySubTab, setHistorySubTab] = useState<'items' | 'notices'>('items')
  const [noticeDrawerOpen, setNoticeDrawerOpen] = useState(false)
  const [recentNotices, setRecentNotices] = useState<import('./lib/types').Notice[]>([])
  const [noticeUnreadCount, setNoticeUnreadCount] = useState(0)
  const [noticesLoading, setNoticesLoading] = useState(false)
  const [noticeSyncTick, setNoticeSyncTick] = useState(0)
  const [quietClockTick, setQuietClockTick] = useState(0)
  const [celebrationKind, setCelebrationKind] = useState<CelebrationKind>(() =>
    pickRandomCelebration(),
  )
  const [celebrationKey, setCelebrationKey] = useState(0)
  const [celebrationCheer, setCelebrationCheer] = useState<string>(() => pickRandomCheer())
  const [authStatus, setAuthStatus] = useState<import('./lib/types').AuthStatusResponse | null>(
    null,
  )

  useEffect(() => {
    let cancelled = false
    fetchAuthStatus()
      .then((st) => {
        if (!cancelled) {
          setAuthStatus(st)
        }
      })
      .catch(() => {
        // single-mode fallback when /api/auth/status is unavailable
      })
    return () => {
      cancelled = true
    }
  }, [])

  const decisionInputRef = useRef<HTMLTextAreaElement | null>(null)
  const uiHashRef = useRef<string>('')
  const lastSyncAtRef = useRef<number>(0)
  const wsRefreshTimerRef = useRef<number | null>(null)
  const pendingWsIdsRef = useRef<Set<string> | null>(new Set())
  const modeRef = useRef(mode)
  modeRef.current = mode
  const selectedIdRef = useRef(selectedId)
  selectedIdRef.current = selectedId
  const itemsRef = useRef(items)
  itemsRef.current = items
  const soundSettingsRef = useRef(soundSettings)
  soundSettingsRef.current = soundSettings
  const appearanceRef = useRef(appearance)
  appearanceRef.current = appearance
  const submitShortcutRef = useRef(submitShortcut)
  submitShortcutRef.current = submitShortcut
  const localeRef = useRef(locale)
  localeRef.current = locale
  const prefsHydratedRef = useRef(false)
  const prefVersionRef = useRef(0)
  const lastSyncedPrefsRef = useRef<SyncedPreferencesSnapshot | null>(null)
  const prefSaveTimerRef = useRef<number | null>(null)
  const composingRef = useRef(false)
  composingRef.current = comment.trim().length > 0 || askComposing
  const isDesktopShellRef = useRef(isDesktopShell)
  isDesktopShellRef.current = isDesktopShell
  const activeTabRef = useRef(activeTab)
  activeTabRef.current = activeTab
  const wsRouteRef = useRef(wsRoute)
  wsRouteRef.current = wsRoute
  const navHistoryRef = useRef(navHistory)
  navHistoryRef.current = navHistory
  const copiedTimerRef = useRef<number | null>(null)

  const syncBrowserUrl = useCallback(
    (route: AppRoute, replace = false) => {
      if (runtimeEnv.embed || typeof window === 'undefined') {
        return
      }
      const nextPath = buildAppRoutePath(route, window.location.search)
      const target = `${nextPath}${window.location.hash}`
      const current = `${window.location.pathname}${window.location.search}${window.location.hash}`
      if (target === current) {
        return
      }
      try {
        if (replace) {
          router.history.replace(target)
        } else {
          router.history.push(target)
        }
      } catch {
        // ignore sandboxed history errors
      }
    },
    [router, runtimeEnv.embed],
  )

  const applyRouteVisualState = useCallback((route: AppRoute) => {
    setActiveTab(route.tab)
    if (route.tab === 'workbench') {
      if (route.itemId !== undefined) {
        setSelectedId(route.itemId)
      }
    } else if (route.tab === 'workspaces') {
      setWsRoute((prev) => ({
        wsId: route.wsId ?? prev.wsId,
        wsName: route.wsId && route.wsId !== prev.wsId ? undefined : prev.wsName,
        subTab: route.wsSub ?? prev.subTab,
      }))
      setWsNavTarget((prev) => ({
        wsId: route.wsId,
        subTab: route.wsSub,
        seq: prev.seq + 1,
      }))
    } else if (route.tab === 'artifacts') {
      const nextArtifactId = route.artifactId ?? null
      const nextFolder = route.artifactFolder
      setSelectedArtifactId(nextArtifactId)
      setSelectedArtifactFolder(nextFolder)
      setArtifactNavTarget((prev) => ({
        artifactId: nextArtifactId,
        artifactFolder: nextFolder,
        seq: prev.seq + 1,
      }))
    }
  }, [])

  const navigateToRoute = useCallback(
    (route: AppRoute, opts?: { replace?: boolean }) => {
      applyRouteVisualState(route)
      const replace = Boolean(opts?.replace)
      setNavHistory((prev) =>
        replace ? replaceNavHistory(prev, route) : pushNavHistory(prev, route),
      )
      syncBrowserUrl(route, replace)
    },
    [applyRouteVisualState, syncBrowserUrl],
  )

  const goBack = useCallback(() => {
    const stepped = stepNavHistory(navHistoryRef.current, -1)
    if (!stepped) {
      return
    }
    setNavHistory(stepped.state)
    applyRouteVisualState(stepped.route)
    syncBrowserUrl(stepped.route, true)
  }, [applyRouteVisualState, syncBrowserUrl])

  const goForward = useCallback(() => {
    const stepped = stepNavHistory(navHistoryRef.current, 1)
    if (!stepped) {
      return
    }
    setNavHistory(stepped.state)
    applyRouteVisualState(stepped.route)
    syncBrowserUrl(stepped.route, true)
  }, [applyRouteVisualState, syncBrowserUrl])

  const handleWorkspaceRouteChange = useCallback(
    (info: { wsId: string; wsName: string; subTab: WorkspaceSubTab }) => {
      setWsRoute((prev) => {
        if (prev.wsId === info.wsId && prev.wsName === info.wsName && prev.subTab === info.subTab) {
          return prev
        }
        return info
      })
      if (activeTabRef.current !== 'workspaces') {
        return
      }
      const nextRoute: AppRoute = {
        tab: 'workspaces',
        wsId: info.wsId,
        wsSub: info.subTab,
      }
      const curHist = navHistoryRef.current
      const curEntry = curHist.entries[curHist.index]
      if (curEntry?.tab === 'workspaces' && !curEntry.wsId) {
        setNavHistory((prev) => replaceNavHistory(prev, nextRoute))
        syncBrowserUrl(nextRoute, true)
      } else {
        setNavHistory((prev) => pushNavHistory(prev, nextRoute))
        syncBrowserUrl(nextRoute, false)
      }
    },
    [syncBrowserUrl],
  )

  const handleArtifactRouteChange = useCallback(
    (artifactId: string | null) => {
      setSelectedArtifactId((prev) => (prev === artifactId ? prev : artifactId))
      if (activeTabRef.current !== 'artifacts') {
        return
      }
      const curHist = navHistoryRef.current
      const curEntry = curHist.entries[curHist.index]
      const currentFolder = curEntry?.tab === 'artifacts' ? curEntry.artifactFolder : undefined
      const nextRoute: AppRoute = {
        tab: 'artifacts',
        artifactId,
        artifactFolder: currentFolder,
      }
      if (curEntry?.tab === 'artifacts' && (curEntry.artifactId ?? null) === artifactId) {
        return
      }
      if (curEntry?.tab === 'artifacts' && !curEntry.artifactId && artifactId) {
        setNavHistory((prev) => replaceNavHistory(prev, nextRoute))
        syncBrowserUrl(nextRoute, true)
      } else {
        setNavHistory((prev) => pushNavHistory(prev, nextRoute))
        syncBrowserUrl(nextRoute, false)
      }
    },
    [syncBrowserUrl],
  )

  const handleArtifactFolderChange = useCallback(
    (artifactFolder?: string) => {
      const clean = artifactFolder?.trim() || undefined
      setSelectedArtifactFolder((prev) => (prev === clean ? prev : clean))
      if (activeTabRef.current !== 'artifacts') {
        return
      }
      const curHist = navHistoryRef.current
      const curEntry = curHist.entries[curHist.index]
      const nextRoute: AppRoute = {
        tab: 'artifacts',
        artifactId: curEntry?.tab === 'artifacts' ? (curEntry.artifactId ?? null) : null,
        artifactFolder: clean,
      }
      if (curEntry?.tab === 'artifacts' && (curEntry.artifactFolder ?? '') === (clean ?? '')) {
        return
      }
      setNavHistory((prev) => pushNavHistory(prev, nextRoute))
      syncBrowserUrl(nextRoute, false)
    },
    [syncBrowserUrl],
  )

  // 响应浏览器前进/后退按钮（Web 端 popstate）
  useEffect(() => {
    if (runtimeEnv.embed) {
      return
    }
    const onPopState = () => {
      const parsed = parseAppRouteFromLocation(window.location.pathname, window.location.search)
      applyRouteVisualState(parsed)
      setNavHistory((prev) => pushNavHistory(prev, parsed))
    }
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [runtimeEnv.embed, applyRouteVisualState])

  // 鼠标侧键（后退 button=3 / 前进 button=4）全局响应
  useEffect(() => {
    const onMouseUp = (e: MouseEvent) => {
      if (e.button === 3) {
        e.preventDefault()
        goBack()
      } else if (e.button === 4) {
        e.preventDefault()
        goForward()
      }
    }
    window.addEventListener('mouseup', onMouseUp)
    return () => window.removeEventListener('mouseup', onMouseUp)
  }, [goBack, goForward])

  useEffect(() => {
    return () => {
      if (copiedTimerRef.current !== null) {
        window.clearTimeout(copiedTimerRef.current)
      }
    }
  }, [])

  // 纯 WebUI 下的「新推送已入队」轻提示自动淡出（7 秒，悬停暂停），并在桌面端或已选中该条目时立刻清除
  useEffect(() => {
    if (!incomingToast) {
      return
    }
    if (isDesktopShell || selectedId === incomingToast.id) {
      setIncomingToast(null)
      return
    }
    if (incomingToastHovered) {
      return
    }
    const timer = window.setTimeout(() => {
      setIncomingToast((cur) => (cur?.id === incomingToast.id ? null : cur))
    }, 7000)
    return () => window.clearTimeout(timer)
  }, [incomingToast, incomingToastHovered, isDesktopShell, selectedId])

  // 监听操作系统明暗与减弱动效偏好，支持「跟随系统」实时联动
  useEffect(() => {
    if (typeof window === 'undefined' || !window.matchMedia) {
      return
    }
    const darkMQ = window.matchMedia('(prefers-color-scheme: dark)')
    const motionMQ = window.matchMedia('(prefers-reduced-motion: reduce)')
    const onDark = (e: MediaQueryListEvent) => setSystemDark(e.matches)
    const onMotion = (e: MediaQueryListEvent) => setSystemReducedMotion(e.matches)
    darkMQ.addEventListener('change', onDark)
    motionMQ.addEventListener('change', onMotion)
    return () => {
      darkMQ.removeEventListener('change', onDark)
      motionMQ.removeEventListener('change', onMotion)
    }
  }, [])

  // 启动时探测是否运行在桌面壳回环网关下：
  // 1) 确认处于桌面壳后在首帧绘制完成时通知 /_desktop/api/main/ready，消除主窗打开瞬间白屏；
  // 2) 仅桌面壳环境才上报主题与订阅 /_desktop/api/events，纯浏览器零多余请求。
  useEffect(() => {
    let active = true
    let raf1 = 0
    let raf2 = 0
    void fetchDesktopStatus().then((st) => {
      if (!active || !st) {
        return
      }
      setIsDesktopShell(true)
      setDesktopStatus(st)
      setWindowMaximised(Boolean(st.main_window_maximised))
      raf1 = window.requestAnimationFrame(() => {
        raf2 = window.requestAnimationFrame(() => {
          void notifyDesktopMainReady()
        })
      })
    })
    return () => {
      active = false
      if (raf1) window.cancelAnimationFrame(raf1)
      if (raf2) window.cancelAnimationFrame(raf2)
    }
  }, [])

  // 桌面壳 WebView（macOS WKWebView / Windows WebView2）默认不会把 target="_blank" 交给系统浏览器，
  // 捕获阶段统一拦截外部链接与新窗口链接，改由本地网关 /_desktop/api/open-url 唤起系统默认浏览器。
  useEffect(() => {
    if (!isDesktopShell) {
      return
    }
    const handleExternalLinkClick = (event: MouseEvent) => {
      if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        return
      }
      const target = event.target
      if (!(target instanceof Element)) {
        return
      }
      const anchor = target.closest('a[href]')
      if (!(anchor instanceof HTMLAnchorElement) || anchor.hasAttribute('download')) {
        return
      }
      const rawHref = anchor.getAttribute('href')?.trim() ?? ''
      if (!rawHref || rawHref.startsWith('#')) {
        return
      }
      let parsed: URL
      try {
        parsed = new URL(anchor.href, window.location.href)
      } catch {
        return
      }
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
        return
      }
      const isExternal = parsed.origin !== window.location.origin
      const isNewWindow = anchor.target === '_blank'
      if (!isExternal && !isNewWindow) {
        return
      }
      event.preventDefault()
      void openDesktopExternalURL(parsed.href).then((ok) => {
        if (!ok) {
          window.open(parsed.href, '_blank', 'noopener,noreferrer')
        }
      })
    }
    document.addEventListener('click', handleExternalLinkClick, true)
    return () => {
      document.removeEventListener('click', handleExternalLinkClick, true)
    }
  }, [isDesktopShell])

  // 记住当前主标签页，供开启可选后台低内存释放后重建主窗无缝恢复现场
  useEffect(() => {
    if (!runtimeEnv.embed) {
      savePersistedViewState({ activeTab })
    }
  }, [activeTab, runtimeEnv.embed])

  // 页面切到后台隐藏超过 30 秒且非输入态时挂起离屏重型预览（如原型 iframe），回到前台瞬间恢复
  useEffect(() => {
    let suspendTimer: number | null = null
    const clearTimer = () => {
      if (suspendTimer !== null) {
        window.clearTimeout(suspendTimer)
        suspendTimer = null
      }
    }
    const onVisibility = () => {
      if (document.hidden) {
        clearTimer()
        suspendTimer = window.setTimeout(() => {
          if (document.hidden && !composingRef.current) {
            setBackgroundSuspended(true)
          }
        }, 30_000)
      } else {
        clearTimer()
        setBackgroundSuspended(false)
      }
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      clearTimer()
      document.removeEventListener('visibilitychange', onVisibility)
    }
  }, [])

  // 应用完整外观与字体配置到 DOM，并持久化到本机 localStorage
  useEffect(() => {
    applyAppearanceToDocument(appearance, { effectiveTheme, reducedMotion })
    saveAppearanceSettings(appearance)
  }, [appearance, effectiveTheme, reducedMotion])

  // 当运行于桌面壳环境时，将有效皮肤同步给回环网关（供桌面壳原生底色防白屏消费）
  useEffect(() => {
    if (!isDesktopShell) {
      return
    }
    void syncDesktopThemeBestEffort(effectiveTheme)
  }, [isDesktopShell, effectiveTheme])

  const handleAppearanceChange = useCallback((next: AppearanceSettings) => {
    setUrlThemeOverride(null)
    setAppearance((prev) => {
      if (next.defaultNavState !== prev.defaultNavState) {
        setNavState(next.defaultNavState)
      }
      if (next.defaultCanvasTone !== prev.defaultCanvasTone) {
        setCanvasTone(next.defaultCanvasTone)
      }
      return next
    })
  }, [])

  // 持久化提交快捷键偏好
  useEffect(() => {
    try {
      window.localStorage.setItem(SHORTCUT_STORAGE_KEY, submitShortcut)
    } catch {
      // ignore storage restriction
    }
  }, [submitShortcut])

  // 持久化音效设置（localStorage 既保存本机静音开关，也作首帧引导缓存）
  useEffect(() => {
    saveSoundSettings(soundSettings)
  }, [soundSettings])

  // 将服务端同步回来的跨端偏好应用到本地状态（保留本机静音开关，且不触发回声写回）
  const applyServerPreferencesRecord = useCallback(
    (rec: UserPreferencesRecord | null | undefined) => {
      if (!rec?.exists || !rec.preferences) {
        return
      }
      if (rec.version > 0 && rec.version < prefVersionRef.current) {
        return
      }
      prefVersionRef.current = Math.max(prefVersionRef.current, rec.version)
      const next = applyRemotePreferences(rec.preferences, {
        appearance: appearanceRef.current,
        sound: soundSettingsRef.current,
        submitShortcut: submitShortcutRef.current,
        language: localeRef.current,
      })
      lastSyncedPrefsRef.current = buildSyncedPreferencesSnapshot(
        next.appearance,
        next.sound,
        next.submitShortcut,
        next.language,
      )
      setAppearance((prev) =>
        JSON.stringify(prev) === JSON.stringify(next.appearance) ? prev : next.appearance,
      )
      setSoundSettings((prev) =>
        JSON.stringify(prev) === JSON.stringify(next.sound) ? prev : next.sound,
      )
      setSubmitShortcut((prev) => (prev === next.submitShortcut ? prev : next.submitShortcut))
      if (next.language && next.language !== localeRef.current) {
        const applied = setAppLocale(next.language)
        setLocaleState(applied)
      }
    },
    [],
  )

  // 当外观、默认音量/音效开关、提交快捷键或语言变更时，220ms 防抖写入服务端持久化并跨端广播
  // （仅切换本机静音 enabled 时快照相等，自动跳过上报）
  useEffect(() => {
    if (!prefsHydratedRef.current) {
      return
    }
    const snap = buildSyncedPreferencesSnapshot(appearance, soundSettings, submitShortcut, locale)
    if (lastSyncedPrefsRef.current && areSyncedPreferencesEqual(snap, lastSyncedPrefsRef.current)) {
      return
    }
    if (prefSaveTimerRef.current !== null) {
      window.clearTimeout(prefSaveTimerRef.current)
    }
    prefSaveTimerRef.current = window.setTimeout(() => {
      prefSaveTimerRef.current = null
      lastSyncedPrefsRef.current = snap
      void patchUserPreferences(snap)
        .then((saved) => {
          if (saved.version > prefVersionRef.current) {
            prefVersionRef.current = saved.version
          }
        })
        .catch(() => {
          // 离线或旧服务端暂不支持 /api/preferences 时静默降级，仍保留本机 localStorage
        })
    }, 220)
    return () => {
      if (prefSaveTimerRef.current !== null) {
        window.clearTimeout(prefSaveTimerRef.current)
        prefSaveTimerRef.current = null
      }
    }
  }, [appearance, soundSettings, submitShortcut, locale])

  useEffect(() => {
    const unlock = () => {
      unlockAudioContext()
    }
    // 捕获阶段持续兜底（不设 once），避免 macOS WKWebView 隐藏/休眠将 AudioContext 挂起后无法在后续手势中重新唤醒
    window.addEventListener('pointerdown', unlock, { capture: true, passive: true })
    window.addEventListener('keydown', unlock, { capture: true, passive: true })
    return () => {
      window.removeEventListener('pointerdown', unlock, true)
      window.removeEventListener('keydown', unlock, true)
    }
  }, [])

  // 全局轻提示 Toast 订阅（2.2s 自动淡出）
  useEffect(() => {
    let timer: number | null = null
    const unsub = subscribeToast((msg) => {
      setToast(msg)
      if (timer !== null) {
        window.clearTimeout(timer)
      }
      timer = window.setTimeout(() => {
        setToast((cur) => (cur?.id === msg.id ? null : cur))
      }, 2200)
    })
    return () => {
      unsub()
      if (timer !== null) {
        window.clearTimeout(timer)
      }
    }
  }, [])

  // 支持宿主（DSH 插件 / WebView / iframe）通过 postMessage 同步主题或变量
  useEffect(() => {
    const onMessage = (ev: MessageEvent) => {
      const data = ev.data
      if (!data || typeof data !== 'object') {
        return
      }
      if (data.type === 'askify:theme') {
        const t = data.theme
        if (t === 'sheet' || t === 'sepia' || t === 'darkroom') {
          setUrlThemeOverride(t)
        }
      } else if (data.type === 'askify:tokens' && data.tokens && typeof data.tokens === 'object') {
        const rootStyle = document.documentElement.style
        for (const [k, v] of Object.entries(data.tokens as Record<string, unknown>)) {
          if (k.startsWith('--askify-') && typeof v === 'string') {
            rootStyle.setProperty(k, v)
          }
        }
      }
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [])

  const refreshWorkspaces = useCallback(async () => {
    try {
      const wsList = await fetchWorkspaces()
      setWorkspaces(wsList)
    } catch {
      // 未配置工作区观测时静默忽略
    }
  }, [])

  const refreshRecentNotices = useCallback(async () => {
    setNoticesLoading(true)
    try {
      const res = await fetchNoticeList({ limit: 40 })
      setRecentNotices(res.notices)
      setNoticeUnreadCount(res.unread_count)
    } catch {
      // ignore transient network errors
    } finally {
      setNoticesLoading(false)
    }
  }, [])

  useEffect(() => {
    const id = window.setInterval(() => setQuietClockTick((v) => v + 1), 30_000)
    return () => window.clearInterval(id)
  }, [])

  const quietHoursActive = useMemo(() => {
    void quietClockTick
    return isQuietHoursActiveAt(mode.quiet_hours)
  }, [mode.quiet_hours, quietClockTick])

  const handleDrawerMarkRead = useCallback(async (id: string, read: boolean) => {
    try {
      const res = await markNoticeRead(id, read)
      setRecentNotices((prev) => updateNoticeReadInList(prev, id, Boolean(res.notice.read)))
      setNoticeUnreadCount(res.unread_count)
      setNoticeSyncTick((v) => v + 1)
    } catch (err) {
      emitToast(err instanceof Error ? err.message : i18nT('common.saveFailed'), 'negative')
    }
  }, [])

  const handleDrawerMarkAllRead = useCallback(async () => {
    try {
      const res = await markAllNoticesRead()
      setRecentNotices((prev) => markAllNoticesReadInList(prev))
      setNoticeUnreadCount(res.unread_count)
      setNoticeSyncTick((v) => v + 1)
    } catch (err) {
      emitToast(err instanceof Error ? err.message : i18nT('common.saveFailed'), 'negative')
    }
  }, [])

  const handleDrawerDeleteNotice = useCallback(async (id: string) => {
    try {
      const res = await deleteNotice(id)
      setRecentNotices((prev) => removeNoticeInList(prev, id))
      setNoticeUnreadCount(res.unread_count)
      setNoticeSyncTick((v) => v + 1)
    } catch (err) {
      emitToast(err instanceof Error ? err.message : i18nT('common.saveFailed'), 'negative')
    }
  }, [])

  // 全量同步服务端状态（用于首次加载、SSE 断线重连补齐、窗口回到前台静默对账）
  const syncAll = useCallback(
    async (isInitial: boolean) => {
      const now = Date.now()
      if (!isInitial && now - lastSyncAtRef.current < 1500) {
        return
      }
      lastSyncAtRef.current = now
      try {
        const [h, m, list, prefRec] = await Promise.all([
          fetchHealth(),
          fetchMode(),
          fetchItems('all'),
          fetchUserPreferences().catch(() => null),
        ])
        if (prefRec) {
          if (prefRec.exists) {
            if (
              (!prefsHydratedRef.current && isInitial) ||
              prefRec.version > prefVersionRef.current
            ) {
              applyServerPreferencesRecord(prefRec)
            }
          } else if (isInitial && !prefsHydratedRef.current) {
            const localSnap = buildSyncedPreferencesSnapshot(
              appearanceRef.current,
              soundSettingsRef.current,
              submitShortcutRef.current,
              localeRef.current,
            )
            lastSyncedPrefsRef.current = localSnap
            // 老用户首次升级：服务端为空且本机 localStorage 已有用户配置时，静默迁移上报为初始基线
            if (hasLocalBootstrapPreferences()) {
              void replaceUserPreferences(localSnap)
                .then((saved) => {
                  if (saved.version > prefVersionRef.current) {
                    prefVersionRef.current = saved.version
                  }
                })
                .catch(() => undefined)
            }
          }
          if (isInitial) {
            prefsHydratedRef.current = true
          }
        } else if (isInitial) {
          lastSyncedPrefsRef.current = buildSyncedPreferencesSnapshot(
            appearanceRef.current,
            soundSettingsRef.current,
            submitShortcutRef.current,
            localeRef.current,
          )
          prefsHydratedRef.current = true
        }
        if (isInitial || (h.workspace_count ?? 0) > 0) {
          void refreshWorkspaces()
          if (!isInitial) {
            setWorkspaceSyncTick((prev) => ({ version: prev.version + 1, workspaceIds: undefined }))
          }
        }
        if (h.ui_hash) {
          if (uiHashRef.current && uiHashRef.current !== h.ui_hash) {
            if (!composingRef.current) {
              window.location.reload()
              return
            }
            setUiUpdateAvailable(true)
          } else {
            uiHashRef.current = h.ui_hash
          }
        }
        setHealth(h)
        setMode(m)
        if (typeof h.unread_notice_count === 'number') {
          setNoticeUnreadCount(h.unread_notice_count)
        }
        void refreshRecentNotices()
        const sorted = sortItemsByQueue(list, m.queue)
        setItems(sorted)

        setSelectedId((prev) => {
          let nextId: string | null = null
          if (prev && sorted.some((it) => it.id === prev)) {
            nextId = prev
          } else {
            const firstPending = sorted.find((it) => it.status === 'pending')
            if (firstPending) {
              nextId = firstPending.id
            }
          }
          if (activeTabRef.current === 'workbench' && nextId !== prev) {
            const nextRoute: AppRoute = { tab: 'workbench', itemId: nextId }
            setNavHistory((hist) => replaceNavHistory(hist, nextRoute))
            syncBrowserUrl(nextRoute, true)
          }
          return nextId
        })
        setErrorMsg(null)
      } catch (err: unknown) {
        if (isInitial) {
          setErrorMsg(err instanceof Error ? err.message : i18nT('app.errConnectControlPlane'))
        }
      } finally {
        if (isInitial) {
          setLoading(false)
        }
      }
    },
    [applyServerPreferencesRecord, refreshRecentNotices, refreshWorkspaces, syncBrowserUrl],
  )

  // 初始数据加载
  useEffect(() => {
    void syncAll(true)
  }, [syncAll])

  // 窗口级 GPU 合成入场动效（播放结束后自动清除，避免常驻 transform 影响内部 fixed 弹窗定位）
  const [windowEntranceClass, setWindowEntranceClass] = useState<string>('')
  const windowEntranceTimerRef = useRef<number | null>(null)
  const triggerWindowEntrance = useCallback(
    (motionStyle?: string | null, platform?: string | null) => {
      const cls = resolveWindowEntranceClass(motionStyle, platform)
      if (!cls) {
        return
      }
      if (windowEntranceTimerRef.current !== null) {
        window.clearTimeout(windowEntranceTimerRef.current)
        windowEntranceTimerRef.current = null
      }
      setWindowEntranceClass('')
      window.requestAnimationFrame(() => {
        setWindowEntranceClass(cls)
        windowEntranceTimerRef.current = window.setTimeout(() => {
          setWindowEntranceClass('')
          windowEntranceTimerRef.current = null
        }, 280)
      })
    },
    [],
  )

  useEffect(() => {
    if (!isDesktopShell) {
      return
    }
    const qs = new URLSearchParams(window.location.search)
    const motion = qs.get('motion')
    if (motion) {
      triggerWindowEntrance(motion, qs.get('os'))
    }
    return () => {
      if (windowEntranceTimerRef.current !== null) {
        window.clearTimeout(windowEntranceTimerRef.current)
      }
    }
  }, [isDesktopShell, triggerWindowEntrance])

  // PWA 单窗复用（launch_handler: focus-existing）：外部系统通知唤起同源 URL 时直接聚焦当前窗口并切换目标条目
  useEffect(() => {
    installLaunchQueueHandler((target) => {
      if (target.itemId) {
        setSelectedId(target.itemId)
        setActiveTab('workbench')
        return
      }
      if (target.tab === 'settings') {
        setActiveTab('settings')
      } else if (target.tab === 'workbench') {
        setActiveTab('workbench')
      }
    })
  }, [])

  // 订阅桌面本地回环网关 SSE 控制事件：点击系统通知或弹窗时直接软导航聚焦条目/标签，免整页重载白屏
  useEffect(() => {
    if (!isDesktopShell) {
      return
    }
    const unsub = subscribeDesktopEvents((ev) => {
      if (ev.type === 'desktop.window_state') {
        if (typeof ev.maximised === 'boolean') {
          setWindowMaximised(ev.maximised)
        }
        return
      }
      if (ev.type === 'desktop.auth_updated') {
        void Promise.all([fetchDesktopStatus(), fetchAuthStatus().catch(() => null)]).then(
          ([st, nextAuth]) => {
            if (st) {
              setDesktopStatus(st)
            }
            if (nextAuth) {
              setAuthStatus(nextAuth)
              if (nextAuth.authenticated) {
                void syncAll(false)
                void refreshWorkspaces()
              }
            }
          },
        )
        return
      }
      if (ev.motion_style) {
        triggerWindowEntrance(ev.motion_style, ev.platform)
      }
      const action = resolveDesktopSoftEvent(ev)
      if (!action) {
        return
      }
      if (action.nextTab || action.focusItemId) {
        const targetTab = action.nextTab ?? activeTabRef.current
        navigateToRoute({
          tab: targetTab,
          itemId: action.focusItemId ?? (targetTab === 'workbench' ? selectedIdRef.current : null),
          wsId: targetTab === 'workspaces' ? wsRouteRef.current.wsId : undefined,
          wsSub: targetTab === 'workspaces' ? wsRouteRef.current.subTab : undefined,
        })
      }
      if (action.focusItemId && !itemsRef.current.some((it) => it.id === action.focusItemId)) {
        void syncAll(false)
      }
    })
    return unsub
  }, [isDesktopShell, syncAll, refreshWorkspaces, navigateToRoute, triggerWindowEntrance])

  // SSE workspace.updated 350ms 防抖合并：短时间内多次推送只做一次静默刷新
  const scheduleWorkspaceRefresh = useCallback(
    (changedIds?: string[]) => {
      if (changedIds && changedIds.length > 0) {
        if (pendingWsIdsRef.current !== null) {
          for (const id of changedIds) {
            if (id) {
              pendingWsIdsRef.current.add(id)
            }
          }
        }
      } else {
        pendingWsIdsRef.current = null
      }

      if (wsRefreshTimerRef.current !== null) {
        window.clearTimeout(wsRefreshTimerRef.current)
      }
      wsRefreshTimerRef.current = window.setTimeout(() => {
        wsRefreshTimerRef.current = null
        const merged = pendingWsIdsRef.current
        pendingWsIdsRef.current = new Set()
        const workspaceIds = merged && merged.size > 0 ? Array.from(merged) : undefined
        void refreshWorkspaces()
        setWorkspaceSyncTick((prev) => ({
          version: prev.version + 1,
          workspaceIds,
        }))
      }, 350)
    },
    [refreshWorkspaces],
  )

  useEffect(() => {
    return () => {
      if (wsRefreshTimerRef.current !== null) {
        window.clearTimeout(wsRefreshTimerRef.current)
        wsRefreshTimerRef.current = null
      }
    }
  }, [])

  // 首次切入工作区时向服务端拉取进行中的同步进度，避免中途打开或刷新看不到状态
  useEffect(() => {
    if (activeTab !== 'workspaces') {
      return
    }
    let cancelled = false
    void fetchWorkspaceSyncProgress()
      .then((res) => {
        if (!cancelled && res.items.length > 0) {
          setSyncProgressItems(res.items)
        }
      })
      .catch(() => {
        // ignore legacy server without /progress
      })
    return () => {
      cancelled = true
    }
  }, [activeTab])

  // 当全部进度均进入 done 终态且无报错时，停留 4.5 秒后自动淡出收起，保持看板干净
  useEffect(() => {
    if (syncProgressItems.length === 0) {
      return
    }
    const anyRunning = syncProgressItems.some((item) => isSyncProgressRunning(item))
    const anyError = syncProgressItems.some((item) => item.phase === 'error')
    if (anyRunning || anyError) {
      return
    }
    const timer = window.setTimeout(() => {
      setSyncProgressItems([])
    }, 4500)
    return () => window.clearTimeout(timer)
  }, [syncProgressItems])

  // SSE 实时推送订阅 + 重连自动补齐 + 服务端版本升级检测 + TanStack Query 精准失效
  useEffect(() => {
    const unsub = subscribeEvents(
      (ev) => {
        invalidateQueriesForServerEvent(appQueryClient, ev)
        if (ev.type === 'workspace.updated') {
          scheduleWorkspaceRefresh(ev.workspace?.workspace_ids)
          return
        }
        if (ev.type === 'task_source.sync_progress' && ev.sync_progress) {
          const progress = ev.sync_progress
          setSyncProgressItems((prev) => upsertSyncProgressEvent(prev, progress))
          return
        }
        if ((ev.type === 'notice.created' || ev.type === 'notice.updated') && ev.notice) {
          const n = ev.notice
          setRecentNotices((prev) => upsertNoticeInList(prev, n, 40))
          if (typeof ev.notice_unread_count === 'number') {
            setNoticeUnreadCount(ev.notice_unread_count)
          } else {
            setNoticeUnreadCount((prev) => prev + (ev.type === 'notice.created' ? 1 : 0))
          }
          setNoticeSyncTick((v) => v + 1)
          if (!ev.suppress_alert) {
            const prefix = n.project ? `[${n.project}] ` : ''
            const countBadge =
              n.occurrence_count && n.occurrence_count > 1 ? ` (×${n.occurrence_count})` : ''
            const detail = n.body ? ` · ${n.body}` : ''
            const tone =
              n.level === 'error' ? 'negative' : n.level === 'success' ? 'positive' : 'info'
            emitToast(`${prefix}${n.title}${countBadge}${detail}`, tone)
            if (claimSoundEvent(`notice:${n.id}:${n.occurrence_count ?? 1}`)) {
              playSoundCue(
                n.level === 'error' ? 'incoming_urgent' : 'incoming',
                soundSettingsRef.current,
                modeRef.current.sounds,
              )
            }
          }
          return
        }
        if (ev.type === 'notice.read') {
          if (ev.notice) {
            const readNotice = ev.notice
            setRecentNotices((prev) =>
              updateNoticeReadInList(prev, readNotice.id, Boolean(readNotice.read)),
            )
          } else if (ev.notice_id) {
            const noticeId = ev.notice_id
            setRecentNotices((prev) => updateNoticeReadInList(prev, noticeId, true))
          } else {
            setRecentNotices((prev) => markAllNoticesReadInList(prev))
          }
          if (typeof ev.notice_unread_count === 'number') {
            setNoticeUnreadCount(ev.notice_unread_count)
          }
          setNoticeSyncTick((v) => v + 1)
          return
        }
        if (ev.type === 'notice.deleted') {
          if (ev.notice_id) {
            const noticeId = ev.notice_id
            setRecentNotices((prev) => removeNoticeInList(prev, noticeId))
          } else {
            void refreshRecentNotices()
          }
          if (typeof ev.notice_unread_count === 'number') {
            setNoticeUnreadCount(ev.notice_unread_count)
          }
          setNoticeSyncTick((v) => v + 1)
          return
        }
        if (ev.type === 'mode.changed' && ev.mode) {
          const nextMode = ev.mode
          setMode(nextMode)
          setItems((prev) => sortItemsByQueue(prev, nextMode.queue))
          return
        }
        if (ev.type === 'preferences.updated' && ev.preferences) {
          applyServerPreferencesRecord(ev.preferences)
          return
        }
        if (
          ev.type === 'artifact.created' ||
          ev.type === 'artifact.updated' ||
          ev.type === 'artifact.deleted'
        ) {
          setArtifactSyncTick((v) => v + 1)
          return
        }
        if (ev.type === 'share.updated') {
          window.dispatchEvent(
            new CustomEvent('askify:share-updated', { detail: ev.share_item_id ?? '' }),
          )
          return
        }
        if ((ev.type === 'item.created' || ev.type === 'item.updated') && ev.item) {
          const incoming = ev.item
          setItems((prev) => upsertItem(prev, incoming, modeRef.current.queue))
          setArtifactSyncTick((v) => v + 1)

          if (ev.type === 'item.updated' && incoming.status !== 'pending') {
            setIncomingToast((cur) => (cur?.id === incoming.id ? null : cur))
          }

          if (ev.type === 'item.created' && incoming.status === 'pending') {
            const cue =
              incoming.escalated || incoming.priority === 'urgent' ? 'incoming_urgent' : 'incoming'
            if (!ev.suppress_alert && claimSoundEvent(`item:${incoming.id}`)) {
              playSoundCue(cue, soundSettingsRef.current, modeRef.current.sounds)
            }
            if (!ev.suppress_alert && !isDesktopShellRef.current) {
              dispatchWebItemNotification(
                {
                  id: incoming.id,
                  title: incoming.title,
                  summary: incoming.summary,
                  project: incoming.project,
                },
                (targetId) => {
                  setSelectedId(targetId)
                  setActiveTab('workbench')
                },
              )
            }
            const cur = itemsRef.current.find((it) => it.id === selectedIdRef.current)
            if (shouldAutoFocusIncoming(cur, composingRef.current)) {
              setSelectedId(incoming.id)
              setActiveTab('workbench')
            } else if (!isDesktopShellRef.current) {
              // 桌面端已由置顶弹窗 / 系统通知与托盘计数承接，仅纯 WebUI 展示页内轻提示胶囊
              setIncomingToastHovered(false)
              setIncomingToast(incoming)
            }
          }
        }
      },
      (connected, isReconnect) => {
        setSseConnected(connected)
        if (connected && isReconnect) {
          void syncAll(false)
        }
      },
      (hello) => {
        if (hello.ui_hash) {
          if (uiHashRef.current && uiHashRef.current !== hello.ui_hash) {
            if (!composingRef.current) {
              window.location.reload()
              return
            }
            setUiUpdateAvailable(true)
          } else {
            uiHashRef.current = hello.ui_hash
          }
        }
      },
    )
    return unsub
  }, [applyServerPreferencesRecord, refreshRecentNotices, syncAll, scheduleWorkspaceRefresh])

  // 标签页切回前台或网络恢复时静默补齐，彻底告别手动 F5 刷新
  useEffect(() => {
    const onResume = () => {
      if (document.visibilityState === 'visible') {
        unlockAudioContext()
        void syncAll(false)
      }
    }
    const onOnline = () => void syncAll(false)
    document.addEventListener('visibilitychange', onResume)
    window.addEventListener('focus', onResume)
    window.addEventListener('online', onOnline)
    return () => {
      document.removeEventListener('visibilitychange', onResume)
      window.removeEventListener('focus', onResume)
      window.removeEventListener('online', onOnline)
    }
  }, [syncAll])

  // 后端 FTS5 全文搜索防抖查询
  useEffect(() => {
    const q = searchQuery.trim()
    if (!q) {
      setSearchResults(null)
      return
    }
    const timer = window.setTimeout(() => {
      fetchItems('all', q, hostFilter || undefined)
        .then((res) => setSearchResults(res))
        .catch(() => setSearchResults([]))
    }, 180)
    return () => window.clearTimeout(timer)
  }, [searchQuery, hostFilter])

  // 历史记录列表采用自动续载流（每批 40 条 + 滚到底自动续载），兼顾丝滑滚动与 DOM 轻量化
  const HISTORY_BATCH_SIZE = 40
  const [historyVisibleCount, setHistoryVisibleCount] = useState(HISTORY_BATCH_SIZE)
  const historyScrollRef = useRef<HTMLDivElement | null>(null)
  const historySentinelRef = useRef<HTMLDivElement | null>(null)

  const filteredHistoryItems = useMemo(
    () => (searchResults ?? items).filter((it) => !hostFilter || it.host === hostFilter),
    [searchResults, items, hostFilter],
  )
  const visibleHistoryItems = useMemo(
    () => filteredHistoryItems.slice(0, historyVisibleCount),
    [filteredHistoryItems, historyVisibleCount],
  )

  useEffect(() => {
    void searchQuery
    void hostFilter
    setHistoryVisibleCount(HISTORY_BATCH_SIZE)
    historyScrollRef.current?.scrollTo({ top: 0 })
  }, [searchQuery, hostFilter])

  useEffect(() => {
    if (activeTab !== 'history' || historyVisibleCount >= filteredHistoryItems.length) {
      return
    }
    const sentinel = historySentinelRef.current
    const root = historyScrollRef.current
    if (!sentinel || !root || typeof IntersectionObserver === 'undefined') {
      return
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          setHistoryVisibleCount((prev) =>
            Math.min(filteredHistoryItems.length, prev + HISTORY_BATCH_SIZE),
          )
        }
      },
      { root, rootMargin: '220px 0px' },
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [activeTab, historyVisibleCount, filteredHistoryItems.length])

  const selectedItem = useMemo(
    () => items.find((it) => it.id === selectedId) ?? null,
    [items, selectedId],
  )
  const selectedItemRef = useRef(selectedItem)
  selectedItemRef.current = selectedItem
  const selectedItemId = selectedItem?.id ?? null

  // 切换条目时恢复或重置局部草稿状态
  useEffect(() => {
    void selectedItemId
    const cur = selectedItemRef.current
    setCompareAnnotatorTarget(null)
    if (!cur) {
      setWinnerId('')
      setStarredIds([])
      setEliminatedIds([])
      setComment('')
      setItemAnnotations([])
      return
    }
    if (cur.feedback) {
      setWinnerId(cur.feedback.winner ?? '')
      setStarredIds(cur.feedback.starred ?? [])
      setEliminatedIds(cur.feedback.eliminated ?? [])
      setComment(cur.feedback.comment ?? '')
      setItemAnnotations(cur.feedback.annotations ?? [])
    } else {
      setWinnerId(cur.candidates && cur.candidates.length === 1 ? cur.candidates[0].id : '')
      setStarredIds([])
      setEliminatedIds([])
      setComment('')
      setItemAnnotations([])
    }
  }, [selectedItemId])

  const handleSubmitFeedback = useCallback(
    async (feedback: Feedback) => {
      if (!selectedItem) {
        return
      }
      // 在任何 await 网络请求之前同步唤醒 AudioContext，避免 macOS WKWebView 异步回调脱离手势导致清零音效静音
      unlockAudioContext()
      setSubmitting(true)
      setErrorMsg(null)
      try {
        let finalFeedback: Feedback = feedback
        if (
          selectedItem.kind !== 'ask' &&
          itemAnnotations.length > 0 &&
          (!feedback.annotations || feedback.annotations.length === 0)
        ) {
          const normalized = reindexAnnotationsByAsset(itemAnnotations)
          const synthesizedAssets: MediaAsset[] = []
          if (attachSynthesized) {
            emitToast(t('imageAnnotator.synthesizingToast'))
            const byAsset = new Map<string, ImageAnnotation[]>()
            for (const box of normalized) {
              const k = box.asset_ref.trim().toLowerCase()
              const list = byAsset.get(k) ?? []
              list.push(box)
              byAsset.set(k, list)
            }
            for (const [key, boxes] of byAsset) {
              const cand = (selectedItem.candidates ?? []).find((c) => {
                const url = resolveCandidateUrl(selectedItem.id, c)
                return resolveCandidateAnnotationRef(c, url).toLowerCase() === key
              })
              const url = cand ? resolveCandidateUrl(selectedItem.id, cand) : ''
              if (!url) {
                continue
              }
              try {
                const file = await synthesizeAnnotatedImageFile(
                  url,
                  boxes,
                  boxes[0]?.asset_name || cand?.label || 'annotated.png',
                )
                if (!file) {
                  continue
                }
                const meta = await uploadBlobFile(file)
                synthesizedAssets.push(uploadedBlobToMediaAsset(meta, file.name))
              } catch {
                // Keep structured JSON coordinates even if synthesis fails
              }
            }
          }
          finalFeedback = {
            ...feedback,
            annotations: normalized,
            ...(synthesizedAssets.length > 0
              ? { attachments: [...(feedback.attachments ?? []), ...synthesizedAssets] }
              : {}),
          }
        }
        const updated = await submitFeedback(selectedItem.id, finalFeedback)
        const nextList = upsertItem(itemsRef.current, updated, modeRef.current.queue)
        setItems(nextList)
        setLastDecidedItem(updated)
        const nextId = selectNextItemAfterDecision(
          nextList,
          updated.id,
          modeRef.current.queue.auto_advance,
        )
        setSelectedId(nextId)
        const hasRemainingPending = nextList.some((it) => it.status === 'pending')
        if (nextId === null) {
          const nextKind = pickRandomCelebration(celebrationKind)
          setImmersive(false)
          setCelebrationKind(nextKind)
          setCelebrationCheer(pickRandomCheer())
          setCelebrationKey((k) => k + 1)
          playSoundCue('clear', soundSettingsRef.current, modeRef.current.sounds, false, nextKind)
        } else if (!hasRemainingPending) {
          playSoundCue('clear', soundSettingsRef.current, modeRef.current.sounds)
        } else {
          playSoundCue('step', soundSettingsRef.current, modeRef.current.sounds)
        }
      } catch (err: unknown) {
        setErrorMsg(err instanceof Error ? err.message : t('app.errSubmitFeedback'))
      } finally {
        setSubmitting(false)
      }
    },
    [attachSynthesized, selectedItem, celebrationKind, itemAnnotations, t],
  )

  const currentRoute = useMemo<AppRoute>(() => {
    if (activeTab === 'workbench') {
      return { tab: 'workbench', itemId: selectedId }
    }
    if (activeTab === 'workspaces') {
      return {
        tab: 'workspaces',
        wsId: wsRoute.wsId,
        wsSub: wsRoute.subTab,
      }
    }
    if (activeTab === 'artifacts') {
      return {
        tab: 'artifacts',
        artifactId: selectedArtifactId,
        artifactFolder: selectedArtifactFolder,
      }
    }
    return { tab: activeTab }
  }, [
    activeTab,
    selectedId,
    wsRoute.wsId,
    wsRoute.subTab,
    selectedArtifactId,
    selectedArtifactFolder,
  ])

  const resolvedWebLink = useMemo(
    () =>
      resolvePublicWebUrl(currentRoute, {
        origin: typeof window !== 'undefined' ? window.location.origin : '',
        isDesktopShell,
        desktopStatus,
      }),
    [currentRoute, isDesktopShell, desktopStatus],
  )

  const handleCopyWebLink = useCallback(() => {
    const label = resolvedWebLink.mappedToRemote
      ? t('app.toastCopiedRemoteLink')
      : resolvedWebLink.isLocalOnly && isDesktopShell
        ? t('app.toastCopiedLocalLink')
        : t('app.toastCopiedPageLink')
    void copyToClipboard(resolvedWebLink.url, label).then((ok) => {
      if (!ok) {
        return
      }
      setCopiedLink(true)
      if (copiedTimerRef.current !== null) {
        window.clearTimeout(copiedTimerRef.current)
      }
      copiedTimerRef.current = window.setTimeout(() => {
        setCopiedLink(false)
      }, 1800)
    })
  }, [resolvedWebLink, isDesktopShell, t])

  const handleOpenInBrowser = useCallback(() => {
    void openDesktopExternalURL(resolvedWebLink.url).then((ok) => {
      if (!ok) {
        window.open(resolvedWebLink.url, '_blank', 'noopener,noreferrer')
      }
    })
  }, [resolvedWebLink.url])

  const handleManualRefresh = useCallback(() => {
    setManualRefreshing(true)
    void syncAll(false)
      .then(() => {
        if (activeTabRef.current === 'workspaces') {
          setWorkspaceSyncTick((prev) => ({ version: prev.version + 1, workspaceIds: undefined }))
        } else if (activeTabRef.current === 'artifacts') {
          setArtifactSyncTick((v) => v + 1)
        }
        emitToast(t('app.toastRefreshed'), 'info')
      })
      .finally(() => {
        window.setTimeout(() => setManualRefreshing(false), 320)
      })
  }, [syncAll, t])

  const handleWindowAction = useCallback((action: DesktopMainWindowAction) => {
    void triggerDesktopMainWindowAction(action).then((ok) => {
      if (!ok && action === 'reload') {
        window.location.reload()
      }
    })
  }, [])

  const handleReleaseMemory = useCallback(() => {
    void releaseDesktopMemory('popup')
      .then((st) => {
        setDesktopStatus(st)
        emitToast(t('app.toastMemoryReleased'), 'positive')
      })
      .catch((err: unknown) => {
        emitToast(err instanceof Error ? err.message : t('app.errReleaseMemory'), 'negative')
      })
  }, [t])

  const handleSwitchDesktopProfile = useCallback(
    (profileName: string) => {
      setSwitchingProfile(true)
      void switchDesktopProfile(profileName)
        .then((st) => {
          setDesktopStatus(st)
          const matched = st.profiles?.find((p) => p.name === profileName || p.active)
          emitToast(
            t('settingsView.desktop.profiles.toastSwitched', {
              name: matched?.label || matched?.name || profileName,
            }),
            'positive',
          )
          window.setTimeout(() => window.location.reload(), 400)
        })
        .catch((err: unknown) => {
          emitToast(
            err instanceof Error
              ? err.message
              : t('settingsView.desktop.profiles.toastSwitchFailed'),
            'negative',
          )
        })
        .finally(() => {
          setSwitchingProfile(false)
        })
    },
    [t],
  )

  const handleCheckDesktopUpdate = useCallback(() => {
    void checkDesktopUpdate()
      .then((st) => {
        setDesktopStatus(st)
        const upd = st.update
        if (upd?.status === 'available' && upd.latest_version) {
          emitToast(
            t('app.toastDesktopUpdateAvailable', { version: upd.latest_version }),
            'positive',
          )
        } else if (upd?.status === 'up_to_date') {
          emitToast(t('app.toastDesktopUpToDate'), 'info')
        } else {
          emitToast(t('app.toastDesktopUpdateChecked'), 'info')
        }
      })
      .catch((err: unknown) => {
        emitToast(err instanceof Error ? err.message : t('app.errCheckDesktopUpdate'), 'negative')
      })
  }, [t])

  const breadcrumbs = useMemo<BreadcrumbSegment[]>(() => {
    if (activeTab === 'workbench') {
      const segs: BreadcrumbSegment[] = [
        {
          label: t('app.navWorkbench'),
          onClick: () => setQueueOpen(true),
        },
      ]
      if (selectedItem?.project) {
        segs.push({ label: selectedItem.project, mono: true })
      }
      if (selectedItem) {
        segs.push({ label: selectedItem.id, mono: true })
      } else {
        segs.push({ label: t('app.inboxZeroBreadcrumb') })
      }
      return segs
    }
    if (activeTab === 'history') {
      const segs: BreadcrumbSegment[] = [{ label: t('app.navHistory') }]
      if (hostFilter) {
        segs.push({ label: `@${hostFilter}`, mono: true })
      }
      return segs
    }
    if (activeTab === 'artifacts') {
      const segs: BreadcrumbSegment[] = [
        {
          label: t('app.navArtifacts'),
          onClick: () =>
            navigateToRoute({ tab: 'artifacts', artifactId: null, artifactFolder: undefined }),
        },
      ]
      if (selectedArtifactFolder) {
        if (selectedArtifactFolder === '__unfiled__') {
          segs.push({
            label: t('artifactLibrary.folders.unfiled'),
            onClick: () =>
              navigateToRoute({
                tab: 'artifacts',
                artifactId: null,
                artifactFolder: '__unfiled__',
              }),
          })
        } else {
          const parts = selectedArtifactFolder.split('/').filter(Boolean)
          parts.forEach((seg, idx) => {
            const subPath = parts.slice(0, idx + 1).join('/')
            segs.push({
              label: seg,
              mono: true,
              onClick: () =>
                navigateToRoute({
                  tab: 'artifacts',
                  artifactId: null,
                  artifactFolder: subPath,
                }),
            })
          })
        }
      }
      if (selectedArtifactId) {
        segs.push({ label: selectedArtifactId, mono: true })
      }
      return segs
    }
    if (activeTab === 'workspaces') {
      const subLabel: Record<WorkspaceSubTab, string> = {
        tasks: t('app.wsSubTasks'),
        roadmaps: t('app.wsSubRoadmaps'),
        specs: t('app.wsSubSpecs'),
        telemetry: t('app.wsSubTelemetry'),
      }
      const segs: BreadcrumbSegment[] = [
        {
          label: t('app.navWorkspaces'),
          onClick: () => navigateToRoute({ tab: 'workspaces', wsId: wsRoute.wsId, wsSub: 'tasks' }),
        },
      ]
      if (wsRoute.wsName || wsRoute.wsId) {
        segs.push({
          label: wsRoute.wsName || wsRoute.wsId || '',
          onClick: () => navigateToRoute({ tab: 'workspaces', wsId: wsRoute.wsId, wsSub: 'tasks' }),
        })
      }
      segs.push({ label: subLabel[wsRoute.subTab] ?? t('app.wsSubTasks') })
      return segs
    }
    if (activeTab === 'shares') {
      return [{ label: t('app.navShares') }]
    }
    if (activeTab === 'observability') {
      return [{ label: t('app.navObservability') }]
    }
    if (activeTab === 'profile') {
      return [{ label: t('profilePage.title') }]
    }
    return [{ label: t('app.navSettings') }]
  }, [
    activeTab,
    selectedItem,
    hostFilter,
    wsRoute,
    selectedArtifactId,
    selectedArtifactFolder,
    navigateToRoute,
    t,
  ])

  // 全局快捷键：Ctrl/Cmd+K 命令面板，Ctrl/Cmd+L 复制 Web 链接，Alt+←/→ 通用历史导航，
  // ? 快捷键面板，Q 队列抽屉，F 漫画沉浸，Esc 退出沉浸，A 快速通过，C / R 聚焦批注框
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing) {
        return
      }
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey) {
        const lower = e.key.toLowerCase()
        if (lower === 'k' && !runtimeEnv.embed) {
          e.preventDefault()
          setCommandPaletteOpen((v) => !v)
          return
        }
        if (lower === 'l' && !runtimeEnv.embed) {
          e.preventDefault()
          handleCopyWebLink()
          return
        }
        if (lower === 'b' && !runtimeEnv.embed) {
          e.preventDefault()
          setNavState((cur) =>
            cur === 'rail' ? 'expanded' : cur === 'expanded' ? 'hidden' : 'rail',
          )
          return
        }
      }
      if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
        if (e.key === 'ArrowLeft') {
          e.preventDefault()
          goBack()
          return
        }
        if (e.key === 'ArrowRight') {
          e.preventDefault()
          goForward()
          return
        }
      }
      if (e.ctrlKey || e.metaKey || e.altKey) {
        return
      }
      const target = e.target as HTMLElement | null
      const inEditable =
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      if (e.key === 'Escape' && immersive) {
        setImmersive(false)
        return
      }
      if (inEditable) {
        return
      }
      if (e.key === '?' || (e.shiftKey && e.key === '/')) {
        e.preventDefault()
        setShortcutModalOpen((v) => !v)
        return
      }
      if (activeTab !== 'workbench') {
        return
      }
      if (!runtimeEnv.embed && (e.key === 'q' || e.key === 'Q')) {
        e.preventDefault()
        setQueueOpen((v) => !v)
        return
      }
      if (!runtimeEnv.embed && (e.key === 'f' || e.key === 'F')) {
        e.preventDefault()
        setImmersive((v) => !v)
        return
      }
      if (selectedItem && selectedItem.status === 'pending' && selectedItem.kind !== 'ask') {
        if (e.key === 'c' || e.key === 'C' || e.key === 'r' || e.key === 'R') {
          e.preventDefault()
          decisionInputRef.current?.focus()
          return
        }
        if ((e.key === 'a' || e.key === 'A') && !submitting) {
          e.preventDefault()
          void handleSubmitFeedback({
            decision: 'approved',
            answered_by: 'human',
            winner: winnerId || undefined,
            starred: starredIds.length > 0 ? starredIds : undefined,
            eliminated: eliminatedIds.length > 0 ? eliminatedIds : undefined,
            comment: comment.trim() || undefined,
          })
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [
    immersive,
    activeTab,
    runtimeEnv.embed,
    selectedItem,
    submitting,
    winnerId,
    starredIds,
    eliminatedIds,
    comment,
    handleSubmitFeedback,
    handleCopyWebLink,
    goBack,
    goForward,
  ])

  // 漫画沉浸态下静止 2.5s 自动淡出 HUD
  useEffect(() => {
    if (!immersive) {
      setHudQuiet(false)
      return
    }
    let timer = window.setTimeout(() => setHudQuiet(true), 2200)
    const wake = () => {
      setHudQuiet(false)
      window.clearTimeout(timer)
      timer = window.setTimeout(() => setHudQuiet(true), 2200)
    }
    window.addEventListener('mousemove', wake)
    window.addEventListener('keydown', wake)
    return () => {
      window.clearTimeout(timer)
      window.removeEventListener('mousemove', wake)
      window.removeEventListener('keydown', wake)
    }
  }, [immersive])

  const pendingItems = useMemo(() => items.filter((it) => it.status === 'pending'), [items])
  const knownHosts = useMemo(() => {
    const set = new Set<string>()
    for (const it of items) {
      if (it.host) {
        set.add(it.host)
      }
    }
    return Array.from(set).sort()
  }, [items])

  const displayedQueue = useMemo(() => {
    const source = searchResults ?? items
    return filterQueueItems(source, queueStatusFilter, '').filter(
      (it) => !hostFilter || it.host === hostFilter,
    )
  }, [searchResults, items, queueStatusFilter, hostFilter])

  const cycleNavState = () => {
    setNavState((cur) => (cur === 'rail' ? 'expanded' : cur === 'expanded' ? 'hidden' : 'rail'))
  }

  useEffect(() => {
    setCachedShareDefaults(mode.share_defaults)
  }, [mode.share_defaults])

  const handleQuickRoutingMode = async (nextRouting: RoutingMode) => {
    if (nextRouting === mode.default_mode || savingMode) {
      return
    }
    setSavingMode(true)
    try {
      const updated = await updateMode({ ...mode, default_mode: nextRouting })
      setMode(updated)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('app.errSwitchRouting'))
    } finally {
      setSavingMode(false)
    }
  }

  const handleSaveModeConfig = async (next: ModeConfig) => {
    setSavingMode(true)
    try {
      const updated = await updateMode(next)
      setMode(updated)
      setItems((prev) => sortItemsByQueue(prev, updated.queue))
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('app.errSaveConfig'))
    } finally {
      setSavingMode(false)
    }
  }

  const toggleStar = (candId: string) => {
    setStarredIds((prev) =>
      prev.includes(candId) ? prev.filter((id) => id !== candId) : [...prev, candId],
    )
  }

  const toggleEliminate = (candId: string) => {
    setEliminatedIds((prev) =>
      prev.includes(candId) ? prev.filter((id) => id !== candId) : [...prev, candId],
    )
  }

  const renderPriorityBadge = (item: Item) => {
    if (item.escalated) {
      return (
        <span
          className="rounded px-1.5 py-0.5 text-[0.72rem] font-semibold"
          style={{ background: 'var(--askify-warning-bg)', color: 'var(--askify-warning)' }}
        >
          {t('app.badgeEscalated')}
        </span>
      )
    }
    if (item.priority === 'urgent') {
      return (
        <span
          className="rounded px-1.5 py-0.5 text-[0.72rem] font-semibold"
          style={{ background: 'var(--askify-negative-bg)', color: 'var(--askify-negative)' }}
        >
          {t('app.badgeUrgent')}
        </span>
      )
    }
    if (item.priority === 'high') {
      return (
        <span
          className="rounded px-1.5 py-0.5 text-[0.72rem] font-medium"
          style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
        >
          {t('app.badgeHigh')}
        </span>
      )
    }
    return null
  }

  const renderWorkbenchStage = () => {
    if (loading) {
      return (
        <div
          className="flex flex-1 items-center justify-center text-xs"
          style={{ color: 'var(--askify-muted)' }}
        >
          {t('app.connectingControlPlane')}
        </div>
      )
    }

    if (!selectedItem) {
      const doneCount = items.filter((it) => it.status !== 'pending').length
      const recentDone = lastDecidedItem ?? items.find((it) => it.status !== 'pending') ?? null
      return (
        <div
          className="relative flex flex-1 flex-col items-center justify-center gap-4 overflow-hidden px-6 text-center"
          style={{ background: 'var(--askify-canvas-well)' }}
        >
          <CelebrationFX
            kind={celebrationKind}
            triggerKey={celebrationKey}
            disabled={reducedMotion}
          />

          <div
            className="relative z-20 flex h-13 w-13 items-center justify-center rounded-full border"
            style={{ background: 'var(--askify-positive-bg)', borderColor: 'var(--askify-border)' }}
          >
            <CheckCircle2 className="h-6 w-6" style={{ color: 'var(--askify-positive)' }} />
          </div>
          <div className="relative z-20 space-y-1">
            <h2 className="text-base font-semibold" style={{ color: 'var(--askify-text)' }}>
              {lastDecidedItem ? t('app.allItemsHandled') : t('app.queueCleared')}
            </h2>
            <p
              className="max-w-md text-xs leading-relaxed"
              style={{ color: 'var(--askify-muted)' }}
            >
              {lastDecidedItem ? celebrationCheer : t('app.inboxZeroDesc')}
              {doneCount > 0 ? t('app.processedCountSuffix', { count: doneCount }) : ''}
            </p>
            <div className="pt-1">
              <button
                type="button"
                onClick={() => {
                  const nextKind = pickRandomCelebration(celebrationKind)
                  setCelebrationKind(nextKind)
                  setCelebrationCheer(pickRandomCheer())
                  setCelebrationKey((k) => k + 1)
                  playSoundCue(
                    'clear',
                    soundSettingsRef.current,
                    modeRef.current.sounds,
                    true,
                    nextKind,
                  )
                }}
                className="inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[0.79rem] transition-colors hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
                title={t('app.replayCelebrationTitle')}
              >
                <Sparkles className="h-3 w-3" style={{ color: 'var(--askify-accent)' }} />
                <span>
                  {celebrationKey > 0
                    ? t('app.replayCelebrationAgain', {
                        label: celebrationLabel(celebrationKind),
                      })
                    : t('app.playCelebration')}
                </span>
              </button>
            </div>
          </div>

          {recentDone && (
            <div
              className="relative z-20 flex w-full max-w-md flex-col gap-2 rounded-xl border p-3.5 text-left text-xs"
              style={{ background: 'var(--askify-surface)', borderColor: 'var(--askify-border)' }}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
                  {t('app.recentDonePrefix', { id: recentDone.id })}
                </span>
                {(() => {
                  const meta = itemStatusMeta(recentDone.status)
                  return (
                    <span
                      className="rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                      style={{ background: meta.bg, color: meta.fg }}
                    >
                      {meta.label}
                    </span>
                  )
                })()}
              </div>
              <div className="truncate font-medium" style={{ color: 'var(--askify-text)' }}>
                {recentDone.title}
              </div>
              {(() => {
                const summary = formatFeedbackSummary(recentDone.feedback)
                return summary ? (
                  <div className="truncate" style={{ color: 'var(--askify-muted)' }}>
                    {t('app.commentPrefix', { comment: summary })}
                  </div>
                ) : null
              })()}
              <div className="mt-1 flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={() => setSelectedId(recentDone.id)}
                  className="rounded-md border px-2.5 py-1 text-xs font-medium"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {t('app.reviewReceipt')}
                </button>
                {!runtimeEnv.embed && (
                  <button
                    type="button"
                    onClick={() => setActiveTab('history')}
                    className="rounded-md px-2.5 py-1 text-xs font-medium"
                    style={{
                      background: 'var(--askify-accent-soft)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    {t('app.openHistoryWithCount', { count: doneCount })}
                  </button>
                )}
              </div>
            </div>
          )}
        </div>
      )
    }

    if (selectedItem.kind === 'ask') {
      return (
        <AskCard
          item={selectedItem}
          initialQuestionId={
            askFocusTarget?.itemId === selectedItem.id ? askFocusTarget.questionId : null
          }
          submitting={submitting}
          submitShortcut={submitShortcut}
          isDesktopShell={isDesktopShell}
          canvasTone={canvasTone}
          onCanvasToneChange={setCanvasTone}
          onSubmit={handleSubmitFeedback}
          onComposingChange={setAskComposing}
          onJumpToTask={handleJumpToTask}
          onItemUpdated={(updated) =>
            setItems((prev) => upsertItem(prev, updated, modeRef.current.queue))
          }
        />
      )
    }

    if (backgroundSuspended && selectedItem.kind === 'prototype') {
      return (
        <div
          className="flex flex-1 items-center justify-center text-xs"
          style={{ color: 'var(--askify-muted)', background: 'var(--askify-canvas-well)' }}
        >
          {t('app.backgroundSuspendedPrototype')}
        </div>
      )
    }

    return (
      <>
        <Suspense fallback={<StageChunkFallback label={t('app.loadingCompareStage')} />}>
          <LazyCompareStage
            item={selectedItem}
            winnerId={winnerId}
            starredIds={starredIds}
            eliminatedIds={eliminatedIds}
            canvasTone={canvasTone}
            immersive={immersive}
            embed={runtimeEnv.embed}
            annotations={itemAnnotations}
            readOnlyAnnotations={selectedItem.status !== 'pending'}
            onAnnotateCandidate={(cand, url, assetRef) =>
              setCompareAnnotatorTarget({
                url,
                label: cand.label || cand.ref,
                assetRef,
                readOnly: selectedItem.status !== 'pending',
              })
            }
            onSelectWinner={setWinnerId}
            onToggleStar={toggleStar}
            onToggleEliminate={toggleEliminate}
            onCanvasToneChange={setCanvasTone}
            onToggleImmersive={() => setImmersive((v) => !v)}
            onInteractiveSubmit={
              selectedItem.status === 'pending'
                ? async (submission, cand) => {
                    await handleSubmitFeedback({
                      decision: submission.decision,
                      answered_by: 'human',
                      winner: cand.id || winnerId || undefined,
                      comment: submission.summary || comment.trim() || undefined,
                      data: submission.payload,
                    })
                  }
                : undefined
            }
            onSaveCandidateToArtifacts={async (cand) => {
              try {
                await createArtifact({
                  title: selectedItem.title || cand.label || cand.id,
                  description: selectedItem.summary || cand.note || undefined,
                  kind: 'html',
                  ref_type: cand.ref_type,
                  ref: cand.ref,
                  filename: cand.label || undefined,
                  project: selectedItem.project || undefined,
                  tags: ['micro-app'],
                })
                emitToast(t('prototype.savedToArtifactsToast'), 'positive')
              } catch (err: unknown) {
                emitToast(
                  err instanceof Error ? err.message : t('prototype.saveToArtifactsFailed'),
                  'negative',
                )
              }
            }}
          />
        </Suspense>
        <DecisionBar
          item={selectedItem}
          winnerId={winnerId}
          starredIds={starredIds}
          eliminatedIds={eliminatedIds}
          comment={comment}
          submitting={submitting}
          submitShortcut={submitShortcut}
          immersive={immersive}
          embed={runtimeEnv.embed}
          inputRef={decisionInputRef}
          onCommentChange={setComment}
          onSubmit={handleSubmitFeedback}
        />
        {compareAnnotatorTarget && (
          <ImageAnnotatorModal
            url={compareAnnotatorTarget.url}
            label={compareAnnotatorTarget.label}
            assetRef={compareAnnotatorTarget.assetRef}
            initialAnnotations={filterAnnotationsForAsset(
              itemAnnotations,
              compareAnnotatorTarget.assetRef,
            )}
            attachSynthesized={attachSynthesized}
            onAttachSynthesizedChange={setAttachSynthesized}
            readOnly={compareAnnotatorTarget.readOnly}
            onSave={(boxes, attach) => {
              setAttachSynthesized(attach)
              setItemAnnotations((prev) =>
                replaceAssetAnnotations(prev, compareAnnotatorTarget.assetRef, boxes),
              )
              emitToast(t('imageAnnotator.savedToast', { count: boxes.length }))
            }}
            onClose={() => setCompareAnnotatorTarget(null)}
          />
        )}
      </>
    )
  }

  const handleJumpToTask = useCallback(
    (ref: { workspace_id?: string; kind?: string; url?: string }) => {
      if (ref.workspace_id || ref.kind === 'builtin') {
        navigateToRoute({
          tab: 'workspaces',
          wsId: ref.workspace_id || '__builtin__',
          wsSub: 'tasks',
        })
        return
      }
      if (ref.url) {
        void openDesktopExternalURL(ref.url).then((ok) => {
          if (!ok) {
            window.open(ref.url, '_blank', 'noopener,noreferrer')
          }
        })
      }
    },
    [navigateToRoute],
  )

  const handleJumpToArtifactItem = useCallback(
    (itemId: string, questionId?: string) => {
      setAskFocusTarget(questionId ? { itemId, questionId } : null)
      navigateToRoute({ tab: 'workbench', itemId })
      if (!itemsRef.current.some((it) => it.id === itemId)) {
        void syncAll(false)
      }
    },
    [navigateToRoute, syncAll],
  )

  const handleMultiUserLogout = useCallback(() => {
    void logoutSession().finally(() => {
      setAuthStatus((prev) => (prev ? { ...prev, authenticated: false, user: undefined } : prev))
    })
  }, [])

  if (
    authStatus?.needs_mode_choice ||
    (authStatus?.auth_mode === 'multi-user' && !authStatus.authenticated)
  ) {
    return (
      <AuthGatePage
        authStatus={authStatus}
        isDesktopShell={isDesktopShell}
        desktopStatus={desktopStatus}
        onDesktopStatusUpdated={setDesktopStatus}
        onSwitchProfile={handleSwitchDesktopProfile}
        onAuthenticated={(user) => {
          setAuthStatus((prev) =>
            prev
              ? {
                  ...prev,
                  auth_mode: 'multi-user',
                  authenticated: true,
                  needs_setup: false,
                  needs_mode_choice: false,
                  user,
                }
              : {
                  auth_mode: 'multi-user',
                  needs_setup: false,
                  needs_mode_choice: false,
                  dingtalk_enabled: false,
                  authenticated: true,
                  user,
                },
          )
          void syncAll(false)
          void refreshWorkspaces()
        }}
        onSingleModeInitialized={() => {
          setAuthStatus({
            auth_mode: 'token',
            needs_setup: false,
            needs_mode_choice: false,
            dingtalk_enabled: false,
            authenticated: true,
          })
          void syncAll(false)
          void refreshWorkspaces()
        }}
      />
    )
  }

  // ?embed=1 无外框窄栏嵌入模式（DSH 插件 / WebView / IDE iframe）
  if (runtimeEnv.embed) {
    return (
      <div
        className="flex h-full flex-col overflow-hidden"
        style={{ background: 'var(--askify-surface)' }}
      >
        <div
          className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <div className="flex min-w-0 items-center gap-2">
            <span
              className="font-mono-tabular font-semibold"
              style={{ color: 'var(--askify-accent)' }}
            >
              askify
            </span>
            <SearchableSelect
              ariaLabel={t('app.embedSelectItemAria')}
              value={selectedId ?? ''}
              onChange={(v) => setSelectedId(v || null)}
              placeholder={t('app.embedNoPending')}
              searchPlaceholder={t('app.embedSearchPlaceholder')}
              emptyText={t('app.embedEmptyText')}
              disabled={items.length === 0}
              options={items.map((it) => ({
                value: it.id,
                label: `${it.status === 'pending' ? '● ' : '✓ '}${it.title}`,
                description:
                  [it.project, it.host ? `@${it.host}` : ''].filter(Boolean).join(' · ') ||
                  undefined,
                keywords: [it.id, it.project ?? '', it.host ?? '', it.kind],
              }))}
              triggerClassName="h-6 max-w-[220px]"
              popoverClassName="w-[min(90vw,320px)]"
            />
          </div>
          <span
            className="font-mono-tabular text-[0.79rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('app.embedPendingCount', { count: pendingItems.length })}
          </span>
        </div>
        {errorMsg && (
          <div
            className="border-b px-3 py-1.5 text-xs"
            style={{ background: 'var(--askify-negative-bg)', color: 'var(--askify-negative)' }}
          >
            {errorMsg}
          </div>
        )}
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">{renderWorkbenchStage()}</div>
        {toastPresence.mounted && toastPresence.value && (
          <div className="pointer-events-none fixed inset-x-0 bottom-14 z-50 flex justify-center px-4">
            <div
              role="status"
              data-motion-surface="toast-pill"
              data-motion-state={toastPresence.state}
              className="pointer-events-auto flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium shadow-sm"
              style={{
                background:
                  toastPresence.value.tone === 'negative'
                    ? 'var(--askify-negative-bg)'
                    : 'var(--askify-positive-bg)',
                borderColor:
                  toastPresence.value.tone === 'negative'
                    ? 'var(--askify-negative)'
                    : 'var(--askify-positive)',
                color:
                  toastPresence.value.tone === 'negative'
                    ? 'var(--askify-negative)'
                    : 'var(--askify-positive)',
              }}
            >
              <CheckCircle2 className="h-3.5 w-3.5" />
              <span>{toastPresence.value.text}</span>
            </div>
          </div>
        )}
      </div>
    )
  }

  const canGoBack = navHistory.index > 0
  const canGoForward = navHistory.index < navHistory.entries.length - 1

  const handleOpenPendingPopup = () => {
    const target =
      (selectedItem && selectedItem.status === 'pending' ? selectedItem : null) ??
      pendingItems.find((it) => it.kind === 'ask') ??
      pendingItems[0]
    if (!target) {
      return
    }
    void openDesktopItemPopup(target).then((ok) => {
      if (!ok) {
        emitToast(t('app.toastDesktopOutdatedPopup'), 'info')
      }
    })
  }

  const handleToggleSound = () => {
    const nextEnabled = !soundSettings.enabled
    const next = { ...soundSettings, enabled: nextEnabled }
    setSoundSettings(next)
    if (nextEnabled) {
      playSoundCue('step', next, modeRef.current.sounds, true)
      emitToast(t('app.toastSoundOn'), 'info')
    } else {
      emitToast(t('app.toastSoundMuted'), 'info')
    }
  }

  return (
    <div
      className={`flex h-screen flex-col overflow-hidden ${
        immersive && hudQuiet ? 'immersive-quiet' : ''
      } ${windowEntranceClass}`}
      style={{ background: 'var(--askify-ground)' }}
    >
      {/* Windows/Linux 无框非最大化桌面主窗：补齐四边与四角 8 方向缩放光标与原生拖拽缩放 */}
      <DesktopResizeEdges
        enabled={Boolean(
          isDesktopShell &&
            desktopStatus?.frameless_main &&
            desktopStatus?.platform !== 'darwin' &&
            !windowMaximised,
        )}
        onStartResize={(resizeAction) => {
          void handleWindowAction(resizeAction)
        }}
      />
      {/* 方案 B · 40px 无边框合一顶栏（桌面壳无边框时支持整条空白拖动、双击最大化与 1px 矢量窗口按钮） */}
      {!immersive && (
        <AppTopBar
          navState={navState}
          onCycleNavState={cycleNavState}
          canGoBack={canGoBack}
          canGoForward={canGoForward}
          onGoBack={goBack}
          onGoForward={goForward}
          onRefresh={handleManualRefresh}
          refreshing={manualRefreshing}
          showQueueButton={activeTab === 'workbench'}
          queueOpen={queueOpen}
          pendingCount={pendingItems.length}
          onToggleQueue={() => setQueueOpen((v) => !v)}
          breadcrumbs={breadcrumbs}
          publicWebUrl={resolvedWebLink.url}
          mappedToRemote={resolvedWebLink.mappedToRemote}
          copiedRecently={copiedLink}
          onCopyWebLink={handleCopyWebLink}
          onOpenInBrowser={handleOpenInBrowser}
          onOpenCommandPalette={() => setCommandPaletteOpen(true)}
          isDesktopShell={isDesktopShell}
          desktopStatus={desktopStatus}
          windowMaximised={windowMaximised}
          onWindowAction={handleWindowAction}
          onOpenPopup={handleOpenPendingPopup}
          routingMode={mode.default_mode}
          savingMode={savingMode}
          onChangeRoutingMode={(mKey) => void handleQuickRoutingMode(mKey)}
          soundEnabled={soundSettings.enabled}
          onToggleSound={handleToggleSound}
          noticeUnreadCount={noticeUnreadCount}
          noticeDrawerOpen={noticeDrawerOpen}
          quietHoursActive={quietHoursActive}
          onToggleNoticeDrawer={() => {
            setNoticeDrawerOpen((prev) => {
              const next = !prev
              if (next) void refreshRecentNotices()
              return next
            })
          }}
          onOpenShortcuts={() => setShortcutModalOpen(true)}
          sseConnected={sseConnected}
          onReleaseMemory={handleReleaseMemory}
          onCheckUpdate={handleCheckDesktopUpdate}
          onSwitchProfile={handleSwitchDesktopProfile}
          switchingProfile={switchingProfile}
          onOpenSettings={() => navigateToRoute({ tab: 'settings' })}
          locale={locale}
          onChangeLocale={handleChangeLocale}
        />
      )}

      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* 左侧三态导航栏 */}
        <aside
          data-motion-surface="sidebar-rail"
          className={`flex shrink-0 flex-col justify-between overflow-hidden pb-3 pt-1.5 ${
            navState === 'rail' ? 'w-[54px] items-center px-1.5' : 'w-[200px] px-2.5'
          } ${immersive || navState === 'hidden' ? 'hidden' : ''}`}
        >
          <nav className="flex w-full flex-col gap-1">
            {(() => {
              let activeTaskCount = 0
              let workspaceSourceCount = 0
              for (const ws of workspaces) {
                if (ws.source_mode === 'aggregate') {
                  continue
                }
                workspaceSourceCount += 1
                activeTaskCount += ws.active_tasks || 0
              }
              const tasksTooltipDetail = t('app.navTasksTooltip', {
                tasks: formatCompactCount(activeTaskCount).full,
                sources: workspaceSourceCount,
              })
              return (
                [
                  ['workbench', t('app.navWorkbench'), Inbox, pendingItems.length, null],
                  ['history', t('app.navHistory'), Clock, items.length, null],
                  ['artifacts', t('app.navArtifacts'), Layers, artifactTotal, null],
                  [
                    'workspaces',
                    t('app.navWorkspaces'),
                    ListTodo,
                    activeTaskCount,
                    tasksTooltipDetail,
                  ],
                  ['shares', t('app.navShares'), Share2, null, null],
                  ['settings', t('app.navSettings'), Settings, null, null],
                ] as const
              ).map(([tabKey, label, Icon, badge, customTitle]) => {
                const active = activeTab === tabKey
                const formattedBadge = badge !== null ? formatCompactCount(badge) : null
                const buttonTitle =
                  customTitle ??
                  (formattedBadge !== null ? `${label} (${formattedBadge.full})` : label)
                const badgeTitle = customTitle ?? formattedBadge?.full
                return (
                  <button
                    key={tabKey}
                    type="button"
                    title={buttonTitle}
                    onClick={() =>
                      navigateToRoute({
                        tab: tabKey,
                        itemId: tabKey === 'workbench' ? selectedId : null,
                        wsId: tabKey === 'workspaces' ? wsRoute.wsId : undefined,
                        wsSub: tabKey === 'workspaces' ? wsRoute.subTab : undefined,
                        artifactId: tabKey === 'artifacts' ? selectedArtifactId : null,
                      })
                    }
                    className={`relative flex h-8.5 items-center rounded-md text-[0.93rem] transition-colors ${
                      navState === 'rail'
                        ? 'mx-auto w-9.5 justify-center px-0'
                        : 'w-full justify-between px-2.5'
                    }`}
                    style={{
                      background: active ? 'var(--askify-active)' : 'transparent',
                      color: active ? 'var(--askify-text)' : 'var(--askify-muted)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    <span className="flex min-w-0 items-center gap-2.5">
                      <Icon className="h-4 w-4 shrink-0" />
                      {navState === 'expanded' && <span className="truncate">{label}</span>}
                    </span>
                    {navState === 'expanded' && formattedBadge !== null && (
                      <span
                        title={badgeTitle}
                        className="font-mono-tabular shrink-0 rounded-full px-1.5 text-[0.79rem]"
                        style={
                          badge && badge > 0
                            ? {
                                background: active
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-surface)',
                                color: active ? 'var(--askify-accent-fg)' : 'var(--askify-text)',
                                border: active ? 'none' : '1px solid var(--askify-border)',
                              }
                            : {
                                background: active ? 'var(--askify-surface)' : 'transparent',
                                color: 'var(--askify-muted)',
                                border: '1px solid var(--askify-border)',
                              }
                        }
                      >
                        {formattedBadge.display}
                      </span>
                    )}
                    {navState === 'rail' && tabKey === 'workbench' && pendingItems.length > 0 && (
                      <span
                        className="absolute right-1.5 top-1.5 h-1.5 w-1.5 rounded-full"
                        style={{ background: 'var(--askify-accent)' }}
                      />
                    )}
                  </button>
                )
              })
            })()}
          </nav>

          {/* 左下角仅在多用户模式下呈现轻量账号入口（VS Code 风格），单人模式保持留白清爽 */}
          {authStatus?.auth_mode === 'multi-user' &&
            authStatus.authenticated &&
            authStatus.user && (
              <div className="w-full pt-2">
                <SidebarAccountMenu
                  user={authStatus.user}
                  navState={navState}
                  onOpenProfile={() => navigateToRoute({ tab: 'profile' })}
                  onOpenTeamAdminSettings={() => {
                    setSettingsNavTarget((prev) => ({
                      sectionId: 'sec-team-admin',
                      seq: prev.seq + 1,
                    }))
                    navigateToRoute({ tab: 'settings' })
                  }}
                  onLogout={handleMultiUserLogout}
                />
              </div>
            )}
        </aside>

        {/* 右下主工作纸容器（方案 I 标志性 1px 细边圆角工作纸） */}
        <main
          className={`flex min-h-0 min-w-0 flex-1 overflow-hidden ${
            immersive ? 'p-0' : navState === 'hidden' ? 'px-2 pb-2 pt-0' : 'pb-2 pl-0 pr-2 pt-0'
          }`}
        >
          <div
            className={`flex min-h-0 flex-1 flex-col overflow-hidden ${
              immersive ? 'rounded-none border-0' : 'rounded-[14px] border'
            }`}
            style={{
              background: 'var(--askify-surface)',
              borderColor: 'var(--askify-border)',
            }}
          >
            {errorMsg && (
              <div
                className="flex items-center justify-between border-b px-4 py-1.5 text-xs"
                style={{
                  background: 'var(--askify-negative-bg)',
                  borderColor: 'var(--askify-border)',
                  color: 'var(--askify-negative)',
                }}
              >
                <span>{errorMsg}</span>
                <button type="button" onClick={() => setErrorMsg(null)} className="underline">
                  {t('common.close')}
                </button>
              </div>
            )}

            {uiUpdateAvailable && (
              <div
                className="flex items-center justify-between border-b px-4 py-1.5 text-xs"
                style={{
                  background: 'var(--askify-accent-soft)',
                  borderColor: 'var(--askify-border)',
                  color: 'var(--askify-accent)',
                }}
              >
                <span>{t('app.uiUpdateNotice')}</span>
                <button
                  type="button"
                  onClick={() => window.location.reload()}
                  className="font-semibold underline"
                >
                  {t('app.reloadNewUi')}
                </button>
              </div>
            )}

            {activeTab === 'artifacts' && (
              <Suspense fallback={<StageChunkFallback label={t('app.loadingArtifacts')} />}>
                <LazyArtifactLibraryView
                  externalArtifactId={artifactNavTarget.artifactId}
                  externalFolder={artifactNavTarget.artifactFolder}
                  externalNavSeq={artifactNavTarget.seq}
                  syncVersion={artifactSyncTick}
                  isDesktopShell={isDesktopShell}
                  desktopStatus={desktopStatus}
                  canvasTone={canvasTone}
                  onCanvasToneChange={setCanvasTone}
                  onSelectArtifactRoute={handleArtifactRouteChange}
                  onSelectFolderRoute={handleArtifactFolderChange}
                  onJumpToItem={handleJumpToArtifactItem}
                  onJumpToTask={handleJumpToTask}
                  onTotalChange={setArtifactTotal}
                />
              </Suspense>
            )}

            {activeTab === 'workspaces' && (
              <Suspense fallback={<StageChunkFallback label={t('app.loadingWorkspaces')} />}>
                <LazyWorkspaceView
                  workspaces={workspaces}
                  onRefreshWorkspaces={refreshWorkspaces}
                  workspaceVersion={workspaceSyncTick.version}
                  changedWorkspaceIds={workspaceSyncTick.workspaceIds}
                  syncProgressItems={syncProgressItems}
                  onDismissSyncProgress={(sourceId) =>
                    setSyncProgressItems((prev) =>
                      sourceId ? prev.filter((item) => item.source_id !== sourceId) : [],
                    )
                  }
                  externalWorkspaceId={wsNavTarget.wsId}
                  externalSubTab={wsNavTarget.subTab}
                  externalNavSeq={wsNavTarget.seq}
                  onRouteChange={handleWorkspaceRouteChange}
                  onJumpToItem={handleJumpToArtifactItem}
                  onJumpToArtifact={(artifactId) =>
                    navigateToRoute({ tab: 'artifacts', artifactId })
                  }
                  onOpenTaskSourcesSettings={() => {
                    setSettingsNavTarget((prev) => ({
                      sectionId: 'sec-task-sources',
                      seq: prev.seq + 1,
                    }))
                    navigateToRoute({ tab: 'settings' })
                  }}
                />
              </Suspense>
            )}

            {activeTab === 'shares' && (
              <Suspense fallback={<StageChunkFallback label={t('app.navShares')} />}>
                <LazyShareCenterView />
              </Suspense>
            )}

            {activeTab === 'observability' && (
              <Suspense fallback={<StageChunkFallback label={t('app.navObservability')} />}>
                {authStatus?.auth_mode === 'multi-user' && authStatus.user?.role !== 'admin' ? (
                  <div className="flex h-full items-center justify-center p-6">
                    <div
                      className="max-w-md space-y-3 rounded-xl border p-6 text-center"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      <h2 className="text-base font-semibold text-[var(--askify-text)]">
                        {t('observability.settingsCard.adminOnlyTitle')}
                      </h2>
                      <p className="text-xs leading-relaxed text-[var(--askify-muted)]">
                        {t('observability.settingsCard.adminOnlyDesc')}
                      </p>
                      <button
                        type="button"
                        onClick={() => navigateToRoute({ tab: 'workbench', itemId: selectedId })}
                        className="rounded-lg border px-3 py-1.5 text-xs font-medium"
                        style={{
                          borderColor: 'var(--askify-accent)',
                          background: 'var(--askify-accent-soft)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        {t('observability.settingsCard.backToWorkbench')}
                      </button>
                    </div>
                  </div>
                ) : (
                  <LazyObservabilityView
                    onBackToSettings={() => navigateToRoute({ tab: 'settings' })}
                  />
                )}
              </Suspense>
            )}

            {activeTab === 'settings' && (
              <Suspense fallback={<StageChunkFallback label={t('app.loadingSettings')} />}>
                <LazySettingsView
                  mode={mode}
                  health={health}
                  appearance={appearance}
                  effectiveTheme={effectiveTheme}
                  reducedMotion={reducedMotion}
                  submitShortcut={submitShortcut}
                  soundSettings={soundSettings}
                  saving={savingMode}
                  onSaveMode={handleSaveModeConfig}
                  onAppearanceChange={handleAppearanceChange}
                  onSubmitShortcutChange={setSubmitShortcut}
                  onSoundSettingsChange={setSoundSettings}
                  onRefreshWorkspaces={refreshWorkspaces}
                  workspaces={workspaces}
                  targetSectionId={settingsNavTarget.sectionId}
                  targetSectionSeq={settingsNavTarget.seq}
                  authStatus={authStatus}
                  onOpenProfile={() => navigateToRoute({ tab: 'profile' })}
                  onOpenObservability={() => navigateToRoute({ tab: 'observability' })}
                  onLogout={handleMultiUserLogout}
                />
              </Suspense>
            )}

            {activeTab === 'profile' && (
              <Suspense fallback={<StageChunkFallback label={t('app.loadingModule')} />}>
                {authStatus?.auth_mode === 'multi-user' && authStatus.user ? (
                  <LazyProfilePage
                    user={authStatus.user}
                    dingtalkEnabled={Boolean(authStatus.dingtalk_enabled)}
                    isDesktopShell={isDesktopShell}
                    onUserUpdated={(nextUser) =>
                      setAuthStatus((prev) => (prev ? { ...prev, user: nextUser } : prev))
                    }
                    onOpenSettings={() => navigateToRoute({ tab: 'settings' })}
                    onLogout={handleMultiUserLogout}
                  />
                ) : (
                  <div
                    className="flex min-h-0 flex-1 flex-col items-center justify-center gap-3 p-6 text-center text-xs"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    <p>{t('profilePage.singleUserUnavailable')}</p>
                    <button
                      type="button"
                      onClick={() => navigateToRoute({ tab: 'settings' })}
                      className="rounded-lg border px-3 py-1.5 text-xs font-medium"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      {t('profilePage.openSettingsBtn')}
                    </button>
                  </div>
                )}
              </Suspense>
            )}

            {activeTab === 'history' && (
              <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
                {/* 历史页二级 Tab：审阅历史 | 通知记录 */}
                <div
                  className="flex shrink-0 items-center justify-between gap-2 border-b px-4 py-2"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div
                    className="inline-flex rounded-lg p-0.5 text-xs"
                    style={{ background: 'var(--askify-raised)' }}
                  >
                    <button
                      type="button"
                      onClick={() => setHistorySubTab('items')}
                      className="inline-flex items-center gap-1.5 rounded-md px-3 py-1 font-medium transition-colors"
                      style={
                        historySubTab === 'items'
                          ? { background: 'var(--askify-surface)', color: 'var(--askify-text)' }
                          : { color: 'var(--askify-muted)' }
                      }
                    >
                      <span>{t('noticeCenter.historyTabReviews')}</span>
                      <span
                        className="font-mono-tabular text-[11px]"
                        style={{ color: 'var(--askify-muted)' }}
                        title={formatCompactCount(filteredHistoryItems.length).full}
                      >
                        {formatCompactCount(filteredHistoryItems.length).display}
                      </span>
                    </button>
                    <button
                      type="button"
                      onClick={() => setHistorySubTab('notices')}
                      className="inline-flex items-center gap-1.5 rounded-md px-3 py-1 font-medium transition-colors"
                      style={
                        historySubTab === 'notices'
                          ? { background: 'var(--askify-surface)', color: 'var(--askify-text)' }
                          : { color: 'var(--askify-muted)' }
                      }
                    >
                      <span>{t('noticeCenter.historyTabNotices')}</span>
                      {noticeUnreadCount > 0 && (
                        <span
                          className="rounded-full px-1.5 py-0.2 font-mono-tabular text-[10px] font-semibold"
                          style={{
                            background: 'var(--askify-accent-soft)',
                            color: 'var(--askify-accent)',
                          }}
                          title={formatCompactCount(noticeUnreadCount).full}
                        >
                          {formatCompactCount(noticeUnreadCount).display}
                        </span>
                      )}
                    </button>
                  </div>
                </div>

                {historySubTab === 'notices' ? (
                  <NoticeHistoryPanel
                    syncTick={noticeSyncTick}
                    onUnreadCountChange={setNoticeUnreadCount}
                    onToast={emitToast}
                  />
                ) : (
                  <>
                    <div
                      className="flex flex-wrap items-center gap-2 border-b px-4 py-3"
                      style={{ borderColor: 'var(--askify-border)' }}
                    >
                      <div className="relative min-w-[220px] flex-1">
                        <Search
                          className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
                          style={{ color: 'var(--askify-muted)' }}
                        />
                        <input
                          type="search"
                          value={searchQuery}
                          onChange={(e) => setSearchQuery(e.target.value)}
                          placeholder={t('app.historySearchPlaceholder')}
                          className="h-8 w-full rounded-md border pl-8 pr-3 text-xs outline-none"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        />
                      </div>
                      {knownHosts.length > 0 && (
                        <SearchableSelect
                          ariaLabel={t('app.filterHostAria')}
                          value={hostFilter}
                          onChange={setHostFilter}
                          placeholder={t('app.allHosts')}
                          searchPlaceholder={t('app.searchHostPlaceholder')}
                          emptyText={t('app.noMatchingHost')}
                          options={[
                            {
                              value: '',
                              label: t('app.allHosts'),
                              badge: t('app.globalBadge'),
                              pinned: true,
                              keywords: ['all', t('common.all')],
                            },
                            ...knownHosts.map((h) => ({
                              value: h,
                              label: h,
                            })),
                          ]}
                          triggerClassName="h-8 min-w-[140px] max-w-[220px]"
                          popoverClassName="w-[240px]"
                          align="right"
                        />
                      )}
                    </div>

                    <div ref={historyScrollRef} className="flex-1 overflow-y-auto">
                      {visibleHistoryItems.map((it) => (
                        <button
                          key={it.id}
                          type="button"
                          onClick={() => {
                            navigateToRoute({ tab: 'workbench', itemId: it.id })
                          }}
                          className="flex w-full items-center justify-between gap-4 border-b px-4 py-3 text-left transition-colors hover:opacity-90"
                          style={{
                            borderColor: 'var(--askify-rule)',
                            background:
                              it.id === selectedId ? 'var(--askify-accent-soft)' : 'transparent',
                          }}
                        >
                          <div className="min-w-0 flex-1">
                            <div className="flex flex-wrap items-center gap-2 text-[0.79rem]">
                              <span
                                className="font-mono-tabular"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {it.id}
                              </span>
                              {(() => {
                                const meta = itemStatusMeta(it.status)
                                return (
                                  <span
                                    className="rounded-full px-2 py-0.5 font-medium"
                                    style={{ background: meta.bg, color: meta.fg }}
                                  >
                                    {meta.label}
                                  </span>
                                )
                              })()}
                              {renderPriorityBadge(it)}
                              {it.project && (
                                <span
                                  className="font-mono-tabular"
                                  style={{ color: 'var(--askify-accent)' }}
                                >
                                  {it.project}
                                </span>
                              )}
                              {it.host && (
                                <span
                                  className="font-mono-tabular"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  @{it.host}
                                </span>
                              )}
                            </div>
                            <div
                              className="mt-1 truncate text-[0.96rem] font-medium"
                              style={{ color: 'var(--askify-text)' }}
                            >
                              {it.title}
                            </div>
                            {(() => {
                              const summary = formatFeedbackSummary(it.feedback)
                              return summary ? (
                                <div
                                  className="mt-0.5 truncate text-xs"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  {t('app.receiptPrefix', { comment: summary })}
                                </div>
                              ) : null
                            })()}
                          </div>
                          <span
                            className="font-mono-tabular shrink-0 text-[0.79rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {it.created_at.replace('T', ' ').slice(0, 16)}
                          </span>
                        </button>
                      ))}
                      {filteredHistoryItems.length > 0 && (
                        <div
                          ref={historySentinelRef}
                          className="flex items-center justify-center gap-2 py-4 text-xs"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {visibleHistoryItems.length < filteredHistoryItems.length ? (
                            <>
                              <span>{t('artifactLibrary.autoLoadMoreHint')}</span>
                              <button
                                type="button"
                                onClick={() =>
                                  setHistoryVisibleCount((prev) =>
                                    Math.min(
                                      filteredHistoryItems.length,
                                      prev + HISTORY_BATCH_SIZE,
                                    ),
                                  )
                                }
                                className="rounded-md border px-2 py-0.5 text-[0.74rem] transition-colors"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-surface)',
                                  color: 'var(--askify-text)',
                                }}
                              >
                                {t('artifactLibrary.loadMoreBatch')}
                              </button>
                            </>
                          ) : (
                            <span>
                              {t('artifactLibrary.allLoadedHint', {
                                total: filteredHistoryItems.length,
                              })}
                            </span>
                          )}
                        </div>
                      )}
                    </div>

                    {filteredHistoryItems.length > 0 && (
                      <div
                        className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t px-4 py-2 text-xs"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-muted)',
                        }}
                      >
                        <span className="font-mono-tabular text-[0.74rem]">
                          {t('artifactLibrary.loadedSummary', {
                            loaded: visibleHistoryItems.length,
                            total: filteredHistoryItems.length,
                          })}
                        </span>
                        <button
                          type="button"
                          onClick={() =>
                            historyScrollRef.current?.scrollTo({ top: 0, behavior: 'smooth' })
                          }
                          className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          <ArrowUp className="h-3.5 w-3.5" />
                          <span>{t('artifactLibrary.backToTop')}</span>
                        </button>
                      </div>
                    )}
                  </>
                )}
              </div>
            )}

            {activeTab === 'workbench' && (
              <div className="flex min-h-0 flex-1 overflow-hidden">
                {/* 可折叠多推送队列（默认收起，管理多 Agent 并发推送时一键展开） */}
                {!immersive && queueOpen && (
                  <section
                    className="flex w-68 shrink-0 flex-col border-r"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                    }}
                  >
                    <div
                      className="space-y-2 border-b p-3"
                      style={{ borderColor: 'var(--askify-border)' }}
                    >
                      <div className="flex items-center justify-between text-xs font-semibold">
                        <span>{t('app.pushQueue')}</span>
                        <span
                          className="font-mono-tabular text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {mode.queue.order}
                        </span>
                      </div>
                      <div
                        className="grid grid-cols-3 rounded-md border p-0.5 text-[0.79rem]"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                        }}
                      >
                        {(
                          [
                            ['pending', t('app.queueTabPending', { count: pendingItems.length })],
                            ['done', t('app.queueTabDone')],
                            ['all', t('common.all')],
                          ] as const
                        ).map(([fKey, label]) => (
                          <button
                            key={fKey}
                            type="button"
                            onClick={() => setQueueStatusFilter(fKey)}
                            className="rounded py-1 transition-colors"
                            style={{
                              background:
                                queueStatusFilter === fKey
                                  ? 'var(--askify-surface)'
                                  : 'transparent',
                              color:
                                queueStatusFilter === fKey
                                  ? 'var(--askify-text)'
                                  : 'var(--askify-muted)',
                              fontWeight: queueStatusFilter === fKey ? 600 : 400,
                            }}
                          >
                            {label}
                          </button>
                        ))}
                      </div>
                      <input
                        type="search"
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                        placeholder={t('app.queueSearchPlaceholder')}
                        className="h-7 w-full rounded border px-2 text-xs outline-none"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      />
                    </div>

                    <div className="flex-1 overflow-y-auto">
                      {displayedQueue.length === 0 ? (
                        <div
                          className="p-4 text-center text-xs"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t('app.queueEmptyFiltered')}
                        </div>
                      ) : (
                        displayedQueue.map((it) => {
                          const active = it.id === selectedId
                          return (
                            <button
                              key={it.id}
                              type="button"
                              onClick={() => navigateToRoute({ tab: 'workbench', itemId: it.id })}
                              className="block w-full border-b px-3.5 py-2.5 text-left transition-colors"
                              style={{
                                borderColor: 'var(--askify-rule)',
                                background: active ? 'var(--askify-accent-soft)' : 'transparent',
                              }}
                            >
                              <div className="mb-1 flex items-center justify-between gap-1 text-[0.79rem]">
                                <span
                                  className="font-mono-tabular truncate"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  {it.kind} · {it.id.slice(-3)}
                                </span>
                                <div className="flex items-center gap-1">
                                  {renderPriorityBadge(it)}
                                  {it.status !== 'pending' && (
                                    <span
                                      className="rounded px-1 text-[0.72rem]"
                                      style={{
                                        background: 'var(--askify-positive-bg)',
                                        color: 'var(--askify-positive)',
                                      }}
                                    >
                                      {it.status}
                                    </span>
                                  )}
                                </div>
                              </div>
                              <div
                                className="line-clamp-2 text-[0.93rem] font-medium leading-snug"
                                style={{ color: 'var(--askify-text)' }}
                              >
                                {it.title}
                              </div>
                              {(it.project || it.host) && (
                                <div
                                  className="font-mono-tabular mt-1 truncate text-[0.75rem]"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  {[it.project, it.host ? `@${it.host}` : '']
                                    .filter(Boolean)
                                    .join(' · ')}
                                </div>
                              )}
                            </button>
                          )
                        })
                      )}
                    </div>
                  </section>
                )}

                {/* 右侧核心画布 + 底部决策条 */}
                <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
                  {renderWorkbenchStage()}
                </div>
              </div>
            )}
          </div>
        </main>
      </div>

      {/* 不打断当前审阅的新消息轻提示胶囊（仅纯 WebUI 展示，7 秒自动淡出，悬停暂停） */}
      {incomingPresence.mounted && incomingPresence.value && (
        <output
          data-motion-surface="floating-banner"
          data-motion-state={incomingPresence.state}
          onMouseEnter={() => setIncomingToastHovered(true)}
          onMouseLeave={() => setIncomingToastHovered(false)}
          className="fixed bottom-16 right-4 z-50 flex max-w-sm items-center gap-3 rounded-xl border px-3.5 py-2.5 text-xs shadow-sm"
          style={{
            background: 'var(--askify-surface)',
            borderColor: 'var(--askify-accent)',
            color: 'var(--askify-text)',
          }}
        >
          <Sparkles className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-accent)' }} />
          <div className="min-w-0 flex-1">
            <div className="font-semibold">{t('app.incomingPushedTitle')}</div>
            <div className="truncate" style={{ color: 'var(--askify-muted)' }}>
              {incomingPresence.value.title}
            </div>
          </div>
          <button
            type="button"
            onClick={() => {
              if (incomingPresence.value) {
                navigateToRoute({ tab: 'workbench', itemId: incomingPresence.value.id })
              }
              setIncomingToast(null)
            }}
            className="shrink-0 rounded px-2 py-1 font-semibold"
            style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
          >
            {t('app.incomingView')}
          </button>
          <button
            type="button"
            onClick={() => setIncomingToast(null)}
            className="shrink-0 text-[0.79rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('app.incomingLater')}
          </button>
        </output>
      )}
      {/* 全局瞬时轻提示 Toast（复制成功等反馈） */}
      {toastPresence.mounted && toastPresence.value && (
        <div className="pointer-events-none fixed inset-x-0 bottom-16 z-50 flex justify-center px-4">
          <div
            role="status"
            data-motion-surface="toast-pill"
            data-motion-state={toastPresence.state}
            className="pointer-events-auto flex items-center gap-2 rounded-full border px-3.5 py-1.5 text-xs font-medium shadow-sm"
            style={{
              background:
                toastPresence.value.tone === 'negative'
                  ? 'var(--askify-negative-bg)'
                  : toastPresence.value.tone === 'positive'
                    ? 'var(--askify-positive-bg)'
                    : 'var(--askify-surface)',
              borderColor:
                toastPresence.value.tone === 'negative'
                  ? 'var(--askify-negative)'
                  : toastPresence.value.tone === 'positive'
                    ? 'var(--askify-positive)'
                    : 'var(--askify-border)',
              color:
                toastPresence.value.tone === 'negative'
                  ? 'var(--askify-negative)'
                  : toastPresence.value.tone === 'positive'
                    ? 'var(--askify-positive)'
                    : 'var(--askify-text)',
            }}
          >
            <CheckCircle2 className="h-3.5 w-3.5" />
            <span>{toastPresence.value.text}</span>
          </div>
        </div>
      )}

      {shortcutModalPresence.mounted && (
        <Suspense fallback={null}>
          <LazyShortcutModal
            open={shortcutModalOpen}
            submitShortcut={submitShortcut}
            onClose={() => setShortcutModalOpen(false)}
            onSubmitShortcutChange={setSubmitShortcut}
          />
        </Suspense>
      )}

      <NoticeCenterDrawer
        open={noticeDrawerOpen}
        notices={recentNotices}
        unreadCount={noticeUnreadCount}
        loading={noticesLoading}
        quietHoursActive={quietHoursActive}
        onClose={() => setNoticeDrawerOpen(false)}
        onMarkRead={(id, read) => void handleDrawerMarkRead(id, read)}
        onMarkAllRead={() => void handleDrawerMarkAllRead()}
        onDelete={(id) => void handleDrawerDeleteNotice(id)}
        onOpenHistory={() => {
          setHistorySubTab('notices')
          navigateToRoute({ tab: 'history' })
        }}
        onOpenQuietHoursSettings={() => {
          navigateToRoute({ tab: 'settings' })
          window.setTimeout(() => {
            document
              .getElementById('sec-quiet-hours')
              ?.scrollIntoView({ behavior: 'smooth', block: 'start' })
          }, 120)
        }}
      />

      <CommandPaletteModal
        open={commandPaletteOpen}
        onClose={() => setCommandPaletteOpen(false)}
        items={items}
        workspaces={workspaces}
        isDesktopShell={isDesktopShell}
        onNavigate={(route) => navigateToRoute(route)}
        onCopyWebLink={handleCopyWebLink}
        onOpenInBrowser={isDesktopShell ? handleOpenInBrowser : undefined}
        onRefresh={handleManualRefresh}
        onReleaseMemory={isDesktopShell ? handleReleaseMemory : undefined}
        onCheckUpdate={isDesktopShell ? handleCheckDesktopUpdate : undefined}
        onOpenShortcuts={() => setShortcutModalOpen(true)}
      />
    </div>
  )
}
