import {
  Check,
  CheckCircle2,
  Clock,
  Columns2,
  FileText,
  MessageCircle,
  MessageSquareText,
  Paperclip,
  Pause,
  Pencil,
  PictureInPicture2,
  Share2,
  ShieldAlert,
  Sparkles,
  X,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getIntlLocale } from '../i18n'
import {
  filterAnnotationsForAsset,
  replaceAssetAnnotations,
  resolveMediaAssetAnnotationRef,
  synthesizeAnnotatedImageFile,
} from '../lib/annotations'
import {
  openDesktopItemPopup,
  pauseItemTimeout,
  resolveMediaAssetUrl,
  saveItemDraft,
  updateItemTaskRef,
  uploadBlobFile,
} from '../lib/api'
import {
  type AskAnswersMap,
  buildAskDraftPayload,
  buildAskFeedbackPayload,
  buildBeforeAfterCandidates,
  buildNotePlaceholder,
  buildOptionCompareCandidates,
  countAnsweredQuestions,
  countComparableOptionPreviews,
  formatQuestionPillLabel,
  formatTimeoutClock,
  getEffectiveOptionPreviews,
  initAskSessionState,
  isQuestionAnswered,
  itemStatusMeta,
  mediaKindBadgeLabel,
  stepOptionFocusIndex,
  uploadedBlobToMediaAsset,
} from '../lib/ask'
import { createAskSubmitGuard } from '../lib/askSubmitGuard'
import { emitToast } from '../lib/clipboard'
import { buildAskOptionFullscreenSlides, type FullscreenSwitchSlide } from '../lib/fullscreenHud'
import type { ImageViewerItem } from '../lib/imageViewer'
import { isAskItemVotable } from '../lib/share'
import type {
  AskOption,
  AskQuestion,
  CanvasWellTone,
  Feedback,
  ImageAnnotation,
  Item,
  MediaAsset,
  SubmitShortcut,
  TaskRef,
} from '../lib/types'
import { matchSubmitShortcut, resolveNumericShortcutIndex } from '../lib/workbench'
import { AskShareSummaryPanel } from './AskShareBar'
import { ImageAnnotatorModal } from './ImageAnnotatorModal'
import { ImageLightboxModal } from './ImageLightboxModal'
import { MarkdownView } from './MarkdownView'
import { MediaAssetRenderer } from './MediaAssetRenderer'
import { SessionContextPanel } from './SessionContextPanel'
import { TaskRefBadge } from './TaskRefBadge'

const LazyCompareStage = lazy(async () => {
  const mod = await import('./CompareStage')
  return { default: mod.CompareStage }
})

interface AskCardProps {
  item: Item
  submitting: boolean
  submitShortcut: SubmitShortcut
  isDesktopShell?: boolean
  canvasTone?: CanvasWellTone
  initialQuestionId?: string | null
  onCanvasToneChange?: (tone: CanvasWellTone) => void
  onSubmit: (feedback: Feedback) => Promise<void>
  onComposingChange?: (composing: boolean) => void
  onJumpToTask?: (ref: TaskRef) => void
  onItemUpdated?: (item: Item) => void
}

export function AskCard({
  item,
  submitting,
  submitShortcut,
  isDesktopShell = false,
  canvasTone = 'auto',
  initialQuestionId = null,
  onCanvasToneChange,
  onSubmit,
  onComposingChange,
  onJumpToTask,
  onItemUpdated,
}: AskCardProps) {
  const { t } = useTranslation()
  const isTerminal = item.status !== 'pending'
  const itemRef = useRef(item)
  itemRef.current = item
  const [initState] = useState(() => initAskSessionState(item))

  const questions = useMemo(() => initAskSessionState(item).questions, [item])
  const [qIndex, setQIndex] = useState(initState.currentIndex)
  const [answers, setAnswers] = useState<AskAnswersMap>(initState.answers)
  const [submitGuard] = useState(createAskSubmitGuard)
  useEffect(() => () => submitGuard.reset(), [submitGuard])

  const [focusedOptIndex, setFocusedOptIndex] = useState(0)
  const [compareOpen, setCompareOpen] = useState(false)
  const [shareModalOpen, setShareModalOpen] = useState(false)
  const [localTone, setLocalTone] = useState<CanvasWellTone>(canvasTone)
  const [timeoutPaused, setTimeoutPaused] = useState(Boolean(item.ask?.timeout_paused))
  const [nowMs, setNowMs] = useState(() => Date.now())
  const [uploadingFiles, setUploadingFiles] = useState(false)
  const [uploadError, setUploadError] = useState<string | null>(null)
  const [dragOverNote, setDragOverNote] = useState(false)
  const [previewImage, setPreviewImage] = useState<{
    images: ImageViewerItem[]
    initialIndex: number
  } | null>(null)
  const [rightPaneTab, setRightPaneTab] = useState<'media' | 'session'>('media')
  const [attachSynthesized, setAttachSynthesized] = useState(true)
  const [synthesizingAnnotations, setSynthesizingAnnotations] = useState(false)
  const [annotatorTarget, setAnnotatorTarget] = useState<{
    url: string
    label: string
    assetRef: string
    readOnly: boolean
  } | null>(null)

  const noteInputRef = useRef<HTMLTextAreaElement | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const pauseSentRef = useRef<string | null>(null)
  const lastSavedDraftAtRef = useRef<string | null>(null)
  const annotatedAssetUrlMapRef = useRef<Map<string, { url: string; label: string }>>(new Map())

  const effectiveTone = onCanvasToneChange ? canvasTone : localTone
  const handleToneChange = onCanvasToneChange ?? setLocalTone

  // 切换条目或收到终态回执 / 外部弹窗草稿同步时刷新作答状态（跳过本组件刚保存的草稿回声，避免页面闪烁重置）
  const draftUpdatedAt = item.draft?.updated_at
  useEffect(() => {
    void item.id
    void item.status
    const curItem = itemRef.current
    if (
      draftUpdatedAt &&
      lastSavedDraftAtRef.current &&
      draftUpdatedAt === lastSavedDraftAtRef.current
    ) {
      return
    }
    submitGuard.reset()
    const next = initAskSessionState(curItem)
    setAnswers(next.answers)
    const targetQIdx = initialQuestionId
      ? next.questions.findIndex((q) => q.id === initialQuestionId)
      : -1
    setQIndex(targetQIdx >= 0 ? targetQIdx : next.currentIndex)
    setFocusedOptIndex(0)
    setCompareOpen(false)
    setPreviewImage(null)
    setAnnotatorTarget(null)
    setRightPaneTab('media')
    setTimeoutPaused(Boolean(curItem.ask?.timeout_paused))
    pauseSentRef.current = null
  }, [item.id, item.status, draftUpdatedAt, initialQuestionId, submitGuard])

  // 服务端通过 SSE 更新 timeout_paused 时同步前端状态
  useEffect(() => {
    if (item.ask?.timeout_paused) {
      setTimeoutPaused(true)
    }
  }, [item.ask?.timeout_paused])

  // 计算服务端异步超时倒计时
  const autoDecideAtMs = useMemo(() => {
    if (isTerminal || item.require_human || timeoutPaused || !item.ask?.auto_decide_at) {
      return null
    }
    const parsed = Date.parse(item.ask.auto_decide_at)
    return Number.isFinite(parsed) ? parsed : null
  }, [isTerminal, item.ask?.auto_decide_at, item.require_human, timeoutPaused])

  useEffect(() => {
    if (!autoDecideAtMs) {
      return
    }
    setNowMs(Date.now())
    const timer = window.setInterval(() => {
      setNowMs(Date.now())
    }, 500)
    return () => window.clearInterval(timer)
  }, [autoDecideAtMs])

  const pauseTimeoutOnInteract = useCallback(() => {
    if (isTerminal || item.require_human || timeoutPaused || !item.ask?.auto_decide_at) {
      return
    }
    setTimeoutPaused(true)
    if (pauseSentRef.current !== item.id) {
      pauseSentRef.current = item.id
      void pauseItemTimeout(item.id).catch(() => undefined)
    }
  }, [isTerminal, item.ask?.auto_decide_at, item.id, item.require_human, timeoutPaused])

  const activeQ = questions[Math.max(0, Math.min(questions.length - 1, qIndex))] ?? questions[0]
  const options = activeQ?.options ?? []
  const multiSelect = Boolean(activeQ?.multi_select)
  const allowFreeText = activeQ?.allow_free_text ?? true
  const activeAns = activeQ
    ? (answers[activeQ.id] ?? { selected: [], note: '', attachments: [] })
    : { selected: [], note: '', attachments: [] }

  // 是否有正在编辑的文本或附件（告知上层不要抢占焦点切换条目）
  useEffect(() => {
    const anyEditing = Object.values(answers).some(
      (a) => a.note.trim().length > 0 || (a.attachments?.length ?? 0) > 0,
    )
    onComposingChange?.(anyEditing)
  }, [answers, onComposingChange])

  const handleAttachFiles = useCallback(
    async (fileList: FileList | File[]) => {
      if (isTerminal || !activeQ) {
        return
      }
      const files = Array.from(fileList).filter((f) => f && f.size > 0)
      if (files.length === 0) {
        return
      }
      pauseTimeoutOnInteract()
      setUploadingFiles(true)
      setUploadError(null)
      try {
        const uploaded: MediaAsset[] = []
        for (const f of files) {
          const fallbackName =
            f.name ||
            `pasted-${Date.now()}.${(f.type.split('/')[1] || 'png').replace(/[^a-z0-9]/gi, '')}`
          const normalizedFile = f.name ? f : new File([f], fallbackName, { type: f.type })
          const meta = await uploadBlobFile(normalizedFile)
          uploaded.push(uploadedBlobToMediaAsset(meta, fallbackName))
        }
        const targetQID = activeQ.id
        setAnswers((prev) => {
          const cur = prev[targetQID] ?? { selected: [], note: '', attachments: [] }
          return {
            ...prev,
            [targetQID]: {
              ...cur,
              attachments: [...(cur.attachments ?? []), ...uploaded],
            },
          }
        })
      } catch (err: unknown) {
        setUploadError(err instanceof Error ? err.message : t('askCard.uploadFailed'))
      } finally {
        setUploadingFiles(false)
      }
    },
    [activeQ, isTerminal, pauseTimeoutOnInteract, t],
  )

  const handleRemoveAttachment = useCallback(
    (index: number) => {
      if (isTerminal || !activeQ) {
        return
      }
      pauseTimeoutOnInteract()
      const targetQID = activeQ.id
      setAnswers((prev) => {
        const cur = prev[targetQID] ?? { selected: [], note: '', attachments: [] }
        return {
          ...prev,
          [targetQID]: {
            ...cur,
            attachments: (cur.attachments ?? []).filter((_, idx) => idx !== index),
          },
        }
      })
    },
    [activeQ, isTerminal, pauseTimeoutOnInteract],
  )

  const handleReopenInPopup = useCallback(async () => {
    if (!isDesktopShell || isTerminal) {
      return
    }
    pauseTimeoutOnInteract()
    const saved = await saveItemDraft(
      item.id,
      buildAskDraftPayload(questions, answers, qIndex),
    ).catch(() => null)
    if (saved?.draft?.updated_at) {
      lastSavedDraftAtRef.current = saved.draft.updated_at
    }
    const ok = await openDesktopItemPopup(item)
    if (!ok) {
      emitToast(t('askCard.popupUpdateHint'), 'info')
    }
  }, [answers, isDesktopShell, isTerminal, item, pauseTimeoutOnInteract, qIndex, questions, t])

  const answeredCount = useMemo(
    () => countAnsweredQuestions(questions, answers),
    [questions, answers],
  )
  const canSubmit = !isTerminal && !submitting && answeredCount > 0

  // Note 输入框随文本内容自动撑高（84px ~ 320px），避免超过 3 行就出现局促滚动条
  useEffect(() => {
    void activeAns.note
    void activeQ?.id
    const el = noteInputRef.current
    if (!el) {
      return
    }
    el.style.height = 'auto'
    const nextHeight = Math.min(Math.max(el.scrollHeight, 84), 320)
    el.style.height = `${nextHeight}px`
  }, [activeAns.note, activeQ?.id])

  const resolveAskAssetUrl = useCallback(
    (assetRef: string): { url: string; label: string } | null => {
      const key = assetRef.trim().toLowerCase()
      if (!key) {
        return null
      }
      const cached = annotatedAssetUrlMapRef.current.get(key)
      if (cached) {
        return cached
      }
      const pool: MediaAsset[] = []
      if (item.ask?.attachments) {
        pool.push(...item.ask.attachments)
      }
      if (item.ask?.compare?.before) {
        pool.push(item.ask.compare.before)
      }
      if (item.ask?.compare?.after) {
        pool.push(item.ask.compare.after)
      }
      for (const q of questions as AskQuestion[]) {
        if (q.attachments) {
          pool.push(...q.attachments)
        }
        if (q.compare?.before) {
          pool.push(q.compare.before)
        }
        if (q.compare?.after) {
          pool.push(q.compare.after)
        }
        for (const opt of q.options ?? []) {
          pool.push(...getEffectiveOptionPreviews(opt))
        }
      }
      for (const asset of pool) {
        if ((asset.kind ?? '').toLowerCase() !== 'image') {
          continue
        }
        const url = resolveMediaAssetUrl(item.id, asset)
        if (!url) {
          continue
        }
        if (resolveMediaAssetAnnotationRef(asset, url).toLowerCase() === key) {
          return { url, label: asset.label || asset.ref || 'image.png' }
        }
      }
      return null
    },
    [item.ask?.attachments, item.ask?.compare, item.id, questions],
  )

  const openAnnotator = useCallback(
    (url: string, label: string, assetRef: string) => {
      if (!url) {
        return
      }
      if (!isTerminal) {
        pauseTimeoutOnInteract()
      }
      annotatedAssetUrlMapRef.current.set(assetRef.trim().toLowerCase(), { url, label })
      setAnnotatorTarget({ url, label, assetRef, readOnly: isTerminal })
    },
    [isTerminal, pauseTimeoutOnInteract],
  )

  const handleSaveAssetAnnotations = useCallback(
    (assetRef: string, boxes: ImageAnnotation[], nextAttachSynthesized: boolean) => {
      if (isTerminal || !activeQ) {
        return
      }
      setAttachSynthesized(nextAttachSynthesized)
      setAnswers((prev) => {
        const cur = prev[activeQ.id] ?? { selected: [], note: '', attachments: [] }
        const merged = replaceAssetAnnotations(cur.annotations ?? [], assetRef, boxes)
        return {
          ...prev,
          [activeQ.id]: {
            ...cur,
            annotations: merged,
          },
        }
      })
      emitToast(t('imageAnnotator.savedToast', { count: boxes.length }))
    },
    [activeQ, isTerminal, t],
  )

  const enrichAnswersWithSynthesizedImages = useCallback(
    async (targetAnswers: AskAnswersMap): Promise<AskAnswersMap> => {
      if (!attachSynthesized) {
        return targetAnswers
      }
      const hasAny = questions.some((q) => (targetAnswers[q.id]?.annotations?.length ?? 0) > 0)
      if (!hasAny) {
        return targetAnswers
      }
      setSynthesizingAnnotations(true)
      emitToast(t('imageAnnotator.synthesizingToast'))
      try {
        const nextAnswers: AskAnswersMap = { ...targetAnswers }
        for (const q of questions) {
          const cur = nextAnswers[q.id]
          const anns = cur?.annotations ?? []
          if (anns.length === 0) {
            continue
          }
          const byAsset = new Map<string, ImageAnnotation[]>()
          for (const box of anns) {
            const k = box.asset_ref.trim().toLowerCase()
            const list = byAsset.get(k) ?? []
            list.push(box)
            byAsset.set(k, list)
          }
          const synthesizedAssets: MediaAsset[] = []
          for (const [, boxes] of byAsset) {
            const ref = boxes[0]?.asset_ref ?? ''
            const resolved = resolveAskAssetUrl(ref)
            if (!resolved) {
              continue
            }
            try {
              const file = await synthesizeAnnotatedImageFile(
                resolved.url,
                boxes,
                boxes[0]?.asset_name || resolved.label,
              )
              if (!file) {
                continue
              }
              const meta = await uploadBlobFile(file)
              synthesizedAssets.push(uploadedBlobToMediaAsset(meta, file.name))
            } catch {
              // Keep structured JSON coordinates even if PNG synthesis/upload fails
            }
          }
          if (synthesizedAssets.length > 0 && cur) {
            nextAnswers[q.id] = {
              ...cur,
              attachments: [...(cur.attachments ?? []), ...synthesizedAssets],
            }
          }
        }
        return nextAnswers
      } finally {
        setSynthesizingAnnotations(false)
      }
    },
    [attachSynthesized, questions, resolveAskAssetUrl, t],
  )

  const handleSubmit = useCallback(
    async (overrideAnswers?: AskAnswersMap) => {
      if (isTerminal || submitting || synthesizingAnnotations) {
        return
      }
      const targetAnswers = overrideAnswers ?? answers
      pauseTimeoutOnInteract()
      const allowed = await submitGuard.allow(questions, targetAnswers, (index) => {
        setQIndex(index)
        setFocusedOptIndex(0)
      })
      if (!allowed) {
        return
      }
      const enriched = await enrichAnswersWithSynthesizedImages(targetAnswers)
      await onSubmit(buildAskFeedbackPayload(questions, enriched, 'answered'))
    },
    [
      answers,
      enrichAnswersWithSynthesizedImages,
      isTerminal,
      onSubmit,
      pauseTimeoutOnInteract,
      questions,
      submitGuard,
      submitting,
      synthesizingAnnotations,
    ],
  )

  const handleDiscuss = useCallback(async () => {
    if (isTerminal || submitting || synthesizingAnnotations) {
      return
    }
    pauseTimeoutOnInteract()
    const currentNote = activeAns.note.trim()
    const enriched = await enrichAnswersWithSynthesizedImages(answers)
    await onSubmit(
      buildAskFeedbackPayload(
        questions,
        enriched,
        'discuss',
        currentNote ? undefined : t('askCard.defaultDiscussNote'),
      ),
    )
  }, [
    activeAns.note,
    answers,
    enrichAnswersWithSynthesizedImages,
    isTerminal,
    onSubmit,
    pauseTimeoutOnInteract,
    questions,
    submitting,
    synthesizingAnnotations,
    t,
  ])

  const handleDismiss = useCallback(async () => {
    if (isTerminal || submitting) {
      return
    }
    pauseTimeoutOnInteract()
    await onSubmit(
      buildAskFeedbackPayload(
        questions,
        answers,
        'dismissed',
        activeAns.note.trim() ? undefined : t('askCard.defaultDismissNote'),
      ),
    )
  }, [
    activeAns.note,
    answers,
    isTerminal,
    onSubmit,
    pauseTimeoutOnInteract,
    questions,
    submitting,
    t,
  ])

  const activateOption = useCallback(
    (opt: AskOption, idx: number, fromCompare = false) => {
      if (isTerminal || !activeQ) {
        return
      }
      pauseTimeoutOnInteract()
      setFocusedOptIndex(idx)

      const cur = answers[activeQ.id] ?? { selected: [], note: '', attachments: [] }
      const nextSelected = activeQ.multi_select
        ? cur.selected.includes(opt.key)
          ? cur.selected.filter((k) => k !== opt.key)
          : [...cur.selected, opt.key]
        : [opt.key]

      const nextAnswers: AskAnswersMap = {
        ...answers,
        [activeQ.id]: { ...cur, selected: nextSelected },
      }
      setAnswers(nextAnswers)

      if (fromCompare) {
        setCompareOpen(false)
      }

      // 多题连问：单选题选中后，若未在写备注且非最后一题，平滑自动滑向下一题
      if (
        !activeQ.multi_select &&
        questions.length > 1 &&
        qIndex < questions.length - 1 &&
        cur.note.trim().length === 0
      ) {
        setQIndex((prev) => Math.min(questions.length - 1, prev + 1))
        setFocusedOptIndex(0)
        setCompareOpen(false)
      }
    },
    [activeQ, answers, isTerminal, pauseTimeoutOnInteract, qIndex, questions.length],
  )

  // 全局键盘支持（100% 对齐 Harness 方向键 + Enter 肌肉记忆）
  useEffect(() => {
    if (isTerminal || !activeQ || compareOpen || previewImage || annotatorTarget) {
      return
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) {
        return
      }
      if (document.querySelector('[data-askify-fullscreen-dialog="true"]')) {
        return
      }
      const target = e.target as HTMLElement | null
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      ) {
        if (e.key === 'Escape') {
          e.preventDefault()
          target.blur()
        }
        return
      }

      if (e.key === 'ArrowDown' || e.key.toLowerCase() === 'j') {
        if (options.length > 0) {
          e.preventDefault()
          pauseTimeoutOnInteract()
          const nextIdx = stepOptionFocusIndex(focusedOptIndex, 1, options.length)
          setFocusedOptIndex(nextIdx)
          if (!activeQ.multi_select && options[nextIdx]) {
            const nextKey = options[nextIdx].key
            setAnswers((prev) => {
              const cur = prev[activeQ.id] ?? { selected: [], note: '', attachments: [] }
              return { ...prev, [activeQ.id]: { ...cur, selected: [nextKey] } }
            })
          }
        }
        return
      }

      if (e.key === 'ArrowUp' || e.key.toLowerCase() === 'k') {
        if (options.length > 0) {
          e.preventDefault()
          pauseTimeoutOnInteract()
          const nextIdx = stepOptionFocusIndex(focusedOptIndex, -1, options.length)
          setFocusedOptIndex(nextIdx)
          if (!activeQ.multi_select && options[nextIdx]) {
            const nextKey = options[nextIdx].key
            setAnswers((prev) => {
              const cur = prev[activeQ.id] ?? { selected: [], note: '', attachments: [] }
              return { ...prev, [activeQ.id]: { ...cur, selected: [nextKey] } }
            })
          }
        }
        return
      }

      if (e.key === 'ArrowLeft' && questions.length > 1 && qIndex > 0) {
        e.preventDefault()
        pauseTimeoutOnInteract()
        setQIndex((prev) => Math.max(0, prev - 1))
        setFocusedOptIndex(0)
        return
      }

      if (e.key === 'ArrowRight' && questions.length > 1 && qIndex < questions.length - 1) {
        e.preventDefault()
        pauseTimeoutOnInteract()
        setQIndex((prev) => Math.min(questions.length - 1, prev + 1))
        setFocusedOptIndex(0)
        return
      }

      if (e.key === ' ' && activeQ.multi_select && options.length > 0) {
        e.preventDefault()
        const targetOpt = options[focusedOptIndex] ?? options[0]
        if (targetOpt) {
          activateOption(targetOpt, focusedOptIndex)
        }
        return
      }

      if (e.key === 'Enter') {
        e.preventDefault()
        if (activeQ.multi_select) {
          if (qIndex < questions.length - 1) {
            setQIndex((prev) => prev + 1)
            setFocusedOptIndex(0)
          } else if (canSubmit) {
            void handleSubmit()
          }
          return
        }
        const targetOpt = options[focusedOptIndex] ?? options[0]
        if (targetOpt) {
          const alreadyPicked = activeAns.selected.includes(targetOpt.key)
          if (alreadyPicked && (questions.length === 1 || qIndex === questions.length - 1)) {
            void handleSubmit()
          } else {
            activateOption(targetOpt, focusedOptIndex)
          }
        } else if (canSubmit) {
          void handleSubmit()
        }
        return
      }

      if (e.key.toLowerCase() === 'n' && allowFreeText) {
        e.preventDefault()
        pauseTimeoutOnInteract()
        noteInputRef.current?.focus()
        return
      }

      if (e.key.toLowerCase() === 'c') {
        e.preventDefault()
        void handleDiscuss()
        return
      }

      if (e.key.toLowerCase() === 'p') {
        e.preventDefault()
        pauseTimeoutOnInteract()
        return
      }

      const idx = resolveNumericShortcutIndex(e.key, options.length)
      if (idx >= 0) {
        e.preventDefault()
        activateOption(options[idx], idx)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [
    activeAns.selected,
    activeQ,
    activateOption,
    allowFreeText,
    annotatorTarget,
    canSubmit,
    compareOpen,
    focusedOptIndex,
    handleDiscuss,
    handleSubmit,
    isTerminal,
    options,
    pauseTimeoutOnInteract,
    previewImage,
    qIndex,
    questions.length,
  ])

  // 聚合当前题目的富媒体视图（选项预览 / 改前改后对比 / 异构混排附件）
  const focusedOpt = options[focusedOptIndex] ?? options[0]
  const focusedPreviews = useMemo(() => getEffectiveOptionPreviews(focusedOpt), [focusedOpt])
  const comparableOptionCount = useMemo(
    () => (activeQ ? countComparableOptionPreviews(activeQ) : 0),
    [activeQ],
  )
  const optionCompareCandidates = useMemo(
    () => (activeQ ? buildOptionCompareCandidates(activeQ) : []),
    [activeQ],
  )
  const effectiveCompare = activeQ?.compare ?? (qIndex === 0 ? item.ask?.compare : undefined)
  const beforeAfterCandidates = useMemo(
    () => buildBeforeAfterCandidates(effectiveCompare),
    [effectiveCompare],
  )
  const mixedAttachments = useMemo(() => {
    const list = [...(activeQ?.attachments ?? [])]
    if (qIndex === 0 && item.ask?.attachments && item.ask.attachments.length > 0) {
      // 避免与单题自动继承的 attachments 重复
      if (activeQ?.attachments !== item.ask.attachments) {
        list.unshift(...item.ask.attachments)
      }
    }
    return list
  }, [activeQ?.attachments, item.ask?.attachments, qIndex])

  const optionFullscreenSlides = useMemo(
    () => buildAskOptionFullscreenSlides(item, options, activeAns.selected),
    [activeAns.selected, item, options],
  )
  const attachmentFullscreenSlides = useMemo<FullscreenSwitchSlide[]>(
    () =>
      mixedAttachments.map((asset, idx) => ({
        id: `att-${idx}-${asset.ref ?? asset.label ?? idx}`,
        label: asset.label || mediaKindBadgeLabel(asset.kind),
        item,
        asset,
      })),
    [item, mixedAttachments],
  )

  const hasSession = Boolean(item.session?.turns && item.session.turns.length > 0)
  const hasRightPane =
    focusedPreviews.length > 0 || beforeAfterCandidates.length > 0 || mixedAttachments.length > 0

  const focusedPreviewImages = useMemo<ImageViewerItem[]>(() => {
    const out: ImageViewerItem[] = []
    for (const asset of focusedPreviews) {
      if ((asset.kind ?? '').toLowerCase() !== 'image') continue
      const url = resolveMediaAssetUrl(item.id, asset)
      if (!url) continue
      const lbl = asset.label || mediaKindBadgeLabel('image')
      out.push({ url, label: lbl, downloadName: lbl })
    }
    return out
  }, [focusedPreviews, item.id])

  const mixedAttachmentImages = useMemo<ImageViewerItem[]>(() => {
    const out: ImageViewerItem[] = []
    for (const asset of mixedAttachments) {
      if ((asset.kind ?? '').toLowerCase() !== 'image') continue
      const url = resolveMediaAssetUrl(item.id, asset)
      if (!url) continue
      const lbl = asset.label || mediaKindBadgeLabel('image')
      out.push({ url, label: lbl, downloadName: lbl })
    }
    return out
  }, [mixedAttachments, item.id])

  // 一键切入复用 CompareStage 并排/卷帘对比多选项
  if (compareOpen && activeQ && optionCompareCandidates.length >= 2) {
    const syntheticItem: Item = {
      ...item,
      kind: 'visual',
      title: t('askCard.compareTitle', { question: activeQ.question }),
      candidates: optionCompareCandidates,
    }
    const curWinner = activeAns.selected[0] ?? optionCompareCandidates[0].id
    return (
      <div
        className="flex flex-1 flex-col overflow-hidden"
        style={{ background: 'var(--askify-canvas-well)' }}
      >
        <div
          className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5 text-xs"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          <div className="flex items-center gap-2">
            <Columns2 className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
              {activeQ.question}
            </span>
            <span style={{ color: 'var(--askify-muted)' }}>{t('askCard.comparePickHint')}</span>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => setCompareOpen(false)}
              className="rounded-md border px-3 py-1 font-medium"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              {t('askCard.backToForm')}
            </button>
          </div>
        </div>
        <Suspense
          fallback={
            <div
              className="flex flex-1 items-center justify-center text-xs"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('askCard.loadingCompareStage')}
            </div>
          }
        >
          <LazyCompareStage
            item={syntheticItem}
            winnerId={curWinner}
            starredIds={[]}
            eliminatedIds={[]}
            canvasTone={effectiveTone}
            immersive={false}
            embed={false}
            annotations={activeAns.annotations}
            readOnlyAnnotations={isTerminal}
            onAnnotateCandidate={(cand, url, assetRef) =>
              openAnnotator(url, cand.label || cand.ref, assetRef)
            }
            onSelectWinner={(candidateId) => {
              const idx = options.findIndex((o) => o.key === candidateId)
              if (idx >= 0) {
                activateOption(options[idx], idx, true)
              } else {
                setCompareOpen(false)
              }
            }}
            onToggleStar={() => undefined}
            onToggleEliminate={() => undefined}
            onCanvasToneChange={handleToneChange}
            onToggleImmersive={() => undefined}
          />
        </Suspense>
        {annotatorTarget && (
          <ImageAnnotatorModal
            url={annotatorTarget.url}
            label={annotatorTarget.label}
            assetRef={annotatorTarget.assetRef}
            initialAnnotations={filterAnnotationsForAsset(
              activeAns.annotations,
              annotatorTarget.assetRef,
            )}
            attachSynthesized={attachSynthesized}
            onAttachSynthesizedChange={setAttachSynthesized}
            readOnly={annotatorTarget.readOnly}
            onSave={(boxes, attach) =>
              handleSaveAssetAnnotations(annotatorTarget.assetRef, boxes, attach)
            }
            onClose={() => setAnnotatorTarget(null)}
          />
        )}
      </div>
    )
  }

  const statusMeta = itemStatusMeta(item.status)
  const leftMs = autoDecideAtMs ? Math.max(0, autoDecideAtMs - nowMs) : 0
  const totalTimeoutMs = Math.max(1000, (item.ask?.timeout_seconds ?? 0) * 1000 || leftMs || 1000)

  const rightMediaBlockCount =
    Math.max(0, focusedPreviews.length) +
    (beforeAfterCandidates.length > 0 ? 1 : 0) +
    mixedAttachments.length
  const singlePrimaryRightMedia = rightMediaBlockCount === 1

  return (
    <div
      className={
        hasRightPane
          ? 'flex-1 overflow-y-auto px-3 py-3 sm:px-4 lg:overflow-hidden'
          : 'flex-1 overflow-y-auto px-4 py-4 sm:px-6'
      }
      style={{ background: 'var(--askify-canvas-well)' }}
    >
      <div
        className={
          hasRightPane
            ? 'mx-auto grid max-w-[1840px] grid-cols-1 gap-3.5 lg:h-full lg:grid-cols-[minmax(400px,464px)_minmax(0,1fr)]'
            : 'mx-auto flex max-w-2xl flex-col gap-4'
        }
      >
        {/* 左侧主作答卡片（桌面双栏时仅本栏超长时局部滚动，外层整页零滚动条） */}
        <div
          className={
            hasRightPane
              ? 'flex flex-col gap-3 lg:min-h-0 lg:overflow-y-auto lg:pr-0.5'
              : 'flex flex-col gap-3'
          }
        >
          {/* 单栏模式时，会话上下文置于提问卡上方（折叠轻条），贴合 Harness 自上而下的对话阅读习惯 */}
          {!hasRightPane && hasSession && (
            <SessionContextPanel session={item.session} defaultOpen={false} />
          )}
          <div
            className="rounded-xl border p-4"
            style={{
              background: 'var(--askify-surface)',
              borderColor: 'var(--askify-border)',
            }}
          >
            {/* 顶栏元信息（左侧元信息窄屏优雅折行不挤扁，右侧固定连问计数与弹窗按钮） */}
            <div className="mb-2.5 flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5 text-xs">
              <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                <span
                  className="font-mono-tabular shrink-0 whitespace-nowrap rounded-full px-2 py-0.5 font-medium"
                  style={{
                    background: 'var(--askify-accent-soft)',
                    color: 'var(--askify-accent)',
                  }}
                >
                  ASK · {item.id}
                </span>
                {item.project && (
                  <span
                    className="font-mono-tabular max-w-[120px] shrink-0 truncate rounded px-1.5 py-0.5"
                    style={{ background: 'var(--askify-raised)', color: 'var(--askify-muted)' }}
                    title={item.project}
                  >
                    {item.project}
                  </span>
                )}
                <TaskRefBadge
                  taskRef={item.task_ref}
                  editable
                  compact
                  onJumpToTask={onJumpToTask}
                  onSaveTaskRef={async (raw) => {
                    const updated = await updateItemTaskRef(
                      item.id,
                      raw ? { task: raw } : { clear: true },
                    )
                    onItemUpdated?.(updated)
                    emitToast(
                      raw ? t('taskLinks.boundToast') : t('taskLinks.unboundToast'),
                      'positive',
                    )
                  }}
                />
                {item.source && (
                  <span
                    className="font-mono-tabular hidden shrink-0 whitespace-nowrap xl:inline"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    via {item.source}
                  </span>
                )}
                {item.require_human && (
                  <span
                    className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full px-1.5 py-0.5 font-medium"
                    style={{
                      background: 'var(--askify-negative-bg)',
                      color: 'var(--askify-negative)',
                    }}
                    title={t('askCard.requireHumanTitle')}
                  >
                    <ShieldAlert className="h-3 w-3" />
                    <span className="hidden sm:inline">{t('askCard.requireHumanBadge')}</span>
                  </span>
                )}
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                {questions.length > 1 && (
                  <span
                    className="font-mono-tabular whitespace-nowrap rounded-full px-2 py-0.5"
                    style={{ background: 'var(--askify-raised)', color: 'var(--askify-muted)' }}
                  >
                    {t('askCard.progressBadge', {
                      answered: answeredCount,
                      total: questions.length,
                    })}
                  </span>
                )}
                <button
                  type="button"
                  onClick={() => setShareModalOpen(true)}
                  title={t('share.shareBtnTitle')}
                  className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border px-2 py-0.5 font-medium transition-opacity hover:opacity-85"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <Share2 className="h-3.5 w-3.5" />
                  <span>{t('share.shareBtn')}</span>
                </button>
                {isDesktopShell && !isTerminal && (
                  <button
                    type="button"
                    onClick={() => void handleReopenInPopup()}
                    title={t('askCard.reopenPopupTitle')}
                    className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border px-2 py-0.5 font-medium transition-opacity hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-accent)',
                      background: 'var(--askify-accent-soft)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    <PictureInPicture2 className="h-3.5 w-3.5" />
                    <span>{t('askCard.reopenPopupBtn')}</span>
                  </button>
                )}
              </div>
            </div>

            <h1
              className="text-[1.06rem] font-semibold leading-snug"
              style={{ color: 'var(--askify-text)' }}
            >
              {item.title}
            </h1>

            {item.summary && (
              <div className="mt-1.5 text-[0.86rem]">
                <MarkdownView
                  content={item.summary}
                  className="[&>*:first-child]:mt-0 [&>*:last-child]:mb-0"
                />
              </div>
            )}

            {/* 多题连问顶部题签栏（智能去重序号 + 单行横向排布，避免 4 题折成 2 行） */}
            {questions.length > 1 && (
              <div className="mt-2.5 flex flex-nowrap items-center gap-1.5 overflow-x-auto pb-0.5">
                {questions.map((q, idx) => {
                  const active = idx === qIndex
                  const done = isQuestionAnswered(answers[q.id])
                  const pillLabel = formatQuestionPillLabel(q.header, q.id, idx)
                  return (
                    <button
                      key={q.id}
                      type="button"
                      onClick={() => {
                        pauseTimeoutOnInteract()
                        setQIndex(idx)
                        setFocusedOptIndex(0)
                      }}
                      title={q.question || pillLabel}
                      className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border px-2.5 py-0.5 text-[0.77rem] transition-colors"
                      style={{
                        borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                        color: active
                          ? 'var(--askify-accent)'
                          : done
                            ? 'var(--askify-text)'
                            : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      {done && (
                        <Check
                          className="h-3 w-3 shrink-0"
                          style={{ color: 'var(--askify-positive)' }}
                        />
                      )}
                      <span>{pillLabel}</span>
                    </button>
                  )
                })}
              </div>
            )}

            {item.escalated && (
              <div
                className="mt-3 rounded-lg border px-3 py-2 text-xs"
                style={{
                  background: 'var(--askify-warning-bg)',
                  borderColor: 'var(--askify-warning)',
                  color: 'var(--askify-warning)',
                }}
              >
                <strong>{t('askCard.escalatedTitle')}</strong>
                {item.escalate_note
                  ? t('askCard.escalatedNotePrefix', { note: item.escalate_note })
                  : ''}
              </div>
            )}

            {/* 异步超时倒计时栏 */}
            {!isTerminal && !item.require_human && (autoDecideAtMs || timeoutPaused) && (
              <div
                className="mt-3 rounded-lg border px-3 py-2 text-xs"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <div className="flex items-center justify-between gap-2">
                  <span
                    className="inline-flex items-center gap-1.5"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    <Clock className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                    {timeoutPaused
                      ? t('askCard.timeoutPausedNotice')
                      : t('askCard.timeoutCountdown', { time: formatTimeoutClock(leftMs) })}
                  </span>
                  {!timeoutPaused && (
                    <button
                      type="button"
                      onClick={pauseTimeoutOnInteract}
                      className="inline-flex items-center gap-1 font-medium hover:underline"
                      style={{ color: 'var(--askify-accent)' }}
                    >
                      <Pause className="h-3 w-3" />
                      {t('askCard.pauseTimeout')}
                    </button>
                  )}
                </div>
                {!timeoutPaused && (
                  <div
                    className="mt-1.5 h-1 w-full overflow-hidden rounded-full"
                    style={{ background: 'var(--askify-active)' }}
                  >
                    <div
                      className="h-full transition-all"
                      style={{
                        width: `${Math.max(0, Math.min(100, (leftMs / totalTimeoutMs) * 100))}%`,
                        background: 'var(--askify-accent)',
                      }}
                    />
                  </div>
                )}
              </div>
            )}

            {/* 当前题目题干（连问时展示） */}
            {activeQ && questions.length > 1 && (
              <div
                key={`ask-q-${item.id}-${activeQ.id}`}
                data-motion-surface="step-fade"
                className="mt-3 text-sm font-semibold"
                style={{ color: 'var(--askify-text)' }}
              >
                {activeQ.question}
              </div>
            )}

            {/* 选项列表 */}
            {activeQ && options.length > 0 && (
              <div
                key={`ask-opts-${item.id}-${activeQ.id}`}
                data-motion-surface="step-fade"
                className="mt-3 space-y-1.5"
              >
                <div
                  className="flex flex-wrap items-center justify-between gap-2 text-xs"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <span>
                    {multiSelect ? t('askCard.multiSelectHint') : t('askCard.singleSelectHint')}
                  </span>
                  <div className="flex items-center gap-2">
                    {comparableOptionCount >= 2 && (
                      <button
                        type="button"
                        onClick={() => {
                          pauseTimeoutOnInteract()
                          setCompareOpen(true)
                        }}
                        className="inline-flex items-center gap-1 rounded border px-2 py-0.5 font-medium transition-opacity hover:opacity-85"
                        style={{
                          borderColor: 'var(--askify-accent)',
                          background: 'var(--askify-accent-soft)',
                          color: 'var(--askify-accent)',
                        }}
                      >
                        <Columns2 className="h-3 w-3" />
                        {t('askCard.compareBtn', { count: comparableOptionCount })}
                      </button>
                    )}
                    {!isTerminal && (
                      <span className="font-mono-tabular">
                        ↑/↓+Enter · 1{options.length > 1 ? `–${Math.min(options.length, 9)}` : ''}
                      </span>
                    )}
                  </div>
                </div>
                {options.map((opt, idx) => {
                  const picked = activeAns.selected.includes(opt.key)
                  const focused = !isTerminal && idx === focusedOptIndex
                  const shortcutNum = idx < 9 ? idx + 1 : null
                  const previews = getEffectiveOptionPreviews(opt)
                  return (
                    <button
                      key={opt.key}
                      type="button"
                      disabled={isTerminal}
                      onClick={() => activateOption(opt, idx)}
                      title={
                        shortcutNum && !isTerminal
                          ? t('askCard.optionShortcutTitle', { num: shortcutNum })
                          : undefined
                      }
                      className={`flex w-full items-start gap-2.5 rounded-lg border px-3 py-2 text-left transition-colors disabled:cursor-default ${
                        picked
                          ? 'border-[var(--askify-accent)] bg-[var(--askify-accent-soft)]'
                          : focused
                            ? 'border-[var(--askify-accent)] bg-[var(--askify-surface)] hover:enabled:bg-[var(--askify-raised)]'
                            : 'border-[var(--askify-border)] bg-[var(--askify-surface)] hover:enabled:border-[var(--askify-control)] hover:enabled:bg-[var(--askify-raised)]'
                      }`}
                      style={{
                        boxShadow: focused ? 'inset 3px 0 0 var(--askify-accent)' : undefined,
                      }}
                    >
                      <span
                        className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded border text-[0.72rem]"
                        style={{
                          borderRadius: multiSelect ? '4px' : '9999px',
                          borderColor: picked ? 'var(--askify-accent)' : 'var(--askify-control)',
                          background: picked ? 'var(--askify-accent)' : 'transparent',
                          color: 'var(--askify-accent-fg)',
                        }}
                      >
                        {picked && <Check className="h-3 w-3" />}
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                            {opt.label}
                          </span>
                          <span
                            className="font-mono-tabular text-[0.76rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {opt.key}
                          </span>
                          {previews.length > 0 && (
                            <span
                              className="rounded border px-1.5 py-0.5 text-[0.7rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {mediaKindBadgeLabel(previews[0].kind)}
                            </span>
                          )}
                          {opt.recommended && (
                            <span
                              className="inline-flex items-center gap-0.5 rounded-full px-1.5 py-0.5 text-[0.75rem] font-medium"
                              style={{
                                background: 'var(--askify-positive-bg)',
                                color: 'var(--askify-positive)',
                              }}
                            >
                              <Sparkles className="h-2.5 w-2.5" />
                              {t('askCard.recommended')}
                            </span>
                          )}
                        </div>
                        {opt.desc && (
                          <p
                            className="mt-0.5 text-xs leading-relaxed"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {opt.desc}
                          </p>
                        )}
                      </div>
                      {shortcutNum !== null && (
                        <kbd
                          className="font-mono-tabular mt-0.5 flex h-5 min-w-5 shrink-0 items-center justify-center rounded border px-1 text-[0.75rem] font-medium"
                          style={{
                            borderColor:
                              picked || focused ? 'transparent' : 'var(--askify-control)',
                            background:
                              picked || focused ? 'var(--askify-accent)' : 'var(--askify-raised)',
                            color:
                              picked || focused ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                          }}
                        >
                          {shortcutNum}
                        </kbd>
                      )}
                    </button>
                  )
                })}
              </div>
            )}

            {/* 批注汇总条（有画框批注时展示，支持一键回看或继续编辑） */}
            {(activeAns.annotations?.length ?? 0) > 0 && (
              <div
                className="mt-3 rounded-lg border px-3 py-2 text-xs"
                style={{
                  borderColor: 'var(--askify-accent)',
                  background: 'var(--askify-accent-soft)',
                }}
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span
                    className="inline-flex items-center gap-1.5 font-medium"
                    style={{ color: 'var(--askify-accent)' }}
                  >
                    <Pencil className="h-3.5 w-3.5" />
                    {t('imageAnnotator.summaryBar', {
                      count: activeAns.annotations?.length ?? 0,
                    })}
                  </span>
                  <div className="flex flex-wrap items-center gap-1.5">
                    {Array.from(
                      new Map(
                        (activeAns.annotations ?? []).map((a) => [
                          a.asset_ref.trim().toLowerCase(),
                          a,
                        ]),
                      ).values(),
                    ).map((sample) => {
                      const count = filterAnnotationsForAsset(
                        activeAns.annotations,
                        sample.asset_ref,
                      ).length
                      const resolved = resolveAskAssetUrl(sample.asset_ref)
                      const chipLabel = sample.asset_name || resolved?.label || sample.asset_ref
                      return (
                        <button
                          key={sample.asset_ref}
                          type="button"
                          disabled={!resolved}
                          onClick={() => {
                            if (resolved) {
                              openAnnotator(resolved.url, chipLabel, sample.asset_ref)
                            }
                          }}
                          className="inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-medium transition-opacity hover:opacity-85 disabled:opacity-60"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          <span className="max-w-[140px] truncate">{chipLabel}</span>
                          <span
                            className="font-mono-tabular"
                            style={{ color: 'var(--askify-accent)' }}
                          >
                            ({count})
                          </span>
                        </button>
                      )
                    })}
                  </div>
                </div>
              </div>
            )}

            {/* 逐题 Note 备注框（支持 Ctrl+V 粘贴截图、拖拽或按钮上传图片/文件） */}
            {activeQ && allowFreeText && (
              <fieldset
                className="m-0 mt-3 border-0 p-0"
                onDragOver={(e) => {
                  if (isTerminal) {
                    return
                  }
                  e.preventDefault()
                  setDragOverNote(true)
                }}
                onDragLeave={() => setDragOverNote(false)}
                onDrop={(e) => {
                  if (isTerminal) {
                    return
                  }
                  e.preventDefault()
                  setDragOverNote(false)
                  if (e.dataTransfer?.files?.length) {
                    void handleAttachFiles(e.dataTransfer.files)
                  }
                }}
              >
                <div
                  className="mb-1.5 flex flex-wrap items-center justify-between gap-2 text-xs font-medium"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <label htmlFor="ask-free-text">
                    {questions.length > 1
                      ? t('askCard.noteLabelMulti', { label: activeQ.header || activeQ.id })
                      : options.length > 0
                        ? t('askCard.noteLabelSingle')
                        : t('askCard.noteLabelFreeText')}
                  </label>
                  {!isTerminal && (
                    <div className="flex items-center gap-2">
                      <input
                        ref={fileInputRef}
                        type="file"
                        multiple
                        className="hidden"
                        onChange={(e) => {
                          if (e.target.files?.length) {
                            void handleAttachFiles(e.target.files)
                          }
                          e.target.value = ''
                        }}
                      />
                      <button
                        type="button"
                        disabled={uploadingFiles}
                        onClick={() => fileInputRef.current?.click()}
                        title={t('askCard.attachTitle')}
                        className="inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[0.74rem] font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <Paperclip className="h-3 w-3" />
                        <span>
                          {uploadingFiles ? t('askCard.uploading') : t('askCard.attachBtn')}
                        </span>
                      </button>
                      <span className="font-mono-tabular text-[0.72rem]">
                        {t('askCard.pasteHint')}
                      </span>
                    </div>
                  )}
                </div>
                <textarea
                  ref={noteInputRef}
                  id="ask-free-text"
                  rows={2}
                  disabled={isTerminal}
                  value={activeAns.note}
                  onPaste={(e) => {
                    if (isTerminal) {
                      return
                    }
                    const pastedFiles = e.clipboardData?.files
                    if (pastedFiles && pastedFiles.length > 0) {
                      e.preventDefault()
                      void handleAttachFiles(pastedFiles)
                    }
                  }}
                  onChange={(e) => {
                    pauseTimeoutOnInteract()
                    const val = e.target.value
                    setAnswers((prev) => ({
                      ...prev,
                      [activeQ.id]: {
                        ...(prev[activeQ.id] ?? { selected: [], note: '', attachments: [] }),
                        note: val,
                      },
                    }))
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Escape') {
                      e.preventDefault()
                      e.currentTarget.blur()
                      return
                    }
                    const action = matchSubmitShortcut(
                      {
                        key: e.key,
                        ctrlKey: e.ctrlKey,
                        metaKey: e.metaKey,
                        shiftKey: e.shiftKey,
                        altKey: e.altKey,
                        isComposing: e.nativeEvent.isComposing,
                      },
                      submitShortcut,
                    )
                    if (action === 'approve') {
                      e.preventDefault()
                      void handleSubmit()
                    }
                  }}
                  placeholder={buildNotePlaceholder(activeQ, activeAns)}
                  className="w-full resize-y overflow-y-auto rounded-lg border px-3 py-2 text-[0.9rem] leading-relaxed outline-none transition-colors"
                  style={{
                    minHeight: '64px',
                    maxHeight: '280px',
                    background: isTerminal ? 'var(--askify-raised)' : 'var(--askify-surface)',
                    borderColor: dragOverNote ? 'var(--askify-accent)' : 'var(--askify-control)',
                    color: 'var(--askify-text)',
                  }}
                />
                {uploadError && (
                  <div className="mt-1.5 text-xs" style={{ color: 'var(--askify-negative)' }}>
                    {uploadError}
                  </div>
                )}
                {(activeAns.attachments?.length ?? 0) > 0 && (
                  <div className="mt-2 flex flex-nowrap items-center gap-1.5 overflow-x-auto pb-0.5">
                    {activeAns.attachments.map((att, idx) => {
                      const url = resolveMediaAssetUrl(item.id, att)
                      const isImg = (att.kind ?? '').toLowerCase() === 'image'
                      const label = att.label || att.ref || t('askCard.attachmentFallback')
                      const attKey = `${att.ref ?? ''}:${att.label ?? ''}:${url}`
                      if (isImg && url) {
                        return (
                          <div
                            key={attKey}
                            className="group relative h-[38px] w-[56px] shrink-0 overflow-hidden rounded-md border"
                            style={{
                              borderColor: 'var(--askify-border)',
                              background: 'var(--askify-raised)',
                            }}
                            title={t('askCard.imageZoomTitle', { label })}
                          >
                            <button
                              type="button"
                              onClick={() => {
                                const noteImages: ImageViewerItem[] = []
                                let targetIdx = 0
                                for (let i = 0; i < activeAns.attachments.length; i++) {
                                  const a = activeAns.attachments[i]
                                  if ((a.kind ?? '').toLowerCase() !== 'image') continue
                                  const u = resolveMediaAssetUrl(item.id, a)
                                  if (!u) continue
                                  if (i === idx) {
                                    targetIdx = noteImages.length
                                  }
                                  const l = a.label || a.ref || t('askCard.attachmentFallback')
                                  noteImages.push({ url: u, label: l, downloadName: l })
                                }
                                setPreviewImage({
                                  images:
                                    noteImages.length > 0
                                      ? noteImages
                                      : [{ url, label, downloadName: label }],
                                  initialIndex: targetIdx,
                                })
                              }}
                              className="block h-full w-full cursor-zoom-in"
                            >
                              <img src={url} alt={label} className="h-full w-full object-cover" />
                            </button>
                            {!isTerminal && (
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  handleRemoveAttachment(idx)
                                }}
                                aria-label={t('askCard.removeAttachmentAria', { label })}
                                title={t('askCard.removeImageTitle')}
                                className="absolute right-0.5 top-0.5 flex h-4 w-4 items-center justify-center rounded-full bg-black/65 text-white opacity-0 transition-opacity hover:bg-black/85 group-hover:opacity-100"
                              >
                                <X className="h-2.5 w-2.5" />
                              </button>
                            )}
                          </div>
                        )
                      }
                      return (
                        <div
                          key={attKey}
                          className="flex h-[38px] max-w-[168px] shrink-0 items-center gap-1.5 rounded-md border px-2 text-xs"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-raised)',
                          }}
                        >
                          <FileText
                            className="h-3.5 w-3.5 shrink-0"
                            style={{ color: 'var(--askify-accent)' }}
                          />
                          <a
                            href={url || undefined}
                            download={att.label || 'attachment'}
                            className="min-w-0 flex-1 truncate hover:underline"
                            style={{ color: 'var(--askify-text)' }}
                            title={t('askCard.downloadTitle', { label })}
                          >
                            {label}
                          </a>
                          {!isTerminal && (
                            <button
                              type="button"
                              onClick={() => handleRemoveAttachment(idx)}
                              aria-label={t('askCard.removeAttachmentBtnAria')}
                              className="shrink-0 rounded p-0.5 hover:opacity-75"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              <X className="h-3 w-3" />
                            </button>
                          )}
                        </div>
                      )
                    })}
                  </div>
                )}
              </fieldset>
            )}

            {/* 底部动作栏 / 终态回执状态条 */}
            {isTerminal && item.feedback ? (
              <div
                className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3.5 py-2.5 text-xs"
                style={{
                  background: statusMeta.bg,
                  borderColor: 'var(--askify-border)',
                  color: statusMeta.fg,
                }}
              >
                <span className="inline-flex items-center gap-1.5 font-medium">
                  <CheckCircle2 className="h-4 w-4" />
                  {statusMeta.label}
                  {item.feedback.answered_by
                    ? t('askCard.answeredBySuffix', { by: item.feedback.answered_by })
                    : ''}
                </span>
                {item.feedback.decided_at && (
                  <span className="font-mono-tabular">
                    {new Date(item.feedback.decided_at).toLocaleString(getIntlLocale(), {
                      hour12: false,
                      month: '2-digit',
                      day: '2-digit',
                      hour: '2-digit',
                      minute: '2-digit',
                    })}
                  </span>
                )}
              </div>
            ) : (
              <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={() => void handleDiscuss()}
                    title={t('askCard.discussTitle')}
                    className="inline-flex items-center gap-1.5 rounded-md border px-3 py-1.5 text-xs font-medium transition-colors hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <MessageCircle className="h-3.5 w-3.5" />
                    {t('askCard.discussBtn')}
                  </button>
                  <button
                    type="button"
                    disabled={submitting}
                    onClick={() => void handleDismiss()}
                    className="rounded-md border px-2.5 py-1.5 text-xs font-medium transition-colors"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    {t('askCard.skipBtn')}
                  </button>
                </div>
                <button
                  type="button"
                  disabled={!canSubmit}
                  onClick={() => void handleSubmit()}
                  className="rounded-md px-4 py-1.5 text-xs font-semibold transition-opacity disabled:opacity-45"
                  style={{
                    background: 'var(--askify-accent)',
                    color: 'var(--askify-accent-fg)',
                  }}
                >
                  {submitting
                    ? t('askCard.submitting')
                    : answeredCount === 0
                      ? t('ask.answerRequired')
                      : questions.length > 1
                        ? t('askCard.submitAll', {
                            answered: answeredCount,
                            total: questions.length,
                          })
                        : t('askCard.submitSingle')}
                </button>
              </div>
            )}

            <AskShareSummaryPanel
              itemId={item.id}
              itemTitle={item.title}
              isTerminal={isTerminal}
              readonlyOnly={!isAskItemVotable(item)}
              shareModalOpen={shareModalOpen}
              onCloseShareModal={() => setShareModalOpen(false)}
            />
          </div>
        </div>

        {/* 右侧异构富媒体预览 / 改前改后对比画布 / 会话上下文双 Tab */}
        {hasRightPane && (
          <div className="flex min-w-0 flex-col gap-2.5 lg:h-full lg:min-h-0">
            {hasSession && (
              <div className="flex shrink-0 flex-wrap items-center justify-between gap-2">
                <div
                  className="inline-flex items-center gap-1 rounded-lg border p-0.5 text-xs"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <button
                    type="button"
                    onClick={() => setRightPaneTab('media')}
                    className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors"
                    style={
                      rightPaneTab === 'media'
                        ? { background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }
                        : { color: 'var(--askify-muted)' }
                    }
                  >
                    <Paperclip className="h-3.5 w-3.5" />
                    {t('askCard.tabMedia')}
                  </button>
                  <button
                    type="button"
                    onClick={() => setRightPaneTab('session')}
                    className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors"
                    style={
                      rightPaneTab === 'session'
                        ? { background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }
                        : { color: 'var(--askify-muted)' }
                    }
                  >
                    <MessageSquareText className="h-3.5 w-3.5" />
                    {t('askCard.tabSession')}
                    <span
                      className="font-mono-tabular rounded-full px-1.5 py-0.2 text-[0.7rem]"
                      style={
                        rightPaneTab === 'session'
                          ? {
                              background: 'rgba(255,255,255,0.2)',
                              color: 'var(--askify-accent-fg)',
                            }
                          : { background: 'var(--askify-raised)', color: 'var(--askify-muted)' }
                      }
                    >
                      {t('askCard.turns', { count: item.session?.turns?.length ?? 0 })}
                    </span>
                  </button>
                </div>
              </div>
            )}

            {rightPaneTab === 'session' && hasSession ? (
              <SessionContextPanel session={item.session} embedded />
            ) : (
              <div
                className={
                  singlePrimaryRightMedia
                    ? 'flex min-h-0 flex-1 flex-col gap-2.5'
                    : 'flex min-h-0 flex-1 flex-col gap-3 lg:overflow-y-auto lg:pr-0.5'
                }
              >
                {/* 1. 聚焦选项的实时预览 */}
                {focusedPreviews.length > 0 && (
                  <div
                    className={
                      singlePrimaryRightMedia
                        ? 'flex min-h-0 flex-1 flex-col gap-2'
                        : 'flex flex-col gap-2.5'
                    }
                  >
                    <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 text-xs">
                      <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                        {t('askCard.optionPreviewHeading', { label: focusedOpt?.label ?? '' })}
                      </span>
                      {comparableOptionCount >= 2 && (
                        <button
                          type="button"
                          onClick={() => {
                            pauseTimeoutOnInteract()
                            setCompareOpen(true)
                          }}
                          className="inline-flex items-center gap-1 font-medium hover:underline"
                          style={{ color: 'var(--askify-accent)' }}
                        >
                          <Columns2 className="h-3.5 w-3.5" />
                          {t('askCard.compareAllBtn', { count: comparableOptionCount })}
                        </button>
                      )}
                    </div>
                    {focusedPreviews.map((asset, idx) => {
                      const imgUrl =
                        (asset.kind ?? '').toLowerCase() === 'image'
                          ? resolveMediaAssetUrl(item.id, asset)
                          : ''
                      const imgGalleryIdx = imgUrl
                        ? Math.max(
                            0,
                            focusedPreviewImages.findIndex((g) => g.url === imgUrl),
                          )
                        : 0
                      const assetRef = imgUrl ? resolveMediaAssetAnnotationRef(asset, imgUrl) : ''
                      const assetAnnotations = assetRef
                        ? filterAnnotationsForAsset(activeAns.annotations, assetRef)
                        : undefined
                      const slideIdx = Math.max(
                        0,
                        optionFullscreenSlides.findIndex(
                          (s) => s.optionKey === focusedOpt?.key && (s.previewIndex ?? 0) === idx,
                        ),
                      )
                      return (
                        <MediaAssetRenderer
                          // biome-ignore lint/suspicious/noArrayIndexKey: 跨选项切方案时保持槽位挂载，避免全屏沉浸态因 key 变更被卸载重置
                          key={`focused-opt-slot-${item.id}-${activeQ?.id ?? 'q'}-${idx}`}
                          item={item}
                          asset={asset}
                          canvasTone={effectiveTone}
                          fillHeight={singlePrimaryRightMedia}
                          fullscreenSwitch={
                            optionFullscreenSlides.length > 1
                              ? {
                                  items: optionFullscreenSlides,
                                  activeIndex: slideIdx,
                                  onSelectIndex: (nextIdx) => {
                                    const targetSlide = optionFullscreenSlides[nextIdx]
                                    if (targetSlide?.optionIndex !== undefined) {
                                      pauseTimeoutOnInteract()
                                      setFocusedOptIndex(targetSlide.optionIndex)
                                    }
                                  },
                                  onPickCurrent:
                                    !isTerminal && focusedOpt
                                      ? () => activateOption(focusedOpt, focusedOptIndex)
                                      : undefined,
                                  currentPicked: Boolean(
                                    focusedOpt && activeAns.selected.includes(focusedOpt.key),
                                  ),
                                }
                              : undefined
                          }
                          galleryImages={
                            focusedPreviewImages.length > 1 ? focusedPreviewImages : undefined
                          }
                          galleryIndex={imgGalleryIdx}
                          annotations={assetAnnotations}
                          readOnlyAnnotations={isTerminal}
                          onAnnotate={
                            imgUrl && assetRef
                              ? () =>
                                  openAnnotator(
                                    imgUrl,
                                    asset.label || mediaKindBadgeLabel('image'),
                                    assetRef,
                                  )
                              : undefined
                          }
                        />
                      )
                    })}
                  </div>
                )}

                {/* 2. 改前 / 改后双图对照（直接复用 CompareStage 并排 + 卷帘 Wipe） */}
                {beforeAfterCandidates.length > 0 && (
                  <div
                    className={
                      singlePrimaryRightMedia
                        ? 'flex min-h-[420px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
                        : 'overflow-hidden rounded-xl border'
                    }
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                    }}
                  >
                    <div
                      className="flex shrink-0 items-center justify-between border-b px-3 py-2 text-xs"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                        {t('askCard.beforeAfterHeading')}
                      </span>
                    </div>
                    <div
                      className={
                        singlePrimaryRightMedia
                          ? 'flex min-h-0 flex-1 flex-col'
                          : 'flex h-[calc(100vh-220px)] min-h-[480px] flex-col'
                      }
                    >
                      <Suspense
                        fallback={
                          <div
                            className="flex flex-1 items-center justify-center py-10 text-xs"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {t('askCard.loadingCompare')}
                          </div>
                        }
                      >
                        <LazyCompareStage
                          item={{ ...item, kind: 'visual', candidates: beforeAfterCandidates }}
                          winnerId="after"
                          starredIds={[]}
                          eliminatedIds={[]}
                          canvasTone={effectiveTone}
                          immersive={false}
                          embed={true}
                          annotations={activeAns.annotations}
                          readOnlyAnnotations={isTerminal}
                          onAnnotateCandidate={(cand, url, assetRef) =>
                            openAnnotator(url, cand.label || cand.ref, assetRef)
                          }
                          onSelectWinner={() => undefined}
                          onToggleStar={() => undefined}
                          onToggleEliminate={() => undefined}
                          onCanvasToneChange={handleToneChange}
                          onToggleImmersive={() => undefined}
                        />
                      </Suspense>
                    </div>
                  </div>
                )}

                {/* 3. 异构混合附件流（Markdown / 截图 / HTML 原型 / 视频 / 音频 / 3D 模型） */}
                {mixedAttachments.length > 0 && (
                  <div
                    className={
                      singlePrimaryRightMedia
                        ? 'flex min-h-0 flex-1 flex-col gap-2'
                        : 'flex flex-col gap-3'
                    }
                  >
                    {!hasSession && (
                      <div
                        className="shrink-0 text-xs font-semibold"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t('askCard.attachmentsHeading', { count: mixedAttachments.length })}
                      </div>
                    )}
                    {mixedAttachments.map((asset, idx) => {
                      const imgUrl =
                        (asset.kind ?? '').toLowerCase() === 'image'
                          ? resolveMediaAssetUrl(item.id, asset)
                          : ''
                      const imgGalleryIdx = imgUrl
                        ? Math.max(
                            0,
                            mixedAttachmentImages.findIndex((g) => g.url === imgUrl),
                          )
                        : 0
                      const assetRef = imgUrl ? resolveMediaAssetAnnotationRef(asset, imgUrl) : ''
                      const assetAnnotations = assetRef
                        ? filterAnnotationsForAsset(activeAns.annotations, assetRef)
                        : undefined
                      return (
                        <MediaAssetRenderer
                          key={`att-${asset.ref ?? asset.label ?? imgUrl ?? asset.content?.slice(0, 24) ?? ''}`}
                          item={item}
                          asset={asset}
                          canvasTone={effectiveTone}
                          fillHeight={singlePrimaryRightMedia}
                          fullscreenSwitch={
                            attachmentFullscreenSlides.length > 1
                              ? {
                                  items: attachmentFullscreenSlides,
                                  activeIndex: idx,
                                }
                              : undefined
                          }
                          galleryImages={
                            mixedAttachmentImages.length > 1 ? mixedAttachmentImages : undefined
                          }
                          galleryIndex={imgGalleryIdx}
                          annotations={assetAnnotations}
                          readOnlyAnnotations={isTerminal}
                          onAnnotate={
                            imgUrl && assetRef
                              ? () =>
                                  openAnnotator(
                                    imgUrl,
                                    asset.label || mediaKindBadgeLabel('image'),
                                    assetRef,
                                  )
                              : undefined
                          }
                        />
                      )
                    })}
                  </div>
                )}
              </div>
            )}
          </div>
        )}
      </div>
      {previewImage && (
        <ImageLightboxModal
          images={previewImage.images}
          initialIndex={previewImage.initialIndex}
          initialBackdrop={effectiveTone}
          onClose={() => setPreviewImage(null)}
        />
      )}
      {annotatorTarget && (
        <ImageAnnotatorModal
          url={annotatorTarget.url}
          label={annotatorTarget.label}
          assetRef={annotatorTarget.assetRef}
          initialAnnotations={filterAnnotationsForAsset(
            activeAns.annotations,
            annotatorTarget.assetRef,
          )}
          attachSynthesized={attachSynthesized}
          onAttachSynthesizedChange={setAttachSynthesized}
          readOnly={annotatorTarget.readOnly}
          onSave={(boxes, attach) =>
            handleSaveAssetAnnotations(annotatorTarget.assetRef, boxes, attach)
          }
          onClose={() => setAnnotatorTarget(null)}
        />
      )}
    </div>
  )
}
