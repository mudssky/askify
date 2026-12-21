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
import { useTranslation } from 'react-i18next'
import type { AppRoute } from '../lib/navigation'
import type { Item, WorkspaceSummary } from '../lib/types'

export type CommandPaletteGroup = 'items' | 'workspaces' | 'navigation' | 'actions'

export interface CommandPaletteAction {
  id: string
  group: CommandPaletteGroup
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
  const { t } = useTranslation()
  const [query, setQuery] = useState('')
  const [activeIndex, setActiveIndex] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)

  const groupLabels: Record<CommandPaletteGroup, string> = useMemo(
    () => ({
      items: t('commandPalette.groups.items'),
      workspaces: t('commandPalette.groups.workspaces'),
      navigation: t('commandPalette.groups.navigation'),
      actions: t('commandPalette.groups.actions'),
    }),
    [t],
  )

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
      group: 'actions',
      title: t('commandPalette.actions.copyLink.title'),
      subtitle: isDesktopShell
        ? t('commandPalette.actions.copyLink.subtitleDesktop')
        : t('commandPalette.actions.copyLink.subtitleWeb'),
      shortcut: 'Ctrl+L',
      keywords: t('commandPalette.actions.copyLink.keywords'),
      icon: 'copy',
      run: () => onCopyWebLink(),
    })

    if (isDesktopShell && onOpenInBrowser) {
      cmds.push({
        id: 'act-open-browser',
        group: 'actions',
        title: t('commandPalette.actions.openBrowser.title'),
        subtitle: t('commandPalette.actions.openBrowser.subtitle'),
        keywords: t('commandPalette.actions.openBrowser.keywords'),
        icon: 'external',
        run: () => onOpenInBrowser(),
      })
    }

    cmds.push({
      id: 'act-refresh',
      group: 'actions',
      title: t('commandPalette.actions.refresh.title'),
      subtitle: t('commandPalette.actions.refresh.subtitle'),
      keywords: t('commandPalette.actions.refresh.keywords'),
      icon: 'refresh',
      run: () => onRefresh(),
    })

    if (isDesktopShell && onReleaseMemory) {
      cmds.push({
        id: 'act-release-mem',
        group: 'actions',
        title: t('commandPalette.actions.releaseMemory.title'),
        subtitle: t('commandPalette.actions.releaseMemory.subtitle'),
        keywords: t('commandPalette.actions.releaseMemory.keywords'),
        icon: 'memory',
        run: () => onReleaseMemory(),
      })
    }

    if (isDesktopShell && onCheckUpdate) {
      cmds.push({
        id: 'act-check-update',
        group: 'actions',
        title: t('commandPalette.actions.checkUpdate.title'),
        subtitle: t('commandPalette.actions.checkUpdate.subtitle'),
        keywords: t('commandPalette.actions.checkUpdate.keywords'),
        icon: 'update',
        run: () => onCheckUpdate(),
      })
    }

    cmds.push({
      id: 'act-shortcuts',
      group: 'actions',
      title: t('commandPalette.actions.shortcuts.title'),
      shortcut: '?',
      keywords: t('commandPalette.actions.shortcuts.keywords'),
      icon: 'shortcut',
      run: () => onOpenShortcuts(),
    })

    // 2. 一级导航
    cmds.push(
      {
        id: 'nav-workbench',
        group: 'navigation',
        title: t('commandPalette.nav.workbench.title'),
        keywords: t('commandPalette.nav.workbench.keywords'),
        icon: 'item-pending',
        run: () => onNavigate({ tab: 'workbench', itemId: null }),
      },
      {
        id: 'nav-history',
        group: 'navigation',
        title: t('commandPalette.nav.history.title'),
        keywords: t('commandPalette.nav.history.keywords'),
        icon: 'tab',
        run: () => onNavigate({ tab: 'history' }),
      },
      {
        id: 'nav-artifacts',
        group: 'navigation',
        title: t('commandPalette.nav.artifacts.title'),
        subtitle: t('commandPalette.nav.artifacts.subtitle'),
        keywords: t('commandPalette.nav.artifacts.keywords'),
        icon: 'artifacts',
        run: () => onNavigate({ tab: 'artifacts', artifactId: null }),
      },
      {
        id: 'nav-settings',
        group: 'navigation',
        title: t('commandPalette.nav.settings.title'),
        keywords: t('commandPalette.nav.settings.keywords'),
        icon: 'settings',
        run: () => onNavigate({ tab: 'settings' }),
      },
    )

    // 3. 工作区 & 路线图直达
    for (const ws of workspaces) {
      const wsLabel = ws.name || ws.id
      cmds.push({
        id: `ws-tasks-${ws.id}`,
        group: 'workspaces',
        title: t('commandPalette.workspace.tasksTitle', { name: wsLabel }),
        subtitle: ws.rel_path || ws.id,
        badge: t('commandPalette.workspace.activeTasksBadge', { count: ws.active_tasks }),
        keywords: `${ws.id} ${wsLabel} ${ws.rel_path ?? ''} ${t('commandPalette.workspace.tasksKeywords')}`,
        icon: 'workspace',
        run: () => onNavigate({ tab: 'workspaces', wsId: ws.id, wsSub: 'tasks' }),
      })
      if ((ws.roadmap_count ?? 0) > 0) {
        cmds.push({
          id: `ws-roadmap-${ws.id}`,
          group: 'workspaces',
          title: t('commandPalette.workspace.roadmapTitle', { name: wsLabel }),
          subtitle: t('commandPalette.workspace.roadmapSubtitle', {
            count: ws.roadmap_count ?? 0,
          }),
          badge: t('commandPalette.workspace.roadmapBadge'),
          keywords: `${ws.id} ${wsLabel} ${t('commandPalette.workspace.roadmapKeywords')}`,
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
        group: 'items',
        title: it.title || it.id,
        subtitle: `${it.id}${it.project ? ` · ${it.project}` : ''}${it.host ? ` · ${it.host}` : ''}`,
        badge: pending
          ? t('commandPalette.itemBadge.pending')
          : it.status === 'answered'
            ? t('commandPalette.itemBadge.answered')
            : it.status,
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
    t,
  ])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) {
      return allCommands.slice(0, 18)
    }
    const terms = q.split(/\s+/).filter(Boolean)
    return allCommands
      .filter((cmd) => {
        const hay =
          `${cmd.title} ${cmd.subtitle ?? ''} ${groupLabels[cmd.group]} ${cmd.group} ${cmd.keywords}`.toLowerCase()
        return terms.every((term) => hay.includes(term))
      })
      .slice(0, 24)
  }, [allCommands, groupLabels, query])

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
      aria-label={t('commandPalette.dialogAria')}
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
            placeholder={t('commandPalette.searchPlaceholder')}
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
              {t('commandPalette.empty')}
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
                      {groupLabels[cmd.group]}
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
          <span>{t('commandPalette.footerNavHint')}</span>
          <span>{t('commandPalette.footerShortcutHint')}</span>
        </div>
      </div>
    </div>
  )
}
