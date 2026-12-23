import {
  Check,
  ExternalLink,
  KeyRound,
  Pencil,
  Plus,
  RefreshCw,
  Server,
  ShieldCheck,
  Trash2,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  deleteDesktopProfile,
  loginDesktopRemoteWithPassword,
  openDesktopExternalURL,
  probeDesktopRemote,
  switchDesktopProfile,
  upsertDesktopProfile,
} from '../../lib/api'
import { emitToast } from '../../lib/clipboard'
import type {
  DesktopProfileSummary,
  DesktopRemoteProbeResult,
  DesktopStatus,
} from '../../lib/types'

interface DesktopProfilesSectionProps {
  desktopStatus: DesktopStatus
  onStatusUpdated: (next: DesktopStatus) => void
}

/**
 * 桌面端命名实例档案（Profiles）管理卡片：
 * - 与 CLI 共享同一份 ~/.config/askify/config.json（profiles + active_profile）；
 * - 支持自动探测目标服务端认证模式（免鉴权 / 单人 Token / 多用户团队模式），
 *   多用户实例支持账号密码直换设备 PAT 或钉钉 OAuth 一键登录，实现单人服与多人服无缝混连。
 */
export function DesktopProfilesSection({
  desktopStatus,
  onStatusUpdated,
}: DesktopProfilesSectionProps) {
  const { t } = useTranslation()
  const profiles = desktopStatus.profiles ?? []

  const [formOpen, setFormOpen] = useState(false)
  const [editingName, setEditingName] = useState<string | null>(null)
  const [nameInput, setNameInput] = useState('')
  const [labelInput, setLabelInput] = useState('')
  const [serverInput, setServerInput] = useState('')
  const [tokenInput, setTokenInput] = useState('')
  const [usernameInput, setUsernameInput] = useState('')
  const [passwordInput, setPasswordInput] = useState('')
  const [multiAuthTab, setMultiAuthTab] = useState<'password' | 'token'>('password')
  const [probing, setProbing] = useState(false)
  const [probeResult, setProbeResult] = useState<DesktopRemoteProbeResult | null>(null)
  const [activateOnSave, setActivateOnSave] = useState(true)
  const [busyKey, setBusyKey] = useState<string | null>(null)

  const resetAuthFields = () => {
    setTokenInput('')
    setUsernameInput('')
    setPasswordInput('')
    setMultiAuthTab('password')
    setProbeResult(null)
  }

  const openCreateForm = () => {
    setEditingName(null)
    setNameInput('')
    setLabelInput('')
    setServerInput('')
    resetAuthFields()
    setActivateOnSave(profiles.length === 0)
    setFormOpen(true)
  }

  const openEditForm = (prof: DesktopProfileSummary) => {
    setEditingName(prof.name)
    setNameInput(prof.name)
    setLabelInput(prof.label ?? '')
    setServerInput(prof.server)
    resetAuthFields()
    setMultiAuthTab('token')
    setActivateOnSave(prof.active)
    setFormOpen(true)
  }

  const handleProbeServer = async (targetRaw?: string) => {
    const target = (targetRaw ?? serverInput).trim()
    if (!target) {
      setProbeResult(null)
      return
    }
    setProbing(true)
    try {
      const res = await probeDesktopRemote(target)
      setProbeResult(res)
      if (res.reachable && res.auth_mode === 'multi-user' && !editingName) {
        setMultiAuthTab('password')
      }
    } catch (err: unknown) {
      setProbeResult({
        reachable: false,
        server: target,
        error: err instanceof Error ? err.message : String(err),
      })
    } finally {
      setProbing(false)
    }
  }

  const isMultiUserTarget = Boolean(
    probeResult?.reachable &&
      probeResult.auth_mode === 'multi-user' &&
      !probeResult.needs_setup &&
      !probeResult.needs_mode_choice,
  )
  const targetNeedsInit = Boolean(
    probeResult?.reachable && (probeResult.needs_mode_choice || probeResult.needs_setup),
  )

  const handleSwitch = async (prof: DesktopProfileSummary) => {
    setBusyKey(`switch:${prof.name}`)
    try {
      const next = await switchDesktopProfile(prof.name)
      onStatusUpdated(next)
      emitToast(
        t('settingsView.desktop.profiles.toastSwitched', {
          name: prof.label || prof.name,
        }),
        'positive',
      )
      window.setTimeout(() => window.location.reload(), 420)
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.desktop.profiles.toastSwitchFailed'),
        'negative',
      )
    } finally {
      setBusyKey(null)
    }
  }

  const handleDingTalkLogin = async () => {
    const cleanName = nameInput.trim()
    const cleanServer = (probeResult?.server || serverInput).trim().replace(/\/+$/, '')
    if (!cleanName) {
      emitToast(t('settingsView.desktop.profiles.errNameRequired'), 'negative')
      return
    }
    if (!cleanServer) {
      emitToast(t('settingsView.toast.remoteUrlRequired'), 'negative')
      return
    }
    const gwOrigin = (desktopStatus.gateway_url || window.location.origin).replace(/\/+$/, '')
    const cbParams = new URLSearchParams({
      server: cleanServer,
      profile: cleanName,
      activate: activateOnSave ? '1' : '0',
    })
    if (labelInput.trim()) {
      cbParams.set('label', labelInput.trim())
    }
    const desktopCB = `${gwOrigin}/_desktop/auth/callback?${cbParams.toString()}`
    const startURL = `${cleanServer}/api/auth/dingtalk/start?desktop_callback=${encodeURIComponent(desktopCB)}`
    const opened = await openDesktopExternalURL(startURL)
    if (!opened) {
      window.open(startURL, '_blank', 'noopener,noreferrer')
    }
    emitToast(t('settingsView.desktop.profiles.dingtalkOpenedToast'), 'info')
  }

  const handleSave = async () => {
    const cleanName = nameInput.trim()
    const cleanServer = serverInput.trim()
    if (!cleanName) {
      emitToast(t('settingsView.desktop.profiles.errNameRequired'), 'negative')
      return
    }
    if (!cleanServer) {
      emitToast(t('settingsView.toast.remoteUrlRequired'), 'negative')
      return
    }

    if (isMultiUserTarget && multiAuthTab === 'password') {
      if (!usernameInput.trim() || !passwordInput) {
        emitToast(t('settingsView.desktop.profiles.errCredentialsRequired'), 'negative')
        return
      }
      setBusyKey('save')
      try {
        const res = await loginDesktopRemoteWithPassword({
          server: cleanServer,
          username: usernameInput.trim(),
          password: passwordInput,
          profile_name: cleanName,
          label: labelInput.trim() || undefined,
          activate: activateOnSave,
        })
        onStatusUpdated(res.status)
        setFormOpen(false)
        setEditingName(null)
        resetAuthFields()
        emitToast(
          t('settingsView.desktop.profiles.toastLoginSuccess', {
            username: res.user?.username || usernameInput.trim(),
            name: labelInput.trim() || cleanName,
          }),
          'positive',
        )
        if (activateOnSave) {
          window.setTimeout(() => window.location.reload(), 420)
        }
      } catch (err: unknown) {
        emitToast(
          err instanceof Error ? err.message : t('settingsView.desktop.profiles.toastSaveFailed'),
          'negative',
        )
      } finally {
        setBusyKey(null)
      }
      return
    }

    setBusyKey('save')
    try {
      const next = await upsertDesktopProfile({
        name: cleanName,
        label: labelInput.trim() || undefined,
        server: cleanServer,
        token: tokenInput.trim() || undefined,
        activate: activateOnSave,
      })
      onStatusUpdated(next)
      setFormOpen(false)
      setEditingName(null)
      resetAuthFields()
      emitToast(
        t('settingsView.desktop.profiles.toastSaved', { name: labelInput.trim() || cleanName }),
        'positive',
      )
      if (activateOnSave) {
        window.setTimeout(() => window.location.reload(), 420)
      }
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.desktop.profiles.toastSaveFailed'),
        'negative',
      )
    } finally {
      setBusyKey(null)
    }
  }

  const handleDelete = async (prof: DesktopProfileSummary) => {
    setBusyKey(`delete:${prof.name}`)
    try {
      const next = await deleteDesktopProfile(prof.name)
      onStatusUpdated(next)
      if (editingName === prof.name) {
        setFormOpen(false)
        setEditingName(null)
      }
      emitToast(
        t('settingsView.desktop.profiles.toastDeleted', { name: prof.label || prof.name }),
        'positive',
      )
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.desktop.profiles.toastDeleteFailed'),
        'negative',
      )
    } finally {
      setBusyKey(null)
    }
  }

  return (
    <div
      className="rounded-lg border p-3"
      style={{
        borderColor: 'var(--askify-border)',
        background: 'var(--askify-raised)',
      }}
    >
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-1.5 text-xs font-semibold">
            <Server className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('settingsView.desktop.profiles.title')}</span>
            {profiles.length > 0 && (
              <span
                className="font-mono-tabular rounded-full px-1.5 py-0.5 text-[0.72rem] font-normal"
                style={{
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
              >
                {profiles.length}
              </span>
            )}
          </div>
          <p className="mt-0.5 text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
            {t('settingsView.desktop.profiles.desc')}
          </p>
        </div>
        <button
          type="button"
          onClick={openCreateForm}
          className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-colors hover:opacity-90"
          style={{
            borderColor: 'var(--askify-control)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-text)',
          }}
        >
          <Plus className="h-3.5 w-3.5" />
          <span>{t('settingsView.desktop.profiles.addBtn')}</span>
        </button>
      </div>

      {profiles.length > 0 ? (
        <div className="space-y-1.5">
          {profiles.map((prof) => {
            const switching = busyKey === `switch:${prof.name}`
            const deleting = busyKey === `delete:${prof.name}`
            return (
              <div
                key={prof.name}
                className="flex flex-wrap items-center justify-between gap-2 rounded-md border px-2.5 py-2 text-xs"
                style={{
                  borderColor: prof.active ? 'var(--askify-accent)' : 'var(--askify-border)',
                  background: prof.active ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                }}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                      {prof.label || prof.name}
                    </span>
                    {prof.label && prof.label !== prof.name && (
                      <span
                        className="font-mono-tabular text-[0.75rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        ({prof.name})
                      </span>
                    )}
                    {prof.active && (
                      <span
                        className="inline-flex items-center gap-0.5 rounded-full px-1.5 py-0.5 text-[0.72rem] font-medium"
                        style={{
                          background: 'var(--askify-accent)',
                          color: 'var(--askify-accent-fg)',
                        }}
                      >
                        <Check className="h-3 w-3" />
                        <span>{t('settingsView.desktop.activeBadge')}</span>
                      </span>
                    )}
                    <span
                      className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.72rem]"
                      style={{
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-muted)',
                      }}
                    >
                      {prof.has_token
                        ? t('settingsView.desktop.profiles.tokenSaved')
                        : t('settingsView.desktop.profiles.noToken')}
                    </span>
                  </div>
                  <div
                    className="font-mono-tabular mt-0.5 truncate text-[0.76rem]"
                    style={{ color: 'var(--askify-muted)' }}
                    title={prof.server}
                  >
                    {prof.server}
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                  {!prof.active && (
                    <button
                      type="button"
                      disabled={busyKey !== null}
                      onClick={() => void handleSwitch(prof)}
                      className="inline-flex h-7 items-center rounded-md px-2.5 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-50"
                      style={{
                        background: 'var(--askify-accent)',
                        color: 'var(--askify-accent-fg)',
                      }}
                    >
                      {switching
                        ? t('settingsView.desktop.switching')
                        : t('settingsView.desktop.profiles.switchBtn')}
                    </button>
                  )}
                  <button
                    type="button"
                    disabled={busyKey !== null}
                    onClick={() => openEditForm(prof)}
                    title={t('settingsView.desktop.profiles.editTitle')}
                    aria-label={t('settingsView.desktop.profiles.editTitle')}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors hover:opacity-85 disabled:opacity-50"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    <Pencil className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    disabled={busyKey !== null}
                    onClick={() => void handleDelete(prof)}
                    title={t('settingsView.desktop.profiles.deleteTitle')}
                    aria-label={t('settingsView.desktop.profiles.deleteTitle')}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors hover:opacity-85 disabled:opacity-50"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: deleting ? 'var(--askify-negative)' : 'var(--askify-muted)',
                    }}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      ) : (
        <div
          className="rounded-md border border-dashed px-3 py-2 text-[0.79rem]"
          style={{
            borderColor: 'var(--askify-border)',
            color: 'var(--askify-muted)',
          }}
        >
          {t('settingsView.desktop.profiles.emptyHint')}
        </div>
      )}

      {formOpen && (
        <div
          className="mt-2.5 space-y-2.5 rounded-md border p-3 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
          }}
        >
          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div>
              <label
                htmlFor="desktop-profile-name"
                className="mb-1 block text-[0.76rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('settingsView.desktop.profiles.nameLabel')}
              </label>
              <input
                id="desktop-profile-name"
                type="text"
                disabled={editingName !== null}
                value={nameInput}
                onChange={(e) => setNameInput(e.target.value)}
                placeholder="work"
                className="font-mono-tabular h-8 w-full rounded-md border px-2.5 text-xs outline-none disabled:opacity-60"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              />
            </div>
            <div>
              <label
                htmlFor="desktop-profile-label"
                className="mb-1 block text-[0.76rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('settingsView.desktop.profiles.aliasLabel')}
              </label>
              <input
                id="desktop-profile-label"
                type="text"
                value={labelInput}
                onChange={(e) => setLabelInput(e.target.value)}
                placeholder={t('settingsView.desktop.profiles.aliasPlaceholder')}
                className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              />
            </div>
          </div>

          <div>
            <label
              htmlFor="desktop-profile-server"
              className="mb-1 block text-[0.76rem]"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('settingsView.desktop.serverUrlLabel')}
            </label>
            <div className="flex items-center gap-1.5">
              <input
                id="desktop-profile-server"
                type="url"
                value={serverInput}
                onChange={(e) => {
                  setServerInput(e.target.value)
                  if (probeResult && probeResult.server !== e.target.value.trim()) {
                    setProbeResult(null)
                  }
                }}
                onBlur={() => void handleProbeServer()}
                placeholder="https://askify.example.com"
                className="font-mono-tabular h-8 min-w-0 flex-1 rounded-md border px-2.5 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              />
              <button
                type="button"
                disabled={probing || !serverInput.trim()}
                onClick={() => void handleProbeServer()}
                className="inline-flex h-8 shrink-0 items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              >
                <RefreshCw className={`h-3 w-3 ${probing ? 'animate-spin' : ''}`} />
                <span>
                  {probing
                    ? t('settingsView.desktop.profiles.probing')
                    : t('settingsView.desktop.profiles.probeBtn')}
                </span>
              </button>
            </div>

            {probeResult && (
              <div
                className="mt-1.5 flex flex-wrap items-center justify-between gap-2 rounded-md border px-2.5 py-1.5 text-[0.76rem]"
                style={{
                  borderColor: !probeResult.reachable
                    ? 'var(--askify-negative)'
                    : targetNeedsInit
                      ? 'var(--askify-warning)'
                      : 'var(--askify-accent)',
                  background: !probeResult.reachable
                    ? 'var(--askify-negative-bg)'
                    : targetNeedsInit
                      ? 'var(--askify-warning-bg)'
                      : 'var(--askify-accent-soft)',
                  color: !probeResult.reachable
                    ? 'var(--askify-negative)'
                    : targetNeedsInit
                      ? 'var(--askify-warning)'
                      : 'var(--askify-accent)',
                }}
              >
                <span>
                  {!probeResult.reachable
                    ? t('settingsView.desktop.profiles.probeFailed', {
                        error: probeResult.error || 'unreachable',
                      })
                    : targetNeedsInit
                      ? t('settingsView.desktop.profiles.probeNeedsInit')
                      : probeResult.auth_mode === 'multi-user'
                        ? t('settingsView.desktop.profiles.probeMultiUser')
                        : probeResult.auth_mode === 'none'
                          ? t('settingsView.desktop.profiles.probeNoAuth')
                          : t('settingsView.desktop.profiles.probeSingleToken')}
                </span>
                {targetNeedsInit && (
                  <button
                    type="button"
                    onClick={() => {
                      const u = probeResult.server || serverInput.trim()
                      void openDesktopExternalURL(u).then((ok) => {
                        if (!ok) {
                          window.open(u, '_blank', 'noopener,noreferrer')
                        }
                      })
                    }}
                    className="inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[0.72rem] font-medium"
                    style={{
                      borderColor: 'currentColor',
                      background: 'var(--askify-surface)',
                    }}
                  >
                    <ExternalLink className="h-3 w-3" />
                    <span>{t('settingsView.desktop.profiles.openInitBrowserBtn')}</span>
                  </button>
                )}
              </div>
            )}
          </div>

          {isMultiUserTarget ? (
            <div
              className="space-y-2 rounded-md border p-2.5"
              style={{ borderColor: 'var(--askify-border)' }}
            >
              <div className="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => setMultiAuthTab('password')}
                  className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-[0.75rem] font-medium"
                  style={{
                    background:
                      multiAuthTab === 'password' ? 'var(--askify-accent)' : 'var(--askify-raised)',
                    color:
                      multiAuthTab === 'password'
                        ? 'var(--askify-accent-fg)'
                        : 'var(--askify-muted)',
                  }}
                >
                  <KeyRound className="h-3 w-3" />
                  <span>{t('settingsView.desktop.profiles.authTabAccount')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setMultiAuthTab('token')}
                  className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-[0.75rem] font-medium"
                  style={{
                    background:
                      multiAuthTab === 'token' ? 'var(--askify-accent)' : 'var(--askify-raised)',
                    color:
                      multiAuthTab === 'token' ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
                  }}
                >
                  <span>{t('settingsView.desktop.profiles.authTabToken')}</span>
                </button>
                {probeResult?.dingtalk_enabled && (
                  <button
                    type="button"
                    onClick={() => void handleDingTalkLogin()}
                    className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-[0.75rem] font-medium transition-opacity hover:opacity-85"
                    style={{
                      borderColor: 'var(--askify-accent)',
                      background: 'var(--askify-accent-soft)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    <ShieldCheck className="h-3.5 w-3.5" />
                    <span>{t('settingsView.desktop.profiles.dingtalkBtn')}</span>
                  </button>
                )}
              </div>

              {multiAuthTab === 'password' ? (
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  <div>
                    <label
                      htmlFor="desktop-profile-username"
                      className="mb-1 block text-[0.76rem]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t('auth.usernameLabel')}
                    </label>
                    <input
                      id="desktop-profile-username"
                      type="text"
                      autoComplete="username"
                      value={usernameInput}
                      onChange={(e) => setUsernameInput(e.target.value)}
                      placeholder={t('auth.usernamePlaceholder')}
                      className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </div>
                  <div>
                    <label
                      htmlFor="desktop-profile-password"
                      className="mb-1 block text-[0.76rem]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {t('auth.passwordLabel')}
                    </label>
                    <input
                      id="desktop-profile-password"
                      type="password"
                      autoComplete="current-password"
                      value={passwordInput}
                      onChange={(e) => setPasswordInput(e.target.value)}
                      placeholder={t('auth.passwordPlaceholder')}
                      className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </div>
                </div>
              ) : (
                <div>
                  <label
                    htmlFor="desktop-profile-token"
                    className="mb-1 block text-[0.76rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('settingsView.desktop.profiles.patInputLabel')}
                  </label>
                  <input
                    id="desktop-profile-token"
                    type="password"
                    autoComplete="off"
                    value={tokenInput}
                    onChange={(e) => setTokenInput(e.target.value)}
                    placeholder="askify_pat_..."
                    className="font-mono-tabular h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
              )}
            </div>
          ) : (
            probeResult?.auth_mode !== 'none' && (
              <div>
                <label
                  htmlFor="desktop-profile-token"
                  className="mb-1 block text-[0.76rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('settingsView.desktop.tokenLabel')}
                </label>
                <input
                  id="desktop-profile-token"
                  type="password"
                  autoComplete="off"
                  value={tokenInput}
                  onChange={(e) => setTokenInput(e.target.value)}
                  placeholder={
                    editingName
                      ? t('settingsView.desktop.tokenPlaceholderSaved')
                      : t('settingsView.desktop.tokenPlaceholderEmpty')
                  }
                  className="font-mono-tabular h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-text)',
                  }}
                />
              </div>
            )
          )}

          <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
            <label
              className="inline-flex cursor-pointer items-center gap-1.5 text-[0.79rem]"
              style={{ color: 'var(--askify-text)' }}
            >
              <input
                type="checkbox"
                checked={activateOnSave}
                onChange={(e) => setActivateOnSave(e.target.checked)}
                className="h-3.5 w-3.5 accent-[var(--askify-accent)]"
              />
              <span>{t('settingsView.desktop.profiles.activateOnSave')}</span>
            </label>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                onClick={() => {
                  setFormOpen(false)
                  setEditingName(null)
                }}
                className="inline-flex h-7 items-center rounded-md border px-2.5 text-xs transition-colors hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-muted)',
                }}
              >
                {t('common.cancel')}
              </button>
              <button
                type="button"
                disabled={busyKey !== null || targetNeedsInit}
                onClick={() => void handleSave()}
                className="inline-flex h-7 items-center rounded-md px-3 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-50"
                style={{
                  background: 'var(--askify-accent)',
                  color: 'var(--askify-accent-fg)',
                }}
              >
                {busyKey === 'save'
                  ? t('settingsView.desktop.connecting')
                  : isMultiUserTarget && multiAuthTab === 'password'
                    ? t('settingsView.desktop.profiles.passwordLoginBtn')
                    : t('common.save')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
