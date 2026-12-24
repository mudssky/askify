import { Check, ExternalLink, Lock, ShieldCheck } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  collectLightweightDeviceFingerprint,
  extractPasscodeFromHash,
  extractShareCodeFromPath,
  fetchPublicShare,
  type PublicMediaAsset,
  type PublicSharePayload,
  type ShareVoteSummary,
  submitPublicShareVote,
  unlockPublicShare,
} from '../lib/share'
import type { QuestionAnswer } from '../lib/types'
import {
  PublicArtifactView,
  PublicCompareView,
  PublicDecisionRecapCard,
  PublicHtmlArtifactStage,
  PublicTaskView,
} from './PublicReadonlyViews'

type PublicTheme = 'sepia' | 'sheet' | 'darkroom'

function readInitialPublicTheme(): PublicTheme {
  try {
    const saved = localStorage.getItem('askify-share:theme')
    if (saved === 'sepia' || saved === 'sheet' || saved === 'darkroom') {
      return saved
    }
  } catch {
    // ignore
  }
  return 'sepia'
}

function PublicMediaCard({ asset }: { asset: PublicMediaAsset }) {
  const { t } = useTranslation()
  const kind = (asset.kind || '').toLowerCase()
  const url = asset.url || ''

  if (kind === 'image' && url) {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-canvas-well)' }}
      >
        {asset.label && (
          <div
            className="flex items-center justify-between border-b px-3 py-1.5 text-xs"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
            }}
          >
            <span className="truncate font-medium">{asset.label}</span>
            <a
              href={url}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1 hover:underline"
              style={{ color: 'var(--askify-accent)' }}
            >
              <ExternalLink className="h-3 w-3" />
              <span>{t('share.publicOpenPreview')}</span>
            </a>
          </div>
        )}
        <div className="flex items-center justify-center p-3">
          <img
            src={url}
            alt={asset.label || asset.asset_id}
            className="max-h-[420px] max-w-full rounded object-contain"
          />
        </div>
      </div>
    )
  }

  if ((kind === 'html' || kind === 'url') && url) {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div
          className="flex items-center justify-between border-b px-3 py-1.5 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-muted)',
          }}
        >
          <span className="truncate font-medium">{asset.label || 'HTML Prototype'}</span>
          <a
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 hover:underline"
            style={{ color: 'var(--askify-accent)' }}
          >
            <ExternalLink className="h-3 w-3" />
            <span>{t('share.publicOpenPreview')}</span>
          </a>
        </div>
        <iframe
          src={url}
          title={asset.label || asset.asset_id}
          sandbox="allow-scripts allow-forms allow-popups allow-same-origin"
          className="h-[440px] w-full border-0"
          style={{ background: '#ffffff' }}
        />
      </div>
    )
  }

  if (asset.content) {
    return (
      <pre
        className="overflow-auto rounded-xl border p-3 text-xs leading-relaxed whitespace-pre-wrap"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
          color: 'var(--askify-text)',
        }}
      >
        {asset.content}
      </pre>
    )
  }

  if (url) {
    return (
      <a
        href={url}
        target="_blank"
        rel="noopener noreferrer"
        className="inline-flex items-center gap-1.5 rounded-lg border px-3 py-2 text-xs font-medium hover:opacity-85"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
          color: 'var(--askify-accent)',
        }}
      >
        <ExternalLink className="h-3.5 w-3.5" />
        <span>{asset.label || t('share.publicOpenPreview')}</span>
      </a>
    )
  }
  return null
}

/**
 * 杂志进度条投票分布组件（定稿样式：整行浅底占比铺底 + 右侧百分比与票数，零视觉噪声）。
 */
export function ShareMagazineBars({
  summary,
  highlightKeys,
}: {
  summary: ShareVoteSummary
  highlightKeys?: readonly string[]
}) {
  const { t } = useTranslation()
  const highlighted = useMemo(() => new Set(highlightKeys ?? []), [highlightKeys])

  if (!summary.questions || summary.questions.length === 0) {
    return null
  }

  return (
    <div className="space-y-4">
      {summary.questions.map((q) => (
        <div key={q.question_id} className="space-y-2">
          {summary.questions.length > 1 && (
            <div className="text-xs font-semibold" style={{ color: 'var(--askify-text)' }}>
              {q.question}
            </div>
          )}
          <div className="space-y-2">
            {q.options.map((opt) => {
              const isMine = highlighted.has(opt.key)
              return (
                <div
                  key={opt.key}
                  className="relative overflow-hidden rounded-xl border px-3.5 py-2.5"
                  style={{
                    borderColor: isMine ? 'var(--askify-accent)' : 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div
                    className="pointer-events-none absolute inset-y-0 left-0 transition-all duration-300"
                    style={{
                      width: `${opt.percent}%`,
                      background: 'var(--askify-accent-soft)',
                    }}
                  />
                  <div className="relative z-10 flex items-center justify-between gap-3">
                    <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
                      <span
                        className="truncate"
                        style={{
                          color: 'var(--askify-text)',
                          fontWeight: isMine ? 700 : 500,
                        }}
                      >
                        {opt.label}
                      </span>
                      {isMine && (
                        <span
                          className="rounded-full px-2 py-0.5 text-[0.7rem] font-semibold"
                          style={{
                            background: 'var(--askify-accent)',
                            color: 'var(--askify-accent-fg)',
                          }}
                        >
                          {t('share.publicMyChoiceBadge')}
                        </span>
                      )}
                    </div>
                    <div className="font-mono-tabular shrink-0 text-right">
                      <span className="text-sm font-bold" style={{ color: 'var(--askify-accent)' }}>
                        {opt.percent}%
                      </span>
                      <span className="ml-1.5 text-xs" style={{ color: 'var(--askify-muted)' }}>
                        ({t('share.votesCount', { count: opt.count })})
                      </span>
                    </div>
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      ))}
    </div>
  )
}

/**
 * 独立公开分享页（`/s/{code}`）：
 * 与主工作台完全隔离，仅消费 `/api/share/{code}/*` 脱敏白名单接口与受控媒体代理。
 */
export function PublicSharePage() {
  const { t } = useTranslation()
  const code = useMemo(
    () => (typeof window !== 'undefined' ? extractShareCodeFromPath(window.location.pathname) : ''),
    [],
  )
  const [theme, setTheme] = useState<PublicTheme>(readInitialPublicTheme)
  const [payload, setPayload] = useState<PublicSharePayload | null>(null)
  const [loading, setLoading] = useState(true)
  const [errorMsg, setErrorMsg] = useState('')
  const [passInput, setPassInput] = useState('')
  const [unlocking, setUnlocking] = useState(false)
  const [autoUnlocked, setAutoUnlocked] = useState(false)

  const [answers, setAnswers] = useState<Record<string, QuestionAnswer>>({})
  const [nickname, setNickname] = useState('')
  const [note, setNote] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [noticeText, setNoticeText] = useState('')
  const [focusedPreviewByQ, setFocusedPreviewByQ] = useState<Record<string, string>>({})

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme)
    document.documentElement.style.colorScheme = theme === 'darkroom' ? 'dark' : 'light'
    try {
      localStorage.setItem('askify-share:theme', theme)
    } catch {
      // ignore
    }
  }, [theme])

  const loadShare = useCallback(
    async (countVisit: boolean) => {
      if (!code) {
        setErrorMsg(t('share.publicNotFound'))
        setLoading(false)
        return
      }
      setLoading(true)
      setErrorMsg('')
      try {
        const hashCode =
          typeof window !== 'undefined' ? extractPasscodeFromHash(window.location.hash) : ''
        if (hashCode) {
          try {
            await unlockPublicShare(code, hashCode)
            setAutoUnlocked(true)
            window.history.replaceState(null, '', window.location.pathname + window.location.search)
          } catch {
            // 如果直达码失效则退回手动输入提取码门禁
          }
        }
        const data = await fetchPublicShare(code, countVisit)
        setPayload(data)
        if (data.my_vote?.answers) {
          setAnswers(data.my_vote.answers)
        }
        if (data.my_vote?.voter_label) {
          setNickname(data.my_vote.voter_label)
        }
        if (data.my_vote?.note) {
          setNote(data.my_vote.note)
        }
      } catch (err: unknown) {
        setErrorMsg(err instanceof Error ? err.message : t('share.publicNotFound'))
      } finally {
        setLoading(false)
      }
    },
    [code, t],
  )

  useEffect(() => {
    void loadShare(true)
  }, [loadShare])

  const handleUnlockSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!passInput.trim() || unlocking) {
      return
    }
    setUnlocking(true)
    setErrorMsg('')
    try {
      await unlockPublicShare(code, passInput.trim())
      setPassInput('')
      await loadShare(true)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Unlock failed')
    } finally {
      setUnlocking(false)
    }
  }

  const toggleSelect = (qId: string, optionKey: string, multi: boolean) => {
    setFocusedPreviewByQ((prev) => ({ ...prev, [qId]: optionKey }))
    setAnswers((prev) => {
      const cur = prev[qId] ?? { selected: [] }
      const curList = cur.selected ?? []
      let nextList: string[]
      if (multi) {
        nextList = curList.includes(optionKey)
          ? curList.filter((k) => k !== optionKey)
          : [...curList, optionKey]
      } else {
        nextList = [optionKey]
      }
      return {
        ...prev,
        [qId]: { ...cur, selected: nextList },
      }
    })
  }

  const handleSubmitVote = async () => {
    if (!payload || submitting) {
      return
    }
    const hasAnyPick = Object.values(answers).some((a) => (a.selected?.length ?? 0) > 0)
    if (!hasAnyPick && !note.trim()) {
      setErrorMsg(t('share.publicSelectHint'))
      return
    }
    setSubmitting(true)
    setErrorMsg('')
    setNoticeText('')
    try {
      const res = await submitPublicShareVote(code, {
        answers,
        voter_label: nickname.trim(),
        note: note.trim(),
        device_fp: collectLightweightDeviceFingerprint(),
      })
      setPayload((prev) =>
        prev
          ? {
              ...prev,
              share: {
                ...prev.share,
                inactive_reason: res.link_locked ? 'locked' : prev.share.inactive_reason,
              },
              summary: res.summary,
              my_vote: res.vote,
            }
          : prev,
      )
      if (payload.share.mode === 'signoff') {
        setNoticeText(t('share.publicSignoffDone'))
      } else {
        setNoticeText(
          res.updated_existing ? t('share.publicUpdatedToast') : t('share.publicSubmittedToast'),
        )
      }
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Submit failed')
    } finally {
      setSubmitting(false)
    }
  }

  const share = payload?.share
  const item = payload?.item
  const artifact = payload?.artifact
  const compareBundle = payload?.compare
  const taskBundle = payload?.task
  const isSignoff = share?.mode === 'signoff'
  const isViewOnly = share?.mode === 'view'
  const signoffBadgeText = (share?.signoff_label || '').trim() || t('share.defaultSignoffLabel')
  const isLockedDone = share?.inactive_reason === 'locked'
  const isHardInactive = Boolean(share?.inactive_reason && share.inactive_reason !== 'locked')
  const wideStage = Boolean(artifact || compareBundle || taskBundle)
  const mySelectedKeys = useMemo(
    () => Object.values(payload?.my_vote?.answers ?? answers).flatMap((a) => a.selected ?? []),
    [answers, payload?.my_vote?.answers],
  )

  const headerBadgeText = useMemo(() => {
    if (!share) return ''
    if (share.target_kind === 'artifact') return t('share.publicArtifactBadge')
    if (share.target_kind === 'compare') return t('share.publicCompareBadge')
    if (share.target_kind === 'task') return t('share.publicTaskBadge')
    if (share.mode === 'signoff') return t('share.publicSignoffBadge', { label: signoffBadgeText })
    if (share.mode === 'view') return t('share.publicReadonlyBadge')
    return t('share.publicVoteBadge')
  }, [share, signoffBadgeText, t])

  // 单 HTML/URL 产物只读分享：默认无壳全幅直出 + 顶部居中 HUD（可切 36px 精简顶条外壳），不影响 Ask/对比/任务页
  const isFullbleedHtmlArtifact = Boolean(
    !loading &&
      share &&
      !item &&
      artifact &&
      !isHardInactive &&
      share.unlocked &&
      (artifact.kind.toLowerCase() === 'html' || artifact.kind.toLowerCase() === 'url') &&
      Boolean(artifact.media.url || artifact.media.content),
  )

  if (isFullbleedHtmlArtifact && artifact && share) {
    return (
      <PublicHtmlArtifactStage
        artifact={artifact}
        initialShell={share.shell === 'slim' ? 'slim' : 'frameless'}
        theme={theme}
        onThemeChange={setTheme}
        autoUnlocked={autoUnlocked}
      />
    )
  }

  return (
    <div
      className="min-h-screen px-4 py-6 sm:px-6"
      style={{ background: 'var(--askify-ground)', color: 'var(--askify-text)' }}
    >
      <div className={`mx-auto ${wideStage ? 'max-w-5xl' : 'max-w-3xl'} space-y-4`}>
        {/* 顶栏：极简品牌标识 + 三套主题切换 */}
        <header className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <img src="/favicon.svg" alt="askify" className="h-6 w-6" />
            <span className="text-sm font-bold tracking-tight">askify</span>
            {share && (
              <span
                className="rounded-full px-2.5 py-0.5 text-xs font-semibold"
                style={{
                  background: isSignoff ? 'var(--askify-warning-bg)' : 'var(--askify-accent-soft)',
                  color: isSignoff ? 'var(--askify-warning)' : 'var(--askify-accent)',
                }}
              >
                {headerBadgeText}
              </span>
            )}
          </div>
          <div
            className="inline-flex rounded-full border p-0.5 text-xs"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            {(['sepia', 'sheet', 'darkroom'] as const).map((th) => {
              const labelKey =
                th === 'sepia'
                  ? 'share.publicThemeWarm'
                  : th === 'sheet'
                    ? 'share.publicThemeLight'
                    : 'share.publicThemeDark'
              const active = theme === th
              return (
                <button
                  key={th}
                  type="button"
                  onClick={() => setTheme(th)}
                  className="rounded-full px-2.5 py-0.5 transition-colors"
                  style={{
                    background: active ? 'var(--askify-accent)' : 'transparent',
                    color: active ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                    fontWeight: active ? 600 : 400,
                  }}
                >
                  {t(labelKey)}
                </button>
              )
            })}
          </div>
        </header>

        {loading && (
          <div
            className="rounded-2xl border p-8 text-center text-sm"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-muted)',
            }}
          >
            …
          </div>
        )}

        {!loading && !payload && (
          <div
            className="rounded-2xl border p-8 text-center"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            <h1 className="text-base font-semibold">{t('share.publicNotFound')}</h1>
            {errorMsg && (
              <p className="mt-2 text-xs" style={{ color: 'var(--askify-negative)' }}>
                {errorMsg}
              </p>
            )}
          </div>
        )}

        {!loading && share && isHardInactive && (
          <div
            className="rounded-2xl border p-8 text-center"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            <h1 className="text-lg font-semibold">{t('share.publicInactiveTitle')}</h1>
            <p className="mt-2 text-sm" style={{ color: 'var(--askify-muted)' }}>
              {t('share.publicInactiveDesc', { reason: share.inactive_reason })}
            </p>
          </div>
        )}

        {/* 提取码门禁 */}
        {!loading && share && !isHardInactive && share.has_passcode && !share.unlocked && (
          <form
            onSubmit={(e) => void handleUnlockSubmit(e)}
            className="mx-auto max-w-md rounded-2xl border p-6 text-center shadow-sm"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            <div
              className="mx-auto mb-3 inline-flex h-10 w-10 items-center justify-center rounded-full"
              style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
            >
              <Lock className="h-5 w-5" />
            </div>
            <h1 className="text-base font-semibold">{t('share.publicGateTitle')}</h1>
            <p className="mt-1.5 text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('share.publicGateDesc')}
            </p>
            <div className="mt-4 flex gap-2">
              <input
                type="text"
                value={passInput}
                onChange={(e) => setPassInput(e.target.value)}
                placeholder={t('share.publicGatePlaceholder')}
                className="font-mono-tabular h-9 flex-1 rounded-lg border px-3 text-sm outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              />
              <button
                type="submit"
                disabled={unlocking || !passInput.trim()}
                className="h-9 rounded-lg px-4 text-sm font-semibold disabled:opacity-50"
                style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
              >
                {t('share.publicGateSubmit')}
              </button>
            </div>
            {errorMsg && (
              <p className="mt-2.5 text-xs" style={{ color: 'var(--askify-negative)' }}>
                {errorMsg}
              </p>
            )}
          </form>
        )}

        {/* 已解锁主体：单产物 / 对比快照 / 任务决策流只读展示 */}
        {!loading &&
          share &&
          !item &&
          (artifact || compareBundle || taskBundle) &&
          !isHardInactive &&
          share.unlocked && (
            <div
              className="space-y-5 rounded-2xl border p-5 shadow-sm sm:p-6"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              {autoUnlocked && (
                <div
                  className="flex items-center gap-2 rounded-lg px-3 py-2 text-xs font-medium"
                  style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
                >
                  <ShieldCheck className="h-4 w-4 shrink-0" />
                  <span>{t('share.publicAutoUnlocked')}</span>
                </div>
              )}
              {artifact && <PublicArtifactView artifact={artifact} />}
              {compareBundle && <PublicCompareView bundle={compareBundle} />}
              {taskBundle && (
                <PublicTaskView
                  task={taskBundle}
                  renderBars={(sum) => <ShareMagazineBars summary={sum} />}
                />
              )}
            </div>
          )}

        {/* 已解锁主体：Ask 投票 / 拍板 / 历史只读复盘 */}
        {!loading && share && item && !isHardInactive && share.unlocked && (
          <div
            className="space-y-5 rounded-2xl border p-5 shadow-sm sm:p-6"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            {autoUnlocked && (
              <div
                className="flex items-center gap-2 rounded-lg px-3 py-2 text-xs font-medium"
                style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
              >
                <ShieldCheck className="h-4 w-4 shrink-0" />
                <span>{t('share.publicAutoUnlocked')}</span>
              </div>
            )}

            <div>
              <h1 className="text-xl font-bold leading-snug">{item.title}</h1>
              {item.summary && (
                <p
                  className="mt-2 whitespace-pre-wrap text-sm leading-relaxed"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {item.summary}
                </p>
              )}
            </div>

            {/* 顶层对比图 */}
            {item.compare && (item.compare.before || item.compare.after) && (
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                {item.compare.before && (
                  <PublicMediaCard
                    asset={{
                      ...item.compare.before,
                      label: item.compare.before.label || t('share.publicBeforeLabel'),
                    }}
                  />
                )}
                {item.compare.after && (
                  <PublicMediaCard
                    asset={{
                      ...item.compare.after,
                      label: item.compare.after.label || t('share.publicAfterLabel'),
                    }}
                  />
                )}
              </div>
            )}

            {/* 顶层附件 */}
            {item.attachments && item.attachments.length > 0 && (
              <div className="space-y-3">
                {item.attachments.map((att) => (
                  <PublicMediaCard key={att.asset_id || att.url || att.label} asset={att} />
                ))}
              </div>
            )}

            {/* 历史 Ask 结案结论 ADR 复盘卡 */}
            {isViewOnly && item.decision && <PublicDecisionRecapCard decision={item.decision} />}

            {/* 拍板已锁定只读横幅 */}
            {isLockedDone && (
              <div
                className="rounded-xl border p-3.5 text-sm"
                style={{
                  borderColor: 'var(--askify-warning)',
                  background: 'var(--askify-warning-bg)',
                  color: 'var(--askify-warning)',
                }}
              >
                <div className="font-semibold">{t('share.publicSignoffDone')}</div>
                <div className="mt-0.5 text-xs opacity-90">
                  {t('share.publicSignoffLockedHint')}
                </div>
              </div>
            )}

            {/* 问题与选项列表（只读复盘模式禁用选择交互，仅展示候选与预览） */}
            {!isLockedDone &&
              (item.questions ?? []).map((q) => {
                const selected = answers[q.id]?.selected ?? []
                const focusedKey = focusedPreviewByQ[q.id] ?? selected[0] ?? q.options?.[0]?.key
                const focusedOpt = q.options?.find((o) => o.key === focusedKey)
                return (
                  <div key={q.id} className="space-y-3">
                    {(item.questions?.length ?? 0) > 1 && (
                      <h2 className="text-base font-semibold">{q.question}</h2>
                    )}
                    <div className="space-y-2">
                      {(q.options ?? []).map((opt) => {
                        const isPicked = !isViewOnly && selected.includes(opt.key)
                        const isFocused = focusedKey === opt.key
                        return (
                          <button
                            key={opt.key}
                            type="button"
                            onClick={() => {
                              if (isViewOnly) {
                                setFocusedPreviewByQ((prev) => ({ ...prev, [q.id]: opt.key }))
                              } else {
                                toggleSelect(q.id, opt.key, Boolean(q.multi_select))
                              }
                            }}
                            className="flex w-full items-start justify-between gap-3 rounded-xl border px-3.5 py-3 text-left transition-colors"
                            style={{
                              borderColor:
                                isPicked || (isViewOnly && isFocused)
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-border)',
                              background: isPicked
                                ? 'var(--askify-accent-soft)'
                                : 'var(--askify-raised)',
                            }}
                          >
                            <div className="min-w-0 flex-1">
                              <div className="flex flex-wrap items-center gap-2 text-sm font-semibold">
                                <span>{opt.label}</span>
                                {opt.recommended && (
                                  <span
                                    className="rounded-full px-2 py-0.5 text-[0.7rem] font-medium"
                                    style={{
                                      background: 'var(--askify-accent-soft)',
                                      color: 'var(--askify-accent)',
                                    }}
                                  >
                                    {t('share.publicRecommendedBadge')}
                                  </span>
                                )}
                              </div>
                              {opt.desc && (
                                <p
                                  className="mt-1 text-xs"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  {opt.desc}
                                </p>
                              )}
                            </div>
                            <span
                              className="mt-0.5 inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full border"
                              style={{
                                borderColor: isPicked
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-control)',
                                background: isPicked ? 'var(--askify-accent)' : 'transparent',
                                color: 'var(--askify-accent-fg)',
                              }}
                            >
                              {isPicked && <Check className="h-3.5 w-3.5" />}
                            </span>
                          </button>
                        )
                      })}
                    </div>

                    {/* 当前聚焦选项的富媒体预览 */}
                    {focusedOpt?.previews && focusedOpt.previews.length > 0 && (
                      <div className="space-y-2.5 pt-1">
                        {focusedOpt.previews.map((pv) => (
                          <PublicMediaCard key={pv.asset_id || pv.url || pv.label} asset={pv} />
                        ))}
                      </div>
                    )}
                  </div>
                )
              })}

            {/* 清晰标注的可选称呼与建议（不预填假文字） */}
            {!isLockedDone && share.mode !== 'view' && (
              <div
                className="space-y-3 rounded-xl border p-4"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
              >
                <div className="text-xs font-semibold" style={{ color: 'var(--askify-text)' }}>
                  {t('share.publicOptionalSection')}
                </div>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-[180px_1fr]">
                  <div>
                    <label
                      htmlFor="share-guest-nickname"
                      className="mb-1 block text-xs font-medium"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t('share.publicNicknameLabel')}
                    </label>
                    <input
                      id="share-guest-nickname"
                      type="text"
                      value={nickname}
                      onChange={(e) => setNickname(e.target.value)}
                      placeholder={t('share.publicNicknamePlaceholder')}
                      className="h-9 w-full rounded-lg border px-3 text-sm outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </div>
                  <div>
                    <label
                      htmlFor="share-guest-note"
                      className="mb-1 block text-xs font-medium"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t('share.publicNoteLabel')}
                    </label>
                    <input
                      id="share-guest-note"
                      type="text"
                      value={note}
                      onChange={(e) => setNote(e.target.value)}
                      placeholder={t('share.publicNotePlaceholder')}
                      className="h-9 w-full rounded-lg border px-3 text-sm outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </div>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                  <div className="text-xs">
                    {errorMsg && (
                      <span style={{ color: 'var(--askify-negative)' }}>{errorMsg}</span>
                    )}
                    {!errorMsg && noticeText && (
                      <span style={{ color: 'var(--askify-positive)' }}>{noticeText}</span>
                    )}
                  </div>
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={() => void handleSubmitVote()}
                    className="h-9 rounded-lg px-4 text-sm font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
                    style={{
                      background: isSignoff ? 'var(--askify-warning)' : 'var(--askify-accent)',
                      color: '#ffffff',
                    }}
                  >
                    {submitting
                      ? t('share.publicSubmitting')
                      : isSignoff
                        ? t('share.publicSubmitSignoff')
                        : payload.my_vote
                          ? t('share.publicUpdateVote')
                          : t('share.publicSubmitVote')}
                  </button>
                </div>
              </div>
            )}

            {/* 杂志进度条揭晓结果 */}
            {payload.summary && (
              <div
                className="space-y-3 border-t pt-4"
                style={{ borderColor: 'var(--askify-border)' }}
              >
                <div className="text-sm font-semibold">
                  {t('share.publicRevealHeading', { total: payload.summary.total_votes })}
                </div>
                <ShareMagazineBars summary={payload.summary} highlightKeys={mySelectedKeys} />
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
