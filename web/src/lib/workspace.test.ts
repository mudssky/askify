import { describe, expect, it } from 'vitest'
import { getAppLocale, setAppLocale } from '../i18n'
import type {
  WorkspaceRoadmap,
  WorkspaceSpecReport,
  WorkspaceSummary,
  WorkspaceTaskNode,
} from './types'
import {
  ALL_WORKSPACES_ID,
  BUILTIN_WORKSPACES_ID,
  buildActiveFilterChips,
  buildWorkspaceRelativePath,
  collectTaskFilterFacets,
  countRoadmapMilestones,
  DEFAULT_TASK_FILTER,
  EXTERNAL_WORKSPACES_ID,
  extractTaskRepos,
  filterRoadmaps,
  filterTasksMulti,
  filterTaskTreeMulti,
  flattenTaskTree,
  formatBytesCompact,
  getSpecUniqueKey,
  getTaskUniqueKey,
  groupTasksIntoKanbanColumns,
  groupTasksIntoLabelColumns,
  isAllWorkspaces,
  isBuiltinWorkspace,
  isExternalWorkspace,
  isMilestoneCompleted,
  isRoadmapCompleted,
  isSafeExternalUrl,
  isSyncProgressRunning,
  LOCAL_WORKSPACES_ID,
  normalizePersistedWorkspaceFilters,
  parseCustomLabelList,
  partitionWorkspaces,
  resolveDefaultWorkspaceId,
  resolveEffectivePartition,
  resolvePartitionWorkspaceId,
  resolveTimeRangeBounds,
  resolveVisiblePartitions,
  selectSpecDocs,
  shouldRefreshWorkspace,
  sortRoadmapsActiveFirst,
  UNASSIGNED_FILTER_VALUE,
  upsertSyncProgressEvent,
} from './workspace'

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

    const filtered = filterTaskTreeMulti(tree, { ...DEFAULT_TASK_FILTER, query: 'spec' })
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
    expect(shouldRefreshWorkspace(ALL_WORKSPACES_ID, ['ws-b'])).toBe(true)
    expect(shouldRefreshWorkspace('ws-a', undefined)).toBe(true)
    expect(shouldRefreshWorkspace('ws-a', [])).toBe(true)
    expect(shouldRefreshWorkspace('ws-a', ['ws-b', 'ws-c'])).toBe(false)
    expect(shouldRefreshWorkspace('ws-a', ['ws-b', 'ws-a'])).toBe(true)
  })

  it('defaults to global all-workspaces view when multiple workspaces exist', () => {
    const mkWs = (id: string, name: string): WorkspaceSummary => ({
      id,
      name,
      kind: 'fernflow',
      data_dir_name: '.fernflow',
      has_tasks: true,
      has_specs: false,
      has_telemetry: false,
      active_tasks: 1,
      archived_tasks: 0,
      spec_count: 0,
      event_count: 0,
    })

    const wsA = mkWs('ws-a', 'repo-a')
    const wsB = mkWs('ws-b', 'repo-b')

    expect(resolveDefaultWorkspaceId([])).toBe('')
    expect(resolveDefaultWorkspaceId([wsA])).toBe('ws-a')
    expect(resolveDefaultWorkspaceId([wsA, wsB])).toBe(ALL_WORKSPACES_ID)
    expect(resolveDefaultWorkspaceId([wsA, wsB], 'ws-b')).toBe('ws-b')
    expect(resolveDefaultWorkspaceId([wsA, wsB], 'stale-id')).toBe(ALL_WORKSPACES_ID)
    expect(resolveDefaultWorkspaceId([wsA], ALL_WORKSPACES_ID)).toBe('ws-a')
    expect(isAllWorkspaces(ALL_WORKSPACES_ID)).toBe(true)
    expect(isAllWorkspaces('ws-a')).toBe(false)
  })

  it('matches workspace name in global search and builds collision-free keys', () => {
    const tasks: WorkspaceTaskNode[] = [
      {
        workspace_id: 'ws-a',
        workspace_name: 'dev-workspace',
        dir_name: '12-20-init',
        id: '12-20-init',
        name: '12-20-init',
        title: '初始化任务',
        status: 'in_progress',
      },
      {
        workspace_id: 'ws-b',
        workspace_name: 'sitehub',
        dir_name: '12-20-init',
        id: '12-20-init',
        name: '12-20-init',
        title: '初始化任务',
        status: 'in_progress',
      },
    ]

    expect(getTaskUniqueKey(tasks[0])).not.toBe(getTaskUniqueKey(tasks[1]))
    expect(getSpecUniqueKey({ workspace_id: 'ws-a', rel_path: 'api.md' })).not.toBe(
      getSpecUniqueKey({ workspace_id: 'ws-b', rel_path: 'api.md' }),
    )

    const cols = groupTasksIntoKanbanColumns(tasks, 'sitehub')
    expect(cols.find((c) => c.key === 'in_progress')?.items.map((t) => t.workspace_id)).toEqual([
      'ws-b',
    ])
  })

  it('resolves time range presets and custom date boundaries deterministically', () => {
    const now = new Date(2026, 11, 20, 15, 30, 0) // 2026-12-20 local
    expect(resolveTimeRangeBounds('all', '', '', now)).toEqual({ sinceDate: '', untilDate: '' })
    expect(resolveTimeRangeBounds('today', '', '', now)).toEqual({
      sinceDate: '2026-12-20',
      untilDate: '2026-12-20',
    })
    expect(resolveTimeRangeBounds('7d', '', '', now)).toEqual({
      sinceDate: '2026-12-14',
      untilDate: '2026-12-20',
    })
    expect(resolveTimeRangeBounds('30d', '', '', now)).toEqual({
      sinceDate: '2026-11-21',
      untilDate: '2026-12-20',
    })
    expect(resolveTimeRangeBounds('month', '', '', now)).toEqual({
      sinceDate: '2026-12-01',
      untilDate: '2026-12-20',
    })
    expect(resolveTimeRangeBounds('90d', '', '', now)).toEqual({
      sinceDate: '2026-09-22',
      untilDate: '2026-12-20',
    })
    expect(resolveTimeRangeBounds('1y', '', '', now)).toEqual({
      sinceDate: '2025-12-21',
      untilDate: '2026-12-20',
    })
    // Reversed custom dates are automatically normalized
    expect(resolveTimeRangeBounds('custom', '2026-12-20', '2026-12-10', now)).toEqual({
      sinceDate: '2026-12-10',
      untilDate: '2026-12-20',
    })
  })

  it('filters multi-source tasks across dimensions, sorts, groups by custom labels, and builds chips', () => {
    const now = new Date(2026, 11, 20, 12, 0, 0)
    const tasks: WorkspaceTaskNode[] = [
      {
        workspace_id: 'ws-local',
        workspace_name: 'repo-a',
        source_kind: 'fernflow',
        dir_name: '12-10-api',
        id: '12-10-api',
        name: '12-10-api',
        title: 'API 重构',
        status: 'in_progress',
        priority: 'P2',
        assignee: 'alice',
        labels: ['backend', 'api'],
        created_at: '2026-12-10',
        updated_at: '2026-12-15T10:00:00Z',
      },
      {
        workspace_id: 'src-gl',
        workspace_name: 'Example GitLab',
        source_kind: 'gitlab',
        external_id: 'team/app#42',
        external_url: 'https://gitlab.example.com/team/app/-/issues/42',
        dir_name: 'issue-42',
        id: '42',
        name: 'issue-42',
        title: '修复弹窗白屏',
        status: 'blocked',
        priority: 'P0',
        assignee: 'bob',
        labels: ['type::bug', 'frontend'],
        created_at: '2026-12-19T08:00:00Z',
        updated_at: '2026-12-20T09:00:00Z',
      },
      {
        workspace_id: 'src-gl',
        workspace_name: 'Example GitLab',
        source_kind: 'gitlab',
        external_id: 'team/app#43',
        external_url: 'javascript:alert(1)',
        dir_name: 'issue-43',
        id: '43',
        name: 'issue-43',
        title: '运维巡检脚本',
        status: 'planning',
        priority: '',
        assignee: '',
        labels: ['ops'],
        created_at: '2026-12-18T08:00:00Z',
        updated_at: '2026-12-18T08:00:00Z',
      },
    ]

    // Facets auto-aggregation (including repos derived from external_id, repos field, and local workspace fallback)
    const facets = collectTaskFilterFacets(tasks)
    expect(facets.sources.map((s) => s.value)).toEqual(['gitlab', 'fernflow'])
    expect(facets.repos.map((r) => [r.value, r.count])).toEqual([
      ['team/app', 2],
      ['repo-a', 1],
    ])
    expect(facets.assignees.map((a) => a.value)).toContain(UNASSIGNED_FILTER_VALUE)
    expect(
      extractTaskRepos({ external_id: 'team/app#42', repos: ['TEAM/APP', 'team/web'] }),
    ).toEqual(['TEAM/APP', 'team/web'])
    expect(
      extractTaskRepos({
        source_kind: 'fernflow',
        workspace_name: 'apps/demo',
      }),
    ).toEqual(['apps/demo'])
    expect(
      extractTaskRepos({
        source_kind: 'gitlab',
        workspace_name: 'GitLab Rule',
      }),
    ).toEqual([])

    // Multi-repo filter matches external_id prefix case-insensitively
    const byRepo = filterTasksMulti(tasks, { ...DEFAULT_TASK_FILTER, repos: ['TEAM/APP'] }, now)
    expect(byRepo.map((t) => t.id)).toEqual(['42', '43'])
    const prevLocale = getAppLocale()
    try {
      setAppLocale('zh-CN', { persist: false })
      const repoChips = buildActiveFilterChips({ ...DEFAULT_TASK_FILTER, repos: ['team/app'] })
      expect(repoChips).toEqual([
        { key: 'repo:team/app', dimension: 'repo', value: 'team/app', text: '仓库: team/app' },
      ])
      setAppLocale('en', { persist: false })
      const repoChipsEn = buildActiveFilterChips({ ...DEFAULT_TASK_FILTER, repos: ['team/app'] })
      expect(repoChipsEn).toEqual([
        { key: 'repo:team/app', dimension: 'repo', value: 'team/app', text: 'Repo: team/app' },
      ])
    } finally {
      setAppLocale(prevLocale, { persist: false })
    }

    // Multi-dimensional AND/OR filter + time window + priority sort
    const filter = {
      ...DEFAULT_TASK_FILTER,
      sources: ['fernflow', 'gitlab'],
      priorities: ['P0', 'P2'],
      timeField: 'updated_at' as const,
      timePreset: '7d' as const,
      sort: 'priority' as const,
    }
    const matched = filterTasksMulti(tasks, filter, now)
    expect(matched.map((t) => t.id)).toEqual(['42', '12-10-api'])

    // Unassigned filter
    const unassigned = filterTasksMulti(
      tasks,
      { ...DEFAULT_TASK_FILTER, assignees: [UNASSIGNED_FILTER_VALUE] },
      now,
    )
    expect(unassigned.map((t) => t.id)).toEqual(['43'])

    // Custom label column grouping (with scoped label suffix match + fallback to Other)
    const prevLocaleCols = getAppLocale()
    try {
      setAppLocale('zh-CN', { persist: false })
      const labelColsZh = groupTasksIntoLabelColumns(tasks, parseCustomLabelList('bug, ops, BUG'))
      expect(labelColsZh.map((c) => [c.label, c.items.map((i) => i.id)])).toEqual([
        ['bug', ['42']],
        ['ops', ['43']],
        ['其他', ['12-10-api']],
      ])
      setAppLocale('en', { persist: false })
      const labelColsEn = groupTasksIntoLabelColumns(tasks, parseCustomLabelList('bug, ops, BUG'))
      expect(labelColsEn.map((c) => [c.label, c.items.map((i) => i.id)])).toEqual([
        ['bug', ['42']],
        ['ops', ['43']],
        ['Other', ['12-10-api']],
      ])
    } finally {
      setAppLocale(prevLocaleCols, { persist: false })
    }

    // Active chips generation & external URL safety check
    const chips = buildActiveFilterChips(filter)
    expect(chips.some((c) => c.dimension === 'time')).toBe(true)
    expect(chips.filter((c) => c.dimension === 'source')).toHaveLength(2)
    expect(isSafeExternalUrl(tasks[1].external_url)).toBe(true)
    expect(isSafeExternalUrl(tasks[2].external_url)).toBe(false)
  })

  it('normalizes persisted workspace filters per partition and resets invalid payloads', () => {
    // 1. Partitioned format preserves local & external independently
    const partitioned = normalizePersistedWorkspaceFilters({
      activePartition: 'external',
      subTab: 'specs',
      specTab: 'issues',
      specQuery: 'auth',
      partitions: {
        local: {
          selectedWorkspaceId: 'repo-a',
          taskScope: 'active',
          taskLayout: 'list',
          archiveMonth: 'all',
          taskFilter: { ...DEFAULT_TASK_FILTER, query: 'spec' },
        },
        external: {
          selectedWorkspaceId: EXTERNAL_WORKSPACES_ID,
          taskScope: 'archived',
          taskLayout: 'kanban',
          archiveMonth: '2026-12',
          taskFilter: { ...DEFAULT_TASK_FILTER, assignees: ['alice'], timePreset: '7d' },
        },
      },
    })
    expect(partitioned.activePartition).toBe('external')
    expect(partitioned.partitions.local.selectedWorkspaceId).toBe('repo-a')
    expect(partitioned.partitions.local.taskFilter.query).toBe('spec')
    expect(partitioned.partitions.external.selectedWorkspaceId).toBe(EXTERNAL_WORKSPACES_ID)
    expect(partitioned.partitions.external.taskFilter.assignees).toEqual(['alice'])
    expect(partitioned.partitions.external.archiveMonth).toBe('2026-12')

    const fallback = normalizePersistedWorkspaceFilters({
      activePartition: 'bad',
      subTab: 'invalid',
      partitions: {
        local: { taskFilter: { timeField: 'bad', timePreset: 'bad', sort: 'bad' } },
      },
    })
    expect(fallback.activePartition).toBe('builtin')
    expect(fallback.subTab).toBe('tasks')
    expect(fallback.partitions.local.taskFilter.timeField).toBe('updated_at')
    expect(fallback.partitions.local.taskFilter.timePreset).toBe('all')
    expect(fallback.partitions.local.taskFilter.sort).toBe('default')
  })

  it('shows only builtin partition when unconfigured and enables local/external on demand', () => {
    const empty: WorkspaceSummary[] = []
    expect(resolveVisiblePartitions(empty)).toEqual(['builtin'])
    expect(resolveEffectivePartition('local', empty)).toBe('builtin')
    expect(resolveEffectivePartition('external', empty)).toBe('builtin')

    const localOnly: WorkspaceSummary[] = [
      {
        id: 'repo-1',
        name: 'repo-1',
        kind: 'fernflow',
        data_dir_name: '.fernflow',
        source_mode: 'local',
        active_tasks: 2,
        archived_tasks: 0,
        spec_count: 1,
        event_count: 0,
        has_tasks: true,
        has_specs: true,
        has_telemetry: false,
      },
    ]
    expect(resolveVisiblePartitions(localOnly)).toEqual(['builtin', 'local'])
    expect(resolveEffectivePartition('local', localOnly)).toBe('local')
    expect(resolveEffectivePartition('external', localOnly)).toBe('builtin')

    const withExternal: WorkspaceSummary[] = [
      ...localOnly,
      {
        id: 'src-gl-1',
        name: 'GitLab',
        kind: 'gitlab',
        data_dir_name: 'gitlab',
        source_mode: 'external',
        active_tasks: 4,
        archived_tasks: 0,
        spec_count: 0,
        event_count: 0,
        has_tasks: true,
        has_specs: false,
        has_telemetry: false,
      },
    ]
    expect(resolveVisiblePartitions(withExternal)).toEqual(['builtin', 'local', 'external'])
    expect(resolveEffectivePartition('external', withExternal)).toBe('external')
  })

  it('partitions local workspaces and external issue sources cleanly', () => {
    const list: WorkspaceSummary[] = [
      {
        id: 'repo-1',
        name: 'repo-1',
        kind: 'fernflow',
        data_dir_name: '.fernflow',
        source_mode: 'local',
        active_tasks: 2,
        archived_tasks: 5,
        spec_count: 3,
        event_count: 10,
        has_tasks: true,
        has_specs: true,
        has_telemetry: true,
      },
      {
        id: 'repo-2',
        name: 'repo-2',
        kind: 'trellis',
        data_dir_name: '.trellis',
        source_mode: 'remote',
        active_tasks: 1,
        archived_tasks: 0,
        spec_count: 1,
        event_count: 0,
        has_tasks: true,
        has_specs: true,
        has_telemetry: false,
      },
      {
        id: 'src-gl-1',
        name: 'GitLab Assigned',
        kind: 'gitlab',
        data_dir_name: 'gitlab',
        source_mode: 'external',
        active_tasks: 10,
        archived_tasks: 20,
        spec_count: 0,
        event_count: 0,
        has_tasks: true,
        has_specs: false,
        has_telemetry: false,
      },
      {
        id: 'src-gl-2',
        name: 'GitLab Project',
        kind: 'gitlab',
        data_dir_name: 'gitlab',
        source_mode: 'remote', // legacy edge-pushed external workspace
        active_tasks: 30,
        archived_tasks: 50,
        spec_count: 0,
        event_count: 0,
        has_tasks: true,
        has_specs: false,
        has_telemetry: false,
      },
    ]

    expect(isExternalWorkspace(list[0])).toBe(false)
    expect(isExternalWorkspace(list[2])).toBe(true)
    expect(isExternalWorkspace(list[3])).toBe(true)

    const { local, external } = partitionWorkspaces(list)
    expect(local.map((w) => w.id)).toEqual(['repo-1', 'repo-2'])
    expect(external.map((w) => w.id)).toEqual(['src-gl-1', 'src-gl-2'])

    // Multiple items default to partition aggregate ID
    expect(resolvePartitionWorkspaceId('local', list)).toBe(LOCAL_WORKSPACES_ID)
    expect(resolvePartitionWorkspaceId('external', list)).toBe(EXTERNAL_WORKSPACES_ID)
    // Valid specific item stays selected; cross-partition ID falls back cleanly
    expect(resolvePartitionWorkspaceId('local', list, 'repo-2')).toBe('repo-2')
    expect(resolvePartitionWorkspaceId('local', list, 'src-gl-1')).toBe(LOCAL_WORKSPACES_ID)
    expect(resolvePartitionWorkspaceId('external', list, 'src-gl-2')).toBe('src-gl-2')
    // Single item selects directly without virtual aggregate
    expect(resolvePartitionWorkspaceId('external', [list[0], list[2]])).toBe('src-gl-1')
    // SSE refresh check covers __builtin__, __local__ and __external__
    expect(shouldRefreshWorkspace(BUILTIN_WORKSPACES_ID, ['native-1'])).toBe(true)
    expect(shouldRefreshWorkspace(LOCAL_WORKSPACES_ID, ['repo-1'])).toBe(true)
    expect(shouldRefreshWorkspace(EXTERNAL_WORKSPACES_ID, ['src-gl-1'])).toBe(true)

    const withBuiltin: WorkspaceSummary[] = [
      ...list,
      {
        id: 'native-1',
        name: '内置项目 A',
        kind: 'builtin',
        data_dir_name: 'builtin',
        source_mode: 'builtin',
        active_tasks: 2,
        archived_tasks: 0,
        spec_count: 0,
        event_count: 0,
        has_tasks: true,
        has_specs: false,
        has_telemetry: false,
      },
      {
        id: 'native-2',
        name: '内置项目 B',
        kind: 'builtin',
        data_dir_name: 'builtin',
        source_mode: 'builtin',
        active_tasks: 1,
        archived_tasks: 1,
        spec_count: 0,
        event_count: 0,
        has_tasks: true,
        has_specs: false,
        has_telemetry: false,
      },
    ]
    expect(isBuiltinWorkspace(withBuiltin[4])).toBe(true)
    expect(isBuiltinWorkspace(withBuiltin[0])).toBe(false)
    const threeWay = partitionWorkspaces(withBuiltin)
    expect(threeWay.builtin.map((w) => w.id)).toEqual(['native-1', 'native-2'])
    expect(threeWay.local.map((w) => w.id)).toEqual(['repo-1', 'repo-2'])
    expect(threeWay.external.map((w) => w.id)).toEqual(['src-gl-1', 'src-gl-2'])
    expect(resolvePartitionWorkspaceId('builtin', withBuiltin)).toBe(BUILTIN_WORKSPACES_ID)
    expect(resolvePartitionWorkspaceId('builtin', withBuiltin, 'native-2')).toBe('native-2')
  })

  it('merges SSE sync progress items and replaces edge wakeup placeholder', () => {
    let list = upsertSyncProgressEvent([], {
      source_id: '__edge_wakeup__',
      phase: 'queued',
      message: '已唤醒边缘节点',
    })
    expect(list).toHaveLength(1)
    expect(isSyncProgressRunning(list[0])).toBe(true)

    list = upsertSyncProgressEvent(list, {
      source_id: 'workorders',
      source_name: 'AI Workorders',
      phase: 'comments',
      current: 10,
      total: 28,
    })
    expect(list).toHaveLength(1)
    expect(list[0].source_id).toBe('workorders')

    list = upsertSyncProgressEvent(list, {
      source_id: 'workorders',
      source_name: 'AI Workorders',
      phase: 'done',
      current: 28,
      total: 28,
    })
    expect(list).toHaveLength(1)
    expect(isSyncProgressRunning(list[0])).toBe(false)
  })

  it('filters tasks by milestones, collects milestone facets, and persists roadmap view prefs', () => {
    const tasks: WorkspaceTaskNode[] = [
      {
        dir_name: '12-21-roadmap',
        id: 'roadmap',
        name: 'roadmap',
        title: '路线图视图适配',
        status: 'in_progress',
        milestone: 'v0-3-review-and-roadmap',
      },
      {
        dir_name: '12-21-oss',
        id: 'oss',
        name: 'oss',
        title: '开源发布验证',
        status: 'planning',
        milestone: 'v0-4-ecosystem-and-launch',
      },
      {
        dir_name: '12-21-other',
        id: 'other',
        name: 'other',
        title: '无里程碑任务',
        status: 'todo',
      },
    ]

    const facets = collectTaskFilterFacets(tasks)
    expect(facets.milestones.map((m) => [m.value, m.count])).toEqual([
      ['v0-3-review-and-roadmap', 1],
      ['v0-4-ecosystem-and-launch', 1],
    ])

    const filter = {
      ...DEFAULT_TASK_FILTER,
      milestones: ['v0-3-review-and-roadmap'],
    }
    const matched = filterTasksMulti(tasks, filter)
    expect(matched.map((t) => t.id)).toEqual(['roadmap'])

    const prevLocale = getAppLocale()
    try {
      setAppLocale('zh-CN', { persist: false })
      const chips = buildActiveFilterChips(filter)
      expect(
        chips.some(
          (c) => c.dimension === 'milestone' && c.text === '里程碑: v0-3-review-and-roadmap',
        ),
      ).toBe(true)

      setAppLocale('en', { persist: false })
      const chipsEn = buildActiveFilterChips(filter)
      expect(
        chipsEn.some(
          (c) => c.dimension === 'milestone' && c.text === 'Milestone: v0-3-review-and-roadmap',
        ),
      ).toBe(true)
    } finally {
      setAppLocale(prevLocale, { persist: false })
    }

    const persisted = normalizePersistedWorkspaceFilters({
      activePartition: 'local',
      subTab: 'roadmaps',
      roadmapLayout: 'board',
      partitions: {
        local: {
          taskFilter: { milestones: ['v0-3-review-and-roadmap', 'v0-3-review-and-roadmap'] },
        },
      },
    })
    expect(persisted.subTab).toBe('roadmaps')
    expect(persisted.roadmapLayout).toBe('board')
    expect(persisted.partitions.local.taskFilter.milestones).toEqual(['v0-3-review-and-roadmap'])
  })

  it('filters roadmaps by source, baseline toggle, and keyword query', () => {
    const roadmaps: WorkspaceRoadmap[] = [
      {
        workspace_id: 'askify',
        workspace_name: 'askify',
        source_kind: 'fernflow',
        id: 'v0-workbench',
        title: 'askify v0.x 演进路线',
        milestone_count: 2,
        total_tasks: 2,
        completed_tasks: 1,
        archived_tasks: 1,
        milestones: [
          {
            id: 'v0-2-baseline',
            title: 'v0.2 已交付基线',
            is_baseline: true,
            status: 'completed',
            total_tasks: 1,
            completed_tasks: 1,
            in_progress_tasks: 0,
            archived_tasks: 1,
            resolved_tasks: [
              {
                dir_name: '12-20-popup',
                id: 'popup',
                name: 'popup',
                title: '桌面弹窗',
                status: 'completed',
                archived: true,
              },
            ],
          },
          {
            id: 'v0-3-review',
            title: 'v0.3 审阅与路线图',
            is_baseline: false,
            status: 'active',
            total_tasks: 1,
            completed_tasks: 0,
            in_progress_tasks: 1,
            archived_tasks: 0,
            resolved_tasks: [
              {
                dir_name: '12-21-roadmap',
                id: 'roadmap',
                name: 'roadmap',
                title: '路线图视图适配',
                status: 'in_progress',
              },
            ],
          },
        ],
      },
      {
        workspace_id: 'src-gl',
        workspace_name: 'GitLab',
        source_kind: 'gitlab',
        projected: true,
        id: 'external-gitlab',
        title: 'GitLab · 里程碑视图',
        milestone_count: 1,
        total_tasks: 1,
        completed_tasks: 0,
        archived_tasks: 0,
        milestones: [
          {
            id: 'sprint-12',
            title: 'Sprint 12',
            status: 'active',
            total_tasks: 1,
            completed_tasks: 0,
            in_progress_tasks: 1,
            archived_tasks: 0,
            resolved_tasks: [
              {
                dir_name: 'gl-42',
                id: 'gl-42',
                name: 'gl-42',
                external_id: 'team/app#42',
                title: '修复导出接口',
                status: 'in_progress',
              },
            ],
          },
        ],
      },
    ]

    expect(countRoadmapMilestones(roadmaps)).toBe(3)

    const noBaseline = filterRoadmaps(roadmaps, { showBaseline: false })
    expect(noBaseline[0].milestones.map((m) => m.id)).toEqual(['v0-3-review'])

    const onlyGitlab = filterRoadmaps(roadmaps, { source: 'gitlab' })
    expect(onlyGitlab).toHaveLength(1)
    expect(onlyGitlab[0].id).toBe('external-gitlab')

    const byIssueQuery = filterRoadmaps(roadmaps, { query: '#42' })
    expect(byIssueQuery).toHaveLength(1)
    expect(byIssueQuery[0].milestones[0].resolved_tasks?.map((t) => t.id)).toEqual(['gl-42'])
  })

  it('sorts active roadmaps before planning and completed, and filters completed roadmaps/milestones when hideCompleted is enabled', () => {
    const completedRm: WorkspaceRoadmap = {
      workspace_id: 'ws-done',
      workspace_name: 'done-repo',
      source_kind: 'fernflow',
      id: 'rm-done',
      title: '已全部完成路线图',
      status: 'active',
      milestone_count: 1,
      total_tasks: 2,
      completed_tasks: 2,
      archived_tasks: 2,
      milestones: [
        {
          id: 'v1-0',
          title: 'v1.0',
          status: 'completed',
          total_tasks: 2,
          completed_tasks: 2,
          in_progress_tasks: 0,
          archived_tasks: 2,
        },
      ],
    }
    const emptyDraftRm: WorkspaceRoadmap = {
      workspace_id: 'ws-draft',
      workspace_name: 'draft-repo',
      source_kind: 'fernflow',
      id: 'rm-draft',
      title: '新建空白草案路线图',
      status: 'active',
      milestone_count: 1,
      total_tasks: 0,
      completed_tasks: 0,
      archived_tasks: 0,
      milestones: [
        {
          id: 'm1',
          title: '待规划里程碑',
          status: 'planning',
          total_tasks: 0,
          completed_tasks: 0,
          in_progress_tasks: 0,
          archived_tasks: 0,
        },
      ],
    }
    const activeRm: WorkspaceRoadmap = {
      workspace_id: 'ws-active',
      workspace_name: 'melo',
      source_kind: 'fernflow',
      id: 'rm-active',
      title: 'Melo v2 演进路线',
      status: 'active',
      milestone_count: 3,
      total_tasks: 5,
      completed_tasks: 3,
      archived_tasks: 3,
      milestones: [
        {
          id: 'v2-0',
          title: 'v2.0 基座',
          status: 'completed',
          total_tasks: 2,
          completed_tasks: 2,
          in_progress_tasks: 0,
          archived_tasks: 2,
        },
        {
          id: 'v2-3',
          title: 'v2.3 桌面端',
          status: 'in_progress',
          total_tasks: 2,
          completed_tasks: 1,
          in_progress_tasks: 1,
          archived_tasks: 1,
        },
        {
          id: 'v2-4',
          title: 'v2.4 远期增强',
          status: 'planning',
          total_tasks: 1,
          completed_tasks: 0,
          in_progress_tasks: 0,
          archived_tasks: 0,
        },
      ],
    }

    // 1. 判定口径：空草案路线图不算已完成，100% 且无进行中任务的算已完成
    expect(isRoadmapCompleted(completedRm)).toBe(true)
    expect(isRoadmapCompleted(emptyDraftRm)).toBe(false)
    expect(isRoadmapCompleted(activeRm)).toBe(false)
    expect(isMilestoneCompleted(activeRm.milestones[0])).toBe(true)
    expect(isMilestoneCompleted(activeRm.milestones[1])).toBe(false)
    expect(isMilestoneCompleted(emptyDraftRm.milestones[0])).toBe(false)

    // 2. 默认活跃优先排序：进行中 > 规划中/空白草案 > 已全部完成，且里程碑版本顺序不变
    const sorted = sortRoadmapsActiveFirst([completedRm, emptyDraftRm, activeRm])
    expect(sorted.map((r) => r.id)).toEqual(['rm-active', 'rm-draft', 'rm-done'])
    expect(sorted[0].milestones.map((m) => m.id)).toEqual(['v2-0', 'v2-3', 'v2-4'])

    // 3. hideCompleted=true 同时隐藏已完成路线图与路线图内已完成里程碑，但保留空白草案与未完成里程碑
    const hidden = filterRoadmaps([completedRm, emptyDraftRm, activeRm], { hideCompleted: true })
    expect(hidden.map((r) => r.id)).toEqual(['rm-active', 'rm-draft'])
    expect(hidden[0].milestones.map((m) => m.id)).toEqual(['v2-3', 'v2-4'])
  })

  it('builds project-relative paths for local/remote workspaces and skips external/builtin tasks', () => {
    const localWs = {
      kind: 'fernflow' as const,
      source_mode: 'local',
      rel_path: 'agents/askify',
      data_dir_name: '.fernflow',
    }
    const rootWs = {
      kind: 'fernflow' as const,
      source_mode: 'remote',
      rel_path: '.',
      data_dir_name: '.fernflow',
    }
    const task = {
      source_kind: 'fernflow',
      dir_name: '12-23-foo',
      rel_dir: '12-23-foo',
    }

    expect(buildWorkspaceRelativePath({ kind: 'task', workspace: localWs, task })).toBe(
      'agents/askify/.fernflow/tasks/12-23-foo',
    )
    expect(
      buildWorkspaceRelativePath({
        kind: 'task',
        workspace: localWs,
        task,
        docPath: '12-23-foo/prd.md',
      }),
    ).toBe('agents/askify/.fernflow/tasks/12-23-foo/prd.md')
    expect(
      buildWorkspaceRelativePath({
        kind: 'task',
        workspace: rootWs,
        task: { ...task, rel_dir: 'archive/2026-12/12-23-foo' },
      }),
    ).toBe('.fernflow/tasks/archive/2026-12/12-23-foo')
    expect(
      buildWorkspaceRelativePath({
        kind: 'spec',
        workspace: localWs,
        docPath: 'backend/go.md',
      }),
    ).toBe('agents/askify/.fernflow/spec/backend/go.md')
    expect(
      buildWorkspaceRelativePath({
        kind: 'roadmap',
        workspace: localWs,
        docPath: 'v1/roadmap.md',
      }),
    ).toBe('agents/askify/.fernflow/roadmaps/v1/roadmap.md')

    // GitLab / 内置项目无本地路径，返回空字符串
    expect(
      buildWorkspaceRelativePath({
        kind: 'task',
        workspace: {
          kind: 'gitlab',
          source_mode: 'external',
          rel_path: '',
          data_dir_name: 'gitlab',
        },
        task: { source_kind: 'gitlab', dir_name: 'issue-42', rel_dir: 'issue-42' },
      }),
    ).toBe('')
    expect(
      buildWorkspaceRelativePath({
        kind: 'task',
        workspace: {
          kind: 'builtin',
          source_mode: 'builtin',
          rel_path: 'demo',
          data_dir_name: '.askify',
        },
        task: { source_kind: 'builtin', dir_name: 't-1', rel_dir: 't-1' },
      }),
    ).toBe('')
  })

  it('supports deferred and superseded archive statuses in facets and multi-filter', () => {
    const prevLocale = getAppLocale()
    setAppLocale('zh-CN')
    try {
      const archived: WorkspaceTaskNode[] = [
        {
          dir_name: '12-01-done',
          id: 'done',
          name: 'done',
          title: '已完成交付',
          status: 'completed',
          archived: true,
        },
        {
          dir_name: '12-02-later',
          id: 'later',
          name: 'later',
          title: '长期暂缓事项',
          status: 'deferred',
          archived: true,
        },
        {
          dir_name: '12-03-old',
          id: 'old',
          name: 'old',
          title: '已替代旧方案',
          status: 'superseded',
          archived: true,
        },
      ]
      const facets = collectTaskFilterFacets(archived)
      expect(facets.statuses.map((item) => [item.value, item.label])).toEqual([
        ['completed', '已完成'],
        ['deferred', '已暂缓'],
        ['superseded', '已替代'],
      ])
      const deferredOnly = filterTasksMulti(archived, {
        ...DEFAULT_TASK_FILTER,
        statuses: ['deferred'],
      })
      expect(deferredOnly.map((item) => item.id)).toEqual(['later'])
    } finally {
      setAppLocale(prevLocale)
    }
  })
})
