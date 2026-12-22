import { CheckCircle2, FolderGit2, Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { WorkspaceOverview, WorkspaceSpecDoc } from '../../lib/types'
import { formatBytesCompact, getSpecUniqueKey, type SpecFilterTab } from '../../lib/workspace'
import { type DrawerContext, isSpecIssueKey } from './workspaceBadges'

export interface WorkspaceSpecsTabProps {
  specs: WorkspaceOverview['specs']
  specTab: SpecFilterTab
  onSpecTabChange: (next: SpecFilterTab) => void
  specQuery: string
  onSpecQueryChange: (next: string) => void
  filteredSpecs: WorkspaceSpecDoc[]
  drawerCtx: DrawerContext | null
  selectedWsId: string
  inAggregateMode: boolean
  onOpenSpecDrawer: (doc: WorkspaceSpecDoc) => void
}

export function WorkspaceSpecsTab({
  specs,
  specTab,
  onSpecTabChange,
  specQuery,
  onSpecQueryChange,
  filteredSpecs,
  drawerCtx,
  selectedWsId,
  inAggregateMode,
  onOpenSpecDrawer,
}: WorkspaceSpecsTabProps) {
  const { t } = useTranslation()

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Spec 健康概览 KPI 条 */}
      <div
        className="grid grid-cols-3 gap-px border-b sm:grid-cols-6"
        style={{ background: 'var(--askify-border)', borderColor: 'var(--askify-border)' }}
      >
        {[
          [
            'total',
            t('workspaceView.specs.kpiTotal'),
            `${specs.summary.total}`,
            t('workspaceView.specs.kpiActiveSub', { count: specs.summary.active }),
          ],
          [
            'size',
            t('workspaceView.specs.kpiSize'),
            formatBytesCompact(specs.summary.total_bytes),
            t('workspaceView.specs.kpiLinesSub', {
              count: specs.summary.total_lines,
            }),
          ],
          [
            'oversized',
            t('workspaceView.specs.kpiOversizedStub'),
            `${specs.summary.oversized_count} / ${specs.summary.stub_count}`,
            t('workspaceView.specs.kpiOversizedStubSub'),
          ],
          [
            'legacy',
            t('workspaceView.specs.kpiLegacy'),
            `${specs.summary.legacy_count ?? 0}`,
            t('workspaceView.specs.kpiLegacySub'),
          ],
          [
            'zombie',
            t('workspaceView.specs.kpiZombie'),
            `${specs.summary.zombie_count}`,
            specs.has_telemetry
              ? t('workspaceView.specs.kpiZombieZeroHit')
              : t('workspaceView.specs.kpiZombieNoTelemetry'),
          ],
          [
            'fragile',
            t('workspaceView.specs.kpiFragile'),
            `${specs.summary.fragile_count}`,
            t('workspaceView.specs.kpiFragileSub'),
          ],
        ].map(([id, label, val, sub]) => (
          <div key={id} className="px-3 py-2.5" style={{ background: 'var(--askify-raised)' }}>
            <div className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
              {label}
            </div>
            <div
              className="font-mono-tabular mt-0.5 text-sm font-semibold"
              style={{ color: 'var(--askify-text)' }}
            >
              {val}
            </div>
            <div
              className="font-mono-tabular text-[0.75rem]"
              style={{ color: 'var(--askify-muted)' }}
            >
              {sub}
            </div>
          </div>
        ))}
      </div>

      {/* Spec 榜单单选切换 + 搜索 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
        style={{ borderColor: 'var(--askify-border)' }}
      >
        <div className="flex flex-wrap items-center gap-1.5">
          {(
            [
              ['all', specs.summary.total],
              ['issues', (specs.docs ?? []).filter((d) => (d.issues?.length ?? 0) > 0).length],
              ['legacy', specs.summary.legacy_count ?? 0],
              ['zombie', specs.summary.zombie_count],
              ['fragile', specs.summary.fragile_count],
              ['hot', specs.hot_specs?.length ?? 0],
            ] as const
          ).map(([tabKey, count]) => {
            const active = specTab === tabKey
            return (
              <button
                key={tabKey}
                type="button"
                onClick={() => onSpecTabChange(tabKey)}
                className="font-mono-tabular rounded-full border px-2.5 py-0.5 text-[0.82rem] transition-colors"
                style={{
                  borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                  background: active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                  color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                  fontWeight: active ? 600 : 400,
                }}
              >
                {t(`workspaceView.specs.tabs.${tabKey}`, { count })}
              </button>
            )
          })}
        </div>

        <div className="relative w-56">
          <Search
            className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
            style={{ color: 'var(--askify-muted)' }}
          />
          <input
            type="search"
            value={specQuery}
            onChange={(e) => onSpecQueryChange(e.target.value)}
            placeholder={t('workspaceView.specs.searchPlaceholder')}
            className="h-7 w-full rounded-md border pl-8 pr-2.5 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
        </div>
      </div>

      <div className="flex-1 overflow-y-auto">
        {filteredSpecs.length === 0 ? (
          <div
            className="flex h-48 flex-col items-center justify-center gap-1.5 text-xs"
            style={{ color: 'var(--askify-muted)' }}
          >
            <CheckCircle2 className="h-5 w-5" style={{ color: 'var(--askify-positive)' }} />
            <span>{t('workspaceView.specs.empty')}</span>
          </div>
        ) : (
          filteredSpecs.map((doc) => {
            const specKey = getSpecUniqueKey(doc)
            const isSelected =
              drawerCtx?.kind === 'spec' &&
              drawerCtx.activePath === doc.rel_path &&
              drawerCtx.workspaceId === (doc.workspace_id || selectedWsId)
            return (
              <button
                key={specKey}
                type="button"
                onClick={() => onOpenSpecDrawer(doc)}
                className="askify-density-row flex w-full items-start justify-between gap-3 border-b px-4 py-2.5 text-left transition-colors hover:opacity-90"
                style={{
                  borderColor: 'var(--askify-rule)',
                  background: isSelected ? 'var(--askify-accent-soft)' : 'transparent',
                }}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    {inAggregateMode && doc.workspace_name && (
                      <span
                        className="font-mono-tabular inline-flex max-w-[160px] items-center gap-1 truncate rounded border px-1.5 py-0.5 text-[0.72rem]"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        <FolderGit2 className="h-2.5 w-2.5 shrink-0" />
                        <span className="truncate">{doc.workspace_name}</span>
                      </span>
                    )}
                    <span
                      className="truncate text-[0.93rem] font-medium"
                      style={{ color: 'var(--askify-text)' }}
                    >
                      {doc.title}
                    </span>
                    <span
                      className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.75rem]"
                      style={{
                        background:
                          doc.status === 'active'
                            ? 'var(--askify-positive-bg)'
                            : 'var(--askify-raised)',
                        color:
                          doc.status === 'active'
                            ? 'var(--askify-positive)'
                            : 'var(--askify-muted)',
                      }}
                    >
                      {doc.status}
                    </span>
                    {doc.legacy_format && (
                      <span
                        className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-muted)',
                        }}
                        title={t('workspaceView.specs.legacyTitle')}
                      >
                        {t('workspaceView.specs.legacyBadge')}
                      </span>
                    )}
                    {(doc.issues ?? []).map((issue) => (
                      <span
                        key={issue}
                        className="rounded px-1.5 py-0.5 text-[0.75rem] font-medium"
                        style={{
                          background:
                            issue === 'oversized' || issue === 'stale_verified'
                              ? 'var(--askify-negative-bg)'
                              : 'var(--askify-warning-bg)',
                          color:
                            issue === 'oversized' || issue === 'stale_verified'
                              ? 'var(--askify-negative)'
                              : 'var(--askify-warning)',
                        }}
                      >
                        {isSpecIssueKey(issue) ? t(`workspaceView.specs.issues.${issue}`) : issue}
                      </span>
                    ))}
                  </div>
                  <div
                    className="font-mono-tabular mt-0.5 truncate text-[0.79rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {doc.rel_path}
                    {doc.last_verified
                      ? t('workspaceView.specs.verifiedSuffix', { date: doc.last_verified })
                      : ''}
                  </div>
                </div>

                <div
                  className="font-mono-tabular shrink-0 text-right text-[0.79rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <div>
                    {t('workspaceView.specs.linesAndSize', {
                      lines: doc.line_count,
                      size: formatBytesCompact(doc.size_bytes),
                    })}
                  </div>
                  <div className="mt-0.5">
                    {t('workspaceView.specs.hits', { count: doc.hit_count ?? 0 })}
                    {doc.stale_hits
                      ? t('workspaceView.specs.staleHitsSuffix', { count: doc.stale_hits })
                      : ''}
                  </div>
                </div>
              </button>
            )
          })
        )}
      </div>
    </div>
  )
}
