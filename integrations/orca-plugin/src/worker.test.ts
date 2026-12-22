import { assert, mockHost, mountWorker, test } from 'orca/testing'
import {
  buildDispatchPrompt,
  filterTasksByStatus,
  filterWorkspacesBySource,
  loadAskifyConnection,
} from './askifyClient'
import * as main from './worker'

test('resolves named Askify profile by key or label from config.json', () => {
  const sampleCfg = JSON.stringify({
    server: 'http://127.0.0.1:4173',
    token: 'default-tok',
    active_profile: 'home',
    profiles: {
      home: { label: '家里', server: 'http://home.example.com', token: 'home-tok' },
      work: { label: '公司', server: 'https://work.example.com/', token: 'work-tok' },
    },
  })

  const active = loadAskifyConnection({ readFile: () => sampleCfg })
  assert.equal(active.serverUrl, 'http://home.example.com')
  assert.equal(active.token, 'home-tok')
  assert.equal(active.profiles.length, 2)

  const byLabel = loadAskifyConnection({ profile: '公司', readFile: () => sampleCfg })
  assert.equal(byLabel.serverUrl, 'https://work.example.com')
  assert.equal(byLabel.token, 'work-tok')
  assert.equal(byLabel.profileName, 'work')
})

test('filters multi-source workspaces by source_mode, provider kind, and allowlist', () => {
  const workspaces = [
    {
      id: 'builtin-core',
      name: 'Built-in Core',
      kind: 'builtin',
      source_mode: 'builtin',
      active_tasks: 2,
      archived_tasks: 1,
      has_roadmaps: true,
      roadmap_count: 1,
    },
    {
      id: 'agents/askify',
      name: 'askify',
      kind: 'fernflow',
      source_mode: 'local',
      active_tasks: 3,
      archived_tasks: 30,
      has_roadmaps: true,
      roadmap_count: 1,
    },
    {
      id: 'src-workorders',
      name: 'Workorders',
      kind: 'gitlab',
      source_mode: 'external',
      active_tasks: 8,
      archived_tasks: 50,
      has_roadmaps: false,
      roadmap_count: 0,
    },
  ]

  assert.equal(filterWorkspacesBySource(workspaces, 'all').length, 3)
  assert.deepEqual(
    filterWorkspacesBySource(workspaces, 'local').map((w) => w.id),
    ['agents/askify'],
  )
  assert.deepEqual(
    filterWorkspacesBySource(workspaces, 'gitlab').map((w) => w.id),
    ['src-workorders'],
  )
  assert.deepEqual(
    filterWorkspacesBySource(workspaces, 'all', 'builtin-core, src-workorders').map((w) => w.id),
    ['builtin-core', 'src-workorders'],
  )
})

test('filters tasks by status and builds rich dispatch prompt', () => {
  const tasks = [
    { id: 't1', dir_name: 't1', title: 'Active task', status: 'in_progress', priority: 'P1' },
    { id: 't2', dir_name: 't2', title: 'Planned task', status: 'planning', priority: 'P2' },
    { id: 't3', dir_name: 't3', title: 'Done task', status: 'completed', archived: true },
  ]
  assert.deepEqual(
    filterTasksByStatus(tasks, 'active').map((t) => t.id),
    ['t1', 't2'],
  )
  assert.deepEqual(
    filterTasksByStatus(tasks, 'completed').map((t) => t.id),
    ['t3'],
  )

  const prompt = buildDispatchPrompt(
    {
      id: 'src-workorders',
      name: 'Workorders',
      kind: 'gitlab',
      source_mode: 'external',
      active_tasks: 1,
      archived_tasks: 0,
      has_roadmaps: false,
      roadmap_count: 0,
    },
    {
      id: '42',
      dir_name: '42',
      title: 'Fix OAuth callback',
      status: 'open',
      priority: 'P1',
      external_ref: 'team/app#42',
      url: 'https://gitlab.example.com/team/app/-/issues/42',
    },
  )
  assert.ok(prompt.includes('Fix OAuth callback'))
  assert.ok(prompt.includes('team/app#42'))
  assert.ok(prompt.includes('https://gitlab.example.com/team/app/-/issues/42'))
})

test('worker serves seeded snapshot cleanly', async () => {
  const host = mockHost({
    storage: {
      'askify.mockSnapshot': {
        connected: true,
        serverUrl: 'http://127.0.0.1:4173',
        profileName: 'home',
        profiles: [],
        sourceFilter: 'all',
        statusFilter: 'active',
        selectedWorkspaceId: 'agents/askify',
        pendingAskCount: 1,
        workspaces: [
          {
            id: 'agents/askify',
            name: 'askify',
            kind: 'fernflow',
            source_mode: 'local',
            active_tasks: 1,
            archived_tasks: 0,
            has_roadmaps: false,
            roadmap_count: 0,
          },
        ],
        tasks: [
          { id: 't1', dir_name: 't1', title: 'Build Orca Plugin', status: 'in_progress' },
        ],
        roadmaps: [],
        defaultAgent: 'claude',
        updatedAt: '2026-12-22T14:00:00Z',
      },
    },
  })
  const worker = await mountWorker(main, { host })
  const snap = await worker.request('askify.snapshot', { sourceFilter: 'local' })
  assert.equal(snap.connected, true)
  assert.equal(snap.pendingAskCount, 1)
  assert.equal(snap.tasks.length, 1)
  assert.equal(snap.sourceFilter, 'local')
  await worker.deactivate()
})
