import { renderAsync as renderPeleMermaid } from 'pele/lazy'
import { describe, expect, it } from 'vitest'
import { resolveCandidateUrl } from './api'
import {
  claimSoundEvent,
  DEFAULT_SOUND_SETTINGS,
  normalizeSoundSettings,
  resolveCustomSoundUrl,
  shouldPlaySoundCue,
} from './sound'
import type { Item } from './types'
import {
  buildCopyableDirective,
  canQuickReplyAskInPopup,
  DEFAULT_MODE_CONFIG,
  defaultCompareViewForItem,
  detectStageMode,
  inferCandidateMediaKind,
  isSafeExternalUrl,
  matchSubmitShortcut,
  parseRuntimeEnv,
  resolveNumericShortcutIndex,
  selectNextItemAfterDecision,
  shouldAutoFocusIncoming,
  sortItemsByQueue,
  upsertItem,
} from './workbench'

function makeItem(overrides: Partial<Item>): Item {
  return {
    id: 'ask-20261219-001',
    kind: 'visual',
    title: '默认条目',
    status: 'pending',
    priority: 'normal',
    created_at: '2026-12-19T12:00:00Z',
    ...overrides,
  }
}

describe('workbench core logic', () => {
  it('parses ?embed=1, ?popup=1, ?item, ?tab, and ?theme query params accurately', () => {
    expect(parseRuntimeEnv('?embed=1&item=ask-20261219-003&theme=darkroom')).toEqual({
      embed: true,
      popup: false,
      popupKind: null,
      popupId: null,
      initialItemId: 'ask-20261219-003',
      initialTheme: 'darkroom',
      initialTab: null,
    })
    expect(parseRuntimeEnv('?popup=1&kind=notice&id=nt-20261220-001&theme=sepia')).toEqual({
      embed: false,
      popup: true,
      popupKind: 'notice',
      popupId: 'nt-20261220-001',
      initialItemId: null,
      initialTheme: 'sepia',
      initialTab: null,
    })
    expect(parseRuntimeEnv('?tab=settings')).toEqual({
      embed: false,
      popup: false,
      popupKind: null,
      popupId: null,
      initialItemId: null,
      initialTheme: null,
      initialTab: 'settings',
    })
    expect(parseRuntimeEnv('?theme=unknown&kind=invalid&tab=other')).toEqual({
      embed: false,
      popup: false,
      popupKind: null,
      popupId: null,
      initialItemId: null,
      initialTheme: null,
      initialTab: null,
    })
  })

  it('evaluates popup quick-reply eligibility, numeric shortcuts, and safe URLs', () => {
    const simpleAsk = makeItem({
      kind: 'ask',
      status: 'pending',
      ask: {
        options: [
          { key: 'a', label: '方案 A' },
          { key: 'b', label: '方案 B' },
        ],
      },
    })
    expect(canQuickReplyAskInPopup(simpleAsk)).toBe(true)
    expect(
      canQuickReplyAskInPopup({
        ...simpleAsk,
        ask: { ...simpleAsk.ask, multi_select: true },
      }),
    ).toBe(false)
    expect(
      canQuickReplyAskInPopup({
        ...simpleAsk,
        status: 'answered',
      }),
    ).toBe(false)
    expect(
      canQuickReplyAskInPopup({
        ...simpleAsk,
        ask: {
          options: [
            { key: '1', label: '1' },
            { key: '2', label: '2' },
            { key: '3', label: '3' },
            { key: '4', label: '4' },
            { key: '5', label: '5' },
          ],
        },
      }),
    ).toBe(false)
    expect(canQuickReplyAskInPopup(makeItem({ kind: 'visual' }))).toBe(false)

    expect(resolveNumericShortcutIndex('1', 4)).toBe(0)
    expect(resolveNumericShortcutIndex('4', 4)).toBe(3)
    expect(resolveNumericShortcutIndex('5', 4)).toBe(-1)
    expect(resolveNumericShortcutIndex('0', 4)).toBe(-1)
    expect(resolveNumericShortcutIndex('a', 4)).toBe(-1)

    expect(isSafeExternalUrl('https://example.com/report')).toBe(true)
    expect(isSafeExternalUrl('http://localhost:4173/')).toBe(true)
    expect(isSafeExternalUrl('javascript:alert(1)')).toBe(false)
    expect(isSafeExternalUrl('')).toBe(false)
  })

  it('detects all 4 stage modes and default compare views', () => {
    const askItem = makeItem({ kind: 'ask' })
    const singleItem = makeItem({
      candidates: [{ id: 'c1', label: '单图', ref_type: 'blob', ref: 'f-123' }],
    })
    const pairItem = makeItem({
      candidates: [
        { id: 'before', label: '改前', ref_type: 'blob', ref: 'f-1' },
        { id: 'after', label: '改后', ref_type: 'blob', ref: 'f-2' },
      ],
    })
    const multiItem = makeItem({
      candidates: [
        { id: 'opt-1', label: '方案 1', ref_type: 'blob', ref: 'f-1' },
        { id: 'opt-2', label: '方案 2', ref_type: 'blob', ref: 'f-2' },
        { id: 'opt-3', label: '方案 3', ref_type: 'blob', ref: 'f-3' },
      ],
    })

    expect(detectStageMode(askItem)).toBe('ask')
    expect(detectStageMode(singleItem)).toBe('single')
    expect(detectStageMode(pairItem)).toBe('pair')
    expect(detectStageMode(multiItem)).toBe('multi')

    expect(defaultCompareViewForItem(pairItem)).toBe('pk')
    expect(defaultCompareViewForItem(multiItem)).toBe('grid')
  })

  it('resolves blob, local path, and external URLs plus media kinds', () => {
    const protoItem = makeItem({ kind: 'prototype' })
    expect(
      resolveCandidateUrl('ask-1', {
        id: 'c1',
        label: '原型目录',
        ref_type: 'blob',
        ref: 'd-abcdef',
      }),
    ).toBe('/api/blobs/d-abcdef/')
    expect(
      resolveCandidateUrl('ask-1', {
        id: 'c2',
        label: '截图',
        ref_type: 'blob',
        ref: 'f-123456',
      }),
    ).toBe('/api/blobs/f-123456')
    expect(
      inferCandidateMediaKind(protoItem, {
        id: 'c1',
        label: '原型目录',
        ref_type: 'blob',
        ref: 'd-abcdef',
      }),
    ).toBe('iframe')
    expect(
      inferCandidateMediaKind(makeItem({ kind: 'visual' }), {
        id: 'c2',
        label: 'shot.png',
        ref_type: 'blob',
        ref: 'f-123456',
        note: 'shot.png',
      }),
    ).toBe('image')
  })

  it('sorts multi-agent queue consistently with backend priority_fifo & boost_escalated', () => {
    const items: Item[] = [
      makeItem({ id: 'ask-1', priority: 'low', created_at: '2026-12-19T12:00:01Z' }),
      makeItem({ id: 'ask-2', priority: 'high', created_at: '2026-12-19T12:00:02Z' }),
      makeItem({ id: 'ask-3', priority: 'urgent', created_at: '2026-12-19T12:00:03Z' }),
      makeItem({
        id: 'ask-4',
        priority: 'normal',
        escalated: true,
        created_at: '2026-12-19T12:00:04Z',
      }),
      makeItem({ id: 'ask-5', priority: 'high', created_at: '2026-12-19T12:00:05Z' }),
      makeItem({
        id: 'ask-6',
        status: 'approved',
        created_at: '2026-12-19T12:00:00Z',
        updated_at: '2026-12-19T12:05:00Z',
      }),
    ]

    const sorted = sortItemsByQueue(items, DEFAULT_MODE_CONFIG.queue)
    expect(sorted.map((it) => it.id)).toEqual([
      'ask-4',
      'ask-3',
      'ask-2',
      'ask-5',
      'ask-1',
      'ask-6',
    ])
  })

  it('auto-advances to next pending item and protects active user focus on SSE arrival', () => {
    const q = DEFAULT_MODE_CONFIG.queue
    const list = sortItemsByQueue(
      [
        makeItem({ id: 'ask-1', status: 'approved', created_at: '2026-12-19T12:00:01Z' }),
        makeItem({ id: 'ask-2', status: 'pending', created_at: '2026-12-19T12:00:02Z' }),
      ],
      q,
    )
    expect(selectNextItemAfterDecision(list, 'ask-1', true)).toBe('ask-2')
    expect(selectNextItemAfterDecision(list, 'ask-1', false)).toBe('ask-1')
    // 当队列全部清零且开启 autoAdvance 时应返回 null，切入「全部已处理完毕」态
    const allDone = [
      makeItem({ id: 'ask-1', status: 'approved' }),
      makeItem({ id: 'ask-2', status: 'answered' }),
    ]
    expect(selectNextItemAfterDecision(allDone, 'ask-2', true)).toBeNull()
    expect(selectNextItemAfterDecision(allDone, 'ask-2', false)).toBe('ask-2')

    expect(shouldAutoFocusIncoming(makeItem({ status: 'pending' }), false)).toBe(false)
    expect(shouldAutoFocusIncoming(makeItem({ status: 'approved' }), true)).toBe(false)
    expect(shouldAutoFocusIncoming(makeItem({ status: 'approved' }), false)).toBe(true)
    expect(shouldAutoFocusIncoming(undefined, false)).toBe(true)

    const merged = upsertItem(
      list,
      makeItem({ id: 'ask-3', priority: 'urgent', created_at: '2026-12-19T12:00:03Z' }),
      q,
    )
    expect(merged[0].id).toBe('ask-3')
  })

  it('matches configurable submit shortcuts and respects IME composing', () => {
    const base = { key: 'Enter', ctrlKey: false, metaKey: false, shiftKey: false, altKey: false }
    // ctrl_enter 默认防误触模式
    expect(matchSubmitShortcut(base, 'ctrl_enter')).toBeNull()
    expect(matchSubmitShortcut({ ...base, ctrlKey: true }, 'ctrl_enter')).toBe('approve')
    expect(matchSubmitShortcut({ ...base, metaKey: true }, 'ctrl_enter')).toBe('approve')
    expect(matchSubmitShortcut({ ...base, ctrlKey: true, shiftKey: true }, 'ctrl_enter')).toBe(
      'reject',
    )
    // enter 高频极速模式
    expect(matchSubmitShortcut(base, 'enter')).toBe('approve')
    expect(matchSubmitShortcut({ ...base, shiftKey: true }, 'enter')).toBeNull()
    expect(matchSubmitShortcut({ ...base, ctrlKey: true, shiftKey: true }, 'enter')).toBe('reject')
    // 中文输入法候选词回车绝不误触发
    expect(matchSubmitShortcut({ ...base, isComposing: true }, 'enter')).toBeNull()
    expect(
      matchSubmitShortcut({ ...base, ctrlKey: true, isComposing: true }, 'ctrl_enter'),
    ).toBeNull()
  })

  it('builds structured copyable feedback directive', () => {
    const directive = buildCopyableDirective(
      makeItem({
        id: 'ask-20261219-009',
        title: '首页对比',
        status: 'approved',
        candidates: [{ id: 'opt-1', label: '清爽工作纸', ref_type: 'blob', ref: 'f-1' }],
        feedback: {
          decision: 'approved',
          answered_by: 'human',
          winner: 'opt-1',
          comment: '底部留白再收 4px',
        },
      }),
    )
    expect(directive).toContain('ask-20261219-009')
    expect(directive).toContain('清爽工作纸 (opt-1)')
    expect(directive).toContain('底部留白再收 4px')
  })

  it('renders mermaid flowchart lazily with Obsidian pele', async () => {
    const res = await renderPeleMermaid(
      'flowchart LR\n  CLI[工作机 CLI] -->|Presigned PUT| S3[RustFS]\n  CLI --> SRV[中心控制面]\n  SRV --> WEB[浏览器]',
    )
    expect(res.svg).toContain('<svg')
    expect(res.svg).toContain('RustFS')
    expect(res.width).toBeGreaterThan(0)
  })

  it('normalizes sound settings and evaluates per-cue playback rules', () => {
    const clamped = normalizeSoundSettings({ volume: 2.5, onStepDone: false })
    expect(clamped.volume).toBe(1)
    expect(clamped.enabled).toBe(true)
    expect(clamped.onStepDone).toBe(false)

    expect(shouldPlaySoundCue('incoming', DEFAULT_SOUND_SETTINGS)).toBe(true)
    expect(shouldPlaySoundCue('step', clamped)).toBe(false)
    expect(shouldPlaySoundCue('step', clamped, true)).toBe(true)
    expect(shouldPlaySoundCue('clear', { ...DEFAULT_SOUND_SETTINGS, enabled: false })).toBe(false)

    expect(
      resolveCustomSoundUrl({ source: 'blob', blob_id: 'f-abc123', filename: 'ding.mp3' }),
    ).toBe('/api/blobs/f-abc123')
    expect(resolveCustomSoundUrl({ source: 'url', url: 'https://example.com/bell.ogg' })).toBe(
      'https://example.com/bell.ogg',
    )
    expect(resolveCustomSoundUrl({ source: 'url', url: 'javascript:alert(1)' })).toBeNull()
    expect(resolveCustomSoundUrl({ source: 'builtin', preset: 'wood' })).toBeNull()

    // 跨窗音效去重：无 window 环境兜底返回 true；有 localStorage 时同窗口内去重、超时后放行
    const store = new Map<string, string>()
    const origWindow = globalThis.window
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: {
        localStorage: {
          getItem: (k: string) => store.get(k) ?? null,
          setItem: (k: string, v: string) => {
            store.set(k, v)
          },
        },
      },
    })
    try {
      expect(claimSoundEvent('item:ask-1', 5000, 1000)).toBe(true)
      expect(claimSoundEvent('item:ask-1', 5000, 2500)).toBe(false)
      expect(claimSoundEvent('item:ask-2', 5000, 2500)).toBe(true)
      expect(claimSoundEvent('item:ask-1', 5000, 7000)).toBe(true)
    } finally {
      Object.defineProperty(globalThis, 'window', {
        configurable: true,
        value: origWindow,
      })
    }
  })
})
