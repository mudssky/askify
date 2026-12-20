import { useEffect, useRef } from 'react'
import { createPortal } from 'react-dom'

export type CelebrationKind = 'confetti' | 'firework' | 'ripples' | 'meteors'

const ALL_EFFECTS: readonly CelebrationKind[] = ['confetti', 'firework', 'ripples', 'meteors']

const CHEER_MESSAGES: readonly string[] = [
  '所有待办已清零，Agent 们已经拿到指令继续开工啦',
  '队列清零达成！可以伸个懒腰喝口水了',
  '干得漂亮，全部审阅回执已实时送达',
  '清零完成，当前零积压，保持这份轻盈节奏',
  '全部拍板完毕，等待下一批成果自动浮现',
]

export function pickRandomCelebration(exclude?: CelebrationKind): CelebrationKind {
  const pool = exclude ? ALL_EFFECTS.filter((k) => k !== exclude) : ALL_EFFECTS
  return pool[Math.floor(Math.random() * pool.length)]
}

export function pickRandomCheer(): string {
  return CHEER_MESSAGES[Math.floor(Math.random() * CHEER_MESSAGES.length)]
}

export function celebrationLabel(kind: CelebrationKind): string {
  switch (kind) {
    case 'confetti':
      return '彩带礼花'
    case 'firework':
      return '星环礼炮'
    case 'ripples':
      return '极光水波'
    case 'meteors':
      return '流星划空'
  }
}

interface CelebrationFXProps {
  kind: CelebrationKind
  triggerKey: number
  disabled?: boolean
}

interface Particle {
  x: number
  y: number
  vx: number
  vy: number
  size: number
  color: string
  alpha: number
  rotation: number
  vRot: number
  life: number
  maxLife: number
  shape: 'rect' | 'circle' | 'star'
}

interface Ripple {
  r: number
  maxR: number
  alpha: number
  color: string
  delay: number
}

interface Meteor {
  x: number
  y: number
  vx: number
  vy: number
  len: number
  alpha: number
  color: string
  delay: number
}

const PALETTE = ['#1b6c80', '#1e7b4f', '#2f70bb', '#f59e0b', '#34d399', '#ec4899', '#8b5cf6']

// 记录最近已播放过的 triggerKey，防止切换左侧标签页导致组件重新挂载时反复重放同一次清零特效。
let lastPlayedTriggerKey = 0

/**
 * 待办全部清零时的轻量 Canvas 随机惊喜特效（零第三方动画库依赖，尊重 prefers-reduced-motion）。
 */
export function CelebrationFX({ kind, triggerKey, disabled = false }: CelebrationFXProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null)

  useEffect(() => {
    if (triggerKey <= 0 || triggerKey <= lastPlayedTriggerKey) {
      return
    }
    lastPlayedTriggerKey = triggerKey
    if (disabled) {
      return
    }
    if (
      typeof document !== 'undefined' &&
      document.documentElement.getAttribute('data-motion') === 'reduced'
    ) {
      return
    }
    if (
      typeof window !== 'undefined' &&
      window.matchMedia &&
      window.matchMedia('(prefers-reduced-motion: reduce)').matches &&
      document.documentElement.getAttribute('data-motion') !== 'normal'
    ) {
      return
    }

    const canvas = canvasRef.current
    if (!canvas) {
      return
    }
    const ctx = canvas.getContext('2d')
    if (!ctx) {
      return
    }

    const dpr = Math.min(window.devicePixelRatio || 1, 2)
    const width = window.innerWidth || canvas.clientWidth || 640
    const height = window.innerHeight || canvas.clientHeight || 420
    canvas.width = Math.floor(width * dpr)
    canvas.height = Math.floor(height * dpr)
    canvas.style.width = `${width}px`
    canvas.style.height = `${height}px`
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)

    const particles: Particle[] = []
    const ripples: Ripple[] = []
    const meteors: Meteor[] = []

    const cx = width / 2
    const cy = height * 0.42

    if (kind === 'confetti') {
      for (let i = 0; i < 84; i++) {
        const fromLeft = i % 2 === 0
        particles.push({
          x: fromLeft ? width * 0.15 : width * 0.85,
          y: height * 0.12 + Math.random() * 40,
          vx: (fromLeft ? 1 : -1) * (2.2 + Math.random() * 4.8) + (Math.random() - 0.5) * 2,
          vy: -3.2 - Math.random() * 4.2,
          size: 5 + Math.random() * 5,
          color: PALETTE[i % PALETTE.length],
          alpha: 1,
          rotation: Math.random() * Math.PI * 2,
          vRot: (Math.random() - 0.5) * 0.24,
          life: 0,
          maxLife: 110 + Math.random() * 50,
          shape: i % 3 === 0 ? 'circle' : 'rect',
        })
      }
    } else if (kind === 'firework') {
      const bursts = [
        { x: cx, y: cy - 30 },
        { x: cx - Math.min(180, width * 0.22), y: cy - 70 },
        { x: cx + Math.min(180, width * 0.22), y: cy - 60 },
      ]
      bursts.forEach((b, bIdx) => {
        for (let i = 0; i < 34; i++) {
          const angle = (Math.PI * 2 * i) / 34 + Math.random() * 0.12
          const speed = 1.8 + Math.random() * 4.4
          particles.push({
            x: b.x,
            y: b.y,
            vx: Math.cos(angle) * speed,
            vy: Math.sin(angle) * speed,
            size: 2.6 + Math.random() * 3.2,
            color: PALETTE[(i + bIdx * 2) % PALETTE.length],
            alpha: 1,
            rotation: 0,
            vRot: 0,
            life: -bIdx * 10,
            maxLife: 72 + Math.random() * 30,
            shape: i % 2 === 0 ? 'star' : 'circle',
          })
        }
      })
    } else if (kind === 'ripples') {
      const maxR = Math.min(width, height) * 0.48
      for (let i = 0; i < 5; i++) {
        ripples.push({
          r: 16,
          maxR,
          alpha: 0.72,
          color: PALETTE[i % 4],
          delay: i * 11,
        })
      }
      for (let i = 0; i < 28; i++) {
        const angle = Math.random() * Math.PI * 2
        const dist = 24 + Math.random() * 48
        particles.push({
          x: cx + Math.cos(angle) * dist,
          y: cy + Math.sin(angle) * dist,
          vx: Math.cos(angle) * (0.7 + Math.random() * 1.4),
          vy: Math.sin(angle) * (0.7 + Math.random() * 1.4) - 0.4,
          size: 2.5 + Math.random() * 2.5,
          color: PALETTE[i % 4],
          alpha: 0.9,
          rotation: 0,
          vRot: 0,
          life: 0,
          maxLife: 88 + Math.random() * 28,
          shape: 'circle',
        })
      }
    } else {
      for (let i = 0; i < 14; i++) {
        meteors.push({
          x: width * (0.1 + Math.random() * 0.85),
          y: -20 - Math.random() * 100,
          vx: -5.5 - Math.random() * 3.5,
          vy: 4.2 + Math.random() * 2.8,
          len: 55 + Math.random() * 60,
          alpha: 1,
          color: PALETTE[i % PALETTE.length],
          delay: i * 5,
        })
      }
    }

    let frame = 0
    let rafId = 0

    const drawStar = (x: number, y: number, r: number) => {
      ctx.beginPath()
      for (let i = 0; i < 4; i++) {
        const ang = (i * Math.PI) / 2
        ctx.moveTo(x, y)
        ctx.lineTo(x + Math.cos(ang) * r * 1.8, y + Math.sin(ang) * r * 1.8)
      }
      ctx.stroke()
    }

    const tick = () => {
      frame += 1
      ctx.clearRect(0, 0, width, height)
      let alive = false

      for (const p of particles) {
        p.life += 1
        if (p.life < 0) {
          alive = true
          continue
        }
        if (p.life >= p.maxLife) {
          continue
        }
        alive = true
        p.x += p.vx
        p.y += p.vy
        if (kind === 'confetti') {
          p.vy += 0.14
          p.vx *= 0.985
        } else if (kind === 'firework') {
          p.vy += 0.06
          p.vx *= 0.96
          p.vy *= 0.96
        }
        p.rotation += p.vRot
        const progress = p.life / p.maxLife
        const alpha = Math.max(0, 1 - progress * progress)

        ctx.save()
        ctx.globalAlpha = alpha
        ctx.fillStyle = p.color
        ctx.strokeStyle = p.color
        ctx.lineWidth = 1.6
        ctx.translate(p.x, p.y)
        ctx.rotate(p.rotation)
        if (p.shape === 'rect') {
          ctx.fillRect(-p.size / 2, -p.size * 0.35, p.size, p.size * 0.7)
        } else if (p.shape === 'star') {
          drawStar(0, 0, p.size)
        } else {
          ctx.beginPath()
          ctx.arc(0, 0, p.size * 0.55, 0, Math.PI * 2)
          ctx.fill()
        }
        ctx.restore()
      }

      for (const rp of ripples) {
        if (frame < rp.delay) {
          alive = true
          continue
        }
        rp.r += 3.2
        const progress = rp.r / rp.maxR
        if (progress >= 1) {
          continue
        }
        alive = true
        ctx.save()
        ctx.globalAlpha = rp.alpha * (1 - progress)
        ctx.strokeStyle = rp.color
        ctx.lineWidth = 2.2 * (1 - progress * 0.5)
        ctx.beginPath()
        ctx.arc(cx, cy, rp.r, 0, Math.PI * 2)
        ctx.stroke()
        ctx.restore()
      }

      for (const m of meteors) {
        if (frame < m.delay) {
          alive = true
          continue
        }
        m.x += m.vx
        m.y += m.vy
        m.alpha -= 0.014
        if (m.alpha <= 0 || m.y > height + 80 || m.x < -120) {
          continue
        }
        alive = true
        const grad = ctx.createLinearGradient(m.x, m.y, m.x - m.vx * 8, m.y - m.vy * 8)
        grad.addColorStop(0, m.color)
        grad.addColorStop(1, 'transparent')
        ctx.save()
        ctx.globalAlpha = Math.max(0, m.alpha)
        ctx.strokeStyle = grad
        ctx.lineWidth = 2.4
        ctx.lineCap = 'round'
        ctx.beginPath()
        ctx.moveTo(m.x, m.y)
        ctx.lineTo(m.x - m.vx * (m.len / 8), m.y - m.vy * (m.len / 8))
        ctx.stroke()
        ctx.restore()
      }

      if (alive && frame < 200) {
        rafId = window.requestAnimationFrame(tick)
      } else {
        ctx.clearRect(0, 0, width, height)
      }
    }

    rafId = window.requestAnimationFrame(tick)
    return () => {
      window.cancelAnimationFrame(rafId)
    }
  }, [kind, triggerKey])

  const canvasEl = (
    <canvas
      ref={canvasRef}
      aria-hidden="true"
      className="pointer-events-none fixed inset-0 z-[45]"
    />
  )

  if (typeof document !== 'undefined' && document.body) {
    return createPortal(canvasEl, document.body)
  }
  return canvasEl
}
