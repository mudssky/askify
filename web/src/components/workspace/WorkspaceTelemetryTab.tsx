import { Activity, AlertTriangle, X } from 'lucide-react'
import { type ReactNode, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import type { WorkspaceOverview, WorkspaceTelemetryEvent } from '../../lib/types'
import { PaginationBar } from '../PaginationBar'

export interface WorkspaceTelemetryTabProps {
  telemetry: WorkspaceOverview['telemetry'] | undefined
  days: number
  onDaysChange: (days: number) => void
  events: WorkspaceTelemetryEvent[]
  eventsTotal: number
  eventsLoading: boolean
  eventPage: number
  eventPageSize: number
  onEventPageChange: (page: number) => void
  onEventPageSizeChange: (pageSize: number) => void
  eventOnlyFail: boolean
  onEventOnlyFailChange: (next: boolean) => void
  eventActionFilter: string
  onEventActionFilterChange: (next: string) => void
  eventQuery: string
  onEventQueryChange: (next: string) => void
  renderWorkspaceOriginChip: (wsId?: string, wsName?: string) => ReactNode
}

export function WorkspaceTelemetryTab({
  telemetry: tel,
  days,
  onDaysChange,
  events,
  eventsTotal,
  eventsLoading,
  eventPage,
  eventPageSize,
  onEventPageChange,
  onEventPageSizeChange,
  eventOnlyFail,
  onEventOnlyFailChange,
  eventActionFilter,
  onEventActionFilterChange,
  eventQuery,
  onEventQueryChange,
  renderWorkspaceOriginChip,
}: WorkspaceTelemetryTabProps) {
  const { t } = useTranslation()
  const eventsScrollRef = useRef<HTMLDivElement>(null)

  const dailyTrend = tel?.daily_trend ?? []
  const byAction = tel?.by_action ?? []
  const byHost = tel?.by_host ?? []
  const byError = tel?.by_error ?? []
  const zeroHitDirs = tel?.zero_hit_dirs ?? []

  return (
    <div className="flex-1 overflow-y-auto px-5 py-4">
      <div className="mx-auto max-w-5xl space-y-5">
        {/* 时间窗切换 */}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs font-semibold">
            <Activity className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('workspaceView.telemetry.title')}</span>
          </div>
          <div
            className="inline-flex items-center rounded-md border p-0.5 text-[0.82rem]"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
            }}
          >
            {(
              [
                [7, t('workspaceView.telemetry.range7d')],
                [30, t('workspaceView.telemetry.range30d')],
                [90, t('workspaceView.telemetry.range90d')],
                [0, t('common.all')],
              ] as const
            ).map(([d, label]) => {
              const active = days === d
              return (
                <button
                  key={d}
                  type="button"
                  onClick={() => onDaysChange(d)}
                  className="rounded px-2 py-0.5 transition-colors"
                  style={{
                    background: active ? 'var(--askify-accent-soft)' : 'transparent',
                    color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    fontWeight: active ? 600 : 400,
                  }}
                >
                  {label}
                </button>
              )
            })}
          </div>
        </div>

        {/* 核心指标卡片 */}
        <div
          className="grid grid-cols-2 gap-px overflow-hidden rounded-lg border sm:grid-cols-5"
          style={{ background: 'var(--askify-border)', borderColor: 'var(--askify-border)' }}
        >
          {[
            [
              'total',
              t('workspaceView.telemetry.kpiTotalCalls'),
              `${tel?.total_events ?? 0}`,
              t('workspaceView.telemetry.kpiSuccessSub', { count: tel?.success_events ?? 0 }),
            ],
            [
              'rate',
              t('workspaceView.telemetry.kpiSuccessRate'),
              (tel?.total_events ?? 0) > 0 ? `${tel?.success_rate ?? 0}%` : '—',
              t('workspaceView.telemetry.kpiFailSub', { count: tel?.error_events ?? 0 }),
            ],
            [
              'duration',
              t('workspaceView.telemetry.kpiDuration'),
              `${tel?.avg_duration_ms ?? 0}ms`,
              `P95 ${tel?.p95_duration_ms ?? 0}ms`,
            ],
            [
              'truncated',
              t('workspaceView.telemetry.kpiTruncated'),
              `${tel?.truncated_count ?? 0}`,
              t('workspaceView.telemetry.kpiTruncatedSub'),
            ],
            [
              'zeroHit',
              t('workspaceView.telemetry.kpiZeroHit'),
              `${tel?.zero_hit_count ?? 0}`,
              t('workspaceView.telemetry.kpiZeroHitSub'),
            ],
          ].map(([id, label, val, sub]) => (
            <div key={id} className="p-3" style={{ background: 'var(--askify-raised)' }}>
              <div className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                {label}
              </div>
              <div className="font-mono-tabular mt-1 text-base font-semibold">{val}</div>
              <div
                className="font-mono-tabular text-[0.79rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                {sub}
              </div>
            </div>
          ))}
        </div>

        {/* 按日调用趋势 */}
        {dailyTrend.length > 0 && (
          <section
            className="rounded-xl border p-4"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            <div className="mb-3 flex items-center justify-between text-xs font-semibold">
              <span>{t('workspaceView.telemetry.dailyTrendTitle')}</span>
              <span
                className="font-mono-tabular font-normal"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('workspaceView.telemetry.activeDaysCount', { count: dailyTrend.length })}
              </span>
            </div>
            <div className="flex h-24 items-end gap-1.5 overflow-x-auto pb-1">
              {(() => {
                const maxVal = Math.max(1, ...dailyTrend.map((pt) => pt.total))
                return dailyTrend.map((pt) => {
                  const pct = Math.max(8, Math.round((pt.total / maxVal) * 100))
                  return (
                    <div
                      key={pt.date}
                      className="flex min-w-[28px] flex-1 flex-col items-center gap-1"
                      title={t('workspaceView.telemetry.dailyBarTitle', {
                        date: pt.date,
                        total: pt.total,
                        errors: pt.errors,
                      })}
                    >
                      <div className="flex h-16 w-full items-end justify-center">
                        <div
                          className="w-full max-w-[24px] rounded-t"
                          style={{
                            height: `${pct}%`,
                            background:
                              pt.errors > 0 ? 'var(--askify-warning)' : 'var(--askify-accent)',
                          }}
                        />
                      </div>
                      <span
                        className="font-mono-tabular text-[0.72rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {pt.date.slice(5)}
                      </span>
                    </div>
                  )
                })
              })()}
            </div>
          </section>
        )}

        {/* 命令动作分布 + 宿主 / 错误 / 零命中目录 */}
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <section
            className="rounded-xl border p-4"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            <div className="mb-2.5 text-xs font-semibold">
              {t('workspaceView.telemetry.byActionTitle')}
            </div>
            {byAction.length === 0 ? (
              <div className="py-6 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('workspaceView.telemetry.noEvents')}
              </div>
            ) : (
              <div className="space-y-1.5">
                {byAction.slice(0, 12).map((act) => (
                  <button
                    key={act.key}
                    type="button"
                    onClick={() =>
                      onEventActionFilterChange(eventActionFilter === act.key ? '' : act.key)
                    }
                    className="flex w-full items-center justify-between rounded-md border px-2.5 py-1.5 text-left text-xs transition-colors"
                    style={{
                      borderColor:
                        eventActionFilter === act.key
                          ? 'var(--askify-accent)'
                          : 'var(--askify-rule)',
                      background:
                        eventActionFilter === act.key
                          ? 'var(--askify-accent-soft)'
                          : 'var(--askify-raised)',
                    }}
                  >
                    <span className="font-mono-tabular font-medium">{act.key}</span>
                    <span
                      className="font-mono-tabular text-[0.79rem]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t('workspaceView.telemetry.actionStat', {
                        count: act.count,
                        avgMs: act.avg_ms,
                      })}
                      {act.errors > 0
                        ? t('workspaceView.telemetry.actionErrorsSuffix', {
                            errors: act.errors,
                          })
                        : ''}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </section>

          <section
            className="space-y-4 rounded-xl border p-4"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            <div>
              <div className="mb-2 text-xs font-semibold">
                {t('workspaceView.telemetry.byHostTitle')}
              </div>
              <div className="flex flex-wrap gap-1.5">
                {byHost.length === 0 ? (
                  <span className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                    {t('workspaceView.telemetry.noData')}
                  </span>
                ) : (
                  byHost.map((h) => (
                    <span
                      key={h.name}
                      className="font-mono-tabular rounded-md border px-2 py-1 text-[0.82rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      {h.name}: {h.count}
                      {h.errors
                        ? t('workspaceView.telemetry.hostErrorsSuffix', { errors: h.errors })
                        : ''}
                    </span>
                  ))
                )}
              </div>
            </div>

            {byError.length > 0 && (
              <div>
                <div className="mb-2 flex items-center gap-1 text-xs font-semibold">
                  <AlertTriangle
                    className="h-3.5 w-3.5"
                    style={{ color: 'var(--askify-negative)' }}
                  />
                  <span>{t('workspaceView.telemetry.topErrorsTitle')}</span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {byError.map((er) => (
                    <span
                      key={er.name}
                      className="font-mono-tabular rounded-md px-2 py-1 text-[0.82rem]"
                      style={{
                        background: 'var(--askify-negative-bg)',
                        color: 'var(--askify-negative)',
                      }}
                    >
                      {er.name} × {er.count}
                    </span>
                  ))}
                </div>
              </div>
            )}

            {zeroHitDirs.length > 0 && (
              <div>
                <div className="mb-2 text-xs font-semibold">
                  {t('workspaceView.telemetry.zeroHitDirsTitle')}
                </div>
                <div className="flex flex-wrap gap-1.5">
                  {zeroHitDirs.map((dir) => (
                    <span
                      key={dir.name}
                      className="font-mono-tabular rounded-md px-2 py-1 text-[0.82rem]"
                      style={{
                        background: 'var(--askify-warning-bg)',
                        color: 'var(--askify-warning)',
                      }}
                    >
                      {dir.name} × {dir.count}
                    </span>
                  ))}
                </div>
              </div>
            )}
          </section>
        </div>

        {/* 脱敏原始事件下钻表 */}
        <section
          className="rounded-xl border"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          <div
            className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
            style={{ borderColor: 'var(--askify-border)' }}
          >
            <div className="text-xs font-semibold">
              {t('workspaceView.telemetry.eventsTitle')}{' '}
              <span
                className="font-mono-tabular font-normal"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('workspaceView.telemetry.eventsCountSummary', {
                  shown: events.length,
                  total: eventsTotal,
                })}
              </span>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              {eventActionFilter && (
                <button
                  type="button"
                  onClick={() => onEventActionFilterChange('')}
                  className="font-mono-tabular inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[0.79rem]"
                  style={{
                    background: 'var(--askify-accent-soft)',
                    color: 'var(--askify-accent)',
                  }}
                >
                  <span>action: {eventActionFilter}</span>
                  <X className="h-3 w-3" />
                </button>
              )}
              <label className="flex cursor-pointer items-center gap-1.5 text-xs">
                <input
                  type="checkbox"
                  checked={eventOnlyFail}
                  onChange={(e) => onEventOnlyFailChange(e.target.checked)}
                />
                <span>{t('workspaceView.telemetry.onlyFailLabel')}</span>
              </label>
              <input
                type="search"
                value={eventQuery}
                onChange={(e) => onEventQueryChange(e.target.value)}
                placeholder={t('workspaceView.telemetry.searchEventsPlaceholder')}
                className="h-7 w-44 rounded-md border px-2 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              />
            </div>
          </div>

          <div ref={eventsScrollRef} className="max-h-96 overflow-y-auto">
            {eventsLoading ? (
              <div className="py-8 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('workspaceView.telemetry.loadingEvents')}
              </div>
            ) : events.length === 0 ? (
              <div className="py-8 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('workspaceView.telemetry.noMatchingEvents')}
              </div>
            ) : (
              events.map((ev) => (
                <div
                  key={`${ev.workspace_id ?? ''}:${ev.event_id || `${ev.ts}-${ev.action}`}`}
                  className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2 text-xs"
                  style={{ borderColor: 'var(--askify-rule)' }}
                >
                  <div className="flex min-w-0 flex-wrap items-center gap-2">
                    <span
                      className="h-2 w-2 shrink-0 rounded-full"
                      style={{
                        background: ev.ok ? 'var(--askify-positive)' : 'var(--askify-negative)',
                      }}
                    />
                    {renderWorkspaceOriginChip(ev.workspace_id, ev.workspace_name)}
                    <span className="font-mono-tabular font-medium">
                      {ev.subaction ? `${ev.action} ${ev.subaction}` : ev.action}
                    </span>
                    {ev.host && (
                      <span
                        className="font-mono-tabular text-[0.79rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        @{ev.host}
                      </span>
                    )}
                    {ev.task_id && (
                      <span
                        className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.75rem]"
                        style={{
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        {ev.task_id}
                      </span>
                    )}
                    {!ev.ok && (ev.error_code || ev.error_type) && (
                      <span
                        className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.75rem]"
                        style={{
                          background: 'var(--askify-negative-bg)',
                          color: 'var(--askify-negative)',
                        }}
                      >
                        {ev.error_code || ev.error_type}
                      </span>
                    )}
                  </div>
                  <div
                    className="font-mono-tabular flex items-center gap-3 text-[0.79rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    <span>{Math.round(ev.duration_ms)}ms</span>
                    <span>{ev.ts.replace('T', ' ').slice(0, 19)}</span>
                  </div>
                </div>
              ))
            )}
          </div>
          <PaginationBar
            page={eventPage}
            pageSize={eventPageSize}
            total={eventsTotal}
            currentCount={events.length}
            loading={eventsLoading}
            pageSizes={[24, 48, 100]}
            onPageChange={(nextPage) => {
              onEventPageChange(nextPage)
              eventsScrollRef.current?.scrollTo({ top: 0, behavior: 'smooth' })
            }}
            onPageSizeChange={onEventPageSizeChange}
          />
        </section>
      </div>
    </div>
  )
}
