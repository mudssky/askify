import { useEffect, useState } from 'react'
import { InteractiveTheater } from './components/InteractiveTheater'
import { ScreenshotShowcase } from './components/ScreenshotShowcase'
import { SkillsShowcase } from './components/SkillsShowcase'
import { VideoTour } from './components/VideoTour'
import { SITE_COPY, type SiteLang, type SiteTheme } from './i18n'

const GITHUB_REPO = 'https://github.com/mudssky/askify'
const GITHUB_RELEASES = `${GITHUB_REPO}/releases`

const THEMES: readonly SiteTheme[] = ['sepia', 'sheet', 'darkroom']

function readInitialTheme(): SiteTheme {
  try {
    const saved = localStorage.getItem('askify-site:theme')
    if (saved === 'sepia' || saved === 'sheet' || saved === 'darkroom') {
      return saved
    }
  } catch {
    // ignore storage errors
  }
  return 'sepia'
}

function readInitialLang(): SiteLang {
  try {
    const saved = localStorage.getItem('askify-site:lang')
    if (saved === 'zh' || saved === 'en') {
      return saved
    }
    if (typeof navigator !== 'undefined' && navigator.language.toLowerCase().startsWith('en')) {
      return 'en'
    }
  } catch {
    // ignore
  }
  return 'zh'
}

export function App() {
  const [theme, setTheme] = useState<SiteTheme>(readInitialTheme)
  const [lang, setLang] = useState<SiteLang>(readInitialLang)
  const [qsTab, setQsTab] = useState<'mcp' | 'cli' | 'docker'>('mcp')
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const copy = SITE_COPY[lang]

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme)
    try {
      localStorage.setItem('askify-site:theme', theme)
    } catch {
      // ignore
    }
  }, [theme])

  useEffect(() => {
    document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en'
    try {
      localStorage.setItem('askify-site:lang', lang)
    } catch {
      // ignore
    }
  }, [lang])

  const activeQuickstart =
    copy.quickstart.tabs.find((t) => t.id === qsTab) ?? copy.quickstart.tabs[0]

  const handleCopy = async (id: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text)
    } catch {
      // ignore clipboard restrictions in non-HTTPS contexts
    }
    setCopiedId(id)
    window.setTimeout(() => setCopiedId((prev) => (prev === id ? null : prev)), 1500)
  }

  return (
    <>
      <header className="nav">
        <div className="container nav-inner">
          <a className="brand" href="#top">
            <img src={`${import.meta.env.BASE_URL}favicon.svg`} alt="" width={26} height={26} />
            <span>askify</span>
            <span className="brand-tag mono">MIT</span>
          </a>

          <nav className="nav-links">
            <a href="#playground">{copy.nav.playground}</a>
            <a href="#video-tour">{copy.nav.video}</a>
            <a href="#screenshots">{copy.nav.screenshots}</a>
            <a href="#skills">{copy.nav.skills}</a>
            <a href="#features">{copy.nav.features}</a>
            <a href="#quickstart">{copy.nav.quickstart}</a>
            <a href={GITHUB_REPO} target="_blank" rel="noreferrer">
              {copy.nav.github} ↗
            </a>
          </nav>

          <div className="nav-controls">
            <fieldset className="seg" aria-label="Theme">
              {THEMES.map((t) => (
                <button
                  key={t}
                  type="button"
                  className={theme === t ? 'active' : ''}
                  onClick={() => setTheme(t)}
                >
                  {copy.nav.themes[t]}
                </button>
              ))}
            </fieldset>
            <button
              type="button"
              className="pill-btn mono"
              onClick={() => setLang((prev) => (prev === 'zh' ? 'en' : 'zh'))}
            >
              {lang === 'zh' ? 'EN' : '中文'}
            </button>
          </div>
        </div>
      </header>

      <main id="top">
        <section className="hero container">
          <div className="eyebrow">
            <span className="dot-live" />
            <span>{copy.hero.eyebrow}</span>
          </div>
          <h1 className="serif">
            {copy.hero.titlePrefix}
            <em>{copy.hero.titleEmphasis}</em>
            {copy.hero.titleSuffix}
          </h1>
          <p className="hero-sub">{copy.hero.subtitle}</p>
          <div className="cta-row">
            <a className="btn-primary" href="#quickstart">
              {copy.hero.ctaDesktop}
            </a>
            <a className="btn-secondary" href="#playground">
              {copy.hero.ctaPlay}
            </a>
          </div>
          <div className="hero-meta mono">
            {copy.hero.meta.map((item) => (
              <span key={item}>{item}</span>
            ))}
          </div>
        </section>

        <InteractiveTheater copy={copy.theater} />

        <VideoTour copy={copy.video} lang={lang} />

        <ScreenshotShowcase copy={copy.screenshots} />

        <SkillsShowcase copy={copy.skills} theme={theme} />

        <section id="features" className="section container">
          <div className="sec-head">
            <div className="sec-kicker mono">{copy.features.kicker}</div>
            <h2 className="serif">{copy.features.title}</h2>
            <p>{copy.features.subtitle}</p>
          </div>
          <div className="feat-grid">
            {copy.features.cards.map((card) => (
              <article key={card.num} className="feat-card">
                <span className="feat-num mono">{card.num}</span>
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
        </section>

        <section id="quickstart" className="section container">
          <div className="sec-head">
            <div className="sec-kicker mono">{copy.quickstart.kicker}</div>
            <h2 className="serif">{copy.quickstart.title}</h2>
            <p>{copy.quickstart.subtitle}</p>
          </div>
          <div className="qs-box">
            <div className="qs-tabs" role="tablist">
              {copy.quickstart.tabs.map((tab) => (
                <button
                  key={tab.id}
                  type="button"
                  role="tab"
                  aria-selected={qsTab === tab.id}
                  className={`qs-tab ${qsTab === tab.id ? 'active' : ''}`}
                  onClick={() => setQsTab(tab.id)}
                >
                  {tab.label}
                </button>
              ))}
            </div>
            <div className="qs-panel">
              <div>
                <h3 style={{ marginBottom: 8 }}>{activeQuickstart.heading}</h3>
                <p style={{ fontSize: 14, color: 'var(--muted)', marginBottom: 14 }}>
                  {activeQuickstart.desc}
                </p>
                {activeQuickstart.cta && (
                  <a
                    className="btn-primary"
                    href={GITHUB_RELEASES}
                    target="_blank"
                    rel="noreferrer"
                    style={{ height: 38, fontSize: 13.5 }}
                  >
                    {activeQuickstart.cta}
                  </a>
                )}
              </div>
              <pre className="code-block mono">
                <button
                  type="button"
                  className="copy-btn"
                  onClick={() => handleCopy(activeQuickstart.id, activeQuickstart.code)}
                >
                  {copiedId === activeQuickstart.id ? copy.quickstart.copied : copy.quickstart.copy}
                </button>
                <code>{activeQuickstart.code}</code>
              </pre>
            </div>
          </div>
        </section>

        <section id="oss" className="section container">
          <div className="oss-banner">
            <div style={{ maxWidth: 620 }}>
              <div className="sec-kicker mono">{copy.oss.kicker}</div>
              <h2 className="serif" style={{ fontSize: 26, marginBottom: 6 }}>
                {copy.oss.title}
              </h2>
              <p style={{ fontSize: 14.5, color: 'var(--muted)' }}>{copy.oss.desc}</p>
            </div>
            <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
              <a className="btn-primary" href={GITHUB_REPO} target="_blank" rel="noreferrer">
                {copy.oss.repoBtn}
              </a>
              <a className="btn-secondary" href={GITHUB_RELEASES} target="_blank" rel="noreferrer">
                {copy.oss.releaseBtn}
              </a>
            </div>
          </div>
          <footer className="footer">
            <span>{copy.oss.footerLeft}</span>
            <span className="mono">{copy.oss.footerRight}</span>
          </footer>
        </section>
      </main>
    </>
  )
}
