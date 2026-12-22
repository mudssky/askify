import {
  ArrowUp,
  ArrowUpRight,
  Award,
  Box,
  Check,
  Columns2,
  Copy,
  ExternalLink,
  FileCode2,
  FileSpreadsheet,
  FileText,
  Film,
  Globe,
  Image as ImageIcon,
  Layers,
  LayoutGrid,
  Link2,
  List,
  Music,
  PanelRightClose,
  PanelRightOpen,
  Pin,
  Plus,
  RefreshCw,
  Search,
  Share2,
  Sparkles,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import {
  createArtifact,
  deleteArtifact,
  fetchArtifacts,
  openDesktopExternalURL,
  snapshotArtifact,
  updateArtifact,
  updateItemTaskRef,
  uploadBlobFile,
} from '../lib/api'
import {
  ARTIFACT_CATEGORY_CHIPS,
  ARTIFACT_SOURCE_GROUP_LABEL,
  ARTIFACT_SOURCE_ROLE_LABEL,
  artifactAdoptionMeta,
  artifactEntryToMediaAsset,
  artifactEntryToSyntheticItem,
  buildCrossArtifactCompareItem,
  countCategoryChip,
  formatArtifactTime,
  formatBytes,
  isArtifactComparable,
} from '../lib/artifacts'
import { mediaKindBadgeLabel } from '../lib/ask'
import { copyToClipboard, emitToast } from '../lib/clipboard'
import type { FullscreenSwitchSlide } from '../lib/fullscreenHud'
import { resolvePublicWebUrl } from '../lib/navigation'
import type {
  ArtifactEntry,
  ArtifactFacets,
  ArtifactSortOrder,
  CanvasWellTone,
  DesktopStatus,
  StandaloneArtifact,
  TaskRef,
  TaskTimePreset,
} from '../lib/types'
import { resolveTimeRangeBounds } from '../lib/workspace'
import { MediaAssetRenderer } from './MediaAssetRenderer'
import { PaginationBar } from './PaginationBar'
import { SearchableMultiSelect } from './SearchableMultiSelect'
import { ShareLinkModal } from './ShareLinkModal'
import { TaskRefBadge } from './TaskRefBadge'
import { TaskTimeRangePicker } from './TaskTimeRangePicker'

const LazyCompareStage = lazy(() =>
  import('./CompareStage').then((m) => ({ default: m.CompareStage })),
)

interface ArtifactLibraryViewProps {
  externalArtifactId?: string | null
  externalNavSeq?: number
  syncVersion?: number
  isDesktopShell?: boolean
  desktopStatus?: DesktopStatus | null
  canvasTone?: CanvasWellTone
  onCanvasToneChange?: (tone: CanvasWellTone) => void
  onSelectArtifactRoute?: (artifactId: string | null) => void
  onJumpToItem: (itemId: string, questionId?: string) => void
  onJumpToTask?: (ref: TaskRef) => void
  onTotalChange?: (total: number) => void
}

const EMPTY_FACETS: ArtifactFacets = {
  total_all: 0,
  total_bytes: 0,
  by_kind: {},
  by_source_group: {},
  by_adopted: {},
  projects: [],
  tags: [],
  roadmaps: [],
  milestones: [],
}

function renderKindIcon(kind: string, className = 'h-4 w-4') {
  switch (kind.toLowerCase()) {
    case 'image':
      return <ImageIcon className={className} />
    case 'html':
    case 'url':
      return <Globe className={className} />
    case 'markdown':
    case 'office':
    case 'pdf':
      return <FileText className={className} />
    case 'table':
      return <FileSpreadsheet className={className} />
    case 'code':
      return <FileCode2 className={className} />
    case 'video':
      return <Film className={className} />
    case 'audio':
      return <Music className={className} />
    case 'model':
      return <Box className={className} />
    default:
      return <Layers className={className} />
  }
}

function resolvePublicPreviewUrl(
  entry: ArtifactEntry,
  isDesktopShell: boolean,
  desktopStatus?: DesktopStatus | null,
): string {
  const raw = entry.preview_url || (entry.ref_type === 'url' ? entry.ref : '') || ''
  if (!raw) {
    return ''
  }
  if (/^https?:\/\//i.test(raw)) {
    return raw
  }
  const base = resolvePublicWebUrl(
    { tab: 'workbench', itemId: null },
    {
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isDesktopShell,
      desktopStatus,
    },
  )
  const originBase = base.url.replace(/\/+$/, '')
  return `${originBase}${raw.startsWith('/') ? raw : `/${raw}`}`
}

/**
 * 方案 C · 融合工作台统一产物管理中心：
 * - 顶栏高频分类 Chip + 多维可搜索筛选（SearchableMultiSelect / TaskTimeRangePicker）+ 去重/逐次展开切换；
 * - 画廊网格 ↔ 紧凑明细视图切换；
 * - 仅在选中产物进入右侧可折叠检查器时才按需渲染对应格式查看器（PDF / Code / CSV·TSV·Excel / Word / PPTX 各自独立懒加载）；
 * - 支持勾选 2–4 项视觉/HTML/Markdown 产物一键拉起 CompareStage 跨条目并排/卷帘对比，以及一键溯源跳回原提问与独立直推上传。
 */
export function ArtifactLibraryView({
  externalArtifactId = null,
  externalNavSeq = 0,
  syncVersion = 0,
  isDesktopShell = false,
  desktopStatus = null,
  canvasTone = 'auto',
  onCanvasToneChange,
  onSelectArtifactRoute,
  onJumpToItem,
  onJumpToTask,
  onTotalChange,
}: ArtifactLibraryViewProps) {
  const { t } = useTranslation()
  const [artifacts, setArtifacts] = useState<ArtifactEntry[]>([])
  const [total, setTotal] = useState(0)
  const [facets, setFacets] = useState<ArtifactFacets>(EMPTY_FACETS)
  const [loading, setLoading] = useState(true)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  // 筛选与视图状态
  const [activeCategoryId, setActiveCategoryId] = useState<string>('all')
  const [sourceGroups, setSourceGroups] = useState<string[]>([])
  const [projects, setProjects] = useState<string[]>([])
  const [tags, setTags] = useState<string[]>([])
  const [adopted, setAdopted] = useState<string[]>([])
  const [roadmaps, setRoadmaps] = useState<string[]>([])
  const [milestones, setMilestones] = useState<string[]>([])
  const [query, setQuery] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [timePreset, setTimePreset] = useState<TaskTimePreset>('all')
  const [sinceDate, setSinceDate] = useState('')
  const [untilDate, setUntilDate] = useState('')
  const [dedup, setDedup] = useState(true)
  const [pinnedOnly, setPinnedOnly] = useState(false)
  const [finalOnly, setFinalOnly] = useState(false)
  const [sortOrder, setSortOrder] = useState<ArtifactSortOrder>('newest')
  const [viewMode, setViewMode] = useState<'grid' | 'list'>('grid')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<number>(24)
  const [inspectorOpen, setInspectorOpen] = useState(true)
  const [selectedId, setSelectedId] = useState<string | null>(externalArtifactId)
  const listScrollRef = useRef<HTMLDivElement | null>(null)

  // 跨条目对比多选（保留跨页已勾选条目的缓存，切换分页不丢勾选项）
  const [compareIds, setCompareIds] = useState<string[]>([])
  const [compareCache, setCompareCache] = useState<Record<string, ArtifactEntry>>({})
  const [compareOpen, setCompareOpen] = useState(false)
  const [compareTone, setCompareTone] = useState<CanvasWellTone>(canvasTone)
  const [shareTarget, setShareTarget] = useState<
    | { kind: 'artifact'; id: string; title: string }
    | { kind: 'compare'; ids: string[]; title: string }
    | null
  >(null)

  // 独立直推产物弹窗
  const [uploadOpen, setUploadOpen] = useState(false)
  const [uploadMode, setUploadMode] = useState<'file' | 'url' | 'inline'>('file')
  const [uploadFile, setUploadFile] = useState<File | null>(null)
  const [uploadTitle, setUploadTitle] = useState('')
  const [uploadDesc, setUploadDesc] = useState('')
  const [uploadProject, setUploadProject] = useState('')
  const [uploadTags, setUploadTags] = useState('')
  const [uploadUrl, setUploadUrl] = useState('')
  const [uploadInline, setUploadInline] = useState('')
  const [uploadPinned, setUploadPinned] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [uploadError, setUploadError] = useState<string | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)

  // 独立产物操作态
  const [mutatingId, setMutatingId] = useState<string | null>(null)
  const [editingMeta, setEditingMeta] = useState(false)
  const [editTitleDraft, setEditTitleDraft] = useState('')
  const [editTagsDraft, setEditTagsDraft] = useState('')

  const appliedNavSeqRef = useRef(-1)
  useEffect(() => {
    if (appliedNavSeqRef.current === externalNavSeq && appliedNavSeqRef.current !== -1) {
      return
    }
    appliedNavSeqRef.current = externalNavSeq
    if (externalArtifactId) {
      setSelectedId(externalArtifactId)
      setInspectorOpen(true)
    }
  }, [externalArtifactId, externalNavSeq])

  // 搜索词 200ms 防抖
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(query.trim())
    }, 200)
    return () => window.clearTimeout(timer)
  }, [query])

  const activeCategory = useMemo(
    () =>
      ARTIFACT_CATEGORY_CHIPS.find((c) => c.id === activeCategoryId) ?? ARTIFACT_CATEGORY_CHIPS[0],
    [activeCategoryId],
  )

  const resolvedBounds = useMemo(
    () => resolveTimeRangeBounds(timePreset, sinceDate, untilDate),
    [timePreset, sinceDate, untilDate],
  )

  // 方案 C：画廊视图用自动续载流（IntersectionObserver），表格视图用底部固定分页器
  const GALLERY_BATCH_SIZE = 24
  const [loadingMore, setLoadingMore] = useState(false)
  const loadMoreSentinelRef = useRef<HTMLDivElement | null>(null)
  const galleryOffsetRef = useRef(0)

  // 筛选条件或视图变化时重置回首页 / 首屏批次
  const filterResetKey = useMemo(
    () =>
      JSON.stringify([
        activeCategoryId,
        sourceGroups,
        projects,
        tags,
        adopted,
        roadmaps,
        milestones,
        debouncedQuery,
        resolvedBounds.sinceDate,
        resolvedBounds.untilDate,
        pinnedOnly,
        finalOnly,
        dedup,
        sortOrder,
        viewMode,
        pageSize,
      ]),
    [
      activeCategoryId,
      sourceGroups,
      projects,
      tags,
      adopted,
      roadmaps,
      milestones,
      debouncedQuery,
      resolvedBounds.sinceDate,
      resolvedBounds.untilDate,
      pinnedOnly,
      finalOnly,
      dedup,
      sortOrder,
      viewMode,
      pageSize,
    ],
  )

  const prevFilterResetKeyRef = useRef(filterResetKey)
  useEffect(() => {
    if (prevFilterResetKeyRef.current !== filterResetKey) {
      prevFilterResetKeyRef.current = filterResetKey
      setPage(1)
      galleryOffsetRef.current = 0
      listScrollRef.current?.scrollTo({ top: 0 })
    }
  }, [filterResetKey])

  const loadArtifacts = useCallback(
    async (silent = false) => {
      if (!silent) {
        setLoading(true)
      }
      try {
        const isGallery = viewMode === 'grid'
        // 画廊静默刷新时保持当前已加载数量，避免用户滚到中途被截回首屏
        const limit = isGallery ? Math.max(GALLERY_BATCH_SIZE, galleryOffsetRef.current) : pageSize
        const offset = isGallery ? 0 : (page - 1) * pageSize
        const res = await fetchArtifacts({
          kinds: activeCategory.kinds,
          sourceGroups,
          projects,
          tags,
          adopted,
          roadmaps,
          milestones,
          query: debouncedQuery,
          since: resolvedBounds.sinceDate || undefined,
          until: resolvedBounds.untilDate || undefined,
          pinnedOnly,
          finalOnly,
          dedup,
          sort: sortOrder,
          limit,
          offset,
        })
        setArtifacts(res.artifacts)
        if (isGallery) {
          galleryOffsetRef.current = res.artifacts.length
        }
        setTotal(res.total)
        setFacets(res.facets)
        onTotalChange?.(res.facets.total_all)
        setErrorMsg(null)
      } catch (err: unknown) {
        setErrorMsg(err instanceof Error ? err.message : i18nT('artifactLibrary.errLoadFailed'))
      } finally {
        if (!silent) {
          setLoading(false)
        }
      }
    },
    [
      activeCategory.kinds,
      sourceGroups,
      projects,
      tags,
      adopted,
      roadmaps,
      milestones,
      debouncedQuery,
      resolvedBounds.sinceDate,
      resolvedBounds.untilDate,
      pinnedOnly,
      finalOnly,
      dedup,
      sortOrder,
      viewMode,
      page,
      pageSize,
      onTotalChange,
    ],
  )

  const loadMoreGallery = useCallback(async () => {
    if (viewMode !== 'grid' || loading || loadingMore || artifacts.length >= total) {
      return
    }
    setLoadingMore(true)
    try {
      const res = await fetchArtifacts({
        kinds: activeCategory.kinds,
        sourceGroups,
        projects,
        tags,
        adopted,
        roadmaps,
        milestones,
        query: debouncedQuery,
        since: resolvedBounds.sinceDate || undefined,
        until: resolvedBounds.untilDate || undefined,
        pinnedOnly,
        finalOnly,
        dedup,
        sort: sortOrder,
        limit: GALLERY_BATCH_SIZE,
        offset: artifacts.length,
      })
      setArtifacts((prev) => {
        const seen = new Set(prev.map((a) => a.id))
        const appended = res.artifacts.filter((a) => !seen.has(a.id))
        const next = appended.length > 0 ? [...prev, ...appended] : prev
        galleryOffsetRef.current = next.length
        return next
      })
      setTotal(res.total)
      setFacets(res.facets)
      setErrorMsg(null)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : i18nT('artifactLibrary.errLoadFailed'))
    } finally {
      setLoadingMore(false)
    }
  }, [
    viewMode,
    loading,
    loadingMore,
    artifacts.length,
    total,
    activeCategory.kinds,
    sourceGroups,
    projects,
    tags,
    adopted,
    roadmaps,
    milestones,
    debouncedQuery,
    resolvedBounds.sinceDate,
    resolvedBounds.untilDate,
    pinnedOnly,
    finalOnly,
    dedup,
    sortOrder,
  ])

  // 画廊视图滚到底部前 220px 自动续载下一批
  useEffect(() => {
    if (viewMode !== 'grid' || artifacts.length >= total || loading) {
      return
    }
    const sentinel = loadMoreSentinelRef.current
    const root = listScrollRef.current
    if (!sentinel || !root || typeof IntersectionObserver === 'undefined') {
      return
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          void loadMoreGallery()
        }
      },
      { root, rootMargin: '220px 0px' },
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [viewMode, artifacts.length, total, loading, loadMoreGallery])

  const totalPages = Math.max(1, Math.ceil(total / pageSize))

  // 若删除或筛选收缩导致表格当前页超出总页数，自动回退到末页
  useEffect(() => {
    if (viewMode === 'list' && total > 0 && page > totalPages) {
      setPage(totalPages)
    }
  }, [viewMode, page, total, totalPages])

  const goToPage = useCallback(
    (nextPage: number) => {
      const clamped = Math.min(totalPages, Math.max(1, nextPage))
      if (clamped !== page) {
        setPage(clamped)
        listScrollRef.current?.scrollTo({ top: 0, behavior: 'smooth' })
      }
    },
    [page, totalPages],
  )

  useEffect(() => {
    void loadArtifacts(false)
  }, [loadArtifacts])

  // 响应外部 SSE 推送（新产物 / 新条目 / 审阅更新）静默刷新
  const prevSyncVersionRef = useRef(syncVersion)
  useEffect(() => {
    if (syncVersion !== prevSyncVersionRef.current) {
      prevSyncVersionRef.current = syncVersion
      void loadArtifacts(true)
    }
  }, [syncVersion, loadArtifacts])

  // 当列表刷新且当前选中项不在结果中时，自动保留空态或选中第一条（仅首次无选中时自动选第一条）
  const selectedEntry = useMemo(
    () =>
      artifacts.find(
        (a) =>
          a.id === selectedId ||
          (selectedId && a.standalone_id === selectedId) ||
          (selectedId && a.blob_id === selectedId),
      ) ?? null,
    [artifacts, selectedId],
  )

  useEffect(() => {
    if (!selectedId && artifacts.length > 0 && inspectorOpen) {
      setSelectedId(artifacts[0].id)
    }
  }, [artifacts, selectedId, inspectorOpen])

  const artifactFullscreenSlides = useMemo<FullscreenSwitchSlide[]>(
    () =>
      artifacts.map((entry) => ({
        id: entry.id,
        label: entry.title || entry.filename || entry.id,
        badge: entry.pinned ? '★' : undefined,
        item: artifactEntryToSyntheticItem(entry),
        asset: artifactEntryToMediaAsset(entry),
      })),
    [artifacts],
  )

  useEffect(() => {
    setEditingMeta(false)
  }, [selectedEntry?.id])

  // 同步当前页内已勾选条目的最新数据到缓存，保留跨页对比选择
  useEffect(() => {
    if (artifacts.length === 0) {
      return
    }
    setCompareCache((prev) => {
      let changed = false
      const next = { ...prev }
      for (const a of artifacts) {
        if (next[a.id] && next[a.id] !== a) {
          next[a.id] = a
          changed = true
        }
      }
      return changed ? next : prev
    })
  }, [artifacts])

  const compareEntries = useMemo(
    () =>
      compareIds
        .map((id) => artifacts.find((a) => a.id === id) ?? compareCache[id])
        .filter((e): e is ArtifactEntry => Boolean(e)),
    [compareIds, artifacts, compareCache],
  )

  const compareItem = useMemo(
    () => (compareEntries.length >= 2 ? buildCrossArtifactCompareItem(compareEntries) : null),
    [compareEntries],
  )

  const selectArtifact = (entry: ArtifactEntry) => {
    setSelectedId(entry.id)
    setInspectorOpen(true)
    onSelectArtifactRoute?.(entry.id)
  }

  const toggleCompareEntry = (entry: ArtifactEntry) => {
    if (!isArtifactComparable(entry)) {
      emitToast(t('artifactLibrary.toastNotComparable'), 'info')
      return
    }
    setCompareIds((prev) => {
      if (prev.includes(entry.id)) {
        return prev.filter((id) => id !== entry.id)
      }
      if (prev.length >= 4) {
        emitToast(t('artifactLibrary.toastMaxCompare'), 'info')
        return prev
      }
      setCompareCache((cache) => ({ ...cache, [entry.id]: entry }))
      return [...prev, entry.id]
    })
  }

  const hasActiveFilters =
    activeCategoryId !== 'all' ||
    sourceGroups.length > 0 ||
    projects.length > 0 ||
    tags.length > 0 ||
    adopted.length > 0 ||
    roadmaps.length > 0 ||
    milestones.length > 0 ||
    query.trim() !== '' ||
    timePreset !== 'all' ||
    pinnedOnly ||
    finalOnly

  const resetFilters = () => {
    setActiveCategoryId('all')
    setSourceGroups([])
    setProjects([])
    setTags([])
    setAdopted([])
    setRoadmaps([])
    setMilestones([])
    setQuery('')
    setDebouncedQuery('')
    setTimePreset('all')
    setSinceDate('')
    setUntilDate('')
    setPinnedOnly(false)
    setFinalOnly(false)
  }

  const handleCopyArtifactLink = (entry: ArtifactEntry, mode: 'workbench' | 'raw') => {
    if (mode === 'raw') {
      const url = resolvePublicPreviewUrl(entry, isDesktopShell, desktopStatus)
      if (!url) {
        emitToast(t('artifactLibrary.toastInlineNoDirectLink'), 'info')
        return
      }
      void copyToClipboard(url, t('artifactLibrary.toastCopiedDirectLink'))
      return
    }
    const resolved = resolvePublicWebUrl(
      { tab: 'artifacts', artifactId: entry.id },
      {
        origin: typeof window !== 'undefined' ? window.location.origin : '',
        isDesktopShell,
        desktopStatus,
      },
    )
    void copyToClipboard(
      resolved.url,
      resolved.mappedToRemote
        ? t('artifactLibrary.toastCopiedRemoteDeepLink')
        : t('artifactLibrary.toastCopiedDeepLink'),
    )
  }

  const handleOpenRawInBrowser = (entry: ArtifactEntry) => {
    const url = resolvePublicPreviewUrl(entry, isDesktopShell, desktopStatus)
    if (!url) {
      return
    }
    if (isDesktopShell) {
      void openDesktopExternalURL(url).then((ok) => {
        if (!ok) {
          window.open(url, '_blank', 'noopener,noreferrer')
        }
      })
    } else {
      window.open(url, '_blank', 'noopener,noreferrer')
    }
  }

  const handleTogglePin = async (entry: ArtifactEntry) => {
    if (!entry.standalone_id) {
      // 审阅投影产物尚无独立记录时，直接为其创建一条关联同一 Blob/URL 的独立置顶记录
      setMutatingId(entry.id)
      try {
        const created = await createArtifact({
          title: entry.title,
          description: entry.description,
          kind: entry.kind,
          ref_type: entry.ref_type,
          ref: entry.ref_type === 'blob' ? entry.blob_id || entry.ref : entry.ref,
          content: entry.content,
          filename: entry.filename,
          mime: entry.mime,
          size: entry.size,
          project: entry.project,
          tags: entry.tags,
          pinned: true,
          source: 'web',
        })
        emitToast(t('artifactLibrary.toastPinnedToLibrary'), 'positive')
        setSelectedId(created.id)
        await loadArtifacts(true)
      } catch (err: unknown) {
        emitToast(
          err instanceof Error ? err.message : t('artifactLibrary.errPinFailed'),
          'negative',
        )
      } finally {
        setMutatingId(null)
      }
      return
    }

    setMutatingId(entry.id)
    try {
      await updateArtifact(entry.standalone_id, { pinned: !entry.pinned })
      emitToast(
        !entry.pinned ? t('artifactLibrary.toastPinned') : t('artifactLibrary.toastUnpinned'),
        'info',
      )
      await loadArtifacts(true)
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('artifactLibrary.errUpdatePinFailed'),
        'negative',
      )
    } finally {
      setMutatingId(null)
    }
  }

  const handleSaveMetaEdit = async (entry: ArtifactEntry) => {
    if (!entry.standalone_id) {
      return
    }
    const nextTitle = editTitleDraft.trim()
    if (!nextTitle) {
      emitToast(t('artifactLibrary.toastTitleRequired'), 'negative')
      return
    }
    const nextTags = editTagsDraft
      .split(/[,，]/)
      .map((tag) => tag.trim())
      .filter(Boolean)
    setMutatingId(entry.id)
    try {
      await updateArtifact(entry.standalone_id, {
        title: nextTitle,
        tags: nextTags,
      })
      setEditingMeta(false)
      emitToast(t('artifactLibrary.toastMetaUpdated'), 'positive')
      await loadArtifacts(true)
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('artifactLibrary.errSaveFailed'), 'negative')
    } finally {
      setMutatingId(null)
    }
  }

  const handleSnapshotLocalPath = async (entry: ArtifactEntry) => {
    if (!entry.standalone_id || entry.ref_type !== 'path') {
      return
    }
    setMutatingId(entry.id)
    try {
      await snapshotArtifact(entry.standalone_id)
      emitToast(t('artifactLibrary.toastSnapshotSaved'), 'positive')
      await loadArtifacts(true)
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('artifactLibrary.errSnapshotFailed'),
        'negative',
      )
    } finally {
      setMutatingId(null)
    }
  }

  const handleDeleteStandalone = async (entry: ArtifactEntry) => {
    if (!entry.standalone_id) {
      return
    }
    setMutatingId(entry.id)
    try {
      await deleteArtifact(entry.standalone_id)
      emitToast(t('artifactLibrary.toastStandaloneRemoved'), 'info')
      setCompareIds((prev) => prev.filter((id) => id !== entry.id && id !== entry.standalone_id))
      if (selectedId === entry.id || selectedId === entry.standalone_id) {
        setSelectedId(null)
        onSelectArtifactRoute?.(null)
      }
      await loadArtifacts(true)
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('artifactLibrary.errDeleteFailed'),
        'negative',
      )
    } finally {
      setMutatingId(null)
    }
  }

  const resetUploadModal = () => {
    setUploadFile(null)
    setUploadTitle('')
    setUploadDesc('')
    setUploadProject('')
    setUploadTags('')
    setUploadUrl('')
    setUploadInline('')
    setUploadPinned(false)
    setUploadError(null)
  }

  const handleSubmitUpload = async () => {
    setUploadError(null)
    const parsedTags = uploadTags
      .split(/[,，]/)
      .map((s) => s.trim())
      .filter(Boolean)

    setUploading(true)
    try {
      let created: StandaloneArtifact
      if (uploadMode === 'file') {
        if (!uploadFile) {
          setUploadError(t('artifactLibrary.errSelectFile'))
          return
        }
        const blobMeta = await uploadBlobFile(uploadFile)
        created = await createArtifact({
          title: uploadTitle.trim() || uploadFile.name,
          description: uploadDesc.trim() || undefined,
          ref_type: 'blob',
          ref: blobMeta.id,
          filename: blobMeta.filename || uploadFile.name,
          mime: blobMeta.content_type || uploadFile.type || undefined,
          size: blobMeta.size || uploadFile.size,
          project: uploadProject.trim() || undefined,
          tags: parsedTags.length > 0 ? parsedTags : undefined,
          pinned: uploadPinned,
          source: 'web',
        })
      } else if (uploadMode === 'url') {
        const cleanUrl = uploadUrl.trim()
        if (!/^https?:\/\//i.test(cleanUrl)) {
          setUploadError(t('artifactLibrary.errInvalidUrl'))
          return
        }
        created = await createArtifact({
          title: uploadTitle.trim() || cleanUrl,
          description: uploadDesc.trim() || undefined,
          kind: 'url',
          ref_type: 'url',
          ref: cleanUrl,
          project: uploadProject.trim() || undefined,
          tags: parsedTags.length > 0 ? parsedTags : undefined,
          pinned: uploadPinned,
          source: 'web',
        })
      } else {
        if (!uploadInline.trim()) {
          setUploadError(t('artifactLibrary.errInlineContentRequired'))
          return
        }
        created = await createArtifact({
          title: uploadTitle.trim() || t('artifactLibrary.defaultInlineTitle'),
          description: uploadDesc.trim() || undefined,
          kind: 'markdown',
          ref_type: 'inline',
          content: uploadInline,
          project: uploadProject.trim() || undefined,
          tags: parsedTags.length > 0 ? parsedTags : undefined,
          pinned: uploadPinned,
          source: 'web',
        })
      }

      emitToast(t('artifactLibrary.toastPushed', { title: created.title }), 'positive')
      setUploadOpen(false)
      resetUploadModal()
      setSelectedId(created.id)
      setInspectorOpen(true)
      onSelectArtifactRoute?.(created.id)
      await loadArtifacts(true)
    } catch (err: unknown) {
      setUploadError(err instanceof Error ? err.message : t('artifactLibrary.errPushFailed'))
    } finally {
      setUploading(false)
    }
  }

  // 下拉选项
  const sourceGroupOptions = useMemo(
    () =>
      (['standalone', 'review', 'note'] as const).map((g) => ({
        value: g,
        label: ARTIFACT_SOURCE_GROUP_LABEL[g],
        meta: String(facets.by_source_group[g] ?? 0),
      })),
    [facets.by_source_group],
  )

  const adoptedOptions = useMemo(
    () =>
      (['adopted', 'pending', 'rejected', 'standalone'] as const).map((a) => ({
        value: a,
        label: artifactAdoptionMeta(a).label,
        meta: String(facets.by_adopted[a] ?? 0),
      })),
    [facets.by_adopted],
  )

  const projectOptions = useMemo(
    () =>
      facets.projects.map((p) => ({
        value: p.name,
        label: p.name,
        meta: String(p.count),
      })),
    [facets.projects],
  )

  const tagOptions = useMemo(
    () =>
      facets.tags.map((tag) => ({
        value: tag.name,
        label: `#${tag.name}`,
        meta: String(tag.count),
      })),
    [facets.tags],
  )

  const roadmapOptions = useMemo(
    () =>
      (facets.roadmaps ?? []).map((rm) => ({
        value: rm.name,
        label: rm.name,
        meta: String(rm.count),
      })),
    [facets.roadmaps],
  )

  const milestoneOptions = useMemo(
    () =>
      (facets.milestones ?? []).map((ms) => ({
        value: ms.name,
        label: ms.name,
        meta: String(ms.count),
      })),
    [facets.milestones],
  )

  const handleToggleFinal = async (entry: ArtifactEntry) => {
    if (!entry.standalone_id) {
      return
    }
    setMutatingId(entry.id)
    try {
      await updateArtifact(entry.standalone_id, { final: !entry.final })
      emitToast(t('taskLinks.finalUpdated'), 'positive')
      await loadArtifacts(true)
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : 'Error', 'negative')
    } finally {
      setMutatingId(null)
    }
  }

  const handleSaveEntryTaskRef = async (entry: ArtifactEntry, raw: string | null) => {
    setMutatingId(entry.id)
    try {
      if (entry.standalone_id) {
        if (!raw) {
          await updateArtifact(entry.standalone_id, { clear_task_ref: true })
        } else {
          const isURL = /^https?:\/\//i.test(raw)
          const isIssue = isURL || raw.includes('#')
          await updateArtifact(entry.standalone_id, {
            task_ref: isURL ? { url: raw } : isIssue ? { external_ref: raw } : { task_id: raw },
          })
        }
      } else if (entry.primary_item_id) {
        await updateItemTaskRef(entry.primary_item_id, raw ? { task: raw } : { clear: true })
      }
      emitToast(raw ? t('taskLinks.boundToast') : t('taskLinks.unboundToast'), 'positive')
      await loadArtifacts(true)
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : 'Error', 'negative')
    } finally {
      setMutatingId(null)
    }
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* 顶部融合工具区：高频分类 Chip + 多维筛选 + 视图切换 + 直推入口 */}
      <div
        className="shrink-0 space-y-2 border-b px-4 py-2.5"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        {/* Row 1：高频分类 Chip + 统计与直推按钮 */}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto pb-0.5">
            {ARTIFACT_CATEGORY_CHIPS.map((chip) => {
              const cnt = countCategoryChip(chip, facets)
              const active = activeCategoryId === chip.id
              // 若该分类当前总数为 0 且未激活，保留核心 6 项，折叠冷门空分类以免顶栏过长
              const alwaysShow =
                chip.id === 'all' ||
                chip.id === 'html' ||
                chip.id === 'image' ||
                chip.id === 'markdown' ||
                chip.id === 'table' ||
                chip.id === 'office'
              if (!alwaysShow && cnt === 0 && !active) {
                return null
              }
              return (
                <button
                  key={chip.id}
                  type="button"
                  onClick={() => setActiveCategoryId(chip.id)}
                  className="inline-flex h-7 shrink-0 items-center gap-1.5 rounded-full border px-2.5 text-xs transition-colors"
                  style={{
                    borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                    background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                    color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                    fontWeight: active ? 600 : 400,
                  }}
                >
                  <span>{chip.label}</span>
                  <span
                    className="font-mono-tabular rounded-full px-1.5 text-[0.72rem]"
                    style={{
                      background: active ? 'var(--askify-accent)' : 'var(--askify-surface)',
                      color: active ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                    }}
                  >
                    {cnt}
                  </span>
                </button>
              )
            })}
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            <span
              className="font-mono-tabular hidden text-[0.75rem] xl:inline"
              style={{ color: 'var(--askify-muted)' }}
              title={t('artifactLibrary.totalUsageTitle')}
            >
              {t('artifactLibrary.totalUsageText', {
                count: total,
                size: formatBytes(facets.total_bytes),
              })}
            </span>

            <button
              type="button"
              onClick={() => void loadArtifacts(false)}
              title={t('artifactLibrary.refreshTitle')}
              className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors hover:opacity-85"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-muted)',
              }}
            >
              <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            </button>

            <button
              type="button"
              onClick={() => {
                resetUploadModal()
                setUploadOpen(true)
              }}
              className="inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-semibold transition-opacity hover:opacity-90"
              style={{
                background: 'var(--askify-accent)',
                color: 'var(--askify-accent-fg)',
              }}
            >
              <Plus className="h-3.5 w-3.5" />
              <span>{t('artifactLibrary.pushArtifact')}</span>
            </button>
          </div>
        </div>

        {/* Row 2：关键词 + 多维筛选 + 去重/置顶 + 排序 + 视图与检查器开关 */}
        <div className="flex flex-wrap items-center gap-1.5">
          <div className="relative min-w-[180px] max-w-[280px] flex-1">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
              style={{ color: 'var(--askify-muted)' }}
            />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('artifactLibrary.searchPlaceholder')}
              className="h-7 w-full rounded-md border pl-7 pr-2.5 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            />
          </div>

          <SearchableMultiSelect
            label={t('artifactLibrary.filterSource')}
            options={sourceGroupOptions}
            values={sourceGroups}
            onChange={setSourceGroups}
            triggerClassName="h-7 max-w-[140px]"
          />

          <SearchableMultiSelect
            label={t('artifactLibrary.filterAdoption')}
            options={adoptedOptions}
            values={adopted}
            onChange={setAdopted}
            triggerClassName="h-7 max-w-[140px]"
          />

          {projectOptions.length > 0 && (
            <SearchableMultiSelect
              label={t('artifactLibrary.filterProject')}
              options={projectOptions}
              values={projects}
              onChange={setProjects}
              triggerClassName="h-7 max-w-[160px]"
            />
          )}

          {tagOptions.length > 0 && (
            <SearchableMultiSelect
              label={t('artifactLibrary.filterTag')}
              options={tagOptions}
              values={tags}
              onChange={setTags}
              triggerClassName="h-7 max-w-[150px]"
            />
          )}

          {roadmapOptions.length > 0 && (
            <SearchableMultiSelect
              label={t('taskLinks.filterRoadmap')}
              options={roadmapOptions}
              values={roadmaps}
              onChange={setRoadmaps}
              searchPlaceholder={t('taskLinks.roadmapPlaceholder')}
              emptyText={t('taskLinks.emptyRoadmaps')}
              triggerClassName="h-7 max-w-[160px]"
            />
          )}

          {milestoneOptions.length > 0 && (
            <SearchableMultiSelect
              label={t('taskLinks.filterMilestone')}
              options={milestoneOptions}
              values={milestones}
              onChange={setMilestones}
              searchPlaceholder={t('taskLinks.milestonePlaceholder')}
              emptyText={t('taskLinks.emptyMilestones')}
              triggerClassName="h-7 max-w-[160px]"
            />
          )}

          <TaskTimeRangePicker
            timeField="created_at"
            timePreset={timePreset}
            since={sinceDate}
            until={untilDate}
            hideFieldSelector={true}
            fieldDisplayLabel={t('artifactLibrary.filterTime')}
            emptyScopeLabel={t('artifactLibrary.filterTimeEmptyScope')}
            ariaLabel={t('artifactLibrary.filterTimeAria')}
            onChange={(patch) => {
              if (patch.timePreset !== undefined) setTimePreset(patch.timePreset)
              if (patch.since !== undefined) setSinceDate(patch.since)
              if (patch.until !== undefined) setUntilDate(patch.until)
            }}
          />

          <button
            type="button"
            onClick={() => setDedup((v) => !v)}
            title={t('artifactLibrary.dedupTitle')}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors"
            style={{
              borderColor: dedup ? 'var(--askify-accent)' : 'var(--askify-border)',
              background: dedup ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
              color: dedup ? 'var(--askify-accent)' : 'var(--askify-muted)',
              fontWeight: dedup ? 600 : 400,
            }}
          >
            <Layers className="h-3.5 w-3.5" />
            <span>{dedup ? t('artifactLibrary.dedupOn') : t('artifactLibrary.dedupOff')}</span>
          </button>

          <button
            type="button"
            onClick={() => setPinnedOnly((v) => !v)}
            title={t('artifactLibrary.pinnedOnlyTitle')}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors"
            style={{
              borderColor: pinnedOnly ? 'var(--askify-accent)' : 'var(--askify-border)',
              background: pinnedOnly ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
              color: pinnedOnly ? 'var(--askify-accent)' : 'var(--askify-muted)',
              fontWeight: pinnedOnly ? 600 : 400,
            }}
          >
            <Pin className="h-3 w-3" />
            <span>{t('artifactLibrary.pin')}</span>
          </button>

          <button
            type="button"
            onClick={() => setFinalOnly((v) => !v)}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors"
            style={{
              borderColor: finalOnly ? 'var(--askify-positive)' : 'var(--askify-border)',
              background: finalOnly ? 'var(--askify-positive-bg)' : 'var(--askify-surface)',
              color: finalOnly ? 'var(--askify-positive)' : 'var(--askify-muted)',
              fontWeight: finalOnly ? 600 : 400,
            }}
          >
            <Award className="h-3 w-3" />
            <span>{t('taskLinks.finalOnly')}</span>
          </button>

          {hasActiveFilters && (
            <button
              type="button"
              onClick={resetFilters}
              className="h-7 rounded-md px-2 text-xs hover:underline"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.resetFilters')}
            </button>
          )}

          <div className="ml-auto flex items-center gap-1.5">
            <select
              aria-label={t('artifactLibrary.sortAria')}
              value={sortOrder}
              onChange={(e) => setSortOrder(e.target.value as ArtifactSortOrder)}
              className="h-7 rounded-md border px-2 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              <option value="newest">{t('artifactLibrary.sortNewest')}</option>
              <option value="oldest">{t('artifactLibrary.sortOldest')}</option>
              <option value="size_desc">{t('artifactLibrary.sortSizeDesc')}</option>
              <option value="refs_desc">{t('artifactLibrary.sortRefsDesc')}</option>
            </select>

            <div
              className="inline-flex h-7 items-center rounded-md border p-0.5"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <button
                type="button"
                onClick={() => setViewMode('grid')}
                title={t('artifactLibrary.viewGrid')}
                aria-label={t('artifactLibrary.viewGrid')}
                className="inline-flex h-5.5 w-6 items-center justify-center rounded transition-colors"
                style={{
                  background: viewMode === 'grid' ? 'var(--askify-surface)' : 'transparent',
                  color: viewMode === 'grid' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                }}
              >
                <LayoutGrid className="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                onClick={() => setViewMode('list')}
                title={t('artifactLibrary.viewList')}
                aria-label={t('artifactLibrary.viewList')}
                className="inline-flex h-5.5 w-6 items-center justify-center rounded transition-colors"
                style={{
                  background: viewMode === 'list' ? 'var(--askify-surface)' : 'transparent',
                  color: viewMode === 'list' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                }}
              >
                <List className="h-3.5 w-3.5" />
              </button>
            </div>

            <button
              type="button"
              onClick={() => setInspectorOpen((v) => !v)}
              title={
                inspectorOpen
                  ? t('artifactLibrary.collapseInspectorTitle')
                  : t('artifactLibrary.expandInspectorTitle')
              }
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors"
              style={{
                borderColor: inspectorOpen ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: inspectorOpen ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                color: inspectorOpen ? 'var(--askify-accent)' : 'var(--askify-muted)',
              }}
            >
              {inspectorOpen ? (
                <PanelRightClose className="h-3.5 w-3.5" />
              ) : (
                <PanelRightOpen className="h-3.5 w-3.5" />
              )}
              <span className="hidden md:inline">
                {inspectorOpen
                  ? t('artifactLibrary.collapsePreview')
                  : t('artifactLibrary.expandPreview')}
              </span>
            </button>
          </div>
        </div>

        {/* 跨条目对比选择栏（仅勾选 ≥ 1 项时浮现） */}
        {compareEntries.length > 0 && (
          <div
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-1.5 text-xs"
            style={{
              borderColor: 'var(--askify-accent)',
              background: 'var(--askify-accent-soft)',
            }}
          >
            <div className="flex min-w-0 flex-wrap items-center gap-1.5">
              <Columns2
                className="h-3.5 w-3.5 shrink-0"
                style={{ color: 'var(--askify-accent)' }}
              />
              <span className="font-semibold" style={{ color: 'var(--askify-accent)' }}>
                {t('artifactLibrary.compareSelected', { count: compareEntries.length })}
              </span>
              {compareEntries.map((ce) => (
                <span
                  key={ce.id}
                  className="inline-flex max-w-[180px] items-center gap-1 rounded-full border px-2 py-0.5 text-[0.74rem]"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <span className="truncate">{ce.title}</span>
                  <button
                    type="button"
                    onClick={() => setCompareIds((prev) => prev.filter((id) => id !== ce.id))}
                    aria-label={t('artifactLibrary.removeCompareAria', { title: ce.title })}
                    className="opacity-65 hover:opacity-100"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </span>
              ))}
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <button
                type="button"
                onClick={() => setCompareIds([])}
                className="text-xs hover:underline"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('common.clear')}
              </button>
              <button
                type="button"
                disabled={compareEntries.length < 2}
                onClick={() => {
                  setCompareTone(canvasTone)
                  setCompareOpen(true)
                }}
                className="inline-flex items-center gap-1 rounded-md px-3 py-1 text-xs font-semibold transition-opacity disabled:opacity-45"
                style={{
                  background: 'var(--askify-accent)',
                  color: 'var(--askify-accent-fg)',
                }}
              >
                <Columns2 className="h-3.5 w-3.5" />
                <span>
                  {compareEntries.length < 2
                    ? t('artifactLibrary.selectOneMoreToCompare')
                    : t('artifactLibrary.startCompareNow')}
                </span>
              </button>
            </div>
          </div>
        )}
      </div>

      {/* 主内容双栏：左侧画廊/明细列表 + 右侧可折叠预览与溯源检查器 */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* 左侧主列表区（上方独立滚动 + 底部固定分页栏） */}
        <div
          className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
          style={{ background: 'var(--askify-canvas-well)' }}
        >
          <div ref={listScrollRef} className="flex min-h-0 flex-1 flex-col overflow-y-auto p-3.5">
            {errorMsg && (
              <div
                className="mb-3 rounded-lg border px-3 py-2 text-xs"
                style={{
                  borderColor: 'var(--askify-negative)',
                  background: 'var(--askify-negative-bg)',
                  color: 'var(--askify-negative)',
                }}
              >
                {errorMsg}
              </div>
            )}

            {loading && artifacts.length === 0 ? (
              <div
                className="flex flex-1 items-center justify-center text-xs"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('artifactLibrary.loadingLibrary')}
              </div>
            ) : artifacts.length === 0 ? (
              <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
                <div
                  className="flex h-12 w-12 items-center justify-center rounded-full border"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  <Layers className="h-5 w-5" />
                </div>
                <div className="space-y-1">
                  <div className="text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
                    {hasActiveFilters
                      ? t('artifactLibrary.emptyFilteredTitle')
                      : t('artifactLibrary.emptyLibraryTitle')}
                  </div>
                  <p
                    className="max-w-md text-xs leading-relaxed"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {hasActiveFilters
                      ? t('artifactLibrary.emptyFilteredDesc')
                      : t('artifactLibrary.emptyLibraryDesc')}
                  </p>
                </div>
                {hasActiveFilters ? (
                  <button
                    type="button"
                    onClick={resetFilters}
                    className="rounded-md border px-3 py-1.5 text-xs font-medium"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    {t('artifactLibrary.clearFiltersBtn')}
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={() => {
                      resetUploadModal()
                      setUploadOpen(true)
                    }}
                    className="inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-semibold"
                    style={{
                      background: 'var(--askify-accent)',
                      color: 'var(--askify-accent-fg)',
                    }}
                  >
                    <Upload className="h-3.5 w-3.5" />
                    {t('artifactLibrary.uploadFirstBtn')}
                  </button>
                )}
              </div>
            ) : viewMode === 'grid' ? (
              <>
                <div
                  className={`grid gap-3 ${
                    inspectorOpen
                      ? 'grid-cols-1 sm:grid-cols-2 xl:grid-cols-3'
                      : 'grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4'
                  }`}
                >
                  {artifacts.map((entry) => {
                    const selected = selectedEntry?.id === entry.id
                    const checked = compareIds.includes(entry.id)
                    const comparable = isArtifactComparable(entry)
                    const adopt = artifactAdoptionMeta(entry.adopted)
                    const isImgThumb = entry.kind === 'image' && Boolean(entry.preview_url)
                    return (
                      <div
                        key={entry.id}
                        onClick={() => selectArtifact(entry)}
                        role="button"
                        tabIndex={0}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter' || e.key === ' ') {
                            e.preventDefault()
                            selectArtifact(entry)
                          }
                        }}
                        className="group flex cursor-pointer flex-col overflow-hidden rounded-xl border transition-all"
                        style={{
                          background: 'var(--askify-surface)',
                          borderColor: selected ? 'var(--askify-accent)' : 'var(--askify-border)',
                          boxShadow: selected ? '0 0 0 1px var(--askify-accent)' : undefined,
                        }}
                      >
                        {/* 缩略图区：图片走原生 lazy <img>，其他重格式仅展示轻量视觉占位卡，点击进入检查器才按需加载查看器 */}
                        <div
                          className="relative flex h-32 items-center justify-center overflow-hidden border-b"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-raised)',
                          }}
                        >
                          {isImgThumb ? (
                            <img
                              src={entry.preview_url}
                              alt={entry.title}
                              loading="lazy"
                              className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.02]"
                            />
                          ) : (
                            <div className="flex flex-col items-center gap-1.5 px-4 text-center">
                              <div
                                className="flex h-10 w-10 items-center justify-center rounded-xl border"
                                style={{
                                  borderColor: 'var(--askify-border)',
                                  background: 'var(--askify-surface)',
                                  color: 'var(--askify-accent)',
                                }}
                              >
                                {renderKindIcon(entry.kind, 'h-5 w-5')}
                              </div>
                              <span
                                className="font-mono-tabular max-w-[180px] truncate text-[0.72rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {entry.filename || mediaKindBadgeLabel(entry.kind)}
                              </span>
                            </div>
                          )}

                          {/* 左上：加入跨条目对比勾选 */}
                          {comparable && (
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation()
                                toggleCompareEntry(entry)
                              }}
                              title={
                                checked
                                  ? t('artifactLibrary.removeFromCompareTitle')
                                  : t('artifactLibrary.addToCompareTitle')
                              }
                              aria-label={
                                checked
                                  ? t('artifactLibrary.removeFromCompareTitle')
                                  : t('artifactLibrary.addToCompareTitle')
                              }
                              className={`absolute left-2 top-2 flex h-5 w-5 items-center justify-center rounded border transition-opacity ${
                                checked ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'
                              }`}
                              style={{
                                borderColor: checked
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-control)',
                                background: checked
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-surface)',
                                color: checked ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                              }}
                            >
                              {checked && <Check className="h-3 w-3" />}
                            </button>
                          )}

                          {/* 右上：置顶按钮 / 状态 */}
                          <button
                            type="button"
                            disabled={mutatingId === entry.id}
                            onClick={(e) => {
                              e.stopPropagation()
                              void handleTogglePin(entry)
                            }}
                            title={
                              entry.pinned
                                ? t('artifactLibrary.unpinTitle')
                                : t('artifactLibrary.pinFavoriteTitle')
                            }
                            className={`absolute right-2 top-2 inline-flex h-6 items-center gap-1 rounded-full border px-2 text-[0.7rem] transition-opacity ${
                              entry.pinned ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'
                            }`}
                            style={{
                              borderColor: entry.pinned
                                ? 'var(--askify-accent)'
                                : 'var(--askify-border)',
                              background: entry.pinned
                                ? 'var(--askify-accent-soft)'
                                : 'var(--askify-surface)',
                              color: entry.pinned ? 'var(--askify-accent)' : 'var(--askify-muted)',
                            }}
                          >
                            <Pin className="h-2.5 w-2.5" />
                            {entry.pinned && <span>{t('artifactLibrary.pin')}</span>}
                          </button>
                        </div>

                        {/* 卡片正文 */}
                        <div className="flex flex-1 flex-col gap-1.5 p-3">
                          <div className="flex flex-wrap items-center gap-1 text-[0.72rem]">
                            <span
                              className="rounded px-1.5 py-0.5 font-medium"
                              style={{
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-text)',
                              }}
                            >
                              {mediaKindBadgeLabel(entry.kind)}
                            </span>
                            <span
                              className="rounded px-1.5 py-0.5 font-medium"
                              style={{ background: adopt.bg, color: adopt.fg }}
                            >
                              {adopt.label}
                            </span>
                            {entry.reference_count > 1 && (
                              <span
                                className="font-mono-tabular rounded px-1.5 py-0.5"
                                style={{
                                  background: 'var(--askify-accent-soft)',
                                  color: 'var(--askify-accent)',
                                }}
                                title={t('artifactLibrary.referencedByCount', {
                                  count: entry.reference_count,
                                })}
                              >
                                ×{entry.reference_count}
                              </span>
                            )}
                          </div>

                          <div
                            className="line-clamp-2 text-[0.88rem] font-semibold leading-snug"
                            style={{ color: 'var(--askify-text)' }}
                            title={entry.title}
                          >
                            {entry.title}
                          </div>

                          <div
                            className="font-mono-tabular mt-auto flex items-center justify-between gap-2 pt-1 text-[0.72rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            <span className="truncate">
                              {[entry.project, formatBytes(entry.size)].filter(Boolean).join(' · ')}
                            </span>
                            <span className="shrink-0">{formatArtifactTime(entry.created_at)}</span>
                          </div>
                        </div>
                      </div>
                    )
                  })}
                </div>
                {/* 画廊自动续载哨兵 */}
                <div
                  ref={loadMoreSentinelRef}
                  className="flex items-center justify-center gap-2 py-4 text-xs"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {artifacts.length < total ? (
                    <>
                      <span>
                        {loadingMore
                          ? t('artifactLibrary.loadingMore')
                          : t('artifactLibrary.autoLoadMoreHint')}
                      </span>
                      {!loadingMore && (
                        <button
                          type="button"
                          onClick={() => void loadMoreGallery()}
                          className="rounded-md border px-2 py-0.5 text-[0.74rem] transition-colors"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          {t('artifactLibrary.loadMoreBatch')}
                        </button>
                      )}
                    </>
                  ) : (
                    <span>{t('artifactLibrary.allLoadedHint', { total })}</span>
                  )}
                </div>
              </>
            ) : (
              /* 紧凑明细表格视图 */
              <div
                className="overflow-hidden rounded-xl border"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <table className="w-full border-collapse text-left text-xs">
                  <thead>
                    <tr
                      className="border-b text-[0.74rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-muted)',
                      }}
                    >
                      <th
                        className="w-10 px-2.5 py-2 text-center"
                        aria-label={t('artifactLibrary.colCompare')}
                      />
                      <th className="whitespace-nowrap px-2.5 py-2">
                        {t('artifactLibrary.colName')}
                      </th>
                      <th className="whitespace-nowrap px-2.5 py-2">
                        {t('artifactLibrary.colType')}
                      </th>
                      <th className="whitespace-nowrap px-2.5 py-2">
                        {t('artifactLibrary.colSourceAdoption')}
                      </th>
                      <th className="hidden whitespace-nowrap px-2.5 py-2 md:table-cell">
                        {t('artifactLibrary.colProject')}
                      </th>
                      <th className="hidden whitespace-nowrap px-2.5 py-2 sm:table-cell">
                        {t('artifactLibrary.colSize')}
                      </th>
                      <th className="whitespace-nowrap px-2.5 py-2 text-right">
                        {t('artifactLibrary.colTime')}
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {artifacts.map((entry) => {
                      const selected = selectedEntry?.id === entry.id
                      const checked = compareIds.includes(entry.id)
                      const comparable = isArtifactComparable(entry)
                      const adopt = artifactAdoptionMeta(entry.adopted)
                      return (
                        <tr
                          key={entry.id}
                          onClick={() => selectArtifact(entry)}
                          className="cursor-pointer border-b transition-colors last:border-b-0"
                          style={{
                            borderColor: 'var(--askify-rule)',
                            background: selected ? 'var(--askify-accent-soft)' : 'transparent',
                          }}
                        >
                          <td
                            className="px-2.5 py-2 text-center"
                            onClick={(e) => {
                              e.stopPropagation()
                              if (comparable) {
                                toggleCompareEntry(entry)
                              }
                            }}
                          >
                            {comparable ? (
                              <span
                                className="inline-flex h-4 w-4 items-center justify-center rounded border align-middle"
                                style={{
                                  borderColor: checked
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-control)',
                                  background: checked ? 'var(--askify-accent)' : 'transparent',
                                  color: 'var(--askify-accent-fg)',
                                }}
                              >
                                {checked && <Check className="h-2.5 w-2.5" />}
                              </span>
                            ) : (
                              <span className="opacity-25">—</span>
                            )}
                          </td>
                          <td className="max-w-[280px] px-2.5 py-2">
                            <div className="flex items-center gap-2">
                              <span style={{ color: 'var(--askify-accent)' }}>
                                {renderKindIcon(entry.kind, 'h-3.5 w-3.5 shrink-0')}
                              </span>
                              <span
                                className="truncate font-medium"
                                style={{ color: 'var(--askify-text)' }}
                                title={entry.title}
                              >
                                {entry.title}
                              </span>
                              {entry.pinned && (
                                <Pin
                                  className="h-3 w-3 shrink-0"
                                  style={{ color: 'var(--askify-accent)' }}
                                />
                              )}
                              {entry.reference_count > 1 && (
                                <span
                                  className="font-mono-tabular shrink-0 rounded px-1 text-[0.7rem]"
                                  style={{
                                    background: 'var(--askify-accent-soft)',
                                    color: 'var(--askify-accent)',
                                  }}
                                >
                                  ×{entry.reference_count}
                                </span>
                              )}
                            </div>
                            {entry.filename && entry.filename !== entry.title && (
                              <div
                                className="font-mono-tabular truncate pl-5.5 text-[0.72rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {entry.filename}
                              </div>
                            )}
                          </td>
                          <td className="whitespace-nowrap px-2.5 py-2">
                            <span
                              className="rounded border px-1.5 py-0.5 text-[0.72rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {mediaKindBadgeLabel(entry.kind)}
                            </span>
                          </td>
                          <td className="whitespace-nowrap px-2.5 py-2">
                            <div className="flex items-center gap-1">
                              <span
                                className="rounded px-1.5 py-0.5 text-[0.72rem]"
                                style={{ background: adopt.bg, color: adopt.fg }}
                              >
                                {adopt.label}
                              </span>
                              <span
                                className="text-[0.72rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {ARTIFACT_SOURCE_GROUP_LABEL[entry.source_group] ??
                                  entry.source_group}
                              </span>
                            </div>
                          </td>
                          <td
                            className="font-mono-tabular hidden whitespace-nowrap px-2.5 py-2 md:table-cell"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {entry.project || '—'}
                          </td>
                          <td
                            className="font-mono-tabular hidden whitespace-nowrap px-2.5 py-2 sm:table-cell"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {formatBytes(entry.size)}
                          </td>
                          <td
                            className="font-mono-tabular whitespace-nowrap px-2.5 py-2 text-right"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {formatArtifactTime(entry.created_at)}
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </div>

          {total > 0 &&
            (viewMode === 'list' ? (
              <PaginationBar
                page={page}
                pageSize={pageSize}
                total={total}
                currentCount={artifacts.length}
                loading={loading}
                onPageChange={goToPage}
                onPageSizeChange={setPageSize}
              />
            ) : (
              <div
                className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t px-3.5 py-2 text-xs"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
              >
                <span className="font-mono-tabular text-[0.74rem]">
                  {t('artifactLibrary.loadedSummary', {
                    loaded: artifacts.length,
                    total,
                  })}
                </span>
                <div className="flex items-center gap-2">
                  {artifacts.length < total && (
                    <button
                      type="button"
                      disabled={loadingMore}
                      onClick={() => void loadMoreGallery()}
                      className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-colors disabled:opacity-50"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      {loadingMore
                        ? t('artifactLibrary.loadingMore')
                        : t('artifactLibrary.loadMoreBatch')}
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => listScrollRef.current?.scrollTo({ top: 0, behavior: 'smooth' })}
                    className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    <ArrowUp className="h-3.5 w-3.5" />
                    <span>{t('artifactLibrary.backToTop')}</span>
                  </button>
                </div>
              </div>
            ))}
        </div>

        {/* 右侧可折叠预览与溯源检查器 */}
        {inspectorOpen && (
          <aside
            className="flex w-full shrink-0 flex-col overflow-hidden border-l lg:w-[460px] xl:w-[540px]"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            {!selectedEntry ? (
              <div
                className="flex flex-1 flex-col items-center justify-center gap-2 p-6 text-center text-xs"
                style={{ color: 'var(--askify-muted)' }}
              >
                <Sparkles className="h-5 w-5 opacity-60" />
                <span>{t('artifactLibrary.selectArtifactPrompt')}</span>
              </div>
            ) : (
              <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
                {/* 检查器头部：标题 + 快捷动作 */}
                <div
                  className="shrink-0 space-y-2 border-b p-3.5"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0 flex-1">
                      <div className="mb-1 flex flex-wrap items-center gap-1.5 text-[0.72rem]">
                        <span
                          className="font-mono-tabular rounded border px-1.5 py-0.5"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          {mediaKindBadgeLabel(selectedEntry.kind)}
                        </span>
                        {(() => {
                          const adopt = artifactAdoptionMeta(selectedEntry.adopted)
                          return (
                            <span
                              className="rounded px-1.5 py-0.5 font-medium"
                              style={{ background: adopt.bg, color: adopt.fg }}
                            >
                              {adopt.label}
                            </span>
                          )
                        })()}
                        <span
                          className="font-mono-tabular"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {ARTIFACT_SOURCE_ROLE_LABEL[selectedEntry.source_role] ??
                            selectedEntry.source_role}
                        </span>
                      </div>

                      {editingMeta ? (
                        <div className="space-y-1.5 pt-1">
                          <input
                            type="text"
                            value={editTitleDraft}
                            onChange={(e) => setEditTitleDraft(e.target.value)}
                            className="h-7 w-full rounded border px-2 text-xs outline-none"
                            style={{
                              borderColor: 'var(--askify-accent)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-text)',
                            }}
                            placeholder={t('artifactLibrary.editTitlePlaceholder')}
                          />
                          <input
                            type="text"
                            value={editTagsDraft}
                            onChange={(e) => setEditTagsDraft(e.target.value)}
                            className="h-7 w-full rounded border px-2 text-xs outline-none"
                            style={{
                              borderColor: 'var(--askify-control)',
                              background: 'var(--askify-surface)',
                              color: 'var(--askify-text)',
                            }}
                            placeholder={t('artifactLibrary.editTagsPlaceholder')}
                          />
                          <div className="flex items-center gap-1.5">
                            <button
                              type="button"
                              disabled={mutatingId === selectedEntry.id}
                              onClick={() => void handleSaveMetaEdit(selectedEntry)}
                              className="rounded px-2.5 py-1 text-xs font-medium"
                              style={{
                                background: 'var(--askify-accent)',
                                color: 'var(--askify-accent-fg)',
                              }}
                            >
                              {t('common.save')}
                            </button>
                            <button
                              type="button"
                              onClick={() => setEditingMeta(false)}
                              className="rounded border px-2 py-1 text-xs"
                              style={{
                                borderColor: 'var(--askify-border)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {t('common.cancel')}
                            </button>
                          </div>
                        </div>
                      ) : (
                        <h3
                          className="break-words text-sm font-semibold leading-snug"
                          style={{ color: 'var(--askify-text)' }}
                        >
                          {selectedEntry.title}
                        </h3>
                      )}
                    </div>

                    <button
                      type="button"
                      onClick={() => setInspectorOpen(false)}
                      title={t('artifactLibrary.collapseInspectorAria')}
                      aria-label={t('artifactLibrary.collapseInspectorAria')}
                      className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded border hover:opacity-80"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-muted)',
                      }}
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  </div>

                  {selectedEntry.description && !editingMeta && (
                    <p className="text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
                      {selectedEntry.description}
                    </p>
                  )}

                  {/* 快捷操作按钮行 */}
                  <div className="flex flex-wrap items-center gap-1.5 pt-0.5 text-xs">
                    {selectedEntry.preview_url && (
                      <button
                        type="button"
                        onClick={() => handleCopyArtifactLink(selectedEntry, 'raw')}
                        className="inline-flex h-7 items-center gap-1 rounded-md border px-2 font-medium transition-opacity hover:opacity-85"
                        style={{
                          borderColor: 'var(--askify-accent)',
                          background: 'var(--askify-accent-soft)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        <Copy className="h-3 w-3" />
                        <span>{t('artifactLibrary.copyDirectLink')}</span>
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() =>
                        setShareTarget({
                          kind: 'artifact',
                          id: selectedEntry.id,
                          title: selectedEntry.title,
                        })
                      }
                      className="inline-flex h-7 items-center gap-1 rounded-md border px-2 font-medium transition-opacity hover:opacity-85"
                      style={{
                        borderColor: 'var(--askify-accent)',
                        background: 'var(--askify-accent-soft)',
                        color: 'var(--askify-accent)',
                      }}
                    >
                      <Share2 className="h-3 w-3" />
                      <span>{t('share.shareArtifactBtn')}</span>
                    </button>

                    <button
                      type="button"
                      onClick={() => handleCopyArtifactLink(selectedEntry, 'workbench')}
                      className="inline-flex h-7 items-center gap-1 rounded-md border px-2 transition-opacity hover:opacity-85"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <Link2 className="h-3 w-3" />
                      <span>{t('artifactLibrary.deepLink')}</span>
                    </button>

                    {selectedEntry.preview_url && (
                      <button
                        type="button"
                        onClick={() => handleOpenRawInBrowser(selectedEntry)}
                        className="inline-flex h-7 items-center gap-1 rounded-md border px-2 transition-opacity hover:opacity-85"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <ExternalLink className="h-3 w-3" />
                        <span>{t('artifactLibrary.newTab')}</span>
                      </button>
                    )}

                    {isArtifactComparable(selectedEntry) && (
                      <button
                        type="button"
                        onClick={() => toggleCompareEntry(selectedEntry)}
                        className="inline-flex h-7 items-center gap-1 rounded-md border px-2 transition-opacity hover:opacity-85"
                        style={{
                          borderColor: compareIds.includes(selectedEntry.id)
                            ? 'var(--askify-accent)'
                            : 'var(--askify-border)',
                          background: compareIds.includes(selectedEntry.id)
                            ? 'var(--askify-accent-soft)'
                            : 'var(--askify-surface)',
                          color: compareIds.includes(selectedEntry.id)
                            ? 'var(--askify-accent)'
                            : 'var(--askify-text)',
                        }}
                      >
                        <Columns2 className="h-3 w-3" />
                        <span>
                          {compareIds.includes(selectedEntry.id)
                            ? t('artifactLibrary.inCompare')
                            : t('artifactLibrary.addCompare')}
                        </span>
                      </button>
                    )}

                    <button
                      type="button"
                      disabled={mutatingId === selectedEntry.id}
                      onClick={() => void handleTogglePin(selectedEntry)}
                      className="inline-flex h-7 items-center gap-1 rounded-md border px-2 transition-opacity hover:opacity-85"
                      style={{
                        borderColor: selectedEntry.pinned
                          ? 'var(--askify-accent)'
                          : 'var(--askify-border)',
                        background: selectedEntry.pinned
                          ? 'var(--askify-accent-soft)'
                          : 'var(--askify-surface)',
                        color: selectedEntry.pinned
                          ? 'var(--askify-accent)'
                          : 'var(--askify-muted)',
                      }}
                    >
                      <Pin className="h-3 w-3" />
                      <span>
                        {selectedEntry.pinned
                          ? t('artifactLibrary.pinned')
                          : t('artifactLibrary.pin')}
                      </span>
                    </button>

                    {selectedEntry.standalone_id && selectedEntry.ref_type === 'path' && (
                      <button
                        type="button"
                        disabled={mutatingId === selectedEntry.id}
                        onClick={() => void handleSnapshotLocalPath(selectedEntry)}
                        title={t('artifactLibrary.saveSnapshotTitle')}
                        className="inline-flex h-7 items-center gap-1 rounded-md border px-2 transition-opacity hover:opacity-85 disabled:opacity-50"
                        style={{
                          borderColor: 'var(--askify-accent)',
                          background: 'var(--askify-accent-soft)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        <Upload className="h-3 w-3" />
                        <span>{t('artifactLibrary.saveSnapshotBtn')}</span>
                      </button>
                    )}

                    {selectedEntry.standalone_id && (
                      <button
                        type="button"
                        disabled={mutatingId === selectedEntry.id}
                        onClick={() => void handleToggleFinal(selectedEntry)}
                        className="inline-flex h-7 items-center gap-1 rounded-md border px-2 transition-opacity hover:opacity-85"
                        style={{
                          borderColor: selectedEntry.final
                            ? 'var(--askify-positive)'
                            : 'var(--askify-border)',
                          background: selectedEntry.final
                            ? 'var(--askify-positive-bg)'
                            : 'var(--askify-surface)',
                          color: selectedEntry.final
                            ? 'var(--askify-positive)'
                            : 'var(--askify-muted)',
                        }}
                      >
                        <Award className="h-3 w-3" />
                        <span>
                          {selectedEntry.final
                            ? t('taskLinks.unmarkFinal')
                            : t('taskLinks.markFinal')}
                        </span>
                      </button>
                    )}

                    <TaskRefBadge
                      taskRef={selectedEntry.task_ref}
                      editable={Boolean(
                        selectedEntry.standalone_id || selectedEntry.primary_item_id,
                      )}
                      compact
                      onJumpToTask={onJumpToTask}
                      onSaveTaskRef={(raw) => handleSaveEntryTaskRef(selectedEntry, raw)}
                    />

                    {selectedEntry.standalone_id && !editingMeta && (
                      <>
                        <button
                          type="button"
                          onClick={() => {
                            setEditTitleDraft(selectedEntry.title)
                            setEditTagsDraft((selectedEntry.tags ?? []).join(', '))
                            setEditingMeta(true)
                          }}
                          className="inline-flex h-7 items-center rounded-md border px-2 transition-opacity hover:opacity-85"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          {t('common.edit')}
                        </button>
                        <button
                          type="button"
                          disabled={mutatingId === selectedEntry.id}
                          onClick={() => void handleDeleteStandalone(selectedEntry)}
                          title={t('artifactLibrary.deleteStandaloneTitle')}
                          className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-opacity hover:opacity-85"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-negative)',
                          }}
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </>
                    )}
                  </div>
                </div>

                {/* 主预览区（按需渲染对应格式查看器） */}
                <div className="p-3.5">
                  <MediaAssetRenderer
                    key="artifact-inspector-preview"
                    item={artifactEntryToSyntheticItem(selectedEntry)}
                    asset={artifactEntryToMediaAsset(selectedEntry)}
                    canvasTone={canvasTone}
                    compact={true}
                    fullscreenSwitch={
                      artifactFullscreenSlides.length > 1
                        ? {
                            items: artifactFullscreenSlides,
                            activeIndex: Math.max(
                              0,
                              artifacts.findIndex((a) => a.id === selectedEntry.id),
                            ),
                            onSelectIndex: (nextIdx) => {
                              const target = artifacts[nextIdx]
                              if (target) {
                                setSelectedId(target.id)
                              }
                            },
                          }
                        : undefined
                    }
                  />
                </div>

                {/* 溯源上下文列表（支持跨轮次引用与一键跳回原提问） */}
                <div className="border-t p-3.5" style={{ borderColor: 'var(--askify-border)' }}>
                  <div
                    className="mb-2 flex items-center justify-between text-xs font-semibold"
                    style={{ color: 'var(--askify-text)' }}
                  >
                    <span>
                      {t('artifactLibrary.referencesHeading', {
                        count: selectedEntry.references.length,
                      })}
                    </span>
                    {selectedEntry.blob_id && (
                      <span
                        className="font-mono-tabular text-[0.72rem] font-normal"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {selectedEntry.blob_id.slice(0, 14)}
                      </span>
                    )}
                  </div>
                  <div className="space-y-2">
                    {selectedEntry.references.map((ref) => {
                      const refAdopt = artifactAdoptionMeta(ref.adopted)
                      return (
                        <div
                          key={ref.occurrence_id}
                          className="rounded-lg border p-2.5 text-xs"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-raised)',
                          }}
                        >
                          <div className="flex items-center justify-between gap-2">
                            <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                              <span
                                className="rounded px-1.5 py-0.5 text-[0.7rem] font-medium"
                                style={{ background: refAdopt.bg, color: refAdopt.fg }}
                              >
                                {refAdopt.label}
                              </span>
                              <span style={{ color: 'var(--askify-muted)' }}>
                                {ARTIFACT_SOURCE_ROLE_LABEL[ref.source_role] ?? ref.source_role}
                              </span>
                              {ref.item_id && (
                                <span
                                  className="font-mono-tabular text-[0.72rem]"
                                  style={{ color: 'var(--askify-muted)' }}
                                >
                                  {ref.item_id}
                                </span>
                              )}
                            </div>
                            {ref.item_id && (
                              <button
                                type="button"
                                onClick={() => onJumpToItem(ref.item_id!, ref.question_id)}
                                className="inline-flex shrink-0 items-center gap-0.5 rounded border px-2 py-0.5 text-[0.74rem] font-medium transition-opacity hover:opacity-85"
                                style={{
                                  borderColor: 'var(--askify-accent)',
                                  background: 'var(--askify-accent-soft)',
                                  color: 'var(--askify-accent)',
                                }}
                              >
                                <span>{t('artifactLibrary.jumpToItem')}</span>
                                <ArrowUpRight className="h-3 w-3" />
                              </button>
                            )}
                          </div>
                          {ref.item_title && (
                            <div
                              className="mt-1 truncate font-medium"
                              style={{ color: 'var(--askify-text)' }}
                              title={ref.item_title}
                            >
                              {ref.item_title}
                            </div>
                          )}
                          <div
                            className="font-mono-tabular mt-1 flex flex-wrap items-center gap-x-2 text-[0.72rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {ref.question_id && (
                              <span>
                                {t('artifactLibrary.refQuestion', { id: ref.question_id })}
                              </span>
                            )}
                            {ref.option_key && (
                              <span>{t('artifactLibrary.refOption', { key: ref.option_key })}</span>
                            )}
                            {ref.project && <span>{ref.project}</span>}
                            <span>{formatArtifactTime(ref.created_at)}</span>
                          </div>
                        </div>
                      )
                    })}
                  </div>
                </div>

                {/* 元数据区 */}
                <div
                  className="border-t p-3.5 text-xs"
                  style={{ borderColor: 'var(--askify-border)' }}
                >
                  <div className="mb-2 font-semibold" style={{ color: 'var(--askify-text)' }}>
                    {t('artifactLibrary.metadataHeading')}
                  </div>
                  <dl className="grid grid-cols-[72px_1fr] gap-y-1.5 text-[0.76rem]">
                    <dt style={{ color: 'var(--askify-muted)' }}>{t('artifactLibrary.metaId')}</dt>
                    <dd
                      className="font-mono-tabular break-all"
                      style={{ color: 'var(--askify-text)' }}
                    >
                      {selectedEntry.id}
                    </dd>
                    {selectedEntry.filename && (
                      <>
                        <dt style={{ color: 'var(--askify-muted)' }}>
                          {t('artifactLibrary.metaFilename')}
                        </dt>
                        <dd
                          className="font-mono-tabular break-all"
                          style={{ color: 'var(--askify-text)' }}
                        >
                          {selectedEntry.filename}
                        </dd>
                      </>
                    )}
                    <dt style={{ color: 'var(--askify-muted)' }}>
                      {t('artifactLibrary.metaMimeSize')}
                    </dt>
                    <dd className="font-mono-tabular" style={{ color: 'var(--askify-text)' }}>
                      {[selectedEntry.mime || '—', formatBytes(selectedEntry.size)].join(' · ')}
                    </dd>
                    {selectedEntry.project && (
                      <>
                        <dt style={{ color: 'var(--askify-muted)' }}>
                          {t('artifactLibrary.metaProject')}
                        </dt>
                        <dd className="font-mono-tabular" style={{ color: 'var(--askify-accent)' }}>
                          {selectedEntry.project}
                        </dd>
                      </>
                    )}
                    {selectedEntry.host && (
                      <>
                        <dt style={{ color: 'var(--askify-muted)' }}>
                          {t('artifactLibrary.metaHost')}
                        </dt>
                        <dd className="font-mono-tabular" style={{ color: 'var(--askify-text)' }}>
                          @{selectedEntry.host}
                        </dd>
                      </>
                    )}
                    {(selectedEntry.tags?.length ?? 0) > 0 && (
                      <>
                        <dt style={{ color: 'var(--askify-muted)' }}>
                          {t('artifactLibrary.metaTags')}
                        </dt>
                        <dd className="flex flex-wrap gap-1">
                          {selectedEntry.tags!.map((tag) => (
                            <span
                              key={tag}
                              className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.7rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              #{tag}
                            </span>
                          ))}
                        </dd>
                      </>
                    )}
                  </dl>
                </div>
              </div>
            )}
          </aside>
        )}
      </div>

      {/* 跨条目 CompareStage 对比弹窗 */}
      {compareOpen && compareItem && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={t('artifactLibrary.compareDialogAria')}
          className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-5"
          style={{ background: 'rgba(0, 0, 0, 0.56)' }}
          onClick={(e) => {
            if (e.target === e.currentTarget) {
              setCompareOpen(false)
            }
          }}
        >
          <div
            className="flex h-[92vh] w-[95vw] max-w-[1680px] flex-col overflow-hidden rounded-xl border shadow-2xl"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            <div
              className="flex items-center justify-between gap-3 border-b px-4 py-2.5 text-xs"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div
                className="flex items-center gap-2 font-semibold"
                style={{ color: 'var(--askify-text)' }}
              >
                <Columns2 className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                <span>{compareItem.title}</span>
              </div>
              <div className="flex items-center gap-2">
                {compareIds.length >= 2 && (
                  <button
                    type="button"
                    onClick={() =>
                      setShareTarget({
                        kind: 'compare',
                        ids: compareIds,
                        title: compareItem.title,
                      })
                    }
                    className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-accent)',
                      background: 'var(--askify-accent-soft)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    <Share2 className="h-3.5 w-3.5" />
                    <span>{t('share.shareCompareBtn')}</span>
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => setCompareOpen(false)}
                  className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <X className="h-3.5 w-3.5" />
                  {t('common.close')}
                </button>
              </div>
            </div>
            <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
              <Suspense
                fallback={
                  <div
                    className="flex flex-1 items-center justify-center text-xs"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('artifactLibrary.loadingCompareStage')}
                  </div>
                }
              >
                <LazyCompareStage
                  item={compareItem}
                  winnerId=""
                  starredIds={[]}
                  eliminatedIds={[]}
                  canvasTone={compareTone}
                  immersive={false}
                  embed={true}
                  onSelectWinner={() => undefined}
                  onToggleStar={() => undefined}
                  onToggleEliminate={() => undefined}
                  onCanvasToneChange={(tone) => {
                    setCompareTone(tone)
                    onCanvasToneChange?.(tone)
                  }}
                  onToggleImmersive={() => undefined}
                />
              </Suspense>
            </div>
          </div>
        </div>
      )}

      {/* 独立直推产物弹窗（零阻塞、不占待审队列） */}
      {uploadOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label={t('artifactLibrary.uploadDialogAria')}
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4 backdrop-blur-[1px]"
          onMouseDown={(e) => {
            if (e.target === e.currentTarget && !uploading) {
              setUploadOpen(false)
            }
          }}
        >
          <div
            className="w-full max-w-[520px] overflow-hidden rounded-xl border shadow-2xl"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            <div
              className="flex items-center justify-between border-b px-4 py-3"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div
                className="flex items-center gap-2 text-sm font-semibold"
                style={{ color: 'var(--askify-text)' }}
              >
                <Upload className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('artifactLibrary.uploadModalTitle')}</span>
              </div>
              <button
                type="button"
                disabled={uploading}
                onClick={() => setUploadOpen(false)}
                className="rounded p-1 hover:opacity-80"
                style={{ color: 'var(--askify-muted)' }}
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="space-y-3 p-4 text-xs">
              {/* 来源形态切换 */}
              <div
                className="grid grid-cols-3 rounded-lg p-0.5"
                style={{ background: 'var(--askify-raised)' }}
              >
                {(
                  [
                    ['file', 'artifactLibrary.modeFile'],
                    ['url', 'artifactLibrary.modeUrl'],
                    ['inline', 'artifactLibrary.modeInline'],
                  ] as const
                ).map(([mKey, mLabelKey]) => {
                  const active = uploadMode === mKey
                  return (
                    <button
                      key={mKey}
                      type="button"
                      onClick={() => setUploadMode(mKey)}
                      className="rounded-md py-1.5 font-medium transition-colors"
                      style={{
                        background: active ? 'var(--askify-surface)' : 'transparent',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      }}
                    >
                      {t(mLabelKey)}
                    </button>
                  )
                })}
              </div>

              {uploadMode === 'file' && (
                <div>
                  <input
                    ref={fileInputRef}
                    type="file"
                    className="hidden"
                    onChange={(e) => {
                      const f = e.target.files?.[0] ?? null
                      setUploadFile(f)
                      if (f && !uploadTitle.trim()) {
                        setUploadTitle(f.name)
                      }
                    }}
                  />
                  <button
                    type="button"
                    onClick={() => fileInputRef.current?.click()}
                    className="flex w-full flex-col items-center justify-center gap-1.5 rounded-xl border border-dashed px-4 py-6 text-center transition-colors hover:opacity-90"
                    style={{
                      borderColor: uploadFile ? 'var(--askify-accent)' : 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <Upload className="h-5 w-5" style={{ color: 'var(--askify-accent)' }} />
                    <span className="font-medium">
                      {uploadFile
                        ? t('artifactLibrary.selectedFileSummary', {
                            name: uploadFile.name,
                            size: formatBytes(uploadFile.size),
                          })
                        : t('artifactLibrary.selectFilePrompt')}
                    </span>
                    <span className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                      {t('artifactLibrary.multiFileHtmlCliHint')}
                    </span>
                  </button>
                </div>
              )}

              {uploadMode === 'url' && (
                <div className="space-y-1">
                  <label className="block font-medium" style={{ color: 'var(--askify-muted)' }}>
                    {t('artifactLibrary.fieldPreviewUrl')}
                  </label>
                  <input
                    type="url"
                    value={uploadUrl}
                    onChange={(e) => setUploadUrl(e.target.value)}
                    placeholder="https://example.com/demo"
                    className="h-8 w-full rounded-md border px-2.5 outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
              )}

              {uploadMode === 'inline' && (
                <div className="space-y-1">
                  <label className="block font-medium" style={{ color: 'var(--askify-muted)' }}>
                    {t('artifactLibrary.fieldMarkdownBody')}
                  </label>
                  <textarea
                    rows={5}
                    value={uploadInline}
                    onChange={(e) => setUploadInline(e.target.value)}
                    placeholder={t('artifactLibrary.markdownPlaceholder')}
                    className="w-full rounded-md border p-2.5 font-mono outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
              )}

              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                <div className="space-y-1">
                  <label className="block font-medium" style={{ color: 'var(--askify-muted)' }}>
                    {t('artifactLibrary.fieldTitle')}
                  </label>
                  <input
                    type="text"
                    value={uploadTitle}
                    onChange={(e) => setUploadTitle(e.target.value)}
                    placeholder={t('artifactLibrary.titlePlaceholder')}
                    className="h-8 w-full rounded-md border px-2.5 outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
                <div className="space-y-1">
                  <label className="block font-medium" style={{ color: 'var(--askify-muted)' }}>
                    {t('artifactLibrary.fieldProjectOptional')}
                  </label>
                  <input
                    type="text"
                    value={uploadProject}
                    onChange={(e) => setUploadProject(e.target.value)}
                    placeholder={t('artifactLibrary.projectPlaceholder')}
                    className="h-8 w-full rounded-md border px-2.5 outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                <div className="space-y-1">
                  <label className="block font-medium" style={{ color: 'var(--askify-muted)' }}>
                    {t('artifactLibrary.fieldTagsOptional')}
                  </label>
                  <input
                    type="text"
                    value={uploadTags}
                    onChange={(e) => setUploadTags(e.target.value)}
                    placeholder="prototype, v0.3, final"
                    className="h-8 w-full rounded-md border px-2.5 outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
                <div className="space-y-1">
                  <label className="block font-medium" style={{ color: 'var(--askify-muted)' }}>
                    {t('artifactLibrary.fieldDescOptional')}
                  </label>
                  <input
                    type="text"
                    value={uploadDesc}
                    onChange={(e) => setUploadDesc(e.target.value)}
                    placeholder={t('artifactLibrary.descPlaceholder')}
                    className="h-8 w-full rounded-md border px-2.5 outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
              </div>

              <label className="flex cursor-pointer items-center gap-2 pt-0.5">
                <input
                  type="checkbox"
                  checked={uploadPinned}
                  onChange={(e) => setUploadPinned(e.target.checked)}
                />
                <span style={{ color: 'var(--askify-text)' }}>
                  {t('artifactLibrary.pinImmediately')}
                </span>
              </label>

              {uploadError && (
                <div
                  className="rounded-md border px-2.5 py-1.5"
                  style={{
                    borderColor: 'var(--askify-negative)',
                    background: 'var(--askify-negative-bg)',
                    color: 'var(--askify-negative)',
                  }}
                >
                  {uploadError}
                </div>
              )}

              <div className="flex items-center justify-end gap-2 pt-1">
                <button
                  type="button"
                  disabled={uploading}
                  onClick={() => setUploadOpen(false)}
                  className="h-8 rounded-md border px-3 font-medium"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  {t('common.cancel')}
                </button>
                <button
                  type="button"
                  disabled={uploading}
                  onClick={() => void handleSubmitUpload()}
                  className="h-8 rounded-md px-4 font-semibold disabled:opacity-50"
                  style={{
                    background: 'var(--askify-accent)',
                    color: 'var(--askify-accent-fg)',
                  }}
                >
                  {uploading ? t('artifactLibrary.uploading') : t('artifactLibrary.pushToLibrary')}
                </button>
              </div>
            </div>
          </div>
        </div>
      )}
      {/* 单产物 / 对比快照只读分享弹窗 */}
      {shareTarget && (
        <ShareLinkModal
          targetKind={shareTarget.kind}
          targetId={shareTarget.kind === 'artifact' ? shareTarget.id : undefined}
          targetTitle={shareTarget.title}
          compareArtifactIds={shareTarget.kind === 'compare' ? shareTarget.ids : undefined}
          readonlyOnly={true}
          onClose={() => setShareTarget(null)}
        />
      )}
    </div>
  )
}
