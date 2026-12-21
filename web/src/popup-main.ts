import './popup.css'
import {
  dismissDesktopPopup,
  fetchDesktopPopupEvent,
  fetchItem,
  fetchMode,
  fetchUserPreferences,
  notifyDesktopPopupReady,
  openDesktopMainWindow,
  startDesktopPopupDrag,
  submitFeedback,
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
import { mergeSyncedSoundWithLocal } from './lib/preferences'
import {
  claimSoundEvent,
  loadSoundSettings,
  playSoundCue,
  saveSoundSettings,
  unlockAudioContext,
} from './lib/sound'
import {
  canQuickReplyAskInPopup,
  isSafeExternalUrl,
  parseRuntimeEnv,
  resolveNumericShortcutIndex,
  type RuntimeEmbedEnv,
} from './lib/workbench'
import type {
  DesktopPopupEvent,
  Item,
  ModeConfig,
  NoticeLevel,
} from './lib/types'

const NOTICE_AUTO_DISMISS_MS = 6000
const NOTICE_TICK_MS = 50
const TEST_ASK_DONE_CLOSE_MS = 2200
const ITEM_ASK_DONE_CLOSE_MS = 1200

// 轻量内联 SVG（替代 lucide-react，确保弹窗入口 0 React 依赖）
const ICONS = {
  info: '<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>',
  checkCircle: '<circle cx="12" cy="12" r="10"/><path d="m9 12 2 2 4-4"/>',
  alertTriangle:
    '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>',
  xCircle:
    '<circle cx="12" cy="12" r="10"/><path d="m15 9-6 6"/><path d="m9 9 6 6"/>',
  bell: '<path d="M10.268 21a2 2 0 0 0 3.464 0"/><path d="M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"/>',
  messageSquare:
    '<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>',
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
  svg.setAttribute('aria-hidden', 'true')
  svg.classList.add('ab-icon')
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
        label: '完成',
        fg: 'var(--ab-positive)',
        bg: 'var(--ab-positive-bg)',
        stripe: 'var(--ab-positive)',
        icon: 'checkCircle',
      }
    case 'warn':
      return {
        label: '提醒',
        fg: 'var(--ab-warning)',
        bg: 'var(--ab-warning-bg)',
        stripe: 'var(--ab-warning)',
        icon: 'alertTriangle',
      }
    case 'error':
      return {
        label: '告警',
        fg: 'var(--ab-negative)',
        bg: 'var(--ab-negative-bg)',
        stripe: 'var(--ab-negative)',
        icon: 'xCircle',
      }
    default:
      return {
        label: '通知',
        fg: 'var(--ab-accent)',
        bg: 'var(--ab-accent-soft)',
        stripe: 'var(--ab-accent)',
        icon: 'info',
      }
  }
}

function itemKindLabel(kind: string | undefined): string {
  switch (kind) {
    case 'ask':
      return 'ASK 提问'
    case 'prototype':
      return '原型预览'
    case 'markdown':
      return '报告审阅'
    case 'visual':
      return '视觉对比'
    default:
      return '待审推送'
  }
}

interface PopupState {
  event: DesktopPopupEvent | null
  item: Item | null
  serverMode: ModeConfig | null
  loading: boolean
  submittingKey: string | null
  doneMessage: string | null
  errorMsg: string | null
  hovered: boolean
  remainingMs: number
  refreshNonce: number
}

function mountLightweightPopup(root: HTMLElement, runtimeEnv: RuntimeEmbedEnv): void {
  const state: PopupState = {
    event: null,
    item: null,
    serverMode: null,
    loading: true,
    submittingKey: null,
    doneMessage: null,
    errorMsg: null,
    hovered: false,
    remainingMs: NOTICE_AUTO_DISMISS_MS,
    refreshNonce: 0,
  }

  let openingMain = false
  let soundPlayedKey: string | null = null
  let readySentKey: string | null = null
  let loadGeneration = 0
  let countdownTimer: number | null = null
  let autoCloseTimer: number | null = null
  let readyTimer: number | null = null

  // 倒计时条与提示文本引用（50ms 步进时只更新这两处节点，避免整树重建）
  let progressFillEl: HTMLElement | null = null
  let countdownHintEl: HTMLElement | null = null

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
    state.event?.item_kind === 'ask' &&
    (state.event.options?.length ?? 0) > 0

  const isQuickReply = (): boolean => canQuickReplyAskInPopup(state.item) || isTestAsk()

  const isNoticeStyle = (): boolean =>
    state.event?.kind === 'notice' || (state.event?.kind === 'test' && !isTestAsk())

  const currentOptions = () =>
    isTestAsk() ? (state.event?.options ?? []) : (state.item?.ask?.options ?? [])

  // dismissDesktopPopup 是幂等的 Hide 操作，绝不用永久性布尔锁死关闭按钮或 Esc
  const handleDismiss = () => {
    clearCountdown()
    clearAutoClose()
    void dismissDesktopPopup().catch(() => {
      window.close()
    })
  }

  const handleOpenMain = (itemId?: string) => {
    if (openingMain) {
      return
    }
    openingMain = true
    clearCountdown()
    clearAutoClose()
    void openDesktopMainWindow(itemId)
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
        ? '已暂停倒计时'
        : `${Math.ceil(state.remainingMs / 1000)}s 后自动收起`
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

  // Windows WebView2 隐藏状态下 Chromium 会暂停 requestAnimationFrame；
  // 改为同步强制布局 + 20ms setTimeout 回调 /_desktop/api/popup/ready，避免白等 1.2s 兜底超时。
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
    void root.offsetHeight
    readyTimer = window.setTimeout(() => {
      readyTimer = null
      readySentKey = readyKey
      void notifyDesktopPopupReady(eventId)
    }, 20)
  }

  const handleQuickAnswer = async (optionKey: string, optionLabel: string) => {
    if (state.submittingKey || state.doneMessage) {
      return
    }
    if (isTestAsk()) {
      state.submittingKey = optionKey
      playSoundCue('step', loadSoundSettings(), state.serverMode?.sounds)
      state.doneMessage = `测试回执预览：已选择「${optionLabel}」`
      render()
      clearAutoClose()
      autoCloseTimer = window.setTimeout(() => {
        handleDismiss()
      }, TEST_ASK_DONE_CLOSE_MS)
      return
    }
    if (!state.item) {
      return
    }
    state.submittingKey = optionKey
    state.errorMsg = null
    render()
    try {
      await submitFeedback(state.item.id, {
        decision: 'answered',
        answered_by: 'human',
        selected_options: [optionKey],
      })
      playSoundCue('step', loadSoundSettings(), state.serverMode?.sounds)
      state.doneMessage = `已回复「${optionLabel}」`
      render()
      clearAutoClose()
      autoCloseTimer = window.setTimeout(() => {
        handleDismiss()
      }, ITEM_ASK_DONE_CLOSE_MS)
    } catch (err: unknown) {
      state.errorMsg = err instanceof Error ? err.message : '提交回执失败'
      state.submittingKey = null
      render()
    }
  }

  const render = () => {
    progressFillEl = null
    countdownHintEl = null

    const noticeMode = isNoticeStyle()
    const testAsk = isTestAsk()
    const quickReply = isQuickReply()
    const options = currentOptions()
    const levelInfo = levelStyle(state.event?.level)
    const topStripeColor = noticeMode
      ? levelInfo.stripe
      : state.event?.priority === 'urgent'
        ? 'var(--ab-negative)'
        : 'var(--ab-accent)'

    const title = state.item?.title || state.event?.title || 'agent-bench 通知'
    const body = state.item?.summary || state.event?.body || ''
    const project = state.item?.project || state.event?.project || ''
    const targetItemId =
      state.item?.id ||
      state.event?.item_id ||
      (state.event?.kind === 'item' ? state.event.id : '')
    const safeExternalUrl = isSafeExternalUrl(state.event?.url)
      ? (state.event?.url?.trim() ?? '')
      : ''

    const shell = el('div', 'ab-popup-shell')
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
    const stripe = el('div', 'ab-popup-stripe')
    stripe.style.background = topStripeColor
    shell.appendChild(stripe)

    // 顶部栏：类型标签 + 项目名 + 关闭按钮（支持按住顶栏空白区原生拖动浮窗位置）
    const header = el('div', 'ab-popup-header')
    header.title = '按住拖动弹窗位置'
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
    const tags = el('div', 'ab-popup-tags')

    const kindPill = el('span', 'ab-pill')
    if (noticeMode) {
      kindPill.style.background = levelInfo.bg
      kindPill.style.color = levelInfo.fg
      kindPill.appendChild(createIcon(levelInfo.icon, 12))
      kindPill.appendChild(
        el('span', undefined, state.event?.kind === 'test' ? '测试弹窗' : levelInfo.label),
      )
    } else {
      kindPill.style.background = 'var(--ab-accent-soft)'
      kindPill.style.color = 'var(--ab-accent)'
      const isAsk = state.event?.item_kind === 'ask' || state.item?.kind === 'ask'
      kindPill.appendChild(createIcon(isAsk ? 'messageSquare' : 'bell', 12))
      kindPill.appendChild(
        el(
          'span',
          undefined,
          testAsk ? '测试提问' : itemKindLabel(state.item?.kind ?? state.event?.item_kind),
        ),
      )
    }
    tags.appendChild(kindPill)

    if (project) {
      tags.appendChild(el('span', 'ab-project-badge ab-mono', project))
    }

    if (!noticeMode && (state.item?.priority === 'urgent' || state.event?.priority === 'urgent')) {
      tags.appendChild(el('span', 'ab-pill-urgent', '紧急'))
    }

    const closeBtn = el('button', 'ab-close-btn')
    closeBtn.type = 'button'
    closeBtn.title = '关闭（Esc）'
    closeBtn.setAttribute('aria-label', '关闭弹窗')
    closeBtn.appendChild(createIcon('x', 14))
    closeBtn.addEventListener('click', handleDismiss)

    header.appendChild(tags)
    header.appendChild(closeBtn)
    shell.appendChild(header)

    // 主体内容区
    const bodyWrap = el('div', 'ab-popup-body')

    if (state.loading) {
      bodyWrap.appendChild(el('div', 'ab-popup-loading', '正在载入通知…'))
    } else if (state.doneMessage) {
      const doneBox = el('div', 'ab-popup-done')
      const doneIcon = el('div', 'ab-popup-done-icon')
      doneIcon.appendChild(createIcon('checkCircle', 20))
      doneBox.appendChild(doneIcon)
      doneBox.appendChild(el('div', 'ab-popup-done-title', state.doneMessage))
      doneBox.appendChild(
        el(
          'div',
          'ab-popup-done-sub',
          testAsk ? '弹窗测试交互正常，约 2 秒后自动收起' : '回执已送达，Agent 将继续执行',
        ),
      )
      const doneCloseBtn = el('button', 'ab-btn ab-btn-ghost ab-popup-done-action', '立即关闭')
      doneCloseBtn.type = 'button'
      doneCloseBtn.addEventListener('click', handleDismiss)
      doneBox.appendChild(doneCloseBtn)
      bodyWrap.appendChild(doneBox)
    } else {
      const content = el('div', 'ab-popup-content')
      content.appendChild(el('h2', 'ab-popup-title', title))

      if (body) {
        content.appendChild(
          el('p', quickReply ? 'ab-popup-desc' : 'ab-popup-desc ab-popup-desc--tall', body),
        )
      }

      if (quickReply) {
        const optList = el('div', 'ab-options')
        options.forEach((opt, idx) => {
          const busy = state.submittingKey === opt.key
          const btn = el(
            'button',
            opt.recommended ? 'ab-opt-btn ab-opt-btn--recommended' : 'ab-opt-btn',
          )
          btn.type = 'button'
          btn.disabled = Boolean(state.submittingKey)
          btn.addEventListener('click', () => {
            void handleQuickAnswer(opt.key, opt.label)
          })

          btn.appendChild(el('kbd', 'ab-kbd ab-mono', String(idx + 1)))
          btn.appendChild(el('span', 'ab-opt-label', opt.label))

          if (opt.recommended) {
            const rec = el('span', 'ab-opt-rec')
            rec.appendChild(createIcon('sparkles', 10))
            rec.appendChild(document.createTextNode('推荐'))
            btn.appendChild(rec)
          }
          if (busy) {
            btn.appendChild(el('span', 'ab-opt-busy', '提交中…'))
          }
          optList.appendChild(btn)
        })
        content.appendChild(optList)
      }

      if (!noticeMode && state.item && state.item.status !== 'pending') {
        content.appendChild(
          el('div', 'ab-banner-done', `该条目已处理（${state.item.status}）`),
        )
      }

      if (state.errorMsg) {
        content.appendChild(el('div', 'ab-banner-error', state.errorMsg))
      }

      bodyWrap.appendChild(content)

      // 底部动作条
      const footer = el('div', 'ab-popup-footer')
      if (noticeMode) {
        const hint = el(
          'span',
          'ab-footer-hint',
          state.hovered
            ? '已暂停倒计时'
            : `${Math.ceil(state.remainingMs / 1000)}s 后自动收起`,
        )
        countdownHintEl = hint
        footer.appendChild(hint)

        const actions = el('div', 'ab-footer-actions')
        if (safeExternalUrl) {
          const linkBtn = el('button', 'ab-btn ab-btn-secondary')
          linkBtn.type = 'button'
          linkBtn.appendChild(createIcon('externalLink', 12))
          linkBtn.appendChild(el('span', undefined, '查看链接'))
          linkBtn.addEventListener('click', () => {
            void fetch('/_desktop/api/open-url', {
              method: 'POST',
              credentials: 'same-origin',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ url: safeExternalUrl }),
            })
              .then((resp) => {
                if (!resp.ok) {
                  window.open(safeExternalUrl, '_blank', 'noopener,noreferrer')
                }
              })
              .catch(() => {
                window.open(safeExternalUrl, '_blank', 'noopener,noreferrer')
              })
            handleDismiss()
          })
          actions.appendChild(linkBtn)
        }
        const okBtn = el('button', 'ab-btn ab-btn-primary', '知道了')
        okBtn.type = 'button'
        okBtn.addEventListener('click', handleDismiss)
        actions.appendChild(okBtn)
        footer.appendChild(actions)
      } else if (quickReply) {
        if (testAsk) {
          footer.appendChild(
            el('span', 'ab-footer-hint', `点击选项或按数字键 1–${options.length} 预览快答`),
          )
        } else {
          const openBtn = el('button', 'ab-btn-link')
          openBtn.type = 'button'
          openBtn.appendChild(createIcon('externalLink', 12))
          openBtn.appendChild(el('span', undefined, '主窗展开（可写批注）'))
          openBtn.addEventListener('click', () => handleOpenMain(targetItemId))
          footer.appendChild(openBtn)
        }
        const laterBtn = el('button', 'ab-btn ab-btn-ghost', testAsk ? '关闭预览' : '稍后')
        laterBtn.type = 'button'
        laterBtn.addEventListener('click', handleDismiss)
        footer.appendChild(laterBtn)
      } else {
        const laterBtn = el('button', 'ab-btn ab-btn-ghost', '稍后')
        laterBtn.type = 'button'
        laterBtn.addEventListener('click', handleDismiss)
        footer.appendChild(laterBtn)

        const openBtn = el('button', 'ab-btn ab-btn-primary')
        openBtn.type = 'button'
        openBtn.appendChild(createIcon('externalLink', 12))
        openBtn.appendChild(el('span', undefined, '打开主窗审阅'))
        openBtn.addEventListener('click', () => handleOpenMain(targetItemId))
        footer.appendChild(openBtn)
      }

      bodyWrap.appendChild(footer)
    }

    shell.appendChild(bodyWrap)

    // 底部自动收起倒计时进度条（仅 notice / test）
    if (noticeMode && !state.loading) {
      const track = el('div', 'ab-progress-track')
      const fill = el('div', 'ab-progress-fill')
      const pct = Math.max(0, Math.min(100, (state.remainingMs / NOTICE_AUTO_DISMISS_MS) * 100))
      fill.style.width = `${pct}%`
      fill.style.background = topStripeColor
      track.appendChild(fill)
      shell.appendChild(track)
      progressFillEl = fill
    }

    root.replaceChildren(shell)
    syncCountdown()
    scheduleReadyNotify()
  }

  const loadData = async () => {
    const gen = ++loadGeneration
    syncTheme()
    state.loading = true
    state.errorMsg = null
    clearCountdown()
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

      // 独立置顶弹窗也实时同步服务端用户偏好（外观主题与默认音量），同时保留本机静音开关
      if (prefRec?.exists && prefRec.preferences) {
        if (prefRec.preferences.appearance) {
          const mergedAppearance = normalizeAppearanceSettings({
            ...loadAppearanceSettings(),
            ...prefRec.preferences.appearance,
          })
          const effTheme = resolveEffectiveTheme(
            mergedAppearance,
            getSystemPrefersDark(),
            runtimeEnv.initialTheme,
          )
          saveAppearanceSettings(mergedAppearance, effTheme)
          syncTheme()
        }
        if (prefRec.preferences.sound) {
          const mergedSound = mergeSyncedSoundWithLocal(
            prefRec.preferences.sound,
            loadSoundSettings(),
          )
          saveSoundSettings(mergedSound)
        }
      }

      const effectiveEvent: DesktopPopupEvent | null =
        ev ??
        (runtimeEnv.popupKind
          ? {
              kind: runtimeEnv.popupKind,
              id: runtimeEnv.popupId ?? '',
              item_id: runtimeEnv.popupKind === 'item' ? (runtimeEnv.popupId ?? '') : undefined,
              title: 'agent-bench 通知',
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
  window.addEventListener('agent-bench:popup-refresh', () => {
    openingMain = false
    clearAutoClose()
    clearReadyTimer()
    state.doneMessage = null
    state.submittingKey = null
    state.errorMsg = null
    state.hovered = false
    state.remainingMs = NOTICE_AUTO_DISMISS_MS
    state.refreshNonce += 1
    void loadData()
  })

  // 全局键盘支持：Esc 关闭浮窗；单选快答态下支持数字键 1..4 直接提交
  window.addEventListener('keydown', (e: KeyboardEvent) => {
    if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) {
      return
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      handleDismiss()
      return
    }
    if (isQuickReply() && !state.submittingKey && !state.doneMessage) {
      const opts = currentOptions()
      const idx = resolveNumericShortcutIndex(e.key, opts.length)
      if (idx >= 0) {
        e.preventDefault()
        const opt = opts[idx]
        void handleQuickAnswer(opt.key, opt.label)
      }
    }
  })

  void loadData()
}

const root = document.getElementById('popup-root')
if (root) {
  const runtimeEnv = parseRuntimeEnv(window.location.search)
  mountLightweightPopup(root, runtimeEnv)
}
