import { FolderGit2, Inbox, Settings, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  MARKDOWN_LINE_HEIGHT_MAP,
  resolveMonoFontFamily,
  resolveUiFontFamily,
} from '../lib/appearance'
import { emitToast } from '../lib/clipboard'
import type { AppearanceSettings, ThemeName } from '../lib/types'
import { CelebrationFX, type CelebrationKind, pickRandomCelebration } from './CelebrationFX'

interface InterfaceAppearancePreviewProps {
  appearance: AppearanceSettings
  effectiveTheme: ThemeName
  reducedMotion: boolean
  onPreviewCelebrationSound?: (kind: CelebrationKind) => void
}

/**
 * 外观与界面偏好区的实时联动预览组件：
 * 让皮肤、主强调色、界面紧凑密度、默认侧栏形态、截图画布底色、减弱动效在当前设置页内全部所见即所得。
 */
export function InterfaceAppearancePreview({
  appearance,
  effectiveTheme,
  reducedMotion,
  onPreviewCelebrationSound,
}: InterfaceAppearancePreviewProps) {
  const { t } = useTranslation()
  const [fxKind, setFxKind] = useState<CelebrationKind>('confetti')
  const [fxKey, setFxKey] = useState(0)

  const canvasToneLabel: Record<AppearanceSettings['defaultCanvasTone'], string> = {
    auto: t('appearancePreview.canvasTone.auto'),
    light: t('appearancePreview.canvasTone.light'),
    dark: t('appearancePreview.canvasTone.dark'),
    checker: t('appearancePreview.canvasTone.checker'),
  }

  const navStateLabel: Record<AppearanceSettings['defaultNavState'], string> = {
    rail: t('appearancePreview.navState.rail'),
    expanded: t('appearancePreview.navState.expanded'),
    hidden: t('appearancePreview.navState.hidden'),
  }

  const handlePreviewCelebration = () => {
    if (reducedMotion) {
      emitToast(t('appearancePreview.reducedMotionToast'), 'info')
      return
    }
    const next = pickRandomCelebration(fxKind)
    setFxKind(next)
    setFxKey((k) => k + 1)
    onPreviewCelebrationSound?.(next)
  }

  return (
    <div
      className="rounded-lg border p-3"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-ground)' }}
    >
      <CelebrationFX kind={fxKind} triggerKey={fxKey} disabled={reducedMotion} />

      <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2 text-[0.79rem]">
        <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
          {t('appearancePreview.liveTitle')}
        </span>
        <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
          {t('appearancePreview.statusSummary', {
            theme: effectiveTheme,
            density:
              appearance.density === 'compact'
                ? t('appearancePreview.densityCompact')
                : t('appearancePreview.densityStandard'),
            nav: navStateLabel[appearance.defaultNavState],
          })}
        </span>
      </div>

      <div className="grid grid-cols-1 gap-3 lg:grid-cols-12">
        {/* 1. 微缩工作台骨架（侧栏形态 + 强调色 + 紧凑密度 + 卡片层次） */}
        <div
          className="flex min-h-[154px] overflow-hidden rounded-lg border lg:col-span-7"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-ground)' }}
        >
          {/* 微缩侧栏 */}
          {appearance.defaultNavState !== 'hidden' && (
            <div
              className={`flex shrink-0 flex-col justify-between border-r p-2 transition-all ${
                appearance.defaultNavState === 'expanded' ? 'w-28' : 'w-10 items-center'
              }`}
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-ground)' }}
            >
              <div className="space-y-1.5">
                <div
                  className="flex items-center gap-1.5 rounded px-1.5 py-1 text-[0.79rem] font-semibold"
                  style={{ background: 'var(--askify-active)', color: 'var(--askify-text)' }}
                >
                  <Inbox
                    className="h-3.5 w-3.5 shrink-0"
                    style={{ color: 'var(--askify-accent)' }}
                  />
                  {appearance.defaultNavState === 'expanded' && (
                    <span className="truncate">{t('appearancePreview.navReview')}</span>
                  )}
                </div>
                <div
                  className="flex items-center gap-1.5 rounded px-1.5 py-1 text-[0.79rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <Settings className="h-3.5 w-3.5 shrink-0" />
                  {appearance.defaultNavState === 'expanded' && (
                    <span className="truncate">{t('appearancePreview.navSettings')}</span>
                  )}
                </div>
              </div>
              <span
                className="h-2.5 w-2.5 rounded-full"
                style={{ background: 'var(--askify-accent)' }}
                title={t('appearancePreview.accentDotTitle')}
              />
            </div>
          )}

          {/* 微缩工作纸：展示强调色按钮、选中态卡片与紧凑密度间距 */}
          <div
            className="m-1.5 flex min-w-0 flex-1 flex-col gap-2 rounded-lg border p-2.5"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-1.5">
                <span
                  className="rounded-full px-2 py-0.5 text-[0.75rem] font-semibold"
                  style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
                >
                  {t('appearancePreview.sampleInProgress')}
                </span>
                <span className="text-xs font-semibold" style={{ color: 'var(--askify-text)' }}>
                  {t('appearancePreview.sampleBoardDensity')}
                </span>
              </div>
              <span
                className="rounded px-2 py-0.5 text-[0.75rem] font-medium"
                style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
              >
                {t('appearancePreview.samplePrimaryBtn')}
              </span>
            </div>

            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
              <div
                className="askify-density-card rounded-md border p-3"
                style={{
                  borderColor: 'var(--askify-accent)',
                  background: 'var(--askify-accent-soft)',
                }}
              >
                <div className="flex items-center justify-between gap-1 text-xs font-medium">
                  <span className="truncate" style={{ color: 'var(--askify-text)' }}>
                    {t('appearancePreview.sampleSelectedCard')}
                  </span>
                  <span
                    className="font-mono-tabular rounded border px-1 text-[0.72rem]"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    P1
                  </span>
                </div>
                <div
                  className="mt-1 flex items-center gap-1 text-[0.75rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <FolderGit2 className="h-2.5 w-2.5" style={{ color: 'var(--askify-accent)' }} />
                  <span className="font-mono-tabular">askify</span>
                </div>
              </div>

              <div
                className="askify-density-card rounded-md border p-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <div
                  className="truncate text-xs font-medium"
                  style={{ color: 'var(--askify-text)' }}
                >
                  {t('appearancePreview.sampleRegularCard')}
                </div>
                <div
                  className="mt-1 truncate text-[0.75rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('appearancePreview.sampleDensityHint')}
                </div>
              </div>
            </div>
          </div>
        </div>

        {/* 2. 右侧：截图画布默认底色槽 + 动效状态演示 */}
        <div className="flex flex-col gap-2.5 lg:col-span-5">
          {/* 截图画布底色预览 */}
          <div
            className="flex flex-1 flex-col overflow-hidden rounded-lg border"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            <div
              className="flex items-center justify-between border-b px-2.5 py-1 text-[0.75rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              <span>{t('appearancePreview.canvasBackdropLabel')}</span>
              <span className="font-mono-tabular" style={{ color: 'var(--askify-accent)' }}>
                {canvasToneLabel[appearance.defaultCanvasTone]}
              </span>
            </div>
            <div
              className={`canvas-bg-${appearance.defaultCanvasTone} flex flex-1 items-center justify-center gap-2 p-3`}
            >
              <div className="rounded border border-black/15 bg-white px-2.5 py-1.5 text-[0.75rem] font-medium text-[#131518] shadow-xs">
                {t('appearancePreview.lightShotEdge')}
              </div>
              <div className="rounded border border-white/15 bg-[#15181d] px-2.5 py-1.5 text-[0.75rem] font-medium text-[#eef1f5] shadow-xs">
                {t('appearancePreview.darkShotEdge')}
              </div>
            </div>
          </div>

          {/* 动效演示与粒子测试 */}
          <div
            className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            <div className="flex items-center gap-2.5">
              <div
                className="relative flex h-4 w-10 items-center rounded-full border px-0.5"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
                title={
                  reducedMotion
                    ? t('appearancePreview.motionPausedTitle')
                    : t('appearancePreview.motionRunningTitle')
                }
              >
                <span
                  className="askify-preview-motion-dot h-2.5 w-2.5 rounded-full"
                  style={{ background: 'var(--askify-accent)' }}
                />
              </div>
              <div className="text-[0.79rem]">
                <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                  {reducedMotion
                    ? t('appearancePreview.motionReducedLabel')
                    : t('appearancePreview.motionNormalLabel')}
                </span>
              </div>
            </div>
            <button
              type="button"
              onClick={handlePreviewCelebration}
              className="inline-flex shrink-0 items-center gap-1 rounded border px-2 py-0.5 text-[0.75rem] font-medium transition-colors hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-accent)',
              }}
            >
              <Sparkles className="h-3 w-3" />
              <span>{t('appearancePreview.testCelebration')}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}

interface TypographyReadingPreviewProps {
  appearance: AppearanceSettings
}

/**
 * 字体与阅读排版区的实时预览组件：
 * 直观展示界面整体缩放、正文字体、等宽字体、Markdown 独立字号、行高、76ch 最佳列宽 vs 铺满宽度、代码块自动换行。
 */
export function TypographyReadingPreview({ appearance }: TypographyReadingPreviewProps) {
  const { t } = useTranslation()
  const uiStack = resolveUiFontFamily(appearance.uiFontPreset, appearance.customUiFont)
  const monoStack = resolveMonoFontFamily(appearance.monoFontPreset, appearance.customMonoFont)
  const lineHeight = MARKDOWN_LINE_HEIGHT_MAP[appearance.markdownLineHeight]

  return (
    <div
      className="overflow-hidden rounded-lg border"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-ground)' }}
    >
      {/* 预览状态栏 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-[0.79rem]"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
          {t('appearancePreview.typoTitle')}
        </span>
        <span className="font-mono-tabular" style={{ color: 'var(--askify-accent)' }}>
          {t('appearancePreview.typoStatusSummary', {
            scale: appearance.fontScale,
            bodySize: appearance.markdownFontSize,
            lineHeight,
            width:
              appearance.markdownWidth === 'readable'
                ? t('appearancePreview.widthReadable')
                : t('appearancePreview.widthFull'),
            wrap: appearance.markdownCodeWrap
              ? t('appearancePreview.wrapOn')
              : t('appearancePreview.wrapOff'),
          })}
        </span>
      </div>

      {/* 1. 界面缩放与双字体栈对比条 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2.5"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div className="space-y-0.5">
          <div className="text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
            {t('appearancePreview.uiSampleHeading')}
          </div>
          <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
            {t('appearancePreview.currentUiStack')}{' '}
            <span className="font-mono-tabular">{uiStack.split(',')[0]}</span> ·{' '}
            {t('appearancePreview.currentMonoStack')}{' '}
            <span className="font-mono-tabular">{monoStack.split(',')[0]}</span>
          </div>
        </div>
        <div className="flex items-center gap-1.5">
          <span
            className="rounded px-2 py-1 text-xs font-medium"
            style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
          >
            {t('appearancePreview.sampleApproveBtn')}
          </span>
          <span
            className="font-mono-tabular rounded border px-2 py-1 text-xs"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          >
            2026-12-20 19:50
          </span>
        </div>
      </div>

      {/* 2. Markdown 正文 + 列宽标尺 + 长代码块换行对比 */}
      <div className="p-3.5" style={{ background: 'var(--askify-surface)' }}>
        <div
          className="askify-markdown rounded-md border border-dashed p-3"
          style={{
            borderColor:
              appearance.markdownWidth === 'readable'
                ? 'var(--askify-accent)'
                : 'var(--askify-border)',
          }}
        >
          <h3 className="!mt-0">{t('appearancePreview.mdHeading')}</h3>
          <p>
            {t('appearancePreview.mdPara1Prefix')}
            <code>prd.md</code>
            {t('appearancePreview.mdPara1Mid1')}
            <strong>{t('appearancePreview.mdPara1Strong1')}</strong>
            {t('appearancePreview.mdPara1Mid2')}
            <strong>{t('appearancePreview.mdPara1Strong2')}</strong>
            {t('appearancePreview.mdPara1Mid3')}
            <strong>{t('appearancePreview.mdPara1Strong3')}</strong>
            {t('appearancePreview.mdPara1Suffix')}
          </p>
          <p>
            {t('appearancePreview.mdPara2Prefix')}
            <code>0123456789</code>
            {t('appearancePreview.mdPara2Mid')}
            <code>127.0.0.1:41740</code>
            {t('appearancePreview.mdPara2Suffix')}
          </p>
          <pre>
            <code>{t('appearancePreview.mdCodeSample')}</code>
          </pre>
        </div>
      </div>
    </div>
  )
}
