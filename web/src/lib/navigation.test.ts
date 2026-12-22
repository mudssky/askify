import { describe, expect, it } from 'vitest'
import {
  buildAppRoutePath,
  createNavHistory,
  parseAppRouteFromLocation,
  pushNavHistory,
  replaceNavHistory,
  resolvePublicWebUrl,
  routesEqual,
  stepNavHistory,
} from './navigation'
import type { DesktopStatus } from './types'

describe('navigation semantic route & history helpers', () => {
  it('parses and serializes semantic path routes cleanly', () => {
    expect(parseAppRouteFromLocation('/')).toEqual({ tab: 'workbench', itemId: null })
    expect(parseAppRouteFromLocation('/asks/ask-20261221-013')).toEqual({
      tab: 'workbench',
      itemId: 'ask-20261221-013',
    })
    expect(parseAppRouteFromLocation('/workspaces/askify/roadmaps')).toEqual({
      tab: 'workspaces',
      wsId: 'askify',
      wsSub: 'roadmaps',
    })
    expect(parseAppRouteFromLocation('/workspaces/demo-repo')).toEqual({
      tab: 'workspaces',
      wsId: 'demo-repo',
      wsSub: 'tasks',
    })
    expect(parseAppRouteFromLocation('/artifacts/art-20261221-001')).toEqual({
      tab: 'artifacts',
      artifactId: 'art-20261221-001',
    })
    expect(parseAppRouteFromLocation('/artifacts', '?folder=prototypes/homepage')).toEqual({
      tab: 'artifacts',
      artifactId: null,
      artifactFolder: 'prototypes/homepage',
    })
    expect(parseAppRouteFromLocation('/history')).toEqual({ tab: 'history' })
    expect(parseAppRouteFromLocation('/shares')).toEqual({ tab: 'shares' })
    expect(parseAppRouteFromLocation('/settings')).toEqual({ tab: 'settings' })

    expect(buildAppRoutePath({ tab: 'workbench', itemId: null })).toBe('/')
    expect(buildAppRoutePath({ tab: 'workbench', itemId: 'ask-1' })).toBe('/asks/ask-1')
    expect(buildAppRoutePath({ tab: 'history' })).toBe('/history')
    expect(buildAppRoutePath({ tab: 'shares' })).toBe('/shares')
    expect(buildAppRoutePath({ tab: 'artifacts', artifactId: null })).toBe('/artifacts')
    expect(buildAppRoutePath({ tab: 'artifacts', artifactId: 'art-1' })).toBe('/artifacts/art-1')
    expect(
      buildAppRoutePath({
        tab: 'artifacts',
        artifactId: null,
        artifactFolder: 'prototypes/homepage',
      }),
    ).toBe('/artifacts?folder=prototypes%2Fhomepage')
    expect(buildAppRoutePath({ tab: 'workspaces', wsId: 'askify', wsSub: 'tasks' })).toBe(
      '/workspaces/askify',
    )
    expect(buildAppRoutePath({ tab: 'workspaces', wsId: 'askify', wsSub: 'roadmaps' })).toBe(
      '/workspaces/askify/roadmaps',
    )
    expect(buildAppRoutePath({ tab: 'settings' }, '?embed=1&theme=sepia&item=old')).toBe(
      '/settings?embed=1&theme=sepia',
    )
  })

  it('pushes, deduplicates, replaces, and steps back/forward in history stack', () => {
    let hist = createNavHistory({ tab: 'workbench', itemId: 'ask-1' })
    hist = pushNavHistory(hist, { tab: 'workbench', itemId: 'ask-1' })
    expect(hist.entries).toHaveLength(1)

    hist = pushNavHistory(hist, { tab: 'history' })
    hist = pushNavHistory(hist, { tab: 'workspaces', wsId: 'repo-a', wsSub: 'roadmaps' })
    expect(hist.index).toBe(2)

    const back1 = stepNavHistory(hist, -1)
    if (!back1) {
      throw new Error('expected back1 step')
    }
    expect(back1.route).toEqual({ tab: 'history' })
    expect(back1.state.index).toBe(1)

    const back2 = stepNavHistory(back1.state, -1)
    if (!back2) {
      throw new Error('expected back2 step')
    }
    expect(back2.route).toEqual({ tab: 'workbench', itemId: 'ask-1' })
    expect(stepNavHistory(back2.state, -1)).toBeNull()

    const branched = pushNavHistory(back1.state, { tab: 'settings' })
    expect(branched.entries).toHaveLength(3)
    expect(branched.entries[2]).toEqual({ tab: 'settings' })
    expect(stepNavHistory(branched, 1)).toBeNull()

    const replaced = replaceNavHistory(branched, { tab: 'settings' })
    expect(routesEqual(replaced.entries[replaced.index], { tab: 'settings' })).toBe(true)
  })

  it('maps desktop loopback origin to remote server semantic URL when resolving public Web link', () => {
    const remoteDesktop = {
      mode: 'remote',
      configured_mode: 'remote',
      state: 'connected',
      target_url: 'https://bench.example.com',
      remote_url: 'https://bench.example.com',
      has_token: true,
      pending_count: 1,
      notify_enabled: true,
      close_to_tray: true,
      popup_mode: 'background',
      ask_popup_position: 'center',
      notify_popup_position: 'top-right',
    } as DesktopStatus

    const mapped = resolvePublicWebUrl(
      { tab: 'workspaces', wsId: 'askify', wsSub: 'roadmaps' },
      {
        origin: 'http://127.0.0.1:54321',
        isDesktopShell: true,
        desktopStatus: remoteDesktop,
      },
    )
    expect(mapped).toEqual({
      url: 'https://bench.example.com/workspaces/askify/roadmaps',
      mappedToRemote: true,
      isLocalOnly: false,
    })

    const localDesktop = {
      ...remoteDesktop,
      mode: 'local',
      target_url: 'http://127.0.0.1:4173',
    } as DesktopStatus
    const localRes = resolvePublicWebUrl(
      { tab: 'workbench', itemId: 'ask-42' },
      {
        origin: 'http://127.0.0.1:54321',
        isDesktopShell: true,
        desktopStatus: localDesktop,
      },
    )
    expect(localRes).toEqual({
      url: 'http://127.0.0.1:4173/asks/ask-42',
      mappedToRemote: false,
      isLocalOnly: true,
    })

    const webRes = resolvePublicWebUrl(
      { tab: 'history' },
      {
        origin: 'https://bench.example.com',
        isDesktopShell: false,
        desktopStatus: null,
      },
    )
    expect(webRes).toEqual({
      url: 'https://bench.example.com/history',
      mappedToRemote: false,
      isLocalOnly: false,
    })
  })
})
