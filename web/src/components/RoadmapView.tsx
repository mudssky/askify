import {
  AlertTriangle,
  Archive,
  ArrowUpRight,
  BookOpen,
  Calendar,
  ChevronDown,
  ChevronRight,
  Columns3,
  ExternalLink,
  FileText,
  Flag,
  FolderGit2,
  Map as MapIcon,
  PanelLeft,
  Search,
  Tag,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import type {
  RoadmapLayoutMode,
  WorkspaceRoadmap,
  WorkspaceRoadmapMilestone,
  WorkspaceTaskNode,
} from '../lib/types'
import {
  countRoadmapMilestones,
  filterRoadmaps,
  formatTaskTimestamp,
  getRoadmapStatusMeta,
  getRoadmapUniqueKey,
  getSourceDisplayLabel,
  getTaskUniqueKey,
  isSafeExternalUrl,
  TASK_STATUS_LABEL_MAP,
} from '../lib/workspace'
import { MarkdownView } from './MarkdownView'

interface RoadmapViewProps {
  roadmaps: WorkspaceRoadmap[]
  layout: RoadmapLayoutMode
  onLayoutChange: (next: RoadmapLayoutMode) => void
  inAggregateMode: boolean
  isExternalPartition: boolean
  activeTaskKey?: string
  onOpenTask: (task: WorkspaceTaskNode, initialDocPath?: string) => void
  onOpenRoadmapDoc: (roadmap: WorkspaceRoadmap) => void
  onJumpToMilestoneTasks: (roadmap: WorkspaceRoadmap, milestone: WorkspaceRoadmapMilestone) => void
}

function sourcePillColors(sourceKind?: string): { bg: string; fg: string } {
  switch ((sourceKind ?? '').trim().toLowerCase()) {
    case 'gitlab':
      return { bg: 'var(--askify-warning-bg)', fg: 'var(--askify-warning)' }
    case 'gitea':
      return { bg: 'var(--askify-positive-bg)', fg: 'var(--askify-positive)' }
    case 'github':
      return { bg: 'var(--askify-accent-soft)', fg: 'var(--askify-accent)' }
    case 'fernflow':
    default:
      return { bg: 'var(--askify-accent-soft)', fg: 'var(--askify-accent)' }
  }
}

function taskStatusColors(status: string): { bg: string; fg: string } {
  switch (status.trim().toLowerCase()) {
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

function shortDocName(docPath: string, taskRelDir?: string): string {
  if (taskRelDir && docPath.startsWith(`${taskRelDir}/`)) {
    return docPath.slice(taskRelDir.length + 1)
  }
  return docPath.split('/').pop() ?? docPath
}

function calcProgressPercent(completed: number, total: number): number {
  if (total <= 0) {
    return 0
  }
  return Math.min(100, Math.max(0, Math.round((completed / total) * 100)))
}

function pickDefaultSelection(
  roadmaps: readonly WorkspaceRoadmap[],
): { rmKey: string; msId: string } | null {
  let fallbackNonBaseline: { rmKey: string; msId: string } | null = null
  let fallbackAny: { rmKey: string; msId: string } | null = null

  for (const rm of roadmaps) {
    const rmKey = getRoadmapUniqueKey(rm)
    for (const ms of rm.milestones ?? []) {
      if (!fallbackAny) {
        fallbackAny = { rmKey, msId: ms.id }
      }
      if (!ms.is_baseline) {
        if (!fallbackNonBaseline) {
          fallbackNonBaseline = { rmKey, msId: ms.id }
        }
        const st = (ms.status ?? '').trim().toLowerCase()
        if (st === 'active' || st === 'in_progress' || ms.in_progress_tasks > 0) {
          return { rmKey, msId: ms.id }
        }
      }
    }
  }
  return fallbackNonBaseline ?? fallbackAny
}

/**
 * 工作区路线图（Roadmap）统一只读视图：
 * - 统一渲染本地 FernFlow roadmap-v1 路线图与外部平台（GitLab / Gitea / GitHub）Milestone 自动投影；
 * - 默认采用「方案 C · 左栏里程碑大纲 + 右栏工作台」，支持右上角一键切换为「方案 B · 横向多列看板」；
 * - 所有任务卡片点击复用 WorkspaceView 现有文档抽屉，每个里程碑支持一键跳转「任务看板」按里程碑自动筛选。
 */
export function RoadmapView({
  roadmaps,
  layout,
  onLayoutChange,
  inAggregateMode,
  isExternalPartition,
  activeTaskKey,
  onOpenTask,
  onOpenRoadmapDoc,
  onJumpToMilestoneTasks,
}: RoadmapViewProps) {
  const [sourceFilter, setSourceFilter] = useState<string>('all')
  const [showBaseline, setShowBaseline] = useState<boolean>(true)
  const [query, setQuery] = useState<string>('')
  const [selectedRef, setSelectedRef] = useState<{ rmKey: string; msId: string } | null>(null)
  const [boardRoadmapKey, setBoardRoadmapKey] = useState<string>('')
  const [expandedBoardNotes, setExpandedBoardNotes] = useState<Record<string, boolean>>({})

  const availableSources = useMemo(() => {
    const counts = new Map<string, number>()
    for (const rm of roadmaps) {
      const src = (rm.source_kind ?? (rm.projected ? 'external' : 'fernflow')).trim().toLowerCase()
      counts.set(src, (counts.get(src) ?? 0) + 1)
    }
    return Array.from(counts.entries())
      .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      .map(([value, count]) => ({ value, count }))
  }, [roadmaps])

  const hasAnyBaseline = useMemo(
    () => roadmaps.some((rm) => (rm.milestones ?? []).some((ms) => Boolean(ms.is_baseline))),
    [roadmaps],
  )

  // 当可用来源变化且已选来源失效时自动回退到全部来源
  useEffect(() => {
    if (sourceFilter !== 'all' && !availableSources.some((item) => item.value === sourceFilter)) {
      setSourceFilter('all')
    }
  }, [availableSources, sourceFilter])

  const filteredRoadmaps = useMemo(
    () =>
      filterRoadmaps(roadmaps, {
        source: sourceFilter,
        showBaseline,
        query,
      }),
    [roadmaps, sourceFilter, showBaseline, query],
  )

  // 保持方案 C 选中的里程碑始终有效
  useEffect(() => {
    if (filteredRoadmaps.length === 0) {
      setSelectedRef(null)
      return
    }
    if (selectedRef) {
      const rm = filteredRoadmaps.find((r) => getRoadmapUniqueKey(r) === selectedRef.rmKey)
      if (rm && rm.milestones.some((m) => m.id === selectedRef.msId)) {
        return
      }
    }
    setSelectedRef(pickDefaultSelection(filteredRoadmaps))
  }, [filteredRoadmaps, selectedRef])

  // 保持方案 B 选中的路线图始终有效
  useEffect(() => {
    if (filteredRoadmaps.length === 0) {
      setBoardRoadmapKey('')
      return
    }
    if (
      boardRoadmapKey &&
      filteredRoadmaps.some((r) => getRoadmapUniqueKey(r) === boardRoadmapKey)
    ) {
      return
    }
    const preferredKey = selectedRef?.rmKey
    if (preferredKey && filteredRoadmaps.some((r) => getRoadmapUniqueKey(r) === preferredKey)) {
      setBoardRoadmapKey(preferredKey)
      return
    }
    setBoardRoadmapKey(getRoadmapUniqueKey(filteredRoadmaps[0]))
  }, [filteredRoadmaps, boardRoadmapKey, selectedRef])

  const selectedPair = useMemo(() => {
    if (!selectedRef) {
      return null
    }
    const rm = filteredRoadmaps.find((r) => getRoadmapUniqueKey(r) === selectedRef.rmKey)
    if (!rm) {
      return null
    }
    const ms = rm.milestones.find((m) => m.id === selectedRef.msId)
    if (!ms) {
      return null
    }
    return { roadmap: rm, milestone: ms }
  }, [filteredRoadmaps, selectedRef])

  const boardActiveRoadmap = useMemo(() => {
    if (filteredRoadmaps.length === 0) {
      return null
    }
    return (
      filteredRoadmaps.find((r) => getRoadmapUniqueKey(r) === boardRoadmapKey) ??
      filteredRoadmaps[0]
    )
  }, [filteredRoadmaps, boardRoadmapKey])

  const summaryStats = useMemo(() => {
    let totalTasks = 0
    let completedTasks = 0
    for (const rm of filteredRoadmaps) {
      for (const ms of rm.milestones ?? []) {
        totalTasks += ms.total_tasks
        completedTasks += ms.completed_tasks
      }
    }
    return {
      roadmaps: filteredRoadmaps.length,
      milestones: countRoadmapMilestones(filteredRoadmaps),
      totalTasks,
      completedTasks,
    }
  }, [filteredRoadmaps])

  const hasFilters = sourceFilter !== 'all' || !showBaseline || query.trim() !== ''

  const renderSourceChip = (rm: WorkspaceRoadmap) => {
    const src = (rm.source_kind ?? (rm.projected ? 'external' : 'fernflow')).trim().toLowerCase()
    const colors = sourcePillColors(src)
    const label = rm.projected
      ? `${getSourceDisplayLabel(src)} 自动投影`
      : `${getSourceDisplayLabel(src)} 本地`
    return (
      <span
        className="font-mono-tabular inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[0.72rem] font-medium"
        style={{ background: colors.bg, color: colors.fg }}
      >
        {label}
      </span>
    )
  }

  const renderExternalUrlLink = (url?: string, label = '原链接') => {
    if (!isSafeExternalUrl(url)) {
      return null
    }
    return (
      <a
        href={url}
        target="_blank"
        rel="noopener noreferrer"
        onClick={(e) => e.stopPropagation()}
        className="inline-flex h-7 shrink-0 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
        style={{
          borderColor: 'var(--askify-control)',
          background: 'var(--askify-surface)',
          color: 'var(--askify-accent)',
        }}
      >
        <ExternalLink className="h-3 w-3" />
        <span>{label}</span>
      </a>
    )
  }

  if (roadmaps.length === 0) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-2.5 px-6 text-center">
        <MapIcon className="h-7 w-7" style={{ color: 'var(--askify-muted)' }} />
        <div className="text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
          {isExternalPartition
            ? '当前外部任务源暂无 Milestone 里程碑'
            : '当前工作区暂无路线图（Roadmap）'}
        </div>
        <p className="max-w-lg text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
          {isExternalPartition
            ? '当 GitLab / Gitea / GitHub 工单关联了 Milestone 里程碑并同步后，系统会自动按里程碑投影为只读路线图；点击任意里程碑还可一键回到任务看板筛选。'
            : '老版 .trellis 仓库或尚未创建路线图的 FernFlow 仓库默认不展示空架子。可在目标仓库通过 FernFlow 创建 .fernflow/roadmaps/<slug>/roadmap.json 后增量同步查看。'}
        </p>
      </div>
    )
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* 顶部工具栏：来源筛选 + 基线开关 + 搜索 + 方案 C(大纲) / 方案 B(看板) 切换 */}
      <div
        className="askify-density-pad flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        <div className="flex flex-wrap items-center gap-2">
          {availableSources.length > 1 && (
            <div
              className="inline-flex items-center rounded-md border p-0.5 text-xs"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <button
                type="button"
                onClick={() => setSourceFilter('all')}
                className="rounded px-2 py-0.5 text-xs transition-colors"
                style={{
                  background: sourceFilter === 'all' ? 'var(--askify-accent-soft)' : 'transparent',
                  color: sourceFilter === 'all' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                  fontWeight: sourceFilter === 'all' ? 600 : 400,
                }}
              >
                全部来源
              </button>
              {availableSources.map((src) => {
                const active = sourceFilter === src.value
                return (
                  <button
                    key={src.value}
                    type="button"
                    onClick={() => setSourceFilter(src.value)}
                    className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs transition-colors"
                    style={{
                      background: active ? 'var(--askify-accent-soft)' : 'transparent',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    <span>{getSourceDisplayLabel(src.value)}</span>
                    <span className="font-mono-tabular text-[0.72rem] opacity-75">{src.count}</span>
                  </button>
                )
              })}
            </div>
          )}

          {hasAnyBaseline && (
            <button
              type="button"
              onClick={() => setShowBaseline((prev) => !prev)}
              className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs transition-colors"
              style={{
                borderColor: showBaseline ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: showBaseline ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                color: showBaseline ? 'var(--askify-accent)' : 'var(--askify-muted)',
                fontWeight: showBaseline ? 600 : 400,
              }}
              title="切换是否显示仅含已归档交付物的历史只读基线里程碑"
            >
              <Archive className="h-3 w-3" />
              <span>含已交付基线</span>
            </button>
          )}

          <span
            className="font-mono-tabular text-[0.79rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            {summaryStats.roadmaps} 条路线图 · {summaryStats.milestones} 个里程碑 · 进度{' '}
            {summaryStats.completedTasks}/{summaryStats.totalTasks}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-56">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
              style={{ color: 'var(--askify-muted)' }}
            />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="过滤里程碑、版本、任务、#Issue…"
              className="h-7 w-full rounded-md border pl-8 pr-2.5 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            />
          </div>

          <div
            className="inline-flex items-center rounded-md border p-0.5 text-xs"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            role="group"
            aria-label="路线图布局切换"
          >
            <button
              type="button"
              onClick={() => onLayoutChange('split')}
              className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs transition-colors"
              style={{
                background: layout === 'split' ? 'var(--askify-accent-soft)' : 'transparent',
                color: layout === 'split' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                fontWeight: layout === 'split' ? 600 : 400,
              }}
              title="左栏大纲 + 右栏工作台（默认，适合阅读里程碑文档与任务详情）"
            >
              <PanelLeft className="h-3.5 w-3.5" />
              <span>大纲</span>
            </button>
            <button
              type="button"
              onClick={() => onLayoutChange('board')}
              className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs transition-colors"
              style={{
                background: layout === 'board' ? 'var(--askify-accent-soft)' : 'transparent',
                color: layout === 'board' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                fontWeight: layout === 'board' ? 600 : 400,
              }}
              title="横向多列里程碑看板（适合跨版本一览全局分布）"
            >
              <Columns3 className="h-3.5 w-3.5" />
              <span>看板</span>
            </button>
          </div>
        </div>
      </div>

      {/* 无匹配结果兜底 */}
      {filteredRoadmaps.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2.5 px-6 text-center">
          <div className="text-sm font-medium" style={{ color: 'var(--askify-text)' }}>
            没有匹配当前筛选条件的里程碑
          </div>
          <p className="text-xs" style={{ color: 'var(--askify-muted)' }}>
            可尝试放宽关键词，或重新开启「含已交付基线」查看历史版本。
          </p>
          {hasFilters && (
            <button
              type="button"
              onClick={() => {
                setSourceFilter('all')
                setShowBaseline(true)
                setQuery('')
              }}
              className="inline-flex items-center gap-1 rounded-md border px-3 py-1 text-xs transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-accent)',
              }}
            >
              <X className="h-3 w-3" />
              <span>重置筛选</span>
            </button>
          )}
        </div>
      ) : layout === 'split' ? (
        /* 方案 C（默认）：左栏里程碑大纲 + 右栏工作台 */
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden lg:flex-row">
          {/* 左栏里程碑大纲 */}
          <aside
            className="max-h-64 shrink-0 overflow-y-auto border-b lg:max-h-none lg:w-[300px] lg:border-b-0 lg:border-r xl:w-[332px]"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
          >
            <div className="divide-y" style={{ borderColor: 'var(--askify-border)' }}>
              {filteredRoadmaps.map((rm) => {
                const rmKey = getRoadmapUniqueKey(rm)
                const rmPct = calcProgressPercent(rm.completed_tasks, rm.total_tasks)
                return (
                  <section key={rmKey} className="py-2.5">
                    <div className="px-3 pb-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        {renderSourceChip(rm)}
                        {inAggregateMode && rm.workspace_name && (
                          <span
                            className="font-mono-tabular inline-flex max-w-[140px] items-center gap-1 truncate rounded border px-1.5 py-0.5 text-[0.7rem]"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            <FolderGit2 className="h-2.5 w-2.5 shrink-0" />
                            <span className="truncate">{rm.workspace_name}</span>
                          </span>
                        )}
                      </div>
                      <div className="mt-1.5 flex items-start justify-between gap-2">
                        <div
                          className="text-[0.86rem] font-semibold leading-snug"
                          style={{ color: 'var(--askify-text)' }}
                        >
                          {rm.title}
                        </div>
                        {rm.doc_path && (
                          <button
                            type="button"
                            onClick={() => onOpenRoadmapDoc(rm)}
                            title="打开完整 roadmap.md"
                            className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded border transition-opacity hover:opacity-85"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-accent)',
                            }}
                          >
                            <BookOpen className="h-3 w-3" />
                          </button>
                        )}
                      </div>
                      <div className="mt-1.5 flex items-center gap-2">
                        <div
                          className="h-1 flex-1 overflow-hidden rounded-full"
                          style={{ background: 'var(--askify-border)' }}
                        >
                          <div
                            className="h-full rounded-full"
                            style={{
                              width: `${rmPct}%`,
                              background:
                                rmPct === 100 ? 'var(--askify-positive)' : 'var(--askify-accent)',
                            }}
                          />
                        </div>
                        <span
                          className="font-mono-tabular text-[0.72rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {rm.completed_tasks}/{rm.total_tasks} ({rmPct}%)
                        </span>
                      </div>
                    </div>

                    <div className="space-y-0.5 px-2">
                      {rm.milestones.map((ms) => {
                        const active = selectedRef?.rmKey === rmKey && selectedRef?.msId === ms.id
                        const stMeta = getRoadmapStatusMeta(ms.status)
                        const msPct = calcProgressPercent(ms.completed_tasks, ms.total_tasks)
                        return (
                          <button
                            key={ms.id}
                            type="button"
                            onClick={() => setSelectedRef({ rmKey, msId: ms.id })}
                            className="flex w-full flex-col gap-1 rounded-lg border px-2.5 py-2 text-left transition-colors"
                            style={{
                              borderColor: active ? 'var(--askify-accent)' : 'transparent',
                              background: active ? 'var(--askify-surface)' : 'transparent',
                            }}
                          >
                            <div className="flex items-start justify-between gap-1.5">
                              <div className="min-w-0 flex-1">
                                <div className="flex flex-wrap items-center gap-1">
                                  {ms.target_version && (
                                    <span
                                      className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.7rem] font-semibold"
                                      style={{
                                        background: active
                                          ? 'var(--askify-accent-soft)'
                                          : 'var(--askify-surface)',
                                        color: active
                                          ? 'var(--askify-accent)'
                                          : 'var(--askify-text)',
                                      }}
                                    >
                                      {ms.target_version}
                                    </span>
                                  )}
                                  {ms.is_baseline && (
                                    <span
                                      className="rounded px-1 py-0.5 text-[0.68rem]"
                                      style={{
                                        background: 'var(--askify-surface)',
                                        color: 'var(--askify-muted)',
                                      }}
                                    >
                                      只读基线
                                    </span>
                                  )}
                                  {(ms.effective_checkpoint === 'required' ||
                                    ms.checkpoint === 'review' ||
                                    ms.checkpoint === 'required') && (
                                    <span
                                      title="含阶段验收门禁（checkpoint: review）"
                                      style={{ color: 'var(--askify-warning)' }}
                                    >
                                      <Flag className="h-3 w-3" />
                                    </span>
                                  )}
                                </div>
                                <div
                                  className="mt-0.5 line-clamp-2 text-xs font-medium leading-snug"
                                  style={{ color: 'var(--askify-text)' }}
                                >
                                  {ms.title}
                                </div>
                              </div>
                            </div>

                            <div className="flex items-center justify-between gap-2 pt-0.5">
                              <span
                                className="rounded-full px-1.5 py-0.5 text-[0.68rem] font-medium"
                                style={{ background: stMeta.bg, color: stMeta.fg }}
                              >
                                {stMeta.label}
                              </span>
                              <div className="flex items-center gap-1.5">
                                <div
                                  className="h-1 w-14 overflow-hidden rounded-full"
                                  style={{ background: 'var(--askify-border)' }}
                                >
                                  <div
                                    className="h-full rounded-full"
                                    style={{
                                      width: `${msPct}%`,
                                      background:
                                        msPct === 100
                                          ? 'var(--askify-positive)'
                                          : 'var(--askify-accent)',
                                    }}
                                  />
                                </div>
                                <span
                                  className="font-mono-tabular text-[0.72rem]"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  {ms.completed_tasks}/{ms.total_tasks}
                                </span>
                              </div>
                            </div>
                          </button>
                        )
                      })}
                    </div>
                  </section>
                )
              })}
            </div>
          </aside>

          {/* 右栏里程碑详情工作台 */}
          <div className="min-w-0 flex-1 overflow-y-auto px-5 py-4">
            {selectedPair ? (
              <div className="mx-auto max-w-5xl space-y-4">
                {(() => {
                  const { roadmap: rm, milestone: ms } = selectedPair
                  const stMeta = getRoadmapStatusMeta(ms.status)
                  const msPct = calcProgressPercent(ms.completed_tasks, ms.total_tasks)
                  const extUrl = ms.external_ref?.url || rm.external_ref?.url
                  const tasks = ms.resolved_tasks ?? []
                  const missing = ms.missing_tasks ?? []

                  return (
                    <>
                      {/* 里程碑摘要头卡片 */}
                      <section
                        className="rounded-xl border p-4"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                        }}
                      >
                        <div className="flex flex-wrap items-start justify-between gap-3">
                          <div className="min-w-0 flex-1 space-y-1.5">
                            <div className="flex flex-wrap items-center gap-1.5 text-xs">
                              {renderSourceChip(rm)}
                              <span style={{ color: 'var(--askify-muted)' }}>{rm.title}</span>
                              {rm.naming && (
                                <span
                                  className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
                                  style={{
                                    borderColor: 'var(--askify-border)',
                                    background: 'var(--askify-raised)',
                                    color: 'var(--askify-muted)',
                                  }}
                                >
                                  naming: {rm.naming}
                                </span>
                              )}
                              {inAggregateMode && rm.workspace_name && (
                                <span
                                  className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.72rem]"
                                  style={{
                                    borderColor: 'var(--askify-border)',
                                    background: 'var(--askify-raised)',
                                    color: 'var(--askify-accent)',
                                  }}
                                >
                                  <FolderGit2 className="h-2.5 w-2.5" />
                                  <span>{rm.workspace_name}</span>
                                </span>
                              )}
                            </div>

                            <div className="flex flex-wrap items-center gap-2">
                              {ms.target_version && (
                                <span
                                  className="font-mono-tabular rounded-md px-2 py-0.5 text-xs font-semibold"
                                  style={{
                                    background: 'var(--askify-accent-soft)',
                                    color: 'var(--askify-accent)',
                                  }}
                                >
                                  {ms.target_version}
                                </span>
                              )}
                              <h2
                                className="text-base font-semibold leading-snug"
                                style={{ color: 'var(--askify-text)' }}
                              >
                                {ms.title}
                              </h2>
                              <span
                                className="rounded-full px-2 py-0.5 text-[0.75rem] font-medium"
                                style={{ background: stMeta.bg, color: stMeta.fg }}
                              >
                                {stMeta.label}
                              </span>
                              {ms.is_baseline && (
                                <span
                                  className="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[0.72rem]"
                                  style={{
                                    borderColor: 'var(--askify-border)',
                                    background: 'var(--askify-raised)',
                                    color: 'var(--askify-muted)',
                                  }}
                                >
                                  <Archive className="h-2.5 w-2.5" />
                                  <span>历史只读基线</span>
                                </span>
                              )}
                              {(ms.effective_checkpoint === 'required' ||
                                ms.checkpoint === 'review' ||
                                ms.checkpoint === 'required') && (
                                <span
                                  className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[0.72rem] font-medium"
                                  style={{
                                    background: 'var(--askify-warning-bg)',
                                    color: 'var(--askify-warning)',
                                  }}
                                >
                                  <Flag className="h-2.5 w-2.5" />
                                  <span>阶段验收门禁</span>
                                </span>
                              )}
                              {ms.due_date && (
                                <span
                                  className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.72rem]"
                                  style={{
                                    borderColor: 'var(--askify-border)',
                                    background: 'var(--askify-raised)',
                                    color: 'var(--askify-muted)',
                                  }}
                                >
                                  <Calendar className="h-2.5 w-2.5" />
                                  <span>截止 {ms.due_date}</span>
                                </span>
                              )}
                            </div>
                          </div>

                          <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => onJumpToMilestoneTasks(rm, ms)}
                              className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-opacity hover:opacity-85"
                              style={{
                                borderColor: 'var(--askify-accent)',
                                background: 'var(--askify-accent-soft)',
                                color: 'var(--askify-accent)',
                              }}
                              title="切换到任务看板并自动按此里程碑筛选"
                            >
                              <span>在任务看板查看</span>
                              <ArrowUpRight className="h-3.5 w-3.5" />
                            </button>
                            {rm.doc_path && (
                              <button
                                type="button"
                                onClick={() => onOpenRoadmapDoc(rm)}
                                className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-opacity hover:opacity-85"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-surface)',
                                  color: 'var(--askify-text)',
                                }}
                              >
                                <BookOpen className="h-3.5 w-3.5" />
                                <span>完整 roadmap.md</span>
                              </button>
                            )}
                            {renderExternalUrlLink(extUrl)}
                          </div>
                        </div>

                        {/* 进度条与统计 */}
                        <div className="mt-3 space-y-1.5">
                          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                            <span
                              className="font-mono-tabular"
                              style={{ color: 'var(--askify-text)' }}
                            >
                              完成进度：<strong>{ms.completed_tasks}</strong> / {ms.total_tasks} (
                              {msPct}%)
                            </span>
                            <div
                              className="font-mono-tabular flex flex-wrap items-center gap-3 text-[0.79rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {ms.in_progress_tasks > 0 && (
                                <span style={{ color: 'var(--askify-accent)' }}>
                                  进行中 {ms.in_progress_tasks}
                                </span>
                              )}
                              {ms.archived_tasks > 0 && <span>已归档 {ms.archived_tasks}</span>}
                              {ms.id && <span>id: {ms.id}</span>}
                            </div>
                          </div>
                          <div
                            className="h-1.5 w-full overflow-hidden rounded-full"
                            style={{ background: 'var(--askify-border)' }}
                          >
                            <div
                              className="h-full rounded-full transition-[width] duration-200"
                              style={{
                                width: `${msPct}%`,
                                background:
                                  msPct === 100 ? 'var(--askify-positive)' : 'var(--askify-accent)',
                              }}
                            />
                          </div>
                        </div>

                        {(ms.acceptance || ms.description) && (
                          <div
                            className="mt-3 rounded-lg border px-3 py-2 text-xs leading-relaxed"
                            style={{
                              borderColor: 'var(--askify-rule)',
                              background: 'var(--askify-raised)',
                              color: 'var(--askify-text)',
                            }}
                          >
                            {ms.acceptance && (
                              <div>
                                <span
                                  className="mr-1.5 font-semibold"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  验收标准：
                                </span>
                                <span>{ms.acceptance}</span>
                              </div>
                            )}
                            {ms.description && (
                              <div className={ms.acceptance ? 'mt-1' : ''}>{ms.description}</div>
                            )}
                          </div>
                        )}
                      </section>

                      {/* 缺失任务告警 */}
                      {missing.length > 0 && (
                        <div
                          className="flex items-start gap-2 rounded-xl border px-3.5 py-2.5 text-xs"
                          style={{
                            borderColor: 'var(--askify-warning)',
                            background: 'var(--askify-warning-bg)',
                            color: 'var(--askify-warning)',
                          }}
                        >
                          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                          <div className="min-w-0 flex-1">
                            <span className="font-semibold">
                              存在 {missing.length} 条未解析的任务引用：
                            </span>
                            <span className="font-mono-tabular">{missing.join(', ')}</span>
                          </div>
                        </div>
                      )}

                      {/* roadmap.md 对应里程碑章节正文 */}
                      {ms.doc_section && (
                        <section
                          className="rounded-xl border"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                          }}
                        >
                          <div
                            className="flex items-center justify-between gap-2 border-b px-4 py-2 text-xs"
                            style={{
                              borderColor: 'var(--askify-rule)',
                              background: 'var(--askify-raised)',
                            }}
                          >
                            <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                              里程碑说明（roadmap.md · ## {ms.id}）
                            </span>
                            {rm.doc_path && (
                              <button
                                type="button"
                                onClick={() => onOpenRoadmapDoc(rm)}
                                className="text-[0.78rem] transition-opacity hover:opacity-80"
                                style={{ color: 'var(--askify-accent)' }}
                              >
                                在抽屉展开全文 →
                              </button>
                            )}
                          </div>
                          <div className="px-4 py-3 text-sm">
                            <MarkdownView content={ms.doc_section} />
                          </div>
                        </section>
                      )}

                      {/* 里程碑挂载任务列表 */}
                      <section
                        className="rounded-xl border"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                        }}
                      >
                        <div
                          className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5 text-xs"
                          style={{ borderColor: 'var(--askify-rule)' }}
                        >
                          <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                            关联任务（{tasks.length}）
                          </span>
                          <span style={{ color: 'var(--askify-muted)' }}>
                            点击任意任务或文档芯片在右侧抽屉查看全文
                          </span>
                        </div>

                        {tasks.length === 0 ? (
                          <div
                            className="py-10 text-center text-xs"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            该里程碑下暂无可展示的匹配任务
                          </div>
                        ) : (
                          <div className="divide-y" style={{ borderColor: 'var(--askify-rule)' }}>
                            {tasks.map((task) => {
                              const taskKey = getTaskUniqueKey(task)
                              const selected = Boolean(activeTaskKey && activeTaskKey === taskKey)
                              const tColors = taskStatusColors(task.status)
                              const docs = task.docs ?? []
                              return (
                                <div
                                  key={taskKey}
                                  onClick={() => onOpenTask(task)}
                                  className="cursor-pointer space-y-1.5 px-4 py-3 transition-colors hover:opacity-95"
                                  style={{
                                    background: selected
                                      ? 'var(--askify-accent-soft)'
                                      : 'transparent',
                                  }}
                                >
                                  <div className="flex flex-wrap items-center justify-between gap-2">
                                    <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                                      <span
                                        className="rounded-full px-2 py-0.5 text-[0.75rem] font-medium"
                                        style={{
                                          background: tColors.bg,
                                          color: tColors.fg,
                                        }}
                                      >
                                        {TASK_STATUS_LABEL_MAP[task.status.toLowerCase()] ??
                                          task.status}
                                      </span>
                                      {task.priority && (
                                        <span
                                          className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem] font-semibold"
                                          style={{
                                            borderColor: 'var(--askify-border)',
                                            background: 'var(--askify-raised)',
                                            color:
                                              task.priority === 'P0'
                                                ? 'var(--askify-negative)'
                                                : 'var(--askify-text)',
                                          }}
                                        >
                                          {task.priority}
                                        </span>
                                      )}
                                      {task.archived && (
                                        <span
                                          className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.72rem]"
                                          style={{
                                            borderColor: 'var(--askify-border)',
                                            background: 'var(--askify-raised)',
                                            color: 'var(--askify-muted)',
                                          }}
                                        >
                                          <Archive className="h-2.5 w-2.5" />
                                          <span>已归档 {task.archive_month || ''}</span>
                                        </span>
                                      )}
                                      {(task.effective_checkpoint === 'required' ||
                                        task.checkpoint === 'review' ||
                                        task.checkpoint === 'required') && (
                                        <span
                                          title="任务级验收门禁（checkpoint: review）"
                                          className="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[0.72rem]"
                                          style={{
                                            background: 'var(--askify-warning-bg)',
                                            color: 'var(--askify-warning)',
                                          }}
                                        >
                                          <Flag className="h-2.5 w-2.5" />
                                          <span>验收</span>
                                        </span>
                                      )}
                                      {task.external_id && (
                                        <span
                                          className="font-mono-tabular text-xs"
                                          style={{ color: 'var(--askify-muted)' }}
                                        >
                                          {task.external_id}
                                        </span>
                                      )}
                                      <span
                                        className="text-[0.94rem] font-medium"
                                        style={{ color: 'var(--askify-text)' }}
                                      >
                                        {task.title}
                                      </span>
                                    </div>
                                    <span
                                      className="font-mono-tabular text-[0.76rem]"
                                      style={{ color: 'var(--askify-muted)' }}
                                    >
                                      {formatTaskTimestamp(
                                        task.completed_at || task.updated_at || task.created_at,
                                      ) || task.dir_name}
                                    </span>
                                  </div>

                                  {task.description && (
                                    <p
                                      className="line-clamp-2 text-xs leading-relaxed"
                                      style={{ color: 'var(--askify-muted)' }}
                                    >
                                      {task.description}
                                    </p>
                                  )}

                                  <div className="flex flex-wrap items-center gap-1.5 pt-0.5 text-[0.75rem]">
                                    <span
                                      className="font-mono-tabular"
                                      style={{ color: 'var(--askify-muted)' }}
                                    >
                                      {task.external_id || task.dir_name}
                                    </span>
                                    {task.assignee && (
                                      <span
                                        className="font-mono-tabular"
                                        style={{ color: 'var(--askify-muted)' }}
                                      >
                                        @{task.assignee}
                                      </span>
                                    )}
                                    {(task.labels ?? []).slice(0, 3).map((lb) => (
                                      <span
                                        key={lb}
                                        className="inline-flex items-center gap-0.5 rounded-full border px-1.5 py-0.5 text-[0.72rem]"
                                        style={{
                                          borderColor: 'var(--askify-border)',
                                          background: 'var(--askify-raised)',
                                          color: 'var(--askify-text)',
                                        }}
                                      >
                                        <Tag className="h-2.5 w-2.5 opacity-70" />
                                        <span>{lb}</span>
                                      </span>
                                    ))}
                                    {isSafeExternalUrl(task.external_url) && (
                                      <a
                                        href={task.external_url}
                                        target="_blank"
                                        rel="noopener noreferrer"
                                        onClick={(e) => e.stopPropagation()}
                                        className="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 transition-opacity hover:opacity-85"
                                        style={{
                                          borderColor: 'var(--askify-control)',
                                          background: 'var(--askify-surface)',
                                          color: 'var(--askify-accent)',
                                        }}
                                      >
                                        <ExternalLink className="h-2.5 w-2.5" />
                                        <span>原链接</span>
                                      </a>
                                    )}
                                    {docs.slice(0, 4).map((docPath) => (
                                      <button
                                        key={docPath}
                                        type="button"
                                        onClick={(e) => {
                                          e.stopPropagation()
                                          onOpenTask(task, docPath)
                                        }}
                                        className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 transition-opacity hover:opacity-85"
                                        style={{
                                          borderColor: 'var(--askify-control)',
                                          background: 'var(--askify-surface)',
                                          color: 'var(--askify-text)',
                                        }}
                                      >
                                        <FileText className="h-2.5 w-2.5" />
                                        <span>
                                          {shortDocName(docPath, task.rel_dir || task.dir_name)}
                                        </span>
                                      </button>
                                    ))}
                                  </div>
                                </div>
                              )
                            })}
                          </div>
                        )}
                      </section>
                    </>
                  )
                })()}
              </div>
            ) : (
              <div
                className="flex h-full items-center justify-center text-xs"
                style={{ color: 'var(--askify-muted)' }}
              >
                请从左侧选择一个里程碑查看详情
              </div>
            )}
          </div>
        </div>
      ) : (
        /* 方案 B：横向多列里程碑看板 */
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {filteredRoadmaps.length > 1 && (
            <div
              className="flex flex-wrap items-center gap-1.5 border-b px-4 py-2 text-xs"
              style={{ borderColor: 'var(--askify-rule)', background: 'var(--askify-surface)' }}
            >
              <span style={{ color: 'var(--askify-muted)' }}>切换路线图：</span>
              {filteredRoadmaps.map((rm) => {
                const rmKey = getRoadmapUniqueKey(rm)
                const active = boardActiveRoadmap
                  ? getRoadmapUniqueKey(boardActiveRoadmap) === rmKey
                  : false
                return (
                  <button
                    key={rmKey}
                    type="button"
                    onClick={() => setBoardRoadmapKey(rmKey)}
                    className="inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors"
                    style={{
                      borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                      background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    <span>{rm.title}</span>
                    <span className="font-mono-tabular text-[0.72rem] opacity-75">
                      {rm.completed_tasks}/{rm.total_tasks}
                    </span>
                  </button>
                )
              })}
            </div>
          )}

          {boardActiveRoadmap && (
            <div className="flex min-h-0 flex-1 flex-col overflow-hidden px-4 py-3">
              {/* 路线图概览条 */}
              <div
                className="mb-3 flex flex-wrap items-center justify-between gap-3 rounded-xl border px-4 py-2.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                <div className="min-w-0 flex-1 space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2">
                    {renderSourceChip(boardActiveRoadmap)}
                    {inAggregateMode && boardActiveRoadmap.workspace_name && (
                      <span
                        className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.72rem]"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        <FolderGit2 className="h-2.5 w-2.5" />
                        <span>{boardActiveRoadmap.workspace_name}</span>
                      </span>
                    )}
                    <h2 className="text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
                      {boardActiveRoadmap.title}
                    </h2>
                    <span
                      className="font-mono-tabular text-xs"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {boardActiveRoadmap.completed_tasks}/{boardActiveRoadmap.total_tasks} (
                      {calcProgressPercent(
                        boardActiveRoadmap.completed_tasks,
                        boardActiveRoadmap.total_tasks,
                      )}
                      %)
                    </span>
                  </div>
                  {boardActiveRoadmap.description && (
                    <p className="line-clamp-1 text-xs" style={{ color: 'var(--askify-muted)' }}>
                      {boardActiveRoadmap.description}
                    </p>
                  )}
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  {boardActiveRoadmap.doc_path && (
                    <button
                      type="button"
                      onClick={() => onOpenRoadmapDoc(boardActiveRoadmap)}
                      className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-opacity hover:opacity-85"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <BookOpen className="h-3.5 w-3.5" />
                      <span>完整 roadmap.md</span>
                    </button>
                  )}
                  {renderExternalUrlLink(boardActiveRoadmap.external_ref?.url)}
                </div>
              </div>

              {/* 横向多列里程碑滚动容器 */}
              <div className="flex min-h-0 flex-1 items-start gap-3.5 overflow-x-auto pb-2">
                {boardActiveRoadmap.milestones.map((ms) => {
                  const stMeta = getRoadmapStatusMeta(ms.status)
                  const msPct = calcProgressPercent(ms.completed_tasks, ms.total_tasks)
                  const noteKey = `${getRoadmapUniqueKey(boardActiveRoadmap)}::${ms.id}`
                  const noteExpanded = Boolean(expandedBoardNotes[noteKey])
                  const hasNote = Boolean(ms.acceptance || ms.description || ms.doc_section)
                  const tasks = ms.resolved_tasks ?? []
                  const missing = ms.missing_tasks ?? []

                  return (
                    <section
                      key={ms.id}
                      className="flex max-h-full w-[320px] shrink-0 flex-col overflow-hidden rounded-xl border xl:w-[348px]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      {/* 列头 */}
                      <div
                        className="shrink-0 space-y-2 border-b p-3"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                        }}
                      >
                        <div className="flex items-start justify-between gap-2">
                          <div className="flex flex-wrap items-center gap-1.5">
                            {ms.target_version && (
                              <span
                                className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.72rem] font-semibold"
                                style={{
                                  background: 'var(--askify-accent-soft)',
                                  color: 'var(--askify-accent)',
                                }}
                              >
                                {ms.target_version}
                              </span>
                            )}
                            <span
                              className="rounded-full px-1.5 py-0.5 text-[0.7rem] font-medium"
                              style={{ background: stMeta.bg, color: stMeta.fg }}
                            >
                              {stMeta.label}
                            </span>
                            {ms.is_baseline && (
                              <span
                                className="rounded px-1.5 py-0.5 text-[0.7rem]"
                                style={{
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-muted)',
                                }}
                              >
                                只读基线
                              </span>
                            )}
                            {(ms.effective_checkpoint === 'required' ||
                              ms.checkpoint === 'review' ||
                              ms.checkpoint === 'required') && (
                              <span title="阶段验收门禁" style={{ color: 'var(--askify-warning)' }}>
                                <Flag className="h-3 w-3" />
                              </span>
                            )}
                          </div>

                          <button
                            type="button"
                            onClick={() => onJumpToMilestoneTasks(boardActiveRoadmap, ms)}
                            title="在任务看板中按此里程碑筛选"
                            className="inline-flex shrink-0 items-center gap-0.5 rounded border px-1.5 py-0.5 text-[0.72rem] transition-opacity hover:opacity-85"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-raised)',
                              color: 'var(--askify-accent)',
                            }}
                          >
                            <span>看板</span>
                            <ArrowUpRight className="h-3 w-3" />
                          </button>
                        </div>

                        <div
                          className="text-[0.9rem] font-semibold leading-snug"
                          style={{ color: 'var(--askify-text)' }}
                        >
                          {ms.title}
                        </div>

                        <div className="flex items-center gap-2">
                          <div
                            className="h-1 flex-1 overflow-hidden rounded-full"
                            style={{ background: 'var(--askify-border)' }}
                          >
                            <div
                              className="h-full rounded-full"
                              style={{
                                width: `${msPct}%`,
                                background:
                                  msPct === 100 ? 'var(--askify-positive)' : 'var(--askify-accent)',
                              }}
                            />
                          </div>
                          <span
                            className="font-mono-tabular text-[0.74rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {ms.completed_tasks}/{ms.total_tasks} ({msPct}%)
                          </span>
                        </div>

                        {hasNote && (
                          <div>
                            <button
                              type="button"
                              onClick={() =>
                                setExpandedBoardNotes((prev) => ({
                                  ...prev,
                                  [noteKey]: !prev[noteKey],
                                }))
                              }
                              className="inline-flex items-center gap-1 text-[0.75rem] transition-opacity hover:opacity-80"
                              style={{ color: 'var(--askify-accent)' }}
                            >
                              {noteExpanded ? (
                                <ChevronDown className="h-3 w-3" />
                              ) : (
                                <ChevronRight className="h-3 w-3" />
                              )}
                              <span>
                                {noteExpanded ? '收起说明与验收标准' : '查看说明与验收标准'}
                              </span>
                            </button>
                            {noteExpanded && (
                              <div
                                className="mt-2 max-h-48 space-y-1.5 overflow-y-auto rounded-lg border p-2 text-xs leading-relaxed"
                                style={{
                                  borderColor: 'var(--askify-rule)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              >
                                {ms.acceptance && (
                                  <div>
                                    <strong style={{ color: 'var(--askify-muted)' }}>验收：</strong>
                                    {ms.acceptance}
                                  </div>
                                )}
                                {ms.description && <div>{ms.description}</div>}
                                {ms.doc_section && (
                                  <div className="pt-1">
                                    <MarkdownView content={ms.doc_section} />
                                  </div>
                                )}
                              </div>
                            )}
                          </div>
                        )}
                      </div>

                      {/* 列内任务卡片列表 */}
                      <div className="min-h-0 flex-1 space-y-2 overflow-y-auto p-2.5">
                        {tasks.length === 0 ? (
                          <div
                            className="py-6 text-center text-xs"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            暂无关联任务
                          </div>
                        ) : (
                          tasks.map((task) => {
                            const taskKey = getTaskUniqueKey(task)
                            const selected = Boolean(activeTaskKey && activeTaskKey === taskKey)
                            const tColors = taskStatusColors(task.status)
                            return (
                              <article
                                key={taskKey}
                                onClick={() => onOpenTask(task)}
                                className="cursor-pointer rounded-lg border p-2.5 transition-colors hover:opacity-95"
                                style={{
                                  borderColor: selected
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-border)',
                                  background: selected
                                    ? 'var(--askify-accent-soft)'
                                    : 'var(--askify-surface)',
                                }}
                              >
                                <div className="flex items-start justify-between gap-2">
                                  <div className="min-w-0 flex-1">
                                    {task.external_id && (
                                      <div
                                        className="font-mono-tabular mb-0.5 truncate text-[0.72rem]"
                                        style={{ color: 'var(--askify-muted)' }}
                                      >
                                        {task.external_id}
                                      </div>
                                    )}
                                    <div
                                      className="text-[0.86rem] font-medium leading-snug"
                                      style={{ color: 'var(--askify-text)' }}
                                    >
                                      {task.title}
                                    </div>
                                  </div>
                                  {task.priority && (
                                    <span
                                      className="font-mono-tabular shrink-0 rounded border px-1.5 py-0.5 text-[0.7rem] font-semibold"
                                      style={{
                                        borderColor: 'var(--askify-border)',
                                        background: 'var(--askify-raised)',
                                        color:
                                          task.priority === 'P0'
                                            ? 'var(--askify-negative)'
                                            : 'var(--askify-text)',
                                      }}
                                    >
                                      {task.priority}
                                    </span>
                                  )}
                                </div>

                                <div className="mt-2 flex flex-wrap items-center gap-1 text-[0.72rem]">
                                  <span
                                    className="rounded-full px-1.5 py-0.5 font-medium"
                                    style={{ background: tColors.bg, color: tColors.fg }}
                                  >
                                    {TASK_STATUS_LABEL_MAP[task.status.toLowerCase()] ??
                                      task.status}
                                  </span>
                                  {task.archived && (
                                    <span
                                      className="rounded px-1.5 py-0.5"
                                      style={{
                                        background: 'var(--askify-raised)',
                                        color: 'var(--askify-muted)',
                                      }}
                                    >
                                      归档
                                    </span>
                                  )}
                                  {(task.effective_checkpoint === 'required' ||
                                    task.checkpoint === 'review' ||
                                    task.checkpoint === 'required') && (
                                    <span
                                      className="inline-flex items-center gap-0.5 rounded px-1 py-0.5"
                                      style={{
                                        background: 'var(--askify-warning-bg)',
                                        color: 'var(--askify-warning)',
                                      }}
                                      title="任务级验收门禁"
                                    >
                                      <Flag className="h-2.5 w-2.5" />
                                    </span>
                                  )}
                                  {(task.labels ?? []).slice(0, 2).map((lb) => (
                                    <span
                                      key={lb}
                                      className="max-w-[110px] truncate rounded-full border px-1.5 py-0.5"
                                      style={{
                                        borderColor: 'var(--askify-border)',
                                        background: 'var(--askify-raised)',
                                        color: 'var(--askify-muted)',
                                      }}
                                    >
                                      {lb}
                                    </span>
                                  ))}
                                </div>
                              </article>
                            )
                          })
                        )}

                        {missing.length > 0 && (
                          <div
                            className="rounded-lg border px-2.5 py-1.5 text-[0.72rem]"
                            style={{
                              borderColor: 'var(--askify-warning)',
                              background: 'var(--askify-warning-bg)',
                              color: 'var(--askify-warning)',
                            }}
                          >
                            缺失引用：{missing.join(', ')}
                          </div>
                        )}
                      </div>
                    </section>
                  )
                })}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
