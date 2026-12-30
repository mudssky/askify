import { t } from '../i18n'
import { reindexAnnotationsByAsset } from './annotations'
import type {
  AskCompare,
  AskDraft,
  AskOption,
  AskQuestion,
  Candidate,
  Feedback,
  ImageAnnotation,
  Item,
  ItemStatus,
  MediaAsset,
  MediaKind,
  QuestionAnswer,
  UploadedBlobMeta,
} from './types'

export interface AskAnswerDraft {
  selected: string[]
  note: string
  attachments: MediaAsset[]
  annotations?: ImageAnnotation[]
}

export type AskAnswersMap = Record<string, AskAnswerDraft>

/**
 * 将前端上传到 /api/blobs 后返回的元数据归一化为标准 MediaAsset，
 * 便于随逐题 Note 草稿或最终 Feedback 结构化回传给 Agent。
 */
export function uploadedBlobToMediaAsset(
  meta: UploadedBlobMeta,
  fallbackName?: string,
): MediaAsset {
  const filename = (meta.filename || fallbackName || meta.id).trim()
  const mime = (meta.content_type || '').toLowerCase()
  const lowerName = filename.toLowerCase()
  let kind: MediaKind = 'file'
  if (mime.startsWith('image/') || /\.(png|jpe?g|gif|webp|svg|avif|bmp)$/i.test(lowerName)) {
    kind = 'image'
  } else if (mime.startsWith('video/') || /\.(mp4|webm|mov|m4v|ogv)$/i.test(lowerName)) {
    kind = 'video'
  } else if (mime.startsWith('audio/') || /\.(mp3|wav|ogg|m4a|flac|aac)$/i.test(lowerName)) {
    kind = 'audio'
  } else if (mime.includes('markdown') || /\.(md|markdown|mdx)$/i.test(lowerName)) {
    kind = 'markdown'
  } else if (mime.includes('text/html') || /\.(html?|htm)$/i.test(lowerName)) {
    kind = 'html'
  } else if (mime === 'application/pdf' || /\.pdf$/i.test(lowerName)) {
    kind = 'pdf'
  } else if (
    mime === 'text/csv' ||
    mime === 'text/tab-separated-values' ||
    mime.includes('spreadsheetml') ||
    mime.includes('ms-excel') ||
    /\.(csv|tsv|xlsx|xls)$/i.test(lowerName)
  ) {
    kind = 'table'
  } else if (
    mime.includes('wordprocessingml') ||
    mime.includes('msword') ||
    mime.includes('presentationml') ||
    mime.includes('ms-powerpoint') ||
    /\.(docx|doc|pptx|ppt)$/i.test(lowerName)
  ) {
    kind = 'office'
  } else if (mime.startsWith('model/') || /\.(glb|gltf|obj|stl|usdz)$/i.test(lowerName)) {
    kind = 'model'
  } else if (
    /\.(go|ts|tsx|js|jsx|py|rs|json|ya?ml|toml|css|sql|sh|diff|patch|txt|log)$/i.test(lowerName) ||
    mime.startsWith('text/')
  ) {
    kind = 'code'
  }
  return {
    kind,
    label: filename,
    ref_type: 'blob',
    ref: meta.id,
    asset_id: meta.id,
    mime: meta.content_type || undefined,
  }
}

/**
 * 将旧版单题 AskSpec 与新版 1..N 结构化连问统一归一化为题目数组，
 * 让居中弹窗（popup-main.ts）与主窗审阅台（AskCard.tsx）共享同一份状态与渲染契约。
 */
export function getEffectiveAskQuestions(item: Item | null | undefined): AskQuestion[] {
  if (item?.kind !== 'ask') {
    return []
  }
  const spec = item.ask
  if (spec?.questions && spec.questions.length > 0) {
    return spec.questions.map((q, idx) => ({
      id: (q.id || `q${idx + 1}`).trim(),
      header: (q.header || t('ask.defaultQuestionHeader', { index: idx + 1 })).trim(),
      question: (
        q.question ||
        item.title ||
        t('ask.defaultQuestionHeader', { index: idx + 1 })
      ).trim(),
      options: q.options ?? [],
      multi_select: Boolean(q.multi_select),
      allow_free_text: q.allow_free_text ?? true,
      compare: q.compare,
      attachments: q.attachments,
    }))
  }
  return [
    {
      id: 'q1',
      header: t('ask.defaultConfirmHeader'),
      question: item.title || t('ask.defaultConfirmQuestion'),
      options: spec?.options ?? [],
      multi_select: Boolean(spec?.multi_select),
      allow_free_text: spec?.allow_free_text ?? true,
      compare: spec?.compare,
      attachments: spec?.attachments,
    },
  ]
}

/**
 * 统一合并选项上的单对象 preview 与多对象 previews 数组。
 */
export function getEffectiveOptionPreviews(option: AskOption | null | undefined): MediaAsset[] {
  if (!option) {
    return []
  }
  if (option.previews && option.previews.length > 0) {
    return option.previews
  }
  if (option.preview) {
    return [option.preview]
  }
  return []
}

/**
 * 判断一条待审 Ask 是否适合在居中置顶弹窗中直接交互作答：
 * 所有 pending 状态的 Ask（单题单选、多选、1..N 连问、带轻量预览）均可在弹窗内直接作答；
 * 复杂大图并排/卷帘对比可随时从弹窗带草稿无缝切入主窗。
 */
export function canAnswerAskInPopup(item: Item | null | undefined): boolean {
  return Boolean(item && item.kind === 'ask' && item.status === 'pending')
}

/**
 * 判断某道题目（及可选整卡级媒体）是否包含富媒体预览、对比块或混合附件。
 */
export function questionHasRichMedia(
  q: AskQuestion,
  cardAttachments?: MediaAsset[],
  cardCompare?: AskCompare,
): boolean {
  if (q.compare?.before || q.compare?.after) {
    return true
  }
  if (q.attachments && q.attachments.length > 0) {
    return true
  }
  if (cardCompare?.before || cardCompare?.after) {
    return true
  }
  if (cardAttachments && cardAttachments.length > 0) {
    return true
  }
  return (q.options ?? []).some((opt) => getEffectiveOptionPreviews(opt).length > 0)
}

/**
 * 判断某道题目是否具备至少 2 个可视化选项预览，从而可一键切入 CompareStage 并排/卷帘对比。
 */
export function countComparableOptionPreviews(q: AskQuestion): number {
  return (q.options ?? []).filter((opt) => getEffectiveOptionPreviews(opt).length > 0).length
}

/**
 * 将 MediaAsset 转换为 CompareStage 兼容的 Candidate 结构（供改前/改后对比与多选项并排对比直接复用）。
 */
export function mediaAssetToCandidate(
  asset: MediaAsset,
  id: string,
  fallbackLabel: string,
  extraNote?: string,
): Candidate {
  const refType = asset.ref_type ?? (asset.content ? 'inline' : 'url')
  const ref = refType === 'inline' ? (asset.content ?? '') : (asset.ref ?? '')
  return {
    id,
    label: (asset.label || fallbackLabel || id).trim(),
    ref_type: refType,
    ref,
    asset_id: asset.asset_id,
    note: extraNote || asset.label || undefined,
  }
}

/**
 * 将当前题目的多选项富媒体预览映射为 CompareStage 候选列表（candidate.id 严格等于 option.key，
 * 以便用户在对比台选定胜出项后直接回填该题答案）。
 */
export function buildOptionCompareCandidates(q: AskQuestion): Candidate[] {
  const out: Candidate[] = []
  for (const opt of q.options ?? []) {
    const previews = getEffectiveOptionPreviews(opt)
    if (previews.length === 0) {
      continue
    }
    const primary = previews[0]
    out.push(mediaAssetToCandidate(primary, opt.key, opt.label, opt.desc || primary.label))
  }
  return out
}

/**
 * 将改前 / 改后 AskCompare 映射为 2 项 Candidate 列表，直接复用 CompareStage 的并排与卷帘 Wipe 能力。
 */
export function buildBeforeAfterCandidates(
  compare: { before?: MediaAsset; after?: MediaAsset } | null | undefined,
): Candidate[] {
  if (!compare) {
    return []
  }
  const out: Candidate[] = []
  if (compare.before) {
    out.push(mediaAssetToCandidate(compare.before, 'before', t('ask.compareBefore')))
  }
  if (compare.after) {
    out.push(mediaAssetToCandidate(compare.after, 'after', t('ask.compareAfter')))
  }
  return out
}

/**
 * 初始化当前 Ask 的作答草稿与题号游标：
 * - 若条目已终态：还原 feedback.answers / feedback.selected_options；
 * - 若存在服务端持久化草稿 item.draft（如从桌面弹窗切主窗接力）：原样恢复全部已答项与题号；
 * - 否则初始化为空作答，由用户主动点选或按 Enter 确认。
 */
export function initAskSessionState(item: Item): {
  questions: AskQuestion[]
  answers: AskAnswersMap
  currentIndex: number
} {
  const questions = getEffectiveAskQuestions(item)
  const answers: AskAnswersMap = {}
  for (const q of questions) {
    answers[q.id] = { selected: [], note: '', attachments: [] }
  }

  let currentIndex = 0
  if (item.status !== 'pending' && item.feedback) {
    const fb = item.feedback
    if (fb.answers) {
      let hasPerQuestionAnnotations = false
      for (const q of questions) {
        const saved = fb.answers[q.id]
        if (saved) {
          const savedAnns =
            saved.annotations && saved.annotations.length > 0
              ? reindexAnnotationsByAsset(saved.annotations)
              : undefined
          if (savedAnns) {
            hasPerQuestionAnnotations = true
          }
          answers[q.id] = {
            selected: [...(saved.selected ?? [])],
            note: saved.note ?? '',
            attachments: [...(saved.attachments ?? [])],
            ...(savedAnns ? { annotations: savedAnns } : {}),
          }
        }
      }
      if (!hasPerQuestionAnnotations && fb.annotations?.length && questions.length > 0) {
        answers[questions[0].id] = {
          ...answers[questions[0].id],
          annotations: reindexAnnotationsByAsset(fb.annotations),
        }
      }
    } else if (fb.annotations?.length && questions.length > 0) {
      answers[questions[0].id] = {
        ...answers[questions[0].id],
        annotations: reindexAnnotationsByAsset(fb.annotations),
      }
    }
  } else if (item.draft) {
    let hasPerQuestionAnnotations = false
    if (item.draft.answers) {
      for (const q of questions) {
        const saved = item.draft.answers[q.id]
        if (saved) {
          const savedAnns =
            saved.annotations && saved.annotations.length > 0
              ? reindexAnnotationsByAsset(saved.annotations)
              : undefined
          if (savedAnns) {
            hasPerQuestionAnnotations = true
          }
          answers[q.id] = {
            selected: [...(saved.selected ?? [])],
            note: saved.note ?? '',
            attachments: [...(saved.attachments ?? [])],
            ...(savedAnns ? { annotations: savedAnns } : {}),
          }
        }
      }
    }
    if (!hasPerQuestionAnnotations && item.draft.annotations?.length && questions.length > 0) {
      answers[questions[0].id] = {
        ...answers[questions[0].id],
        annotations: reindexAnnotationsByAsset(item.draft.annotations),
      }
    }
    if (typeof item.draft.current_index === 'number' && questions.length > 0) {
      currentIndex = Math.max(
        0,
        Math.min(questions.length - 1, Math.floor(item.draft.current_index)),
      )
    }
  }

  return { questions, answers, currentIndex }
}

/**
 * 格式化多题连问顶部题签文字，避免出现「1. 问题 1」「2. Q2 布局」这类重复序号导致题签过长换行：
 * - 若 header 本身已带序号前缀（如 `问题 1`、`Q1`、`1. 布局`、`第1题`），直接返回原样；
 * - 若仅剩裸 ID（如 `q1`），规范化为 `Q1`；
 * - 否则拼接 `${index + 1}. ${raw}`。
 */
export function formatQuestionPillLabel(
  header: string | undefined,
  id: string,
  index: number,
): string {
  const n = index + 1
  const raw = (header ?? '').trim() || id.trim()
  if (!raw) {
    return `Q${n}`
  }
  if (/^q\d+$/i.test(raw)) {
    return raw.toUpperCase()
  }
  // 识别常见中英文题号前缀（1. / Q1 / 问题 1 / 第 1 题 / Question 1），避免重复拼接题号
  const alreadyNumbered = new RegExp(
    `^(?:${n}\\s*[.\\u3001:\\uFF1A\\-]|Q\\s*${n}\\b|Question\\s*${n}\\b|\\u95EE\\u9898\\s*${n}(?:$|\\s|[\\u00B7:\\uFF1A\\-])|\\u7B2C\\s*${n}\\s*\\u9898)`,
    'i',
  )
  if (alreadyNumbered.test(raw) || raw === String(n)) {
    return raw
  }
  return `${n}. ${raw}`
}

export function isQuestionAnswered(ans: AskAnswerDraft | undefined): boolean {
  if (!ans) {
    return false
  }
  return (
    ans.selected.length > 0 ||
    ans.note.trim().length > 0 ||
    (ans.attachments?.length ?? 0) > 0 ||
    (ans.annotations?.length ?? 0) > 0
  )
}

/** 按题目顺序统计作答进度，缺失项保留原始下标，供确认和返回定位共用。 */
export function getAskProgress(questions: AskQuestion[], answers: AskAnswersMap) {
  const missing: number[] = []
  questions.forEach((q, index) => {
    if (!isQuestionAnswered(answers[q.id])) {
      missing.push(index)
    }
  })
  return { answered: questions.length - missing.length, missing }
}

export function countAnsweredQuestions(questions: AskQuestion[], answers: AskAnswersMap): number {
  return getAskProgress(questions, answers).answered
}

/**
 * 构造发送给服务端 /api/items/{id}/draft 的精简草稿载荷（供弹窗切主窗无缝接力）。
 */
export function buildAskDraftPayload(
  questions: AskQuestion[],
  answers: AskAnswersMap,
  currentIndex: number,
): AskDraft {
  const mapped: Record<string, QuestionAnswer> = {}
  const allAnnotations: ImageAnnotation[] = []
  for (const q of questions) {
    const a = answers[q.id]
    if (!a) {
      continue
    }
    const note = a.note.trim()
    const atts = a.attachments ?? []
    const anns =
      a.annotations && a.annotations.length > 0 ? reindexAnnotationsByAsset(a.annotations) : []
    if (a.selected.length > 0 || note || atts.length > 0 || anns.length > 0) {
      mapped[q.id] = {
        ...(a.selected.length > 0 ? { selected: [...a.selected] } : {}),
        ...(note ? { note } : {}),
        ...(atts.length > 0 ? { attachments: [...atts] } : {}),
        ...(anns.length > 0 ? { annotations: anns } : {}),
      }
      if (anns.length > 0) {
        allAnnotations.push(...anns)
      }
    }
  }
  return {
    answers: mapped,
    current_index: currentIndex,
    ...(allAnnotations.length > 0
      ? { annotations: reindexAnnotationsByAsset(allAnnotations) }
      : {}),
  }
}

/**
 * 构造 Ask 卡片的结构化回执：逐题选项/备注/附件统一保存在 answers 中，不再冗余复制到顶层字段。
 */
export function buildAskFeedbackPayload(
  questions: AskQuestion[],
  answers: AskAnswersMap,
  decision: Exclude<ItemStatus, 'pending'> = 'answered',
  extraComment?: string,
): Feedback {
  const normalizedAnswers: Record<string, QuestionAnswer> = {}
  const allAnnotations: ImageAnnotation[] = []

  for (const q of questions) {
    const a = answers[q.id] ?? { selected: [], note: '', attachments: [] }
    const trimmedNote = a.note.trim()
    const atts = a.attachments ?? []
    const anns =
      a.annotations && a.annotations.length > 0 ? reindexAnnotationsByAsset(a.annotations) : []
    normalizedAnswers[q.id] = {
      ...(a.selected.length > 0 ? { selected: [...a.selected] } : {}),
      ...(trimmedNote ? { note: trimmedNote } : {}),
      ...(atts.length > 0 ? { attachments: [...atts] } : {}),
      ...(anns.length > 0 ? { annotations: anns } : {}),
    }
    if (anns.length > 0) {
      allAnnotations.push(...anns)
    }
  }

  const trimmedExtra = extraComment?.trim()

  return {
    decision,
    answered_by: 'human',
    ...(questions.length > 0 ? { answers: normalizedAnswers } : {}),
    ...(allAnnotations.length > 0
      ? { annotations: reindexAnnotationsByAsset(allAnnotations) }
      : {}),
    ...(trimmedExtra ? { comment: trimmedExtra } : {}),
  }
}

/**
 * 提取回执的单行摘要文本：整合顶层 comment（如产物评审批注或默认回执说明）与 Ask 逐题 note，
 * 避免 Ask 回执把 note 重复写入 comment 后在历史列表或关联任务区显示为空。
 */
export function formatFeedbackSummary(fb: Feedback | undefined): string {
  if (!fb) {
    return ''
  }
  const parts: string[] = []
  const topComment = fb.comment?.trim()
  if (topComment) {
    parts.push(topComment)
  }
  if (fb.answers) {
    const entries = Object.entries(fb.answers)
    for (const [qId, ans] of entries) {
      const note = ans?.note?.trim()
      if (note) {
        parts.push(entries.length > 1 ? `[${qId}] ${note}` : note)
      }
    }
  }
  return parts.join(' · ')
}

/**
 * 计算选项列表中键盘方向键 ↑/↓ 循环切换后的焦点索引。
 */
export function stepOptionFocusIndex(current: number, delta: 1 | -1, total: number): number {
  if (total <= 0) {
    return -1
  }
  if (current < 0 || current >= total) {
    return delta > 0 ? 0 : total - 1
  }
  return (current + delta + total) % total
}

export interface PointerCoord {
  x: number
  y: number
}

/**
 * 判断鼠标指针是否发生了超过阈值的真实位移（默认 4px 曼哈顿距离）。
 * 用于防止键盘 ↑/↓ 导航或 DOM 重建/列表滚动时，静止停在选项上的鼠标伪触发 hover 抢走焦点。
 */
export function hasRealPointerMove(
  prev: PointerCoord | null,
  next: PointerCoord,
  thresholdPx = 4,
): boolean {
  if (!prev) {
    return false
  }
  return Math.abs(next.x - prev.x) + Math.abs(next.y - prev.y) >= thresholdPx
}

/**
 * 将剩余毫秒数格式化为温和清晰的 MM:SS 倒计时文本。
 */
export function formatTimeoutClock(remainingMs: number): string {
  const totalSec = Math.max(0, Math.ceil(remainingMs / 1000))
  const m = Math.floor(totalSec / 60)
  const s = totalSec % 60
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
}

/**
 * 动态生成逐题 Note 输入框的引导提示语：选中选项后自动点名所选项。
 */
export function buildNotePlaceholder(q: AskQuestion, ans: AskAnswerDraft | undefined): string {
  const selected = ans?.selected ?? []
  if (selected.length > 0) {
    const labels = (q.options ?? []).filter((o) => selected.includes(o.key)).map((o) => o.label)
    if (labels.length > 0) {
      return t('ask.notePlaceholderSelected', { labels: labels.join(' + ') })
    }
  }
  return t('ask.notePlaceholderDefault')
}

/**
 * 返回统一的状态标签与视觉语义色（覆盖新增的 discuss 与 timeout_auto 终态）。
 */
export function itemStatusMeta(status: ItemStatus): {
  label: string
  bg: string
  fg: string
} {
  switch (status) {
    case 'pending':
      return {
        label: t('ask.status.pending'),
        bg: 'var(--askify-warning-bg)',
        fg: 'var(--askify-warning)',
      }
    case 'approved':
      return {
        label: t('ask.status.approved'),
        bg: 'var(--askify-positive-bg)',
        fg: 'var(--askify-positive)',
      }
    case 'answered':
      return {
        label: t('ask.status.answered'),
        bg: 'var(--askify-positive-bg)',
        fg: 'var(--askify-positive)',
      }
    case 'changes_requested':
      return {
        label: t('ask.status.changes_requested'),
        bg: 'var(--askify-negative-bg)',
        fg: 'var(--askify-negative)',
      }
    case 'discuss':
      return {
        label: t('ask.status.discuss'),
        bg: 'var(--askify-warning-bg)',
        fg: 'var(--askify-warning)',
      }
    case 'timeout_auto':
      return {
        label: t('ask.status.timeout_auto'),
        bg: 'var(--askify-accent-soft)',
        fg: 'var(--askify-accent)',
      }
    case 'dismissed':
      return {
        label: t('ask.status.dismissed'),
        bg: 'var(--askify-raised)',
        fg: 'var(--askify-muted)',
      }
  }
}

/**
 * 按整组所有题目中信息密度最高的那道题计算桌面弹窗的稳定目标宽度（单位 px）：
 * - 短单题（无长摘要、无选项说明、无富媒体）：紧凑的 540px，不显空旷；
 * - 常规提问 / 带选项说明 / 多题连问：接近主窗 AskCard 的 640px，确保文字与选项完整舒展；
 * - 含较长题干、多选项或富媒体预览条：适度放宽至 672px（与主窗 max-w-2xl 一致，不超上限）。
 * 多题连问统一采用整组最大宽度固定下来，切题绝不忽宽忽窄。
 */
export function computePreferredPopupWidth(
  questions: AskQuestion[],
  item: Item | null | undefined,
  fontScale = 100,
): number {
  const scaleFactor = Math.max(0.9, Math.min(1.3, fontScale / 100))
  let baseWidth = 540

  const titleLen = (item?.title ?? '').trim().length
  const summaryLen = (item?.summary ?? '').trim().length
  if (titleLen > 24 || summaryLen > 40 || questions.length > 1) {
    baseWidth = Math.max(baseWidth, 620)
  }

  for (const q of questions) {
    const qLen = (q.question ?? '').trim().length
    const opts = q.options ?? []
    const hasDesc = opts.some((o) => (o.desc ?? '').trim().length > 0)
    const maxOptLen = opts.reduce(
      (max, o) => Math.max(max, (o.label ?? '').length + (o.desc ?? '').length),
      0,
    )
    const hasMedia = questionHasRichMedia(q, item?.ask?.attachments, item?.ask?.compare)

    if (qLen > 28 || hasDesc || opts.length >= 3) {
      baseWidth = Math.max(baseWidth, 640)
    }
    if (hasMedia || maxOptLen > 38 || opts.length >= 4) {
      baseWidth = Math.max(baseWidth, 672)
    }
  }

  return Math.min(
    700,
    Math.round(baseWidth * (scaleFactor > 1.05 ? Math.min(1.12, scaleFactor) : 1)),
  )
}

export function mediaKindBadgeLabel(kind?: string): string {
  switch ((kind ?? '').toLowerCase()) {
    case 'image':
      return t('ask.mediaKind.image')
    case 'html':
      return t('ask.mediaKind.html')
    case 'markdown':
      return 'Markdown'
    case 'code':
      return t('ask.mediaKind.code')
    case 'pdf':
      return 'PDF'
    case 'table':
      return t('ask.mediaKind.table')
    case 'office':
      return t('ask.mediaKind.office')
    case 'video':
      return t('ask.mediaKind.video')
    case 'audio':
      return t('ask.mediaKind.audio')
    case 'model':
      return t('ask.mediaKind.model')
    case 'url':
      return t('ask.mediaKind.url')
    default:
      return t('ask.mediaKind.file')
  }
}
