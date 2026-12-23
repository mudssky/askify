import { useMemo, useState } from 'react'
import { buildAvatarDataUri, computeUserInitials, parseAvatarSource } from '../lib/avatar'
import type { UserSummary } from '../lib/types'

interface UserAvatarProps {
  user: Pick<UserSummary, 'id' | 'username' | 'display_name' | 'avatar_url'>
  size?: number
  className?: string
  avatarOverride?: string | null
}

export function UserAvatar({ user, size = 28, className = '', avatarOverride }: UserAvatarProps) {
  const effectiveUrl = avatarOverride !== undefined ? avatarOverride : user.avatar_url
  const [failedUrl, setFailedUrl] = useState<string | null>(null)

  const initials = useMemo(
    () => computeUserInitials(user.display_name, user.username),
    [user.display_name, user.username],
  )

  const parsed = useMemo(
    () => parseAvatarSource(effectiveUrl, user.username || user.id || 'askify'),
    [effectiveUrl, user.username, user.id],
  )

  const fallbackUri = useMemo(
    () =>
      buildAvatarDataUri({
        style: parsed.kind === 'preset' ? parsed.style : 'monogram',
        seed: parsed.kind === 'preset' ? parsed.seed : user.username || user.id || 'askify',
        initials,
      }),
    [parsed, user.username, user.id, initials],
  )

  const imageFailed = parsed.kind === 'image' && failedUrl === parsed.url
  const src = parsed.kind === 'image' && !imageFailed ? parsed.url : fallbackUri
  const alt = user.display_name || user.username || 'User'

  return (
    <img
      src={src}
      alt={alt}
      width={size}
      height={size}
      onError={() => {
        if (parsed.kind === 'image' && failedUrl !== parsed.url) {
          setFailedUrl(parsed.url)
        }
      }}
      referrerPolicy="no-referrer"
      className={`shrink-0 rounded-full object-cover ${className}`}
      style={{
        width: `${size}px`,
        height: `${size}px`,
        border: '1px solid var(--askify-border)',
      }}
    />
  )
}
