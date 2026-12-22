import { Columns2, Share2, X } from 'lucide-react'
import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import type { CanvasWellTone, Item } from '../../lib/types'
import { ModalShell } from '../ui'

const LazyCompareStage = lazy(() =>
  import('../CompareStage').then((m) => ({ default: m.CompareStage })),
)

export interface ArtifactCompareModalProps {
  open: boolean
  compareItem: Item | null
  compareIds: string[]
  compareTone: CanvasWellTone
  onClose: () => void
  onCanvasToneChange: (tone: CanvasWellTone) => void
  onShareCompare: (target: { kind: 'compare'; ids: string[]; title: string }) => void
}

export function ArtifactCompareModal({
  open,
  compareItem,
  compareIds,
  compareTone,
  onClose,
  onCanvasToneChange,
  onShareCompare,
}: ArtifactCompareModalProps) {
  const { t } = useTranslation()

  if (!open || !compareItem) {
    return null
  }

  return (
    <ModalShell
      open
      onClose={onClose}
      ariaLabel={t('artifactLibrary.compareDialogAria')}
      backdropClassName="flex items-center justify-center p-3 sm:p-5"
      backdropStyle={{ background: 'rgba(0, 0, 0, 0.56)' }}
      panelClassName="flex h-[92vh] w-[95vw] max-w-[1680px] flex-col overflow-hidden rounded-xl border shadow-2xl"
      panelStyle={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      <div
        className="flex items-center justify-between gap-3 border-b px-4 py-2.5 text-xs"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        <div
          className="flex items-center gap-2 font-semibold"
          style={{ color: 'var(--askify-text)' }}
        >
          <Columns2 className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
          <span>{compareItem.title}</span>
        </div>
        <div className="flex items-center gap-2">
          {compareIds.length >= 2 && (
            <button
              type="button"
              onClick={() =>
                onShareCompare({
                  kind: 'compare',
                  ids: compareIds,
                  title: compareItem.title,
                })
              }
              className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
              style={{
                borderColor: 'var(--askify-accent)',
                background: 'var(--askify-accent-soft)',
                color: 'var(--askify-accent)',
              }}
            >
              <Share2 className="h-3.5 w-3.5" />
              <span>{t('share.shareCompareBtn')}</span>
            </button>
          )}
          <button
            type="button"
            onClick={onClose}
            className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            <X className="h-3.5 w-3.5" />
            {t('common.close')}
          </button>
        </div>
      </div>
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
        <Suspense
          fallback={
            <div
              className="flex flex-1 items-center justify-center text-xs"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.loadingCompareStage')}
            </div>
          }
        >
          <LazyCompareStage
            item={compareItem}
            winnerId=""
            starredIds={[]}
            eliminatedIds={[]}
            canvasTone={compareTone}
            immersive={false}
            embed={true}
            onSelectWinner={() => undefined}
            onToggleStar={() => undefined}
            onToggleEliminate={() => undefined}
            onCanvasToneChange={onCanvasToneChange}
            onToggleImmersive={() => undefined}
          />
        </Suspense>
      </div>
    </ModalShell>
  )
}
