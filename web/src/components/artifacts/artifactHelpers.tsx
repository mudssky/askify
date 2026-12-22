import {
  Box,
  FileCode2,
  FileSpreadsheet,
  FileText,
  Film,
  Globe,
  Image as ImageIcon,
  Layers,
  Music,
} from 'lucide-react'
import { resolvePublicWebUrl } from '../../lib/navigation'
import type { ArtifactEntry, ArtifactFacets, DesktopStatus } from '../../lib/types'

export const EMPTY_FACETS: ArtifactFacets = {
  total_all: 0,
  total_bytes: 0,
  by_kind: {},
  by_source_group: {},
  by_adopted: {},
  projects: [],
  tags: [],
  roadmaps: [],
  milestones: [],
}

export function renderKindIcon(kind: string, className = 'h-4 w-4') {
  switch (kind.toLowerCase()) {
    case 'image':
      return <ImageIcon className={className} />
    case 'html':
    case 'url':
      return <Globe className={className} />
    case 'markdown':
    case 'office':
    case 'pdf':
      return <FileText className={className} />
    case 'table':
      return <FileSpreadsheet className={className} />
    case 'code':
      return <FileCode2 className={className} />
    case 'video':
      return <Film className={className} />
    case 'audio':
      return <Music className={className} />
    case 'model':
      return <Box className={className} />
    default:
      return <Layers className={className} />
  }
}

export function resolvePublicPreviewUrl(
  entry: ArtifactEntry,
  isDesktopShell: boolean,
  desktopStatus?: DesktopStatus | null,
): string {
  const raw = entry.preview_url || (entry.ref_type === 'url' ? entry.ref : '') || ''
  if (!raw) {
    return ''
  }
  if (/^https?:\/\//i.test(raw)) {
    return raw
  }
  const base = resolvePublicWebUrl(
    { tab: 'workbench', itemId: null },
    {
      origin: typeof window !== 'undefined' ? window.location.origin : '',
      isDesktopShell,
      desktopStatus,
    },
  )
  const originBase = base.url.replace(/\/+$/, '')
  return `${originBase}${raw.startsWith('/') ? raw : `/${raw}`}`
}
