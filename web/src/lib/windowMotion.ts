import type { DesktopWindowMotionStyle } from './types'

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
