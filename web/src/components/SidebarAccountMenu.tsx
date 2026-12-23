import { ChevronUp, LogOut, ShieldCheck, UserCircle2, Users } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import type { NavRailState, UserSummary } from '../lib/types'
import { UserAvatar } from './UserAvatar'

interface SidebarAccountMenuProps {
  user: UserSummary
  navState: NavRailState
  onOpenProfile: () => void
  onOpenTeamAdminSettings: () => void
  onLogout: () => void
}

export function SidebarAccountMenu({
  user,
  navState,
  onOpenProfile,
  onOpenTeamAdminSettings,
  onLogout,
}: SidebarAccountMenuProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const popoverRef = useRef<HTMLDivElement | null>(null)
  const [coords, setCoords] = useState<{ left: number; bottom: number }>({ left: 12, bottom: 56 })

  const isAdmin = user.role === 'admin'
  const roleLabel = isAdmin ? t('accountSection.roleAdmin') : t('accountSection.roleMember')
  const displayName = user.display_name || user.username

  useLayoutEffect(() => {
    if (!open) {
      return
    }
    const updatePosition = () => {
      const rect = triggerRef.current?.getBoundingClientRect()
      if (!rect) {
        return
      }
      if (navState === 'rail') {
        setCoords({
          left: Math.round(rect.right + 8),
          bottom: Math.max(12, Math.round(window.innerHeight - rect.bottom)),
        })
      } else {
        setCoords({
          left: Math.round(rect.left),
          bottom: Math.max(12, Math.round(window.innerHeight - rect.top + 8)),
        })
      }
    }
    updatePosition()
    window.addEventListener('resize', updatePosition)
    return () => window.removeEventListener('resize', updatePosition)
  }, [open, navState])

  useEffect(() => {
    if (!open) {
      return
    }
    const handlePointerDown = (event: MouseEvent) => {
      const target = event.target as Node | null
      if (!target) {
        return
      }
      if (triggerRef.current?.contains(target) || popoverRef.current?.contains(target)) {
        return
      }
      setOpen(false)
    }
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false)
        triggerRef.current?.focus()
      }
    }
    document.addEventListener('mousedown', handlePointerDown)
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('mousedown', handlePointerDown)
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [open])

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={t('accountSection.menuAriaLabel', { name: displayName, role: roleLabel })}
        title={`${displayName} · ${roleLabel}`}
        onClick={() => setOpen((cur) => !cur)}
        className={`relative flex items-center rounded-lg border transition-colors ${
          navState === 'rail'
            ? 'mx-auto h-9.5 w-9.5 justify-center p-0'
            : 'w-full justify-between gap-2 px-2 py-1.5 text-left'
        }`}
        style={{
          background: open ? 'var(--askify-active)' : 'var(--askify-surface)',
          borderColor: open ? 'var(--askify-accent)' : 'var(--askify-border)',
          color: 'var(--askify-text)',
        }}
      >
        <span className="flex min-w-0 items-center gap-2">
          <UserAvatar user={user} size={28} />
          {navState === 'expanded' && (
            <span className="min-w-0 flex-1">
              <span className="block truncate text-[0.84rem] font-medium leading-tight">
                {displayName}
              </span>
              <span
                className="block truncate text-[0.72rem] leading-tight"
                style={{ color: 'var(--askify-muted)' }}
              >
                {roleLabel}
              </span>
            </span>
          )}
        </span>
        {navState === 'expanded' && (
          <ChevronUp
            className={`h-3.5 w-3.5 shrink-0 transition-transform ${open ? 'rotate-180' : ''}`}
            style={{ color: 'var(--askify-muted)' }}
          />
        )}
      </button>

      {open &&
        createPortal(
          <div
            ref={popoverRef}
            role="menu"
            aria-label={t('accountSection.menuTitle')}
            className="fixed z-50 w-64 rounded-xl border p-1.5 shadow-lg"
            style={{
              left: `${coords.left}px`,
              bottom: `${coords.bottom}px`,
              background: 'var(--askify-surface)',
              borderColor: 'var(--askify-border)',
              color: 'var(--askify-text)',
            }}
          >
            {/* Current signed-in identity summary */}
            <div
              className="mb-1 flex items-center gap-2.5 rounded-lg px-2.5 py-2"
              style={{ background: 'var(--askify-bg)' }}
            >
              <UserAvatar user={user} size={32} />
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-1.5">
                  <span className="truncate text-[0.88rem] font-semibold">{displayName}</span>
                  <span
                    className="inline-flex shrink-0 items-center gap-0.5 rounded-full px-1.5 py-0.5 text-[0.68rem] font-medium"
                    style={{
                      background: isAdmin ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                      color: isAdmin ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      border: '1px solid var(--askify-border)',
                    }}
                  >
                    {isAdmin && <ShieldCheck className="h-2.5 w-2.5" />}
                    {roleLabel}
                  </span>
                </div>
                <div
                  className="mt-0.5 flex items-center gap-1.5 truncate text-[0.74rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <span className="truncate">@{user.username}</span>
                  {user.dingtalk_bound && (
                    <span
                      className="shrink-0 rounded px-1 py-0.2 text-[0.66rem]"
                      style={{
                        background: 'var(--askify-surface)',
                        border: '1px solid var(--askify-border)',
                      }}
                    >
                      {t('accountSection.dingtalkTag')}
                    </span>
                  )}
                </div>
              </div>
            </div>

            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setOpen(false)
                onOpenProfile()
              }}
              className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-[0.84rem] transition-colors hover:bg-[var(--askify-active)]"
            >
              <UserCircle2 className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-accent)' }} />
              <span className="truncate">{t('accountSection.menuProfile')}</span>
            </button>

            {isAdmin && (
              <button
                type="button"
                role="menuitem"
                onClick={() => {
                  setOpen(false)
                  onOpenTeamAdminSettings()
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-[0.84rem] transition-colors hover:bg-[var(--askify-active)]"
              >
                <Users className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-muted)' }} />
                <span className="truncate">{t('accountSection.menuTeamAdmin')}</span>
              </button>
            )}

            <div className="my-1 border-t" style={{ borderColor: 'var(--askify-border)' }} />

            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setOpen(false)
                onLogout()
              }}
              className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-[0.84rem] transition-colors hover:bg-[var(--askify-active)]"
              style={{ color: 'var(--askify-danger, #c43d3d)' }}
            >
              <LogOut className="h-4 w-4 shrink-0" />
              <span className="truncate">{t('accountSection.logoutBtn')}</span>
            </button>
          </div>,
          document.body,
        )}
    </>
  )
}
