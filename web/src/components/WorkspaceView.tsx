import {
  Activity,
  AlertTriangle,
  Archive,
  BarChart3,
  BookOpen,
  CheckCircle2,
  ChevronDown,
  Columns3,
  ExternalLink,
  FileText,
  Flag,
  FolderGit2,
  FolderTree,
  Globe,
  Layers,
  List,
  Map as MapIcon,
  Maximize2,
  Minimize2,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Tag,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  fetchWorkspaceDoc,
  fetchWorkspaceEvents,
  fetchWorkspaceOverview,
  fetchWorkspaceTasks,
  syncTaskSource,
  triggerWorkspaceSync,
  type WorkspaceSyncOptions,
} from '../lib/api'
import { emitToast } from '../lib/clipboard'
import {
  buildSyncLookbackParams,
  formatSyncLookbackLabel,
  loadPersistedSyncLookback,
  type SyncLookbackSelection,
  savePersistedSyncLookback,
} from '../lib/syncLookback'
import type {
  RoadmapLayoutMode,
  SyncProgressEvent,
  TaskSortOrder,
  WorkspaceArchiveMonthStat,
  WorkspaceDocResponse,
  WorkspaceOverview,
  WorkspaceRoadmap,
  WorkspaceRoadmapMilestone,
  WorkspaceSpecDoc,
  WorkspaceSummary,
  WorkspaceTaskNode,
  WorkspaceTelemetryEvent,
} from '../lib/types'
import { loadPersistedViewState, savePersistedViewState } from '../lib/viewState'
import {
  type ActiveFilterChip,
  BUILTIN_WORKSPACES_ID,
  buildActiveFilterChips,
  collectTaskFilterFacets,
  countRoadmapMilestones,
  DEFAULT_TASK_FILTER,
  EXTERNAL_WORKSPACES_ID,
  filterTasksMulti,
  filterTaskTreeMulti,
  flattenTaskTree,
  formatBytesCompact,
  formatTaskTimestamp,
  getEffectiveTaskSource,
  getSourceDisplayLabel,
  getSpecUniqueKey,
  getTaskUniqueKey,
  groupTasksIntoKanbanColumns,
  groupTasksIntoLabelColumns,
  hasActiveTaskFilters,
  isAggregateWorkspace,
  isSafeExternalUrl,
  isSyncProgressRunning,
  type KanbanColumnKey,
  LOCAL_WORKSPACES_ID,
  loadPersistedWorkspaceFilters,
  loadTaskBoardPrefs,
  type PartitionViewState,
  parseCustomLabelList,
  partitionWorkspaces,
  resolvePartitionWorkspaceId,
  resolveTimeRangeBounds,
  type SpecFilterTab,
  savePersistedWorkspaceFilters,
  saveTaskBoardPrefs,
  selectSpecDocs,
  shouldRefreshWorkspace,
  TASK_SORT_LABEL,
  TASK_STATUS_LABEL_MAP,
  type TaskBoardPrefs,
  type TaskFilterState,
  type WorkspacePartition,
} from '../lib/workspace'
import {
  BuiltinCreateModal,
  type BuiltinModalMode,
  BuiltinTaskDrawerControls,
} from './BuiltinWorkspaceModals'
import { MarkdownView } from './MarkdownView'
import { RoadmapView } from './RoadmapView'
import { SearchableMultiSelect } from './SearchableMultiSelect'
import { SearchableSelect, type SearchableSelectOption } from './SearchableSelect'
import { SyncLookbackPicker } from './SyncLookbackPicker'
import { TaskTimeRangePicker } from './TaskTimeRangePicker'

type ObserverSubTab = 'tasks' | 'roadmaps' | 'specs' | 'telemetry'
type TaskScopeTab = 'active' | 'archived'
type TaskLayoutMode = 'list' | 'kanban'

interface WorkspaceViewProps {
  workspaces: WorkspaceSummary[]
  onRefreshWorkspaces: () => Promise<void>
  workspaceVersion?: number
  changedWorkspaceIds?: string[]
  syncProgressItems?: SyncProgressEvent[]
  onDismissSyncProgress?: (sourceId?: string) => void
  externalWorkspaceId?: string
  externalSubTab?: ObserverSubTab
  externalNavSeq?: number
  onRouteChange?: (info: { wsId: string; wsName: string; subTab: ObserverSubTab }) => void
}

interface DrawerContext {
  kind: 'task' | 'spec' | 'roadmap'
  workspaceId: string
  workspaceName?: string
  title?: string
  task?: WorkspaceTaskNode
  docPaths: string[]
  activePath: string
}

const TASK_STATUS_LABEL: Record<string, string> = {
  in_progress: '进行中',
  planning: '规划中',
  todo: '待办',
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

const KANBAN_COLUMN_ACCENT: Record<KanbanColumnKey, string> = {
  todo: 'var(--askify-warning)',
  in_progress: 'var(--askify-accent)',
  blocked: 'var(--askify-negative)',
  completed: 'var(--askify-positive)',
}

function statusBadgeColors(status: string): { bg: string; fg: string } {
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

function frameworkBadgeLabel(kind: WorkspaceSummary['kind']): string {
  return getSourceDisplayLabel(kind)
}

function sourceBadgeStyle(sourceKind?: string): { bg: string; fg: string } {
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

function shortDocLabel(docPath: string, taskRelDir?: string): string {
  if (taskRelDir && docPath.startsWith(`${taskRelDir}/`)) {
    return docPath.slice(taskRelDir.length + 1)
  }
  return docPath.split('/').pop() ?? docPath
}

/**
 * V1.1 FernFlow / Trellis 多仓工作区观测台（基于中心 SQLite 增量同步投影）：
 * - 多仓一键切换 + 一键触发服务端增量同步；
 * - 任务视图支持「活跃 / 已归档」单选切换、活跃任务「列表树 ↔ 看板（Kanban）」切换、归档任务按月筛选与全文正文检索；
 * - Spec 体检自动区分老 Trellis 无 Frontmatter 规范（不误报未验证），提供异常/老格式/僵尸/易碎/热门分榜；
 * - 调用统计报表与脱敏原始事件下钻（全面空值兜底，零错误场景绝不崩溃）；
 * - 右侧半屏 / 宽屏可切换覆盖式文档抽屉（Drawer），支持多文档标签切换、pele Mermaid 缩放与 Esc 关闭。
 */
export function WorkspaceView({
  workspaces,
  onRefreshWorkspaces,
  workspaceVersion = 0,
  changedWorkspaceIds,
  syncProgressItems = [],
  onDismissSyncProgress,
  externalWorkspaceId,
  externalSubTab,
  externalNavSeq = 0,
  onRouteChange,
}: WorkspaceViewProps) {
  const initialPersisted = useMemo(() => loadPersistedWorkspaceFilters(), [])

  const {
    builtin: builtinWorkspaces,
    local: localWorkspaces,
    external: externalWorkspaces,
  } = useMemo(() => partitionWorkspaces(workspaces), [workspaces])

  const [builtinModalMode, setBuiltinModalMode] = useState<BuiltinModalMode>(null)
  const [activePartition, setActivePartition] = useState<WorkspacePartition>(
    initialPersisted.activePartition,
  )
  const [partitionStates, setPartitionStates] = useState<
    Record<WorkspacePartition, PartitionViewState>
  >(() => {
    const legacySelected = loadPersistedViewState().selectedWorkspaceId ?? ''
    const builtinSeed = initialPersisted.partitions.builtin.selectedWorkspaceId
    const localSeed = initialPersisted.partitions.local.selectedWorkspaceId || legacySelected
    const externalSeed = initialPersisted.partitions.external.selectedWorkspaceId || legacySelected
    return {
      builtin: {
        ...initialPersisted.partitions.builtin,
        selectedWorkspaceId: resolvePartitionWorkspaceId('builtin', workspaces, builtinSeed),
      },
      local: {
        ...initialPersisted.partitions.local,
        selectedWorkspaceId: resolvePartitionWorkspaceId('local', workspaces, localSeed),
      },
      external: {
        ...initialPersisted.partitions.external,
        selectedWorkspaceId: resolvePartitionWorkspaceId('external', workspaces, externalSeed),
      },
    }
  })

  // builtin 分区允许 0 个项目时仍停留在内（便于直接点「新建内置项目」）；其余分区无数据时安全回退
  const effectivePartition: WorkspacePartition =
    activePartition === 'builtin'
      ? 'builtin'
      : activePartition === 'external'
        ? externalWorkspaces.length > 0
          ? 'external'
          : localWorkspaces.length > 0
            ? 'local'
            : 'builtin'
        : localWorkspaces.length > 0
          ? 'local'
          : externalWorkspaces.length > 0
            ? 'external'
            : 'builtin'

  const currentPartitionState = partitionStates[effectivePartition]
  const partitionWorkspacesList =
    effectivePartition === 'builtin'
      ? builtinWorkspaces
      : effectivePartition === 'external'
        ? externalWorkspaces
        : localWorkspaces
  const partitionAggregateId =
    effectivePartition === 'builtin'
      ? BUILTIN_WORKSPACES_ID
      : effectivePartition === 'external'
        ? EXTERNAL_WORKSPACES_ID
        : LOCAL_WORKSPACES_ID
  const selectedWsId = resolvePartitionWorkspaceId(
    effectivePartition,
    workspaces,
    currentPartitionState.selectedWorkspaceId,
  )
  const taskScope = currentPartitionState.taskScope
  const taskLayout = currentPartitionState.taskLayout
  const taskFilter = currentPartitionState.taskFilter
  const archiveMonth = currentPartitionState.archiveMonth

  const [subTab, setSubTab] = useState<ObserverSubTab>(externalSubTab ?? initialPersisted.subTab)
  const [roadmapLayout, setRoadmapLayout] = useState<RoadmapLayoutMode>(
    initialPersisted.roadmapLayout,
  )
  // 内置项目与外部 Issue 分区聚焦「任务看板 + 路线图」，自动隐藏 Spec 体检与调用统计 Tab
  const effectiveSubTab: ObserverSubTab =
    effectivePartition !== 'local' ? (subTab === 'roadmaps' ? 'roadmaps' : 'tasks') : subTab

  // 响应顶栏历史栈（后退/前进）、Ctrl+K 跳转或 URL 深链传入的工作区与子页签
  const appliedNavSeqRef = useRef<number>(-1)
  useEffect(() => {
    if (appliedNavSeqRef.current === externalNavSeq && appliedNavSeqRef.current !== -1) {
      return
    }
    appliedNavSeqRef.current = externalNavSeq
    if (externalSubTab) {
      setSubTab(externalSubTab)
    }
    if (externalWorkspaceId) {
      const targetPartition: WorkspacePartition =
        externalWorkspaceId === BUILTIN_WORKSPACES_ID ||
        builtinWorkspaces.some((w) => w.id === externalWorkspaceId)
          ? 'builtin'
          : externalWorkspaceId === EXTERNAL_WORKSPACES_ID ||
              externalWorkspaces.some((w) => w.id === externalWorkspaceId)
            ? 'external'
            : 'local'
      setActivePartition(targetPartition)
      setPartitionStates((prev) => ({
        ...prev,
        [targetPartition]: {
          ...prev[targetPartition],
          selectedWorkspaceId: externalWorkspaceId,
        },
      }))
    }
  }, [externalNavSeq, externalWorkspaceId, externalSubTab, builtinWorkspaces, externalWorkspaces])

  // 向上层 App 回报当前实际激活的工作区与子页签，供顶栏面包屑、历史栈与复制 Web 链接保持同步
  useEffect(() => {
    if (!onRouteChange || !selectedWsId) {
      return
    }
    const wsName =
      selectedWsId === BUILTIN_WORKSPACES_ID
        ? '全部内置项目'
        : selectedWsId === LOCAL_WORKSPACES_ID
          ? '全部本地项目'
          : selectedWsId === EXTERNAL_WORKSPACES_ID
            ? '全部外部项目'
            : workspaces.find((w) => w.id === selectedWsId)?.name || selectedWsId
    onRouteChange({
      wsId: selectedWsId,
      wsName,
      subTab: effectiveSubTab,
    })
  }, [onRouteChange, selectedWsId, effectiveSubTab, workspaces])
  const [days, setDays] = useState<number>(90)

  const [overview, setOverview] = useState<WorkspaceOverview | null>(null)
  const [loading, setLoading] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [retryingSourceIds, setRetryingSourceIds] = useState<Record<string, boolean>>({})
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [syncLookback, setSyncLookback] = useState<SyncLookbackSelection>(() =>
    loadPersistedSyncLookback(),
  )
  const [syncMenuOpen, setSyncMenuOpen] = useState(false)
  const syncMenuRef = useRef<HTMLDivElement | null>(null)

  const [boardPrefs, setBoardPrefs] = useState<TaskBoardPrefs>(() => loadTaskBoardPrefs())
  const [labelConfigOpen, setLabelConfigOpen] = useState(false)
  const [labelConfigDraft, setLabelConfigDraft] = useState('')

  // 归档任务分页与按月检索（走后端 SQLite 含正文检索 + 多维筛选）
  const [archiveTasks, setArchiveTasks] = useState<WorkspaceTaskNode[]>([])
  const [archiveMonths, setArchiveMonths] = useState<WorkspaceArchiveMonthStat[]>([])
  const [archiveTotal, setArchiveTotal] = useState<number>(0)
  const [archiveLimit, setArchiveLimit] = useState<number>(80)
  const [archiveLoading, setArchiveLoading] = useState(false)

  // Spec 体检筛选
  const [specTab, setSpecTab] = useState<SpecFilterTab>(initialPersisted.specTab)
  const [specQuery, setSpecQuery] = useState(initialPersisted.specQuery)

  // Telemetry 原始事件下钻
  const [events, setEvents] = useState<WorkspaceTelemetryEvent[]>([])
  const [eventsTotal, setEventsTotal] = useState(0)
  const [eventsLoading, setEventsLoading] = useState(false)
  const [eventActionFilter, setEventActionFilter] = useState('')
  const [eventOnlyFail, setEventOnlyFail] = useState(false)
  const [eventQuery, setEventQuery] = useState('')

  // 半屏抽屉 / 全屏铺满可切换文档抽屉（Drawer）
  const [drawerCtx, setDrawerCtx] = useState<DrawerContext | null>(null)
  const [drawerFullscreen, setDrawerFullscreen] = useState(false)
  const [activeDoc, setActiveDoc] = useState<WorkspaceDocResponse | null>(null)
  const [docLoading, setDocLoading] = useState(false)
  const [docError, setDocError] = useState<string | null>(null)
  const [refreshingDrawerTask, setRefreshingDrawerTask] = useState(false)

  const updateCurrentPartition = useCallback(
    (updater: (prev: PartitionViewState) => PartitionViewState) => {
      setPartitionStates((prev) => ({
        ...prev,
        [effectivePartition]: updater(prev[effectivePartition]),
      }))
    },
    [effectivePartition],
  )

  const setSelectedWsId = useCallback(
    (nextId: string) => {
      updateCurrentPartition((prev) =>
        prev.selectedWorkspaceId === nextId
          ? prev
          : { ...prev, selectedWorkspaceId: nextId, archiveMonth: 'all' },
      )
      setArchiveLimit(80)
    },
    [updateCurrentPartition],
  )

  const setTaskScope = useCallback(
    (next: TaskScopeTab) => {
      updateCurrentPartition((prev) => ({ ...prev, taskScope: next }))
    },
    [updateCurrentPartition],
  )

  const setTaskLayout = useCallback(
    (next: TaskLayoutMode) => {
      updateCurrentPartition((prev) => ({ ...prev, taskLayout: next }))
    },
    [updateCurrentPartition],
  )

  const setTaskFilter = useCallback(
    (next: TaskFilterState | ((prev: TaskFilterState) => TaskFilterState)) => {
      updateCurrentPartition((prev) => ({
        ...prev,
        taskFilter: typeof next === 'function' ? next(prev.taskFilter) : next,
      }))
    },
    [updateCurrentPartition],
  )

  const setArchiveMonth = useCallback(
    (next: string) => {
      updateCurrentPartition((prev) => ({ ...prev, archiveMonth: next }))
    },
    [updateCurrentPartition],
  )

  // 工作区列表刷新后，同步修正各分区的有效选中值（绝不清空筛选条件）
  useEffect(() => {
    setPartitionStates((prev) => {
      const nextBuiltinId = resolvePartitionWorkspaceId(
        'builtin',
        workspaces,
        prev.builtin.selectedWorkspaceId,
      )
      const nextLocalId = resolvePartitionWorkspaceId(
        'local',
        workspaces,
        prev.local.selectedWorkspaceId,
      )
      const nextExternalId = resolvePartitionWorkspaceId(
        'external',
        workspaces,
        prev.external.selectedWorkspaceId,
      )
      if (
        nextBuiltinId === prev.builtin.selectedWorkspaceId &&
        nextLocalId === prev.local.selectedWorkspaceId &&
        nextExternalId === prev.external.selectedWorkspaceId
      ) {
        return prev
      }
      return {
        builtin: { ...prev.builtin, selectedWorkspaceId: nextBuiltinId },
        local: { ...prev.local, selectedWorkspaceId: nextLocalId },
        external: { ...prev.external, selectedWorkspaceId: nextExternalId },
      }
    })
  }, [workspaces])

  useEffect(() => {
    if (selectedWsId) {
      savePersistedViewState({ selectedWorkspaceId: selectedWsId })
    }
  }, [selectedWsId])

  const closeDrawer = useCallback(() => {
    setDrawerCtx(null)
    setDrawerFullscreen(false)
    setActiveDoc(null)
    setDocError(null)
  }, [])

  // Esc 快捷键：全屏时先退出全屏回到半屏抽屉，半屏时关闭抽屉
  useEffect(() => {
    if (!drawerCtx) {
      return
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (drawerFullscreen) {
          setDrawerFullscreen(false)
        } else {
          closeDrawer()
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [drawerCtx, drawerFullscreen, closeDrawer])

  const loadOverview = useCallback(
    async (silent = false) => {
      if (!selectedWsId) {
        setOverview(null)
        return
      }
      if (!silent) {
        setLoading(true)
        setErrorMsg(null)
      }
      try {
        const data = await fetchWorkspaceOverview(selectedWsId, days)
        setOverview(data)
        if (silent) {
          setErrorMsg(null)
        }
      } catch (err: unknown) {
        if (!silent) {
          setErrorMsg(err instanceof Error ? err.message : '加载工作区观测数据失败')
        }
      } finally {
        if (!silent) {
          setLoading(false)
        }
      }
    },
    [selectedWsId, days],
  )

  const prevWsIdRef = useRef<string>(selectedWsId)

  // 切换分区或切换具体工作区时收起抽屉并重置分页上限（保留各自已持久化的归档月份与筛选条件）
  useEffect(() => {
    if (prevWsIdRef.current === selectedWsId) {
      return
    }
    prevWsIdRef.current = selectedWsId
    closeDrawer()
    setArchiveLimit(80)
  }, [selectedWsId, closeDrawer])

  // 自动按分区持久化任务筛选与视图状态，确保切换分区或切换主 Tab（待审/历史/设置）再回来时零丢失、互不串台
  useEffect(() => {
    savePersistedWorkspaceFilters({
      activePartition: effectivePartition,
      subTab,
      roadmapLayout,
      specTab,
      specQuery,
      partitions: partitionStates,
    })
  }, [effectivePartition, subTab, roadmapLayout, specTab, specQuery, partitionStates])

  useEffect(() => {
    void loadOverview(false)
  }, [loadOverview])

  useEffect(() => {
    saveTaskBoardPrefs(boardPrefs)
  }, [boardPrefs])

  // 加载已归档任务（走 SQLite 支持按月、多维筛选、时间区间、排序与全文正文搜索）
  const loadArchivedTasks = useCallback(
    async (silent = false) => {
      if (!selectedWsId || effectiveSubTab !== 'tasks' || taskScope !== 'archived') {
        return
      }
      if (!silent) {
        setArchiveLoading(true)
      }
      try {
        const { sinceDate, untilDate } = resolveTimeRangeBounds(
          taskFilter.timePreset,
          taskFilter.since,
          taskFilter.until,
        )
        const res = await fetchWorkspaceTasks(selectedWsId, {
          archived: true,
          month: archiveMonth,
          statuses: taskFilter.statuses,
          sources: taskFilter.sources,
          priorities: taskFilter.priorities,
          labels: taskFilter.labels,
          assignees: taskFilter.assignees,
          repos: taskFilter.repos,
          milestones: taskFilter.milestones,
          timeField: taskFilter.timeField,
          since: sinceDate,
          until: untilDate,
          sort: taskFilter.sort,
          query: taskFilter.query,
          limit: archiveLimit,
        })
        setArchiveTasks(res.tasks ?? [])
        setArchiveMonths(res.months ?? [])
        setArchiveTotal(res.total ?? 0)
      } catch {
        if (!silent) {
          setArchiveTasks([])
          setArchiveTotal(0)
        }
      } finally {
        if (!silent) {
          setArchiveLoading(false)
        }
      }
    },
    [selectedWsId, effectiveSubTab, taskScope, archiveMonth, taskFilter, archiveLimit],
  )

  useEffect(() => {
    if (effectiveSubTab !== 'tasks' || taskScope !== 'archived') {
      return
    }
    const timer = window.setTimeout(() => {
      void loadArchivedTasks(false)
    }, 140)
    return () => window.clearTimeout(timer)
  }, [loadArchivedTasks, effectiveSubTab, taskScope])

  const loadEvents = useCallback(
    async (silent = false) => {
      if (!selectedWsId || effectiveSubTab !== 'telemetry') {
        return
      }
      if (!silent) {
        setEventsLoading(true)
      }
      try {
        const res = await fetchWorkspaceEvents(selectedWsId, {
          days,
          action: eventActionFilter,
          onlyFail: eventOnlyFail,
          query: eventQuery,
          limit: 120,
        })
        setEvents(res.events ?? [])
        setEventsTotal(res.total ?? 0)
      } catch {
        if (!silent) {
          setEvents([])
          setEventsTotal(0)
        }
      } finally {
        if (!silent) {
          setEventsLoading(false)
        }
      }
    },
    [selectedWsId, effectiveSubTab, days, eventActionFilter, eventOnlyFail, eventQuery],
  )

  useEffect(() => {
    if (effectiveSubTab !== 'telemetry') {
      return
    }
    const timer = window.setTimeout(() => {
      void loadEvents(false)
    }, 150)
    return () => window.clearTimeout(timer)
  }, [loadEvents, effectiveSubTab])

  // SSE workspace.updated 增量静默刷新：不闪 Loading、不关闭抽屉、不重置筛选条件
  useEffect(() => {
    if (workspaceVersion <= 0) {
      return
    }
    if (!shouldRefreshWorkspace(selectedWsId, changedWorkspaceIds)) {
      return
    }
    void loadOverview(true)
    if (effectiveSubTab === 'tasks' && taskScope === 'archived') {
      void loadArchivedTasks(true)
    }
    if (effectiveSubTab === 'telemetry') {
      void loadEvents(true)
    }
    if (
      drawerCtx &&
      drawerCtx.activePath &&
      shouldRefreshWorkspace(drawerCtx.workspaceId, changedWorkspaceIds)
    ) {
      void (async () => {
        try {
          const doc = await fetchWorkspaceDoc(
            drawerCtx.workspaceId,
            drawerCtx.kind,
            drawerCtx.activePath,
          )
          setActiveDoc(doc)
          setDocError(null)
        } catch (err: unknown) {
          const msg = err instanceof Error ? err.message : ''
          // 远端删除工单后其文档投影会被同步移除，收到 404 时自动关闭抽屉并给出清晰提示
          if (
            drawerCtx.kind === 'task' &&
            drawerCtx.task?.external_id &&
            (msg.includes('404') || msg.toLowerCase().includes('not found'))
          ) {
            closeDrawer()
            emitToast(`工单 ${drawerCtx.task.external_id} 已在远端删除，已从看板移除`, 'info')
          }
        }
      })()
    }
    // 仅在 workspaceVersion 递增时触发静默增量刷新，避免因筛选条件变化导致重复拉取
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [workspaceVersion])

  // 当看板/归档数据因单条刷新或 SSE 增量更新而变化时，同步更新已打开抽屉内的任务元数据与文档标签页
  useEffect(() => {
    if (!drawerCtx || drawerCtx.kind !== 'task' || !drawerCtx.task) {
      return
    }
    const targetKey = getTaskUniqueKey(drawerCtx.task)
    const pool = [...(overview?.tasks ?? []), ...archiveTasks]
    const matched = pool.find((t) => getTaskUniqueKey(t) === targetKey)
    if (!matched) {
      return
    }
    const nextDocs = matched.docs ?? []
    const prevDocs = drawerCtx.docPaths
    const docsChanged =
      nextDocs.length !== prevDocs.length || nextDocs.some((p, i) => p !== prevDocs[i])
    const metaChanged =
      matched.status !== drawerCtx.task.status ||
      matched.title !== drawerCtx.task.title ||
      matched.updated_at !== drawerCtx.task.updated_at ||
      matched.priority !== drawerCtx.task.priority ||
      matched.assignee !== drawerCtx.task.assignee ||
      (matched.labels ?? []).join('\x00') !== (drawerCtx.task.labels ?? []).join('\x00')
    if (!docsChanged && !metaChanged) {
      return
    }
    const nextActivePath =
      drawerCtx.activePath && nextDocs.includes(drawerCtx.activePath)
        ? drawerCtx.activePath
        : nextDocs[0] || drawerCtx.activePath
    setDrawerCtx((prev) =>
      prev && prev.kind === 'task'
        ? {
            ...prev,
            task: matched,
            docPaths: nextDocs,
            activePath: nextActivePath,
          }
        : prev,
    )
  }, [overview, archiveTasks, drawerCtx])

  const loadDocContent = useCallback(
    async (workspaceId: string, kind: 'task' | 'spec' | 'roadmap', relPath: string) => {
      if (!workspaceId || isAggregateWorkspace(workspaceId) || !relPath) {
        setActiveDoc(null)
        return
      }
      setDocLoading(true)
      setDocError(null)
      try {
        const doc = await fetchWorkspaceDoc(workspaceId, kind, relPath)
        setActiveDoc(doc)
      } catch (err: unknown) {
        setActiveDoc(null)
        setDocError(err instanceof Error ? err.message : '读取文档失败')
      } finally {
        setDocLoading(false)
      }
    },
    [],
  )

  const openTaskDrawer = (task: WorkspaceTaskNode, initialDocPath?: string) => {
    const docs = task.docs ?? []
    const targetPath = initialDocPath || docs[0] || ''
    const targetWsId = task.workspace_id || selectedWsId
    const targetWsName = task.workspace_name || workspaces.find((w) => w.id === targetWsId)?.name
    setDrawerCtx({
      kind: 'task',
      workspaceId: targetWsId,
      workspaceName: targetWsName,
      task,
      docPaths: docs,
      activePath: targetPath,
    })
    if (targetPath) {
      void loadDocContent(targetWsId, 'task', targetPath)
    } else {
      setActiveDoc(null)
      setDocError(null)
    }
  }

  const openSpecDrawer = (doc: WorkspaceSpecDoc) => {
    const targetWsId = doc.workspace_id || selectedWsId
    const targetWsName = doc.workspace_name || workspaces.find((w) => w.id === targetWsId)?.name
    setDrawerCtx({
      kind: 'spec',
      workspaceId: targetWsId,
      workspaceName: targetWsName,
      docPaths: [doc.rel_path],
      activePath: doc.rel_path,
    })
    void loadDocContent(targetWsId, 'spec', doc.rel_path)
  }

  const openRoadmapDocDrawer = (rm: WorkspaceRoadmap) => {
    if (!rm.doc_path) {
      return
    }
    const targetWsId = rm.workspace_id || selectedWsId
    const targetWsName = rm.workspace_name || workspaces.find((w) => w.id === targetWsId)?.name
    setDrawerCtx({
      kind: 'roadmap',
      workspaceId: targetWsId,
      workspaceName: targetWsName,
      title: rm.title,
      docPaths: [rm.doc_path],
      activePath: rm.doc_path,
    })
    void loadDocContent(targetWsId, 'roadmap', rm.doc_path)
  }

  const handleJumpToMilestoneTasks = useCallback(
    (rm: WorkspaceRoadmap, ms: WorkspaceRoadmapMilestone) => {
      const firstResolvedMilestone = (ms.resolved_tasks ?? [])
        .map((t) => (t.milestone ?? '').trim())
        .find((v) => v.length > 0)
      const filterValue = firstResolvedMilestone || (rm.projected ? ms.title : ms.id)
      const nextScope: TaskScopeTab =
        ms.is_baseline || (ms.archived_tasks > 0 && ms.archived_tasks >= ms.total_tasks)
          ? 'archived'
          : 'active'
      updateCurrentPartition((prev) => ({
        ...prev,
        taskScope: nextScope,
        archiveMonth: 'all',
        taskFilter: {
          ...DEFAULT_TASK_FILTER,
          milestones: filterValue ? [filterValue] : [],
        },
      }))
      setSubTab('tasks')
    },
    [updateCurrentPartition],
  )

  const switchDrawerDoc = (nextPath: string) => {
    if (!drawerCtx || nextPath === drawerCtx.activePath) {
      return
    }
    setDrawerCtx({ ...drawerCtx, activePath: nextPath })
    void loadDocContent(drawerCtx.workspaceId, drawerCtx.kind, nextPath)
  }

  const handleRefreshDrawerTask = async () => {
    if (refreshingDrawerTask || !drawerCtx || drawerCtx.kind !== 'task' || !drawerCtx.task) {
      return
    }
    setRefreshingDrawerTask(true)
    const tk = drawerCtx.task
    const extId = (tk.external_id ?? '').trim()
    const isExternal = Boolean(extId && drawerCtx.workspaceId)
    try {
      const resp = await triggerWorkspaceSync(
        isExternal
          ? {
              scope: 'external',
              source_id: drawerCtx.workspaceId,
              external_id: extId,
              rel_dir: tk.rel_dir || tk.dir_name || undefined,
            }
          : { scope: 'local' },
      )
      if (isExternal && resp.edge_notified) {
        emitToast(`已唤醒边缘节点刷新工单 ${extId}，拉取完成后抽屉将自动更新`, 'info')
      } else {
        await onRefreshWorkspaces()
        await loadOverview(true)
        if (effectiveSubTab === 'tasks' && taskScope === 'archived') {
          await loadArchivedTasks(true)
        }
        if (isExternal && (resp.result?.tasks_deleted ?? 0) > 0) {
          closeDrawer()
          emitToast(`工单 ${extId} 已在远端删除，已从看板移除`, 'info')
          return
        }
        if (drawerCtx.activePath) {
          await loadDocContent(drawerCtx.workspaceId, 'task', drawerCtx.activePath)
        }
        emitToast(
          isExternal ? `已刷新工单 ${extId}（状态、正文与评论已更新）` : '已刷新本地任务内容',
          'positive',
        )
      }
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '刷新单条任务失败', 'negative')
    } finally {
      setRefreshingDrawerTask(false)
    }
  }

  useEffect(() => {
    savePersistedSyncLookback(syncLookback)
  }, [syncLookback])

  useEffect(() => {
    if (!syncMenuOpen) {
      return
    }
    const handlePointerDown = (e: MouseEvent) => {
      if (syncMenuRef.current && !syncMenuRef.current.contains(e.target as Node)) {
        setSyncMenuOpen(false)
      }
    }
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setSyncMenuOpen(false)
      }
    }
    document.addEventListener('mousedown', handlePointerDown)
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('mousedown', handlePointerDown)
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [syncMenuOpen])

  const handleTriggerSync = async (triggerOpts?: {
    scope?: 'all' | 'local' | 'external'
    sourceId?: string
    sourceName?: string
    forceFull?: boolean
  }) => {
    if (syncing) {
      return
    }
    setSyncMenuOpen(false)
    setSyncing(true)
    const scope = triggerOpts?.scope ?? (effectivePartition === 'local' ? 'local' : 'external')
    const lookbackParams = triggerOpts?.forceFull
      ? { full: true }
      : buildSyncLookbackParams(syncLookback)
    const lookbackText = triggerOpts?.forceFull ? '全量校准' : formatSyncLookbackLabel(syncLookback)
    const payload: WorkspaceSyncOptions =
      scope === 'local'
        ? { scope: 'local' }
        : {
            scope,
            ...(triggerOpts?.sourceId ? { source_id: triggerOpts.sourceId } : {}),
            ...lookbackParams,
          }
    try {
      const resp = await triggerWorkspaceSync(payload)
      await onRefreshWorkspaces()
      await loadOverview()
      if (effectiveSubTab === 'tasks' && taskScope === 'archived') {
        await loadArchivedTasks()
      }
      if (effectiveSubTab === 'telemetry') {
        await loadEvents()
      }
      const r = resp.result
      const changed =
        (r?.tasks_upserted ?? 0) +
        (r?.specs_upserted ?? 0) +
        (r?.docs_upserted ?? 0) +
        (r?.events_inserted ?? 0)
      const edgeHint = resp.edge_notified ? '，已唤醒边缘采集节点' : ''
      const scopeLabel =
        scope === 'local'
          ? '本地工作区同步'
          : triggerOpts?.sourceName
            ? `「${triggerOpts.sourceName}」同步（${lookbackText}）`
            : scope === 'external'
              ? `外部源同步（${lookbackText}）`
              : `全量范围同步（${lookbackText}）`
      emitToast(
        changed > 0
          ? `${scopeLabel}完成（${r.elapsed_ms}ms，更新任务 ${r.tasks_upserted} / 文档 ${r.docs_upserted} / 事件 ${r.events_inserted}${edgeHint}）`
          : resp.edge_notified && scope === 'external'
            ? `${scopeLabel}已唤醒边缘采集节点，拉取进度见上方进度条`
            : `${scopeLabel}完成（${r?.elapsed_ms ?? 0}ms，无新增变动${edgeHint}）`,
        'positive',
      )
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '工作区同步失败', 'negative')
    } finally {
      setSyncing(false)
    }
  }

  const handleRetrySyncProgress = async (prog: SyncProgressEvent) => {
    const key = prog.source_id
    if (!key || retryingSourceIds[key]) {
      return
    }
    setRetryingSourceIds((prev) => ({ ...prev, [key]: true }))
    const lookbackParams = buildSyncLookbackParams(syncLookback)
    try {
      const isEdgeSource = Boolean(prog.host && prog.host !== 'server')
      if (isEdgeSource) {
        await triggerWorkspaceSync({
          scope: 'external',
          source_id: key === '__edge_wakeup__' ? undefined : key,
          ...lookbackParams,
        })
        emitToast(
          `已重新唤醒 @${prog.host} 采集节点（${formatSyncLookbackLabel(syncLookback)}）`,
          'info',
        )
      } else {
        await syncTaskSource(key, Boolean(lookbackParams.full), {
          since: lookbackParams.since,
          lookback_days: lookbackParams.lookback_days,
        })
        await onRefreshWorkspaces()
        await loadOverview()
        if (effectiveSubTab === 'tasks' && taskScope === 'archived') {
          await loadArchivedTasks()
        }
        emitToast(`已重试同步「${prog.source_name || key}」`, 'positive')
      }
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '重试同步失败', 'negative')
    } finally {
      setRetryingSourceIds((prev) => {
        const next = { ...prev }
        delete next[key]
        return next
      })
    }
  }

  const updateTaskFilter = useCallback(
    (patch: Partial<TaskFilterState>) => {
      setTaskFilter((prev) => ({ ...prev, ...patch }))
    },
    [setTaskFilter],
  )

  const resetTaskFilters = useCallback(() => {
    setTaskFilter({ ...DEFAULT_TASK_FILTER })
  }, [setTaskFilter])

  const removeFilterChip = useCallback(
    (chip: ActiveFilterChip) => {
      setTaskFilter((prev) => {
        switch (chip.dimension) {
          case 'source':
            return { ...prev, sources: prev.sources.filter((v) => v !== chip.value) }
          case 'repo':
            return { ...prev, repos: prev.repos.filter((v) => v !== chip.value) }
          case 'status':
            return { ...prev, statuses: prev.statuses.filter((v) => v !== chip.value) }
          case 'priority':
            return { ...prev, priorities: prev.priorities.filter((v) => v !== chip.value) }
          case 'label':
            return { ...prev, labels: prev.labels.filter((v) => v !== chip.value) }
          case 'assignee':
            return { ...prev, assignees: prev.assignees.filter((v) => v !== chip.value) }
          case 'milestone':
            return { ...prev, milestones: prev.milestones.filter((v) => v !== chip.value) }
          case 'time':
            return { ...prev, timePreset: 'all', since: '', until: '' }
          case 'sort':
            return { ...prev, sort: 'default' }
          case 'query':
            return { ...prev, query: '' }
          default:
            return prev
        }
      })
    },
    [setTaskFilter],
  )

  const facetSourceTasks = useMemo(() => {
    const active = overview?.tasks ?? []
    if (taskScope === 'archived' && archiveTasks.length > 0) {
      return [...active, ...archiveTasks]
    }
    return active
  }, [overview, taskScope, archiveTasks])

  const taskFacets = useMemo(() => collectTaskFilterFacets(facetSourceTasks), [facetSourceTasks])

  const filteredActiveTasks = useMemo(() => {
    if (!overview) {
      return []
    }
    return filterTasksMulti(overview.tasks ?? [], taskFilter)
  }, [overview, taskFilter])

  const flattenedActiveTasks = useMemo(() => {
    if (!overview) {
      return []
    }
    const filtered = filterTaskTreeMulti(overview.task_tree ?? [], taskFilter)
    return flattenTaskTree(filtered)
  }, [overview, taskFilter])

  const kanbanColumns = useMemo(() => {
    if (!overview) {
      return []
    }
    return groupTasksIntoKanbanColumns(overview.tasks ?? [], taskFilter)
  }, [overview, taskFilter])

  const labelKanbanColumns = useMemo(
    () => groupTasksIntoLabelColumns(filteredActiveTasks, boardPrefs.customLabelColumns),
    [filteredActiveTasks, boardPrefs.customLabelColumns],
  )

  const activeFilterChips = useMemo(() => buildActiveFilterChips(taskFilter), [taskFilter])
  const filtersActive = useMemo(() => hasActiveTaskFilters(taskFilter), [taskFilter])

  const sourceSelectOptions = useMemo<SearchableSelectOption[]>(
    () =>
      taskFacets.sources.map((item) => ({
        value: item.value,
        label: item.label,
        meta: `${item.count}`,
      })),
    [taskFacets.sources],
  )

  const repoSelectOptions = useMemo<SearchableSelectOption[]>(() => {
    const byKey = new Map<string, SearchableSelectOption>()
    for (const item of taskFacets.repos) {
      const slashIdx = item.value.lastIndexOf('/')
      const shortName = slashIdx >= 0 ? item.value.slice(slashIdx + 1) : item.value
      const groupPrefix = slashIdx > 0 ? item.value.slice(0, slashIdx) : undefined
      byKey.set(item.value.toLowerCase(), {
        value: item.value,
        label: shortName,
        description: groupPrefix,
        meta: `${item.count}`,
        keywords: [item.value, shortName, ...(groupPrefix ? groupPrefix.split('/') : [])],
      })
    }
    for (const selected of taskFilter.repos) {
      const key = selected.trim().toLowerCase()
      if (!key || byKey.has(key)) {
        continue
      }
      const slashIdx = selected.lastIndexOf('/')
      const shortName = slashIdx >= 0 ? selected.slice(slashIdx + 1) : selected
      const groupPrefix = slashIdx > 0 ? selected.slice(0, slashIdx) : undefined
      byKey.set(key, {
        value: selected,
        label: shortName,
        description: groupPrefix,
        meta: '0',
        keywords: [selected, shortName, ...(groupPrefix ? groupPrefix.split('/') : [])],
      })
    }
    return Array.from(byKey.values())
  }, [taskFacets.repos, taskFilter.repos])

  const statusSelectOptions = useMemo<SearchableSelectOption[]>(
    () =>
      taskFacets.statuses.map((item) => ({
        value: item.value,
        label: item.label,
        meta: `${item.count}`,
      })),
    [taskFacets.statuses],
  )

  const prioritySelectOptions = useMemo<SearchableSelectOption[]>(
    () =>
      taskFacets.priorities.map((item) => ({
        value: item.value,
        label: item.label,
        meta: `${item.count}`,
      })),
    [taskFacets.priorities],
  )

  const labelSelectOptions = useMemo<SearchableSelectOption[]>(
    () =>
      taskFacets.labels.map((item) => ({
        value: item.value,
        label: item.label,
        meta: `${item.count}`,
      })),
    [taskFacets.labels],
  )

  const assigneeSelectOptions = useMemo<SearchableSelectOption[]>(
    () =>
      taskFacets.assignees.map((item) => ({
        value: item.value,
        label: item.label,
        meta: `${item.count}`,
      })),
    [taskFacets.assignees],
  )

  const milestoneSelectOptions = useMemo<SearchableSelectOption[]>(() => {
    const byKey = new Map<string, SearchableSelectOption>()
    for (const item of taskFacets.milestones) {
      byKey.set(item.value.toLowerCase(), {
        value: item.value,
        label: item.label,
        meta: `${item.count}`,
      })
    }
    for (const selected of taskFilter.milestones) {
      const key = selected.trim().toLowerCase()
      if (!key || byKey.has(key)) {
        continue
      }
      byKey.set(key, {
        value: selected,
        label: selected,
        meta: '0',
      })
    }
    return Array.from(byKey.values())
  }, [taskFacets.milestones, taskFilter.milestones])

  // 按当前视图真实可用维度自适应显隐筛选项，避免无数据或单一固定值的空下拉占空间
  const showRepoFilter =
    taskFilter.repos.length > 0 ||
    (repoSelectOptions.length > 0 &&
      !(
        repoSelectOptions.length === 1 &&
        facetSourceTasks.length > 0 &&
        (taskFacets.repos[0]?.count ?? 0) >= facetSourceTasks.length
      ))
  const showSourceFilter = taskFilter.sources.length > 0 || sourceSelectOptions.length > 1
  const showStatusFilter = taskFilter.statuses.length > 0 || statusSelectOptions.length > 1
  const showPriorityFilter = taskFilter.priorities.length > 0 || prioritySelectOptions.length > 0
  const showMilestoneFilter = taskFilter.milestones.length > 0 || milestoneSelectOptions.length > 0
  const showLabelFilter = taskFilter.labels.length > 0 || labelSelectOptions.length > 0
  // 本地工作区（FernFlow / Trellis）无团队分工概念，隐藏「负责人」筛选，仅外部 Issues 分区或已选中时展示
  const showAssigneeFilter =
    taskFilter.assignees.length > 0 ||
    (effectivePartition === 'external' && assigneeSelectOptions.length > 0)
  const hasAnyDimensionFilter =
    showRepoFilter ||
    showSourceFilter ||
    showStatusFilter ||
    showPriorityFilter ||
    showMilestoneFilter ||
    showLabelFilter ||
    showAssigneeFilter
  const showLabelKanbanToggle = labelSelectOptions.length > 0 || boardPrefs.groupMode === 'label'

  const filteredSpecs = useMemo(() => {
    if (!overview) {
      return []
    }
    return selectSpecDocs(overview.specs, specTab, specQuery)
  }, [overview, specTab, specQuery])

  const inAggregateMode = isAggregateWorkspace(selectedWsId)

  const workspaceTotals = useMemo(() => {
    let active = 0
    let archived = 0
    let specs = 0
    let eventsCount = 0
    let activeWorkspaces = 0
    for (const ws of partitionWorkspacesList) {
      active += ws.active_tasks
      archived += ws.archived_tasks
      specs += ws.spec_count
      eventsCount += ws.event_count
      if (ws.active_tasks > 0) {
        activeWorkspaces++
      }
    }
    return { active, archived, specs, eventsCount, activeWorkspaces }
  }, [partitionWorkspacesList])

  const workspaceSelectOptions = useMemo<SearchableSelectOption[]>(() => {
    const items: SearchableSelectOption[] = []
    if (partitionWorkspacesList.length > 1) {
      if (effectivePartition === 'builtin') {
        items.push({
          value: BUILTIN_WORKSPACES_ID,
          label: '全部内置项目',
          badge: '内置聚合',
          description: `聚合 ${partitionWorkspacesList.length} 个原生可写内置项目（${workspaceTotals.activeWorkspaces} 个含活跃任务）`,
          meta: `活跃 ${workspaceTotals.active} · 归档 ${workspaceTotals.archived}`,
          keywords: ['all', 'builtin', '全部', '内置', '原生', '项目'],
          pinned: true,
        })
      } else if (effectivePartition === 'external') {
        items.push({
          value: EXTERNAL_WORKSPACES_ID,
          label: '全部外部 Issues',
          badge: '自动去重',
          description: `合并 ${partitionWorkspacesList.length} 条同步规则，相同工单按外部 ID 自动去重`,
          meta: '跨规则去重聚合',
          keywords: [
            'all',
            'external',
            'gitlab',
            'gitea',
            'github',
            'issue',
            '全部',
            '外部',
            '去重',
          ],
          pinned: true,
        })
      } else {
        items.push({
          value: LOCAL_WORKSPACES_ID,
          label: '全部本地工作区',
          badge: '全部本地',
          description: `聚合 ${partitionWorkspacesList.length} 个本地/同步仓库（${workspaceTotals.activeWorkspaces} 个含活跃任务）`,
          meta: `活跃 ${workspaceTotals.active} · 归档 ${workspaceTotals.archived} · Spec ${workspaceTotals.specs}`,
          keywords: ['all', 'local', '全部', '本地', '所有', '工作区'],
          pinned: true,
        })
      }
    }
    for (const ws of partitionWorkspacesList) {
      const descParts: string[] = []
      if (ws.rel_path && ws.rel_path !== '.' && ws.rel_path !== ws.name) {
        descParts.push(ws.rel_path)
      }
      descParts.push(`${frameworkBadgeLabel(ws.kind)} · ${ws.data_dir_name}`)
      if (ws.source_mode === 'remote' && ws.source_host) {
        descParts.push(`@${ws.source_host}`)
      }
      items.push({
        value: ws.id,
        label: ws.name,
        description: descParts.join(' · '),
        meta:
          effectivePartition === 'external'
            ? `活跃 ${ws.active_tasks} · 归档 ${ws.archived_tasks}`
            : `活跃 ${ws.active_tasks} · 归档 ${ws.archived_tasks} · Spec ${ws.spec_count}`,
        keywords: [
          ws.id,
          ws.name,
          ws.rel_path ?? '',
          ws.repo_key ?? '',
          ws.source_host ?? '',
          ws.kind,
          frameworkBadgeLabel(ws.kind),
        ],
      })
    }
    return items
  }, [partitionWorkspacesList, effectivePartition, workspaceTotals])

  if (workspaces.length === 0) {
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
        <Layers className="h-8 w-8" style={{ color: 'var(--askify-accent)' }} />
        <div className="text-sm font-semibold">尚未创建内置项目或同步工作区</div>
        <p className="max-w-md text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
          你可以直接在这里创建原生可写的内置项目（任务 / 路线图 / 里程碑 / 多文档），也可以执行{' '}
          <code className="font-mono-tabular">askify workspace sync</code> 同步本地 FernFlow/Trellis
          仓库。
        </p>
        <button
          type="button"
          onClick={() => setBuiltinModalMode('workspace')}
          className="inline-flex items-center gap-1.5 rounded-md px-3.5 py-2 text-xs font-medium text-white transition-opacity hover:opacity-90"
          style={{ background: 'var(--askify-accent)' }}
        >
          <Plus className="h-3.5 w-3.5" />
          <span>创建第一个内置项目</span>
        </button>
        <BuiltinCreateModal
          mode={builtinModalMode}
          builtinWorkspaces={builtinWorkspaces}
          defaultWorkspaceId={selectedWsId}
          roadmaps={overview?.roadmaps ?? []}
          onClose={() => setBuiltinModalMode(null)}
          onCreated={({ workspaceId }) => {
            setActivePartition('builtin')
            setPartitionStates((prev) => ({
              ...prev,
              builtin: { ...prev.builtin, selectedWorkspaceId: workspaceId },
            }))
            void onRefreshWorkspaces()
          }}
        />
      </div>
    )
  }

  const wsSummary = inAggregateMode
    ? overview?.workspace
    : (overview?.workspace ??
      partitionWorkspacesList.find((w) => w.id === selectedWsId) ??
      partitionWorkspacesList[0])
  const tel = overview?.telemetry
  const dailyTrend = tel?.daily_trend ?? []
  const byAction = tel?.by_action ?? []
  const byHost = tel?.by_host ?? []
  const byError = tel?.by_error ?? []
  const zeroHitDirs = tel?.zero_hit_dirs ?? []
  const availableArchiveMonths =
    archiveMonths.length > 0 ? archiveMonths : (overview?.task_stats.archive_months ?? [])
  const activeTaskCount =
    overview?.task_stats.active ??
    (inAggregateMode ? workspaceTotals.active : (wsSummary?.active_tasks ?? 0))
  const archivedTaskCount =
    overview?.task_stats.archived ??
    (inAggregateMode ? workspaceTotals.archived : (wsSummary?.archived_tasks ?? 0))
  const totalTaskCount = activeTaskCount + archivedTaskCount
  const roadmaps = overview?.roadmaps ?? []
  const roadmapMilestoneCount = countRoadmapMilestones(roadmaps)
  const specTotalCount =
    overview?.specs.summary.total ??
    (inAggregateMode ? workspaceTotals.specs : (wsSummary?.spec_count ?? 0))
  const eventTotalCount =
    tel?.total_events ??
    (inAggregateMode ? workspaceTotals.eventsCount : (wsSummary?.event_count ?? 0))

  const renderWorkspaceOriginChip = (wsId?: string, wsName?: string) => {
    // 外部 Issues 分区已按 external_id 跨规则去重，卡片顶部已展示「项目路径#编号」与平台徽标，不再展示同步规则名避免误解为多个重复来源
    if (!inAggregateMode || effectivePartition === 'external' || !wsName) {
      return null
    }
    return (
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation()
          if (wsId) {
            setSelectedWsId(wsId)
          }
        }}
        title={`点击仅查看工作区「${wsName}」`}
        className="font-mono-tabular inline-flex max-w-[180px] items-center gap-1 truncate rounded border px-1.5 py-0.5 text-[0.75rem] transition-colors hover:opacity-85"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
          color: 'var(--askify-accent)',
        }}
      >
        <FolderGit2 className="h-2.5 w-2.5 shrink-0" />
        <span className="truncate">{wsName}</span>
      </button>
    )
  }

  const renderSourceBadge = (node: WorkspaceTaskNode) => {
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

  const renderExternalLinkBtn = (url?: string, compact = true) => {
    if (!isSafeExternalUrl(url)) {
      return null
    }
    return (
      <a
        href={url}
        target="_blank"
        rel="noopener noreferrer"
        onClick={(e) => e.stopPropagation()}
        title="在新标签页打开原始任务页面"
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
        <span>原链接</span>
      </a>
    )
  }

  const renderKanbanTaskCard = (node: WorkspaceTaskNode, showStatusPill = false) => {
    const hasDocs = (node.docs?.length ?? 0) > 0
    const taskKey = getTaskUniqueKey(node)
    const selected =
      drawerCtx?.kind === 'task' &&
      drawerCtx.task !== undefined &&
      getTaskUniqueKey(drawerCtx.task) === taskKey
    const stColors = statusBadgeColors(node.status)
    const displayTime = formatTaskTimestamp(node.updated_at || node.created_at)
    const labels = node.labels ?? []
    return (
      <article
        key={taskKey}
        onClick={() => openTaskDrawer(node)}
        className="askify-density-card cursor-pointer rounded-lg border p-3 transition-colors hover:opacity-95"
        style={{
          borderColor: selected ? 'var(--askify-accent)' : 'var(--askify-border)',
          background: selected ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
        }}
      >
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0 flex-1">
            {node.external_id && (
              <div
                className="font-mono-tabular mb-0.5 truncate text-[0.75rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                {node.external_id}
              </div>
            )}
            <div
              className="text-[0.93rem] font-medium leading-snug"
              style={{ color: 'var(--askify-text)' }}
            >
              {node.title}
            </div>
          </div>
          {node.priority && (
            <span
              className="font-mono-tabular shrink-0 rounded border px-1.5 py-0.5 text-[0.72rem] font-semibold"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: node.priority === 'P0' ? 'var(--askify-negative)' : 'var(--askify-text)',
              }}
            >
              {node.priority}
            </span>
          )}
        </div>

        {node.description && (
          <p
            className="mt-1.5 line-clamp-2 text-[0.82rem] leading-relaxed"
            style={{ color: 'var(--askify-muted)' }}
          >
            {node.description}
          </p>
        )}

        <div className="mt-2.5 flex flex-wrap items-center gap-1.5 text-[0.75rem]">
          {renderSourceBadge(node)}
          {showStatusPill && (
            <span
              className="rounded-full px-1.5 py-0.5 text-[0.72rem] font-medium"
              style={{ background: stColors.bg, color: stColors.fg }}
            >
              {TASK_STATUS_LABEL_MAP[node.status.toLowerCase()] ?? node.status}
            </span>
          )}
          {renderWorkspaceOriginChip(node.workspace_id, node.workspace_name)}
          {node.milestone && (
            <span
              className="font-mono-tabular inline-flex max-w-[150px] items-center gap-0.5 truncate rounded border px-1.5 py-0.5 text-[0.72rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-accent)',
              }}
              title={`里程碑: ${node.milestone}`}
            >
              <Flag className="h-2.5 w-2.5 shrink-0 opacity-80" />
              <span className="truncate">{node.milestone}</span>
            </span>
          )}
          {node.scope && (
            <span
              className="font-mono-tabular rounded px-1.5 py-0.5"
              style={{ background: 'var(--askify-raised)', color: 'var(--askify-accent)' }}
            >
              {node.scope}
            </span>
          )}
          {labels.slice(0, 4).map((lb) => (
            <span
              key={lb}
              className="inline-flex max-w-[140px] items-center gap-0.5 truncate rounded-full border px-1.5 py-0.5 text-[0.72rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
              title={lb}
            >
              <Tag className="h-2.5 w-2.5 shrink-0 opacity-70" />
              <span className="truncate">{lb}</span>
            </span>
          ))}
          {labels.length > 4 && (
            <span
              className="font-mono-tabular text-[0.72rem]"
              style={{ color: 'var(--askify-muted)' }}
            >
              +{labels.length - 4}
            </span>
          )}
          {node.parent && (
            <span
              className="font-mono-tabular truncate rounded px-1.5 py-0.5"
              style={{ background: 'var(--askify-raised)', color: 'var(--askify-muted)' }}
              title={`父任务: ${node.parent}`}
            >
              ↳ {node.parent}
            </span>
          )}
          {(node.repos ?? [])
            .filter((repo) => !node.external_id?.toLowerCase().startsWith(`${repo.toLowerCase()}#`))
            .slice(0, 2)
            .map((repo) => (
              <span
                key={repo}
                className="font-mono-tabular truncate rounded px-1.5 py-0.5"
                style={{ background: 'var(--askify-raised)', color: 'var(--askify-muted)' }}
              >
                {repo}
              </span>
            ))}
        </div>

        <div
          className="mt-2.5 flex items-center justify-between gap-2 border-t pt-2 text-[0.75rem]"
          style={{ borderColor: 'var(--askify-rule)' }}
        >
          <span
            className="font-mono-tabular truncate"
            style={{ color: 'var(--askify-muted)' }}
            title={
              node.updated_at
                ? `更新: ${node.updated_at}${node.created_at ? ` · 创建: ${node.created_at}` : ''}`
                : node.created_at || node.dir_name
            }
          >
            {displayTime || node.dir_name}
          </span>
          <div className="flex flex-wrap items-center justify-end gap-1">
            {renderExternalLinkBtn(node.external_url, true)}
            {hasDocs ? (
              (node.docs ?? []).slice(0, 3).map((docPath) => (
                <button
                  key={docPath}
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation()
                    openTaskDrawer(node, docPath)
                  }}
                  className="font-mono-tabular inline-flex items-center gap-0.5 rounded border px-1.5 py-0.5 transition-colors hover:opacity-85"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <FileText className="h-2.5 w-2.5" />
                  <span>{shortDocLabel(docPath, node.rel_dir || node.dir_name)}</span>
                </button>
              ))
            ) : !isSafeExternalUrl(node.external_url) ? (
              <span style={{ color: 'var(--askify-muted)' }}>无文档</span>
            ) : null}
          </div>
        </div>
      </article>
    )
  }

  return (
    <div
      className="relative flex min-h-0 flex-1 flex-col overflow-hidden"
      style={{ background: 'var(--askify-surface)' }}
    >
      {/* 顶栏：三分区切换（本地工作区 / 内置项目 / 外部 Issues）+ 分区内选择器 + 子模块切换 + 同步或内置创建 */}
      <div
        className="askify-density-pad flex flex-wrap items-center justify-between gap-2.5 border-b px-4 py-2.5"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <div
            className="inline-flex shrink-0 items-center rounded-md border p-0.5 text-xs"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            {(
              [
                ['local', '本地工作区', FolderGit2, localWorkspaces.length],
                ['builtin', '内置项目', Layers, builtinWorkspaces.length],
                ...(externalWorkspaces.length > 0
                  ? ([['external', '外部 Issues', Globe, externalWorkspaces.length]] as const)
                  : []),
              ] as const
            ).map(([key, label, Icon, count]) => {
              const active = effectivePartition === key
              return (
                <button
                  key={key}
                  type="button"
                  onClick={() => setActivePartition(key)}
                  className="inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs transition-colors"
                  style={{
                    background: active ? 'var(--askify-accent-soft)' : 'transparent',
                    color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    fontWeight: active ? 600 : 400,
                  }}
                >
                  <Icon className="h-3.5 w-3.5" />
                  <span>{label}</span>
                  <span className="font-mono-tabular text-[0.75rem] opacity-80">{count}</span>
                </button>
              )
            })}
          </div>

          {partitionWorkspacesList.length > 0 && (
            <SearchableSelect
              ariaLabel={
                effectivePartition === 'builtin'
                  ? '选择内置项目'
                  : effectivePartition === 'external'
                    ? '选择外部任务源'
                    : '选择观测工作区'
              }
              options={workspaceSelectOptions}
              value={selectedWsId}
              onChange={setSelectedWsId}
              searchPlaceholder={
                effectivePartition === 'builtin'
                  ? '搜索内置项目名称或 ID…'
                  : effectivePartition === 'external'
                    ? '搜索外部任务源、平台或规则名…'
                    : '搜索工作区名称、路径、框架或主机…'
              }
              emptyText={
                effectivePartition === 'builtin'
                  ? '未找到匹配的内置项目'
                  : effectivePartition === 'external'
                    ? '未找到匹配的外部任务源'
                    : '未找到匹配的工作区'
              }
              leadingIcon={
                effectivePartition === 'builtin' ? (
                  <Layers className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                ) : inAggregateMode ? (
                  <Globe className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                ) : (
                  <FolderGit2 className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                )
              }
              triggerClassName="h-7 max-w-[340px]"
              popoverClassName="w-[min(92vw,420px)]"
              footer={
                partitionWorkspacesList.length > 1
                  ? effectivePartition === 'builtin'
                    ? `共 ${partitionWorkspacesList.length} 个内置项目 · 活跃 ${workspaceTotals.active} · 归档 ${workspaceTotals.archived}（↑↓ 选择，Enter 确认）`
                    : effectivePartition === 'external'
                      ? `共 ${partitionWorkspacesList.length} 条同步规则 · 聚合视角自动按外部 ID 去重（↑↓ 选择，Enter 确认）`
                      : `共 ${partitionWorkspacesList.length} 个本地工作区 · 活跃 ${workspaceTotals.active} · 归档 ${workspaceTotals.archived}（↑↓ 选择，Enter 确认）`
                  : undefined
              }
            />
          )}

          {inAggregateMode ? (
            <span
              className="font-mono-tabular rounded-full border px-2 py-0.5 text-[0.79rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-muted)',
              }}
            >
              {effectivePartition === 'external'
                ? `自动去重 · ${partitionWorkspacesList.length} 条同步规则`
                : `本地聚合 · ${partitionWorkspacesList.length} 个仓库${
                    workspaceTotals.activeWorkspaces > 0
                      ? ` · ${workspaceTotals.activeWorkspaces} 仓活跃`
                      : ''
                  }`}
            </span>
          ) : (
            <>
              {wsSummary && (
                <span
                  className="font-mono-tabular rounded-full border px-2 py-0.5 text-[0.79rem]"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  {frameworkBadgeLabel(wsSummary.kind)} · {wsSummary.data_dir_name}
                  {wsSummary.source_mode === 'remote' && wsSummary.source_host
                    ? ` · @${wsSummary.source_host}`
                    : ''}
                </span>
              )}
              {partitionWorkspacesList.length > 1 && (
                <button
                  type="button"
                  onClick={() => setSelectedWsId(partitionAggregateId)}
                  className="inline-flex h-6 items-center gap-1 rounded-full border px-2 text-[0.79rem] transition-colors hover:opacity-85"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-accent)',
                  }}
                  title={
                    effectivePartition === 'external'
                      ? '切回全部外部 Issues（自动去重）'
                      : '切回全部本地工作区视角'
                  }
                >
                  <Globe className="h-3 w-3" />
                  <span>{effectivePartition === 'external' ? '全部外部（去重）' : '查看全部'}</span>
                </button>
              )}
            </>
          )}
        </div>

        <div className="flex items-center gap-2">
          {effectivePartition === 'local' ? (
            <div
              className="inline-flex items-center rounded-md border p-0.5 text-xs"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              {(
                [
                  ['tasks', '任务看板', FolderTree, totalTaskCount],
                  ['roadmaps', '路线图', MapIcon, roadmapMilestoneCount],
                  ['specs', 'Spec 体检', BookOpen, specTotalCount],
                  ['telemetry', '调用统计', BarChart3, eventTotalCount],
                ] as const
              ).map(([key, label, Icon, count]) => {
                const active = effectiveSubTab === key
                return (
                  <button
                    key={key}
                    type="button"
                    onClick={() => setSubTab(key)}
                    className="inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs transition-colors"
                    style={{
                      background: active ? 'var(--askify-accent-soft)' : 'transparent',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    <Icon className="h-3.5 w-3.5" />
                    <span>{label}</span>
                    <span className="font-mono-tabular text-[0.75rem] opacity-80">{count}</span>
                  </button>
                )
              })}
            </div>
          ) : (
            <div
              className="inline-flex items-center rounded-md border p-0.5 text-xs"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              {(
                [
                  ['tasks', '任务看板', FolderTree, totalTaskCount],
                  ['roadmaps', '路线图', MapIcon, roadmapMilestoneCount],
                ] as const
              ).map(([key, label, Icon, count]) => {
                const active = effectiveSubTab === key
                return (
                  <button
                    key={key}
                    type="button"
                    onClick={() => setSubTab(key)}
                    className="inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs transition-colors"
                    style={{
                      background: active ? 'var(--askify-accent-soft)' : 'transparent',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    <Icon className="h-3.5 w-3.5" />
                    <span>{label}</span>
                    <span className="font-mono-tabular text-[0.75rem] opacity-80">{count}</span>
                  </button>
                )
              })}
            </div>
          )}

          {effectivePartition === 'builtin' ? (
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                onClick={() => setBuiltinModalMode('workspace')}
                className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-opacity hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                <Plus className="h-3.5 w-3.5" />
                <span>新建项目</span>
              </button>
              {builtinWorkspaces.length > 0 && (
                <>
                  <button
                    type="button"
                    onClick={() => setBuiltinModalMode('roadmap')}
                    className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-opacity hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <Plus className="h-3.5 w-3.5" />
                    <span>路线图</span>
                  </button>
                  {(overview?.roadmaps?.length ?? 0) > 0 && (
                    <button
                      type="button"
                      onClick={() => setBuiltinModalMode('milestone')}
                      className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-opacity hover:opacity-85"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <Plus className="h-3.5 w-3.5" />
                      <span>里程碑</span>
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => setBuiltinModalMode('task')}
                    className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-medium text-white transition-opacity hover:opacity-90"
                    style={{ background: 'var(--askify-accent)' }}
                  >
                    <Plus className="h-3.5 w-3.5" />
                    <span>新建任务</span>
                  </button>
                </>
              )}
            </div>
          ) : (
            (() => {
              const hasActiveProgress = syncProgressItems.some((item) =>
                isSyncProgressRunning(item),
              )
              const isSyncBusy = syncing || hasActiveProgress
              const singleExternalWs =
                effectivePartition === 'external' && !inAggregateMode
                  ? (partitionWorkspacesList.find((w) => w.id === selectedWsId) ?? null)
                  : null
              const lookbackText = formatSyncLookbackLabel(syncLookback)
              const primaryLabel = isSyncBusy
                ? '同步中…'
                : effectivePartition === 'local'
                  ? '同步本地'
                  : singleExternalWs
                    ? '同步当前源'
                    : '同步外部'
              const primaryTitle =
                effectivePartition === 'local'
                  ? '仅扫描本地工作区目录（毫秒级，不触碰外部任务源）'
                  : singleExternalWs
                    ? `仅同步「${singleExternalWs.name}」（回看窗口：${lookbackText}）`
                    : `同步全部外部任务源并唤醒边缘采集节点（回看窗口：${lookbackText}）`
              const handlePrimaryClick = () => {
                if (effectivePartition === 'local') {
                  void handleTriggerSync({ scope: 'local' })
                } else if (singleExternalWs) {
                  void handleTriggerSync({
                    scope: 'external',
                    sourceId: singleExternalWs.id,
                    sourceName: singleExternalWs.name,
                  })
                } else {
                  void handleTriggerSync({ scope: 'external' })
                }
              }
              return (
                <div className="flex items-center gap-1.5">
                  {effectivePartition === 'external' && (
                    <SyncLookbackPicker
                      value={syncLookback}
                      onChange={setSyncLookback}
                      disabled={syncing || loading}
                    />
                  )}
                  <div ref={syncMenuRef} className="relative inline-flex items-center">
                    <button
                      type="button"
                      disabled={syncing || loading}
                      onClick={handlePrimaryClick}
                      title={primaryTitle}
                      className="inline-flex h-7 items-center gap-1 rounded-l-md border border-r-0 px-2.5 text-xs transition-colors disabled:opacity-50"
                      style={{
                        borderColor: isSyncBusy ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: isSyncBusy
                          ? 'var(--askify-accent-soft)'
                          : 'var(--askify-surface)',
                        color: isSyncBusy ? 'var(--askify-accent)' : 'var(--askify-text)',
                      }}
                    >
                      <RefreshCw
                        className={`h-3.5 w-3.5 ${isSyncBusy || loading ? 'animate-spin' : ''}`}
                      />
                      <span className="hidden sm:inline">{primaryLabel}</span>
                    </button>
                    <button
                      type="button"
                      disabled={syncing || loading}
                      onClick={() => setSyncMenuOpen((prev) => !prev)}
                      title="选择同步范围或全量校准"
                      aria-label="选择同步范围"
                      className="inline-flex h-7 items-center justify-center rounded-r-md border px-1.5 text-xs transition-colors disabled:opacity-50"
                      style={{
                        borderColor:
                          isSyncBusy || syncMenuOpen
                            ? 'var(--askify-accent)'
                            : 'var(--askify-border)',
                        background:
                          isSyncBusy || syncMenuOpen
                            ? 'var(--askify-accent-soft)'
                            : 'var(--askify-surface)',
                        color:
                          isSyncBusy || syncMenuOpen
                            ? 'var(--askify-accent)'
                            : 'var(--askify-muted)',
                      }}
                    >
                      <ChevronDown
                        className={`h-3.5 w-3.5 transition-transform ${syncMenuOpen ? 'rotate-180' : ''}`}
                      />
                    </button>

                    {syncMenuOpen && (
                      <div
                        className="absolute right-0 top-[calc(100%+6px)] z-40 max-h-[75vh] w-80 overflow-y-auto rounded-xl border p-1.5 shadow-lg"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        {externalWorkspaces.length > 0 && (
                          <>
                            <div className="flex items-center justify-between px-2.5 pb-1 pt-1 text-[0.75rem]">
                              <span
                                className="font-semibold"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                仅同步单个外部源
                              </span>
                              <span
                                className="font-mono-tabular"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                窗口：{lookbackText}
                              </span>
                            </div>
                            <div className="space-y-0.5">
                              {externalWorkspaces.map((ws) => {
                                const isCurrent = singleExternalWs?.id === ws.id
                                return (
                                  <div
                                    key={ws.id}
                                    className="flex items-center gap-1 rounded-lg px-1.5 py-1 transition-colors"
                                    style={{ background: 'transparent' }}
                                    onMouseEnter={(e) => {
                                      e.currentTarget.style.background = 'var(--askify-raised)'
                                    }}
                                    onMouseLeave={(e) => {
                                      e.currentTarget.style.background = 'transparent'
                                    }}
                                  >
                                    <button
                                      type="button"
                                      onClick={() =>
                                        void handleTriggerSync({
                                          scope: 'external',
                                          sourceId: ws.id,
                                          sourceName: ws.name,
                                        })
                                      }
                                      title={`仅同步「${ws.name}」（回看窗口：${lookbackText}）`}
                                      className="flex min-w-0 flex-1 items-center gap-1.5 px-1 py-0.5 text-left text-xs"
                                    >
                                      <span
                                        className="shrink-0 rounded border px-1.5 py-0.5 text-[0.72rem] font-medium"
                                        style={{
                                          borderColor: 'var(--askify-border)',
                                          background: 'var(--askify-raised)',
                                          color: 'var(--askify-muted)',
                                        }}
                                      >
                                        {getSourceDisplayLabel(ws.kind)}
                                      </span>
                                      <span className="min-w-0 flex-1 truncate font-medium">
                                        {ws.name}
                                      </span>
                                      {ws.source_mode === 'remote' && ws.source_host && (
                                        <span
                                          className="font-mono-tabular shrink-0 text-[0.72rem]"
                                          style={{ color: 'var(--askify-muted)' }}
                                        >
                                          @{ws.source_host}
                                        </span>
                                      )}
                                      {isCurrent && (
                                        <span
                                          className="shrink-0 rounded px-1 py-0.5 text-[0.68rem] font-medium"
                                          style={{
                                            background: 'var(--askify-accent-soft)',
                                            color: 'var(--askify-accent)',
                                          }}
                                        >
                                          当前
                                        </span>
                                      )}
                                    </button>
                                    <button
                                      type="button"
                                      onClick={(e) => {
                                        e.stopPropagation()
                                        void handleTriggerSync({
                                          scope: 'external',
                                          sourceId: ws.id,
                                          sourceName: ws.name,
                                          forceFull: true,
                                        })
                                      }}
                                      title={`仅对「${ws.name}」执行全量校准（修复历史工单状态）`}
                                      className="shrink-0 rounded border px-1.5 py-0.5 text-[0.75rem] transition-colors hover:opacity-85"
                                      style={{
                                        borderColor: 'var(--askify-border)',
                                        background: 'var(--askify-surface)',
                                        color: 'var(--askify-muted)',
                                      }}
                                    >
                                      全量
                                    </button>
                                  </div>
                                )
                              })}
                            </div>
                            <div
                              className="my-1.5 border-t"
                              style={{ borderColor: 'var(--askify-rule)' }}
                            />
                          </>
                        )}

                        <button
                          type="button"
                          onClick={() => void handleTriggerSync({ scope: 'local' })}
                          className="flex w-full flex-col items-start rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors hover:opacity-90"
                          style={{ background: 'transparent' }}
                          onMouseEnter={(e) => {
                            e.currentTarget.style.background = 'var(--askify-raised)'
                          }}
                          onMouseLeave={(e) => {
                            e.currentTarget.style.background = 'transparent'
                          }}
                        >
                          <span className="font-medium">仅同步本地工作区</span>
                          <span className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                            毫秒级目录哈希扫描，不触碰外部源
                          </span>
                        </button>

                        {externalWorkspaces.length > 0 && (
                          <button
                            type="button"
                            onClick={() => void handleTriggerSync({ scope: 'external' })}
                            className="flex w-full flex-col items-start rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors"
                            style={{ background: 'transparent' }}
                            onMouseEnter={(e) => {
                              e.currentTarget.style.background = 'var(--askify-raised)'
                            }}
                            onMouseLeave={(e) => {
                              e.currentTarget.style.background = 'transparent'
                            }}
                          >
                            <span className="font-medium">同步全部外部源</span>
                            <span
                              className="text-[0.79rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              回看窗口：{lookbackText} · 含边缘采集节点
                            </span>
                          </button>
                        )}

                        <button
                          type="button"
                          onClick={() => void handleTriggerSync({ scope: 'all' })}
                          className="flex w-full flex-col items-start rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors"
                          style={{ background: 'transparent' }}
                          onMouseEnter={(e) => {
                            e.currentTarget.style.background = 'var(--askify-raised)'
                          }}
                          onMouseLeave={(e) => {
                            e.currentTarget.style.background = 'transparent'
                          }}
                        >
                          <span className="font-medium">同步全部（本地 + 外部）</span>
                          <span className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                            外部源按当前窗口（{lookbackText}）回看
                          </span>
                        </button>

                        {externalWorkspaces.length > 0 && (
                          <>
                            <div
                              className="my-1 border-t"
                              style={{ borderColor: 'var(--askify-rule)' }}
                            />
                            <button
                              type="button"
                              onClick={() =>
                                void handleTriggerSync({
                                  scope: 'external',
                                  sourceId: singleExternalWs?.id,
                                  sourceName: singleExternalWs?.name,
                                  forceFull: true,
                                })
                              }
                              className="flex w-full flex-col items-start rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors"
                              style={{ background: 'transparent' }}
                              onMouseEnter={(e) => {
                                e.currentTarget.style.background = 'var(--askify-raised)'
                              }}
                              onMouseLeave={(e) => {
                                e.currentTarget.style.background = 'transparent'
                              }}
                            >
                              <span
                                className="font-medium"
                                style={{ color: 'var(--askify-accent)' }}
                              >
                                {singleExternalWs
                                  ? `全量校准「${singleExternalWs.name}」`
                                  : '全量校准全部外部源'}
                              </span>
                              <span
                                className="text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                忽略增量游标，用于修复较早历史工单状态
                              </span>
                            </button>
                          </>
                        )}
                      </div>
                    )}
                  </div>
                </div>
              )
            })()
          )}
        </div>
      </div>

      {/* 按需展开的实时同步进度条（覆盖直连外部源与边缘采集节点，平时零占位） */}
      {syncProgressItems.length > 0 && (
        <div
          className="space-y-1.5 border-b px-4 py-2 text-xs"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          {syncProgressItems.map((prog) => {
            const running = isSyncProgressRunning(prog)
            const isError = prog.phase === 'error'
            const isDone = prog.phase === 'done'
            const hasPct = (prog.total ?? 0) > 0 && (prog.current ?? 0) >= 0
            const pct = hasPct
              ? Math.min(
                  100,
                  Math.max(4, Math.round(((prog.current ?? 0) / (prog.total ?? 1)) * 100)),
                )
              : isDone
                ? 100
                : 35
            const barColor = isError
              ? 'var(--askify-negative)'
              : isDone
                ? 'var(--askify-positive)'
                : 'var(--askify-accent)'

            return (
              <div key={prog.source_id} className="flex flex-col gap-1">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex min-w-0 flex-wrap items-center gap-2">
                    {running ? (
                      <RefreshCw
                        className="h-3.5 w-3.5 shrink-0 animate-spin"
                        style={{ color: 'var(--askify-accent)' }}
                      />
                    ) : isError ? (
                      <AlertTriangle
                        className="h-3.5 w-3.5 shrink-0"
                        style={{ color: 'var(--askify-negative)' }}
                      />
                    ) : (
                      <CheckCircle2
                        className="h-3.5 w-3.5 shrink-0"
                        style={{ color: 'var(--askify-positive)' }}
                      />
                    )}
                    <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                      {prog.source_name || prog.source_id}
                    </span>
                    {prog.host && (
                      <span
                        className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-muted)',
                        }}
                      >
                        @{prog.host}
                      </span>
                    )}
                    <span
                      className="truncate text-[0.82rem]"
                      style={{ color: isError ? 'var(--askify-negative)' : 'var(--askify-muted)' }}
                    >
                      {isError && prog.error
                        ? `${prog.message || '同步失败'}: ${prog.error}`
                        : prog.message}
                    </span>
                  </div>

                  <div className="flex shrink-0 items-center gap-2">
                    {hasPct && (
                      <span
                        className="font-mono-tabular text-[0.79rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {prog.current}/{prog.total} ({pct}%)
                      </span>
                    )}
                    {isError && prog.source_id && (
                      <button
                        type="button"
                        disabled={Boolean(retryingSourceIds[prog.source_id])}
                        onClick={() => void handleRetrySyncProgress(prog)}
                        className="inline-flex h-5 items-center gap-1 rounded border px-2 text-[0.79rem] font-medium transition-colors hover:opacity-90 disabled:opacity-50"
                        style={{
                          borderColor: 'var(--askify-negative)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-negative)',
                        }}
                      >
                        <RefreshCw
                          className={`h-2.5 w-2.5 ${retryingSourceIds[prog.source_id] ? 'animate-spin' : ''}`}
                        />
                        <span>{retryingSourceIds[prog.source_id] ? '重试中…' : '重试'}</span>
                      </button>
                    )}
                    {onDismissSyncProgress && (
                      <button
                        type="button"
                        onClick={() => onDismissSyncProgress(prog.source_id)}
                        aria-label="关闭同步进度提示"
                        className="inline-flex h-5 w-5 items-center justify-center rounded hover:opacity-80"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        <X className="h-3 w-3" />
                      </button>
                    )}
                  </div>
                </div>

                <div
                  className="h-1 w-full overflow-hidden rounded-full"
                  style={{ background: 'var(--askify-border)' }}
                >
                  <div
                    className={`h-full rounded-full transition-[width] duration-200 ${
                      running && !hasPct ? 'animate-pulse' : ''
                    }`}
                    style={{
                      width: `${pct}%`,
                      background: barColor,
                    }}
                  />
                </div>
              </div>
            )
          })}
        </div>
      )}

      {errorMsg && (
        <div
          className="border-b px-4 py-2 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-negative-bg)',
            color: 'var(--askify-negative)',
          }}
        >
          {errorMsg}
        </div>
      )}

      {/* 主内容区域（不再被右侧固定栏挤压宽度，铺满整个工作纸） */}
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
        {effectivePartition === 'builtin' && builtinWorkspaces.length === 0 ? (
          <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
            <Layers className="h-8 w-8" style={{ color: 'var(--askify-accent)' }} />
            <div className="text-sm font-semibold">还没有内置项目</div>
            <p
              className="max-w-md text-xs leading-relaxed"
              style={{ color: 'var(--askify-muted)' }}
            >
              内置项目是 askify 原生可写的任务、路线图与多文档工作区，完全独立于本地
              FernFlow/Trellis 与外部 Issue 只读同步源。也可直接让 Agent 运行{' '}
              <code className="font-mono-tabular">askify workspace create &lt;id&gt;</code> 创建。
            </p>
            <button
              type="button"
              onClick={() => setBuiltinModalMode('workspace')}
              className="inline-flex items-center gap-1.5 rounded-md px-3.5 py-2 text-xs font-medium text-white transition-opacity hover:opacity-90"
              style={{ background: 'var(--askify-accent)' }}
            >
              <Plus className="h-3.5 w-3.5" />
              <span>创建第一个内置项目</span>
            </button>
          </div>
        ) : loading && !overview ? (
          <div
            className="flex flex-1 items-center justify-center text-xs"
            style={{ color: 'var(--askify-muted)' }}
          >
            正在加载工作区 SQLite 投影…
          </div>
        ) : !overview ? null : effectiveSubTab === 'tasks' ? (
          <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
            {/* 任务工具栏主行：活跃/归档切换 + 看板/列表与分组模式 + 排序 + 搜索 */}
            <div
              className="askify-density-pad flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2"
              style={{ borderColor: 'var(--askify-border)' }}
            >
              <div className="flex flex-wrap items-center gap-2">
                {/* 活跃 / 归档单选切换（计数始终显示服务端真实总数） */}
                <div
                  className="inline-flex items-center rounded-md border p-0.5 text-xs"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  <button
                    type="button"
                    onClick={() => setTaskScope('active')}
                    className="font-mono-tabular inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs transition-colors"
                    style={{
                      background: taskScope === 'active' ? 'var(--askify-surface)' : 'transparent',
                      color:
                        taskScope === 'active' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      fontWeight: taskScope === 'active' ? 600 : 400,
                    }}
                  >
                    <span>活跃任务</span>
                    <span>({activeTaskCount})</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => setTaskScope('archived')}
                    className="font-mono-tabular inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs transition-colors"
                    style={{
                      background:
                        taskScope === 'archived' ? 'var(--askify-surface)' : 'transparent',
                      color:
                        taskScope === 'archived' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      fontWeight: taskScope === 'archived' ? 600 : 400,
                    }}
                  >
                    <Archive className="h-3 w-3" />
                    <span>已归档</span>
                    <span>({archivedTaskCount})</span>
                  </button>
                </div>

                {/* 活跃任务：列表树 vs 看板切换 */}
                {taskScope === 'active' && (
                  <div
                    className="inline-flex items-center rounded-md border p-0.5 text-xs"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    <button
                      type="button"
                      onClick={() => setTaskLayout('kanban')}
                      className="inline-flex items-center gap-1 rounded px-2 py-1 text-xs transition-colors"
                      style={{
                        background:
                          taskLayout === 'kanban' ? 'var(--askify-surface)' : 'transparent',
                        color:
                          taskLayout === 'kanban' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: taskLayout === 'kanban' ? 600 : 400,
                      }}
                    >
                      <Columns3 className="h-3.5 w-3.5" />
                      <span>看板</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => setTaskLayout('list')}
                      className="inline-flex items-center gap-1 rounded px-2 py-1 text-xs transition-colors"
                      style={{
                        background: taskLayout === 'list' ? 'var(--askify-surface)' : 'transparent',
                        color:
                          taskLayout === 'list' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: taskLayout === 'list' ? 600 : 400,
                      }}
                    >
                      <List className="h-3.5 w-3.5" />
                      <span>列表树</span>
                    </button>
                  </div>
                )}

                {/* 看板分组模式：按标准状态 4 列 vs 按自定义标签列（当前视图无标签且未切入标签列时隐藏） */}
                {taskScope === 'active' && taskLayout === 'kanban' && showLabelKanbanToggle && (
                  <div className="relative flex items-center gap-1.5">
                    <div
                      className="inline-flex items-center rounded-md border p-0.5 text-xs"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <button
                        type="button"
                        onClick={() => setBoardPrefs((p) => ({ ...p, groupMode: 'status' }))}
                        className="rounded px-2 py-1 text-xs transition-colors"
                        style={{
                          background:
                            boardPrefs.groupMode === 'status'
                              ? 'var(--askify-surface)'
                              : 'transparent',
                          color:
                            boardPrefs.groupMode === 'status'
                              ? 'var(--askify-accent)'
                              : 'var(--askify-muted)',
                          fontWeight: boardPrefs.groupMode === 'status' ? 600 : 400,
                        }}
                      >
                        按状态列
                      </button>
                      <button
                        type="button"
                        onClick={() => setBoardPrefs((p) => ({ ...p, groupMode: 'label' }))}
                        className="inline-flex items-center gap-1 rounded px-2 py-1 text-xs transition-colors"
                        style={{
                          background:
                            boardPrefs.groupMode === 'label'
                              ? 'var(--askify-surface)'
                              : 'transparent',
                          color:
                            boardPrefs.groupMode === 'label'
                              ? 'var(--askify-accent)'
                              : 'var(--askify-muted)',
                          fontWeight: boardPrefs.groupMode === 'label' ? 600 : 400,
                        }}
                      >
                        <Tag className="h-3 w-3" />
                        <span>按标签列</span>
                      </button>
                    </div>

                    {boardPrefs.groupMode === 'label' && (
                      <button
                        type="button"
                        onClick={() => {
                          setLabelConfigDraft(boardPrefs.customLabelColumns.join(', '))
                          setLabelConfigOpen((v) => !v)
                        }}
                        className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors hover:opacity-85"
                        style={{
                          borderColor: labelConfigOpen
                            ? 'var(--askify-accent)'
                            : 'var(--askify-control)',
                          background: labelConfigOpen
                            ? 'var(--askify-accent-soft)'
                            : 'var(--askify-surface)',
                          color: labelConfigOpen ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        }}
                      >
                        <SlidersHorizontal className="h-3 w-3" />
                        <span>列配置</span>
                      </button>
                    )}

                    {labelConfigOpen && boardPrefs.groupMode === 'label' && (
                      <div
                        className="absolute left-0 top-full z-40 mt-1.5 w-[min(92vw,360px)] rounded-lg border p-3 shadow-lg"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <div className="mb-1.5 flex items-center justify-between text-xs font-semibold">
                          <span>自定义看板标签列</span>
                          <button
                            type="button"
                            onClick={() => setLabelConfigOpen(false)}
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            <X className="h-3.5 w-3.5" />
                          </button>
                        </div>
                        <p
                          className="mb-2 text-[0.79rem] leading-relaxed"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          逗号分隔要横向展开的标签名，未命中任务自动归入「其他」列（支持 GitLab
                          scoped label 后缀匹配）。
                        </p>
                        <input
                          type="text"
                          value={labelConfigDraft}
                          onChange={(e) => setLabelConfigDraft(e.target.value)}
                          placeholder="例如：bug, feat, ops"
                          className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-raised)',
                            color: 'var(--askify-text)',
                          }}
                        />
                        {taskFacets.labels.length > 0 && (
                          <div className="mt-2">
                            <div
                              className="mb-1 text-[0.75rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              点击快速加入当前视图标签：
                            </div>
                            <div className="flex max-h-24 flex-wrap gap-1 overflow-y-auto">
                              {taskFacets.labels.slice(0, 18).map((item) => {
                                const currentList = parseCustomLabelList(labelConfigDraft)
                                const included = currentList.some(
                                  (v) => v.toLowerCase() === item.value.toLowerCase(),
                                )
                                return (
                                  <button
                                    key={item.value}
                                    type="button"
                                    onClick={() => {
                                      const next = included
                                        ? currentList.filter(
                                            (v) => v.toLowerCase() !== item.value.toLowerCase(),
                                          )
                                        : [...currentList, item.value]
                                      setLabelConfigDraft(next.join(', '))
                                    }}
                                    className="rounded-full border px-2 py-0.5 text-[0.75rem] transition-colors"
                                    style={{
                                      borderColor: included
                                        ? 'var(--askify-accent)'
                                        : 'var(--askify-border)',
                                      background: included
                                        ? 'var(--askify-accent-soft)'
                                        : 'var(--askify-raised)',
                                      color: included
                                        ? 'var(--askify-accent)'
                                        : 'var(--askify-muted)',
                                    }}
                                  >
                                    {item.label} ({item.count})
                                  </button>
                                )
                              })}
                            </div>
                          </div>
                        )}
                        <div className="mt-3 flex justify-end gap-2">
                          <button
                            type="button"
                            onClick={() => setLabelConfigOpen(false)}
                            className="rounded-md border px-2.5 py-1 text-xs"
                            style={{
                              borderColor: 'var(--askify-border)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            取消
                          </button>
                          <button
                            type="button"
                            onClick={() => {
                              const parsed = parseCustomLabelList(labelConfigDraft)
                              setBoardPrefs((p) => ({
                                ...p,
                                customLabelColumns:
                                  parsed.length > 0 ? parsed : ['bug', 'feat', 'ops'],
                              }))
                              setLabelConfigOpen(false)
                            }}
                            className="rounded-md px-3 py-1 text-xs font-medium"
                            style={{
                              background: 'var(--askify-accent)',
                              color: 'var(--askify-accent-fg)',
                            }}
                          >
                            应用列配置
                          </button>
                        </div>
                      </div>
                    )}
                  </div>
                )}
              </div>

              {/* 排序 + 关键词搜索框 */}
              <div className="flex flex-wrap items-center gap-2">
                <select
                  aria-label="任务排序方式"
                  value={taskFilter.sort}
                  onChange={(e) => updateTaskFilter({ sort: e.target.value as TaskSortOrder })}
                  className="h-7 rounded-md border px-2 text-xs outline-none"
                  style={{
                    borderColor:
                      taskFilter.sort !== 'default'
                        ? 'var(--askify-accent)'
                        : 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {(Object.keys(TASK_SORT_LABEL) as TaskSortOrder[]).map((k) => (
                    <option key={k} value={k}>
                      {TASK_SORT_LABEL[k]}
                    </option>
                  ))}
                </select>

                <div className="relative w-60">
                  <Search
                    className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
                    style={{ color: 'var(--askify-muted)' }}
                  />
                  <input
                    type="search"
                    value={taskFilter.query}
                    onChange={(e) => updateTaskFilter({ query: e.target.value })}
                    placeholder={
                      taskScope === 'archived'
                        ? '搜索归档标题、#ID、标签或正文…'
                        : '过滤标题、#ID、标签、仓库…'
                    }
                    className="h-7 w-full rounded-md border pl-8 pr-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
              </div>
            </div>

            {/* 主筛选行：时间筛选（维度 + 快捷/自定义范围）+ 多维多选下拉（来源 / 状态 / 优先级 / 标签 / 负责人） */}
            <div
              className="askify-density-pad flex flex-wrap items-center gap-2 border-b px-4 py-2"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              {/* 统一时间筛选器（与顶栏同步回看选择器一致的「相对 / 日历 / 自定义」弹窗） */}
              <TaskTimeRangePicker
                timeField={taskFilter.timeField}
                timePreset={taskFilter.timePreset}
                since={taskFilter.since}
                until={taskFilter.until}
                onChange={updateTaskFilter}
              />

              {hasAnyDimensionFilter && (
                <div className="h-4 w-px shrink-0" style={{ background: 'var(--askify-border)' }} />
              )}

              {/* 多维多选下拉控件：仅展示当前视图存在有效选项（或已选中值）的维度 */}
              {showRepoFilter && (
                <SearchableMultiSelect
                  label="仓库"
                  options={repoSelectOptions}
                  values={taskFilter.repos}
                  onChange={(repos) => updateTaskFilter({ repos })}
                  searchPlaceholder="搜索仓库或项目路径…"
                  emptyText="当前视图暂无仓库"
                  popoverClassName="w-[min(92vw,360px)]"
                />
              )}
              {showSourceFilter && (
                <SearchableMultiSelect
                  label="来源"
                  options={sourceSelectOptions}
                  values={taskFilter.sources}
                  onChange={(sources) => updateTaskFilter({ sources })}
                  searchPlaceholder="搜索任务来源…"
                  emptyText="暂无来源"
                />
              )}
              {showStatusFilter && (
                <SearchableMultiSelect
                  label="状态"
                  options={statusSelectOptions}
                  values={taskFilter.statuses}
                  onChange={(statuses) => updateTaskFilter({ statuses })}
                  searchPlaceholder="搜索任务状态…"
                  emptyText="暂无状态"
                />
              )}
              {showPriorityFilter && (
                <SearchableMultiSelect
                  label="优先级"
                  options={prioritySelectOptions}
                  values={taskFilter.priorities}
                  onChange={(priorities) => updateTaskFilter({ priorities })}
                  searchPlaceholder="搜索优先级…"
                  emptyText="暂无优先级"
                />
              )}
              {showMilestoneFilter && (
                <SearchableMultiSelect
                  label="里程碑"
                  options={milestoneSelectOptions}
                  values={taskFilter.milestones}
                  onChange={(milestones) => updateTaskFilter({ milestones })}
                  searchPlaceholder="搜索里程碑…"
                  emptyText="当前视图暂无里程碑"
                />
              )}
              {showLabelFilter && (
                <SearchableMultiSelect
                  label="标签"
                  options={labelSelectOptions}
                  values={taskFilter.labels}
                  onChange={(labels) => updateTaskFilter({ labels })}
                  searchPlaceholder="搜索标签…"
                  emptyText="当前视图暂无标签"
                />
              )}
              {showAssigneeFilter && (
                <SearchableMultiSelect
                  label="负责人"
                  options={assigneeSelectOptions}
                  values={taskFilter.assignees}
                  onChange={(assignees) => updateTaskFilter({ assignees })}
                  searchPlaceholder="搜索负责人…"
                  emptyText="暂无负责人"
                />
              )}
            </div>

            {/* 独立次行：已选筛选条件芯片条（绝不覆盖或挤占主筛选行） */}
            {filtersActive && (
              <div
                className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-1.5 text-[0.79rem]"
                style={{ borderColor: 'var(--askify-rule)', background: 'var(--askify-surface)' }}
              >
                <div className="flex flex-wrap items-center gap-1.5">
                  <span
                    className="font-mono-tabular shrink-0"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {taskScope === 'archived'
                      ? `命中 ${archiveTotal} / ${archivedTaskCount} 条`
                      : `命中 ${filteredActiveTasks.length} / ${activeTaskCount} 条`}
                  </span>
                  {activeFilterChips.map((chip) => (
                    <button
                      key={chip.key}
                      type="button"
                      onClick={() => removeFilterChip(chip)}
                      title="点击移除该筛选条件"
                      className="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[0.79rem] transition-opacity hover:opacity-80"
                      style={{
                        borderColor: 'var(--askify-accent)',
                        background: 'var(--askify-accent-soft)',
                        color: 'var(--askify-accent)',
                      }}
                    >
                      <span>{chip.text}</span>
                      <X className="h-3 w-3 shrink-0" />
                    </button>
                  ))}
                </div>

                <button
                  type="button"
                  onClick={resetTaskFilters}
                  className="shrink-0 rounded border px-2 py-0.5 text-[0.79rem] transition-colors hover:opacity-85"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  清空筛选
                </button>
              </div>
            )}

            {/* 归档模式：按月单选筛选条 */}
            {taskScope === 'archived' && availableArchiveMonths.length > 0 && (
              <div
                className="flex items-center gap-1.5 overflow-x-auto border-b px-4 py-2"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
              >
                <button
                  type="button"
                  onClick={() => {
                    setArchiveMonth('all')
                    setArchiveLimit(80)
                  }}
                  className="font-mono-tabular shrink-0 rounded-full border px-2.5 py-0.5 text-[0.79rem] transition-colors"
                  style={{
                    borderColor:
                      archiveMonth === 'all' ? 'var(--askify-accent)' : 'var(--askify-border)',
                    background:
                      archiveMonth === 'all'
                        ? 'var(--askify-accent-soft)'
                        : 'var(--askify-surface)',
                    color: archiveMonth === 'all' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    fontWeight: archiveMonth === 'all' ? 600 : 400,
                  }}
                >
                  全部月份 ({archivedTaskCount})
                </button>
                {availableArchiveMonths.map((m) => {
                  const active = archiveMonth === m.month
                  return (
                    <button
                      key={m.month}
                      type="button"
                      onClick={() => {
                        setArchiveMonth(m.month)
                        setArchiveLimit(80)
                      }}
                      className="font-mono-tabular shrink-0 rounded-full border px-2.5 py-0.5 text-[0.79rem] transition-colors"
                      style={{
                        borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {m.month} ({m.count})
                    </button>
                  )
                })}
              </div>
            )}

            {/* 任务主体：活跃看板（状态列 / 自定义标签列） / 活跃列表树 / 归档任务列表 */}
            {taskScope === 'active' && taskLayout === 'kanban' ? (
              <div className="askify-density-board flex-1 overflow-x-auto overflow-y-hidden p-4">
                {boardPrefs.groupMode === 'status' ? (
                  <div className="grid h-full min-w-[820px] grid-cols-4 gap-3.5">
                    {kanbanColumns.map((col) => (
                      <section
                        key={col.key}
                        className="flex min-h-0 flex-col overflow-hidden rounded-xl border"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                        }}
                      >
                        <header
                          className="flex shrink-0 items-center justify-between border-b px-3 py-2.5"
                          style={{ borderColor: 'var(--askify-border)' }}
                        >
                          <div className="flex items-center gap-2 text-xs font-semibold">
                            <span
                              className="h-2 w-2 rounded-full"
                              style={{ background: KANBAN_COLUMN_ACCENT[col.key] }}
                            />
                            <span>{col.label}</span>
                          </div>
                          <span
                            className="font-mono-tabular rounded-full border px-2 py-0.5 text-[0.79rem]"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            {col.items.length}
                          </span>
                        </header>

                        <div className="flex-1 space-y-2.5 overflow-y-auto p-2.5">
                          {col.items.length === 0 ? (
                            <div
                              className="rounded-lg border border-dashed py-8 text-center text-[0.82rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              暂无任务
                            </div>
                          ) : (
                            col.items.map((node) => renderKanbanTaskCard(node, false))
                          )}
                        </div>
                      </section>
                    ))}
                  </div>
                ) : (
                  <div className="flex h-full min-w-max gap-3.5">
                    {labelKanbanColumns.map((col) => (
                      <section
                        key={col.key}
                        className="flex min-h-0 w-[300px] shrink-0 flex-col overflow-hidden rounded-xl border"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                        }}
                      >
                        <header
                          className="flex shrink-0 items-center justify-between border-b px-3 py-2.5"
                          style={{ borderColor: 'var(--askify-border)' }}
                        >
                          <div className="flex min-w-0 items-center gap-1.5 text-xs font-semibold">
                            <Tag
                              className="h-3.5 w-3.5 shrink-0"
                              style={{
                                color: col.isOther ? 'var(--askify-muted)' : 'var(--askify-accent)',
                              }}
                            />
                            <span className="truncate">{col.label}</span>
                          </div>
                          <span
                            className="font-mono-tabular rounded-full border px-2 py-0.5 text-[0.79rem]"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            {col.items.length}
                          </span>
                        </header>

                        <div className="flex-1 space-y-2.5 overflow-y-auto p-2.5">
                          {col.items.length === 0 ? (
                            <div
                              className="rounded-lg border border-dashed py-8 text-center text-[0.82rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              暂无匹配任务
                            </div>
                          ) : (
                            col.items.map((node) => renderKanbanTaskCard(node, true))
                          )}
                        </div>
                      </section>
                    ))}
                  </div>
                )}
              </div>
            ) : taskScope === 'active' ? (
              /* 活跃任务列表树视图 */
              <div className="flex-1 overflow-y-auto">
                {flattenedActiveTasks.length === 0 ? (
                  <div
                    className="flex h-48 items-center justify-center text-xs"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    当前筛选条件下暂无活跃任务
                  </div>
                ) : (
                  flattenedActiveTasks.map(({ node, depth }) => {
                    const stColors = statusBadgeColors(node.status)
                    const taskKey = getTaskUniqueKey(node)
                    const selected =
                      drawerCtx?.kind === 'task' &&
                      drawerCtx.task !== undefined &&
                      getTaskUniqueKey(drawerCtx.task) === taskKey
                    return (
                      <div
                        key={taskKey}
                        onClick={() => openTaskDrawer(node)}
                        className="askify-density-row flex cursor-pointer flex-col gap-1.5 border-b px-4 py-3 transition-colors hover:opacity-95"
                        style={{
                          borderColor: 'var(--askify-rule)',
                          paddingLeft: `${16 + depth * 22}px`,
                          background: selected ? 'var(--askify-accent-soft)' : 'transparent',
                        }}
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex min-w-0 flex-wrap items-center gap-2">
                            {depth > 0 && (
                              <span
                                className="font-mono-tabular text-xs"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                ↳
                              </span>
                            )}
                            {renderSourceBadge(node)}
                            {renderWorkspaceOriginChip(node.workspace_id, node.workspace_name)}
                            <span
                              className="rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                              style={{ background: stColors.bg, color: stColors.fg }}
                            >
                              {TASK_STATUS_LABEL[node.status] ?? node.status}
                            </span>
                            {node.priority && (
                              <span
                                className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.75rem] font-semibold"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-raised)',
                                  color:
                                    node.priority === 'P0'
                                      ? 'var(--askify-negative)'
                                      : 'var(--askify-text)',
                                }}
                              >
                                {node.priority}
                              </span>
                            )}
                            {node.external_id && (
                              <span
                                className="font-mono-tabular text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {node.external_id}
                              </span>
                            )}
                            <span
                              className="text-[0.96rem] font-medium"
                              style={{ color: 'var(--askify-text)' }}
                            >
                              {node.title}
                            </span>
                          </div>
                          <span
                            className="font-mono-tabular text-[0.79rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {formatTaskTimestamp(node.updated_at || node.created_at) ||
                              node.dir_name}
                          </span>
                        </div>

                        {node.description && (
                          <p
                            className="line-clamp-2 text-xs leading-relaxed"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {node.description}
                          </p>
                        )}

                        <div className="flex flex-wrap items-center gap-2 pt-0.5 text-[0.79rem]">
                          <span
                            className="font-mono-tabular"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {node.external_id || node.dir_name}
                          </span>
                          {node.assignee && (
                            <span
                              className="font-mono-tabular"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              @{node.assignee}
                            </span>
                          )}
                          {node.milestone && (
                            <span
                              className="font-mono-tabular inline-flex items-center gap-0.5 rounded border px-1.5 py-0.5 text-[0.75rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-accent)',
                              }}
                              title={`里程碑: ${node.milestone}`}
                            >
                              <Flag className="h-2.5 w-2.5 shrink-0 opacity-80" />
                              <span>{node.milestone}</span>
                            </span>
                          )}
                          {node.scope && (
                            <span
                              className="font-mono-tabular rounded px-1.5 py-0.5"
                              style={{
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-accent)',
                              }}
                            >
                              scope:{node.scope}
                            </span>
                          )}
                          {(node.labels ?? []).map((lb) => (
                            <span
                              key={lb}
                              className="inline-flex items-center gap-0.5 rounded-full border px-1.5 py-0.5 text-[0.75rem]"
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
                          {(node.repos ?? []).map((repo) => (
                            <span
                              key={repo}
                              className="font-mono-tabular rounded px-1.5 py-0.5"
                              style={{
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {repo}
                            </span>
                          ))}
                          {renderExternalLinkBtn(node.external_url, true)}
                          {(node.docs ?? []).map((docPath) => (
                            <button
                              key={docPath}
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation()
                                openTaskDrawer(node, docPath)
                              }}
                              className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 transition-colors hover:opacity-85"
                              style={{
                                borderColor: 'var(--askify-control)',
                                background: 'var(--askify-surface)',
                                color: 'var(--askify-text)',
                              }}
                            >
                              <FileText className="h-3 w-3" />
                              <span>{shortDocLabel(docPath, node.rel_dir || node.dir_name)}</span>
                            </button>
                          ))}
                        </div>
                      </div>
                    )
                  })
                )}
              </div>
            ) : (
              /* 已归档任务视图（支持老 Trellis 按月归档 + 全文正文检索 + 点击抽屉阅读） */
              <div className="flex-1 overflow-y-auto">
                <div
                  className="flex items-center justify-between border-b px-4 py-1.5 text-[0.79rem]"
                  style={{ borderColor: 'var(--askify-rule)', color: 'var(--askify-muted)' }}
                >
                  <span className="font-mono-tabular">
                    匹配归档任务 {archiveTotal} 条（当前展示 {archiveTasks.length} 条）
                  </span>
                  <span>点击任意归档任务或文档芯片在半屏抽屉阅读全文</span>
                </div>

                {archiveLoading && archiveTasks.length === 0 ? (
                  <div
                    className="flex h-48 items-center justify-center text-xs"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    正在检索归档任务…
                  </div>
                ) : archiveTasks.length === 0 ? (
                  <div
                    className="flex h-48 items-center justify-center text-xs"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    当前月份或搜索词下暂无已归档任务
                  </div>
                ) : (
                  <>
                    {archiveTasks.map((node) => {
                      const stColors = statusBadgeColors(node.status)
                      const key = getTaskUniqueKey(node)
                      const selected =
                        drawerCtx?.kind === 'task' &&
                        drawerCtx.task !== undefined &&
                        getTaskUniqueKey(drawerCtx.task) === key
                      return (
                        <div
                          key={key}
                          onClick={() => openTaskDrawer(node)}
                          className="askify-density-row flex cursor-pointer flex-col gap-1.5 border-b px-4 py-3 transition-colors hover:opacity-95"
                          style={{
                            borderColor: 'var(--askify-rule)',
                            background: selected ? 'var(--askify-accent-soft)' : 'transparent',
                          }}
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex min-w-0 flex-wrap items-center gap-2">
                              {renderSourceBadge(node)}
                              {renderWorkspaceOriginChip(node.workspace_id, node.workspace_name)}
                              {node.archive_month && (
                                <span
                                  className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.75rem]"
                                  style={{
                                    borderColor: 'var(--askify-border)',
                                    background: 'var(--askify-raised)',
                                    color: 'var(--askify-muted)',
                                  }}
                                >
                                  {node.archive_month}
                                </span>
                              )}
                              <span
                                className="rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                                style={{ background: stColors.bg, color: stColors.fg }}
                              >
                                {TASK_STATUS_LABEL[node.status] ?? node.status}
                              </span>
                              {node.priority && (
                                <span
                                  className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.75rem]"
                                  style={{
                                    borderColor: 'var(--askify-border)',
                                    background: 'var(--askify-raised)',
                                    color: 'var(--askify-muted)',
                                  }}
                                >
                                  {node.priority}
                                </span>
                              )}
                              {node.external_id && (
                                <span
                                  className="font-mono-tabular text-[0.79rem]"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  {node.external_id}
                                </span>
                              )}
                              <span
                                className="text-[0.96rem] font-medium"
                                style={{ color: 'var(--askify-text)' }}
                              >
                                {node.title}
                              </span>
                            </div>
                            <span
                              className="font-mono-tabular text-[0.79rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {formatTaskTimestamp(
                                node.completed_at || node.updated_at || node.created_at,
                              ) || node.dir_name}
                            </span>
                          </div>

                          {node.description && (
                            <p
                              className="line-clamp-2 text-xs leading-relaxed"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {node.description}
                            </p>
                          )}

                          <div className="flex flex-wrap items-center gap-2 pt-0.5 text-[0.79rem]">
                            <span
                              className="font-mono-tabular"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {node.external_id || node.dir_name}
                            </span>
                            {node.milestone && (
                              <span
                                className="font-mono-tabular inline-flex items-center gap-0.5 rounded border px-1.5 py-0.5 text-[0.75rem]"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-accent)',
                                }}
                                title={`里程碑: ${node.milestone}`}
                              >
                                <Flag className="h-2.5 w-2.5 shrink-0 opacity-80" />
                                <span>{node.milestone}</span>
                              </span>
                            )}
                            {(node.labels ?? []).map((lb) => (
                              <span
                                key={lb}
                                className="inline-flex items-center gap-0.5 rounded-full border px-1.5 py-0.5 text-[0.75rem]"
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
                            {renderExternalLinkBtn(node.external_url, true)}
                            {(node.docs ?? []).map((docPath) => (
                              <button
                                key={docPath}
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  openTaskDrawer(node, docPath)
                                }}
                                className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 transition-colors hover:opacity-85"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-surface)',
                                  color: 'var(--askify-text)',
                                }}
                              >
                                <FileText className="h-3 w-3" />
                                <span>{shortDocLabel(docPath, node.rel_dir || node.dir_name)}</span>
                              </button>
                            ))}
                          </div>
                        </div>
                      )
                    })}

                    {archiveTasks.length < archiveTotal && (
                      <div className="flex justify-center py-4">
                        <button
                          type="button"
                          disabled={archiveLoading}
                          onClick={() => setArchiveLimit((cur) => Math.min(500, cur + 100))}
                          className="rounded-md border px-4 py-1.5 text-xs font-medium transition-colors disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-raised)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          {archiveLoading
                            ? '加载中…'
                            : `加载更多归档（已显示 ${archiveTasks.length} / ${archiveTotal}）`}
                        </button>
                      </div>
                    )}
                  </>
                )}
              </div>
            )}
          </div>
        ) : effectiveSubTab === 'roadmaps' ? (
          <RoadmapView
            roadmaps={roadmaps}
            layout={roadmapLayout}
            onLayoutChange={setRoadmapLayout}
            inAggregateMode={inAggregateMode}
            isExternalPartition={effectivePartition === 'external'}
            activeTaskKey={
              drawerCtx?.kind === 'task' && drawerCtx.task
                ? getTaskUniqueKey(drawerCtx.task)
                : undefined
            }
            onOpenTask={openTaskDrawer}
            onOpenRoadmapDoc={openRoadmapDocDrawer}
            onJumpToMilestoneTasks={handleJumpToMilestoneTasks}
          />
        ) : effectiveSubTab === 'specs' ? (
          <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
            {/* Spec 健康概览 KPI 条 */}
            <div
              className="grid grid-cols-3 gap-px border-b sm:grid-cols-6"
              style={{ background: 'var(--askify-border)', borderColor: 'var(--askify-border)' }}
            >
              {[
                [
                  '规范总数',
                  `${overview.specs.summary.total}`,
                  `${overview.specs.summary.active} 活跃`,
                ],
                [
                  '总计体积',
                  formatBytesCompact(overview.specs.summary.total_bytes),
                  `${overview.specs.summary.total_lines} 行`,
                ],
                [
                  '超长 / 占位',
                  `${overview.specs.summary.oversized_count} / ${overview.specs.summary.stub_count}`,
                  '>400行 或 TODO',
                ],
                [
                  '老格式 (Trellis)',
                  `${overview.specs.summary.legacy_count ?? 0}`,
                  '无 YAML Frontmatter',
                ],
                [
                  '僵尸榜',
                  `${overview.specs.summary.zombie_count}`,
                  overview.specs.has_telemetry ? '零命中活跃规范' : '缺遥测日志',
                ],
                ['易碎榜', `${overview.specs.summary.fragile_count}`, '历史断链/过期路径'],
              ].map(([label, val, sub]) => (
                <div
                  key={label}
                  className="px-3 py-2.5"
                  style={{ background: 'var(--askify-raised)' }}
                >
                  <div className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                    {label}
                  </div>
                  <div
                    className="font-mono-tabular mt-0.5 text-sm font-semibold"
                    style={{ color: 'var(--askify-text)' }}
                  >
                    {val}
                  </div>
                  <div
                    className="font-mono-tabular text-[0.75rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {sub}
                  </div>
                </div>
              ))}
            </div>

            {/* Spec 榜单单选切换 + 搜索 */}
            <div
              className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
              style={{ borderColor: 'var(--askify-border)' }}
            >
              <div className="flex flex-wrap items-center gap-1.5">
                {(
                  [
                    ['all', `全部 (${overview.specs.summary.total})`],
                    [
                      'issues',
                      `待清洗 (${(overview.specs.docs ?? []).filter((d) => (d.issues?.length ?? 0) > 0).length})`,
                    ],
                    ['legacy', `老格式 (${overview.specs.summary.legacy_count ?? 0})`],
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
                      className="font-mono-tabular rounded-full border px-2.5 py-0.5 text-[0.82rem] transition-colors"
                      style={{
                        borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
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
                  style={{ color: 'var(--askify-muted)' }}
                />
                <input
                  type="search"
                  value={specQuery}
                  onChange={(e) => setSpecQuery(e.target.value)}
                  placeholder="过滤 Spec 路径、标题、问题…"
                  className="h-7 w-full rounded-md border pl-8 pr-2.5 text-xs outline-none"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                />
              </div>
            </div>

            <div className="flex-1 overflow-y-auto">
              {filteredSpecs.length === 0 ? (
                <div
                  className="flex h-48 flex-col items-center justify-center gap-1.5 text-xs"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <CheckCircle2 className="h-5 w-5" style={{ color: 'var(--askify-positive)' }} />
                  <span>当前分榜下没有命中记录</span>
                </div>
              ) : (
                filteredSpecs.map((doc) => {
                  const specKey = getSpecUniqueKey(doc)
                  const isSelected =
                    drawerCtx?.kind === 'spec' &&
                    drawerCtx.activePath === doc.rel_path &&
                    drawerCtx.workspaceId === (doc.workspace_id || selectedWsId)
                  return (
                    <button
                      key={specKey}
                      type="button"
                      onClick={() => openSpecDrawer(doc)}
                      className="askify-density-row flex w-full items-start justify-between gap-3 border-b px-4 py-2.5 text-left transition-colors hover:opacity-90"
                      style={{
                        borderColor: 'var(--askify-rule)',
                        background: isSelected ? 'var(--askify-accent-soft)' : 'transparent',
                      }}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          {inAggregateMode && doc.workspace_name && (
                            <span
                              className="font-mono-tabular inline-flex max-w-[160px] items-center gap-1 truncate rounded border px-1.5 py-0.5 text-[0.72rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-accent)',
                              }}
                            >
                              <FolderGit2 className="h-2.5 w-2.5 shrink-0" />
                              <span className="truncate">{doc.workspace_name}</span>
                            </span>
                          )}
                          <span
                            className="truncate text-[0.93rem] font-medium"
                            style={{ color: 'var(--askify-text)' }}
                          >
                            {doc.title}
                          </span>
                          <span
                            className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.75rem]"
                            style={{
                              background:
                                doc.status === 'active'
                                  ? 'var(--askify-positive-bg)'
                                  : 'var(--askify-raised)',
                              color:
                                doc.status === 'active'
                                  ? 'var(--askify-positive)'
                                  : 'var(--askify-muted)',
                            }}
                          >
                            {doc.status}
                          </span>
                          {doc.legacy_format && (
                            <span
                              className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-muted)',
                              }}
                              title="老 Trellis 规范（无 YAML Frontmatter）"
                            >
                              Trellis 老格式
                            </span>
                          )}
                          {(doc.issues ?? []).map((issue) => (
                            <span
                              key={issue}
                              className="rounded px-1.5 py-0.5 text-[0.75rem] font-medium"
                              style={{
                                background:
                                  issue === 'oversized' || issue === 'stale_verified'
                                    ? 'var(--askify-negative-bg)'
                                    : 'var(--askify-warning-bg)',
                                color:
                                  issue === 'oversized' || issue === 'stale_verified'
                                    ? 'var(--askify-negative)'
                                    : 'var(--askify-warning)',
                              }}
                            >
                              {SPEC_ISSUE_LABEL[issue] ?? issue}
                            </span>
                          ))}
                        </div>
                        <div
                          className="font-mono-tabular mt-0.5 truncate text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {doc.rel_path}
                          {doc.last_verified ? ` · 已验证 ${doc.last_verified}` : ''}
                        </div>
                      </div>

                      <div
                        className="font-mono-tabular shrink-0 text-right text-[0.79rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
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
          /* 调用统计与原始事件下钻（所有数组均做空值安全保护） */
          <div className="flex-1 overflow-y-auto px-5 py-4">
            <div className="mx-auto max-w-5xl space-y-5">
              {/* 时间窗切换 */}
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-xs font-semibold">
                  <Activity className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                  <span>FernFlow 运行期调用统计（SQLite 增量汇聚）</span>
                </div>
                <div
                  className="inline-flex items-center rounded-md border p-0.5 text-[0.82rem]"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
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
                          background: active ? 'var(--askify-accent-soft)' : 'transparent',
                          color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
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
                style={{ background: 'var(--askify-border)', borderColor: 'var(--askify-border)' }}
              >
                {[
                  ['调用总数', `${tel?.total_events ?? 0}`, `${tel?.success_events ?? 0} 成功`],
                  [
                    '成功率',
                    (tel?.total_events ?? 0) > 0 ? `${tel?.success_rate ?? 0}%` : '—',
                    `${tel?.error_events ?? 0} 失败`,
                  ],
                  [
                    '耗时均值 / P95',
                    `${tel?.avg_duration_ms ?? 0}ms`,
                    `P95 ${tel?.p95_duration_ms ?? 0}ms`,
                  ],
                  ['上下文截断', `${tel?.truncated_count ?? 0}`, 'context 截断信号'],
                  ['Spec 零命中', `${tel?.zero_hit_count ?? 0}`, 'spec match 零命中'],
                ].map(([label, val, sub]) => (
                  <div key={label} className="p-3" style={{ background: 'var(--askify-raised)' }}>
                    <div className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                      {label}
                    </div>
                    <div className="font-mono-tabular mt-1 text-base font-semibold">{val}</div>
                    <div
                      className="font-mono-tabular text-[0.79rem]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {sub}
                    </div>
                  </div>
                ))}
              </div>

              {/* 按日调用趋势 */}
              {dailyTrend.length > 0 && (
                <section
                  className="rounded-xl border p-4"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div className="mb-3 flex items-center justify-between text-xs font-semibold">
                    <span>按日调用趋势</span>
                    <span
                      className="font-mono-tabular font-normal"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      共 {dailyTrend.length} 个活跃日
                    </span>
                  </div>
                  <div className="flex h-24 items-end gap-1.5 overflow-x-auto pb-1">
                    {(() => {
                      const maxVal = Math.max(1, ...dailyTrend.map((pt) => pt.total))
                      return dailyTrend.map((pt) => {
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
                                  background:
                                    pt.errors > 0
                                      ? 'var(--askify-warning)'
                                      : 'var(--askify-accent)',
                                }}
                              />
                            </div>
                            <span
                              className="font-mono-tabular text-[0.72rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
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
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div className="mb-2.5 text-xs font-semibold">命令调用分布</div>
                  {byAction.length === 0 ? (
                    <div
                      className="py-6 text-center text-xs"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      暂无调用事件
                    </div>
                  ) : (
                    <div className="space-y-1.5">
                      {byAction.slice(0, 12).map((act) => (
                        <button
                          key={act.key}
                          type="button"
                          onClick={() =>
                            setEventActionFilter((cur) => (cur === act.key ? '' : act.key))
                          }
                          className="flex w-full items-center justify-between rounded-md border px-2.5 py-1.5 text-left text-xs transition-colors"
                          style={{
                            borderColor:
                              eventActionFilter === act.key
                                ? 'var(--askify-accent)'
                                : 'var(--askify-rule)',
                            background:
                              eventActionFilter === act.key
                                ? 'var(--askify-accent-soft)'
                                : 'var(--askify-raised)',
                          }}
                        >
                          <span className="font-mono-tabular font-medium">{act.key}</span>
                          <span
                            className="font-mono-tabular text-[0.79rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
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
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div>
                    <div className="mb-2 text-xs font-semibold">宿主分布</div>
                    <div className="flex flex-wrap gap-1.5">
                      {byHost.length === 0 ? (
                        <span className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                          暂无数据
                        </span>
                      ) : (
                        byHost.map((h) => (
                          <span
                            key={h.name}
                            className="font-mono-tabular rounded-md border px-2 py-1 text-[0.82rem]"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-raised)',
                            }}
                          >
                            {h.name}: {h.count}
                            {h.errors ? ` (失败 ${h.errors})` : ''}
                          </span>
                        ))
                      )}
                    </div>
                  </div>

                  {byError.length > 0 && (
                    <div>
                      <div className="mb-2 flex items-center gap-1 text-xs font-semibold">
                        <AlertTriangle
                          className="h-3.5 w-3.5"
                          style={{ color: 'var(--askify-negative)' }}
                        />
                        <span>高频错误码</span>
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {byError.map((er) => (
                          <span
                            key={er.name}
                            className="font-mono-tabular rounded-md px-2 py-1 text-[0.82rem]"
                            style={{
                              background: 'var(--askify-negative-bg)',
                              color: 'var(--askify-negative)',
                            }}
                          >
                            {er.name} × {er.count}
                          </span>
                        ))}
                      </div>
                    </div>
                  )}

                  {zeroHitDirs.length > 0 && (
                    <div>
                      <div className="mb-2 text-xs font-semibold">
                        Spec 零命中目录（建议补齐规范）
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        {zeroHitDirs.map((dir) => (
                          <span
                            key={dir.name}
                            className="font-mono-tabular rounded-md px-2 py-1 text-[0.82rem]"
                            style={{
                              background: 'var(--askify-warning-bg)',
                              color: 'var(--askify-warning)',
                            }}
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
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <div
                  className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
                  style={{ borderColor: 'var(--askify-border)' }}
                >
                  <div className="text-xs font-semibold">
                    脱敏调用事件下钻{' '}
                    <span
                      className="font-mono-tabular font-normal"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      (展示 {events.length} / 匹配 {eventsTotal})
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    {eventActionFilter && (
                      <button
                        type="button"
                        onClick={() => setEventActionFilter('')}
                        className="font-mono-tabular inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[0.79rem]"
                        style={{
                          background: 'var(--askify-accent-soft)',
                          color: 'var(--askify-accent)',
                        }}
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
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </div>
                </div>

                <div className="max-h-96 overflow-y-auto">
                  {eventsLoading ? (
                    <div
                      className="py-8 text-center text-xs"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      加载事件流…
                    </div>
                  ) : events.length === 0 ? (
                    <div
                      className="py-8 text-center text-xs"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      暂无匹配的调用事件
                    </div>
                  ) : (
                    events.map((ev) => (
                      <div
                        key={`${ev.workspace_id ?? ''}:${ev.event_id || `${ev.ts}-${ev.action}`}`}
                        className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2 text-xs"
                        style={{ borderColor: 'var(--askify-rule)' }}
                      >
                        <div className="flex min-w-0 flex-wrap items-center gap-2">
                          <span
                            className="h-2 w-2 shrink-0 rounded-full"
                            style={{
                              background: ev.ok
                                ? 'var(--askify-positive)'
                                : 'var(--askify-negative)',
                            }}
                          />
                          {renderWorkspaceOriginChip(ev.workspace_id, ev.workspace_name)}
                          <span className="font-mono-tabular font-medium">
                            {ev.subaction ? `${ev.action} ${ev.subaction}` : ev.action}
                          </span>
                          {ev.host && (
                            <span
                              className="font-mono-tabular text-[0.79rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              @{ev.host}
                            </span>
                          )}
                          {ev.task_id && (
                            <span
                              className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.75rem]"
                              style={{
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-accent)',
                              }}
                            >
                              {ev.task_id}
                            </span>
                          )}
                          {!ev.ok && (ev.error_code || ev.error_type) && (
                            <span
                              className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.75rem]"
                              style={{
                                background: 'var(--askify-negative-bg)',
                                color: 'var(--askify-negative)',
                              }}
                            >
                              {ev.error_code || ev.error_type}
                            </span>
                          )}
                        </div>
                        <div
                          className="font-mono-tabular flex items-center gap-3 text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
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

      {/* 右侧覆盖式文档抽屉（Drawer）：默认 50vw 半屏，点击「全屏」直接 100vw × 100vh 铺满整个视口 */}
      {drawerCtx && (
        <div className="fixed inset-0 z-40 flex justify-end">
          {!drawerFullscreen && (
            <div
              aria-hidden="true"
              onClick={closeDrawer}
              className="absolute inset-0 bg-black/35 backdrop-blur-[1px]"
            />
          )}
          <aside
            role="dialog"
            aria-modal="true"
            aria-label="文档预览抽屉"
            className={`relative z-10 flex h-screen min-h-0 flex-col transition-[width] duration-150 ${
              drawerFullscreen ? 'w-screen border-0 shadow-none' : 'border-l shadow-2xl'
            }`}
            style={{
              width: drawerFullscreen ? '100vw' : 'min(94vw, max(50vw, 520px))',
              maxWidth: drawerFullscreen ? '100vw' : '94vw',
              height: '100vh',
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            {/* 抽屉头：标题 + 任务元信息 + 全屏铺满切换 + 关闭 */}
            <header
              className={`flex shrink-0 items-start justify-between gap-3 border-b py-3.5 ${
                drawerFullscreen ? 'px-6 lg:px-10' : 'px-5'
              }`}
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  {drawerCtx.task && renderSourceBadge(drawerCtx.task)}
                  {drawerCtx.workspaceName && (
                    <span
                      className="font-mono-tabular inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.75rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-accent)',
                      }}
                    >
                      <FolderGit2 className="h-2.5 w-2.5 shrink-0" />
                      <span>{drawerCtx.workspaceName}</span>
                    </span>
                  )}
                  {drawerCtx.task && (
                    <span
                      className="rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                      style={{
                        background: statusBadgeColors(drawerCtx.task.status).bg,
                        color: statusBadgeColors(drawerCtx.task.status).fg,
                      }}
                    >
                      {TASK_STATUS_LABEL[drawerCtx.task.status] ?? drawerCtx.task.status}
                    </span>
                  )}
                  {drawerCtx.task?.external_id && (
                    <span
                      className="font-mono-tabular text-xs"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {drawerCtx.task.external_id}
                    </span>
                  )}
                  {drawerCtx.task?.archived && (
                    <span
                      className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.75rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-muted)',
                      }}
                    >
                      已归档 {drawerCtx.task.archive_month || ''}
                    </span>
                  )}
                  <h2
                    className="truncate text-sm font-semibold"
                    style={{ color: 'var(--askify-text)' }}
                  >
                    {drawerCtx.task
                      ? drawerCtx.task.title
                      : (drawerCtx.title ??
                        activeDoc?.title ??
                        (drawerCtx.kind === 'roadmap' ? '路线图文档预览' : 'Spec 文档预览'))}
                  </h2>
                </div>

                <div
                  className="font-mono-tabular flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[0.79rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {drawerCtx.activePath && (
                    <span>
                      {drawerCtx.kind}:{drawerCtx.activePath}
                    </span>
                  )}
                  {activeDoc && <span>{formatBytesCompact(activeDoc.size_bytes)}</span>}
                  {drawerCtx.task?.author && <span>创建者 @{drawerCtx.task.author}</span>}
                  {drawerCtx.task?.assignee && <span>负责人 @{drawerCtx.task.assignee}</span>}
                  {drawerCtx.task?.milestone && <span>里程碑 {drawerCtx.task.milestone}</span>}
                  {drawerCtx.task?.created_at && (
                    <span>创建 {formatTaskTimestamp(drawerCtx.task.created_at)}</span>
                  )}
                  {drawerCtx.task?.updated_at && (
                    <span>更新 {formatTaskTimestamp(drawerCtx.task.updated_at)}</span>
                  )}
                  {drawerCtx.task?.completed_at && (
                    <span>完成 {formatTaskTimestamp(drawerCtx.task.completed_at)}</span>
                  )}
                </div>

                {drawerCtx.task && (drawerCtx.task.labels?.length ?? 0) > 0 && (
                  <div className="flex flex-wrap items-center gap-1 pt-0.5">
                    {(drawerCtx.task.labels ?? []).map((lb) => (
                      <span
                        key={lb}
                        className="inline-flex items-center gap-0.5 rounded-full border px-2 py-0.5 text-[0.75rem]"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <Tag className="h-2.5 w-2.5 opacity-70" />
                        <span>{lb}</span>
                      </span>
                    ))}
                  </div>
                )}
              </div>

              <div className="flex shrink-0 items-center gap-1.5">
                {drawerCtx.kind === 'task' && drawerCtx.task && (
                  <button
                    type="button"
                    disabled={refreshingDrawerTask}
                    onClick={() => void handleRefreshDrawerTask()}
                    title={
                      drawerCtx.task.external_id
                        ? `单独强制刷新工单 ${drawerCtx.task.external_id} 的最新状态、正文与评论`
                        : '刷新本地工作区任务内容'
                    }
                    className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-colors hover:opacity-90 disabled:opacity-50"
                    style={{
                      borderColor: refreshingDrawerTask
                        ? 'var(--askify-accent)'
                        : 'var(--askify-control)',
                      background: refreshingDrawerTask
                        ? 'var(--askify-accent-soft)'
                        : 'var(--askify-surface)',
                      color: refreshingDrawerTask ? 'var(--askify-accent)' : 'var(--askify-text)',
                    }}
                  >
                    <RefreshCw
                      className={`h-3.5 w-3.5 ${refreshingDrawerTask ? 'animate-spin' : ''}`}
                    />
                    <span className="hidden sm:inline">
                      {refreshingDrawerTask
                        ? '刷新中…'
                        : drawerCtx.task.external_id
                          ? '刷新此工单'
                          : '刷新'}
                    </span>
                  </button>
                )}
                {renderExternalLinkBtn(drawerCtx.task?.external_url, false)}
                <button
                  type="button"
                  onClick={() => setDrawerFullscreen((v) => !v)}
                  title={drawerFullscreen ? '退出全屏，恢复半屏抽屉 (Esc)' : '铺满整个屏幕阅读'}
                  className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-colors"
                  style={{
                    borderColor: drawerFullscreen
                      ? 'var(--askify-accent)'
                      : 'var(--askify-control)',
                    background: drawerFullscreen
                      ? 'var(--askify-accent-soft)'
                      : 'var(--askify-surface)',
                    color: drawerFullscreen ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    fontWeight: drawerFullscreen ? 600 : 400,
                  }}
                >
                  {drawerFullscreen ? (
                    <Minimize2 className="h-3.5 w-3.5" />
                  ) : (
                    <Maximize2 className="h-3.5 w-3.5" />
                  )}
                  <span className="hidden sm:inline">{drawerFullscreen ? '退出全屏' : '全屏'}</span>
                </button>
                <button
                  type="button"
                  onClick={closeDrawer}
                  title="关闭抽屉"
                  aria-label="关闭文档抽屉"
                  className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
            </header>

            {drawerCtx.kind === 'task' &&
              drawerCtx.task &&
              (drawerCtx.task.source_kind === 'builtin' || effectivePartition === 'builtin') && (
                <BuiltinTaskDrawerControls
                  task={drawerCtx.task}
                  activeDocName={
                    drawerCtx.activePath
                      ? shortDocLabel(
                          drawerCtx.activePath,
                          drawerCtx.task.rel_dir || drawerCtx.task.dir_name,
                        )
                      : null
                  }
                  activeDocContent={activeDoc?.content ?? ''}
                  onTaskUpdated={(detail) => {
                    const updatedTask = detail.task
                    const nextDocs = detail.docs.map((d) => d.rel_path)
                    setDrawerCtx((prev) =>
                      prev
                        ? {
                            ...prev,
                            task: updatedTask,
                            docPaths: nextDocs,
                          }
                        : prev,
                    )
                    emitToast(`已更新任务 ${updatedTask.id}`, 'positive')
                    void onRefreshWorkspaces()
                    if (selectedWsId) {
                      void loadOverview(true)
                    }
                  }}
                  onTaskDeleted={() => {
                    emitToast('已删除内置任务', 'info')
                    closeDrawer()
                    void onRefreshWorkspaces()
                    if (selectedWsId) {
                      void loadOverview(true)
                    }
                  }}
                  onDocSaved={(docName, content) => {
                    const baseDir = drawerCtx.task?.rel_dir || drawerCtx.task?.dir_name || ''
                    const fullRel = baseDir ? `${baseDir}/${docName}` : docName
                    setDrawerCtx((prev) => {
                      if (!prev) {
                        return prev
                      }
                      const nextPaths = prev.docPaths.includes(fullRel)
                        ? prev.docPaths
                        : [...prev.docPaths, fullRel]
                      return { ...prev, docPaths: nextPaths, activePath: fullRel }
                    })
                    setActiveDoc({
                      workspace_id: drawerCtx.workspaceId,
                      kind: 'task',
                      rel_path: fullRel,
                      title: docName,
                      content,
                      size_bytes: content.length,
                    })
                    emitToast(`已保存文档 ${docName}`, 'positive')
                    if (selectedWsId) {
                      void loadOverview(true)
                    }
                  }}
                  onDocDeleted={(docName) => {
                    const baseDir = drawerCtx.task?.rel_dir || drawerCtx.task?.dir_name || ''
                    const fullRel = baseDir ? `${baseDir}/${docName}` : docName
                    setDrawerCtx((prev) => {
                      if (!prev) {
                        return prev
                      }
                      const nextPaths = prev.docPaths.filter((p) => p !== fullRel)
                      return {
                        ...prev,
                        docPaths: nextPaths,
                        activePath: nextPaths[0] ?? null,
                      }
                    })
                    setActiveDoc(null)
                    emitToast(`已删除文档 ${docName}`, 'info')
                    if (selectedWsId) {
                      void loadOverview(true)
                    }
                  }}
                />
              )}

            {/* 若任务有多篇 Markdown 文档，顶部提供标签页快速切换（含 research/*.md） */}
            {drawerCtx.docPaths.length > 1 && (
              <div
                className={`flex shrink-0 items-center gap-1.5 overflow-x-auto border-b py-2 ${
                  drawerFullscreen ? 'px-6 lg:px-10' : 'px-5'
                }`}
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                {drawerCtx.docPaths.map((docPath) => {
                  const active = docPath === drawerCtx.activePath
                  const taskBase = drawerCtx.task?.rel_dir || drawerCtx.task?.dir_name
                  return (
                    <button
                      key={docPath}
                      type="button"
                      onClick={() => switchDrawerDoc(docPath)}
                      className="font-mono-tabular inline-flex shrink-0 items-center gap-1 rounded-md border px-2.5 py-1 text-[0.82rem] transition-colors"
                      style={{
                        borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      <FileText className="h-3 w-3" />
                      <span>{shortDocLabel(docPath, taskBase)}</span>
                    </button>
                  )
                })}
              </div>
            )}

            {/* 抽屉正文区：吃满剩余高度，全屏时充分舒展宽度 */}
            <div
              className={`min-h-0 flex-1 overflow-y-auto ${
                drawerFullscreen ? 'px-6 py-6 lg:px-14' : 'px-6 py-5'
              }`}
            >
              {drawerCtx.task?.description && drawerCtx.docPaths.length === 0 ? (
                <div className="space-y-3">
                  <div className="text-xs font-semibold" style={{ color: 'var(--askify-muted)' }}>
                    任务说明（该任务目录下暂无 Markdown 文档）
                  </div>
                  <p className="text-sm leading-relaxed" style={{ color: 'var(--askify-text)' }}>
                    {drawerCtx.task.description}
                  </p>
                </div>
              ) : docLoading ? (
                <div
                  className="flex h-40 items-center justify-center text-xs"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  正在从 SQLite 加载文档正文…
                </div>
              ) : docError ? (
                <div
                  className="rounded-lg border p-4 text-xs"
                  style={{
                    borderColor: 'var(--askify-negative)',
                    background: 'var(--askify-negative-bg)',
                    color: 'var(--askify-negative)',
                  }}
                >
                  {docError}
                </div>
              ) : activeDoc ? (
                <MarkdownView
                  content={activeDoc.content}
                  flavor={
                    drawerCtx.task?.source_kind?.toLowerCase() === 'gitlab' ? 'gitlab' : 'default'
                  }
                />
              ) : (
                <div className="py-12 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
                  该任务暂未同步可预览的 Markdown 文档
                </div>
              )}
            </div>
          </aside>
        </div>
      )}

      <BuiltinCreateModal
        mode={builtinModalMode}
        builtinWorkspaces={builtinWorkspaces}
        defaultWorkspaceId={
          effectivePartition === 'builtin' && !inAggregateMode ? selectedWsId : undefined
        }
        roadmaps={overview?.roadmaps ?? []}
        onClose={() => setBuiltinModalMode(null)}
        onCreated={({ workspaceId, taskDetail }) => {
          setActivePartition('builtin')
          setPartitionStates((prev) => ({
            ...prev,
            builtin: {
              ...prev.builtin,
              selectedWorkspaceId:
                prev.builtin.selectedWorkspaceId === BUILTIN_WORKSPACES_ID
                  ? BUILTIN_WORKSPACES_ID
                  : workspaceId,
            },
          }))
          emitToast(taskDetail ? `已创建任务 ${taskDetail.task.id}` : '创建成功', 'positive')
          void onRefreshWorkspaces()
          void loadOverview(true)
        }}
      />
    </div>
  )
}
