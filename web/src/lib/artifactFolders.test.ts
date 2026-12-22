import { describe, expect, it } from 'vitest'
import {
  buildArtifactFolderTree,
  extractRelativeDir,
  getFolderAncestors,
  joinFolderPath,
  normalizeFolderPath,
} from './artifactFolders'

describe('artifactFolders utilities', () => {
  it('normalizes and joins folder paths cleanly', () => {
    expect(normalizeFolderPath(' /prototypes//homepage/ ')).toBe('prototypes/homepage')
    expect(normalizeFolderPath('specs\\v0.5\\arch')).toBe('specs/v0.5/arch')
    expect(normalizeFolderPath('../a/./b')).toBe('a/b')
    expect(joinFolderPath('prototypes', 'design-kit/icons')).toBe('prototypes/design-kit/icons')
    expect(joinFolderPath('', 'design-kit')).toBe('design-kit')
  })

  it('extracts relative directory from webkitRelativePath', () => {
    expect(extractRelativeDir('design-kit/icons/tray.png')).toBe('design-kit/icons')
    expect(extractRelativeDir('single.png')).toBe('')
    expect(extractRelativeDir(undefined)).toBe('')
  })

  it('returns ancestor paths excluding self', () => {
    expect(getFolderAncestors('a/b/c')).toEqual(['a', 'a/b'])
    expect(getFolderAncestors('a')).toEqual([])
  })

  it('builds sorted nested tree including empty folders', () => {
    const tree = buildArtifactFolderTree([
      { name: 'specs', count: 1 },
      { name: 'prototypes/mobile', count: 2 },
      { name: 'prototypes', count: 5 },
      { name: 'prototypes/homepage', count: 3 },
      { name: 'archive', count: 0 },
    ])
    expect(tree.map((n) => n.path)).toEqual(['archive', 'prototypes', 'specs'])
    expect(tree[0].count).toBe(0)
    expect(tree[1].children.map((c) => `${c.path}:${c.count}`)).toEqual([
      'prototypes/homepage:3',
      'prototypes/mobile:2',
    ])
  })
})
