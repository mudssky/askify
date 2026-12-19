import type { WorkspaceSpecDoc, WorkspaceSpecReport, WorkspaceTaskNode } from './types'

export type SpecFilterTab = 'all' | 'issues' | 'zombie' | 'fragile' | 'hot'

export interface FlattenedTaskRow {
  node: WorkspaceTaskNode
  depth: number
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

  return nodes.map(visit).filter((n): n is WorkspaceTaskNode => n !== null)
}

/**
 * 将层级任务树展平为带深度标记的列表，便于虚拟化/表格渲染并保留父子缩进。
 */
export function flattenTaskTree(nodes: WorkspaceTaskNode[], depth = 0): FlattenedTaskRow[] {
  const rows: FlattenedTaskRow[] = []
  for (const node of nodes) {
    rows.push({ node, depth })
    if (node.children && node.children.length > 0) {
      rows.push(...flattenTaskTree(node.children, depth + 1))
    }
  }
  return rows
}

/**
 * 按体检分榜（全部 / 异常项 / 僵尸榜 / 易碎榜 / 热门榜）与搜索词筛选 Spec 列表。
 */
export function selectSpecDocs(
  report: WorkspaceSpecReport,
  tab: SpecFilterTab,
  query: string,
): WorkspaceSpecDoc[] {
  let base: WorkspaceSpecDoc[]
  switch (tab) {
    case 'issues':
      base = report.docs.filter((d) => (d.issues?.length ?? 0) > 0)
      break
    case 'zombie':
      base = report.zombie_specs ?? []
      break
    case 'fragile':
      base = report.fragile_specs ?? []
      break
    case 'hot':
      base = report.hot_specs ?? []
      break
    case 'all':
    default:
      base = report.docs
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
