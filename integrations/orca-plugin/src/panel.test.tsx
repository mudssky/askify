import { assert, mockHost, mount, test } from 'orca/testing'
import * as panel from './panel'
import type { AskifySnapshot } from './protocol'

test('renders Askify tasks, roadmap, and dispatches selected task', async () => {
  const dispatched: Array<{ workspaceId: string; taskId: string }> = []
  const sampleSnapshot: AskifySnapshot = {
    connected: true,
    serverUrl: 'http://127.0.0.1:4173',
    profileName: 'home',
    profiles: [
      { name: 'home', label: 'Home', server: 'http://127.0.0.1:4173', active: true },
    ],
    sourceFilter: 'all',
    statusFilter: 'active',
    selectedWorkspaceId: 'agents/askify',
    pendingAskCount: 3,
    workspaces: [
      {
        id: 'agents/askify',
        name: 'askify',
        kind: 'fernflow',
        source_mode: 'local',
        active_tasks: 1,
        archived_tasks: 20,
        has_roadmaps: true,
        roadmap_count: 1,
      },
    ],
    tasks: [
      {
        id: 't1',
        dir_name: '12-21-orca-sidebar-panel-plugin',
        title: 'Build Orca Sidebar Plugin',
        status: 'in_progress',
        priority: 'P1',
      },
    ],
    roadmaps: [
      {
        id: 'v0-workbench',
        title: 'v0 Roadmap',
        milestones: [
          {
            id: 'v0-8',
            title: 'Ecosystem',
            status: 'in_progress',
            target_version: 'v0.8.0',
            done: 1,
            total: 4,
          },
        ],
      },
    ],
    defaultAgent: 'claude',
    updatedAt: '2026-12-22T14:00:00Z',
  }

  const host = mockHost({
    requests: {
      'askify.snapshot': () => sampleSnapshot,
      'askify.dispatch': (req) => {
        dispatched.push({ workspaceId: req.workspaceId, taskId: req.taskId })
        return { ok: true, targetWorkspace: 'askify-main', terminalId: 'term-1' }
      },
    },
  })

  const view = await mount(panel, { host })
  assert.equal(view.find({ role: 'status' })?.text, '3 pending')

  await view.press({ text: 'Dispatch' })
  assert.deepEqual(dispatched, [
    { workspaceId: 'agents/askify', taskId: '12-21-orca-sidebar-panel-plugin' },
  ])
  assert.deepEqual(view.errors, [])
  assert.deepEqual(view.refusals, [])
  await view.unmount()
})
