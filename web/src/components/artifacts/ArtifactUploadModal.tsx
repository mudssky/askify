import { FolderUp, Upload, X } from 'lucide-react'
import { useCallback, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { createArtifact, uploadBlobFile } from '../../lib/api'
import { extractRelativeDir, joinFolderPath, normalizeFolderPath } from '../../lib/artifactFolders'
import { formatBytes } from '../../lib/artifacts'
import { emitToast } from '../../lib/clipboard'
import type { StandaloneArtifact } from '../../lib/types'
import { ModalShell } from '../ui'

export interface ArtifactUploadModalProps {
  open: boolean
  defaultFolder?: string
  availableFolders?: string[]
  onClose: () => void
  onCreated: (created: StandaloneArtifact) => Promise<void> | void
}

export function ArtifactUploadModal({
  open,
  defaultFolder = '',
  availableFolders = [],
  onClose,
  onCreated,
}: ArtifactUploadModalProps) {
  const { t } = useTranslation()
  const idPrefix = useId()
  const [uploadMode, setUploadMode] = useState<'file' | 'folder' | 'url' | 'inline'>('file')
  const [uploadFile, setUploadFile] = useState<File | null>(null)
  const [uploadFolderFiles, setUploadFolderFiles] = useState<File[]>([])
  const [preserveSubdirs, setPreserveSubdirs] = useState(true)
  const [batchProgress, setBatchProgress] = useState<{ done: number; total: number } | null>(null)
  const [uploadFolderPath, setUploadFolderPath] = useState(defaultFolder)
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
  const folderInputRef = useRef<HTMLInputElement | null>(null)

  const bindFolderInputRef = useCallback((el: HTMLInputElement | null) => {
    folderInputRef.current = el
    if (el) {
      el.setAttribute('webkitdirectory', '')
      el.setAttribute('directory', '')
    }
  }, [])

  const [prevOpen, setPrevOpen] = useState(open)
  if (prevOpen !== open) {
    setPrevOpen(open)
    if (open) {
      setUploadMode('file')
      setUploadFile(null)
      setUploadFolderFiles([])
      setPreserveSubdirs(true)
      setBatchProgress(null)
      setUploadFolderPath(normalizeFolderPath(defaultFolder))
      setUploadTitle('')
      setUploadDesc('')
      setUploadProject('')
      setUploadTags('')
      setUploadUrl('')
      setUploadInline('')
      setUploadPinned(false)
      setUploadError(null)
    }
  }

  const handleSubmitUpload = async () => {
    setUploadError(null)
    const parsedTags = uploadTags
      .split(/[,，]/)
      .map((s) => s.trim())
      .filter(Boolean)
    const baseFolder = normalizeFolderPath(uploadFolderPath)

    setUploading(true)
    try {
      if (uploadMode === 'folder') {
        if (uploadFolderFiles.length === 0) {
          setUploadError(t('artifactLibrary.folders.errSelectFolderFiles'))
          return
        }
        let lastCreated: StandaloneArtifact | null = null
        setBatchProgress({ done: 0, total: uploadFolderFiles.length })
        for (let idx = 0; idx < uploadFolderFiles.length; idx += 1) {
          const f = uploadFolderFiles[idx]
          const relDir = preserveSubdirs ? extractRelativeDir(f.webkitRelativePath) : ''
          const targetFolder = joinFolderPath(baseFolder, relDir)
          const blobMeta = await uploadBlobFile(f)
          lastCreated = await createArtifact({
            title: f.name,
            description: uploadDesc.trim() || undefined,
            ref_type: 'blob',
            ref: blobMeta.id,
            filename: blobMeta.filename || f.name,
            mime: blobMeta.content_type || f.type || undefined,
            size: blobMeta.size || f.size,
            project: uploadProject.trim() || undefined,
            folder_path: targetFolder || undefined,
            tags: parsedTags.length > 0 ? parsedTags : undefined,
            pinned: uploadPinned,
            source: 'web',
          })
          setBatchProgress({ done: idx + 1, total: uploadFolderFiles.length })
        }
        emitToast(
          t('artifactLibrary.folders.toastBatchUploaded', { count: uploadFolderFiles.length }),
          'positive',
        )
        onClose()
        if (lastCreated) {
          await onCreated(lastCreated)
        }
        return
      }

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
          folder_path: baseFolder || undefined,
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
          folder_path: baseFolder || undefined,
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
          folder_path: baseFolder || undefined,
          tags: parsedTags.length > 0 ? parsedTags : undefined,
          pinned: uploadPinned,
          source: 'web',
        })
      }

      emitToast(t('artifactLibrary.toastPushed', { title: created.title }), 'positive')
      onClose()
      await onCreated(created)
    } catch (err: unknown) {
      setUploadError(err instanceof Error ? err.message : t('artifactLibrary.errPushFailed'))
    } finally {
      setUploading(false)
      setBatchProgress(null)
    }
  }

  return (
    <ModalShell
      open={open}
      onClose={() => {
        if (!uploading) {
          onClose()
        }
      }}
      closeOnBackdrop={!uploading}
      closeOnEscape={!uploading}
      ariaLabel={t('artifactLibrary.uploadDialogAria')}
      backdropClassName="flex items-center justify-center p-4 backdrop-blur-[1px]"
      panelClassName="w-full max-w-[520px] overflow-hidden rounded-xl border shadow-2xl"
      panelStyle={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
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
          onClick={onClose}
          className="rounded p-1 hover:opacity-80"
          style={{ color: 'var(--askify-muted)' }}
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      <div className="space-y-3 p-4 text-xs">
        {/* 目标虚拟目录（默认继承当前浏览目录） */}
        <div className="space-y-1">
          <label
            htmlFor={`${idPrefix}-folder`}
            className="block font-medium"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('artifactLibrary.folders.targetFolderLabel')}
          </label>
          <input
            id={`${idPrefix}-folder`}
            list={`${idPrefix}-folder-list`}
            type="text"
            value={uploadFolderPath}
            onChange={(e) => setUploadFolderPath(e.target.value)}
            placeholder={t('artifactLibrary.folders.targetFolderPlaceholder')}
            className="font-mono-tabular h-8 w-full rounded-md border px-2.5 outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
          <datalist id={`${idPrefix}-folder-list`}>
            {availableFolders.map((fp) => (
              <option key={fp} value={fp} />
            ))}
          </datalist>
        </div>

        {/* 来源形态切换 */}
        <div
          className="grid grid-cols-4 rounded-lg p-0.5"
          style={{ background: 'var(--askify-raised)' }}
        >
          {(
            [
              ['file', 'artifactLibrary.modeFile'],
              ['folder', 'artifactLibrary.folders.modeFolder'],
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

        {uploadMode === 'folder' && (
          <div className="space-y-2">
            <input
              ref={bindFolderInputRef}
              type="file"
              multiple
              className="hidden"
              onChange={(e) => {
                const picked = Array.from(e.target.files ?? [])
                setUploadFolderFiles(picked)
              }}
            />
            <button
              type="button"
              onClick={() => folderInputRef.current?.click()}
              className="flex w-full flex-col items-center justify-center gap-1.5 rounded-xl border border-dashed px-4 py-5 text-center transition-colors hover:opacity-90"
              style={{
                borderColor:
                  uploadFolderFiles.length > 0 ? 'var(--askify-accent)' : 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            >
              <FolderUp className="h-5 w-5" style={{ color: 'var(--askify-accent)' }} />
              <span className="font-medium">
                {uploadFolderFiles.length > 0
                  ? t('artifactLibrary.folders.selectedFolderSummary', {
                      count: uploadFolderFiles.length,
                      size: formatBytes(
                        uploadFolderFiles.reduce((acc, file) => acc + file.size, 0),
                      ),
                    })
                  : t('artifactLibrary.folders.selectFolderPrompt')}
              </span>
              <span className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                {t('artifactLibrary.folders.selectFolderHint')}
              </span>
            </button>
            <label className="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                checked={preserveSubdirs}
                onChange={(e) => setPreserveSubdirs(e.target.checked)}
              />
              <span style={{ color: 'var(--askify-text)' }}>
                {t('artifactLibrary.folders.preserveSubdirsLabel')}
              </span>
            </label>
            {batchProgress && (
              <div
                className="font-mono-tabular text-[0.75rem]"
                style={{ color: 'var(--askify-accent)' }}
              >
                {t('artifactLibrary.folders.batchProgress', {
                  done: batchProgress.done,
                  total: batchProgress.total,
                })}
              </div>
            )}
          </div>
        )}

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
            <label
              htmlFor={`${idPrefix}-url`}
              className="block font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.fieldPreviewUrl')}
            </label>
            <input
              id={`${idPrefix}-url`}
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
            <label
              htmlFor={`${idPrefix}-inline`}
              className="block font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.fieldMarkdownBody')}
            </label>
            <textarea
              id={`${idPrefix}-inline`}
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
            <label
              htmlFor={`${idPrefix}-title`}
              className="block font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.fieldTitle')}
            </label>
            <input
              id={`${idPrefix}-title`}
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
            <label
              htmlFor={`${idPrefix}-project`}
              className="block font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.fieldProjectOptional')}
            </label>
            <input
              id={`${idPrefix}-project`}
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
            <label
              htmlFor={`${idPrefix}-tags`}
              className="block font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.fieldTagsOptional')}
            </label>
            <input
              id={`${idPrefix}-tags`}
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
            <label
              htmlFor={`${idPrefix}-desc`}
              className="block font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('artifactLibrary.fieldDescOptional')}
            </label>
            <input
              id={`${idPrefix}-desc`}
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
          <span style={{ color: 'var(--askify-text)' }}>{t('artifactLibrary.pinImmediately')}</span>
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
            onClick={onClose}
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
    </ModalShell>
  )
}
