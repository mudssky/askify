import { describe, expect, it } from 'vitest'
import {
  ASKIFY_BRIDGE_MAX_PAYLOAD_BYTES,
  isBridgeReadyMessage,
  normalizeBridgePayload,
  parseBridgeSubmitMessage,
} from './interactiveBridge'

describe('interactiveBridge protocol', () => {
  it('validates nonce and parses structured submit payloads', () => {
    const parsed = parseBridgeSubmitMessage(
      {
        type: 'askify:submit',
        nonce: 'nonce-abc',
        requestId: 'req-1',
        payload: { radius: 12, blur: 8, selected: ['a', 'b'] },
        summary: '  确认圆角 12px  ',
      },
      'nonce-abc',
    )
    expect(parsed).toEqual({
      ok: true,
      submission: {
        payload: { radius: 12, blur: 8, selected: ['a', 'b'] },
        summary: '确认圆角 12px',
        decision: 'approved',
        requestId: 'req-1',
      },
    })
  })

  it('rejects mismatched nonce and invalid decision', () => {
    expect(
      parseBridgeSubmitMessage(
        { type: 'askify:submit', nonce: 'wrong', payload: { ok: true } },
        'expected',
      ),
    ).toEqual({ ok: false, error: 'invalid_nonce', requestId: undefined })

    expect(
      parseBridgeSubmitMessage(
        {
          type: 'askify:submit',
          nonce: 'expected',
          payload: { ok: true },
          decision: 'pending',
        },
        'expected',
      ),
    ).toEqual({ ok: false, error: 'invalid_decision', requestId: undefined })
  })

  it('ignores non-bridge messages and recognizes ready signal', () => {
    expect(parseBridgeSubmitMessage({ type: 'other:event' }, 'nonce')).toBeNull()
    expect(isBridgeReadyMessage({ type: 'askify:ready' })).toBe(true)
    expect(isBridgeReadyMessage({ type: 'other' })).toBe(false)
  })

  it('wraps array/primitive payloads and enforces payload size guard', () => {
    expect(normalizeBridgePayload(['id-1', 'id-2'])).toEqual({
      ok: true,
      payload: { value: ['id-1', 'id-2'] },
    })

    const huge = { blob: 'x'.repeat(ASKIFY_BRIDGE_MAX_PAYLOAD_BYTES + 100) }
    const res = normalizeBridgePayload(huge)
    expect(res.ok).toBe(false)
  })
})
