import { Check, Tag, Users, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  fetchItemShareVotes,
  filterShareVotes,
  type ShareVoteRecord,
  type ShareVoteSummary,
  upsertVoterDeviceAlias,
} from '../lib/share'

export interface ShareVotesDetailModalProps {
  itemId: string
  itemTitle: string
  onClose: () => void
  onUpdated?: (summary: ShareVoteSummary) => void
}

export function ShareVotesDetailModal({
  itemId,
  itemTitle,
  onClose,
  onUpdated,
}: ShareVotesDetailModalProps) {
  const { t } = useTranslation()
  const [summary, setSummary] = useState<ShareVoteSummary | null>(null)
  const [votes, setVotes] = useState<ShareVoteRecord[]>([])
  const [optionFilter, setOptionFilter] = useState('all')
  const [notesOnly, setNotesOnly] = useState(false)
  const [query, setQuery] = useState('')
  const [editingFp, setEditingFp] = useState<string | null>(null)
  const [aliasInput, setAliasInput] = useState('')
  const [savingAlias, setSavingAlias] = useState(false)
  const [toastMsg, setToastMsg] = useState('')

  const reload = useCallback(async () => {
    const res = await fetchItemShareVotes(itemId)
    setSummary(res.summary)
    setVotes(res.votes ?? [])
    onUpdated?.(res.summary)
  }, [itemId, onUpdated])

  useEffect(() => {
    void reload()
  }, [reload])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        onClose()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  const allOptions = useMemo(() => {
    const map = new Map<string, string>()
    for (const q of summary?.questions ?? []) {
      for (const opt of q.options ?? []) {
        map.set(opt.key, opt.label)
      }
    }
    return Array.from(map.entries())
  }, [summary])

  const optionLabelMap = useMemo(() => new Map(allOptions), [allOptions])

  const filtered = useMemo(
    () => filterShareVotes(votes, { optionKey: optionFilter, notesOnly, query }),
    [notesOnly, optionFilter, query, votes],
  )

  const handleSaveAlias = async (vote: ShareVoteRecord) => {
    if (!vote.device_fp_hash || savingAlias) return
    setSavingAlias(true)
    try {
      await upsertVoterDeviceAlias(vote.device_fp_hash, {
        alias: aliasInput.trim(),
        ua_summary: vote.ua_summary,
      })
      setEditingFp(null)
      setToastMsg(t('share.detailAliasSaved'))
      window.setTimeout(() => setToastMsg(''), 1800)
      await reload()
    } finally {
      setSavingAlias(false)
    }
  }

  return (
    <div
      data-motion-surface="modal-backdrop"
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      style={{ background: 'rgba(10, 12, 16, 0.56)' }}
      role="dialog"
      aria-modal="true"
      aria-label={t('share.detailModalTitle')}
    >
      <div
        data-motion-surface="modal-panel"
        className="flex max-h-[88vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border shadow-2xl"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div
          className="flex items-center justify-between gap-2 border-b px-5 py-3.5"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <div className="min-w-0">
            <div className="flex items-center gap-2 text-sm font-semibold">
              <Users className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
              <span>{t('share.detailModalTitle')}</span>
            </div>
            <div className="truncate text-xs" style={{ color: 'var(--askify-muted)' }}>
              {itemTitle}
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="inline-flex h-7 w-7 items-center justify-center rounded-md border hover:opacity-85"
            style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* 筛选条 */}
        <div
          className="flex flex-wrap items-center justify-between gap-2 border-b px-5 py-2.5 text-xs"
          style={{ borderColor: 'var(--askify-border)' }}
        >
          <div className="flex flex-wrap items-center gap-2">
            <select
              value={optionFilter}
              onChange={(e) => setOptionFilter(e.target.value)}
              className="h-7 rounded-md border px-2 text-xs"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              <option value="all">{t('share.detailFilterAll')}</option>
              {allOptions.map(([k, lbl]) => (
                <option key={k} value={k}>
                  {lbl}
                </option>
              ))}
            </select>
            <label
              className="inline-flex cursor-pointer items-center gap-1.5"
              style={{ color: 'var(--askify-muted)' }}
            >
              <input
                type="checkbox"
                checked={notesOnly}
                onChange={(e) => setNotesOnly(e.target.checked)}
              />
              <span>{t('share.detailNotesOnly')}</span>
            </label>
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('share.detailSearchPlaceholder')}
              className="h-7 w-52 rounded-md border px-2.5 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            />
          </div>
          <div className="flex items-center gap-2">
            {toastMsg && (
              <span
                className="inline-flex items-center gap-1"
                style={{ color: 'var(--askify-positive)' }}
              >
                <Check className="h-3.5 w-3.5" />
                {toastMsg}
              </span>
            )}
            <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
              {t('share.detailCountSummary', { shown: filtered.length, total: votes.length })}
            </span>
          </div>
        </div>

        {/* 明细表格 */}
        <div className="min-h-0 flex-1 overflow-auto">
          {filtered.length === 0 ? (
            <div className="p-8 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('share.detailEmpty')}
            </div>
          ) : (
            <table className="w-full border-collapse text-left text-xs">
              <thead>
                <tr
                  className="border-b"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  <th className="px-3.5 py-2 font-semibold">{t('share.detailColDevice')}</th>
                  <th className="px-3.5 py-2 font-semibold">{t('share.detailColSelfName')}</th>
                  <th className="px-3.5 py-2 font-semibold">{t('share.detailColRole')}</th>
                  <th className="px-3.5 py-2 font-semibold">{t('share.detailColChoice')}</th>
                  <th className="px-3.5 py-2 font-semibold">{t('share.detailColNote')}</th>
                  <th className="px-3.5 py-2 font-semibold">{t('share.detailColTime')}</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map((v) => {
                  const selectedLabels = Object.values(v.answers ?? {})
                    .flatMap((a) => a.selected ?? [])
                    .map((k) => optionLabelMap.get(k) || k)
                  const isEditing = Boolean(v.device_fp_hash && editingFp === v.device_fp_hash)
                  return (
                    <tr
                      key={v.id}
                      className="border-b align-top"
                      style={{ borderColor: 'var(--askify-border)' }}
                    >
                      <td className="px-3.5 py-2.5">
                        <div className="flex flex-wrap items-center gap-1.5">
                          {v.device_alias && (
                            <span
                              className="rounded px-1.5 py-0.5 font-semibold"
                              style={{
                                background: 'var(--askify-accent-soft)',
                                color: 'var(--askify-accent)',
                              }}
                            >
                              {v.device_alias}
                            </span>
                          )}
                          <span
                            className="font-mono-tabular"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            #{v.device_short_id || '----'}
                            {v.ua_summary ? ` · ${v.ua_summary}` : ''}
                          </span>
                          {v.device_fp_hash && !isEditing && (
                            <button
                              type="button"
                              onClick={() => {
                                setEditingFp(v.device_fp_hash ?? null)
                                setAliasInput(v.device_alias ?? '')
                              }}
                              className="inline-flex h-5 items-center gap-1 rounded border px-1.5 text-[0.68rem]"
                              style={{
                                borderColor: 'var(--askify-control)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-text)',
                              }}
                            >
                              <Tag className="h-2.5 w-2.5" />
                              <span>
                                {v.device_alias
                                  ? t('share.detailEditAlias')
                                  : t('share.detailTagDevice')}
                              </span>
                            </button>
                          )}
                        </div>
                        {isEditing && (
                          <div className="mt-1.5 flex items-center gap-1.5">
                            <input
                              type="text"
                              value={aliasInput}
                              onChange={(e) => setAliasInput(e.target.value)}
                              placeholder={t('share.detailAliasPlaceholder')}
                              className="h-6 w-36 rounded border px-2 text-xs outline-none"
                              style={{
                                borderColor: 'var(--askify-accent)',
                                background: 'var(--askify-surface)',
                                color: 'var(--askify-text)',
                              }}
                            />
                            <button
                              type="button"
                              disabled={savingAlias}
                              onClick={() => void handleSaveAlias(v)}
                              className="h-6 rounded px-2 text-[0.7rem] font-semibold"
                              style={{
                                background: 'var(--askify-accent)',
                                color: 'var(--askify-accent-fg)',
                              }}
                            >
                              {t('share.detailSaveAlias')}
                            </button>
                            <button
                              type="button"
                              onClick={() => setEditingFp(null)}
                              className="h-6 rounded border px-2 text-[0.7rem]"
                              style={{ borderColor: 'var(--askify-control)' }}
                            >
                              {t('share.detailCancelAlias')}
                            </button>
                          </div>
                        )}
                      </td>
                      <td className="px-3.5 py-2.5">
                        {v.voter_label ? (
                          <span className="font-medium">{v.voter_label}</span>
                        ) : (
                          <span style={{ color: 'var(--askify-muted)' }}>
                            {t('share.detailAnonymous')}
                          </span>
                        )}
                      </td>
                      <td className="px-3.5 py-2.5">
                        <span
                          className="rounded-full px-2 py-0.5 text-[0.68rem] font-semibold"
                          style={{
                            background:
                              v.role === 'signoff'
                                ? 'var(--askify-warning-bg)'
                                : 'var(--askify-raised)',
                            color:
                              v.role === 'signoff'
                                ? 'var(--askify-warning)'
                                : 'var(--askify-muted)',
                          }}
                        >
                          {v.role === 'signoff'
                            ? t('share.defaultSignoffLabel')
                            : t('share.detailRoleVoter')}
                        </span>
                      </td>
                      <td className="px-3.5 py-2.5 font-medium">
                        {selectedLabels.join(', ') || '—'}
                      </td>
                      <td
                        className="max-w-xs whitespace-pre-wrap px-3.5 py-2.5"
                        style={{ color: v.note ? 'var(--askify-text)' : 'var(--askify-muted)' }}
                      >
                        {v.note || '—'}
                      </td>
                      <td
                        className="font-mono-tabular whitespace-nowrap px-3.5 py-2.5"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {new Date(v.updated_at).toLocaleString()}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </div>
  )
}
