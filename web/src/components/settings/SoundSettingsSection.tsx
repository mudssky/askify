import { Play, RotateCcw, Upload, Volume2 } from 'lucide-react'
import { type ReactNode, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { uploadBlobFile } from '../../lib/api'
import { emitToast } from '../../lib/clipboard'
import {
  BUILTIN_SOUND_PRESETS,
  playSoundCue,
  type SoundCue,
  type SoundSettings,
} from '../../lib/sound'
import type { BuiltinSoundPreset, ModeConfig, SoundAsset } from '../../lib/types'

const MAX_SOUND_UPLOAD_BYTES = 5 * 1024 * 1024

const SOUND_SLOTS: readonly {
  cue: SoundCue
  toggleField: 'onIncoming' | 'onStepDone' | 'onAllClear'
}[] = [
  { cue: 'incoming', toggleField: 'onIncoming' },
  { cue: 'incoming_urgent', toggleField: 'onIncoming' },
  { cue: 'step', toggleField: 'onStepDone' },
  { cue: 'clear', toggleField: 'onAllClear' },
]

export interface SoundSettingsSectionProps {
  draft: ModeConfig
  soundSettings: SoundSettings
  saving: boolean
  onSoundSettingsChange: (next: SoundSettings) => void
  onPersistSoundMap: (
    nextSounds: Record<string, SoundAsset>,
    previewCue?: SoundCue,
  ) => Promise<void>
  renderScopeBadge: (scope: 'synced' | 'local') => ReactNode
}

export function SoundSettingsSection({
  draft,
  soundSettings,
  saving,
  onSoundSettingsChange,
  onPersistSoundMap,
  renderScopeBadge,
}: SoundSettingsSectionProps) {
  const { t } = useTranslation()
  const [uploadingCue, setUploadingCue] = useState<SoundCue | null>(null)
  const fileInputRefs = useRef<Partial<Record<SoundCue, HTMLInputElement | null>>>({})

  const handleSelectBuiltinPreset = async (cue: SoundCue, preset: BuiltinSoundPreset) => {
    const nextSounds: Record<string, SoundAsset> = {
      ...(draft.sounds ?? {}),
      [cue]: { source: 'builtin', preset },
    }
    await onPersistSoundMap(nextSounds, cue)
  }

  const handleApplyPresetAll = async (preset: BuiltinSoundPreset) => {
    const nextSounds: Record<string, SoundAsset> = { ...(draft.sounds ?? {}) }
    for (const slot of SOUND_SLOTS) {
      nextSounds[slot.cue] = { source: 'builtin', preset }
    }
    await onPersistSoundMap(nextSounds, 'clear')
    const label = BUILTIN_SOUND_PRESETS.find((p) => p.key === preset)?.label ?? preset
    emitToast(t('settingsView.toast.allSoundsSwitched', { label }), 'positive')
  }

  const handleUploadSoundFile = async (cue: SoundCue, file: File | undefined) => {
    if (!file) {
      return
    }
    if (file.size > MAX_SOUND_UPLOAD_BYTES) {
      emitToast(t('settingsView.toast.soundTooLarge'), 'negative')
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
      await onPersistSoundMap(nextSounds, cue)
      emitToast(
        t('settingsView.toast.soundUploaded', { name: meta.filename || file.name }),
        'positive',
      )
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.toast.soundUploadFailed'),
        'negative',
      )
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
    await onPersistSoundMap(nextSounds, cue)
    emitToast(t('settingsView.toast.soundReset'), 'info')
  }

  // 提示音效设置（4 套内置音色 + 自定义上传到 Blob/RustFS）
  return (
    <section
      id="sec-sounds"
      className="scroll-mt-4 rounded-xl border p-4"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-sm font-semibold">
          <Volume2 className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
          <span>{t('settingsView.sounds.title')}</span>
          {renderScopeBadge('synced')}
        </div>
        <label
          className="flex cursor-pointer items-center gap-2 text-xs font-medium"
          title={t('settingsView.sounds.muteTitle')}
        >
          <input
            type="checkbox"
            checked={soundSettings.enabled}
            onChange={(e) => onSoundSettingsChange({ ...soundSettings, enabled: e.target.checked })}
          />
          <span>
            {soundSettings.enabled
              ? t('settingsView.sounds.localEnabled')
              : t('settingsView.sounds.localMuted')}
          </span>
        </label>
      </div>

      <div className="space-y-3.5 text-xs">
        {/* 音量控制 + 一键切换整套内置风格 */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-[200px] flex-1 items-center gap-3">
            <span className="shrink-0" style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.sounds.defaultVolumeLabel')}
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
              onPointerUp={(e) => {
                const vol = Number((e.currentTarget as HTMLInputElement).value) / 100
                if (vol > 0) {
                  playSoundCue('step', { ...soundSettings, volume: vol }, draft.sounds, true)
                }
              }}
              onKeyUp={(e) => {
                if (
                  e.key === 'ArrowLeft' ||
                  e.key === 'ArrowRight' ||
                  e.key === 'ArrowUp' ||
                  e.key === 'ArrowDown'
                ) {
                  const vol = Number((e.currentTarget as HTMLInputElement).value) / 100
                  if (vol > 0) {
                    playSoundCue('step', { ...soundSettings, volume: vol }, draft.sounds, true)
                  }
                }
              }}
              className="flex-1"
            />
            <span
              className="font-mono-tabular w-9 text-right"
              style={{ color: 'var(--askify-muted)' }}
            >
              {Math.round(soundSettings.volume * 100)}%
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            <span style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.sounds.applyPresetAllLabel')}
            </span>
            {BUILTIN_SOUND_PRESETS.map((p) => (
              <button
                key={p.key}
                type="button"
                disabled={saving}
                onClick={() => void handleApplyPresetAll(p.key)}
                className="rounded border px-2 py-0.5 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
                title={p.desc}
              >
                {t(`settingsView.sounds.presetShort.${p.key}`)}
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
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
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
                      <span className="block font-semibold" style={{ color: 'var(--askify-text)' }}>
                        {t(`settingsView.sounds.slots.${slot.cue}.label`)}
                      </span>
                      <span
                        className="mt-0.5 block text-[0.79rem] leading-snug"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {t(`settingsView.sounds.slots.${slot.cue}.desc`)}
                      </span>
                    </span>
                  </label>

                  <button
                    type="button"
                    onClick={() => playSoundCue(slot.cue, soundSettings, draft.sounds, true)}
                    className="inline-flex shrink-0 items-center gap-1 rounded border px-2 py-1 text-[0.79rem] font-medium transition-colors hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <Play className="h-3 w-3" />
                    <span>{t('settingsView.sounds.previewBtn')}</span>
                  </button>
                </div>

                <div className="flex flex-wrap items-center gap-1.5">
                  {isCustom ? (
                    <>
                      <span
                        className="font-mono-tabular max-w-[170px] truncate rounded px-2 py-1 text-[0.79rem] font-medium"
                        style={{
                          background: 'var(--askify-accent-soft)',
                          color: 'var(--askify-accent)',
                        }}
                        title={asset.filename || asset.blob_id || asset.url}
                      >
                        {t('settingsView.sounds.customLabel', {
                          name: asset.filename || asset.blob_id || 'audio',
                        })}
                      </span>
                      <button
                        type="button"
                        disabled={saving || isUploading}
                        onClick={() => void handleResetSoundSlot(slot.cue)}
                        className="inline-flex items-center gap-1 rounded border px-2 py-1 text-[0.79rem] transition-colors hover:opacity-85"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-muted)',
                        }}
                      >
                        <RotateCcw className="h-3 w-3" />
                        <span>{t('settingsView.sounds.restoreBuiltinBtn')}</span>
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
                      className="h-7 flex-1 rounded border px-2 text-[0.82rem] outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      {BUILTIN_SOUND_PRESETS.map((p) => (
                        <option key={p.key} value={p.key}>
                          {t('settingsView.sounds.builtinOption', { label: p.label })}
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
                    className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.79rem] font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                    title={t('settingsView.sounds.uploadTitle')}
                  >
                    <Upload className="h-3 w-3" />
                    <span>
                      {isUploading
                        ? t('settingsView.sounds.uploading')
                        : t('settingsView.sounds.uploadBtn')}
                    </span>
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      </div>
    </section>
  )
}
