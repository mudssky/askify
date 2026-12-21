import {
  AlertTriangle,
  Bell,
  CheckCircle2,
  ExternalLink,
  Info,
  MessageSquare,
  Sparkles,
  X,
  XCircle,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import {
  dismissDesktopPopup,
  fetchDesktopPopupEvent,
  fetchItem,
  fetchMode,
  notifyDesktopPopupReady,
  openDesktopMainWindow,
  startDesktopPopupDrag,
  submitFeedback,
} from '../lib/api'
import {
  applyAppearanceToDocument,
  getSystemPrefersDark,
  getSystemPrefersReducedMotion,
  loadAppearanceSettings,
  resolveEffectiveTheme,
  resolveReducedMotion,
} from '../lib/appearance'
import { claimSoundEvent, loadSoundSettings, playSoundCue, unlockAudioContext } from '../lib/sound'
import type { DesktopPopupEvent, Item, ModeConfig, NoticeLevel } from '../lib/types'
import {
  canQuickReplyAskInPopup,
  isSafeExternalUrl,
  type RuntimeEmbedEnv,
  resolveNumericShortcutIndex,
} from '../lib/workbench'

const NOTICE_AUTO_DISMISS_MS = 6000
const NOTICE_TICK_MS = 50

interface PopupViewProps {
  runtimeEnv: RuntimeEmbedEnv
}

function levelStyle(level: NoticeLevel | undefined): {
  label: string
  fg: string
  bg: string
  stripe: string
  Icon: typeof Info
} {
  switch (level) {
    case 'success':
      return {
        label: i18nT('popupView.level.success'),
        fg: 'var(--askify-positive)',
        bg: 'var(--askify-positive-bg)',
        stripe: 'var(--askify-positive)',
        Icon: CheckCircle2,
      }
    case 'warn':
      return {
        label: i18nT('popupView.level.warn'),
        fg: 'var(--askify-warning)',
        bg: 'var(--askify-warning-bg)',
        stripe: 'var(--askify-warning)',
        Icon: AlertTriangle,
      }
    case 'error':
      return {
        label: i18nT('popupView.level.error'),
        fg: 'var(--askify-negative)',
        bg: 'var(--askify-negative-bg)',
        stripe: 'var(--askify-negative)',
        Icon: XCircle,
      }
    default:
      return {
        label: i18nT('popupView.level.info'),
        fg: 'var(--askify-accent)',
        bg: 'var(--askify-accent-soft)',
        stripe: 'var(--askify-accent)',
        Icon: Info,
      }
  }
}

function itemKindLabel(kind: string | undefined): string {
  switch (kind) {
    case 'ask':
      return i18nT('popupView.kind.ask')
    case 'prototype':
      return i18nT('popupView.kind.prototype')
    case 'markdown':
      return i18nT('popupView.kind.markdown')
    case 'visual':
      return i18nT('popupView.kind.visual')
    default:
      return i18nT('popupView.kind.default')
  }
}

export function PopupView({ runtimeEnv }: PopupViewProps) {
  const { t } = useTranslation()
  const [event, setEvent] = useState<DesktopPopupEvent | null>(null)
  const [item, setItem] = useState<Item | null>(null)
  const [serverMode, setServerMode] = useState<ModeConfig | null>(null)
  const [loading, setLoading] = useState(true)
  const [submittingKey, setSubmittingKey] = useState<string | null>(null)
  const [doneMessage, setDoneMessage] = useState<string | null>(null)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [hovered, setHovered] = useState(false)
  const [remainingMs, setRemainingMs] = useState(NOTICE_AUTO_DISMISS_MS)
  const [refreshNonce, setRefreshNonce] = useState(0)
  const dismissedRef = useRef(false)
  const soundPlayedKeyRef = useRef<string | null>(null)
  const readySentKeyRef = useRef<string | null>(null)

  // 同步当前完整外观偏好，与主窗保持一致（含热复用时的主题与字体同步）
  useEffect(() => {
    const prefs = loadAppearanceSettings()
    const effectiveTheme = resolveEffectiveTheme(
      prefs,
      getSystemPrefersDark(),
      runtimeEnv.initialTheme,
    )
    const reducedMotion = resolveReducedMotion(prefs.motion, getSystemPrefersReducedMotion())
    applyAppearanceToDocument(prefs, { effectiveTheme, reducedMotion })
  }, [runtimeEnv.initialTheme, refreshNonce])

  // 监听宿主桌面端复用的 CustomEvent 刷新信号：无需重载整套 SPA，实现无黑屏瞬时换卡
  useEffect(() => {
    const onRefresh = () => {
      dismissedRef.current = false
      setDoneMessage(null)
      setSubmittingKey(null)
      setErrorMsg(null)
      setHovered(false)
      setRemainingMs(NOTICE_AUTO_DISMISS_MS)
      setRefreshNonce((n) => n + 1)
    }
    window.addEventListener('askify:popup-refresh', onRefresh)
    return () => {
      window.removeEventListener('askify:popup-refresh', onRefresh)
    }
  }, [])

  const handleDismiss = useCallback(() => {
    void dismissDesktopPopup().catch(() => {
      window.close()
    })
  }, [])

  const handleOpenMain = useCallback((itemId?: string) => {
    if (dismissedRef.current) {
      return
    }
    dismissedRef.current = true
    void openDesktopMainWindow(itemId)
      .catch(() => undefined)
      .finally(() => {
        dismissedRef.current = false
        void dismissDesktopPopup().catch(() => undefined)
      })
  }, [])

  // 加载桌面网关最新弹窗载荷与服务端音效配置；若是条目类型，进一步拉取完整条目以支持 1..4 快捷单选直答
  useEffect(() => {
    let active = true
    const load = async () => {
      setLoading(true)
      setErrorMsg(null)
      try {
        const [ev, modeCfg] = await Promise.all([
          fetchDesktopPopupEvent(),
          fetchMode().catch(() => null),
        ])
        if (!active) {
          return
        }
        setServerMode(modeCfg)

        const effectiveEvent: DesktopPopupEvent | null =
          ev ??
          (runtimeEnv.popupKind
            ? {
                kind: runtimeEnv.popupKind,
                id: runtimeEnv.popupId ?? '',
                item_id: runtimeEnv.popupKind === 'item' ? (runtimeEnv.popupId ?? '') : undefined,
                title: i18nT('popupView.defaultTitle'),
                created_at: new Date().toISOString(),
              }
            : null)
        setEvent(effectiveEvent)

        const targetItemId =
          effectiveEvent?.kind === 'item'
            ? effectiveEvent.item_id || effectiveEvent.id || runtimeEnv.popupId || ''
            : ''
        let loadedItem: Item | null = null
        if (targetItemId) {
          try {
            loadedItem = await fetchItem(targetItemId)
            if (active) {
              setItem(loadedItem)
            }
          } catch {
            if (active) {
              setItem(null)
            }
            // 拉取条目详情失败时保留基础标题与「打开主窗」兜底按钮
          }
        } else if (active) {
          setItem(null)
        }

        // 弹窗出现即播放对应提示音，并通过 localStorage 窗口与主窗跨窗去重避免重复响两声
        if (effectiveEvent) {
          const soundEventKey =
            effectiveEvent.kind === 'item'
              ? `item:${targetItemId || effectiveEvent.id}`
              : effectiveEvent.kind === 'notice'
                ? `notice:${effectiveEvent.id}`
                : `test:${effectiveEvent.id}`
          if (soundPlayedKeyRef.current !== soundEventKey) {
            soundPlayedKeyRef.current = soundEventKey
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
        if (active) {
          setLoading(false)
        }
      }
    }
    void load()
    return () => {
      active = false
    }
  }, [runtimeEnv.popupId, runtimeEnv.popupKind, refreshNonce])

  // 隐藏态 WebView2 会暂停 requestAnimationFrame，改为同步布局后 20ms 回调 /_desktop/api/popup/ready
  useEffect(() => {
    if (loading) {
      return
    }
    const readyKey = `${refreshNonce}:${event?.id ?? ''}`
    if (readySentKeyRef.current === readyKey) {
      return
    }
    let cancelled = false
    void document.body.offsetHeight
    const timer = window.setTimeout(() => {
      if (cancelled) {
        return
      }
      readySentKeyRef.current = readyKey
      void notifyDesktopPopupReady(event?.id)
    }, 20)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [loading, event?.id, refreshNonce])

  const isTestAsk =
    event?.kind === 'test' && event?.item_kind === 'ask' && (event.options?.length ?? 0) > 0
  const quickReply = canQuickReplyAskInPopup(item) || isTestAsk
  const options = isTestAsk ? (event?.options ?? []) : (item?.ask?.options ?? [])

  const handleQuickAnswer = useCallback(
    async (optionKey: string, optionLabel: string) => {
      if (submittingKey || doneMessage) {
        return
      }
      if (isTestAsk) {
        setSubmittingKey(optionKey)
        playSoundCue('step', loadSoundSettings(), serverMode?.sounds)
        setDoneMessage(t('popupView.testPreviewSelected', { label: optionLabel }))
        window.setTimeout(() => {
          handleDismiss()
        }, 2200)
        return
      }
      if (!item) {
        return
      }
      setSubmittingKey(optionKey)
      setErrorMsg(null)
      try {
        await submitFeedback(item.id, {
          decision: 'answered',
          answered_by: 'human',
          selected_options: [optionKey],
        })
        playSoundCue('step', loadSoundSettings(), serverMode?.sounds)
        setDoneMessage(t('popupView.repliedSelected', { label: optionLabel }))
        window.setTimeout(() => {
          handleDismiss()
        }, 1200)
      } catch (err: unknown) {
        setErrorMsg(err instanceof Error ? err.message : t('popupView.submitFailed'))
        setSubmittingKey(null)
      }
    },
    [doneMessage, handleDismiss, isTestAsk, item, serverMode?.sounds, submittingKey, t],
  )

  // 全局键盘支持：Esc 关闭浮窗；单选快答态下支持数字键 1..4 直接提交
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) {
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        handleDismiss()
        return
      }
      if (quickReply && !submittingKey && !doneMessage) {
        const idx = resolveNumericShortcutIndex(e.key, options.length)
        if (idx >= 0) {
          e.preventDefault()
          const opt = options[idx]
          void handleQuickAnswer(opt.key, opt.label)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [doneMessage, handleDismiss, handleQuickAnswer, options, quickReply, submittingKey])

  // 单向通知（及非提问测试弹窗）6 秒自动淡出倒计时（鼠标悬停暂停）
  const isNoticeStyle = event?.kind === 'notice' || (event?.kind === 'test' && !isTestAsk)
  useEffect(() => {
    if (!isNoticeStyle || loading || hovered) {
      return
    }
    const timer = window.setInterval(() => {
      setRemainingMs((prev) => {
        const next = prev - NOTICE_TICK_MS
        if (next <= 0) {
          window.clearInterval(timer)
          handleDismiss()
          return 0
        }
        return next
      })
    }, NOTICE_TICK_MS)
    return () => window.clearInterval(timer)
  }, [handleDismiss, hovered, isNoticeStyle, loading])

  const levelInfo = levelStyle(event?.level)
  const LevelIcon = levelInfo.Icon
  const topStripeColor = isNoticeStyle
    ? levelInfo.stripe
    : event?.priority === 'urgent'
      ? 'var(--askify-negative)'
      : 'var(--askify-accent)'
  const progressPct = Math.max(0, Math.min(100, (remainingMs / NOTICE_AUTO_DISMISS_MS) * 100))

  const title = item?.title || event?.title || t('popupView.defaultTitle')
  const body = item?.summary || event?.body || ''
  const project = item?.project || event?.project || ''
  const targetItemId = item?.id || event?.item_id || (event?.kind === 'item' ? event.id : '')
  const safeExternalUrl = isSafeExternalUrl(event?.url) ? event?.url?.trim() : ''

  return (
    <div
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
      className="relative flex h-screen w-screen flex-col overflow-hidden border select-none"
      style={{
        background: 'var(--askify-surface)',
        borderColor: 'var(--askify-border)',
        color: 'var(--askify-text)',
      }}
    >
      {/* 顶部语义色条 */}
      <div className="h-[3px] w-full shrink-0" style={{ background: topStripeColor }} />

      {/* 顶部栏：类型标签 + 项目名 + 关闭按钮（支持按住顶栏拖动浮窗） */}
      <div
        title={t('popupView.dragTitle')}
        onMouseDown={(e) => {
          if (e.button !== 0) {
            return
          }
          const target = e.target as HTMLElement | null
          if (target?.closest('button, a, input, textarea, select')) {
            return
          }
          e.preventDefault()
          void startDesktopPopupDrag()
        }}
        className="flex shrink-0 cursor-grab items-center justify-between gap-2 border-b px-3.5 py-2 active:cursor-grabbing"
        style={{ borderColor: 'var(--askify-rule)', background: 'var(--askify-raised)' }}
      >
        <div className="flex min-w-0 items-center gap-1.5 text-[0.82rem]">
          {isNoticeStyle ? (
            <span
              className="inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 font-medium"
              style={{ background: levelInfo.bg, color: levelInfo.fg }}
            >
              <LevelIcon className="h-3 w-3" />
              <span>{event?.kind === 'test' ? t('popupView.testPopup') : levelInfo.label}</span>
            </span>
          ) : (
            <span
              className="inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 font-medium"
              style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
            >
              {event?.item_kind === 'ask' || item?.kind === 'ask' ? (
                <MessageSquare className="h-3 w-3" />
              ) : (
                <Bell className="h-3 w-3" />
              )}
              <span>
                {isTestAsk ? t('popupView.testAsk') : itemKindLabel(item?.kind ?? event?.item_kind)}
              </span>
            </span>
          )}
          {project && (
            <span
              className="font-mono-tabular truncate rounded px-1.5 py-0.5 text-[0.79rem]"
              style={{ background: 'var(--askify-surface)', color: 'var(--askify-muted)' }}
            >
              {project}
            </span>
          )}
          {!isNoticeStyle && (item?.priority === 'urgent' || event?.priority === 'urgent') && (
            <span
              className="shrink-0 rounded-full px-1.5 py-0.5 text-[0.75rem] font-semibold"
              style={{ background: 'var(--askify-negative-bg)', color: 'var(--askify-negative)' }}
            >
              {t('popupView.urgent')}
            </span>
          )}
        </div>

        <button
          type="button"
          onClick={handleDismiss}
          title={t('popupView.closeTitle')}
          aria-label={t('popupView.closeAria')}
          className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md transition-colors hover:opacity-80"
          style={{ color: 'var(--askify-muted)' }}
        >
          <X className="h-3.5 w-3.5" />
        </button>
      </div>

      {/* 主体内容区 */}
      <div className="flex min-h-0 flex-1 flex-col justify-between px-3.5 py-2.5">
        {loading ? (
          <div
            className="flex flex-1 items-center justify-center text-xs"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('popupView.loading')}
          </div>
        ) : doneMessage ? (
          <div className="flex flex-1 flex-col items-center justify-center gap-2 text-center">
            <div
              className="flex h-9 w-9 items-center justify-center rounded-full"
              style={{ background: 'var(--askify-positive-bg)', color: 'var(--askify-positive)' }}
            >
              <CheckCircle2 className="h-5 w-5" />
            </div>
            <div className="text-sm font-semibold" style={{ color: 'var(--askify-positive)' }}>
              {doneMessage}
            </div>
            <div className="text-[0.82rem]" style={{ color: 'var(--askify-muted)' }}>
              {isTestAsk
                ? t('popupView.testPreviewAutoClose')
                : t('popupView.agentResumedAutoClose')}
            </div>
          </div>
        ) : (
          <>
            <div className="min-h-0 space-y-1.5 overflow-y-auto pr-0.5">
              <h1
                className="line-clamp-2 text-[0.96rem] font-semibold leading-snug"
                style={{ color: 'var(--askify-text)' }}
              >
                {title}
              </h1>
              {body && (
                <p
                  className={
                    quickReply
                      ? 'line-clamp-2 text-xs leading-relaxed'
                      : 'line-clamp-3 text-xs leading-relaxed'
                  }
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {body}
                </p>
              )}

              {/* 方案 B：1..4 项单选 Ask 支持在浮窗内直接点击或按数字键 1..4 秒回 */}
              {quickReply && (
                <div className="space-y-1.5 pt-1">
                  {options.map((opt, idx) => {
                    const busy = submittingKey === opt.key
                    return (
                      <button
                        key={opt.key}
                        type="button"
                        disabled={Boolean(submittingKey)}
                        onClick={() => void handleQuickAnswer(opt.key, opt.label)}
                        className="flex w-full items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-95 disabled:opacity-55"
                        style={{
                          borderColor: opt.recommended
                            ? 'var(--askify-accent)'
                            : 'var(--askify-border)',
                          background: opt.recommended
                            ? 'var(--askify-accent-soft)'
                            : 'var(--askify-raised)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <kbd
                          className="font-mono-tabular flex h-5 w-5 shrink-0 items-center justify-center rounded border text-[0.79rem] font-semibold"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          {idx + 1}
                        </kbd>
                        <span className="min-w-0 flex-1 truncate font-medium">{opt.label}</span>
                        {opt.recommended && (
                          <span
                            className="inline-flex shrink-0 items-center gap-0.5 rounded-full px-1.5 py-0.5 text-[0.72rem] font-medium"
                            style={{
                              background: 'var(--askify-positive-bg)',
                              color: 'var(--askify-positive)',
                            }}
                          >
                            <Sparkles className="h-2.5 w-2.5" />
                            {t('popupView.recommended')}
                          </span>
                        )}
                        {busy && (
                          <span
                            className="text-[0.79rem]"
                            style={{ color: 'var(--askify-accent)' }}
                          >
                            {t('popupView.submitting')}
                          </span>
                        )}
                      </button>
                    )
                  })}
                </div>
              )}

              {!isNoticeStyle && item && item.status !== 'pending' && (
                <div
                  className="mt-1 rounded-md border px-2.5 py-1.5 text-[0.82rem]"
                  style={{
                    background: 'var(--askify-positive-bg)',
                    borderColor: 'var(--askify-border)',
                    color: 'var(--askify-positive)',
                  }}
                >
                  {t('popupView.alreadyHandled', { status: item.status })}
                </div>
              )}

              {errorMsg && (
                <div
                  className="mt-1 rounded-md border px-2.5 py-1 text-[0.82rem]"
                  style={{
                    background: 'var(--askify-negative-bg)',
                    borderColor: 'var(--askify-negative)',
                    color: 'var(--askify-negative)',
                  }}
                >
                  {errorMsg}
                </div>
              )}
            </div>

            {/* 底部动作条 */}
            <div
              className="mt-2 flex shrink-0 items-center justify-between gap-2 border-t pt-2"
              style={{ borderColor: 'var(--askify-rule)' }}
            >
              {isNoticeStyle ? (
                <>
                  <span className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                    {hovered
                      ? t('popupView.countdownPaused')
                      : t('popupView.autoCloseIn', { seconds: Math.ceil(remainingMs / 1000) })}
                  </span>
                  <div className="flex items-center gap-1.5">
                    {safeExternalUrl && (
                      <button
                        type="button"
                        onClick={() => {
                          window.open(safeExternalUrl, '_blank', 'noopener,noreferrer')
                          handleDismiss()
                        }}
                        className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-[0.82rem] font-medium"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <ExternalLink className="h-3 w-3" />
                        <span>{t('popupView.openLink')}</span>
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={handleDismiss}
                      className="rounded-md px-2.5 py-1 text-[0.82rem] font-medium"
                      style={{
                        background: 'var(--askify-accent)',
                        color: 'var(--askify-accent-fg)',
                      }}
                    >
                      {t('popupView.gotIt')}
                    </button>
                  </div>
                </>
              ) : quickReply ? (
                <>
                  {isTestAsk ? (
                    <span className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                      {t('popupView.quickReplyPreviewHint', { count: options.length })}
                    </span>
                  ) : (
                    <button
                      type="button"
                      onClick={() => handleOpenMain(targetItemId)}
                      className="inline-flex items-center gap-1 text-[0.82rem] font-medium hover:underline"
                      style={{ color: 'var(--askify-accent)' }}
                    >
                      <ExternalLink className="h-3 w-3" />
                      <span>{t('popupView.openMainWithNote')}</span>
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={handleDismiss}
                    className="rounded-md border px-2.5 py-1 text-[0.82rem]"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    {isTestAsk ? t('popupView.closePreview') : t('popupView.later')}
                  </button>
                </>
              ) : (
                <>
                  <button
                    type="button"
                    onClick={handleDismiss}
                    className="rounded-md border px-2.5 py-1 text-[0.82rem]"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    {t('popupView.later')}
                  </button>
                  <button
                    type="button"
                    onClick={() => handleOpenMain(targetItemId)}
                    className="inline-flex items-center gap-1 rounded-md px-3 py-1 text-[0.82rem] font-semibold"
                    style={{
                      background: 'var(--askify-accent)',
                      color: 'var(--askify-accent-fg)',
                    }}
                  >
                    <ExternalLink className="h-3 w-3" />
                    <span>{t('popupView.openMainReview')}</span>
                  </button>
                </>
              )}
            </div>
          </>
        )}
      </div>

      {/* 底部自动收起倒计时进度条（仅 notice / test） */}
      {isNoticeStyle && !loading && (
        <div className="h-[2.5px] w-full shrink-0" style={{ background: 'var(--askify-rule)' }}>
          <div
            className="h-full transition-[width] duration-75 ease-linear"
            style={{
              width: `${progressPct}%`,
              background: topStripeColor,
            }}
          />
        </div>
      )}
    </div>
  )
}
