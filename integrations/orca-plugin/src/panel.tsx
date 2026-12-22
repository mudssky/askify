import {
  atom,
  Badge,
  Button,
  Card,
  EmptyState,
  Heading,
  host,
  IconButton,
  List,
  ListItem,
  plugin,
  Progress,
  read,
  Row,
  Select,
  Separator,
  set,
  Spinner,
  Stack,
  Text,
  type PanelContext,
} from 'orca'
import type { AskifySnapshot, AskifyTaskItem } from './protocol'

const snapshotAtom = atom<AskifySnapshot | null>(null)
const loadingAtom = atom<boolean>(false)
const dispatchFeedbackAtom = atom<string>('')

const SOURCE_OPTIONS = [
  { value: 'all', label: 'All enabled sources' },
  { value: 'builtin', label: 'Built-in projects' },
  { value: 'local', label: 'Local (FernFlow / Trellis)' },
  { value: 'external', label: 'External Issues' },
  { value: 'gitlab', label: 'GitLab' },
  { value: 'github', label: 'GitHub' },
  { value: 'gitea', label: 'Gitea' },
  { value: 'forgejo', label: 'Forgejo' },
] as const

const STATUS_OPTIONS = [
  { value: 'active', label: 'Active (In Progress + Planning)' },
  { value: 'in_progress', label: 'In Progress' },
  { value: 'planning', label: 'Planning / Open' },
  { value: 'completed', label: 'Completed' },
  { value: 'all', label: 'All statuses' },
] as const

async function loadSnapshot(patch?: {
  profile?: string
  sourceFilter?: string
  workspaceId?: string
  statusFilter?: string
}): Promise<void> {
  set(loadingAtom, true)
  try {
    const next = await plugin.request('askify.snapshot', patch)
    set(snapshotAtom, next)
  } finally {
    set(loadingAtom, false)
  }
}

async function dispatchTask(task: AskifyTaskItem): Promise<void> {
  const snap = read(snapshotAtom)
  if (!snap) {
    return
  }
  set(dispatchFeedbackAtom, `Dispatching "${task.title}"...`)
  const res = await plugin.request('askify.dispatch', {
    workspaceId: snap.selectedWorkspaceId,
    taskId: task.dir_name || task.id,
    agent: snap.defaultAgent,
  })
  if (res.ok) {
    set(
      dispatchFeedbackAtom,
      `Started ${snap.defaultAgent} in ${res.targetWorkspace || 'focused workspace'}`,
    )
  } else {
    set(dispatchFeedbackAtom, `Dispatch failed: ${res.error || 'unknown error'}`)
  }
}

function openAskifyWeb(): void {
  const snap = read(snapshotAtom)
  if (!snap?.serverUrl) {
    return
  }
  const url = snap.selectedWorkspaceId
    ? `${snap.serverUrl}/?tab=workspaces&ws=${encodeURIComponent(snap.selectedWorkspaceId)}`
    : snap.serverUrl
  void host.shell.openExternal({ url })
}

export function setup(ctx: PanelContext): void {
  ctx.subscriptions.push(
    plugin.on('askify.updated', (next) => {
      set(snapshotAtom, next)
    }),
  )
  void loadSnapshot()
}

export default function Panel() {
  const snap = read(snapshotAtom)
  const loading = read(loadingAtom)
  const feedback = read(dispatchFeedbackAtom)

  if (!snap) {
    return (
      <Stack gap="sm" align="center">
        <Spinner label="Connecting to Askify" />
        <Text muted size="xs">
          Loading Askify tasks and roadmaps...
        </Text>
      </Stack>
    )
  }

  const profileOptions = snap.profiles.map((p) => ({
    value: p.name,
    label: p.label !== p.name ? `${p.label} (${p.name})` : p.name,
  }))
  const workspaceOptions = snap.workspaces.map((w) => ({
    value: w.id,
    label: `${w.name} [${w.kind}] (${w.active_tasks})`,
  }))

  return (
    <Stack gap="md">
      <Row justify="between" align="center">
        <Row gap="xs" align="center">
          <Heading level={2}>Askify</Heading>
          <Badge tone={snap.pendingAskCount > 0 ? 'warning' : 'neutral'}>
            {snap.pendingAskCount > 0 ? `${snap.pendingAskCount} pending` : 'Inbox clear'}
          </Badge>
        </Row>
        <Row gap="xs" align="center">
          <IconButton
            icon="refresh"
            label="Refresh Askify"
            variant="ghost"
            size="sm"
            disabled={loading}
            onPress={() => void loadSnapshot()}
          />
          <Button variant="ghost" size="sm" onPress={openAskifyWeb}>
            Open
          </Button>
        </Row>
      </Row>

      {!snap.connected && (
        <Card title="Connection Error" description={snap.serverUrl}>
          <Stack gap="xs">
            <Text tone="danger" size="xs">
              {snap.error || 'Unable to reach Askify server'}
            </Text>
            <Button size="sm" onPress={() => void loadSnapshot()}>
              Retry
            </Button>
          </Stack>
        </Card>
      )}

      {profileOptions.length > 1 && (
        <Select
          label="Instance Profile"
          value={snap.profileName || profileOptions[0].value}
          options={profileOptions}
          onChange={(profile) => void loadSnapshot({ profile, workspaceId: '' })}
        />
      )}

      <Stack gap="xs">
        <Select
          label="Task Source"
          value={snap.sourceFilter || 'all'}
          options={SOURCE_OPTIONS}
          onChange={(sourceFilter) => void loadSnapshot({ sourceFilter, workspaceId: '' })}
        />

        {workspaceOptions.length > 0 && (
          <Select
            label="Workspace"
            value={snap.selectedWorkspaceId}
            options={workspaceOptions}
            onChange={(workspaceId) => void loadSnapshot({ workspaceId })}
          />
        )}

        <Select
          label="Status"
          value={snap.statusFilter || 'active'}
          options={STATUS_OPTIONS}
          onChange={(statusFilter) => void loadSnapshot({ statusFilter })}
        />
      </Stack>

      {feedback !== '' && (
        <Text size="xs" tone="accent">
          {feedback}
        </Text>
      )}

      {snap.roadmaps.length > 0 && (
        <Card title={`Roadmap: ${snap.roadmaps[0].title}`}>
          <Stack gap="xs">
            {snap.roadmaps[0].milestones.slice(0, 4).map((m) => {
              const pct = m.total > 0 ? Math.round((m.done / m.total) * 100) : 0
              return (
                <Stack key={m.id} gap="xs">
                  <Row justify="between" align="center">
                    <Text size="xs" weight="medium" truncate>
                      {m.target_version ? `${m.target_version} · ${m.title}` : m.title}
                    </Text>
                    <Badge tone={m.status === 'completed' ? 'success' : 'accent'}>
                      {m.total > 0 ? `${m.done}/${m.total}` : m.status}
                    </Badge>
                  </Row>
                  {m.total > 0 && <Progress label={m.title} labelHidden value={pct} />}
                </Stack>
              )
            })}
          </Stack>
        </Card>
      )}

      <Separator />

      {snap.workspaces.length === 0 ? (
        <EmptyState
          title="No matching task sources"
          description="Switch Task Source above or adjust Allowed Workspace IDs in Orca Plugin Settings."
          icon="filter"
        />
      ) : snap.tasks.length === 0 ? (
        <EmptyState
          title="No tasks in this view"
          description="Try switching Status filter to All statuses."
          icon="check"
        />
      ) : (
        <List label="Askify Tasks">
          {snap.tasks.slice(0, 20).map((task) => {
            const metaParts = [task.status, task.priority, task.milestone, task.external_ref].filter(
              Boolean,
            )
            return (
              <ListItem
                key={task.dir_name || task.id}
                title={task.title}
                description={metaParts.join(' · ')}
              >
                <Button
                  size="sm"
                  variant="ghost"
                  onPress={() => void dispatchTask(task)}
                >
                  Dispatch
                </Button>
              </ListItem>
            )
          })}
        </List>
      )}
    </Stack>
  )
}
