import {
  AlertCircle,
  ArrowLeft,
  Check,
  Copy,
  KeyRound,
  Lock,
  LogIn,
  ShieldCheck,
  User,
  UserPlus,
  Users,
} from 'lucide-react'
import { type FormEvent, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  fetchInviteInfo,
  initInstanceMode,
  loginDesktopRemoteWithPassword,
  loginWithPassword,
  openDesktopExternalURL,
  registerWithInvite,
  setupInitialAdmin,
} from '../lib/api'
import { copyToClipboard } from '../lib/clipboard'
import type {
  AuthStatusResponse,
  DesktopStatus,
  InviteValidationResponse,
  UserSummary,
} from '../lib/types'
import { AskifyMark } from './AskifyMark'

interface AuthGatePageProps {
  authStatus: AuthStatusResponse
  onAuthenticated: (user: UserSummary) => void
  onSingleModeInitialized?: () => void
  isDesktopShell?: boolean
  desktopStatus?: DesktopStatus | null
  onDesktopStatusUpdated?: (status: DesktopStatus) => void
  onSwitchProfile?: (name: string) => void
}

function readInviteCodeFromURL(): string {
  if (typeof window === 'undefined') {
    return ''
  }
  const params = new URLSearchParams(window.location.search)
  return (params.get('invite') || params.get('code') || '').trim()
}

function readAuthErrorFromURL(): string {
  if (typeof window === 'undefined') {
    return ''
  }
  return (new URLSearchParams(window.location.search).get('auth_error') || '').trim()
}

export function AuthGatePage({
  authStatus,
  onAuthenticated,
  onSingleModeInitialized,
  isDesktopShell = false,
  desktopStatus = null,
  onDesktopStatusUpdated,
  onSwitchProfile,
}: AuthGatePageProps) {
  const { t } = useTranslation()
  const inviteCodeFromURL = readInviteCodeFromURL()
  const authErrorFromURL = readAuthErrorFromURL()

  const [wizardStep, setWizardStep] = useState<'choose' | 'multi-user' | 'single'>('choose')
  const [customSingleToken, setCustomSingleToken] = useState('')
  const [issuedSingleToken, setIssuedSingleToken] = useState('')
  const [copiedSingleToken, setCopiedSingleToken] = useState(false)

  const [inviteInfo, setInviteInfo] = useState<InviteValidationResponse | null>(null)
  const [checkingInvite, setCheckingInvite] = useState(Boolean(inviteCodeFromURL))
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [errorMsg, setErrorMsg] = useState(authErrorFromURL ? t('auth.oauthErrorBanner') : '')
  const [infoMsg, setInfoMsg] = useState('')

  const desktopTargetServer = (desktopStatus?.remote_url || desktopStatus?.target_url || '')
    .trim()
    .replace(/\/+$/, '')
  const activeDesktopProfile = (desktopStatus?.active_profile || '').trim()
  const activeDesktopLabel =
    desktopStatus?.profiles?.find((p) => p.name === activeDesktopProfile || p.active)?.label || ''
  const desktopProfiles = desktopStatus?.profiles ?? []

  const handleDesktopDingTalkLogin = async () => {
    setErrorMsg('')
    const gwOrigin = (desktopStatus?.gateway_url || window.location.origin).replace(/\/+$/, '')
    const cbParams = new URLSearchParams({ activate: '1' })
    if (desktopTargetServer) {
      cbParams.set('server', desktopTargetServer)
    }
    if (activeDesktopProfile) {
      cbParams.set('profile', activeDesktopProfile)
    }
    if (activeDesktopLabel.trim()) {
      cbParams.set('label', activeDesktopLabel.trim())
    }
    const desktopCB = `${gwOrigin}/_desktop/auth/callback?${cbParams.toString()}`
    const startOrigin = desktopTargetServer || window.location.origin
    const startURL = `${startOrigin}/api/auth/dingtalk/start?desktop_callback=${encodeURIComponent(desktopCB)}`
    const opened = await openDesktopExternalURL(startURL)
    if (opened) {
      setInfoMsg(t('auth.dingtalkDesktopOpenedHint'))
      return
    }
    // 外部浏览器唤起失败时回退为窗内授权，并附加 redirect=1 让回环网关完成后自动跳回根路径。
    cbParams.set('redirect', '1')
    const inWindowCB = `${gwOrigin}/_desktop/auth/callback?${cbParams.toString()}`
    window.location.assign(
      `/api/auth/dingtalk/start?desktop_callback=${encodeURIComponent(inWindowCB)}`,
    )
  }

  const isModeChoice = Boolean(authStatus.needs_mode_choice)

  useEffect(() => {
    if (!inviteCodeFromURL || isModeChoice) {
      setCheckingInvite(false)
      return
    }
    let cancelled = false
    setCheckingInvite(true)
    fetchInviteInfo(inviteCodeFromURL)
      .then((res) => {
        if (!cancelled) {
          setInviteInfo(res)
        }
      })
      .catch(() => {
        if (!cancelled) {
          setInviteInfo({ valid: false })
        }
      })
      .finally(() => {
        if (!cancelled) {
          setCheckingInvite(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [inviteCodeFromURL, isModeChoice])

  const handleInitSingleMode = async (e: FormEvent) => {
    e.preventDefault()
    if (submitting) {
      return
    }
    setErrorMsg('')
    setSubmitting(true)
    try {
      const res = await initInstanceMode({
        mode: 'single',
        token: customSingleToken.trim() || undefined,
      })
      if (res.token) {
        setIssuedSingleToken(res.token)
      } else {
        onSingleModeInitialized?.()
      }
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('auth.errGeneric'))
    } finally {
      setSubmitting(false)
    }
  }

  const handleCopySingleToken = async () => {
    if (!issuedSingleToken) {
      return
    }
    const ok = await copyToClipboard(issuedSingleToken, t('auth.copyTokenSuccess'))
    if (ok) {
      setCopiedSingleToken(true)
      window.setTimeout(() => setCopiedSingleToken(false), 1800)
    }
  }

  // 1. 全新自托管开局一次性模式引导（类 New API）
  if (isModeChoice && wizardStep === 'choose') {
    return (
      <div
        className="flex min-h-screen w-full items-center justify-center px-4 py-8"
        style={{ background: 'var(--askify-ground)', color: 'var(--askify-text)' }}
      >
        <div
          data-motion-surface="modal-panel"
          className="w-full max-w-2xl rounded-2xl border p-6 shadow-xl"
          style={{
            background: 'var(--askify-surface)',
            borderColor: 'var(--askify-border)',
          }}
        >
          <div className="mb-5 flex items-center gap-3">
            <AskifyMark className="h-8 w-8 shrink-0" />
            <div className="min-w-0">
              <h1 className="text-base font-semibold tracking-tight">
                {t('auth.chooseModeTitle')}
              </h1>
              <p className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('auth.chooseModeSubtitle')}
              </p>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div
              className="flex flex-col justify-between rounded-xl border p-4"
              style={{
                borderColor: 'var(--askify-accent)',
                background: 'var(--askify-raised)',
              }}
            >
              <div>
                <div className="flex items-center justify-between gap-2">
                  <span className="inline-flex items-center gap-1.5 text-sm font-semibold">
                    <Users className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
                    <span>{t('auth.chooseMultiTitle')}</span>
                  </span>
                  <span
                    className="rounded-full px-2 py-0.5 text-[0.68rem] font-semibold"
                    style={{
                      background: 'var(--askify-accent-soft)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    {t('auth.chooseMultiBadge')}
                  </span>
                </div>
                <p
                  className="mt-2 text-xs leading-relaxed"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('auth.chooseMultiDesc')}
                </p>
              </div>
              <button
                type="button"
                onClick={() => {
                  setErrorMsg('')
                  setWizardStep('multi-user')
                }}
                className="mt-4 flex h-9 w-full items-center justify-center gap-1.5 rounded-lg text-xs font-semibold transition-opacity hover:opacity-90"
                style={{
                  background: 'var(--askify-accent)',
                  color: 'var(--askify-accent-fg)',
                }}
              >
                <KeyRound className="h-3.5 w-3.5" />
                <span>{t('auth.chooseMultiBtn')}</span>
              </button>
            </div>

            <div
              className="flex flex-col justify-between rounded-xl border p-4"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
              }}
            >
              <div>
                <div className="flex items-center gap-1.5 text-sm font-semibold">
                  <User className="h-4 w-4" style={{ color: 'var(--askify-muted)' }} />
                  <span>{t('auth.chooseSingleTitle')}</span>
                </div>
                <p
                  className="mt-2 text-xs leading-relaxed"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('auth.chooseSingleDesc')}
                </p>
              </div>
              <button
                type="button"
                onClick={() => {
                  setErrorMsg('')
                  setWizardStep('single')
                }}
                className="mt-4 flex h-9 w-full items-center justify-center gap-1.5 rounded-lg border text-xs font-semibold transition-opacity hover:opacity-90"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                <User className="h-3.5 w-3.5" />
                <span>{t('auth.chooseSingleBtn')}</span>
              </button>
            </div>
          </div>

          <div
            className="mt-4 flex items-center gap-1.5 text-[0.72rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            <Lock className="h-3 w-3 shrink-0" />
            <span>{t('auth.isolationFooterHint')}</span>
          </div>
        </div>
      </div>
    )
  }

  // 2. 开局选择「单人模式」初始化与一次性 Token 展示
  if (isModeChoice && wizardStep === 'single') {
    return (
      <div
        className="flex min-h-screen w-full items-center justify-center px-4 py-8"
        style={{ background: 'var(--askify-ground)', color: 'var(--askify-text)' }}
      >
        <div
          data-motion-surface="modal-panel"
          className="w-full max-w-md rounded-2xl border p-6 shadow-xl"
          style={{
            background: 'var(--askify-surface)',
            borderColor: 'var(--askify-border)',
          }}
        >
          {!issuedSingleToken && (
            <button
              type="button"
              onClick={() => {
                setErrorMsg('')
                setWizardStep('choose')
              }}
              className="mb-3 inline-flex items-center gap-1 text-xs transition-opacity hover:opacity-80"
              style={{ color: 'var(--askify-muted)' }}
            >
              <ArrowLeft className="h-3.5 w-3.5" />
              <span>{t('auth.backToModeChoice')}</span>
            </button>
          )}

          <div className="mb-5 flex items-center gap-3">
            <AskifyMark className="h-8 w-8 shrink-0" />
            <div className="min-w-0">
              <h1 className="text-base font-semibold tracking-tight">
                {issuedSingleToken ? t('auth.singleInitDoneTitle') : t('auth.singleInitTitle')}
              </h1>
              <p className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                {issuedSingleToken ? t('auth.singleInitDoneNotice') : t('auth.singleInitSubtitle')}
              </p>
            </div>
          </div>

          {errorMsg && (
            <div
              className="mb-4 flex items-start gap-2 rounded-lg border px-3 py-2 text-xs"
              style={{
                background: 'var(--askify-negative-bg)',
                borderColor: 'var(--askify-negative)',
                color: 'var(--askify-negative)',
              }}
            >
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <span>{errorMsg}</span>
            </div>
          )}

          {issuedSingleToken ? (
            <div className="space-y-4">
              <div
                className="flex items-center gap-2 rounded-lg border p-2.5"
                style={{
                  borderColor: 'var(--askify-accent)',
                  background: 'var(--askify-raised)',
                }}
              >
                <code className="font-mono-tabular min-w-0 flex-1 break-all text-xs">
                  {issuedSingleToken}
                </code>
                <button
                  type="button"
                  onClick={() => void handleCopySingleToken()}
                  className="inline-flex h-7 shrink-0 items-center gap-1 rounded-md border px-2 text-xs font-medium"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {copiedSingleToken ? (
                    <Check className="h-3.5 w-3.5" />
                  ) : (
                    <Copy className="h-3.5 w-3.5" />
                  )}
                  <span>{t('accountSection.copyTokenBtn')}</span>
                </button>
              </div>
              <button
                type="button"
                onClick={() => onSingleModeInitialized?.()}
                className="flex h-9 w-full items-center justify-center gap-1.5 rounded-lg text-xs font-semibold transition-opacity hover:opacity-90"
                style={{
                  background: 'var(--askify-accent)',
                  color: 'var(--askify-accent-fg)',
                }}
              >
                <span>{t('auth.singleInitEnterBtn')}</span>
              </button>
            </div>
          ) : (
            <form onSubmit={(e) => void handleInitSingleMode(e)} className="space-y-3">
              <div>
                <label
                  htmlFor="single-init-token"
                  className="mb-1 block text-xs font-medium"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('auth.singleCustomTokenLabel')}
                </label>
                <input
                  id="single-init-token"
                  type="text"
                  autoComplete="off"
                  value={customSingleToken}
                  onChange={(e) => setCustomSingleToken(e.target.value)}
                  placeholder={t('auth.singleCustomTokenPlaceholder')}
                  className="font-mono-tabular h-9 w-full rounded-lg border px-3 text-xs outline-none"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-text)',
                  }}
                />
              </div>
              <button
                type="submit"
                disabled={submitting}
                className="mt-2 flex h-9 w-full items-center justify-center gap-1.5 rounded-lg text-xs font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
                style={{
                  background: 'var(--askify-accent)',
                  color: 'var(--askify-accent-fg)',
                }}
              >
                <KeyRound className="h-3.5 w-3.5" />
                <span>{submitting ? t('auth.submitting') : t('auth.singleInitSubmitBtn')}</span>
              </button>
            </form>
          )}
        </div>
      </div>
    )
  }

  const mode: 'setup' | 'invite' | 'login' =
    isModeChoice || authStatus.needs_setup ? 'setup' : inviteCodeFromURL ? 'invite' : 'login'
  const pwdAutoComplete = mode === 'login' ? 'current-password' : 'off'

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (submitting) {
      return
    }
    setErrorMsg('')

    if (mode !== 'login' && password !== confirmPassword) {
      setErrorMsg(t('auth.errPasswordMismatch'))
      return
    }

    setSubmitting(true)
    try {
      if (mode === 'setup') {
        if (isModeChoice) {
          const res = await initInstanceMode({
            mode: 'multi-user',
            username: username.trim(),
            display_name: displayName.trim() || undefined,
            password,
          })
          if (res.user) {
            onAuthenticated(res.user)
          }
          return
        }
        const res = await setupInitialAdmin({
          username: username.trim(),
          display_name: displayName.trim() || undefined,
          password,
        })
        onAuthenticated(res.user)
        return
      }
      if (mode === 'invite') {
        const res = await registerWithInvite({
          invite_code: inviteCodeFromURL,
          username: username.trim(),
          display_name: displayName.trim() || undefined,
          password,
        })
        if (typeof window !== 'undefined') {
          const clean = new URL(window.location.href)
          clean.searchParams.delete('invite')
          clean.searchParams.delete('code')
          window.history.replaceState({}, '', clean.pathname + clean.search)
        }
        onAuthenticated(res.user)
        return
      }
      if (isDesktopShell && desktopStatus && desktopTargetServer) {
        const res = await loginDesktopRemoteWithPassword({
          server: desktopTargetServer,
          username: username.trim(),
          password,
          profile_name: activeDesktopProfile || undefined,
          label: activeDesktopLabel.trim() || undefined,
          activate: true,
        })
        onDesktopStatusUpdated?.(res.status)
        if (res.user) {
          onAuthenticated(res.user)
        }
        return
      }
      const res = await loginWithPassword({ username: username.trim(), password })
      onAuthenticated(res.user)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('auth.errGeneric'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div
      className="flex min-h-screen w-full items-center justify-center px-4 py-8"
      style={{ background: 'var(--askify-ground)', color: 'var(--askify-text)' }}
    >
      <div
        data-motion-surface="modal-panel"
        className="w-full max-w-md rounded-2xl border p-6 shadow-xl"
        style={{
          background: 'var(--askify-surface)',
          borderColor: 'var(--askify-border)',
        }}
      >
        {isModeChoice && (
          <button
            type="button"
            onClick={() => {
              setErrorMsg('')
              setWizardStep('choose')
            }}
            className="mb-3 inline-flex items-center gap-1 text-xs transition-opacity hover:opacity-80"
            style={{ color: 'var(--askify-muted)' }}
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            <span>{t('auth.backToModeChoice')}</span>
          </button>
        )}

        <div className="mb-5 flex items-center gap-3">
          <AskifyMark className="h-8 w-8 shrink-0" />
          <div className="min-w-0">
            <h1 className="text-base font-semibold tracking-tight">
              {mode === 'setup'
                ? t('auth.setupTitle')
                : mode === 'invite'
                  ? t('auth.inviteTitle')
                  : t('auth.loginTitle')}
            </h1>
            <p className="text-xs" style={{ color: 'var(--askify-muted)' }}>
              {mode === 'setup'
                ? t('auth.setupSubtitle')
                : mode === 'invite'
                  ? t('auth.inviteSubtitle')
                  : t('auth.loginSubtitle')}
            </p>
          </div>
        </div>

        {mode === 'invite' && !checkingInvite && inviteInfo && !inviteInfo.valid && (
          <div
            className="mb-4 flex items-start gap-2 rounded-lg border px-3 py-2.5 text-xs"
            style={{
              background: 'var(--askify-negative-bg)',
              borderColor: 'var(--askify-negative)',
              color: 'var(--askify-negative)',
            }}
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
            <span>{t('auth.inviteInvalid')}</span>
          </div>
        )}

        {mode === 'invite' && inviteInfo?.valid && (
          <div
            className="mb-4 flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
            style={{
              background: 'var(--askify-accent-soft)',
              borderColor: 'var(--askify-accent)',
              color: 'var(--askify-accent)',
            }}
          >
            <span className="inline-flex items-center gap-1.5 font-medium">
              <UserPlus className="h-3.5 w-3.5" />
              {t('auth.inviteValidBadge', {
                role: inviteInfo.role === 'admin' ? t('auth.roleAdmin') : t('auth.roleMember'),
              })}
            </span>
            {inviteInfo.note && <span className="truncate opacity-80">{inviteInfo.note}</span>}
          </div>
        )}

        {isDesktopShell && desktopProfiles.length >= 2 && onSwitchProfile && (
          <div
            className="mb-4 flex flex-wrap items-center gap-1.5 rounded-lg border px-2.5 py-2"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
            }}
          >
            <span
              className="mr-1 text-[0.7rem] font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('auth.switchInstanceLabel')}
            </span>
            {desktopProfiles.map((prof) => {
              const isActive = prof.active || prof.name === activeDesktopProfile
              return (
                <button
                  key={prof.name}
                  type="button"
                  disabled={isActive}
                  onClick={() => onSwitchProfile(prof.name)}
                  className="rounded-md border px-2 py-0.5 text-[0.7rem] font-medium transition-opacity hover:opacity-90 disabled:cursor-default"
                  style={{
                    borderColor: isActive ? 'var(--askify-accent)' : 'var(--askify-control)',
                    background: isActive ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                    color: isActive ? 'var(--askify-accent)' : 'var(--askify-text)',
                  }}
                >
                  {prof.label || prof.name}
                </button>
              )
            })}
          </div>
        )}

        {infoMsg && (
          <div
            className="mb-4 flex items-start gap-2 rounded-lg border px-3 py-2 text-xs"
            style={{
              background: 'var(--askify-accent-soft)',
              borderColor: 'var(--askify-accent)',
              color: 'var(--askify-accent)',
            }}
          >
            <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>{infoMsg}</span>
          </div>
        )}

        {errorMsg && (
          <div
            className="mb-4 flex items-start gap-2 rounded-lg border px-3 py-2 text-xs"
            style={{
              background: 'var(--askify-negative-bg)',
              borderColor: 'var(--askify-negative)',
              color: 'var(--askify-negative)',
            }}
          >
            <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>{errorMsg}</span>
          </div>
        )}

        {mode === 'login' && authStatus.dingtalk_enabled && (
          <div className="mb-4 space-y-3">
            {isDesktopShell ? (
              <button
                type="button"
                onClick={() => void handleDesktopDingTalkLogin()}
                className="flex h-10 w-full items-center justify-center gap-2 rounded-lg text-xs font-semibold transition-opacity hover:opacity-90"
                style={{
                  background: 'var(--askify-accent)',
                  color: 'var(--askify-accent-fg)',
                }}
              >
                <ShieldCheck className="h-4 w-4" />
                <span>{t('auth.dingtalkLoginBtn')}</span>
              </button>
            ) : (
              <a
                href="/api/auth/dingtalk/start?next=/"
                className="flex h-10 w-full items-center justify-center gap-2 rounded-lg text-xs font-semibold transition-opacity hover:opacity-90"
                style={{
                  background: 'var(--askify-accent)',
                  color: 'var(--askify-accent-fg)',
                }}
              >
                <ShieldCheck className="h-4 w-4" />
                <span>{t('auth.dingtalkLoginBtn')}</span>
              </a>
            )}
            <div
              className="flex items-center gap-2 text-[0.72rem]"
              style={{ color: 'var(--askify-muted)' }}
            >
              <div className="h-px flex-1" style={{ background: 'var(--askify-border)' }} />
              <span>{t('auth.orLocalAccount')}</span>
              <div className="h-px flex-1" style={{ background: 'var(--askify-border)' }} />
            </div>
          </div>
        )}

        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-3">
          <div>
            <label
              htmlFor="auth-username"
              className="mb-1 block text-xs font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('auth.usernameLabel')}
            </label>
            <input
              id="auth-username"
              type="text"
              autoComplete="username"
              required
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder={t('auth.usernamePlaceholder')}
              className="h-9 w-full rounded-lg border px-3 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            />
          </div>

          {mode !== 'login' && (
            <div>
              <label
                htmlFor="auth-display-name"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('auth.displayNameLabel')}
              </label>
              <input
                id="auth-display-name"
                type="text"
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                placeholder={t('auth.displayNamePlaceholder')}
                className="h-9 w-full rounded-lg border px-3 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              />
            </div>
          )}

          <div>
            <label
              htmlFor="auth-password"
              className="mb-1 block text-xs font-medium"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('auth.passwordLabel')}
            </label>
            <input
              id="auth-password"
              type="password"
              autoComplete={pwdAutoComplete}
              required
              minLength={6}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder={t('auth.passwordPlaceholder')}
              className="h-9 w-full rounded-lg border px-3 text-xs outline-none"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            />
          </div>

          {mode !== 'login' && (
            <div>
              <label
                htmlFor="auth-confirm-password"
                className="mb-1 block text-xs font-medium"
                style={{ color: 'var(--askify-muted)' }}
              >
                {t('auth.confirmPasswordLabel')}
              </label>
              <input
                id="auth-confirm-password"
                type="password"
                autoComplete="off"
                required
                minLength={6}
                value={confirmPassword}
                onChange={(e) => setConfirmPassword(e.target.value)}
                placeholder={t('auth.confirmPasswordPlaceholder')}
                className="h-9 w-full rounded-lg border px-3 text-xs outline-none"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              />
            </div>
          )}

          <button
            type="submit"
            disabled={submitting || (mode === 'invite' && (!inviteInfo?.valid || checkingInvite))}
            className="mt-2 flex h-9 w-full items-center justify-center gap-1.5 rounded-lg text-xs font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
            style={{
              background:
                mode === 'login' && authStatus.dingtalk_enabled
                  ? 'var(--askify-raised)'
                  : 'var(--askify-accent)',
              color:
                mode === 'login' && authStatus.dingtalk_enabled
                  ? 'var(--askify-text)'
                  : 'var(--askify-accent-fg)',
              border:
                mode === 'login' && authStatus.dingtalk_enabled
                  ? '1px solid var(--askify-control)'
                  : 'none',
            }}
          >
            {mode === 'setup' ? (
              <KeyRound className="h-3.5 w-3.5" />
            ) : mode === 'invite' ? (
              <UserPlus className="h-3.5 w-3.5" />
            ) : (
              <LogIn className="h-3.5 w-3.5" />
            )}
            <span>
              {submitting
                ? t('auth.submitting')
                : mode === 'setup'
                  ? t('auth.setupSubmitBtn')
                  : mode === 'invite'
                    ? t('auth.inviteSubmitBtn')
                    : t('auth.loginSubmitBtn')}
            </span>
          </button>
        </form>

        <div
          className="mt-4 flex items-center gap-1.5 text-[0.72rem]"
          style={{ color: 'var(--askify-muted)' }}
        >
          <Lock className="h-3 w-3 shrink-0" />
          <span>{t('auth.isolationFooterHint')}</span>
        </div>
      </div>
    </div>
  )
}
