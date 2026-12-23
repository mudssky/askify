import {
  Check,
  CheckCircle2,
  Copy,
  Download,
  FolderArchive,
  PlugZap,
  RefreshCw,
  Terminal,
  Wand2,
  XCircle,
} from 'lucide-react'
import { type ReactNode, useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  fetchDesktopOnboardingStatus,
  installDesktopCLI,
  testDesktopMCPConnection,
  testWebMCPConnection,
  writeDesktopMCPConfig,
} from '../lib/api'
import { copyToClipboard, emitToast } from '../lib/clipboard'
import {
  buildClaudeCodeCLIAddCommand,
  buildCodexCLIAddCommand,
  buildMCPConfigSnippet,
  normalizeOnboardingServerUrl,
  type OnboardingClientTab,
} from '../lib/onboarding'
import type {
  DesktopCLIInstallResult,
  DesktopMCPTestResult,
  DesktopOnboardingStatus,
  DesktopStatus,
  HealthStatus,
  MCPToolGroupsConfig,
} from '../lib/types'

export interface OnboardingSectionProps {
  health: HealthStatus | null
  desktopStatus?: DesktopStatus | null
  autoSnapshotLocalFiles: boolean
  mcpToolGroups: MCPToolGroupsConfig
  savingMode?: boolean
  canEditInstanceSettings?: boolean
  instanceScopeBadge?: ReactNode
  onToggleAutoSnapshot: (next: boolean) => Promise<void>
  onUpdateMCPToolGroups: (next: MCPToolGroupsConfig) => Promise<void>
}

type WritableMCPClient = 'claude_code' | 'codex' | 'cursor' | 'claude_desktop'

const CLIENT_TABS: readonly {
  id: OnboardingClientTab
  writableClient?: WritableMCPClient
  transport?: 'http' | 'stdio'
}[] = [
  { id: 'claude_code', writableClient: 'claude_code', transport: 'http' },
  { id: 'codex', writableClient: 'codex', transport: 'http' },
  { id: 'cursor', writableClient: 'cursor', transport: 'http' },
  { id: 'claude_desktop', writableClient: 'claude_desktop', transport: 'stdio' },
  { id: 'http' },
  { id: 'stdio' },
]

export function OnboardingSection({
  health,
  desktopStatus,
  autoSnapshotLocalFiles,
  mcpToolGroups,
  savingMode = false,
  canEditInstanceSettings = true,
  instanceScopeBadge,
  onToggleAutoSnapshot,
  onUpdateMCPToolGroups,
}: OnboardingSectionProps) {
  const { t } = useTranslation()
  const isDesktop = Boolean(desktopStatus)

  const [activeTab, setActiveTab] = useState<OnboardingClientTab>('claude_code')
  const [onboardingStatus, setOnboardingStatus] = useState<DesktopOnboardingStatus | null>(null)
  const [loadingStatus, setLoadingStatus] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<DesktopMCPTestResult | null>(null)
  const [writingClient, setWritingClient] = useState<string | null>(null)
  const [installingCLI, setInstallingCLI] = useState(false)
  const [installResult, setInstallResult] = useState<DesktopCLIInstallResult | null>(null)
  const [copiedKey, setCopiedKey] = useState<string | null>(null)

  const refreshDesktopOnboarding = useCallback(async () => {
    if (!isDesktop) {
      return
    }
    setLoadingStatus(true)
    try {
      const st = await fetchDesktopOnboardingStatus()
      setOnboardingStatus(st)
    } finally {
      setLoadingStatus(false)
    }
  }, [isDesktop])

  const refreshKey = `${desktopStatus?.mode ?? ''}|${desktopStatus?.target_url ?? ''}`
  useEffect(() => {
    if (!refreshKey) {
      return
    }
    void refreshDesktopOnboarding()
  }, [refreshDesktopOnboarding, refreshKey])

  const effectiveServerUrl = useMemo(() => {
    if (onboardingStatus?.server_url) {
      return normalizeOnboardingServerUrl(onboardingStatus.server_url)
    }
    if (desktopStatus?.target_url) {
      return normalizeOnboardingServerUrl(desktopStatus.target_url)
    }
    if (typeof window !== 'undefined' && window.location?.origin) {
      return normalizeOnboardingServerUrl(window.location.origin)
    }
    return 'http://127.0.0.1:8787'
  }, [onboardingStatus?.server_url, desktopStatus?.target_url])

  const authRequired = Boolean(onboardingStatus?.has_token || health?.auth_required)
  const cliCommand =
    onboardingStatus?.cli?.installed && !onboardingStatus.cli.in_path && onboardingStatus.cli.path
      ? onboardingStatus.cli.path
      : 'askify'

  const snippet = useMemo(
    () =>
      buildMCPConfigSnippet(activeTab, {
        serverUrl: effectiveServerUrl,
        authRequired,
        cliCommand,
      }),
    [activeTab, effectiveServerUrl, authRequired, cliCommand],
  )

  const claudeAddCommand = useMemo(
    () =>
      buildClaudeCodeCLIAddCommand({
        serverUrl: effectiveServerUrl,
        authRequired,
      }),
    [effectiveServerUrl, authRequired],
  )

  const codexAddCommand = useMemo(
    () =>
      buildCodexCLIAddCommand({
        serverUrl: effectiveServerUrl,
        authRequired,
      }),
    [effectiveServerUrl, authRequired],
  )

  const activeTabDef = CLIENT_TABS.find((item) => item.id === activeTab)
  const activeClientStatus = onboardingStatus?.clients.find(
    (c) => c.id === activeTabDef?.writableClient,
  )

  const handleCopy = async (key: string, text: string) => {
    const ok = await copyToClipboard(text)
    if (ok) {
      setCopiedKey(key)
      emitToast(t('settingsView.onboarding.copiedToast'), 'positive')
      window.setTimeout(() => {
        setCopiedKey((curr) => (curr === key ? null : curr))
      }, 1800)
    }
  }

  const handleTestMCP = async () => {
    setTesting(true)
    try {
      const res = isDesktop ? await testDesktopMCPConnection() : await testWebMCPConnection()
      setTestResult(res)
      if (res.ok) {
        emitToast(
          t('settingsView.onboarding.testSuccessToast', {
            count: res.tool_count ?? 0,
            ms: res.latency_ms,
          }),
          'positive',
        )
      } else {
        emitToast(res.error || t('settingsView.onboarding.testFailedToast'), 'negative')
      }
    } catch (err: unknown) {
      const message =
        err instanceof Error ? err.message : t('settingsView.onboarding.testFailedToast')
      setTestResult({
        ok: false,
        server_url: effectiveServerUrl,
        mcp_url: `${effectiveServerUrl}/mcp`,
        latency_ms: 0,
        error: message,
      })
      emitToast(message, 'negative')
    } finally {
      setTesting(false)
    }
  }

  const handleWriteMCP = async (client: WritableMCPClient, transport?: 'http' | 'stdio') => {
    setWritingClient(client)
    try {
      const res = await writeDesktopMCPConfig(client, transport)
      emitToast(
        t('settingsView.onboarding.writeSuccessToast', { path: res.config_path }),
        'positive',
      )
      await refreshDesktopOnboarding()
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.onboarding.writeFailedToast'),
        'negative',
      )
    } finally {
      setWritingClient(null)
    }
  }

  const handleInstallCLI = async () => {
    setInstallingCLI(true)
    try {
      const res = await installDesktopCLI()
      setInstallResult(res)
      if (res.ok) {
        emitToast(
          t('settingsView.onboarding.cliInstallSuccessToast', {
            path: res.installed_path ?? '',
          }),
          'positive',
        )
        await refreshDesktopOnboarding()
      } else {
        emitToast(res.error || t('settingsView.onboarding.cliInstallFailedToast'), 'negative')
      }
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('settingsView.onboarding.cliInstallFailedToast'),
        'negative',
      )
    } finally {
      setInstallingCLI(false)
    }
  }

  const npmInstallCmd = 'npm i -g @mudssky/askify'

  return (
    <section
      id="sec-onboarding"
      className="scroll-mt-4 rounded-xl border p-4"
      style={{
        borderColor: 'var(--askify-border)',
        background: 'var(--askify-surface)',
      }}
    >
      <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
        <div>
          <div className="flex items-center gap-2 text-sm font-semibold">
            <PlugZap className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('settingsView.onboarding.title')}</span>
          </div>
          <p className="mt-1 text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
            {t('settingsView.onboarding.desc')}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {isDesktop && (
            <button
              type="button"
              disabled={loadingStatus}
              onClick={() => void refreshDesktopOnboarding()}
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85 disabled:opacity-50"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              <RefreshCw className={`h-3 w-3 ${loadingStatus ? 'animate-spin' : ''}`} />
              <span>{t('common.refresh')}</span>
            </button>
          )}
          <button
            type="button"
            disabled={testing}
            onClick={() => void handleTestMCP()}
            className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
            style={{
              borderColor: 'var(--askify-accent)',
              background: 'var(--askify-accent-soft)',
              color: 'var(--askify-accent)',
            }}
          >
            <PlugZap className="h-3.5 w-3.5" />
            <span>
              {testing
                ? t('settingsView.onboarding.testingBtn')
                : t('settingsView.onboarding.testMcpBtn')}
            </span>
          </button>
        </div>
      </div>

      {/* MCP 端点地址与探测结果横幅 */}
      <div
        className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
        }}
      >
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="font-medium" style={{ color: 'var(--askify-muted)' }}>
            {t('settingsView.onboarding.endpointLabel')}
          </span>
          <code className="font-mono-tabular truncate text-[0.76rem] font-semibold">
            {effectiveServerUrl}/mcp
          </code>
          <button
            type="button"
            onClick={() => void handleCopy('endpoint', `${effectiveServerUrl}/mcp`)}
            className="inline-flex h-6 items-center gap-1 rounded border px-1.5 text-[0.72rem] transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-muted)',
            }}
          >
            {copiedKey === 'endpoint' ? (
              <Check className="h-3 w-3" />
            ) : (
              <Copy className="h-3 w-3" />
            )}
            <span>{t('common.copy')}</span>
          </button>
        </div>

        {testResult && (
          <div
            className="inline-flex items-center gap-1.5 text-[0.74rem] font-medium"
            style={{
              color: testResult.ok ? 'var(--askify-positive)' : 'var(--askify-negative)',
            }}
          >
            {testResult.ok ? (
              <>
                <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
                <span>
                  {t('settingsView.onboarding.testOkInline', {
                    count: testResult.tool_count ?? 0,
                    ms: testResult.latency_ms,
                  })}
                </span>
              </>
            ) : (
              <>
                <XCircle className="h-3.5 w-3.5 shrink-0" />
                <span>{testResult.error || t('settingsView.onboarding.testFailedToast')}</span>
              </>
            )}
          </div>
        )}
      </div>

      {/* 客户端切换 Tab */}
      <div className="mb-2.5 flex flex-wrap items-center gap-1.5">
        {CLIENT_TABS.map((tab) => {
          const active = activeTab === tab.id
          const clientStatus = onboardingStatus?.clients.find((c) => c.id === tab.writableClient)
          return (
            <button
              key={tab.id}
              type="button"
              onClick={() => setActiveTab(tab.id)}
              className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs transition-colors"
              style={{
                borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                fontWeight: active ? 600 : 400,
              }}
            >
              <span>{t(`settingsView.onboarding.tabs.${tab.id}`)}</span>
              {clientStatus?.configured && (
                <span
                  className="h-1.5 w-1.5 rounded-full"
                  title={t('settingsView.onboarding.configuredBadge')}
                  style={{ background: 'var(--askify-positive)' }}
                />
              )}
            </button>
          )
        })}
      </div>

      {/* 配置预览 + 复制 / 桌面端一键写入 */}
      <div
        className="rounded-lg border p-3"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
        }}
      >
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="min-w-0">
            <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
              {t(`settingsView.onboarding.tabHints.${activeTab}`)}
            </span>
            {activeClientStatus && (
              <div
                className="font-mono-tabular mt-0.5 truncate text-[0.72rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                {activeClientStatus.config_path}
                {activeClientStatus.configured && (
                  <span
                    className="ml-2 font-sans font-medium"
                    style={{ color: 'var(--askify-positive)' }}
                  >
                    · {t('settingsView.onboarding.configuredBadge')}
                  </span>
                )}
              </div>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {isDesktop && activeTabDef?.writableClient && activeClientStatus?.supported && (
              <button
                type="button"
                disabled={writingClient !== null}
                onClick={() => {
                  if (activeTabDef.writableClient) {
                    void handleWriteMCP(activeTabDef.writableClient, activeTabDef.transport)
                  }
                }}
                className="inline-flex h-7 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-50"
                style={{
                  background: 'var(--askify-accent)',
                  color: 'var(--askify-accent-fg)',
                }}
              >
                <Wand2 className="h-3.5 w-3.5" />
                <span>
                  {writingClient === activeTabDef.writableClient
                    ? t('settingsView.onboarding.writingBtn')
                    : activeClientStatus.configured
                      ? t('settingsView.onboarding.updateConfigBtn')
                      : t('settingsView.onboarding.autoWriteBtn')}
                </span>
              </button>
            )}
            <button
              type="button"
              onClick={() => void handleCopy('snippet', snippet)}
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              {copiedKey === 'snippet' ? (
                <Check className="h-3.5 w-3.5" />
              ) : (
                <Copy className="h-3.5 w-3.5" />
              )}
              <span>
                {activeTab === 'codex'
                  ? t('settingsView.onboarding.copyTomlBtn')
                  : t('settingsView.onboarding.copyJsonBtn')}
              </span>
            </button>
          </div>
        </div>

        <pre
          className="font-mono-tabular overflow-x-auto rounded-md border p-2.5 text-[0.74rem] leading-relaxed"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-text)',
          }}
        >
          {snippet}
        </pre>

        {(activeTab === 'claude_code' || activeTab === 'codex') && (
          <div
            className="mt-2.5 flex flex-wrap items-center justify-between gap-2 border-t pt-2.5 text-xs"
            style={{ borderColor: 'var(--askify-border)' }}
          >
            <div className="min-w-0 flex-1">
              <div className="mb-1 text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                {activeTab === 'codex'
                  ? t('settingsView.onboarding.codexCliQuickLabel')
                  : t('settingsView.onboarding.claudeCliQuickLabel')}
              </div>
              <code
                className="font-mono-tabular block overflow-x-auto whitespace-nowrap rounded border px-2 py-1 text-[0.72rem]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                }}
              >
                {activeTab === 'codex' ? codexAddCommand : claudeAddCommand}
              </code>
            </div>
            <button
              type="button"
              onClick={() =>
                void handleCopy(
                  activeTab === 'codex' ? 'codex-cli' : 'claude-cli',
                  activeTab === 'codex' ? codexAddCommand : claudeAddCommand,
                )
              }
              className="inline-flex h-7 shrink-0 items-center gap-1 rounded-md border px-2.5 text-xs transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              {copiedKey === (activeTab === 'codex' ? 'codex-cli' : 'claude-cli') ? (
                <Check className="h-3 w-3" />
              ) : (
                <Copy className="h-3 w-3" />
              )}
              <span>{t('common.copy')}</span>
            </button>
          </div>
        )}
      </div>

      {/* 下方双栏：CLI 安装 + 本地文件路径自动转存策略 */}
      <div className="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2">
        {/* CLI 按需安装 */}
        <div
          className="flex flex-col justify-between gap-2.5 rounded-lg border p-3 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
          }}
        >
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <span className="inline-flex items-center gap-1.5 font-semibold">
                <Terminal className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('settingsView.onboarding.cliTitle')}</span>
              </span>
              {onboardingStatus?.cli && (
                <span
                  className="rounded-full px-2 py-0.5 text-[0.7rem] font-medium"
                  style={{
                    background: onboardingStatus.cli.installed
                      ? 'var(--askify-positive-bg)'
                      : 'var(--askify-surface)',
                    color: onboardingStatus.cli.installed
                      ? 'var(--askify-positive)'
                      : 'var(--askify-muted)',
                  }}
                >
                  {onboardingStatus.cli.installed
                    ? t('settingsView.onboarding.cliInstalledBadge')
                    : t('settingsView.onboarding.cliNotInstalledBadge')}
                </span>
              )}
            </div>
            <p className="text-[0.74rem] leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.onboarding.cliDesc')}
            </p>
            {onboardingStatus?.cli?.installed && onboardingStatus.cli.path && (
              <div
                className="font-mono-tabular truncate text-[0.72rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                {onboardingStatus.cli.path}
                {onboardingStatus.cli.version ? ` (${onboardingStatus.cli.version})` : ''}
              </div>
            )}
            {installResult &&
              !installResult.in_path &&
              installResult.ok &&
              installResult.install_dir && (
                <div className="text-[0.72rem]" style={{ color: 'var(--askify-warning)' }}>
                  {t('settingsView.onboarding.cliAddPathHint', { dir: installResult.install_dir })}
                </div>
              )}
          </div>

          <div className="flex flex-col gap-2">
            {isDesktop && (
              <div>
                <button
                  type="button"
                  disabled={installingCLI}
                  onClick={() => void handleInstallCLI()}
                  className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
                  style={{
                    borderColor: 'var(--askify-accent)',
                    background: 'var(--askify-accent-soft)',
                    color: 'var(--askify-accent)',
                  }}
                >
                  <Download className="h-3.5 w-3.5" />
                  <span>
                    {installingCLI
                      ? t('settingsView.onboarding.cliInstallingBtn')
                      : t('settingsView.onboarding.cliInstallBtn')}
                  </span>
                </button>
              </div>
            )}
            <div
              className="flex min-w-0 items-center justify-between gap-2 rounded-md border px-2.5 py-1.5"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
              }}
            >
              <code className="font-mono-tabular overflow-x-auto whitespace-nowrap text-[0.72rem]">
                {npmInstallCmd}
              </code>
              <button
                type="button"
                onClick={() => void handleCopy('npm-cli', npmInstallCmd)}
                className="inline-flex shrink-0 items-center gap-1 opacity-75 transition-opacity hover:opacity-100"
                title={t('common.copy')}
              >
                {copiedKey === 'npm-cli' ? (
                  <Check className="h-3.5 w-3.5" />
                ) : (
                  <Copy className="h-3.5 w-3.5" />
                )}
              </button>
            </div>
          </div>
        </div>

        {/* 本地文件路径产物自动转存快照策略 */}
        <div
          className="flex flex-col justify-between gap-2.5 rounded-lg border p-3 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
          }}
        >
          <div className="space-y-1.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="inline-flex flex-wrap items-center gap-1.5 font-semibold">
                <FolderArchive className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('settingsView.onboarding.localFilesTitle')}</span>
                {instanceScopeBadge}
              </span>
              <label
                className={`inline-flex items-center gap-1.5 ${
                  canEditInstanceSettings ? 'cursor-pointer' : 'cursor-not-allowed opacity-60'
                }`}
              >
                <input
                  type="checkbox"
                  checked={autoSnapshotLocalFiles}
                  disabled={savingMode || !canEditInstanceSettings}
                  onChange={(e) => void onToggleAutoSnapshot(e.target.checked)}
                  className="h-3.5 w-3.5 accent-[var(--askify-accent)]"
                />
                <span className="text-[0.74rem] font-medium">
                  {t('settingsView.onboarding.autoSnapshotToggle')}
                </span>
              </label>
            </div>
            {!canEditInstanceSettings && (
              <p className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
                {t('settingsView.scope.adminReadOnlyHint')}
              </p>
            )}
            <p className="text-[0.74rem] leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
              {t('settingsView.onboarding.localFilesDesc')}
            </p>
          </div>
          <div
            className="rounded-md border px-2.5 py-1.5 text-[0.72rem]"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-muted)',
            }}
          >
            {autoSnapshotLocalFiles
              ? t('settingsView.onboarding.localFilesModeSnapshot')
              : t('settingsView.onboarding.localFilesModeZeroCopy')}
          </div>
        </div>
      </div>

      {/* MCP 工具分组开关（持久化至 /api/mode，同时支持 ?groups=... 客户端覆盖） */}
      <div
        className="mt-3 rounded-lg border p-3 text-xs"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
        }}
      >
        <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
          <span className="inline-flex flex-wrap items-center gap-1.5 font-semibold">
            <PlugZap className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('settingsView.onboarding.mcpGroupsTitle')}</span>
            {instanceScopeBadge}
          </span>
        </div>
        <p
          className="mb-2.5 text-[0.74rem] leading-relaxed"
          style={{ color: 'var(--askify-muted)' }}
        >
          {t('settingsView.onboarding.mcpGroupsDesc')}
        </p>
        {!canEditInstanceSettings && (
          <p className="mb-2 text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
            {t('settingsView.scope.adminReadOnlyHint')}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-3">
          {(
            [
              ['core', 'settingsView.onboarding.mcpGroupCore'],
              ['artifacts', 'settingsView.onboarding.mcpGroupArtifacts'],
              ['tasks', 'settingsView.onboarding.mcpGroupTasks'],
            ] as const
          ).map(([key, labelKey]) => (
            <label
              key={key}
              className={`inline-flex items-center gap-1.5 ${
                canEditInstanceSettings ? 'cursor-pointer' : 'cursor-not-allowed opacity-60'
              }`}
            >
              <input
                type="checkbox"
                checked={mcpToolGroups[key]}
                disabled={savingMode || !canEditInstanceSettings}
                onChange={(e) =>
                  void onUpdateMCPToolGroups({
                    ...mcpToolGroups,
                    [key]: e.target.checked,
                  })
                }
                className="h-3.5 w-3.5 accent-[var(--askify-accent)]"
              />
              <span className="text-[0.76rem] font-medium" style={{ color: 'var(--askify-text)' }}>
                {t(labelKey)}
              </span>
            </label>
          ))}
        </div>
      </div>
    </section>
  )
}
