import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  composeTtlSeconds,
  decomposeTtlSeconds,
  isQuickMaxVisitsPreset,
  isQuickTtlPreset,
  SHARE_MAX_VISITS_QUICK_PRESETS,
  SHARE_TTL_QUICK_PRESETS,
  type ShareTtlUnit,
} from '../lib/shareDefaults'

export interface ShareTtlPickerProps {
  value: number
  onChange: (nextSeconds: number) => void
  disabled?: boolean
  label?: string
  idPrefix?: string
}

/**
 * 有效期选择器：常用快捷胶囊（1h / 24h / 7d / 30d / 1年 / 永久）+ 可展开的任意自定义时长（数值 + 小时/天/年）。
 */
export function ShareTtlPicker({
  value,
  onChange,
  disabled = false,
  label,
  idPrefix = 'share-ttl',
}: ShareTtlPickerProps) {
  const { t } = useTranslation()
  const valueIsQuick = isQuickTtlPreset(value)
  const [customOpen, setCustomOpen] = useState(!valueIsQuick)
  const decomposed = decomposeTtlSeconds(value)
  const [customAmount, setCustomAmount] = useState<string>(String(decomposed.amount))
  const [customUnit, setCustomUnit] = useState<ShareTtlUnit>(decomposed.unit)

  useEffect(() => {
    if (!isQuickTtlPreset(value)) {
      setCustomOpen(true)
      const next = decomposeTtlSeconds(value)
      setCustomAmount(String(next.amount))
      setCustomUnit(next.unit)
    }
  }, [value])

  const applyCustom = (rawAmount: string, unit: ShareTtlUnit) => {
    const parsed = Number.parseInt(rawAmount, 10)
    if (!Number.isFinite(parsed) || parsed <= 0) {
      return
    }
    onChange(composeTtlSeconds(parsed, unit))
  }

  return (
    <div className="space-y-1.5">
      {label && (
        <div className="font-medium" style={{ color: 'var(--askify-muted)' }}>
          {label}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-1.5">
        {SHARE_TTL_QUICK_PRESETS.map((opt) => {
          const active = !customOpen && value === opt.seconds
          return (
            <button
              key={opt.seconds}
              type="button"
              disabled={disabled}
              onClick={() => {
                setCustomOpen(false)
                onChange(opt.seconds)
              }}
              className="h-7 rounded-md border px-2 text-[0.74rem] font-medium transition-colors disabled:opacity-50"
              style={{
                borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
              }}
            >
              {t(opt.labelKey)}
            </button>
          )
        })}
        <button
          type="button"
          disabled={disabled}
          onClick={() => {
            const nextOpen = !customOpen
            setCustomOpen(nextOpen)
            if (nextOpen) {
              const parts = decomposeTtlSeconds(value > 0 ? value : 14 * 86400)
              setCustomAmount(String(parts.amount))
              setCustomUnit(parts.unit)
              if (value === 0) {
                onChange(composeTtlSeconds(parts.amount, parts.unit))
              }
            }
          }}
          className="h-7 rounded-md border px-2 text-[0.74rem] font-medium transition-colors disabled:opacity-50"
          style={{
            borderColor:
              customOpen || !valueIsQuick ? 'var(--askify-accent)' : 'var(--askify-border)',
            background:
              customOpen || !valueIsQuick ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
            color: customOpen || !valueIsQuick ? 'var(--askify-accent)' : 'var(--askify-muted)',
          }}
        >
          {t('share.customOption')}
        </button>
      </div>

      {(customOpen || !valueIsQuick) && (
        <div className="flex items-center gap-1.5 pt-0.5">
          <input
            id={`${idPrefix}-custom-amount`}
            type="number"
            min={1}
            max={36500}
            step={1}
            disabled={disabled}
            value={customAmount}
            onChange={(e) => {
              const raw = e.target.value
              setCustomAmount(raw)
              applyCustom(raw, customUnit)
            }}
            aria-label={t('share.customTtlAmountAria')}
            className="font-mono-tabular h-7 w-20 rounded-md border px-2 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
          <div
            className="inline-flex rounded-md border p-0.5"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
          >
            {(['hours', 'days', 'years'] as const).map((unit) => {
              const active = customUnit === unit
              const unitKey =
                unit === 'hours'
                  ? 'share.unitHours'
                  : unit === 'days'
                    ? 'share.unitDays'
                    : 'share.unitYears'
              return (
                <button
                  key={unit}
                  type="button"
                  disabled={disabled}
                  onClick={() => {
                    setCustomUnit(unit)
                    applyCustom(customAmount, unit)
                  }}
                  className="rounded px-2 py-0.5 text-[0.72rem] font-medium transition-colors disabled:opacity-50"
                  style={{
                    background: active ? 'var(--askify-accent)' : 'transparent',
                    color: active ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                  }}
                >
                  {t(unitKey)}
                </button>
              )
            })}
          </div>
        </div>
      )}
    </div>
  )
}

export interface ShareMaxVisitsPickerProps {
  value: number
  onChange: (nextVisits: number) => void
  disabled?: boolean
  label?: string
  idPrefix?: string
}

/**
 * 访问次数上限选择器：常用快捷胶囊（不限 / 5 / 10 / 50 / 100）+ 可展开的任意正整数自定义输入。
 */
export function ShareMaxVisitsPicker({
  value,
  onChange,
  disabled = false,
  label,
  idPrefix = 'share-max-visits',
}: ShareMaxVisitsPickerProps) {
  const { t } = useTranslation()
  const valueIsQuick = isQuickMaxVisitsPreset(value)
  const [customOpen, setCustomOpen] = useState(!valueIsQuick)
  const [customText, setCustomText] = useState<string>(value > 0 ? String(value) : '20')

  useEffect(() => {
    if (!isQuickMaxVisitsPreset(value)) {
      setCustomOpen(true)
      setCustomText(String(value))
    }
  }, [value])

  return (
    <div className="space-y-1.5">
      {label && (
        <div className="font-medium" style={{ color: 'var(--askify-muted)' }}>
          {label}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-1.5">
        {SHARE_MAX_VISITS_QUICK_PRESETS.map((v) => {
          const active = !customOpen && value === v
          return (
            <button
              key={v}
              type="button"
              disabled={disabled}
              onClick={() => {
                setCustomOpen(false)
                onChange(v)
              }}
              className="h-7 rounded-md border px-2 text-[0.74rem] font-medium transition-colors disabled:opacity-50"
              style={{
                borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
              }}
            >
              {v === 0 ? t('share.maxVisitsUnlimited') : t('share.maxVisitsCount', { count: v })}
            </button>
          )
        })}
        <button
          type="button"
          disabled={disabled}
          onClick={() => {
            const nextOpen = !customOpen
            setCustomOpen(nextOpen)
            if (nextOpen) {
              const seed = value > 0 ? value : 20
              setCustomText(String(seed))
              if (value === 0) {
                onChange(seed)
              }
            }
          }}
          className="h-7 rounded-md border px-2 text-[0.74rem] font-medium transition-colors disabled:opacity-50"
          style={{
            borderColor:
              customOpen || !valueIsQuick ? 'var(--askify-accent)' : 'var(--askify-border)',
            background:
              customOpen || !valueIsQuick ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
            color: customOpen || !valueIsQuick ? 'var(--askify-accent)' : 'var(--askify-muted)',
          }}
        >
          {t('share.customOption')}
        </button>
      </div>

      {(customOpen || !valueIsQuick) && (
        <div className="flex items-center gap-1.5 pt-0.5">
          <input
            id={`${idPrefix}-custom-count`}
            type="number"
            min={0}
            max={1000000}
            step={1}
            disabled={disabled}
            value={customText}
            onChange={(e) => {
              const raw = e.target.value
              setCustomText(raw)
              const parsed = Number.parseInt(raw, 10)
              if (Number.isFinite(parsed) && parsed >= 0) {
                onChange(parsed)
              }
            }}
            aria-label={t('share.customVisitsAria')}
            className="font-mono-tabular h-7 w-24 rounded-md border px-2 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
          <span className="text-[0.74rem]" style={{ color: 'var(--askify-muted)' }}>
            {t('share.customVisitsSuffix')}
          </span>
        </div>
      )}
    </div>
  )
}
