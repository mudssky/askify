import { AlertCircle, KeyRound, Lock, LogIn, ShieldCheck, UserPlus } from 'lucide-react'
import { type FormEvent, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  fetchInviteInfo,
  loginWithPassword,
  registerWithInvite,
  setupInitialAdmin,
} from '../lib/api'
import type { AuthStatusResponse, InviteValidationResponse, UserSummary } from '../lib/types'
import { AskifyMark } from './AskifyMark'

interface AuthGatePageProps {
  authStatus: AuthStatusResponse
  onAuthenticated: (user: UserSummary) => void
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

export function AuthGatePage({ authStatus, onAuthenticated }: AuthGatePageProps) {
  const { t } = useTranslation()
  const inviteCodeFromURL = readInviteCodeFromURL()
  const authErrorFromURL = readAuthErrorFromURL()

  const [inviteInfo, setInviteInfo] = useState<InviteValidationResponse | null>(null)
  const [checkingInvite, setCheckingInvite] = useState(Boolean(inviteCodeFromURL))
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [errorMsg, setErrorMsg] = useState(authErrorFromURL ? t('auth.oauthErrorBanner') : '')

  useEffect(() => {
    if (!inviteCodeFromURL) {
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
  }, [inviteCodeFromURL])

  const mode: 'setup' | 'invite' | 'login' = authStatus.needs_setup
    ? 'setup'
    : inviteCodeFromURL
      ? 'invite'
      : 'login'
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
                autoComplete="new-password"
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
