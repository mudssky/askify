import { t } from '../i18n'
import { APP_NAME } from './brand'
import { isCodeFileHint } from './sourcePreview'
import type {
  Candidate,
  CompareViewMode,
  DesktopPopupKind,
  Item,
  ItemPriority,
  ModeConfig,
  QueueConfig,
  SubmitShortcut,
  ThemeName,
} from './types'

export type StageMode = 'ask' | 'single' | 'pair' | 'multi'

export type CandidateMediaKind = 'image' | 'iframe' | 'markdown' | 'code'

export type InitialTab = 'workbench' | 'history' | 'artifacts' | 'workspaces' | 'settings'

export interface RuntimeEmbedEnv {
  embed: boolean
  popupKind: DesktopPopupKind | null
  popupId: string | null
  initialItemId: string | null
  initialTheme: ThemeName | null
  initialTab: InitialTab | null
}

const PRIORITY_WEIGHT: Record<ItemPriority, number> = {
  urgent: 3,
  high: 2,
  normal: 1,
  low: 0,
}

export const DEFAULT_MODE_CONFIG: ModeConfig = {
  default_mode: 'manual',
  project_modes: {},
  get auto_reply() {
    return t('workbench.defaultAutoReply')
  },
  auto_pick_recommended: true,
  queue: {
    order: 'priority_fifo',
    auto_advance: true,
    boost_escalated: true,
    boost_ask: true,
    project_priorities: {},
  },
}

/**
 * 解析 URL 查询参数中的嵌入模式（?embed=1）、桌面浮窗参数（?kind=...&id=...）、直达条目（?item=...）与皮肤预设（?theme=...）。
 */
export function parseRuntimeEnv(search: string): RuntimeEmbedEnv {
  const params = new URLSearchParams(search)
  const embedRaw = (params.get('embed') ?? '').toLowerCase()
  const embed = embedRaw === '1' || embedRaw === 'true'
  const kindRaw = (params.get('kind') ?? '').toLowerCase()
  let popupKind: DesktopPopupKind | null = null
  if (kindRaw === 'item' || kindRaw === 'notice' || kindRaw === 'test') {
    popupKind = kindRaw
  }
  const popupId = params.get('id')?.trim() || null
  const initialItemId = params.get('item')?.trim() || null
  const themeRaw = (params.get('theme') ?? '').toLowerCase()
  let initialTheme: ThemeName | null = null
  if (themeRaw === 'sheet' || themeRaw === 'sepia' || themeRaw === 'darkroom') {
    initialTheme = themeRaw
  }
  const tabRaw = (params.get('tab') ?? '').toLowerCase()
  let initialTab: InitialTab | null = null
  if (
    tabRaw === 'workbench' ||
    tabRaw === 'history' ||
    tabRaw === 'artifacts' ||
    tabRaw === 'workspaces' ||
    tabRaw === 'settings'
  ) {
    initialTab = tabRaw
  }
  return { embed, popupKind, popupId, initialItemId, initialTheme, initialTab }
}

/**
 * 将数字键 `'1'..'9'` 映射为 0-based 选项索引；越界或非数字键返回 -1。
 */
export function resolveNumericShortcutIndex(key: string, optionCount: number): number {
  if (optionCount <= 0 || key.length !== 1) {
    return -1
  }
  const code = key.charCodeAt(0)
  if (code < 49 || code > 57) {
    return -1
  }
  const idx = code - 49
  return idx < optionCount ? idx : -1
}

/**
 * 校验外部跳转链接仅允许安全的 http(s) 协议。
 */
export function isSafeExternalUrl(raw?: string | null): boolean {
  const trimmed = (raw ?? '').trim()
  if (!trimmed) {
    return false
  }
  try {
    const u = new URL(trimmed)
    return u.protocol === 'http:' || u.protocol === 'https:'
  } catch {
    return false
  }
}

/**
 * 按条目类型与候选数量 N 自动判定工作台形态，不堆砌多余控件：
 * - kind == 'ask' => 提问卡片
 * - candidates <= 1 => 单产物纯净展示
 * - candidates == 2 => 双项对照（并排/卷帘）
 * - candidates >= 3 => 多方案海选（5 种视图切换）
 */
export function detectStageMode(item: Item): StageMode {
  if (item.kind === 'ask') {
    return 'ask'
  }
  const count = item.candidates?.length ?? 0
  if (count <= 1) {
    return 'single'
  }
  if (count === 2) {
    return 'pair'
  }
  return 'multi'
}

/**
 * 依据候选数量返回默认对比视图：2 项默认进入并排/卷帘 PK，3 项及以上默认网格海选。
 */
export function defaultCompareViewForItem(item: Item): CompareViewMode {
  const count = item.candidates?.length ?? 0
  if (count === 2) {
    return 'pk'
  }
  return 'grid'
}

/**
 * 推断单个候选物的实际渲染形态（图片 / 交互式 iframe / Markdown 文本）。
 */
export function inferCandidateMediaKind(item: Item, candidate: Candidate): CandidateMediaKind {
  if (candidate.ref_type === 'inline') {
    return 'markdown'
  }
  if (candidate.ref_type === 'blob') {
    const blobId = candidate.asset_id || candidate.ref
    if (blobId.startsWith('d-')) {
      return 'iframe'
    }
    const hint = `${candidate.note ?? ''} ${candidate.label ?? ''}`.toLowerCase()
    if (/\.(png|jpe?g|gif|webp|avif|svg|bmp|ico)\b/.test(hint)) {
      return 'image'
    }
    if (isCodeFileHint(hint)) {
      return 'code'
    }
    if (/\.(md|markdown|txt|log)\b/.test(hint)) {
      return 'markdown'
    }
    if (/\.(html?|xhtml)\b/.test(hint)) {
      return 'iframe'
    }
    if (item.kind === 'markdown') {
      return 'markdown'
    }
    if (item.kind === 'prototype') {
      return 'iframe'
    }
    return 'image'
  }
  const refLower = candidate.ref.toLowerCase().split('?')[0].split('#')[0]
  if (/\.(png|jpe?g|gif|webp|avif|svg|bmp|ico)$/.test(refLower)) {
    return 'image'
  }
  if (isCodeFileHint(refLower)) {
    return 'code'
  }
  if (/\.(md|markdown|txt|log)$/.test(refLower)) {
    return 'markdown'
  }
  if (candidate.ref_type === 'url' || /\.(html?|xhtml)$/.test(refLower)) {
    return 'iframe'
  }
  if (item.kind === 'markdown') {
    return 'markdown'
  }
  if (item.kind === 'prototype') {
    return 'iframe'
  }
  return 'image'
}

function effectiveWeight(item: Item, queue: QueueConfig): number {
  const prio: ItemPriority = item.priority ?? 'normal'
  let weight = PRIORITY_WEIGHT[prio] ?? 1
  if (queue.boost_escalated && item.escalated) {
    weight += 10
  }
  return weight
}

function compareCreatedAsc(a: Item, b: Item): number {
  const ta = Date.parse(a.created_at) || 0
  const tb = Date.parse(b.created_at) || 0
  if (ta !== tb) {
    return ta - tb
  }
  return a.id.localeCompare(b.id)
}

function compareUpdatedDesc(a: Item, b: Item): number {
  const ta = Date.parse(a.updated_at || a.created_at) || 0
  const tb = Date.parse(b.updated_at || b.created_at) || 0
  if (ta !== tb) {
    return tb - ta
  }
  return b.id.localeCompare(a.id)
}

/**
 * 与 Go Store.SortItems 保持 100% 一致的队列排序逻辑，支持 SSE 实时插入后无需重拉全量列表。
 */
export function sortItemsByQueue(items: readonly Item[], queue: QueueConfig): Item[] {
  const copy = [...items]
  copy.sort((a, b) => {
    const aPending = a.status === 'pending'
    const bPending = b.status === 'pending'
    if (aPending !== bPending) {
      return aPending ? -1 : 1
    }
    if (!aPending && !bPending) {
      return compareUpdatedDesc(a, b)
    }

    switch (queue.order) {
      case 'priority_fifo':
      case 'priority_lifo': {
        const wa = effectiveWeight(a, queue)
        const wb = effectiveWeight(b, queue)
        if (wa !== wb) {
          return wb - wa
        }
        return queue.order === 'priority_fifo' ? compareCreatedAsc(a, b) : -compareCreatedAsc(a, b)
      }
      case 'fifo':
        return compareCreatedAsc(a, b)
      case 'lifo':
        return -compareCreatedAsc(a, b)
      default:
        return compareCreatedAsc(a, b)
    }
  })
  return copy
}

/**
 * 将 SSE 推送的单条 Item 合并进本地列表并按队列规则重排。
 */
export function upsertItem(items: readonly Item[], incoming: Item, queue: QueueConfig): Item[] {
  const idx = items.findIndex((it) => it.id === incoming.id)
  const next =
    idx >= 0 ? items.map((it) => (it.id === incoming.id ? incoming : it)) : [...items, incoming]
  return sortItemsByQueue(next, queue)
}

/**
 * 提交当前条目的决策后，根据 auto_advance 策略决定下一个应聚焦的条目 ID：
 * - 开启自动推进时，若还有待审条目则跳到下一条；若队列已全部清零则返回 null，进入「全部已清零」态；
 * - 关闭自动推进时，停留在当前刚处理的条目。
 */
export function selectNextItemAfterDecision(
  sortedItems: readonly Item[],
  decidedId: string,
  autoAdvance: boolean,
): string | null {
  if (!autoAdvance) {
    return decidedId
  }
  const nextPending = sortedItems.find((it) => it.id !== decidedId && it.status === 'pending')
  return nextPending ? nextPending.id : null
}

export interface KeyEventLike {
  key: string
  ctrlKey: boolean
  metaKey: boolean
  shiftKey: boolean
  altKey: boolean
  isComposing?: boolean
}

export type ShortcutAction = 'approve' | 'reject' | null

/**
 * 统一判定输入框内的提交快捷键（严格忽略中文输入法选词中的 isComposing 回车）：
 * - ctrl_enter 模式（默认防误触）：Ctrl/⌘ + Enter 通过；Ctrl/⌘ + Shift + Enter 打回修改；Enter 换行；
 * - enter 模式（高频极速连审）：Enter 直接通过；Shift + Enter 换行；Ctrl/⌘ + Shift + Enter 打回修改。
 */
export function matchSubmitShortcut(ev: KeyEventLike, mode: SubmitShortcut): ShortcutAction {
  if (ev.isComposing || ev.key !== 'Enter') {
    return null
  }
  const mod = ev.ctrlKey || ev.metaKey
  if (mod && ev.shiftKey) {
    return 'reject'
  }
  if (mode === 'ctrl_enter') {
    if (mod && !ev.shiftKey && !ev.altKey) {
      return 'approve'
    }
    return null
  }
  // enter 极速模式：裸 Enter 或 Ctrl/⌘+Enter 均提交通过，Shift+Enter 留给换行
  if (!ev.shiftKey && !ev.altKey) {
    return 'approve'
  }
  return null
}

/**
 * 当新 pending 条目通过 SSE 到达时，决定是否自动切换焦点：
 * - 若用户当前没有选中条目，或当前正在看已完成的历史条目，自动聚焦新条目；
 * - 若用户正在审阅某个 pending 条目或正在输入批注，绝不打断焦点，改为静默入队+轻提示。
 */
export function shouldAutoFocusIncoming(
  currentItem: Item | undefined,
  isComposingFeedback: boolean,
): boolean {
  if (isComposingFeedback) {
    return false
  }
  if (!currentItem) {
    return true
  }
  return currentItem.status !== 'pending'
}

/**
 * 按状态和关键词筛选队列列表。
 */
export function filterQueueItems(
  items: readonly Item[],
  statusFilter: 'pending' | 'done' | 'all',
  projectFilter: string,
): Item[] {
  return items.filter((it) => {
    if (statusFilter === 'pending' && it.status !== 'pending') {
      return false
    }
    if (statusFilter === 'done' && it.status === 'pending') {
      return false
    }
    if (projectFilter && it.project !== projectFilter) {
      return false
    }
    return true
  })
}

/**
 * 生成面向非阻塞场景的一键复制结构化回执指令。
 */
export function buildCopyableDirective(item: Item): string {
  const fb = item.feedback
  if (!fb) {
    return t('workbench.pendingDirective', { app: APP_NAME, id: item.id, title: item.title })
  }
  const decisionText = `${fb.decision}${fb.answered_by ? ` (by ${fb.answered_by})` : ''}`
  const parts = [
    t('workbench.receiptHeader', { app: APP_NAME, id: item.id, title: item.title }),
    t('workbench.receiptDecision', { decision: decisionText }),
  ]
  if (fb.winner) {
    const label = item.candidates?.find((c) => c.id === fb.winner)?.label ?? fb.winner
    parts.push(t('workbench.receiptWinner', { label, id: fb.winner }))
  }
  if (fb.answers) {
    const entries = Object.entries(fb.answers)
    const selectedParts: string[] = []
    const noteParts: string[] = []
    for (const [qId, ans] of entries) {
      if (ans?.selected && ans.selected.length > 0) {
        selectedParts.push(
          entries.length > 1 ? `${qId}: ${ans.selected.join(', ')}` : ans.selected.join(', '),
        )
      }
      const note = ans?.note?.trim()
      if (note) {
        noteParts.push(entries.length > 1 ? `[${qId}] ${note}` : note)
      }
    }
    if (selectedParts.length > 0) {
      parts.push(t('workbench.receiptSelected', { options: selectedParts.join('; ') }))
    }
    if (noteParts.length > 0) {
      parts.push(t('workbench.receiptComment', { comment: noteParts.join(' | ') }))
    }
  }
  if (fb.eliminated && fb.eliminated.length > 0) {
    parts.push(t('workbench.receiptEliminated', { ids: fb.eliminated.join(', ') }))
  }
  if (fb.comment) {
    parts.push(t('workbench.receiptComment', { comment: fb.comment }))
  }
  if (fb.data && Object.keys(fb.data).length > 0) {
    parts.push(t('workbench.receiptData', { data: JSON.stringify(fb.data) }))
  }
  return parts.join('\n')
}
