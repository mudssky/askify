import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { ARTIFACT_PAGE_SIZES, buildPaginationTokens } from '../lib/artifacts'

export interface PaginationBarProps {
  page: number
  pageSize: number
  total: number
  currentCount: number
  loading?: boolean
  pageSizes?: readonly number[]
  onPageChange: (nextPage: number) => void
  onPageSizeChange: (nextSize: number) => void
  className?: string
}

/**
 * 表格与日志类视图通用的底部固定分页栏（支持范围摘要、每页条数与紧凑页码跳转）。
 */
export function PaginationBar({
  page,
  pageSize,
  total,
  currentCount,
  loading = false,
  pageSizes = ARTIFACT_PAGE_SIZES,
  onPageChange,
  onPageSizeChange,
  className = '',
}: PaginationBarProps) {
  const { t } = useTranslation()
  if (total <= 0) {
    return null
  }

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const safePage = Math.min(totalPages, Math.max(1, page))
  const start = Math.min(total, (safePage - 1) * pageSize + 1)
  const end = Math.min(total, (safePage - 1) * pageSize + currentCount)

  return (
    <div
      className={`flex shrink-0 flex-wrap items-center justify-between gap-2 border-t px-3.5 py-2 text-xs ${className}`}
      style={{
        borderColor: 'var(--askify-border)',
        background: 'var(--askify-surface)',
        color: 'var(--askify-muted)',
      }}
    >
      <span className="font-mono-tabular text-[0.74rem]">
        {t('artifactLibrary.pageRange', { start, end, total })}
      </span>

      <div className="flex flex-wrap items-center gap-2">
        <select
          aria-label={t('artifactLibrary.pageSizeAria')}
          value={pageSize}
          onChange={(e) => onPageSizeChange(Number(e.target.value))}
          className="h-7 rounded-md border px-2 text-xs outline-none"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-text)',
          }}
        >
          {pageSizes.map((size) => (
            <option key={size} value={size}>
              {t('artifactLibrary.pageSizeOption', { size })}
            </option>
          ))}
        </select>

        <div className="inline-flex items-center gap-1">
          <button
            type="button"
            disabled={safePage <= 1 || loading}
            onClick={() => onPageChange(safePage - 1)}
            aria-label={t('artifactLibrary.prevPage')}
            title={t('artifactLibrary.prevPage')}
            className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors disabled:cursor-not-allowed disabled:opacity-40"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            <ChevronLeft className="h-3.5 w-3.5" />
          </button>

          {buildPaginationTokens(safePage, totalPages).map((token) =>
            typeof token === 'number' ? (
              <button
                key={token}
                type="button"
                disabled={loading}
                onClick={() => onPageChange(token)}
                aria-label={t('artifactLibrary.pageAria', { page: token })}
                aria-current={token === safePage ? 'page' : undefined}
                className="font-mono-tabular inline-flex h-7 min-w-7 items-center justify-center rounded-md border px-2 text-xs transition-colors"
                style={{
                  borderColor: token === safePage ? 'var(--askify-accent)' : 'var(--askify-border)',
                  background:
                    token === safePage ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                  color: token === safePage ? 'var(--askify-accent)' : 'var(--askify-text)',
                  fontWeight: token === safePage ? 600 : 400,
                }}
              >
                {token}
              </button>
            ) : (
              <span
                key={token}
                className="inline-flex h-7 w-5 select-none items-center justify-center text-xs"
                style={{ color: 'var(--askify-muted)' }}
              >
                …
              </span>
            ),
          )}

          <button
            type="button"
            disabled={safePage >= totalPages || loading}
            onClick={() => onPageChange(safePage + 1)}
            aria-label={t('artifactLibrary.nextPage')}
            title={t('artifactLibrary.nextPage')}
            className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors disabled:cursor-not-allowed disabled:opacity-40"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            <ChevronRight className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </div>
  )
}
