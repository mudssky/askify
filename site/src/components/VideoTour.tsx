import { useEffect, useState } from 'react'
import type { SiteCopy, SiteLang } from '../i18n'

interface VideoTrackConfig {
  src: string
  vtt: string
  poster: string
  srclang: string
  label: string
  duration: string
  size: string
}

const RELEASE_TAG = 'v0.7.13'
const RELEASE_BASE = `https://github.com/mudssky/askify/releases/download/${RELEASE_TAG}`

const VIDEO_TRACKS: Record<SiteLang, VideoTrackConfig> = {
  zh: {
    src: `${RELEASE_BASE}/askify-intro-zh-720p.mp4`,
    vtt: 'media/intro-zh.vtt',
    poster: 'media/intro-poster-zh.jpg',
    srclang: 'zh-CN',
    label: '简体中文',
    duration: '2:22',
    size: '4.8 MB',
  },
  en: {
    src: `${RELEASE_BASE}/askify-intro-en-720p.mp4`,
    vtt: 'media/intro-en.vtt',
    poster: 'media/intro-poster-en.jpg',
    srclang: 'en',
    label: 'English',
    duration: '2:18',
    size: '5.0 MB',
  },
}

interface VideoTourProps {
  copy: SiteCopy['video']
  lang: SiteLang
}

export function VideoTour({ copy, lang }: VideoTourProps) {
  const [edition, setEdition] = useState<SiteLang>(lang)

  useEffect(() => {
    setEdition(lang)
  }, [lang])

  const track = VIDEO_TRACKS[edition]
  const base = import.meta.env.BASE_URL

  return (
    <section id="video-tour" className="section container">
      <div className="sec-head">
        <div className="sec-kicker mono">{copy.kicker}</div>
        <h2 className="serif">{copy.title}</h2>
        <p>{copy.subtitle}</p>
      </div>

      <div className="video-card">
        <div className="video-head">
          <div className="video-meta mono">
            <span>{copy.badge}</span>
            <span>·</span>
            <span>{track.duration}</span>
            <span>·</span>
            <span>720p · {track.size}</span>
          </div>
          <fieldset className="seg" aria-label={copy.editionLabel}>
            <button
              type="button"
              className={edition === 'zh' ? 'active' : ''}
              onClick={() => setEdition('zh')}
            >
              中文版
            </button>
            <button
              type="button"
              className={edition === 'en' ? 'active' : ''}
              onClick={() => setEdition('en')}
            >
              English
            </button>
          </fieldset>
        </div>

        <div className="video-stage">
          <video
            key={edition}
            controls
            preload="metadata"
            playsInline
            poster={`${base}${track.poster}`}
          >
            <source src={track.src} type="video/mp4" />
            <track
              kind="captions"
              srcLang={track.srclang}
              label={track.label}
              src={`${base}${track.vtt}`}
              default
            />
          </video>
        </div>

        <div className="video-foot">
          <span className="video-caption">{copy.caption}</span>
          <div className="video-actions">
            <a className="pill-btn mono" href={track.src} target="_blank" rel="noreferrer">
              {copy.downloadMp4} ({track.size}) ↗
            </a>
            <a className="pill-btn mono" href={`${base}${track.vtt}`} download>
              {copy.downloadVtt}
            </a>
          </div>
        </div>
      </div>
    </section>
  )
}
