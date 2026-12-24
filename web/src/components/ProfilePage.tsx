import {
  Camera,
  Check,
  Copy,
  KeyRound,
  Laptop,
  Link2,
  LogOut,
  Monitor,
  Plus,
  RefreshCw,
  RotateCcw,
  Settings,
  Shield,
  ShieldCheck,
  Shuffle,
  Trash2,
  Unlink,
  X,
} from 'lucide-react'
import { type ChangeEvent, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  createMyToken,
  fetchMeProfile,
  fetchMySessions,
  fetchMyTokens,
  fetchOnlineDesktopDevices,
  openDesktopExternalURL,
  revokeMySession,
  revokeMyToken,
  startMyDingTalkBind,
  unbindMyDingTalk,
  updateMyProfile,
  uploadMyAvatar,
} from '../lib/api'
import {
  AVATAR_PRESET_STYLES,
  type AvatarPresetStyle,
  formatPresetAvatarUrl,
  generateRandomAvatarSeed,
  parseAvatarSource,
} from '../lib/avatar'
import { copyToClipboard, emitToast } from '../lib/clipboard'
import type {
  CreatedPersonalAccessToken,
  DesktopDeviceInfo,
  MeProfileStats,
  PersonalAccessToken,
  UserSession,
  UserSummary,
} from '../lib/types'
import { UserAvatar } from './UserAvatar'

interface ProfilePageProps {
  user: UserSummary
  dingtalkEnabled?: boolean
  isDesktopShell?: boolean
  onUserUpdated: (next: UserSummary) => void
  onOpenSettings: () => void
  onLogout: () => void
}

interface PendingCropImage {
  objectUrl: string
  width: number
  height: number
  fileName: string
  image: HTMLImageElement
}

function summarizeUserAgent(ua?: string): string {
  const raw = (ua ?? '').trim()
  if (!raw) {
    return 'Web Browser'
  }
  const browser = raw.includes('Edg/')
    ? 'Edge'
    : raw.includes('Chrome/')
      ? 'Chrome'
      : raw.includes('Firefox/')
        ? 'Firefox'
        : raw.includes('Safari/')
          ? 'Safari'
          : raw.slice(0, 32)
  const os = raw.includes('Windows')
    ? 'Windows'
    : raw.includes('Mac OS X')
      ? 'macOS'
      : raw.includes('Linux')
        ? 'Linux'
        : ''
  return os ? `${browser} · ${os}` : browser
}

export function ProfilePage({
  user,
  dingtalkEnabled = false,
  isDesktopShell = false,
  onUserUpdated,
  onOpenSettings,
  onLogout,
}: ProfilePageProps) {
  const { t } = useTranslation()
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const previewCanvasRef = useRef<HTMLCanvasElement | null>(null)

  const [stats, setStats] = useState<MeProfileStats | null>(null)
  const [tokens, setTokens] = useState<PersonalAccessToken[]>([])
  const [sessions, setSessions] = useState<UserSession[]>([])
  const [devices, setDevices] = useState<DesktopDeviceInfo[]>([])
  const [loading, setLoading] = useState(true)

  // Avatar editing state
  const [savingAvatar, setSavingAvatar] = useState(false)
  const [cropState, setCropState] = useState<PendingCropImage | null>(null)
  const [cropZoom, setCropZoom] = useState(1.1)
  const [cropOffsetX, setCropOffsetX] = useState(0)
  const [cropOffsetY, setCropOffsetY] = useState(0)

  // Profile & password state
  const [displayName, setDisplayName] = useState(user.display_name)
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [savingProfile, setSavingProfile] = useState(false)
  const [bindingDingTalk, setBindingDingTalk] = useState(false)
  const [unbindingDingTalk, setUnbindingDingTalk] = useState(false)

  // PAT state
  const [tokenName, setTokenName] = useState('')
  const [tokenDays, setTokenDays] = useState('0')
  const [creatingToken, setCreatingToken] = useState(false)
  const [justCreated, setJustCreated] = useState<CreatedPersonalAccessToken | null>(null)
  const [copiedKey, setCopiedKey] = useState('')

  useEffect(() => {
    setDisplayName(user.display_name)
  }, [user.display_name])

  const parsedAvatar = useMemo(
    () => parseAvatarSource(user.avatar_url, user.username || user.id),
    [user.avatar_url, user.username, user.id],
  )
  const activeStyle: AvatarPresetStyle =
    parsedAvatar.kind === 'preset' ? parsedAvatar.style : 'monogram'
  const activeSeed =
    parsedAvatar.kind === 'preset' ? parsedAvatar.seed : user.username || user.id || 'askify'

  const reloadAll = useCallback(async () => {
    setLoading(true)
    try {
      const [meRes, tokRes, sessRes, devRes] = await Promise.all([
        fetchMeProfile().catch(() => null),
        fetchMyTokens().catch(() => []),
        fetchMySessions().catch(() => []),
        fetchOnlineDesktopDevices().catch(() => null),
      ])
      if (meRes?.user) {
        onUserUpdated(meRes.user)
      }
      if (meRes?.stats) {
        setStats(meRes.stats)
      }
      setTokens(tokRes)
      setSessions(sessRes)
      setDevices(devRes?.devices ?? [])
    } finally {
      setLoading(false)
    }
  }, [onUserUpdated])

  useEffect(() => {
    void reloadAll()
  }, [reloadAll])

  // 消费钉钉绑定回调查询参数（?dingtalk_bind=ok 或 ?dingtalk_bind_error=...）
  useEffect(() => {
    if (typeof window === 'undefined') {
      return
    }
    const params = new URLSearchParams(window.location.search)
    const bindResult = (params.get('dingtalk_bind') || '').trim()
    const bindErr = (params.get('dingtalk_bind_error') || '').trim()
    if (!bindResult && !bindErr) {
      return
    }
    params.delete('dingtalk_bind')
    params.delete('dingtalk_bind_error')
    const nextSearch = params.toString()
    const nextURL = `${window.location.pathname}${nextSearch ? `?${nextSearch}` : ''}${window.location.hash}`
    window.history.replaceState(window.history.state, '', nextURL)

    if (bindResult === 'ok') {
      emitToast(t('profilePage.dingtalkBindSuccess'), 'positive')
      void reloadAll()
      return
    }
    const errMap: Record<string, string> = {
      dingtalk_already_bound: t('profilePage.dingtalkBindConflict'),
      dingtalk_token_failed: t('profilePage.dingtalkBindFailed'),
      dingtalk_profile_failed: t('profilePage.dingtalkBindFailed'),
    }
    emitToast(errMap[bindErr] || t('profilePage.dingtalkBindFailed'), 'negative')
  }, [reloadAll, t])

  const handleBindDingTalk = useCallback(async () => {
    setBindingDingTalk(true)
    try {
      const res = await startMyDingTalkBind('/profile')
      if (isDesktopShell) {
        const opened = await openDesktopExternalURL(res.authorize_url)
        setBindingDingTalk(false)
        if (opened) {
          emitToast(t('profilePage.dingtalkBindOpenedExternal'), 'info')
          const onFocus = () => {
            window.removeEventListener('focus', onFocus)
            void reloadAll()
          }
          window.addEventListener('focus', onFocus)
          return
        }
      }
      window.location.assign(res.authorize_url)
    } catch (e) {
      emitToast(e instanceof Error ? e.message : t('profilePage.dingtalkBindFailed'), 'negative')
      setBindingDingTalk(false)
    }
  }, [isDesktopShell, reloadAll, t])

  const handleUnbindDingTalk = useCallback(async () => {
    setUnbindingDingTalk(true)
    try {
      const res = await unbindMyDingTalk()
      onUserUpdated(res.user)
      emitToast(t('profilePage.dingtalkUnbindSuccess'), 'positive')
    } catch (e) {
      emitToast(e instanceof Error ? e.message : t('profilePage.dingtalkUnbindFailed'), 'negative')
    } finally {
      setUnbindingDingTalk(false)
    }
  }, [onUserUpdated, t])

  // Draw circular avatar crop preview onto canvas
  useEffect(() => {
    if (!cropState || !previewCanvasRef.current) {
      return
    }
    const canvas = previewCanvasRef.current
    const ctx = canvas.getContext('2d')
    if (!ctx) {
      return
    }
    const size = canvas.width
    ctx.clearRect(0, 0, size, size)
    const baseScale = Math.max(size / cropState.width, size / cropState.height)
    const scale = baseScale * cropZoom
    const drawW = cropState.width * scale
    const drawH = cropState.height * scale
    const maxShiftX = Math.max(0, (drawW - size) / 2)
    const maxShiftY = Math.max(0, (drawH - size) / 2)
    const dx = (size - drawW) / 2 + (cropOffsetX / 100) * maxShiftX
    const dy = (size - drawH) / 2 + (cropOffsetY / 100) * maxShiftY
    ctx.drawImage(cropState.image, dx, dy, drawW, drawH)
  }, [cropState, cropZoom, cropOffsetX, cropOffsetY])

  const clearCrop = useCallback(() => {
    setCropState((prev) => {
      if (prev) {
        URL.revokeObjectURL(prev.objectUrl)
      }
      return null
    })
    setCropZoom(1.1)
    setCropOffsetX(0)
    setCropOffsetY(0)
    if (fileInputRef.current) {
      fileInputRef.current.value = ''
    }
  }, [])

  useEffect(() => {
    return () => {
      if (cropState) {
        URL.revokeObjectURL(cropState.objectUrl)
      }
    }
  }, [cropState])

  const handleSelectAvatarFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) {
      return
    }
    if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) {
      emitToast(t('profilePage.avatarInvalidType'), 'negative')
      return
    }
    if (file.size > 2 * 1024 * 1024) {
      emitToast(t('profilePage.avatarTooLarge'), 'negative')
      return
    }
    const objectUrl = URL.createObjectURL(file)
    const img = new Image()
    img.onload = () => {
      setCropState((prev) => {
        if (prev) {
          URL.revokeObjectURL(prev.objectUrl)
        }
        return {
          objectUrl,
          width: img.naturalWidth || img.width || 256,
          height: img.naturalHeight || img.height || 256,
          fileName: file.name || 'avatar.png',
          image: img,
        }
      })
      setCropZoom(1.1)
      setCropOffsetX(0)
      setCropOffsetY(0)
    }
    img.onerror = () => {
      URL.revokeObjectURL(objectUrl)
      emitToast(t('profilePage.avatarInvalidType'), 'negative')
    }
    img.src = objectUrl
  }

  const handleConfirmCropUpload = async () => {
    if (!cropState || !previewCanvasRef.current || savingAvatar) {
      return
    }
    setSavingAvatar(true)
    try {
      const blob = await new Promise<Blob | null>((resolve) => {
        previewCanvasRef.current?.toBlob((b) => resolve(b), 'image/png')
      })
      if (!blob) {
        throw new Error(t('profilePage.avatarUploadFailed'))
      }
      const res = await uploadMyAvatar(blob, 'avatar.png')
      onUserUpdated(res.user)
      clearCrop()
      emitToast(t('profilePage.avatarUpdated'), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('profilePage.avatarUploadFailed'),
        'negative',
      )
    } finally {
      setSavingAvatar(false)
    }
  }

  const handleSelectPresetStyle = async (style: AvatarPresetStyle, nextSeed?: string) => {
    if (savingAvatar) {
      return
    }
    setSavingAvatar(true)
    try {
      const seed = nextSeed ?? activeSeed
      const res = await updateMyProfile({
        avatar_url: formatPresetAvatarUrl(style, seed),
      })
      onUserUpdated(res.user)
      emitToast(t('profilePage.avatarUpdated'), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('profilePage.avatarUploadFailed'),
        'negative',
      )
    } finally {
      setSavingAvatar(false)
    }
  }

  const handleResetAvatar = async () => {
    if (savingAvatar) {
      return
    }
    setSavingAvatar(true)
    try {
      const res = await updateMyProfile({ avatar_url: '' })
      onUserUpdated(res.user)
      emitToast(t('profilePage.avatarResetDone'), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('profilePage.avatarUploadFailed'),
        'negative',
      )
    } finally {
      setSavingAvatar(false)
    }
  }

  const handleSaveProfile = async () => {
    if (savingProfile) {
      return
    }
    setSavingProfile(true)
    try {
      const res = await updateMyProfile({
        display_name: displayName.trim() || undefined,
        ...(newPassword ? { current_password: currentPassword, new_password: newPassword } : {}),
      })
      onUserUpdated(res.user)
      setCurrentPassword('')
      setNewPassword('')
      emitToast(t('accountSection.profileSaved'), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('accountSection.profileSaveFailed'),
        'negative',
      )
    } finally {
      setSavingProfile(false)
    }
  }

  const handleCreateToken = async () => {
    if (creatingToken) {
      return
    }
    setCreatingToken(true)
    try {
      const days = Number.parseInt(tokenDays, 10)
      const created = await createMyToken({
        name: tokenName.trim() || 'CLI / Desktop',
        expires_in_days: Number.isFinite(days) && days > 0 ? days : 0,
      })
      setJustCreated(created)
      setTokenName('')
      await reloadAll()
      emitToast(t('accountSection.tokenCreated'), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('accountSection.tokenCreateFailed'),
        'negative',
      )
    } finally {
      setCreatingToken(false)
    }
  }

  const handleRevokeToken = async (id: string) => {
    try {
      await revokeMyToken(id)
      await reloadAll()
      emitToast(t('accountSection.tokenRevoked'), 'info')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('accountSection.tokenRevokeFailed'),
        'negative',
      )
    }
  }

  const handleRevokeSession = async (sess: UserSession) => {
    try {
      await revokeMySession(sess.id)
      if (sess.current) {
        onLogout()
        return
      }
      await reloadAll()
      emitToast(t('profilePage.sessionRevoked'), 'info')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('profilePage.sessionRevokeFailed'),
        'negative',
      )
    }
  }

  const handleCopy = async (text: string, key: string) => {
    await copyToClipboard(text)
    setCopiedKey(key)
    window.setTimeout(() => setCopiedKey(''), 1600)
  }

  const serverOrigin =
    typeof window !== 'undefined' ? window.location.origin : 'https://askify.example.com'
  const cliSnippet = justCreated
    ? `askify profile add team --server ${serverOrigin} --token ${justCreated.plaintext} --use`
    : ''
  const isAdmin = user.role === 'admin'

  const styleLabels: Record<AvatarPresetStyle, string> = {
    monogram: t('profilePage.styleMonogram'),
    bauhaus: t('profilePage.styleBauhaus'),
    orbit: t('profilePage.styleOrbit'),
    identicon: t('profilePage.styleIdenticon'),
  }

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-y-auto px-5 py-6 sm:px-8"
      style={{ background: 'var(--askify-surface)', color: 'var(--askify-text)' }}
    >
      <div className="mx-auto w-full max-w-5xl space-y-6">
        {/* Top page header */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="text-lg font-semibold">{t('profilePage.title')}</h1>
            <p className="mt-0.5 text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('profilePage.subtitle')}
            </p>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onOpenSettings}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            >
              <Settings className="h-3.5 w-3.5" />
              <span>{t('profilePage.openSettingsBtn')}</span>
            </button>
            <button
              type="button"
              onClick={onLogout}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-negative)',
              }}
            >
              <LogOut className="h-3.5 w-3.5" />
              <span>{t('accountSection.logoutBtn')}</span>
            </button>
          </div>
        </div>

        {/* Two-column body */}
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-[320px_minmax(0,1fr)]">
          {/* Left column: Avatar & Identity + Stats */}
          <div className="space-y-5">
            <section
              className="rounded-xl border p-5"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
              }}
            >
              <div className="flex flex-col items-center text-center">
                <UserAvatar user={user} size={96} className="shadow-sm" />
                <div className="mt-3 flex items-center gap-1.5">
                  <span className="text-base font-semibold">
                    {user.display_name || user.username}
                  </span>
                  <span
                    className="inline-flex items-center gap-0.5 rounded-full px-2 py-0.5 text-[0.7rem] font-medium"
                    style={{
                      background: isAdmin ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                      color: isAdmin ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      border: '1px solid var(--askify-border)',
                    }}
                  >
                    {isAdmin && <ShieldCheck className="h-3 w-3" />}
                    {isAdmin ? t('accountSection.roleAdmin') : t('accountSection.roleMember')}
                  </span>
                </div>
                <div className="mt-0.5 text-xs" style={{ color: 'var(--askify-muted)' }}>
                  @{user.username}
                </div>
                {user.dingtalk_bound && (
                  <span
                    className="mt-2 inline-flex items-center rounded-full px-2.5 py-0.5 text-[0.72rem] font-medium"
                    style={{
                      background: 'var(--askify-positive-bg)',
                      color: 'var(--askify-positive)',
                    }}
                  >
                    {t('profilePage.dingtalkBoundBadge')}
                  </span>
                )}
              </div>

              {/* Avatar upload & crop */}
              <div
                className="mt-5 space-y-3 border-t pt-4"
                style={{ borderColor: 'var(--askify-border)' }}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs font-semibold">{t('profilePage.avatarTitle')}</span>
                  <div className="flex items-center gap-1.5">
                    <input
                      ref={fileInputRef}
                      type="file"
                      accept="image/png,image/jpeg,image/webp"
                      onChange={handleSelectAvatarFile}
                      className="hidden"
                      aria-label={t('profilePage.uploadAvatarBtn')}
                    />
                    <button
                      type="button"
                      disabled={savingAvatar}
                      onClick={() => fileInputRef.current?.click()}
                      className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-[0.74rem] font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <Camera className="h-3.5 w-3.5" />
                      <span>{t('profilePage.uploadAvatarBtn')}</span>
                    </button>
                  </div>
                </div>

                {/* Inline circular canvas cropper */}
                {cropState && (
                  <div
                    className="space-y-2.5 rounded-lg border p-3"
                    style={{
                      borderColor: 'var(--askify-accent)',
                      background: 'var(--askify-surface)',
                    }}
                  >
                    <div className="flex items-center justify-between text-xs font-medium">
                      <span>{t('profilePage.cropTitle')}</span>
                      <button
                        type="button"
                        onClick={clearCrop}
                        className="rounded p-0.5 hover:opacity-80"
                        aria-label={t('common.close')}
                      >
                        <X className="h-3.5 w-3.5" />
                      </button>
                    </div>
                    <div className="flex justify-center">
                      <canvas
                        ref={previewCanvasRef}
                        width={256}
                        height={256}
                        className="h-36 w-36 rounded-full border shadow-inner"
                        style={{ borderColor: 'var(--askify-border)' }}
                      />
                    </div>
                    <div className="space-y-1.5 text-[0.72rem]">
                      <label className="flex items-center justify-between gap-2">
                        <span style={{ color: 'var(--askify-muted)' }}>
                          {t('profilePage.cropZoom')}
                        </span>
                        <input
                          type="range"
                          min={1}
                          max={3}
                          step={0.05}
                          value={cropZoom}
                          onChange={(e) => setCropZoom(Number(e.target.value))}
                          className="w-36 accent-[var(--askify-accent)]"
                        />
                      </label>
                      <label className="flex items-center justify-between gap-2">
                        <span style={{ color: 'var(--askify-muted)' }}>
                          {t('profilePage.cropPosX')}
                        </span>
                        <input
                          type="range"
                          min={-100}
                          max={100}
                          step={2}
                          value={cropOffsetX}
                          onChange={(e) => setCropOffsetX(Number(e.target.value))}
                          className="w-36 accent-[var(--askify-accent)]"
                        />
                      </label>
                      <label className="flex items-center justify-between gap-2">
                        <span style={{ color: 'var(--askify-muted)' }}>
                          {t('profilePage.cropPosY')}
                        </span>
                        <input
                          type="range"
                          min={-100}
                          max={100}
                          step={2}
                          value={cropOffsetY}
                          onChange={(e) => setCropOffsetY(Number(e.target.value))}
                          className="w-36 accent-[var(--askify-accent)]"
                        />
                      </label>
                    </div>
                    <div className="flex justify-end gap-2 pt-1">
                      <button
                        type="button"
                        onClick={clearCrop}
                        className="h-7 rounded-md border px-2.5 text-xs"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-raised)',
                        }}
                      >
                        {t('common.cancel')}
                      </button>
                      <button
                        type="button"
                        disabled={savingAvatar}
                        onClick={() => void handleConfirmCropUpload()}
                        className="h-7 rounded-md px-3 text-xs font-medium disabled:opacity-50"
                        style={{
                          background: 'var(--askify-accent)',
                          color: 'var(--askify-accent-fg)',
                        }}
                      >
                        {t('profilePage.cropUploadBtn')}
                      </button>
                    </div>
                  </div>
                )}

                {/* 4 offline preset styles */}
                <div>
                  <div className="mb-2 text-[0.74rem]" style={{ color: 'var(--askify-muted)' }}>
                    {t('profilePage.presetStylesLabel')}
                  </div>
                  <div className="grid grid-cols-4 gap-2">
                    {AVATAR_PRESET_STYLES.map((style) => {
                      const selected =
                        parsedAvatar.kind === 'preset' && parsedAvatar.style === style
                      return (
                        <button
                          key={style}
                          type="button"
                          disabled={savingAvatar}
                          onClick={() => void handleSelectPresetStyle(style)}
                          className="flex flex-col items-center gap-1 rounded-lg border p-1.5 text-[0.68rem] transition-colors disabled:opacity-50"
                          style={{
                            borderColor: selected ? 'var(--askify-accent)' : 'var(--askify-border)',
                            background: selected
                              ? 'var(--askify-accent-soft)'
                              : 'var(--askify-surface)',
                            color: selected ? 'var(--askify-accent)' : 'var(--askify-muted)',
                          }}
                        >
                          <UserAvatar
                            user={user}
                            size={40}
                            avatarOverride={formatPresetAvatarUrl(style, activeSeed)}
                          />
                          <span className="truncate font-medium">{styleLabels[style]}</span>
                        </button>
                      )
                    })}
                  </div>
                </div>

                {/* Reroll seed & reset buttons */}
                <div className="flex flex-wrap items-center gap-2 pt-1">
                  <button
                    type="button"
                    disabled={savingAvatar}
                    onClick={() =>
                      void handleSelectPresetStyle(
                        activeStyle,
                        generateRandomAvatarSeed(user.username),
                      )
                    }
                    className="inline-flex h-7 flex-1 items-center justify-center gap-1.5 rounded-md border px-2.5 text-[0.74rem] font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <Shuffle className="h-3.5 w-3.5" />
                    <span>{t('profilePage.rerollSeedBtn')}</span>
                  </button>
                  <button
                    type="button"
                    disabled={savingAvatar || !user.avatar_url}
                    onClick={() => void handleResetAvatar()}
                    className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-[0.74rem] transition-opacity hover:opacity-85 disabled:opacity-45"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    <RotateCcw className="h-3 w-3" />
                    <span>{t('profilePage.resetAvatarBtn')}</span>
                  </button>
                </div>
              </div>
            </section>

            {/* Personal stats summary card */}
            <section
              className="rounded-xl border p-4"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
              }}
            >
              <div className="mb-3 flex items-center justify-between">
                <h2 className="text-xs font-semibold">{t('profilePage.statsTitle')}</h2>
                <button
                  type="button"
                  onClick={() => void reloadAll()}
                  className="rounded p-1 hover:opacity-80"
                  title={t('common.refresh')}
                >
                  <RefreshCw
                    className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`}
                    style={{ color: 'var(--askify-muted)' }}
                  />
                </button>
              </div>
              <div className="grid grid-cols-2 gap-2 text-xs">
                {(
                  [
                    [t('profilePage.statPending'), stats?.pending_items ?? 0],
                    [t('profilePage.statReviewed'), stats?.reviewed_items ?? 0],
                    [
                      t('profilePage.statTokens'),
                      stats?.active_tokens ?? tokens.filter((x) => !x.revoked_at).length,
                    ],
                    [t('profilePage.statSessions'), stats?.active_sessions ?? sessions.length],
                  ] as const
                ).map(([label, value]) => (
                  <div
                    key={label}
                    className="rounded-lg border px-3 py-2"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                    }}
                  >
                    <div className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                      {label}
                    </div>
                    <div className="font-mono-tabular mt-0.5 text-base font-semibold">{value}</div>
                  </div>
                ))}
              </div>
            </section>
          </div>

          {/* Right column: Profile/Password, PATs, Sessions, Online Devices */}
          <div className="space-y-5">
            {/* 1. Display name & password */}
            <section
              className="rounded-xl border p-5"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
              }}
            >
              <h2 className="mb-3 text-sm font-semibold">{t('profilePage.basicInfoTitle')}</h2>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div>
                  <label
                    htmlFor="profile-display-name"
                    className="mb-1 block text-[0.75rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('auth.displayNameLabel')}
                  </label>
                  <input
                    id="profile-display-name"
                    type="text"
                    value={displayName}
                    onChange={(e) => setDisplayName(e.target.value)}
                    className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
                <div>
                  <label
                    htmlFor="profile-cur-pwd"
                    className="mb-1 block text-[0.75rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('accountSection.currentPasswordLabel')}
                  </label>
                  <input
                    id="profile-cur-pwd"
                    type="password"
                    value={currentPassword}
                    onChange={(e) => setCurrentPassword(e.target.value)}
                    placeholder={t('accountSection.optionalPlaceholder')}
                    className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
                <div>
                  <label
                    htmlFor="profile-new-pwd"
                    className="mb-1 block text-[0.75rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('accountSection.newPasswordLabel')}
                  </label>
                  <div className="flex gap-2">
                    <input
                      id="profile-new-pwd"
                      type="password"
                      value={newPassword}
                      onChange={(e) => setNewPassword(e.target.value)}
                      placeholder={t('accountSection.newPasswordPlaceholder')}
                      className="h-8 min-w-0 flex-1 rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    />
                    <button
                      type="button"
                      disabled={savingProfile}
                      onClick={() => void handleSaveProfile()}
                      className="h-8 shrink-0 rounded-md px-3 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-50"
                      style={{
                        background: 'var(--askify-accent)',
                        color: 'var(--askify-accent-fg)',
                      }}
                    >
                      {t('common.save')}
                    </button>
                  </div>
                </div>
              </div>
            </section>

            {/* 1.5 DingTalk account binding */}
            {(dingtalkEnabled || user.dingtalk_bound) && (
              <section
                className="rounded-xl border p-5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 text-sm font-semibold">
                      <Link2
                        className="h-4 w-4 shrink-0"
                        style={{ color: 'var(--askify-accent)' }}
                      />
                      <span>{t('profilePage.dingtalkSectionTitle')}</span>
                      <span
                        className="rounded-full px-2 py-0.5 text-[0.7rem] font-medium"
                        style={{
                          background: user.dingtalk_bound
                            ? 'var(--askify-positive-bg)'
                            : 'var(--askify-surface)',
                          color: user.dingtalk_bound
                            ? 'var(--askify-positive)'
                            : 'var(--askify-muted)',
                          border: user.dingtalk_bound ? 'none' : '1px solid var(--askify-border)',
                        }}
                      >
                        {user.dingtalk_bound
                          ? t('profilePage.dingtalkBoundBadge')
                          : t('profilePage.dingtalkUnboundBadge')}
                      </span>
                    </div>
                    <p className="mt-1 text-xs" style={{ color: 'var(--askify-muted)' }}>
                      {user.dingtalk_bound
                        ? user.has_password
                          ? t('profilePage.dingtalkBoundDesc')
                          : t('profilePage.dingtalkUnbindRequiresLocalAuth')
                        : t('profilePage.dingtalkUnboundDesc')}
                    </p>
                  </div>

                  {user.dingtalk_bound ? (
                    <button
                      type="button"
                      disabled={unbindingDingTalk || !user.has_password}
                      onClick={() => void handleUnbindDingTalk()}
                      className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md border px-3 text-xs font-medium transition-opacity hover:opacity-85 disabled:cursor-not-allowed disabled:opacity-45"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <Unlink className="h-3.5 w-3.5" />
                      <span>{t('profilePage.dingtalkUnbindBtn')}</span>
                    </button>
                  ) : (
                    <button
                      type="button"
                      disabled={bindingDingTalk}
                      onClick={() => void handleBindDingTalk()}
                      className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-50"
                      style={{
                        background: 'var(--askify-accent)',
                        color: 'var(--askify-accent-fg)',
                      }}
                    >
                      <Link2 className="h-3.5 w-3.5" />
                      <span>{t('profilePage.dingtalkBindBtn')}</span>
                    </button>
                  )}
                </div>
              </section>
            )}

            {/* 2. Personal Access Tokens (PAT) */}
            <section
              className="space-y-3 rounded-xl border p-5"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
              }}
            >
              <div>
                <div className="flex items-center gap-1.5 text-sm font-semibold">
                  <KeyRound className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                  <span>{t('accountSection.patTitle')}</span>
                </div>
                <p className="mt-0.5 text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('accountSection.patDesc')}
                </p>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <input
                  type="text"
                  value={tokenName}
                  onChange={(e) => setTokenName(e.target.value)}
                  placeholder={t('accountSection.patNamePlaceholder')}
                  className="h-8 min-w-[180px] flex-1 rounded-md border px-2.5 text-xs outline-none"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                />
                <select
                  value={tokenDays}
                  onChange={(e) => setTokenDays(e.target.value)}
                  className="h-8 rounded-md border px-2 text-xs outline-none"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <option value="0">{t('accountSection.patNeverExpire')}</option>
                  <option value="30">{t('accountSection.pat30Days')}</option>
                  <option value="90">{t('accountSection.pat90Days')}</option>
                  <option value="365">{t('accountSection.pat365Days')}</option>
                </select>
                <button
                  type="button"
                  disabled={creatingToken}
                  onClick={() => void handleCreateToken()}
                  className="inline-flex h-8 items-center gap-1.5 rounded-md px-3 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-50"
                  style={{
                    background: 'var(--askify-accent)',
                    color: 'var(--askify-accent-fg)',
                  }}
                >
                  <Plus className="h-3.5 w-3.5" />
                  <span>{t('accountSection.patCreateBtn')}</span>
                </button>
              </div>

              {justCreated && (
                <div
                  className="space-y-2 rounded-lg border p-3 text-xs"
                  style={{
                    borderColor: 'var(--askify-positive)',
                    background: 'var(--askify-positive-bg)',
                  }}
                >
                  <div className="flex items-center gap-1.5 font-semibold">
                    <Shield className="h-3.5 w-3.5" />
                    <span>{t('accountSection.patCreatedNotice')}</span>
                  </div>
                  <div className="flex items-center gap-2">
                    <code
                      className="font-mono-tabular min-w-0 flex-1 overflow-x-auto rounded border px-2 py-1 text-[0.74rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      {justCreated.plaintext}
                    </code>
                    <button
                      type="button"
                      onClick={() => void handleCopy(justCreated.plaintext, 'pat')}
                      className="inline-flex h-7 shrink-0 items-center gap-1 rounded border px-2 text-[0.72rem]"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      {copiedKey === 'pat' ? (
                        <Check className="h-3.5 w-3.5" />
                      ) : (
                        <Copy className="h-3.5 w-3.5" />
                      )}
                      <span>{t('common.copy')}</span>
                    </button>
                  </div>
                  <div className="flex items-center gap-2">
                    <code
                      className="font-mono-tabular min-w-0 flex-1 overflow-x-auto rounded border px-2 py-1 text-[0.72rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      {cliSnippet}
                    </code>
                    <button
                      type="button"
                      onClick={() => void handleCopy(cliSnippet, 'cli')}
                      className="inline-flex h-7 shrink-0 items-center gap-1 rounded border px-2 text-[0.72rem]"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      {copiedKey === 'cli' ? (
                        <Check className="h-3.5 w-3.5" />
                      ) : (
                        <Copy className="h-3.5 w-3.5" />
                      )}
                      <span>{t('accountSection.copyCliBtn')}</span>
                    </button>
                  </div>
                </div>
              )}

              {tokens.length === 0 ? (
                <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('accountSection.patEmpty')}
                </div>
              ) : (
                <div
                  className="divide-y rounded-lg border"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  {tokens.map((tok) => {
                    const revoked = Boolean(tok.revoked_at)
                    return (
                      <div
                        key={tok.id}
                        className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs"
                      >
                        <div className="min-w-0">
                          <div className="flex items-center gap-2">
                            <span className="font-medium">{tok.name}</span>
                            <code
                              className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.72rem]"
                              style={{
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {tok.prefix}...
                            </code>
                            {revoked && (
                              <span
                                className="rounded px-1.5 py-0.5 text-[0.7rem]"
                                style={{
                                  background: 'var(--askify-negative-bg)',
                                  color: 'var(--askify-negative)',
                                }}
                              >
                                {t('accountSection.patRevokedBadge')}
                              </span>
                            )}
                          </div>
                          <div
                            className="mt-0.5 text-[0.72rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {t('accountSection.patLastUsed', {
                              time: tok.last_used_at
                                ? new Date(tok.last_used_at).toLocaleString()
                                : t('accountSection.patNeverUsed'),
                            })}
                          </div>
                        </div>
                        {!revoked && (
                          <button
                            type="button"
                            onClick={() => void handleRevokeToken(tok.id)}
                            className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.72rem] transition-opacity hover:opacity-85"
                            style={{
                              borderColor: 'var(--askify-border)',
                              color: 'var(--askify-negative)',
                            }}
                          >
                            <Trash2 className="h-3 w-3" />
                            <span>{t('accountSection.revokeBtn')}</span>
                          </button>
                        )}
                      </div>
                    )
                  })}
                </div>
              )}
            </section>

            {/* 3. Active Web Sessions */}
            <section
              className="space-y-3 rounded-xl border p-5"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
              }}
            >
              <div>
                <div className="flex items-center gap-1.5 text-sm font-semibold">
                  <Monitor className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                  <span>{t('profilePage.sessionsTitle')}</span>
                  <span
                    className="rounded-full px-2 py-0.5 font-mono-tabular text-[0.7rem]"
                    style={{
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    {sessions.length}
                  </span>
                </div>
                <p className="mt-0.5 text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('profilePage.sessionsHint')}
                </p>
              </div>

              {sessions.length === 0 ? (
                <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('profilePage.noSessions')}
                </div>
              ) : (
                <div
                  className="divide-y rounded-lg border"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  {sessions.map((sess) => (
                    <div
                      key={sess.id}
                      className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span className="font-medium">{summarizeUserAgent(sess.user_agent)}</span>
                          {sess.current && (
                            <span
                              className="rounded-full px-2 py-0.5 text-[0.68rem] font-medium"
                              style={{
                                background: 'var(--askify-positive-bg)',
                                color: 'var(--askify-positive)',
                              }}
                            >
                              {t('profilePage.currentSessionBadge')}
                            </span>
                          )}
                        </div>
                        <div
                          className="mt-0.5 text-[0.72rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t('profilePage.sessionMeta', {
                            created: new Date(sess.created_at).toLocaleString(),
                            expires: new Date(sess.expires_at).toLocaleDateString(),
                          })}
                        </div>
                      </div>
                      <button
                        type="button"
                        onClick={() => void handleRevokeSession(sess)}
                        className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.72rem] transition-opacity hover:opacity-85"
                        style={{
                          borderColor: 'var(--askify-border)',
                          color: 'var(--askify-negative)',
                        }}
                      >
                        <LogOut className="h-3 w-3" />
                        <span>
                          {sess.current
                            ? t('accountSection.logoutBtn')
                            : t('profilePage.revokeSessionBtn')}
                        </span>
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </section>

            {/* 4. Online Desktop Devices */}
            <section
              className="space-y-3 rounded-xl border p-5"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
              }}
            >
              <div>
                <div className="flex items-center gap-1.5 text-sm font-semibold">
                  <Laptop className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                  <span>{t('profilePage.devicesTitle')}</span>
                  <span
                    className="rounded-full px-2 py-0.5 font-mono-tabular text-[0.7rem]"
                    style={{
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    {devices.length}
                  </span>
                </div>
                <p className="mt-0.5 text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('profilePage.devicesHint')}
                </p>
              </div>

              {devices.length === 0 ? (
                <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {t('profilePage.noDevices')}
                </div>
              ) : (
                <div
                  className="divide-y rounded-lg border"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  {devices.map((dev) => (
                    <div
                      key={dev.device_id}
                      className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span className="font-medium">{dev.name || dev.device_id}</span>
                          <span
                            className="rounded px-1.5 py-0.5 font-mono-tabular text-[0.68rem]"
                            style={{
                              background: 'var(--askify-raised)',
                              color: 'var(--askify-muted)',
                            }}
                          >
                            {[dev.os, dev.arch].filter(Boolean).join(' / ') || 'desktop'}
                          </span>
                          {dev.dnd_active && (
                            <span
                              className="rounded px-1.5 py-0.5 text-[0.68rem]"
                              style={{
                                background: 'var(--askify-warning-bg)',
                                color: 'var(--askify-warning)',
                              }}
                            >
                              {t('profilePage.deviceDndBadge')}
                            </span>
                          )}
                        </div>
                        <div
                          className="mt-0.5 text-[0.72rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t('profilePage.deviceLastSeen', {
                            time: dev.last_seen_at
                              ? new Date(dev.last_seen_at).toLocaleString()
                              : '-',
                          })}
                        </div>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </section>
          </div>
        </div>
      </div>
    </div>
  )
}
