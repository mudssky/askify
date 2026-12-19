import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  CheckCircle2,
  Clock,
  Inbox,
  ListFilter,
  PanelLeft,
  Search,
  Server,
  Settings,
  Sparkles,
  Wifi,
  WifiOff,
} from 'lucide-react'
import {
  fetchHealth,
  fetchItems,
  fetchMode,
  submitFeedback,
  subscribeEvents,
  updateMode,
} from './lib/api'
import {
  DEFAULT_MODE_CONFIG,
  filterQueueItems,
  parseRuntimeEnv,
  selectNextItemAfterDecision,
  shouldAutoFocusIncoming,
  sortItemsByQueue,
  upsertItem,
} from './lib/workbench'
import type {
  CanvasWellTone,
  Feedback,
  HealthStatus,
  Item,
  ModeConfig,
  NavRailState,
  RoutingMode,
  ThemeName,
} from './lib/types'
import { AskCard } from './components/AskCard'
import { CompareStage } from './components/CompareStage'
import { DecisionBar } from './components/DecisionBar'
import { SettingsView } from './components/SettingsView'

type MainTab = 'workbench' | 'history' | 'settings'

const THEME_STORAGE_KEY = 'agent-bench:theme'

function loadSavedTheme(urlTheme: ThemeName | null): ThemeName {
  if (urlTheme) {
    return urlTheme
  }
  try {
    const raw = window.localStorage.getItem(THEME_STORAGE_KEY)
    if (raw === 'sheet' || raw === 'sepia' || raw === 'darkroom') {
      return raw
    }
  } catch {
    // ignore storage restriction
  }
  return 'sheet'
}

export function App() {
  const runtimeEnv = useMemo(() => parseRuntimeEnv(window.location.search), [])
  const [theme, setTheme] = useState<ThemeName>(() => loadSavedTheme(runtimeEnv.initialTheme))
  // 方案 I 默认：54px 图标轨 + 队列默认收起，把最大画布空间留给作品本身
  const [navState, setNavState] = useState<NavRailState>('rail')
  const [queueOpen, setQueueOpen] = useState(false)
  const [activeTab, setActiveTab] = useState<MainTab>('workbench')
  const [immersive, setImmersive] = useState(false)
  const [hudQuiet, setHudQuiet] = useState(false)

  const [health, setHealth] = useState<HealthStatus | null>(null)
  const [mode, setMode] = useState<ModeConfig>(DEFAULT_MODE_CONFIG)
  const [items, setItems] = useState<Item[]>([])
  const [selectedId, setSelectedId] = useState<string | null>(runtimeEnv.initialItemId)
  const [sseConnected, setSseConnected] = useState(false)
  const [loading, setLoading] = useState(true)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  const [queueStatusFilter, setQueueStatusFilter] = useState<'pending' | 'done' | 'all'>('pending')
  const [hostFilter, setHostFilter] = useState('')
  const [searchQuery, setSearchQuery] = useState('')
  const [searchResults, setSearchResults] = useState<Item[] | null>(null)

  // 当前条目的审阅草稿状态
  const [winnerId, setWinnerId] = useState('')
  const [starredIds, setStarredIds] = useState<string[]>([])
  const [eliminatedIds, setEliminatedIds] = useState<string[]>([])
  const [comment, setComment] = useState('')
  const [askComposing, setAskComposing] = useState(false)
  const [canvasTone, setCanvasTone] = useState<CanvasWellTone>('auto')
  const [submitting, setSubmitting] = useState(false)
  const [savingMode, setSavingMode] = useState(false)
  const [incomingToast, setIncomingToast] = useState<Item | null>(null)

  const modeRef = useRef(mode)
  modeRef.current = mode
  const selectedIdRef = useRef(selectedId)
  selectedIdRef.current = selectedId
  const itemsRef = useRef(items)
  itemsRef.current = items
  const composingRef = useRef(false)
  composingRef.current = comment.trim().length > 0 || askComposing

  // 同步皮肤到 body[data-theme] 与 localStorage
  useEffect(() => {
    document.body.setAttribute('data-theme', theme)
    try {
      window.localStorage.setItem(THEME_STORAGE_KEY, theme)
    } catch {
      // ignore storage restriction
    }
  }, [theme])

  // 支持宿主（DSH 插件 / WebView / iframe）通过 postMessage 同步主题或变量
  useEffect(() => {
    const onMessage = (ev: MessageEvent) => {
      const data = ev.data
      if (!data || typeof data !== 'object') {
        return
      }
      if (data.type === 'agent-bench:theme') {
        const t = data.theme
        if (t === 'sheet' || t === 'sepia' || t === 'darkroom') {
          setTheme(t)
        }
      } else if (data.type === 'agent-bench:tokens' && data.tokens && typeof data.tokens === 'object') {
        const rootStyle = document.documentElement.style
        for (const [k, v] of Object.entries(data.tokens as Record<string, unknown>)) {
          if (k.startsWith('--ab-') && typeof v === 'string') {
            rootStyle.setProperty(k, v)
          }
        }
      }
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [])

  // 初始数据加载
  useEffect(() => {
    let active = true
    Promise.all([fetchHealth(), fetchMode(), fetchItems('all')])
      .then(([h, m, list]) => {
        if (!active) {
          return
        }
        setHealth(h)
        setMode(m)
        const sorted = sortItemsByQueue(list, m.queue)
        setItems(sorted)
        setSelectedId((prev) => {
          if (prev && sorted.some((it) => it.id === prev)) {
            return prev
          }
          const firstPending = sorted.find((it) => it.status === 'pending')
          return firstPending?.id ?? sorted[0]?.id ?? null
        })
        setErrorMsg(null)
      })
      .catch((err: unknown) => {
        if (!active) {
          return
        }
        setErrorMsg(err instanceof Error ? err.message : '无法连接 agent-bench 控制面')
      })
      .finally(() => {
        if (active) {
          setLoading(false)
        }
      })

    return () => {
      active = false
    }
  }, [])

  // SSE 实时推送订阅
  useEffect(() => {
    const unsub = subscribeEvents(
      (ev) => {
        if (ev.type === 'mode.changed' && ev.mode) {
          const nextMode = ev.mode
          setMode(nextMode)
          setItems((prev) => sortItemsByQueue(prev, nextMode.queue))
          return
        }
        if ((ev.type === 'item.created' || ev.type === 'item.updated') && ev.item) {
          const incoming = ev.item
          setItems((prev) => upsertItem(prev, incoming, modeRef.current.queue))

          if (ev.type === 'item.created' && incoming.status === 'pending') {
            const cur = itemsRef.current.find((it) => it.id === selectedIdRef.current)
            if (shouldAutoFocusIncoming(cur, composingRef.current)) {
              setSelectedId(incoming.id)
              setActiveTab('workbench')
            } else {
              setIncomingToast(incoming)
            }
          }
        }
      },
      (connected) => setSseConnected(connected),
    )
    return unsub
  }, [])

  // 后端 FTS5 全文搜索防抖查询
  useEffect(() => {
    const q = searchQuery.trim()
    if (!q) {
      setSearchResults(null)
      return
    }
    const timer = window.setTimeout(() => {
      fetchItems('all', q, hostFilter || undefined)
        .then((res) => setSearchResults(res))
        .catch(() => setSearchResults([]))
    }, 180)
    return () => window.clearTimeout(timer)
  }, [searchQuery, hostFilter])

  const selectedItem = useMemo(
    () => items.find((it) => it.id === selectedId) ?? null,
    [items, selectedId],
  )

  // 切换条目时恢复或重置局部草稿状态
  useEffect(() => {
    if (!selectedItem) {
      setWinnerId('')
      setStarredIds([])
      setEliminatedIds([])
      setComment('')
      return
    }
    if (selectedItem.feedback) {
      setWinnerId(selectedItem.feedback.winner ?? '')
      setStarredIds(selectedItem.feedback.starred ?? [])
      setEliminatedIds(selectedItem.feedback.eliminated ?? [])
      setComment(selectedItem.feedback.comment ?? '')
    } else {
      setWinnerId(
        selectedItem.candidates && selectedItem.candidates.length === 1
          ? selectedItem.candidates[0].id
          : '',
      )
      setStarredIds([])
      setEliminatedIds([])
      setComment('')
    }
  }, [selectedItem?.id])

  // 全局快捷键：F 切换漫画沉浸，Esc 退出沉浸
  useEffect(() => {
    if (runtimeEnv.embed) {
      return
    }
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null
      const inEditable =
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      if (e.key === 'Escape' && immersive) {
        setImmersive(false)
        return
      }
      if (!inEditable && (e.key === 'f' || e.key === 'F') && activeTab === 'workbench') {
        e.preventDefault()
        setImmersive((v) => !v)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [immersive, activeTab, runtimeEnv.embed])

  // 漫画沉浸态下静止 2.5s 自动淡出 HUD
  useEffect(() => {
    if (!immersive) {
      setHudQuiet(false)
      return
    }
    let timer = window.setTimeout(() => setHudQuiet(true), 2200)
    const wake = () => {
      setHudQuiet(false)
      window.clearTimeout(timer)
      timer = window.setTimeout(() => setHudQuiet(true), 2200)
    }
    window.addEventListener('mousemove', wake)
    window.addEventListener('keydown', wake)
    return () => {
      window.clearTimeout(timer)
      window.removeEventListener('mousemove', wake)
      window.removeEventListener('keydown', wake)
    }
  }, [immersive])

  const pendingItems = useMemo(() => items.filter((it) => it.status === 'pending'), [items])
  const knownHosts = useMemo(() => {
    const set = new Set<string>()
    for (const it of items) {
      if (it.host) {
        set.add(it.host)
      }
    }
    return Array.from(set).sort()
  }, [items])

  const displayedQueue = useMemo(() => {
    const source = searchResults ?? items
    return filterQueueItems(source, queueStatusFilter, '').filter(
      (it) => !hostFilter || it.host === hostFilter,
    )
  }, [searchResults, items, queueStatusFilter, hostFilter])

  const cycleNavState = () => {
    setNavState((cur) => (cur === 'rail' ? 'expanded' : cur === 'expanded' ? 'hidden' : 'rail'))
  }

  const handleSubmitFeedback = useCallback(
    async (feedback: Feedback) => {
      if (!selectedItem) {
        return
      }
      setSubmitting(true)
      setErrorMsg(null)
      try {
        const updated = await submitFeedback(selectedItem.id, feedback)
        const nextList = upsertItem(itemsRef.current, updated, modeRef.current.queue)
        setItems(nextList)
        const nextId = selectNextItemAfterDecision(
          nextList,
          updated.id,
          modeRef.current.queue.auto_advance,
        )
        setSelectedId(nextId)
      } catch (err: unknown) {
        setErrorMsg(err instanceof Error ? err.message : '提交反馈失败')
      } finally {
        setSubmitting(false)
      }
    },
    [selectedItem],
  )

  const handleQuickRoutingMode = async (nextRouting: RoutingMode) => {
    if (nextRouting === mode.default_mode || savingMode) {
      return
    }
    setSavingMode(true)
    try {
      const updated = await updateMode({ ...mode, default_mode: nextRouting })
      setMode(updated)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '切换路由模式失败')
    } finally {
      setSavingMode(false)
    }
  }

  const handleSaveModeConfig = async (next: ModeConfig) => {
    setSavingMode(true)
    try {
      const updated = await updateMode(next)
      setMode(updated)
      setItems((prev) => sortItemsByQueue(prev, updated.queue))
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '保存配置失败')
    } finally {
      setSavingMode(false)
    }
  }

  const toggleStar = (candId: string) => {
    setStarredIds((prev) =>
      prev.includes(candId) ? prev.filter((id) => id !== candId) : [...prev, candId],
    )
  }

  const toggleEliminate = (candId: string) => {
    setEliminatedIds((prev) =>
      prev.includes(candId) ? prev.filter((id) => id !== candId) : [...prev, candId],
    )
  }

  const renderPriorityBadge = (item: Item) => {
    if (item.escalated) {
      return (
        <span
          className="rounded px-1.5 py-0.5 text-[10px] font-semibold"
          style={{ background: 'var(--ab-warning-bg)', color: 'var(--ab-warning)' }}
        >
          转人工
        </span>
      )
    }
    if (item.priority === 'urgent') {
      return (
        <span
          className="rounded px-1.5 py-0.5 text-[10px] font-semibold"
          style={{ background: 'var(--ab-negative-bg)', color: 'var(--ab-negative)' }}
        >
          紧急
        </span>
      )
    }
    if (item.priority === 'high') {
      return (
        <span
          className="rounded px-1.5 py-0.5 text-[10px] font-medium"
          style={{ background: 'var(--ab-accent-soft)', color: 'var(--ab-accent)' }}
        >
          高优
        </span>
      )
    }
    return null
  }

  const renderWorkbenchStage = () => {
    if (loading) {
      return (
        <div className="flex flex-1 items-center justify-center text-xs" style={{ color: 'var(--ab-muted)' }}>
          正在连接 agent-bench 控制面…
        </div>
      )
    }

    if (!selectedItem) {
      return (
        <div
          className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center"
          style={{ background: 'var(--ab-canvas-well)' }}
        >
          <div
            className="flex h-12 w-12 items-center justify-center rounded-full border"
            style={{ background: 'var(--ab-surface)', borderColor: 'var(--ab-border)' }}
          >
            <CheckCircle2 className="h-6 w-6" style={{ color: 'var(--ab-positive)' }} />
          </div>
          <div>
            <h2 className="text-base font-semibold" style={{ color: 'var(--ab-text)' }}>
              待办队列已清零
            </h2>
            <p className="mt-1 max-w-md text-xs leading-relaxed" style={{ color: 'var(--ab-muted)' }}>
              在任意机器运行 <code className="font-mono-tabular">abench ask</code> 或{' '}
              <code className="font-mono-tabular">abench push --wait</code>，待审条目将通过 SSE 实时出现在这里。
            </p>
          </div>
        </div>
      )
    }

    if (selectedItem.kind === 'ask') {
      return (
        <AskCard
          item={selectedItem}
          submitting={submitting}
          onSubmit={handleSubmitFeedback}
          onComposingChange={setAskComposing}
        />
      )
    }

    return (
      <>
        <CompareStage
          item={selectedItem}
          winnerId={winnerId}
          starredIds={starredIds}
          eliminatedIds={eliminatedIds}
          canvasTone={canvasTone}
          immersive={immersive}
          embed={runtimeEnv.embed}
          onSelectWinner={setWinnerId}
          onToggleStar={toggleStar}
          onToggleEliminate={toggleEliminate}
          onCanvasToneChange={setCanvasTone}
          onToggleImmersive={() => setImmersive((v) => !v)}
        />
        <DecisionBar
          item={selectedItem}
          winnerId={winnerId}
          starredIds={starredIds}
          eliminatedIds={eliminatedIds}
          comment={comment}
          submitting={submitting}
          immersive={immersive}
          embed={runtimeEnv.embed}
          onCommentChange={setComment}
          onSubmit={handleSubmitFeedback}
        />
      </>
    )
  }

  // ?embed=1 无外框窄栏嵌入模式（DSH 插件 / WebView / IDE iframe）
  if (runtimeEnv.embed) {
    return (
      <div className="flex h-full flex-col overflow-hidden" style={{ background: 'var(--ab-surface)' }}>
        <div
          className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
        >
          <div className="flex min-w-0 items-center gap-2">
            <span className="font-mono-tabular font-semibold" style={{ color: 'var(--ab-accent)' }}>
              agent-bench
            </span>
            <select
              value={selectedId ?? ''}
              onChange={(e) => setSelectedId(e.target.value || null)}
              className="h-6 max-w-[200px] truncate rounded border px-1.5 text-xs outline-none"
              style={{
                borderColor: 'var(--ab-control)',
                background: 'var(--ab-surface)',
                color: 'var(--ab-text)',
              }}
            >
              {items.length === 0 ? (
                <option value="">暂无待办</option>
              ) : (
                items.map((it) => (
                  <option key={it.id} value={it.id}>
                    {it.status === 'pending' ? '● ' : '✓ '}
                    {it.title}
                  </option>
                ))
              )}
            </select>
          </div>
          <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ab-muted)' }}>
            待审 {pendingItems.length}
          </span>
        </div>
        {errorMsg && (
          <div
            className="border-b px-3 py-1.5 text-xs"
            style={{ background: 'var(--ab-negative-bg)', color: 'var(--ab-negative)' }}
          >
            {errorMsg}
          </div>
        )}
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">{renderWorkbenchStage()}</div>
      </div>
    )
  }

  const gridColsClass =
    immersive || navState === 'hidden'
      ? 'grid-cols-1'
      : navState === 'rail'
        ? 'grid-cols-[54px_1fr]'
        : 'grid-cols-[200px_1fr]'

  const gridRowsClass = immersive ? 'grid-rows-1' : 'grid-rows-[46px_1fr]'

  return (
    <div
      className={`grid h-screen overflow-hidden transition-[grid-template-columns] duration-150 ${gridColsClass} ${gridRowsClass} ${
        immersive && hudQuiet ? 'immersive-quiet' : ''
      }`}
      style={{ background: 'var(--ab-ground)' }}
    >
      {/* 左上 Brand 角 */}
      <div
        className={`flex items-center overflow-hidden whitespace-nowrap ${
          navState === 'rail' ? 'justify-center px-0' : 'gap-2.5 px-3.5'
        } ${immersive || navState === 'hidden' ? 'hidden' : ''}`}
      >
        <div
          className="font-mono-tabular flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-[11px] font-semibold"
          style={{ background: 'var(--ab-accent)', color: 'var(--ab-accent-fg)' }}
        >
          ab
        </div>
        {navState === 'expanded' && (
          <span className="text-[13.5px] font-semibold tracking-tight" style={{ color: 'var(--ab-text)' }}>
            agent-bench
          </span>
        )}
      </div>

      {/* 顶部功能栏 */}
      <header
        className={`flex items-center justify-between gap-2 overflow-hidden px-3 ${
          immersive ? 'hidden' : ''
        }`}
      >
        <div className="flex min-w-0 items-center gap-2">
          <button
            type="button"
            onClick={cycleNavState}
            title="切换侧栏（图标轨 ↔ 完整展开 ↔ 隐藏）"
            className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2 text-xs transition-colors"
            style={{
              borderColor: 'var(--ab-border)',
              background: 'var(--ab-surface)',
              color: 'var(--ab-muted)',
            }}
          >
            <PanelLeft className="h-3.5 w-3.5" />
            {navState === 'hidden' && <span>侧栏</span>}
          </button>

          {activeTab === 'workbench' && (
            <button
              type="button"
              onClick={() => setQueueOpen((v) => !v)}
              className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs transition-colors"
              style={{
                borderColor: queueOpen ? 'transparent' : 'var(--ab-border)',
                background: queueOpen ? 'var(--ab-accent-soft)' : 'var(--ab-surface)',
                color: queueOpen ? 'var(--ab-accent)' : 'var(--ab-text)',
                fontWeight: queueOpen ? 600 : 500,
              }}
            >
              <ListFilter className="h-3.5 w-3.5" />
              <span>队列</span>
              <span
                className="font-mono-tabular rounded-full px-1.5 py-0 text-[11px]"
                style={{
                  background: pendingItems.length > 0 ? 'var(--ab-accent)' : 'var(--ab-raised)',
                  color: pendingItems.length > 0 ? 'var(--ab-accent-fg)' : 'var(--ab-muted)',
                }}
              >
                {pendingItems.length}
              </span>
            </button>
          )}

          {selectedItem?.host && activeTab === 'workbench' && (
            <span
              className="font-mono-tabular hidden items-center gap-1 rounded px-2 py-0.5 text-[11px] md:inline-flex"
              style={{
                background: 'var(--ab-surface)',
                border: '1px solid var(--ab-border)',
                color: 'var(--ab-muted)',
              }}
              title="来源工作机"
            >
              <Server className="h-3 w-3" />
              {selectedItem.host}
            </span>
          )}
        </div>

        <div className="flex items-center gap-2">
          {/* 顶栏三态决策路由快捷切换 */}
          <div
            className="hidden items-center rounded-md border p-0.5 text-[11.5px] sm:inline-flex"
            style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
            title="切换决策路由模式"
          >
            {(
              [
                ['manual', '人工'],
                ['auto', '自动'],
                ['supervisor', '托管'],
              ] as const
            ).map(([mKey, label]) => {
              const active = mode.default_mode === mKey
              return (
                <button
                  key={mKey}
                  type="button"
                  disabled={savingMode}
                  onClick={() => void handleQuickRoutingMode(mKey)}
                  className="rounded px-2 py-0.5 transition-colors"
                  style={{
                    background: active ? 'var(--ab-accent-soft)' : 'transparent',
                    color: active ? 'var(--ab-accent)' : 'var(--ab-muted)',
                    fontWeight: active ? 600 : 400,
                  }}
                >
                  {label}
                </button>
              )
            })}
          </div>

          {/* SSE 连接状态灯 */}
          <span
            className="font-mono-tabular inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[11px]"
            style={{
              borderColor: 'var(--ab-border)',
              background: 'var(--ab-surface)',
              color: sseConnected ? 'var(--ab-positive)' : 'var(--ab-muted)',
            }}
            title={sseConnected ? 'SSE 实时通道已连接' : 'SSE 连接断开，正在重连'}
          >
            {sseConnected ? <Wifi className="h-3 w-3" /> : <WifiOff className="h-3 w-3" />}
            <span className="hidden lg:inline">{sseConnected ? '实时' : '重连'}</span>
          </span>
        </div>
      </header>

      {/* 左侧三态导航栏 */}
      <aside
        className={`flex flex-col justify-between overflow-hidden pb-3 pt-2 ${
          navState === 'rail' ? 'items-center px-1.5' : 'px-2.5'
        } ${immersive || navState === 'hidden' ? 'hidden' : ''}`}
      >
        <nav className="flex w-full flex-col gap-1">
          {(
            [
              ['workbench', '审阅比选', Inbox, pendingItems.length],
              ['history', '历史检索', Clock, items.length],
              ['settings', '路由与设置', Settings, 0],
            ] as const
          ).map(([tabKey, label, Icon, badge]) => {
            const active = activeTab === tabKey
            return (
              <button
                key={tabKey}
                type="button"
                title={label}
                onClick={() => setActiveTab(tabKey)}
                className={`relative flex h-8.5 items-center rounded-md text-[13px] transition-colors ${
                  navState === 'rail'
                    ? 'mx-auto w-9.5 justify-center px-0'
                    : 'w-full justify-between px-2.5'
                }`}
                style={{
                  background: active ? 'var(--ab-active)' : 'transparent',
                  color: active ? 'var(--ab-text)' : 'var(--ab-muted)',
                  fontWeight: active ? 600 : 400,
                }}
              >
                <span className="flex items-center gap-2.5">
                  <Icon className="h-4 w-4 shrink-0" />
                  {navState === 'expanded' && <span>{label}</span>}
                </span>
                {navState === 'expanded' && badge > 0 && (
                  <span
                    className="font-mono-tabular rounded-full px-1.5 text-[11px]"
                    style={{
                      background: active ? 'var(--ab-accent)' : 'var(--ab-surface)',
                      color: active ? 'var(--ab-accent-fg)' : 'var(--ab-text)',
                      border: active ? 'none' : '1px solid var(--ab-border)',
                    }}
                  >
                    {badge}
                  </span>
                )}
                {navState === 'rail' && tabKey === 'workbench' && pendingItems.length > 0 && (
                  <span
                    className="absolute right-1.5 top-1.5 h-1.5 w-1.5 rounded-full"
                    style={{ background: 'var(--ab-accent)' }}
                  />
                )}
              </button>
            )
          })}
        </nav>

        {/* 左下三套皮肤一键切换 */}
        <div
          className={`flex items-center justify-center gap-1.5 rounded-lg border p-1.5 ${
            navState === 'rail' ? 'flex-col' : 'flex-row'
          }`}
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
          title="切换工作台皮肤"
        >
          {(
            [
              ['sheet', '清爽工作纸', '#ffffff'],
              ['sepia', '护眼暖米', '#f1ece2'],
              ['darkroom', '暗房深灰', '#15181d'],
            ] as const
          ).map(([tKey, label, swatch]) => (
            <button
              key={tKey}
              type="button"
              title={label}
              aria-label={label}
              onClick={() => setTheme(tKey)}
              className="h-4.5 w-4.5 rounded-full border-2 transition-transform hover:scale-105"
              style={{
                background: swatch,
                borderColor: theme === tKey ? 'var(--ab-accent)' : 'var(--ab-control)',
              }}
            />
          ))}
        </div>
      </aside>

      {/* 右下主工作纸容器（方案 I 标志性 1px 细边圆角工作纸） */}
      <main
        className={`flex min-h-0 min-w-0 overflow-hidden ${
          immersive
            ? 'p-0'
            : navState === 'hidden'
              ? 'px-2 pb-2 pt-0'
              : 'pb-2 pl-0 pr-2 pt-0'
        }`}
      >
        <div
          className={`flex min-h-0 flex-1 flex-col overflow-hidden ${
            immersive ? 'rounded-none border-0' : 'rounded-[14px] border'
          }`}
          style={{
            background: 'var(--ab-surface)',
            borderColor: 'var(--ab-border)',
          }}
        >
          {errorMsg && (
            <div
              className="flex items-center justify-between border-b px-4 py-1.5 text-xs"
              style={{
                background: 'var(--ab-negative-bg)',
                borderColor: 'var(--ab-border)',
                color: 'var(--ab-negative)',
              }}
            >
              <span>{errorMsg}</span>
              <button type="button" onClick={() => setErrorMsg(null)} className="underline">
                关闭
              </button>
            </div>
          )}

          {activeTab === 'settings' && (
            <SettingsView
              mode={mode}
              health={health}
              theme={theme}
              saving={savingMode}
              onSaveMode={handleSaveModeConfig}
              onThemeChange={setTheme}
            />
          )}

          {activeTab === 'history' && (
            <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
              <div
                className="flex flex-wrap items-center gap-2 border-b px-4 py-3"
                style={{ borderColor: 'var(--ab-border)' }}
              >
                <div className="relative min-w-[220px] flex-1">
                  <Search
                    className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
                    style={{ color: 'var(--ab-muted)' }}
                  />
                  <input
                    type="search"
                    value={searchQuery}
                    onChange={(e) => setSearchQuery(e.target.value)}
                    placeholder="SQLite FTS5 全文检索（标题、批注、项目、机器名、会话上下文）…"
                    className="h-8 w-full rounded-md border pl-8 pr-3 text-xs outline-none"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  />
                </div>
                {knownHosts.length > 0 && (
                  <select
                    value={hostFilter}
                    onChange={(e) => setHostFilter(e.target.value)}
                    className="h-8 rounded-md border px-2 text-xs outline-none"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  >
                    <option value="">全部机器</option>
                    {knownHosts.map((h) => (
                      <option key={h} value={h}>
                        {h}
                      </option>
                    ))}
                  </select>
                )}
              </div>

              <div className="flex-1 overflow-y-auto">
                {(searchResults ?? items)
                  .filter((it) => !hostFilter || it.host === hostFilter)
                  .map((it) => (
                    <button
                      key={it.id}
                      type="button"
                      onClick={() => {
                        setSelectedId(it.id)
                        setActiveTab('workbench')
                      }}
                      className="flex w-full items-center justify-between gap-4 border-b px-4 py-3 text-left transition-colors hover:opacity-90"
                      style={{
                        borderColor: 'var(--ab-rule)',
                        background:
                          it.id === selectedId ? 'var(--ab-accent-soft)' : 'transparent',
                      }}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2 text-[11px]">
                          <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
                            {it.id}
                          </span>
                          <span
                            className="rounded-full px-2 py-0.5 font-medium"
                            style={{
                              background:
                                it.status === 'pending'
                                  ? 'var(--ab-warning-bg)'
                                  : it.status === 'changes_requested'
                                    ? 'var(--ab-negative-bg)'
                                    : 'var(--ab-positive-bg)',
                              color:
                                it.status === 'pending'
                                  ? 'var(--ab-warning)'
                                  : it.status === 'changes_requested'
                                    ? 'var(--ab-negative)'
                                    : 'var(--ab-positive)',
                            }}
                          >
                            {it.status}
                          </span>
                          {renderPriorityBadge(it)}
                          {it.project && (
                            <span className="font-mono-tabular" style={{ color: 'var(--ab-accent)' }}>
                              {it.project}
                            </span>
                          )}
                          {it.host && (
                            <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
                              @{it.host}
                            </span>
                          )}
                        </div>
                        <div className="mt-1 truncate text-[13.5px] font-medium" style={{ color: 'var(--ab-text)' }}>
                          {it.title}
                        </div>
                        {it.feedback?.comment && (
                          <div className="mt-0.5 truncate text-xs" style={{ color: 'var(--ab-muted)' }}>
                            回执：{it.feedback.comment}
                          </div>
                        )}
                      </div>
                      <span className="font-mono-tabular shrink-0 text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                        {it.created_at.replace('T', ' ').slice(0, 16)}
                      </span>
                    </button>
                  ))}
              </div>
            </div>
          )}

          {activeTab === 'workbench' && (
            <div className="flex min-h-0 flex-1 overflow-hidden">
              {/* 可折叠多推送队列（默认收起，管理多 Agent 并发推送时一键展开） */}
              {!immersive && queueOpen && (
                <section
                  className="flex w-68 shrink-0 flex-col border-r"
                  style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
                >
                  <div className="space-y-2 border-b p-3" style={{ borderColor: 'var(--ab-border)' }}>
                    <div className="flex items-center justify-between text-xs font-semibold">
                      <span>推送队列</span>
                      <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                        {mode.queue.order}
                      </span>
                    </div>
                    <div
                      className="grid grid-cols-3 rounded-md border p-0.5 text-[11px]"
                      style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
                    >
                      {(
                        [
                          ['pending', `待审 (${pendingItems.length})`],
                          ['done', '已完成'],
                          ['all', '全部'],
                        ] as const
                      ).map(([fKey, label]) => (
                        <button
                          key={fKey}
                          type="button"
                          onClick={() => setQueueStatusFilter(fKey)}
                          className="rounded py-1 transition-colors"
                          style={{
                            background: queueStatusFilter === fKey ? 'var(--ab-surface)' : 'transparent',
                            color: queueStatusFilter === fKey ? 'var(--ab-text)' : 'var(--ab-muted)',
                            fontWeight: queueStatusFilter === fKey ? 600 : 400,
                          }}
                        >
                          {label}
                        </button>
                      ))}
                    </div>
                    <input
                      type="search"
                      value={searchQuery}
                      onChange={(e) => setSearchQuery(e.target.value)}
                      placeholder="搜索标题 / 批注 / 项目…"
                      className="h-7 w-full rounded border px-2 text-xs outline-none"
                      style={{
                        borderColor: 'var(--ab-control)',
                        background: 'var(--ab-surface)',
                        color: 'var(--ab-text)',
                      }}
                    />
                  </div>

                  <div className="flex-1 overflow-y-auto">
                    {displayedQueue.length === 0 ? (
                      <div className="p-4 text-center text-xs" style={{ color: 'var(--ab-muted)' }}>
                        当前筛选下没有条目
                      </div>
                    ) : (
                      displayedQueue.map((it) => {
                        const active = it.id === selectedId
                        return (
                          <button
                            key={it.id}
                            type="button"
                            onClick={() => setSelectedId(it.id)}
                            className="block w-full border-b px-3.5 py-2.5 text-left transition-colors"
                            style={{
                              borderColor: 'var(--ab-rule)',
                              background: active ? 'var(--ab-accent-soft)' : 'transparent',
                            }}
                          >
                            <div className="mb-1 flex items-center justify-between gap-1 text-[11px]">
                              <span className="font-mono-tabular truncate" style={{ color: 'var(--ab-muted)' }}>
                                {it.kind} · {it.id.slice(-3)}
                              </span>
                              <div className="flex items-center gap-1">
                                {renderPriorityBadge(it)}
                                {it.status !== 'pending' && (
                                  <span
                                    className="rounded px-1 text-[10px]"
                                    style={{
                                      background: 'var(--ab-positive-bg)',
                                      color: 'var(--ab-positive)',
                                    }}
                                  >
                                    {it.status}
                                  </span>
                                )}
                              </div>
                            </div>
                            <div
                              className="line-clamp-2 text-[13px] font-medium leading-snug"
                              style={{ color: 'var(--ab-text)' }}
                            >
                              {it.title}
                            </div>
                            {(it.project || it.host) && (
                              <div
                                className="font-mono-tabular mt-1 truncate text-[10.5px]"
                                style={{ color: 'var(--ab-muted)' }}
                              >
                                {[it.project, it.host ? `@${it.host}` : ''].filter(Boolean).join(' · ')}
                              </div>
                            )}
                          </button>
                        )
                      })
                    )}
                  </div>
                </section>
              )}

              {/* 右侧核心画布 + 底部决策条 */}
              <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
                {renderWorkbenchStage()}
              </div>
            </div>
          )}
        </div>
      </main>

      {/* 不打断当前审阅的新消息轻提示胶囊 */}
      {incomingToast && (
        <div
          className="fixed bottom-16 right-4 z-50 flex max-w-sm items-center gap-3 rounded-xl border px-3.5 py-2.5 text-xs shadow-sm"
          style={{
            background: 'var(--ab-surface)',
            borderColor: 'var(--ab-accent)',
            color: 'var(--ab-text)',
          }}
        >
          <Sparkles className="h-4 w-4 shrink-0" style={{ color: 'var(--ab-accent)' }} />
          <div className="min-w-0 flex-1">
            <div className="font-semibold">新推送已入队</div>
            <div className="truncate" style={{ color: 'var(--ab-muted)' }}>
              {incomingToast.title}
            </div>
          </div>
          <button
            type="button"
            onClick={() => {
              setSelectedId(incomingToast.id)
              setActiveTab('workbench')
              setIncomingToast(null)
            }}
            className="shrink-0 rounded px-2 py-1 font-semibold"
            style={{ background: 'var(--ab-accent)', color: 'var(--ab-accent-fg)' }}
          >
            查看
          </button>
          <button
            type="button"
            onClick={() => setIncomingToast(null)}
            className="shrink-0 text-[11px]"
            style={{ color: 'var(--ab-muted)' }}
          >
            稍后
          </button>
        </div>
      )}
    </div>
  )
}
