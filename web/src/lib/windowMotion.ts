import type {
  DesktopLargeWindowTarget,
  DesktopPopupMode,
  DesktopWindowInterruptMode,
  DesktopWindowMotionStyle,
  DesktopWindowSplitPolicy,
} from './types'

export interface WindowRoutingPrefsSnapshot {
  popup_mode?: DesktopPopupMode
  large_window_target?: DesktopLargeWindowTarget
  window_split_policy?: DesktopWindowSplitPolicy
  window_interrupt_mode?: DesktopWindowInterruptMode
  window_motion_style?: DesktopWindowMotionStyle
}

export type WindowRoutingPresetId = 'balanced' | 'focus' | 'browser_full'

export interface WindowRoutingPreset {
  id: WindowRoutingPresetId
  recommended?: boolean
  patch: {
    large_window_target: DesktopLargeWindowTarget
    window_split_policy: DesktopWindowSplitPolicy
    window_interrupt_mode: DesktopWindowInterruptMode
    window_motion_style: DesktopWindowMotionStyle
  }
}

/**
 * 常用窗口路由与动效预设（数据驱动）：一键切换即可自动同步下方四项详细配置。
 */
export const WINDOW_ROUTING_PRESETS: readonly WindowRoutingPreset[] = [
  {
    id: 'balanced',
    recommended: true,
    patch: {
      large_window_target: 'desktop_max',
      window_split_policy: 'smart',
      window_interrupt_mode: 'direct',
      window_motion_style: 'tray',
    },
  },
  {
    id: 'focus',
    patch: {
      large_window_target: 'desktop_max',
      window_split_policy: 'smart',
      window_interrupt_mode: 'toast_first',
      window_motion_style: 'tray',
    },
  },
  {
    id: 'browser_full',
    patch: {
      large_window_target: 'browser',
      window_split_policy: 'always_large',
      window_interrupt_mode: 'direct',
      window_motion_style: 'center',
    },
  },
] as const

export interface NormalizedWindowRoutingPrefs {
  popup_mode: DesktopPopupMode
  large_window_target: DesktopLargeWindowTarget
  window_split_policy: DesktopWindowSplitPolicy
  window_interrupt_mode: DesktopWindowInterruptMode
  window_motion_style: DesktopWindowMotionStyle
}

export function normalizeWindowRoutingPrefs(
  raw?: WindowRoutingPrefsSnapshot | null,
): NormalizedWindowRoutingPrefs {
  return {
    popup_mode: raw?.popup_mode ?? 'background',
    large_window_target: raw?.large_window_target ?? 'desktop_max',
    window_split_policy: raw?.window_split_policy ?? 'smart',
    window_interrupt_mode: raw?.window_interrupt_mode ?? 'direct',
    window_motion_style: raw?.window_motion_style ?? 'tray',
  }
}

/**
 * 匹配当前四项配置是否命中某套内置预设，若用户手动微调偏离预设则返回 'custom'。
 */
export function matchWindowRoutingPreset(
  raw?: WindowRoutingPrefsSnapshot | null,
): WindowRoutingPresetId | 'custom' {
  const cfg = normalizeWindowRoutingPrefs(raw)
  for (const preset of WINDOW_ROUTING_PRESETS) {
    if (
      preset.patch.large_window_target === cfg.large_window_target &&
      preset.patch.window_split_policy === cfg.window_split_policy &&
      preset.patch.window_interrupt_mode === cfg.window_interrupt_mode &&
      preset.patch.window_motion_style === cfg.window_motion_style
    ) {
      return preset.id
    }
  }
  return 'custom'
}

export type WindowRoutingVisualTarget = 'popup' | 'desktop_max' | 'desktop_normal' | 'browser'

export interface WindowRoutingScenarioPreview {
  disabled: boolean
  toastFirst: boolean
  urgentOnlyDirect: boolean
  target: WindowRoutingVisualTarget
  motion: DesktopWindowMotionStyle
}

/**
 * 计算给定配置在“极简纯文字（isRich=false）”或“富内容原型/对比（isRich=true）”下的实际呈现轨迹，
 * 供设置页实时人话翻译与迷你动效示意图共用。
 */
export function evaluateWindowRoutingPreview(
  raw: WindowRoutingPrefsSnapshot | null | undefined,
  isRich: boolean,
): WindowRoutingScenarioPreview {
  const cfg = normalizeWindowRoutingPrefs(raw)
  const useLarge =
    cfg.window_split_policy === 'always_large' || (cfg.window_split_policy === 'smart' && isRich)
  const target: WindowRoutingVisualTarget = useLarge ? cfg.large_window_target : 'popup'

  return {
    disabled: cfg.popup_mode === 'off',
    toastFirst: cfg.window_interrupt_mode === 'toast_first',
    urgentOnlyDirect: cfg.window_interrupt_mode === 'urgent_only',
    target,
    motion: cfg.window_motion_style,
  }
}

/**
 * 根据用户配置的窗口入场动效风格与操作系统托盘方位，返回对应的 GPU 合成动画类名。
 * 返回空字符串表示禁用入场动画（例如用户选择了 none 或系统开启减弱动态效果）。
 */
export function resolveWindowEntranceClass(
  motionStyle: DesktopWindowMotionStyle | string | null | undefined,
  platform?: string | null,
): string {
  const style = (motionStyle ?? 'tray').toString().trim().toLowerCase()
  if (style === 'none' || style === 'off') {
    return ''
  }
  if (style === 'center') {
    return 'askify-win-enter-center'
  }
  const os = (platform ?? '').toString().trim().toLowerCase()
  if (os === 'darwin' || os === 'mac' || os === 'macos') {
    return 'askify-win-enter-tray-mac'
  }
  return 'askify-win-enter-tray-win'
}

/**
 * 与入场动效对称的退场反向轻缩 GPU 合成动画类名；禁用动效时返回空字符串。
 */
export function resolveWindowExitClass(
  motionStyle: DesktopWindowMotionStyle | string | null | undefined,
  platform?: string | null,
): string {
  const style = (motionStyle ?? 'tray').toString().trim().toLowerCase()
  if (style === 'none' || style === 'off') {
    return ''
  }
  if (style === 'center') {
    return 'askify-win-exit-center'
  }
  const os = (platform ?? '').toString().trim().toLowerCase()
  if (os === 'darwin' || os === 'mac' || os === 'macos') {
    return 'askify-win-exit-tray-mac'
  }
  return 'askify-win-exit-tray-win'
}
