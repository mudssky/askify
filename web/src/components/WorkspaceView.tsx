import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  Activity,
  AlertTriangle,
  BarChart3,
  BookOpen,
  CheckCircle2,
  FileText,
  FolderGit2,
  FolderTree,
  RefreshCw,
  Search,
  X,
} from 'lucide-react'
import {
  fetchWorkspaceDoc,
  fetchWorkspaceEvents,
  fetchWorkspaceOverview,
} from '../lib/api'
import {
  filterTaskTree,
  flattenTaskTree,
  formatBytesCompact,
  selectSpecDocs,
  type SpecFilterTab,
} from '../lib/workspace'
import type {
  WorkspaceDocResponse,
  WorkspaceOverview,
  WorkspaceSummary,
  WorkspaceTelemetryEvent,
} from '../lib/types'
import { MarkdownView } from './MarkdownView'

type ObserverSubTab = 'tasks' | 'specs' | 'telemetry'

interface WorkspaceViewProps {
  workspaces: WorkspaceSummary[]
  onRefreshWorkspaces: () => Promise<void>
}

const TASK_STATUS_LABEL: Record<string, string> = {
  in_progress: '进行中',
  planning: '规划中',
  blocked: '阻塞',
  review: '待审阅',
  completed: '已完成',
  done: '已完成',
  cancelled: '已取消',
}

const SPEC_ISSUE_LABEL: Record<string, string> = {
  oversized: '超长',
  template_stub: '占位符',
  unverified: '未验证',
  stale_verified: '验证过期',
}

function statusBadgeColors(status: string): { bg: string; fg: string } {
  switch (status.toLowerCase()) {
    case 'in_progress':
      return { bg: 'var(--ab-accent-soft)', fg: 'var(--ab-accent)' }
    case 'blocked':
      return { bg: 'var(--ab-negative-bg)', fg: 'var(--ab-negative)' }
    case 'completed':
    case 'done':
      return { bg: 'var(--ab-positive-bg)', fg: 'var(--ab-positive)' }
    case 'planning':
    case 'review':
      return { bg: 'var(--ab-warning-bg)', fg: 'var(--ab-warning)' }
    default:
      return { bg: 'var(--ab-raised)', fg: 'var(--ab-muted)' }
  }
}

function frameworkBadgeLabel(kind: WorkspaceSummary['kind']): string {
  switch (kind) {
    case 'fernflow':
      return 'FernFlow'
    case 'trellis':
      return 'Trellis'
    case 'hybrid':
      return 'FernFlow + Trellis'
  }
}

/**
 * V1.1 FernFlow / Trellis 多仓工作区只读观测台：
 * - 多工作区一键切换；
 * - 任务树（支持状态/关键字筛选与 prd/design 文档内联只读预览）；
 * - Spec 体检（超长/占位/未验证/过期 + 结合运行期日志的僵尸榜/易碎榜/热门榜）；
 * - 全量调用统计报表（日趋势、命令分布、宿主分布、零命中目录、错误排行与脱敏原始事件下钻）。
 */
export function WorkspaceView({ workspaces, onRefreshWorkspaces }: WorkspaceViewProps) {
  const [selectedWsId, setSelectedWsId] = useState<string>(() => workspaces[0]?.id ?? '')
  const [subTab, setSubTab] = useState<ObserverSubTab>('tasks')
  const [days, setDays] = useState<number>(90)

  const [overview, setOverview] = useState<WorkspaceOverview | null>(null)
  const [loading, setLoading] = useState(false)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  // 任务树筛选
  const [taskStatusFilter, setTaskStatusFilter] = useState<string>('all')
  const [taskQuery, setTaskQuery] = useState('')

  // Spec 体检筛选
  const [specTab, setSpecTab] = useState<SpecFilterTab>('all')
  const [specQuery, setSpecQuery] = useState('')

  // Telemetry 原始事件下钻
  const [events, setEvents] = useState<WorkspaceTelemetryEvent[]>([])
  const [eventsTotal, setEventsTotal] = useState(0)
  const [eventsLoading, setEventsLoading] = useState(false)
  const [eventActionFilter, setEventActionFilter] = useState('')
  const [eventOnlyFail, setEventOnlyFail] = useState(false)
  const [eventQuery, setEventQuery] = useState('')

  // 只读文档预览面板
  const [activeDoc, setActiveDoc] = useState<WorkspaceDocResponse | null>(null)
  const [docLoading, setDocLoading] = useState(false)
  const [docError, setDocError] = useState<string | null>(null)

  useEffect(() => {
    if (workspaces.length === 0) {
      setSelectedWsId('')
      return
    }
    if (!workspaces.some((w) => w.id === selectedWsId)) {
      setSelectedWsId(workspaces[0].id)
    }
  }, [workspaces, selectedWsId])

  const loadOverview = useCallback(async () => {
    if (!selectedWsId) {
      setOverview(null)
      return
    }
    setLoading(true)
    setErrorMsg(null)
    try {
      const data = await fetchWorkspaceOverview(selectedWsId, days)
      setOverview(data)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : '加载工作区观测数据失败')
    } finally {
      setLoading(false)
    }
  }, [selectedWsId, days])

  useEffect(() => {
    setActiveDoc(null)
    setDocError(null)
    void loadOverview()
  }, [loadOverview])

  const loadEvents = useCallback(async () => {
    if (!selectedWsId || subTab !== 'telemetry') {
      return
    }
    setEventsLoading(true)
    try {
      const res = await fetchWorkspaceEvents(selectedWsId, {
        days,
        action: eventActionFilter,
        onlyFail: eventOnlyFail,
        query: eventQuery,
        limit: 120,
      })
      setEvents(res.events)
      setEventsTotal(res.total)
    } catch {
      setEvents([])
      setEventsTotal(0)
    } finally {
      setEventsLoading(false)
    }
  }, [selectedWsId, subTab, days, eventActionFilter, eventOnlyFail, eventQuery])

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void loadEvents()
    }, 150)
    return () => window.clearTimeout(timer)
  }, [loadEvents])

  const openDoc = async (kind: 'task' | 'spec', relPath: string) => {
    if (!selectedWsId) {
      return
    }
    setDocLoading(true)
    setDocError(null)
    try {
      const doc = await fetchWorkspaceDoc(selectedWsId, kind, relPath)
      setActiveDoc(doc)
    } catch (err: unknown) {
      setDocError(err instanceof Error ? err.message : '读取文档失败')
    } finally {
      setDocLoading(false)
    }
  }

  const flattenedTasks = useMemo(() => {
    if (!overview) {
      return []
    }
    const filtered = filterTaskTree(overview.task_tree ?? [], taskStatusFilter, taskQuery)
    return flattenTaskTree(filtered)
  }, [overview, taskStatusFilter, taskQuery])

  const filteredSpecs = useMemo(() => {
    if (!overview) {
      return []
    }
    return selectSpecDocs(overview.specs, specTab, specQuery)
  }, [overview, specTab, specQuery])

  if (workspaces.length === 0) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2 px-6 text-center">
        <FolderTree className="h-7 w-7" style={{ color: 'var(--ab-muted)' }} />
        <div className="text-sm font-semibold">未配置工作区只读挂载</div>
        <p className="max-w-md text-xs" style={{ color: 'var(--ab-muted)' }}>
          通过 <code className="font-mono-tabular">ABENCH_WORKSPACES</code> 或启动参数{' '}
          <code className="font-mono-tabular">--workspace</code> 挂载带{' '}
          <code className="font-mono-tabular">.fernflow</code> /{' '}
          <code className="font-mono-tabular">.trellis</code> 的目录后即可只读观测。
        </p>
      </div>
    )
  }

  const wsSummary = overview?.workspace ?? workspaces.find((w) => w.id === selectedWsId) ?? workspaces[0]

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden" style={{ background: 'var(--ab-surface)' }}>
      {/* 顶栏：多仓工作区选择器 + 子模块切换 + 刷新 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2.5 border-b px-4 py-2.5"
        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <div className="flex items-center gap-1.5 text-xs font-semibold">
            <FolderGit2 className="h-4 w-4 shrink-0" style={{ color: 'var(--ab-accent)' }} />
            <select
              aria-label="选择观测工作区"
              value={selectedWsId}
              onChange={(e) => setSelectedWsId(e.target.value)}
              className="font-mono-tabular h-7 max-w-[260px] rounded-md border px-2 text-xs font-medium outline-none"
              style={{
                borderColor: 'var(--ab-control)',
                background: 'var(--ab-surface)',
                color: 'var(--ab-text)',
              }}
            >
              {workspaces.map((ws) => (
                <option key={ws.id} value={ws.id}>
                  {ws.name} ({ws.active_tasks} 任务 · {ws.spec_count} Spec · {ws.event_count} 事件)
                </option>
              ))}
            </select>
          </div>

          {wsSummary && (
            <span
              className="font-mono-tabular rounded-full border px-2 py-0.5 text-[11px]"
              style={{
                borderColor: 'var(--ab-border)',
                background: 'var(--ab-surface)',
                color: 'var(--ab-muted)',
              }}
            >
              {frameworkBadgeLabel(wsSummary.kind)} · {wsSummary.data_dir_name}
            </span>
          )}
        </div>

        <div className="flex items-center gap-2">
          <div
            className="inline-flex items-center rounded-md border p-0.5 text-xs"
            style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
          >
            {(
              [
                ['tasks', '任务树', FolderTree, overview?.task_stats.active ?? wsSummary?.active_tasks ?? 0],
                ['specs', 'Spec 体检', BookOpen, overview?.specs.summary.total ?? wsSummary?.spec_count ?? 0],
                [
                  'telemetry',
                  '调用统计',
                  BarChart3,
                  overview?.telemetry.total_events ?? wsSummary?.event_count ?? 0,
                ],
              ] as const
            ).map(([key, label, Icon, count]) => {
              const active = subTab === key
              return (
                <button
                  key={key}
                  type="button"
                  onClick={() => setSubTab(key)}
                  className="inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs transition-colors"
                  style={{
                    background: active ? 'var(--ab-accent-soft)' : 'transparent',
                    color: active ? 'var(--ab-accent)' : 'var(--ab-muted)',
                    fontWeight: active ? 600 : 400,
                  }}
                >
                  <Icon className="h-3.5 w-3.5" />
                  <span>{label}</span>
                  <span className="font-mono-tabular text-[10.5px] opacity-80">{count}</span>
                </button>
              )
            })}
          </div>

          <button
            type="button"
            disabled={loading}
            onClick={() => {
              void onRefreshWorkspaces()
              void loadOverview()
              if (subTab === 'telemetry') {
                void loadEvents()
              }
            }}
            title="重新扫描只读目录"
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors disabled:opacity-50"
            style={{
              borderColor: 'var(--ab-border)',
              background: 'var(--ab-surface)',
              color: 'var(--ab-muted)',
            }}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span className="hidden sm:inline">刷新</span>
          </button>
        </div>
      </div>

      {errorMsg && (
        <div
          className="border-b px-4 py-2 text-xs"
          style={{
            borderColor: 'var(--ab-border)',
            background: 'var(--ab-negative-bg)',
            color: 'var(--ab-negative)',
          }}
        >
          {errorMsg}
        </div>
      )}

      {/* 主体：左侧数据视图 + 右侧可选只读 Markdown 文档抽屉 */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
          {loading && !overview ? (
            <div className="flex flex-1 items-center justify-center text-xs" style={{ color: 'var(--ab-muted)' }}>
              正在扫描工作区只读状态…
            </div>
          ) : !overview ? null : subTab === 'tasks' ? (
            <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
              {/* 任务统计条与过滤栏 */}
              <div
                className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
                style={{ borderColor: 'var(--ab-border)' }}
              >
                <div className="flex flex-wrap items-center gap-1.5 text-xs">
                  {(
                    [
                      ['all', `活跃 (${overview.task_stats.active})`],
                      ['in_progress', `进行中 (${overview.task_stats.by_status.in_progress ?? 0})`],
                      ['planning', `规划中 (${overview.task_stats.by_status.planning ?? 0})`],
                      ['blocked', `阻塞 (${overview.task_stats.by_status.blocked ?? 0})`],
                      ['completed', `已完成 (${overview.task_stats.by_status.completed ?? 0})`],
                    ] as const
                  ).map(([stKey, label]) => {
                    const active = taskStatusFilter === stKey
                    return (
                      <button
                        key={stKey}
                        type="button"
                        onClick={() => setTaskStatusFilter(stKey)}
                        className="font-mono-tabular rounded-full border px-2.5 py-0.5 text-[11.5px] transition-colors"
                        style={{
                          borderColor: active ? 'var(--ab-accent)' : 'var(--ab-border)',
                          background: active ? 'var(--ab-accent-soft)' : 'var(--ab-surface)',
                          color: active ? 'var(--ab-accent)' : 'var(--ab-muted)',
                          fontWeight: active ? 600 : 400,
                        }}
                      >
                        {label}
                      </button>
                    )
                  })}
                  <span className="font-mono-tabular ml-1 text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                    · 已归档 {overview.task_stats.archived}
                  </span>
                </div>

                <div className="relative w-56">
                  <Search
                    className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
                    style={{ color: 'var(--ab-muted)' }}
                  />
                  <input
                    type="search"
                    value={taskQuery}
                    onChange={(e) => setTaskQuery(e.target.value)}
                    placeholder="过滤任务标题、ID、仓库…"
                    className="h-7 w-full rounded-md border pl-8 pr-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  />
                </div>
              </div>

              <div className="flex-1 overflow-y-auto">
                {flattenedTasks.length === 0 ? (
                  <div className="flex h-48 items-center justify-center text-xs" style={{ color: 'var(--ab-muted)' }}>
                    当前筛选条件下暂无活跃任务
                  </div>
                ) : (
                  flattenedTasks.map(({ node, depth }) => {
                    const stColors = statusBadgeColors(node.status)
                    return (
                      <div
                        key={node.dir_name}
                        className="flex flex-col gap-1.5 border-b px-4 py-3 transition-colors"
                        style={{
                          borderColor: 'var(--ab-rule)',
                          paddingLeft: `${16 + depth * 22}px`,
                        }}
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex min-w-0 flex-wrap items-center gap-2">
                            {depth > 0 && (
                              <span className="font-mono-tabular text-xs" style={{ color: 'var(--ab-muted)' }}>
                                ↳
                              </span>
                            )}
                            <span
                              className="rounded-full px-2 py-0.5 text-[11px] font-medium"
                              style={{ background: stColors.bg, color: stColors.fg }}
                            >
                              {TASK_STATUS_LABEL[node.status] ?? node.status}
                            </span>
                            {node.priority && (
                              <span
                                className="font-mono-tabular rounded border px-1.5 py-0.5 text-[10.5px] font-semibold"
                                style={{
                                  borderColor: 'var(--ab-border)',
                                  background: 'var(--ab-raised)',
                                  color: node.priority === 'P0' ? 'var(--ab-negative)' : 'var(--ab-text)',
                                }}
                              >
                                {node.priority}
                              </span>
                            )}
                            <span className="text-[13.5px] font-medium" style={{ color: 'var(--ab-text)' }}>
                              {node.title}
                            </span>
                          </div>
                          <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                            {node.created_at || node.dir_name}
                          </span>
                        </div>

                        {node.description && (
                          <p className="line-clamp-2 text-xs leading-relaxed" style={{ color: 'var(--ab-muted)' }}>
                            {node.description}
                          </p>
                        )}

                        <div className="flex flex-wrap items-center gap-2 pt-0.5 text-[11px]">
                          <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
                            {node.dir_name}
                          </span>
                          {node.scope && (
                            <span
                              className="font-mono-tabular rounded px-1.5 py-0.5"
                              style={{ background: 'var(--ab-raised)', color: 'var(--ab-accent)' }}
                            >
                              scope:{node.scope}
                            </span>
                          )}
                          {(node.repos ?? []).map((repo) => (
                            <span
                              key={repo}
                              className="font-mono-tabular rounded px-1.5 py-0.5"
                              style={{ background: 'var(--ab-raised)', color: 'var(--ab-muted)' }}
                            >
                              {repo}
                            </span>
                          ))}
                          {(node.docs ?? []).map((docPath) => {
                            const fileName = docPath.split('/').pop() ?? docPath
                            const isSelected = activeDoc?.kind === 'task' && activeDoc.rel_path === docPath
                            return (
                              <button
                                key={docPath}
                                type="button"
                                onClick={() => void openDoc('task', docPath)}
                                className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 transition-colors hover:opacity-85"
                                style={{
                                  borderColor: isSelected ? 'var(--ab-accent)' : 'var(--ab-control)',
                                  background: isSelected ? 'var(--ab-accent-soft)' : 'var(--ab-surface)',
                                  color: isSelected ? 'var(--ab-accent)' : 'var(--ab-text)',
                                }}
                              >
                                <FileText className="h-3 w-3" />
                                <span>{fileName}</span>
                              </button>
                            )
                          })}
                        </div>
                      </div>
                    )
                  })
                )}
              </div>
            </div>
          ) : subTab === 'specs' ? (
            <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
              {/* Spec 健康概览 KPI 条 */}
              <div
                className="grid grid-cols-3 gap-px border-b sm:grid-cols-6"
                style={{ background: 'var(--ab-border)', borderColor: 'var(--ab-border)' }}
              >
                {[
                  ['规范总数', `${overview.specs.summary.total}`, `${overview.specs.summary.active} 活跃`],
                  ['总计体积', formatBytesCompact(overview.specs.summary.total_bytes), `${overview.specs.summary.total_lines} 行`],
                  ['超长 / 占位', `${overview.specs.summary.oversized_count} / ${overview.specs.summary.stub_count}`, '>400行 或 TODO'],
                  ['未验 / 过期', `${overview.specs.summary.unverified_count} / ${overview.specs.summary.stale_count}`, '>180 天'],
                  ['僵尸榜', `${overview.specs.summary.zombie_count}`, overview.specs.has_telemetry ? '零命中活跃规范' : '缺遥测日志'],
                  ['易碎榜', `${overview.specs.summary.fragile_count}`, '历史断链/过期路径'],
                ].map(([label, val, sub]) => (
                  <div key={label} className="px-3 py-2.5" style={{ background: 'var(--ab-raised)' }}>
                    <div className="text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                      {label}
                    </div>
                    <div className="font-mono-tabular mt-0.5 text-sm font-semibold" style={{ color: 'var(--ab-text)' }}>
                      {val}
                    </div>
                    <div className="font-mono-tabular text-[10.5px]" style={{ color: 'var(--ab-muted)' }}>
                      {sub}
                    </div>
                  </div>
                ))}
              </div>

              {/* Spec 榜单切换 + 搜索 */}
              <div
                className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
                style={{ borderColor: 'var(--ab-border)' }}
              >
                <div className="flex flex-wrap items-center gap-1.5">
                  {(
                    [
                      ['all', `全部 (${overview.specs.summary.total})`],
                      [
                        'issues',
                        `待清洗 (${overview.specs.docs.filter((d) => (d.issues?.length ?? 0) > 0).length})`,
                      ],
                      ['zombie', `僵尸榜 (${overview.specs.summary.zombie_count})`],
                      ['fragile', `易碎榜 (${overview.specs.summary.fragile_count})`],
                      ['hot', `热门召回 (${overview.specs.hot_specs?.length ?? 0})`],
                    ] as const
                  ).map(([tabKey, label]) => {
                    const active = specTab === tabKey
                    return (
                      <button
                        key={tabKey}
                        type="button"
                        onClick={() => setSpecTab(tabKey)}
                        className="font-mono-tabular rounded-full border px-2.5 py-0.5 text-[11.5px] transition-colors"
                        style={{
                          borderColor: active ? 'var(--ab-accent)' : 'var(--ab-border)',
                          background: active ? 'var(--ab-accent-soft)' : 'var(--ab-surface)',
                          color: active ? 'var(--ab-accent)' : 'var(--ab-muted)',
                          fontWeight: active ? 600 : 400,
                        }}
                      >
                        {label}
                      </button>
                    )
                  })}
                </div>

                <div className="relative w-56">
                  <Search
                    className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
                    style={{ color: 'var(--ab-muted)' }}
                  />
                  <input
                    type="search"
                    value={specQuery}
                    onChange={(e) => setSpecQuery(e.target.value)}
                    placeholder="过滤 Spec 路径、标题、问题…"
                    className="h-7 w-full rounded-md border pl-8 pr-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  />
                </div>
              </div>

              <div className="flex-1 overflow-y-auto">
                {filteredSpecs.length === 0 ? (
                  <div className="flex h-48 flex-col items-center justify-center gap-1.5 text-xs" style={{ color: 'var(--ab-muted)' }}>
                    <CheckCircle2 className="h-5 w-5" style={{ color: 'var(--ab-positive)' }} />
                    <span>当前分榜下没有命中记录</span>
                  </div>
                ) : (
                  filteredSpecs.map((doc) => {
                    const isSelected = activeDoc?.kind === 'spec' && activeDoc.rel_path === doc.rel_path
                    return (
                      <button
                        key={doc.rel_path}
                        type="button"
                        onClick={() => void openDoc('spec', doc.rel_path)}
                        className="flex w-full items-start justify-between gap-3 border-b px-4 py-2.5 text-left transition-colors hover:opacity-90"
                        style={{
                          borderColor: 'var(--ab-rule)',
                          background: isSelected ? 'var(--ab-accent-soft)' : 'transparent',
                        }}
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="truncate text-[13px] font-medium" style={{ color: 'var(--ab-text)' }}>
                              {doc.title}
                            </span>
                            <span
                              className="font-mono-tabular rounded px-1.5 py-0.5 text-[10.5px]"
                              style={{
                                background:
                                  doc.status === 'active' ? 'var(--ab-positive-bg)' : 'var(--ab-raised)',
                                color:
                                  doc.status === 'active' ? 'var(--ab-positive)' : 'var(--ab-muted)',
                              }}
                            >
                              {doc.status}
                            </span>
                            {(doc.issues ?? []).map((issue) => (
                              <span
                                key={issue}
                                className="rounded px-1.5 py-0.5 text-[10.5px] font-medium"
                                style={{
                                  background:
                                    issue === 'oversized' || issue === 'stale_verified'
                                      ? 'var(--ab-negative-bg)'
                                      : 'var(--ab-warning-bg)',
                                  color:
                                    issue === 'oversized' || issue === 'stale_verified'
                                      ? 'var(--ab-negative)'
                                      : 'var(--ab-warning)',
                                }}
                              >
                                {SPEC_ISSUE_LABEL[issue] ?? issue}
                              </span>
                            ))}
                          </div>
                          <div className="font-mono-tabular mt-0.5 truncate text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                            {doc.rel_path}
                            {doc.last_verified ? ` · 已验证 ${doc.last_verified}` : ''}
                          </div>
                        </div>

                        <div className="font-mono-tabular shrink-0 text-right text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                          <div>
                            {doc.line_count} 行 · {formatBytesCompact(doc.size_bytes)}
                          </div>
                          <div className="mt-0.5">
                            {doc.hit_count ? `命中 ${doc.hit_count}` : '命中 0'}
                            {doc.stale_hits ? ` · 易碎 ${doc.stale_hits}` : ''}
                          </div>
                        </div>
                      </button>
                    )
                  })
                )}
              </div>
            </div>
          ) : (
            /* 调用统计与原始事件下钻 */
            <div className="flex-1 overflow-y-auto px-5 py-4">
              <div className="mx-auto max-w-5xl space-y-5">
                {/* 时间窗切换 */}
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 text-xs font-semibold">
                    <Activity className="h-4 w-4" style={{ color: 'var(--ab-accent)' }} />
                    <span>FernFlow 运行期调用统计（.runtime/events-*.jsonl）</span>
                  </div>
                  <div
                    className="inline-flex items-center rounded-md border p-0.5 text-[11.5px]"
                    style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
                  >
                    {(
                      [
                        [7, '近 7 天'],
                        [30, '近 30 天'],
                        [90, '近 90 天'],
                        [0, '全部'],
                      ] as const
                    ).map(([d, label]) => {
                      const active = days === d
                      return (
                        <button
                          key={d}
                          type="button"
                          onClick={() => setDays(d)}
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
                </div>

                {/* 核心指标卡片 */}
                <div
                  className="grid grid-cols-2 gap-px overflow-hidden rounded-lg border sm:grid-cols-5"
                  style={{ background: 'var(--ab-border)', borderColor: 'var(--ab-border)' }}
                >
                  {[
                    ['调用总数', `${overview.telemetry.total_events}`, `${overview.telemetry.success_events} 成功`],
                    [
                      '成功率',
                      overview.telemetry.total_events > 0 ? `${overview.telemetry.success_rate}%` : '—',
                      `${overview.telemetry.error_events} 失败`,
                    ],
                    [
                      '耗时均值 / P95',
                      `${overview.telemetry.avg_duration_ms}ms`,
                      `P95 ${overview.telemetry.p95_duration_ms}ms`,
                    ],
                    ['上下文截断', `${overview.telemetry.truncated_count}`, 'context 截断信号'],
                    ['Spec 零命中', `${overview.telemetry.zero_hit_count}`, 'spec match 零命中'],
                  ].map(([label, val, sub]) => (
                    <div key={label} className="p-3" style={{ background: 'var(--ab-raised)' }}>
                      <div className="text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                        {label}
                      </div>
                      <div className="font-mono-tabular mt-1 text-base font-semibold">{val}</div>
                      <div className="font-mono-tabular text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                        {sub}
                      </div>
                    </div>
                  ))}
                </div>

                {/* 按日调用趋势 */}
                {overview.telemetry.daily_trend.length > 0 && (
                  <section
                    className="rounded-xl border p-4"
                    style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
                  >
                    <div className="mb-3 flex items-center justify-between text-xs font-semibold">
                      <span>按日调用趋势</span>
                      <span className="font-mono-tabular font-normal" style={{ color: 'var(--ab-muted)' }}>
                        共 {overview.telemetry.daily_trend.length} 个活跃日
                      </span>
                    </div>
                    <div className="flex h-24 items-end gap-1.5 overflow-x-auto pb-1">
                      {(() => {
                        const maxVal = Math.max(
                          1,
                          ...overview.telemetry.daily_trend.map((pt) => pt.total),
                        )
                        return overview.telemetry.daily_trend.map((pt) => {
                          const pct = Math.max(8, Math.round((pt.total / maxVal) * 100))
                          return (
                            <div
                              key={pt.date}
                              className="flex min-w-[28px] flex-1 flex-col items-center gap-1"
                              title={`${pt.date}: 共 ${pt.total} 次（失败 ${pt.errors} 次）`}
                            >
                              <div className="flex h-16 w-full items-end justify-center">
                                <div
                                  className="w-full max-w-[24px] rounded-t"
                                  style={{
                                    height: `${pct}%`,
                                    background: pt.errors > 0 ? 'var(--ab-warning)' : 'var(--ab-accent)',
                                  }}
                                />
                              </div>
                              <span className="font-mono-tabular text-[10px]" style={{ color: 'var(--ab-muted)' }}>
                                {pt.date.slice(5)}
                              </span>
                            </div>
                          )
                        })
                      })()}
                    </div>
                  </section>
                )}

                {/* 命令动作分布 + 宿主 / 错误 / 零命中目录 */}
                <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
                  <section
                    className="rounded-xl border p-4"
                    style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
                  >
                    <div className="mb-2.5 text-xs font-semibold">命令调用分布</div>
                    {overview.telemetry.by_action.length === 0 ? (
                      <div className="py-6 text-center text-xs" style={{ color: 'var(--ab-muted)' }}>
                        暂无调用事件
                      </div>
                    ) : (
                      <div className="space-y-1.5">
                        {overview.telemetry.by_action.slice(0, 12).map((act) => (
                          <button
                            key={act.key}
                            type="button"
                            onClick={() =>
                              setEventActionFilter((cur) => (cur === act.key ? '' : act.key))
                            }
                            className="flex w-full items-center justify-between rounded-md border px-2.5 py-1.5 text-left text-xs transition-colors"
                            style={{
                              borderColor:
                                eventActionFilter === act.key ? 'var(--ab-accent)' : 'var(--ab-rule)',
                              background:
                                eventActionFilter === act.key ? 'var(--ab-accent-soft)' : 'var(--ab-raised)',
                            }}
                          >
                            <span className="font-mono-tabular font-medium">{act.key}</span>
                            <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                              {act.count} 次 · 均值 {act.avg_ms}ms
                              {act.errors > 0 ? ` · 失败 ${act.errors}` : ''}
                            </span>
                          </button>
                        ))}
                      </div>
                    )}
                  </section>

                  <section
                    className="space-y-4 rounded-xl border p-4"
                    style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
                  >
                    <div>
                      <div className="mb-2 text-xs font-semibold">宿主分布</div>
                      <div className="flex flex-wrap gap-1.5">
                        {overview.telemetry.by_host.length === 0 ? (
                          <span className="text-xs" style={{ color: 'var(--ab-muted)' }}>
                            暂无数据
                          </span>
                        ) : (
                          overview.telemetry.by_host.map((h) => (
                            <span
                              key={h.name}
                              className="font-mono-tabular rounded-md border px-2 py-1 text-[11.5px]"
                              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
                            >
                              {h.name}: {h.count}
                              {h.errors ? ` (失败 ${h.errors})` : ''}
                            </span>
                          ))
                        )}
                      </div>
                    </div>

                    {overview.telemetry.by_error.length > 0 && (
                      <div>
                        <div className="mb-2 flex items-center gap-1 text-xs font-semibold">
                          <AlertTriangle className="h-3.5 w-3.5" style={{ color: 'var(--ab-negative)' }} />
                          <span>高频错误码</span>
                        </div>
                        <div className="flex flex-wrap gap-1.5">
                          {overview.telemetry.by_error.map((er) => (
                            <span
                              key={er.name}
                              className="font-mono-tabular rounded-md px-2 py-1 text-[11.5px]"
                              style={{ background: 'var(--ab-negative-bg)', color: 'var(--ab-negative)' }}
                            >
                              {er.name} × {er.count}
                            </span>
                          ))}
                        </div>
                      </div>
                    )}

                    {(overview.telemetry.zero_hit_dirs?.length ?? 0) > 0 && (
                      <div>
                        <div className="mb-2 text-xs font-semibold">Spec 零命中目录（建议补齐规范）</div>
                        <div className="flex flex-wrap gap-1.5">
                          {overview.telemetry.zero_hit_dirs?.map((dir) => (
                            <span
                              key={dir.name}
                              className="font-mono-tabular rounded-md px-2 py-1 text-[11.5px]"
                              style={{ background: 'var(--ab-warning-bg)', color: 'var(--ab-warning)' }}
                            >
                              {dir.name} × {dir.count}
                            </span>
                          ))}
                        </div>
                      </div>
                    )}
                  </section>
                </div>

                {/* 脱敏原始事件下钻表 */}
                <section
                  className="rounded-xl border"
                  style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
                >
                  <div
                    className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
                    style={{ borderColor: 'var(--ab-border)' }}
                  >
                    <div className="text-xs font-semibold">
                      脱敏调用事件下钻{' '}
                      <span className="font-mono-tabular font-normal" style={{ color: 'var(--ab-muted)' }}>
                        (展示 {events.length} / 匹配 {eventsTotal})
                      </span>
                    </div>

                    <div className="flex flex-wrap items-center gap-2">
                      {eventActionFilter && (
                        <button
                          type="button"
                          onClick={() => setEventActionFilter('')}
                          className="font-mono-tabular inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px]"
                          style={{ background: 'var(--ab-accent-soft)', color: 'var(--ab-accent)' }}
                        >
                          <span>action: {eventActionFilter}</span>
                          <X className="h-3 w-3" />
                        </button>
                      )}
                      <label className="flex cursor-pointer items-center gap-1.5 text-xs">
                        <input
                          type="checkbox"
                          checked={eventOnlyFail}
                          onChange={(e) => setEventOnlyFail(e.target.checked)}
                        />
                        <span>仅看失败</span>
                      </label>
                      <input
                        type="search"
                        value={eventQuery}
                        onChange={(e) => setEventQuery(e.target.value)}
                        placeholder="搜索任务/宿主/错误码…"
                        className="h-7 w-44 rounded-md border px-2 text-xs outline-none"
                        style={{
                          borderColor: 'var(--ab-control)',
                          background: 'var(--ab-surface)',
                          color: 'var(--ab-text)',
                        }}
                      />
                    </div>
                  </div>

                  <div className="max-h-96 overflow-y-auto">
                    {eventsLoading ? (
                      <div className="py-8 text-center text-xs" style={{ color: 'var(--ab-muted)' }}>
                        加载事件流…
                      </div>
                    ) : events.length === 0 ? (
                      <div className="py-8 text-center text-xs" style={{ color: 'var(--ab-muted)' }}>
                        暂无匹配的调用事件
                      </div>
                    ) : (
                      events.map((ev) => (
                        <div
                          key={ev.event_id || `${ev.ts}-${ev.action}`}
                          className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2 text-xs"
                          style={{ borderColor: 'var(--ab-rule)' }}
                        >
                          <div className="flex min-w-0 flex-wrap items-center gap-2">
                            <span
                              className="h-2 w-2 shrink-0 rounded-full"
                              style={{ background: ev.ok ? 'var(--ab-positive)' : 'var(--ab-negative)' }}
                            />
                            <span className="font-mono-tabular font-medium">
                              {ev.subaction ? `${ev.action} ${ev.subaction}` : ev.action}
                            </span>
                            {ev.host && (
                              <span className="font-mono-tabular text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                                @{ev.host}
                              </span>
                            )}
                            {ev.task_id && (
                              <span
                                className="font-mono-tabular rounded px-1.5 py-0.5 text-[10.5px]"
                                style={{ background: 'var(--ab-raised)', color: 'var(--ab-accent)' }}
                              >
                                {ev.task_id}
                              </span>
                            )}
                            {!ev.ok && (ev.error_code || ev.error_type) && (
                              <span
                                className="font-mono-tabular rounded px-1.5 py-0.5 text-[10.5px]"
                                style={{ background: 'var(--ab-negative-bg)', color: 'var(--ab-negative)' }}
                              >
                                {ev.error_code || ev.error_type}
                              </span>
                            )}
                          </div>
                          <div className="font-mono-tabular flex items-center gap-3 text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                            <span>{Math.round(ev.duration_ms)}ms</span>
                            <span>{ev.ts.replace('T', ' ').slice(0, 19)}</span>
                          </div>
                        </div>
                      ))
                    )}
                  </div>
                </section>
              </div>
            </div>
          )}
        </div>

        {/* 右侧只读 Markdown 文档预览抽屉（复用 MarkdownView，支持 pele Mermaid + 代码高亮） */}
        {(activeDoc || docLoading || docError) && (
          <aside
            className="flex w-full max-w-xl shrink-0 flex-col border-l"
            style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
          >
            <div
              className="flex items-center justify-between gap-2 border-b px-4 py-2.5"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
            >
              <div className="min-w-0">
                <div className="truncate text-xs font-semibold">
                  {activeDoc ? activeDoc.title : '文档预览'}
                </div>
                {activeDoc && (
                  <div className="font-mono-tabular truncate text-[10.5px]" style={{ color: 'var(--ab-muted)' }}>
                    {activeDoc.kind}:{activeDoc.rel_path} · {formatBytesCompact(activeDoc.size_bytes)}
                  </div>
                )}
              </div>
              <button
                type="button"
                onClick={() => {
                  setActiveDoc(null)
                  setDocError(null)
                }}
                aria-label="关闭文档预览"
                className="inline-flex h-6 w-6 items-center justify-center rounded border"
                style={{
                  borderColor: 'var(--ab-control)',
                  background: 'var(--ab-surface)',
                  color: 'var(--ab-muted)',
                }}
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
            <div className="flex-1 overflow-y-auto px-5 py-4">
              {docLoading ? (
                <div className="text-xs" style={{ color: 'var(--ab-muted)' }}>
                  正在加载只读文档…
                </div>
              ) : docError ? (
                <div className="text-xs" style={{ color: 'var(--ab-negative)' }}>
                  {docError}
                </div>
              ) : activeDoc ? (
                <MarkdownView content={activeDoc.content} />
              ) : null}
            </div>
          </aside>
        )}
      </div>
    </div>
  )
}
