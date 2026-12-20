import { describe, expect, it } from 'vitest'
import {
  filterTaskTree,
  flattenTaskTree,
  formatBytesCompact,
  groupTasksIntoKanbanColumns,
  selectSpecDocs,
  shouldRefreshWorkspace,
} from './workspace'
import type { WorkspaceSpecReport, WorkspaceTaskNode } from './types'

describe('workspace observer helpers', () => {
  it('filters task tree while preserving parent nodes for matched children', () => {
    const tree: WorkspaceTaskNode[] = [
      {
        dir_name: '12-19-parent',
        id: 'parent',
        name: 'parent',
        title: '父任务',
        status: 'in_progress',
        priority: 'P1',
        children: [
          {
            dir_name: '12-19-child-a',
            id: 'child-a',
            name: 'child-a',
            title: '实现 Spec 体检',
            status: 'planning',
            priority: 'P2',
          },
          {
            dir_name: '12-19-child-b',
            id: 'child-b',
            name: 'child-b',
            title: '无关子任务',
            status: 'completed',
            priority: 'P3',
          },
        ],
      },
      {
        dir_name: '12-10-other',
        id: 'other',
        name: 'other',
        title: '另一个任务',
        status: 'completed',
      },
    ]

    const filtered = filterTaskTree(tree, 'all', 'spec')
    expect(filtered).toHaveLength(1)
    expect(filtered[0].id).toBe('parent')
    expect(filtered[0].children?.map((c) => c.id)).toEqual(['child-a'])

    const rows = flattenTaskTree(filtered)
    expect(rows.map((r) => [r.node.id, r.depth])).toEqual([
      ['parent', 0],
      ['child-a', 1],
    ])
  })

  it('groups tasks into 4 kanban columns with keyword filtering', () => {
    const tasks: WorkspaceTaskNode[] = [
      { dir_name: 't1', id: 't1', name: 't1', title: '规划数据库', status: 'planning' },
      { dir_name: 't2', id: 't2', name: 't2', title: '实现看板 UI', status: 'in_progress' },
      { dir_name: 't3', id: 't3', name: 't3', title: '等待审核', status: 'review' },
      { dir_name: 't4', id: 't4', name: 't4', title: '发布完成', status: 'done' },
    ]

    const cols = groupTasksIntoKanbanColumns(tasks)
    expect(cols.map((c) => [c.key, c.items.length])).toEqual([
      ['todo', 1],
      ['in_progress', 1],
      ['blocked', 1],
      ['completed', 1],
    ])

    const filteredCols = groupTasksIntoKanbanColumns(tasks, '看板')
    expect(filteredCols.find((c) => c.key === 'in_progress')?.items.map((t) => t.id)).toEqual([
      't2',
    ])
    expect(filteredCols.find((c) => c.key === 'todo')?.items).toHaveLength(0)
  })

  it('selects spec docs by health tab including legacy trellis format', () => {
    const report: WorkspaceSpecReport = {
      has_telemetry: true,
      summary: {
        total: 4,
        active: 4,
        deprecated: 0,
        superseded: 0,
        archived: 0,
        legacy_count: 1,
        total_bytes: 27600,
        total_lines: 650,
        oversized_count: 1,
        stub_count: 1,
        unverified_count: 1,
        stale_count: 0,
        zombie_count: 1,
        fragile_count: 1,
      },
      docs: [
        {
          rel_path: 'backend/api.md',
          title: '后端 API',
          status: 'active',
          has_frontmatter: true,
          size_bytes: 2048,
          line_count: 80,
          hit_count: 5,
          stale_hits: 2,
        },
        {
          rel_path: 'backend/legacy.md',
          title: '历史巨无霸',
          status: 'active',
          has_frontmatter: true,
          size_bytes: 22000,
          line_count: 450,
          oversized: true,
          issues: ['oversized', 'unverified'],
        },
        {
          rel_path: 'frontend/draft.md',
          title: '前端草稿',
          status: 'active',
          has_frontmatter: true,
          size_bytes: 1552,
          line_count: 70,
          template_stub: true,
          issues: ['template_stub'],
        },
        {
          rel_path: 'infra/old-trellis.md',
          title: '老 Trellis 规范',
          status: 'active',
          has_frontmatter: false,
          legacy_format: true,
          size_bytes: 2000,
          line_count: 50,
        },
      ],
      zombie_specs: [
        {
          rel_path: 'backend/legacy.md',
          title: '历史巨无霸',
          status: 'active',
          size_bytes: 22000,
          line_count: 450,
          oversized: true,
          issues: ['oversized', 'unverified'],
        },
      ],
      fragile_specs: [
        {
          rel_path: 'backend/api.md',
          title: '后端 API',
          status: 'active',
          size_bytes: 2048,
          line_count: 80,
          hit_count: 5,
          stale_hits: 2,
        },
      ],
      hot_specs: [
        {
          rel_path: 'backend/api.md',
          title: '后端 API',
          status: 'active',
          size_bytes: 2048,
          line_count: 80,
          hit_count: 5,
          stale_hits: 2,
        },
      ],
    }

    expect(selectSpecDocs(report, 'issues', '').map((d) => d.rel_path)).toEqual([
      'backend/legacy.md',
      'frontend/draft.md',
    ])
    expect(selectSpecDocs(report, 'legacy', '').map((d) => d.rel_path)).toEqual([
      'infra/old-trellis.md',
    ])
    expect(selectSpecDocs(report, 'zombie', 'legacy')).toHaveLength(1)
    expect(selectSpecDocs(report, 'fragile', 'api')).toHaveLength(1)
    expect(formatBytesCompact(1536)).toBe('1.5 KB')
    expect(formatBytesCompact(2 * 1024 * 1024)).toBe('2.00 MB')
  })

  it('decides whether workspace SSE updates affect the active workspace', () => {
    expect(shouldRefreshWorkspace('', ['ws-a'])).toBe(false)
    expect(shouldRefreshWorkspace('ws-a', undefined)).toBe(true)
    expect(shouldRefreshWorkspace('ws-a', [])).toBe(true)
    expect(shouldRefreshWorkspace('ws-a', ['ws-b', 'ws-c'])).toBe(false)
    expect(shouldRefreshWorkspace('ws-a', ['ws-b', 'ws-a'])).toBe(true)
  })
})
