import { FileText, FolderGit2, Maximize2, Minimize2, RefreshCw, Share2, Tag, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { BuiltinTaskDetail, WorkspaceDocResponse } from '../../lib/types'
import {
  formatBytesCompact,
  formatTaskTimestamp,
  type WorkspacePartition,
} from '../../lib/workspace'
import { BuiltinTaskDrawerControls } from '../BuiltinWorkspaceModals'
import { MarkdownView } from '../MarkdownView'
import { TaskLinksSection } from '../TaskLinksSection'
import { DrawerShell, useAnimatedValue } from '../ui'
import {
  type DrawerContext,
  getTaskStatusLabel,
  shortDocLabel,
  statusBadgeColors,
  TaskCopyPathButton,
  TaskExternalLinkButton,
  TaskSourceBadge,
} from './workspaceBadges'

export interface WorkspaceDetailDrawerProps {
  drawerCtx: DrawerContext | null
  copyPath?: string
  drawerFullscreen: boolean
  onToggleFullscreen: () => void
  onClose: () => void
  effectivePartition: WorkspacePartition
  activeDoc: WorkspaceDocResponse | null
  docLoading: boolean
  docError: string | null
  refreshingDrawerTask: boolean
  onRefreshDrawerTask: () => void
  onSwitchDoc: (docPath: string) => void
  onShareTask: (target: { id: string; title: string }) => void
  onBuiltinTaskUpdated: (detail: BuiltinTaskDetail) => void
  onBuiltinTaskDeleted: () => void
  onBuiltinDocSaved: (docName: string, content: string) => void
  onBuiltinDocDeleted: (docName: string) => void
  onJumpToItem?: (itemId: string) => void
  onJumpToArtifact?: (artifactId: string) => void
}

export function WorkspaceDetailDrawer({
  drawerCtx: rawDrawerCtx,
  copyPath,
  drawerFullscreen,
  onToggleFullscreen,
  onClose,
  effectivePartition,
  activeDoc,
  docLoading,
  docError,
  refreshingDrawerTask,
  onRefreshDrawerTask,
  onSwitchDoc,
  onShareTask,
  onBuiltinTaskUpdated,
  onBuiltinTaskDeleted,
  onBuiltinDocSaved,
  onBuiltinDocDeleted,
  onJumpToItem,
  onJumpToArtifact,
}: WorkspaceDetailDrawerProps) {
  const { t } = useTranslation()
  const { value: drawerCtx } = useAnimatedValue(rawDrawerCtx)

  if (!drawerCtx) {
    return null
  }

  return (
    <DrawerShell
      open={Boolean(rawDrawerCtx)}
      onClose={onClose}
      side="right"
      zIndexClass="z-40"
      ariaLabel={t('workspaceView.drawer.ariaLabel')}
      closeOnBackdrop={!drawerFullscreen}
      closeOnEscape={false}
      backdropStyle={
        drawerFullscreen
          ? { background: 'transparent' }
          : { background: 'rgba(10, 12, 16, 0.35)', backdropFilter: 'blur(1px)' }
      }
      panelClassName={`min-h-0 ${
        drawerFullscreen ? 'w-screen border-0 shadow-none' : 'border-l shadow-2xl'
      }`}
      panelStyle={{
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
            {drawerCtx.task && <TaskSourceBadge node={drawerCtx.task} />}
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
                {getTaskStatusLabel(drawerCtx.task.status)}
              </span>
            )}
            {drawerCtx.task?.external_id && (
              <span className="font-mono-tabular text-xs" style={{ color: 'var(--askify-muted)' }}>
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
                {drawerCtx.task.archive_month
                  ? t('workspaceView.drawer.archivedBadge', {
                      month: drawerCtx.task.archive_month,
                    })
                  : t('workspaceView.drawer.archivedBadgePlain')}
              </span>
            )}
            <h2 className="truncate text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
              {drawerCtx.task
                ? drawerCtx.task.title
                : (drawerCtx.title ??
                  activeDoc?.title ??
                  (drawerCtx.kind === 'roadmap'
                    ? t('workspaceView.drawer.roadmapDocPreview')
                    : t('workspaceView.drawer.specDocPreview')))}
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
            {drawerCtx.task?.author && (
              <span>{t('workspaceView.drawer.author', { author: drawerCtx.task.author })}</span>
            )}
            {drawerCtx.task?.assignee && (
              <span>
                {t('workspaceView.drawer.assignee', { assignee: drawerCtx.task.assignee })}
              </span>
            )}
            {drawerCtx.task?.milestone && (
              <span>
                {t('workspaceView.drawer.milestone', { milestone: drawerCtx.task.milestone })}
              </span>
            )}
            {drawerCtx.task?.created_at && (
              <span>
                {t('workspaceView.drawer.created', {
                  time: formatTaskTimestamp(drawerCtx.task.created_at),
                })}
              </span>
            )}
            {drawerCtx.task?.updated_at && (
              <span>
                {t('workspaceView.drawer.updated', {
                  time: formatTaskTimestamp(drawerCtx.task.updated_at),
                })}
              </span>
            )}
            {drawerCtx.task?.completed_at && (
              <span>
                {t('workspaceView.drawer.completed', {
                  time: formatTaskTimestamp(drawerCtx.task.completed_at),
                })}
              </span>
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
              onClick={onRefreshDrawerTask}
              title={
                drawerCtx.task.external_id
                  ? t('workspaceView.drawer.refreshExternalTitle', {
                      id: drawerCtx.task.external_id,
                    })
                  : t('workspaceView.drawer.refreshLocalTitle')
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
              <RefreshCw className={`h-3.5 w-3.5 ${refreshingDrawerTask ? 'animate-spin' : ''}`} />
              <span className="hidden sm:inline">
                {refreshingDrawerTask
                  ? t('workspaceView.drawer.refreshing')
                  : drawerCtx.task.external_id
                    ? t('workspaceView.drawer.refreshThisIssue')
                    : t('common.refresh')}
              </span>
            </button>
          )}
          <TaskCopyPathButton path={copyPath} compact={false} />
          <TaskExternalLinkButton url={drawerCtx.task?.external_url} compact={false} />
          {drawerCtx.kind === 'task' &&
            drawerCtx.task &&
            !['github', 'gitlab', 'gitea'].includes(
              (drawerCtx.task.source_kind ?? '').toLowerCase(),
            ) && (
              <button
                type="button"
                onClick={() => {
                  if (drawerCtx.task) {
                    onShareTask({
                      id: drawerCtx.task.id,
                      title: drawerCtx.task.title,
                    })
                  }
                }}
                title={t('share.shareTaskBtn')}
                className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-opacity hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-accent)',
                  background: 'var(--askify-accent-soft)',
                  color: 'var(--askify-accent)',
                }}
              >
                <Share2 className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">{t('share.shareTaskBtn')}</span>
              </button>
            )}
          <button
            type="button"
            onClick={onToggleFullscreen}
            title={
              drawerFullscreen
                ? t('workspaceView.drawer.exitFullscreenTitle')
                : t('workspaceView.drawer.enterFullscreenTitle')
            }
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-colors"
            style={{
              borderColor: drawerFullscreen ? 'var(--askify-accent)' : 'var(--askify-control)',
              background: drawerFullscreen ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
              color: drawerFullscreen ? 'var(--askify-accent)' : 'var(--askify-muted)',
              fontWeight: drawerFullscreen ? 600 : 400,
            }}
          >
            {drawerFullscreen ? (
              <Minimize2 className="h-3.5 w-3.5" />
            ) : (
              <Maximize2 className="h-3.5 w-3.5" />
            )}
            <span className="hidden sm:inline">
              {drawerFullscreen
                ? t('workspaceView.drawer.exitFullscreen')
                : t('workspaceView.drawer.fullscreen')}
            </span>
          </button>
          <button
            type="button"
            onClick={onClose}
            title={t('workspaceView.drawer.closeTitle')}
            aria-label={t('workspaceView.drawer.closeAria')}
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
            onTaskUpdated={onBuiltinTaskUpdated}
            onTaskDeleted={onBuiltinTaskDeleted}
            onDocSaved={onBuiltinDocSaved}
            onDocDeleted={onBuiltinDocDeleted}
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
                onClick={() => onSwitchDoc(docPath)}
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
              {t('workspaceView.drawer.descOnlyHeading')}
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
            {t('workspaceView.drawer.loadingDoc')}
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
            flavor={drawerCtx.task?.source_kind?.toLowerCase() === 'gitlab' ? 'gitlab' : 'default'}
          />
        ) : (
          <div className="py-12 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
            {t('workspaceView.drawer.noPreviewableDoc')}
          </div>
        )}

        {drawerCtx.kind === 'task' && drawerCtx.task && (
          <TaskLinksSection
            task={drawerCtx.task}
            workspaceId={drawerCtx.workspaceId}
            onJumpToItem={onJumpToItem}
            onJumpToArtifact={onJumpToArtifact}
          />
        )}
      </div>
    </DrawerShell>
  )
}
