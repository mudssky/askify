import { afterEach, describe, expect, it, vi } from 'vitest'
import { installDesktopCLI, testDesktopMCPConnection } from './api'
import {
  buildClaudeCodeCLIAddCommand,
  buildCodexCLIAddCommand,
  buildMCPConfigSnippet,
  normalizeOnboardingServerUrl,
} from './onboarding'

describe('onboarding MCP config helpers', () => {
  it('normalizes trailing slashes and falls back to local default', () => {
    expect(normalizeOnboardingServerUrl('http://127.0.0.1:8787///')).toBe('http://127.0.0.1:8787')
    expect(normalizeOnboardingServerUrl('   ')).toBe('http://127.0.0.1:8787')
  })

  it('builds Streamable HTTP snippets for Cursor and Claude Code with optional auth header', () => {
    const noAuth = JSON.parse(
      buildMCPConfigSnippet('cursor', {
        serverUrl: 'http://127.0.0.1:8787',
        authRequired: false,
      }),
    )
    expect(noAuth.mcpServers.askify).toEqual({
      type: 'http',
      url: 'http://127.0.0.1:8787/mcp',
    })

    const withAuth = JSON.parse(
      buildMCPConfigSnippet('claude_code', {
        serverUrl: 'https://askify.example.com/',
        authRequired: true,
      }),
    )
    expect(withAuth.mcpServers.askify).toEqual({
      type: 'http',
      url: 'https://askify.example.com/mcp',
      headers: {
        Authorization: 'Bearer <YOUR_ASKIFY_TOKEN>',
      },
    })
  })

  it('builds stdio snippets for Claude Desktop and stdio bridge', () => {
    const desktopCfg = JSON.parse(
      buildMCPConfigSnippet('claude_desktop', {
        serverUrl: 'https://askify.example.com',
        authRequired: true,
        cliCommand: '/home/u/.local/bin/askify',
      }),
    )
    expect(desktopCfg.mcpServers.askify).toEqual({
      command: '/home/u/.local/bin/askify',
      args: ['mcp', '--server', 'https://askify.example.com'],
      env: { ASKIFY_TOKEN: '<YOUR_ASKIFY_TOKEN>' },
    })
  })

  it('builds claude mcp add command cleanly', () => {
    expect(
      buildClaudeCodeCLIAddCommand({
        serverUrl: 'http://127.0.0.1:8787',
        authRequired: false,
      }),
    ).toBe('claude mcp add --transport http askify "http://127.0.0.1:8787/mcp"')
  })

  it('builds Codex TOML snippets and codex mcp add command cleanly', () => {
    expect(
      buildMCPConfigSnippet('codex', {
        serverUrl: 'http://127.0.0.1:8787',
        authRequired: false,
      }),
    ).toBe('[mcp_servers.askify]\nurl = "http://127.0.0.1:8787/mcp"')

    expect(
      buildMCPConfigSnippet('codex', {
        serverUrl: 'http://askify.example.com/',
        authRequired: true,
      }),
    ).toBe(
      '[mcp_servers.askify]\nurl = "http://askify.example.com/mcp"\nhttp_headers = { Authorization = "Bearer <YOUR_ASKIFY_TOKEN>" }',
    )

    expect(
      buildCodexCLIAddCommand({
        serverUrl: 'http://askify.example.com',
        authRequired: true,
      }),
    ).toBe(
      'codex mcp add askify --url "http://askify.example.com/mcp" --bearer-token-env-var ASKIFY_TOKEN',
    )
  })
})

describe('desktop onboarding POST helpers', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends application/json Content-Type required by desktop gateway CSRF guard', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      json: async () => ({ ok: true, tool_count: 17, latency_ms: 12 }),
    })
    vi.stubGlobal('fetch', fetchMock)

    await testDesktopMCPConnection()
    await installDesktopCLI()

    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      '/_desktop/api/onboarding/mcp-test',
      expect.objectContaining({
        method: 'POST',
        body: '{}',
        headers: expect.objectContaining({
          Accept: 'application/json',
          'Content-Type': 'application/json',
        }),
      }),
    )
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      '/_desktop/api/onboarding/install-cli',
      expect.objectContaining({
        method: 'POST',
        body: '{}',
        headers: expect.objectContaining({
          Accept: 'application/json',
          'Content-Type': 'application/json',
        }),
      }),
    )
  })
})
