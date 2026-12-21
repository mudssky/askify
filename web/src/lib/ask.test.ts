import { describe, expect, it } from 'vitest'
import {
  buildAskDraftPayload,
  buildAskFeedbackPayload,
  buildBeforeAfterCandidates,
  buildNotePlaceholder,
  buildOptionCompareCandidates,
  computePreferredPopupWidth,
  countAnsweredQuestions,
  formatFeedbackSummary,
  formatQuestionPillLabel,
  formatTimeoutClock,
  getEffectiveAskQuestions,
  hasRealPointerMove,
  initAskSessionState,
  stepOptionFocusIndex,
  uploadedBlobToMediaAsset,
} from './ask'
import type { Item } from './types'

function makeAskItem(overrides: Partial<Item> = {}): Item {
  return {
    id: 'ask-20261221-001',
    kind: 'ask',
    title: '登录方案确认',
    status: 'pending',
    created_at: '2026-12-21T03:00:00Z',
    ...overrides,
  }
}

describe('rich ask shared helpers', () => {
  it('normalizes legacy single-question ask and multi-step ask uniformly', () => {
    const legacy = makeAskItem({
      ask: {
        options: [
          { key: 'a', label: '方案 A', recommended: true },
          { key: 'b', label: '方案 B' },
        ],
        allow_free_text: true,
      },
    })
    const legacyQs = getEffectiveAskQuestions(legacy)
    expect(legacyQs).toHaveLength(1)
    expect(legacyQs[0].id).toBe('q1')
    expect(legacyQs[0].options).toHaveLength(2)

    const multi = makeAskItem({
      ask: {
        questions: [
          {
            id: 'auth',
            header: '认证',
            question: '采用哪种认证？',
            options: [{ key: 'jwt', label: 'JWT' }],
          },
          {
            id: 'ui',
            header: '布局',
            question: '采用哪套原型？',
            options: [
              {
                key: 'card',
                label: '卡片',
                preview: { kind: 'image', ref_type: 'blob', ref: 'f-1' },
              },
              {
                key: 'split',
                label: '分栏',
                preview: { kind: 'html', ref_type: 'blob', ref: 'd-2' },
              },
            ],
          },
        ],
      },
    })
    const multiQs = getEffectiveAskQuestions(multi)
    expect(multiQs).toHaveLength(2)
    expect(buildOptionCompareCandidates(multiQs[1]).map((c) => c.id)).toEqual(['card', 'split'])
  })

  it('restores draft state seamlessly when expanding from popup to main window', () => {
    const item = makeAskItem({
      ask: {
        questions: [
          { id: 'auth', header: '认证', question: 'Q1', options: [{ key: 'jwt', label: 'JWT' }] },
          { id: 'ui', header: '布局', question: 'Q2', options: [{ key: 'a', label: 'A' }] },
        ],
      },
      draft: {
        current_index: 1,
        answers: {
          auth: {
            selected: ['jwt'],
            note: 'Access Token 15m',
            attachments: [
              {
                kind: 'image',
                label: 'shot.png',
                ref_type: 'blob',
                ref: 'f-shot',
                asset_id: 'f-shot',
              },
            ],
          },
        },
      },
    })

    const session = initAskSessionState(item)
    expect(session.currentIndex).toBe(1)
    expect(session.answers.auth).toEqual({
      selected: ['jwt'],
      note: 'Access Token 15m',
      attachments: [
        { kind: 'image', label: 'shot.png', ref_type: 'blob', ref: 'f-shot', asset_id: 'f-shot' },
      ],
    })
    expect(countAnsweredQuestions(session.questions, session.answers)).toBe(1)

    const draftPayload = buildAskDraftPayload(session.questions, session.answers, 1)
    expect(draftPayload.current_index).toBe(1)
    expect(draftPayload.answers?.auth?.note).toBe('Access Token 15m')
    expect(draftPayload.answers?.auth?.attachments).toHaveLength(1)
  })

  it('builds deduplicated structured feedback payload for answered and discuss decisions', () => {
    const qs = getEffectiveAskQuestions(
      makeAskItem({
        ask: {
          questions: [
            { id: 'auth', header: '认证', question: 'Q1', options: [{ key: 'jwt', label: 'JWT' }] },
            {
              id: 'cache',
              header: '缓存',
              question: 'Q2',
              options: [{ key: '2g', label: '2 GB' }],
            },
          ],
        },
      }),
    )
    const imgAtt = uploadedBlobToMediaAsset({
      id: 'f-demo-img',
      kind: 'file',
      filename: 'issue.png',
      content_type: 'image/png',
      size: 1234,
    })
    expect(imgAtt.kind).toBe('image')
    const answers = {
      auth: { selected: ['jwt'], note: '短有效期', attachments: [imgAtt] },
      cache: { selected: ['2g'], note: '', attachments: [] },
    }

    const fb = buildAskFeedbackPayload(qs, answers, 'answered')
    expect(fb.decision).toBe('answered')
    expect(fb.answers?.auth).toEqual({ selected: ['jwt'], note: '短有效期', attachments: [imgAtt] })
    expect(fb.answers?.cache).toEqual({ selected: ['2g'] })
    expect(fb.attachments).toBeUndefined()
    expect(fb.comment).toBeUndefined()
    expect(formatFeedbackSummary(fb)).toBe('[auth] 短有效期')

    const discussFb = buildAskFeedbackPayload(qs, answers, 'discuss', '先回聊天窗口确认前提')
    expect(discussFb.decision).toBe('discuss')
    expect(discussFb.comment).toBe('先回聊天窗口确认前提')
    expect(formatFeedbackSummary(discussFb)).toContain('先回聊天窗口确认前提')
    expect(formatFeedbackSummary(discussFb)).toContain('[auth] 短有效期')
  })

  it('maps before/after compare, keyboard focus cycling, note placeholder and clock formatting', () => {
    const pair = buildBeforeAfterCandidates({
      before: { kind: 'image', ref_type: 'blob', ref: 'f-old', label: 'old.png' },
      after: { kind: 'image', ref_type: 'blob', ref: 'f-new', label: 'new.png' },
    })
    expect(pair.map((c) => c.id)).toEqual(['before', 'after'])

    expect(stepOptionFocusIndex(0, 1, 3)).toBe(1)
    expect(stepOptionFocusIndex(2, 1, 3)).toBe(0)
    expect(stepOptionFocusIndex(0, -1, 3)).toBe(2)

    expect(hasRealPointerMove(null, { x: 100, y: 100 })).toBe(false)
    expect(hasRealPointerMove({ x: 100, y: 100 }, { x: 101, y: 101 })).toBe(false)
    expect(hasRealPointerMove({ x: 100, y: 100 }, { x: 104, y: 100 })).toBe(true)
    expect(hasRealPointerMove({ x: 100, y: 100 }, { x: 102, y: 102 })).toBe(true)

    expect(formatTimeoutClock(180000)).toBe('03:00')
    expect(formatTimeoutClock(5200)).toBe('00:06')
    expect(formatTimeoutClock(0)).toBe('00:00')

    expect(formatQuestionPillLabel('问题 1', 'q1', 0)).toBe('问题 1')
    expect(formatQuestionPillLabel('Q2 顶栏按钮', 'q2', 1)).toBe('Q2 顶栏按钮')
    expect(formatQuestionPillLabel('3. 全屏高度', 'q3', 2)).toBe('3. 全屏高度')
    expect(formatQuestionPillLabel('顶栏形态', 'q1', 0)).toBe('1. 顶栏形态')
    expect(formatQuestionPillLabel(undefined, 'q4', 3)).toBe('Q4')

    const ph = buildNotePlaceholder(
      { id: 'q1', question: 'Q1', options: [{ key: 'a', label: '方案 A' }] },
      { selected: ['a'], note: '', attachments: [] },
    )
    expect(ph).toContain('方案 A')

    // 简短单题走紧凑宽度，多题或富媒体按整组最大题放宽且不超过上限
    const shortW = computePreferredPopupWidth(
      [
        {
          id: 'q1',
          question: '继续吗？',
          options: [
            { key: 'y', label: '继续' },
            { key: 'n', label: '取消' },
          ],
        },
      ],
      makeAskItem({ title: '继续吗？' }),
    )
    const richW = computePreferredPopupWidth(
      [
        { id: 'q1', question: '短题', options: [{ key: 'a', label: 'A' }] },
        {
          id: 'q2',
          question: '较长的多方案视觉确认问题',
          options: [
            {
              key: 'a',
              label: '方案 A · 居中暖纸卡片',
              desc: '单栏高留白聚焦，适合轻量工具首屏',
              preview: { kind: 'image', ref_type: 'blob', ref: 'f-1' },
            },
          ],
        },
      ],
      makeAskItem({ title: '登录改版三项关键决策' }),
    )
    expect(shortW).toBe(540)
    expect(richW).toBeGreaterThanOrEqual(640)
    expect(richW).toBeLessThanOrEqual(700)
  })
})
