import { Award, Users } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fetchItemShareSummary, type ShareVoteSummary } from '../lib/share'
import { ShareMagazineBars } from './PublicSharePage'
import { ShareLinkModal } from './ShareLinkModal'
import { ShareVotesDetailModal } from './ShareVotesDetailModal'

export interface AskShareSummaryPanelProps {
  itemId: string
  itemTitle: string
  isTerminal?: boolean
  shareModalOpen: boolean
  onCloseShareModal: () => void
}

/**
 * 嵌入 AskCard 的公开投票汇总与拍板签章条：
 * - 零投票零分享时完全静默不占版面；
 * - 收到投票/拍板后自动以「杂志进度条」呈现参考比例（明确标出不自动回复 Agent），
 *   并提供一键打开「全员投票与设备明细」入口。
 */
export function AskShareSummaryPanel({
  itemId,
  itemTitle,
  isTerminal = false,
  shareModalOpen,
  onCloseShareModal,
}: AskShareSummaryPanelProps) {
  const { t } = useTranslation()
  const [summary, setSummary] = useState<ShareVoteSummary | null>(null)
  const [detailOpen, setDetailOpen] = useState(false)

  const reload = useCallback(async () => {
    try {
      const next = await fetchItemShareSummary(itemId)
      setSummary(next)
    } catch {
      // ignore transient errors
    }
  }, [itemId])

  useEffect(() => {
    void reload()
  }, [reload])

  useEffect(() => {
    const onShareUpdated = (ev: Event) => {
      const target = (ev as CustomEvent<string>).detail
      if (!target || target === itemId) {
        void reload()
      }
    }
    window.addEventListener('askify:share-updated', onShareUpdated)
    return () => window.removeEventListener('askify:share-updated', onShareUpdated)
  }, [itemId, reload])

  const hasData = Boolean(
    summary && (summary.total_votes > 0 || summary.latest_signoff || summary.active_links > 0),
  )

  return (
    <>
      {hasData && summary && (
        <div
          className="mt-3 space-y-2.5 rounded-xl border p-3.5 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
          }}
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                {t('share.summaryHeading')}
              </span>
              <span
                className="rounded-full px-2 py-0.5 text-[0.68rem] font-medium"
                style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
              >
                {t('share.isolationBadge')}
              </span>
            </div>
            <button
              type="button"
              onClick={() => setDetailOpen(true)}
              className="inline-flex h-6 items-center gap-1 rounded-md border px-2 text-[0.72rem] font-medium hover:opacity-85"
              style={{
                borderColor: 'var(--askify-accent)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-accent)',
              }}
            >
              <Users className="h-3 w-3" />
              <span>{t('share.viewAllDetails', { count: summary.total_votes })}</span>
            </button>
          </div>

          {summary.latest_signoff && (
            <div
              className="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2"
              style={{
                borderColor: 'var(--askify-warning)',
                background: 'var(--askify-warning-bg)',
                color: 'var(--askify-warning)',
              }}
            >
              <div className="min-w-0">
                <div className="flex items-center gap-1.5 font-semibold">
                  <Award className="h-3.5 w-3.5 shrink-0" />
                  <span>
                    {t('share.signoffBannerTitle', {
                      label: summary.latest_signoff.signoff_label || t('share.defaultSignoffLabel'),
                      choice: summary.latest_signoff.selected_text || '—',
                    })}
                  </span>
                </div>
                <div className="mt-0.5 text-[0.72rem] opacity-90">
                  {t('share.signoffBannerActor', {
                    actor:
                      summary.latest_signoff.device_alias || summary.latest_signoff.actor_label,
                  })}
                  {summary.latest_signoff.note ? ` · ${summary.latest_signoff.note}` : ''}
                </div>
              </div>
              {summary.latest_signoff.delegated && (
                <span className="rounded-full border px-2 py-0.5 text-[0.68rem] font-bold">
                  {t('share.signoffDelegatedBadge')}
                </span>
              )}
            </div>
          )}

          {summary.total_votes > 0 && <ShareMagazineBars summary={summary} />}
        </div>
      )}

      {shareModalOpen && (
        <ShareLinkModal
          itemId={itemId}
          itemTitle={itemTitle}
          defaultMode={isTerminal ? 'view' : 'vote'}
          showDecisionToggle={isTerminal}
          onClose={onCloseShareModal}
          onChanged={(next) => setSummary(next)}
        />
      )}

      {detailOpen && (
        <ShareVotesDetailModal
          itemId={itemId}
          itemTitle={itemTitle}
          onClose={() => setDetailOpen(false)}
          onUpdated={(next) => setSummary(next)}
        />
      )}
    </>
  )
}
