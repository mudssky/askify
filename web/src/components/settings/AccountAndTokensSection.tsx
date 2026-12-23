import { ArrowUpRight, LogOut, ShieldCheck, User } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { UserSummary } from '../../lib/types'
import { UserAvatar } from '../UserAvatar'

interface AccountAndTokensSectionProps {
  user: UserSummary
  onOpenProfile: () => void
  onLogout: () => void
  hidden?: boolean
}

export function AccountAndTokensSection({
  user,
  onOpenProfile,
  onLogout,
  hidden = false,
}: AccountAndTokensSectionProps) {
  const { t } = useTranslation()

  if (hidden) {
    return null
  }

  const isAdmin = user.role === 'admin'
  const displayName = user.display_name || user.username

  return (
    <section
      id="sec-account"
      className="scroll-mt-4 rounded-xl border p-5"
      style={{
        borderColor: 'var(--askify-border)',
        background: 'var(--askify-surface)',
      }}
    >
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex min-w-0 items-center gap-3.5">
          <UserAvatar user={user} size={46} />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <User className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-accent)' }} />
              <h2 className="text-sm font-semibold">{t('accountSection.title')}</h2>
              <span
                className="inline-flex items-center gap-0.5 rounded-full px-2 py-0.5 text-[0.72rem] font-medium"
                style={{
                  background: isAdmin ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                  color: isAdmin ? 'var(--askify-accent)' : 'var(--askify-muted)',
                }}
              >
                {isAdmin && <ShieldCheck className="h-3 w-3" />}
                {isAdmin ? t('auth.roleAdmin') : t('auth.roleMember')}
              </span>
              {user.dingtalk_bound && (
                <span
                  className="rounded-full px-2 py-0.5 text-[0.7rem] font-medium"
                  style={{
                    background: 'var(--askify-positive-bg)',
                    color: 'var(--askify-positive)',
                  }}
                >
                  {t('accountSection.dingtalkTag')}
                </span>
              )}
            </div>
            <p className="mt-1 text-xs" style={{ color: 'var(--askify-muted)' }}>
              {displayName} (@{user.username}) ·{' '}
              {t('accountSection.summaryMovedHint', { count: user.active_token_count })}
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={onOpenProfile}
            className="inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition-opacity hover:opacity-90"
            style={{
              background: 'var(--askify-accent)',
              color: 'var(--askify-accent-fg)',
            }}
          >
            <span>{t('accountSection.openProfileBtn')}</span>
            <ArrowUpRight className="h-3.5 w-3.5" />
          </button>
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
      </div>
    </section>
  )
}
