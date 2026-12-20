import type { WorkspaceSpecDoc, WorkspaceSpecReport, WorkspaceTaskNode } from './types'

export type SpecFilterTab = 'all' | 'issues' | 'legacy' | 'zombie' | 'fragile' | 'hot'

export type KanbanColumnKey = 'todo' | 'in_progress' | 'blocked' | 'completed'

export interface FlattenedTaskRow {
  node: WorkspaceTaskNode
  depth: number
}

export interface KanbanColumn {
  key: KanbanColumnKey
  label: string
  items: WorkspaceTaskNode[]
}

/**
 * 格式化字节大小为紧凑易读字符串（KB / MB）。
 */
export function formatBytesCompact(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return '0 B'
  }
  if (bytes < 1024) {
    return `${Math.round(bytes)} B`
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`
  }
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

/**
 * 按状态与关键词递归筛选任务树：若子任务命中，自动保留父节点以维持层级上下文。
 */
export function filterTaskTree(
  nodes: WorkspaceTaskNode[],
  statusFilter: string,
  query: string,
): WorkspaceTaskNode[] {
  const normalizedStatus = statusFilter.trim().toLowerCase()
  const q = query.trim().toLowerCase()

  const visit = (node: WorkspaceTaskNode): WorkspaceTaskNode | null => {
    const filteredChildren = (node.children ?? [])
      .map(visit)
      .filter((n): n is WorkspaceTaskNode => n !== null)

    const statusOk =
      !normalizedStatus ||
      normalizedStatus === 'all' ||
      node.status.toLowerCase() === normalizedStatus

    const haystack = [
      node.id,
      node.dir_name,
      node.rel_dir ?? '',
      node.title,
      node.description ?? '',
      node.scope ?? '',
      node.priority ?? '',
      node.assignee ?? '',
      ...(node.repos ?? []),
    ]
      .join(' ')
      .toLowerCase()

    const queryOk = !q || haystack.includes(q)
    const selfMatched = statusOk && queryOk

    if (!selfMatched && filteredChildren.length === 0) {
      return null
    }

    return {
      ...node,
      children: filteredChildren,
    }
  }

  return (nodes ?? []).map(visit).filter((n): n is WorkspaceTaskNode => n !== null)
}

/**
 * 将层级任务树展平为带深度标记的列表，便于渲染并保留父子缩进。
 */
export function flattenTaskTree(nodes: WorkspaceTaskNode[], depth = 0): FlattenedTaskRow[] {
  const rows: FlattenedTaskRow[] = []
  for (const node of nodes ?? []) {
    rows.push({ node, depth })
    if (node.children && node.children.length > 0) {
      rows.push(...flattenTaskTree(node.children, depth + 1))
    }
  }
  return rows
}

/**
 * 将任务状态归一到 4 个标准看板列（兼容 FernFlow 与 Trellis 状态命名）。
 */
export function mapStatusToKanbanColumn(status: string): KanbanColumnKey {
  switch (status.trim().toLowerCase()) {
    case 'in_progress':
    case 'doing':
      return 'in_progress'
    case 'blocked':
    case 'review':
      return 'blocked'
    case 'completed':
    case 'done':
    case 'cancelled':
      return 'completed'
    case 'planning':
    case 'todo':
    default:
      return 'todo'
  }
}

/**
 * 将任务列表分组为 4 列看板（待办 / 进行中 / 阻塞与待审 / 已完成），支持关键词筛选。
 */
export function groupTasksIntoKanbanColumns(
  tasks: WorkspaceTaskNode[],
  query = '',
): KanbanColumn[] {
  const q = query.trim().toLowerCase()
  const cols: Record<KanbanColumnKey, WorkspaceTaskNode[]> = {
    todo: [],
    in_progress: [],
    blocked: [],
    completed: [],
  }

  for (const task of tasks ?? []) {
    if (q) {
      const haystack = [
        task.id,
        task.dir_name,
        task.rel_dir ?? '',
        task.title,
        task.description ?? '',
        task.scope ?? '',
        task.priority ?? '',
        task.assignee ?? '',
        ...(task.repos ?? []),
      ]
        .join(' ')
        .toLowerCase()
      if (!haystack.includes(q)) {
        continue
      }
    }
    cols[mapStatusToKanbanColumn(task.status)].push(task)
  }

  return [
    { key: 'todo', label: '待办 / 规划中', items: cols.todo },
    { key: 'in_progress', label: '进行中', items: cols.in_progress },
    { key: 'blocked', label: '阻塞 / 待审', items: cols.blocked },
    { key: 'completed', label: '已完成', items: cols.completed },
  ]
}

/**
 * 按体检分榜（全部 / 待清洗 / 老格式 / 僵尸榜 / 易碎榜 / 热门榜）与搜索词筛选 Spec 列表。
 */
export function selectSpecDocs(
  report: WorkspaceSpecReport,
  tab: SpecFilterTab,
  query: string,
): WorkspaceSpecDoc[] {
  const allDocs = report?.docs ?? []
  let base: WorkspaceSpecDoc[]
  switch (tab) {
    case 'issues':
      base = allDocs.filter((d) => (d.issues?.length ?? 0) > 0)
      break
    case 'legacy':
      base = allDocs.filter((d) => Boolean(d.legacy_format))
      break
    case 'zombie':
      base = report?.zombie_specs ?? []
      break
    case 'fragile':
      base = report?.fragile_specs ?? []
      break
    case 'hot':
      base = report?.hot_specs ?? []
      break
    case 'all':
    default:
      base = allDocs
      break
  }

  const q = query.trim().toLowerCase()
  if (!q) {
    return base
  }
  return base.filter((doc) => {
    const haystack = [
      doc.rel_path,
      doc.title,
      doc.status,
      doc.scope ?? '',
      ...(doc.repos ?? []),
      ...(doc.issues ?? []),
    ]
      .join(' ')
      .toLowerCase()
    return haystack.includes(q)
  })
}

/**
 * 判断一次 workspace.updated 增量通知是否影响当前正在查看的工作区：
 * - changedIds 为空/未指定时视为通配刷新（如重连补齐或后台批量同步）；
 * - 否则仅在包含 selectedWsId 时触发当前视图静默刷新。
 */
export function shouldRefreshWorkspace(
  selectedWsId: string,
  changedIds?: readonly string[],
): boolean {
  const id = selectedWsId.trim()
  if (!id) {
    return false
  }
  if (!changedIds || changedIds.length === 0) {
    return true
  }
  return changedIds.includes(id)
}
