import {
  Ban,
  Check,
  CheckCircle2,
  Copy,
  Link2,
  LogOut,
  Plus,
  RefreshCw,
  Shield,
  Trash2,
  Upload,
  Users,
} from 'lucide-react'
import { type ReactNode, useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  createAdminInvite,
  createAdminUser,
  fetchAdminInvites,
  fetchAdminUsers,
  importAdminUsers,
  revokeAdminInvite,
  revokeAdminUser,
  updateAdminUser,
} from '../../lib/api'
import { copyToClipboard, emitToast } from '../../lib/clipboard'
import type {
  AuthStatusResponse,
  ImportUserRecord,
  UserInvite,
  UserRole,
  UserSummary,
} from '../../lib/types'
import { UserAvatar } from '../UserAvatar'

interface TeamAdminSectionProps {
  currentUser: UserSummary
  authStatus: AuthStatusResponse
  scopeBadge?: ReactNode
  hidden?: boolean
}

function parseImportText(raw: string): ImportUserRecord[] {
  const trimmed = raw.trim()
  if (!trimmed) {
    return []
  }
  if (trimmed.startsWith('[')) {
    const parsed = JSON.parse(trimmed) as unknown
    if (!Array.isArray(parsed)) {
      throw new Error('JSON must be an array')
    }
    return parsed as ImportUserRecord[]
  }
  // CSV / 每行格式：username,display_name,role,password,dingtalk_union_id
  const lines = trimmed.split(/\r?\n/).filter((l) => l.trim() && !l.trim().startsWith('#'))
  const records: ImportUserRecord[] = []
  for (let i = 0; i < lines.length; i++) {
    const cols = lines[i].split(',').map((c) => c.trim())
    if (i === 0 && cols[0].toLowerCase() === 'username') {
      continue
    }
    const [username, displayName, role, password, dingtalkUnionId] = cols
    if (!username) {
      continue
    }
    records.push({
      username,
      display_name: displayName || undefined,
      role: role === 'admin' || role === 'member' ? role : undefined,
      password: password || undefined,
      dingtalk_union_id: dingtalkUnionId || undefined,
    })
  }
  return records
}

export function TeamAdminSection({
  currentUser,
  authStatus,
  scopeBadge,
  hidden = false,
}: TeamAdminSectionProps) {
  const { t } = useTranslation()
  const [users, setUsers] = useState<UserSummary[]>([])
  const [invites, setInvites] = useState<UserInvite[]>([])
  const [loading, setLoading] = useState(true)
  const [copiedId, setCopiedId] = useState('')

  // 新建成员
  const [newUsername, setNewUsername] = useState('')
  const [newDisplay, setNewDisplay] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [newRole, setNewRole] = useState<UserRole>('member')
  const [creatingUser, setCreatingUser] = useState(false)

  // 邀请链接
  const [inviteNote, setInviteNote] = useState('')
  const [inviteMaxUses, setInviteMaxUses] = useState('1')
  const [creatingInvite, setCreatingInvite] = useState(false)

  // 批量导入
  const [importOpen, setImportOpen] = useState(false)
  const [importText, setImportText] = useState('')
  const [importUpdateExisting, setImportUpdateExisting] = useState(true)
  const [importing, setImporting] = useState(false)

  const reload = useCallback(async () => {
    setLoading(true)
    try {
      const [uList, iList] = await Promise.all([fetchAdminUsers(), fetchAdminInvites()])
      setUsers(uList)
      setInvites(iList)
    } catch {
      // ignore
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void reload()
  }, [reload])

  if (hidden) {
    return null
  }

  const handleCreateUser = async () => {
    if (!newUsername.trim() || !newPassword || creatingUser) {
      return
    }
    setCreatingUser(true)
    try {
      await createAdminUser({
        username: newUsername.trim(),
        display_name: newDisplay.trim() || undefined,
        password: newPassword,
        role: newRole,
      })
      setNewUsername('')
      setNewDisplay('')
      setNewPassword('')
      await reload()
      emitToast(t('teamAdmin.userCreated'), 'positive')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('teamAdmin.actionFailed'), 'negative')
    } finally {
      setCreatingUser(false)
    }
  }

  const handleToggleRole = async (u: UserSummary) => {
    const nextRole: UserRole = u.role === 'admin' ? 'member' : 'admin'
    try {
      await updateAdminUser(u.id, { role: nextRole })
      await reload()
      emitToast(t('teamAdmin.roleUpdated'), 'positive')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('teamAdmin.actionFailed'), 'negative')
    }
  }

  const handleToggleDisabled = async (u: UserSummary) => {
    try {
      await updateAdminUser(u.id, { disabled: !u.disabled })
      await reload()
      emitToast(
        u.disabled ? t('teamAdmin.userEnabled') : t('teamAdmin.userDisabledRevoked'),
        'info',
      )
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('teamAdmin.actionFailed'), 'negative')
    }
  }

  const handleForceLogout = async (u: UserSummary) => {
    try {
      await revokeAdminUser(u.id)
      await reload()
      emitToast(t('teamAdmin.sessionsRevoked', { name: u.display_name || u.username }), 'info')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('teamAdmin.actionFailed'), 'negative')
    }
  }

  const handleCreateInvite = async () => {
    if (creatingInvite) {
      return
    }
    setCreatingInvite(true)
    try {
      const maxUses = Number.parseInt(inviteMaxUses, 10)
      await createAdminInvite({
        role: 'member',
        note: inviteNote.trim() || undefined,
        max_uses: Number.isFinite(maxUses) && maxUses > 0 ? maxUses : 1,
        expires_in_days: 7,
      })
      setInviteNote('')
      await reload()
      emitToast(t('teamAdmin.inviteCreated'), 'positive')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('teamAdmin.actionFailed'), 'negative')
    } finally {
      setCreatingInvite(false)
    }
  }

  const handleRevokeInvite = async (id: string) => {
    try {
      await revokeAdminInvite(id)
      await reload()
      emitToast(t('teamAdmin.inviteRevoked'), 'info')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('teamAdmin.actionFailed'), 'negative')
    }
  }

  const handleImport = async () => {
    if (importing) {
      return
    }
    setImporting(true)
    try {
      const records = parseImportText(importText)
      if (records.length === 0) {
        emitToast(t('teamAdmin.importEmpty'), 'negative')
        return
      }
      const res = await importAdminUsers({
        users: records,
        update_existing: importUpdateExisting,
      })
      await reload()
      emitToast(
        t('teamAdmin.importResult', {
          created: res.created,
          updated: res.updated,
          skipped: res.skipped,
        }),
        res.errors && res.errors.length > 0 ? 'info' : 'positive',
      )
      if (!res.errors || res.errors.length === 0) {
        setImportText('')
        setImportOpen(false)
      }
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('teamAdmin.actionFailed'), 'negative')
    } finally {
      setImporting(false)
    }
  }

  const origin = typeof window !== 'undefined' ? window.location.origin : ''
  const handleCopyText = async (text: string, key: string) => {
    await copyToClipboard(text)
    setCopiedId(key)
    window.setTimeout(() => setCopiedId(''), 1600)
  }

  return (
    <section
      id="sec-team-admin"
      className="scroll-mt-4 space-y-5 rounded-xl border p-5"
      style={{
        borderColor: 'var(--askify-border)',
        background: 'var(--askify-surface)',
      }}
    >
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <Users className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-accent)' }} />
            <h2 className="text-sm font-semibold">{t('teamAdmin.title')}</h2>
            {scopeBadge}
            <span
              className="rounded-full px-2 py-0.5 font-mono-tabular text-[0.72rem]"
              style={{
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              {users.length}
            </span>
          </div>
          <p className="mt-1 text-xs" style={{ color: 'var(--askify-muted)' }}>
            {t('teamAdmin.subtitle')}
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setImportOpen((v) => !v)}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs font-medium"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          >
            <Upload className="h-3.5 w-3.5" />
            <span>{t('teamAdmin.batchImportBtn')}</span>
          </button>
          <button
            type="button"
            onClick={() => void reload()}
            className="inline-flex h-7 w-7 items-center justify-center rounded-md border"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
            }}
            title={t('common.refresh')}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {/* 钉钉 OAuth 接入状态提示 */}
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
        style={{
          borderColor: authStatus.dingtalk_enabled
            ? 'var(--askify-positive)'
            : 'var(--askify-rule)',
          background: authStatus.dingtalk_enabled
            ? 'var(--askify-positive-bg)'
            : 'var(--askify-raised)',
        }}
      >
        <div className="min-w-0">
          <span className="font-medium">
            {authStatus.dingtalk_enabled
              ? t('teamAdmin.dingtalkEnabled')
              : t('teamAdmin.dingtalkDisabled')}
          </span>
          {authStatus.dingtalk_redirect_url && (
            <div className="font-mono-tabular mt-0.5 truncate text-[0.72rem] opacity-80">
              {authStatus.dingtalk_redirect_url}
            </div>
          )}
        </div>
        {authStatus.dingtalk_redirect_url && (
          <button
            type="button"
            onClick={() => void handleCopyText(authStatus.dingtalk_redirect_url ?? '', 'dt-cb')}
            className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.72rem]"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            {copiedId === 'dt-cb' ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
            <span>{t('teamAdmin.copyCallbackBtn')}</span>
          </button>
        )}
      </div>

      {/* 批量导入 / 名单同步面板 */}
      {importOpen && (
        <div
          className="space-y-2.5 rounded-lg border p-3.5 text-xs"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <div className="font-semibold">{t('teamAdmin.importTitle')}</div>
          <p className="text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
            {t('teamAdmin.importHint')}
          </p>
          <textarea
            rows={4}
            value={importText}
            onChange={(e) => setImportText(e.target.value)}
            placeholder={'alice,Alice,admin,pass1234,\nbob,Bob,member,pass1234,union_xxx'}
            className="font-mono-tabular w-full rounded-md border p-2 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
          <div className="flex flex-wrap items-center justify-between gap-2">
            <label className="inline-flex cursor-pointer items-center gap-1.5 text-xs">
              <input
                type="checkbox"
                checked={importUpdateExisting}
                onChange={(e) => setImportUpdateExisting(e.target.checked)}
              />
              <span>{t('teamAdmin.importUpdateExisting')}</span>
            </label>
            <button
              type="button"
              disabled={importing}
              onClick={() => void handleImport()}
              className="h-8 rounded-md px-3 text-xs font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
              style={{
                background: 'var(--askify-accent)',
                color: 'var(--askify-accent-fg)',
              }}
            >
              {importing ? t('common.saving') : t('teamAdmin.importSubmitBtn')}
            </button>
          </div>
        </div>
      )}

      {/* 成员列表 */}
      <div className="divide-y rounded-lg border" style={{ borderColor: 'var(--askify-rule)' }}>
        {users.map((u) => {
          const isSelf = u.id === currentUser.id
          return (
            <div
              key={u.id}
              className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5 text-xs"
            >
              <div className="flex min-w-0 items-center gap-2.5">
                <UserAvatar user={u} size={30} />
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="font-semibold">{u.display_name || u.username}</span>
                    <code
                      className="font-mono-tabular text-[0.72rem]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      @{u.username}
                    </code>
                    <span
                      className="rounded-full px-1.5 py-0.5 text-[0.7rem] font-medium"
                      style={{
                        background:
                          u.role === 'admin' ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                        color: u.role === 'admin' ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      }}
                    >
                      {u.role === 'admin' ? t('auth.roleAdmin') : t('auth.roleMember')}
                    </span>
                    {u.dingtalk_bound && (
                      <span
                        className="rounded px-1.5 py-0.5 text-[0.68rem]"
                        style={{
                          background: 'var(--askify-positive-bg)',
                          color: 'var(--askify-positive)',
                        }}
                      >
                        DingTalk
                      </span>
                    )}
                    {u.disabled && (
                      <span
                        className="rounded px-1.5 py-0.5 text-[0.68rem]"
                        style={{
                          background: 'var(--askify-negative-bg)',
                          color: 'var(--askify-negative)',
                        }}
                      >
                        {t('teamAdmin.disabledBadge')}
                      </span>
                    )}
                  </div>
                  <div className="mt-0.5 text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                    {t('teamAdmin.userMeta', {
                      tokens: u.active_token_count,
                      lastLogin: u.last_login_at
                        ? new Date(u.last_login_at).toLocaleString()
                        : t('teamAdmin.neverLoggedIn'),
                    })}
                  </div>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-1.5">
                {!isSelf && (
                  <>
                    <button
                      type="button"
                      onClick={() => void handleToggleRole(u)}
                      className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.72rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <Shield className="h-3 w-3" />
                      <span>
                        {u.role === 'admin'
                          ? t('teamAdmin.demoteMemberBtn')
                          : t('teamAdmin.promoteAdminBtn')}
                      </span>
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleForceLogout(u)}
                      className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.72rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        color: 'var(--askify-muted)',
                      }}
                      title={t('teamAdmin.forceLogoutTitle')}
                    >
                      <LogOut className="h-3 w-3" />
                      <span>{t('teamAdmin.forceLogoutBtn')}</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleToggleDisabled(u)}
                      className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.72rem]"
                      style={{
                        borderColor: 'var(--askify-border)',
                        color: u.disabled ? 'var(--askify-positive)' : 'var(--askify-negative)',
                      }}
                    >
                      {u.disabled ? (
                        <CheckCircle2 className="h-3 w-3" />
                      ) : (
                        <Ban className="h-3 w-3" />
                      )}
                      <span>
                        {u.disabled ? t('teamAdmin.enableBtn') : t('teamAdmin.disableBtn')}
                      </span>
                    </button>
                  </>
                )}
              </div>
            </div>
          )
        })}
      </div>

      {/* 手动新建本地成员 */}
      <div
        className="space-y-2 rounded-lg border p-3.5"
        style={{ borderColor: 'var(--askify-rule)', background: 'var(--askify-raised)' }}
      >
        <div className="text-xs font-semibold">{t('teamAdmin.createUserTitle')}</div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-5">
          <input
            type="text"
            value={newUsername}
            onChange={(e) => setNewUsername(e.target.value)}
            placeholder={t('auth.usernameLabel')}
            className="h-8 rounded-md border px-2.5 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
          <input
            type="text"
            value={newDisplay}
            onChange={(e) => setNewDisplay(e.target.value)}
            placeholder={t('auth.displayNameLabel')}
            className="h-8 rounded-md border px-2.5 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
          <input
            type="password"
            value={newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
            placeholder={t('auth.passwordPlaceholder')}
            className="h-8 rounded-md border px-2.5 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          />
          <select
            value={newRole}
            onChange={(e) => setNewRole(e.target.value as UserRole)}
            className="h-8 rounded-md border px-2 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            <option value="member">{t('auth.roleMember')}</option>
            <option value="admin">{t('auth.roleAdmin')}</option>
          </select>
          <button
            type="button"
            disabled={creatingUser}
            onClick={() => void handleCreateUser()}
            className="inline-flex h-8 items-center justify-center gap-1 rounded-md px-3 text-xs font-semibold transition-opacity hover:opacity-90 disabled:opacity-50"
            style={{
              background: 'var(--askify-accent)',
              color: 'var(--askify-accent-fg)',
            }}
          >
            <Plus className="h-3.5 w-3.5" />
            <span>{t('teamAdmin.createUserBtn')}</span>
          </button>
        </div>
      </div>

      {/* 邀请链接管理 */}
      <div className="space-y-2.5">
        <div className="flex items-center gap-1.5 text-xs font-semibold">
          <Link2 className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
          <span>{t('teamAdmin.invitesTitle')}</span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <input
            type="text"
            value={inviteNote}
            onChange={(e) => setInviteNote(e.target.value)}
            placeholder={t('teamAdmin.inviteNotePlaceholder')}
            className="h-8 min-w-[160px] flex-1 rounded-md border px-2.5 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          />
          <select
            value={inviteMaxUses}
            onChange={(e) => setInviteMaxUses(e.target.value)}
            className="h-8 rounded-md border px-2 text-xs outline-none"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          >
            <option value="1">{t('teamAdmin.invite1Use')}</option>
            <option value="5">{t('teamAdmin.invite5Uses')}</option>
            <option value="20">{t('teamAdmin.invite20Uses')}</option>
          </select>
          <button
            type="button"
            disabled={creatingInvite}
            onClick={() => void handleCreateInvite()}
            className="inline-flex h-8 items-center gap-1 rounded-md px-3 text-xs font-semibold"
            style={{
              background: 'var(--askify-accent)',
              color: 'var(--askify-accent-fg)',
            }}
          >
            <Plus className="h-3.5 w-3.5" />
            <span>{t('teamAdmin.createInviteBtn')}</span>
          </button>
        </div>

        {invites.length > 0 && (
          <div className="divide-y rounded-lg border" style={{ borderColor: 'var(--askify-rule)' }}>
            {invites.map((inv) => {
              const inviteUrl = `${origin}/?invite=${encodeURIComponent(inv.code)}`
              const inactive =
                Boolean(inv.revoked_at) || (inv.max_uses > 0 && inv.used_count >= inv.max_uses)
              return (
                <div
                  key={inv.id}
                  className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <code className="font-mono-tabular text-[0.72rem]">{inv.code}</code>
                      {inv.note && <span style={{ color: 'var(--askify-muted)' }}>{inv.note}</span>}
                      <span
                        className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.7rem]"
                        style={{
                          background: 'var(--askify-raised)',
                          color: 'var(--askify-muted)',
                        }}
                      >
                        {inv.used_count}/{inv.max_uses || '∞'}
                      </span>
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5">
                    {!inactive && (
                      <>
                        <button
                          type="button"
                          onClick={() => void handleCopyText(inviteUrl, inv.id)}
                          className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.72rem]"
                          style={{
                            borderColor: 'var(--askify-control)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          {copiedId === inv.id ? (
                            <Check className="h-3 w-3" />
                          ) : (
                            <Copy className="h-3 w-3" />
                          )}
                          <span>{t('teamAdmin.copyInviteBtn')}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleRevokeInvite(inv.id)}
                          className="inline-flex h-7 items-center gap-1 rounded border px-2 text-[0.72rem]"
                          style={{
                            borderColor: 'var(--askify-border)',
                            color: 'var(--askify-negative)',
                          }}
                        >
                          <Trash2 className="h-3 w-3" />
                        </button>
                      </>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>
    </section>
  )
}
