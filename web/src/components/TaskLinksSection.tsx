import {
  Award,
  CheckSquare,
  Columns2,
  ExternalLink,
  Link2,
  MessageSquare,
  Package,
  Square,
  X,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fetchTaskLinks, updateArtifact } from '../lib/api'
import { buildCrossArtifactCompareItem } from '../lib/artifacts'
import { formatFeedbackSummary } from '../lib/ask'
import { emitToast } from '../lib/clipboard'
import type { ArtifactEntry, TaskLinksResult, WorkspaceTaskNode } from '../lib/types'
import { ModalShell } from './ui'

const LazyCompareStage = lazy(() =>
  import('./CompareStage').then((m) => ({ default: m.CompareStage })),
)

interface TaskLinksSectionProps {
  task: WorkspaceTaskNode
  workspaceId: string
  onJumpToItem?: (itemId: string) => void
  onJumpToArtifact?: (artifactId: string) => void
}

export function TaskLinksSection({
  task,
  workspaceId,
  onJumpToItem,
  onJumpToArtifact,
}: TaskLinksSectionProps) {
  const { t } = useTranslation()
  const [links, setLinks] = useState<TaskLinksResult | null>(null)
  const [loading, setLoading] = useState(false)
  const [compareIds, setCompareIds] = useState<string[]>([])
  const [compareOpen, setCompareOpen] = useState(false)

  const loadLinks = useCallback(async () => {
    setLoading(true)
    try {
      const res = await fetchTaskLinks({
        taskId: task.id,
        workspaceId: task.workspace_id || workspaceId,
        externalRef: task.external_ref?.ref || task.external_id,
        url: task.external_ref?.url || task.external_url,
        kind: task.source_kind,
      })
      setLinks(res)
    } catch {
      setLinks({ items: [], artifacts: [] })
    } finally {
      setLoading(false)
    }
  }, [
    task.id,
    task.workspace_id,
    task.external_id,
    task.external_url,
    task.external_ref?.ref,
    task.external_ref?.url,
    task.source_kind,
    workspaceId,
  ])

  useEffect(() => {
    setCompareIds([])
    setCompareOpen(false)
    void loadLinks()
  }, [loadLinks])

  const items = links?.items ?? []
  const artifacts = links?.artifacts ?? []

  const compareEntries = useMemo(
    () =>
      compareIds
        .map((id) => artifacts.find((a) => a.id === id))
        .filter((a): a is ArtifactEntry => Boolean(a)),
    [compareIds, artifacts],
  )

  const compareItem = useMemo(
    () => (compareEntries.length >= 2 ? buildCrossArtifactCompareItem(compareEntries) : null),
    [compareEntries],
  )

  const toggleCompare = (id: string) => {
    setCompareIds((prev) => {
      if (prev.includes(id)) {
        return prev.filter((x) => x !== id)
      }
      if (prev.length >= 2) {
        return [prev[1], id]
      }
      return [...prev, id]
    })
  }

  const handleToggleFinal = async (art: ArtifactEntry) => {
    if (!art.standalone_id) {
      return
    }
    try {
      await updateArtifact(art.standalone_id, { final: !art.final })
      emitToast(t('taskLinks.finalUpdated'), 'positive')
      await loadLinks()
    } catch (e) {
      emitToast(e instanceof Error ? e.message : 'Error', 'negative')
    }
  }

  return (
    <section
      className="mt-6 space-y-3 rounded-xl border p-4 text-xs"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div
          className="flex items-center gap-1.5 font-semibold"
          style={{ color: 'var(--askify-text)' }}
        >
          <Link2 className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
          <span>{t('taskLinks.sectionTitle')}</span>
          {!loading && (
            <span className="font-mono-tabular opacity-70">
              ({items.length + artifacts.length})
            </span>
          )}
        </div>

        {artifacts.length >= 2 && (
          <div className="flex items-center gap-1.5">
            {compareEntries.length > 0 && (
              <button
                type="button"
                onClick={() => setCompareIds([])}
                className="rounded border px-2 py-0.5 text-[0.75rem]"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
              >
                {t('taskLinks.clearCompare')}
              </button>
            )}
            <button
              type="button"
              disabled={compareEntries.length < 2}
              onClick={() => setCompareOpen(true)}
              title={t('taskLinks.compareHint')}
              className="inline-flex items-center gap-1 rounded px-2.5 py-1 text-[0.75rem] font-medium text-white transition-opacity disabled:opacity-40"
              style={{ background: 'var(--askify-accent)' }}
            >
              <Columns2 className="h-3 w-3" />
              <span>{t('taskLinks.compareSelected', { count: compareEntries.length })}</span>
            </button>
          </div>
        )}
      </div>

      {loading ? (
        <div className="py-3 text-center" style={{ color: 'var(--askify-muted)' }}>
          {t('taskLinks.loading')}
        </div>
      ) : items.length === 0 && artifacts.length === 0 ? (
        <div className="py-2" style={{ color: 'var(--askify-muted)' }}>
          {t('taskLinks.empty')}
        </div>
      ) : (
        <div className="space-y-3">
          {items.length > 0 && (
            <div className="space-y-1.5">
              <div
                className="flex items-center gap-1.5 text-[0.75rem] font-medium"
                style={{ color: 'var(--askify-muted)' }}
              >
                <MessageSquare className="h-3 w-3" />
                <span>{t('taskLinks.asksTitle', { count: items.length })}</span>
              </div>
              <div className="space-y-1.5">
                {items.map((it) => (
                  <div
                    key={it.id}
                    className="flex items-start justify-between gap-2 rounded-lg border px-3 py-2"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                    }}
                  >
                    <div className="min-w-0 flex-1 space-y-0.5">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span
                          className="font-mono-tabular text-[0.72rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {it.id}
                        </span>
                        <span
                          className="rounded-full px-1.5 py-0.5 text-[0.7rem] font-medium"
                          style={{
                            background: 'var(--askify-accent-soft)',
                            color: 'var(--askify-accent)',
                          }}
                        >
                          {it.status}
                        </span>
                        <span
                          className="truncate font-medium"
                          style={{ color: 'var(--askify-text)' }}
                        >
                          {it.title}
                        </span>
                      </div>
                      {(() => {
                        const summary = formatFeedbackSummary(it.feedback)
                        return summary ? (
                          <p
                            className="line-clamp-2 text-[0.75rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {summary}
                          </p>
                        ) : null
                      })()}
                    </div>
                    {onJumpToItem && (
                      <button
                        type="button"
                        onClick={() => onJumpToItem(it.id)}
                        className="inline-flex shrink-0 items-center gap-1 rounded border px-2 py-1 text-[0.75rem] transition-opacity hover:opacity-85"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        <ExternalLink className="h-3 w-3" />
                        <span>{t('taskLinks.jumpToAsk')}</span>
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}

          {artifacts.length > 0 && (
            <div className="space-y-1.5">
              <div
                className="flex items-center gap-1.5 text-[0.75rem] font-medium"
                style={{ color: 'var(--askify-muted)' }}
              >
                <Package className="h-3 w-3" />
                <span>{t('taskLinks.artifactsTitle', { count: artifacts.length })}</span>
              </div>
              <div className="space-y-1.5">
                {artifacts.map((art) => {
                  const picked = compareIds.includes(art.id)
                  return (
                    <div
                      key={art.id}
                      className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2"
                      style={{
                        borderColor: picked ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      <div className="flex min-w-0 flex-1 items-center gap-2">
                        {artifacts.length >= 2 && (
                          <button
                            type="button"
                            onClick={() => toggleCompare(art.id)}
                            aria-label={art.title}
                            className="shrink-0"
                            style={{
                              color: picked ? 'var(--askify-accent)' : 'var(--askify-muted)',
                            }}
                          >
                            {picked ? (
                              <CheckSquare className="h-3.5 w-3.5" />
                            ) : (
                              <Square className="h-3.5 w-3.5" />
                            )}
                          </button>
                        )}
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span
                              className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.68rem] uppercase"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {art.kind}
                            </span>
                            {art.final && (
                              <span
                                className="inline-flex items-center gap-0.5 rounded-full px-1.5 py-0.5 text-[0.7rem] font-medium"
                                style={{
                                  background: 'var(--askify-positive-bg)',
                                  color: 'var(--askify-positive)',
                                }}
                              >
                                <Award className="h-2.5 w-2.5" />
                                <span>{t('taskLinks.finalBadge')}</span>
                              </span>
                            )}
                            <button
                              type="button"
                              onClick={() => onJumpToArtifact?.(art.id)}
                              className="truncate text-left font-medium hover:underline"
                              style={{ color: 'var(--askify-text)' }}
                            >
                              {art.title}
                            </button>
                          </div>
                        </div>
                      </div>

                      <div className="flex shrink-0 items-center gap-1.5">
                        {art.standalone_id && (
                          <button
                            type="button"
                            onClick={() => void handleToggleFinal(art)}
                            className="inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[0.72rem] transition-opacity hover:opacity-85"
                            style={{
                              borderColor: art.final
                                ? 'var(--askify-positive)'
                                : 'var(--askify-control)',
                              background: art.final
                                ? 'var(--askify-positive-bg)'
                                : 'var(--askify-raised)',
                              color: art.final ? 'var(--askify-positive)' : 'var(--askify-muted)',
                            }}
                          >
                            <Award className="h-3 w-3" />
                            <span>
                              {art.final ? t('taskLinks.unmarkFinal') : t('taskLinks.markFinal')}
                            </span>
                          </button>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            </div>
          )}
        </div>
      )}

      <ModalShell
        open={compareOpen && Boolean(compareItem)}
        onClose={() => setCompareOpen(false)}
        ariaLabel={t('taskLinks.compareModalTitle')}
        backdropStyle={{ background: 'rgba(10, 12, 16, 0.72)' }}
        panelClassName="flex h-[90vh] w-[94vw] max-w-[1600px] flex-col overflow-hidden rounded-xl border shadow-2xl"
        panelStyle={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        {compareItem && (
          <>
            <div
              className="flex items-center justify-between border-b px-4 py-2.5"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <span className="text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
                {t('taskLinks.compareModalTitle')}
              </span>
              <button
                type="button"
                onClick={() => setCompareOpen(false)}
                aria-label={t('taskLinks.closeCompare')}
                className="inline-flex h-7 w-7 items-center justify-center rounded-md border"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="min-h-0 flex-1 overflow-auto p-3">
              <Suspense fallback={null}>
                <LazyCompareStage
                  item={compareItem}
                  winnerId=""
                  starredIds={[]}
                  eliminatedIds={[]}
                  canvasTone="auto"
                  immersive={false}
                  embed={false}
                  onSelectWinner={() => {}}
                  onToggleStar={() => {}}
                  onToggleEliminate={() => {}}
                  onCanvasToneChange={() => {}}
                  onToggleImmersive={() => {}}
                />
              </Suspense>
            </div>
          </>
        )}
      </ModalShell>
    </section>
  )
}
