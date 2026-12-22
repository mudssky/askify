import { Check, Copy, KeyRound, LogOut, Plus, Shield, Trash2, User } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { createMyToken, fetchMyTokens, revokeMyToken, updateMyProfile } from '../../lib/api'
import { copyToClipboard, emitToast } from '../../lib/clipboard'
import type { CreatedPersonalAccessToken, PersonalAccessToken, UserSummary } from '../../lib/types'

interface AccountAndTokensSectionProps {
  user: UserSummary
  onUserUpdated: (next: UserSummary) => void
  onLogout: () => void
  hidden?: boolean
}

export function AccountAndTokensSection({
  user,
  onUserUpdated,
  onLogout,
  hidden = false,
}: AccountAndTokensSectionProps) {
  const { t } = useTranslation()
  const [tokens, setTokens] = useState<PersonalAccessToken[]>([])
  const [loadingTokens, setLoadingTokens] = useState(true)
  const [tokenName, setTokenName] = useState('')
  const [tokenDays, setTokenDays] = useState('0')
  const [creatingToken, setCreatingToken] = useState(false)
  const [justCreated, setJustCreated] = useState<CreatedPersonalAccessToken | null>(null)
  const [copiedKey, setCopiedKey] = useState('')

  const [displayName, setDisplayName] = useState(user.display_name)
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [savingProfile, setSavingProfile] = useState(false)

  useEffect(() => {
    setDisplayName(user.display_name)
  }, [user.display_name])

  const loadTokens = useCallback(async () => {
    setLoadingTokens(true)
    try {
      const list = await fetchMyTokens()
      setTokens(list)
    } catch {
      setTokens([])
    } finally {
      setLoadingTokens(false)
    }
  }, [])

  useEffect(() => {
    void loadTokens()
  }, [loadTokens])

  if (hidden) {
    return null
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
      await loadTokens()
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
      await loadTokens()
      emitToast(t('accountSection.tokenRevoked'), 'info')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('accountSection.tokenRevokeFailed'),
        'negative',
      )
    }
  }

  const serverOrigin =
    typeof window !== 'undefined' ? window.location.origin : 'https://askify.internal'
  const cliSnippet = justCreated
    ? `askify profile add team --server ${serverOrigin} --token ${justCreated.plaintext} --use`
    : ''

  const handleCopy = async (text: string, key: string) => {
    await copyToClipboard(text)
    setCopiedKey(key)
    window.setTimeout(() => setCopiedKey(''), 1600)
  }

  return (
    <section
      id="sec-account"
      className="scroll-mt-4 rounded-xl border p-5"
      style={{
        borderColor: 'var(--askify-border)',
        background: 'var(--askify-surface)',
      }}
    >
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <User className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-accent)' }} />
            <h2 className="text-sm font-semibold">{t('accountSection.title')}</h2>
            <span
              className="rounded-full px-2 py-0.5 text-[0.72rem] font-medium"
              style={{
                background:
                  user.role === 'admin' ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                color: user.role === 'admin' ? 'var(--askify-accent)' : 'var(--askify-muted)',
              }}
            >
              {user.role === 'admin' ? t('auth.roleAdmin') : t('auth.roleMember')}
            </span>
          </div>
          <p className="mt-1 text-xs" style={{ color: 'var(--askify-muted)' }}>
            {t('accountSection.subtitle', { username: user.username })}
          </p>
        </div>

        <button
          type="button"
          onClick={onLogout}
          className="inline-flex h-8 items-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition-opacity hover:opacity-85"
          style={{
            borderColor: 'var(--askify-control)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-text)',
          }}
        >
          <LogOut className="h-3.5 w-3.5" />
          <span>{t('accountSection.logoutBtn')}</span>
        </button>
      </div>

      {/* 个人资料与密码修改 */}
      <div
        className="mb-5 grid grid-cols-1 gap-3 rounded-lg border p-3.5 sm:grid-cols-3"
        style={{
          borderColor: 'var(--askify-rule)',
          background: 'var(--askify-raised)',
        }}
      >
        <div>
          <label
            htmlFor="acct-display-name"
            className="mb-1 block text-[0.75rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('auth.displayNameLabel')}
          </label>
          <input
            id="acct-display-name"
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
            htmlFor="acct-cur-pwd"
            className="mb-1 block text-[0.75rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('accountSection.currentPasswordLabel')}
          </label>
          <input
            id="acct-cur-pwd"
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
            htmlFor="acct-new-pwd"
            className="mb-1 block text-[0.75rem]"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('accountSection.newPasswordLabel')}
          </label>
          <div className="flex gap-2">
            <input
              id="acct-new-pwd"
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

      {/* 个人访问令牌（PAT）管理 */}
      <div className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="flex items-center gap-1.5 text-xs font-semibold">
              <KeyRound className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
              <span>{t('accountSection.patTitle')}</span>
            </div>
            <p className="mt-0.5 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
              {t('accountSection.patDesc')}
            </p>
          </div>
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
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          />
          <select
            value={tokenDays}
            onChange={(e) => setTokenDays(e.target.value)}
            className="h-8 rounded-md border px-2 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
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
            className="inline-flex h-8 items-center gap-1 rounded-md px-3 text-xs font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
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
            <div
              className="flex items-center gap-1.5 font-semibold"
              style={{ color: 'var(--askify-positive)' }}
            >
              <Shield className="h-3.5 w-3.5" />
              <span>{t('accountSection.patCreatedNotice')}</span>
            </div>
            <div className="flex items-center gap-2">
              <code
                className="font-mono-tabular flex-1 overflow-x-auto rounded border px-2 py-1 text-[0.75rem]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                {justCreated.plaintext}
              </code>
              <button
                type="button"
                onClick={() => void handleCopy(justCreated.plaintext, 'pat')}
                className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.75rem] font-medium"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                {copiedKey === 'pat' ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                <span>{t('accountSection.copyTokenBtn')}</span>
              </button>
            </div>
            <div className="flex items-center gap-2">
              <code
                className="font-mono-tabular flex-1 overflow-x-auto rounded border px-2 py-1 text-[0.72rem]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
              >
                {cliSnippet}
              </code>
              <button
                type="button"
                onClick={() => void handleCopy(cliSnippet, 'cli')}
                className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.75rem] font-medium"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                {copiedKey === 'cli' ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                <span>{t('accountSection.copyCliBtn')}</span>
              </button>
            </div>
          </div>
        )}

        <div className="divide-y rounded-lg border" style={{ borderColor: 'var(--askify-rule)' }}>
          {loadingTokens ? (
            <div className="px-3 py-4 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('common.loading')}
            </div>
          ) : tokens.length === 0 ? (
            <div className="px-3 py-4 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('accountSection.patEmpty')}
            </div>
          ) : (
            tokens.map((tok) => {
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
                        className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.7rem]"
                        style={{
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-muted)',
                        }}
                      >
                        {tok.prefix}…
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
                    <div className="mt-0.5 text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                      {tok.last_used_at
                        ? t('accountSection.patLastUsed', {
                            time: new Date(tok.last_used_at).toLocaleString(),
                          })
                        : t('accountSection.patNeverUsed')}
                    </div>
                  </div>
                  {!revoked && (
                    <button
                      type="button"
                      onClick={() => void handleRevokeToken(tok.id)}
                      className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.75rem] transition-opacity hover:opacity-85"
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
            })
          )}
        </div>
      </div>
    </section>
  )
}
