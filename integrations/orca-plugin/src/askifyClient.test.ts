import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildDispatchPrompt,
  fetchAskifySnapshot,
  filterTasksByStatus,
  filterWorkspacesBySource,
  loadAskifyConnection,
} from './askifyClient.ts'

test('loadAskifyConnection resolves active profile and label aliases', () => {
  const cfg = JSON.stringify({
    server: 'http://127.0.0.1:4173',
    token: 'legacy-tok',
    active_profile: 'home',
    profiles: {
      home: { label: '家里', server: 'http://home.example.com', token: 'home-tok' },
      work: { label: '公司', server: 'https://work.example.com/', token: 'work-tok' },
    },
  })

  const defConn = loadAskifyConnection({ readFile: () => cfg })
  assert.equal(defConn.serverUrl, 'http://home.example.com')
  assert.equal(defConn.token, 'home-tok')
  assert.equal(defConn.profileName, 'home')

  const workConn = loadAskifyConnection({ profile: '公司', readFile: () => cfg })
  assert.equal(workConn.serverUrl, 'https://work.example.com')
  assert.equal(workConn.token, 'work-tok')
  assert.equal(workConn.profileName, 'work')

  const overrideConn = loadAskifyConnection({
    serverOverride: 'http://127.0.0.1:9999/',
    readFile: () => cfg,
  })
  assert.equal(overrideConn.serverUrl, 'http://127.0.0.1:9999')
  assert.equal(overrideConn.token, '')
})

test('filterWorkspacesBySource supports source_mode, provider kind, and allowlist', () => {
  const list = [
    {
      id: 'builtin-core',
      name: 'Built-in Core',
      kind: 'builtin',
      source_mode: 'builtin',
      active_tasks: 2,
      archived_tasks: 0,
      has_roadmaps: true,
      roadmap_count: 1,
    },
    {
      id: 'agents/askify',
      name: 'askify',
      kind: 'fernflow',
      source_mode: 'local',
      active_tasks: 3,
      archived_tasks: 35,
      has_roadmaps: true,
      roadmap_count: 1,
    },
    {
      id: 'src-workorders',
      name: 'AI Workorders',
      kind: 'gitlab',
      source_mode: 'external',
      active_tasks: 12,
      archived_tasks: 100,
      has_roadmaps: false,
      roadmap_count: 0,
    },
  ]

  assert.equal(filterWorkspacesBySource(list, 'all').length, 3)
  assert.deepEqual(
    filterWorkspacesBySource(list, 'builtin').map((w) => w.id),
    ['builtin-core'],
  )
  assert.deepEqual(
    filterWorkspacesBySource(list, 'local').map((w) => w.id),
    ['agents/askify'],
  )
  assert.deepEqual(
    filterWorkspacesBySource(list, 'gitlab').map((w) => w.id),
    ['src-workorders'],
  )
  assert.deepEqual(
    filterWorkspacesBySource(list, 'all', 'agents/askify, src-workorders').map((w) => w.id),
    ['agents/askify', 'src-workorders'],
  )
})

test('fetchAskifySnapshot aggregates pending Asks, filtered workspaces, tasks, and roadmaps', async () => {
  const requestedUrls: string[] = []
  const mockFetch = async (url: string) => {
    requestedUrls.push(url)
    if (url.endsWith('/api/items?status=pending')) {
      return { ok: true, status: 200, json: async () => ({ items: [{ id: 'ask-1' }, { id: 'ask-2' }] }) }
    }
    if (url.endsWith('/api/workspaces')) {
      return {
        ok: true,
        status: 200,
        json: async () => ({
          workspaces: [
            {
              id: 'agents/askify',
              name: 'askify',
              kind: 'fernflow',
              source_mode: 'local',
              active_tasks: 2,
              archived_tasks: 10,
              has_roadmaps: true,
              roadmap_count: 1,
            },
            {
              id: 'src-gitlab',
              name: 'GitLab Ops',
              kind: 'gitlab',
              source_mode: 'external',
              active_tasks: 4,
              archived_tasks: 20,
              has_roadmaps: false,
              roadmap_count: 0,
            },
          ],
        }),
      }
    }
    if (url.includes('/tasks')) {
      return {
        ok: true,
        status: 200,
        json: async () => ({
          tasks: [
            { id: 't1', dir_name: 't1', title: 'Task In Progress', status: 'in_progress', priority: 'P1' },
            { id: 't2', dir_name: 't2', title: 'Task Archived', status: 'completed', archived: true },
          ],
        }),
      }
    }
    return {
      ok: true,
      status: 200,
      json: async () => ({
        roadmaps: [
          {
            id: 'v0-workbench',
            title: 'Askify Roadmap',
            milestones: [
              { id: 'v0-6', title: 'v0.6', status: 'completed', target_version: 'v0.6.0', progress: [5, 5] },
            ],
          },
        ],
      }),
    }
  }

  const snap = await fetchAskifySnapshot({
    conn: { serverUrl: 'http://askify.example.com', token: 'tok', profileName: 'home', profiles: [] },
    sourceFilter: 'local',
    allowlistRaw: '',
    requestedWorkspaceId: '',
    statusFilter: 'active',
    defaultAgent: 'claude',
    fetchImpl: mockFetch,
  })

  assert.equal(snap.connected, true)
  assert.equal(snap.pendingAskCount, 2)
  assert.equal(snap.workspaces.length, 1)
  assert.equal(snap.selectedWorkspaceId, 'agents/askify')
  assert.equal(snap.tasks.length, 1)
  assert.equal(snap.tasks[0].title, 'Task In Progress')
  assert.equal(snap.roadmaps.length, 1)
  assert.equal(snap.roadmaps[0].milestones[0].done, 5)
  assert.equal(snap.roadmaps[0].milestones[0].total, 5)
  assert.ok(requestedUrls.some((u) => u.includes('agents%2Faskify/tasks')))
})

test('filterTasksByStatus and buildDispatchPrompt produce accurate context', () => {
  const tasks = [
    { id: 'a', dir_name: 'a', title: 'Plan A', status: 'planning' },
    { id: 'b', dir_name: 'b', title: 'Done B', status: 'completed', archived: true },
  ]
  assert.deepEqual(filterTasksByStatus(tasks, 'active').map((t) => t.id), ['a'])
  const prompt = buildDispatchPrompt(undefined, {
    id: 'a',
    dir_name: 'a',
    title: 'Plan A',
    status: 'planning',
    external_ref: 'org/repo#99',
  })
  assert.ok(prompt.includes('Plan A'))
  assert.ok(prompt.includes('org/repo#99'))
})
