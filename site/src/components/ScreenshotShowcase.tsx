import { useEffect, useState } from 'react'
import type { SiteCopy } from '../i18n'

interface ScreenshotShowcaseProps {
  copy: SiteCopy['screenshots']
}

export function ScreenshotShowcase({ copy }: ScreenshotShowcaseProps) {
  const [activeId, setActiveId] = useState(copy.items[0].id)
  const [zoomed, setZoomed] = useState(false)

  const current = copy.items.find((it) => it.id === activeId) ?? copy.items[0]

  useEffect(() => {
    if (!zoomed) return
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') setZoomed(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [zoomed])

  return (
    <section id="screenshots" className="section container">
      <div className="sec-head">
        <div className="sec-kicker mono">{copy.kicker}</div>
        <h2 className="serif">{copy.title}</h2>
        <p>{copy.subtitle}</p>
      </div>

      <div className="shot-shell">
        <div className="shot-tabs" role="tablist">
          {copy.items.map((item) => (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={current.id === item.id}
              className={`t-tab ${current.id === item.id ? 'active' : ''}`}
              onClick={() => setActiveId(item.id)}
            >
              {item.tab}
            </button>
          ))}
        </div>

        <div className="shot-stage">
          <button
            type="button"
            className="shot-img-btn"
            aria-label={copy.zoomHint}
            onClick={() => setZoomed(true)}
          >
            <img src={`${import.meta.env.BASE_URL}${current.src}`} alt={current.alt} />
          </button>
        </div>

        <div className="shot-foot">
          <span>{current.caption}</span>
          <span className="mono" style={{ fontSize: 12 }}>
            {copy.zoomHint} ↗
          </span>
        </div>
      </div>

      {zoomed && (
        <div className="lightbox" role="dialog" aria-modal="true">
          <button
            type="button"
            className="lightbox-backdrop"
            aria-label={copy.close}
            onClick={() => setZoomed(false)}
          />
          <img src={`${import.meta.env.BASE_URL}${current.src}`} alt={current.alt} />
          <button type="button" className="lightbox-close" onClick={() => setZoomed(false)}>
            {copy.close} (Esc)
          </button>
        </div>
      )}
    </section>
  )
}
