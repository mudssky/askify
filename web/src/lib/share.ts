import { encode } from 'uqr'
import type { Item, ItemKind, QuestionAnswer } from './types'

export type ShareTargetKind = 'ask' | 'artifact' | 'compare' | 'task'
export type ShareMode = 'vote' | 'signoff' | 'view'
export type ShareShell = 'frameless' | 'slim'

/**
 * 判断待审 Ask 条目是否允许创建「征集投票」或「拍板」互动分享链接：
 * 仅当条目仍处于 pending 且包含至少 2 个可选项（单题选项、多题中任一题选项或候选方案）时允许；
 * 纯自由文本、单选项以及已终态条目统一收敛为只读复盘。
 */
export function isAskItemVotable(
  item?: Pick<Item, 'status' | 'ask' | 'candidates'> | null,
): boolean {
  if (item?.status !== 'pending') {
    return false
  }
  if ((item.candidates?.length ?? 0) >= 2) {
    return true
  }
  const ask = item.ask
  if (!ask) {
    return false
  }
  if ((ask.options?.length ?? 0) >= 2) {
    return true
  }
  return (ask.questions ?? []).some((q) => (q.options?.length ?? 0) >= 2)
}

export interface ShareDeviceBucket {
  label: string
  count: number
  percent: number
}

export interface ShareLinkAnalytics {
  share_id: string
  pv: number
  uv: number
  vote_count: number
  conversion_rate: number
  mobile_visits: number
  desktop_visits: number
  top_clients?: ShareDeviceBucket[]
  last_visited_at?: string
}

export interface ShareCenterOverview {
  total_links: number
  active_links: number
  total_pv: number
  total_uv: number
  total_votes: number
  mobile_percent: number
  desktop_percent: number
  client_distribution?: ShareDeviceBucket[]
}

export interface ShareVisitRecord {
  id: string
  share_id: string
  visitor_fp_hash: string
  ua_summary?: string
  device_class: 'mobile' | 'desktop' | string
  visited_at: string
}

export interface ShareLinkRecord {
  id: string
  short_code: string
  target_kind: ShareTargetKind
  target_id: string
  title?: string
  compare_artifact_ids?: string[]
  include_decision?: boolean
  mode: ShareMode
  shell?: ShareShell
  signoff_label?: string
  has_passcode: boolean
  max_visits: number
  visit_count: number
  one_time_lock: boolean
  delegate_decision: boolean
  allow_revote: boolean
  show_results_before_vote: boolean
  expires_at?: string
  revoked_at?: string
  locked_at?: string
  created_at: string
  updated_at: string
  share_url: string
  direct_url?: string
  passcode?: string
  target_title?: string
  status?: string
  analytics?: ShareLinkAnalytics
}

export interface CreateShareLinkPayload {
  target_kind?: ShareTargetKind
  target_id?: string
  title?: string
  compare_artifact_ids?: string[]
  include_decision?: boolean
  mode?: ShareMode
  shell?: ShareShell
  signoff_label?: string
  passcode?: string
  auto_passcode?: boolean
  max_visits?: number
  ttl_seconds?: number
  one_time_lock?: boolean
  delegate_decision?: boolean
  allow_revote?: boolean
  show_results_before_vote?: boolean
}

export interface ShareOptionStat {
  key: string
  label: string
  count: number
  percent: number
}

export interface ShareQuestionStat {
  question_id: string
  question: string
  total_votes: number
  options: ShareOptionStat[]
}

export interface ShareSignoffRecord {
  vote_id: string
  share_id: string
  signoff_label?: string
  actor_label: string
  device_alias?: string
  answers?: Record<string, QuestionAnswer>
  selected_text?: string
  note?: string
  delegated: boolean
  decided_at: string
}

export interface ShareVoteSummary {
  item_id: string
  total_votes: number
  notes_count: number
  total_visits: number
  active_links: number
  questions: ShareQuestionStat[]
  latest_signoff?: ShareSignoffRecord
}

export interface ShareVoteRecord {
  id: string
  share_id: string
  item_id: string
  device_fp_hash?: string
  device_short_id?: string
  device_alias?: string
  voter_label?: string
  role: 'voter' | 'signoff' | string
  answers?: Record<string, QuestionAnswer>
  note?: string
  ua_summary?: string
  revote_count: number
  created_at: string
  updated_at: string
}

export interface PublicShareMeta {
  short_code: string
  target_kind: ShareTargetKind
  mode: ShareMode
  shell?: ShareShell
  signoff_label?: string
  has_passcode: boolean
  unlocked: boolean
  inactive_reason?: string
  one_time_lock: boolean
  delegate_decision: boolean
  allow_revote: boolean
  show_results_before_vote: boolean
  max_visits: number
  visit_count: number
  remaining_visits: number
  expires_at?: string
}

export interface PublicMediaAsset {
  asset_id: string
  kind: string
  label?: string
  mime?: string
  url?: string
  content?: string
}

export interface PublicAskOption {
  key: string
  label: string
  desc?: string
  recommended?: boolean
  previews?: PublicMediaAsset[]
}

export interface PublicAskCompare {
  before?: PublicMediaAsset
  after?: PublicMediaAsset
}

export interface PublicAskQuestion {
  id: string
  header?: string
  question: string
  multi_select?: boolean
  allow_free_text: boolean
  options?: PublicAskOption[]
  attachments?: PublicMediaAsset[]
  compare?: PublicAskCompare
}

export interface PublicCandidate {
  id: string
  label: string
  kind: string
  url?: string
  content?: string
  note?: string
}

export interface PublicDecisionRecap {
  status: string
  winner?: string
  winner_label?: string
  comment?: string
  answers?: Record<string, QuestionAnswer>
  decided_at?: string
}

export interface PublicShareItem {
  id: string
  kind: ItemKind
  status?: string
  title: string
  summary?: string
  questions?: PublicAskQuestion[]
  candidates?: PublicCandidate[]
  attachments?: PublicMediaAsset[]
  compare?: PublicAskCompare
  decision?: PublicDecisionRecap
}

export interface PublicShareArtifact {
  id: string
  title: string
  description?: string
  kind: string
  filename?: string
  mime?: string
  size?: number
  tags?: string[]
  created_at: string
  media: PublicMediaAsset
}

export interface PublicShareCompareBundle {
  title: string
  items: PublicShareArtifact[]
}

export interface PublicTaskDoc {
  path: string
  title: string
  content: string
  updated_at?: string
}

export interface PublicTaskAskNode {
  item: PublicShareItem
  summary?: ShareVoteSummary
  my_vote?: ShareVoteRecord
}

export interface PublicShareTask {
  id: string
  title: string
  status: string
  priority?: string
  description?: string
  roadmap?: string
  milestone?: string
  labels?: string[]
  docs?: PublicTaskDoc[]
  artifacts?: PublicShareArtifact[]
  asks?: PublicTaskAskNode[]
}

export interface PublicSharePayload {
  share: PublicShareMeta
  item?: PublicShareItem
  artifact?: PublicShareArtifact
  compare?: PublicShareCompareBundle
  task?: PublicShareTask
  summary?: ShareVoteSummary
  my_vote?: ShareVoteRecord
}

export interface SubmitPublicVoteResult {
  vote: ShareVoteRecord
  updated_existing: boolean
  link_locked: boolean
  delegated_to_agent: boolean
  summary: ShareVoteSummary
}

/**
 * 从 URL hash（例如 `#code=k7m9`）中提取免输直达提取码；
 * 提取码放在 hash 中不会发送到服务器访问日志与 Referer。
 */
export function extractPasscodeFromHash(hash: string): string {
  const raw = hash.replace(/^#/, '').trim()
  if (!raw) {
    return ''
  }
  const params = new URLSearchParams(raw)
  return (params.get('code') ?? '').trim()
}

/**
 * 从 /s/{code} 路径解析短码。
 */
export function extractShareCodeFromPath(pathname: string): string {
  const match = /^\/s\/([^/?#]+)/.exec(pathname.trim())
  if (!match) {
    return ''
  }
  try {
    return decodeURIComponent(match[1])
  } catch {
    return match[1]
  }
}

/**
 * 构建带 #code= 的免输直达链接。
 */
export function buildDirectShareUrl(baseUrl: string, passcode?: string): string {
  const clean = baseUrl.trim()
  const code = (passcode ?? '').trim()
  if (!code) {
    return clean
  }
  const withoutHash = clean.split('#')[0]
  return `${withoutHash}#code=${encodeURIComponent(code)}`
}

/**
 * 使用零外链纯本地算法生成标准 QR 二维码 SVG 字符串（ISO/IEC 18004），
 * 供微信 / iOS / Android 相机直接扫码。
 */
export function renderQrCodeSvg(text: string, margin = 2): string {
  const qr = encode(text, { ecc: 'M', border: margin })
  const size = qr.size
  const paths: string[] = []
  for (let y = 0; y < size; y++) {
    const row = qr.data[y]
    let runStart = -1
    for (let x = 0; x <= size; x++) {
      const dark = x < size && Boolean(row[x])
      if (dark && runStart < 0) {
        runStart = x
      } else if (!dark && runStart >= 0) {
        paths.push(`M${runStart},${y}h${x - runStart}v1h-${x - runStart}z`)
        runStart = -1
      }
    }
  }
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${size} ${size}" shape-rendering="crispEdges"><rect width="${size}" height="${size}" fill="#ffffff"/><path fill="#131518" d="${paths.join('')}"/></svg>`
}

/**
 * 采集轻量、非侵入式浏览器设备特征串，提交到服务端后由实例私有盐哈希，
 * 仅用于辅助防重与所有者标记匿名设备别名（绝不作为鉴权凭证）。
 */
export function collectLightweightDeviceFingerprint(): string {
  if (typeof navigator === 'undefined') {
    return 'ssr'
  }
  const parts: string[] = [
    navigator.userAgent || '',
    navigator.language || '',
    String(navigator.hardwareConcurrency || ''),
    typeof screen !== 'undefined'
      ? `${screen.width}x${screen.height}x${screen.colorDepth || 0}`
      : '',
    (() => {
      try {
        return Intl.DateTimeFormat().resolvedOptions().timeZone || ''
      } catch {
        return ''
      }
    })(),
  ]
  return parts.join('|')
}

export function formatVoteDisplayActor(vote: ShareVoteRecord, anonymousLabel: string): string {
  const alias = (vote.device_alias ?? '').trim()
  const selfName = (vote.voter_label ?? '').trim()
  if (alias && selfName && alias !== selfName) {
    return `${alias} (${selfName})`
  }
  if (alias) {
    return alias
  }
  if (selfName) {
    return selfName
  }
  return vote.device_short_id ? `${anonymousLabel} #${vote.device_short_id}` : anonymousLabel
}

export function filterShareVotes(
  votes: ShareVoteRecord[],
  opts: { optionKey?: string; notesOnly?: boolean; query?: string },
): ShareVoteRecord[] {
  const opt = (opts.optionKey ?? 'all').trim()
  const notesOnly = Boolean(opts.notesOnly)
  const q = (opts.query ?? '').trim().toLowerCase()

  return votes.filter((v) => {
    if (notesOnly && !(v.note ?? '').trim()) {
      return false
    }
    if (opt && opt !== 'all') {
      const selectedAll = Object.values(v.answers ?? {}).flatMap((a) => a.selected ?? [])
      if (!selectedAll.includes(opt)) {
        return false
      }
    }
    if (q) {
      const hay = [
        v.device_alias ?? '',
        v.device_short_id ?? '',
        v.voter_label ?? '',
        v.note ?? '',
        v.ua_summary ?? '',
      ]
        .join(' ')
        .toLowerCase()
      if (!hay.includes(q)) {
        return false
      }
    }
    return true
  })
}

async function shareJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(url, {
    credentials: 'same-origin',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  })
  const text = await resp.text()
  let parsed: unknown = null
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      parsed = null
    }
  }
  if (!resp.ok) {
    const errMsg =
      parsed && typeof parsed === 'object' && 'error' in parsed
        ? String((parsed as { error?: unknown }).error ?? resp.statusText)
        : resp.statusText || `HTTP ${resp.status}`
    throw new Error(errMsg)
  }
  return parsed as T
}

// --- 所有者管理端 API ---

export async function createShareLink(payload: CreateShareLinkPayload): Promise<ShareLinkRecord> {
  return shareJSON<ShareLinkRecord>('/api/shares', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function fetchItemShares(
  itemId: string,
): Promise<{ shares: ShareLinkRecord[]; summary: ShareVoteSummary }> {
  return shareJSON<{ shares: ShareLinkRecord[]; summary: ShareVoteSummary }>(
    `/api/items/${encodeURIComponent(itemId)}/shares`,
  )
}

export async function fetchItemShareSummary(itemId: string): Promise<ShareVoteSummary> {
  return shareJSON<ShareVoteSummary>(`/api/items/${encodeURIComponent(itemId)}/share-summary`)
}

export async function fetchItemShareVotes(
  itemId: string,
): Promise<{ summary: ShareVoteSummary; votes: ShareVoteRecord[] }> {
  return shareJSON<{ summary: ShareVoteSummary; votes: ShareVoteRecord[] }>(
    `/api/items/${encodeURIComponent(itemId)}/share-votes`,
  )
}

export async function fetchAllShares(params?: {
  target_kind?: string
  target_id?: string
  status?: string
  mode?: string
  q?: string
}): Promise<{ shares: ShareLinkRecord[]; overview: ShareCenterOverview }> {
  const qs = new URLSearchParams()
  if (params?.target_kind && params.target_kind !== 'all') qs.set('target_kind', params.target_kind)
  if (params?.target_id) qs.set('target_id', params.target_id)
  if (params?.status && params.status !== 'all') qs.set('status', params.status)
  if (params?.mode && params.mode !== 'all') qs.set('mode', params.mode)
  if (params?.q?.trim()) qs.set('q', params.q.trim())
  const suffix = qs.toString() ? `?${qs.toString()}` : ''
  return shareJSON<{ shares: ShareLinkRecord[]; overview: ShareCenterOverview }>(
    `/api/shares${suffix}`,
  )
}

export async function renewShareLink(
  shareId: string,
  payload?: { ttl_seconds?: number; max_visits?: number; unlock?: boolean },
): Promise<ShareLinkRecord> {
  return shareJSON<ShareLinkRecord>(`/api/shares/${encodeURIComponent(shareId)}/renew`, {
    method: 'POST',
    body: JSON.stringify(payload ?? {}),
  })
}

export async function batchRevokeShareLinks(
  ids: string[],
): Promise<{ revoked_count: number; revoked_ids: string[] }> {
  return shareJSON<{ revoked_count: number; revoked_ids: string[] }>('/api/shares/batch-revoke', {
    method: 'POST',
    body: JSON.stringify({ ids }),
  })
}

export async function fetchShareAnalytics(shareId: string): Promise<{
  share: ShareLinkRecord
  analytics: ShareLinkAnalytics
  visits: ShareVisitRecord[]
}> {
  return shareJSON<{
    share: ShareLinkRecord
    analytics: ShareLinkAnalytics
    visits: ShareVisitRecord[]
  }>(`/api/shares/${encodeURIComponent(shareId)}/analytics`)
}

export async function revokeShareLink(shareId: string): Promise<ShareLinkRecord> {
  return shareJSON<ShareLinkRecord>(`/api/shares/${encodeURIComponent(shareId)}/revoke`, {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function upsertVoterDeviceAlias(
  fpHash: string,
  payload: { alias: string; note?: string; ua_summary?: string },
): Promise<void> {
  await shareJSON(`/api/share-devices/${encodeURIComponent(fpHash)}`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  })
}

// --- 公开分享访客端 API（零主 Token 依赖） ---

export async function fetchPublicShare(
  code: string,
  countVisit = true,
): Promise<PublicSharePayload> {
  const qs = countVisit ? '' : '?count=0'
  return shareJSON<PublicSharePayload>(`/api/share/${encodeURIComponent(code)}${qs}`)
}

export async function unlockPublicShare(code: string, passcode: string): Promise<void> {
  await shareJSON(`/api/share/${encodeURIComponent(code)}/unlock`, {
    method: 'POST',
    body: JSON.stringify({ passcode }),
  })
}

export async function submitPublicShareVote(
  code: string,
  payload: {
    item_id?: string
    option_key?: string
    answers?: Record<string, QuestionAnswer>
    voter_label?: string
    note?: string
    device_fp?: string
  },
): Promise<SubmitPublicVoteResult> {
  return shareJSON<SubmitPublicVoteResult>(`/api/share/${encodeURIComponent(code)}/vote`, {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}
