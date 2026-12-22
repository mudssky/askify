import {
  ChevronDown,
  ChevronRight,
  Folder,
  FolderOpen,
  FolderPlus,
  Inbox,
  Layers,
  Pencil,
  Tag,
  Trash2,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { createArtifactFolder, deleteArtifactFolder, renameArtifactFolder } from '../../lib/api'
import {
  type ArtifactFolderTreeNode,
  buildArtifactFolderTree,
  getFolderAncestors,
  normalizeFolderPath,
} from '../../lib/artifactFolders'
import { emitToast } from '../../lib/clipboard'
import type { ArtifactFacets } from '../../lib/types'
import { ModalShell } from '../ui'

export const ARTIFACT_DRAG_MIME = 'application/x-askify-artifact-id'

export type ArtifactFolderScope =
  | { kind: 'all' }
  | { kind: 'review'; project?: string }
  | { kind: 'unfiled' }
  | { kind: 'folder'; path: string }

export interface ArtifactFolderSidebarProps {
  open: boolean
  scope: ArtifactFolderScope
  facets: ArtifactFacets
  totalCount: number
  onSelectScope: (next: ArtifactFolderScope) => void
  onMoveArtifactToFolder: (standaloneId: string, targetFolder: string) => Promise<void> | void
  onFoldersMutated: (nextScope?: ArtifactFolderScope) => Promise<void> | void
  onClose?: () => void
}

type FolderDialogState =
  | { mode: 'create'; initialPath: string }
  | { mode: 'rename'; oldPath: string; initialPath: string }
  | { mode: 'delete'; targetPath: string; count: number }
  | null

export function ArtifactFolderSidebar({
  open,
  scope,
  facets,
  totalCount,
  onSelectScope,
  onMoveArtifactToFolder,
  onFoldersMutated,
  onClose,
}: ArtifactFolderSidebarProps) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set(['__review__']))
  const [dragTarget, setDragTarget] = useState<string | null>(null)
  const [dragDenied, setDragDenied] = useState(false)
  const [dialog, setDialog] = useState<FolderDialogState>(null)
  const [pathInput, setPathInput] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [dialogError, setDialogError] = useState<string | null>(null)

  const folderTree = useMemo(() => buildArtifactFolderTree(facets.folders ?? []), [facets.folders])

  const reviewProjects = useMemo(() => facets.review_projects ?? [], [facets.review_projects])
  const reviewTotal = useMemo(
    () => reviewProjects.reduce((acc, item) => acc + item.count, 0),
    [reviewProjects],
  )
  const unfiledCount = facets.unfiled_count ?? 0

  // 当选中深层目录时自动展开各级父目录
  useEffect(() => {
    if (scope.kind === 'folder' && scope.path) {
      const ancestors = getFolderAncestors(scope.path)
      if (ancestors.length > 0) {
        setExpanded((prev) => {
          const next = new Set(prev)
          for (const anc of ancestors) {
            next.add(anc)
          }
          return next
        })
      }
    } else if (scope.kind === 'review' && scope.project) {
      setExpanded((prev) => {
        if (prev.has('__review__')) return prev
        const next = new Set(prev)
        next.add('__review__')
        return next
      })
    }
  }, [scope])

  if (!open) {
    return null
  }

  const toggleExpand = (key: string) => {
    setExpanded((prev) => {
      const next = new Set(prev)
      if (next.has(key)) {
        next.delete(key)
      } else {
        next.add(key)
      }
      return next
    })
  }

  const openCreateDialog = (parentPath = '') => {
    const init = parentPath ? `${parentPath}/` : ''
    setPathInput(init)
    setDialogError(null)
    setDialog({ mode: 'create', initialPath: init })
  }

  const openRenameDialog = (oldPath: string) => {
    setPathInput(oldPath)
    setDialogError(null)
    setDialog({ mode: 'rename', oldPath, initialPath: oldPath })
  }

  const openDeleteDialog = (targetPath: string, count: number) => {
    setDialogError(null)
    setDialog({ mode: 'delete', targetPath, count })
  }

  const handleConfirmDialog = async () => {
    if (!dialog || submitting) return
    setDialogError(null)
    setSubmitting(true)
    try {
      if (dialog.mode === 'create') {
        const clean = normalizeFolderPath(pathInput)
        if (!clean) {
          setDialogError(t('artifactLibrary.folders.errPathRequired'))
          return
        }
        await createArtifactFolder(clean)
        emitToast(t('artifactLibrary.folders.toastCreated', { path: clean }), 'positive')
        setDialog(null)
        await onFoldersMutated({ kind: 'folder', path: clean })
      } else if (dialog.mode === 'rename') {
        const clean = normalizeFolderPath(pathInput)
        if (!clean) {
          setDialogError(t('artifactLibrary.folders.errPathRequired'))
          return
        }
        if (clean === dialog.oldPath) {
          setDialog(null)
          return
        }
        await renameArtifactFolder(dialog.oldPath, clean)
        emitToast(t('artifactLibrary.folders.toastRenamed', { path: clean }), 'positive')
        setDialog(null)
        const nextScope: ArtifactFolderScope | undefined =
          scope.kind === 'folder' &&
          (scope.path === dialog.oldPath || scope.path.startsWith(`${dialog.oldPath}/`))
            ? { kind: 'folder', path: `${clean}${scope.path.slice(dialog.oldPath.length)}` }
            : undefined
        await onFoldersMutated(nextScope)
      } else {
        await deleteArtifactFolder(dialog.targetPath)
        emitToast(
          t('artifactLibrary.folders.toastDeleted', { path: dialog.targetPath }),
          'positive',
        )
        setDialog(null)
        const nextScope: ArtifactFolderScope | undefined =
          scope.kind === 'folder' &&
          (scope.path === dialog.targetPath || scope.path.startsWith(`${dialog.targetPath}/`))
            ? { kind: 'unfiled' }
            : undefined
        await onFoldersMutated(nextScope)
      }
    } catch (err: unknown) {
      setDialogError(err instanceof Error ? err.message : t('artifactLibrary.folders.errOperation'))
    } finally {
      setSubmitting(false)
    }
  }

  const handleDragOver = (e: React.DragEvent, key: string, denied: boolean) => {
    if (!e.dataTransfer.types.includes(ARTIFACT_DRAG_MIME)) {
      return
    }
    e.preventDefault()
    e.dataTransfer.dropEffect = denied ? 'none' : 'move'
    setDragTarget(key)
    setDragDenied(denied)
  }

  const handleDragLeave = (key: string) => {
    if (dragTarget === key) {
      setDragTarget(null)
      setDragDenied(false)
    }
  }

  const handleDrop = (e: React.DragEvent, targetFolder: string, denied: boolean) => {
    e.preventDefault()
    setDragTarget(null)
    setDragDenied(false)
    const standaloneId = e.dataTransfer.getData(ARTIFACT_DRAG_MIME)
    if (!standaloneId) {
      return
    }
    if (denied) {
      emitToast(t('artifactLibrary.folders.toastDropReviewDenied'), 'info')
      return
    }
    void onMoveArtifactToFolder(standaloneId, targetFolder)
  }

  const renderFolderNode = (node: ArtifactFolderTreeNode, depth: number) => {
    const hasChildren = node.children.length > 0
    const isExpanded = expanded.has(node.path)
    const isActive = scope.kind === 'folder' && scope.path === node.path
    const isDragOver = dragTarget === node.path && !dragDenied

    return (
      <div key={node.path}>
        {/* biome-ignore lint/a11y/noStaticElementInteractions: HTML5 drag-drop folder target wraps semantic button controls */}
        <div
          onDragOver={(e) => handleDragOver(e, node.path, false)}
          onDragLeave={() => handleDragLeave(node.path)}
          onDrop={(e) => handleDrop(e, node.path, false)}
          className="group relative flex items-center rounded-md border transition-colors"
          style={{
            paddingLeft: `${0.35 + depth * 0.9}rem`,
            paddingRight: '0.25rem',
            borderColor: isDragOver ? 'var(--askify-accent)' : 'transparent',
            background: isActive || isDragOver ? 'var(--askify-accent-soft)' : 'transparent',
            color: isActive ? 'var(--askify-accent)' : 'var(--askify-text)',
          }}
        >
          <button
            type="button"
            onClick={() => toggleExpand(node.path)}
            aria-label={isExpanded ? t('common.collapse') : t('common.expand')}
            className={`inline-flex h-6 w-5 shrink-0 items-center justify-center rounded ${
              hasChildren ? 'opacity-70 hover:opacity-100' : 'pointer-events-none opacity-0'
            }`}
          >
            {isExpanded ? (
              <ChevronDown className="h-3.5 w-3.5" />
            ) : (
              <ChevronRight className="h-3.5 w-3.5" />
            )}
          </button>

          <button
            type="button"
            onClick={() => onSelectScope({ kind: 'folder', path: node.path })}
            title={node.path}
            className="flex min-w-0 flex-1 items-center gap-2 py-1.5 pr-1 text-left text-[0.93rem]"
            style={{ fontWeight: isActive ? 600 : 400 }}
          >
            {isExpanded && hasChildren ? (
              <FolderOpen className="h-4 w-4 shrink-0 opacity-85" />
            ) : (
              <Folder className="h-4 w-4 shrink-0 opacity-85" />
            )}
            <span className="truncate">{node.name}</span>
          </button>

          <span
            className="font-mono-tabular shrink-0 pr-1.5 text-[0.79rem] group-hover:hidden"
            style={{ color: isActive ? 'var(--askify-accent)' : 'var(--askify-muted)' }}
          >
            {node.count}
          </span>

          <div className="hidden shrink-0 items-center gap-0.5 group-hover:flex">
            <button
              type="button"
              onClick={() => openCreateDialog(node.path)}
              title={t('artifactLibrary.folders.newSubfolderTitle')}
              aria-label={t('artifactLibrary.folders.newSubfolderTitle')}
              className="inline-flex h-6 w-6 items-center justify-center rounded hover:opacity-100"
              style={{ color: 'var(--askify-muted)' }}
            >
              <FolderPlus className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={() => openRenameDialog(node.path)}
              title={t('artifactLibrary.folders.renameTitle')}
              aria-label={t('artifactLibrary.folders.renameTitle')}
              className="inline-flex h-6 w-6 items-center justify-center rounded hover:opacity-100"
              style={{ color: 'var(--askify-muted)' }}
            >
              <Pencil className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={() => openDeleteDialog(node.path, node.count)}
              title={t('artifactLibrary.folders.deleteTitle')}
              aria-label={t('artifactLibrary.folders.deleteTitle')}
              className="inline-flex h-6 w-6 items-center justify-center rounded hover:opacity-100"
              style={{ color: 'var(--askify-negative)' }}
            >
              <Trash2 className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        {hasChildren && isExpanded && (
          <div>{node.children.map((child) => renderFolderNode(child, depth + 1))}</div>
        )}
      </div>
    )
  }

  const reviewExpanded = expanded.has('__review__')
  const isReviewRootActive = scope.kind === 'review' && !scope.project
  const isUnfiledActive = scope.kind === 'unfiled'
  const isAllActive = scope.kind === 'all'

  return (
    <>
      <aside
        aria-label={t('artifactLibrary.folders.sidebarAria')}
        className="flex w-[17.5rem] shrink-0 flex-col border-r"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
        }}
      >
        <div
          className="flex h-[2.85rem] shrink-0 items-center justify-between border-b px-3"
          style={{ borderColor: 'var(--askify-rule)' }}
        >
          <span
            className="flex items-center gap-2 text-[0.93rem] font-semibold"
            style={{ color: 'var(--askify-text)' }}
          >
            <Folder className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('artifactLibrary.folders.sidebarTitle')}</span>
          </span>
          {onClose && (
            <button
              type="button"
              onClick={onClose}
              title={t('artifactLibrary.folders.collapseSidebarTitle')}
              aria-label={t('artifactLibrary.folders.collapseSidebarTitle')}
              className="inline-flex h-7 w-7 items-center justify-center rounded hover:opacity-80"
              style={{ color: 'var(--askify-muted)' }}
            >
              <X className="h-4 w-4" />
            </button>
          )}
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-2 py-2.5">
          {/* 系统视图区 */}
          <div
            className="px-2 pb-1.5 text-[0.79rem] font-semibold uppercase tracking-wide"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('artifactLibrary.folders.viewsHeading')}
          </div>

          <button
            type="button"
            onClick={() => onSelectScope({ kind: 'all' })}
            className="mb-0.5 flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[0.93rem] transition-colors"
            style={{
              background: isAllActive ? 'var(--askify-accent-soft)' : 'transparent',
              color: isAllActive ? 'var(--askify-accent)' : 'var(--askify-text)',
              fontWeight: isAllActive ? 600 : 400,
            }}
          >
            <Layers className="h-4 w-4 shrink-0 opacity-85" />
            <span className="min-w-0 flex-1 truncate">{t('artifactLibrary.folders.allItems')}</span>
            <span
              className="font-mono-tabular text-[0.79rem]"
              style={{ color: isAllActive ? 'var(--askify-accent)' : 'var(--askify-muted)' }}
            >
              {totalCount}
            </span>
          </button>

          {/* 系统固定：审阅自动归集（按项目自动分子目录） */}
          {/* biome-ignore lint/a11y/noStaticElementInteractions: HTML5 drag-drop guard wraps semantic button controls */}
          <div
            onDragOver={(e) => handleDragOver(e, '__review__', true)}
            onDragLeave={() => handleDragLeave('__review__')}
            onDrop={(e) => handleDrop(e, '__review__', true)}
            className="mb-0.5 flex items-center rounded-md border transition-colors"
            style={{
              paddingLeft: '0.25rem',
              paddingRight: '0.45rem',
              borderColor:
                dragTarget === '__review__' && dragDenied ? 'var(--askify-warning)' : 'transparent',
              background:
                dragTarget === '__review__' && dragDenied
                  ? 'var(--askify-warning-bg)'
                  : isReviewRootActive
                    ? 'var(--askify-accent-soft)'
                    : 'transparent',
              color: isReviewRootActive ? 'var(--askify-accent)' : 'var(--askify-text)',
            }}
          >
            <button
              type="button"
              onClick={() => toggleExpand('__review__')}
              aria-label={reviewExpanded ? t('common.collapse') : t('common.expand')}
              className={`inline-flex h-6 w-5 shrink-0 items-center justify-center rounded ${
                reviewProjects.length > 0
                  ? 'opacity-70 hover:opacity-100'
                  : 'pointer-events-none opacity-0'
              }`}
            >
              {reviewExpanded ? (
                <ChevronDown className="h-3.5 w-3.5" />
              ) : (
                <ChevronRight className="h-3.5 w-3.5" />
              )}
            </button>
            <button
              type="button"
              onClick={() => onSelectScope({ kind: 'review' })}
              className="flex min-w-0 flex-1 items-center gap-2 py-1.5 text-left text-[0.93rem]"
              style={{ fontWeight: isReviewRootActive ? 600 : 400 }}
            >
              <Inbox className="h-4 w-4 shrink-0 opacity-85" />
              <span className="truncate">{t('artifactLibrary.folders.reviewAuto')}</span>
            </button>
            <span
              className="mr-1.5 shrink-0 rounded border px-1.5 py-0 text-[0.72rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-muted)',
              }}
            >
              {t('artifactLibrary.folders.systemBadge')}
            </span>
            <span
              className="font-mono-tabular shrink-0 text-[0.79rem]"
              style={{ color: isReviewRootActive ? 'var(--askify-accent)' : 'var(--askify-muted)' }}
            >
              {reviewTotal}
            </span>
          </div>

          {reviewExpanded && reviewProjects.length > 0 && (
            <div className="mb-1.5 space-y-0.5 pl-6">
              {reviewProjects.map((proj) => {
                const projKey = proj.name
                const projLabel = proj.name || t('artifactLibrary.folders.defaultProject')
                const isProjActive = scope.kind === 'review' && scope.project === projKey
                return (
                  <button
                    key={projKey || '__default__'}
                    type="button"
                    onClick={() => onSelectScope({ kind: 'review', project: projKey })}
                    className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[0.88rem] transition-colors"
                    style={{
                      background: isProjActive ? 'var(--askify-accent-soft)' : 'transparent',
                      color: isProjActive ? 'var(--askify-accent)' : 'var(--askify-text)',
                      fontWeight: isProjActive ? 600 : 400,
                    }}
                  >
                    <Tag className="h-3.5 w-3.5 shrink-0 opacity-70" />
                    <span className="min-w-0 flex-1 truncate">{projLabel}</span>
                    <span
                      className="font-mono-tabular text-[0.79rem]"
                      style={{
                        color: isProjActive ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      }}
                    >
                      {proj.count}
                    </span>
                  </button>
                )
              })}
            </div>
          )}

          {/* 未归类 */}
          {/* biome-ignore lint/a11y/noStaticElementInteractions: HTML5 drag-drop target wraps semantic button control */}
          <div
            onDragOver={(e) => handleDragOver(e, '__unfiled__', false)}
            onDragLeave={() => handleDragLeave('__unfiled__')}
            onDrop={(e) => handleDrop(e, '', false)}
            className="mb-2.5 rounded-md border transition-colors"
            style={{
              borderColor:
                dragTarget === '__unfiled__' && !dragDenied
                  ? 'var(--askify-accent)'
                  : 'transparent',
              background:
                isUnfiledActive || (dragTarget === '__unfiled__' && !dragDenied)
                  ? 'var(--askify-accent-soft)'
                  : 'transparent',
            }}
          >
            <button
              type="button"
              onClick={() => onSelectScope({ kind: 'unfiled' })}
              className="flex w-full items-center gap-2 px-2 py-1.5 text-left text-[0.93rem]"
              style={{
                color: isUnfiledActive ? 'var(--askify-accent)' : 'var(--askify-text)',
                fontWeight: isUnfiledActive ? 600 : 400,
              }}
            >
              <Folder className="h-4 w-4 shrink-0 opacity-70" />
              <span className="min-w-0 flex-1 truncate">
                {t('artifactLibrary.folders.unfiled')}
              </span>
              <span
                className="font-mono-tabular text-[0.79rem]"
                style={{ color: isUnfiledActive ? 'var(--askify-accent)' : 'var(--askify-muted)' }}
              >
                {unfiledCount}
              </span>
            </button>
          </div>

          {/* 我的目录区 */}
          <div className="mb-1.5 flex items-center justify-between px-2 pt-1">
            <span
              className="text-[0.79rem] font-semibold uppercase tracking-wide"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.folders.myFoldersHeading')}
            </span>
            <button
              type="button"
              onClick={() => openCreateDialog('')}
              className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[0.82rem] font-semibold transition-colors hover:opacity-85"
              style={{ color: 'var(--askify-accent)' }}
            >
              <FolderPlus className="h-3.5 w-3.5" />
              <span>{t('artifactLibrary.folders.newBtn')}</span>
            </button>
          </div>

          {folderTree.length === 0 ? (
            <div
              className="rounded-md border border-dashed px-3 py-3.5 text-center text-[0.82rem] leading-relaxed"
              style={{
                borderColor: 'var(--askify-border)',
                color: 'var(--askify-muted)',
              }}
            >
              {t('artifactLibrary.folders.emptyMyFolders')}
            </div>
          ) : (
            <div className="space-y-0.5">{folderTree.map((node) => renderFolderNode(node, 0))}</div>
          )}
        </div>
      </aside>

      {/* 新建 / 重命名 / 删除目录统一弹窗 */}
      <ModalShell
        open={dialog !== null}
        onClose={() => {
          if (!submitting) {
            setDialog(null)
          }
        }}
        closeOnBackdrop={!submitting}
        closeOnEscape={!submitting}
        ariaLabel={
          dialog?.mode === 'delete'
            ? t('artifactLibrary.folders.deleteTitle')
            : dialog?.mode === 'rename'
              ? t('artifactLibrary.folders.renameTitle')
              : t('artifactLibrary.folders.createModalTitle')
        }
        backdropClassName="flex items-center justify-center p-4 backdrop-blur-[1px]"
        panelClassName="w-full max-w-[420px] overflow-hidden rounded-xl border shadow-2xl"
        panelStyle={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div
          className="flex items-center justify-between border-b px-4 py-3"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <span className="text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
            {dialog?.mode === 'delete'
              ? t('artifactLibrary.folders.deleteTitle')
              : dialog?.mode === 'rename'
                ? t('artifactLibrary.folders.renameTitle')
                : t('artifactLibrary.folders.createModalTitle')}
          </span>
          <button
            type="button"
            disabled={submitting}
            onClick={() => setDialog(null)}
            className="rounded p-1 hover:opacity-80"
            style={{ color: 'var(--askify-muted)' }}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="space-y-3 p-4 text-xs">
          {dialog?.mode === 'delete' ? (
            <div className="space-y-2">
              <p style={{ color: 'var(--askify-text)' }}>
                {t('artifactLibrary.folders.deleteConfirmDesc', {
                  path: dialog.targetPath,
                  count: dialog.count,
                })}
              </p>
              <div
                className="rounded-md px-3 py-2 text-[0.75rem]"
                style={{
                  background: 'var(--askify-accent-soft)',
                  color: 'var(--askify-text)',
                }}
              >
                {t('artifactLibrary.folders.deleteSafeHint')}
              </div>
            </div>
          ) : (
            <div className="space-y-1.5">
              <label
                htmlFor="askify-folder-path-input"
                className="block font-medium"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('artifactLibrary.folders.pathLabel')}
              </label>
              <input
                id="askify-folder-path-input"
                type="text"
                value={pathInput}
                onChange={(e) => setPathInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    void handleConfirmDialog()
                  }
                }}
                placeholder={t('artifactLibrary.folders.pathPlaceholder')}
                className="font-mono-tabular h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              />
              <p className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                {dialog?.mode === 'rename'
                  ? t('artifactLibrary.folders.renameZeroCopyHint')
                  : t('artifactLibrary.folders.createMultiLevelHint')}
              </p>
            </div>
          )}

          {dialogError && (
            <div
              className="rounded-md px-2.5 py-1.5 text-[0.75rem]"
              style={{
                background: 'var(--askify-negative-bg)',
                color: 'var(--askify-negative)',
              }}
            >
              {dialogError}
            </div>
          )}
        </div>

        <div
          className="flex items-center justify-end gap-2 border-t px-4 py-2.5"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <button
            type="button"
            disabled={submitting}
            onClick={() => setDialog(null)}
            className="h-7 rounded-md border px-3 text-xs"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            {t('common.cancel')}
          </button>
          <button
            type="button"
            disabled={submitting}
            onClick={() => void handleConfirmDialog()}
            className="h-7 rounded-md px-3 text-xs font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
            style={{
              background:
                dialog?.mode === 'delete' ? 'var(--askify-negative)' : 'var(--askify-accent)',
              color: dialog?.mode === 'delete' ? '#ffffff' : 'var(--askify-accent-fg)',
            }}
          >
            {submitting
              ? t('common.saving')
              : dialog?.mode === 'delete'
                ? t('artifactLibrary.folders.deleteConfirmBtn')
                : t('common.confirm')}
          </button>
        </div>
      </ModalShell>
    </>
  )
}
