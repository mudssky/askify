export interface AskifyProfileOption {
  name: string
  label: string
  server: string
  active: boolean
}

export interface AskifyWorkspaceSummary {
  id: string
  name: string
  kind: string
  source_mode: string
  active_tasks: number
  archived_tasks: number
  has_roadmaps: boolean
  roadmap_count: number
}

export interface AskifyTaskItem {
  id: string
  dir_name: string
  title: string
  status: string
  priority?: string
  milestone?: string
  external_ref?: string | null
  url?: string | null
  archived?: boolean
}

export interface AskifyMilestoneSummary {
  id: string
  title: string
  status: string
  target_version?: string
  done: number
  total: number
}

export interface AskifyRoadmapSummary {
  id: string
  title: string
  milestones: AskifyMilestoneSummary[]
}

export interface OrcaProjectOption {
  id: string
  name: string
  hostId?: string | null
}

export interface OrcaFocusedWorkspace {
  workspaceId: string
  displayName: string
  branch?: string
  projectId?: string | null
}

export interface AskifySnapshot {
  connected: boolean
  error?: string
  serverUrl: string
  profileName: string
  profiles: AskifyProfileOption[]
  sourceFilter: string
  statusFilter: string
  selectedWorkspaceId: string
  pendingAskCount: number
  workspaces: AskifyWorkspaceSummary[]
  tasks: AskifyTaskItem[]
  roadmaps: AskifyRoadmapSummary[]
  defaultAgent: string
  focusedWorkspace?: OrcaFocusedWorkspace | null
  orcaProjects?: OrcaProjectOption[]
  updatedAt: string
}

export interface AskifySnapshotRequest {
  profile?: string
  sourceFilter?: string
  workspaceId?: string
  statusFilter?: string
}

export interface AskifyDispatchRequest {
  workspaceId: string
  taskId: string
  agent?: string
  mode?: 'new_worktree' | 'current_workspace'
  projectId?: string
  worktreeName?: string
}

export interface AskifyDispatchResult {
  ok: boolean
  mode?: 'new_worktree' | 'current_workspace'
  targetWorkspace?: string
  terminalId?: string
  error?: string
}

declare module 'orca' {
  interface PluginRequests {
    'askify.snapshot': { input?: AskifySnapshotRequest; output: AskifySnapshot }
    'askify.dispatch': { input: AskifyDispatchRequest; output: AskifyDispatchResult }
  }
  interface PluginPanelEvents {
    'askify.updated': AskifySnapshot
  }
}
