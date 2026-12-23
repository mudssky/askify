import {
  Activity,
  AlertTriangle,
  Calendar,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Download,
  Filter,
  Laptop,
  RefreshCw,
  Search,
  Shield,
  ShieldAlert,
  ShieldCheck,
  Terminal,
  Users,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getIntlLocale } from '../i18n'
import {
  buildAuditExportUrl,
  fetchAuditLogs,
  fetchTelemetryEvents,
  fetchTelemetrySummary,
  updateTelemetryConfig,
} from '../lib/api'
import { copyToClipboard, emitToast } from '../lib/clipboard'
import type {
  AuditCategory,
  AuditLogEntry,
  ObservabilityScope,
  TelemetryConfig,
  TelemetryEventRecord,
  TelemetrySummary,
} from '../lib/types'

type SubTab = 'telemetry' | 'audit'
type TimePreset = '1d' | '7d' | '30d' | 'custom'

function formatDurationMs(ms?: number): string {
  if (!ms || ms <= 0) return '0ms'
  if (ms < 1000) return `${Math.round(ms)}ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(1)}s`
  const mins = Math.floor(ms / 60_000)
  const secs = Math.round((ms % 60_000) / 1000)
  return `${mins}m ${secs}s`
}

function formatDateTime(iso: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(getIntlLocale(), {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

function formatTodayYMD(offsetDays = 0): string {
  const d = new Date()
  d.setDate(d.getDate() + offsetDays)
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

function shortHash(raw?: string, len = 8): string {
  if (!raw) return ''
  return raw.length > len ? raw.slice(0, len) : raw
}

interface ObservabilityViewProps {
  onBackToSettings?: () => void
}

export function ObservabilityView({ onBackToSettings }: ObservabilityViewProps = {}) {
  const { t } = useTranslation()

  const [subTab, setSubTab] = useState<SubTab>('telemetry')
  const [timePreset, setTimePreset] = useState<TimePreset>('7d')
  const [customFrom, setCustomFrom] = useState<string>(() => formatTodayYMD(-7))
  const [customTo, setCustomTo] = useState<string>(() => formatTodayYMD(0))
  const [appliedCustom, setAppliedCustom] = useState<{ from: string; to: string } | null>(null)
  const [customOpen, setCustomOpen] = useState(false)

  // Shared metadata
  const [scope, setScope] = useState<ObservabilityScope>('local')
  const [canManage, setCanManage] = useState(false)
  const [config, setConfig] = useState<TelemetryConfig>({ enabled: true, retention_days: 90 })
  const [togglingConfig, setTogglingConfig] = useState(false)

  // Telemetry state
  const [summary, setSummary] = useState<TelemetrySummary | null>(null)
  const [events, setEvents] = useState<TelemetryEventRecord[]>([])
  const [eventsTotal, setEventsTotal] = useState(0)
  const [telPage, setTelPage] = useState(1)
  const [telAgent, setTelAgent] = useState('')
  const [telEntry, setTelEntry] = useState('')
  const [telDevice, setTelDevice] = useState('')
  const [telUser, setTelUser] = useState('')
  const [telErrorCode, setTelErrorCode] = useState('')
  const [telCommand, setTelCommand] = useState('')
  const [telFailOnly, setTelFailOnly] = useState(false)
  const [telLoading, setTelLoading] = useState(false)
  const [telError, setTelError] = useState<string | null>(null)
  const [selectedEvent, setSelectedEvent] = useState<TelemetryEventRecord | null>(null)

  // Audit state
  const [auditEntries, setAuditEntries] = useState<AuditLogEntry[]>([])
  const [auditTotal, setAuditTotal] = useState(0)
  const [auditCategoryCounts, setAuditCategoryCounts] = useState<Record<string, number>>({})
  const [auditPage, setAuditPage] = useState(1)
  const [auditCategory, setAuditCategory] = useState<string>('')
  const [auditActor, setAuditActor] = useState('')
  const [auditQuery, setAuditQuery] = useState('')
  const [auditLoading, setAuditLoading] = useState(false)
  const [auditError, setAuditError] = useState<string | null>(null)
  const [selectedAudit, setSelectedAudit] = useState<AuditLogEntry | null>(null)

  const pageSize = 25

  const timeParams = useMemo(() => {
    if (timePreset === 'custom' && appliedCustom?.from && appliedCustom?.to) {
      return { from: appliedCustom.from, to: appliedCustom.to }
    }
    const days = timePreset === '1d' ? 1 : timePreset === '30d' ? 30 : 7
    return { days }
  }, [timePreset, appliedCustom])

  const loadTelemetry = useCallback(async () => {
    setTelLoading(true)
    setTelError(null)
    try {
      const common = {
        ...timeParams,
        entry: telEntry || undefined,
        agent: telAgent || undefined,
        device_id: telDevice || undefined,
        user_id: telUser || undefined,
        error_code: telErrorCode || undefined,
        command: telCommand || undefined,
        fail_only: telFailOnly || undefined,
      }
      const [sumResp, listResp] = await Promise.all([
        fetchTelemetrySummary(common),
        fetchTelemetryEvents({ ...common, page: telPage, page_size: pageSize }),
      ])
      setScope(sumResp.scope)
      setCanManage(sumResp.can_manage)
      setConfig(sumResp.config)
      setSummary(sumResp.summary)
      setEvents(listResp.events ?? [])
      setEventsTotal(listResp.total ?? 0)
    } catch (err) {
      setTelError(err instanceof Error ? err.message : String(err))
    } finally {
      setTelLoading(false)
    }
  }, [
    timeParams,
    telEntry,
    telAgent,
    telDevice,
    telUser,
    telErrorCode,
    telCommand,
    telFailOnly,
    telPage,
  ])

  const loadAudit = useCallback(async () => {
    setAuditLoading(true)
    setAuditError(null)
    try {
      const resp = await fetchAuditLogs({
        ...timeParams,
        category: auditCategory || undefined,
        actor: auditActor.trim() || undefined,
        q: auditQuery.trim() || undefined,
        page: auditPage,
        page_size: pageSize,
      })
      setScope(resp.scope)
      setCanManage(resp.can_manage)
      setAuditEntries(resp.entries ?? [])
      setAuditTotal(resp.total ?? 0)
      setAuditCategoryCounts(resp.category_counts ?? {})
    } catch (err) {
      setAuditError(err instanceof Error ? err.message : String(err))
    } finally {
      setAuditLoading(false)
    }
  }, [timeParams, auditCategory, auditActor, auditQuery, auditPage])

  useEffect(() => {
    if (subTab === 'telemetry') {
      void loadTelemetry()
    } else {
      void loadAudit()
    }
  }, [subTab, loadTelemetry, loadAudit])

  const handlePresetClick = (preset: TimePreset) => {
    if (preset === 'custom') {
      setCustomOpen((prev) => !prev)
      return
    }
    setCustomOpen(false)
    setTimePreset(preset)
    setTelPage(1)
    setAuditPage(1)
  }

  const handleApplyCustomRange = () => {
    if (!customFrom || !customTo || customFrom > customTo) {
      emitToast(t('observability.time.invalidRange'), 'negative')
      return
    }
    setAppliedCustom({ from: customFrom, to: customTo })
    setTimePreset('custom')
    setCustomOpen(false)
    setTelPage(1)
    setAuditPage(1)
  }

  const handleToggleTelemetry = async () => {
    if (!canManage || config.env_disabled || togglingConfig) return
    setTogglingConfig(true)
    try {
      const next = !config.enabled
      const resp = await updateTelemetryConfig({ enabled: next })
      setConfig(resp.config)
      emitToast(
        next ? t('observability.privacy.enabledToast') : t('observability.privacy.disabledToast'),
        'positive',
      )
    } catch (err) {
      emitToast(err instanceof Error ? err.message : String(err), 'negative')
    } finally {
      setTogglingConfig(false)
    }
  }

  const handleRetentionChange = async (nextDays: number) => {
    if (!canManage || togglingConfig || nextDays === config.retention_days) return
    setTogglingConfig(true)
    try {
      const resp = await updateTelemetryConfig({ retention_days: nextDays })
      setConfig(resp.config)
      emitToast(
        resp.config.retention_days === 0
          ? t('observability.privacy.retentionNeverToast')
          : t('observability.privacy.retentionUpdatedToast', { days: resp.config.retention_days }),
        'positive',
      )
    } catch (err) {
      emitToast(err instanceof Error ? err.message : String(err), 'negative')
    } finally {
      setTogglingConfig(false)
    }
  }

  const retentionPresetDays = [0, 7, 30, 90, 180, 365]
  const retentionOptions = retentionPresetDays.includes(config.retention_days)
    ? retentionPresetDays
    : [...retentionPresetDays, config.retention_days].sort((a, b) => a - b)

  const resetTelemetryFilters = () => {
    setTelAgent('')
    setTelEntry('')
    setTelDevice('')
    setTelUser('')
    setTelErrorCode('')
    setTelCommand('')
    setTelFailOnly(false)
    setTelPage(1)
  }

  const hasTelemetryFilters = Boolean(
    telAgent || telEntry || telDevice || telUser || telErrorCode || telCommand || telFailOnly,
  )

  const scopeBadgeLabel =
    scope === 'global'
      ? t('observability.scope.global')
      : scope === 'self'
        ? t('observability.scope.self')
        : t('observability.scope.local')

  const dailyMax = useMemo(() => {
    if (!summary?.daily?.length) return 1
    return Math.max(1, ...summary.daily.map((d) => d.total))
  }, [summary])

  const topErrorMax = useMemo(() => {
    if (!summary?.top_errors?.length) return 1
    return Math.max(1, ...summary.top_errors.map((e) => e.count))
  }, [summary])

  const telTotalPages = Math.max(1, Math.ceil(eventsTotal / pageSize))
  const auditTotalPages = Math.max(1, Math.ceil(auditTotal / pageSize))

  const auditFilterParams = useMemo(
    () => ({
      ...timeParams,
      category: auditCategory || undefined,
      actor: auditActor.trim() || undefined,
      q: auditQuery.trim() || undefined,
    }),
    [timeParams, auditCategory, auditActor, auditQuery],
  )

  const auditCategories: { key: '' | AuditCategory; label: string }[] = [
    { key: '', label: t('observability.audit.catAll') },
    { key: 'auth', label: t('observability.audit.catAuth') },
    { key: 'share', label: t('observability.audit.catShare') },
    { key: 'security', label: t('observability.audit.catSecurity') },
    { key: 'destructive', label: t('observability.audit.catDestructive') },
    { key: 'system', label: t('observability.audit.catSystem') },
  ]

  const allCategoryTotal = useMemo(
    () => Object.values(auditCategoryCounts).reduce((acc, n) => acc + n, 0),
    [auditCategoryCounts],
  )

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-3.5 px-3 py-4 sm:px-5 lg:px-6">
        {/* Header + Sub-tabs + Time Range Selector */}
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              {onBackToSettings && (
                <button
                  type="button"
                  onClick={onBackToSettings}
                  className="inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-xs font-medium transition-colors hover:opacity-85"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                  <span>{t('observability.settingsCard.backToSettings')}</span>
                </button>
              )}
              <h1 className="text-lg font-semibold tracking-tight text-[var(--askify-text)]">
                {t('observability.title')}
              </h1>
              <span
                className="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-accent-soft)',
                  color: 'var(--askify-accent)',
                }}
              >
                <Shield className="h-3 w-3" />
                {scopeBadgeLabel}
              </span>
            </div>
            <p className="mt-0.5 text-xs text-[var(--askify-muted)]">
              {t('observability.subtitle')}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {/* Sub-tab segmented switch */}
            <div
              className="inline-flex rounded-lg border p-0.5"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
              }}
              role="tablist"
            >
              <button
                type="button"
                role="tab"
                aria-selected={subTab === 'telemetry'}
                onClick={() => setSubTab('telemetry')}
                className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
                style={{
                  background: subTab === 'telemetry' ? 'var(--askify-accent-soft)' : 'transparent',
                  color: subTab === 'telemetry' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                }}
              >
                <Activity className="h-3.5 w-3.5" />
                {t('observability.tabs.telemetry')}
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={subTab === 'audit'}
                onClick={() => setSubTab('audit')}
                className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
                style={{
                  background: subTab === 'audit' ? 'var(--askify-accent-soft)' : 'transparent',
                  color: subTab === 'audit' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                }}
              >
                <ShieldCheck className="h-3.5 w-3.5" />
                {t('observability.tabs.audit')}
              </button>
            </div>

            {/* Time Range Quick Presets + Custom Picker */}
            <div className="relative flex flex-wrap items-center gap-1">
              <div
                className="inline-flex rounded-lg border p-0.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                {(['1d', '7d', '30d'] as const).map((preset) => (
                  <button
                    key={preset}
                    type="button"
                    onClick={() => handlePresetClick(preset)}
                    className="rounded-md px-2 py-1 text-xs font-medium transition-colors"
                    style={{
                      background:
                        timePreset === preset ? 'var(--askify-accent-soft)' : 'transparent',
                      color: timePreset === preset ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    }}
                  >
                    {t(`observability.time.${preset}`)}
                  </button>
                ))}
                <button
                  type="button"
                  onClick={() => handlePresetClick('custom')}
                  className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors"
                  style={{
                    background:
                      timePreset === 'custom' || customOpen
                        ? 'var(--askify-accent-soft)'
                        : 'transparent',
                    color:
                      timePreset === 'custom' || customOpen
                        ? 'var(--askify-accent)'
                        : 'var(--askify-muted)',
                  }}
                >
                  <Calendar className="h-3 w-3" />
                  {timePreset === 'custom' && appliedCustom
                    ? `${appliedCustom.from.slice(5)} ~ ${appliedCustom.to.slice(5)}`
                    : t('observability.time.custom')}
                </button>
              </div>

              {customOpen && (
                <div
                  className="absolute right-0 top-full z-30 mt-1.5 flex w-[280px] flex-col gap-2 rounded-xl border p-3 shadow-lg"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div className="flex items-center justify-between text-xs font-medium text-[var(--askify-text)]">
                    <span>{t('observability.time.customTitle')}</span>
                    <button
                      type="button"
                      onClick={() => setCustomOpen(false)}
                      className="rounded p-0.5 text-[var(--askify-muted)] hover:text-[var(--askify-text)]"
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  </div>
                  <label className="flex flex-col gap-1 text-[11px] text-[var(--askify-muted)]">
                    <span>{t('observability.time.from')}</span>
                    <input
                      type="date"
                      value={customFrom}
                      onChange={(e) => setCustomFrom(e.target.value)}
                      className="rounded-md border px-2 py-1 text-xs text-[var(--askify-text)]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-ground)',
                      }}
                    />
                  </label>
                  <label className="flex flex-col gap-1 text-[11px] text-[var(--askify-muted)]">
                    <span>{t('observability.time.to')}</span>
                    <input
                      type="date"
                      value={customTo}
                      onChange={(e) => setCustomTo(e.target.value)}
                      className="rounded-md border px-2 py-1 text-xs text-[var(--askify-text)]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-ground)',
                      }}
                    />
                  </label>
                  <div className="flex justify-end gap-1.5 pt-1">
                    <button
                      type="button"
                      onClick={() => setCustomOpen(false)}
                      className="rounded-md border px-2.5 py-1 text-xs text-[var(--askify-muted)]"
                      style={{ borderColor: 'var(--askify-border)' }}
                    >
                      {t('common.cancel')}
                    </button>
                    <button
                      type="button"
                      onClick={handleApplyCustomRange}
                      className="rounded-md px-2.5 py-1 text-xs font-medium text-white"
                      style={{ background: 'var(--askify-accent)' }}
                    >
                      {t('observability.time.apply')}
                    </button>
                  </div>
                </div>
              )}

              <button
                type="button"
                onClick={() => (subTab === 'telemetry' ? void loadTelemetry() : void loadAudit())}
                disabled={telLoading || auditLoading}
                className="inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors hover:opacity-90 disabled:opacity-50"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
                title={t('observability.refresh')}
              >
                <RefreshCw
                  className={`h-3.5 w-3.5 ${telLoading || auditLoading ? 'animate-spin' : ''}`}
                />
                <span className="hidden sm:inline">{t('observability.refresh')}</span>
              </button>
            </div>
          </div>
        </div>

        {/* Privacy Redline & Telemetry Toggle Banner */}
        <div
          className="flex flex-wrap items-center justify-between gap-2.5 rounded-xl border px-3 py-2 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
          }}
        >
          <div className="flex min-w-0 items-center gap-2 text-[var(--askify-muted)]">
            <ShieldCheck className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-positive)' }} />
            <span className="leading-relaxed">
              {config.retention_days === 0
                ? t('observability.privacy.bannerNeverPrune')
                : t('observability.privacy.banner', { days: config.retention_days })}
            </span>
          </div>
          {subTab === 'telemetry' && (
            <div className="flex shrink-0 flex-wrap items-center gap-2">
              {canManage && (
                <label className="inline-flex items-center gap-1.5 text-[11px] text-[var(--askify-muted)]">
                  <span>{t('observability.privacy.retentionLabel')}</span>
                  <select
                    aria-label={t('observability.privacy.retentionLabel')}
                    value={config.retention_days}
                    disabled={togglingConfig}
                    onChange={(e) => void handleRetentionChange(Number(e.target.value))}
                    className="rounded-md border px-2 py-1 text-xs font-medium text-[var(--askify-text)] disabled:opacity-50"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-ground)',
                    }}
                  >
                    {retentionOptions.map((days) => (
                      <option key={days} value={days}>
                        {days === 0
                          ? t('observability.privacy.retentionNever')
                          : t('observability.privacy.retentionDays', { days })}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              {config.env_disabled ? (
                <span
                  className="rounded-md px-2 py-0.5 text-[11px] font-medium"
                  style={{
                    background: 'var(--askify-warn-bg)',
                    color: 'var(--askify-warn)',
                  }}
                >
                  {t('observability.privacy.envDisabled')}
                </span>
              ) : canManage ? (
                <button
                  type="button"
                  disabled={togglingConfig}
                  onClick={() => void handleToggleTelemetry()}
                  className="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors disabled:opacity-50"
                  style={{
                    borderColor: config.enabled ? 'var(--askify-positive)' : 'var(--askify-border)',
                    background: config.enabled
                      ? 'var(--askify-positive-bg)'
                      : 'var(--askify-ground)',
                    color: config.enabled ? 'var(--askify-positive)' : 'var(--askify-muted)',
                  }}
                >
                  <span>
                    {config.enabled
                      ? t('observability.privacy.toggleOn')
                      : t('observability.privacy.toggleOff')}
                  </span>
                </button>
              ) : (
                <span className="text-[11px] text-[var(--askify-muted)]">
                  {config.enabled
                    ? t('observability.privacy.statusOn')
                    : t('observability.privacy.statusOff')}
                </span>
              )}
            </div>
          )}
        </div>

        {/* TELEMETRY TAB */}
        {subTab === 'telemetry' && (
          <>
            {telError && (
              <div
                className="rounded-lg border px-3 py-2 text-xs"
                style={{
                  borderColor: 'var(--askify-danger)',
                  background: 'var(--askify-danger-bg)',
                  color: 'var(--askify-danger)',
                }}
              >
                {telError}
              </div>
            )}

            {/* 5 KPI Cards */}
            <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-5">
              <div
                className="rounded-xl border p-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div className="flex items-center justify-between text-[11px] text-[var(--askify-muted)]">
                  <span>{t('observability.kpi.totalCalls')}</span>
                  <Terminal className="h-3.5 w-3.5 opacity-70" />
                </div>
                <div className="mt-1.5 font-mono-tabular text-xl font-semibold text-[var(--askify-text)]">
                  {summary?.total_calls ?? 0}
                </div>
                <div className="mt-0.5 text-[11px] text-[var(--askify-muted)]">
                  {t('observability.kpi.avgLatency', {
                    ms: formatDurationMs(summary?.avg_duration_ms),
                  })}
                </div>
              </div>

              <div
                className="rounded-xl border p-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div className="flex items-center justify-between text-[11px] text-[var(--askify-muted)]">
                  <span>{t('observability.kpi.successRate')}</span>
                  <CheckCircle2
                    className="h-3.5 w-3.5"
                    style={{ color: 'var(--askify-positive)' }}
                  />
                </div>
                <div className="mt-1.5 font-mono-tabular text-xl font-semibold text-[var(--askify-text)]">
                  {(summary?.success_rate ?? 0).toFixed(1)}%
                </div>
                <div className="mt-0.5 text-[11px] text-[var(--askify-muted)]">
                  {t('observability.kpi.failedCount', { count: summary?.failed_calls ?? 0 })}
                </div>
              </div>

              <div
                className="rounded-xl border p-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div className="flex items-center justify-between text-[11px] text-[var(--askify-muted)]">
                  <span>{t('observability.kpi.humanWait')}</span>
                  <Clock className="h-3.5 w-3.5 opacity-70" />
                </div>
                <div className="mt-1.5 font-mono-tabular text-xl font-semibold text-[var(--askify-text)]">
                  {summary?.human_wait_samples ? formatDurationMs(summary.avg_human_wait_ms) : '-'}
                </div>
                <div className="mt-0.5 text-[11px] text-[var(--askify-muted)]">
                  {t('observability.kpi.samples', { count: summary?.human_wait_samples ?? 0 })}
                </div>
              </div>

              <div
                className="rounded-xl border p-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div className="flex items-center justify-between text-[11px] text-[var(--askify-muted)]">
                  <span>{t('observability.kpi.autoRelease')}</span>
                  <AlertTriangle className="h-3.5 w-3.5 opacity-70" />
                </div>
                <div className="mt-1.5 font-mono-tabular text-xl font-semibold text-[var(--askify-text)]">
                  {(summary?.auto_release_rate ?? 0).toFixed(1)}%
                </div>
                <div className="mt-0.5 text-[11px] text-[var(--askify-muted)]">
                  {t('observability.kpi.autoReleaseCount', {
                    count: summary?.auto_released_count ?? 0,
                  })}
                </div>
              </div>

              <div
                className="col-span-2 rounded-xl border p-3 sm:col-span-1"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div className="flex items-center justify-between text-[11px] text-[var(--askify-muted)]">
                  <span>{t('observability.kpi.devicesAndUsers')}</span>
                  <Laptop className="h-3.5 w-3.5 opacity-70" />
                </div>
                <div className="mt-1.5 font-mono-tabular text-xl font-semibold text-[var(--askify-text)]">
                  {summary?.unique_devices ?? 0}
                  {scope === 'global' && (
                    <span className="ml-1.5 text-sm font-normal text-[var(--askify-muted)]">
                      / {summary?.unique_users ?? 0}
                    </span>
                  )}
                </div>
                <div className="mt-0.5 text-[11px] text-[var(--askify-muted)]">
                  {scope === 'global'
                    ? t('observability.kpi.devicesUsersHint')
                    : t('observability.kpi.devicesOnlyHint')}
                </div>
              </div>
            </div>

            {/* Charts Row: Daily Trend + Top Errors */}
            <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
              <div
                className="flex flex-col gap-2.5 rounded-xl border p-3.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div className="flex items-center justify-between">
                  <h2 className="text-xs font-semibold text-[var(--askify-text)]">
                    {t('observability.charts.dailyTrend')}
                  </h2>
                  <div className="flex items-center gap-3 text-[11px] text-[var(--askify-muted)]">
                    <span className="inline-flex items-center gap-1">
                      <span
                        className="inline-block h-2 w-2 rounded-sm"
                        style={{ background: 'var(--askify-accent)' }}
                      />
                      {t('observability.status.ok')}
                    </span>
                    <span className="inline-flex items-center gap-1">
                      <span
                        className="inline-block h-2 w-2 rounded-sm"
                        style={{ background: 'var(--askify-danger)' }}
                      />
                      {t('observability.status.fail')}
                    </span>
                  </div>
                </div>
                {summary?.daily && summary.daily.length > 0 ? (
                  <div className="flex h-32 items-end gap-1 overflow-x-auto pt-2">
                    {summary.daily.map((pt) => {
                      const okH = Math.round((pt.success / dailyMax) * 100)
                      const failH = Math.round((pt.failed / dailyMax) * 100)
                      return (
                        <div
                          key={pt.date}
                          className="group flex min-w-[14px] flex-1 flex-col items-center gap-1"
                          title={`${pt.date}: ${pt.total} (${pt.success} ok, ${pt.failed} fail)`}
                        >
                          <div className="flex h-24 w-full max-w-[26px] flex-col justify-end overflow-hidden rounded-t bg-[var(--askify-ground)]">
                            {pt.failed > 0 && (
                              <div
                                style={{
                                  height: `${Math.max(4, failH)}%`,
                                  background: 'var(--askify-danger)',
                                }}
                              />
                            )}
                            {pt.success > 0 && (
                              <div
                                style={{
                                  height: `${Math.max(4, okH)}%`,
                                  background: 'var(--askify-accent)',
                                }}
                              />
                            )}
                          </div>
                          <span className="truncate text-[10px] text-[var(--askify-muted)]">
                            {pt.date.slice(5)}
                          </span>
                        </div>
                      )
                    })}
                  </div>
                ) : (
                  <div className="flex h-32 items-center justify-center text-xs text-[var(--askify-muted)]">
                    {t('observability.empty')}
                  </div>
                )}
              </div>

              <div
                className="flex flex-col gap-2.5 rounded-xl border p-3.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div className="flex items-center justify-between">
                  <h2 className="text-xs font-semibold text-[var(--askify-text)]">
                    {t('observability.charts.topErrors')}
                  </h2>
                  <span className="text-[11px] text-[var(--askify-muted)]">
                    {t('observability.charts.clickToFilter')}
                  </span>
                </div>
                {summary?.top_errors && summary.top_errors.length > 0 ? (
                  <div className="flex flex-col gap-2">
                    {summary.top_errors.slice(0, 6).map((errItem) => {
                      const pct = Math.max(6, Math.round((errItem.count / topErrorMax) * 100))
                      const active = telErrorCode === errItem.key
                      return (
                        <button
                          key={errItem.key}
                          type="button"
                          onClick={() => {
                            setTelErrorCode(active ? '' : errItem.key)
                            setTelFailOnly(!active)
                            setTelPage(1)
                          }}
                          className="flex flex-col gap-1 rounded-lg border px-2.5 py-1.5 text-left transition-colors"
                          style={{
                            borderColor: active ? 'var(--askify-danger)' : 'var(--askify-border)',
                            background: active ? 'var(--askify-danger-bg)' : 'var(--askify-ground)',
                          }}
                        >
                          <div className="flex items-center justify-between text-xs">
                            <span className="font-mono font-medium text-[var(--askify-text)]">
                              {errItem.key}
                            </span>
                            <span className="font-mono-tabular text-[11px] text-[var(--askify-danger)]">
                              {errItem.count}
                            </span>
                          </div>
                          <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--askify-surface)]">
                            <div
                              className="h-full rounded-full"
                              style={{
                                width: `${pct}%`,
                                background: 'var(--askify-danger)',
                              }}
                            />
                          </div>
                        </button>
                      )
                    })}
                  </div>
                ) : (
                  <div className="flex h-32 items-center justify-center text-xs text-[var(--askify-muted)]">
                    {t('observability.charts.noErrors')}
                  </div>
                )}
              </div>
            </div>

            {/* 3-Column Breakdown Row: Agent/Entry, Devices, Users or Commands */}
            <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
              <div
                className="flex flex-col gap-2 rounded-xl border p-3.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <h3 className="text-xs font-semibold text-[var(--askify-text)]">
                  {t('observability.breakdown.agentAndEntry')}
                </h3>
                <div className="flex flex-wrap gap-1.5">
                  {(summary?.by_entry ?? []).map((item) => {
                    const active = telEntry === item.key
                    return (
                      <button
                        key={`entry-${item.key}`}
                        type="button"
                        onClick={() => {
                          setTelEntry(active ? '' : item.key)
                          setTelPage(1)
                        }}
                        className="inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-medium"
                        style={{
                          borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                          background: active ? 'var(--askify-accent-soft)' : 'var(--askify-ground)',
                          color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                        }}
                      >
                        <span className="uppercase">{item.key}</span>
                        <span className="font-mono-tabular opacity-75">{item.count}</span>
                      </button>
                    )
                  })}
                </div>
                <div className="mt-1 flex flex-col gap-1">
                  {(summary?.by_agent ?? []).slice(0, 6).map((item) => {
                    const active = telAgent === item.key
                    return (
                      <button
                        key={`agent-${item.key}`}
                        type="button"
                        onClick={() => {
                          setTelAgent(active ? '' : item.key)
                          setTelPage(1)
                        }}
                        className="flex items-center justify-between rounded-md px-2 py-1 text-xs transition-colors hover:bg-[var(--askify-ground)]"
                        style={{
                          background: active ? 'var(--askify-accent-soft)' : undefined,
                          color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                        }}
                      >
                        <span className="font-medium">{item.key}</span>
                        <span className="font-mono-tabular text-[11px] text-[var(--askify-muted)]">
                          {item.count}
                          {item.failed > 0 ? ` (${item.failed}!)` : ''}
                        </span>
                      </button>
                    )
                  })}
                  {(!summary?.by_agent || summary.by_agent.length === 0) && (
                    <span className="text-xs text-[var(--askify-muted)]">
                      {t('observability.empty')}
                    </span>
                  )}
                </div>
              </div>

              <div
                className="flex flex-col gap-2 rounded-xl border p-3.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <h3 className="flex items-center gap-1.5 text-xs font-semibold text-[var(--askify-text)]">
                  <Laptop className="h-3.5 w-3.5 opacity-75" />
                  {t('observability.breakdown.devices')}
                </h3>
                <div className="flex flex-col gap-1">
                  {(summary?.by_device ?? []).slice(0, 6).map((dev) => {
                    const devKey = dev.device_id || dev.host || '-'
                    const active = Boolean(dev.device_id && telDevice === dev.device_id)
                    return (
                      <button
                        key={devKey}
                        type="button"
                        disabled={!dev.device_id}
                        onClick={() => {
                          if (!dev.device_id) return
                          setTelDevice(active ? '' : dev.device_id)
                          setTelPage(1)
                        }}
                        className="flex items-center justify-between gap-2 rounded-md px-2 py-1 text-left text-xs transition-colors hover:bg-[var(--askify-ground)] disabled:opacity-60"
                        style={{
                          background: active ? 'var(--askify-accent-soft)' : undefined,
                        }}
                      >
                        <div className="min-w-0">
                          <div className="truncate font-medium text-[var(--askify-text)]">
                            {dev.device_name || dev.host || dev.device_id}
                          </div>
                          <div className="truncate font-mono text-[10px] text-[var(--askify-muted)]">
                            {[dev.os, dev.arch, shortHash(dev.device_id, 12)]
                              .filter(Boolean)
                              .join(' · ')}
                          </div>
                        </div>
                        <span className="shrink-0 font-mono-tabular text-[11px] text-[var(--askify-muted)]">
                          {dev.count}
                        </span>
                      </button>
                    )
                  })}
                  {(!summary?.by_device || summary.by_device.length === 0) && (
                    <span className="text-xs text-[var(--askify-muted)]">
                      {t('observability.empty')}
                    </span>
                  )}
                </div>
              </div>

              <div
                className="flex flex-col gap-2 rounded-xl border p-3.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <h3 className="flex items-center gap-1.5 text-xs font-semibold text-[var(--askify-text)]">
                  {scope === 'global' ? (
                    <>
                      <Users className="h-3.5 w-3.5 opacity-75" />
                      {t('observability.breakdown.users')}
                    </>
                  ) : (
                    <>
                      <Terminal className="h-3.5 w-3.5 opacity-75" />
                      {t('observability.breakdown.commands')}
                    </>
                  )}
                </h3>
                <div className="flex flex-col gap-1">
                  {scope === 'global'
                    ? (summary?.by_user ?? []).slice(0, 6).map((u) => {
                        const active = Boolean(u.user_id && telUser === u.user_id)
                        return (
                          <button
                            key={u.user_id || u.username}
                            type="button"
                            onClick={() => {
                              setTelUser(active ? '' : u.user_id)
                              setTelPage(1)
                            }}
                            className="flex items-center justify-between rounded-md px-2 py-1 text-xs transition-colors hover:bg-[var(--askify-ground)]"
                            style={{
                              background: active ? 'var(--askify-accent-soft)' : undefined,
                            }}
                          >
                            <span className="truncate font-medium text-[var(--askify-text)]">
                              {u.username || u.user_id}
                            </span>
                            <span className="font-mono-tabular text-[11px] text-[var(--askify-muted)]">
                              {u.count}
                              {u.failed > 0 ? ` (${u.failed}!)` : ''}
                            </span>
                          </button>
                        )
                      })
                    : (summary?.by_command ?? []).slice(0, 6).map((cmd) => {
                        const active = telCommand === cmd.key
                        return (
                          <button
                            key={cmd.key}
                            type="button"
                            onClick={() => {
                              setTelCommand(active ? '' : cmd.key)
                              setTelPage(1)
                            }}
                            className="flex items-center justify-between rounded-md px-2 py-1 text-xs transition-colors hover:bg-[var(--askify-ground)]"
                            style={{
                              background: active ? 'var(--askify-accent-soft)' : undefined,
                            }}
                          >
                            <span className="truncate font-mono text-[var(--askify-text)]">
                              {cmd.key}
                            </span>
                            <span className="font-mono-tabular text-[11px] text-[var(--askify-muted)]">
                              {cmd.count} · {formatDurationMs(cmd.avg_ms)}
                            </span>
                          </button>
                        )
                      })}
                  {scope === 'global'
                    ? (!summary?.by_user || summary.by_user.length === 0) && (
                        <span className="text-xs text-[var(--askify-muted)]">
                          {t('observability.empty')}
                        </span>
                      )
                    : (!summary?.by_command || summary.by_command.length === 0) && (
                        <span className="text-xs text-[var(--askify-muted)]">
                          {t('observability.empty')}
                        </span>
                      )}
                </div>
              </div>
            </div>

            {/* Telemetry Filter Toolbar */}
            <div
              className="flex flex-wrap items-center gap-2 rounded-xl border px-3 py-2"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
              }}
            >
              <Filter className="h-3.5 w-3.5 text-[var(--askify-muted)]" />
              <select
                aria-label={t('observability.filters.entry')}
                value={telEntry}
                onChange={(e) => {
                  setTelEntry(e.target.value)
                  setTelPage(1)
                }}
                className="rounded-md border px-2 py-1 text-xs text-[var(--askify-text)]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-ground)',
                }}
              >
                <option value="">{t('observability.filters.allEntries')}</option>
                <option value="cli">CLI</option>
                <option value="mcp">MCP</option>
                <option value="http">HTTP</option>
                <option value="desktop">Desktop</option>
              </select>

              <select
                aria-label={t('observability.filters.agent')}
                value={telAgent}
                onChange={(e) => {
                  setTelAgent(e.target.value)
                  setTelPage(1)
                }}
                className="rounded-md border px-2 py-1 text-xs text-[var(--askify-text)]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-ground)',
                }}
              >
                <option value="">{t('observability.filters.allAgents')}</option>
                {(summary?.by_agent ?? []).map((a) => (
                  <option key={a.key} value={a.key}>
                    {a.key} ({a.count})
                  </option>
                ))}
              </select>

              {scope === 'global' && (summary?.by_user?.length ?? 0) > 0 && (
                <select
                  aria-label={t('observability.filters.user')}
                  value={telUser}
                  onChange={(e) => {
                    setTelUser(e.target.value)
                    setTelPage(1)
                  }}
                  className="rounded-md border px-2 py-1 text-xs text-[var(--askify-text)]"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-ground)',
                  }}
                >
                  <option value="">{t('observability.filters.allUsers')}</option>
                  {(summary?.by_user ?? []).map((u) => (
                    <option key={u.user_id} value={u.user_id}>
                      {u.username || u.user_id} ({u.count})
                    </option>
                  ))}
                </select>
              )}

              <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs text-[var(--askify-text)]">
                <input
                  type="checkbox"
                  checked={telFailOnly}
                  onChange={(e) => {
                    setTelFailOnly(e.target.checked)
                    setTelPage(1)
                  }}
                />
                <span>{t('observability.filters.failOnly')}</span>
              </label>

              {telErrorCode && (
                <button
                  type="button"
                  onClick={() => {
                    setTelErrorCode('')
                    setTelPage(1)
                  }}
                  className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-mono"
                  style={{
                    background: 'var(--askify-danger-bg)',
                    color: 'var(--askify-danger)',
                  }}
                >
                  {telErrorCode}
                  <X className="h-3 w-3" />
                </button>
              )}

              {telCommand && (
                <button
                  type="button"
                  onClick={() => {
                    setTelCommand('')
                    setTelPage(1)
                  }}
                  className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-mono"
                  style={{
                    background: 'var(--askify-accent-soft)',
                    color: 'var(--askify-accent)',
                  }}
                >
                  {telCommand}
                  <X className="h-3 w-3" />
                </button>
              )}

              {hasTelemetryFilters && (
                <button
                  type="button"
                  onClick={resetTelemetryFilters}
                  className="ml-auto text-xs text-[var(--askify-accent)] hover:underline"
                >
                  {t('observability.filters.reset')}
                </button>
              )}
            </div>

            {/* Telemetry Events Table */}
            <div
              className="overflow-hidden rounded-xl border"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
              }}
            >
              <div className="overflow-x-auto">
                <table className="w-full min-w-[700px] border-collapse text-left text-xs">
                  <thead>
                    <tr
                      className="border-b text-[11px] text-[var(--askify-muted)]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-ground)',
                      }}
                    >
                      <th className="px-3 py-2 font-medium">{t('observability.table.time')}</th>
                      <th className="px-3 py-2 font-medium">{t('observability.table.source')}</th>
                      <th className="px-3 py-2 font-medium">{t('observability.table.command')}</th>
                      <th className="px-3 py-2 font-medium">{t('observability.table.result')}</th>
                      <th className="px-3 py-2 font-medium">{t('observability.table.duration')}</th>
                      <th className="px-3 py-2 font-medium">
                        {t('observability.table.actorDevice')}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {events.map((ev) => (
                      <tr
                        key={ev.id}
                        onClick={() => setSelectedEvent(ev)}
                        className="cursor-pointer border-b transition-colors hover:bg-[var(--askify-ground)]"
                        style={{ borderColor: 'var(--askify-border)' }}
                      >
                        <td className="whitespace-nowrap px-3 py-2 font-mono-tabular text-[var(--askify-muted)]">
                          {formatDateTime(ev.created_at)}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2">
                          <span
                            className="mr-1.5 rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase"
                            style={{
                              background: 'var(--askify-accent-soft)',
                              color: 'var(--askify-accent)',
                            }}
                          >
                            {ev.entry}
                          </span>
                          <span className="font-medium text-[var(--askify-text)]">{ev.agent}</span>
                        </td>
                        <td className="px-3 py-2 font-mono text-[var(--askify-text)]">
                          {ev.command}
                          {ev.asset_kind && ev.asset_kind !== 'none' && (
                            <span className="ml-1.5 rounded bg-[var(--askify-ground)] px-1.5 py-0.5 text-[10px] text-[var(--askify-muted)]">
                              {ev.asset_kind}
                            </span>
                          )}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2">
                          {ev.ok ? (
                            <span
                              className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium"
                              style={{
                                background: 'var(--askify-positive-bg)',
                                color: 'var(--askify-positive)',
                              }}
                            >
                              {ev.auto_released
                                ? t('observability.status.autoReleased')
                                : t('observability.status.ok')}
                            </span>
                          ) : (
                            <span
                              className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-mono text-[11px]"
                              style={{
                                background: 'var(--askify-danger-bg)',
                                color: 'var(--askify-danger)',
                              }}
                            >
                              {ev.error_code || t('observability.status.fail')}
                            </span>
                          )}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 font-mono-tabular text-[var(--askify-muted)]">
                          {formatDurationMs(ev.duration_ms)}
                          {ev.human_wait_ms ? (
                            <span className="ml-1.5 text-[10px] opacity-80">
                              ({t('observability.table.waitShort')}{' '}
                              {formatDurationMs(ev.human_wait_ms)})
                            </span>
                          ) : null}
                        </td>
                        <td className="px-3 py-2 text-[var(--askify-muted)]">
                          <div className="flex flex-wrap items-center gap-1.5">
                            {ev.username && (
                              <span className="font-medium text-[var(--askify-text)]">
                                {ev.username}
                              </span>
                            )}
                            {ev.token_id && (
                              <span className="font-mono text-[10px]">{ev.token_id}</span>
                            )}
                            {(ev.device_name || ev.host || ev.device_id) && (
                              <span className="truncate font-mono text-[10px]">
                                {ev.device_name || ev.host || shortHash(ev.device_id, 12)}
                              </span>
                            )}
                          </div>
                        </td>
                      </tr>
                    ))}
                    {events.length === 0 && !telLoading && (
                      <tr>
                        <td
                          colSpan={6}
                          className="px-4 py-8 text-center text-xs text-[var(--askify-muted)]"
                        >
                          {t('observability.empty')}
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>

              {/* Pagination */}
              <div
                className="flex items-center justify-between border-t px-3 py-2 text-xs text-[var(--askify-muted)]"
                style={{ borderColor: 'var(--askify-border)' }}
              >
                <span>{t('observability.pagination.total', { count: eventsTotal })}</span>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={telPage <= 1}
                    onClick={() => setTelPage((p) => Math.max(1, p - 1))}
                    className="rounded border p-1 disabled:opacity-40"
                    style={{ borderColor: 'var(--askify-border)' }}
                  >
                    <ChevronLeft className="h-3.5 w-3.5" />
                  </button>
                  <span className="font-mono-tabular">
                    {telPage} / {telTotalPages}
                  </span>
                  <button
                    type="button"
                    disabled={telPage >= telTotalPages}
                    onClick={() => setTelPage((p) => Math.min(telTotalPages, p + 1))}
                    className="rounded border p-1 disabled:opacity-40"
                    style={{ borderColor: 'var(--askify-border)' }}
                  >
                    <ChevronRight className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            </div>
          </>
        )}

        {/* AUDIT LOGS TAB */}
        {subTab === 'audit' && (
          <>
            {auditError && (
              <div
                className="rounded-lg border px-3 py-2 text-xs"
                style={{
                  borderColor: 'var(--askify-danger)',
                  background: 'var(--askify-danger-bg)',
                  color: 'var(--askify-danger)',
                }}
              >
                {auditError}
              </div>
            )}

            {/* Category Chips */}
            <div className="flex flex-wrap items-center gap-1.5">
              {auditCategories.map((cat) => {
                const active = auditCategory === cat.key
                const count =
                  cat.key === '' ? allCategoryTotal : (auditCategoryCounts[cat.key] ?? 0)
                return (
                  <button
                    key={cat.key || 'all'}
                    type="button"
                    onClick={() => {
                      setAuditCategory(cat.key)
                      setAuditPage(1)
                    }}
                    className="inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium transition-colors"
                    style={{
                      borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                      background: active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                    }}
                  >
                    <span>{cat.label}</span>
                    <span className="font-mono-tabular text-[11px] opacity-75">{count}</span>
                  </button>
                )
              })}
            </div>

            {/* Search & Export Toolbar */}
            <div
              className="flex flex-wrap items-center gap-2 rounded-xl border px-3 py-2"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
              }}
            >
              <div className="relative min-w-[180px] flex-1">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--askify-muted)]" />
                <input
                  type="text"
                  value={auditQuery}
                  onChange={(e) => {
                    setAuditQuery(e.target.value)
                    setAuditPage(1)
                  }}
                  placeholder={t('observability.audit.searchPlaceholder')}
                  className="w-full rounded-md border py-1 pl-8 pr-2.5 text-xs text-[var(--askify-text)]"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-ground)',
                  }}
                />
              </div>

              {scope !== 'self' && (
                <input
                  type="text"
                  value={auditActor}
                  onChange={(e) => {
                    setAuditActor(e.target.value)
                    setAuditPage(1)
                  }}
                  placeholder={t('observability.audit.actorPlaceholder')}
                  className="w-36 rounded-md border px-2.5 py-1 text-xs text-[var(--askify-text)]"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-ground)',
                  }}
                />
              )}

              <div className="ml-auto flex items-center gap-1.5">
                <a
                  href={buildAuditExportUrl(auditFilterParams, 'jsonl')}
                  download
                  className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors hover:opacity-90"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-ground)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <Download className="h-3.5 w-3.5" />
                  JSONL
                </a>
                <a
                  href={buildAuditExportUrl(auditFilterParams, 'csv')}
                  download
                  className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors hover:opacity-90"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-ground)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <Download className="h-3.5 w-3.5" />
                  CSV
                </a>
              </div>
            </div>

            {/* Audit Table */}
            <div
              className="overflow-hidden rounded-xl border"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
              }}
            >
              <div className="overflow-x-auto">
                <table className="w-full min-w-[760px] border-collapse text-left text-xs">
                  <thead>
                    <tr
                      className="border-b text-[11px] text-[var(--askify-muted)]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-ground)',
                      }}
                    >
                      <th className="px-3 py-2 font-medium">{t('observability.table.time')}</th>
                      <th className="px-3 py-2 font-medium">
                        {t('observability.audit.colCategory')}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t('observability.audit.colAction')}
                      </th>
                      <th className="px-3 py-2 font-medium">{t('observability.table.result')}</th>
                      <th className="px-3 py-2 font-medium">{t('observability.audit.colActor')}</th>
                      <th className="px-3 py-2 font-medium">
                        {t('observability.audit.colDeviceFp')}
                      </th>
                      <th className="px-3 py-2 font-medium">
                        {t('observability.audit.colTarget')}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {auditEntries.map((entry) => (
                      <tr
                        key={entry.id}
                        onClick={() => setSelectedAudit(entry)}
                        className="cursor-pointer border-b transition-colors hover:bg-[var(--askify-ground)]"
                        style={{ borderColor: 'var(--askify-border)' }}
                      >
                        <td className="whitespace-nowrap px-3 py-2 font-mono-tabular text-[var(--askify-muted)]">
                          {formatDateTime(entry.created_at)}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2">
                          <span
                            className="rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase"
                            style={{
                              background:
                                entry.category === 'destructive'
                                  ? 'var(--askify-danger-bg)'
                                  : entry.category === 'security'
                                    ? 'var(--askify-warn-bg)'
                                    : 'var(--askify-accent-soft)',
                              color:
                                entry.category === 'destructive'
                                  ? 'var(--askify-danger)'
                                  : entry.category === 'security'
                                    ? 'var(--askify-warn)'
                                    : 'var(--askify-accent)',
                            }}
                          >
                            {entry.category}
                          </span>
                        </td>
                        <td className="px-3 py-2">
                          <div className="font-mono font-medium text-[var(--askify-text)]">
                            {entry.action}
                          </div>
                          {entry.summary && (
                            <div className="max-w-[260px] truncate text-[11px] text-[var(--askify-muted)]">
                              {entry.summary}
                            </div>
                          )}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2">
                          <span
                            className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium"
                            style={{
                              background:
                                entry.result === 'success'
                                  ? 'var(--askify-positive-bg)'
                                  : 'var(--askify-danger-bg)',
                              color:
                                entry.result === 'success'
                                  ? 'var(--askify-positive)'
                                  : 'var(--askify-danger)',
                            }}
                          >
                            {entry.result === 'success' ? (
                              <ShieldCheck className="h-3 w-3" />
                            ) : (
                              <ShieldAlert className="h-3 w-3" />
                            )}
                            {entry.result}
                          </span>
                        </td>
                        <td className="whitespace-nowrap px-3 py-2">
                          <div className="font-medium text-[var(--askify-text)]">
                            {entry.actor_username || entry.actor_user_id || '-'}
                          </div>
                          <div className="font-mono text-[10px] text-[var(--askify-muted)]">
                            {[entry.auth_source, entry.token_id].filter(Boolean).join(' · ')}
                          </div>
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 font-mono text-[10px] text-[var(--askify-muted)]">
                          {entry.device_id && <div>{shortHash(entry.device_id, 14)}</div>}
                          {entry.device_fp_hash && (
                            <div>fp:{shortHash(entry.device_fp_hash, 8)}</div>
                          )}
                          {entry.client_ip_hash && (
                            <div>ip:{shortHash(entry.client_ip_hash, 8)}</div>
                          )}
                        </td>
                        <td className="whitespace-nowrap px-3 py-2 font-mono text-[11px] text-[var(--askify-muted)]">
                          {[entry.target_type, entry.target_id].filter(Boolean).join(':') || '-'}
                        </td>
                      </tr>
                    ))}
                    {auditEntries.length === 0 && !auditLoading && (
                      <tr>
                        <td
                          colSpan={7}
                          className="px-4 py-8 text-center text-xs text-[var(--askify-muted)]"
                        >
                          {t('observability.audit.empty')}
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>

              <div
                className="flex items-center justify-between border-t px-3 py-2 text-xs text-[var(--askify-muted)]"
                style={{ borderColor: 'var(--askify-border)' }}
              >
                <span>{t('observability.pagination.total', { count: auditTotal })}</span>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={auditPage <= 1}
                    onClick={() => setAuditPage((p) => Math.max(1, p - 1))}
                    className="rounded border p-1 disabled:opacity-40"
                    style={{ borderColor: 'var(--askify-border)' }}
                  >
                    <ChevronLeft className="h-3.5 w-3.5" />
                  </button>
                  <span className="font-mono-tabular">
                    {auditPage} / {auditTotalPages}
                  </span>
                  <button
                    type="button"
                    disabled={auditPage >= auditTotalPages}
                    onClick={() => setAuditPage((p) => Math.min(auditTotalPages, p + 1))}
                    className="rounded border p-1 disabled:opacity-40"
                    style={{ borderColor: 'var(--askify-border)' }}
                  >
                    <ChevronRight className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            </div>
          </>
        )}
      </div>

      {/* Sanitized Detail Modal / Drawer */}
      {(selectedEvent || selectedAudit) && (
        <div className="fixed inset-0 z-50 flex items-center justify-end">
          <button
            type="button"
            aria-label={t('common.close')}
            className="fixed inset-0 bg-black/30 backdrop-blur-[1px]"
            onClick={() => {
              setSelectedEvent(null)
              setSelectedAudit(null)
            }}
          />
          <div
            role="dialog"
            aria-modal="true"
            className="relative z-10 flex h-full w-full max-w-lg flex-col border-l shadow-xl"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            <div
              className="flex items-center justify-between border-b px-4 py-3"
              style={{ borderColor: 'var(--askify-border)' }}
            >
              <div>
                <h3 className="text-sm font-semibold text-[var(--askify-text)]">
                  {selectedEvent
                    ? t('observability.drawer.telemetryTitle')
                    : t('observability.drawer.auditTitle')}
                </h3>
                <p className="font-mono text-[11px] text-[var(--askify-muted)]">
                  {selectedEvent ? selectedEvent.id : selectedAudit?.id}
                </p>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => {
                    const text = JSON.stringify(selectedEvent ?? selectedAudit, null, 2)
                    void copyToClipboard(text).then(() =>
                      emitToast(t('observability.drawer.copied'), 'positive'),
                    )
                  }}
                  className="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs text-[var(--askify-text)]"
                  style={{ borderColor: 'var(--askify-border)' }}
                >
                  <Copy className="h-3.5 w-3.5" />
                  {t('observability.drawer.copyJson')}
                </button>
                <button
                  type="button"
                  aria-label={t('common.close')}
                  title={t('common.close')}
                  onClick={() => {
                    setSelectedEvent(null)
                    setSelectedAudit(null)
                  }}
                  className="rounded-md p-1 text-[var(--askify-muted)] hover:text-[var(--askify-text)]"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
            </div>
            <div className="flex-1 overflow-y-auto p-4">
              <pre
                className="overflow-x-auto rounded-lg border p-3 font-mono text-[11px] leading-relaxed text-[var(--askify-text)]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-ground)',
                }}
              >
                {JSON.stringify(selectedEvent ?? selectedAudit, null, 2)}
              </pre>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
