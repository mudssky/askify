import { FolderGit2, Inbox, Settings, Sparkles } from 'lucide-react'
import { useState } from 'react'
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
}

const CANVAS_TONE_LABEL: Record<AppearanceSettings['defaultCanvasTone'], string> = {
  auto: '随主题',
  light: '浅白底',
  dark: '深黑底',
  checker: '透明棋盘格',
}

const NAV_STATE_LABEL: Record<AppearanceSettings['defaultNavState'], string> = {
  rail: '极窄图标轨 (54px)',
  expanded: '完整展开 (200px)',
  hidden: '默认隐藏 (0px)',
}

/**
 * 外观与界面偏好区的实时联动预览组件：
 * 让皮肤、主强调色、界面紧凑密度、默认侧栏形态、截图画布底色、减弱动效在当前设置页内全部所见即所得。
 */
export function InterfaceAppearancePreview({
  appearance,
  effectiveTheme,
  reducedMotion,
}: InterfaceAppearancePreviewProps) {
  const [fxKind, setFxKind] = useState<CelebrationKind>('confetti')
  const [fxKey, setFxKey] = useState(0)

  const handlePreviewCelebration = () => {
    if (reducedMotion) {
      emitToast('当前已启用「减弱动效」，清零粒子特效已被抑制', 'info')
      return
    }
    const next = pickRandomCelebration(fxKind)
    setFxKind(next)
    setFxKey((k) => k + 1)
  }

  return (
    <div
      className="rounded-lg border p-3"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-ground)' }}
    >
      <CelebrationFX kind={fxKind} triggerKey={fxKey} disabled={reducedMotion} />

      <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2 text-[0.79rem]">
        <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
          实时联动预览（点选上方任意配置即刻生效）
        </span>
        <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
          皮肤:{effectiveTheme} · 密度:{appearance.density === 'compact' ? '紧凑' : '标准'} · 侧栏:
          {NAV_STATE_LABEL[appearance.defaultNavState]}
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
                    <span className="truncate">审阅比选</span>
                  )}
                </div>
                <div
                  className="flex items-center gap-1.5 rounded px-1.5 py-1 text-[0.79rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <Settings className="h-3.5 w-3.5 shrink-0" />
                  {appearance.defaultNavState === 'expanded' && (
                    <span className="truncate">路由设置</span>
                  )}
                </div>
              </div>
              <span
                className="h-2.5 w-2.5 rounded-full"
                style={{ background: 'var(--askify-accent)' }}
                title="当前主强调色"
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
                  进行中 · 2
                </span>
                <span className="text-xs font-semibold" style={{ color: 'var(--askify-text)' }}>
                  看板卡片密度样例
                </span>
              </div>
              <span
                className="rounded px-2 py-0.5 text-[0.75rem] font-medium"
                style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
              >
                主操作按钮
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
                    选中态任务卡片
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
                  常规态任务卡片
                </div>
                <div
                  className="mt-1 truncate text-[0.75rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  切换紧凑/标准可观察卡片内边距变化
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
              <span>截图对比画布底色</span>
              <span className="font-mono-tabular" style={{ color: 'var(--askify-accent)' }}>
                {CANVAS_TONE_LABEL[appearance.defaultCanvasTone]}
              </span>
            </div>
            <div
              className={`canvas-bg-${appearance.defaultCanvasTone} flex flex-1 items-center justify-center gap-2 p-3`}
            >
              <div className="rounded border border-black/15 bg-white px-2.5 py-1.5 text-[0.75rem] font-medium text-[#131518] shadow-xs">
                浅色截图边缘
              </div>
              <div className="rounded border border-white/15 bg-[#15181d] px-2.5 py-1.5 text-[0.75rem] font-medium text-[#eef1f5] shadow-xs">
                深色截图边缘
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
                title={reducedMotion ? '减弱动效已开启，动画静止' : '正常动效运行中'}
              >
                <span
                  className="askify-preview-motion-dot h-2.5 w-2.5 rounded-full"
                  style={{ background: 'var(--askify-accent)' }}
                />
              </div>
              <div className="text-[0.79rem]">
                <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                  {reducedMotion ? '动效已减弱（静止）' : '动效正常开启'}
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
              <span>试放清零特效</span>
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
          实时字体与 Markdown 阅读预览
        </span>
        <span className="font-mono-tabular" style={{ color: 'var(--askify-accent)' }}>
          界面 {appearance.fontScale}% · 正文 {appearance.markdownFontSize}px · 行高 {lineHeight} ·{' '}
          {appearance.markdownWidth === 'readable' ? '76ch 居中' : '铺满宽度'} · 代码换行
          {appearance.markdownCodeWrap ? '开' : '关'}
        </span>
      </div>

      {/* 1. 界面缩放与双字体栈对比条 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2.5"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div className="space-y-0.5">
          <div className="text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
            界面常规标题与按钮文字（跟随「整体字号缩放」与「正文字体」）
          </div>
          <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
            当前正文栈：<span className="font-mono-tabular">{uiStack.split(',')[0]}</span> ·
            当前等宽栈：
            <span className="font-mono-tabular">{monoStack.split(',')[0]}</span>
          </div>
        </div>
        <div className="flex items-center gap-1.5">
          <span
            className="rounded px-2 py-1 text-xs font-medium"
            style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
          >
            确认通过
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
          <h3 className="!mt-0">Markdown 审阅文档排版样例（支持独立字号与列宽切换）</h3>
          <p>
            当你在工作区任务抽屉阅读 <code>prd.md</code> 或长篇设计评审报告时，这里会实时反映{' '}
            <strong>Markdown 独立字号</strong>、<strong>行距</strong>与<strong>正文字体族</strong>
            的变化。切换「最佳列宽
            (76ch)」时，虚线框会自动收束并居中以降低长行扫视疲劳；切换「铺满宽度」时则会完全展开利用宽屏空间。
          </p>
          <p>
            中文标点、English Words 与等宽数字 <code>0123456789</code>、<code>127.0.0.1:41740</code>{' '}
            的混排清晰度可直接在此对比验证。
          </p>
          <pre>
            <code>
              {`askify push --kind prototype --project askify --title "对比全局工作区看板与实时外观预览效果" --url "https://bench.example.com/?tab=settings&theme=darkroom&preview=live-typography"`}
            </code>
          </pre>
        </div>
      </div>
    </div>
  )
}
