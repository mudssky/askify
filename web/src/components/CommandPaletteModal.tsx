import {
  CheckCircle2,
  Clock,
  Copy,
  ExternalLink,
  FolderTree,
  GitBranch,
  Inbox,
  Keyboard,
  Layers,
  RefreshCw,
  Search,
  Settings,
  Sparkles,
  Trash2,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { AppRoute } from '../lib/navigation'
import type { Item, WorkspaceSummary } from '../lib/types'

export interface CommandPaletteAction {
  id: string
  group: '条目' | '工作区' | '导航' | '快捷操作'
  title: string
  subtitle?: string
  badge?: string
  shortcut?: string
  keywords: string
  icon:
    | 'item-pending'
    | 'item-done'
    | 'workspace'
    | 'roadmap'
    | 'artifacts'
    | 'tab'
    | 'copy'
    | 'external'
    | 'refresh'
    | 'memory'
    | 'update'
    | 'settings'
    | 'shortcut'
  run: () => void
}

interface CommandPaletteModalProps {
  open: boolean
  onClose: () => void
  items: Item[]
  workspaces: WorkspaceSummary[]
  isDesktopShell: boolean
  onNavigate: (route: AppRoute) => void
  onCopyWebLink: () => void
  onOpenInBrowser?: () => void
  onRefresh: () => void
  onReleaseMemory?: () => void
  onCheckUpdate?: () => void
  onOpenShortcuts: () => void
}

function renderIcon(kind: CommandPaletteAction['icon']) {
  const cls = 'h-3.5 w-3.5 shrink-0'
  switch (kind) {
    case 'item-pending':
      return <Inbox className={cls} style={{ color: 'var(--askify-accent)' }} />
    case 'item-done':
      return <CheckCircle2 className={cls} style={{ color: 'var(--askify-positive)' }} />
    case 'workspace':
      return <FolderTree className={cls} style={{ color: 'var(--askify-accent)' }} />
    case 'roadmap':
      return <GitBranch className={cls} style={{ color: 'var(--askify-accent)' }} />
    case 'artifacts':
      return <Layers className={cls} style={{ color: 'var(--askify-accent)' }} />
    case 'copy':
      return <Copy className={cls} />
    case 'external':
      return <ExternalLink className={cls} />
    case 'refresh':
      return <RefreshCw className={cls} />
    case 'memory':
      return <Trash2 className={cls} />
    case 'update':
      return <Sparkles className={cls} />
    case 'settings':
      return <Settings className={cls} />
    case 'shortcut':
      return <Keyboard className={cls} />
    default:
      return <Clock className={cls} />
  }
}

export function CommandPaletteModal({
  open,
  onClose,
  items,
  workspaces,
  isDesktopShell,
  onNavigate,
  onCopyWebLink,
  onOpenInBrowser,
  onRefresh,
  onReleaseMemory,
  onCheckUpdate,
  onOpenShortcuts,
}: CommandPaletteModalProps) {
  const [query, setQuery] = useState('')
  const [activeIndex, setActiveIndex] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) {
      return
    }
    setQuery('')
    setActiveIndex(0)
    const raf = window.requestAnimationFrame(() => {
      inputRef.current?.focus()
    })
    return () => window.cancelAnimationFrame(raf)
  }, [open])

  const allCommands = useMemo<CommandPaletteAction[]>(() => {
    const cmds: CommandPaletteAction[] = []

    // 1. 高频快捷操作
    cmds.push({
      id: 'act-copy-link',
      group: '快捷操作',
      title: '复制当前页面 Web 链接',
      subtitle: isDesktopShell ? '自动映射为可分享的服务端真实地址' : '复制当前视图深链 URL',
      shortcut: 'Ctrl+L',
      keywords: 'copy link url share web 复制 链接 分享',
      icon: 'copy',
      run: () => onCopyWebLink(),
    })

    if (isDesktopShell && onOpenInBrowser) {
      cmds.push({
        id: 'act-open-browser',
        group: '快捷操作',
        title: '在默认浏览器中打开当前页面',
        subtitle: '用系统浏览器打开对应 Web 地址',
        keywords: 'open browser external web 浏览器 打开 外部',
        icon: 'external',
        run: () => onOpenInBrowser(),
      })
    }

    cmds.push({
      id: 'act-refresh',
      group: '快捷操作',
      title: '刷新当前视图数据',
      subtitle: '重新拉取待审队列、历史记录与工作区状态',
      keywords: 'refresh reload sync 刷新 重载',
      icon: 'refresh',
      run: () => onRefresh(),
    })

    if (isDesktopShell && onReleaseMemory) {
      cmds.push({
        id: 'act-release-mem',
        group: '快捷操作',
        title: '释放桌面端后台闲置内存',
        subtitle: '回收隐藏弹窗 WebView 并归还 Go 空闲堆内存',
        keywords: 'memory gc release 内存 释放 清理',
        icon: 'memory',
        run: () => onReleaseMemory(),
      })
    }

    if (isDesktopShell && onCheckUpdate) {
      cmds.push({
        id: 'act-check-update',
        group: '快捷操作',
        title: '检查桌面端更新',
        subtitle: '向控制面查询最新版本桌面客户端',
        keywords: 'update upgrade version 更新 升级 版本',
        icon: 'update',
        run: () => onCheckUpdate(),
      })
    }

    cmds.push({
      id: 'act-shortcuts',
      group: '快捷操作',
      title: '查看快捷键速查表',
      shortcut: '?',
      keywords: 'shortcut keymap help 快捷键 帮助',
      icon: 'shortcut',
      run: () => onOpenShortcuts(),
    })

    // 2. 一级导航
    cmds.push(
      {
        id: 'nav-workbench',
        group: '导航',
        title: '前往 · 审阅比选工作台',
        keywords: 'workbench ask review 审阅 比选 提问 工作台',
        icon: 'item-pending',
        run: () => onNavigate({ tab: 'workbench', itemId: null }),
      },
      {
        id: 'nav-history',
        group: '导航',
        title: '前往 · 历史检索',
        keywords: 'history search archive 历史 检索 归档',
        icon: 'tab',
        run: () => onNavigate({ tab: 'history' }),
      },
      {
        id: 'nav-artifacts',
        group: '导航',
        title: '前往 · 产物库',
        subtitle: '分类浏览、检索与跨条目对比截图、原型、文档与代码产物',
        keywords: 'artifacts library files prototypes docs 产物 产物库 原型 交付 文档',
        icon: 'artifacts',
        run: () => onNavigate({ tab: 'artifacts', artifactId: null }),
      },
      {
        id: 'nav-settings',
        group: '导航',
        title: '前往 · 路由与设置',
        keywords: 'settings preferences routing mode 设置 偏好 路由 桌面',
        icon: 'settings',
        run: () => onNavigate({ tab: 'settings' }),
      },
    )

    // 3. 工作区 & 路线图直达
    for (const ws of workspaces) {
      const wsLabel = ws.name || ws.id
      cmds.push({
        id: `ws-tasks-${ws.id}`,
        group: '工作区',
        title: `工作区 · ${wsLabel}（任务看板）`,
        subtitle: ws.rel_path || ws.id,
        badge: `${ws.active_tasks} 进行中`,
        keywords: `workspace tasks board ${ws.id} ${wsLabel} ${ws.rel_path ?? ''} 工作区 任务 看板`,
        icon: 'workspace',
        run: () => onNavigate({ tab: 'workspaces', wsId: ws.id, wsSub: 'tasks' }),
      })
      if ((ws.roadmap_count ?? 0) > 0) {
        cmds.push({
          id: `ws-roadmap-${ws.id}`,
          group: '工作区',
          title: `路线图 · ${wsLabel}`,
          subtitle: `${ws.roadmap_count} 条路线图`,
          badge: '路线图',
          keywords: `roadmap milestone ${ws.id} ${wsLabel} 路线图 里程碑`,
          icon: 'roadmap',
          run: () => onNavigate({ tab: 'workspaces', wsId: ws.id, wsSub: 'roadmaps' }),
        })
      }
    }

    // 4. 最近条目（待审优先，最多展示 30 条）
    const orderedItems = [
      ...items.filter((it) => it.status === 'pending'),
      ...items.filter((it) => it.status !== 'pending'),
    ].slice(0, 30)

    for (const it of orderedItems) {
      const pending = it.status === 'pending'
      cmds.push({
        id: `item-${it.id}`,
        group: '条目',
        title: it.title || it.id,
        subtitle: `${it.id}${it.project ? ` · ${it.project}` : ''}${it.host ? ` · ${it.host}` : ''}`,
        badge: pending ? '待审' : it.status === 'answered' ? '已回复' : it.status,
        keywords: `${it.id} ${it.title} ${it.project ?? ''} ${it.host ?? ''} ${it.summary ?? ''} ${it.kind}`,
        icon: pending ? 'item-pending' : 'item-done',
        run: () => onNavigate({ tab: 'workbench', itemId: it.id }),
      })
    }

    return cmds
  }, [
    isDesktopShell,
    items,
    workspaces,
    onNavigate,
    onCopyWebLink,
    onOpenInBrowser,
    onRefresh,
    onReleaseMemory,
    onCheckUpdate,
    onOpenShortcuts,
  ])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) {
      return allCommands.slice(0, 18)
    }
    const terms = q.split(/\s+/).filter(Boolean)
    return allCommands
      .filter((cmd) => {
        const hay = `${cmd.title} ${cmd.subtitle ?? ''} ${cmd.group} ${cmd.keywords}`.toLowerCase()
        return terms.every((t) => hay.includes(t))
      })
      .slice(0, 24)
  }, [allCommands, query])

  useEffect(() => {
    setActiveIndex(0)
  }, [query])

  useEffect(() => {
    if (!open) {
      return
    }
    const el = listRef.current?.querySelector<HTMLElement>(`[data-cmd-idx="${activeIndex}"]`)
    el?.scrollIntoView({ block: 'nearest' })
  }, [activeIndex, open])

  if (!open) {
    return null
  }

  const execute = (cmd: CommandPaletteAction | undefined) => {
    if (!cmd) {
      return
    }
    onClose()
    cmd.run()
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/45 px-4 pt-[11vh] backdrop-blur-[1px]"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) {
          onClose()
        }
      }}
      role="dialog"
      aria-modal="true"
      aria-label="快捷跳转与命令面板"
    >
      <div
        className="flex w-full max-w-[560px] flex-col overflow-hidden rounded-xl border shadow-2xl"
        style={{
          background: 'var(--askify-surface)',
          borderColor: 'var(--askify-border)',
        }}
        onKeyDown={(e) => {
          if (e.key === 'Escape') {
            e.preventDefault()
            e.stopPropagation()
            onClose()
          } else if (e.key === 'ArrowDown') {
            e.preventDefault()
            setActiveIndex((prev) => (filtered.length > 0 ? (prev + 1) % filtered.length : 0))
          } else if (e.key === 'ArrowUp') {
            e.preventDefault()
            setActiveIndex((prev) =>
              filtered.length > 0 ? (prev - 1 + filtered.length) % filtered.length : 0,
            )
          } else if (e.key === 'Enter') {
            e.preventDefault()
            execute(filtered[activeIndex])
          }
        }}
      >
        <div
          className="flex items-center gap-2.5 border-b px-3.5 py-2.5"
          style={{ borderColor: 'var(--askify-border)' }}
        >
          <Search className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-muted)' }} />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="搜索待审/历史条目、工作区、路线图或快捷命令…"
            className="w-full bg-transparent text-[0.9rem] outline-none"
            style={{ color: 'var(--askify-text)' }}
          />
          <kbd
            className="font-mono-tabular shrink-0 rounded border px-1.5 py-0.5 text-[0.72rem]"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
            }}
          >
            ESC
          </kbd>
        </div>

        <div ref={listRef} className="max-h-[380px] overflow-y-auto p-1.5">
          {filtered.length === 0 ? (
            <div
              className="px-4 py-10 text-center text-xs"
              style={{ color: 'var(--askify-muted)' }}
            >
              没有匹配的条目、工作区或命令
            </div>
          ) : (
            filtered.map((cmd, idx) => {
              const prevGroup = idx > 0 ? filtered[idx - 1].group : null
              const showGroupHeader = cmd.group !== prevGroup
              const active = idx === activeIndex
              return (
                <div key={cmd.id}>
                  {showGroupHeader && (
                    <div
                      className="px-2.5 pb-1 pt-2 text-[0.72rem] font-semibold uppercase tracking-wide"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {cmd.group}
                    </div>
                  )}
                  <button
                    type="button"
                    data-cmd-idx={idx}
                    onMouseEnter={() => setActiveIndex(idx)}
                    onClick={() => execute(cmd)}
                    className="flex w-full items-center justify-between gap-3 rounded-lg px-2.5 py-2 text-left transition-colors"
                    style={{
                      background: active ? 'var(--askify-accent-soft)' : 'transparent',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <span className="flex min-w-0 items-center gap-2.5">
                      {renderIcon(cmd.icon)}
                      <span className="min-w-0">
                        <span className="block truncate text-[0.86rem] font-medium">
                          {cmd.title}
                        </span>
                        {cmd.subtitle && (
                          <span
                            className="font-mono-tabular block truncate text-[0.75rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {cmd.subtitle}
                          </span>
                        )}
                      </span>
                    </span>
                    <span className="flex shrink-0 items-center gap-1.5">
                      {cmd.badge && (
                        <span
                          className="font-mono-tabular rounded-full border px-1.5 py-0 text-[0.72rem]"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          {cmd.badge}
                        </span>
                      )}
                      {cmd.shortcut && (
                        <kbd
                          className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-raised)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          {cmd.shortcut}
                        </kbd>
                      )}
                    </span>
                  </button>
                </div>
              )
            })
          )}
        </div>

        <div
          className="flex items-center justify-between border-t px-3.5 py-1.5 text-[0.74rem]"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-muted)',
          }}
        >
          <span>↑/↓ 移动 · Enter 执行</span>
          <span>Ctrl+K 呼出 · Alt+←/→ 历史前进/后退</span>
        </div>
      </div>
    </div>
  )
}
