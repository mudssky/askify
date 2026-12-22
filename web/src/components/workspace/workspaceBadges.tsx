import { ExternalLink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { WorkspaceSummary, WorkspaceTaskNode } from '../../lib/types'
import {
  getEffectiveTaskSource,
  getSourceDisplayLabel,
  isSafeExternalUrl,
  type KanbanColumnKey,
  TASK_STATUS_LABEL_MAP,
} from '../../lib/workspace'

export type ObserverSubTab = 'tasks' | 'roadmaps' | 'specs' | 'telemetry'
export type TaskScopeTab = 'active' | 'archived'
export type TaskLayoutMode = 'list' | 'kanban'

export interface DrawerContext {
  kind: 'task' | 'spec' | 'roadmap'
  workspaceId: string
  workspaceName?: string
  title?: string
  task?: WorkspaceTaskNode
  docPaths: string[]
  activePath: string
}

export type SpecIssueKey = 'oversized' | 'template_stub' | 'unverified' | 'stale_verified'

const SPEC_ISSUE_KEYS: ReadonlySet<string> = new Set<SpecIssueKey>([
  'oversized',
  'template_stub',
  'unverified',
  'stale_verified',
])

export function isSpecIssueKey(issue: string): issue is SpecIssueKey {
  return SPEC_ISSUE_KEYS.has(issue)
}

export function getTaskStatusLabel(status: string): string {
  return TASK_STATUS_LABEL_MAP[status.toLowerCase()] ?? TASK_STATUS_LABEL_MAP[status] ?? status
}

export const KANBAN_COLUMN_ACCENT: Record<KanbanColumnKey, string> = {
  todo: 'var(--askify-warning)',
  in_progress: 'var(--askify-accent)',
  blocked: 'var(--askify-negative)',
  completed: 'var(--askify-positive)',
}

export function statusBadgeColors(status: string): { bg: string; fg: string } {
  switch (status.toLowerCase()) {
    case 'in_progress':
    case 'doing':
      return { bg: 'var(--askify-accent-soft)', fg: 'var(--askify-accent)' }
    case 'blocked':
      return { bg: 'var(--askify-negative-bg)', fg: 'var(--askify-negative)' }
    case 'completed':
    case 'done':
      return { bg: 'var(--askify-positive-bg)', fg: 'var(--askify-positive)' }
    case 'planning':
    case 'todo':
    case 'review':
      return { bg: 'var(--askify-warning-bg)', fg: 'var(--askify-warning)' }
    default:
      return { bg: 'var(--askify-raised)', fg: 'var(--askify-muted)' }
  }
}

export function frameworkBadgeLabel(kind: WorkspaceSummary['kind']): string {
  return getSourceDisplayLabel(kind)
}

export function sourceBadgeStyle(sourceKind?: string): { bg: string; fg: string } {
  switch ((sourceKind ?? '').trim().toLowerCase()) {
    case 'gitlab':
      return { bg: 'var(--askify-warning-bg)', fg: 'var(--askify-warning)' }
    case 'gitea':
      return { bg: 'var(--askify-positive-bg)', fg: 'var(--askify-positive)' }
    case 'github':
      return { bg: 'var(--askify-accent-soft)', fg: 'var(--askify-accent)' }
    default:
      return { bg: 'var(--askify-raised)', fg: 'var(--askify-muted)' }
  }
}

export function shortDocLabel(docPath: string, taskRelDir?: string): string {
  if (taskRelDir && docPath.startsWith(`${taskRelDir}/`)) {
    return docPath.slice(taskRelDir.length + 1)
  }
  return docPath.split('/').pop() ?? docPath
}

export function TaskSourceBadge({ node }: { node: WorkspaceTaskNode }) {
  const src = getEffectiveTaskSource(node)
  const st = sourceBadgeStyle(src)
  return (
    <span
      className="font-mono-tabular shrink-0 rounded px-1.5 py-0.5 text-[0.72rem] font-medium"
      style={{ background: st.bg, color: st.fg }}
    >
      {getSourceDisplayLabel(src)}
    </span>
  )
}

export function TaskExternalLinkButton({
  url,
  compact = true,
}: {
  url?: string
  compact?: boolean
}) {
  const { t } = useTranslation()
  if (!isSafeExternalUrl(url)) {
    return null
  }
  return (
    <a
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      onClick={(e) => e.stopPropagation()}
      title={t('workspaceView.card.openExternalTitle')}
      className={`inline-flex shrink-0 items-center gap-1 rounded border transition-colors hover:opacity-85 ${
        compact ? 'px-1.5 py-0.5 text-[0.75rem]' : 'h-7 px-2.5 text-xs'
      }`}
      style={{
        borderColor: 'var(--askify-control)',
        background: 'var(--askify-surface)',
        color: 'var(--askify-accent)',
      }}
    >
      <ExternalLink className={compact ? 'h-2.5 w-2.5' : 'h-3.5 w-3.5'} />
      <span>{t('workspaceView.card.externalLink')}</span>
    </a>
  )
}
