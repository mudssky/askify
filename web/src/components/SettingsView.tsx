import { useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowUp,
  BellRing,
  Check,
  Copy,
  Database,
  ExternalLink,
  HardDrive,
  Keyboard,
  Palette,
  Play,
  RotateCcw,
  Route,
  Send,
  Shield,
  Sliders,
  Upload,
  Volume2,
} from 'lucide-react'
import {
  fetchDesktopStatus,
  triggerDesktopTestPopup,
  updateDesktopPrefs,
  uploadBlobFile,
} from '../lib/api'
import { copyToClipboard, emitToast } from '../lib/clipboard'
import {
  BUILTIN_SOUND_PRESETS,
  playSoundCue,
  type SoundCue,
  type SoundSettings,
} from '../lib/sound'
import type {
  BuiltinSoundPreset,
  DesktopPopupMode,
  DesktopPopupPosition,
  DesktopStatus,
  HealthStatus,
  ModeConfig,
  QueueOrder,
  RoutingMode,
  SoundAsset,
  SubmitShortcut,
  ThemeName,
} from '../lib/types'

interface SettingsViewProps {
  mode: ModeConfig
  health: HealthStatus | null
  theme: ThemeName
  submitShortcut: SubmitShortcut
  soundSettings: SoundSettings
  saving: boolean
  onSaveMode: (next: ModeConfig) => Promise<void>
  onThemeChange: (theme: ThemeName) => void
  onSubmitShortcutChange: (next: SubmitShortcut) => void
  onSoundSettingsChange: (next: SoundSettings) => void
}

const PROMPT_TEMPLATE = `需要向用户提问拍板、展示截图/原型/报告或发送单向提醒时，用 \`abench\`（不确定参数先跑 \`abench guide\`）。
发 ask/push 前在聊天窗口先写 1–2 行零废话核心摘要；需回复项必须阻塞等待或挂后台 \`abench wait\`，纯提醒走 \`abench notify\`。`

const MAX_SOUND_UPLOAD_BYTES = 5 * 1024 * 1024

const BASE_TOC_SECTIONS = [
  { id: 'sec-overview', label: '服务概览' },
  { id: 'sec-theme', label: '外观皮肤' },
  { id: 'sec-shortcuts', label: '提交快捷键' },
  { id: 'sec-sounds', label: '提示音效' },
  { id: 'sec-routing', label: '决策路由' },
  { id: 'sec-queue', label: '队列调度' },
  { id: 'sec-prompt', label: 'Agent 模板' },
] as const

const SOUND_SLOTS: readonly {
  cue: SoundCue
  toggleField: 'onIncoming' | 'onStepDone' | 'onAllClear'
  label: string
  desc: string
}[] = [
  {
    cue: 'incoming',
    toggleField: 'onIncoming',
    label: '新任务到达',
    desc: '新 pending 推送进入队列时提醒',
  },
  {
    cue: 'incoming_urgent',
    toggleField: 'onIncoming',
    label: '紧急 / 转人工',
    desc: 'urgent 优先级或主 Agent 升级转人工时提醒',
  },
  {
    cue: 'step',
    toggleField: 'onStepDone',
    label: '单条处理完成',
    desc: '提交一条后仍有待办时的轻触反馈音',
  },
  {
    cue: 'clear',
    toggleField: 'onAllClear',
    label: '全部待办清零',
    desc: '队列清空配合随机 Canvas 惊喜特效播放',
  },
]

export function SettingsView({
  mode,
  health,
  theme,
  submitShortcut,
  soundSettings,
  saving,
  onSaveMode,
  onThemeChange,
  onSubmitShortcutChange,
  onSoundSettingsChange,
}: SettingsViewProps) {
  const [draft, setDraft] = useState<ModeConfig>(mode)
  const [copiedPrompt, setCopiedPrompt] = useState(false)
  const [savedNotice, setSavedNotice] = useState(false)
  const [uploadingCue, setUploadingCue] = useState<SoundCue | null>(null)
  const [desktopStatus, setDesktopStatus] = useState<DesktopStatus | null>(null)
  const [desktopSaving, setDesktopSaving] = useState(false)
  const [testingPopup, setTestingPopup] = useState(false)
  const [activeSection, setActiveSection] = useState<string>(BASE_TOC_SECTIONS[0].id)

  const scrollContainerRef = useRef<HTMLDivElement | null>(null)
  const fileInputRefs = useRef<Partial<Record<SoundCue, HTMLInputElement | null>>>({})

  const tocSections = useMemo(() => {
    if (!desktopStatus) {
      return [...BASE_TOC_SECTIONS]
    }
    return [
      BASE_TOC_SECTIONS[0],
      { id: 'sec-desktop', label: '桌面弹窗' },
      ...BASE_TOC_SECTIONS.slice(1),
    ]
  }, [desktopStatus])

  // 自动探测是否运行在桌面壳网关下（纯浏览器访问时静默隐藏桌面端设置卡）
  useEffect(() => {
    let active = true
    void fetchDesktopStatus().then((st) => {
      if (active) {
        setDesktopStatus(st)
      }
    })
    return () => {
      active = false
    }
  }, [])

  useEffect(() => {
    setDraft(mode)
  }, [mode])

  // 监听滚动容器位置，自动高亮右侧/顶部大纲当前所在章节
  useEffect(() => {
    const container = scrollContainerRef.current
    if (!container) {
      return
    }
    const updateActive = () => {
      const containerTop = container.getBoundingClientRect().top
      let current: string = tocSections[0].id
      for (const sec of tocSections) {
        const el = container.querySelector<HTMLElement>(`#${sec.id}`)
        if (!el) {
          continue
        }
        const offset = el.getBoundingClientRect().top - containerTop
        if (offset <= 96) {
          current = sec.id
        }
      }
      setActiveSection(current)
    }
    updateActive()
    container.addEventListener('scroll', updateActive, { passive: true })
    return () => container.removeEventListener('scroll', updateActive)
  }, [tocSections])

  const handleDesktopPrefPatch = async (patch: {
    notify_enabled?: boolean
    close_to_tray?: boolean
    popup_mode?: DesktopPopupMode
    popup_position?: DesktopPopupPosition
  }) => {
    setDesktopSaving(true)
    try {
      const next = await updateDesktopPrefs(patch)
      setDesktopStatus(next)
      emitToast('桌面通知与弹窗偏好已保存', 'positive')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '保存桌面偏好失败', 'negative')
    } finally {
      setDesktopSaving(false)
    }
  }

  const handleSendTestPopup = async () => {
    setTestingPopup(true)
    try {
      await triggerDesktopTestPopup()
      emitToast('已触发桌面置顶测试弹窗', 'info')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '发送测试弹窗失败', 'negative')
    } finally {
      setTestingPopup(false)
    }
  }

  const scrollToSection = (sectionId: string) => {
    const container = scrollContainerRef.current
    if (!container) {
      return
    }
    const target = container.querySelector<HTMLElement>(`#${sectionId}`)
    if (!target) {
      return
    }
    setActiveSection(sectionId)
    target.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }

  const scrollToTop = () => {
    scrollContainerRef.current?.scrollTo({ top: 0, behavior: 'smooth' })
  }

  const handleSave = async () => {
    await onSaveMode(draft)
    setSavedNotice(true)
    emitToast('路由与队列设置已持久化', 'positive')
    window.setTimeout(() => setSavedNotice(false), 1800)
  }

  const handleCopyPrompt = async () => {
    const ok = await copyToClipboard(PROMPT_TEMPLATE, '已复制 AGENTS.md 接入提示词模板')
    if (ok) {
      setCopiedPrompt(true)
      window.setTimeout(() => setCopiedPrompt(false), 1800)
    }
  }

  const persistSoundMap = async (nextSounds: Record<string, SoundAsset>, previewCue?: SoundCue) => {
    const nextConfig: ModeConfig = {
      ...draft,
      sounds: nextSounds,
    }
    setDraft(nextConfig)
    await onSaveMode(nextConfig)
    if (previewCue) {
      playSoundCue(previewCue, soundSettings, nextSounds, true)
    }
  }

  const handleSelectBuiltinPreset = async (cue: SoundCue, preset: BuiltinSoundPreset) => {
    const nextSounds: Record<string, SoundAsset> = {
      ...(draft.sounds ?? {}),
      [cue]: { source: 'builtin', preset },
    }
    await persistSoundMap(nextSounds, cue)
  }

  const handleApplyPresetAll = async (preset: BuiltinSoundPreset) => {
    const nextSounds: Record<string, SoundAsset> = { ...(draft.sounds ?? {}) }
    for (const slot of SOUND_SLOTS) {
      nextSounds[slot.cue] = { source: 'builtin', preset }
    }
    await persistSoundMap(nextSounds, 'clear')
    const label = BUILTIN_SOUND_PRESETS.find((p) => p.key === preset)?.label ?? preset
    emitToast(`已将全部音效切换为「${label}」`, 'positive')
  }

  const handleUploadSoundFile = async (cue: SoundCue, file: File | undefined) => {
    if (!file) {
      return
    }
    if (file.size > MAX_SOUND_UPLOAD_BYTES) {
      emitToast('单个提示音文件不能超过 5 MB', 'negative')
      return
    }
    setUploadingCue(cue)
    try {
      const meta = await uploadBlobFile(file)
      const nextSounds: Record<string, SoundAsset> = {
        ...(draft.sounds ?? {}),
        [cue]: {
          source: 'blob',
          preset: draft.sounds?.[cue]?.preset ?? 'chime',
          blob_id: meta.id,
          filename: meta.filename || file.name,
        },
      }
      await persistSoundMap(nextSounds, cue)
      emitToast(`已上传自定义音效：${meta.filename || file.name}（全端同步）`, 'positive')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '音效上传失败', 'negative')
    } finally {
      setUploadingCue(null)
    }
  }

  const handleResetSoundSlot = async (cue: SoundCue) => {
    const nextSounds: Record<string, SoundAsset> = {
      ...(draft.sounds ?? {}),
      [cue]: {
        source: 'builtin',
        preset: draft.sounds?.[cue]?.preset ?? 'chime',
      },
    }
    await persistSoundMap(nextSounds, cue)
    emitToast('已恢复为内置合成音效', 'info')
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden" style={{ background: 'var(--ab-surface)' }}>
      {/* 窄屏顶部吸顶快捷目录条（宽屏自动由右侧大纲接管） */}
      <nav
        aria-label="设置页面目录"
        className="flex shrink-0 items-center gap-1.5 overflow-x-auto border-b px-4 py-2 text-xs lg:hidden"
        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
      >
        {tocSections.map((sec) => {
          const active = activeSection === sec.id
          return (
            <button
              key={sec.id}
              type="button"
              onClick={() => scrollToSection(sec.id)}
              className="shrink-0 rounded-full px-2.5 py-1 transition-colors"
              style={{
                background: active ? 'var(--ab-accent-soft)' : 'var(--ab-surface)',
                color: active ? 'var(--ab-accent)' : 'var(--ab-muted)',
                fontWeight: active ? 600 : 400,
                border: `1px solid ${active ? 'var(--ab-accent)' : 'var(--ab-border)'}`,
              }}
            >
              {sec.label}
            </button>
          )
        })}
      </nav>

      <div
        ref={scrollContainerRef}
        className="flex-1 overflow-y-auto px-5 py-6 sm:px-8"
      >
        <div className="mx-auto flex max-w-5xl items-start gap-8">
          {/* 左侧主设置内容流 */}
          <div className="min-w-0 flex-1 space-y-6 pb-16">
            <div id="sec-overview" className="scroll-mt-4">
              <h1 className="text-lg font-semibold" style={{ color: 'var(--ab-text)' }}>
                路由策略、队列调度与外观音效设置
              </h1>
              <p className="mt-1 text-xs" style={{ color: 'var(--ab-muted)' }}>
                路由、队列与自定义音效配置会实时同步至中心控制面并持久化写入 config.json，跨设备打开自动一致。
              </p>

              {/* 服务端运行状态概览 */}
              {health && (
                <section
                  className="mt-4 grid grid-cols-2 gap-px overflow-hidden rounded-lg border sm:grid-cols-4"
                  style={{ background: 'var(--ab-border)', borderColor: 'var(--ab-border)' }}
                >
                  <div className="p-3" style={{ background: 'var(--ab-raised)' }}>
                    <div className="flex items-center gap-1.5 text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                      <Database className="h-3.5 w-3.5" />
                      <span>数据库引擎</span>
                    </div>
                    <div className="font-mono-tabular mt-1 text-sm font-semibold">
                      {health.db_driver ?? 'sqlite'}
                    </div>
                  </div>
                  <div className="p-3" style={{ background: 'var(--ab-raised)' }}>
                    <div className="flex items-center gap-1.5 text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                      <HardDrive className="h-3.5 w-3.5" />
                      <span>资产存储</span>
                    </div>
                    <div className="font-mono-tabular mt-1 text-sm font-semibold">
                      {health.blob_driver ?? 'local'}
                      {health.direct_upload ? ' · 直传' : ''}
                    </div>
                  </div>
                  <div className="p-3" style={{ background: 'var(--ab-raised)' }}>
                    <div className="flex items-center gap-1.5 text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                      <Shield className="h-3.5 w-3.5" />
                      <span>访问鉴权</span>
                    </div>
                    <div className="font-mono-tabular mt-1 text-sm font-semibold">
                      {health.auth_required ? 'Token + Cookie' : 'Loopback 免鉴权'}
                    </div>
                  </div>
                  <div className="p-3" style={{ background: 'var(--ab-raised)' }}>
                    <div className="text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                      控制面版本
                    </div>
                    <div className="font-mono-tabular mt-1 text-sm font-semibold">{health.version}</div>
                  </div>
                </section>
              )}
            </div>

            {/* 桌面壳专属：置顶弹窗通知与托盘设置（仅在桌面端运行时自动出现） */}
            {desktopStatus && (
              <section
                id="sec-desktop"
                className="scroll-mt-4 rounded-xl border p-4"
                style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
              >
                <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 text-sm font-semibold">
                    <BellRing className="h-4 w-4" style={{ color: 'var(--ab-accent)' }} />
                    <span>桌面置顶弹窗与托盘通知（本机桌面端）</span>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={testingPopup}
                      onClick={() => void handleSendTestPopup()}
                      className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs font-medium transition-opacity disabled:opacity-50"
                      style={{
                        background: 'var(--ab-accent)',
                        color: 'var(--ab-accent-fg)',
                      }}
                    >
                      <Send className="h-3.5 w-3.5" />
                      <span>{testingPopup ? '发送中…' : '发送测试弹窗'}</span>
                    </button>
                    <a
                      href="/_desktop/setup"
                      className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-xs transition-colors hover:opacity-85"
                      style={{
                        borderColor: 'var(--ab-control)',
                        background: 'var(--ab-raised)',
                        color: 'var(--ab-text)',
                      }}
                    >
                      <ExternalLink className="h-3 w-3" />
                      <span>连接与缓存</span>
                    </a>
                  </div>
                </div>

                <p className="mb-3 text-xs leading-relaxed" style={{ color: 'var(--ab-muted)' }}>
                  自绘 AlwaysOnTop 浮窗绕过系统免打扰静默；单选 Ask（1–4 项）可直接点选或按数字键 1–4 极速回执，其余条目点击直达主窗。
                </p>

                <div className="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2">
                  <div>
                    <label
                      htmlFor="desktop-popup-mode"
                      className="mb-1 block font-medium"
                      style={{ color: 'var(--ab-muted)' }}
                    >
                      置顶弹窗触发时机
                    </label>
                    <select
                      id="desktop-popup-mode"
                      disabled={desktopSaving}
                      value={desktopStatus.popup_mode}
                      onChange={(e) =>
                        void handleDesktopPrefPatch({
                          popup_mode: e.target.value as DesktopPopupMode,
                        })
                      }
                      className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--ab-control)',
                        background: 'var(--ab-surface)',
                        color: 'var(--ab-text)',
                      }}
                    >
                      <option value="background">仅主窗后台或失焦时弹出（推荐）</option>
                      <option value="always">始终弹出置顶浮窗</option>
                      <option value="off">关闭置顶浮窗（仅用托盘/系统通知）</option>
                    </select>
                  </div>

                  <div>
                    <label
                      htmlFor="desktop-popup-position"
                      className="mb-1 block font-medium"
                      style={{ color: 'var(--ab-muted)' }}
                    >
                      弹窗停靠角落
                    </label>
                    <select
                      id="desktop-popup-position"
                      disabled={desktopSaving}
                      value={desktopStatus.popup_position}
                      onChange={(e) =>
                        void handleDesktopPrefPatch({
                          popup_position: e.target.value as DesktopPopupPosition,
                        })
                      }
                      className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--ab-control)',
                        background: 'var(--ab-surface)',
                        color: 'var(--ab-text)',
                      }}
                    >
                      <option value="top-right">屏幕右上角（默认）</option>
                      <option value="bottom-right">屏幕右下角（Windows 托盘上方）</option>
                    </select>
                  </div>
                </div>

                <div className="mt-3 flex flex-wrap gap-x-6 gap-y-2 text-xs">
                  <label className="flex cursor-pointer items-center gap-2">
                    <input
                      type="checkbox"
                      disabled={desktopSaving}
                      checked={desktopStatus.notify_enabled}
                      onChange={(e) =>
                        void handleDesktopPrefPatch({ notify_enabled: e.target.checked })
                      }
                    />
                    <span>同时发送系统原生通知横幅</span>
                  </label>

                  <label className="flex cursor-pointer items-center gap-2">
                    <input
                      type="checkbox"
                      disabled={desktopSaving}
                      checked={desktopStatus.close_to_tray}
                      onChange={(e) =>
                        void handleDesktopPrefPatch({ close_to_tray: e.target.checked })
                      }
                    />
                    <span>关闭主窗时最小化到系统托盘</span>
                  </label>
                </div>
              </section>
            )}

            {/* 三套内置皮肤 */}
            <section
              id="sec-theme"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
            >
              <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
                <Palette className="h-4 w-4" style={{ color: 'var(--ab-accent)' }} />
                <span>工作台皮肤（Web 主端与 ?embed=1 嵌入态共享）</span>
              </div>
              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                {(
                  [
                    ['sheet', '清爽工作纸', '低饱和蓝灰外框 + 白纸表面', '#f3f6f8', '#1b6c80'],
                    ['sepia', '护眼暖米', '长时间审阅柔和纸感', '#f1ece2', '#1f6f54'],
                    ['darkroom', '暗房深灰', '低眩光对比暗色界面', '#0e1013', '#34d399'],
                  ] as const
                ).map(([key, name, desc, bgSwatch, accentSwatch]) => {
                  const active = theme === key
                  return (
                    <button
                      key={key}
                      type="button"
                      onClick={() => onThemeChange(key)}
                      className="flex flex-col gap-1.5 rounded-lg border p-3 text-left transition-colors"
                      style={{
                        borderColor: active ? 'var(--ab-accent)' : 'var(--ab-border)',
                        background: active ? 'var(--ab-accent-soft)' : 'var(--ab-raised)',
                      }}
                    >
                      <div className="flex items-center justify-between">
                        <span className="text-xs font-semibold" style={{ color: 'var(--ab-text)' }}>
                          {name}
                        </span>
                        <span className="flex items-center gap-1">
                          <span
                            className="h-3.5 w-3.5 rounded-full border"
                            style={{ background: bgSwatch, borderColor: 'var(--ab-control)' }}
                          />
                          <span
                            className="h-3.5 w-3.5 rounded-full"
                            style={{ background: accentSwatch }}
                          />
                        </span>
                      </div>
                      <span className="text-[11.5px]" style={{ color: 'var(--ab-muted)' }}>
                        {desc}
                      </span>
                    </button>
                  )
                })}
              </div>
            </section>

            {/* 快捷键与提交偏好 */}
            <section
              id="sec-shortcuts"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
            >
              <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
                <Keyboard className="h-4 w-4" style={{ color: 'var(--ab-accent)' }} />
                <span>提交快捷键与键盘操作（本机浏览器自动记忆）</span>
              </div>
              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                {(
                  [
                    [
                      'ctrl_enter',
                      'Ctrl / ⌘ + Enter 提交（默认防误触）',
                      'Enter 换行，Ctrl/⌘+Enter 通过，Ctrl/⌘+Shift+Enter 打回修改',
                    ],
                    [
                      'enter',
                      'Enter 直接提交（高频连审模式）',
                      'Enter 通过，Shift+Enter 换行，Ctrl/⌘+Shift+Enter 打回修改',
                    ],
                  ] as const
                ).map(([key, title, desc]) => {
                  const active = submitShortcut === key
                  return (
                    <button
                      key={key}
                      type="button"
                      onClick={() => onSubmitShortcutChange(key)}
                      className="rounded-lg border p-3 text-left transition-colors"
                      style={{
                        borderColor: active ? 'var(--ab-accent)' : 'var(--ab-border)',
                        background: active ? 'var(--ab-accent-soft)' : 'var(--ab-raised)',
                      }}
                    >
                      <div className="text-xs font-semibold" style={{ color: 'var(--ab-text)' }}>
                        {title}
                      </div>
                      <div className="mt-1 text-[11.5px] leading-snug" style={{ color: 'var(--ab-muted)' }}>
                        {desc}
                      </div>
                    </button>
                  )
                })}
              </div>
              <div
                className="font-mono-tabular mt-3 flex flex-wrap gap-x-4 gap-y-1 text-[11px]"
                style={{ color: 'var(--ab-muted)' }}
              >
                <span>非输入态快捷：</span>
                <span>A 通过</span>
                <span>C / R 聚焦批注</span>
                <span>Q 队列</span>
                <span>? 快捷键面板</span>
                <span>F 沉浸全屏</span>
                <span>Esc 退出沉浸</span>
                <span>1–5 切对比视图</span>
                <span>← / → 翻页</span>
              </div>
            </section>

            {/* 提示音效设置（4 套内置音色 + 自定义上传到 Blob/RustFS） */}
            <section
              id="sec-sounds"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
            >
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-sm font-semibold">
                  <Volume2 className="h-4 w-4" style={{ color: 'var(--ab-accent)' }} />
                  <span>提示音效（内置 4 套音色 + 支持自定义上传全端同步）</span>
                </div>
                <label className="flex cursor-pointer items-center gap-2 text-xs font-medium">
                  <input
                    type="checkbox"
                    checked={soundSettings.enabled}
                    onChange={(e) =>
                      onSoundSettingsChange({ ...soundSettings, enabled: e.target.checked })
                    }
                  />
                  <span>{soundSettings.enabled ? '本机已开启' : '本机已静音'}</span>
                </label>
              </div>

              <div className="space-y-3.5 text-xs">
                {/* 音量控制 + 一键切换整套内置风格 */}
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex min-w-[200px] flex-1 items-center gap-3">
                    <span className="shrink-0" style={{ color: 'var(--ab-muted)' }}>
                      本机音量
                    </span>
                    <input
                      type="range"
                      min={0}
                      max={100}
                      step={5}
                      value={Math.round(soundSettings.volume * 100)}
                      onChange={(e) =>
                        onSoundSettingsChange({
                          ...soundSettings,
                          volume: Number(e.target.value) / 100,
                        })
                      }
                      className="flex-1"
                    />
                    <span className="font-mono-tabular w-9 text-right" style={{ color: 'var(--ab-muted)' }}>
                      {Math.round(soundSettings.volume * 100)}%
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-1.5">
                    <span style={{ color: 'var(--ab-muted)' }}>一键套用内置风格：</span>
                    {BUILTIN_SOUND_PRESETS.map((p) => (
                      <button
                        key={p.key}
                        type="button"
                        disabled={saving}
                        onClick={() => void handleApplyPresetAll(p.key)}
                        className="rounded border px-2 py-0.5 text-[11px] transition-colors hover:opacity-85 disabled:opacity-50"
                        style={{
                          borderColor: 'var(--ab-border)',
                          background: 'var(--ab-raised)',
                          color: 'var(--ab-text)',
                        }}
                        title={p.desc}
                      >
                        {p.label.replace('（默认）', '')}
                      </button>
                    ))}
                  </div>
                </div>

                {/* 4 个事件槽位独立配置 */}
                <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                  {SOUND_SLOTS.map((slot) => {
                    const asset = draft.sounds?.[slot.cue]
                    const isCustom = asset?.source === 'blob' || asset?.source === 'url'
                    const currentPreset: BuiltinSoundPreset = asset?.preset ?? 'chime'
                    const isUploading = uploadingCue === slot.cue
                    return (
                      <div
                        key={slot.cue}
                        className="flex flex-col justify-between gap-2.5 rounded-lg border p-3"
                        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
                      >
                        <div className="flex items-start justify-between gap-2">
                          <label className="flex cursor-pointer items-start gap-2">
                            <input
                              type="checkbox"
                              checked={soundSettings[slot.toggleField]}
                              onChange={(e) =>
                                onSoundSettingsChange({
                                  ...soundSettings,
                                  [slot.toggleField]: e.target.checked,
                                })
                              }
                              className="mt-0.5"
                            />
                            <span>
                              <span className="block font-semibold" style={{ color: 'var(--ab-text)' }}>
                                {slot.label}
                              </span>
                              <span className="mt-0.5 block text-[11px] leading-snug" style={{ color: 'var(--ab-muted)' }}>
                                {slot.desc}
                              </span>
                            </span>
                          </label>

                          <button
                            type="button"
                            onClick={() => playSoundCue(slot.cue, soundSettings, draft.sounds, true)}
                            className="inline-flex shrink-0 items-center gap-1 rounded border px-2 py-1 text-[11px] font-medium transition-colors hover:opacity-85"
                            style={{
                              borderColor: 'var(--ab-control)',
                              background: 'var(--ab-surface)',
                              color: 'var(--ab-text)',
                            }}
                          >
                            <Play className="h-3 w-3" />
                            <span>试听</span>
                          </button>
                        </div>

                        <div className="flex flex-wrap items-center gap-1.5">
                          {isCustom ? (
                            <>
                              <span
                                className="font-mono-tabular max-w-[170px] truncate rounded px-2 py-1 text-[11px] font-medium"
                                style={{
                                  background: 'var(--ab-accent-soft)',
                                  color: 'var(--ab-accent)',
                                }}
                                title={asset.filename || asset.blob_id || asset.url}
                              >
                                自定义：{asset.filename || asset.blob_id || 'audio'}
                              </span>
                              <button
                                type="button"
                                disabled={saving || isUploading}
                                onClick={() => void handleResetSoundSlot(slot.cue)}
                                className="inline-flex items-center gap-1 rounded border px-2 py-1 text-[11px] transition-colors hover:opacity-85"
                                style={{
                                  borderColor: 'var(--ab-border)',
                                  background: 'var(--ab-surface)',
                                  color: 'var(--ab-muted)',
                                }}
                              >
                                <RotateCcw className="h-3 w-3" />
                                <span>恢复内置</span>
                              </button>
                            </>
                          ) : (
                            <select
                              value={currentPreset}
                              disabled={saving || isUploading}
                              onChange={(e) =>
                                void handleSelectBuiltinPreset(
                                  slot.cue,
                                  e.target.value as BuiltinSoundPreset,
                                )
                              }
                              className="h-7 flex-1 rounded border px-2 text-[11.5px] outline-none"
                              style={{
                                borderColor: 'var(--ab-control)',
                                background: 'var(--ab-surface)',
                                color: 'var(--ab-text)',
                              }}
                            >
                              {BUILTIN_SOUND_PRESETS.map((p) => (
                                <option key={p.key} value={p.key}>
                                  内置 · {p.label}
                                </option>
                              ))}
                            </select>
                          )}

                          <input
                            ref={(el) => {
                              fileInputRefs.current[slot.cue] = el
                            }}
                            type="file"
                            accept="audio/*,.mp3,.wav,.ogg,.m4a,.webm"
                            className="hidden"
                            onChange={(e) => {
                              const file = e.target.files?.[0]
                              e.target.value = ''
                              void handleUploadSoundFile(slot.cue, file)
                            }}
                          />
                          <button
                            type="button"
                            disabled={saving || isUploading}
                            onClick={() => fileInputRefs.current[slot.cue]?.click()}
                            className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[11px] font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                            style={{
                              borderColor: 'var(--ab-control)',
                              background: 'var(--ab-surface)',
                              color: 'var(--ab-text)',
                            }}
                            title="上传 MP3 / WAV / OGG / M4A 音频（最大 5MB，自动存入对象存储跨端同步）"
                          >
                            <Upload className="h-3 w-3" />
                            <span>{isUploading ? '上传中…' : '上传音频'}</span>
                          </button>
                        </div>
                      </div>
                    )
                  })}
                </div>
              </div>
            </section>

            {/* 三态决策路由 */}
            <section
              id="sec-routing"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
            >
              <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
                <Route className="h-4 w-4" style={{ color: 'var(--ab-accent)' }} />
                <span>三态决策路由（Responder）</span>
              </div>

              <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                {(
                  [
                    ['manual', '人工审阅 (manual)', '新条目进入队列等待真人确认'],
                    ['auto', '全自动规则 (auto)', '自动勾选推荐项或按预设文本回复（尊重 --require-human）'],
                    ['supervisor', '主 Agent 托管 (supervisor)', '保持 pending 由主 Agent 订阅代答或升级转人工'],
                  ] as const
                ).map(([key, title, desc]) => {
                  const active = draft.default_mode === key
                  return (
                    <button
                      key={key}
                      type="button"
                      onClick={() => setDraft((prev) => ({ ...prev, default_mode: key as RoutingMode }))}
                      className="rounded-lg border p-3 text-left transition-colors"
                      style={{
                        borderColor: active ? 'var(--ab-accent)' : 'var(--ab-border)',
                        background: active ? 'var(--ab-accent-soft)' : 'var(--ab-raised)',
                      }}
                    >
                      <div className="text-xs font-semibold" style={{ color: 'var(--ab-text)' }}>
                        {title}
                      </div>
                      <div className="mt-1 text-[11.5px] leading-snug" style={{ color: 'var(--ab-muted)' }}>
                        {desc}
                      </div>
                    </button>
                  )
                })}
              </div>

              <div className="mt-4 space-y-3">
                <div>
                  <label className="mb-1 block text-xs font-medium" style={{ color: 'var(--ab-muted)' }}>
                    全自动默认答复指令（auto_reply）
                  </label>
                  <input
                    type="text"
                    value={draft.auto_reply}
                    onChange={(e) => setDraft((prev) => ({ ...prev, auto_reply: e.target.value }))}
                    className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  />
                </div>

                <label className="flex cursor-pointer items-center gap-2 text-xs">
                  <input
                    type="checkbox"
                    checked={draft.auto_pick_recommended}
                    onChange={(e) =>
                      setDraft((prev) => ({ ...prev, auto_pick_recommended: e.target.checked }))
                    }
                  />
                  <span>全自动模式下，若提问卡含 recommended 推荐选项则优先自动选中</span>
                </label>
              </div>
            </section>

            {/* 多 Agent 并发队列调度 */}
            <section
              id="sec-queue"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
            >
              <div className="mb-3 flex items-center gap-2 text-sm font-semibold">
                <Sliders className="h-4 w-4" style={{ color: 'var(--ab-accent)' }} />
                <span>多 Agent 并发队列调度（QueueConfig）</span>
              </div>

              <div className="space-y-3 text-xs">
                <div>
                  <label className="mb-1 block font-medium" style={{ color: 'var(--ab-muted)' }}>
                    队列排序规则
                  </label>
                  <select
                    value={draft.queue.order}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        queue: { ...prev.queue, order: e.target.value as QueueOrder },
                      }))
                    }
                    className="h-8 w-full rounded-md border px-2.5 text-xs outline-none sm:w-80"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  >
                    <option value="priority_fifo">优先级降序 + 先到先得（推荐，避免早到的 Agent 饿死）</option>
                    <option value="priority_lifo">优先级降序 + 最新优先</option>
                    <option value="fifo">纯先到先得（FIFO）</option>
                    <option value="lifo">纯最新优先（LIFO）</option>
                  </select>
                </div>

                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    checked={draft.queue.auto_advance}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        queue: { ...prev.queue, auto_advance: e.target.checked },
                      }))
                    }
                  />
                  <span>处理完当前条目后自动平滑切入队列下一条待处理项（连审不中断）</span>
                </label>

                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    checked={draft.queue.boost_escalated}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        queue: { ...prev.queue, boost_escalated: e.target.checked },
                      }))
                    }
                  />
                  <span>主 Agent 升级转人工的条目自动置顶</span>
                </label>

                <label className="flex cursor-pointer items-center gap-2">
                  <input
                    type="checkbox"
                    checked={draft.queue.boost_ask}
                    onChange={(e) =>
                      setDraft((prev) => ({
                        ...prev,
                        queue: { ...prev.queue, boost_ask: e.target.checked },
                      }))
                    }
                  />
                  <span>阻塞式 Ask 提问未显式传优先级时自动提权为 high</span>
                </label>
              </div>

              <div className="mt-4 flex items-center gap-3">
                <button
                  type="button"
                  disabled={saving}
                  onClick={() => void handleSave()}
                  className="inline-flex h-8 items-center gap-1.5 rounded-md px-3.5 text-xs font-semibold transition-opacity disabled:opacity-50"
                  style={{
                    background: 'var(--ab-accent)',
                    color: 'var(--ab-accent-fg)',
                  }}
                >
                  <Check className="h-3.5 w-3.5" />
                  <span>{saving ? '保存中…' : '保存路由与队列设置'}</span>
                </button>
                {savedNotice && (
                  <span className="text-xs font-medium" style={{ color: 'var(--ab-positive)' }}>
                    已同步并持久化
                  </span>
                )}
              </div>
            </section>

            {/* 替代内置 Ask UI 的极简提示词模板 */}
            <section
              id="sec-prompt"
              className="scroll-mt-4 rounded-xl border p-4"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
            >
              <div className="mb-2 flex items-center justify-between gap-2">
                <div>
                  <span className="text-xs font-semibold">AGENTS.md / CLAUDE.md 极简接入提示词（2 行）</span>
                  <p className="mt-0.5 text-[11px]" style={{ color: 'var(--ab-muted)' }}>
                    平时不占上下文，Agent 调用时按需执行 <code className="font-mono-tabular">abench guide</code> 获取与当前版本一致的命令示例与等待策略。
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => void handleCopyPrompt()}
                  className="inline-flex items-center gap-1 rounded border px-2 py-1 text-[11.5px]"
                  style={{
                    borderColor: 'var(--ab-control)',
                    background: 'var(--ab-surface)',
                    color: 'var(--ab-text)',
                  }}
                >
                  {copiedPrompt ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                  <span>{copiedPrompt ? '已复制' : '复制模板'}</span>
                </button>
              </div>
              <pre
                className="font-mono-tabular overflow-x-auto whitespace-pre-wrap rounded-md border p-3 text-[11.5px] leading-relaxed"
                style={{
                  borderColor: 'var(--ab-border)',
                  background: 'var(--ab-surface)',
                  color: 'var(--ab-text)',
                }}
              >
                {PROMPT_TEMPLATE}
              </pre>
            </section>
          </div>

          {/* 宽屏右侧吸顶目录大纲（TOC） */}
          <aside
            aria-label="页面大纲"
            className="sticky top-0 hidden w-44 shrink-0 flex-col gap-3 pt-1 lg:flex"
          >
            <div
              className="rounded-xl border p-3"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
            >
              <div
                className="mb-2 px-1.5 text-[11px] font-semibold uppercase tracking-wider"
                style={{ color: 'var(--ab-muted)' }}
              >
                设置目录
              </div>
              <nav className="flex flex-col gap-0.5 text-xs">
                {tocSections.map((sec) => {
                  const active = activeSection === sec.id
                  return (
                    <button
                      key={sec.id}
                      type="button"
                      onClick={() => scrollToSection(sec.id)}
                      className="flex items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors"
                      style={{
                        background: active ? 'var(--ab-accent-soft)' : 'transparent',
                        color: active ? 'var(--ab-accent)' : 'var(--ab-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      <span
                        className="h-1.5 w-1.5 rounded-full"
                        style={{
                          background: active ? 'var(--ab-accent)' : 'transparent',
                        }}
                      />
                      <span>{sec.label}</span>
                    </button>
                  )
                })}
              </nav>
              <div className="mt-2.5 border-t pt-2" style={{ borderColor: 'var(--ab-border)' }}>
                <button
                  type="button"
                  onClick={scrollToTop}
                  className="inline-flex w-full items-center justify-center gap-1 rounded-md py-1 text-[11px] transition-colors hover:opacity-80"
                  style={{ color: 'var(--ab-muted)' }}
                >
                  <ArrowUp className="h-3 w-3" />
                  <span>回到顶部</span>
                </button>
              </div>
            </div>
          </aside>
        </div>
      </div>
    </div>
  )
}
