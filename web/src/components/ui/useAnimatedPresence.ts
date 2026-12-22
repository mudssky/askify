import { useEffect, useRef, useState } from 'react'

export type MotionPresenceState = 'open' | 'closing'

export const MOTION_EXIT_FAST_MS = 110
export const MOTION_EXIT_NORMAL_MS = 135

/**
 * 判断当前是否处于减弱动效模式（应用内 `[data-motion="reduced"]` 或系统 `prefers-reduced-motion: reduce`）。
 */
export function isReducedMotionActive(): boolean {
  if (typeof document !== 'undefined') {
    if (document.documentElement.getAttribute('data-motion') === 'reduced') {
      return true
    }
  }
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches
  }
  return false
}

/**
 * 计算实际退场等待时长：减弱动效模式下返回 0ms，确保零延迟即时关闭。
 */
export function resolvePresenceExitMs(
  exitMs: number,
  reducedMotion = isReducedMotionActive(),
): number {
  if (reducedMotion || exitMs <= 0) {
    return 0
  }
  return exitMs
}

/**
 * 零依赖进退场生命周期 Hook：
 * - `open` 为 true 时立即挂载并处于 `open` 态；
 * - `open` 变为 false 时首帧即切至 `closing` 播放 CSS 退场动画，等待 `exitMs` 后卸载；
 * - 退场期间若再次打开，立刻取消定时器恢复 `open`，无闪烁无残影；
 * - 开启减弱动效时 0ms 直接卸载。
 */
export function useAnimatedPresence(
  open: boolean,
  exitMs = MOTION_EXIT_NORMAL_MS,
): { mounted: boolean; state: MotionPresenceState } {
  const [mounted, setMounted] = useState(open)
  const timerRef = useRef<number | null>(null)

  useEffect(() => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current)
      timerRef.current = null
    }
    if (open) {
      setMounted(true)
      return
    }
    if (!mounted) {
      return
    }
    const effectiveExitMs = resolvePresenceExitMs(exitMs)
    if (effectiveExitMs === 0) {
      setMounted(false)
      return
    }
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null
      setMounted(false)
    }, effectiveExitMs)
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
  }, [open, exitMs, mounted])

  return {
    mounted: open || mounted,
    state: open ? 'open' : 'closing',
  }
}

/**
 * 保留最后一个非空值直到退场动画结束的组合 Hook，适用于 Toast、详情抽屉、详情弹窗等按对象判空的浮层。
 */
export function useAnimatedValue<T>(
  value: T | null | undefined,
  exitMs = MOTION_EXIT_NORMAL_MS,
): { value: T | null; mounted: boolean; state: MotionPresenceState } {
  const present = value !== null && value !== undefined
  const { mounted, state } = useAnimatedPresence(present, exitMs)
  const lastValueRef = useRef<T | null>(present ? value : null)

  if (present) {
    lastValueRef.current = value
  } else if (!mounted) {
    lastValueRef.current = null
  }

  return {
    value: present ? value : mounted ? lastValueRef.current : null,
    mounted,
    state,
  }
}
