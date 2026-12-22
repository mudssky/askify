import {
  ArrowUp,
  BellRing,
  Check,
  Copy,
  Cpu,
  Database,
  Download,
  HardDrive,
  Keyboard,
  Languages,
  Link2,
  Monitor,
  Moon,
  Palette,
  Play,
  RefreshCw,
  RotateCcw,
  Route,
  Search,
  Send,
  Shield,
  Sliders,
  Trash2,
  Type,
  Upload,
  Volume2,
  X,
} from 'lucide-react'
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  getAppLocale,
  getIntlLocale,
  t as i18nT,
  LOCALE_OPTIONS,
  normalizeLocale,
  setAppLocale,
} from '../i18n'
import {
  applyDesktopUpdate,
  checkDesktopUpdate,
  clearDesktopCache,
  connectDesktop,
  fetchDesktopStatus,
  refreshDesktopHeartbeat,
  releaseDesktopMemory,
  setDesktopDND,
  triggerDesktopTestPopup,
  updateDesktopPopupRouting,
  updateDesktopPrefs,
  uploadBlobFile,
} from '../lib/api'
import {
  ACCENT_PRESETS,
  CUSTOM_MONO_FONT_SUGGESTIONS,
  CUSTOM_UI_FONT_SUGGESTIONS,
  DEFAULT_APPEARANCE_SETTINGS,
  MARKDOWN_FONT_SIZE_OPTIONS,
  MONO_FONT_PRESETS,
  sanitizeCustomFontName,
  UI_FONT_PRESETS,
  UI_FONT_SCALE_OPTIONS,
} from '../lib/appearance'
import { copyToClipboard, emitToast } from '../lib/clipboard'
import { isQuietHoursActiveAt, normalizeQuietHours } from '../lib/notices'
import {
  filterSettingsSections,
  getAvailableSettingsSections,
  groupSettingsSections,
} from '../lib/settingsSearch'
import {
  BUILTIN_SOUND_PRESETS,
  playSoundCue,
  type SoundCue,
  type SoundSettings,
} from '../lib/sound'
import type {
  AppearanceSettings,
  BuiltinSoundPreset,
  CanvasWellTone,
  DesktopBackgroundMemoryMode,
  DesktopLargeWindowTarget,
  DesktopPopupMode,
  DesktopPopupPosition,
  DesktopPopupRoutingMode,
  DesktopStatus,
  DesktopWindowInterruptMode,
  DesktopWindowLifecycleState,
  DesktopWindowMotionStyle,
  DesktopWindowSplitPolicy,
  HealthStatus,
  LightThemeVariant,
  MarkdownLineHeight,
  MarkdownWidthMode,
  ModeConfig,
  MotionPreference,
  NavRailState,
  QueueOrder,
  QuietHoursConfig,
  RoutingMode,
  ShareDefaultsConfig,
  SoundAsset,
  SubmitShortcut,
  ThemeName,
  UiDensity,
} from '../lib/types'
import { InterfaceAppearancePreview, TypographyReadingPreview } from './AppearancePreview'
import { NotificationHubSection } from './NotificationHubSection'
import { OnboardingSection } from './OnboardingSection'
import { ShareDefaultsSection } from './ShareDefaultsSection'
import { TaskSourcesSection } from './TaskSourcesSection'
import { WindowRoutingPreview } from './WindowRoutingPreview'
import { WindowsNotifyBridgeSection } from './WindowsNotifyBridgeSection'

interface SettingsViewProps {
  mode: ModeConfig
  health: HealthStatus | null
  appearance: AppearanceSettings
  effectiveTheme: ThemeName
  reducedMotion: boolean
  submitShortcut: SubmitShortcut
  soundSettings: SoundSettings
  saving: boolean
  onSaveMode: (next: ModeConfig) => Promise<void>
  onAppearanceChange: (next: AppearanceSettings) => void
  onSubmitShortcutChange: (next: SubmitShortcut) => void
  onSoundSettingsChange: (next: SoundSettings) => void
  onRefreshWorkspaces?: () => Promise<void>
}

const MAX_SOUND_UPLOAD_BYTES = 5 * 1024 * 1024

const MIN_DESKTOP_CACHE_MB = 64
const MAX_DESKTOP_CACHE_MB = 65536
const CACHE_SIZE_PRESETS_MB = [512, 1024, 2048, 4096, 8192] as const
const IDLE_RELEASE_MINUTES_PRESETS = [2, 5, 15, 30] as const

function windowLifecycleLabel(st: DesktopWindowLifecycleState | undefined): {
  label: string
  tone: 'positive' | 'muted' | 'accent'
} {
  switch (st) {
    case 'active':
      return { label: i18nT('settingsView.desktop.lifecycle.active'), tone: 'positive' }
    case 'hidden':
      return { label: i18nT('settingsView.desktop.lifecycle.hidden'), tone: 'accent' }
    case 'released':
      return { label: i18nT('settingsView.desktop.lifecycle.released'), tone: 'muted' }
    default:
      return { label: i18nT('settingsView.desktop.lifecycle.running'), tone: 'positive' }
  }
}

const POPUP_POSITIONS: readonly DesktopPopupPosition[] = [
  'top-left',
  'top-center',
  'top-right',
  'center-left',
  'center',
  'center-right',
  'bottom-left',
  'bottom-center',
  'bottom-right',
]

function formatCacheBytes(bytes: number | undefined): string {
  const n = typeof bytes === 'number' && Number.isFinite(bytes) && bytes >= 0 ? bytes : 0
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MB`
  return `${(n / (1024 * 1024 * 1024)).toFixed(2)} GB`
}

function popupPositionLabel(pos: DesktopPopupPosition | undefined): string {
  if (pos && POPUP_POSITIONS.includes(pos)) {
    return i18nT(`settingsView.desktop.popupPos.${pos}.label`)
  }
  return pos ?? i18nT('settingsView.desktop.popupPos.unset')
}

interface PopupPositionPickerProps {
  value: DesktopPopupPosition
  disabled: boolean
  onChange: (pos: DesktopPopupPosition) => void
}

function PopupPositionPicker({ value, disabled, onChange }: PopupPositionPickerProps) {
  const { t } = useTranslation()
  return (
    <div
      className="grid grid-cols-3 gap-1.5 rounded-lg border p-2"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      role="radiogroup"
    >
      {POPUP_POSITIONS.map((pos) => {
        const active = value === pos
        return (
          <button
            key={pos}
            type="button"
            role="radio"
            aria-checked={active}
            title={t(`settingsView.desktop.popupPos.${pos}.label`)}
            disabled={disabled}
            onClick={() => onChange(pos)}
            className="flex h-8 items-center justify-center rounded-md border text-[0.79rem] font-medium transition-colors disabled:opacity-50"
            style={{
              borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
              background: active ? 'var(--askify-accent)' : 'var(--askify-raised)',
              color: active ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
            }}
          >
            {t(`settingsView.desktop.popupPos.${pos}.short`)}
          </button>
        )
      })}
    </div>
  )
}

const SOUND_SLOTS: readonly {
  cue: SoundCue
  toggleField: 'onIncoming' | 'onStepDone' | 'onAllClear'
}[] = [
  { cue: 'incoming', toggleField: 'onIncoming' },
  { cue: 'incoming_urgent', toggleField: 'onIncoming' },
  { cue: 'step', toggleField: 'onStepDone' },
  { cue: 'clear', toggleField: 'onAllClear' },
]

const SEARCH_QUICK_KEYWORD_KEYS = ['gitlab', 'font', 'accent', 'sound', 'routing'] as const

export function SettingsView({
  mode,
  health,
  appearance,
  effectiveTheme,
  reducedMotion,
  submitShortcut,
  soundSettings,
  saving,
  onSaveMode,
  onAppearanceChange,
  onSubmitShortcutChange,
  onSoundSettingsChange,
  onRefreshWorkspaces,
}: SettingsViewProps) {
  const { t, i18n } = useTranslation()
  const currentLocale = normalizeLocale(i18n.language) ?? getAppLocale()
  const promptTemplate = t('settingsView.prompt.template')

  const patchAppearance = (patch: Partial<AppearanceSettings>) => {
    onAppearanceChange({ ...appearance, ...patch })
  }

  const handleResetAppearance = () => {
    onAppearanceChange({ ...DEFAULT_APPEARANCE_SETTINGS })
    emitToast(t('settingsView.toast.resetAppearance'), 'info')
  }
  const [draft, setDraft] = useState<ModeConfig>(mode)
  const [copiedPrompt, setCopiedPrompt] = useState(false)
  const [savedNotice, setSavedNotice] = useState(false)
  const [uploadingCue, setUploadingCue] = useState<SoundCue | null>(null)
  const [desktopStatus, setDesktopStatus] = useState<DesktopStatus | null>(null)
  const [desktopSaving, setDesktopSaving] = useState(false)
  const [testingPopupKind, setTestingPopupKind] = useState<'ask' | 'notify' | 'toast' | null>(null)
  const [remoteServerInput, setRemoteServerInput] = useState('')
  const [remoteTokenInput, setRemoteTokenInput] = useState('')
  const [connectingMode, setConnectingMode] = useState<'remote' | 'local' | null>(null)
  const [cacheMaxMBInput, setCacheMaxMBInput] = useState('2048')
  const [clearingCache, setClearingCache] = useState(false)
  const [releasingMemory, setReleasingMemory] = useState(false)
  const [routingSaving, setRoutingSaving] = useState(false)
  const [refreshingDesktop, setRefreshingDesktop] = useState(false)
  const [checkingUpdate, setCheckingUpdate] = useState(false)
  const [applyingUpdate, setApplyingUpdate] = useState(false)
  const [settingsQuery, setSettingsQuery] = useState('')
  const [activeSection, setActiveSection] = useState<string>('sec-overview')

  const scrollContainerRef = useRef<HTMLDivElement | null>(null)
  const settingsSearchInputRef = useRef<HTMLInputElement | null>(null)
  const fileInputRefs = useRef<Partial<Record<SoundCue, HTMLInputElement | null>>>({})

  const allSettingsSections = useMemo(
    () => getAvailableSettingsSections(Boolean(desktopStatus), desktopStatus?.platform),
    [desktopStatus],
  )

  const tocSections = useMemo(
    () => filterSettingsSections(allSettingsSections, settingsQuery),
    [allSettingsSections, settingsQuery, i18n.language],
  )

  const visibleSectionIds = useMemo(() => new Set(tocSections.map((s) => s.id)), [tocSections])

  // 根据设置搜索词实时显隐对应设置区块，避免卸载子表单导致未保存草稿丢失
  useLayoutEffect(() => {
    const container = scrollContainerRef.current
    if (!container) {
      return
    }
    const isFiltering = settingsQuery.trim() !== ''
    for (const sec of allSettingsSections) {
      const el = container.querySelector<HTMLElement>(`#${sec.id}`)
      if (!el) {
        continue
      }
      el.style.display = !isFiltering || visibleSectionIds.has(sec.id) ? '' : 'none'
    }
  }, [allSettingsSections, visibleSectionIds, settingsQuery])

  // 支持按 / 快捷聚焦设置搜索框（非输入框焦点时）
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) {
        return
      }
      const target = e.target as HTMLElement | null
      const tag = target?.tagName?.toLowerCase()
      if (tag === 'input' || tag === 'textarea' || tag === 'select' || target?.isContentEditable) {
        return
      }
      e.preventDefault()
      settingsSearchInputRef.current?.focus()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  const syncDesktopForm = (st: DesktopStatus) => {
    setDesktopStatus(st)
    setRemoteServerInput((prev) => prev || st.remote_url || st.target_url || '')
    const mb =
      st.cache_max_mb && st.cache_max_mb > 0
        ? st.cache_max_mb
        : st.cache?.max_bytes
          ? Math.round(st.cache.max_bytes / (1024 * 1024))
          : 2048
    setCacheMaxMBInput(String(mb))
  }

  // 自动探测是否运行在桌面壳网关下（纯浏览器访问时静默隐藏桌面端设置卡）
  useEffect(() => {
    let active = true
    void fetchDesktopStatus().then((st) => {
      if (active && st) {
        syncDesktopForm(st)
      }
    })
    return () => {
      active = false
    }
  }, [])

  useEffect(() => {
    setDraft(mode)
  }, [mode])

  // 监听滚动容器位置，自动高亮右侧/顶部大纲当前所在章节
  useEffect(() => {
    const container = scrollContainerRef.current
    if (!container) {
      return
    }
    const updateActive = () => {
      if (tocSections.length === 0) {
        return
      }
      const containerTop = container.getBoundingClientRect().top
      let current: string = tocSections[0].id
      for (const sec of tocSections) {
        const el = container.querySelector<HTMLElement>(`#${sec.id}`)
        if (!el) {
          continue
        }
        const offset = el.getBoundingClientRect().top - containerTop
        if (offset <= 96) {
          current = sec.id
        }
      }
      setActiveSection(current)
    }
    updateActive()
    container.addEventListener('scroll', updateActive, { passive: true })
    return () => container.removeEventListener('scroll', updateActive)
  }, [tocSections])

  const handleSetDesktopDND = async (enabled: boolean, durationMinutes = 0) => {
    setRoutingSaving(true)
    try {
      const next = await setDesktopDND(enabled, durationMinutes)
      syncDesktopForm(next)
      if (!enabled) {
        emitToast(t('settingsView.toast.dndDisabled'), 'positive')
      } else if (durationMinutes > 0) {
        emitToast(
          t('settingsView.toast.dndEnabledTimed', { hours: durationMinutes / 60 }),
          'positive',
        )
      } else {
        emitToast(t('settingsView.toast.dndEnabledIndefinite'), 'positive')
      }
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('settingsView.toast.dndFailed'), 'negative')
    } finally {
      setRoutingSaving(false)
    }
  }

  const handleUpdatePopupRouting = async (
    payload: Parameters<typeof updateDesktopPopupRouting>[0],
    successMsg: string,
  ) => {
    setRoutingSaving(true)
    try {
      const next = await updateDesktopPopupRouting(payload)
      syncDesktopForm(next)
      emitToast(successMsg, 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.routingUpdateFailed'),
        'negative',
      )
    } finally {
      setRoutingSaving(false)
    }
  }

  const handleRefreshOnlineDevices = async () => {
    setRoutingSaving(true)
    try {
      const next = await refreshDesktopHeartbeat()
      syncDesktopForm(next)
      emitToast(t('settingsView.toast.devicesRefreshed'), 'info')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.devicesRefreshFailed'),
        'negative',
      )
    } finally {
      setRoutingSaving(false)
    }
  }

  const handleRefreshDesktopStatus = async () => {
    setRefreshingDesktop(true)
    try {
      const st = await fetchDesktopStatus()
      if (st) {
        setDesktopStatus(st)
        if (st.remote_url) {
          setRemoteServerInput(st.remote_url)
        }
        if (st.cache_max_mb && st.cache_max_mb > 0) {
          setCacheMaxMBInput(String(st.cache_max_mb))
        }
      }
    } finally {
      setRefreshingDesktop(false)
    }
  }

  const handleDesktopPrefPatch = async (
    patch: Parameters<typeof updateDesktopPrefs>[0],
    successText?: string,
  ) => {
    setDesktopSaving(true)
    try {
      const next = await updateDesktopPrefs(patch)
      setDesktopStatus(next)
      if (next.cache_max_mb && next.cache_max_mb > 0) {
        setCacheMaxMBInput(String(next.cache_max_mb))
      }
      emitToast(successText ?? t('settingsView.toast.desktopPrefsSaved'), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.desktopPrefsSaveFailed'),
        'negative',
      )
    } finally {
      setDesktopSaving(false)
    }
  }

  const handleConnectRemote = async () => {
    const server = remoteServerInput.trim()
    if (!server) {
      emitToast(t('settingsView.toast.remoteUrlRequired'), 'negative')
      return
    }
    setConnectingMode('remote')
    try {
      const next = await connectDesktop({
        mode: 'remote',
        server,
        token: remoteTokenInput.trim() || undefined,
        save: true,
      })
      setDesktopStatus(next)
      setRemoteTokenInput('')
      emitToast(t('settingsView.toast.connectedRemote'), 'positive')
      window.setTimeout(() => window.location.reload(), 450)
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.connectRemoteFailed'),
        'negative',
      )
    } finally {
      setConnectingMode(null)
    }
  }

  const handleConnectLocal = async () => {
    setConnectingMode('local')
    try {
      const next = await connectDesktop({ mode: 'local', save: true })
      setDesktopStatus(next)
      emitToast(t('settingsView.toast.connectedLocal'), 'positive')
      window.setTimeout(() => window.location.reload(), 450)
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.connectLocalFailed'),
        'negative',
      )
    } finally {
      setConnectingMode(null)
    }
  }

  const handleSaveCacheMaxMB = async (mbOverride?: number) => {
    const parsed = mbOverride ?? Number.parseInt(cacheMaxMBInput.trim(), 10)
    if (
      !Number.isFinite(parsed) ||
      parsed < MIN_DESKTOP_CACHE_MB ||
      parsed > MAX_DESKTOP_CACHE_MB
    ) {
      emitToast(
        t('settingsView.toast.cacheMaxRange', {
          min: MIN_DESKTOP_CACHE_MB,
          max: MAX_DESKTOP_CACHE_MB,
        }),
        'negative',
      )
      return
    }
    setCacheMaxMBInput(String(parsed))
    const sizeLabel = parsed >= 1024 && parsed % 1024 === 0 ? `${parsed / 1024} GB` : `${parsed} MB`
    await handleDesktopPrefPatch(
      { cache_max_mb: parsed },
      t('settingsView.toast.cacheMaxUpdated', { size: sizeLabel }),
    )
  }

  const handleClearDesktopCache = async () => {
    setClearingCache(true)
    try {
      const next = await clearDesktopCache()
      setDesktopStatus(next)
      emitToast(t('settingsView.toast.cacheCleared'), 'info')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.cacheClearFailed'),
        'negative',
      )
    } finally {
      setClearingCache(false)
    }
  }

  const handleReleaseDesktopMemory = async () => {
    setReleasingMemory(true)
    try {
      const next = await releaseDesktopMemory('popup')
      setDesktopStatus(next)
      emitToast(t('settingsView.toast.memoryReleased'), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.memoryReleaseFailed'),
        'negative',
      )
    } finally {
      setReleasingMemory(false)
    }
  }

  // 下载或应用桌面端更新时轮询进度，直到新进程重启接管
  useEffect(() => {
    const st = desktopStatus?.update?.status
    if (st !== 'downloading' && st !== 'applying') {
      return
    }
    const timer = window.setInterval(() => {
      void fetchDesktopStatus().then((next) => {
        if (next) {
          setDesktopStatus(next)
          if (next.update?.status === 'error') {
            setApplyingUpdate(false)
            emitToast(next.update.error || t('settingsView.toast.updateFailed'), 'negative')
          } else if (next.update?.status === 'up_to_date') {
            setApplyingUpdate(false)
            emitToast(t('settingsView.toast.updatedToLatest'), 'positive')
          }
        }
      })
    }, 450)
    return () => window.clearInterval(timer)
  }, [desktopStatus?.update?.status, t])

  const handleCheckDesktopUpdate = async () => {
    setCheckingUpdate(true)
    try {
      const next = await checkDesktopUpdate()
      setDesktopStatus(next)
      const u = next.update
      if (u?.status === 'available') {
        emitToast(
          t('settingsView.toast.updateAvailable', {
            version: u.latest_version || t('settingsView.desktop.latestBuild'),
          }),
          'positive',
        )
      } else if (u?.status === 'up_to_date') {
        emitToast(t('settingsView.toast.alreadyUpToDate'), 'info')
      } else if (u?.status === 'unavailable') {
        emitToast(u.error || t('settingsView.toast.updateUnavailable'), 'info')
      } else if (u?.status === 'error') {
        emitToast(u.error || t('settingsView.toast.checkUpdateFailed'), 'negative')
      }
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.checkUpdateFailed'),
        'negative',
      )
    } finally {
      setCheckingUpdate(false)
    }
  }

  const handleApplyDesktopUpdate = async () => {
    setApplyingUpdate(true)
    try {
      const next = await applyDesktopUpdate()
      setDesktopStatus(next)
      emitToast(t('settingsView.toast.updateDownloadingStart'), 'info')
    } catch (err: unknown) {
      setApplyingUpdate(false)
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.startUpdateFailed'),
        'negative',
      )
    }
  }

  const handleSendTestPopup = async (kind: 'ask' | 'notify' | 'toast') => {
    setTestingPopupKind(kind)
    try {
      await triggerDesktopTestPopup(kind)
      emitToast(
        kind === 'ask'
          ? t('settingsView.toast.testAskTriggered')
          : kind === 'toast'
            ? t('settingsView.desktop.toastTestToastSent')
            : t('settingsView.toast.testNotifyTriggered'),
        'info',
      )
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.testPopupFailed'),
        'negative',
      )
    } finally {
      setTestingPopupKind(null)
    }
  }

  const scrollToSection = (sectionId: string) => {
    const container = scrollContainerRef.current
    if (!container) {
      return
    }
    const target = container.querySelector<HTMLElement>(`#${sectionId}`)
    if (!target) {
      return
    }
    setActiveSection(sectionId)
    target.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }

  const scrollToTop = () => {
    scrollContainerRef.current?.scrollTo({ top: 0, behavior: 'smooth' })
  }

  const handleSave = async () => {
    await onSaveMode(draft)
    setSavedNotice(true)
    emitToast(t('settingsView.toast.modeSaved'), 'positive')
    window.setTimeout(() => setSavedNotice(false), 1800)
  }

  const handleCopyPrompt = async () => {
    const ok = await copyToClipboard(promptTemplate, t('settingsView.toast.promptCopied'))
    if (ok) {
      setCopiedPrompt(true)
      window.setTimeout(() => setCopiedPrompt(false), 1800)
    }
  }

  const persistSoundMap = async (nextSounds: Record<string, SoundAsset>, previewCue?: SoundCue) => {
    const nextConfig: ModeConfig = {
      ...draft,
      sounds: nextSounds,
    }
    setDraft(nextConfig)
    await onSaveMode(nextConfig)
    if (previewCue) {
      playSoundCue(previewCue, soundSettings, nextSounds, true)
    }
  }

  const quietHours = useMemo(() => normalizeQuietHours(draft.quiet_hours), [draft.quiet_hours])
  const quietHoursNowActive = useMemo(() => isQuietHoursActiveAt(quietHours), [quietHours])
  const browserTimezone = useMemo(() => {
    try {
      return Intl.DateTimeFormat().resolvedOptions().timeZone || ''
    } catch {
      return ''
    }
  }, [])

  const persistQuietHours = async (patch: Partial<QuietHoursConfig>) => {
    const prevDraft = draft
    const nextQuiet = normalizeQuietHours({ ...quietHours, ...patch })
    if (nextQuiet.enabled && nextQuiet.start === nextQuiet.end) {
      emitToast(t('settingsView.quietHours.sameTimeError'), 'negative')
      return
    }
    const nextConfig: ModeConfig = {
      ...draft,
      quiet_hours: nextQuiet,
    }
    setDraft(nextConfig)
    try {
      await onSaveMode(nextConfig)
      emitToast(t('settingsView.quietHours.savedToast'), 'positive')
    } catch (err) {
      setDraft(prevDraft)
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const persistAutoSnapshotLocalFiles = async (nextEnabled: boolean) => {
    const prevDraft = draft
    const nextConfig: ModeConfig = {
      ...draft,
      auto_snapshot_local_files: nextEnabled,
    }
    setDraft(nextConfig)
    try {
      await onSaveMode(nextConfig)
      emitToast(t('settingsView.onboarding.localFilesSavedToast'), 'positive')
    } catch (err) {
      setDraft(prevDraft)
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const persistShareDefaults = async (nextDefaults: ShareDefaultsConfig, toastMessage?: string) => {
    const prevDraft = draft
    const nextConfig: ModeConfig = {
      ...draft,
      share_defaults: nextDefaults,
    }
    setDraft(nextConfig)
    try {
      await onSaveMode(nextConfig)
      emitToast(toastMessage || t('settingsView.shareDefaults.savedToast'), 'positive')
    } catch (err) {
      setDraft(prevDraft)
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const handleSelectBuiltinPreset = async (cue: SoundCue, preset: BuiltinSoundPreset) => {
    const nextSounds: Record<string, SoundAsset> = {
      ...(draft.sounds ?? {}),
      [cue]: { source: 'builtin', preset },
    }
    await persistSoundMap(nextSounds, cue)
  }

  const handleApplyPresetAll = async (preset: BuiltinSoundPreset) => {
    const nextSounds: Record<string, SoundAsset> = { ...(draft.sounds ?? {}) }
    for (const slot of SOUND_SLOTS) {
      nextSounds[slot.cue] = { source: 'builtin', preset }
    }
    await persistSoundMap(nextSounds, 'clear')
    const label = BUILTIN_SOUND_PRESETS.find((p) => p.key === preset)?.label ?? preset
    emitToast(t('settingsView.toast.allSoundsSwitched', { label }), 'positive')
  }

  const handleUploadSoundFile = async (cue: SoundCue, file: File | undefined) => {
    if (!file) {
      return
    }
    if (file.size > MAX_SOUND_UPLOAD_BYTES) {
      emitToast(t('settingsView.toast.soundTooLarge'), 'negative')
      return
    }
    setUploadingCue(cue)
    try {
      const meta = await uploadBlobFile(file)
      const nextSounds: Record<string, SoundAsset> = {
        ...(draft.sounds ?? {}),
        [cue]: {
          source: 'blob',
          preset: draft.sounds?.[cue]?.preset ?? 'chime',
          blob_id: meta.id,
          filename: meta.filename || file.name,
        },
      }
      await persistSoundMap(nextSounds, cue)
      emitToast(
        t('settingsView.toast.soundUploaded', { name: meta.filename || file.name }),
        'positive',
      )
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.soundUploadFailed'),
        'negative',
      )
    } finally {
      setUploadingCue(null)
    }
  }

  const handleResetSoundSlot = async (cue: SoundCue) => {
    const nextSounds: Record<string, SoundAsset> = {
      ...(draft.sounds ?? {}),
      [cue]: {
        source: 'builtin',
        preset: draft.sounds?.[cue]?.preset ?? 'chime',
      },
    }
    await persistSoundMap(nextSounds, cue)
    emitToast(t('settingsView.toast.soundReset'), 'info')
  }

  const renderScopeBadge = (scope: 'synced' | 'local') => (
    <span
      className="rounded-full px-2 py-0.5 text-[0.72rem] font-medium"
      style={
        scope === 'synced'
          ? { background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }
          : {
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
              border: '1px solid var(--askify-border)',
            }
      }
    >
      {t(scope === 'synced' ? 'settingsView.scope.synced' : 'settingsView.scope.local')}
    </span>
  )

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden"
      style={{ background: 'var(--askify-surface)' }}
    >
      {/* 顶部吸顶设置搜索栏（全屏宽窄屏通用，输入关键字瞬间过滤设置区块与右侧目录） */}
      <div
        className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b px-5 py-2.5 sm:px-8"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        <div className="relative flex min-w-[220px] flex-1 items-center sm:max-w-md">
          <Search
            className="pointer-events-none absolute left-2.5 h-3.5 w-3.5"
            style={{ color: 'var(--askify-muted)' }}
          />
          <input
            ref={settingsSearchInputRef}
            type="text"
            value={settingsQuery}
            onChange={(e) => setSettingsQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape' && settingsQuery) {
                e.preventDefault()
                setSettingsQuery('')
              }
            }}
            placeholder={t('settingsView.search.placeholder')}
            aria-label={t('settingsView.search.ariaLabel')}
            className="h-8 w-full rounded-md border pl-8 pr-16 text-xs outline-none transition-colors"
            style={{
              borderColor: settingsQuery.trim() ? 'var(--askify-accent)' : 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
          {settingsQuery ? (
            <button
              type="button"
              onClick={() => {
                setSettingsQuery('')
                settingsSearchInputRef.current?.focus()
              }}
              aria-label={t('settingsView.search.clearAria')}
              className="absolute right-2 inline-flex h-5 items-center gap-0.5 rounded px-1.5 text-[0.79rem] hover:opacity-80"
              style={{ background: 'var(--askify-raised)', color: 'var(--askify-muted)' }}
            >
              <X className="h-3 w-3" />
              <span>{t('common.clear')}</span>
            </button>
          ) : (
            <kbd
              className="font-mono-tabular pointer-events-none absolute right-2.5 rounded border px-1.5 py-0.5 text-[0.72rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              /
            </kbd>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5 text-[0.79rem]">
          {settingsQuery.trim() ? (
            <span
              className="font-mono-tabular rounded-full border px-2 py-0.5"
              style={{
                borderColor:
                  tocSections.length > 0 ? 'var(--askify-accent)' : 'var(--askify-negative)',
                background:
                  tocSections.length > 0
                    ? 'var(--askify-accent-soft)'
                    : 'var(--askify-negative-bg)',
                color: tocSections.length > 0 ? 'var(--askify-accent)' : 'var(--askify-negative)',
              }}
            >
              {t('settingsView.search.matchedSections', {
                matched: tocSections.length,
                total: allSettingsSections.length,
              })}
            </span>
          ) : (
            <div className="hidden items-center gap-1 sm:flex">
              <span style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.search.popularPrefix')}
              </span>
              {SEARCH_QUICK_KEYWORD_KEYS.map((kwKey) => {
                const kw = t(`settingsView.search.quickKeywords.${kwKey}`)
                return (
                  <button
                    key={kwKey}
                    type="button"
                    onClick={() => setSettingsQuery(kw)}
                    className="rounded-full border px-2 py-0.5 transition-colors hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    {kw}
                  </button>
                )
              })}
            </div>
          )}
        </div>
      </div>

      {/* 窄屏顶部吸顶快捷目录条（宽屏自动由右侧大纲接管） */}
      <nav
        aria-label={t('settingsView.toc.navAria')}
        className="flex shrink-0 items-center gap-1.5 overflow-x-auto border-b px-4 py-2 text-xs lg:hidden"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        {tocSections.map((sec) => {
          const active = activeSection === sec.id
          return (
            <button
              key={sec.id}
              type="button"
              onClick={() => scrollToSection(sec.id)}
              className="shrink-0 rounded-full px-2.5 py-1 transition-colors"
              style={{
                background: active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                fontWeight: active ? 600 : 400,
                border: `1px solid ${active ? 'var(--askify-accent)' : 'var(--askify-border)'}`,
              }}
            >
              {sec.label}
            </button>
          )
        })}
      </nav>

      <div ref={scrollContainerRef} className="flex-1 overflow-y-auto px-5 py-6 sm:px-8">
        <div className="mx-auto flex max-w-5xl items-start gap-8">
          {/* 左侧主设置内容流 */}
          <div className="min-w-0 flex-1 space-y-6 pb-16">
            {settingsQuery.trim() && tocSections.length === 0 && (
              <div
                className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed px-6 py-10 text-center text-xs"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-muted)',
                }}
              >
                <div>{t('settingsView.search.noMatch', { query: settingsQuery.trim() })}</div>
                <button
                  type="button"
                  onClick={() => setSettingsQuery('')}
                  className="mt-1 rounded-md border px-3 py-1 text-xs font-medium"
                  style={{
                    borderColor: 'var(--askify-accent)',
                    background: 'var(--askify-accent-soft)',
                    color: 'var(--askify-accent)',
                  }}
                >
                  {t('settingsView.search.clearAndShowAll')}
                </button>
              </div>
            )}
            <div id="sec-overview" className="scroll-mt-4">
              <h1 className="text-lg font-semibold" style={{ color: 'var(--askify-text)' }}>
                {t('settingsView.overview.title')}
              </h1>
              <p className="mt-1 text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.overview.desc')}
              </p>

              {/* 服务端运行状态概览 */}
              {health && (
                <section
                  className="mt-4 grid grid-cols-2 gap-px overflow-hidden rounded-lg border sm:grid-cols-4"
                  style={{
                    background: 'var(--askify-border)',
                    borderColor: 'var(--askify-border)',
                  }}
                >
                  <div className="p-3" style={{ background: 'var(--askify-raised)' }}>
                    <div
                      className="flex items-center gap-1.5 text-[0.79rem]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      <Database className="h-3.5 w-3.5" />
                      <span>{t('settingsView.overview.dbEngine')}</span>
                    </div>
                    <div className="font-mono-tabular mt-1 text-sm font-semibold">
                      {health.db_driver ?? 'sqlite'}
                    </div>
                  </div>
                  <div className="p-3" style={{ background: 'var(--askify-raised)' }}>
                    <div
                      className="flex items-center gap-1.5 text-[0.79rem]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      <HardDrive className="h-3.5 w-3.5" />
                      <span>{t('settingsView.overview.blobStorage')}</span>
                    </div>
                    <div className="font-mono-tabular mt-1 text-sm font-semibold">
                      {health.blob_driver ?? 'local'}
                      {health.direct_upload ? t('settingsView.overview.directUploadSuffix') : ''}
                    </div>
                  </div>
                  <div className="p-3" style={{ background: 'var(--askify-raised)' }}>
                    <div
                      className="flex items-center gap-1.5 text-[0.79rem]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      <Shield className="h-3.5 w-3.5" />
                      <span>{t('settingsView.overview.auth')}</span>
                    </div>
                    <div className="font-mono-tabular mt-1 text-sm font-semibold">
                      {health.auth_required
                        ? 'Token + Cookie'
                        : t('settingsView.overview.loopbackNoAuth')}
                    </div>
                  </div>
                  <div className="p-3" style={{ background: 'var(--askify-raised)' }}>
                    <div className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.overview.controlPlaneVersion')}
                    </div>
                    <div className="font-mono-tabular mt-1 text-sm font-semibold">
                      {health.version}
                    </div>
                  </div>
                </section>
              )}
            </div>

            {/* 接入你的 AI 助手（MCP & CLI 引导与本地文件自动转存策略） */}
            <OnboardingSection
              health={health}
              desktopStatus={desktopStatus}
              autoSnapshotLocalFiles={Boolean(draft.auto_snapshot_local_files)}
              savingMode={saving}
              onToggleAutoSnapshot={persistAutoSnapshotLocalFiles}
            />

            {/* 桌面壳专属：连接模式与本地磁盘缓存（与主设置页统一融合，不再割裂到独立页面） */}
            {desktopStatus && (
              <>
                <section
                  id="sec-desktop-conn"
                  className="scroll-mt-4 rounded-xl border p-4"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 text-sm font-semibold">
                      <Link2 className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                      <span>{t('settingsView.desktop.connTitle')}</span>
                      {renderScopeBadge('local')}
                      <span
                        className="rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                        style={{
                          background:
                            desktopStatus.state === 'connected'
                              ? 'var(--askify-positive-bg)'
                              : 'var(--askify-warning-bg)',
                          color:
                            desktopStatus.state === 'connected'
                              ? 'var(--askify-positive)'
                              : 'var(--askify-warning)',
                        }}
                      >
                        {desktopStatus.mode === 'local'
                          ? desktopStatus.local_kind === 'attached'
                            ? t('settingsView.desktop.statusLocalAttached')
                            : t('settingsView.desktop.statusLocalEmbedded')
                          : desktopStatus.state === 'connected'
                            ? t('settingsView.desktop.statusRemoteConnected')
                            : t('settingsView.desktop.statusDisconnected')}
                      </span>
                    </div>
                    <button
                      type="button"
                      disabled={refreshingDesktop}
                      onClick={() => void handleRefreshDesktopStatus()}
                      className="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors hover:opacity-85 disabled:opacity-50"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-muted)',
                      }}
                    >
                      <RefreshCw className={`h-3 w-3 ${refreshingDesktop ? 'animate-spin' : ''}`} />
                      <span>{t('settingsView.desktop.refreshStatus')}</span>
                    </button>
                  </div>

                  {/* 桌面客户端版本与一键自动更新 */}
                  {desktopStatus.update && (
                    <div
                      className="mb-3 rounded-lg border p-3 text-xs"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2 font-semibold">
                            <Download
                              className="h-3.5 w-3.5"
                              style={{ color: 'var(--askify-accent)' }}
                            />
                            <span>{t('settingsView.desktop.updateTitle')}</span>
                            <span
                              className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.79rem] font-normal"
                              style={{
                                background: 'var(--askify-surface)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {desktopStatus.desktop_version ||
                                desktopStatus.update.current_version}
                              {desktopStatus.desktop_sha256
                                ? ` · ${desktopStatus.desktop_sha256.slice(0, 8)}`
                                : ''}
                            </span>
                            {desktopStatus.update.status === 'available' && (
                              <span
                                className="rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                                style={{
                                  background: 'var(--askify-accent-soft)',
                                  color: 'var(--askify-accent)',
                                }}
                              >
                                {t('settingsView.desktop.updateFoundNew', {
                                  version: desktopStatus.update.latest_sha256
                                    ? desktopStatus.update.latest_sha256.slice(0, 8)
                                    : (desktopStatus.update.latest_version ?? ''),
                                })}
                              </span>
                            )}
                            {desktopStatus.update.status === 'up_to_date' && (
                              <span
                                className="rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                                style={{
                                  background: 'var(--askify-positive-bg)',
                                  color: 'var(--askify-positive)',
                                }}
                              >
                                {t('settingsView.desktop.upToDateBadge')}
                              </span>
                            )}
                          </div>
                          {desktopStatus.update.notes && (
                            <p
                              className="mt-1 text-[0.82rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {desktopStatus.update.notes}
                            </p>
                          )}
                          {desktopStatus.update.status === 'error' &&
                            desktopStatus.update.error && (
                              <p
                                className="mt-1 text-[0.82rem]"
                                style={{ color: 'var(--askify-negative)' }}
                              >
                                {desktopStatus.update.error}
                              </p>
                            )}
                        </div>

                        <div className="flex shrink-0 items-center gap-2">
                          <button
                            type="button"
                            disabled={
                              checkingUpdate ||
                              applyingUpdate ||
                              desktopStatus.update.status === 'downloading' ||
                              desktopStatus.update.status === 'applying'
                            }
                            onClick={() => void handleCheckDesktopUpdate()}
                            className="inline-flex h-8 items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                            style={{
                              borderColor: 'var(--askify-control)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-text)',
                            }}
                          >
                            <RefreshCw
                              className={`h-3 w-3 ${checkingUpdate ? 'animate-spin' : ''}`}
                            />
                            <span>
                              {checkingUpdate
                                ? t('settingsView.desktop.checkingUpdate')
                                : t('settingsView.desktop.checkUpdate')}
                            </span>
                          </button>

                          {desktopStatus.update.status === 'available' && (
                            <button
                              type="button"
                              disabled={applyingUpdate}
                              onClick={() => void handleApplyDesktopUpdate()}
                              className="inline-flex h-8 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition-opacity disabled:opacity-50"
                              style={{
                                background: 'var(--askify-accent)',
                                color: 'var(--askify-accent-fg)',
                              }}
                            >
                              <Download className="h-3.5 w-3.5" />
                              <span>
                                {applyingUpdate
                                  ? t('settingsView.desktop.preparingDownload')
                                  : t('settingsView.desktop.updateAndRestart')}
                              </span>
                            </button>
                          )}
                        </div>
                      </div>

                      {(desktopStatus.update.status === 'downloading' ||
                        desktopStatus.update.status === 'applying') && (
                        <div className="mt-2.5 space-y-1">
                          <div className="flex items-center justify-between text-[0.79rem]">
                            <span style={{ color: 'var(--askify-accent)' }}>
                              {desktopStatus.update.status === 'applying'
                                ? t('settingsView.desktop.applyingUpdate')
                                : t('settingsView.desktop.downloadingUpdate', {
                                    progress: desktopStatus.update.progress ?? 0,
                                  })}
                            </span>
                            {desktopStatus.update.size ? (
                              <span
                                className="font-mono-tabular"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {formatCacheBytes(desktopStatus.update.downloaded_bytes ?? 0)} /{' '}
                                {formatCacheBytes(desktopStatus.update.size)}
                              </span>
                            ) : null}
                          </div>
                          <div
                            className="h-1.5 w-full overflow-hidden rounded-full"
                            style={{ background: 'var(--askify-border)' }}
                          >
                            <div
                              className="h-full rounded-full transition-[width] duration-200"
                              style={{
                                width: `${desktopStatus.update.status === 'applying' ? 100 : (desktopStatus.update.progress ?? 0)}%`,
                                background: 'var(--askify-accent)',
                              }}
                            />
                          </div>
                        </div>
                      )}
                    </div>
                  )}

                  {/* 上游连接切换：远端服务端 / 本机单机模式 */}
                  <div className="grid grid-cols-1 gap-3 lg:grid-cols-[1.4fr_1fr]">
                    <div
                      className="rounded-lg border p-3"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <div className="mb-2 flex items-center justify-between text-xs font-semibold">
                        <span>{t('settingsView.desktop.remoteCardTitle')}</span>
                        {desktopStatus.mode === 'remote' && (
                          <span
                            className="text-[0.79rem]"
                            style={{ color: 'var(--askify-accent)' }}
                          >
                            {t('settingsView.desktop.activeBadge')}
                          </span>
                        )}
                      </div>
                      <div className="space-y-2 text-xs">
                        <div>
                          <label
                            htmlFor="desktop-remote-url"
                            className="mb-1 block text-[0.79rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {t('settingsView.desktop.serverUrlLabel')}
                          </label>
                          <input
                            id="desktop-remote-url"
                            type="url"
                            value={remoteServerInput}
                            onChange={(e) => setRemoteServerInput(e.target.value)}
                            placeholder="http://127.0.0.1:4173"
                            className="font-mono-tabular h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                            style={{
                              borderColor: 'var(--askify-control)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-text)',
                            }}
                          />
                        </div>
                        <div>
                          <label
                            htmlFor="desktop-remote-token"
                            className="mb-1 block text-[0.79rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {t('settingsView.desktop.tokenLabel')}
                          </label>
                          <input
                            id="desktop-remote-token"
                            type="password"
                            autoComplete="off"
                            value={remoteTokenInput}
                            onChange={(e) => setRemoteTokenInput(e.target.value)}
                            placeholder={
                              desktopStatus.has_token
                                ? t('settingsView.desktop.tokenPlaceholderSaved')
                                : t('settingsView.desktop.tokenPlaceholderEmpty')
                            }
                            className="font-mono-tabular h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                            style={{
                              borderColor: 'var(--askify-control)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-text)',
                            }}
                          />
                        </div>
                        <button
                          type="button"
                          disabled={connectingMode !== null}
                          onClick={() => void handleConnectRemote()}
                          className="inline-flex h-8 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition-opacity disabled:opacity-50"
                          style={{
                            background: 'var(--askify-accent)',
                            color: 'var(--askify-accent-fg)',
                          }}
                        >
                          <span>
                            {connectingMode === 'remote'
                              ? t('settingsView.desktop.connecting')
                              : t('settingsView.desktop.connectAndSave')}
                          </span>
                        </button>
                      </div>
                    </div>

                    <div
                      className="flex flex-col justify-between rounded-lg border p-3"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <div>
                        <div className="mb-1.5 flex items-center justify-between text-xs font-semibold">
                          <span>{t('settingsView.desktop.localCardTitle')}</span>
                          {desktopStatus.mode === 'local' && (
                            <span
                              className="text-[0.79rem]"
                              style={{ color: 'var(--askify-accent)' }}
                            >
                              {t('settingsView.desktop.activeBadge')}
                            </span>
                          )}
                        </div>
                        <p
                          className="text-[0.82rem] leading-relaxed"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t('settingsView.desktop.localCardDescPrefix')}{' '}
                          <code className="font-mono-tabular">askify serve</code>{' '}
                          {t('settingsView.desktop.localCardDescSuffix')}
                        </p>
                        <div
                          className="font-mono-tabular mt-2.5 rounded-md border px-2.5 py-1.5 text-[0.79rem]"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          {t('settingsView.desktop.localListen', {
                            addr: desktopStatus.local_listen || '127.0.0.1:4173',
                          })}
                        </div>
                      </div>
                      <div className="mt-3">
                        <button
                          type="button"
                          disabled={connectingMode !== null}
                          onClick={() => void handleConnectLocal()}
                          className="inline-flex h-8 items-center gap-1.5 rounded-md border px-3 text-xs font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          <Monitor className="h-3.5 w-3.5" />
                          <span>
                            {connectingMode === 'local'
                              ? t('settingsView.desktop.switching')
                              : t('settingsView.desktop.switchToLocal')}
                          </span>
                        </button>
                      </div>
                    </div>
                  </div>

                  {/* 本地 SHA-256 LRU 磁盘缓存用量 + 上限配置 */}
                  {desktopStatus.cache && (
                    <div
                      className="mt-3 rounded-lg border p-3 text-xs"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5 font-semibold">
                          <HardDrive
                            className="h-3.5 w-3.5"
                            style={{ color: 'var(--askify-accent)' }}
                          />
                          <span>{t('settingsView.desktop.cacheTitle')}</span>
                        </div>
                        <button
                          type="button"
                          disabled={clearingCache}
                          onClick={() => void handleClearDesktopCache()}
                          className="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[0.79rem] font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-negative)',
                            background: 'var(--askify-negative-bg)',
                            color: 'var(--askify-negative)',
                          }}
                        >
                          <Trash2 className="h-3 w-3" />
                          <span>
                            {clearingCache
                              ? t('settingsView.desktop.clearingCache')
                              : t('settingsView.desktop.clearCache')}
                          </span>
                        </button>
                      </div>

                      {(() => {
                        const used = desktopStatus.cache.total_bytes || 0
                        const max = desktopStatus.cache.max_bytes || 2048 * 1024 * 1024
                        const pct = max > 0 ? Math.min(100, Math.round((used / max) * 100)) : 0
                        return (
                          <div className="mb-2.5 space-y-1.5">
                            <div className="flex flex-wrap items-center justify-between gap-2 text-[0.82rem]">
                              <span className="font-mono-tabular">
                                {t('settingsView.desktop.cacheUsedPrefix')}{' '}
                                <strong>{formatCacheBytes(used)}</strong> / {formatCacheBytes(max)}
                                {t('settingsView.desktop.cacheUsedPercent', { pct })}
                              </span>
                              <span
                                className="font-mono-tabular"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('settingsView.desktop.cacheStats', {
                                  count: desktopStatus.cache.entry_count,
                                  hits: desktopStatus.cache.hits,
                                  misses: desktopStatus.cache.misses,
                                })}
                              </span>
                            </div>
                            <div
                              className="h-1.5 w-full overflow-hidden rounded-full"
                              style={{ background: 'var(--askify-border)' }}
                            >
                              <div
                                className="h-full rounded-full transition-[width] duration-200"
                                style={{
                                  width: `${pct}%`,
                                  background:
                                    pct >= 90 ? 'var(--askify-warning)' : 'var(--askify-accent)',
                                }}
                              />
                            </div>
                          </div>
                        )
                      })()}

                      <div className="flex flex-wrap items-center gap-2">
                        <label
                          htmlFor="desktop-cache-max-mb"
                          className="text-[0.82rem] font-medium"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t('settingsView.desktop.cacheMaxMbLabel')}
                        </label>
                        <input
                          id="desktop-cache-max-mb"
                          type="number"
                          min={MIN_DESKTOP_CACHE_MB}
                          max={MAX_DESKTOP_CACHE_MB}
                          step={64}
                          disabled={desktopSaving}
                          value={cacheMaxMBInput}
                          onChange={(e) => setCacheMaxMBInput(e.target.value)}
                          className="font-mono-tabular h-7 w-24 rounded-md border px-2 text-xs outline-none"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        />
                        <button
                          type="button"
                          disabled={desktopSaving}
                          onClick={() => void handleSaveCacheMaxMB()}
                          className="h-7 rounded-md px-2.5 text-[0.82rem] font-medium transition-opacity disabled:opacity-50"
                          style={{
                            background: 'var(--askify-accent)',
                            color: 'var(--askify-accent-fg)',
                          }}
                        >
                          {t('settingsView.desktop.saveCacheMax')}
                        </button>
                        <div className="flex flex-wrap items-center gap-1">
                          {CACHE_SIZE_PRESETS_MB.map((mb) => {
                            const active = desktopStatus.cache_max_mb === mb
                            const label = mb >= 1024 ? `${mb / 1024} GB` : `${mb} MB`
                            return (
                              <button
                                key={mb}
                                type="button"
                                disabled={desktopSaving}
                                onClick={() => void handleSaveCacheMaxMB(mb)}
                                className="font-mono-tabular h-6 rounded border px-2 text-[0.79rem] transition-colors disabled:opacity-50"
                                style={{
                                  borderColor: active
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-border)',
                                  background: active
                                    ? 'var(--askify-accent-soft)'
                                    : 'var(--askify-surface)',
                                  color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                                }}
                              >
                                {label}
                              </button>
                            )
                          })}
                        </div>
                      </div>

                      {desktopStatus.cache.dir && (
                        <div
                          className="font-mono-tabular mt-2 truncate text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                          title={desktopStatus.cache.dir}
                        >
                          {t('settingsView.desktop.cacheDir', { dir: desktopStatus.cache.dir })}
                        </div>
                      )}
                    </div>
                  )}
                </section>

                {/* 桌面壳专属：置顶弹窗与托盘通知（提问 vs 通知独立 9 宫格区域 + 各自测试按钮） */}
                <section
                  id="sec-desktop-popup"
                  className="scroll-mt-4 rounded-xl border p-4"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 text-sm font-semibold">
                      <BellRing className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                      <span>{t('settingsView.desktop.popupTitle')}</span>
                      {renderScopeBadge('local')}
                    </div>
                  </div>

                  <p
                    className="mb-3 text-xs leading-relaxed"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('settingsView.desktop.popupDesc')}
                  </p>

                  <div className="mb-3 grid grid-cols-1 gap-3 text-xs sm:grid-cols-2">
                    <div>
                      <label
                        htmlFor="desktop-popup-mode"
                        className="mb-1 block font-medium"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t('settingsView.desktop.popupTriggerLabel')}
                      </label>
                      <select
                        id="desktop-popup-mode"
                        disabled={desktopSaving}
                        value={desktopStatus.popup_mode}
                        onChange={(e) =>
                          void handleDesktopPrefPatch({
                            popup_mode: e.target.value as DesktopPopupMode,
                          })
                        }
                        className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <option value="background">
                          {t('settingsView.desktop.popupModeBackground')}
                        </option>
                        <option value="always">{t('settingsView.desktop.popupModeAlways')}</option>
                        <option value="off">{t('settingsView.desktop.popupModeOff')}</option>
                      </select>
                    </div>

                    <div className="flex flex-col justify-end gap-2">
                      <label className="flex cursor-pointer items-center gap-2">
                        <input
                          type="checkbox"
                          disabled={desktopSaving}
                          checked={desktopStatus.notify_enabled}
                          onChange={(e) =>
                            void handleDesktopPrefPatch({ notify_enabled: e.target.checked })
                          }
                        />
                        <span>{t('settingsView.desktop.notifyEnabledLabel')}</span>
                      </label>

                      <label className="flex cursor-pointer items-center gap-2">
                        <input
                          type="checkbox"
                          disabled={desktopSaving}
                          checked={desktopStatus.close_to_tray}
                          onChange={(e) =>
                            void handleDesktopPrefPatch({ close_to_tray: e.target.checked })
                          }
                        />
                        <span>{t('settingsView.desktop.closeToTrayLabel')}</span>
                      </label>
                    </div>
                  </div>

                  {/* 场景预设（一键同步）+ 实时效果翻译 + 迷你动效演示 */}
                  <WindowRoutingPreview
                    status={desktopStatus}
                    disabled={desktopSaving}
                    testingKind={testingPopupKind}
                    onApplyPreset={(preset, presetLabel) =>
                      void handleDesktopPrefPatch(
                        preset.patch,
                        t('settingsView.desktop.toastPresetApplied', { name: presetLabel }),
                      )
                    }
                    onTestPopup={(kind) => void handleSendTestPopup(kind)}
                  />

                  {/* 窗口路由与入场动效四项可配置策略 */}
                  <div className="mb-3 grid grid-cols-1 gap-3 text-xs sm:grid-cols-2">
                    <div>
                      <label
                        htmlFor="desktop-large-window-target"
                        className="mb-1 block font-medium"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t('settingsView.desktop.largeWindowTargetLabel')}
                      </label>
                      <select
                        id="desktop-large-window-target"
                        disabled={desktopSaving}
                        value={desktopStatus.large_window_target || 'desktop_max'}
                        onChange={(e) =>
                          void handleDesktopPrefPatch({
                            large_window_target: e.target.value as DesktopLargeWindowTarget,
                          })
                        }
                        className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <option value="desktop_max">
                          {t('settingsView.desktop.largeTargetDesktopMax')}
                        </option>
                        <option value="desktop_normal">
                          {t('settingsView.desktop.largeTargetDesktopNormal')}
                        </option>
                        <option value="browser">
                          {t('settingsView.desktop.largeTargetBrowser')}
                        </option>
                      </select>
                    </div>

                    <div>
                      <label
                        htmlFor="desktop-window-split-policy"
                        className="mb-1 block font-medium"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t('settingsView.desktop.windowSplitPolicyLabel')}
                      </label>
                      <select
                        id="desktop-window-split-policy"
                        disabled={desktopSaving}
                        value={desktopStatus.window_split_policy || 'smart'}
                        onChange={(e) =>
                          void handleDesktopPrefPatch({
                            window_split_policy: e.target.value as DesktopWindowSplitPolicy,
                          })
                        }
                        className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <option value="smart">{t('settingsView.desktop.splitPolicySmart')}</option>
                        <option value="always_large">
                          {t('settingsView.desktop.splitPolicyAlwaysLarge')}
                        </option>
                        <option value="always_small">
                          {t('settingsView.desktop.splitPolicyAlwaysSmall')}
                        </option>
                      </select>
                    </div>

                    <div>
                      <label
                        htmlFor="desktop-window-interrupt-mode"
                        className="mb-1 block font-medium"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t('settingsView.desktop.windowInterruptModeLabel')}
                      </label>
                      <select
                        id="desktop-window-interrupt-mode"
                        disabled={desktopSaving}
                        value={desktopStatus.window_interrupt_mode || 'direct'}
                        onChange={(e) =>
                          void handleDesktopPrefPatch({
                            window_interrupt_mode: e.target.value as DesktopWindowInterruptMode,
                          })
                        }
                        className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <option value="direct">{t('settingsView.desktop.interruptDirect')}</option>
                        <option value="toast_first">
                          {t('settingsView.desktop.interruptToastFirst')}
                        </option>
                        <option value="urgent_only">
                          {t('settingsView.desktop.interruptUrgentOnly')}
                        </option>
                      </select>
                    </div>

                    <div>
                      <label
                        htmlFor="desktop-window-motion-style"
                        className="mb-1 block font-medium"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t('settingsView.desktop.windowMotionStyleLabel')}
                      </label>
                      <select
                        id="desktop-window-motion-style"
                        disabled={desktopSaving}
                        value={desktopStatus.window_motion_style || 'tray'}
                        onChange={(e) =>
                          void handleDesktopPrefPatch({
                            window_motion_style: e.target.value as DesktopWindowMotionStyle,
                          })
                        }
                        className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <option value="tray">{t('settingsView.desktop.motionTray')}</option>
                        <option value="center">{t('settingsView.desktop.motionCenter')}</option>
                        <option value="none">{t('settingsView.desktop.motionNone')}</option>
                      </select>
                    </div>
                  </div>

                  {/* 提问/待审 vs 单向通知：分场景 3×3 九宫格显示区域 */}
                  <div className="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2">
                    <div
                      className="rounded-lg border p-3"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <div className="mb-2 flex items-center justify-between gap-2">
                        <div>
                          <div className="font-semibold">
                            {t('settingsView.desktop.askPopupPosTitle')}
                          </div>
                          <div className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                            {t('settingsView.desktop.askPopupPosCurrent', {
                              pos: popupPositionLabel(desktopStatus.ask_popup_position),
                            })}
                          </div>
                        </div>
                        <button
                          type="button"
                          disabled={testingPopupKind !== null}
                          onClick={() => void handleSendTestPopup('ask')}
                          className="inline-flex shrink-0 items-center gap-1 rounded-md px-2.5 py-1 text-[0.82rem] font-medium transition-opacity disabled:opacity-50"
                          style={{
                            background: 'var(--askify-accent)',
                            color: 'var(--askify-accent-fg)',
                          }}
                        >
                          <Send className="h-3 w-3" />
                          <span>
                            {testingPopupKind === 'ask'
                              ? t('settingsView.desktop.poppingUp')
                              : t('settingsView.desktop.testAskPopup')}
                          </span>
                        </button>
                      </div>
                      <PopupPositionPicker
                        value={desktopStatus.ask_popup_position || 'center'}
                        disabled={desktopSaving}
                        onChange={(pos) =>
                          void handleDesktopPrefPatch(
                            { ask_popup_position: pos },
                            t('settingsView.toast.askPopupPosSet', {
                              pos: popupPositionLabel(pos),
                            }),
                          )
                        }
                      />
                    </div>

                    <div
                      className="rounded-lg border p-3"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <div className="mb-2 flex items-center justify-between gap-2">
                        <div>
                          <div className="font-semibold">
                            {t('settingsView.desktop.notifyPopupPosTitle')}
                          </div>
                          <div className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                            {t('settingsView.desktop.notifyPopupPosCurrent', {
                              pos: popupPositionLabel(desktopStatus.notify_popup_position),
                            })}
                          </div>
                        </div>
                        <button
                          type="button"
                          disabled={testingPopupKind !== null}
                          onClick={() => void handleSendTestPopup('notify')}
                          className="inline-flex shrink-0 items-center gap-1 rounded-md border px-2.5 py-1 text-[0.82rem] font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          <Send className="h-3 w-3" />
                          <span>
                            {testingPopupKind === 'notify'
                              ? t('settingsView.desktop.poppingUp')
                              : t('settingsView.desktop.testNotifyPopup')}
                          </span>
                        </button>
                      </div>
                      <PopupPositionPicker
                        value={desktopStatus.notify_popup_position || 'bottom-right'}
                        disabled={desktopSaving}
                        onChange={(pos) =>
                          void handleDesktopPrefPatch(
                            { notify_popup_position: pos },
                            t('settingsView.toast.notifyPopupPosSet', {
                              pos: popupPositionLabel(pos),
                            }),
                          )
                        }
                      />
                    </div>
                  </div>

                  {/* 本机勿扰模式（DND）与系统锁屏自动静默 */}
                  <div
                    className="mt-4 rounded-lg border p-3 text-xs"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-semibold">{t('settingsView.desktop.dndTitle')}</span>
                        <span
                          className="rounded-full px-2 py-0.5 text-[0.75rem] font-medium"
                          style={{
                            background: desktopStatus.dnd_active
                              ? 'var(--askify-warning-bg)'
                              : desktopStatus.is_popup_owner !== false
                                ? 'var(--askify-positive-bg)'
                                : 'var(--askify-surface)',
                            color: desktopStatus.dnd_active
                              ? 'var(--askify-warning)'
                              : desktopStatus.is_popup_owner !== false
                                ? 'var(--askify-positive)'
                                : 'var(--askify-muted)',
                          }}
                        >
                          {desktopStatus.dnd_active
                            ? desktopStatus.dnd_until
                              ? t('settingsView.desktop.dndUntilBadge', {
                                  time: new Date(desktopStatus.dnd_until).toLocaleTimeString(
                                    getIntlLocale(),
                                    { hour: '2-digit', minute: '2-digit' },
                                  ),
                                })
                              : t('settingsView.desktop.dndIndefiniteBadge')
                            : desktopStatus.is_popup_owner !== false
                              ? t('settingsView.desktop.dndReceivingBadge')
                              : t('settingsView.desktop.dndOtherDeviceBadge')}
                        </span>
                      </div>

                      <div className="flex flex-wrap items-center gap-1.5">
                        {desktopStatus.dnd_active ? (
                          <button
                            type="button"
                            disabled={routingSaving}
                            onClick={() => void handleSetDesktopDND(false, 0)}
                            className="h-7 rounded-md px-2.5 text-[0.79rem] font-medium transition-opacity disabled:opacity-50"
                            style={{
                              background: 'var(--askify-accent)',
                              color: 'var(--askify-accent-fg)',
                            }}
                          >
                            {t('settingsView.desktop.dndDisableBtn')}
                          </button>
                        ) : (
                          <>
                            <button
                              type="button"
                              disabled={routingSaving}
                              onClick={() => void handleSetDesktopDND(true, 0)}
                              className="h-7 rounded-md border px-2.5 text-[0.79rem] font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                              style={{
                                borderColor: 'var(--askify-warning)',
                                background: 'var(--askify-warning-bg)',
                                color: 'var(--askify-warning)',
                              }}
                            >
                              {t('settingsView.desktop.dndEnableBtn')}
                            </button>
                            <button
                              type="button"
                              disabled={routingSaving}
                              onClick={() => void handleSetDesktopDND(true, 60)}
                              className="h-7 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-surface)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {t('settingsView.desktop.dnd1hBtn')}
                            </button>
                            <button
                              type="button"
                              disabled={routingSaving}
                              onClick={() => void handleSetDesktopDND(true, 120)}
                              className="h-7 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-surface)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {t('settingsView.desktop.dnd2hBtn')}
                            </button>
                          </>
                        )}
                      </div>
                    </div>
                    <p
                      className="text-[0.79rem] leading-relaxed"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t('settingsView.desktop.dndDesc')}
                    </p>
                  </div>

                  {/* 多桌面端互斥弹窗路由与在线桌面端列表（远端模式生效） */}
                  {desktopStatus.mode === 'remote' && (
                    <div
                      className="mt-3 rounded-lg border p-3 text-xs"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                        <div className="font-semibold">
                          {t('settingsView.desktop.routingTitle')}
                        </div>
                        <div className="flex flex-wrap items-center gap-1.5">
                          <button
                            type="button"
                            disabled={routingSaving}
                            onClick={() =>
                              void handleUpdatePopupRouting(
                                { claim_self: true },
                                t('settingsView.toast.claimSelfSuccess'),
                              )
                            }
                            className="h-7 rounded-md px-2.5 text-[0.79rem] font-medium transition-opacity disabled:opacity-50"
                            style={{
                              background: 'var(--askify-accent)',
                              color: 'var(--askify-accent-fg)',
                            }}
                          >
                            {t('settingsView.desktop.claimSelfBtn')}
                          </button>
                          <button
                            type="button"
                            disabled={routingSaving}
                            onClick={() => void handleRefreshOnlineDevices()}
                            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            <RefreshCw
                              className={`h-3 w-3 ${routingSaving ? 'animate-spin' : ''}`}
                            />
                            <span>{t('settingsView.desktop.refreshDevicesBtn')}</span>
                          </button>
                        </div>
                      </div>

                      <div className="mb-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
                        {(
                          [
                            'follow_active',
                            'single_device',
                            'mute_all',
                            'all_devices',
                          ] as readonly DesktopPopupRoutingMode[]
                        ).map((rmode) => {
                          const label = t(`settingsView.desktop.routingModes.${rmode}.label`)
                          const desc = t(`settingsView.desktop.routingModes.${rmode}.desc`)
                          const currentMode = desktopStatus.popup_routing?.mode ?? 'follow_active'
                          const active = currentMode === rmode
                          return (
                            <button
                              key={rmode}
                              type="button"
                              disabled={routingSaving}
                              onClick={() =>
                                void handleUpdatePopupRouting(
                                  {
                                    mode: rmode,
                                    active_device_id:
                                      rmode === 'single_device'
                                        ? desktopStatus.popup_routing?.active_device_id ||
                                          desktopStatus.device_id
                                        : desktopStatus.popup_routing?.active_device_id,
                                  },
                                  t('settingsView.toast.routingModeSwitched', { label }),
                                )
                              }
                              className="rounded-md border p-2 text-left transition-colors disabled:opacity-50"
                              style={{
                                borderColor: active
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-border)',
                                background: active
                                  ? 'var(--askify-accent-soft)'
                                  : 'var(--askify-surface)',
                              }}
                            >
                              <div
                                className="text-[0.82rem] font-semibold"
                                style={{
                                  color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                                }}
                              >
                                {label}
                              </div>
                              <div
                                className="mt-0.5 text-[0.75rem] leading-snug"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {desc}
                              </div>
                            </button>
                          )
                        })}
                      </div>

                      {/* 在线桌面端列表 */}
                      <div className="space-y-1.5">
                        <div
                          className="flex items-center justify-between text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          <span>
                            {t('settingsView.desktop.onlineDevicesHeader', {
                              count: desktopStatus.popup_routing?.devices?.length ?? 0,
                            })}
                          </span>
                          {desktopStatus.popup_routing?.effective_device_name && (
                            <span
                              className="font-mono-tabular"
                              style={{ color: 'var(--askify-accent)' }}
                            >
                              {t('settingsView.desktop.currentReceiver', {
                                name: desktopStatus.popup_routing.effective_device_name,
                              })}
                            </span>
                          )}
                        </div>

                        {(desktopStatus.popup_routing?.devices?.length ?? 0) === 0 ? (
                          <div
                            className="rounded-md border border-dashed px-3 py-3 text-center text-[0.79rem]"
                            style={{
                              borderColor: 'var(--askify-border)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            {t('settingsView.desktop.syncingHeartbeat')}
                          </div>
                        ) : (
                          desktopStatus.popup_routing!.devices.map((dev) => {
                            const isSelf = dev.device_id === desktopStatus.device_id
                            const isEffective =
                              desktopStatus.popup_routing?.effective_device_id === dev.device_id &&
                              !dev.dnd_active &&
                              !dev.locked
                            return (
                              <div
                                key={dev.device_id}
                                className="flex flex-wrap items-center justify-between gap-2 rounded-md border px-2.5 py-2"
                                style={{
                                  borderColor: isEffective
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-border)',
                                  background: 'var(--askify-surface)',
                                }}
                              >
                                <div className="flex min-w-0 flex-wrap items-center gap-2">
                                  <Monitor
                                    className="h-3.5 w-3.5 shrink-0"
                                    style={{
                                      color: isEffective
                                        ? 'var(--askify-accent)'
                                        : 'var(--askify-muted)',
                                    }}
                                  />
                                  <span
                                    className="font-medium"
                                    style={{ color: 'var(--askify-text)' }}
                                  >
                                    {dev.name}
                                  </span>
                                  {isSelf && (
                                    <span
                                      className="rounded px-1.5 py-0.5 text-[0.72rem] font-medium"
                                      style={{
                                        background: 'var(--askify-accent-soft)',
                                        color: 'var(--askify-accent)',
                                      }}
                                    >
                                      {t('settingsView.desktop.thisDeviceBadge')}
                                    </span>
                                  )}
                                  {dev.os && (
                                    <span
                                      className="font-mono-tabular text-[0.75rem]"
                                      style={{ color: 'var(--askify-muted)' }}
                                    >
                                      {dev.os}
                                    </span>
                                  )}
                                  {dev.dnd_active && (
                                    <span
                                      className="rounded-full px-1.5 py-0.5 text-[0.72rem]"
                                      style={{
                                        background: 'var(--askify-warning-bg)',
                                        color: 'var(--askify-warning)',
                                      }}
                                    >
                                      {t('settingsView.desktop.dndBadge')}
                                    </span>
                                  )}
                                  {dev.locked && (
                                    <span
                                      className="rounded-full px-1.5 py-0.5 text-[0.72rem]"
                                      style={{
                                        background: 'var(--askify-raised)',
                                        color: 'var(--askify-muted)',
                                      }}
                                    >
                                      {t('settingsView.desktop.lockedBadge')}
                                    </span>
                                  )}
                                  {isEffective && (
                                    <span
                                      className="rounded-full px-1.5 py-0.5 text-[0.72rem] font-medium"
                                      style={{
                                        background: 'var(--askify-positive-bg)',
                                        color: 'var(--askify-positive)',
                                      }}
                                    >
                                      {t('settingsView.desktop.receivingBadge')}
                                    </span>
                                  )}
                                </div>

                                <button
                                  type="button"
                                  disabled={routingSaving}
                                  onClick={() =>
                                    void handleUpdatePopupRouting(
                                      {
                                        mode: 'single_device',
                                        active_device_id: dev.device_id,
                                        active_device_name: dev.name,
                                      },
                                      t('settingsView.toast.lockedToDevice', { name: dev.name }),
                                    )
                                  }
                                  className="h-6 rounded border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                                  style={{
                                    borderColor: 'var(--askify-control)',
                                    background: 'var(--askify-raised)',
                                    color: 'var(--askify-text)',
                                  }}
                                >
                                  {t('settingsView.desktop.setAsPopupDeviceBtn')}
                                </button>
                              </div>
                            )
                          })
                        )}
                      </div>
                    </div>
                  )}
                </section>

                {/* Windows 系统通知接管（仅 Windows 桌面端渲染，本机隐私优先） */}
                <WindowsNotifyBridgeSection
                  platform={desktopStatus.platform}
                  dndActive={desktopStatus.dnd_active}
                  dndUntil={desktopStatus.dnd_until}
                  onDisableDND={() => void handleSetDesktopDND(false)}
                  scopeBadge={renderScopeBadge('local')}
                />

                {/* 后台内存策略（默认常驻不释放，供内存吃紧的设备按需开启） */}
                <section
                  id="sec-desktop-memory"
                  className="scroll-mt-4 rounded-xl border p-4"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 text-sm font-semibold">
                      <Cpu className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                      <span>{t('settingsView.desktop.memoryTitle')}</span>
                      {renderScopeBadge('local')}
                    </div>
                    <button
                      type="button"
                      disabled={releasingMemory || desktopSaving}
                      onClick={() => void handleReleaseDesktopMemory()}
                      className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-[0.79rem] font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                      title={t('settingsView.desktop.releaseMemoryTitle')}
                    >
                      <span>
                        {releasingMemory
                          ? t('settingsView.desktop.releasingMemory')
                          : t('settingsView.desktop.releaseMemoryBtn')}
                      </span>
                    </button>
                  </div>
                  <p
                    className="mb-3 text-xs leading-relaxed"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('settingsView.desktop.memoryDesc')}
                  </p>

                  {/* WebView 存活状态条 */}
                  <div className="mb-3 grid grid-cols-1 gap-2 text-xs sm:grid-cols-2">
                    {(
                      [
                        [
                          'main',
                          t('settingsView.desktop.mainWebviewLabel'),
                          desktopStatus.main_window_state,
                        ],
                        [
                          'popup',
                          t('settingsView.desktop.popupWebviewLabel'),
                          desktopStatus.popup_window_state,
                        ],
                      ] as const
                    ).map(([id, label, st]) => {
                      const info = windowLifecycleLabel(st)
                      return (
                        <div
                          key={id}
                          className="flex items-center justify-between rounded-lg border px-3 py-2"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-raised)',
                          }}
                        >
                          <span style={{ color: 'var(--askify-muted)' }}>{label}</span>
                          <span
                            className="font-mono-tabular rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                            style={{
                              background:
                                info.tone === 'positive'
                                  ? 'var(--askify-positive-bg)'
                                  : info.tone === 'accent'
                                    ? 'var(--askify-accent-soft)'
                                    : 'var(--askify-surface)',
                              color:
                                info.tone === 'positive'
                                  ? 'var(--askify-positive)'
                                  : info.tone === 'accent'
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-muted)',
                            }}
                          >
                            {info.label}
                          </span>
                        </div>
                      )
                    })}
                  </div>

                  {/* 三档主窗后台策略 */}
                  <div className="grid grid-cols-1 gap-2 text-xs sm:grid-cols-3">
                    {(['keep', 'idle', 'aggressive'] as const).map((modeKey) => {
                      const title = t(`settingsView.desktop.memoryModes.${modeKey}.title`)
                      const desc = t(`settingsView.desktop.memoryModes.${modeKey}.desc`)
                      const currentMode: DesktopBackgroundMemoryMode =
                        desktopStatus.background_memory_mode || 'keep'
                      const active = currentMode === modeKey
                      return (
                        <button
                          key={modeKey}
                          type="button"
                          disabled={desktopSaving}
                          onClick={() =>
                            void handleDesktopPrefPatch(
                              { background_memory_mode: modeKey },
                              t('settingsView.toast.memoryModeSwitched', { title }),
                            )
                          }
                          className="flex flex-col gap-1 rounded-lg border p-3 text-left transition-colors disabled:opacity-50"
                          style={{
                            borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                            background: active
                              ? 'var(--askify-accent-soft)'
                              : 'var(--askify-raised)',
                          }}
                        >
                          <div
                            className="text-xs font-semibold"
                            style={{ color: 'var(--askify-text)' }}
                          >
                            {title}
                          </div>
                          <div
                            className="text-[0.79rem] leading-snug"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {desc}
                          </div>
                        </button>
                      )
                    })}
                  </div>

                  {/* idle 模式闲置分钟数 + 弹窗闲置回收开关 */}
                  <div className="mt-3 flex flex-wrap items-center justify-between gap-3 text-xs">
                    {(desktopStatus.background_memory_mode || 'keep') === 'idle' && (
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span style={{ color: 'var(--askify-muted)' }}>
                          {t('settingsView.desktop.idleReleaseDurationLabel')}
                        </span>
                        {IDLE_RELEASE_MINUTES_PRESETS.map((mins) => {
                          const currentMins = desktopStatus.idle_release_minutes || 5
                          const active = currentMins === mins
                          return (
                            <button
                              key={mins}
                              type="button"
                              disabled={desktopSaving}
                              onClick={() =>
                                void handleDesktopPrefPatch(
                                  { idle_release_minutes: mins },
                                  t('settingsView.toast.idleReleaseUpdated', { mins }),
                                )
                              }
                              className="font-mono-tabular rounded-md border px-2 py-0.5 text-[0.79rem] transition-colors disabled:opacity-50"
                              style={{
                                borderColor: active
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-border)',
                                background: active
                                  ? 'var(--askify-accent-soft)'
                                  : 'var(--askify-raised)',
                                color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                                fontWeight: active ? 600 : 400,
                              }}
                            >
                              {t('settingsView.desktop.minutesUnit', { mins })}
                            </button>
                          )
                        })}
                      </div>
                    )}

                    <label className="flex cursor-pointer items-center gap-2">
                      <input
                        type="checkbox"
                        disabled={desktopSaving}
                        checked={Boolean(desktopStatus.popup_idle_release)}
                        onChange={(e) =>
                          void handleDesktopPrefPatch(
                            { popup_idle_release: e.target.checked },
                            e.target.checked
                              ? t('settingsView.toast.popupIdleReleaseOn')
                              : t('settingsView.toast.popupIdleReleaseOff'),
                          )
                        }
                      />
                      <span>{t('settingsView.desktop.popupIdleReleaseLabel')}</span>
                    </label>
                  </div>
                </section>
              </>
            )}

            {/* 外观皮肤、强调色、界面密度与默认布局（本机浏览器独立存储） */}
            <section
              id="sec-theme"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-sm font-semibold">
                  <Palette className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                  <span>{t('settingsView.theme.title')}</span>
                  {renderScopeBadge('synced')}
                </div>
                <button
                  type="button"
                  onClick={handleResetAppearance}
                  className="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[0.79rem] transition-colors hover:opacity-85"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  <RotateCcw className="h-3 w-3" />
                  <span>{t('settingsView.theme.resetBtn')}</span>
                </button>
              </div>

              <div className="space-y-4 text-xs">
                {/* 0. 界面语言 / Language 切换 */}
                <div
                  className="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2.5"
                  style={{
                    borderColor: 'var(--askify-rule)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  <div>
                    <div
                      className="flex items-center gap-1.5 font-medium"
                      style={{ color: 'var(--askify-text)' }}
                    >
                      <Languages
                        className="h-3.5 w-3.5"
                        style={{ color: 'var(--askify-accent)' }}
                      />
                      <span>{t('settingsView.theme.languageLabel')}</span>
                    </div>
                    <div className="mt-0.5 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.languageDesc')}
                    </div>
                  </div>
                  <div
                    role="group"
                    aria-label={t('common.switchLanguage')}
                    className="inline-flex items-center rounded-md border p-0.5"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                    }}
                  >
                    {LOCALE_OPTIONS.map((opt) => {
                      const active = currentLocale === opt.value
                      return (
                        <button
                          key={opt.value}
                          type="button"
                          aria-pressed={active}
                          onClick={() => setAppLocale(opt.value)}
                          className="rounded px-2.5 py-1 text-[0.79rem] transition-colors"
                          style={{
                            background: active ? 'var(--askify-accent-soft)' : 'transparent',
                            color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                            fontWeight: active ? 600 : 400,
                          }}
                        >
                          {opt.label}
                        </button>
                      )
                    })}
                  </div>
                </div>

                {/* 1. 皮肤模式（含跟随系统） */}
                <div>
                  <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                    <span className="font-medium" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.skinLabel')}
                    </span>
                    {appearance.themeMode === 'system' && (
                      <span
                        className="font-mono-tabular text-[0.79rem]"
                        style={{ color: 'var(--askify-accent)' }}
                      >
                        {t('settingsView.theme.currentEffective', {
                          theme: t(`settingsView.theme.skins.${effectiveTheme}.name`),
                        })}
                      </span>
                    )}
                  </div>
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
                    {(
                      [
                        ['sheet', '#f3f6f8', '#1b6c80'],
                        ['sepia', '#f1ece2', '#1f6f54'],
                        ['darkroom', '#0e1013', '#34d399'],
                        ['system', 'linear-gradient(135deg, #f3f6f8 50%, #0e1013 50%)', '#2f70bb'],
                      ] as const
                    ).map(([key, bgSwatch, accentSwatch]) => {
                      const active = appearance.themeMode === key
                      return (
                        <button
                          key={key}
                          type="button"
                          onClick={() => patchAppearance({ themeMode: key })}
                          className="flex flex-col gap-1.5 rounded-lg border p-2.5 text-left transition-colors"
                          style={{
                            borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                            background: active
                              ? 'var(--askify-accent-soft)'
                              : 'var(--askify-raised)',
                          }}
                        >
                          <div className="flex items-center justify-between gap-1">
                            <span
                              className="text-xs font-semibold"
                              style={{ color: 'var(--askify-text)' }}
                            >
                              {t(`settingsView.theme.skins.${key}.name`)}
                            </span>
                            <span className="flex items-center gap-1">
                              <span
                                className="h-3.5 w-3.5 rounded-full border"
                                style={{
                                  background: bgSwatch,
                                  borderColor: 'var(--askify-control)',
                                }}
                              />
                              <span
                                className="h-3.5 w-3.5 rounded-full"
                                style={{ background: accentSwatch }}
                              />
                            </span>
                          </div>
                          <span
                            className="text-[0.79rem] leading-snug"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {t(`settingsView.theme.skins.${key}.desc`)}
                          </span>
                        </button>
                      )
                    })}
                  </div>

                  {appearance.themeMode === 'system' && (
                    <div
                      className="mt-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2"
                      style={{
                        borderColor: 'var(--askify-rule)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <span className="text-[0.82rem]" style={{ color: 'var(--askify-muted)' }}>
                        {t('settingsView.theme.systemLightLabel')}
                      </span>
                      <div className="inline-flex items-center gap-1.5">
                        {(['sheet', 'sepia'] as const).map((lightKey) => {
                          const active = appearance.systemLightTheme === lightKey
                          return (
                            <button
                              key={lightKey}
                              type="button"
                              onClick={() =>
                                patchAppearance({
                                  systemLightTheme: lightKey as LightThemeVariant,
                                })
                              }
                              className="rounded-md border px-2.5 py-0.5 text-[0.79rem] transition-colors"
                              style={{
                                borderColor: active
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-border)',
                                background: active
                                  ? 'var(--askify-accent-soft)'
                                  : 'var(--askify-surface)',
                                color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                                fontWeight: active ? 600 : 400,
                              }}
                            >
                              {t(`settingsView.theme.skins.${lightKey}.name`)}
                            </button>
                          )
                        })}
                      </div>
                    </div>
                  )}
                </div>

                {/* 2. 主强调色预设 + 界面密度 + 减弱动效 */}
                <div
                  className="grid grid-cols-1 gap-3 border-t pt-3.5 md:grid-cols-3"
                  style={{ borderColor: 'var(--askify-rule)' }}
                >
                  <div>
                    <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.accentLabel')}
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {ACCENT_PRESETS.map((preset) => {
                        const active = appearance.accentPreset === preset.value
                        return (
                          <button
                            key={preset.value}
                            type="button"
                            onClick={() => patchAppearance({ accentPreset: preset.value })}
                            className="inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-[0.79rem] transition-colors"
                            style={{
                              borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                              background: active
                                ? 'var(--askify-accent-soft)'
                                : 'var(--askify-raised)',
                              color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                              fontWeight: active ? 600 : 400,
                            }}
                          >
                            <span
                              className="h-2.5 w-2.5 rounded-full"
                              style={{ background: preset.swatch }}
                            />
                            <span>{preset.label}</span>
                          </button>
                        )
                      })}
                    </div>
                  </div>

                  <div>
                    <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.densityLabel')}
                    </div>
                    <div
                      className="inline-flex items-center rounded-md border p-0.5"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      {(['comfortable', 'compact'] as const).map((dKey) => {
                        const active = appearance.density === dKey
                        return (
                          <button
                            key={dKey}
                            type="button"
                            onClick={() => patchAppearance({ density: dKey as UiDensity })}
                            className="rounded px-2.5 py-1 text-[0.79rem] transition-colors"
                            style={{
                              background: active ? 'var(--askify-surface)' : 'transparent',
                              color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                              fontWeight: active ? 600 : 400,
                            }}
                          >
                            {t(`settingsView.theme.density.${dKey}`)}
                          </button>
                        )
                      })}
                    </div>
                    <div className="mt-1 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.densityHint')}
                    </div>
                  </div>

                  <div>
                    <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.motionLabel')}
                    </div>
                    <div
                      className="inline-flex items-center rounded-md border p-0.5"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      {(['system', 'normal', 'reduced'] as const).map((mKey) => {
                        const active = appearance.motion === mKey
                        return (
                          <button
                            key={mKey}
                            type="button"
                            onClick={() => patchAppearance({ motion: mKey as MotionPreference })}
                            className="rounded px-2 py-1 text-[0.79rem] transition-colors"
                            style={{
                              background: active ? 'var(--askify-surface)' : 'transparent',
                              color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                              fontWeight: active ? 600 : 400,
                            }}
                          >
                            {t(`settingsView.theme.motion.${mKey}`)}
                          </button>
                        )
                      })}
                    </div>
                    <div className="mt-1 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.motionHint')}
                    </div>
                  </div>
                </div>

                {/* 3. 默认侧栏形态 & 截图画布默认底色 */}
                <div
                  className="grid grid-cols-1 gap-3 border-t pt-3.5 sm:grid-cols-2"
                  style={{ borderColor: 'var(--askify-rule)' }}
                >
                  <div>
                    <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.navLabel')}
                    </div>
                    <div
                      className="inline-flex items-center rounded-md border p-0.5"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      {(['rail', 'expanded', 'hidden'] as const).map((navKey) => {
                        const active = appearance.defaultNavState === navKey
                        return (
                          <button
                            key={navKey}
                            type="button"
                            onClick={() =>
                              patchAppearance({ defaultNavState: navKey as NavRailState })
                            }
                            className="rounded px-2.5 py-1 text-[0.79rem] transition-colors"
                            style={{
                              background: active ? 'var(--askify-surface)' : 'transparent',
                              color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                              fontWeight: active ? 600 : 400,
                            }}
                          >
                            {t(`settingsView.theme.nav.${navKey}`)}
                          </button>
                        )
                      })}
                    </div>
                  </div>

                  <div>
                    <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.theme.canvasToneLabel')}
                    </div>
                    <div
                      className="inline-flex items-center rounded-md border p-0.5"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      {(['auto', 'light', 'dark', 'checker'] as const).map((toneKey) => {
                        const active = appearance.defaultCanvasTone === toneKey
                        return (
                          <button
                            key={toneKey}
                            type="button"
                            onClick={() =>
                              patchAppearance({ defaultCanvasTone: toneKey as CanvasWellTone })
                            }
                            className="rounded px-2.5 py-1 text-[0.79rem] transition-colors"
                            style={{
                              background: active ? 'var(--askify-surface)' : 'transparent',
                              color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                              fontWeight: active ? 600 : 400,
                            }}
                          >
                            {t(`settingsView.theme.canvasTone.${toneKey}`)}
                          </button>
                        )
                      })}
                    </div>
                  </div>
                </div>

                {/* 界面外观实时联动预览（皮肤 / 强调色 / 密度 / 侧栏形态 / 画布底色 / 动效） */}
                <div className="border-t pt-3.5" style={{ borderColor: 'var(--askify-rule)' }}>
                  <InterfaceAppearancePreview
                    appearance={appearance}
                    effectiveTheme={effectiveTheme}
                    reducedMotion={reducedMotion}
                  />
                </div>
              </div>
            </section>

            {/* 字体与阅读排版设置（界面缩放 + Markdown 独立字号/行高/宽幅/代码换行 + 正文/等宽字体族） */}
            <section
              id="sec-typography"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
                <Type className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('settingsView.typography.title')}</span>
                {renderScopeBadge('synced')}
              </div>

              <div className="space-y-4 text-xs">
                {/* 1. 界面整体缩放 */}
                <div>
                  <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                    {t('settingsView.typography.fontScaleLabel')}
                  </div>
                  <div className="grid grid-cols-2 gap-2 sm:grid-cols-5">
                    {UI_FONT_SCALE_OPTIONS.map((opt) => {
                      const active = appearance.fontScale === opt.value
                      return (
                        <button
                          key={opt.value}
                          type="button"
                          onClick={() => patchAppearance({ fontScale: opt.value })}
                          className="rounded-lg border px-3 py-2 text-left transition-colors"
                          style={{
                            borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                            background: active
                              ? 'var(--askify-accent-soft)'
                              : 'var(--askify-raised)',
                          }}
                        >
                          <div
                            className="font-mono-tabular text-xs font-semibold"
                            style={{
                              color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                            }}
                          >
                            {opt.label}
                          </div>
                          <div
                            className="mt-0.5 text-[0.75rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {opt.desc}
                          </div>
                        </button>
                      )
                    })}
                  </div>
                </div>

                {/* 2. Markdown 独立阅读字号、行高、宽幅与代码换行 */}
                <div
                  className="grid grid-cols-1 gap-3 border-t pt-3.5 md:grid-cols-2"
                  style={{ borderColor: 'var(--askify-rule)' }}
                >
                  <div>
                    <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.typography.mdFontSizeLabel')}
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {MARKDOWN_FONT_SIZE_OPTIONS.map((sz) => {
                        const active = appearance.markdownFontSize === sz
                        return (
                          <button
                            key={sz}
                            type="button"
                            onClick={() => patchAppearance({ markdownFontSize: sz })}
                            className="font-mono-tabular rounded-md border px-2.5 py-1 text-[0.82rem] transition-colors"
                            style={{
                              borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                              background: active
                                ? 'var(--askify-accent-soft)'
                                : 'var(--askify-raised)',
                              color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                              fontWeight: active ? 600 : 400,
                            }}
                          >
                            {sz}px{sz === 14 ? t('settingsView.typography.defaultTag') : ''}
                          </button>
                        )
                      })}
                    </div>
                  </div>

                  <div>
                    <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.typography.mdLayoutLabel')}
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <div
                        className="inline-flex items-center rounded-md border p-0.5"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                        }}
                      >
                        {(['compact', 'normal', 'relaxed'] as const).map((lhKey) => {
                          const active = appearance.markdownLineHeight === lhKey
                          return (
                            <button
                              key={lhKey}
                              type="button"
                              onClick={() =>
                                patchAppearance({
                                  markdownLineHeight: lhKey as MarkdownLineHeight,
                                })
                              }
                              className="rounded px-2 py-1 text-[0.79rem] transition-colors"
                              style={{
                                background: active ? 'var(--askify-surface)' : 'transparent',
                                color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                                fontWeight: active ? 600 : 400,
                              }}
                            >
                              {t(`settingsView.typography.lineHeight.${lhKey}`)}
                            </button>
                          )
                        })}
                      </div>

                      <div
                        className="inline-flex items-center rounded-md border p-0.5"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                        }}
                      >
                        {(['readable', 'full'] as const).map((wKey) => {
                          const active = appearance.markdownWidth === wKey
                          return (
                            <button
                              key={wKey}
                              type="button"
                              onClick={() =>
                                patchAppearance({ markdownWidth: wKey as MarkdownWidthMode })
                              }
                              className="rounded px-2 py-1 text-[0.79rem] transition-colors"
                              style={{
                                background: active ? 'var(--askify-surface)' : 'transparent',
                                color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                                fontWeight: active ? 600 : 400,
                              }}
                            >
                              {t(`settingsView.typography.width.${wKey}`)}
                            </button>
                          )
                        })}
                      </div>
                    </div>

                    <label className="mt-2 inline-flex cursor-pointer items-center gap-1.5 text-[0.82rem]">
                      <input
                        type="checkbox"
                        checked={appearance.markdownCodeWrap}
                        onChange={(e) => patchAppearance({ markdownCodeWrap: e.target.checked })}
                      />
                      <span>{t('settingsView.typography.codeWrapLabel')}</span>
                    </label>
                  </div>
                </div>

                {/* 3. 正文字体族 & 等宽字体族（含自定义本机字体名） */}
                <div
                  className="grid grid-cols-1 gap-3 border-t pt-3.5 sm:grid-cols-2"
                  style={{ borderColor: 'var(--askify-rule)' }}
                >
                  <div className="space-y-2">
                    <label
                      htmlFor="ui-font-preset"
                      className="block font-medium"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t('settingsView.typography.uiFontLabel')}
                    </label>
                    <select
                      id="ui-font-preset"
                      value={appearance.uiFontPreset}
                      onChange={(e) =>
                        patchAppearance({
                          uiFontPreset: e.target.value as AppearanceSettings['uiFontPreset'],
                        })
                      }
                      className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      {UI_FONT_PRESETS.map((p) => (
                        <option key={p.value} value={p.value}>
                          {p.label}
                        </option>
                      ))}
                    </select>
                    {appearance.uiFontPreset === 'custom' && (
                      <div className="space-y-1.5">
                        <input
                          type="text"
                          value={appearance.customUiFont}
                          onChange={(e) =>
                            patchAppearance({
                              customUiFont: e.target.value
                                .replace(/[\r\n\t;"'{}<>\\]/g, '')
                                .slice(0, 64),
                            })
                          }
                          onBlur={(e) =>
                            patchAppearance({
                              customUiFont: sanitizeCustomFontName(e.target.value),
                            })
                          }
                          placeholder={t('settingsView.typography.customUiPlaceholder')}
                          className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        />
                        <div className="flex flex-wrap items-center gap-1">
                          <span className="text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                            {t('settingsView.typography.quickFillLabel')}
                          </span>
                          {CUSTOM_UI_FONT_SUGGESTIONS.map((fname) => (
                            <button
                              key={fname}
                              type="button"
                              onClick={() => patchAppearance({ customUiFont: fname })}
                              className="rounded border px-1.5 py-0.5 text-[0.75rem] transition-colors hover:opacity-85"
                              style={{
                                borderColor:
                                  appearance.customUiFont === fname
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-border)',
                                background:
                                  appearance.customUiFont === fname
                                    ? 'var(--askify-accent-soft)'
                                    : 'var(--askify-raised)',
                                color:
                                  appearance.customUiFont === fname
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-muted)',
                              }}
                            >
                              {fname}
                            </button>
                          ))}
                        </div>
                      </div>
                    )}
                  </div>

                  <div className="space-y-2">
                    <label
                      htmlFor="mono-font-preset"
                      className="block font-medium"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t('settingsView.typography.monoFontLabel')}
                    </label>
                    <select
                      id="mono-font-preset"
                      value={appearance.monoFontPreset}
                      onChange={(e) =>
                        patchAppearance({
                          monoFontPreset: e.target.value as AppearanceSettings['monoFontPreset'],
                        })
                      }
                      className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      {MONO_FONT_PRESETS.map((p) => (
                        <option key={p.value} value={p.value}>
                          {p.label}
                        </option>
                      ))}
                    </select>
                    {appearance.monoFontPreset === 'custom' && (
                      <div className="space-y-1.5">
                        <input
                          type="text"
                          value={appearance.customMonoFont}
                          onChange={(e) =>
                            patchAppearance({
                              customMonoFont: e.target.value
                                .replace(/[\r\n\t;"'{}<>\\]/g, '')
                                .slice(0, 64),
                            })
                          }
                          onBlur={(e) =>
                            patchAppearance({
                              customMonoFont: sanitizeCustomFontName(e.target.value),
                            })
                          }
                          placeholder={t('settingsView.typography.customMonoPlaceholder')}
                          className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        />
                        <div className="flex flex-wrap items-center gap-1">
                          <span className="text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                            {t('settingsView.typography.quickFillLabel')}
                          </span>
                          {CUSTOM_MONO_FONT_SUGGESTIONS.map((fname) => (
                            <button
                              key={fname}
                              type="button"
                              onClick={() => patchAppearance({ customMonoFont: fname })}
                              className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.75rem] transition-colors hover:opacity-85"
                              style={{
                                borderColor:
                                  appearance.customMonoFont === fname
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-border)',
                                background:
                                  appearance.customMonoFont === fname
                                    ? 'var(--askify-accent-soft)'
                                    : 'var(--askify-raised)',
                                color:
                                  appearance.customMonoFont === fname
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-muted)',
                              }}
                            >
                              {fname}
                            </button>
                          ))}
                        </div>
                      </div>
                    )}
                  </div>
                </div>

                {/* 完整实时排版与 Markdown 预览台 */}
                <TypographyReadingPreview appearance={appearance} />
              </div>
            </section>

            {/* 快捷键与提交偏好 */}
            <section
              id="sec-shortcuts"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
                <Keyboard className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('settingsView.shortcuts.title')}</span>
                {renderScopeBadge('local')}
              </div>
              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                {(['ctrl_enter', 'enter'] as const).map((key) => {
                  const active = submitShortcut === key
                  return (
                    <button
                      key={key}
                      type="button"
                      onClick={() => onSubmitShortcutChange(key)}
                      className="rounded-lg border p-3 text-left transition-colors"
                      style={{
                        borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                      }}
                    >
                      <div
                        className="text-xs font-semibold"
                        style={{ color: 'var(--askify-text)' }}
                      >
                        {t(`settingsView.shortcuts.modes.${key}.title`)}
                      </div>
                      <div
                        className="mt-1 text-[0.82rem] leading-snug"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t(`settingsView.shortcuts.modes.${key}.desc`)}
                      </div>
                    </button>
                  )
                })}
              </div>
              <div
                className="font-mono-tabular mt-3 flex flex-wrap gap-x-4 gap-y-1 text-[0.79rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                <span>{t('settingsView.shortcuts.nonInputPrefix')}</span>
                <span>{t('settingsView.shortcuts.approve')}</span>
                <span>{t('settingsView.shortcuts.focusComment')}</span>
                <span>{t('settingsView.shortcuts.queue')}</span>
                <span>{t('settingsView.shortcuts.shortcutsPanel')}</span>
                <span>{t('settingsView.shortcuts.immersive')}</span>
                <span>{t('settingsView.shortcuts.exitImmersive')}</span>
                <span>{t('settingsView.shortcuts.switchCompare')}</span>
                <span>{t('settingsView.shortcuts.flipPage')}</span>
              </div>
            </section>

            {/* 提示音效设置（4 套内置音色 + 自定义上传到 Blob/RustFS） */}
            <section
              id="sec-sounds"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-sm font-semibold">
                  <Volume2 className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                  <span>{t('settingsView.sounds.title')}</span>
                  {renderScopeBadge('synced')}
                </div>
                <label
                  className="flex cursor-pointer items-center gap-2 text-xs font-medium"
                  title={t('settingsView.sounds.muteTitle')}
                >
                  <input
                    type="checkbox"
                    checked={soundSettings.enabled}
                    onChange={(e) =>
                      onSoundSettingsChange({ ...soundSettings, enabled: e.target.checked })
                    }
                  />
                  <span>
                    {soundSettings.enabled
                      ? t('settingsView.sounds.localEnabled')
                      : t('settingsView.sounds.localMuted')}
                  </span>
                </label>
              </div>

              <div className="space-y-3.5 text-xs">
                {/* 音量控制 + 一键切换整套内置风格 */}
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex min-w-[200px] flex-1 items-center gap-3">
                    <span className="shrink-0" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.sounds.defaultVolumeLabel')}
                    </span>
                    <input
                      type="range"
                      min={0}
                      max={100}
                      step={5}
                      value={Math.round(soundSettings.volume * 100)}
                      onChange={(e) =>
                        onSoundSettingsChange({
                          ...soundSettings,
                          volume: Number(e.target.value) / 100,
                        })
                      }
                      onPointerUp={(e) => {
                        const vol = Number((e.currentTarget as HTMLInputElement).value) / 100
                        if (vol > 0) {
                          playSoundCue(
                            'step',
                            { ...soundSettings, volume: vol },
                            draft.sounds,
                            true,
                          )
                        }
                      }}
                      onKeyUp={(e) => {
                        if (
                          e.key === 'ArrowLeft' ||
                          e.key === 'ArrowRight' ||
                          e.key === 'ArrowUp' ||
                          e.key === 'ArrowDown'
                        ) {
                          const vol = Number((e.currentTarget as HTMLInputElement).value) / 100
                          if (vol > 0) {
                            playSoundCue(
                              'step',
                              { ...soundSettings, volume: vol },
                              draft.sounds,
                              true,
                            )
                          }
                        }
                      }}
                      className="flex-1"
                    />
                    <span
                      className="font-mono-tabular w-9 text-right"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {Math.round(soundSettings.volume * 100)}%
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-1.5">
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.sounds.applyPresetAllLabel')}
                    </span>
                    {BUILTIN_SOUND_PRESETS.map((p) => (
                      <button
                        key={p.key}
                        type="button"
                        disabled={saving}
                        onClick={() => void handleApplyPresetAll(p.key)}
                        className="rounded border px-2 py-0.5 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-text)',
                        }}
                        title={p.desc}
                      >
                        {t(`settingsView.sounds.presetShort.${p.key}`)}
                      </button>
                    ))}
                  </div>
                </div>

                {/* 4 个事件槽位独立配置 */}
                <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                  {SOUND_SLOTS.map((slot) => {
                    const asset = draft.sounds?.[slot.cue]
                    const isCustom = asset?.source === 'blob' || asset?.source === 'url'
                    const currentPreset: BuiltinSoundPreset = asset?.preset ?? 'chime'
                    const isUploading = uploadingCue === slot.cue
                    return (
                      <div
                        key={slot.cue}
                        className="flex flex-col justify-between gap-2.5 rounded-lg border p-3"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                        }}
                      >
                        <div className="flex items-start justify-between gap-2">
                          <label className="flex cursor-pointer items-start gap-2">
                            <input
                              type="checkbox"
                              checked={soundSettings[slot.toggleField]}
                              onChange={(e) =>
                                onSoundSettingsChange({
                                  ...soundSettings,
                                  [slot.toggleField]: e.target.checked,
                                })
                              }
                              className="mt-0.5"
                            />
                            <span>
                              <span
                                className="block font-semibold"
                                style={{ color: 'var(--askify-text)' }}
                              >
                                {t(`settingsView.sounds.slots.${slot.cue}.label`)}
                              </span>
                              <span
                                className="mt-0.5 block text-[0.79rem] leading-snug"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t(`settingsView.sounds.slots.${slot.cue}.desc`)}
                              </span>
                            </span>
                          </label>

                          <button
                            type="button"
                            onClick={() =>
                              playSoundCue(slot.cue, soundSettings, draft.sounds, true)
                            }
                            className="inline-flex shrink-0 items-center gap-1 rounded border px-2 py-1 text-[0.79rem] font-medium transition-colors hover:opacity-85"
                            style={{
                              borderColor: 'var(--askify-control)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-text)',
                            }}
                          >
                            <Play className="h-3 w-3" />
                            <span>{t('settingsView.sounds.previewBtn')}</span>
                          </button>
                        </div>

                        <div className="flex flex-wrap items-center gap-1.5">
                          {isCustom ? (
                            <>
                              <span
                                className="font-mono-tabular max-w-[170px] truncate rounded px-2 py-1 text-[0.79rem] font-medium"
                                style={{
                                  background: 'var(--askify-accent-soft)',
                                  color: 'var(--askify-accent)',
                                }}
                                title={asset.filename || asset.blob_id || asset.url}
                              >
                                {t('settingsView.sounds.customLabel', {
                                  name: asset.filename || asset.blob_id || 'audio',
                                })}
                              </span>
                              <button
                                type="button"
                                disabled={saving || isUploading}
                                onClick={() => void handleResetSoundSlot(slot.cue)}
                                className="inline-flex items-center gap-1 rounded border px-2 py-1 text-[0.79rem] transition-colors hover:opacity-85"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-surface)',
                                  color: 'var(--askify-muted)',
                                }}
                              >
                                <RotateCcw className="h-3 w-3" />
                                <span>{t('settingsView.sounds.restoreBuiltinBtn')}</span>
                              </button>
                            </>
                          ) : (
                            <select
                              value={currentPreset}
                              disabled={saving || isUploading}
                              onChange={(e) =>
                                void handleSelectBuiltinPreset(
                                  slot.cue,
                                  e.target.value as BuiltinSoundPreset,
                                )
                              }
                              className="h-7 flex-1 rounded border px-2 text-[0.82rem] outline-none"
                              style={{
                                borderColor: 'var(--askify-control)',
                                background: 'var(--askify-surface)',
                                color: 'var(--askify-text)',
                              }}
                            >
                              {BUILTIN_SOUND_PRESETS.map((p) => (
                                <option key={p.key} value={p.key}>
                                  {t('settingsView.sounds.builtinOption', { label: p.label })}
                                </option>
                              ))}
                            </select>
                          )}

                          <input
                            ref={(el) => {
                              fileInputRefs.current[slot.cue] = el
                            }}
                            type="file"
                            accept="audio/*,.mp3,.wav,.ogg,.m4a,.webm"
                            className="hidden"
                            onChange={(e) => {
                              const file = e.target.files?.[0]
                              e.target.value = ''
                              void handleUploadSoundFile(slot.cue, file)
                            }}
                          />
                          <button
                            type="button"
                            disabled={saving || isUploading}
                            onClick={() => fileInputRefs.current[slot.cue]?.click()}
                            className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.79rem] font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                            style={{
                              borderColor: 'var(--askify-control)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-text)',
                            }}
                            title={t('settingsView.sounds.uploadTitle')}
                          >
                            <Upload className="h-3 w-3" />
                            <span>
                              {isUploading
                                ? t('settingsView.sounds.uploading')
                                : t('settingsView.sounds.uploadBtn')}
                            </span>
                          </button>
                        </div>
                      </div>
                    )
                  })}
                </div>
              </div>
            </section>

            {/* 免打扰时段（跨设备同步） */}
            <section
              id="sec-quiet-hours"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2 text-sm font-semibold">
                  <Moon className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                  <span>{t('settingsView.quietHours.title')}</span>
                  {renderScopeBadge('synced')}
                  {quietHoursNowActive && (
                    <span
                      className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium"
                      style={{
                        background: 'var(--askify-warning-bg)',
                        color: 'var(--askify-warning)',
                      }}
                    >
                      {t('settingsView.quietHours.activeNow')}
                    </span>
                  )}
                </div>

                <label
                  className="flex cursor-pointer items-center gap-2 text-xs font-medium"
                  style={{ color: 'var(--askify-text)' }}
                >
                  <input
                    type="checkbox"
                    checked={quietHours.enabled}
                    disabled={saving}
                    onChange={(e) => void persistQuietHours({ enabled: e.target.checked })}
                    className="h-4 w-4 rounded accent-[var(--askify-accent)]"
                  />
                  <span>
                    {quietHours.enabled
                      ? t('settingsView.quietHours.enabledLabel')
                      : t('settingsView.quietHours.disabledLabel')}
                  </span>
                </label>
              </div>

              <p className="mb-3 text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.quietHours.desc')}
              </p>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <label className="flex flex-col gap-1 text-xs">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('settingsView.quietHours.startLabel')}
                  </span>
                  <input
                    type="time"
                    value={quietHours.start || '23:00'}
                    disabled={saving}
                    onChange={(e) => {
                      if (e.target.value) {
                        void persistQuietHours({ start: e.target.value })
                      }
                    }}
                    className="font-mono-tabular h-8 rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </label>

                <label className="flex flex-col gap-1 text-xs">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('settingsView.quietHours.endLabel')}
                  </span>
                  <input
                    type="time"
                    value={quietHours.end || '08:00'}
                    disabled={saving}
                    onChange={(e) => {
                      if (e.target.value) {
                        void persistQuietHours({ end: e.target.value })
                      }
                    }}
                    className="font-mono-tabular h-8 rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </label>

                <label className="flex flex-col gap-1 text-xs">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('settingsView.quietHours.timezoneLabel')}
                  </span>
                  <select
                    value={quietHours.timezone || ''}
                    disabled={saving}
                    onChange={(e) => void persistQuietHours({ timezone: e.target.value })}
                    className="h-8 rounded-md border px-2 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <option value="">{t('settingsView.quietHours.timezoneServerDefault')}</option>
                    {browserTimezone &&
                      ![
                        'Asia/Shanghai',
                        'Asia/Tokyo',
                        'UTC',
                        'America/Los_Angeles',
                        'America/New_York',
                        'Europe/London',
                      ].includes(browserTimezone) && (
                        <option value={browserTimezone}>{browserTimezone}</option>
                      )}
                    <option value="Asia/Shanghai">Asia/Shanghai (UTC+8)</option>
                    <option value="Asia/Tokyo">Asia/Tokyo (UTC+9)</option>
                    <option value="UTC">UTC</option>
                    <option value="Europe/London">Europe/London</option>
                    <option value="America/New_York">America/New_York</option>
                    <option value="America/Los_Angeles">America/Los_Angeles</option>
                  </select>
                </label>
              </div>

              <div
                className="mt-3 flex flex-col gap-2 rounded-lg border p-3 text-xs"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <label className="flex cursor-pointer items-start gap-2">
                  <input
                    type="checkbox"
                    checked={quietHours.allow_urgent}
                    disabled={saving}
                    onChange={(e) => void persistQuietHours({ allow_urgent: e.target.checked })}
                    className="mt-0.5 h-3.5 w-3.5 rounded accent-[var(--askify-accent)]"
                  />
                  <span>
                    <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                      {t('settingsView.quietHours.allowUrgentTitle')}
                    </span>
                    <span className="block text-[11px]" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.quietHours.allowUrgentDesc')}
                    </span>
                  </span>
                </label>

                <label className="flex cursor-pointer items-start gap-2">
                  <input
                    type="checkbox"
                    checked={quietHours.summary_on_end}
                    disabled={saving}
                    onChange={(e) => void persistQuietHours({ summary_on_end: e.target.checked })}
                    className="mt-0.5 h-3.5 w-3.5 rounded accent-[var(--askify-accent)]"
                  />
                  <span>
                    <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                      {t('settingsView.quietHours.summaryOnEndTitle')}
                    </span>
                    <span className="block text-[11px]" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.quietHours.summaryOnEndDesc')}
                    </span>
                  </span>
                </label>
              </div>
            </section>

            {/* 外部通知渠道与 Webhook（跨设备同步） */}
            <NotificationHubSection scopeBadge={renderScopeBadge('synced')} />

            {/* 回复模式 */}
            <section
              id="sec-routing"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
                <Route className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('settingsView.routing.title')}</span>
                {renderScopeBadge('synced')}
              </div>

              <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                {(['manual', 'auto', 'supervisor'] as const).map((key) => {
                  const active = draft.default_mode === key
                  return (
                    <button
                      key={key}
                      type="button"
                      onClick={() =>
                        setDraft((prev) => ({ ...prev, default_mode: key as RoutingMode }))
                      }
                      className="rounded-lg border p-3 text-left transition-colors"
                      style={{
                        borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                      }}
                    >
                      <div
                        className="text-xs font-semibold"
                        style={{ color: 'var(--askify-text)' }}
                      >
                        {t(`settingsView.routing.modes.${key}.title`)}
                      </div>
                      <div
                        className="mt-1 text-[0.82rem] leading-snug"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t(`settingsView.routing.modes.${key}.desc`)}
                      </div>
                    </button>
                  )
                })}
              </div>

              <div className="mt-4 space-y-3">
                <div>
                  <label
                    className="mb-1 block text-xs font-medium"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('settingsView.routing.autoReplyLabel')}
                  </label>
                  <input
                    type="text"
                    value={draft.auto_reply}
                    onChange={(e) => setDraft((prev) => ({ ...prev, auto_reply: e.target.value }))}
                    className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>

                <label className="flex cursor-pointer items-center gap-2 text-xs">
                  <input
                    type="checkbox"
                    checked={draft.auto_pick_recommended}
                    onChange={(e) =>
                      setDraft((prev) => ({ ...prev, auto_pick_recommended: e.target.checked }))
                    }
                  />
                  <span>{t('settingsView.routing.autoPickRecommendedLabel')}</span>
                </label>
              </div>
            </section>

            {/* 多 Agent 并发队列调度 */}
            <section
              id="sec-queue"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
                <Sliders className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('settingsView.queue.title')}</span>
                {renderScopeBadge('synced')}
              </div>

              <div className="space-y-3 text-xs">
                <div>
                  <label
                    className="mb-1 block font-medium"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('settingsView.queue.orderLabel')}
                  </label>
                  <select
                    value={draft.queue.order}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        queue: { ...prev.queue, order: e.target.value as QueueOrder },
                      }))
                    }
                    className="h-8 w-full rounded-md border px-2.5 text-xs outline-none sm:w-80"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <option value="priority_fifo">
                      {t('settingsView.queue.orders.priority_fifo')}
                    </option>
                    <option value="priority_lifo">
                      {t('settingsView.queue.orders.priority_lifo')}
                    </option>
                    <option value="fifo">{t('settingsView.queue.orders.fifo')}</option>
                    <option value="lifo">{t('settingsView.queue.orders.lifo')}</option>
                  </select>
                </div>

                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    checked={draft.queue.auto_advance}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        queue: { ...prev.queue, auto_advance: e.target.checked },
                      }))
                    }
                  />
                  <span>{t('settingsView.queue.autoAdvanceLabel')}</span>
                </label>

                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    checked={draft.queue.boost_escalated}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        queue: { ...prev.queue, boost_escalated: e.target.checked },
                      }))
                    }
                  />
                  <span>{t('settingsView.queue.boostEscalatedLabel')}</span>
                </label>

                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    checked={draft.queue.boost_ask}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        queue: { ...prev.queue, boost_ask: e.target.checked },
                      }))
                    }
                  />
                  <span>{t('settingsView.queue.boostAskLabel')}</span>
                </label>
              </div>

              <div className="mt-4 flex items-center gap-3">
                <button
                  type="button"
                  disabled={saving}
                  onClick={() => void handleSave()}
                  className="inline-flex h-8 items-center gap-1.5 rounded-md px-3.5 text-xs font-semibold transition-opacity disabled:opacity-50"
                  style={{
                    background: 'var(--askify-accent)',
                    color: 'var(--askify-accent-fg)',
                  }}
                >
                  <Check className="h-3.5 w-3.5" />
                  <span>{saving ? t('common.saving') : t('settingsView.queue.saveBtn')}</span>
                </button>
                {savedNotice && (
                  <span className="text-xs font-medium" style={{ color: 'var(--askify-positive)' }}>
                    {t('settingsView.queue.savedNotice')}
                  </span>
                )}
              </div>
            </section>

            {/* 公开分享默认策略（场景预设 + 只读 / 互动独立默认值） */}
            <ShareDefaultsSection
              value={draft.share_defaults}
              saving={saving}
              scopeBadge={renderScopeBadge('synced')}
              onChange={persistShareDefaults}
            />

            {/* 替代内置 Ask UI 的极简提示词模板 */}
            <section
              id="sec-prompt"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div className="mb-2 flex items-center justify-between gap-2">
                <div>
                  <span className="text-xs font-semibold">{t('settingsView.prompt.title')}</span>
                  <p className="mt-0.5 text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                    {t('settingsView.prompt.descPrefix')}{' '}
                    <code className="font-mono-tabular">askify guide</code>{' '}
                    {t('settingsView.prompt.descSuffix')}
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => void handleCopyPrompt()}
                  className="inline-flex items-center gap-1 rounded border px-2 py-1 text-[0.82rem]"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {copiedPrompt ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                  <span>
                    {copiedPrompt ? t('common.copied') : t('settingsView.prompt.copyBtn')}
                  </span>
                </button>
              </div>
              <pre
                className="font-mono-tabular overflow-x-auto whitespace-pre-wrap rounded-md border p-3 text-[0.82rem] leading-relaxed"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                {promptTemplate}
              </pre>
            </section>

            {/* 数据源：外部任务源管理（GitLab / Gitea / GitHub 等） */}
            <TaskSourcesSection onWorkspacesChanged={onRefreshWorkspaces} />
          </div>

          {/* 宽屏右侧吸顶分组目录大纲（TOC） */}
          <aside
            aria-label={t('settingsView.toc.asideAria')}
            className="sticky top-0 hidden w-48 shrink-0 flex-col gap-3 pt-1 lg:flex"
          >
            <div
              className="rounded-xl border p-3"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div
                className="mb-2 px-1.5 text-[0.79rem] font-semibold uppercase tracking-wider"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('settingsView.toc.title')}
              </div>
              <nav className="flex flex-col gap-2.5 text-xs">
                {groupSettingsSections(tocSections).map((bucket) => (
                  <div key={bucket.group} className="flex flex-col gap-0.5">
                    {bucket.group !== 'overview' && (
                      <div
                        className="px-2 pb-0.5 text-[0.7rem] font-semibold uppercase tracking-wider opacity-75"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {bucket.label}
                      </div>
                    )}
                    {bucket.sections.map((sec) => {
                      const active = activeSection === sec.id
                      return (
                        <button
                          key={sec.id}
                          type="button"
                          onClick={() => scrollToSection(sec.id)}
                          className="flex items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors"
                          style={{
                            background: active ? 'var(--askify-accent-soft)' : 'transparent',
                            color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                            fontWeight: active ? 600 : 400,
                          }}
                        >
                          <span
                            className="h-1.5 w-1.5 shrink-0 rounded-full"
                            style={{
                              background: active ? 'var(--askify-accent)' : 'transparent',
                            }}
                          />
                          <span className="truncate">{sec.label}</span>
                        </button>
                      )
                    })}
                  </div>
                ))}
              </nav>
              <div className="mt-2.5 border-t pt-2" style={{ borderColor: 'var(--askify-border)' }}>
                <button
                  type="button"
                  onClick={scrollToTop}
                  className="inline-flex w-full items-center justify-center gap-1 rounded-md py-1 text-[0.79rem] transition-colors hover:opacity-80"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <ArrowUp className="h-3 w-3" />
                  <span>{t('settingsView.toc.backToTop')}</span>
                </button>
              </div>
            </div>
          </aside>
        </div>
      </div>
    </div>
  )
}
