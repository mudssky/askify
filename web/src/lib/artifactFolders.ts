import type { ArtifactFacetCount } from './types'

export const ARTIFACT_FOLDER_UNFILED = '__unfiled__'

export interface ArtifactFolderTreeNode {
  name: string
  path: string
  count: number
  children: ArtifactFolderTreeNode[]
}

/**
 * 规范化用户输入的虚拟目录路径（去除多余斜杠与空白，统一使用 `/` 分隔）。
 */
export function normalizeFolderPath(raw: string): string {
  return raw
    .replace(/\\/g, '/')
    .split('/')
    .map((s) => s.trim())
    .filter((s) => s.length > 0 && s !== '.' && s !== '..')
    .join('/')
}

/**
 * 拼接父目录与相对子路径（用于本地文件夹批量上传保留子目录层级）。
 */
export function joinFolderPath(base: string, sub: string): string {
  const b = normalizeFolderPath(base)
  const s = normalizeFolderPath(sub)
  if (!b) return s
  if (!s) return b
  return `${b}/${s}`
}

/**
 * 提取浏览器的 File.webkitRelativePath 中的目录部分（去除末尾文件名）。
 */
export function extractRelativeDir(webkitRelativePath: string | undefined): string {
  if (!webkitRelativePath) return ''
  const norm = webkitRelativePath.replace(/\\/g, '/')
  const idx = norm.lastIndexOf('/')
  if (idx <= 0) return ''
  return normalizeFolderPath(norm.slice(0, idx))
}

/**
 * 返回路径的各级祖先目录（不含自身），用于在选中深层目录时自动展开左树。
 */
export function getFolderAncestors(cleanPath: string): string[] {
  const norm = normalizeFolderPath(cleanPath)
  if (!norm) return []
  const parts = norm.split('/')
  const out: string[] = []
  for (let i = 1; i < parts.length; i += 1) {
    out.push(parts.slice(0, i).join('/'))
  }
  return out
}

/**
 * 将后端平铺的 `facets.folders`（已包含空目录与祖先递归计数）构造为嵌套目录树。
 */
export function buildArtifactFolderTree(folders: ArtifactFacetCount[]): ArtifactFolderTreeNode[] {
  const map = new Map<string, ArtifactFolderTreeNode>()

  const ensureNode = (fullPath: string): ArtifactFolderTreeNode => {
    const existing = map.get(fullPath)
    if (existing) return existing
    const parts = fullPath.split('/')
    const node: ArtifactFolderTreeNode = {
      name: parts[parts.length - 1] ?? fullPath,
      path: fullPath,
      count: 0,
      children: [],
    }
    map.set(fullPath, node)
    if (parts.length > 1) {
      const parentPath = parts.slice(0, -1).join('/')
      const parent = ensureNode(parentPath)
      parent.children.push(node)
    }
    return node
  }

  for (const item of folders) {
    const norm = normalizeFolderPath(item.name)
    if (!norm) continue
    const node = ensureNode(norm)
    node.count = item.count
  }

  const sortRecursive = (nodes: ArtifactFolderTreeNode[]) => {
    nodes.sort((a, b) => a.name.localeCompare(b.name))
    for (const n of nodes) {
      if (n.children.length > 0) {
        sortRecursive(n.children)
      }
    }
  }

  const roots: ArtifactFolderTreeNode[] = []
  for (const node of map.values()) {
    if (!node.path.includes('/')) {
      roots.push(node)
    }
  }
  sortRecursive(roots)
  return roots
}
