import { defineCheck } from 'orca/testing'

export default defineCheck({
  populated: {
    storage: {
      'askify.mockSnapshot': {
        connected: true,
        serverUrl: 'http://127.0.0.1:4173',
        profileName: 'home',
        profiles: [
          { name: 'home', label: 'Home', server: 'http://127.0.0.1:4173', active: true },
          { name: 'work', label: 'Work', server: 'https://askify.example.com', active: false },
        ],
        sourceFilter: 'all',
        statusFilter: 'active',
        selectedWorkspaceId: 'agents/askify',
        pendingAskCount: 2,
        workspaces: [
          {
            id: 'agents/askify',
            name: 'askify',
            kind: 'fernflow',
            source_mode: 'local',
            active_tasks: 2,
            archived_tasks: 35,
            has_roadmaps: true,
            roadmap_count: 1,
          },
          {
            id: 'src-gitlab',
            name: 'Backend Issues',
            kind: 'gitlab',
            source_mode: 'external',
            active_tasks: 5,
            archived_tasks: 10,
            has_roadmaps: false,
            roadmap_count: 0,
          },
        ],
        tasks: [
          {
            id: '12-21-orca-sidebar-panel-plugin',
            dir_name: '12-21-orca-sidebar-panel-plugin',
            title: 'Orca Sidebar Panel Plugin for Askify',
            status: 'in_progress',
            priority: 'P1',
            milestone: 'v0-8-ecosystem-and-showcase',
          },
        ],
        roadmaps: [
          {
            id: 'v0-workbench',
            title: 'Askify v0.x Roadmap',
            milestones: [
              {
                id: 'v0-6-generative-ui',
                title: 'Generative UI & Profiles',
                status: 'completed',
                target_version: 'v0.6.0',
                done: 5,
                total: 5,
              },
              {
                id: 'v0-8-ecosystem-and-showcase',
                title: 'Ecosystem Plugins',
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
      },
    },
  },
  empty: {
    storage: {
      'askify.mockSnapshot': {
        connected: true,
        serverUrl: 'http://127.0.0.1:4173',
        profileName: '',
        profiles: [],
        sourceFilter: 'gitlab',
        statusFilter: 'active',
        selectedWorkspaceId: '',
        pendingAskCount: 0,
        workspaces: [],
        tasks: [],
        roadmaps: [],
        defaultAgent: 'claude',
        updatedAt: '2026-12-22T14:00:00Z',
      },
    },
  },
})
