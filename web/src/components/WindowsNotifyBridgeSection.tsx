import {
  BellRing,
  CheckCircle2,
  Copy,
  ExternalLink,
  FlaskConical,
  Lock,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  fetchWindowsNotifyStatus,
  openWindowsNotifySettings,
  requestWindowsNotifyAccess,
  testWindowsNotifyCapture,
  updateWindowsNotifyConfig,
} from '../lib/api'
import { copyToClipboard, emitToast } from '../lib/clipboard'
import { formatNoticeAbsoluteTime, formatNoticeRelativeTime } from '../lib/notices'
import type {
  WindowsNotifyBridgeConfig,
  WindowsNotifyBridgeStatus,
  WindowsNotifyFilterMode,
} from '../lib/types'

interface WindowsNotifyBridgeSectionProps {
  platform?: string
  scopeBadge?: React.ReactNode
}

const SPARSE_REGISTER_CMD =
  'powershell -ExecutionPolicy Bypass -File .\\desktop\\scripts\\register-windows-sparse-package.ps1 -Action install'

function parseTagList(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(/[,，\n]/)) {
    const t = part.trim()
    if (!t) continue
    const key = t.toLowerCase()
    if (!seen.has(key)) {
      seen.add(key)
      out.push(t)
    }
  }
  return out
}

function joinTagList(list?: string[]): string {
  return list?.length ? list.join(', ') : ''
}

export function WindowsNotifyBridgeSection({
  platform,
  scopeBadge,
}: WindowsNotifyBridgeSectionProps) {
  const { t, i18n } = useTranslation()
  const [status, setStatus] = useState<WindowsNotifyBridgeStatus | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)

  // Editable text buffers synced from server config
  const [allowedText, setAllowedText] = useState('')
  const [blockedText, setBlockedText] = useState('')
  const [forwardText, setForwardText] = useState('')
  const [customKeywordsText, setCustomKeywordsText] = useState('')
  const [dedupeSec, setDedupeSec] = useState(30)

  const syncBuffers = useCallback((cfg: WindowsNotifyBridgeConfig) => {
    setAllowedText(joinTagList(cfg.allowed_apps))
    setBlockedText(joinTagList(cfg.blocked_apps))
    setForwardText(joinTagList(cfg.forward_to_hub_apps))
    setCustomKeywordsText(joinTagList(cfg.custom_redact_keywords))
    setDedupeSec(cfg.dedupe_window_seconds ?? 30)
  }, [])

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const data = await fetchWindowsNotifyStatus()
      if (data) {
        setStatus(data)
        syncBuffers(data.config)
      }
    } finally {
      setLoading(false)
    }
  }, [syncBuffers])

  useEffect(() => {
    if (platform === 'windows') {
      void load()
    } else {
      setLoading(false)
    }
  }, [platform, load])

  if (platform !== 'windows') {
    return null
  }

  const cfg: WindowsNotifyBridgeConfig = status?.config ?? {
    enabled: false,
    mode: 'whitelist',
    remove_from_action_center: true,
    redact_sensitive: true,
    dedupe_window_seconds: 30,
  }

  const persistConfig = async (patch: Partial<WindowsNotifyBridgeConfig>) => {
    if (saving) return
    setSaving(true)
    try {
      const next: WindowsNotifyBridgeConfig = {
        ...cfg,
        allowed_apps: parseTagList(allowedText),
        blocked_apps: parseTagList(blockedText),
        forward_to_hub_apps: parseTagList(forwardText),
        custom_redact_keywords: parseTagList(customKeywordsText),
        dedupe_window_seconds: Math.max(0, Math.min(600, Number(dedupeSec) || 0)),
        ...patch,
      }
      const updated = await updateWindowsNotifyConfig(next)
      setStatus(updated)
      syncBuffers(updated.config)
      emitToast(t('winNotifyBridge.savedToast'), 'positive')
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    } finally {
      setSaving(false)
    }
  }

  const handleRequestAccess = async () => {
    try {
      const res = await requestWindowsNotifyAccess()
      setStatus(res)
      if (res.error) {
        emitToast(res.error, 'negative')
      } else {
        emitToast(t(`winNotifyBridge.access.${res.access_status}`), 'info')
      }
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const handleOpenSettings = async () => {
    try {
      await openWindowsNotifySettings()
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const handleQuickAddApp = (appName: string, target: 'allowed' | 'blocked' | 'forward') => {
    const clean = appName.trim()
    if (!clean) return
    if (target === 'allowed') {
      const next = parseTagList(`${allowedText}, ${clean}`)
      setAllowedText(joinTagList(next))
      void persistConfig({ allowed_apps: next })
    } else if (target === 'blocked') {
      const next = parseTagList(`${blockedText}, ${clean}`)
      setBlockedText(joinTagList(next))
      void persistConfig({ blocked_apps: next })
    } else {
      const next = parseTagList(`${forwardText}, ${clean}`)
      setForwardText(joinTagList(next))
      void persistConfig({ forward_to_hub_apps: next })
    }
  }

  const handleSimulate = async (kind: 'normal' | 'otp') => {
    if (testing) return
    setTesting(true)
    try {
      const sampleApp =
        cfg.mode === 'whitelist' && cfg.allowed_apps && cfg.allowed_apps.length > 0
          ? cfg.allowed_apps[0]
          : 'Slack'
      const payload =
        kind === 'otp'
          ? {
              app_name: sampleApp,
              title: t('winNotifyBridge.simOtpTitle'),
              body: t('winNotifyBridge.simOtpBody'),
            }
          : {
              app_name: sampleApp,
              title: t('winNotifyBridge.simNormalTitle'),
              body: t('winNotifyBridge.simNormalBody'),
            }
      const res = await testWindowsNotifyCapture(payload)
      setStatus(res.status)
      if (!res.record.taken_over) {
        emitToast(
          t('winNotifyBridge.simSkippedToast', { reason: res.record.skip_reason || 'filtered' }),
          'info',
        )
      } else if (res.record.redacted) {
        emitToast(t('winNotifyBridge.simRedactedToast'), 'positive')
      } else {
        emitToast(t('winNotifyBridge.simTakenOverToast'), 'positive')
      }
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    } finally {
      setTesting(false)
    }
  }

  const accessStatus = status?.access_status ?? 'unspecified'
  const statusPillColor = status?.running
    ? { bg: 'var(--askify-positive-bg)', fg: 'var(--askify-positive)' }
    : accessStatus === 'denied' || accessStatus === 'unpackaged'
      ? { bg: 'var(--askify-warning-bg)', fg: 'var(--askify-warning)' }
      : { bg: 'var(--askify-raised)', fg: 'var(--askify-muted)' }

  return (
    <section
      id="sec-desktop-win-notify"
      className="scroll-mt-4 rounded-xl border p-4"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      {/* Header */}
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-sm font-semibold">
          <BellRing className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
          <span>{t('winNotifyBridge.title')}</span>
          {scopeBadge}
          <span
            className="rounded-full px-2 py-0.5 text-[11px] font-medium"
            style={{ background: statusPillColor.bg, color: statusPillColor.fg }}
          >
            {status?.running
              ? t('winNotifyBridge.runningBadge')
              : t(`winNotifyBridge.access.${accessStatus}`)}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void load()}
            disabled={loading}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85 disabled:opacity-50"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
            }}
          >
            <RefreshCw className={`h-3 w-3 ${loading ? 'animate-spin' : ''}`} />
            <span>{t('common.refresh')}</span>
          </button>

          <label className="flex cursor-pointer items-center gap-1.5 text-xs font-medium">
            <input
              type="checkbox"
              checked={cfg.enabled}
              disabled={saving}
              onChange={(e) => void persistConfig({ enabled: e.target.checked })}
              className="h-4 w-4 rounded accent-[var(--askify-accent)]"
            />
            <span>
              {cfg.enabled ? t('winNotifyBridge.enabled') : t('winNotifyBridge.disabled')}
            </span>
          </label>
        </div>
      </div>

      <p className="mb-3 text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
        {t('winNotifyBridge.desc')}
      </p>

      {/* Privacy guardrail banner */}
      <div
        className="mb-3 flex items-start gap-2 rounded-lg border px-3 py-2 text-xs"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
          color: 'var(--askify-text)',
        }}
      >
        <ShieldCheck
          className="mt-0.5 h-4 w-4 shrink-0"
          style={{ color: 'var(--askify-positive)' }}
        />
        <span className="leading-relaxed">{t('winNotifyBridge.privacyGuardrail')}</span>
      </div>

      {/* Prerequisite / Permission block */}
      {status && !status.packaged && (
        <div
          className="mb-3 rounded-lg border p-3 text-xs"
          style={{
            borderColor: 'var(--askify-warning)',
            background: 'var(--askify-warning-bg)',
            color: 'var(--askify-text)',
          }}
        >
          <div
            className="mb-1 flex items-center gap-1.5 font-semibold"
            style={{ color: 'var(--askify-warning)' }}
          >
            <ShieldAlert className="h-3.5 w-3.5 shrink-0" />
            <span>{t('winNotifyBridge.unpackagedTitle')}</span>
          </div>
          <p className="mb-2 leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
            {t('winNotifyBridge.unpackagedDesc')}
          </p>
          <div className="flex items-center gap-2">
            <code
              className="font-mono-tabular flex-1 truncate rounded px-2 py-1 text-[11px]"
              style={{ background: 'var(--askify-surface)' }}
            >
              {SPARSE_REGISTER_CMD}
            </code>
            <button
              type="button"
              onClick={() => void copyToClipboard(SPARSE_REGISTER_CMD, t('common.copied'))}
              className="inline-flex shrink-0 items-center gap-1 rounded border px-2 py-1 text-[11px] font-medium"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              <Copy className="h-3 w-3" />
              <span>{t('common.copy')}</span>
            </button>
          </div>
        </div>
      )}

      {status?.packaged && accessStatus !== 'allowed' && (
        <div
          className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border p-3 text-xs"
          style={{
            borderColor: 'var(--askify-accent)',
            background: 'var(--askify-accent-soft)',
          }}
        >
          <div>
            <div className="font-semibold" style={{ color: 'var(--askify-accent)' }}>
              {t('winNotifyBridge.permissionNeededTitle')}
            </div>
            <div className="text-[11px]" style={{ color: 'var(--askify-muted)' }}>
              {t('winNotifyBridge.permissionNeededDesc')}
            </div>
          </div>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={() => void handleRequestAccess()}
              className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-medium"
              style={{
                background: 'var(--askify-accent)',
                color: 'var(--askify-accent-fg)',
              }}
            >
              <CheckCircle2 className="h-3.5 w-3.5" />
              <span>{t('winNotifyBridge.requestAccessBtn')}</span>
            </button>
            <button
              type="button"
              onClick={() => void handleOpenSettings()}
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              <ExternalLink className="h-3.5 w-3.5" />
              <span>{t('winNotifyBridge.openWindowsSettingsBtn')}</span>
            </button>
          </div>
        </div>
      )}

      {/* Filter mode */}
      <div className="mb-3 grid grid-cols-1 gap-2 sm:grid-cols-2">
        {(['whitelist', 'blacklist'] as const).map((m: WindowsNotifyFilterMode) => {
          const active = cfg.mode === m
          return (
            <button
              key={m}
              type="button"
              disabled={saving}
              onClick={() => void persistConfig({ mode: m })}
              className="rounded-lg border p-2.5 text-left transition-colors"
              style={{
                borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
              }}
            >
              <div
                className="text-xs font-semibold"
                style={{ color: active ? 'var(--askify-accent)' : 'var(--askify-text)' }}
              >
                {t(`winNotifyBridge.modes.${m}.title`)}
              </div>
              <div className="mt-0.5 text-[11px]" style={{ color: 'var(--askify-muted)' }}>
                {t(`winNotifyBridge.modes.${m}.desc`)}
              </div>
            </button>
          )
        })}
      </div>

      {/* App Rules & Privacy Options */}
      <div className="space-y-2.5 text-xs">
        {cfg.mode === 'whitelist' ? (
          <label className="flex flex-col gap-1">
            <span style={{ color: 'var(--askify-muted)' }}>
              {t('winNotifyBridge.allowedAppsLabel')}
            </span>
            <input
              type="text"
              value={allowedText}
              onChange={(e) => setAllowedText(e.target.value)}
              placeholder={t('winNotifyBridge.allowedAppsPlaceholder')}
              className="h-8 rounded-md border px-2.5 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            />
          </label>
        ) : (
          <label className="flex flex-col gap-1">
            <span style={{ color: 'var(--askify-muted)' }}>
              {t('winNotifyBridge.blockedAppsLabel')}
            </span>
            <input
              type="text"
              value={blockedText}
              onChange={(e) => setBlockedText(e.target.value)}
              placeholder={t('winNotifyBridge.blockedAppsPlaceholder')}
              className="h-8 rounded-md border px-2.5 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            />
          </label>
        )}

        <label className="flex flex-col gap-1">
          <span style={{ color: 'var(--askify-muted)' }}>
            {t('winNotifyBridge.forwardAppsLabel')}
          </span>
          <input
            type="text"
            value={forwardText}
            onChange={(e) => setForwardText(e.target.value)}
            placeholder={t('winNotifyBridge.forwardAppsPlaceholder')}
            className="h-8 rounded-md border px-2.5 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          />
        </label>

        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <label className="flex flex-col gap-1">
            <span style={{ color: 'var(--askify-muted)' }}>
              {t('winNotifyBridge.customKeywordsLabel')}
            </span>
            <input
              type="text"
              value={customKeywordsText}
              onChange={(e) => setCustomKeywordsText(e.target.value)}
              placeholder={t('winNotifyBridge.customKeywordsPlaceholder')}
              className="h-8 rounded-md border px-2.5 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            />
          </label>

          <label className="flex flex-col gap-1">
            <span style={{ color: 'var(--askify-muted)' }}>
              {t('winNotifyBridge.dedupeSecondsLabel')}
            </span>
            <input
              type="number"
              min={0}
              max={600}
              value={dedupeSec}
              onChange={(e) => setDedupeSec(Number(e.target.value))}
              className="font-mono-tabular h-8 rounded-md border px-2.5 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            />
          </label>
        </div>

        <div className="flex flex-col gap-1.5 pt-1">
          <label className="flex cursor-pointer items-center gap-2">
            <input
              type="checkbox"
              checked={cfg.remove_from_action_center ?? true}
              onChange={(e) => void persistConfig({ remove_from_action_center: e.target.checked })}
              className="h-3.5 w-3.5 rounded accent-[var(--askify-accent)]"
            />
            <span>{t('winNotifyBridge.removeOriginalLabel')}</span>
          </label>
          <label className="flex cursor-pointer items-center gap-2">
            <input
              type="checkbox"
              checked={cfg.redact_sensitive ?? true}
              onChange={(e) => void persistConfig({ redact_sensitive: e.target.checked })}
              className="h-3.5 w-3.5 rounded accent-[var(--askify-accent)]"
            />
            <span>{t('winNotifyBridge.redactSensitiveLabel')}</span>
          </label>
        </div>

        {/* Save + Simulate test bar */}
        <div className="flex flex-wrap items-center justify-between gap-2 pt-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              disabled={testing}
              onClick={() => void handleSimulate('normal')}
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-opacity hover:opacity-85 disabled:opacity-40"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            >
              <FlaskConical className="h-3.5 w-3.5" />
              <span>{t('winNotifyBridge.simNormalBtn')}</span>
            </button>
            <button
              type="button"
              disabled={testing}
              onClick={() => void handleSimulate('otp')}
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-opacity hover:opacity-85 disabled:opacity-40"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            >
              <Lock className="h-3.5 w-3.5" />
              <span>{t('winNotifyBridge.simOtpBtn')}</span>
            </button>
          </div>

          <button
            type="button"
            disabled={saving}
            onClick={() => void persistConfig({})}
            className="h-7 rounded-md px-3 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-40"
            style={{
              background: 'var(--askify-accent)',
              color: 'var(--askify-accent-fg)',
            }}
          >
            {saving ? t('common.saving') : t('winNotifyBridge.saveRulesBtn')}
          </button>
        </div>
      </div>

      {/* Discovered apps chips */}
      {status && status.discovered_apps.length > 0 && (
        <div className="mt-4 border-t pt-3" style={{ borderColor: 'var(--askify-border)' }}>
          <div className="mb-1.5 text-xs font-medium" style={{ color: 'var(--askify-muted)' }}>
            {t('winNotifyBridge.discoveredAppsTitle')}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {status.discovered_apps.slice(0, 12).map((app) => (
              <div
                key={app.app_id || app.app_name}
                className="inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-[11px]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <span className="font-medium">{app.app_name}</span>
                <span className="font-mono-tabular opacity-60">({app.seen_count})</span>
                <button
                  type="button"
                  onClick={() =>
                    handleQuickAddApp(
                      app.app_name,
                      cfg.mode === 'whitelist' ? 'allowed' : 'blocked',
                    )
                  }
                  className="underline"
                  style={{ color: 'var(--askify-accent)' }}
                >
                  {cfg.mode === 'whitelist'
                    ? t('winNotifyBridge.quickAllow')
                    : t('winNotifyBridge.quickBlock')}
                </button>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Recent redacted capture log */}
      {status && status.recent.length > 0 && (
        <div className="mt-4 border-t pt-3" style={{ borderColor: 'var(--askify-border)' }}>
          <div className="mb-1.5 flex items-center justify-between text-xs">
            <span className="font-medium" style={{ color: 'var(--askify-muted)' }}>
              {t('winNotifyBridge.recentTitle')}
            </span>
            <span
              className="font-mono-tabular text-[11px]"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('winNotifyBridge.statsSummary', {
                taken: status.stats.taken_over_total,
                redacted: status.stats.redacted_total,
                forwarded: status.stats.forwarded_total,
              })}
            </span>
          </div>
          <div className="max-h-44 space-y-1.5 overflow-y-auto">
            {status.recent.slice(0, 10).map((rec) => (
              <div
                key={`${rec.id}-${rec.captured_at}-${rec.app_name}-${rec.title}`}
                className="flex items-start justify-between gap-2 rounded-md border px-2.5 py-1.5 text-[11px]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="font-semibold">{rec.app_name}</span>
                    <span className="truncate">{rec.title}</span>
                    {rec.redacted && (
                      <span
                        className="rounded px-1 py-0.2 text-[10px]"
                        style={{
                          background: 'var(--askify-warning-bg)',
                          color: 'var(--askify-warning)',
                        }}
                      >
                        {t('winNotifyBridge.tagRedacted')}
                      </span>
                    )}
                    {rec.forwarded && (
                      <span
                        className="rounded px-1 py-0.2 text-[10px]"
                        style={{
                          background: 'var(--askify-accent-soft)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        {t('winNotifyBridge.tagForwarded')}
                      </span>
                    )}
                    {!rec.taken_over && (
                      <span className="opacity-65">({rec.skip_reason || 'skipped'})</span>
                    )}
                  </div>
                  {rec.body && (
                    <div className="truncate opacity-75" style={{ color: 'var(--askify-muted)' }}>
                      {rec.body}
                    </div>
                  )}
                </div>
                <span
                  className="shrink-0 opacity-65"
                  style={{ color: 'var(--askify-muted)' }}
                  title={formatNoticeAbsoluteTime(rec.captured_at, i18n.language)}
                >
                  {formatNoticeRelativeTime(rec.captured_at, i18n.language)}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </section>
  )
}
