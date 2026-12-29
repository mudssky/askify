import {
  AlertTriangle,
  Archive,
  ArrowUpRight,
  BookOpen,
  Calendar,
  CheckCircle2,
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
import { useTranslation } from 'react-i18next'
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
  isMilestoneCompleted,
  isRoadmapCompleted,
  isSafeExternalUrl,
  TASK_STATUS_LABEL_MAP,
} from '../lib/workspace'
import { MarkdownView } from './MarkdownView'

const HIDE_COMPLETED_STORAGE_KEY = 'askify:roadmap:hide-completed'

function loadHideCompletedPref(): boolean {
  try {
    return window.localStorage.getItem(HIDE_COMPLETED_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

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
  let fallbackIncomplete: { rmKey: string; msId: string } | null = null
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
        const completed = isMilestoneCompleted(ms)
        if (!completed && !fallbackIncomplete) {
          fallbackIncomplete = { rmKey, msId: ms.id }
        }
        const st = (ms.status ?? '').trim().toLowerCase()
        if (!completed && (st === 'active' || st === 'in_progress' || ms.in_progress_tasks > 0)) {
          return { rmKey, msId: ms.id }
        }
      }
    }
  }
  return fallbackIncomplete ?? fallbackNonBaseline ?? fallbackAny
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
  const { t } = useTranslation()
  const [sourceFilter, setSourceFilter] = useState<string>('all')
  const [showBaseline, setShowBaseline] = useState<boolean>(true)
  const [hideCompleted, setHideCompleted] = useState<boolean>(loadHideCompletedPref)
  const [showCompletedGroup, setShowCompletedGroup] = useState<boolean>(false)
  const [expandedCompletedMilestones, setExpandedCompletedMilestones] = useState<
    Record<string, boolean>
  >({})
  const [query, setQuery] = useState<string>('')
  const [selectedRef, setSelectedRef] = useState<{ rmKey: string; msId: string } | null>(null)
  const [boardRoadmapKey, setBoardRoadmapKey] = useState<string>('')
  const [expandedBoardNotes, setExpandedBoardNotes] = useState<Record<string, boolean>>({})

  useEffect(() => {
    try {
      window.localStorage.setItem(HIDE_COMPLETED_STORAGE_KEY, hideCompleted ? '1' : '0')
    } catch {
      // 忽略隐私模式或禁用存储环境
    }
  }, [hideCompleted])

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

  const hasAnyCompleted = useMemo(
    () =>
      roadmaps.some(
        (rm) =>
          isRoadmapCompleted(rm) || (rm.milestones ?? []).some((ms) => isMilestoneCompleted(ms)),
      ),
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
        hideCompleted,
        query,
      }),
    [roadmaps, sourceFilter, showBaseline, hideCompleted, query],
  )

  const { activeRoadmaps, completedRoadmaps } = useMemo(() => {
    const active: WorkspaceRoadmap[] = []
    const completed: WorkspaceRoadmap[] = []
    for (const rm of filteredRoadmaps) {
      if (isRoadmapCompleted(rm)) {
        completed.push(rm)
      } else {
        active.push(rm)
      }
    }
    return { activeRoadmaps: active, completedRoadmaps: completed }
  }, [filteredRoadmaps])

  // 保持方案 C 选中的里程碑始终有效
  useEffect(() => {
    if (filteredRoadmaps.length === 0) {
      setSelectedRef(null)
      return
    }
    if (selectedRef) {
      const rm = filteredRoadmaps.find((r) => getRoadmapUniqueKey(r) === selectedRef.rmKey)
      if (rm?.milestones.some((m) => m.id === selectedRef.msId)) {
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

  const hasFilters = sourceFilter !== 'all' || !showBaseline || hideCompleted || query.trim() !== ''

  const renderSourceChip = (rm: WorkspaceRoadmap) => {
    const src = (rm.source_kind ?? (rm.projected ? 'external' : 'fernflow')).trim().toLowerCase()
    const colors = sourcePillColors(src)
    const label = rm.projected
      ? t('roadmap.sourceProjected', { source: getSourceDisplayLabel(src) })
      : t('roadmap.sourceLocal', { source: getSourceDisplayLabel(src) })
    return (
      <span
        className="font-mono-tabular inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[0.72rem] font-medium"
        style={{ background: colors.bg, color: colors.fg }}
      >
        {label}
      </span>
    )
  }

  const renderExternalUrlLink = (url?: string, label = t('roadmap.sourceLink')) => {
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
          {isExternalPartition ? t('roadmap.emptyExternalTitle') : t('roadmap.emptyWorkspaceTitle')}
        </div>
        <p className="max-w-lg text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
          {isExternalPartition ? t('roadmap.emptyExternalDesc') : t('roadmap.emptyWorkspaceDesc')}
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
                {t('roadmap.allSources')}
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
              title={t('roadmap.toggleBaselineTitle')}
            >
              <Archive className="h-3 w-3" />
              <span>{t('roadmap.includeBaseline')}</span>
            </button>
          )}

          {hasAnyCompleted && (
            <button
              type="button"
              onClick={() => setHideCompleted((prev) => !prev)}
              className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs transition-colors"
              style={{
                borderColor: hideCompleted ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: hideCompleted ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                color: hideCompleted ? 'var(--askify-accent)' : 'var(--askify-muted)',
                fontWeight: hideCompleted ? 600 : 400,
              }}
              title={t('roadmap.toggleHideCompletedTitle')}
            >
              <CheckCircle2 className="h-3 w-3" />
              <span>{t('roadmap.hideCompleted')}</span>
            </button>
          )}

          <span
            className="font-mono-tabular text-[0.79rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('roadmap.summaryStats', {
              roadmaps: summaryStats.roadmaps,
              milestones: summaryStats.milestones,
              completed: summaryStats.completedTasks,
              total: summaryStats.totalTasks,
            })}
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
              placeholder={t('roadmap.filterPlaceholder')}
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
            aria-label={t('roadmap.layoutSwitchAria')}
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
              title={t('roadmap.layoutSplitTitle')}
            >
              <PanelLeft className="h-3.5 w-3.5" />
              <span>{t('roadmap.layoutSplit')}</span>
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
              title={t('roadmap.layoutBoardTitle')}
            >
              <Columns3 className="h-3.5 w-3.5" />
              <span>{t('roadmap.layoutBoard')}</span>
            </button>
          </div>
        </div>
      </div>

      {/* 无匹配结果兜底 */}
      {filteredRoadmaps.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-2.5 px-6 text-center">
          <div className="text-sm font-medium" style={{ color: 'var(--askify-text)' }}>
            {t('roadmap.noMatchTitle')}
          </div>
          <p className="text-xs" style={{ color: 'var(--askify-muted)' }}>
            {t('roadmap.noMatchDesc')}
          </p>
          {hasFilters && (
            <button
              type="button"
              onClick={() => {
                setSourceFilter('all')
                setShowBaseline(true)
                setHideCompleted(false)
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
              <span>{t('roadmap.resetFilters')}</span>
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
              {(() => {
                const hasQuery = query.trim() !== ''
                const renderRoadmapSection = (rm: WorkspaceRoadmap) => {
                  const rmKey = getRoadmapUniqueKey(rm)
                  const rmPct = calcProgressPercent(rm.completed_tasks, rm.total_tasks)
                  const rmDone = isRoadmapCompleted(rm)
                  const completedMsCount = rm.milestones.filter((ms) =>
                    isMilestoneCompleted(ms),
                  ).length
                  const incompleteMsCount = rm.milestones.length - completedMsCount
                  const canCollapseCompletedMs =
                    !rmDone && !hasQuery && completedMsCount > 0 && incompleteMsCount > 0
                  const selectedIsCompletedInRm =
                    selectedRef?.rmKey === rmKey &&
                    rm.milestones.some(
                      (ms) => ms.id === selectedRef.msId && isMilestoneCompleted(ms),
                    )
                  const completedMsExpanded =
                    !canCollapseCompletedMs ||
                    Boolean(expandedCompletedMilestones[rmKey]) ||
                    selectedIsCompletedInRm
                  const visibleMilestones = completedMsExpanded
                    ? rm.milestones
                    : rm.milestones.filter((ms) => !isMilestoneCompleted(ms))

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
                              title={t('roadmap.openFullDocTitle')}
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
                        {canCollapseCompletedMs && (
                          <button
                            type="button"
                            onClick={() =>
                              setExpandedCompletedMilestones((prev) => ({
                                ...prev,
                                [rmKey]: !completedMsExpanded,
                              }))
                            }
                            className="mb-1 flex w-full items-center gap-1.5 rounded-md border border-dashed px-2.5 py-1.5 text-left text-[0.72rem] transition-colors hover:opacity-90"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            {completedMsExpanded ? (
                              <ChevronDown className="h-3 w-3 shrink-0" />
                            ) : (
                              <ChevronRight className="h-3 w-3 shrink-0" />
                            )}
                            <CheckCircle2
                              className="h-3 w-3 shrink-0"
                              style={{ color: 'var(--askify-positive)' }}
                            />
                            <span className="truncate">
                              {completedMsExpanded
                                ? t('roadmap.completedMilestonesExpanded', {
                                    count: completedMsCount,
                                  })
                                : t('roadmap.completedMilestonesCollapsed', {
                                    count: completedMsCount,
                                  })}
                            </span>
                          </button>
                        )}
                        {visibleMilestones.map((ms) => {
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
                                        {t('roadmap.baselineBadge')}
                                      </span>
                                    )}
                                    {(ms.effective_checkpoint === 'required' ||
                                      ms.checkpoint === 'review' ||
                                      ms.checkpoint === 'required') && (
                                      <span
                                        title={t('roadmap.stageCheckpointTitle')}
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
                }

                const shouldFoldCompletedGroup =
                  activeRoadmaps.length > 0 && completedRoadmaps.length > 0 && !hasQuery
                const selectedInCompletedGroup =
                  selectedRef != null &&
                  completedRoadmaps.some((rm) => getRoadmapUniqueKey(rm) === selectedRef.rmKey)
                const completedGroupOpen =
                  !shouldFoldCompletedGroup || showCompletedGroup || selectedInCompletedGroup

                return (
                  <>
                    {activeRoadmaps.map((rm) => renderRoadmapSection(rm))}
                    {completedRoadmaps.length > 0 &&
                      (shouldFoldCompletedGroup ? (
                        <div>
                          <button
                            type="button"
                            onClick={() => setShowCompletedGroup((prev) => !prev)}
                            className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs font-medium transition-colors hover:opacity-90"
                            style={{
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            <span className="inline-flex items-center gap-1.5">
                              {completedGroupOpen ? (
                                <ChevronDown className="h-3.5 w-3.5" />
                              ) : (
                                <ChevronRight className="h-3.5 w-3.5" />
                              )}
                              <CheckCircle2
                                className="h-3.5 w-3.5"
                                style={{ color: 'var(--askify-positive)' }}
                              />
                              <span>
                                {t('roadmap.completedRoadmapsGroup', {
                                  count: completedRoadmaps.length,
                                })}
                              </span>
                            </span>
                          </button>
                          {completedGroupOpen && (
                            <div
                              className="divide-y border-t"
                              style={{ borderColor: 'var(--askify-border)' }}
                            >
                              {completedRoadmaps.map((rm) => renderRoadmapSection(rm))}
                            </div>
                          )}
                        </div>
                      ) : (
                        completedRoadmaps.map((rm) => renderRoadmapSection(rm))
                      ))}
                  </>
                )
              })()}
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
                                  <span>{t('roadmap.historicalBaseline')}</span>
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
                                  <span>{t('roadmap.stageCheckpoint')}</span>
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
                                  <span>{t('roadmap.dueDate', { date: ms.due_date })}</span>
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
                              title={t('roadmap.viewInBoardTitle')}
                            >
                              <span>{t('roadmap.viewInBoard')}</span>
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
                                <span>{t('roadmap.fullRoadmapDoc')}</span>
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
                              {t('roadmap.progressLabel')}
                              <strong>{ms.completed_tasks}</strong> / {ms.total_tasks} ({msPct}%)
                            </span>
                            <div
                              className="font-mono-tabular flex flex-wrap items-center gap-3 text-[0.79rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {ms.in_progress_tasks > 0 && (
                                <span style={{ color: 'var(--askify-accent)' }}>
                                  {t('roadmap.inProgressCount', { count: ms.in_progress_tasks })}
                                </span>
                              )}
                              {ms.archived_tasks > 0 && (
                                <span>
                                  {t('roadmap.archivedCount', { count: ms.archived_tasks })}
                                </span>
                              )}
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
                                  {t('roadmap.acceptanceLabel')}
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
                              {t('roadmap.missingTasksPrefix', { count: missing.length })}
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
                              {t('roadmap.milestoneNotesHeading', { id: ms.id })}
                            </span>
                            {rm.doc_path && (
                              <button
                                type="button"
                                onClick={() => onOpenRoadmapDoc(rm)}
                                className="text-[0.78rem] transition-opacity hover:opacity-80"
                                style={{ color: 'var(--askify-accent)' }}
                              >
                                {t('roadmap.expandFullDoc')}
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
                            {t('roadmap.linkedTasksCount', { count: tasks.length })}
                          </span>
                          <span style={{ color: 'var(--askify-muted)' }}>
                            {t('roadmap.linkedTasksHint')}
                          </span>
                        </div>

                        {tasks.length === 0 ? (
                          <div
                            className="py-10 text-center text-xs"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {t('roadmap.noLinkedTasksDetail')}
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
                                          <span>
                                            {task.archive_month
                                              ? t('roadmap.archivedWithMonth', {
                                                  month: task.archive_month,
                                                })
                                              : t('roadmap.archivedBadge')}
                                          </span>
                                        </span>
                                      )}
                                      {(task.effective_checkpoint === 'required' ||
                                        task.checkpoint === 'review' ||
                                        task.checkpoint === 'required') && (
                                        <span
                                          title={t('roadmap.taskCheckpointTitle')}
                                          className="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[0.72rem]"
                                          style={{
                                            background: 'var(--askify-warning-bg)',
                                            color: 'var(--askify-warning)',
                                          }}
                                        >
                                          <Flag className="h-2.5 w-2.5" />
                                          <span>{t('roadmap.checkpointShort')}</span>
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
                                        <span>{t('roadmap.sourceLink')}</span>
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
                {t('roadmap.selectMilestonePrompt')}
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
              <span style={{ color: 'var(--askify-muted)' }}>
                {t('roadmap.switchRoadmapLabel')}
              </span>
              {filteredRoadmaps.map((rm) => {
                const rmKey = getRoadmapUniqueKey(rm)
                const rmDone = isRoadmapCompleted(rm)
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
                      color: active
                        ? 'var(--askify-accent)'
                        : rmDone
                          ? 'var(--askify-muted)'
                          : 'var(--askify-text)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    {rmDone && (
                      <CheckCircle2
                        className="h-3 w-3 shrink-0"
                        style={{ color: 'var(--askify-positive)' }}
                      />
                    )}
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
                      <span>{t('roadmap.fullRoadmapDoc')}</span>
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
                                {t('roadmap.baselineBadge')}
                              </span>
                            )}
                            {(ms.effective_checkpoint === 'required' ||
                              ms.checkpoint === 'review' ||
                              ms.checkpoint === 'required') && (
                              <span
                                title={t('roadmap.stageCheckpoint')}
                                style={{ color: 'var(--askify-warning)' }}
                              >
                                <Flag className="h-3 w-3" />
                              </span>
                            )}
                          </div>

                          <button
                            type="button"
                            onClick={() => onJumpToMilestoneTasks(boardActiveRoadmap, ms)}
                            title={t('roadmap.filterBoardByMilestoneTitle')}
                            className="inline-flex shrink-0 items-center gap-0.5 rounded border px-1.5 py-0.5 text-[0.72rem] transition-opacity hover:opacity-85"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-raised)',
                              color: 'var(--askify-accent)',
                            }}
                          >
                            <span>{t('roadmap.layoutBoard')}</span>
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
                                {noteExpanded
                                  ? t('roadmap.collapseNotes')
                                  : t('roadmap.expandNotes')}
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
                                    <strong style={{ color: 'var(--askify-muted)' }}>
                                      {t('roadmap.acceptanceShortLabel')}
                                    </strong>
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
                            {t('roadmap.noLinkedTasksShort')}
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
                                      {t('roadmap.archivedShort')}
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
                                      title={t('roadmap.taskCheckpointShortTitle')}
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
                            {t('roadmap.missingRefs', { refs: missing.join(', ') })}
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
