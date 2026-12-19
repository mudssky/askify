import { useEffect, useState } from 'react'
import { Check, Copy, Database, HardDrive, Keyboard, Palette, Route, Shield, Sliders, Volume2 } from 'lucide-react'
import { copyToClipboard } from '../lib/clipboard'
import { playSoundCue, type SoundSettings } from '../lib/sound'
import type { HealthStatus, ModeConfig, QueueOrder, RoutingMode, SubmitShortcut, ThemeName } from '../lib/types'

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

const PROMPT_TEMPLATE = `需要向用户提问拍板、展示单份页面/截图/报告，或对比多个 UI 方案时，优先使用 \`abench\`（或 MCP \`agent_bench\`）而非终端内置 Ask UI：
- 提问决策：\`abench ask "<问题>" -o "<key>:<选项>" --allow-text\`（不阻塞可加 \`--no-wait\`）
- 单产物展示：\`abench push --title "<标题>" --url <URL> --wait\`（或 \`--file <路径>\`；超大素材用 \`--serve-assets\`）
- 多方案对比：\`abench push --title "<标题>" --manifest <manifest.json> --wait\`
- 批量免输 ID 回收：连续非阻塞推送后，用 \`abench wait\` 等本会话全部答完，或用 \`abench collect\` 一次拉取未消费回执
收到返回的 JSON 回执后按其中的 \`decision\`、\`selected_options\`、\`winner\`、\`comment\` 继续执行。`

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

  useEffect(() => {
    setDraft(mode)
  }, [mode])

  const handleSave = async () => {
    await onSaveMode(draft)
    setSavedNotice(true)
    window.setTimeout(() => setSavedNotice(false), 1800)
  }

  const handleCopyPrompt = async () => {
    const ok = await copyToClipboard(PROMPT_TEMPLATE, '已复制 AGENTS.md 接入提示词模板')
    if (ok) {
      setCopiedPrompt(true)
      window.setTimeout(() => setCopiedPrompt(false), 1800)
    }
  }

  return (
    <div className="flex-1 overflow-y-auto px-5 py-6 sm:px-8" style={{ background: 'var(--ab-surface)' }}>
      <div className="mx-auto flex max-w-3xl flex-col gap-6">
        <div>
          <h1 className="text-lg font-semibold" style={{ color: 'var(--ab-text)' }}>
            路由策略、队列调度与外观设置
          </h1>
          <p className="mt-1 text-xs" style={{ color: 'var(--ab-muted)' }}>
            配置实时同步到中心控制面，并持久化写入服务端 config.json。
          </p>
        </div>

        {/* 服务端运行状态概览 */}
        {health && (
          <section
            className="grid grid-cols-2 gap-px overflow-hidden rounded-lg border sm:grid-cols-4"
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

        {/* 三套内置皮肤 */}
        <section
          className="rounded-xl border p-4"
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
          className="rounded-xl border p-4"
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

        {/* 提示音效设置 */}
        <section
          className="rounded-xl border p-4"
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
        >
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-sm font-semibold">
              <Volume2 className="h-4 w-4" style={{ color: 'var(--ab-accent)' }} />
              <span>提示音效（Web Audio 零依赖合成，本机浏览器记忆）</span>
            </div>
            <label className="flex cursor-pointer items-center gap-2 text-xs font-medium">
              <input
                type="checkbox"
                checked={soundSettings.enabled}
                onChange={(e) =>
                  onSoundSettingsChange({ ...soundSettings, enabled: e.target.checked })
                }
              />
              <span>{soundSettings.enabled ? '已开启' : '已静音'}</span>
            </label>
          </div>

          <div className="space-y-3 text-xs">
            <div className="flex items-center gap-3">
              <span className="w-12 shrink-0" style={{ color: 'var(--ab-muted)' }}>
                音量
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
              <span className="font-mono-tabular w-10 text-right" style={{ color: 'var(--ab-muted)' }}>
                {Math.round(soundSettings.volume * 100)}%
              </span>
            </div>

            <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
              {(
                [
                  ['onIncoming', 'incoming', '新任务到达', '柔和双音风铃（紧急项三音提示）'],
                  ['onStepDone', 'step', '单条处理完成', '极轻 60ms 落子触觉音，连审不吵耳'],
                  ['onAllClear', 'clear', '全部待办清零', '温暖上行和弦琶音，配合清零特效'],
                ] as const
              ).map(([field, cue, label, desc]) => (
                <div
                  key={field}
                  className="flex flex-col justify-between gap-2 rounded-lg border p-3"
                  style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
                >
                  <label className="flex cursor-pointer items-start gap-2">
                    <input
                      type="checkbox"
                      checked={soundSettings[field]}
                      onChange={(e) =>
                        onSoundSettingsChange({ ...soundSettings, [field]: e.target.checked })
                      }
                      className="mt-0.5"
                    />
                    <span>
                      <span className="block font-semibold" style={{ color: 'var(--ab-text)' }}>
                        {label}
                      </span>
                      <span className="mt-0.5 block text-[11px] leading-snug" style={{ color: 'var(--ab-muted)' }}>
                        {desc}
                      </span>
                    </span>
                  </label>
                  <button
                    type="button"
                    onClick={() => playSoundCue(cue, soundSettings, true)}
                    className="self-start rounded border px-2 py-0.5 text-[11px] font-medium transition-colors hover:opacity-85"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  >
                    试听音效
                  </button>
                </div>
              ))}
            </div>
          </div>
        </section>

        {/* 三态决策路由 */}
        <section
          className="rounded-xl border p-4"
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
          className="rounded-xl border p-4"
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
          className="rounded-xl border p-4"
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
        >
          <div className="mb-2 flex items-center justify-between gap-2">
            <span className="text-xs font-semibold">AGENTS.md / CLAUDE.md 接入提示词模板</span>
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
    </div>
  )
}
