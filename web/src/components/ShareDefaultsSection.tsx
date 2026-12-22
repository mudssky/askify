import { Globe, Lock, ShieldCheck, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  matchShareDefaultsPreset,
  normalizeShareDefaults,
  SHARE_DEFAULTS_PRESETS,
  type ShareDefaultsPreset,
} from '../lib/shareDefaults'
import type { ShareDefaultsConfig } from '../lib/types'
import { ShareMaxVisitsPicker, ShareTtlPicker } from './SharePolicyControls'

export interface ShareDefaultsSectionProps {
  value?: ShareDefaultsConfig | null
  saving?: boolean
  scopeBadge?: React.ReactNode
  onChange: (next: ShareDefaultsConfig, toastMessage?: string) => Promise<void> | void
}

/**
 * 设置页「分享默认策略」区块：
 * 1. 顶部提供 3 套一键场景预设（局域网宽松 / 团队协作平衡 / 公网严格保护），手动微调后自动显示「自定义」徽标；
 * 2. 下方区分「只读分享（产物/历史/对比/任务）」与「互动分享（投票/拍板）」两套默认有效期与访问上限，支持快捷选项与自定义输入。
 */
export function ShareDefaultsSection({
  value,
  saving = false,
  scopeBadge,
  onChange,
}: ShareDefaultsSectionProps) {
  const { t } = useTranslation()
  const cfg = normalizeShareDefaults(value)
  const activePreset = matchShareDefaultsPreset(cfg)
  const [labelDraft, setLabelDraft] = useState(cfg.signoff_label ?? '')

  useEffect(() => {
    setLabelDraft(cfg.signoff_label ?? '')
  }, [cfg.signoff_label])

  const patchConfig = (patch: Partial<ShareDefaultsConfig>, toastMessage?: string) => {
    const next = normalizeShareDefaults({ ...cfg, ...patch })
    void onChange(next, toastMessage)
  }

  const handleApplyPreset = (preset: ShareDefaultsPreset, title: string) => {
    const next = normalizeShareDefaults({
      ...preset.config,
      signoff_label: cfg.signoff_label,
    })
    void onChange(next, t('settingsView.shareDefaults.presetAppliedToast', { preset: title }))
  }

  const presetIcon = (id: ShareDefaultsPreset['id']) => {
    if (id === 'public_strict') {
      return <Lock className="h-3.5 w-3.5 shrink-0" />
    }
    if (id === 'team_balanced') {
      return <Users className="h-3.5 w-3.5 shrink-0" />
    }
    return <Globe className="h-3.5 w-3.5 shrink-0" />
  }

  return (
    <section
      id="sec-share-defaults"
      className="scroll-mt-4 rounded-xl border p-4"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-sm font-semibold">
          <ShieldCheck className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
          <span>{t('settingsView.shareDefaults.title')}</span>
          {scopeBadge}
        </div>
        {activePreset === 'custom' && (
          <span
            className="rounded-full border px-2 py-0.5 text-[0.72rem] font-medium"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
            }}
          >
            {t('settingsView.shareDefaults.presetCustomBadge')}
          </span>
        )}
      </div>

      <p className="mb-3 text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
        {t('settingsView.shareDefaults.desc')}
      </p>

      {/* 1. 三套一键场景预设 */}
      <div className="mb-4 space-y-1.5 text-xs">
        <div className="font-medium" style={{ color: 'var(--askify-muted)' }}>
          {t('settingsView.shareDefaults.presetHeading')}
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          {SHARE_DEFAULTS_PRESETS.map((preset) => {
            const active = activePreset === preset.id
            const title = t(`settingsView.shareDefaults.presets.${preset.id}.title`)
            const desc = t(`settingsView.shareDefaults.presets.${preset.id}.desc`)
            return (
              <button
                key={preset.id}
                type="button"
                disabled={saving}
                onClick={() => handleApplyPreset(preset, title)}
                className="flex flex-col items-start gap-1 rounded-lg border p-2.5 text-left transition-colors disabled:opacity-50"
                style={{
                  borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                  background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                }}
              >
                <div className="flex w-full items-center justify-between gap-1.5">
                  <span
                    className="inline-flex items-center gap-1.5 font-semibold"
                    style={{ color: active ? 'var(--askify-accent)' : 'var(--askify-text)' }}
                  >
                    {presetIcon(preset.id)}
                    <span>{title}</span>
                  </span>
                  {preset.recommended && (
                    <span
                      className="rounded-full px-1.5 py-0.2 text-[0.68rem] font-medium"
                      style={{
                        background: active ? 'var(--askify-accent)' : 'var(--askify-surface)',
                        color: active ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                      }}
                    >
                      {t('settingsView.shareDefaults.presetRecommended')}
                    </span>
                  )}
                </div>
                <span
                  className="text-[0.74rem] leading-snug"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {desc}
                </span>
              </button>
            )
          })}
        </div>
      </div>

      {/* 2. 只读分享 vs 互动分享 独立默认配置 */}
      <div className="grid grid-cols-1 gap-3 text-xs lg:grid-cols-2">
        {/* 只读分享默认 */}
        <div
          className="space-y-3 rounded-xl border p-3"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <div>
            <div className="font-semibold" style={{ color: 'var(--askify-text)' }}>
              {t('settingsView.shareDefaults.readonlyCardTitle')}
            </div>
            <div className="mt-0.5 text-[0.74rem]" style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.shareDefaults.readonlyCardDesc')}
            </div>
          </div>

          <ShareMaxVisitsPicker
            idPrefix="settings-share-readonly-visits"
            label={t('share.maxVisitsLabel')}
            value={cfg.readonly_max_visits}
            disabled={saving}
            onChange={(v) => patchConfig({ readonly_max_visits: v })}
          />

          <ShareTtlPicker
            idPrefix="settings-share-readonly-ttl"
            label={t('share.ttlLabel')}
            value={cfg.readonly_ttl_seconds}
            disabled={saving}
            onChange={(v) => patchConfig({ readonly_ttl_seconds: v })}
          />

          <label
            className="flex cursor-pointer items-center justify-between gap-2 border-t pt-2.5"
            style={{ borderColor: 'var(--askify-border)' }}
          >
            <span>{t('share.includeDecisionToggle')}</span>
            <input
              type="checkbox"
              disabled={saving}
              checked={cfg.include_decision}
              onChange={(e) => patchConfig({ include_decision: e.target.checked })}
            />
          </label>
        </div>

        {/* 互动分享默认（投票 / 拍板） */}
        <div
          className="space-y-3 rounded-xl border p-3"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <div>
            <div className="font-semibold" style={{ color: 'var(--askify-text)' }}>
              {t('settingsView.shareDefaults.interactiveCardTitle')}
            </div>
            <div className="mt-0.5 text-[0.74rem]" style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.shareDefaults.interactiveCardDesc')}
            </div>
          </div>

          <ShareMaxVisitsPicker
            idPrefix="settings-share-interactive-visits"
            label={t('share.maxVisitsLabel')}
            value={cfg.interactive_max_visits}
            disabled={saving}
            onChange={(v) => patchConfig({ interactive_max_visits: v })}
          />

          <ShareTtlPicker
            idPrefix="settings-share-interactive-ttl"
            label={t('share.ttlLabel')}
            value={cfg.interactive_ttl_seconds}
            disabled={saving}
            onChange={(v) => patchConfig({ interactive_ttl_seconds: v })}
          />

          <div
            className="space-y-2 border-t pt-2.5"
            style={{ borderColor: 'var(--askify-border)' }}
          >
            <label className="flex cursor-pointer items-center justify-between gap-2">
              <span>{t('share.oneTimeLock')}</span>
              <input
                type="checkbox"
                disabled={saving}
                checked={cfg.one_time_lock}
                onChange={(e) => patchConfig({ one_time_lock: e.target.checked })}
              />
            </label>
            <label className="flex cursor-pointer items-center justify-between gap-2">
              <span>{t('share.showBeforeVote')}</span>
              <input
                type="checkbox"
                disabled={saving}
                checked={cfg.show_results_before_vote}
                onChange={(e) => patchConfig({ show_results_before_vote: e.target.checked })}
              />
            </label>
            <label className="flex cursor-pointer items-center justify-between gap-2">
              <span>{t('share.delegateDecision')}</span>
              <input
                type="checkbox"
                disabled={saving}
                checked={cfg.delegate_decision}
                onChange={(e) => patchConfig({ delegate_decision: e.target.checked })}
              />
            </label>
          </div>
        </div>
      </div>

      {/* 3. 通用安全与默认拍板标签 */}
      <div
        className="mt-3 grid grid-cols-1 gap-3 rounded-xl border p-3 text-xs sm:grid-cols-2 sm:items-center"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        <label className="flex cursor-pointer items-start justify-between gap-2">
          <div>
            <div className="font-medium">{t('share.usePasscode')}</div>
            <div className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.shareDefaults.passcodeDefaultHint')}
            </div>
          </div>
          <input
            type="checkbox"
            disabled={saving}
            checked={cfg.use_passcode}
            onChange={(e) => patchConfig({ use_passcode: e.target.checked })}
            className="mt-0.5"
          />
        </label>

        <div>
          <label
            htmlFor="settings-share-signoff-label"
            className="mb-1 block font-medium"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('settingsView.shareDefaults.defaultSignoffLabel')}
          </label>
          <input
            id="settings-share-signoff-label"
            type="text"
            disabled={saving}
            value={labelDraft}
            onChange={(e) => setLabelDraft(e.target.value)}
            onBlur={() => {
              const trimmed = labelDraft.trim()
              if (trimmed !== (cfg.signoff_label ?? '')) {
                patchConfig({ signoff_label: trimmed })
              }
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.currentTarget.blur()
              }
            }}
            placeholder={t('share.signoffLabelPlaceholder')}
            className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
        </div>
      </div>
    </section>
  )
}
