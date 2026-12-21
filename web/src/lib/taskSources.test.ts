import { describe, expect, it } from 'vitest'
import { getAppLocale, setAppLocale } from '../i18n'
import {
  applyDefaultMappingToDraft,
  buildTaskSourceUpsertPayload,
  createDefaultTaskSourceDraft,
  formatPollIntervalLabel,
  parseCommaTokens,
  summaryToTaskSourceDraft,
  validateTaskSourceDraft,
} from './taskSources'
import type { TaskSourceSummary } from './types'

describe('task source form helpers', () => {
  it('parses comma/newline separated tokens with case-insensitive deduplication', () => {
    expect(parseCommaTokens('bug, feat，Bug\nops;  API ')).toEqual(['bug', 'feat', 'ops', 'API'])
    expect(parseCommaTokens('   , , ')).toEqual([])
  })

  it('validates URL, name, and token presence cleanly', () => {
    const prevLocale = getAppLocale()
    try {
      setAppLocale('zh-CN', { persist: false })
      const empty = createDefaultTaskSourceDraft()
      expect(validateTaskSourceDraft(empty)).toContain('名称')

      const badUrl = {
        ...empty,
        name: 'Example GitLab',
        baseUrl: 'ftp://gitlab.example.com',
        token: 'tok',
      }
      expect(validateTaskSourceDraft(badUrl)).toContain('http://')

      const noToken = { ...empty, name: 'Example GitLab', baseUrl: 'https://gitlab.example.com' }
      expect(validateTaskSourceDraft(noToken)).toContain('Token')

      // Editing an existing source with saved token allows empty token input
      const existing = { ...noToken, hasExistingToken: true }
      expect(validateTaskSourceDraft(existing)).toBeNull()

      // scopeAll requires at least one project or group
      expect(validateTaskSourceDraft({ ...existing, scopeAll: true })).toContain('项目或群组')
      expect(
        validateTaskSourceDraft({ ...existing, scopeAll: true, projectIdsText: 'team/a, team/b' }),
      ).toBeNull()
      expect(
        buildTaskSourceUpsertPayload({
          ...existing,
          scopeAll: true,
          projectIdsText: 'team/a, team/b',
        }).scopes,
      ).toEqual(['all'])

      setAppLocale('en', { persist: false })
      expect(validateTaskSourceDraft(empty)).toContain('name')
    } finally {
      setAppLocale(prevLocale, { persist: false })
    }
  })

  it('normalizes draft into API payload and round-trips summary cleanly', () => {
    const summary: TaskSourceSummary = {
      id: 'gitlab-1234',
      name: 'Example GitLab',
      kind: 'gitlab',
      enabled: true,
      base_url: 'https://gitlab.example.com',
      has_token: true,
      scopes: ['assigned_to_me'],
      project_ids: ['team/app'],
      group_ids: [],
      filter_labels: ['bug'],
      include_closed_days: 14,
      include_system_notes: true,
      poll_interval_seconds: 120,
      mapping: {
        status_labels: { in_progress: ['coding', 'wip'] },
        priority_labels: { p0: ['fire'] },
      },
      workspace_id: 'src-gitlab-1234',
      synced_tasks: 5,
      syncing: false,
    }

    const draft = summaryToTaskSourceDraft(summary)
    expect(draft.hasExistingToken).toBe(true)
    expect(draft.token).toBe('')
    expect(draft.scopeAssignedToMe).toBe(true)
    expect(draft.scopeCreatedByMe).toBe(false)
    expect(draft.statusInProgressText).toBe('coding, wip')

    const withDefaults = applyDefaultMappingToDraft(draft, {
      status_labels: { todo: ['backlog'], in_progress: ['doing'] },
      priority_labels: { p0: ['urgent'] },
    })
    expect(withDefaults.statusTodoText).toBe('backlog')
    expect(withDefaults.priorityP0Text).toBe('urgent')

    const payload = buildTaskSourceUpsertPayload({
      ...draft,
      baseUrl: 'https://gitlab.example.com///',
      includeClosedDays: 999,
      pollIntervalSeconds: 5,
    })
    expect(payload.base_url).toBe('https://gitlab.example.com')
    expect(payload.token).toBeUndefined()
    expect(payload.scopes).toEqual(['assigned_to_me'])
    expect(payload.include_closed_days).toBe(365)
    expect(payload.poll_interval_seconds).toBe(60)
    expect(payload.mapping?.status_labels?.in_progress).toEqual(['coding', 'wip'])

    // 0 explicitly preserves manual-only sync mode
    const manualPayload = buildTaskSourceUpsertPayload({ ...draft, pollIntervalSeconds: 0 })
    expect(manualPayload.poll_interval_seconds).toBe(0)
    const prevLocale = getAppLocale()
    try {
      setAppLocale('zh-CN', { persist: false })
      expect(formatPollIntervalLabel(0)).toBe('仅手动同步')
      expect(formatPollIntervalLabel(7200)).toBe('每 2 小时')

      setAppLocale('en', { persist: false })
      expect(formatPollIntervalLabel(0)).toBe('Manual sync only')
      expect(formatPollIntervalLabel(7200)).toBe('Every 2 hours')
    } finally {
      setAppLocale(prevLocale, { persist: false })
    }
  })

  it('supports Gitea and GitHub defaults and validation messages cleanly', () => {
    const base = createDefaultTaskSourceDraft()

    const giteaMissingUrl = { ...base, kind: 'gitea' as const, name: 'My Gitea', token: 'tok' }
    expect(validateTaskSourceDraft(giteaMissingUrl)).toContain('gitea.example.com')

    const giteaValid = { ...giteaMissingUrl, baseUrl: 'https://gitea.example.com/' }
    expect(validateTaskSourceDraft(giteaValid)).toBeNull()
    expect(buildTaskSourceUpsertPayload(giteaValid)).toMatchObject({
      kind: 'gitea',
      base_url: 'https://gitea.example.com',
    })

    // GitHub defaults empty baseUrl to https://github.com
    const githubDefault = { ...base, kind: 'github' as const, name: 'My GitHub', token: 'ghp_test' }
    expect(validateTaskSourceDraft(githubDefault)).toBeNull()
    expect(buildTaskSourceUpsertPayload(githubDefault)).toMatchObject({
      kind: 'github',
      base_url: 'https://github.com',
    })
  })
})
