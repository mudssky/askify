import { describe, expect, it } from 'vitest'
import {
  buildDirectShareUrl,
  extractPasscodeFromHash,
  extractShareCodeFromPath,
  filterShareVotes,
  formatVoteDisplayActor,
  isAskItemVotable,
  renderQrCodeSvg,
  type ShareVoteRecord,
} from './share'

describe('share helpers', () => {
  it('extracts passcode from hash and builds direct URL cleanly', () => {
    expect(extractPasscodeFromHash('#code=k7m9')).toBe('k7m9')
    expect(extractPasscodeFromHash('#foo=1&code=ab34')).toBe('ab34')
    expect(extractPasscodeFromHash('')).toBe('')
    expect(buildDirectShareUrl('https://askify.example/s/abc', 'k7m9')).toBe(
      'https://askify.example/s/abc#code=k7m9',
    )
    expect(buildDirectShareUrl('https://askify.example/s/abc', '')).toBe(
      'https://askify.example/s/abc',
    )
    expect(extractShareCodeFromPath('/s/k9x2m8p4')).toBe('k9x2m8p4')
    expect(extractShareCodeFromPath('/s/k9x2m8p4/')).toBe('k9x2m8p4')
    expect(extractShareCodeFromPath('/other/path')).toBe('')
  })

  it('renders a valid local SVG QR code without external dependencies', () => {
    const svg = renderQrCodeSvg('https://askify.example/s/k9x2m8p4#code=k7m9')
    expect(svg.startsWith('<svg')).toBe(true)
    expect(svg).toContain('viewBox="0 0 ')
    expect(svg).toContain('<path fill="#131518"')
  })

  it('formats voter display actor prioritizing owner device alias', () => {
    const base: ShareVoteRecord = {
      id: 'v1',
      share_id: 'shr-1',
      item_id: 'ask-1',
      device_short_id: 'a8f3',
      role: 'voter',
      revote_count: 0,
      created_at: '',
      updated_at: '',
    }
    expect(formatVoteDisplayActor(base, 'Anonymous')).toBe('Anonymous #a8f3')
    expect(formatVoteDisplayActor({ ...base, voter_label: 'Alice' }, 'Anonymous')).toBe('Alice')
    expect(
      formatVoteDisplayActor(
        { ...base, device_alias: 'PM Chen', voter_label: 'Alice' },
        'Anonymous',
      ),
    ).toBe('PM Chen (Alice)')
  })

  it('filters voter detail records by option, notesOnly, and search query', () => {
    const votes: ShareVoteRecord[] = [
      {
        id: 'v1',
        share_id: 'shr-1',
        item_id: 'ask-1',
        device_short_id: 'a8f3',
        device_alias: 'Designer Chen',
        voter_label: 'Chen',
        role: 'voter',
        answers: { q1: { selected: ['s1'] } },
        note: 'Love sepia',
        ua_summary: 'macOS Safari',
        revote_count: 0,
        created_at: '',
        updated_at: '',
      },
      {
        id: 'v2',
        share_id: 'shr-1',
        item_id: 'ask-1',
        device_short_id: 'b2c4',
        role: 'voter',
        answers: { q1: { selected: ['s2'] } },
        note: '',
        ua_summary: 'iOS WeChat',
        revote_count: 0,
        created_at: '',
        updated_at: '',
      },
    ]

    expect(filterShareVotes(votes, { optionKey: 's1' })).toHaveLength(1)
    expect(filterShareVotes(votes, { notesOnly: true })).toHaveLength(1)
    expect(filterShareVotes(votes, { query: 'wechat' })[0]?.id).toBe('v2')
    expect(filterShareVotes(votes, { query: 'designer' })[0]?.id).toBe('v1')
  })

  it('allows voting/signoff only for pending Ask items with at least 2 options or candidates', () => {
    expect(
      isAskItemVotable({
        status: 'pending',
        ask: {
          options: [
            { key: 'a', label: 'A' },
            { key: 'b', label: 'B' },
          ],
        },
      }),
    ).toBe(true)

    expect(
      isAskItemVotable({
        status: 'pending',
        ask: {
          questions: [
            { id: 'q1', question: 'Note', allow_free_text: true },
            {
              id: 'q2',
              question: 'Pick one',
              options: [
                { key: 'x', label: 'X' },
                { key: 'y', label: 'Y' },
              ],
            },
          ],
        },
      }),
    ).toBe(true)

    expect(
      isAskItemVotable({
        status: 'pending',
        candidates: [
          { id: 'c1', label: 'A', ref_type: 'path', ref: 'a.png' },
          { id: 'c2', label: 'B', ref_type: 'path', ref: 'b.png' },
        ],
      }),
    ).toBe(true)

    // 非多选项 / 纯自由文本 / 单选项 / 已终态均不允许投票与拍板
    expect(isAskItemVotable({ status: 'pending', ask: { allow_free_text: true } })).toBe(false)
    expect(
      isAskItemVotable({ status: 'pending', ask: { options: [{ key: 'only', label: 'Only' }] } }),
    ).toBe(false)
    expect(
      isAskItemVotable({
        status: 'approved',
        ask: {
          options: [
            { key: 'a', label: 'A' },
            { key: 'b', label: 'B' },
          ],
        },
      }),
    ).toBe(false)
  })
})
