export type OnboardingClientTab = 'claude_code' | 'cursor' | 'claude_desktop' | 'http' | 'stdio'

export interface MCPConfigSnippetOptions {
  serverUrl: string
  authRequired: boolean
  cliCommand?: string
}

export function normalizeOnboardingServerUrl(raw: string): string {
  const trimmed = raw.trim().replace(/\/+$/, '')
  return trimmed || 'http://127.0.0.1:8787'
}

/**
 * 为指定 AI 助手客户端或传输协议生成可直接粘贴使用的 MCP 配置 JSON 片段。
 */
export function buildMCPConfigSnippet(
  tab: OnboardingClientTab,
  opts: MCPConfigSnippetOptions,
): string {
  const serverUrl = normalizeOnboardingServerUrl(opts.serverUrl)
  const mcpUrl = `${serverUrl}/mcp`
  const cliCmd = opts.cliCommand?.trim() || 'askify'

  if (tab === 'claude_desktop' || tab === 'stdio') {
    const entry: Record<string, unknown> = {
      command: cliCmd,
      args: ['mcp', '--server', serverUrl],
    }
    if (opts.authRequired) {
      entry.env = {
        ASKIFY_TOKEN: '<YOUR_ASKIFY_TOKEN>',
      }
    }
    return JSON.stringify({ mcpServers: { askify: entry } }, null, 2)
  }

  const httpEntry: Record<string, unknown> = {
    type: 'http',
    url: mcpUrl,
  }
  if (opts.authRequired) {
    httpEntry.headers = {
      Authorization: 'Bearer <YOUR_ASKIFY_TOKEN>',
    }
  }
  return JSON.stringify({ mcpServers: { askify: httpEntry } }, null, 2)
}

export function buildClaudeCodeCLIAddCommand(opts: MCPConfigSnippetOptions): string {
  const serverUrl = normalizeOnboardingServerUrl(opts.serverUrl)
  const mcpUrl = `${serverUrl}/mcp`
  if (opts.authRequired) {
    return `claude mcp add --transport http askify "${mcpUrl}" --header "Authorization: Bearer <YOUR_ASKIFY_TOKEN>"`
  }
  return `claude mcp add --transport http askify "${mcpUrl}"`
}
