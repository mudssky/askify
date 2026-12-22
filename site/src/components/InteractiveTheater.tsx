import { type MouseEvent, type PointerEvent, useEffect, useRef, useState } from 'react'
import type { SiteCopy } from '../i18n'

interface AddedBox {
  id: number
  x: number
  y: number
}

interface InteractiveTheaterProps {
  copy: SiteCopy['theater']
}

export function InteractiveTheater({ copy }: InteractiveTheaterProps) {
  const [pane, setPane] = useState<'ask' | 'wipe' | 'anno'>('ask')
  const [pickedIndex, setPickedIndex] = useState<number | null>(null)
  const [wipePct, setWipePct] = useState(52)
  const [dragging, setDragging] = useState(false)
  const [addedBoxes, setAddedBoxes] = useState<AddedBox[]>([])
  const wipeRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (pane !== 'ask') return
    const onKey = (ev: KeyboardEvent) => {
      if (ev.target instanceof HTMLInputElement || ev.target instanceof HTMLTextAreaElement) return
      if (ev.key === '1' || ev.key === '2' || ev.key === '3') {
        setPickedIndex(Number(ev.key) - 1)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [pane])

  const updateWipe = (clientX: number) => {
    const el = wipeRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const pct = Math.max(8, Math.min(92, ((clientX - rect.left) / rect.width) * 100))
    setWipePct(Number(pct.toFixed(1)))
  }

  const handleWipeDown = (e: PointerEvent<HTMLDivElement>) => {
    setDragging(true)
    e.currentTarget.setPointerCapture(e.pointerId)
    updateWipe(e.clientX)
  }

  const handleWipeMove = (e: PointerEvent<HTMLDivElement>) => {
    if (dragging) updateWipe(e.clientX)
  }

  const handleAnnoClick = (e: MouseEvent<HTMLButtonElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    const x = Math.round(Math.max(12, Math.min(rect.width - 110, e.clientX - rect.left - 48)))
    const y = Math.round(Math.max(44, Math.min(rect.height - 54, e.clientY - rect.top - 22)))
    setAddedBoxes((prev) => [...prev, { id: prev.length + 3, x, y }])
  }

  return (
    <section id="playground" className="theater-wrap container">
      <div className="theater">
        <div className="theater-bar">
          <div className="win-dots" aria-hidden="true">
            <i />
            <i />
            <i />
          </div>
          <div className="theater-tabs" role="tablist">
            <button
              type="button"
              role="tab"
              aria-selected={pane === 'ask'}
              className={`t-tab ${pane === 'ask' ? 'active' : ''}`}
              onClick={() => setPane('ask')}
            >
              {copy.tabs.ask}
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={pane === 'wipe'}
              className={`t-tab ${pane === 'wipe' ? 'active' : ''}`}
              onClick={() => setPane('wipe')}
            >
              {copy.tabs.wipe}
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={pane === 'anno'}
              className={`t-tab ${pane === 'anno' ? 'active' : ''}`}
              onClick={() => setPane('anno')}
            >
              {copy.tabs.anno}
            </button>
          </div>
          <span className="theater-hint mono">{copy.hint}</span>
        </div>

        <div className="theater-body">
          {pane === 'ask' && (
            <div className="desk-grid">
              <div className="agent-col">
                {copy.ask.agents.map((ag, idx) => {
                  const isFirst = idx === 0
                  const waiting = isFirst && pickedIndex === null
                  const subText =
                    isFirst && pickedIndex !== null
                      ? `${copy.ask.agentResumedPrefix}${pickedIndex + 1}`
                      : ag.sub
                  const badgeText =
                    isFirst && pickedIndex !== null ? copy.ask.agentDoneBadge : ag.badge
                  return (
                    <div key={ag.name} className={`agent-card ${waiting ? 'waiting' : ''}`}>
                      <div>
                        <div className="agent-name">{ag.name}</div>
                        <div className="agent-sub mono">{subText}</div>
                      </div>
                      <span className={`status-chip ${waiting ? 'status-wait' : 'status-done'}`}>
                        {badgeText}
                      </span>
                    </div>
                  )
                })}
              </div>

              <div className="popup-sim">
                <div>
                  <div className="popup-top">
                    <span className="mono">{copy.ask.popupTop}</span>
                    <span className="mono" style={{ color: 'var(--accent)' }}>
                      AlwaysOnTop
                    </span>
                  </div>
                  <div className="popup-q">{copy.ask.question}</div>
                  <div className="popup-desc">{copy.ask.desc}</div>
                  <div className="opt-list">
                    {copy.ask.options.map((opt, idx) => (
                      <button
                        key={opt}
                        type="button"
                        className={`opt-btn ${pickedIndex === idx ? 'picked' : ''}`}
                        onClick={() => setPickedIndex(idx)}
                      >
                        <span className="kbd mono">{idx + 1}</span>
                        <span>{opt}</span>
                      </button>
                    ))}
                  </div>
                </div>
                <div className="popup-foot">
                  <span className="mono">
                    {pickedIndex === null
                      ? copy.ask.waitHint
                      : `${copy.ask.repliedPrefix}${copy.ask.options[pickedIndex]}${copy.ask.repliedSuffix}`}
                  </span>
                  <button type="button" className="mini-reset" onClick={() => setPickedIndex(null)}>
                    {copy.ask.reset}
                  </button>
                </div>
              </div>
            </div>
          )}

          {pane === 'wipe' && (
            <div>
              <div
                ref={wipeRef}
                className="wipe-stage"
                onPointerDown={handleWipeDown}
                onPointerMove={handleWipeMove}
                onPointerUp={() => setDragging(false)}
              >
                <span className="wipe-badge left">{copy.wipe.beforeBadge}</span>
                <span className="wipe-badge right">{copy.wipe.afterBadge}</span>
                <div className="wipe-layer wipe-before">
                  <div className="mock-ui">
                    <div
                      className="mock-box"
                      style={{ background: '#1e2028', border: '1px solid #323644' }}
                    >
                      <div
                        className="mono"
                        style={{ fontSize: 12, color: '#8e95a8', marginBottom: 10 }}
                      >
                        RAW TERMINAL LOGS
                      </div>
                      <div
                        className="mono"
                        style={{ fontSize: 11, lineHeight: 1.8, color: '#7c8599' }}
                      >
                        [10:21] waiting input...
                        <br />
                        [10:22] diff 48 lines
                        <br />
                        [10:24] prompt buried!
                        <br />
                        [10:25] 4 buttons cramped
                      </div>
                    </div>
                    <div
                      className="mock-box"
                      style={{ background: '#1c1f26', border: '1px solid #323644' }}
                    >
                      <div style={{ fontWeight: 700, marginBottom: 12, color: '#f4f4f5' }}>
                        {copy.wipe.beforeTitle}
                      </div>
                      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginBottom: 14 }}>
                        {['+ Project', '+ Roadmap', '+ Milestone', '+ Task'].map((lbl) => (
                          <span
                            key={lbl}
                            style={{
                              padding: '5px 8px',
                              background: '#2f3342',
                              borderRadius: 4,
                              fontSize: 12,
                            }}
                          >
                            {lbl}
                          </span>
                        ))}
                      </div>
                      <p style={{ fontSize: 13, color: '#9ca3af' }}>{copy.wipe.beforeDesc}</p>
                    </div>
                  </div>
                </div>

                <div
                  className="wipe-layer wipe-after"
                  style={{ clipPath: `inset(0 0 0 ${wipePct}%)` }}
                >
                  <div className="mock-ui">
                    <div
                      className="mock-box"
                      style={{ background: '#f6f2e9', border: '1px solid #dfd6c5' }}
                    >
                      <div
                        className="mono"
                        style={{
                          fontSize: 12,
                          color: '#1f6f54',
                          fontWeight: 700,
                          marginBottom: 10,
                        }}
                      >
                        ASKIFY · SEPIA
                      </div>
                      <div style={{ fontSize: 12.5, lineHeight: 1.85, color: '#5d5346' }}>
                        ✓ Clearable queue
                        <br />✓ Warm-paper reading
                        <br />✓ Pixel wipe compare
                        <br />✓ Keyboard 1–5 views
                      </div>
                    </div>
                    <div
                      className="mock-box"
                      style={{ background: '#ffffff', border: '1px solid #dfd6c5' }}
                    >
                      <div style={{ fontWeight: 700, marginBottom: 12, color: '#262018' }}>
                        {copy.wipe.afterTitle}
                      </div>
                      <div
                        style={{
                          display: 'flex',
                          gap: 8,
                          alignItems: 'center',
                          marginBottom: 14,
                        }}
                      >
                        <span
                          style={{
                            padding: '6px 14px',
                            background: '#1f6f54',
                            color: '#fff',
                            borderRadius: 8,
                            fontSize: 12.5,
                            fontWeight: 600,
                          }}
                        >
                          + New Task ▾
                        </span>
                        <span
                          style={{
                            padding: '5px 10px',
                            background: '#f6f2e9',
                            border: '1px solid #dfd6c5',
                            borderRadius: 8,
                            fontSize: 12,
                            color: '#6f6456',
                          }}
                        >
                          5 Compare Views
                        </span>
                      </div>
                      <p style={{ fontSize: 13, color: '#6f6456' }}>{copy.wipe.afterDesc}</p>
                    </div>
                  </div>
                </div>

                <div className="wipe-handle" style={{ left: `${wipePct}%` }}>
                  <div className="wipe-knob">↔</div>
                </div>
              </div>
              <div
                className="mono"
                style={{
                  marginTop: 10,
                  fontSize: 12,
                  color: 'var(--muted)',
                  textAlign: 'center',
                }}
              >
                {copy.wipe.dragHint} ({wipePct}%)
              </div>
            </div>
          )}

          {pane === 'anno' && (
            <div className="anno-grid">
              <button type="button" className="anno-canvas" onClick={handleAnnoClick}>
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    marginBottom: 16,
                  }}
                >
                  <strong style={{ fontSize: 14 }}>{copy.anno.canvasPrompt}</strong>
                  <span className="mono" style={{ fontSize: 11.5, color: 'var(--muted)' }}>
                    960 × 540px
                  </span>
                </div>
                <div
                  style={{
                    height: 52,
                    borderRadius: 8,
                    background: 'var(--raised)',
                    border: '1px solid var(--border)',
                    marginBottom: 12,
                  }}
                />
                <div
                  style={{
                    display: 'grid',
                    gridTemplateColumns: '1fr 1fr',
                    gap: 12,
                    height: 185,
                  }}
                >
                  <div
                    style={{
                      borderRadius: 8,
                      background: 'var(--raised)',
                      border: '1px solid var(--border)',
                    }}
                  />
                  <div
                    style={{
                      borderRadius: 8,
                      background: 'var(--raised)',
                      border: '1px solid var(--border)',
                    }}
                  />
                </div>
                <div className="anno-box" style={{ left: 22, top: 52, width: 210, height: 44 }}>
                  <span className="anno-num">1</span>
                </div>
                <div className="anno-box" style={{ left: '54%', top: 126, width: 155, height: 78 }}>
                  <span className="anno-num">2</span>
                </div>
                {addedBoxes.map((b) => (
                  <div
                    key={b.id}
                    className="anno-box"
                    style={{ left: b.x, top: b.y, width: 96, height: 44 }}
                  >
                    <span className="anno-num">{b.id}</span>
                  </div>
                ))}
              </button>

              <div className="anno-side">
                <div>
                  <div
                    className="mono"
                    style={{
                      fontSize: 12,
                      color: 'var(--accent)',
                      fontWeight: 700,
                      marginBottom: 10,
                    }}
                  >
                    {copy.anno.sideTitle}
                  </div>
                  <div className="anno-item">
                    <strong>#1</strong> {copy.anno.seed1}
                    <div className="mono" style={{ color: 'var(--muted)', fontSize: 11 }}>
                      rect(22, 52, 210×44)
                    </div>
                  </div>
                  <div className="anno-item">
                    <strong>#2</strong> {copy.anno.seed2}
                    <div className="mono" style={{ color: 'var(--muted)', fontSize: 11 }}>
                      rect(54%, 126, 155×78)
                    </div>
                  </div>
                  {addedBoxes.map((b) => (
                    <div key={b.id} className="anno-item">
                      <strong>#{b.id}</strong> {copy.anno.addedLabel}
                      <div className="mono" style={{ color: 'var(--muted)', fontSize: 11 }}>
                        rect({b.x}, {b.y}, 96×44)
                      </div>
                    </div>
                  ))}
                </div>
                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'center',
                    paddingTop: 10,
                    borderTop: '1px solid var(--border)',
                    gap: 8,
                  }}
                >
                  <span className="mono" style={{ fontSize: 11.5, color: 'var(--muted)' }}>
                    {copy.anno.footHint}
                  </span>
                  <button type="button" className="mini-reset" onClick={() => setAddedBoxes([])}>
                    {copy.anno.clear}
                  </button>
                </div>
              </div>
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
