import {
  BarChart3,
  Check,
  Copy,
  Download,
  ExternalLink,
  Monitor,
  QrCode,
  RefreshCw,
  RotateCcw,
  Search,
  Share2,
  Smartphone,
  Trash2,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { copyToClipboard } from '../lib/clipboard'
import { useShareListQuery } from '../lib/queries'
import {
  batchRevokeShareLinks,
  fetchShareAnalytics,
  renderQrCodeSvg,
  renewShareLink,
  revokeShareLink,
  type ShareLinkAnalytics,
  type ShareLinkRecord,
  type ShareTargetKind,
  type ShareVisitRecord,
} from '../lib/share'
import {
  getCachedShareDefaults,
  resolveShareLimitsForMode,
  YEAR_SECONDS,
} from '../lib/shareDefaults'
import { DrawerShell, ModalShell, useAnimatedValue } from './ui'

type TargetKindFilter = 'all' | ShareTargetKind
type StatusFilter = 'all' | 'active' | 'inactive' | 'expired' | 'locked' | 'revoked'

function resolveStatusKey(status?: string) {
  switch (status) {
    case 'revoked':
      return 'share.statusRevoked' as const
    case 'locked':
      return 'share.statusLocked' as const
    case 'expired':
      return 'share.statusExpired' as const
    case 'max_visits_reached':
      return 'share.statusExhausted' as const
    default:
      return 'share.statusActive' as const
  }
}

function resolveKindKey(kind: ShareTargetKind) {
  switch (kind) {
    case 'artifact':
      return 'share.kindArtifact' as const
    case 'compare':
      return 'share.kindCompare' as const
    case 'task':
      return 'share.kindTask' as const
    default:
      return 'share.kindAsk' as const
  }
}

function resolveModeKey(mode: ShareLinkRecord['mode']) {
  switch (mode) {
    case 'signoff':
      return 'share.modeSignoff' as const
    case 'view':
      return 'share.modeView' as const
    default:
      return 'share.modeVote' as const
  }
}

/**
 * 全站「分享管理与访问统计中心」独立页面组件：
 * - 零内部状态强耦合，既可挂入当前 `?tab=shares`，v0.5 TanStack Router 也可零重写挂入 `/shares`。
 */
export function ShareCenterView() {
  const { t } = useTranslation()
  const [actionError, setActionError] = useState('')
  const [toastMsg, setToastMsg] = useState('')

  const [kindFilter, setKindFilter] = useState<TargetKindFilter>('all')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const [query, setQuery] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [selectedIds, setSelectedIds] = useState<string[]>([])
  const [mutating, setMutating] = useState(false)

  const [qrLink, setQrLink] = useState<ShareLinkRecord | null>(null)
  const [analyticsTarget, setAnalyticsTarget] = useState<{
    share: ShareLinkRecord
    analytics: ShareLinkAnalytics
    visits: ShareVisitRecord[]
  } | null>(null)
  const { value: displayQrLink } = useAnimatedValue(qrLink)
  const { value: displayAnalytics } = useAnimatedValue(analyticsTarget)

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(query), 150)
    return () => window.clearTimeout(timer)
  }, [query])

  const shareQuery = useShareListQuery({
    target_kind: kindFilter,
    status: statusFilter,
    q: debouncedQuery,
  })
  const shares = shareQuery.data?.shares ?? []
  const overview = shareQuery.data?.overview ?? null
  const loading = shareQuery.isPending || shareQuery.isFetching
  const errorMsg =
    actionError ||
    (shareQuery.error instanceof Error
      ? shareQuery.error.message
      : shareQuery.error
        ? 'Load failed'
        : '')
  const setErrorMsg = setActionError

  const showToast = useCallback((msg: string) => {
    setToastMsg(msg)
    window.setTimeout(() => setToastMsg(''), 1800)
  }, [])

  const reload = useCallback(async () => {
    setActionError('')
    const res = await shareQuery.refetch()
    const list = res.data?.shares ?? []
    setSelectedIds((prev) => prev.filter((id) => list.some((s) => s.id === id && !s.revoked_at)))
  }, [shareQuery])

  const revocableShares = useMemo(() => shares.filter((s) => !s.revoked_at), [shares])
  const allRevocableSelected =
    revocableShares.length > 0 && revocableShares.every((s) => selectedIds.includes(s.id))

  const toggleSelect = (id: string) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]))
  }

  const toggleSelectAll = () => {
    if (allRevocableSelected) {
      setSelectedIds([])
    } else {
      setSelectedIds(revocableShares.map((s) => s.id))
    }
  }

  const handleCopy = async (url: string) => {
    const ok = await copyToClipboard(url)
    if (ok) {
      showToast(t('share.copiedToast'))
    }
  }

  const handleRenew = async (shareId: string, ttlSeconds = 86400) => {
    setMutating(true)
    try {
      await renewShareLink(shareId, { ttl_seconds: ttlSeconds, unlock: true })
      showToast(t('share.renewedToast'))
      await reload()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Renew failed')
    } finally {
      setMutating(false)
    }
  }

  const handleRevoke = async (shareId: string) => {
    setMutating(true)
    try {
      await revokeShareLink(shareId)
      showToast(t('share.revokedToast'))
      await reload()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Revoke failed')
    } finally {
      setMutating(false)
    }
  }

  const handleBatchRevoke = async () => {
    if (selectedIds.length === 0 || mutating) return
    setMutating(true)
    try {
      const res = await batchRevokeShareLinks(selectedIds)
      setSelectedIds([])
      showToast(t('share.batchRevokedToast', { count: res.revoked_count }))
      await reload()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Batch revoke failed')
    } finally {
      setMutating(false)
    }
  }

  const handleOpenAnalytics = async (shareId: string) => {
    try {
      const data = await fetchShareAnalytics(shareId)
      setAnalyticsTarget(data)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Load analytics failed')
    }
  }

  const qrSvg = useMemo(
    () => (displayQrLink ? renderQrCodeSvg(displayQrLink.share_url) : ''),
    [displayQrLink],
  )

  const handleDownloadQr = () => {
    if (!qrSvg || !qrLink) return
    const blob = new Blob([qrSvg], { type: 'image/svg+xml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `askify-share-${qrLink.short_code}.svg`
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden">
      <div className="flex-1 overflow-y-auto px-5 py-5">
        <div className="mx-auto max-w-6xl space-y-5">
          {/* 顶部标题与刷新 */}
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <div className="flex items-center gap-2 text-lg font-bold">
                <Share2 className="h-5 w-5" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('share.centerTitle')}</span>
              </div>
              <p className="mt-1 text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('share.centerSubtitle')}
              </p>
            </div>
            <div className="flex items-center gap-2">
              {toastMsg && (
                <span
                  className="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium"
                  style={{
                    background: 'var(--askify-positive-bg)',
                    color: 'var(--askify-positive)',
                  }}
                >
                  <Check className="h-3.5 w-3.5" />
                  {toastMsg}
                </span>
              )}
              <button
                type="button"
                onClick={() => void reload()}
                className="inline-flex h-8 items-center gap-1.5 rounded-lg border px-3 text-xs font-medium hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
                <span>{t('share.centerRefresh')}</span>
              </button>
            </div>
          </div>

          {/* 4 张总览统计卡 */}
          {overview && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <div
                className="rounded-xl border p-3.5"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('share.centerMetricActive')}
                </div>
                <div className="font-mono-tabular mt-1.5 text-2xl font-bold">
                  <span style={{ color: 'var(--askify-accent)' }}>{overview.active_links}</span>
                  <span
                    className="ml-1 text-sm font-normal"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    / {overview.total_links}
                  </span>
                </div>
              </div>

              <div
                className="rounded-xl border p-3.5"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('share.centerMetricPvUv')}
                </div>
                <div className="font-mono-tabular mt-1.5 text-2xl font-bold">
                  <span>{overview.total_pv}</span>
                  <span
                    className="ml-1.5 text-sm font-normal"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    / {overview.total_uv} UV
                  </span>
                </div>
              </div>

              <div
                className="rounded-xl border p-3.5"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('share.centerMetricVotes')}
                </div>
                <div className="font-mono-tabular mt-1.5 text-2xl font-bold">
                  {overview.total_votes}
                </div>
              </div>

              <div
                className="rounded-xl border p-3.5"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('share.centerMetricDevice')}
                </div>
                {overview.mobile_percent + overview.desktop_percent > 0 ? (
                  <div className="mt-2 space-y-1.5">
                    <div className="flex items-center justify-between text-xs font-medium">
                      <span className="inline-flex items-center gap-1">
                        <Smartphone className="h-3.5 w-3.5" />
                        {t('share.centerDeviceMobile', { pct: overview.mobile_percent })}
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <Monitor className="h-3.5 w-3.5" />
                        {t('share.centerDeviceDesktop', { pct: overview.desktop_percent })}
                      </span>
                    </div>
                    <div
                      className="flex h-2 overflow-hidden rounded-full"
                      style={{ background: 'var(--askify-raised)' }}
                    >
                      <div
                        style={{
                          width: `${overview.mobile_percent}%`,
                          background: 'var(--askify-accent)',
                        }}
                      />
                    </div>
                  </div>
                ) : (
                  <div className="mt-2 text-xs" style={{ color: 'var(--askify-muted)' }}>
                    {t('share.centerNoVisits')}
                  </div>
                )}
              </div>
            </div>
          )}

          {/* 客户端分布快览条 */}
          {overview?.client_distribution && overview.client_distribution.length > 0 && (
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <span className="font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('share.centerTopClientsHeading')}:
              </span>
              {overview.client_distribution.map((b) => (
                <span
                  key={b.label}
                  className="font-mono-tabular rounded-full border px-2.5 py-0.5 text-[0.74rem]"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {b.label} · {b.percent}% ({b.count})
                </span>
              ))}
            </div>
          )}

          {/* 筛选与批量操作工具栏 */}
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex flex-wrap items-center gap-1.5">
              {(
                [
                  ['all', 'share.kindAll'],
                  ['ask', 'share.kindAsk'],
                  ['artifact', 'share.kindArtifact'],
                  ['compare', 'share.kindCompare'],
                  ['task', 'share.kindTask'],
                ] as const
              ).map(([val, labelKey]) => {
                const active = kindFilter === val
                return (
                  <button
                    key={val}
                    type="button"
                    onClick={() => setKindFilter(val)}
                    className="h-7 rounded-full border px-3 text-xs font-medium transition-colors"
                    style={{
                      borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                      background: active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    }}
                  >
                    {t(labelKey)}
                  </button>
                )
              })}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <select
                value={statusFilter}
                onChange={(e) => setStatusFilter(e.target.value as StatusFilter)}
                className="h-8 rounded-lg border px-2.5 text-xs"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                <option value="all">{t('share.centerStatusAll')}</option>
                <option value="active">{t('share.centerStatusActive')}</option>
                <option value="inactive">{t('share.centerStatusInactive')}</option>
                <option value="expired">{t('share.statusExpired')}</option>
                <option value="locked">{t('share.statusLocked')}</option>
                <option value="revoked">{t('share.statusRevoked')}</option>
              </select>

              <div className="relative">
                <Search
                  className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5"
                  style={{ color: 'var(--askify-muted)' }}
                />
                <input
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t('share.centerSearchPlaceholder')}
                  className="h-8 w-52 rounded-lg border pl-8 pr-3 text-xs outline-none"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                />
              </div>

              {selectedIds.length > 0 && (
                <button
                  type="button"
                  disabled={mutating}
                  onClick={() => void handleBatchRevoke()}
                  className="inline-flex h-8 items-center gap-1 rounded-lg border px-3 text-xs font-semibold hover:opacity-85 disabled:opacity-50"
                  style={{
                    borderColor: 'var(--askify-negative)',
                    background: 'var(--askify-negative-bg)',
                    color: 'var(--askify-negative)',
                  }}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  <span>{t('share.batchRevokeBtn', { count: selectedIds.length })}</span>
                </button>
              )}
            </div>
          </div>

          {errorMsg && (
            <div
              className="rounded-xl border px-3.5 py-2.5 text-xs"
              style={{
                borderColor: 'var(--askify-negative)',
                background: 'var(--askify-negative-bg)',
                color: 'var(--askify-negative)',
              }}
            >
              {errorMsg}
            </div>
          )}

          {/* 链接清单表格 */}
          <div
            className="overflow-hidden rounded-xl border"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            {shares.length === 0 ? (
              <div
                className="px-6 py-12 text-center text-xs"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('share.centerEmpty')}
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full border-collapse text-left text-xs">
                  <thead>
                    <tr
                      className="border-b text-[0.72rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-muted)',
                      }}
                    >
                      <th className="w-9 px-3 py-2.5">
                        <input
                          type="checkbox"
                          aria-label={t('share.centerSelectAll')}
                          checked={allRevocableSelected}
                          onChange={toggleSelectAll}
                        />
                      </th>
                      <th className="px-3 py-2.5 font-semibold">{t('share.centerColTarget')}</th>
                      <th className="px-3 py-2.5 font-semibold">{t('share.centerColMode')}</th>
                      <th className="px-3 py-2.5 font-semibold">{t('share.centerColTraffic')}</th>
                      <th className="px-3 py-2.5 font-semibold">{t('share.centerColDevices')}</th>
                      <th className="px-3 py-2.5 font-semibold">{t('share.centerColExpiry')}</th>
                      <th className="px-3 py-2.5 text-right font-semibold">
                        {t('share.centerColActions')}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {shares.map((link) => {
                      const isActive = (link.status ?? 'active') === 'active'
                      const ana = link.analytics
                      const topClient = ana?.top_clients?.[0]
                      return (
                        <tr
                          key={link.id}
                          className="border-b last:border-b-0"
                          style={{ borderColor: 'var(--askify-rule)' }}
                        >
                          <td className="px-3 py-3">
                            <input
                              type="checkbox"
                              disabled={Boolean(link.revoked_at)}
                              checked={selectedIds.includes(link.id)}
                              onChange={() => toggleSelect(link.id)}
                            />
                          </td>
                          <td className="max-w-[260px] px-3 py-3">
                            <div className="flex items-center gap-1.5">
                              <span
                                className="shrink-0 rounded px-1.5 py-0.5 text-[0.68rem] font-semibold"
                                style={{
                                  background: 'var(--askify-accent-soft)',
                                  color: 'var(--askify-accent)',
                                }}
                              >
                                {t(resolveKindKey(link.target_kind))}
                              </span>
                              <span className="truncate font-semibold">
                                {link.target_title || link.target_id}
                              </span>
                            </div>
                            <div
                              className="font-mono-tabular mt-0.5 truncate text-[0.7rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              /s/{link.short_code}
                              {link.has_passcode ? ' · 🔒' : ''}
                            </div>
                          </td>
                          <td className="whitespace-nowrap px-3 py-3">
                            <div className="flex flex-wrap items-center gap-1">
                              <span
                                className="rounded border px-1.5 py-0.5 text-[0.7rem]"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-raised)',
                                }}
                              >
                                {t(resolveModeKey(link.mode))}
                              </span>
                              <span
                                className="rounded-full px-2 py-0.5 text-[0.7rem] font-semibold"
                                style={{
                                  background: isActive
                                    ? 'var(--askify-positive-bg)'
                                    : 'var(--askify-raised)',
                                  color: isActive
                                    ? 'var(--askify-positive)'
                                    : 'var(--askify-muted)',
                                }}
                              >
                                {t(resolveStatusKey(link.status))}
                              </span>
                            </div>
                          </td>
                          <td className="font-mono-tabular whitespace-nowrap px-3 py-3">
                            <div>
                              {t('share.centerPvUvInline', {
                                pv: ana?.pv ?? link.visit_count,
                                uv: ana?.uv ?? 0,
                              })}
                            </div>
                            {link.mode !== 'view' && (
                              <div
                                className="mt-0.5 text-[0.7rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('share.centerConvInline', {
                                  rate: ana?.conversion_rate ?? 0,
                                  votes: ana?.vote_count ?? 0,
                                })}
                              </div>
                            )}
                          </td>
                          <td className="whitespace-nowrap px-3 py-3">
                            {topClient ? (
                              <span
                                className="rounded-full border px-2 py-0.5 text-[0.7rem]"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-raised)',
                                }}
                              >
                                {topClient.label} ({topClient.percent}%)
                              </span>
                            ) : (
                              <span style={{ color: 'var(--askify-muted)' }}>—</span>
                            )}
                          </td>
                          <td
                            className="font-mono-tabular whitespace-nowrap px-3 py-3 text-[0.72rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            <div>
                              {link.expires_at
                                ? new Date(link.expires_at).toLocaleDateString()
                                : t('share.ttlForever')}
                            </div>
                            {link.max_visits > 0 && (
                              <div>
                                {link.visit_count} / {link.max_visits}
                              </div>
                            )}
                          </td>
                          <td className="whitespace-nowrap px-3 py-3 text-right">
                            <div className="inline-flex items-center gap-1">
                              <button
                                type="button"
                                title={t('share.copyLinkBtn')}
                                onClick={() => void handleCopy(link.share_url)}
                                className="inline-flex h-7 items-center gap-1 rounded border px-2 hover:opacity-85"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-raised)',
                                }}
                              >
                                <Copy className="h-3 w-3" />
                              </button>
                              <button
                                type="button"
                                title={t('share.qrBtn')}
                                onClick={() => setQrLink(link)}
                                className="inline-flex h-7 items-center gap-1 rounded border px-2 hover:opacity-85"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-raised)',
                                }}
                              >
                                <QrCode className="h-3 w-3" />
                              </button>
                              <button
                                type="button"
                                title={t('share.analyticsBtn')}
                                onClick={() => void handleOpenAnalytics(link.id)}
                                className="inline-flex h-7 items-center gap-1 rounded border px-2 hover:opacity-85"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-raised)',
                                }}
                              >
                                <BarChart3 className="h-3 w-3" />
                              </button>
                              {!link.revoked_at && (
                                <button
                                  type="button"
                                  disabled={mutating}
                                  title={t('share.renewBtn')}
                                  onClick={() => {
                                    const limits = resolveShareLimitsForMode(
                                      link.mode,
                                      getCachedShareDefaults(),
                                    )
                                    void handleRenew(link.id, limits.ttlSeconds)
                                  }}
                                  className="inline-flex h-7 items-center gap-1 rounded border px-2 hover:opacity-85 disabled:opacity-50"
                                  style={{
                                    borderColor: 'var(--askify-border)',
                                    background: 'var(--askify-raised)',
                                  }}
                                >
                                  <RotateCcw className="h-3 w-3" />
                                </button>
                              )}
                              {!link.revoked_at && (
                                <button
                                  type="button"
                                  disabled={mutating}
                                  title={t('share.revokeBtn')}
                                  onClick={() => void handleRevoke(link.id)}
                                  className="inline-flex h-7 items-center gap-1 rounded border px-2 hover:opacity-85 disabled:opacity-50"
                                  style={{
                                    borderColor: 'var(--askify-negative)',
                                    color: 'var(--askify-negative)',
                                  }}
                                >
                                  <Trash2 className="h-3 w-3" />
                                </button>
                              )}
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </div>
      </div>

      {/* 本地二维码预览弹窗 */}
      <ModalShell
        open={Boolean(qrLink && qrSvg)}
        onClose={() => setQrLink(null)}
        ariaLabel={
          displayQrLink?.target_title || displayQrLink?.target_id || t('share.copyLinkBtn')
        }
        backdropStyle={{ background: 'rgba(10, 12, 16, 0.56)' }}
        panelClassName="w-full max-w-sm space-y-3 rounded-2xl border p-5 shadow-2xl"
        panelStyle={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        {displayQrLink && qrSvg && (
          <>
            <div className="flex items-center justify-between gap-2">
              <div className="truncate text-sm font-semibold">
                {displayQrLink.target_title || displayQrLink.target_id}
              </div>
              <button
                type="button"
                onClick={() => setQrLink(null)}
                className="inline-flex h-7 w-7 items-center justify-center rounded border"
                style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div
              className="mx-auto h-44 w-44 overflow-hidden rounded-xl border bg-white p-2"
              style={{ borderColor: 'var(--askify-border)' }}
              // biome-ignore lint/security/noDangerouslySetInnerHtml: local deterministic uqr SVG path
              dangerouslySetInnerHTML={{ __html: qrSvg }}
            />
            <div
              className="font-mono-tabular truncate rounded-lg border px-2.5 py-1.5 text-center text-[0.72rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              {displayQrLink.share_url}
            </div>
            <div className="flex items-center justify-between gap-2">
              <button
                type="button"
                onClick={() => void handleCopy(displayQrLink.share_url)}
                className="inline-flex h-8 flex-1 items-center justify-center gap-1 rounded-lg px-3 text-xs font-semibold"
                style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
              >
                <Copy className="h-3.5 w-3.5" />
                <span>{t('share.copyLinkBtn')}</span>
              </button>
              <button
                type="button"
                onClick={handleDownloadQr}
                className="inline-flex h-8 items-center gap-1 rounded-lg border px-3 text-xs font-medium"
                style={{ borderColor: 'var(--askify-control)', background: 'var(--askify-raised)' }}
              >
                <Download className="h-3.5 w-3.5" />
                <span>SVG</span>
              </button>
            </div>
          </>
        )}
      </ModalShell>

      {/* 单链接访问统计详情抽屉 */}
      <DrawerShell
        open={Boolean(analyticsTarget)}
        onClose={() => setAnalyticsTarget(null)}
        side="right"
        ariaLabel={t('share.centerAnalyticsDrawerTitle')}
        backdropStyle={{ background: 'rgba(10, 12, 16, 0.45)' }}
        panelClassName="w-full max-w-md border-l shadow-2xl"
        panelStyle={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        {displayAnalytics && (
          <>
            <div
              className="flex items-center justify-between gap-2 border-b px-4 py-3"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div className="min-w-0">
                <div className="text-sm font-semibold">{t('share.centerAnalyticsDrawerTitle')}</div>
                <div className="truncate text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {displayAnalytics.share.target_title || displayAnalytics.share.target_id}
                </div>
              </div>
              <button
                type="button"
                onClick={() => setAnalyticsTarget(null)}
                className="inline-flex h-7 w-7 items-center justify-center rounded border"
                style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="flex-1 space-y-4 overflow-y-auto p-4 text-xs">
              <div className="grid grid-cols-3 gap-2">
                <div
                  className="rounded-lg border p-2.5"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  <div style={{ color: 'var(--askify-muted)' }}>PV</div>
                  <div className="font-mono-tabular mt-1 text-lg font-bold">
                    {displayAnalytics.analytics.pv}
                  </div>
                </div>
                <div
                  className="rounded-lg border p-2.5"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  <div style={{ color: 'var(--askify-muted)' }}>UV</div>
                  <div className="font-mono-tabular mt-1 text-lg font-bold">
                    {displayAnalytics.analytics.uv}
                  </div>
                </div>
                <div
                  className="rounded-lg border p-2.5"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  <div style={{ color: 'var(--askify-muted)' }}>{t('share.centerMetricVotes')}</div>
                  <div className="font-mono-tabular mt-1 text-lg font-bold">
                    {displayAnalytics.analytics.vote_count}
                  </div>
                </div>
              </div>

              {!displayAnalytics.share.revoked_at && (
                <div className="flex flex-wrap gap-2">
                  <button
                    type="button"
                    onClick={() => void handleRenew(displayAnalytics.share.id, 86400)}
                    className="rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    {t('share.renewBtn')}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleRenew(displayAnalytics.share.id, 7 * 86400)}
                    className="rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    {t('share.renew7dBtn')}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleRenew(displayAnalytics.share.id, YEAR_SECONDS)}
                    className="rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    {t('share.renew1yBtn')}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleRenew(displayAnalytics.share.id, 0)}
                    className="rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    {t('share.renewForeverBtn')}
                  </button>
                  <a
                    href={displayAnalytics.share.share_url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-accent)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    <ExternalLink className="h-3 w-3" />
                    <span>{t('share.publicOpenPreview')}</span>
                  </a>
                </div>
              )}

              {(displayAnalytics.analytics.top_clients ?? []).length > 0 && (
                <div className="space-y-1.5">
                  <div className="font-semibold" style={{ color: 'var(--askify-muted)' }}>
                    {t('share.centerTopClientsHeading')}
                  </div>
                  {(displayAnalytics.analytics.top_clients ?? []).map((b) => (
                    <div key={b.label} className="space-y-1">
                      <div className="flex justify-between">
                        <span>{b.label}</span>
                        <span className="font-mono-tabular">
                          {b.percent}% ({b.count})
                        </span>
                      </div>
                      <div
                        className="h-1.5 overflow-hidden rounded-full"
                        style={{ background: 'var(--askify-raised)' }}
                      >
                        <div
                          className="h-full"
                          style={{
                            width: `${b.percent}%`,
                            background: 'var(--askify-accent)',
                          }}
                        />
                      </div>
                    </div>
                  ))}
                </div>
              )}

              <div className="space-y-1.5">
                <div className="font-semibold" style={{ color: 'var(--askify-muted)' }}>
                  {t('share.centerRecentVisitsHeading')}
                </div>
                {displayAnalytics.visits.length === 0 ? (
                  <div style={{ color: 'var(--askify-muted)' }}>{t('share.centerNoVisits')}</div>
                ) : (
                  <div className="space-y-1.5">
                    {displayAnalytics.visits.map((v) => (
                      <div
                        key={v.id}
                        className="flex items-center justify-between gap-2 rounded-lg border px-2.5 py-1.5"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                        }}
                      >
                        <div className="flex items-center gap-1.5">
                          {v.device_class === 'mobile' ? (
                            <Smartphone
                              className="h-3.5 w-3.5"
                              style={{ color: 'var(--askify-accent)' }}
                            />
                          ) : (
                            <Monitor
                              className="h-3.5 w-3.5"
                              style={{ color: 'var(--askify-muted)' }}
                            />
                          )}
                          <span>{v.ua_summary || 'Unknown'}</span>
                          <span
                            className="font-mono-tabular text-[0.68rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            #{v.visitor_fp_hash.slice(0, 4)}
                          </span>
                        </div>
                        <span
                          className="font-mono-tabular text-[0.68rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {new Date(v.visited_at).toLocaleString()}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          </>
        )}
      </DrawerShell>
    </div>
  )
}
