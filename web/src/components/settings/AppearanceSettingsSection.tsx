import { Languages, Palette, RotateCcw, Type } from 'lucide-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { getAppLocale, LOCALE_OPTIONS, normalizeLocale, setAppLocale } from '../../i18n'
import {
  ACCENT_PRESETS,
  CUSTOM_MONO_FONT_SUGGESTIONS,
  CUSTOM_UI_FONT_SUGGESTIONS,
  DEFAULT_APPEARANCE_SETTINGS,
  MARKDOWN_FONT_SIZE_OPTIONS,
  MONO_FONT_PRESETS,
  sanitizeCustomFontName,
  UI_FONT_PRESETS,
  UI_FONT_SCALE_OPTIONS,
} from '../../lib/appearance'
import { emitToast } from '../../lib/clipboard'
import type {
  AppearanceSettings,
  CanvasWellTone,
  LightThemeVariant,
  MarkdownLineHeight,
  MarkdownWidthMode,
  MotionPreference,
  NavRailState,
  ThemeName,
  UiDensity,
} from '../../lib/types'
import { InterfaceAppearancePreview, TypographyReadingPreview } from '../AppearancePreview'
import type { CelebrationKind } from '../CelebrationFX'

export interface AppearanceSettingsSectionProps {
  appearance: AppearanceSettings
  effectiveTheme: ThemeName
  reducedMotion: boolean
  onAppearanceChange: (next: AppearanceSettings) => void
  onPreviewCelebrationSound?: (kind: CelebrationKind) => void
  renderScopeBadge: (scope: 'synced' | 'local') => ReactNode
}

export function AppearanceSettingsSection({
  appearance,
  effectiveTheme,
  reducedMotion,
  onAppearanceChange,
  onPreviewCelebrationSound,
  renderScopeBadge,
}: AppearanceSettingsSectionProps) {
  const { t, i18n } = useTranslation()
  const currentLocale = normalizeLocale(i18n.language) ?? getAppLocale()

  const patchAppearance = (patch: Partial<AppearanceSettings>) => {
    onAppearanceChange({ ...appearance, ...patch })
  }

  const handleResetAppearance = () => {
    onAppearanceChange({ ...DEFAULT_APPEARANCE_SETTINGS })
    emitToast(t('settingsView.toast.resetAppearance'), 'info')
  }

  return (
    <>
      {/* 外观皮肤、强调色、界面密度与默认布局（本机浏览器独立存储） */}
      <section
        id="sec-theme"
        className="scroll-mt-4 rounded-xl border p-4"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm font-semibold">
            <Palette className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('settingsView.theme.title')}</span>
            {renderScopeBadge('synced')}
          </div>
          <button
            type="button"
            onClick={handleResetAppearance}
            className="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[0.79rem] transition-colors hover:opacity-85"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
            }}
          >
            <RotateCcw className="h-3 w-3" />
            <span>{t('settingsView.theme.resetBtn')}</span>
          </button>
        </div>

        <div className="space-y-4 text-xs">
          {/* 0. 界面语言 / Language 切换 */}
          <div
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2.5"
            style={{
              borderColor: 'var(--askify-rule)',
              background: 'var(--askify-raised)',
            }}
          >
            <div>
              <div
                className="flex items-center gap-1.5 font-medium"
                style={{ color: 'var(--askify-text)' }}
              >
                <Languages className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('settingsView.theme.languageLabel')}</span>
              </div>
              <div className="mt-0.5 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.languageDesc')}
              </div>
            </div>
            <fieldset
              aria-label={t('common.switchLanguage')}
              className="inline-flex items-center rounded-md border p-0.5"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
              }}
            >
              {LOCALE_OPTIONS.map((opt) => {
                const active = currentLocale === opt.value
                return (
                  <button
                    key={opt.value}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setAppLocale(opt.value)}
                    className="rounded px-2.5 py-1 text-[0.79rem] transition-colors"
                    style={{
                      background: active ? 'var(--askify-accent-soft)' : 'transparent',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    {opt.label}
                  </button>
                )
              })}
            </fieldset>
          </div>

          {/* 1. 皮肤模式（含跟随系统） */}
          <div>
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
              <span className="font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.skinLabel')}
              </span>
              {appearance.themeMode === 'system' && (
                <span
                  className="font-mono-tabular text-[0.79rem]"
                  style={{ color: 'var(--askify-accent)' }}
                >
                  {t('settingsView.theme.currentEffective', {
                    theme: t(`settingsView.theme.skins.${effectiveTheme}.name`),
                  })}
                </span>
              )}
            </div>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
              {(
                [
                  ['sheet', '#f3f6f8', '#1b6c80'],
                  ['sepia', '#f1ece2', '#1f6f54'],
                  ['darkroom', '#0e1013', '#34d399'],
                  ['system', 'linear-gradient(135deg, #f3f6f8 50%, #0e1013 50%)', '#2f70bb'],
                ] as const
              ).map(([key, bgSwatch, accentSwatch]) => {
                const active = appearance.themeMode === key
                return (
                  <button
                    key={key}
                    type="button"
                    onClick={() => patchAppearance({ themeMode: key })}
                    className="flex flex-col gap-1.5 rounded-lg border p-2.5 text-left transition-colors"
                    style={{
                      borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                      background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                    }}
                  >
                    <div className="flex items-center justify-between gap-1">
                      <span
                        className="text-xs font-semibold"
                        style={{ color: 'var(--askify-text)' }}
                      >
                        {t(`settingsView.theme.skins.${key}.name`)}
                      </span>
                      <span className="flex items-center gap-1">
                        <span
                          className="h-3.5 w-3.5 rounded-full border"
                          style={{
                            background: bgSwatch,
                            borderColor: 'var(--askify-control)',
                          }}
                        />
                        <span
                          className="h-3.5 w-3.5 rounded-full"
                          style={{ background: accentSwatch }}
                        />
                      </span>
                    </div>
                    <span
                      className="text-[0.79rem] leading-snug"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t(`settingsView.theme.skins.${key}.desc`)}
                    </span>
                  </button>
                )
              })}
            </div>

            {appearance.themeMode === 'system' && (
              <div
                className="mt-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2"
                style={{
                  borderColor: 'var(--askify-rule)',
                  background: 'var(--askify-raised)',
                }}
              >
                <span className="text-[0.82rem]" style={{ color: 'var(--askify-muted)' }}>
                  {t('settingsView.theme.systemLightLabel')}
                </span>
                <div className="inline-flex items-center gap-1.5">
                  {(['sheet', 'sepia'] as const).map((lightKey) => {
                    const active = appearance.systemLightTheme === lightKey
                    return (
                      <button
                        key={lightKey}
                        type="button"
                        onClick={() =>
                          patchAppearance({
                            systemLightTheme: lightKey as LightThemeVariant,
                          })
                        }
                        className="rounded-md border px-2.5 py-0.5 text-[0.79rem] transition-colors"
                        style={{
                          borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                          background: active
                            ? 'var(--askify-accent-soft)'
                            : 'var(--askify-surface)',
                          color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                          fontWeight: active ? 600 : 400,
                        }}
                      >
                        {t(`settingsView.theme.skins.${lightKey}.name`)}
                      </button>
                    )
                  })}
                </div>
              </div>
            )}
          </div>

          {/* 2. 主强调色预设 + 界面密度 + 减弱动效 */}
          <div
            className="grid grid-cols-1 gap-3 border-t pt-3.5 md:grid-cols-3"
            style={{ borderColor: 'var(--askify-rule)' }}
          >
            <div>
              <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.accentLabel')}
              </div>
              <div className="flex flex-wrap gap-1.5">
                {ACCENT_PRESETS.map((preset) => {
                  const active = appearance.accentPreset === preset.value
                  return (
                    <button
                      key={preset.value}
                      type="button"
                      onClick={() => patchAppearance({ accentPreset: preset.value })}
                      className="inline-flex items-center gap-1.5 rounded-md border px-2 py-1 text-[0.79rem] transition-colors"
                      style={{
                        borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      <span
                        className="h-2.5 w-2.5 rounded-full"
                        style={{ background: preset.swatch }}
                      />
                      <span>{preset.label}</span>
                    </button>
                  )
                })}
              </div>
            </div>

            <div>
              <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.densityLabel')}
              </div>
              <div
                className="inline-flex items-center rounded-md border p-0.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                {(['comfortable', 'compact'] as const).map((dKey) => {
                  const active = appearance.density === dKey
                  return (
                    <button
                      key={dKey}
                      type="button"
                      onClick={() => patchAppearance({ density: dKey as UiDensity })}
                      className="rounded px-2.5 py-1 text-[0.79rem] transition-colors"
                      style={{
                        background: active ? 'var(--askify-surface)' : 'transparent',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {t(`settingsView.theme.density.${dKey}`)}
                    </button>
                  )
                })}
              </div>
              <div className="mt-1 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.densityHint')}
              </div>
            </div>

            <div>
              <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.motionLabel')}
              </div>
              <div
                className="inline-flex items-center rounded-md border p-0.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                {(['system', 'normal', 'reduced'] as const).map((mKey) => {
                  const active = appearance.motion === mKey
                  return (
                    <button
                      key={mKey}
                      type="button"
                      onClick={() => patchAppearance({ motion: mKey as MotionPreference })}
                      className="rounded px-2 py-1 text-[0.79rem] transition-colors"
                      style={{
                        background: active ? 'var(--askify-surface)' : 'transparent',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {t(`settingsView.theme.motion.${mKey}`)}
                    </button>
                  )
                })}
              </div>
              <div className="mt-1 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.motionHint')}
              </div>
            </div>
          </div>

          {/* 3. 默认侧栏形态 & 截图画布默认底色 */}
          <div
            className="grid grid-cols-1 gap-3 border-t pt-3.5 sm:grid-cols-2"
            style={{ borderColor: 'var(--askify-rule)' }}
          >
            <div>
              <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.navLabel')}
              </div>
              <div
                className="inline-flex items-center rounded-md border p-0.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                {(['rail', 'expanded', 'hidden'] as const).map((navKey) => {
                  const active = appearance.defaultNavState === navKey
                  return (
                    <button
                      key={navKey}
                      type="button"
                      onClick={() => patchAppearance({ defaultNavState: navKey as NavRailState })}
                      className="rounded px-2.5 py-1 text-[0.79rem] transition-colors"
                      style={{
                        background: active ? 'var(--askify-surface)' : 'transparent',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {t(`settingsView.theme.nav.${navKey}`)}
                    </button>
                  )
                })}
              </div>
            </div>

            <div>
              <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.theme.canvasToneLabel')}
              </div>
              <div
                className="inline-flex items-center rounded-md border p-0.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                {(['auto', 'light', 'dark', 'checker'] as const).map((toneKey) => {
                  const active = appearance.defaultCanvasTone === toneKey
                  return (
                    <button
                      key={toneKey}
                      type="button"
                      onClick={() =>
                        patchAppearance({ defaultCanvasTone: toneKey as CanvasWellTone })
                      }
                      className="rounded px-2.5 py-1 text-[0.79rem] transition-colors"
                      style={{
                        background: active ? 'var(--askify-surface)' : 'transparent',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {t(`settingsView.theme.canvasTone.${toneKey}`)}
                    </button>
                  )
                })}
              </div>
            </div>
          </div>

          {/* 界面外观实时联动预览（皮肤 / 强调色 / 密度 / 侧栏形态 / 画布底色 / 动效） */}
          <div className="border-t pt-3.5" style={{ borderColor: 'var(--askify-rule)' }}>
            <InterfaceAppearancePreview
              appearance={appearance}
              effectiveTheme={effectiveTheme}
              reducedMotion={reducedMotion}
              onPreviewCelebrationSound={onPreviewCelebrationSound}
            />
          </div>
        </div>
      </section>

      {/* 字体与阅读排版设置（界面缩放 + Markdown 独立字号/行高/宽幅/代码换行 + 正文/等宽字体族） */}
      <section
        id="sec-typography"
        className="scroll-mt-4 rounded-xl border p-4"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
          <Type className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
          <span>{t('settingsView.typography.title')}</span>
          {renderScopeBadge('synced')}
        </div>

        <div className="space-y-4 text-xs">
          {/* 1. 界面整体缩放 */}
          <div>
            <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.typography.fontScaleLabel')}
            </div>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-5">
              {UI_FONT_SCALE_OPTIONS.map((opt) => {
                const active = appearance.fontScale === opt.value
                return (
                  <button
                    key={opt.value}
                    type="button"
                    onClick={() => patchAppearance({ fontScale: opt.value })}
                    className="rounded-lg border px-3 py-2 text-left transition-colors"
                    style={{
                      borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                      background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                    }}
                  >
                    <div
                      className="font-mono-tabular text-xs font-semibold"
                      style={{
                        color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                      }}
                    >
                      {opt.label}
                    </div>
                    <div className="mt-0.5 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                      {opt.desc}
                    </div>
                  </button>
                )
              })}
            </div>
          </div>

          {/* 2. Markdown 独立阅读字号、行高、宽幅与代码换行 */}
          <div
            className="grid grid-cols-1 gap-3 border-t pt-3.5 md:grid-cols-2"
            style={{ borderColor: 'var(--askify-rule)' }}
          >
            <div>
              <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.typography.mdFontSizeLabel')}
              </div>
              <div className="flex flex-wrap gap-1.5">
                {MARKDOWN_FONT_SIZE_OPTIONS.map((sz) => {
                  const active = appearance.markdownFontSize === sz
                  return (
                    <button
                      key={sz}
                      type="button"
                      onClick={() => patchAppearance({ markdownFontSize: sz })}
                      className="font-mono-tabular rounded-md border px-2.5 py-1 text-[0.82rem] transition-colors"
                      style={{
                        borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {sz}px{sz === 14 ? t('settingsView.typography.defaultTag') : ''}
                    </button>
                  )
                })}
              </div>
            </div>

            <div>
              <div className="mb-1.5 font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.typography.mdLayoutLabel')}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <div
                  className="inline-flex items-center rounded-md border p-0.5"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  {(['compact', 'normal', 'relaxed'] as const).map((lhKey) => {
                    const active = appearance.markdownLineHeight === lhKey
                    return (
                      <button
                        key={lhKey}
                        type="button"
                        onClick={() =>
                          patchAppearance({
                            markdownLineHeight: lhKey as MarkdownLineHeight,
                          })
                        }
                        className="rounded px-2 py-1 text-[0.79rem] transition-colors"
                        style={{
                          background: active ? 'var(--askify-surface)' : 'transparent',
                          color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                          fontWeight: active ? 600 : 400,
                        }}
                      >
                        {t(`settingsView.typography.lineHeight.${lhKey}`)}
                      </button>
                    )
                  })}
                </div>

                <div
                  className="inline-flex items-center rounded-md border p-0.5"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  {(['readable', 'full'] as const).map((wKey) => {
                    const active = appearance.markdownWidth === wKey
                    return (
                      <button
                        key={wKey}
                        type="button"
                        onClick={() =>
                          patchAppearance({ markdownWidth: wKey as MarkdownWidthMode })
                        }
                        className="rounded px-2 py-1 text-[0.79rem] transition-colors"
                        style={{
                          background: active ? 'var(--askify-surface)' : 'transparent',
                          color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                          fontWeight: active ? 600 : 400,
                        }}
                      >
                        {t(`settingsView.typography.width.${wKey}`)}
                      </button>
                    )
                  })}
                </div>
              </div>

              <label className="mt-2 inline-flex cursor-pointer items-center gap-1.5 text-[0.82rem]">
                <input
                  type="checkbox"
                  checked={appearance.markdownCodeWrap}
                  onChange={(e) => patchAppearance({ markdownCodeWrap: e.target.checked })}
                />
                <span>{t('settingsView.typography.codeWrapLabel')}</span>
              </label>
            </div>
          </div>

          {/* 3. 正文字体族 & 等宽字体族（含自定义本机字体名） */}
          <div
            className="grid grid-cols-1 gap-3 border-t pt-3.5 sm:grid-cols-2"
            style={{ borderColor: 'var(--askify-rule)' }}
          >
            <div className="space-y-2">
              <label
                htmlFor="ui-font-preset"
                className="block font-medium"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('settingsView.typography.uiFontLabel')}
              </label>
              <select
                id="ui-font-preset"
                value={appearance.uiFontPreset}
                onChange={(e) =>
                  patchAppearance({
                    uiFontPreset: e.target.value as AppearanceSettings['uiFontPreset'],
                  })
                }
                className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                {UI_FONT_PRESETS.map((p) => (
                  <option key={p.value} value={p.value}>
                    {p.label}
                  </option>
                ))}
              </select>
              {appearance.uiFontPreset === 'custom' && (
                <div className="space-y-1.5">
                  <input
                    type="text"
                    value={appearance.customUiFont}
                    onChange={(e) =>
                      patchAppearance({
                        customUiFont: e.target.value.replace(/[\r\n\t;"'{}<>\\]/g, '').slice(0, 64),
                      })
                    }
                    onBlur={(e) =>
                      patchAppearance({
                        customUiFont: sanitizeCustomFontName(e.target.value),
                      })
                    }
                    placeholder={t('settingsView.typography.customUiPlaceholder')}
                    className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                  <div className="flex flex-wrap items-center gap-1">
                    <span className="text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.typography.quickFillLabel')}
                    </span>
                    {CUSTOM_UI_FONT_SUGGESTIONS.map((fname) => (
                      <button
                        key={fname}
                        type="button"
                        onClick={() => patchAppearance({ customUiFont: fname })}
                        className="rounded border px-1.5 py-0.5 text-[0.75rem] transition-colors hover:opacity-85"
                        style={{
                          borderColor:
                            appearance.customUiFont === fname
                              ? 'var(--askify-accent)'
                              : 'var(--askify-border)',
                          background:
                            appearance.customUiFont === fname
                              ? 'var(--askify-accent-soft)'
                              : 'var(--askify-raised)',
                          color:
                            appearance.customUiFont === fname
                              ? 'var(--askify-accent)'
                              : 'var(--askify-muted)',
                        }}
                      >
                        {fname}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>

            <div className="space-y-2">
              <label
                htmlFor="mono-font-preset"
                className="block font-medium"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('settingsView.typography.monoFontLabel')}
              </label>
              <select
                id="mono-font-preset"
                value={appearance.monoFontPreset}
                onChange={(e) =>
                  patchAppearance({
                    monoFontPreset: e.target.value as AppearanceSettings['monoFontPreset'],
                  })
                }
                className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                {MONO_FONT_PRESETS.map((p) => (
                  <option key={p.value} value={p.value}>
                    {p.label}
                  </option>
                ))}
              </select>
              {appearance.monoFontPreset === 'custom' && (
                <div className="space-y-1.5">
                  <input
                    type="text"
                    value={appearance.customMonoFont}
                    onChange={(e) =>
                      patchAppearance({
                        customMonoFont: e.target.value
                          .replace(/[\r\n\t;"'{}<>\\]/g, '')
                          .slice(0, 64),
                      })
                    }
                    onBlur={(e) =>
                      patchAppearance({
                        customMonoFont: sanitizeCustomFontName(e.target.value),
                      })
                    }
                    placeholder={t('settingsView.typography.customMonoPlaceholder')}
                    className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                  <div className="flex flex-wrap items-center gap-1">
                    <span className="text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                      {t('settingsView.typography.quickFillLabel')}
                    </span>
                    {CUSTOM_MONO_FONT_SUGGESTIONS.map((fname) => (
                      <button
                        key={fname}
                        type="button"
                        onClick={() => patchAppearance({ customMonoFont: fname })}
                        className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.75rem] transition-colors hover:opacity-85"
                        style={{
                          borderColor:
                            appearance.customMonoFont === fname
                              ? 'var(--askify-accent)'
                              : 'var(--askify-border)',
                          background:
                            appearance.customMonoFont === fname
                              ? 'var(--askify-accent-soft)'
                              : 'var(--askify-raised)',
                          color:
                            appearance.customMonoFont === fname
                              ? 'var(--askify-accent)'
                              : 'var(--askify-muted)',
                        }}
                      >
                        {fname}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>
          </div>

          {/* 完整实时排版与 Markdown 预览台 */}
          <TypographyReadingPreview appearance={appearance} />
        </div>
      </section>
    </>
  )
}
