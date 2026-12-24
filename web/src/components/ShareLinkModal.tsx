import { Check, Copy, Download, Link2, QrCode, RotateCcw, Share2, Trash2, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { copyToClipboard } from '../lib/clipboard'
import {
  buildDirectShareUrl,
  createShareLink,
  fetchAllShares,
  fetchItemShares,
  renderQrCodeSvg,
  renewShareLink,
  revokeShareLink,
  type ShareLinkRecord,
  type ShareMode,
  type ShareShell,
  type ShareTargetKind,
  type ShareVoteSummary,
} from '../lib/share'
import {
  getCachedShareDefaults,
  matchShareDefaultsPreset,
  normalizeShareDefaults,
  resolveShareLimitsForMode,
  subscribeShareDefaults,
} from '../lib/shareDefaults'
import type { ShareDefaultsConfig } from '../lib/types'
import { ShareMaxVisitsPicker, ShareTtlPicker } from './SharePolicyControls'

export interface ShareLinkModalProps {
  itemId?: string
  itemTitle?: string
  targetKind?: ShareTargetKind
  targetId?: string
  targetTitle?: string
  compareArtifactIds?: string[]
  defaultMode?: ShareMode
  readonlyOnly?: boolean
  showDecisionToggle?: boolean
  shareDefaults?: ShareDefaultsConfig | null
  onClose: () => void
  onChanged?: (summary: ShareVoteSummary) => void
}

function resolveLinkStatusKey(link: ShareLinkRecord) {
  if (link.revoked_at) return 'share.statusRevoked'
  if (link.locked_at) return 'share.statusLocked'
  if (link.expires_at && new Date(link.expires_at).getTime() < Date.now()) {
    return 'share.statusExpired'
  }
  if (link.max_visits > 0 && link.visit_count >= link.max_visits) {
    return 'share.statusExhausted'
  }
  return 'share.statusActive'
}

export function ShareLinkModal({
  itemId,
  itemTitle,
  targetKind = 'ask',
  targetId,
  targetTitle,
  compareArtifactIds,
  defaultMode,
  readonlyOnly = false,
  showDecisionToggle = false,
  shareDefaults: shareDefaultsProp,
  onClose,
  onChanged,
}: ShareLinkModalProps) {
  const { t } = useTranslation()
  const resolvedTargetId = (targetId ?? itemId ?? '').trim()
  const resolvedTitle = (targetTitle ?? itemTitle ?? '').trim()
  const isForcedReadonly = readonlyOnly || targetKind === 'artifact' || targetKind === 'compare'
  const initialMode: ShareMode = isForcedReadonly
    ? 'view'
    : (defaultMode ?? (targetKind === 'task' ? 'view' : 'vote'))

  const [defaults, setDefaults] = useState<ShareDefaultsConfig>(() =>
    shareDefaultsProp ? normalizeShareDefaults(shareDefaultsProp) : getCachedShareDefaults(),
  )
  const initialLimits = resolveShareLimitsForMode(initialMode, defaults)

  const [mode, setMode] = useState<ShareMode>(initialMode)
  const [shell, setShell] = useState<ShareShell>('frameless')
  const [customTitle, setCustomTitle] = useState('')
  const [includeDecision, setIncludeDecision] = useState(defaults.include_decision)
  const [signoffLabel, setSignoffLabel] = useState(defaults.signoff_label ?? '')
  const [usePasscode, setUsePasscode] = useState(defaults.use_passcode)
  const [passcode, setPasscode] = useState('')
  const [oneTimeLock, setOneTimeLock] = useState(defaults.one_time_lock)
  const [delegateDecision, setDelegateDecision] = useState(defaults.delegate_decision)
  const [showBeforeVote, setShowBeforeVote] = useState(defaults.show_results_before_vote)
  const [maxVisits, setMaxVisits] = useState(initialLimits.maxVisits)
  const [ttlSeconds, setTtlSeconds] = useState(initialLimits.ttlSeconds)

  // 记录用户是否已在本次弹窗内手动改动过次数或有效期，未手动改动时切换模式自动按模式组同步默认值
  const visitsTouchedRef = useRef(false)
  const ttlTouchedRef = useRef(false)

  useEffect(() => {
    if (shareDefaultsProp) {
      setDefaults(normalizeShareDefaults(shareDefaultsProp))
      return
    }
    return subscribeShareDefaults((next) => {
      setDefaults(next)
    })
  }, [shareDefaultsProp])

  const activePresetId = useMemo(() => matchShareDefaultsPreset(defaults), [defaults])

  const handleModeChange = (nextMode: ShareMode) => {
    setMode(nextMode)
    const nextLimits = resolveShareLimitsForMode(nextMode, defaults)
    if (!visitsTouchedRef.current) {
      setMaxVisits(nextLimits.maxVisits)
    }
    if (!ttlTouchedRef.current) {
      setTtlSeconds(nextLimits.ttlSeconds)
    }
  }

  const [links, setLinks] = useState<ShareLinkRecord[]>([])
  const [justCreated, setJustCreated] = useState<ShareLinkRecord | null>(null)
  const [qrTargetUrl, setQrTargetUrl] = useState<string>('')
  const [creating, setCreating] = useState(false)
  const [errorMsg, setErrorMsg] = useState('')
  const [copiedMsg, setCopiedMsg] = useState('')

  const reload = useCallback(async () => {
    try {
      if (targetKind === 'ask' && resolvedTargetId) {
        const res = await fetchItemShares(resolvedTargetId)
        setLinks(res.shares ?? [])
        onChanged?.(res.summary)
      } else {
        const res = await fetchAllShares({
          target_kind: targetKind,
          target_id: targetKind === 'compare' ? undefined : resolvedTargetId,
        })
        setLinks(res.shares ?? [])
      }
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Load failed')
    }
  }, [targetKind, resolvedTargetId, onChanged])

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

  const copyText = async (text: string, label?: string) => {
    const ok = await copyToClipboard(text)
    if (!ok) return
    setCopiedMsg(label || t('share.copiedToast'))
    window.setTimeout(() => setCopiedMsg(''), 1600)
  }

  const handleCreate = async () => {
    if (creating) return
    setCreating(true)
    setErrorMsg('')
    try {
      const effectiveMode: ShareMode = isForcedReadonly ? 'view' : mode
      const created = await createShareLink({
        target_kind: targetKind,
        target_id: targetKind === 'compare' ? undefined : resolvedTargetId,
        title: customTitle.trim() || undefined,
        compare_artifact_ids: targetKind === 'compare' ? compareArtifactIds : undefined,
        include_decision: effectiveMode === 'view' ? includeDecision : undefined,
        mode: effectiveMode,
        shell: targetKind === 'artifact' ? shell : undefined,
        signoff_label: effectiveMode === 'signoff' ? signoffLabel.trim() : undefined,
        passcode: usePasscode ? passcode.trim() : undefined,
        auto_passcode: usePasscode && !passcode.trim(),
        max_visits: maxVisits,
        ttl_seconds: ttlSeconds,
        one_time_lock: effectiveMode === 'signoff' ? oneTimeLock : false,
        delegate_decision: effectiveMode === 'signoff' && delegateDecision,
        show_results_before_vote: effectiveMode !== 'view' && showBeforeVote,
      })
      const direct = created.direct_url || buildDirectShareUrl(created.share_url, created.passcode)
      setJustCreated({ ...created, direct_url: direct })
      setQrTargetUrl(direct)
      await reload()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Create failed')
    } finally {
      setCreating(false)
    }
  }

  const handleRenew = async (link: ShareLinkRecord) => {
    try {
      const limits = resolveShareLimitsForMode(link.mode, defaults)
      await renewShareLink(link.id, {
        ttl_seconds: limits.ttlSeconds,
        max_visits: limits.maxVisits,
        unlock: true,
      })
      setCopiedMsg(t('share.renewedToast'))
      window.setTimeout(() => setCopiedMsg(''), 1600)
      await reload()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Renew failed')
    }
  }

  const handleRevoke = async (shareId: string) => {
    try {
      await revokeShareLink(shareId)
      setCopiedMsg(t('share.revokedToast'))
      window.setTimeout(() => setCopiedMsg(''), 1600)
      await reload()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : 'Revoke failed')
    }
  }

  const qrSvg = useMemo(() => (qrTargetUrl ? renderQrCodeSvg(qrTargetUrl) : ''), [qrTargetUrl])

  const handleDownloadQr = () => {
    if (!qrSvg) return
    const blob = new Blob([qrSvg], { type: 'image/svg+xml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `askify-share-${resolvedTargetId || targetKind}.svg`
    a.click()
    URL.revokeObjectURL(url)
  }

  return (
    <div
      data-motion-surface="modal-backdrop"
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      style={{ background: 'rgba(10, 12, 16, 0.56)' }}
      role="dialog"
      aria-modal="true"
      aria-label={t('share.modalTitle')}
    >
      <div
        data-motion-surface="modal-panel"
        className="flex max-h-[88vh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border shadow-2xl"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div
          className="flex items-center justify-between gap-2 border-b px-5 py-3.5"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2 text-sm font-semibold">
              <Share2 className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
              <span>{t('share.modalTitle')}</span>
              <span
                className="rounded-full border px-2 py-0.2 text-[0.68rem] font-medium"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
                title={t('share.policyBadgeHint')}
              >
                {activePresetId === 'custom'
                  ? t('settingsView.shareDefaults.presetCustomBadge')
                  : t(`settingsView.shareDefaults.presets.${activePresetId}.title`)}
              </span>
            </div>
            <div className="truncate text-xs" style={{ color: 'var(--askify-muted)' }}>
              {resolvedTitle}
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

        <div className="space-y-4 overflow-y-auto p-5 text-xs">
          {/* 模式切换：只读提示条 vs 投票/拍板/只读三模式 */}
          {isForcedReadonly ? (
            <div
              className="rounded-xl border px-3 py-2.5 text-xs font-medium"
              style={{
                borderColor: 'var(--askify-accent)',
                background: 'var(--askify-accent-soft)',
                color: 'var(--askify-accent)',
              }}
            >
              {t('share.readonlyModeBanner')}
            </div>
          ) : (
            <div>
              <div className="mb-1.5 font-semibold" style={{ color: 'var(--askify-muted)' }}>
                {t('share.modeLabel')}
              </div>
              <div
                className="grid grid-cols-3 gap-1.5 rounded-lg border p-1"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
              >
                {(['vote', 'signoff', 'view'] as const).map((m) => {
                  const active = mode === m
                  const labelKey =
                    m === 'vote'
                      ? 'share.modeVote'
                      : m === 'signoff'
                        ? 'share.modeSignoff'
                        : 'share.modeView'
                  return (
                    <button
                      key={m}
                      type="button"
                      onClick={() => handleModeChange(m)}
                      className="rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors"
                      style={{
                        background: active ? 'var(--askify-accent)' : 'transparent',
                        color: active ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                      }}
                    >
                      {t(labelKey)}
                    </button>
                  )
                })}
              </div>
            </div>
          )}

          {/* 自定义公开标题（特别适合对比快照与产物分享） */}
          {(targetKind === 'compare' || targetKind === 'artifact') && (
            <div>
              <label
                htmlFor="share-custom-title"
                className="mb-1 block font-medium"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('share.customTitleLabel')}
              </label>
              <input
                id="share-custom-title"
                type="text"
                value={customTitle}
                onChange={(e) => setCustomTitle(e.target.value)}
                placeholder={resolvedTitle || t('share.customTitlePlaceholder')}
                className="h-8 w-full rounded-lg border px-2.5 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              />
            </div>
          )}

          {/* HTML 产物展示外壳选择（默认无壳 + 顶部居中 HUD，可选 36px 精简顶条外壳） */}
          {targetKind === 'artifact' && (
            <div>
              <div className="mb-1.5 font-semibold" style={{ color: 'var(--askify-muted)' }}>
                {t('share.shellLabel')}
              </div>
              <div
                className="grid grid-cols-2 gap-1.5 rounded-lg border p-1"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
              >
                {(['frameless', 'slim'] as const).map((sh) => {
                  const active = shell === sh
                  return (
                    <button
                      key={sh}
                      type="button"
                      onClick={() => setShell(sh)}
                      className="rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors"
                      style={{
                        background: active ? 'var(--askify-accent)' : 'transparent',
                        color: active ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                      }}
                    >
                      {sh === 'frameless' ? t('share.shellFrameless') : t('share.shellSlim')}
                    </button>
                  )
                })}
              </div>
              <p className="mt-1 text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                {shell === 'frameless' ? t('share.shellFramelessHint') : t('share.shellSlimHint')}
              </p>
            </div>
          )}

          {(mode === 'view' || showDecisionToggle) &&
            (targetKind === 'ask' || targetKind === 'task') && (
              <label className="flex cursor-pointer items-center justify-between gap-2 rounded-xl border p-3">
                <span>{t('share.includeDecisionToggle')}</span>
                <input
                  type="checkbox"
                  checked={includeDecision}
                  onChange={(e) => setIncludeDecision(e.target.checked)}
                />
              </label>
            )}

          {mode === 'signoff' && (
            <div
              className="space-y-2.5 rounded-xl border p-3"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div>
                <label
                  htmlFor="share-signoff-label"
                  className="mb-1 block font-medium"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('share.signoffLabelField')}
                </label>
                <input
                  id="share-signoff-label"
                  type="text"
                  value={signoffLabel}
                  onChange={(e) => setSignoffLabel(e.target.value)}
                  placeholder={t('share.signoffLabelPlaceholder')}
                  className="h-8 w-full rounded-lg border px-2.5 text-xs outline-none"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                />
              </div>

              <label className="flex cursor-pointer items-start justify-between gap-2">
                <div>
                  <div className="font-medium">{t('share.oneTimeLock')}</div>
                  <div className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                    {t('share.oneTimeLockHint')}
                  </div>
                </div>
                <input
                  type="checkbox"
                  checked={oneTimeLock}
                  onChange={(e) => setOneTimeLock(e.target.checked)}
                  className="mt-0.5"
                />
              </label>

              <label className="flex cursor-pointer items-start justify-between gap-2">
                <div>
                  <div className="font-medium">{t('share.delegateDecision')}</div>
                  <div className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                    {t('share.delegateDecisionHint')}
                  </div>
                </div>
                <input
                  type="checkbox"
                  checked={delegateDecision}
                  onChange={(e) => setDelegateDecision(e.target.checked)}
                  className="mt-0.5"
                />
              </label>
            </div>
          )}

          {/* 可选提取码（默认关闭；开启后默认自动生成 4 位网盘风格提取码） */}
          <div
            className="space-y-2 rounded-xl border p-3"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
          >
            <label className="flex cursor-pointer items-start justify-between gap-2">
              <div>
                <div className="font-medium">{t('share.usePasscode')}</div>
                <div className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                  {t('share.usePasscodeHint')}
                </div>
              </div>
              <input
                type="checkbox"
                checked={usePasscode}
                onChange={(e) => setUsePasscode(e.target.checked)}
                className="mt-0.5"
              />
            </label>
            {usePasscode && (
              <div>
                <label
                  htmlFor="share-passcode-input"
                  className="mb-1 block font-medium"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('share.passcodeField')}
                </label>
                <input
                  id="share-passcode-input"
                  type="text"
                  value={passcode}
                  onChange={(e) => setPasscode(e.target.value)}
                  placeholder={t('share.passcodePlaceholder')}
                  className="font-mono-tabular h-8 w-full rounded-lg border px-2.5 text-xs outline-none"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                />
              </div>
            )}
          </div>

          <div
            className="space-y-3 rounded-xl border p-3"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
          >
            <ShareMaxVisitsPicker
              idPrefix="modal-share-visits"
              label={t('share.maxVisitsLabel')}
              value={maxVisits}
              onChange={(v) => {
                visitsTouchedRef.current = true
                setMaxVisits(v)
              }}
            />
            <div className="border-t pt-2.5" style={{ borderColor: 'var(--askify-border)' }}>
              <ShareTtlPicker
                idPrefix="modal-share-ttl"
                label={t('share.ttlLabel')}
                value={ttlSeconds}
                onChange={(v) => {
                  ttlTouchedRef.current = true
                  setTtlSeconds(v)
                }}
              />
            </div>
          </div>

          {!isForcedReadonly && mode !== 'view' && (
            <label className="flex cursor-pointer items-center justify-between gap-2">
              <span>{t('share.showBeforeVote')}</span>
              <input
                type="checkbox"
                checked={showBeforeVote}
                onChange={(e) => setShowBeforeVote(e.target.checked)}
              />
            </label>
          )}

          <div className="flex items-center justify-between gap-2">
            <div className="text-xs">
              {errorMsg && <span style={{ color: 'var(--askify-negative)' }}>{errorMsg}</span>}
              {!errorMsg && copiedMsg && (
                <span
                  className="inline-flex items-center gap-1"
                  style={{ color: 'var(--askify-positive)' }}
                >
                  <Check className="h-3.5 w-3.5" />
                  {copiedMsg}
                </span>
              )}
            </div>
            <button
              type="button"
              disabled={creating}
              onClick={() => void handleCreate()}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg px-4 text-xs font-semibold hover:opacity-90 disabled:opacity-50"
              style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
            >
              <Link2 className="h-3.5 w-3.5" />
              <span>{creating ? t('share.creatingBtn') : t('share.createBtn')}</span>
            </button>
          </div>

          {/* 刚刚生成的链接 + 免输直达复制 + 本地 SVG 二维码 */}
          {justCreated && (
            <div
              className="space-y-2.5 rounded-xl border p-3.5"
              style={{
                borderColor: 'var(--askify-accent)',
                background: 'var(--askify-accent-soft)',
              }}
            >
              <div
                className="flex items-center justify-between gap-2 font-semibold"
                style={{ color: 'var(--askify-accent)' }}
              >
                <span>{t('share.createdTitle')}</span>
                {justCreated.passcode && (
                  <span className="font-mono-tabular">
                    {t('share.passcodeDisplay', { code: justCreated.passcode })}
                  </span>
                )}
              </div>
              <div
                className="font-mono-tabular truncate rounded-lg border px-2.5 py-1.5 text-[0.74rem]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                {justCreated.direct_url || justCreated.share_url}
              </div>
              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={() => void copyText(justCreated.direct_url || justCreated.share_url)}
                  className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-semibold"
                  style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
                >
                  <Copy className="h-3 w-3" />
                  <span>
                    {justCreated.passcode
                      ? t('share.copyDirectBtn')
                      : t('share.copyDirectPlainBtn')}
                  </span>
                </button>
                {justCreated.passcode && (
                  <button
                    type="button"
                    onClick={() =>
                      void copyText(
                        `${justCreated.share_url}\n${t('share.passcodeDisplay', { code: justCreated.passcode })}`,
                      )
                    }
                    className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs font-medium"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <Copy className="h-3 w-3" />
                    <span>{t('share.copySplitBtn')}</span>
                  </button>
                )}
              </div>
            </div>
          )}

          {/* 本地零外链二维码预览 */}
          {qrSvg && (
            <div
              className="flex items-center gap-3.5 rounded-xl border p-3"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div
                className="h-24 w-24 shrink-0 overflow-hidden rounded-lg border bg-white p-1"
                style={{ borderColor: 'var(--askify-border)' }}
                // 纯本地 uqr 算法生成的静态 SVG 路径，不含任何外部或用户 HTML
                // biome-ignore lint/security/noDangerouslySetInnerHtml: local deterministic QR SVG path
                dangerouslySetInnerHTML={{ __html: qrSvg }}
              />
              <div className="min-w-0 flex-1 space-y-2">
                <div className="font-medium">{t('share.qrCaption')}</div>
                <div
                  className="font-mono-tabular truncate text-[0.7rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {qrTargetUrl}
                </div>
                <button
                  type="button"
                  onClick={handleDownloadQr}
                  className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs font-medium"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <Download className="h-3 w-3" />
                  <span>{t('share.downloadQrBtn')}</span>
                </button>
              </div>
            </div>
          )}

          {/* 已创建链接清单 */}
          <div className="space-y-2 border-t pt-3" style={{ borderColor: 'var(--askify-border)' }}>
            <div className="font-semibold" style={{ color: 'var(--askify-muted)' }}>
              {t('share.existingLinksHeading', { count: links.length })}
            </div>
            {links.length === 0 ? (
              <div style={{ color: 'var(--askify-muted)' }}>{t('share.noLinksYet')}</div>
            ) : (
              <div className="space-y-1.5">
                {links.map((l) => {
                  const statusKey = resolveLinkStatusKey(l)
                  const active = statusKey === 'share.statusActive'
                  return (
                    <div
                      key={l.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-mono-tabular font-semibold">{l.id}</span>
                          <span
                            className="rounded-full px-2 py-0.2 text-[0.68rem] font-medium"
                            style={{
                              background: active
                                ? 'var(--askify-accent-soft)'
                                : 'var(--askify-surface)',
                              color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                            }}
                          >
                            {t(statusKey)}
                          </span>
                          <span style={{ color: 'var(--askify-muted)' }}>
                            {l.mode === 'signoff'
                              ? l.signoff_label || t('share.defaultSignoffLabel')
                              : l.mode === 'view'
                                ? t('share.modeView')
                                : t('share.modeVote')}
                          </span>
                          <span
                            className="font-mono-tabular"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            ·{' '}
                            {t('share.centerPvUvInline', {
                              pv: l.analytics?.pv ?? l.visit_count,
                              uv: l.analytics?.uv ?? 0,
                            })}
                          </span>
                        </div>
                      </div>
                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => void copyText(l.share_url)}
                          className="inline-flex h-6 items-center gap-1 rounded border px-2 text-[0.7rem]"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                          }}
                        >
                          <Copy className="h-3 w-3" />
                        </button>
                        <button
                          type="button"
                          onClick={() => setQrTargetUrl(l.share_url)}
                          className="inline-flex h-6 items-center gap-1 rounded border px-2 text-[0.7rem]"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                          }}
                        >
                          <QrCode className="h-3 w-3" />
                        </button>
                        {!l.revoked_at && !active && (
                          <button
                            type="button"
                            title={t('share.renewBtn')}
                            onClick={() => void handleRenew(l)}
                            className="inline-flex h-6 items-center gap-1 rounded border px-2 text-[0.7rem]"
                            style={{
                              borderColor: 'var(--askify-control)',
                              background: 'var(--askify-surface)',
                            }}
                          >
                            <RotateCcw className="h-3 w-3" />
                          </button>
                        )}
                        {active && (
                          <button
                            type="button"
                            onClick={() => void handleRevoke(l.id)}
                            className="inline-flex h-6 items-center gap-1 rounded border px-2 text-[0.7rem]"
                            style={{
                              borderColor: 'var(--askify-border)',
                              color: 'var(--askify-negative)',
                              background: 'var(--askify-surface)',
                            }}
                          >
                            <Trash2 className="h-3 w-3" />
                            <span>{t('share.revokeBtn')}</span>
                          </button>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
