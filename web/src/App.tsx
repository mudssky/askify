import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowLeft,
  CheckCircle2,
  Clock,
  FolderTree,
  Inbox,
  Keyboard,
  ListFilter,
  PanelLeft,
  PictureInPicture2,
  Search,
  Server,
  Settings,
  Sparkles,
  Volume2,
  VolumeX,
  Wifi,
  WifiOff,
} from 'lucide-react'
import {
  fetchDesktopStatus,
  fetchHealth,
  fetchItems,
  fetchMode,
  fetchUserPreferences,
  fetchWorkspaces,
  fetchWorkspaceSyncProgress,
  notifyDesktopMainReady,
  openDesktopExternalURL,
  openDesktopItemPopup,
  patchUserPreferences,
  replaceUserPreferences,
  submitFeedback,
  subscribeDesktopEvents,
  subscribeEvents,
  syncDesktopThemeBestEffort,
  updateMode,
} from './lib/api'
import {
  applyRemotePreferences,
  areSyncedPreferencesEqual,
  buildSyncedPreferencesSnapshot,
  hasLocalBootstrapPreferences,
  SHORTCUT_STORAGE_KEY,
} from './lib/preferences'
import {
  applyAppearanceToDocument,
  getSystemPrefersDark,
  getSystemPrefersReducedMotion,
  loadAppearanceSettings,
  resolveEffectiveTheme,
  resolveReducedMotion,
  saveAppearanceSettings,
} from './lib/appearance'
import { emitToast, subscribeToast, type ToastMessage } from './lib/clipboard'
import { itemStatusMeta } from './lib/ask'
import {
  loadPersistedViewState,
  resolveDesktopSoftEvent,
  resolveInitialMainTab,
  savePersistedViewState,
  type MainViewTab,
} from './lib/viewState'
import {
  claimSoundEvent,
  loadSoundSettings,
  playSoundCue,
  saveSoundSettings,
  unlockAudioContext,
  type SoundSettings,
} from './lib/sound'
import {
  DEFAULT_MODE_CONFIG,
  filterQueueItems,
  parseRuntimeEnv,
  selectNextItemAfterDecision,
  shouldAutoFocusIncoming,
  sortItemsByQueue,
  upsertItem,
  type RuntimeEmbedEnv,
} from './lib/workbench'
import { isSyncProgressRunning, upsertSyncProgressEvent } from './lib/workspace'
import type {
  AppearanceSettings,
  CanvasWellTone,
  Feedback,
  HealthStatus,
  Item,
  ModeConfig,
  NavRailState,
  RoutingMode,
  SubmitShortcut,
  SyncProgressEvent,
  SyncedUserPreferences,
  ThemeName,
  UserPreferencesRecord,
  WorkspaceSummary,
} from './lib/types'
import { AskCard } from './components/AskCard'
import { SearchableSelect } from './components/SearchableSelect'
import {
  CelebrationFX,
  celebrationLabel,
  pickRandomCelebration,
  pickRandomCheer,
  type CelebrationKind,
} from './components/CelebrationFX'
import { DecisionBar } from './components/DecisionBar'

const LazyCompareStage = lazy(() =>
  import('./components/CompareStage').then((m) => ({ default: m.CompareStage })),
)
const LazyPopupView = lazy(() =>
  import('./components/PopupView').then((m) => ({ default: m.PopupView })),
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

function StageChunkFallback({ label = '正在加载模块…' }: { label?: string }) {
  return (
    <div
      className="flex min-h-0 flex-1 items-center justify-center text-xs"
      style={{ color: 'var(--ab-muted)' }}
    >
      {label}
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
  if (runtimeEnv.popup) {
    return (
      <Suspense fallback={<StageChunkFallback label="正在载入通知…" />}>
        <LazyPopupView runtimeEnv={runtimeEnv} />
      </Suspense>
    )
  }
  return <WorkbenchApp runtimeEnv={runtimeEnv} />
}

function WorkbenchApp({ runtimeEnv }: { runtimeEnv: RuntimeEmbedEnv }) {
  const [appearance, setAppearance] = useState<AppearanceSettings>(() => loadAppearanceSettings())
  const [systemDark, setSystemDark] = useState<boolean>(() => getSystemPrefersDark())
  const [systemReducedMotion, setSystemReducedMotion] = useState<boolean>(() =>
    getSystemPrefersReducedMotion(),
  )
  const [urlThemeOverride, setUrlThemeOverride] = useState<ThemeName | null>(
    () => runtimeEnv.initialTheme,
  )
  const [isDesktopShell, setIsDesktopShell] = useState(false)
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
  const [soundSettings, setSoundSettings] = useState<SoundSettings>(() => loadSoundSettings())
  // 方案 I 默认：54px 图标轨 + 队列默认收起，支持在外观设置中自定义启动默认侧栏形态
  const [navState, setNavState] = useState<NavRailState>(() => appearance.defaultNavState)
  const [queueOpen, setQueueOpen] = useState(false)
  const [activeTab, setActiveTab] = useState<MainTab>(() =>
    resolveInitialMainTab(
      runtimeEnv.initialTab,
      runtimeEnv.initialItemId,
      loadPersistedViewState(),
    ),
  )
  const [returnTab, setReturnTab] = useState<MainTab | null>(null)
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
  const [selectedId, setSelectedId] = useState<string | null>(runtimeEnv.initialItemId)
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
  const [askComposing, setAskComposing] = useState(false)
  const [canvasTone, setCanvasTone] = useState<CanvasWellTone>(() => appearance.defaultCanvasTone)
  const [submitting, setSubmitting] = useState(false)
  const [savingMode, setSavingMode] = useState(false)
  const [incomingToast, setIncomingToast] = useState<Item | null>(null)
  const [incomingToastHovered, setIncomingToastHovered] = useState(false)
  const [toast, setToast] = useState<ToastMessage | null>(null)
  const [shortcutModalOpen, setShortcutModalOpen] = useState(false)
  const [celebrationKind, setCelebrationKind] = useState<CelebrationKind>(() =>
    pickRandomCelebration(),
  )
  const [celebrationKey, setCelebrationKey] = useState(0)
  const [celebrationCheer, setCelebrationCheer] = useState<string>(() => pickRandomCheer())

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
  const prefsHydratedRef = useRef(false)
  const prefVersionRef = useRef(0)
  const lastSyncedPrefsRef = useRef<Required<SyncedUserPreferences> | null>(null)
  const prefSaveTimerRef = useRef<number | null>(null)
  const composingRef = useRef(false)
  composingRef.current = comment.trim().length > 0 || askComposing
  const isDesktopShellRef = useRef(isDesktopShell)
  isDesktopShellRef.current = isDesktopShell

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
    saveAppearanceSettings(appearance, effectiveTheme)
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
  const applyServerPreferencesRecord = useCallback((rec: UserPreferencesRecord | null | undefined) => {
    if (!rec || !rec.exists || !rec.preferences) {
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
    })
    lastSyncedPrefsRef.current = buildSyncedPreferencesSnapshot(
      next.appearance,
      next.sound,
      next.submitShortcut,
    )
    setAppearance((prev) =>
      JSON.stringify(prev) === JSON.stringify(next.appearance) ? prev : next.appearance,
    )
    setSoundSettings((prev) =>
      JSON.stringify(prev) === JSON.stringify(next.sound) ? prev : next.sound,
    )
    setSubmitShortcut((prev) => (prev === next.submitShortcut ? prev : next.submitShortcut))
  }, [])

  // 当外观、默认音量/音效开关或提交快捷键变更时，220ms 防抖写入服务端持久化并跨端广播
  // （仅切换本机静音 enabled 时快照相等，自动跳过上报）
  useEffect(() => {
    if (!prefsHydratedRef.current) {
      return
    }
    const snap = buildSyncedPreferencesSnapshot(appearance, soundSettings, submitShortcut)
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
  }, [appearance, soundSettings, submitShortcut])

  useEffect(() => {
    const unlock = () => {
      unlockAudioContext()
    }
    window.addEventListener('pointerdown', unlock, { once: true })
    window.addEventListener('keydown', unlock, { once: true })
    return () => {
      window.removeEventListener('pointerdown', unlock)
      window.removeEventListener('keydown', unlock)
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
      if (data.type === 'agent-bench:theme') {
        const t = data.theme
        if (t === 'sheet' || t === 'sepia' || t === 'darkroom') {
          setUrlThemeOverride(t)
        }
      } else if (data.type === 'agent-bench:tokens' && data.tokens && typeof data.tokens === 'object') {
        const rootStyle = document.documentElement.style
        for (const [k, v] of Object.entries(data.tokens as Record<string, unknown>)) {
          if (k.startsWith('--ab-') && typeof v === 'string') {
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

  // 全量同步服务端状态（用于首次加载、SSE 断线重连补齐、窗口回到前台静默对账）
  const syncAll = useCallback(async (isInitial: boolean) => {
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
          if (isInitial || prefRec.version > prefVersionRef.current) {
            applyServerPreferencesRecord(prefRec)
          }
        } else if (isInitial) {
          const localSnap = buildSyncedPreferencesSnapshot(
            appearanceRef.current,
            soundSettingsRef.current,
            submitShortcutRef.current,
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
      const sorted = sortItemsByQueue(list, m.queue)
      setItems(sorted)

      setSelectedId((prev) => {
        if (prev && sorted.some((it) => it.id === prev)) {
          return prev
        }
        const firstPending = sorted.find((it) => it.status === 'pending')
        if (firstPending) {
          return firstPending.id
        }
        // 无待办且未显式指定 ?item= 时保持 null，展示清爽的「待办队列已清零」态
        return null
      })
      setErrorMsg(null)
    } catch (err: unknown) {
      if (isInitial) {
        setErrorMsg(err instanceof Error ? err.message : '无法连接 agent-bench 控制面')
      }
    } finally {
      if (isInitial) {
        setLoading(false)
      }
    }
  }, [applyServerPreferencesRecord, refreshWorkspaces])

  // 初始数据加载
  useEffect(() => {
    void syncAll(true)
  }, [syncAll])

  // 订阅桌面本地回环网关 SSE 控制事件：点击系统通知或弹窗时直接软导航聚焦条目/标签，免整页重载白屏
  useEffect(() => {
    if (!isDesktopShell) {
      return
    }
    const unsub = subscribeDesktopEvents((ev) => {
      const action = resolveDesktopSoftEvent(ev)
      if (!action) {
        return
      }
      if (action.nextTab) {
        setActiveTab(action.nextTab)
      }
      if (action.focusItemId) {
        setSelectedId(action.focusItemId)
        if (!itemsRef.current.some((it) => it.id === action.focusItemId)) {
          void syncAll(false)
        }
      }
    })
    return unsub
  }, [isDesktopShell, syncAll])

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

  // SSE 实时推送订阅 + 重连自动补齐 + 服务端版本升级检测
  useEffect(() => {
    const unsub = subscribeEvents(
      (ev) => {
        if (ev.type === 'workspace.updated') {
          scheduleWorkspaceRefresh(ev.workspace?.workspace_ids)
          return
        }
        if (ev.type === 'task_source.sync_progress' && ev.sync_progress) {
          setSyncProgressItems((prev) => upsertSyncProgressEvent(prev, ev.sync_progress!))
          return
        }
        if (ev.type === 'notice.created' && ev.notice) {
          const n = ev.notice
          const prefix = n.project ? `[${n.project}] ` : ''
          const detail = n.body ? ` · ${n.body}` : ''
          const tone =
            n.level === 'error' ? 'negative' : n.level === 'success' ? 'positive' : 'info'
          emitToast(`${prefix}${n.title}${detail}`, tone)
          if (claimSoundEvent(`notice:${n.id}`)) {
            playSoundCue(
              n.level === 'error' ? 'incoming_urgent' : 'incoming',
              soundSettingsRef.current,
              modeRef.current.sounds,
            )
          }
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
        if ((ev.type === 'item.created' || ev.type === 'item.updated') && ev.item) {
          const incoming = ev.item
          setItems((prev) => upsertItem(prev, incoming, modeRef.current.queue))

          if (ev.type === 'item.updated' && incoming.status !== 'pending') {
            setIncomingToast((cur) => (cur?.id === incoming.id ? null : cur))
          }

          if (ev.type === 'item.created' && incoming.status === 'pending') {
            const cue =
              incoming.escalated || incoming.priority === 'urgent'
                ? 'incoming_urgent'
                : 'incoming'
            if (claimSoundEvent(`item:${incoming.id}`)) {
              playSoundCue(cue, soundSettingsRef.current, modeRef.current.sounds)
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
  }, [syncAll, scheduleWorkspaceRefresh])

  // 标签页切回前台或网络恢复时静默补齐，彻底告别手动 F5 刷新
  useEffect(() => {
    const onResume = () => {
      if (document.visibilityState === 'visible') {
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

  const selectedItem = useMemo(
    () => items.find((it) => it.id === selectedId) ?? null,
    [items, selectedId],
  )

  // 切换条目时恢复或重置局部草稿状态
  useEffect(() => {
    if (!selectedItem) {
      setWinnerId('')
      setStarredIds([])
      setEliminatedIds([])
      setComment('')
      return
    }
    if (selectedItem.feedback) {
      setWinnerId(selectedItem.feedback.winner ?? '')
      setStarredIds(selectedItem.feedback.starred ?? [])
      setEliminatedIds(selectedItem.feedback.eliminated ?? [])
      setComment(selectedItem.feedback.comment ?? '')
    } else {
      setWinnerId(
        selectedItem.candidates && selectedItem.candidates.length === 1
          ? selectedItem.candidates[0].id
          : '',
      )
      setStarredIds([])
      setEliminatedIds([])
      setComment('')
    }
  }, [selectedItem?.id])

  const handleSubmitFeedback = useCallback(
    async (feedback: Feedback) => {
      if (!selectedItem) {
        return
      }
      setSubmitting(true)
      setErrorMsg(null)
      try {
        const updated = await submitFeedback(selectedItem.id, feedback)
        const nextList = upsertItem(itemsRef.current, updated, modeRef.current.queue)
        setItems(nextList)
        setLastDecidedItem(updated)
        const nextId = selectNextItemAfterDecision(
          nextList,
          updated.id,
          modeRef.current.queue.auto_advance,
        )
        setSelectedId(nextId)
        if (nextId === null) {
          const nextKind = pickRandomCelebration(celebrationKind)
          setImmersive(false)
          setCelebrationKind(nextKind)
          setCelebrationCheer(pickRandomCheer())
          setCelebrationKey((k) => k + 1)
          playSoundCue('clear', soundSettingsRef.current, modeRef.current.sounds, false, nextKind)
        } else {
          playSoundCue('step', soundSettingsRef.current, modeRef.current.sounds)
        }
      } catch (err: unknown) {
        setErrorMsg(err instanceof Error ? err.message : '提交反馈失败')
      } finally {
        setSubmitting(false)
      }
    },
    [selectedItem, celebrationKind],
  )

  // 全局快捷键：? 快捷键面板，Q 队列抽屉，F 漫画沉浸，Esc 退出沉浸，A 快速通过，C / R 聚焦批注框
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) {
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
      if (e.altKey && e.key === 'ArrowLeft' && (returnTab || (selectedItem && selectedItem.status !== 'pending'))) {
        e.preventDefault()
        setActiveTab(returnTab ?? 'history')
        setReturnTab(null)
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
    returnTab,
    runtimeEnv.embed,
    selectedItem,
    submitting,
    winnerId,
    starredIds,
    eliminatedIds,
    comment,
    handleSubmitFeedback,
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

  const handleQuickRoutingMode = async (nextRouting: RoutingMode) => {
    if (nextRouting === mode.default_mode || savingMode) {
      return
    }
    setSavingMode(true)
    try {
      const updated = await updateMode({ ...mode, default_mode: nextRouting })
      setMode(updated)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '切换路由模式失败')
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
      setErrorMsg(err instanceof Error ? err.message : '保存配置失败')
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
          style={{ background: 'var(--ab-warning-bg)', color: 'var(--ab-warning)' }}
        >
          转人工
        </span>
      )
    }
    if (item.priority === 'urgent') {
      return (
        <span
          className="rounded px-1.5 py-0.5 text-[0.72rem] font-semibold"
          style={{ background: 'var(--ab-negative-bg)', color: 'var(--ab-negative)' }}
        >
          紧急
        </span>
      )
    }
    if (item.priority === 'high') {
      return (
        <span
          className="rounded px-1.5 py-0.5 text-[0.72rem] font-medium"
          style={{ background: 'var(--ab-accent-soft)', color: 'var(--ab-accent)' }}
        >
          高优
        </span>
      )
    }
    return null
  }

  const renderWorkbenchStage = () => {
    if (loading) {
      return (
        <div className="flex flex-1 items-center justify-center text-xs" style={{ color: 'var(--ab-muted)' }}>
          正在连接 agent-bench 控制面…
        </div>
      )
    }

    if (!selectedItem) {
      const doneCount = items.filter((it) => it.status !== 'pending').length
      const recentDone = lastDecidedItem ?? items.find((it) => it.status !== 'pending') ?? null
      return (
        <div
          className="relative flex flex-1 flex-col items-center justify-center gap-4 overflow-hidden px-6 text-center"
          style={{ background: 'var(--ab-canvas-well)' }}
        >
          <CelebrationFX
            kind={celebrationKind}
            triggerKey={celebrationKey}
            disabled={reducedMotion}
          />

          <div
            className="relative z-20 flex h-13 w-13 items-center justify-center rounded-full border"
            style={{ background: 'var(--ab-positive-bg)', borderColor: 'var(--ab-border)' }}
          >
            <CheckCircle2 className="h-6 w-6" style={{ color: 'var(--ab-positive)' }} />
          </div>
          <div className="relative z-20 space-y-1">
            <h2 className="text-base font-semibold" style={{ color: 'var(--ab-text)' }}>
              {lastDecidedItem ? '全部待办已处理完毕' : '待办队列已清零'}
            </h2>
            <p className="max-w-md text-xs leading-relaxed" style={{ color: 'var(--ab-muted)' }}>
              {lastDecidedItem ? celebrationCheer : '当前待审 0 条，新推送将通过实时通道自动到达并聚焦，无需手动刷新。'}
              {doneCount > 0 ? `（累计已处理 ${doneCount} 条）` : ''}
            </p>
            <div className="pt-1">
              <button
                type="button"
                onClick={() => {
                  const nextKind = pickRandomCelebration(celebrationKind)
                  setCelebrationKind(nextKind)
                  setCelebrationCheer(pickRandomCheer())
                  setCelebrationKey((k) => k + 1)
                  playSoundCue('clear', soundSettingsRef.current, modeRef.current.sounds, true, nextKind)
                }}
                className="inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[0.79rem] transition-colors hover:opacity-85"
                style={{
                  borderColor: 'var(--ab-border)',
                  background: 'var(--ab-surface)',
                  color: 'var(--ab-muted)',
                }}
                title="随机切换一种清零特效播放"
              >
                <Sparkles className="h-3 w-3" style={{ color: 'var(--ab-accent)' }} />
                <span>
                  {celebrationKey > 0
                    ? `换个特效再放一次（刚播放：${celebrationLabel(celebrationKind)}）`
                    : '放个清零特效 ✨'}
                </span>
              </button>
            </div>
          </div>

          {recentDone && (
            <div
              className="relative z-20 flex w-full max-w-md flex-col gap-2 rounded-xl border p-3.5 text-left text-xs"
              style={{ background: 'var(--ab-surface)', borderColor: 'var(--ab-border)' }}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
                  最近完成 · {recentDone.id}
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
              <div className="truncate font-medium" style={{ color: 'var(--ab-text)' }}>
                {recentDone.title}
              </div>
              {recentDone.feedback?.comment && (
                <div className="truncate" style={{ color: 'var(--ab-muted)' }}>
                  批注：{recentDone.feedback.comment}
                </div>
              )}
              <div className="mt-1 flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={() => setSelectedId(recentDone.id)}
                  className="rounded-md border px-2.5 py-1 text-xs font-medium"
                  style={{
                    borderColor: 'var(--ab-control)',
                    background: 'var(--ab-surface)',
                    color: 'var(--ab-text)',
                  }}
                >
                  回看此条回执
                </button>
                {!runtimeEnv.embed && (
                  <button
                    type="button"
                    onClick={() => setActiveTab('history')}
                    className="rounded-md px-2.5 py-1 text-xs font-medium"
                    style={{
                      background: 'var(--ab-accent-soft)',
                      color: 'var(--ab-accent)',
                    }}
                  >
                    打开历史检索 ({doneCount})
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
          submitting={submitting}
          submitShortcut={submitShortcut}
          isDesktopShell={isDesktopShell}
          canvasTone={canvasTone}
          onCanvasToneChange={setCanvasTone}
          onSubmit={handleSubmitFeedback}
          onComposingChange={setAskComposing}
        />
      )
    }

    if (backgroundSuspended && selectedItem.kind === 'prototype') {
      return (
        <div
          className="flex flex-1 items-center justify-center text-xs"
          style={{ color: 'var(--ab-muted)', background: 'var(--ab-canvas-well)' }}
        >
          后台轻载已暂挂原型预览，切回前台后将自动恢复…
        </div>
      )
    }

    return (
      <>
        <Suspense fallback={<StageChunkFallback label="正在加载对比舞台…" />}>
          <LazyCompareStage
            item={selectedItem}
            winnerId={winnerId}
            starredIds={starredIds}
            eliminatedIds={eliminatedIds}
            canvasTone={canvasTone}
            immersive={immersive}
            embed={runtimeEnv.embed}
            onSelectWinner={setWinnerId}
            onToggleStar={toggleStar}
            onToggleEliminate={toggleEliminate}
            onCanvasToneChange={setCanvasTone}
            onToggleImmersive={() => setImmersive((v) => !v)}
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
      </>
    )
  }

  // ?embed=1 无外框窄栏嵌入模式（DSH 插件 / WebView / IDE iframe）
  if (runtimeEnv.embed) {
    return (
      <div className="flex h-full flex-col overflow-hidden" style={{ background: 'var(--ab-surface)' }}>
        <div
          className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
        >
          <div className="flex min-w-0 items-center gap-2">
            <span className="font-mono-tabular font-semibold" style={{ color: 'var(--ab-accent)' }}>
              agent-bench
            </span>
            <SearchableSelect
              ariaLabel="选择待审条目"
              value={selectedId ?? ''}
              onChange={(v) => setSelectedId(v || null)}
              placeholder="暂无待办"
              searchPlaceholder="搜索条目标题、项目、ID…"
              emptyText="未找到匹配条目"
              disabled={items.length === 0}
              options={items.map((it) => ({
                value: it.id,
                label: `${it.status === 'pending' ? '● ' : '✓ '}${it.title}`,
                description: [it.project, it.host ? `@${it.host}` : ''].filter(Boolean).join(' · ') || undefined,
                keywords: [it.id, it.project ?? '', it.host ?? '', it.kind],
              }))}
              triggerClassName="h-6 max-w-[220px]"
              popoverClassName="w-[min(90vw,320px)]"
            />
          </div>
          <span className="font-mono-tabular text-[0.79rem]" style={{ color: 'var(--ab-muted)' }}>
            待审 {pendingItems.length}
          </span>
        </div>
        {errorMsg && (
          <div
            className="border-b px-3 py-1.5 text-xs"
            style={{ background: 'var(--ab-negative-bg)', color: 'var(--ab-negative)' }}
          >
            {errorMsg}
          </div>
        )}
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">{renderWorkbenchStage()}</div>
        {toast && (
          <div
            role="status"
            className="fixed bottom-14 left-1/2 z-50 flex -translate-x-1/2 items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium shadow-sm"
            style={{
              background:
                toast.tone === 'negative' ? 'var(--ab-negative-bg)' : 'var(--ab-positive-bg)',
              borderColor:
                toast.tone === 'negative' ? 'var(--ab-negative)' : 'var(--ab-positive)',
              color: toast.tone === 'negative' ? 'var(--ab-negative)' : 'var(--ab-positive)',
            }}
          >
            <CheckCircle2 className="h-3.5 w-3.5" />
            <span>{toast.text}</span>
          </div>
        )}
      </div>
    )
  }

  const gridColsClass =
    immersive || navState === 'hidden'
      ? 'grid-cols-1'
      : navState === 'rail'
        ? 'grid-cols-[54px_1fr]'
        : 'grid-cols-[200px_1fr]'

  const gridRowsClass = immersive ? 'grid-rows-1' : 'grid-rows-[46px_1fr]'

  return (
    <div
      className={`grid h-screen overflow-hidden transition-[grid-template-columns] duration-150 ${gridColsClass} ${gridRowsClass} ${
        immersive && hudQuiet ? 'immersive-quiet' : ''
      }`}
      style={{ background: 'var(--ab-ground)' }}
    >
      {/* 左上 Brand 角 */}
      <div
        className={`flex items-center overflow-hidden whitespace-nowrap ${
          navState === 'rail' ? 'justify-center px-0' : 'gap-2.5 px-3.5'
        } ${immersive || navState === 'hidden' ? 'hidden' : ''}`}
      >
        <div
          className="font-mono-tabular flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-[0.79rem] font-semibold"
          style={{ background: 'var(--ab-accent)', color: 'var(--ab-accent-fg)' }}
        >
          ab
        </div>
        {navState === 'expanded' && (
          <span className="text-[0.96rem] font-semibold tracking-tight" style={{ color: 'var(--ab-text)' }}>
            agent-bench
          </span>
        )}
      </div>

      {/* 顶部功能栏 */}
      <header
        className={`flex items-center justify-between gap-2 overflow-hidden px-3 ${
          immersive ? 'hidden' : ''
        }`}
      >
        <div className="flex min-w-0 items-center gap-2">
          <button
            type="button"
            onClick={cycleNavState}
            title="切换侧栏（图标轨 ↔ 完整展开 ↔ 隐藏）"
            className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2 text-xs transition-colors"
            style={{
              borderColor: 'var(--ab-border)',
              background: 'var(--ab-surface)',
              color: 'var(--ab-muted)',
            }}
          >
            <PanelLeft className="h-3.5 w-3.5" />
            {navState === 'hidden' && <span>侧栏</span>}
          </button>

          {activeTab === 'workbench' &&
            (returnTab !== null || (selectedItem && selectedItem.status !== 'pending')) && (
              <button
                type="button"
                onClick={() => {
                  setActiveTab(returnTab ?? 'history')
                  setReturnTab(null)
                }}
                title="返回历史检索（快捷键 Alt+←）"
                className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium transition-colors hover:opacity-90"
                style={{
                  borderColor: 'var(--ab-accent)',
                  background: 'var(--ab-accent-soft)',
                  color: 'var(--ab-accent)',
                }}
              >
                <ArrowLeft className="h-3.5 w-3.5" />
                <span>返回历史检索</span>
              </button>
            )}

          {activeTab === 'workbench' && (
            <button
              type="button"
              onClick={() => setQueueOpen((v) => !v)}
              title="展开 / 收起推送队列（快捷键 Q）"
              className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs transition-colors"
              style={{
                borderColor: queueOpen ? 'transparent' : 'var(--ab-border)',
                background: queueOpen ? 'var(--ab-accent-soft)' : 'var(--ab-surface)',
                color: queueOpen ? 'var(--ab-accent)' : 'var(--ab-text)',
                fontWeight: queueOpen ? 600 : 500,
              }}
            >
              <ListFilter className="h-3.5 w-3.5" />
              <span>队列</span>
              <span
                className="font-mono-tabular rounded-full px-1.5 py-0 text-[0.79rem]"
                style={{
                  background: pendingItems.length > 0 ? 'var(--ab-accent)' : 'var(--ab-raised)',
                  color: pendingItems.length > 0 ? 'var(--ab-accent-fg)' : 'var(--ab-muted)',
                }}
              >
                {pendingItems.length}
              </span>
              <kbd className="font-mono-tabular hidden text-[0.72rem] opacity-55 sm:inline">Q</kbd>
            </button>
          )}

          {selectedItem?.host && activeTab === 'workbench' && (
            <span
              className="font-mono-tabular hidden items-center gap-1 rounded px-2 py-0.5 text-[0.79rem] md:inline-flex"
              style={{
                background: 'var(--ab-surface)',
                border: '1px solid var(--ab-border)',
                color: 'var(--ab-muted)',
              }}
              title="来源工作机"
            >
              <Server className="h-3 w-3" />
              {selectedItem.host}
            </span>
          )}
        </div>

        <div className="flex items-center gap-2">
          {/* 桌面端一键唤起/切回居中弹窗处理待办 */}
          {isDesktopShell && pendingItems.length > 0 && (
            <button
              type="button"
              onClick={() => {
                const target =
                  (selectedItem && selectedItem.status === 'pending' ? selectedItem : null) ??
                  pendingItems.find((it) => it.kind === 'ask') ??
                  pendingItems[0]
                if (!target) {
                  return
                }
                void openDesktopItemPopup(target).then((ok) => {
                  if (!ok) {
                    emitToast(
                      '当前桌面端版本较旧，请先在系统托盘右键「检查桌面端更新」升级后再唤起弹窗',
                      'info',
                    )
                  }
                })
              }}
              title="将当前待审项（优先提问）直接以桌面居中置顶弹窗打开"
              className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-[0.82rem] font-medium transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--ab-accent)',
                background: 'var(--ab-accent-soft)',
                color: 'var(--ab-accent)',
              }}
            >
              <PictureInPicture2 className="h-3.5 w-3.5" />
              <span>弹窗处理 ({pendingItems.length})</span>
            </button>
          )}

          {/* 顶栏三态决策路由快捷切换 */}
          <div
            className="hidden items-center rounded-md border p-0.5 text-[0.82rem] sm:inline-flex"
            style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
            title="切换决策路由模式"
          >
            {(
              [
                ['manual', '人工'],
                ['auto', '自动'],
                ['supervisor', '托管'],
              ] as const
            ).map(([mKey, label]) => {
              const active = mode.default_mode === mKey
              return (
                <button
                  key={mKey}
                  type="button"
                  disabled={savingMode}
                  onClick={() => void handleQuickRoutingMode(mKey)}
                  className="rounded px-2 py-0.5 transition-colors"
                  style={{
                    background: active ? 'var(--ab-accent-soft)' : 'transparent',
                    color: active ? 'var(--ab-accent)' : 'var(--ab-muted)',
                    fontWeight: active ? 600 : 400,
                  }}
                >
                  {label}
                </button>
              )
            })}
          </div>

          {/* 提示音效一键静音 / 开启 */}
          <button
            type="button"
            onClick={() => {
              const nextEnabled = !soundSettings.enabled
              const next = { ...soundSettings, enabled: nextEnabled }
              setSoundSettings(next)
              if (nextEnabled) {
                playSoundCue('step', next, modeRef.current.sounds, true)
                emitToast('已开启提示音效', 'info')
              } else {
                emitToast('已静音提示音效', 'info')
              }
            }}
            title={soundSettings.enabled ? '提示音效已开启（点击静音）' : '提示音效已静音（点击开启）'}
            aria-label={soundSettings.enabled ? '静音提示音效' : '开启提示音效'}
            className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors"
            style={{
              borderColor: 'var(--ab-border)',
              background: soundSettings.enabled ? 'var(--ab-surface)' : 'var(--ab-raised)',
              color: soundSettings.enabled ? 'var(--ab-accent)' : 'var(--ab-muted)',
            }}
          >
            {soundSettings.enabled ? <Volume2 className="h-3.5 w-3.5" /> : <VolumeX className="h-3.5 w-3.5" />}
          </button>

          {/* 快捷键速查入口（? 键呼出） */}
          <button
            type="button"
            onClick={() => setShortcutModalOpen(true)}
            title="快捷键速查（按 ? 键）"
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[0.79rem] transition-colors"
            style={{
              borderColor: 'var(--ab-border)',
              background: 'var(--ab-surface)',
              color: 'var(--ab-muted)',
            }}
          >
            <Keyboard className="h-3.5 w-3.5" />
            <kbd className="font-mono-tabular hidden sm:inline">?</kbd>
          </button>

          {/* SSE 连接状态灯 */}
          <span
            className="font-mono-tabular inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[0.79rem]"
            style={{
              borderColor: 'var(--ab-border)',
              background: 'var(--ab-surface)',
              color: sseConnected ? 'var(--ab-positive)' : 'var(--ab-muted)',
            }}
            title={sseConnected ? 'SSE 实时通道已连接' : 'SSE 连接断开，正在重连'}
          >
            {sseConnected ? <Wifi className="h-3 w-3" /> : <WifiOff className="h-3 w-3" />}
            <span className="hidden lg:inline">{sseConnected ? '实时' : '重连'}</span>
          </span>
        </div>
      </header>

      {/* 左侧三态导航栏 */}
      <aside
        className={`flex flex-col justify-between overflow-hidden pb-3 pt-2 ${
          navState === 'rail' ? 'items-center px-1.5' : 'px-2.5'
        } ${immersive || navState === 'hidden' ? 'hidden' : ''}`}
      >
        <nav className="flex w-full flex-col gap-1">
          {(
            [
              ['workbench', '审阅比选', Inbox, pendingItems.length] as const,
              ['history', '历史检索', Clock, items.length] as const,
              ...(workspaces.length > 0
                ? ([['workspaces', '工作区观测', FolderTree, workspaces.length]] as const)
                : []),
              ['settings', '路由与设置', Settings, 0] as const,
            ]
          ).map(([tabKey, label, Icon, badge]) => {
            const active = activeTab === tabKey
            return (
              <button
                key={tabKey}
                type="button"
                title={label}
                onClick={() => {
                  setReturnTab(null)
                  setActiveTab(tabKey)
                }}
                className={`relative flex h-8.5 items-center rounded-md text-[0.93rem] transition-colors ${
                  navState === 'rail'
                    ? 'mx-auto w-9.5 justify-center px-0'
                    : 'w-full justify-between px-2.5'
                }`}
                style={{
                  background: active ? 'var(--ab-active)' : 'transparent',
                  color: active ? 'var(--ab-text)' : 'var(--ab-muted)',
                  fontWeight: active ? 600 : 400,
                }}
              >
                <span className="flex items-center gap-2.5">
                  <Icon className="h-4 w-4 shrink-0" />
                  {navState === 'expanded' && <span>{label}</span>}
                </span>
                {navState === 'expanded' && badge > 0 && (
                  <span
                    className="font-mono-tabular rounded-full px-1.5 text-[0.79rem]"
                    style={{
                      background: active ? 'var(--ab-accent)' : 'var(--ab-surface)',
                      color: active ? 'var(--ab-accent-fg)' : 'var(--ab-text)',
                      border: active ? 'none' : '1px solid var(--ab-border)',
                    }}
                  >
                    {badge}
                  </span>
                )}
                {navState === 'rail' && tabKey === 'workbench' && pendingItems.length > 0 && (
                  <span
                    className="absolute right-1.5 top-1.5 h-1.5 w-1.5 rounded-full"
                    style={{ background: 'var(--ab-accent)' }}
                  />
                )}
              </button>
            )
          })}
        </nav>

        {/* 左下皮肤一键切换（含跟随系统） */}
        <div
          className={`flex items-center justify-center gap-1.5 rounded-lg border p-1.5 ${
            navState === 'rail' ? 'flex-col' : 'flex-row'
          }`}
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
          title="切换工作台皮肤"
        >
          {(
            [
              ['sheet', '清爽工作纸', '#ffffff'],
              ['sepia', '护眼暖米', '#f1ece2'],
              ['darkroom', '暗房深灰', '#15181d'],
            ] as const
          ).map(([tKey, label, swatch]) => {
            const active = appearance.themeMode === tKey
            return (
              <button
                key={tKey}
                type="button"
                title={label}
                aria-label={label}
                onClick={() => {
                  setUrlThemeOverride(null)
                  setAppearance((prev) => ({ ...prev, themeMode: tKey }))
                }}
                className="h-4.5 w-4.5 rounded-full border-2 transition-transform hover:scale-105"
                style={{
                  background: swatch,
                  borderColor: active ? 'var(--ab-accent)' : 'var(--ab-control)',
                }}
              />
            )
          })}
          <button
            type="button"
            title="跟随系统明暗"
            aria-label="跟随系统明暗"
            onClick={() => {
              setUrlThemeOverride(null)
              setAppearance((prev) => ({ ...prev, themeMode: 'system' }))
            }}
            className="h-4.5 w-4.5 rounded-full border-2 transition-transform hover:scale-105"
            style={{
              background: 'linear-gradient(135deg, #ffffff 50%, #15181d 50%)',
              borderColor:
                appearance.themeMode === 'system' ? 'var(--ab-accent)' : 'var(--ab-control)',
            }}
          />
        </div>
      </aside>

      {/* 右下主工作纸容器（方案 I 标志性 1px 细边圆角工作纸） */}
      <main
        className={`flex min-h-0 min-w-0 overflow-hidden ${
          immersive
            ? 'p-0'
            : navState === 'hidden'
              ? 'px-2 pb-2 pt-0'
              : 'pb-2 pl-0 pr-2 pt-0'
        }`}
      >
        <div
          className={`flex min-h-0 flex-1 flex-col overflow-hidden ${
            immersive ? 'rounded-none border-0' : 'rounded-[14px] border'
          }`}
          style={{
            background: 'var(--ab-surface)',
            borderColor: 'var(--ab-border)',
          }}
        >
          {errorMsg && (
            <div
              className="flex items-center justify-between border-b px-4 py-1.5 text-xs"
              style={{
                background: 'var(--ab-negative-bg)',
                borderColor: 'var(--ab-border)',
                color: 'var(--ab-negative)',
              }}
            >
              <span>{errorMsg}</span>
              <button type="button" onClick={() => setErrorMsg(null)} className="underline">
                关闭
              </button>
            </div>
          )}

          {uiUpdateAvailable && (
            <div
              className="flex items-center justify-between border-b px-4 py-1.5 text-xs"
              style={{
                background: 'var(--ab-accent-soft)',
                borderColor: 'var(--ab-border)',
                color: 'var(--ab-accent)',
              }}
            >
              <span>检测到服务端已更新新版界面，提交完当前内容后可立即加载。</span>
              <button
                type="button"
                onClick={() => window.location.reload()}
                className="font-semibold underline"
              >
                立即加载新版
              </button>
            </div>
          )}

          {activeTab === 'workspaces' && (
            <Suspense fallback={<StageChunkFallback label="正在加载工作区观测台…" />}>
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
              />
            </Suspense>
          )}

          {activeTab === 'settings' && (
            <Suspense fallback={<StageChunkFallback label="正在加载设置页…" />}>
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
              />
            </Suspense>
          )}

          {activeTab === 'history' && (
            <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
              <div
                className="flex flex-wrap items-center gap-2 border-b px-4 py-3"
                style={{ borderColor: 'var(--ab-border)' }}
              >
                <div className="relative min-w-[220px] flex-1">
                  <Search
                    className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
                    style={{ color: 'var(--ab-muted)' }}
                  />
                  <input
                    type="search"
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="SQLite FTS5 全文检索（标题、批注、项目、机器名、会话上下文）…"
                    className="h-8 w-full rounded-md border pl-8 pr-3 text-xs outline-none"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  />
                </div>
                {knownHosts.length > 0 && (
                  <SearchableSelect
                    ariaLabel="按来源机器筛选"
                    value={hostFilter}
                    onChange={setHostFilter}
                    placeholder="全部机器"
                    searchPlaceholder="搜索来源机器名…"
                    emptyText="未找到匹配机器"
                    options={[
                      {
                        value: '',
                        label: '全部机器',
                        badge: '全局',
                        pinned: true,
                        keywords: ['all', '全部'],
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

              <div className="flex-1 overflow-y-auto">
                {(searchResults ?? items)
                  .filter((it) => !hostFilter || it.host === hostFilter)
                  .map((it) => (
                    <button
                      key={it.id}
                      type="button"
                      onClick={() => {
                        setSelectedId(it.id)
                        setReturnTab('history')
                        setActiveTab('workbench')
                      }}
                      className="flex w-full items-center justify-between gap-4 border-b px-4 py-3 text-left transition-colors hover:opacity-90"
                      style={{
                        borderColor: 'var(--ab-rule)',
                        background:
                          it.id === selectedId ? 'var(--ab-accent-soft)' : 'transparent',
                      }}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2 text-[0.79rem]">
                          <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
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
                            <span className="font-mono-tabular" style={{ color: 'var(--ab-accent)' }}>
                              {it.project}
                            </span>
                          )}
                          {it.host && (
                            <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
                              @{it.host}
                            </span>
                          )}
                        </div>
                        <div className="mt-1 truncate text-[0.96rem] font-medium" style={{ color: 'var(--ab-text)' }}>
                          {it.title}
                        </div>
                        {it.feedback?.comment && (
                          <div className="mt-0.5 truncate text-xs" style={{ color: 'var(--ab-muted)' }}>
                            回执：{it.feedback.comment}
                          </div>
                        )}
                      </div>
                      <span className="font-mono-tabular shrink-0 text-[0.79rem]" style={{ color: 'var(--ab-muted)' }}>
                        {it.created_at.replace('T', ' ').slice(0, 16)}
                      </span>
                    </button>
                  ))}
              </div>
            </div>
          )}

          {activeTab === 'workbench' && (
            <div className="flex min-h-0 flex-1 overflow-hidden">
              {/* 可折叠多推送队列（默认收起，管理多 Agent 并发推送时一键展开） */}
              {!immersive && queueOpen && (
                <section
                  className="flex w-68 shrink-0 flex-col border-r"
                  style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
                >
                  <div className="space-y-2 border-b p-3" style={{ borderColor: 'var(--ab-border)' }}>
                    <div className="flex items-center justify-between text-xs font-semibold">
                      <span>推送队列</span>
                      <span className="font-mono-tabular text-[0.79rem]" style={{ color: 'var(--ab-muted)' }}>
                        {mode.queue.order}
                      </span>
                    </div>
                    <div
                      className="grid grid-cols-3 rounded-md border p-0.5 text-[0.79rem]"
                      style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
                    >
                      {(
                        [
                          ['pending', `待审 (${pendingItems.length})`],
                          ['done', '已完成'],
                          ['all', '全部'],
                        ] as const
                      ).map(([fKey, label]) => (
                        <button
                          key={fKey}
                          type="button"
                          onClick={() => setQueueStatusFilter(fKey)}
                          className="rounded py-1 transition-colors"
                          style={{
                            background: queueStatusFilter === fKey ? 'var(--ab-surface)' : 'transparent',
                            color: queueStatusFilter === fKey ? 'var(--ab-text)' : 'var(--ab-muted)',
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
                      placeholder="搜索标题 / 批注 / 项目…"
                      className="h-7 w-full rounded border px-2 text-xs outline-none"
                      style={{
                        borderColor: 'var(--ab-control)',
                        background: 'var(--ab-surface)',
                        color: 'var(--ab-text)',
                      }}
                    />
                  </div>

                  <div className="flex-1 overflow-y-auto">
                    {displayedQueue.length === 0 ? (
                      <div className="p-4 text-center text-xs" style={{ color: 'var(--ab-muted)' }}>
                        当前筛选下没有条目
                      </div>
                    ) : (
                      displayedQueue.map((it) => {
                        const active = it.id === selectedId
                        return (
                          <button
                            key={it.id}
                            type="button"
                            onClick={() => setSelectedId(it.id)}
                            className="block w-full border-b px-3.5 py-2.5 text-left transition-colors"
                            style={{
                              borderColor: 'var(--ab-rule)',
                              background: active ? 'var(--ab-accent-soft)' : 'transparent',
                            }}
                          >
                            <div className="mb-1 flex items-center justify-between gap-1 text-[0.79rem]">
                              <span className="font-mono-tabular truncate" style={{ color: 'var(--ab-muted)' }}>
                                {it.kind} · {it.id.slice(-3)}
                              </span>
                              <div className="flex items-center gap-1">
                                {renderPriorityBadge(it)}
                                {it.status !== 'pending' && (
                                  <span
                                    className="rounded px-1 text-[0.72rem]"
                                    style={{
                                      background: 'var(--ab-positive-bg)',
                                      color: 'var(--ab-positive)',
                                    }}
                                  >
                                    {it.status}
                                  </span>
                                )}
                              </div>
                            </div>
                            <div
                              className="line-clamp-2 text-[0.93rem] font-medium leading-snug"
                              style={{ color: 'var(--ab-text)' }}
                            >
                              {it.title}
                            </div>
                            {(it.project || it.host) && (
                              <div
                                className="font-mono-tabular mt-1 truncate text-[0.75rem]"
                                style={{ color: 'var(--ab-muted)' }}
                              >
                                {[it.project, it.host ? `@${it.host}` : ''].filter(Boolean).join(' · ')}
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

      {/* 不打断当前审阅的新消息轻提示胶囊（仅纯 WebUI 展示，7 秒自动淡出，悬停暂停） */}
      {!isDesktopShell && incomingToast && (
        <div
          onMouseEnter={() => setIncomingToastHovered(true)}
          onMouseLeave={() => setIncomingToastHovered(false)}
          className="fixed bottom-16 right-4 z-50 flex max-w-sm items-center gap-3 rounded-xl border px-3.5 py-2.5 text-xs shadow-sm"
          style={{
            background: 'var(--ab-surface)',
            borderColor: 'var(--ab-accent)',
            color: 'var(--ab-text)',
          }}
        >
          <Sparkles className="h-4 w-4 shrink-0" style={{ color: 'var(--ab-accent)' }} />
          <div className="min-w-0 flex-1">
            <div className="font-semibold">新推送已入队</div>
            <div className="truncate" style={{ color: 'var(--ab-muted)' }}>
              {incomingToast.title}
            </div>
          </div>
          <button
            type="button"
            onClick={() => {
              setSelectedId(incomingToast.id)
              setActiveTab('workbench')
              setIncomingToast(null)
            }}
            className="shrink-0 rounded px-2 py-1 font-semibold"
            style={{ background: 'var(--ab-accent)', color: 'var(--ab-accent-fg)' }}
          >
            查看
          </button>
          <button
            type="button"
            onClick={() => setIncomingToast(null)}
            className="shrink-0 text-[0.79rem]"
            style={{ color: 'var(--ab-muted)' }}
          >
            稍后
          </button>
        </div>
      )}
      {/* 全局瞬时轻提示 Toast（复制成功等反馈） */}
      {toast && (
        <div
          role="status"
          className="fixed bottom-16 left-1/2 z-50 flex -translate-x-1/2 items-center gap-2 rounded-full border px-3.5 py-1.5 text-xs font-medium shadow-sm"
          style={{
            background:
              toast.tone === 'negative'
                ? 'var(--ab-negative-bg)'
                : toast.tone === 'positive'
                  ? 'var(--ab-positive-bg)'
                  : 'var(--ab-surface)',
            borderColor:
              toast.tone === 'negative'
                ? 'var(--ab-negative)'
                : toast.tone === 'positive'
                  ? 'var(--ab-positive)'
                  : 'var(--ab-border)',
            color:
              toast.tone === 'negative'
                ? 'var(--ab-negative)'
                : toast.tone === 'positive'
                  ? 'var(--ab-positive)'
                  : 'var(--ab-text)',
          }}
        >
          <CheckCircle2 className="h-3.5 w-3.5" />
          <span>{toast.text}</span>
        </div>
      )}

      {shortcutModalOpen && (
        <Suspense fallback={null}>
          <LazyShortcutModal
            open={shortcutModalOpen}
            submitShortcut={submitShortcut}
            onClose={() => setShortcutModalOpen(false)}
            onSubmitShortcutChange={setSubmitShortcut}
          />
        </Suspense>
      )}
    </div>
  )
}
