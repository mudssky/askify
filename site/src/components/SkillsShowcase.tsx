import { useEffect, useRef } from 'react'
import type { SiteCopy, SiteTheme } from '../i18n'

interface SkillsShowcaseProps {
  copy: SiteCopy['skills']
  theme: SiteTheme
}

export function SkillsShowcase({ copy, theme }: SkillsShowcaseProps) {
  const iframeRef = useRef<HTMLIFrameElement | null>(null)
  const initialThemeRef = useRef<SiteTheme>(theme)
  const demoHref = `${import.meta.env.BASE_URL}demos/askify-architecture-explainer.html?theme=${initialThemeRef.current}`
  const openHref = `${import.meta.env.BASE_URL}demos/askify-architecture-explainer.html?theme=${theme}`

  useEffect(() => {
    const win = iframeRef.current?.contentWindow
    if (!win) return
    try {
      win.postMessage({ type: 'askify:theme', theme }, window.location.origin)
    } catch {
      // ignore cross-origin postMessage errors
    }
  }, [theme])

  const handleLoad = () => {
    const win = iframeRef.current?.contentWindow
    if (!win) return
    try {
      win.postMessage({ type: 'askify:theme', theme }, window.location.origin)
    } catch {
      // ignore cross-origin postMessage errors
    }
  }

  return (
    <section id="skills" className="section container">
      <div className="sec-head">
        <div className="sec-kicker mono">{copy.kicker}</div>
        <h2 className="serif">{copy.title}</h2>
        <p>{copy.subtitle}</p>
      </div>

      <div className="feat-grid" style={{ marginBottom: 20 }}>
        {copy.cards.map((card) => (
          <article key={card.name} className="feat-card">
            <div className="skill-card-head">
              <span className="feat-num mono">{card.badge}</span>
              <code className="skill-name mono">{card.name}</code>
            </div>
            <h3>{card.title}</h3>
            <p>{card.desc}</p>
            <div className="feat-tags">
              {card.tags.map((tag) => (
                <span key={tag} className="tag">
                  {tag}
                </span>
              ))}
            </div>
          </article>
        ))}
      </div>

      <div className="shot-shell">
        <div className="skill-demo-bar">
          <div className="skill-demo-meta">
            <span className="dot-live" />
            <span className="mono">{copy.demoBadge}</span>
            <span className="skill-demo-hint">{copy.demoHint}</span>
          </div>
          <a
            className="pill-btn mono"
            href={openHref}
            target="_blank"
            rel="noreferrer"
            style={{ textDecoration: 'none' }}
          >
            {copy.openFullscreen} ↗
          </a>
        </div>

        <div className="skill-iframe-wrap">
          <iframe
            ref={iframeRef}
            title={copy.demoTitle}
            src={demoHref}
            className="skill-iframe"
            loading="lazy"
            onLoad={handleLoad}
          />
        </div>

        <div className="shot-foot">
          <span>{copy.demoCaption}</span>
          <code className="mono" style={{ fontSize: 12 }}>
            {copy.installCmd}
          </code>
        </div>
      </div>
    </section>
  )
}
