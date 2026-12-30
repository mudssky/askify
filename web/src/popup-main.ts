import './i18n'
import './popup.css'
import { i18n, normalizeLocale, setAppLocale, t } from './i18n'
import {
  activateWindowsNotifyApp,
  dismissDesktopPopup,
  fetchDesktopPopupEvent,
  fetchItem,
  fetchItems,
  fetchMode,
  fetchUserPreferences,
  notifyDesktopPopupReady,
  openDesktopItemPopup,
  openDesktopMainWindow,
  pauseItemTimeout,
  resolveMediaAssetUrl,
  saveItemDraft,
  startDesktopPopupDrag,
  submitFeedback,
  uploadBlobFile,
} from './lib/api'
import {
  applyAppearanceToDocument,
  getSystemPrefersDark,
  getSystemPrefersReducedMotion,
  loadAppearanceSettings,
  normalizeAppearanceSettings,
  resolveEffectiveTheme,
  resolveReducedMotion,
  saveAppearanceSettings,
} from './lib/appearance'
import {
  type AskAnswersMap,
  buildAskDraftPayload,
  buildAskFeedbackPayload,
  buildNotePlaceholder,
  canAnswerAskInPopup,
  computePreferredPopupWidth,
  countAnsweredQuestions,
  formatTimeoutClock,
  getEffectiveOptionPreviews,
  hasRealPointerMove,
  initAskSessionState,
  isQuestionAnswered,
  mediaKindBadgeLabel,
  type PointerCoord,
  questionHasRichMedia,
  stepOptionFocusIndex,
  uploadedBlobToMediaAsset,
} from './lib/ask'
import { createAskSubmitGuard } from './lib/askSubmitGuard'
import {
  buildImageTransformCss,
  clampOffset,
  computeFitScale,
  computeWheelScale,
  formatScalePercent,
  type ImageTransformState,
  INITIAL_IMAGE_TRANSFORM,
  PIXELATED_SCALE_THRESHOLD,
  type Size2D,
  stepScale,
  toggleDoubleClickZoom,
  zoomAtPoint,
} from './lib/imageViewer'
import { mergeSyncedSoundWithLocal } from './lib/preferences'
import {
  claimSoundEvent,
  loadSoundSettings,
  playSoundCue,
  saveSoundSettings,
  unlockAudioContext,
} from './lib/sound'
import type {
  AskOption,
  AskQuestion,
  DesktopPopupEvent,
  Item,
  ItemStatus,
  ModeConfig,
  NoticeLevel,
} from './lib/types'
import { resolveWindowEntranceClass, resolveWindowExitClass } from './lib/windowMotion'
import {
  isSafeExternalUrl,
  parseRuntimeEnv,
  type RuntimeEmbedEnv,
  resolveNumericShortcutIndex,
} from './lib/workbench'

const NOTICE_AUTO_DISMISS_MS = 6000
const NOTICE_TICK_MS = 50
const ASK_TIMEOUT_TICK_MS = 250
const TEST_ASK_DONE_CLOSE_MS = 2200
const ITEM_ASK_DONE_CLOSE_MS = 1200

// 轻量内联 SVG（替代 lucide-react，确保弹窗入口 0 React 依赖）
const ICONS = {
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  checkCircle: '<circle cx="12" cy="12" r="10"/><path d="m9 12 2 2 4-4"/>',
  alertTriangle:
    '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>',
  xCircle: '<circle cx="12" cy="12" r="10"/><path d="m15 9-6 6"/><path d="m9 9 6 6"/>',
  bell: '<path d="M10.268 21a2 2 0 0 0 3.464 0"/><path d="M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"/>',
  messageSquare: '<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>',
  externalLink:
    '<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>',
  sparkles:
    '<path d="M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .963 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.581a.5.5 0 0 1 0 .964L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.963 0z"/>',
  x: '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
} as const

type IconName = keyof typeof ICONS

function createIcon(name: IconName, size: number): SVGSVGElement {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
  svg.setAttribute('viewBox', '0 0 24 24')
  svg.setAttribute('width', String(size))
  svg.setAttribute('height', String(size))
  svg.setAttribute('fill', 'none')
  svg.setAttribute('stroke', 'currentColor')
  svg.setAttribute('stroke-width', '2')
  svg.setAttribute('stroke-linecap', 'round')
  svg.setAttribute('stroke-linejoin', 'round')
  svg.classList.add('askify-icon')
  svg.innerHTML = ICONS[name]
  return svg
}

function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
  text?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag)
  if (className) {
    node.className = className
  }
  if (text !== undefined) {
    node.textContent = text
  }
  return node
}

function levelStyle(level: NoticeLevel | undefined): {
  label: string
  fg: string
  bg: string
  stripe: string
  icon: IconName
} {
  switch (level) {
    case 'success':
      return {
        label: t('nativePopup.levelSuccess'),
        fg: 'var(--askify-positive)',
        bg: 'var(--askify-positive-bg)',
        stripe: 'var(--askify-positive)',
        icon: 'checkCircle',
      }
    case 'warn':
      return {
        label: t('nativePopup.levelWarn'),
        fg: 'var(--askify-warning)',
        bg: 'var(--askify-warning-bg)',
        stripe: 'var(--askify-warning)',
        icon: 'alertTriangle',
      }
    case 'error':
      return {
        label: t('nativePopup.levelError'),
        fg: 'var(--askify-negative)',
        bg: 'var(--askify-negative-bg)',
        stripe: 'var(--askify-negative)',
        icon: 'xCircle',
      }
    default:
      return {
        label: t('nativePopup.levelInfo'),
        fg: 'var(--askify-accent)',
        bg: 'var(--askify-accent-soft)',
        stripe: 'var(--askify-accent)',
        icon: 'info',
      }
  }
}

function itemKindLabel(kind: string | undefined): string {
  switch (kind) {
    case 'ask':
      return t('nativePopup.kindAsk')
    case 'prototype':
      return t('nativePopup.kindPrototype')
    case 'markdown':
      return t('nativePopup.kindMarkdown')
    case 'visual':
      return t('nativePopup.kindVisual')
    default:
      return t('nativePopup.kindDefault')
  }
}

interface PopupState {
  event: DesktopPopupEvent | null
  item: Item | null
  serverMode: ModeConfig | null
  loading: boolean
  submitting: boolean
  submittingKey: string | null
  doneMessage: string | null
  doneSub: string | null
  errorMsg: string | null
  hovered: boolean
  remainingMs: number
  refreshNonce: number
  // 统一 Ask 交互状态（连问、键盘焦点、逐题 Note、异步超时暂停）
  questions: AskQuestion[]
  answers: AskAnswersMap
  qIndex: number
  focusedOptIndex: number
  noteOpen: Record<string, boolean>
  uploadingFiles: boolean
  lightbox: { url: string; label: string } | null
  nextPendingItem: Item | null
  remainingPendingCount: number
  timeoutPaused: boolean
  autoDecideAtMs: number | null
  timeoutTotalMs: number
}

function mountLightweightPopup(root: HTMLElement, runtimeEnv: RuntimeEmbedEnv): void {
  const state: PopupState = {
    event: null,
    item: null,
    serverMode: null,
    loading: true,
    submitting: false,
    submittingKey: null,
    doneMessage: null,
    doneSub: null,
    errorMsg: null,
    hovered: false,
    remainingMs: NOTICE_AUTO_DISMISS_MS,
    refreshNonce: 0,
    questions: [],
    answers: {},
    qIndex: 0,
    focusedOptIndex: 0,
    noteOpen: {},
    uploadingFiles: false,
    lightbox: null,
    nextPendingItem: null,
    remainingPendingCount: 0,
    timeoutPaused: false,
    autoDecideAtMs: null,
    timeoutTotalMs: 0,
  }

  const submitGuard = createAskSubmitGuard()
  let openingMain = false
  let dismissing = false
  let soundPlayedKey: string | null = null
  let readySentKey: string | null = null
  let loadGeneration = 0
  let countdownTimer: number | null = null
  let lightboxActions: {
    zoomStep: (dir: 'in' | 'out') => void
    fit: () => void
    actual: () => void
    rotate: (delta: number) => void
  } | null = null
  let askTimeoutTimer: number | null = null
  let autoCloseTimer: number | null = null
  let readyTimer: number | null = null
  let pauseRequestedForItemId: string | null = null
  let keyboardNavActive = false
  let lastPointerCoord: PointerCoord | null = null
  let toastExpanded = false
  let entrancePlayedKey: string | null = null
  const initQuery = new URLSearchParams(window.location.search)
  const queryMotion = initQuery.get('motion')
  const queryOS = initQuery.get('os')
  const queryToast = initQuery.get('toast') === '1'

  // 局部倒计时节点引用（高频刷新时不重建整棵 DOM）
  let progressFillEl: HTMLElement | null = null
  let countdownHintEl: HTMLElement | null = null
  let askTimeoutTextEl: HTMLElement | null = null
  let askTimeoutFillEl: HTMLElement | null = null

  const syncTheme = () => {
    const prefs = loadAppearanceSettings()
    const effectiveTheme = resolveEffectiveTheme(
      prefs,
      getSystemPrefersDark(),
      runtimeEnv.initialTheme,
    )
    const reducedMotion = resolveReducedMotion(prefs.motion, getSystemPrefersReducedMotion())
    applyAppearanceToDocument(prefs, { effectiveTheme, reducedMotion })
  }

  const clearCountdown = () => {
    if (countdownTimer !== null) {
      window.clearInterval(countdownTimer)
      countdownTimer = null
    }
  }

  const clearAskTimeoutTimer = () => {
    if (askTimeoutTimer !== null) {
      window.clearInterval(askTimeoutTimer)
      askTimeoutTimer = null
    }
  }

  const clearAutoClose = () => {
    if (autoCloseTimer !== null) {
      window.clearTimeout(autoCloseTimer)
      autoCloseTimer = null
    }
  }

  const clearReadyTimer = () => {
    if (readyTimer !== null) {
      window.clearTimeout(readyTimer)
      readyTimer = null
    }
  }

  const isTestAsk = (): boolean =>
    state.event?.kind === 'test' &&
    state.event.item_kind === 'ask' &&
    (state.event.options?.length ?? 0) > 0

  const isNoticeStyle = (): boolean =>
    state.event?.kind === 'notice' || (state.event?.kind === 'test' && !isTestAsk())

  const isToastPromptMode = (): boolean =>
    !isNoticeStyle() && !toastExpanded && Boolean(state.event?.toast_mode || queryToast)

  const isAskInteractive = (): boolean =>
    !isToastPromptMode() && (canAnswerAskInPopup(state.item) || isTestAsk())

  const activeQuestion = (): AskQuestion | null => {
    if (state.questions.length === 0) {
      return null
    }
    const idx = Math.max(0, Math.min(state.questions.length - 1, state.qIndex))
    return state.questions[idx] ?? null
  }

  const currentOptions = (): AskOption[] => {
    const q = activeQuestion()
    if (q) {
      return q.options ?? []
    }
    if (isTestAsk()) {
      return state.event?.options ?? []
    }
    return []
  }

  const ensureAnswer = (qId: string) => {
    if (!state.answers[qId]) {
      state.answers[qId] = { selected: [], note: '', attachments: [] }
    }
    return state.answers[qId]
  }

  const handlePopupAttachFiles = async (fileList: FileList | File[]) => {
    const q = activeQuestion()
    if (!q || state.submitting || state.doneMessage || isTestAsk()) {
      return
    }
    const files = Array.from(fileList).filter((f) => f && f.size > 0)
    if (files.length === 0) {
      return
    }
    pauseAskTimeoutIfNeeded()
    state.uploadingFiles = true
    state.errorMsg = null
    state.noteOpen[q.id] = true
    render()
    try {
      const ans = ensureAnswer(q.id)
      for (const f of files) {
        const fallbackName =
          f.name ||
          `pasted-${Date.now()}.${(f.type.split('/')[1] || 'png').replace(/[^a-z0-9]/gi, '')}`
        const normalizedFile = f.name ? f : new File([f], fallbackName, { type: f.type })
        const meta = await uploadBlobFile(normalizedFile)
        ans.attachments = [...(ans.attachments ?? []), uploadedBlobToMediaAsset(meta, fallbackName)]
      }
    } catch (err: unknown) {
      state.errorMsg = err instanceof Error ? err.message : t('nativePopup.errUploadAttachFailed')
    } finally {
      state.uploadingFiles = false
      render()
      syncPopupSizeLive()
    }
  }

  const pauseAskTimeoutIfNeeded = () => {
    if (state.timeoutPaused || !state.autoDecideAtMs) {
      return
    }
    state.timeoutPaused = true
    clearAskTimeoutTimer()
    updateAskTimeoutDOM()
    const itemId = state.item?.id
    if (itemId && pauseRequestedForItemId !== itemId) {
      pauseRequestedForItemId = itemId
      void pauseItemTimeout(itemId).catch(() => undefined)
    }
  }

  const handleDismiss = () => {
    if (dismissing) {
      return
    }
    dismissing = true
    submitGuard.reset()
    clearCountdown()
    clearAskTimeoutTimer()
    clearAutoClose()

    const reducedMotion =
      document.documentElement.getAttribute('data-motion') === 'reduced' ||
      getSystemPrefersReducedMotion()
    const exitCls = reducedMotion
      ? ''
      : resolveWindowExitClass(
          state.event?.motion_style ?? queryMotion,
          state.event?.platform ?? queryOS,
        )
    const shellEl = root.querySelector<HTMLElement>('.askify-popup-shell')
    if (exitCls && shellEl) {
      shellEl.classList.remove(
        'askify-win-enter-tray-win',
        'askify-win-enter-tray-mac',
        'askify-win-enter-center',
      )
      shellEl.classList.add(exitCls)
      window.setTimeout(() => {
        void dismissDesktopPopup()
          .catch(() => undefined)
          .finally(() => {
            dismissing = false
          })
      }, 135)
      return
    }
    void dismissDesktopPopup()
      .catch(() => undefined)
      .finally(() => {
        dismissing = false
      })
  }

  const handleOpenMain = (itemId?: string, target: 'desktop' | 'browser' = 'desktop') => {
    if (openingMain) {
      return
    }
    openingMain = true
    clearCountdown()
    clearAskTimeoutTimer()
    clearAutoClose()

    const savePromise =
      itemId && state.item && canAnswerAskInPopup(state.item) && !state.doneMessage
        ? saveItemDraft(
            itemId,
            buildAskDraftPayload(state.questions, state.answers, state.qIndex),
          ).catch(() => undefined)
        : Promise.resolve(undefined)

    void savePromise
      .then(() => openDesktopMainWindow(itemId, target))
      .catch(() => undefined)
      .finally(() => {
        openingMain = false
        void dismissDesktopPopup().catch(() => undefined)
      })
  }

  const updateCountdownDOM = () => {
    if (progressFillEl) {
      const pct = Math.max(0, Math.min(100, (state.remainingMs / NOTICE_AUTO_DISMISS_MS) * 100))
      progressFillEl.style.width = `${pct}%`
    }
    if (countdownHintEl) {
      countdownHintEl.textContent = state.hovered
        ? t('nativePopup.countdownPaused')
        : t('nativePopup.autoDismissIn', { seconds: Math.ceil(state.remainingMs / 1000) })
    }
  }

  const syncCountdown = () => {
    clearCountdown()
    if (!isNoticeStyle() || state.loading || state.hovered) {
      return
    }
    countdownTimer = window.setInterval(() => {
      state.remainingMs = Math.max(0, state.remainingMs - NOTICE_TICK_MS)
      updateCountdownDOM()
      if (state.remainingMs <= 0) {
        clearCountdown()
        handleDismiss()
      }
    }, NOTICE_TICK_MS)
  }

  const updateAskTimeoutDOM = () => {
    if (!askTimeoutTextEl || !askTimeoutFillEl) {
      return
    }
    if (state.timeoutPaused) {
      askTimeoutTextEl.textContent = t('nativePopup.timeoutTakenOver')
      askTimeoutFillEl.classList.add('askify-timeout-fill--paused')
      return
    }
    if (!state.autoDecideAtMs) {
      return
    }
    const leftMs = Math.max(0, state.autoDecideAtMs - Date.now())
    const total = Math.max(1000, state.timeoutTotalMs || leftMs || 1000)
    const pct = Math.max(0, Math.min(100, (leftMs / total) * 100))
    askTimeoutFillEl.style.width = `${pct}%`
    askTimeoutTextEl.textContent = t('nativePopup.timeoutCountdown', {
      clock: formatTimeoutClock(leftMs),
    })
  }

  const syncAskTimeoutTimer = () => {
    clearAskTimeoutTimer()
    if (
      state.loading ||
      state.doneMessage ||
      state.timeoutPaused ||
      !state.autoDecideAtMs ||
      !isAskInteractive()
    ) {
      return
    }
    updateAskTimeoutDOM()
    askTimeoutTimer = window.setInterval(() => {
      if (state.timeoutPaused || !state.autoDecideAtMs || state.doneMessage) {
        clearAskTimeoutTimer()
        return
      }
      updateAskTimeoutDOM()
      if (Date.now() >= state.autoDecideAtMs + 600 && state.item) {
        clearAskTimeoutTimer()
        // 服务端倒计时到期后重新拉取条目状态确认是否已自动放行
        void fetchItem(state.item.id)
          .then((latest) => {
            if (latest.status !== 'pending') {
              state.item = latest
              state.doneMessage =
                latest.status === 'timeout_auto'
                  ? t('nativePopup.doneTimeoutAuto')
                  : t('nativePopup.itemHandledStatus', { status: latest.status })
              state.doneSub = t('nativePopup.doneSubDefault')
              render()
              clearAutoClose()
              autoCloseTimer = window.setTimeout(handleDismiss, 2000)
            }
          })
          .catch(() => undefined)
      }
    }, ASK_TIMEOUT_TICK_MS)
  }

  // 离屏实测当前弹窗（多题连问时遍历所有题目取最大高度）的理想宽高，
  // 赶在桌面壳 Show() 之前上报，确保既完整舒展不截字、又在切题时尺寸恒定零抖动。
  const measurePreferredPopupSize = (): { width: number; height: number } => {
    const noticeMode = isNoticeStyle()
    const fontScale = loadAppearanceSettings().fontScale
    const targetW = noticeMode
      ? 400
      : computePreferredPopupWidth(state.questions, state.item, fontScale)

    const host = document.createElement('div')
    host.style.position = 'fixed'
    host.style.left = '-99999px'
    host.style.top = '0'
    host.style.visibility = 'hidden'
    host.style.pointerEvents = 'none'
    host.style.width = `${targetW}px`
    document.body.appendChild(host)

    let maxH = noticeMode ? 196 : 320
    const savedQIndex = state.qIndex
    try {
      const count =
        !noticeMode && isAskInteractive() && state.questions.length > 0 ? state.questions.length : 1
      for (let i = 0; i < count; i++) {
        if (count > 1) {
          state.qIndex = i
        }
        const sample = buildPopupShell(true)
        sample.classList.add('askify-popup-shell--measure')
        sample.style.width = `${targetW}px`
        host.replaceChildren(sample)
        const h = Math.ceil(sample.getBoundingClientRect().height)
        if (h > maxH) {
          maxH = h
        }
      }
    } finally {
      state.qIndex = savedQIndex
      host.remove()
    }

    // 预留少量呼吸余量（边框像素舍入不至于突然出滚动条），并受桌面壳上限兜底
    const extraPad = noticeMode ? 8 : 20
    const maxCap = noticeMode ? 320 : 720
    const minCap = noticeMode ? 160 : 260
    return {
      width: targetW,
      height: Math.max(minCap, Math.min(maxCap, maxH + extraPad)),
    }
  }

  // Note 展开/收起或增删附件后实时重测并上报桌面壳动态调整浮窗高度，避免出现局促滚动条
  const syncPopupSizeLive = () => {
    if (state.loading || !state.event?.id || !readySentKey) {
      return
    }
    const eventId = state.event.id
    window.setTimeout(() => {
      if (state.loading || state.event?.id !== eventId) {
        return
      }
      const size = measurePreferredPopupSize()
      void notifyDesktopPopupReady(eventId, size)
    }, 15)
  }

  // Windows WebView2 隐藏状态下 Chromium 会暂停 requestAnimationFrame；
  // 改为同步强制布局 + 20ms setTimeout 回调 /_desktop/api/popup/ready（附带实测最大题目尺寸），
  // 避免白等 1.2s 兜底超时，同时让窗口露面即精准居中与自适应大小。
  const scheduleReadyNotify = () => {
    if (state.loading) {
      return
    }
    const readyKey = `${state.refreshNonce}:${state.event?.id ?? ''}`
    if (readySentKey === readyKey) {
      return
    }
    clearReadyTimer()
    const eventId = state.event?.id
    const size = measurePreferredPopupSize()
    void root.offsetHeight
    readyTimer = window.setTimeout(() => {
      readyTimer = null
      readySentKey = readyKey
      void notifyDesktopPopupReady(eventId, size)
    }, 20)
  }

  const submitAskPayload = async (
    decision: Exclude<ItemStatus, 'pending'>,
    doneLabel: string,
    doneSub: string,
    extraComment?: string,
  ) => {
    if (state.submitting || state.doneMessage) {
      return
    }
    if (decision === 'answered') {
      pauseAskTimeoutIfNeeded()
      if (!(await submitGuard.allow(state.questions, state.answers, jumpQuestion))) {
        return
      }
    }
    unlockAudioContext()
    clearAskTimeoutTimer()
    if (isTestAsk()) {
      state.submitting = true
      playSoundCue('step', loadSoundSettings(), state.serverMode?.sounds)
      state.doneMessage = doneLabel
      state.doneSub = t('nativePopup.testDoneSub')
      render()
      clearAutoClose()
      autoCloseTimer = window.setTimeout(handleDismiss, TEST_ASK_DONE_CLOSE_MS)
      return
    }
    if (!state.item) {
      return
    }
    state.submitting = true
    state.errorMsg = null
    render()
    try {
      const submittedId = state.item.id
      const fb = buildAskFeedbackPayload(state.questions, state.answers, decision, extraComment)
      await submitFeedback(submittedId, fb)

      // 顺手查询是否还有其他待审条目：若已清零则播队列完成音效，若有则在完成卡展示「继续下一条 (Enter)」
      const pendingList = await fetchItems('pending').catch(() => null)
      const remaining = pendingList
        ? pendingList.filter((it) => it.id !== submittedId && it.status === 'pending')
        : []
      const nextItem = remaining.find((it) => it.kind === 'ask') ?? remaining[0] ?? null
      playSoundCue(
        pendingList !== null && !nextItem ? 'clear' : 'step',
        loadSoundSettings(),
        state.serverMode?.sounds,
      )

      state.nextPendingItem = nextItem
      state.remainingPendingCount = remaining.length
      state.doneMessage = doneLabel
      state.doneSub = nextItem
        ? t('nativePopup.morePendingHint', { count: remaining.length })
        : doneSub
      state.submitting = false
      state.submittingKey = null
      render()
      clearAutoClose()
      if (!nextItem) {
        autoCloseTimer = window.setTimeout(handleDismiss, ITEM_ASK_DONE_CLOSE_MS)
      }
    } catch (err: unknown) {
      state.errorMsg = err instanceof Error ? err.message : t('nativePopup.errSubmitReceipt')
      state.submitting = false
      state.submittingKey = null
      render()
    }
  }

  const handleOptionActivate = async (opt: AskOption, idx: number) => {
    if (state.submitting || state.doneMessage) {
      return
    }
    const q = activeQuestion()
    if (!q) {
      return
    }
    pauseAskTimeoutIfNeeded()
    state.focusedOptIndex = idx
    const ans = ensureAnswer(q.id)

    if (q.multi_select) {
      if (ans.selected.includes(opt.key)) {
        ans.selected = ans.selected.filter((k) => k !== opt.key)
      } else {
        ans.selected = [...ans.selected, opt.key]
      }
      render()
      return
    }

    ans.selected = [opt.key]
    const isSingleQuestion = state.questions.length === 1
    const isEditingNote =
      Boolean(state.noteOpen[q.id]) ||
      ans.note.trim().length > 0 ||
      (ans.attachments?.length ?? 0) > 0
    const isMixedAccept = Boolean(
      q.compare ||
        (q.attachments && q.attachments.length > 0) ||
        state.item?.ask?.compare ||
        (state.item?.ask?.attachments && state.item.ask.attachments.length > 0),
    )

    // 单题单选且未展开 Note、非混合多产物验收：选中即秒回（对齐 Claude Code 手感）
    if (isSingleQuestion && !isEditingNote && !isMixedAccept) {
      state.submittingKey = opt.key
      await submitAskPayload(
        'answered',
        isTestAsk()
          ? t('nativePopup.testPreviewSelected', { label: opt.label })
          : t('nativePopup.repliedOption', { label: opt.label }),
        t('nativePopup.receiptDeliveredSub'),
      )
      return
    }

    // 多题连问：非最后一题且未展开 Note 时自动平滑推进到下一题
    if (!isSingleQuestion && !isEditingNote && state.qIndex < state.questions.length - 1) {
      state.qIndex += 1
      state.focusedOptIndex = 0
      render()
      return
    }

    render()
  }

  const handleDiscuss = async () => {
    pauseAskTimeoutIfNeeded()
    const q = activeQuestion()
    const curNote = q ? ensureAnswer(q.id).note.trim() : ''
    await submitAskPayload(
      'discuss',
      t('nativePopup.discussDoneTitle'),
      t('nativePopup.discussDoneSub'),
      curNote ? undefined : t('nativePopup.discussDefaultComment'),
    )
  }

  const jumpQuestion = (idx: number) => {
    if (idx < 0 || idx >= state.questions.length) {
      return
    }
    pauseAskTimeoutIfNeeded()
    state.qIndex = idx
    state.focusedOptIndex = 0
    render()
  }

  const toggleNoteForCurrent = () => {
    const q = activeQuestion()
    if (!q) {
      return
    }
    pauseAskTimeoutIfNeeded()
    state.noteOpen[q.id] = !state.noteOpen[q.id]
    render()
    syncPopupSizeLive()
    if (state.noteOpen[q.id]) {
      window.setTimeout(() => {
        const area = root.querySelector<HTMLTextAreaElement>('.askify-note-input')
        area?.scrollIntoView({ block: 'nearest' })
        area?.focus()
      }, 25)
    }
  }

  const buildPopupShell = (measuring = false): HTMLElement => {
    let refreshSubmitButton: (() => void) | undefined
    let refreshActiveChip: (() => void) | undefined
    if (!measuring) {
      progressFillEl = null
      countdownHintEl = null
      askTimeoutTextEl = null
      askTimeoutFillEl = null
    }

    const noticeMode = isNoticeStyle()
    const toastPromptMode = isToastPromptMode()
    const testAsk = isTestAsk()
    const askMode = isAskInteractive()
    const q = activeQuestion()
    const options = currentOptions()
    const levelInfo = levelStyle(state.event?.level)
    const topStripeColor = noticeMode
      ? levelInfo.stripe
      : state.item?.require_human || state.event?.priority === 'urgent'
        ? 'var(--askify-negative)'
        : 'var(--askify-accent)'

    const title = state.item?.title || state.event?.title || t('nativePopup.defaultTitle')
    const body = state.item?.summary || state.event?.body || ''
    const project = state.item?.project || state.event?.project || ''
    const targetItemId =
      state.item?.id || state.event?.item_id || (state.event?.kind === 'item' ? state.event.id : '')
    const safeExternalUrl = isSafeExternalUrl(state.event?.url)
      ? (state.event?.url?.trim() ?? '')
      : ''

    const shellClasses = ['askify-popup-shell']
    if (keyboardNavActive) {
      shellClasses.push('askify-kbd-nav')
    }
    const motionKey = `${state.event?.id ?? 'init'}:${state.refreshNonce}:${toastExpanded ? '1' : '0'}`
    if (!measuring && !state.loading && entrancePlayedKey !== motionKey) {
      const enterCls = resolveWindowEntranceClass(
        state.event?.motion_style ?? queryMotion,
        state.event?.platform ?? queryOS,
      )
      if (enterCls) {
        shellClasses.push(enterCls)
        entrancePlayedKey = motionKey
      }
    }
    const shell = el('div', shellClasses.join(' '))
    shell.addEventListener('mousemove', (ev: MouseEvent) => {
      const next: PointerCoord = { x: ev.clientX, y: ev.clientY }
      if (!lastPointerCoord) {
        lastPointerCoord = next
        return
      }
      if (hasRealPointerMove(lastPointerCoord, next)) {
        lastPointerCoord = next
        if (keyboardNavActive) {
          keyboardNavActive = false
          shell.classList.remove('askify-kbd-nav')
        }
      }
    })
    shell.addEventListener('mouseenter', () => {
      state.hovered = true
      clearCountdown()
      updateCountdownDOM()
    })
    shell.addEventListener('mouseleave', () => {
      state.hovered = false
      updateCountdownDOM()
      syncCountdown()
    })

    // 顶部语义色条
    const stripe = el('div', 'askify-popup-stripe')
    stripe.style.background = topStripeColor
    shell.appendChild(stripe)

    // 顶部栏：类型标签 + 项目名 + 关闭按钮（按住空白区原生拖拽窗口位置）
    const header = el('div', 'askify-popup-header')
    header.title = t('nativePopup.dragPopupTitle')
    header.addEventListener('mousedown', (e: MouseEvent) => {
      if (e.button !== 0) {
        return
      }
      const target = e.target as HTMLElement | null
      if (target?.closest('button, a, input, textarea, select')) {
        return
      }
      e.preventDefault()
      void startDesktopPopupDrag()
    })
    const tags = el('div', 'askify-popup-tags')

    const kindPill = el('span', 'askify-pill')
    if (noticeMode) {
      kindPill.style.background = levelInfo.bg
      kindPill.style.color = levelInfo.fg
      kindPill.appendChild(createIcon(levelInfo.icon, 12))
      kindPill.appendChild(
        el(
          'span',
          undefined,
          state.event?.kind === 'test' ? t('nativePopup.testPopupBadge') : levelInfo.label,
        ),
      )
    } else {
      kindPill.style.background = 'var(--askify-accent-soft)'
      kindPill.style.color = 'var(--askify-accent)'
      const isAsk = state.event?.item_kind === 'ask' || state.item?.kind === 'ask'
      kindPill.appendChild(createIcon(isAsk ? 'messageSquare' : 'bell', 12))
      kindPill.appendChild(
        el(
          'span',
          undefined,
          testAsk
            ? t('nativePopup.testAskBadge')
            : itemKindLabel(state.item?.kind ?? state.event?.item_kind),
        ),
      )
    }
    tags.appendChild(kindPill)

    if (project) {
      tags.appendChild(el('span', 'askify-project-badge askify-mono', project))
    }

    if (!noticeMode && state.item?.require_human) {
      tags.appendChild(el('span', 'askify-pill-urgent', t('nativePopup.requireHumanBadge')))
    } else if (
      !noticeMode &&
      (state.item?.priority === 'urgent' || state.event?.priority === 'urgent')
    ) {
      tags.appendChild(el('span', 'askify-pill-urgent', t('nativePopup.urgentBadge')))
    }

    const headerActions = el('div', 'askify-header-actions')
    if (!noticeMode && !testAsk && targetItemId) {
      const browserSwitchBtn = el('button', 'askify-header-switch-btn')
      browserSwitchBtn.type = 'button'
      browserSwitchBtn.title = t('nativePopup.openBrowserShortTitle')
      browserSwitchBtn.appendChild(createIcon('externalLink', 11))
      browserSwitchBtn.appendChild(el('span', undefined, t('nativePopup.openBrowserShortBtn')))
      browserSwitchBtn.addEventListener('click', () => handleOpenMain(targetItemId, 'browser'))
      headerActions.appendChild(browserSwitchBtn)
    }

    const closeBtn = el('button', 'askify-close-btn')
    closeBtn.type = 'button'
    closeBtn.title = t('nativePopup.closeEscTitle')
    closeBtn.setAttribute('aria-label', t('nativePopup.closePopupAria'))
    closeBtn.appendChild(createIcon('x', 14))
    closeBtn.addEventListener('click', handleDismiss)
    headerActions.appendChild(closeBtn)

    header.appendChild(tags)
    header.appendChild(headerActions)
    shell.appendChild(header)

    // 主体内容区
    const bodyWrap = el('div', 'askify-popup-body')

    if (state.loading) {
      bodyWrap.appendChild(el('div', 'askify-popup-loading', t('nativePopup.loadingNotice')))
    } else if (state.doneMessage) {
      const doneBox = el('div', 'askify-popup-done')
      const doneIcon = el('div', 'askify-popup-done-icon')
      doneIcon.appendChild(createIcon('checkCircle', 20))
      doneBox.appendChild(doneIcon)
      doneBox.appendChild(el('div', 'askify-popup-done-title', state.doneMessage))
      doneBox.appendChild(
        el('div', 'askify-popup-done-sub', state.doneSub || t('nativePopup.receiptDeliveredSub')),
      )
      const doneActions = el('div', 'askify-footer-actions askify-popup-done-action')
      if (state.nextPendingItem) {
        const nextTarget = state.nextPendingItem
        const nextBtn = el(
          'button',
          'askify-btn askify-btn-primary',
          t('nativePopup.continueNextBtn', { count: state.remainingPendingCount }),
        )
        nextBtn.type = 'button'
        nextBtn.addEventListener('click', () => {
          void openDesktopItemPopup(nextTarget)
        })
        doneActions.appendChild(nextBtn)
      }
      const doneCloseBtn = el('button', 'askify-btn askify-btn-ghost', t('nativePopup.closeNowBtn'))
      doneCloseBtn.type = 'button'
      doneCloseBtn.addEventListener('click', handleDismiss)
      doneActions.appendChild(doneCloseBtn)
      doneBox.appendChild(doneActions)
      bodyWrap.appendChild(doneBox)
    } else {
      const content = el('div', 'askify-popup-content')

      // 多题连问顶部题签进度条
      if (askMode && state.questions.length > 1) {
        const chips = el('div', 'askify-q-chips')
        state.questions.forEach((itemQ, idx) => {
          const chip = el('button', 'askify-q-chip')
          chip.type = 'button'
          const check = el('span', 'askify-q-chip-check', '✓')
          chip.appendChild(check)
          const refresh = () => {
            const done = isQuestionAnswered(state.answers[itemQ.id])
            chip.classList.toggle('askify-q-chip--done', done)
            check.hidden = !done
          }
          refresh()
          if (idx === state.qIndex) {
            chip.classList.add('askify-q-chip--active')
            refreshActiveChip = refresh
          }
          chip.appendChild(document.createTextNode(`${idx + 1}. ${itemQ.header || itemQ.id}`))
          chip.addEventListener('click', () => jumpQuestion(idx))
          chips.appendChild(chip)
        })
        content.appendChild(chips)
      }

      const displayTitle = askMode && q && state.questions.length > 1 ? q.question : title
      content.appendChild(el('h2', 'askify-popup-title', displayTitle))

      if (body && (!askMode || state.qIndex === 0)) {
        content.appendChild(
          el(
            'p',
            askMode ? 'askify-popup-desc' : 'askify-popup-desc askify-popup-desc--tall',
            body,
          ),
        )
      }

      const sourceAppId = (state.event?.source_app_id ?? '').trim()
      const sourceAppName = (state.event?.source_app_name ?? '').trim()
      const hasSourceApp = Boolean(noticeMode && (sourceAppId || sourceAppName))

      const openNoticeExternalUrl = (targetUrl: string) => {
        void fetch('/_desktop/api/open-url', {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ url: targetUrl }),
        })
          .then((resp) => {
            if (!resp.ok) {
              window.open(targetUrl, '_blank', 'noopener,noreferrer')
            }
          })
          .catch(() => {
            window.open(targetUrl, '_blank', 'noopener,noreferrer')
          })
        handleDismiss()
      }

      const activateSourceApp = () => {
        void activateWindowsNotifyApp(sourceAppId, sourceAppName)
          .catch(() => undefined)
          .finally(() => {
            handleDismiss()
          })
      }

      if (noticeMode && !measuring && (safeExternalUrl || hasSourceApp)) {
        content.style.cursor = 'pointer'
        content.title = safeExternalUrl
          ? t('nativePopup.openLinkBtn')
          : t('nativePopup.clickToOpenSourceHint', {
              app: sourceAppName || sourceAppId,
            })
        content.addEventListener('click', () => {
          if (safeExternalUrl) {
            openNoticeExternalUrl(safeExternalUrl)
          } else {
            activateSourceApp()
          }
        })
      }

      // 异构富媒体轻量预览条（聚焦选项缩略图或对比/混合附件提示，点主窗展开保草稿）
      if (askMode && q && state.item) {
        const focusedOpt = options[state.focusedOptIndex] ?? options[0]
        const focusedPreviews = getEffectiveOptionPreviews(focusedOpt)
        const hasMedia = questionHasRichMedia(
          q,
          state.item.ask?.attachments,
          state.item.ask?.compare,
        )
        if (hasMedia) {
          const strip = el('div', 'askify-media-strip')
          const left = el('div', 'askify-media-strip-left')
          const thumbAsset =
            focusedPreviews[0] ??
            q.compare?.after ??
            q.compare?.before ??
            state.item.ask?.compare?.after ??
            state.item.ask?.compare?.before ??
            q.attachments?.[0] ??
            state.item.ask?.attachments?.[0]
          if (thumbAsset && thumbAsset.kind === 'image') {
            const url = resolveMediaAssetUrl(state.item.id, thumbAsset)
            if (url) {
              const img = el('img', 'askify-media-thumb')
              img.src = url
              img.alt = thumbAsset.label || t('nativePopup.previewImageAlt')
              left.appendChild(img)
            }
          }
          const badgeKind = thumbAsset
            ? mediaKindBadgeLabel(thumbAsset.kind)
            : t('nativePopup.richMediaBadge')
          const labelText = thumbAsset?.label
            ? `${badgeKind} · ${thumbAsset.label}`
            : t('nativePopup.richMediaDefaultLabel')
          left.appendChild(el('span', 'askify-media-meta', labelText))
          strip.appendChild(left)

          const expandBtn = el('button', 'askify-btn-link', t('nativePopup.expandCompareBtn'))
          expandBtn.type = 'button'
          expandBtn.addEventListener('click', () => handleOpenMain(targetItemId))
          strip.appendChild(expandBtn)
          content.appendChild(strip)
        }
      }

      if (askMode && q) {
        const ans = ensureAnswer(q.id)
        if (options.length > 0) {
          const optList = el('div', 'askify-options')
          options.forEach((opt, idx) => {
            const busy = state.submittingKey === opt.key
            const picked = ans.selected.includes(opt.key)
            const focused = idx === state.focusedOptIndex
            const cls = [
              'askify-opt-btn',
              opt.recommended && !picked ? 'askify-opt-btn--recommended' : '',
              picked ? 'askify-opt-btn--selected' : '',
              focused ? 'askify-opt-btn--focused' : '',
            ]
              .filter(Boolean)
              .join(' ')
            const btn = el('button', cls)
            btn.type = 'button'
            btn.disabled = state.submitting
            btn.addEventListener('click', () => {
              void handleOptionActivate(opt, idx)
            })

            const kbdText = q.multi_select && picked ? '✓' : String(idx + 1)
            btn.appendChild(el('kbd', 'askify-kbd askify-mono', kbdText))

            const mainCol = el('div', 'askify-opt-main')
            const topRow = el('div', 'askify-opt-top')
            topRow.appendChild(el('span', 'askify-opt-label', opt.label))
            const previews = getEffectiveOptionPreviews(opt)
            if (previews.length > 0) {
              topRow.appendChild(
                el('span', 'askify-opt-kind', mediaKindBadgeLabel(previews[0].kind)),
              )
            }
            if (opt.recommended) {
              const rec = el('span', 'askify-opt-rec')
              rec.appendChild(createIcon('sparkles', 10))
              rec.appendChild(document.createTextNode(t('nativePopup.recommendedBadge')))
              topRow.appendChild(rec)
            }
            if (busy) {
              topRow.appendChild(el('span', 'askify-opt-busy', t('nativePopup.submitting')))
            } else if (focused) {
              topRow.appendChild(
                el('span', 'askify-opt-hint askify-mono', q.multi_select ? 'Space' : 'Enter'),
              )
            }
            mainCol.appendChild(topRow)
            if (opt.desc) {
              mainCol.appendChild(el('div', 'askify-opt-desc', opt.desc))
            }
            btn.appendChild(mainCol)
            optList.appendChild(btn)
          })
          content.appendChild(optList)
        }

        // 逐题 Note 备注（默认折叠，按 N 或点击展开；支持 Ctrl+V 粘贴截图与上传图片/文件）
        if (q.allow_free_text !== false) {
          const noteWrap = el('div', 'askify-note-wrap')
          const atts = ans.attachments ?? []
          const showArea =
            options.length === 0 ||
            Boolean(state.noteOpen[q.id]) ||
            ans.note.trim().length > 0 ||
            atts.length > 0
          if (!showArea) {
            const toggleRow = el('div', 'askify-note-actions-row')
            const toggleBtn = el('button', 'askify-note-toggle', t('nativePopup.addNoteToggle'))
            toggleBtn.type = 'button'
            toggleBtn.addEventListener('click', toggleNoteForCurrent)
            toggleRow.appendChild(toggleBtn)
            noteWrap.appendChild(toggleRow)
          } else {
            if (!testAsk) {
              const tools = el('div', 'askify-note-actions-row')
              const fileInput = el('input')
              fileInput.type = 'file'
              fileInput.multiple = true
              fileInput.style.display = 'none'
              fileInput.addEventListener('change', () => {
                if (fileInput.files?.length) {
                  void handlePopupAttachFiles(fileInput.files)
                }
                fileInput.value = ''
              })
              const attachBtn = el(
                'button',
                'askify-note-toggle',
                state.uploadingFiles
                  ? t('nativePopup.uploadingFiles')
                  : t('nativePopup.addFilesBtn'),
              )
              attachBtn.type = 'button'
              attachBtn.disabled = state.uploadingFiles
              attachBtn.addEventListener('click', () => fileInput.click())
              tools.appendChild(fileInput)
              tools.appendChild(attachBtn)
              noteWrap.appendChild(tools)
            }
            const area = el('textarea', 'askify-note-input')
            area.value = ans.note
            area.placeholder = buildNotePlaceholder(q, ans)
            area.addEventListener('input', () => {
              pauseAskTimeoutIfNeeded()
              ensureAnswer(q.id).note = area.value
              // 原地同步，不能重建输入框导致光标和输入法组合状态丢失。
              refreshActiveChip?.()
              refreshSubmitButton?.()
            })
            area.addEventListener('paste', (ev: ClipboardEvent) => {
              const pasted = ev.clipboardData?.files
              if (pasted && pasted.length > 0) {
                ev.preventDefault()
                void handlePopupAttachFiles(pasted)
              }
            })
            area.addEventListener('keydown', (ev: KeyboardEvent) => {
              if (ev.key === 'Escape') {
                ev.preventDefault()
                ev.stopPropagation()
                area.blur()
                return
              }
              if (!ev.isComposing && (ev.ctrlKey || ev.metaKey) && ev.key === 'Enter') {
                ev.preventDefault()
                ev.stopPropagation()
                void submitAskPayload(
                  'answered',
                  t('nativePopup.submittedReplyTitle'),
                  t('nativePopup.receiptDeliveredSub'),
                )
              }
            })
            noteWrap.appendChild(area)

            if (atts.length > 0 && state.item) {
              const currentItemId = state.item.id
              const attList = el('div', 'askify-note-atts')
              atts.forEach((att, attIdx) => {
                const chip = el('div', 'askify-note-att-chip')
                const url = resolveMediaAssetUrl(currentItemId, att)
                const isImg = (att.kind ?? '').toLowerCase() === 'image'
                if (isImg && url) {
                  const thumbBtn = el('button', 'askify-note-att-preview-btn')
                  thumbBtn.type = 'button'
                  thumbBtn.title = t('nativePopup.clickZoomImageTitle')
                  const thumb = el('img', 'askify-note-att-thumb')
                  thumb.src = url
                  thumb.alt = att.label || t('nativePopup.attachmentImageAlt')
                  thumbBtn.appendChild(thumb)
                  thumbBtn.addEventListener('click', () => {
                    state.lightbox = {
                      url,
                      label: att.label || t('nativePopup.attachmentImageAlt'),
                    }
                    render()
                  })
                  chip.appendChild(thumbBtn)
                }
                const nameNode = el(
                  isImg && url ? 'button' : 'span',
                  'askify-note-att-name',
                  att.label || att.ref || t('nativePopup.attachmentFallback'),
                )
                if (isImg && url && nameNode instanceof HTMLButtonElement) {
                  nameNode.type = 'button'
                  nameNode.title = t('nativePopup.clickZoomImageTitle')
                  nameNode.addEventListener('click', () => {
                    state.lightbox = {
                      url,
                      label: att.label || t('nativePopup.attachmentImageAlt'),
                    }
                    render()
                  })
                }
                chip.appendChild(nameNode)
                const rmBtn = el('button', 'askify-note-att-rm', '×')
                rmBtn.type = 'button'
                rmBtn.title = t('nativePopup.removeAttachmentTitle')
                rmBtn.addEventListener('click', () => {
                  pauseAskTimeoutIfNeeded()
                  ensureAnswer(q.id).attachments = (ensureAnswer(q.id).attachments ?? []).filter(
                    (_, i) => i !== attIdx,
                  )
                  render()
                  syncPopupSizeLive()
                })
                chip.appendChild(rmBtn)
                attList.appendChild(chip)
              })
              noteWrap.appendChild(attList)
            }
          }
          content.appendChild(noteWrap)
        }

        // 服务端异步超时倒计时栏
        if (state.autoDecideAtMs && !state.item?.require_human) {
          const bar = el('div', 'askify-timeout-bar')
          const row = el('div', 'askify-timeout-row')
          const leftMs = Math.max(0, state.autoDecideAtMs - Date.now())
          const text = el(
            'span',
            undefined,
            state.timeoutPaused
              ? t('nativePopup.timeoutTakenOver')
              : t('nativePopup.timeoutCountdown', { clock: formatTimeoutClock(leftMs) }),
          )
          if (!measuring) {
            askTimeoutTextEl = text
          }
          row.appendChild(text)
          if (!state.timeoutPaused) {
            const pauseBtn = el('button', 'askify-btn-link', t('nativePopup.pauseTimeoutBtn'))
            pauseBtn.type = 'button'
            pauseBtn.addEventListener('click', pauseAskTimeoutIfNeeded)
            row.appendChild(pauseBtn)
          }
          bar.appendChild(row)
          const track = el('div', 'askify-timeout-track')
          const fill = el(
            'div',
            state.timeoutPaused
              ? 'askify-timeout-fill askify-timeout-fill--paused'
              : 'askify-timeout-fill',
          )
          const total = Math.max(1000, state.timeoutTotalMs || leftMs || 1000)
          fill.style.width = `${Math.max(0, Math.min(100, (leftMs / total) * 100))}%`
          if (!measuring) {
            askTimeoutFillEl = fill
          }
          track.appendChild(fill)
          bar.appendChild(track)
          content.appendChild(bar)
        }
      }

      if (!noticeMode && state.item && state.item.status !== 'pending') {
        content.appendChild(
          el(
            'div',
            'askify-banner-done',
            t('nativePopup.itemHandledStatus', { status: state.item.status }),
          ),
        )
      }

      if (state.errorMsg) {
        content.appendChild(el('div', 'askify-banner-error', state.errorMsg))
      }

      bodyWrap.appendChild(content)

      // 底部动作条
      const footer = el('div', 'askify-popup-footer')
      if (toastPromptMode) {
        footer.appendChild(el('span', 'askify-footer-hint', t('nativePopup.toastHint')))
        const actions = el('div', 'askify-footer-actions')
        const laterBtn = el('button', 'askify-btn askify-btn-secondary', t('nativePopup.laterBtn'))
        laterBtn.type = 'button'
        laterBtn.addEventListener('click', handleDismiss)
        actions.appendChild(laterBtn)

        const expandAction = state.event?.expand_action
        const isBrowserExpand =
          expandAction === 'open_browser' ||
          (!expandAction && state.event?.large_target === 'browser')
        const isCompactExpand = expandAction === 'popup' && canAnswerAskInPopup(state.item)
        const expandLabel = isBrowserExpand
          ? t('nativePopup.toastExpandBrowserBtn')
          : isCompactExpand
            ? t('nativePopup.toastExpandCompactBtn')
            : t('nativePopup.toastExpandBtn')
        const expandBtn = el('button', 'askify-btn askify-btn-primary', expandLabel)
        expandBtn.type = 'button'
        expandBtn.addEventListener('click', () => {
          if (isCompactExpand) {
            toastExpanded = true
            render()
            syncPopupSizeLive()
            return
          }
          handleOpenMain(targetItemId, isBrowserExpand ? 'browser' : 'desktop')
        })
        actions.appendChild(expandBtn)
        footer.appendChild(actions)
      } else if (noticeMode) {
        const hint = el(
          'span',
          'askify-footer-hint',
          state.hovered
            ? t('nativePopup.countdownPaused')
            : t('nativePopup.autoDismissIn', { seconds: Math.ceil(state.remainingMs / 1000) }),
        )
        if (!measuring) {
          countdownHintEl = hint
        }
        footer.appendChild(hint)

        const actions = el('div', 'askify-footer-actions')
        if (safeExternalUrl) {
          const linkBtn = el('button', 'askify-btn askify-btn-secondary')
          linkBtn.type = 'button'
          linkBtn.appendChild(createIcon('externalLink', 12))
          linkBtn.appendChild(el('span', undefined, t('nativePopup.openLinkBtn')))
          linkBtn.addEventListener('click', () => openNoticeExternalUrl(safeExternalUrl))
          actions.appendChild(linkBtn)
        } else if (hasSourceApp) {
          const appBtn = el('button', 'askify-btn askify-btn-secondary')
          appBtn.type = 'button'
          appBtn.appendChild(createIcon('externalLink', 12))
          appBtn.appendChild(
            el(
              'span',
              undefined,
              t('nativePopup.switchSourceAppBtn', { app: sourceAppName || sourceAppId }),
            ),
          )
          appBtn.addEventListener('click', activateSourceApp)
          actions.appendChild(appBtn)
        }
        const okBtn = el('button', 'askify-btn askify-btn-primary', t('nativePopup.gotItBtn'))
        okBtn.type = 'button'
        okBtn.addEventListener('click', handleDismiss)
        actions.appendChild(okBtn)
        footer.appendChild(actions)
      } else if (askMode && q) {
        const leftActions = el('div', 'askify-footer-actions')
        if (!testAsk) {
          const discussBtn = el(
            'button',
            'askify-btn askify-btn-ghost',
            t('nativePopup.discussBtn'),
          )
          discussBtn.type = 'button'
          discussBtn.title = t('nativePopup.discussBtnTitle')
          discussBtn.addEventListener('click', () => void handleDiscuss())
          leftActions.appendChild(discussBtn)
        } else {
          leftActions.appendChild(el('span', 'askify-footer-hint', t('nativePopup.testKbdHint')))
        }
        footer.appendChild(leftActions)

        const rightActions = el('div', 'askify-footer-actions')
        if (!testAsk) {
          const openBtn = el('button', 'askify-btn-link', t('nativePopup.openMainShortBtn'))
          openBtn.type = 'button'
          openBtn.title = t('nativePopup.openMainShortTitle')
          openBtn.addEventListener('click', () => handleOpenMain(targetItemId))
          rightActions.appendChild(openBtn)
        }

        const needsExplicitSubmit =
          state.questions.length > 1 ||
          Boolean(q.multi_select) ||
          options.length === 0 ||
          Boolean(state.noteOpen[q.id]) ||
          ensureAnswer(q.id).note.trim().length > 0 ||
          (ensureAnswer(q.id).attachments?.length ?? 0) > 0 ||
          Boolean(
            q.compare ||
              (q.attachments && q.attachments.length > 0) ||
              state.item?.ask?.compare ||
              (state.item?.ask?.attachments && state.item.ask.attachments.length > 0),
          )

        if (needsExplicitSubmit) {
          const submitBtn = el('button', 'askify-btn askify-btn-primary')
          submitBtn.type = 'button'
          refreshSubmitButton = () => {
            const answered = countAnsweredQuestions(state.questions, state.answers)
            submitBtn.disabled = state.submitting || answered === 0
            submitBtn.textContent =
              answered === 0
                ? t('ask.answerRequired')
                : state.questions.length > 1
                  ? t('nativePopup.submitAllBtn', { answered, total: state.questions.length })
                  : t('nativePopup.submitReplyBtn')
          }
          refreshSubmitButton()
          submitBtn.addEventListener('click', () => {
            void submitAskPayload(
              'answered',
              t('nativePopup.submittedReplyTitle'),
              t('nativePopup.receiptDeliveredSub'),
            )
          })
          rightActions.appendChild(submitBtn)
        } else {
          const laterBtn = el(
            'button',
            'askify-btn askify-btn-ghost',
            testAsk ? t('nativePopup.closePreviewBtn') : t('nativePopup.laterBtn'),
          )
          laterBtn.type = 'button'
          laterBtn.addEventListener('click', handleDismiss)
          rightActions.appendChild(laterBtn)
        }
        footer.appendChild(rightActions)
      } else {
        const laterBtn = el('button', 'askify-btn askify-btn-ghost', t('nativePopup.laterBtn'))
        laterBtn.type = 'button'
        laterBtn.addEventListener('click', handleDismiss)
        footer.appendChild(laterBtn)

        const openBtn = el('button', 'askify-btn askify-btn-primary')
        openBtn.type = 'button'
        openBtn.appendChild(createIcon('externalLink', 12))
        openBtn.appendChild(el('span', undefined, t('nativePopup.openMainReviewBtn')))
        openBtn.addEventListener('click', () => handleOpenMain(targetItemId))
        footer.appendChild(openBtn)
      }

      bodyWrap.appendChild(footer)
    }

    shell.appendChild(bodyWrap)

    // 底部自动收起倒计时进度条（仅 notice / test）
    if (noticeMode && !state.loading) {
      const track = el('div', 'askify-progress-track')
      const fill = el('div', 'askify-progress-fill')
      const pct = Math.max(0, Math.min(100, (state.remainingMs / NOTICE_AUTO_DISMISS_MS) * 100))
      fill.style.width = `${pct}%`
      fill.style.background = topStripeColor
      track.appendChild(fill)
      shell.appendChild(track)
      if (!measuring) {
        progressFillEl = fill
      }
    }

    // 弹窗内图片灯箱遮罩（不弹出系统浏览器，支持滚轮缩放、拖拽平移、旋转与快捷键）
    if (!measuring) {
      lightboxActions = null
    }
    if (!measuring && state.lightbox) {
      const overlay = el('div', 'askify-lightbox-overlay')
      const head = el('div', 'askify-lightbox-head')
      head.appendChild(el('span', 'askify-lightbox-title', state.lightbox.label))

      const tools = el('div', 'askify-lightbox-tools')
      const zoomOutBtn = el('button', 'askify-lightbox-tool-btn', '−')
      zoomOutBtn.type = 'button'
      zoomOutBtn.title = t('nativePopup.zoomOutTitle')
      const zoomPctBtn = el('button', 'askify-lightbox-pct-btn', '100%')
      zoomPctBtn.type = 'button'
      zoomPctBtn.title = t('nativePopup.fitWindowTitle')
      const zoomInBtn = el('button', 'askify-lightbox-tool-btn', '+')
      zoomInBtn.type = 'button'
      zoomInBtn.title = t('nativePopup.zoomInTitle')
      const actualBtn = el('button', 'askify-lightbox-tool-btn', '1:1')
      actualBtn.type = 'button'
      actualBtn.title = t('nativePopup.actualSizeTitle')
      const rotateBtn = el('button', 'askify-lightbox-tool-btn', '↻')
      rotateBtn.type = 'button'
      rotateBtn.title = t('nativePopup.rotateCwTitle')
      const closeLb = el('button', 'askify-close-btn')
      closeLb.type = 'button'
      closeLb.title = t('nativePopup.closeLightboxTitle')
      closeLb.appendChild(createIcon('x', 14))
      closeLb.addEventListener('click', () => {
        state.lightbox = null
        lightboxActions = null
        render()
      })
      tools.append(zoomOutBtn, zoomPctBtn, zoomInBtn, actualBtn, rotateBtn, closeLb)
      head.appendChild(tools)
      overlay.appendChild(head)

      const imgWrap = el('div', 'askify-lightbox-body')
      const fullImg = el('img', 'askify-lightbox-img')
      fullImg.src = state.lightbox.url
      fullImg.alt = state.lightbox.label
      fullImg.draggable = false
      imgWrap.appendChild(fullImg)
      overlay.appendChild(imgWrap)
      shell.appendChild(overlay)

      let lbTransform: ImageTransformState = { ...INITIAL_IMAGE_TRANSFORM }
      let lbNatural: Size2D = { width: 0, height: 0 }
      let lbFitMode = true
      let lbDragging = false
      let lbDragOrigin = { cx: 0, cy: 0, x: 0, y: 0 }

      const getWrapSize = (): Size2D => {
        const r = imgWrap.getBoundingClientRect()
        return { width: r.width, height: r.height }
      }

      const syncImgStyle = (smooth: boolean) => {
        fullImg.style.transition = smooth
          ? 'transform 140ms cubic-bezier(0.2, 0.8, 0.2, 1)'
          : 'none'
        fullImg.style.transform = buildImageTransformCss(lbTransform)
        fullImg.style.imageRendering =
          lbTransform.scale >= PIXELATED_SCALE_THRESHOLD ? 'pixelated' : 'auto'
        zoomPctBtn.textContent = formatScalePercent(lbTransform.scale)
      }

      const fitLightbox = (smooth: boolean) => {
        if (lbNatural.width <= 0 || lbNatural.height <= 0) {
          return
        }
        const fit = computeFitScale(lbNatural, getWrapSize(), lbTransform.rotation, { padding: 12 })
        lbFitMode = true
        lbTransform = { ...lbTransform, scale: fit, x: 0, y: 0 }
        syncImgStyle(smooth)
      }

      const zoomStepLightbox = (dir: 'in' | 'out') => {
        if (lbNatural.width <= 0 || lbNatural.height <= 0) {
          return
        }
        lbFitMode = false
        const nextScale = stepScale(lbTransform.scale, dir)
        const ratio = lbTransform.scale > 0 ? nextScale / lbTransform.scale : 1
        const clamped = clampOffset(
          lbTransform.x * ratio,
          lbTransform.y * ratio,
          nextScale,
          lbNatural,
          getWrapSize(),
          lbTransform.rotation,
          24,
        )
        lbTransform = { ...lbTransform, scale: nextScale, x: clamped.x, y: clamped.y }
        syncImgStyle(true)
      }

      const actualLightbox = () => {
        if (lbNatural.width <= 0 || lbNatural.height <= 0) {
          return
        }
        lbFitMode = false
        const clamped = clampOffset(0, 0, 1, lbNatural, getWrapSize(), lbTransform.rotation, 24)
        lbTransform = { ...lbTransform, scale: 1, x: clamped.x, y: clamped.y }
        syncImgStyle(true)
      }

      const rotateLightbox = (delta: number) => {
        const nextRot = lbTransform.rotation + delta
        if (lbFitMode && lbNatural.width > 0 && lbNatural.height > 0) {
          const fit = computeFitScale(lbNatural, getWrapSize(), nextRot, { padding: 12 })
          lbTransform = { ...lbTransform, rotation: nextRot, scale: fit, x: 0, y: 0 }
        } else {
          const clamped = clampOffset(
            lbTransform.x,
            lbTransform.y,
            lbTransform.scale,
            lbNatural,
            getWrapSize(),
            nextRot,
            24,
          )
          lbTransform = { ...lbTransform, rotation: nextRot, x: clamped.x, y: clamped.y }
        }
        syncImgStyle(true)
      }

      const onImageReady = () => {
        if (fullImg.naturalWidth <= 0 || fullImg.naturalHeight <= 0) {
          return
        }
        lbNatural = { width: fullImg.naturalWidth, height: fullImg.naturalHeight }
        fullImg.style.width = `${lbNatural.width}px`
        fullImg.style.height = `${lbNatural.height}px`
        fullImg.style.opacity = '1'
        fitLightbox(false)
      }

      fullImg.addEventListener('load', onImageReady)
      if (fullImg.complete && fullImg.naturalWidth > 0) {
        queueMicrotask(onImageReady)
      }

      imgWrap.addEventListener(
        'wheel',
        (e) => {
          e.preventDefault()
          if (lbNatural.width <= 0 || lbNatural.height <= 0) {
            return
          }
          const rect = imgWrap.getBoundingClientRect()
          const nextScale = computeWheelScale(lbTransform.scale, e.deltaY, e.ctrlKey)
          if (nextScale === lbTransform.scale) {
            return
          }
          const zoomed = zoomAtPoint(
            lbTransform,
            nextScale,
            e.clientX,
            e.clientY,
            rect.left + rect.width / 2,
            rect.top + rect.height / 2,
          )
          const clamped = clampOffset(
            zoomed.x,
            zoomed.y,
            zoomed.scale,
            lbNatural,
            { width: rect.width, height: rect.height },
            zoomed.rotation,
            24,
          )
          lbFitMode = false
          lbTransform = { ...zoomed, x: clamped.x, y: clamped.y }
          syncImgStyle(false)
        },
        { passive: false },
      )

      imgWrap.addEventListener('pointerdown', (e) => {
        if (e.button !== 0 || lbNatural.width <= 0) {
          return
        }
        lbDragging = true
        imgWrap.classList.add('askify-lightbox-body--dragging')
        imgWrap.setPointerCapture(e.pointerId)
        lbDragOrigin = { cx: e.clientX, cy: e.clientY, x: lbTransform.x, y: lbTransform.y }
      })

      imgWrap.addEventListener('pointermove', (e) => {
        if (!lbDragging) {
          return
        }
        const clamped = clampOffset(
          lbDragOrigin.x + (e.clientX - lbDragOrigin.cx),
          lbDragOrigin.y + (e.clientY - lbDragOrigin.cy),
          lbTransform.scale,
          lbNatural,
          getWrapSize(),
          lbTransform.rotation,
          24,
        )
        if (clamped.x !== lbTransform.x || clamped.y !== lbTransform.y) {
          lbFitMode = false
          lbTransform = { ...lbTransform, x: clamped.x, y: clamped.y }
          syncImgStyle(false)
        }
      })

      const endDrag = (e: PointerEvent) => {
        if (!lbDragging) {
          return
        }
        lbDragging = false
        imgWrap.classList.remove('askify-lightbox-body--dragging')
        if (imgWrap.hasPointerCapture(e.pointerId)) {
          imgWrap.releasePointerCapture(e.pointerId)
        }
      }
      imgWrap.addEventListener('pointerup', endDrag)
      imgWrap.addEventListener('pointercancel', endDrag)

      imgWrap.addEventListener('dblclick', (e) => {
        if (lbNatural.width <= 0 || lbNatural.height <= 0) {
          return
        }
        const rect = imgWrap.getBoundingClientRect()
        const fit = computeFitScale(
          lbNatural,
          { width: rect.width, height: rect.height },
          lbTransform.rotation,
          { padding: 12 },
        )
        const next = toggleDoubleClickZoom(
          lbTransform,
          fit,
          e.clientX,
          e.clientY,
          rect.left + rect.width / 2,
          rect.top + rect.height / 2,
        )
        const clamped = clampOffset(
          next.x,
          next.y,
          next.scale,
          lbNatural,
          { width: rect.width, height: rect.height },
          next.rotation,
          24,
        )
        lbFitMode =
          Math.abs(next.scale - fit) <= 0.02 && Math.abs(clamped.x) <= 2 && Math.abs(clamped.y) <= 2
        lbTransform = { ...next, x: clamped.x, y: clamped.y }
        syncImgStyle(true)
      })

      zoomOutBtn.addEventListener('click', () => zoomStepLightbox('out'))
      zoomInBtn.addEventListener('click', () => zoomStepLightbox('in'))
      zoomPctBtn.addEventListener('click', () => fitLightbox(true))
      actualBtn.addEventListener('click', () => actualLightbox())
      rotateBtn.addEventListener('click', () => rotateLightbox(90))

      lightboxActions = {
        zoomStep: zoomStepLightbox,
        fit: () => fitLightbox(true),
        actual: actualLightbox,
        rotate: rotateLightbox,
      }
    }

    return shell
  }

  const render = () => {
    const shell = buildPopupShell(false)
    root.replaceChildren(shell)
    if (keyboardNavActive) {
      const focusedBtn = shell.querySelector<HTMLElement>('.askify-opt-btn--focused')
      focusedBtn?.scrollIntoView({ block: 'nearest' })
    }
    syncCountdown()
    syncAskTimeoutTimer()
    scheduleReadyNotify()
  }

  const initAskFromLoaded = (loadedItem: Item | null, ev: DesktopPopupEvent | null) => {
    pauseRequestedForItemId = null
    keyboardNavActive = false
    lastPointerCoord = null
    state.noteOpen = {}
    state.focusedOptIndex = 0
    if (loadedItem && loadedItem.kind === 'ask') {
      const session = initAskSessionState(loadedItem)
      state.questions = session.questions
      state.answers = session.answers
      state.qIndex = session.currentIndex
      state.timeoutPaused = Boolean(loadedItem.ask?.timeout_paused)
      const deadlineMs = loadedItem.ask?.auto_decide_at
        ? Date.parse(loadedItem.ask.auto_decide_at)
        : NaN
      if (Number.isFinite(deadlineMs) && !loadedItem.require_human) {
        state.autoDecideAtMs = deadlineMs
        state.timeoutTotalMs = Math.max(
          (loadedItem.ask?.timeout_seconds ?? 0) * 1000,
          deadlineMs - Date.now(),
        )
      } else {
        state.autoDecideAtMs = null
        state.timeoutTotalMs = 0
      }
      return
    }
    if (ev?.kind === 'test' && ev.item_kind === 'ask' && ev.options?.length) {
      state.questions = [
        {
          id: 'q1',
          header: t('nativePopup.testAskBadge'),
          question: ev.title || t('nativePopup.testAskBadge'),
          options: ev.options,
          allow_free_text: true,
        },
      ]
      state.answers = { q1: { selected: [], note: '', attachments: [] } }
      state.qIndex = 0
      state.timeoutPaused = false
      state.autoDecideAtMs = null
      state.timeoutTotalMs = 0
      return
    }
    state.questions = []
    state.answers = {}
    state.qIndex = 0
    state.timeoutPaused = false
    state.autoDecideAtMs = null
    state.timeoutTotalMs = 0
  }

  const loadData = async () => {
    submitGuard.reset()
    const gen = ++loadGeneration
    syncTheme()
    state.loading = true
    state.errorMsg = null
    clearCountdown()
    clearAskTimeoutTimer()
    render()

    try {
      const [ev, modeCfg, prefRec] = await Promise.all([
        fetchDesktopPopupEvent(),
        fetchMode().catch(() => null),
        fetchUserPreferences().catch(() => null),
      ])
      if (gen !== loadGeneration) {
        return
      }
      state.serverMode = modeCfg

      // 独立置顶弹窗实时同步服务端用户偏好（外观主题与默认音量），同时保留本机静音开关
      if (prefRec?.exists && prefRec.preferences) {
        if (prefRec.preferences.appearance) {
          const mergedAppearance = normalizeAppearanceSettings({
            ...loadAppearanceSettings(),
            ...prefRec.preferences.appearance,
          })
          saveAppearanceSettings(mergedAppearance)
          syncTheme()
        }
        if (prefRec.preferences.sound) {
          const mergedSound = mergeSyncedSoundWithLocal(
            prefRec.preferences.sound,
            loadSoundSettings(),
          )
          saveSoundSettings(mergedSound)
        }
        const remoteLocale = normalizeLocale(prefRec.preferences.language)
        if (remoteLocale) {
          setAppLocale(remoteLocale)
        }
      }

      const effectiveEvent: DesktopPopupEvent | null =
        ev ??
        (runtimeEnv.popupKind
          ? {
              kind: runtimeEnv.popupKind,
              id: runtimeEnv.popupId ?? '',
              item_id: runtimeEnv.popupKind === 'item' ? (runtimeEnv.popupId ?? '') : undefined,
              title: t('nativePopup.defaultTitle'),
              created_at: new Date().toISOString(),
            }
          : null)
      state.event = effectiveEvent

      const targetItemId =
        effectiveEvent?.kind === 'item'
          ? effectiveEvent.item_id || effectiveEvent.id || runtimeEnv.popupId || ''
          : ''

      let loadedItem: Item | null = null
      if (targetItemId) {
        try {
          loadedItem = await fetchItem(targetItemId)
          if (gen === loadGeneration) {
            state.item = loadedItem
          }
        } catch {
          if (gen === loadGeneration) {
            state.item = null
          }
        }
      } else if (gen === loadGeneration) {
        state.item = null
      }

      if (gen !== loadGeneration) {
        return
      }

      initAskFromLoaded(loadedItem, effectiveEvent)

      // 弹窗出现即播放对应提示音，并通过 localStorage 与主窗跨窗去重避免重复响两声
      if (effectiveEvent) {
        const soundEventKey =
          effectiveEvent.kind === 'item'
            ? `item:${targetItemId || effectiveEvent.id}`
            : effectiveEvent.kind === 'notice'
              ? `notice:${effectiveEvent.id}`
              : `test:${effectiveEvent.id}`
        if (soundPlayedKey !== soundEventKey) {
          soundPlayedKey = soundEventKey
          const isUrgent =
            loadedItem?.priority === 'urgent' ||
            Boolean(loadedItem?.escalated) ||
            effectiveEvent.priority === 'urgent' ||
            effectiveEvent.level === 'error'
          const cue = isUrgent ? 'incoming_urgent' : 'incoming'
          const soundSettings = loadSoundSettings()
          unlockAudioContext()
          if (claimSoundEvent(soundEventKey)) {
            playSoundCue(cue, soundSettings, modeCfg?.sounds)
          }
        }
      }
    } finally {
      if (gen === loadGeneration) {
        state.loading = false
        render()
      }
    }
  }

  // 兼容可能的自定义刷新事件：清空全部临时状态并重新拉取
  window.addEventListener('askify:popup-refresh', () => {
    openingMain = false
    keyboardNavActive = false
    lastPointerCoord = null
    clearAutoClose()
    clearReadyTimer()
    clearAskTimeoutTimer()
    state.doneMessage = null
    state.doneSub = null
    state.nextPendingItem = null
    state.remainingPendingCount = 0
    state.lightbox = null
    state.submitting = false
    state.submittingKey = null
    state.errorMsg = null
    state.hovered = false
    state.remainingMs = NOTICE_AUTO_DISMISS_MS
    state.refreshNonce += 1
    void loadData()
  })

  window.addEventListener('pointerdown', unlockAudioContext, { capture: true, passive: true })
  window.addEventListener('keydown', unlockAudioContext, { capture: true, passive: true })

  // 全局键盘支持：完全对齐 Harness 肌肉记忆（↑/↓+Enter、Space 多选、1–9 直选、←/→ 切题、N 备注、C 回对话、P 暂停、Esc 关闭）
  window.addEventListener('keydown', (e: KeyboardEvent) => {
    if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) {
      return
    }
    const target = e.target as HTMLElement | null
    const inInput =
      target &&
      (target.tagName === 'INPUT' ||
        target.tagName === 'TEXTAREA' ||
        target.tagName === 'SELECT' ||
        target.isContentEditable)

    if (inInput) {
      return
    }

    if (e.key === 'Escape') {
      e.preventDefault()
      if (state.lightbox) {
        state.lightbox = null
        render()
        return
      }
      handleDismiss()
      return
    }

    if (state.lightbox) {
      if (e.key === '+' || e.key === '=') {
        e.preventDefault()
        lightboxActions?.zoomStep('in')
      } else if (e.key === '-' || e.key === '_') {
        e.preventDefault()
        lightboxActions?.zoomStep('out')
      } else if (e.key === '0') {
        e.preventDefault()
        lightboxActions?.fit()
      } else if (e.key === '1') {
        e.preventDefault()
        lightboxActions?.actual()
      } else if (e.key === 'r') {
        e.preventDefault()
        lightboxActions?.rotate(90)
      } else if (e.key === 'R') {
        e.preventDefault()
        lightboxActions?.rotate(-90)
      }
      return
    }

    if (state.doneMessage && state.nextPendingItem && e.key === 'Enter') {
      e.preventDefault()
      void openDesktopItemPopup(state.nextPendingItem)
      return
    }

    if (!isAskInteractive() || state.submitting || state.doneMessage) {
      return
    }

    const q = activeQuestion()
    if (!q) {
      return
    }
    const opts = currentOptions()

    if (e.key === 'ArrowDown' || e.key.toLowerCase() === 'j') {
      if (opts.length > 0) {
        e.preventDefault()
        pauseAskTimeoutIfNeeded()
        keyboardNavActive = true
        const nextIdx = stepOptionFocusIndex(state.focusedOptIndex, 1, opts.length)
        state.focusedOptIndex = nextIdx
        if (!q.multi_select && opts[nextIdx]) {
          ensureAnswer(q.id).selected = [opts[nextIdx].key]
        }
        render()
      }
      return
    }

    if (e.key === 'ArrowUp' || e.key.toLowerCase() === 'k') {
      if (opts.length > 0) {
        e.preventDefault()
        pauseAskTimeoutIfNeeded()
        keyboardNavActive = true
        const nextIdx = stepOptionFocusIndex(state.focusedOptIndex, -1, opts.length)
        state.focusedOptIndex = nextIdx
        if (!q.multi_select && opts[nextIdx]) {
          ensureAnswer(q.id).selected = [opts[nextIdx].key]
        }
        render()
      }
      return
    }

    if (e.key === 'ArrowLeft' && state.questions.length > 1) {
      if (state.qIndex > 0) {
        e.preventDefault()
        keyboardNavActive = true
        jumpQuestion(state.qIndex - 1)
      }
      return
    }

    if (e.key === 'ArrowRight' && state.questions.length > 1) {
      if (state.qIndex < state.questions.length - 1) {
        e.preventDefault()
        keyboardNavActive = true
        jumpQuestion(state.qIndex + 1)
      }
      return
    }

    if (e.key === ' ' && q.multi_select && opts.length > 0) {
      e.preventDefault()
      const targetOpt = opts[state.focusedOptIndex] ?? opts[0]
      if (targetOpt) {
        void handleOptionActivate(targetOpt, state.focusedOptIndex)
      }
      return
    }

    if (e.key === 'Enter') {
      e.preventDefault()
      if (q.multi_select) {
        if (state.qIndex < state.questions.length - 1) {
          jumpQuestion(state.qIndex + 1)
        } else if (countAnsweredQuestions(state.questions, state.answers) > 0) {
          void submitAskPayload(
            'answered',
            t('nativePopup.submittedReplyTitle'),
            t('nativePopup.receiptDeliveredSub'),
          )
        }
        return
      }
      const targetOpt = opts[state.focusedOptIndex] ?? opts[0]
      if (targetOpt) {
        const ans = ensureAnswer(q.id)
        const isLastOrSingle =
          state.questions.length === 1 || state.qIndex === state.questions.length - 1
        // 单题或多题最后一题已选好后按 Enter，直接提交回执
        if (isLastOrSingle && ans.selected.includes(targetOpt.key)) {
          const doneLabel =
            state.questions.length === 1
              ? isTestAsk()
                ? t('nativePopup.testPreviewSelected', { label: targetOpt.label })
                : t('nativePopup.repliedOption', { label: targetOpt.label })
              : t('nativePopup.submittedReplyTitle')
          void submitAskPayload('answered', doneLabel, t('nativePopup.receiptDeliveredSub'))
        } else {
          void handleOptionActivate(targetOpt, state.focusedOptIndex)
        }
      } else if (countAnsweredQuestions(state.questions, state.answers) > 0) {
        void submitAskPayload(
          'answered',
          t('nativePopup.submittedReplyTitle'),
          t('nativePopup.receiptDeliveredSub'),
        )
      }
      return
    }

    if (e.key.toLowerCase() === 'n') {
      e.preventDefault()
      toggleNoteForCurrent()
      return
    }

    if (e.key.toLowerCase() === 'c' && !isTestAsk()) {
      e.preventDefault()
      void handleDiscuss()
      return
    }

    if (e.key.toLowerCase() === 'p') {
      e.preventDefault()
      pauseAskTimeoutIfNeeded()
      return
    }

    const idx = resolveNumericShortcutIndex(e.key, opts.length)
    if (idx >= 0) {
      e.preventDefault()
      void handleOptionActivate(opts[idx], idx)
    }
  })

  i18n.on('languageChanged', () => {
    render()
  })

  void loadData()
}

const root = document.getElementById('popup-root')
if (root) {
  const runtimeEnv = parseRuntimeEnv(window.location.search)
  mountLightweightPopup(root, runtimeEnv)
}
