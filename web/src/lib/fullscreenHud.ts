import { getEffectiveOptionPreviews } from './ask'
import type { AskOption, Item, MediaAsset } from './types'

export type HudDockPosition =
  'top-center' | 'top-left' | 'top-right' | 'bottom-center' | 'bottom-left' | 'bottom-right'

export interface FullscreenHudPrefs {
  dock: HudDockPosition
  pinned: boolean
}

export const DEFAULT_HUD_DOCK: HudDockPosition = 'top-center'

const STORAGE_KEY = 'askify:fullscreen-hud:v1'

const VALID_DOCKS: readonly HudDockPosition[] = [
  'top-center',
  'top-left',
  'top-right',
  'bottom-center',
  'bottom-left',
  'bottom-right',
]

export function isValidHudDock(raw: unknown): raw is HudDockPosition {
  return typeof raw === 'string' && VALID_DOCKS.includes(raw as HudDockPosition)
}

export function isTopHudDock(dock: HudDockPosition): boolean {
  return dock.startsWith('top-')
}

export function loadFullscreenHudPrefs(): FullscreenHudPrefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) {
      return { dock: DEFAULT_HUD_DOCK, pinned: false }
    }
    const parsed = JSON.parse(raw) as Partial<FullscreenHudPrefs>
    return {
      dock: isValidHudDock(parsed.dock) ? parsed.dock : DEFAULT_HUD_DOCK,
      pinned: Boolean(parsed.pinned),
    }
  } catch {
    return { dock: DEFAULT_HUD_DOCK, pinned: false }
  }
}

export function saveFullscreenHudPrefs(prefs: FullscreenHudPrefs): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(prefs))
  } catch {
    // 忽略隐私模式或配额异常
  }
}

/**
 * 全屏列表循环步进索引：在 [0, total - 1] 之间首尾循环。
 */
export function stepFullscreenIndex(current: number, delta: number, total: number): number {
  if (total <= 0) {
    return 0
  }
  const normalized = ((current % total) + total) % total
  return (((normalized + delta) % total) + total) % total
}

/**
 * 拖拽悬浮控制条时的视口边界钳制，避免拖出可视区域后无法找回。
 */
export function clampHudDragCoords(
  x: number,
  y: number,
  hudWidth: number,
  hudHeight: number,
  viewportWidth: number,
  viewportHeight: number,
  margin = 8,
): { x: number; y: number } {
  const maxX = Math.max(margin, viewportWidth - hudWidth - margin)
  const maxY = Math.max(margin, viewportHeight - hudHeight - margin)
  return {
    x: Math.min(maxX, Math.max(margin, Math.round(x))),
    y: Math.min(maxY, Math.max(margin, Math.round(y))),
  }
}

/**
 * 拖拽松手后按指针中心坐标吸附到最近的 6 宫格停靠位（顶部/底部 × 左/中/右）。
 * 水平方向给中间区域保留更宽的磁吸区间（30% ~ 70%），方便随手回中。
 */
export function snapHudDock(
  centerX: number,
  centerY: number,
  viewportWidth: number,
  viewportHeight: number,
): HudDockPosition {
  const vw = Math.max(1, viewportWidth)
  const vh = Math.max(1, viewportHeight)
  const vertical = centerY < vh * 0.5 ? 'top' : 'bottom'
  const ratioX = centerX / vw
  let horizontal: 'left' | 'center' | 'right' = 'center'
  if (ratioX < 0.3) {
    horizontal = 'left'
  } else if (ratioX > 0.7) {
    horizontal = 'right'
  }
  return `${vertical}-${horizontal}` as HudDockPosition
}

export interface FullscreenSwitchSlide {
  id: string
  label: string
  badge?: string
  selected?: boolean
  item?: Item
  asset?: MediaAsset
  optionIndex?: number
  optionKey?: string
  previewIndex?: number
}

/**
 * 将 Ask 单个问题下所有带预览的选项扁平化为全屏可无缝切换的幻灯片列表，
 * 支持单选项多附件与异构媒体（HTML / 图片 / Markdown 等）连续浏览。
 */
export function buildAskOptionFullscreenSlides(
  item: Item,
  options: AskOption[],
  selectedKeys: readonly string[],
): FullscreenSwitchSlide[] {
  const slides: FullscreenSwitchSlide[] = []
  options.forEach((opt, optionIndex) => {
    const previews = getEffectiveOptionPreviews(opt)
    if (previews.length === 0) {
      return
    }
    const isSelected = selectedKeys.includes(opt.key)
    previews.forEach((asset, previewIndex) => {
      const label =
        previews.length > 1 ? `${opt.label} (${previewIndex + 1}/${previews.length})` : opt.label
      slides.push({
        id: `${opt.key}-${previewIndex}-${asset.ref ?? asset.label ?? previewIndex}`,
        label,
        badge: opt.recommended ? '★' : undefined,
        selected: isSelected,
        item,
        asset,
        optionIndex,
        optionKey: opt.key,
        previewIndex,
      })
    })
  })
  return slides
}
