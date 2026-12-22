import { Bell, Globe, Layers, Maximize2, MessageSquare, RotateCcw, Send } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { DesktopStatus } from '../lib/types'
import {
  evaluateWindowRoutingPreview,
  matchWindowRoutingPreset,
  resolveWindowEntranceClass,
  WINDOW_ROUTING_PRESETS,
  type WindowRoutingPreset,
  type WindowRoutingScenarioPreview,
} from '../lib/windowMotion'

export interface WindowRoutingPreviewProps {
  status: DesktopStatus
  disabled?: boolean
  testingKind?: 'ask' | 'notify' | 'toast' | null
  onApplyPreset: (preset: WindowRoutingPreset, presetLabel: string) => void
  onTestPopup: (kind: 'ask' | 'toast') => void
}

/**
 * 桌面窗口路由与动效「场景预设 + 实时效果翻译 + 迷你动效示意图」组件：
 * 1. 顶部提供 3 套一键场景预设（自动同步下方四项开关，手动微调后自动显示“自定义”）；
 * 2. 下方用“两行直白人话 + 迷你屏幕动效回放”直观呈现当前配置的实际体感。
 */
export function WindowRoutingPreview({
  status,
  disabled = false,
  testingKind = null,
  onApplyPreset,
  onTestPopup,
}: WindowRoutingPreviewProps) {
  const { t } = useTranslation()
  const [previewKind, setPreviewKind] = useState<'rich' | 'simple'>('rich')
  const [playNonce, setPlayNonce] = useState(0)

  const activePreset = matchWindowRoutingPreset(status)
  const simpleOutcome = evaluateWindowRoutingPreview(status, false)
  const richOutcome = evaluateWindowRoutingPreview(status, true)
  const activeOutcome = previewKind === 'rich' ? richOutcome : simpleOutcome
  const isMac = (status.platform ?? '').toLowerCase() === 'darwin'

  // 四项策略或预览类型变化时自动重播一遍迷你入场动画
  const signature = [
    status.popup_mode,
    status.large_window_target,
    status.window_split_policy,
    status.window_interrupt_mode,
    status.window_motion_style,
    previewKind,
  ].join('|')
  const prevSigRef = useRef(signature)
  useEffect(() => {
    if (prevSigRef.current !== signature) {
      prevSigRef.current = signature
      setPlayNonce((n) => n + 1)
    }
  }, [signature])

  const targetText = (target: WindowRoutingScenarioPreview['target']): string => {
    switch (target) {
      case 'popup':
        return t('settingsView.desktop.previewTargetPopup')
      case 'desktop_normal':
        return t('settingsView.desktop.previewTargetDesktopNormal')
      case 'browser':
        return t('settingsView.desktop.previewTargetBrowser')
      default:
        return t('settingsView.desktop.previewTargetDesktopMax')
    }
  }

  const motionText = (motion: WindowRoutingScenarioPreview['motion']): string => {
    switch (motion) {
      case 'center':
        return t('settingsView.desktop.previewMotionCenter')
      case 'none':
        return t('settingsView.desktop.previewMotionNone')
      default:
        return t('settingsView.desktop.previewMotionTray')
    }
  }

  const describeOutcome = (outcome: WindowRoutingScenarioPreview): string => {
    const vars = {
      target: targetText(outcome.target),
      motion: motionText(outcome.motion),
    }
    if (outcome.toastFirst) {
      return t('settingsView.desktop.previewFlowToast', vars)
    }
    if (outcome.urgentOnlyDirect) {
      return t('settingsView.desktop.previewFlowUrgent', vars)
    }
    return t('settingsView.desktop.previewFlowDirect', vars)
  }

  const animClass = resolveWindowEntranceClass(activeOutcome.motion, status.platform)

  const presetIcon = (id: WindowRoutingPreset['id']) => {
    if (id === 'focus') {
      return <Bell className="h-3.5 w-3.5 shrink-0" />
    }
    if (id === 'browser_full') {
      return <Globe className="h-3.5 w-3.5 shrink-0" />
    }
    return <Layers className="h-3.5 w-3.5 shrink-0" />
  }

  return (
    <div className="mb-3 space-y-2.5 text-xs">
      {/* 1. 常用场景预设（3 套一键同步） */}
      <div>
        <div className="mb-1.5 flex items-center justify-between gap-2">
          <span className="font-medium" style={{ color: 'var(--askify-muted)' }}>
            {t('settingsView.desktop.presetHeading')}
          </span>
          {activePreset === 'custom' && (
            <span
              className="rounded-full border px-2 py-0.5 text-[0.72rem] font-medium"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              {t('settingsView.desktop.presetCustomBadge')}
            </span>
          )}
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          {WINDOW_ROUTING_PRESETS.map((preset) => {
            const active = activePreset === preset.id
            const title = t(`settingsView.desktop.presets.${preset.id}.title`)
            const desc = t(`settingsView.desktop.presets.${preset.id}.desc`)
            return (
              <button
                key={preset.id}
                type="button"
                disabled={disabled}
                onClick={() => onApplyPreset(preset, title)}
                className="flex flex-col items-start gap-1 rounded-lg border p-2.5 text-left transition-colors disabled:opacity-50"
                style={{
                  borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                  background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                }}
              >
                <div className="flex w-full items-center justify-between gap-1.5">
                  <span
                    className="inline-flex items-center gap-1.5 font-semibold"
                    style={{ color: active ? 'var(--askify-accent)' : 'var(--askify-text)' }}
                  >
                    {presetIcon(preset.id)}
                    <span>{title}</span>
                  </span>
                  {preset.recommended && (
                    <span
                      className="rounded-full px-1.5 py-0.2 text-[0.68rem] font-medium"
                      style={{
                        background: active ? 'var(--askify-accent)' : 'var(--askify-surface)',
                        color: active ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                      }}
                    >
                      {t('settingsView.desktop.presetRecommended')}
                    </span>
                  )}
                </div>
                <span
                  className="text-[0.74rem] leading-snug"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {desc}
                </span>
              </button>
            )
          })}
        </div>
      </div>

      {/* 2. 实时效果翻译 + 迷你动效示意图 */}
      <div
        className="flex flex-col gap-3 rounded-lg border p-3 sm:flex-row sm:items-center"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
        }}
      >
        {/* 左侧：两行直白人话效果总结 + 真机试演 */}
        <div className="min-w-0 flex-1 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
              {t('settingsView.desktop.previewHeading')}
            </span>
          </div>

          {simpleOutcome.disabled ? (
            <p className="text-[0.76rem]" style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.desktop.previewDisabledHint')}
            </p>
          ) : (
            <div className="space-y-1.5 text-[0.76rem]">
              <div className="flex items-start gap-2">
                <MessageSquare
                  className="mt-0.5 h-3.5 w-3.5 shrink-0"
                  style={{ color: 'var(--askify-muted)' }}
                />
                <div className="min-w-0">
                  <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    {t('settingsView.desktop.previewSimpleLabel')}：
                  </span>
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {describeOutcome(simpleOutcome)}
                  </span>
                </div>
              </div>
              <div className="flex items-start gap-2">
                <Maximize2
                  className="mt-0.5 h-3.5 w-3.5 shrink-0"
                  style={{ color: 'var(--askify-accent)' }}
                />
                <div className="min-w-0">
                  <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    {t('settingsView.desktop.previewRichLabel')}：
                  </span>
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {describeOutcome(richOutcome)}
                  </span>
                </div>
              </div>
            </div>
          )}

          <div className="flex flex-wrap items-center gap-2 pt-0.5">
            <button
              type="button"
              disabled={testingKind !== null}
              onClick={() => onTestPopup('ask')}
              className="inline-flex h-6 items-center gap-1 rounded-md border px-2 text-[0.74rem] font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              <Send className="h-3 w-3" />
              <span>{t('settingsView.desktop.testAskPopup')}</span>
            </button>
            <button
              type="button"
              disabled={testingKind !== null}
              onClick={() => onTestPopup('toast')}
              className="inline-flex h-6 items-center gap-1 rounded-md border px-2 text-[0.74rem] font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              <Bell className="h-3 w-3" />
              <span>{t('settingsView.desktop.previewTestToastBtn')}</span>
            </button>
          </div>
        </div>

        {/* 右侧：迷你桌面入场动效演示盒 */}
        <div className="flex shrink-0 flex-col gap-1.5 sm:w-[186px]">
          <div className="flex items-center justify-between gap-1">
            <div
              className="inline-flex rounded-md border p-0.5 text-[0.7rem]"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <button
                type="button"
                onClick={() => setPreviewKind('rich')}
                className="rounded px-1.5 py-0.5 transition-colors"
                style={{
                  background: previewKind === 'rich' ? 'var(--askify-accent-soft)' : 'transparent',
                  color: previewKind === 'rich' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                  fontWeight: previewKind === 'rich' ? 600 : 400,
                }}
              >
                {t('settingsView.desktop.previewTabRich')}
              </button>
              <button
                type="button"
                onClick={() => setPreviewKind('simple')}
                className="rounded px-1.5 py-0.5 transition-colors"
                style={{
                  background:
                    previewKind === 'simple' ? 'var(--askify-accent-soft)' : 'transparent',
                  color: previewKind === 'simple' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                  fontWeight: previewKind === 'simple' ? 600 : 400,
                }}
              >
                {t('settingsView.desktop.previewTabSimple')}
              </button>
            </div>
            <button
              type="button"
              onClick={() => setPlayNonce((n) => n + 1)}
              className="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.7rem] transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-muted)',
              }}
            >
              <RotateCcw className="h-2.5 w-2.5" />
              <span>{t('settingsView.desktop.previewReplayBtn')}</span>
            </button>
          </div>

          <div
            className="relative h-[94px] w-full overflow-hidden rounded-lg border"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-canvas-well)',
            }}
          >
            {/* 模拟任务栏 / 菜单栏与托盘亮斑 */}
            <div
              className={`absolute inset-x-0 flex items-center justify-end px-2 ${
                isMac ? 'top-0 h-3 border-b' : 'bottom-0 h-3.5 border-t'
              }`}
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
              }}
            >
              <span
                className="h-1.5 w-3 rounded-full"
                style={{ background: 'var(--askify-accent)' }}
              />
            </div>

            {!activeOutcome.disabled && (
              <div
                key={`${signature}-${playNonce}`}
                className={`absolute flex flex-col overflow-hidden border shadow-sm ${animClass} ${
                  activeOutcome.toastFirst
                    ? isMac
                      ? 'right-2 top-4 h-7 w-[92px] rounded-md'
                      : 'bottom-5 right-2 h-7 w-[92px] rounded-md'
                    : activeOutcome.target === 'popup'
                      ? 'left-1/2 top-1/2 h-11 w-[94px] -translate-x-1/2 -translate-y-1/2 rounded-md'
                      : activeOutcome.target === 'desktop_normal'
                        ? 'inset-x-3 bottom-5 top-3 rounded-md'
                        : isMac
                          ? 'inset-x-0 bottom-0 top-3 rounded-none border-x-0 border-b-0'
                          : 'inset-x-0 bottom-3.5 top-0 rounded-none border-x-0 border-t-0'
                }`}
                style={{
                  borderColor: 'var(--askify-accent)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div
                  className="flex h-2.5 shrink-0 items-center justify-between px-1.5"
                  style={{ background: 'var(--askify-accent-soft)' }}
                >
                  <span
                    className="h-1 w-6 rounded-full"
                    style={{ background: 'var(--askify-accent)' }}
                  />
                  {activeOutcome.target === 'browser' && !activeOutcome.toastFirst && (
                    <Globe className="h-2 w-2" style={{ color: 'var(--askify-accent)' }} />
                  )}
                </div>
                <div className="flex flex-1 flex-col justify-center gap-1 px-1.5 py-1">
                  <span
                    className="h-1 w-3/4 rounded-full opacity-45"
                    style={{ background: 'var(--askify-text)' }}
                  />
                  {!activeOutcome.toastFirst && (
                    <span
                      className="h-1 w-1/2 rounded-full opacity-25"
                      style={{ background: 'var(--askify-text)' }}
                    />
                  )}
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
