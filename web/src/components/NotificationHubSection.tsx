import {
  CheckCircle2,
  Copy,
  KeyRound,
  Maximize2,
  Minimize2,
  Pencil,
  Plus,
  RefreshCw,
  RotateCw,
  Send,
  Trash2,
  Webhook,
  X,
  XCircle,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import {
  createInboundToken,
  createOutboundChannel,
  deleteInboundToken,
  deleteOutboundChannel,
  fetchNotificationConfig,
  rotateInboundToken,
  testOutboundChannel,
  updateDeliveryPolicy,
  updateInboundToken,
  updateOutboundChannel,
} from '../lib/api'
import { copyToClipboard, emitToast } from '../lib/clipboard'
import { formatNoticeAbsoluteTime, formatNoticeRelativeTime } from '../lib/notices'
import type {
  DeliveryPolicy,
  InboundWebhookFormat,
  InboundWebhookTokenView,
  NoticeLevel,
  NotificationConfigResponse,
  OutboundChannelType,
  OutboundChannelView,
  OutboundDeliveryResult,
} from '../lib/types'

interface NotificationHubSectionProps {
  scopeBadge?: React.ReactNode
}

interface OutboundDraft {
  id?: string
  name: string
  type: OutboundChannelType
  enabled: boolean
  url: string
  secret: string
  hasSecret: boolean
  headersText: string
  events: string[]
  levels: NoticeLevel[]
  projectsText: string
}

interface InboundDraft {
  id?: string
  name: string
  enabled: boolean
  defaultSource: string
  defaultProject: string
  defaultFormat: InboundWebhookFormat
}

const ALL_NOTICE_LEVELS: readonly NoticeLevel[] = ['info', 'success', 'warn', 'error']
const INBOUND_FORMATS: readonly InboundWebhookFormat[] = [
  'auto',
  'json',
  'ntfy',
  'github',
  'gitea',
  'gatus',
  'alertmanager',
]

function parseHeadersLines(raw: string): Record<string, string> | undefined {
  const out: Record<string, string> = {}
  for (const line of raw.split('\n')) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const idx = trimmed.indexOf(':')
    if (idx <= 0) continue
    const k = trimmed.slice(0, idx).trim()
    const v = trimmed.slice(idx + 1).trim()
    if (k) out[k] = v
  }
  return Object.keys(out).length > 0 ? out : undefined
}

function formatHeadersLines(headers?: Record<string, string>): string {
  if (!headers) return ''
  return Object.entries(headers)
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n')
}

function parseCommaList(raw: string): string[] {
  return raw
    .split(/[,，\n]/)
    .map((s) => s.trim())
    .filter(Boolean)
}

export function NotificationHubSection({ scopeBadge }: NotificationHubSectionProps) {
  const { t, i18n } = useTranslation()
  const [config, setConfig] = useState<NotificationConfigResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [savingPolicy, setSavingPolicy] = useState(false)

  // Outbound modal
  const [outboundDraft, setOutboundDraft] = useState<OutboundDraft | null>(null)
  const [outboundFullscreen, setOutboundFullscreen] = useState(false)
  const [outboundSaving, setOutboundSaving] = useState(false)
  const [outboundTesting, setOutboundTesting] = useState(false)
  const [outboundTestResult, setOutboundTestResult] = useState<OutboundDeliveryResult | null>(null)
  const [outboundError, setOutboundError] = useState<string | null>(null)

  // Inbound modal + one-time secret reveal
  const [inboundDraft, setInboundDraft] = useState<InboundDraft | null>(null)
  const [inboundFullscreen, setInboundFullscreen] = useState(false)
  const [inboundSaving, setInboundSaving] = useState(false)
  const [inboundError, setInboundError] = useState<string | null>(null)
  const [revealedSecret, setRevealedSecret] = useState<{
    tokenName: string
    secret: string
  } | null>(null)

  const loadConfig = useCallback(async () => {
    setLoading(true)
    try {
      const data = await fetchNotificationConfig()
      setConfig(data)
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.loadFailed'), 'negative')
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    void loadConfig()
  }, [loadConfig])

  // Escape 处理：优先退出全屏，再关闭模态框（保存/测试中阻止误关）
  useEffect(() => {
    if (!outboundDraft && !inboundDraft) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      if (outboundDraft) {
        if (outboundSaving || outboundTesting) return
        e.preventDefault()
        if (outboundFullscreen) {
          setOutboundFullscreen(false)
        } else {
          setOutboundDraft(null)
        }
      } else if (inboundDraft) {
        if (inboundSaving) return
        e.preventDefault()
        if (inboundFullscreen) {
          setInboundFullscreen(false)
        } else {
          setInboundDraft(null)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [
    outboundDraft,
    outboundFullscreen,
    outboundSaving,
    outboundTesting,
    inboundDraft,
    inboundFullscreen,
    inboundSaving,
  ])

  const publicBaseURL = useMemo(() => {
    const raw = config?.routing.public_url?.trim()
    if (raw) return raw.replace(/\/+$/, '')
    return window.location.origin.replace(/\/+$/, '')
  }, [config?.routing.public_url])

  const handleChangePolicy = async (nextPolicy: DeliveryPolicy) => {
    if (savingPolicy || config?.delivery_policy === nextPolicy) return
    setSavingPolicy(true)
    try {
      const updated = await updateDeliveryPolicy(nextPolicy)
      setConfig(updated)
      emitToast(t('notificationHub.policySavedToast'), 'positive')
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    } finally {
      setSavingPolicy(false)
    }
  }

  const openCreateOutbound = () => {
    setOutboundTestResult(null)
    setOutboundError(null)
    setOutboundFullscreen(false)
    setOutboundDraft({
      name: '',
      type: 'dingtalk',
      enabled: true,
      url: '',
      secret: '',
      hasSecret: false,
      headersText: '',
      events: ['item.created', 'notice.created'],
      levels: [],
      projectsText: '',
    })
  }

  const openEditOutbound = (ch: OutboundChannelView) => {
    setOutboundTestResult(null)
    setOutboundError(null)
    setOutboundFullscreen(false)
    setOutboundDraft({
      id: ch.id,
      name: ch.name,
      type: ch.type,
      enabled: ch.enabled,
      url: ch.url,
      secret: '',
      hasSecret: ch.has_secret,
      headersText: formatHeadersLines(ch.headers),
      events: ch.events?.length ? [...ch.events] : ['item.created', 'notice.created'],
      levels: ch.levels ? [...ch.levels] : [],
      projectsText: ch.projects?.join(', ') ?? '',
    })
  }

  const buildOutboundPayload = (draft: OutboundDraft) => ({
    id: draft.id,
    name: draft.name.trim(),
    type: draft.type,
    enabled: draft.enabled,
    url: draft.url.trim(),
    secret: draft.secret.trim() || undefined,
    headers: draft.type === 'webhook' ? parseHeadersLines(draft.headersText) : undefined,
    events: draft.events.length > 0 ? draft.events : ['item.created', 'notice.created'],
    levels: draft.levels.length > 0 ? draft.levels : undefined,
    projects: parseCommaList(draft.projectsText),
  })

  const handleSaveOutbound = async () => {
    if (!outboundDraft || outboundSaving) return
    if (!outboundDraft.name.trim() || !outboundDraft.url.trim()) {
      setOutboundError(t('notificationHub.outboundRequiredError'))
      return
    }
    setOutboundSaving(true)
    setOutboundError(null)
    try {
      const payload = buildOutboundPayload(outboundDraft)
      const res = outboundDraft.id
        ? await updateOutboundChannel(outboundDraft.id, payload)
        : await createOutboundChannel(payload)
      setConfig(res.config)
      setOutboundDraft(null)
      emitToast(t('notificationHub.outboundSavedToast'), 'positive')
    } catch (err) {
      setOutboundError(err instanceof Error ? err.message : t('common.saveFailed'))
    } finally {
      setOutboundSaving(false)
    }
  }

  const handleTestOutbound = async () => {
    if (!outboundDraft || outboundTesting) return
    if (!outboundDraft.url.trim()) {
      setOutboundError(t('notificationHub.outboundRequiredError'))
      return
    }
    setOutboundTesting(true)
    setOutboundError(null)
    setOutboundTestResult(null)
    try {
      const res = await testOutboundChannel(buildOutboundPayload(outboundDraft))
      setOutboundTestResult(res)
    } catch (err) {
      setOutboundTestResult({
        ok: false,
        latency_ms: 0,
        error: err instanceof Error ? err.message : t('common.saveFailed'),
      })
    } finally {
      setOutboundTesting(false)
    }
  }

  const handleToggleOutboundEnabled = async (ch: OutboundChannelView) => {
    try {
      const res = await updateOutboundChannel(ch.id, {
        name: ch.name,
        type: ch.type,
        enabled: !ch.enabled,
        url: ch.url,
        headers: ch.headers,
        events: ch.events,
        levels: ch.levels,
        projects: ch.projects,
      })
      setConfig(res.config)
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const handleDeleteOutbound = async (ch: OutboundChannelView) => {
    try {
      const next = await deleteOutboundChannel(ch.id)
      setConfig(next)
      emitToast(t('notificationHub.outboundDeletedToast'), 'info')
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const openCreateInbound = () => {
    setInboundError(null)
    setInboundFullscreen(false)
    setInboundDraft({
      name: '',
      enabled: true,
      defaultSource: '',
      defaultProject: '',
      defaultFormat: 'auto',
    })
  }

  const openEditInbound = (tok: InboundWebhookTokenView) => {
    setInboundError(null)
    setInboundFullscreen(false)
    setInboundDraft({
      id: tok.id,
      name: tok.name,
      enabled: tok.enabled,
      defaultSource: tok.default_source ?? '',
      defaultProject: tok.default_project ?? '',
      defaultFormat: tok.default_format ?? 'auto',
    })
  }

  const handleSaveInbound = async () => {
    if (!inboundDraft || inboundSaving) return
    if (!inboundDraft.name.trim()) {
      setInboundError(t('notificationHub.inboundNameRequired'))
      return
    }
    setInboundSaving(true)
    setInboundError(null)
    try {
      const payload = {
        name: inboundDraft.name.trim(),
        enabled: inboundDraft.enabled,
        default_source: inboundDraft.defaultSource.trim(),
        default_project: inboundDraft.defaultProject.trim(),
        default_format: inboundDraft.defaultFormat,
      }
      if (inboundDraft.id) {
        const res = await updateInboundToken(inboundDraft.id, payload)
        setConfig(res.config)
        emitToast(t('notificationHub.inboundSavedToast'), 'positive')
      } else {
        const res = await createInboundToken(payload)
        setConfig(res.config)
        setRevealedSecret({ tokenName: res.token.name, secret: res.secret })
        emitToast(t('notificationHub.inboundCreatedToast'), 'positive')
      }
      setInboundDraft(null)
    } catch (err) {
      setInboundError(err instanceof Error ? err.message : t('common.saveFailed'))
    } finally {
      setInboundSaving(false)
    }
  }

  const handleRotateInbound = async (tok: InboundWebhookTokenView) => {
    try {
      const res = await rotateInboundToken(tok.id)
      setConfig(res.config)
      setRevealedSecret({ tokenName: res.token.name, secret: res.secret })
      emitToast(t('notificationHub.inboundRotatedToast'), 'positive')
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const handleToggleInboundEnabled = async (tok: InboundWebhookTokenView) => {
    try {
      const res = await updateInboundToken(tok.id, {
        name: tok.name,
        enabled: !tok.enabled,
        default_source: tok.default_source,
        default_project: tok.default_project,
        default_format: tok.default_format,
      })
      setConfig(res.config)
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const handleDeleteInbound = async (tok: InboundWebhookTokenView) => {
    try {
      const next = await deleteInboundToken(tok.id)
      setConfig(next)
      emitToast(t('notificationHub.inboundDeletedToast'), 'info')
    } catch (err) {
      emitToast(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const routing = config?.routing
  const policyOptions: readonly DeliveryPolicy[] = ['smart_single', 'external_only', 'broadcast']

  return (
    <section
      id="sec-notifications"
      className="scroll-mt-4 rounded-xl border p-4"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      {/* Header */}
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-sm font-semibold">
          <Webhook className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
          <span>{t('notificationHub.title')}</span>
          {scopeBadge}
        </div>
        <button
          type="button"
          onClick={() => void loadConfig()}
          disabled={loading}
          className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85 disabled:opacity-50"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-muted)',
          }}
        >
          <RefreshCw className={`h-3 w-3 ${loading ? 'animate-spin' : ''}`} />
          <span>{t('common.refresh')}</span>
        </button>
      </div>

      <p className="mb-4 text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
        {t('notificationHub.desc')}
      </p>

      {/* 1. Delivery Policy Selector */}
      <div className="mb-5">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs font-semibold" style={{ color: 'var(--askify-text)' }}>
            {t('notificationHub.deliveryTitle')}
          </span>
          {routing && (
            <span
              className="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px]"
              style={{
                background: 'var(--askify-accent-soft)',
                color: 'var(--askify-accent)',
              }}
            >
              <span>
                {routing.effective_target === 'both'
                  ? t('notificationHub.effectiveBoth', {
                      desktops: routing.active_desktop_count,
                      channels: routing.enabled_outbound_count,
                    })
                  : routing.effective_target === 'external'
                    ? t('notificationHub.effectiveExternal', {
                        channels: routing.enabled_outbound_count,
                      })
                    : t('notificationHub.effectiveDesktop', {
                        desktops: routing.active_desktop_count,
                      })}
              </span>
            </span>
          )}
        </div>

        <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          {policyOptions.map((policy) => {
            const active = (config?.delivery_policy ?? 'smart_single') === policy
            return (
              <button
                key={policy}
                type="button"
                disabled={savingPolicy}
                onClick={() => void handleChangePolicy(policy)}
                className="rounded-lg border p-3 text-left transition-colors"
                style={{
                  borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                  background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                }}
              >
                <div className="flex items-center justify-between gap-1">
                  <span
                    className="text-xs font-semibold"
                    style={{ color: active ? 'var(--askify-accent)' : 'var(--askify-text)' }}
                  >
                    {t(`notificationHub.policies.${policy}.title`)}
                  </span>
                  {policy === 'smart_single' && (
                    <span
                      className="rounded px-1.5 py-0.5 text-[10px] font-medium"
                      style={{
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-accent)',
                      }}
                    >
                      {t('notificationHub.recommended')}
                    </span>
                  )}
                </div>
                <p
                  className="mt-1 text-[11px] leading-relaxed"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t(`notificationHub.policies.${policy}.desc`)}
                </p>
              </button>
            )
          })}
        </div>
      </div>

      {/* 2. Outbound Channels */}
      <div className="mb-5">
        <div className="mb-2 flex items-center justify-between gap-2">
          <div>
            <div className="text-xs font-semibold" style={{ color: 'var(--askify-text)' }}>
              {t('notificationHub.outboundTitle')}
            </div>
            <div className="text-[11px]" style={{ color: 'var(--askify-muted)' }}>
              {t('notificationHub.outboundDesc')}
            </div>
          </div>
          <button
            type="button"
            onClick={openCreateOutbound}
            className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-medium transition-opacity hover:opacity-90"
            style={{
              background: 'var(--askify-accent)',
              color: 'var(--askify-accent-fg)',
            }}
          >
            <Plus className="h-3.5 w-3.5" />
            <span>{t('notificationHub.addOutboundBtn')}</span>
          </button>
        </div>

        {(config?.outbound.length ?? 0) === 0 ? (
          <div
            className="rounded-lg border border-dashed px-4 py-5 text-center text-xs"
            style={{
              borderColor: 'var(--askify-border)',
              color: 'var(--askify-muted)',
              background: 'var(--askify-raised)',
            }}
          >
            {t('notificationHub.outboundEmpty')}
          </div>
        ) : (
          <div className="space-y-2">
            {config?.outbound.map((ch) => (
              <div
                key={ch.id}
                className="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3 py-2.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                  opacity: ch.enabled ? 1 : 0.68,
                }}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="truncate text-xs font-semibold">{ch.name}</span>
                    <span
                      className="rounded px-1.5 py-0.5 font-mono-tabular text-[10px] font-medium"
                      style={{
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-accent)',
                        border: '1px solid var(--askify-border)',
                      }}
                    >
                      {t(`notificationHub.channelTypes.${ch.type}`)}
                    </span>
                    {ch.has_secret && (
                      <span
                        className="rounded px-1.5 py-0.5 text-[10px]"
                        style={{
                          background: 'var(--askify-positive-bg)',
                          color: 'var(--askify-positive)',
                        }}
                      >
                        {t('notificationHub.secretConfigured')}
                      </span>
                    )}
                  </div>
                  <div
                    className="mt-1 truncate font-mono-tabular text-[11px]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {ch.url}
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  <label className="flex cursor-pointer items-center gap-1 text-[11px]">
                    <input
                      type="checkbox"
                      checked={ch.enabled}
                      onChange={() => void handleToggleOutboundEnabled(ch)}
                      className="h-3.5 w-3.5 rounded accent-[var(--askify-accent)]"
                    />
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {ch.enabled ? t('notificationHub.enabled') : t('notificationHub.disabled')}
                    </span>
                  </label>
                  <button
                    type="button"
                    onClick={() => openEditOutbound(ch)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-opacity hover:opacity-80"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                    title={t('common.edit')}
                  >
                    <Pencil className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleDeleteOutbound(ch)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-opacity hover:opacity-80"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-negative)',
                    }}
                    title={t('common.delete')}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* 3. Inbound Webhook Tokens */}
      <div>
        <div className="mb-2 flex items-center justify-between gap-2">
          <div>
            <div className="text-xs font-semibold" style={{ color: 'var(--askify-text)' }}>
              {t('notificationHub.inboundTitle')}
            </div>
            <div className="text-[11px]" style={{ color: 'var(--askify-muted)' }}>
              {t('notificationHub.inboundDesc')}
            </div>
          </div>
          <button
            type="button"
            onClick={openCreateInbound}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-accent)',
              background: 'var(--askify-accent-soft)',
              color: 'var(--askify-accent)',
            }}
          >
            <KeyRound className="h-3.5 w-3.5" />
            <span>{t('notificationHub.addInboundBtn')}</span>
          </button>
        </div>

        {/* One-time revealed secret banner */}
        {revealedSecret && (
          <div
            className="mb-3 rounded-lg border p-3 text-xs"
            style={{
              borderColor: 'var(--askify-positive)',
              background: 'var(--askify-positive-bg)',
              color: 'var(--askify-text)',
            }}
          >
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <span className="font-semibold" style={{ color: 'var(--askify-positive)' }}>
                {t('notificationHub.secretOnceBanner', { name: revealedSecret.tokenName })}
              </span>
              <button
                type="button"
                onClick={() => setRevealedSecret(null)}
                className="inline-flex h-6 w-6 items-center justify-center rounded hover:opacity-80"
                style={{ color: 'var(--askify-muted)' }}
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
            <div className="space-y-1.5">
              <div className="flex items-center gap-2">
                <code
                  className="font-mono-tabular flex-1 truncate rounded px-2 py-1 text-[11px]"
                  style={{ background: 'var(--askify-surface)' }}
                >
                  {`${publicBaseURL}/api/webhooks/notify/${revealedSecret.secret}`}
                </code>
                <button
                  type="button"
                  onClick={() =>
                    void copyToClipboard(
                      `${publicBaseURL}/api/webhooks/notify/${revealedSecret.secret}`,
                      t('common.copied'),
                    )
                  }
                  className="inline-flex shrink-0 items-center gap-1 rounded border px-2 py-1 text-[11px] font-medium"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <Copy className="h-3 w-3" />
                  <span>{t('notificationHub.copyJsonUrl')}</span>
                </button>
              </div>
              <div className="flex flex-wrap items-center gap-2 text-[11px]">
                <button
                  type="button"
                  onClick={() =>
                    void copyToClipboard(revealedSecret.secret, t('notificationHub.tokenCopied'))
                  }
                  className="inline-flex items-center gap-1 underline"
                  style={{ color: 'var(--askify-accent)' }}
                >
                  <Copy className="h-3 w-3" />
                  <span>{t('notificationHub.copyRawToken')}</span>
                </button>
                <button
                  type="button"
                  onClick={() =>
                    void copyToClipboard(
                      `curl -X POST "${publicBaseURL}/api/webhooks/notify/${revealedSecret.secret}" -H "Content-Type: application/json" -d '{"title":"Hello Askify","level":"success"}'`,
                      t('notificationHub.curlCopied'),
                    )
                  }
                  className="inline-flex items-center gap-1 underline"
                  style={{ color: 'var(--askify-accent)' }}
                >
                  <Copy className="h-3 w-3" />
                  <span>{t('notificationHub.copyCurlExample')}</span>
                </button>
                <button
                  type="button"
                  onClick={() =>
                    void copyToClipboard(
                      `curl -X POST "${publicBaseURL}/api/webhooks/ntfy/ops" -H "Authorization: Bearer ${revealedSecret.secret}" -H "Title: Alert" -d "Service restarted"`,
                      t('notificationHub.curlCopied'),
                    )
                  }
                  className="inline-flex items-center gap-1 underline"
                  style={{ color: 'var(--askify-accent)' }}
                >
                  <Copy className="h-3 w-3" />
                  <span>{t('notificationHub.copyNtfyExample')}</span>
                </button>
              </div>
            </div>
          </div>
        )}

        {(config?.inbound_tokens.length ?? 0) === 0 ? (
          <div
            className="rounded-lg border border-dashed px-4 py-5 text-center text-xs"
            style={{
              borderColor: 'var(--askify-border)',
              color: 'var(--askify-muted)',
              background: 'var(--askify-raised)',
            }}
          >
            {t('notificationHub.inboundEmpty')}
          </div>
        ) : (
          <div className="space-y-2">
            {config?.inbound_tokens.map((tok) => (
              <div
                key={tok.id}
                className="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3 py-2.5"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                  opacity: tok.enabled ? 1 : 0.68,
                }}
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="truncate text-xs font-semibold">{tok.name}</span>
                    <span
                      className="rounded px-1.5 py-0.5 font-mono-tabular text-[10px]"
                      style={{
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-muted)',
                        border: '1px solid var(--askify-border)',
                      }}
                    >
                      {tok.default_format}
                    </span>
                    {tok.default_project && (
                      <span
                        className="rounded px-1.5 py-0.5 font-mono-tabular text-[10px]"
                        style={{
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-accent)',
                          border: '1px solid var(--askify-border)',
                        }}
                      >
                        {tok.default_project}
                      </span>
                    )}
                  </div>
                  <div
                    className="mt-1 flex flex-wrap items-center gap-2 font-mono-tabular text-[11px]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    <span>{tok.token_preview}</span>
                    {tok.last_used_at && (
                      <span title={formatNoticeAbsoluteTime(tok.last_used_at, i18n.language)}>
                        ·{' '}
                        {t('notificationHub.lastUsed', {
                          time: formatNoticeRelativeTime(tok.last_used_at, i18n.language),
                        })}
                      </span>
                    )}
                  </div>
                </div>

                <div className="flex shrink-0 items-center gap-1.5">
                  <label className="flex cursor-pointer items-center gap-1 text-[11px]">
                    <input
                      type="checkbox"
                      checked={tok.enabled}
                      onChange={() => void handleToggleInboundEnabled(tok)}
                      className="h-3.5 w-3.5 rounded accent-[var(--askify-accent)]"
                    />
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {tok.enabled ? t('notificationHub.enabled') : t('notificationHub.disabled')}
                    </span>
                  </label>
                  <button
                    type="button"
                    onClick={() => void handleRotateInbound(tok)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-opacity hover:opacity-80"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                    title={t('notificationHub.rotateToken')}
                  >
                    <RotateCw className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => openEditInbound(tok)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-opacity hover:opacity-80"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                    title={t('common.edit')}
                  >
                    <Pencil className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleDeleteInbound(tok)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-opacity hover:opacity-80"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-negative)',
                    }}
                    title={t('common.delete')}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Outbound Channel Portal Modal */}
      {outboundDraft &&
        createPortal(
          <div
            role="dialog"
            aria-modal="true"
            aria-label={
              outboundDraft.id
                ? t('notificationHub.editOutboundTitle')
                : t('notificationHub.createOutboundTitle')
            }
            className={`fixed inset-0 z-[70] flex items-center justify-center bg-black/50 backdrop-blur-[1px] ${
              outboundFullscreen ? 'p-0' : 'p-4'
            }`}
          >
            <div
              className={`flex flex-col overflow-hidden border shadow-2xl ${
                outboundFullscreen
                  ? 'h-full w-full rounded-none'
                  : 'max-h-[86vh] w-full max-w-2xl rounded-2xl'
              }`}
              style={{
                background: 'var(--askify-surface)',
                borderColor: 'var(--askify-border)',
                color: 'var(--askify-text)',
              }}
            >
              {/* Sticky header */}
              <div
                className="flex shrink-0 items-center justify-between gap-2 border-b px-4 py-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <div className="flex min-w-0 items-center gap-2">
                  <Send className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-accent)' }} />
                  <h3 className="truncate text-sm font-semibold">
                    {outboundDraft.id
                      ? t('notificationHub.editOutboundTitle')
                      : t('notificationHub.createOutboundTitle')}
                  </h3>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  <button
                    type="button"
                    onClick={() => setOutboundFullscreen((v) => !v)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md transition-opacity hover:opacity-80"
                    style={{ color: 'var(--askify-muted)' }}
                    title={
                      outboundFullscreen
                        ? t('notificationHub.exitFullscreen')
                        : t('notificationHub.fullscreen')
                    }
                  >
                    {outboundFullscreen ? (
                      <Minimize2 className="h-4 w-4" />
                    ) : (
                      <Maximize2 className="h-4 w-4" />
                    )}
                  </button>
                  <button
                    type="button"
                    disabled={outboundSaving || outboundTesting}
                    onClick={() => setOutboundDraft(null)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md transition-opacity hover:opacity-80 disabled:opacity-40"
                    style={{ color: 'var(--askify-muted)' }}
                    aria-label={t('common.close')}
                  >
                    <X className="h-4 w-4" />
                  </button>
                </div>
              </div>

              {/* Scrollable form body */}
              <div className="min-h-0 flex-1 space-y-3.5 overflow-y-auto p-4 text-xs">
                {outboundError && (
                  <div
                    className="rounded-lg border px-3 py-2 text-xs"
                    style={{
                      borderColor: 'var(--askify-negative)',
                      background: 'var(--askify-negative-bg)',
                      color: 'var(--askify-negative)',
                    }}
                  >
                    {outboundError}
                  </div>
                )}

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <label className="flex flex-col gap-1">
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {t('notificationHub.channelNameLabel')}
                    </span>
                    <input
                      type="text"
                      value={outboundDraft.name}
                      onChange={(e) => setOutboundDraft({ ...outboundDraft, name: e.target.value })}
                      placeholder={t('notificationHub.channelNamePlaceholder')}
                      className="h-8 rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </label>

                  <label className="flex flex-col gap-1">
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {t('notificationHub.channelTypeLabel')}
                    </span>
                    <select
                      value={outboundDraft.type}
                      onChange={(e) =>
                        setOutboundDraft({
                          ...outboundDraft,
                          type: e.target.value as OutboundChannelType,
                        })
                      }
                      className="h-8 rounded-md border px-2 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <option value="dingtalk">{t('notificationHub.channelTypes.dingtalk')}</option>
                      <option value="webhook">{t('notificationHub.channelTypes.webhook')}</option>
                      <option value="ntfy">{t('notificationHub.channelTypes.ntfy')}</option>
                    </select>
                  </label>
                </div>

                <label className="flex flex-col gap-1">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('notificationHub.channelUrlLabel')}
                  </span>
                  <input
                    type="url"
                    value={outboundDraft.url}
                    onChange={(e) => setOutboundDraft({ ...outboundDraft, url: e.target.value })}
                    placeholder={t(`notificationHub.urlPlaceholder.${outboundDraft.type}`)}
                    className="font-mono-tabular h-8 rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </label>

                <label className="flex flex-col gap-1">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t(`notificationHub.secretLabel.${outboundDraft.type}`)}
                  </span>
                  <input
                    type="password"
                    value={outboundDraft.secret}
                    onChange={(e) => setOutboundDraft({ ...outboundDraft, secret: e.target.value })}
                    placeholder={
                      outboundDraft.hasSecret
                        ? t('notificationHub.secretKeepHint')
                        : t(`notificationHub.secretPlaceholder.${outboundDraft.type}`)
                    }
                    className="font-mono-tabular h-8 rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </label>

                {outboundDraft.type === 'webhook' && (
                  <label className="flex flex-col gap-1">
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {t('notificationHub.headersLabel')}
                    </span>
                    <textarea
                      rows={2}
                      value={outboundDraft.headersText}
                      onChange={(e) =>
                        setOutboundDraft({ ...outboundDraft, headersText: e.target.value })
                      }
                      placeholder={t('notificationHub.headersPlaceholder')}
                      className="font-mono-tabular rounded-md border p-2 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </label>
                )}

                {/* Event & Level filters */}
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div>
                    <div className="mb-1.5" style={{ color: 'var(--askify-muted)' }}>
                      {t('notificationHub.eventsLabel')}
                    </div>
                    <div className="flex flex-wrap gap-2">
                      {(['item.created', 'notice.created'] as const).map((evKey) => {
                        const checked = outboundDraft.events.includes(evKey)
                        return (
                          <label
                            key={evKey}
                            className="flex cursor-pointer items-center gap-1.5 rounded-md border px-2 py-1"
                            style={{
                              borderColor: checked
                                ? 'var(--askify-accent)'
                                : 'var(--askify-border)',
                              background: checked
                                ? 'var(--askify-accent-soft)'
                                : 'var(--askify-raised)',
                            }}
                          >
                            <input
                              type="checkbox"
                              checked={checked}
                              onChange={(e) => {
                                const next = e.target.checked
                                  ? [...outboundDraft.events, evKey]
                                  : outboundDraft.events.filter((x) => x !== evKey)
                                setOutboundDraft({ ...outboundDraft, events: next })
                              }}
                              className="h-3.5 w-3.5 rounded accent-[var(--askify-accent)]"
                            />
                            <span>{t(`notificationHub.events.${evKey}`)}</span>
                          </label>
                        )
                      })}
                    </div>
                  </div>

                  <div>
                    <div className="mb-1.5" style={{ color: 'var(--askify-muted)' }}>
                      {t('notificationHub.levelsLabel')}
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {ALL_NOTICE_LEVELS.map((lv) => {
                        const checked = outboundDraft.levels.includes(lv)
                        return (
                          <button
                            key={lv}
                            type="button"
                            onClick={() => {
                              const next = checked
                                ? outboundDraft.levels.filter((x) => x !== lv)
                                : [...outboundDraft.levels, lv]
                              setOutboundDraft({ ...outboundDraft, levels: next })
                            }}
                            className="rounded-md border px-2 py-1 text-[11px] transition-colors"
                            style={{
                              borderColor: checked
                                ? 'var(--askify-accent)'
                                : 'var(--askify-border)',
                              background: checked
                                ? 'var(--askify-accent-soft)'
                                : 'var(--askify-raised)',
                              color: checked ? 'var(--askify-accent)' : 'var(--askify-muted)',
                            }}
                          >
                            {lv}
                          </button>
                        )
                      })}
                    </div>
                  </div>
                </div>

                <label className="flex flex-col gap-1">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('notificationHub.projectsLabel')}
                  </span>
                  <input
                    type="text"
                    value={outboundDraft.projectsText}
                    onChange={(e) =>
                      setOutboundDraft({ ...outboundDraft, projectsText: e.target.value })
                    }
                    placeholder={t('notificationHub.projectsPlaceholder')}
                    className="h-8 rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </label>

                <label className="flex cursor-pointer items-center gap-2 pt-1">
                  <input
                    type="checkbox"
                    checked={outboundDraft.enabled}
                    onChange={(e) =>
                      setOutboundDraft({ ...outboundDraft, enabled: e.target.checked })
                    }
                    className="h-4 w-4 rounded accent-[var(--askify-accent)]"
                  />
                  <span>{t('notificationHub.enableChannelLabel')}</span>
                </label>
              </div>

              {/* Sticky footer */}
              <div
                className="flex shrink-0 flex-col gap-2 border-t px-4 py-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                {outboundTestResult && (
                  <div
                    className="flex items-center gap-2 rounded-lg border px-3 py-1.5 text-xs"
                    style={{
                      borderColor: outboundTestResult.ok
                        ? 'var(--askify-positive)'
                        : 'var(--askify-negative)',
                      background: outboundTestResult.ok
                        ? 'var(--askify-positive-bg)'
                        : 'var(--askify-negative-bg)',
                      color: outboundTestResult.ok
                        ? 'var(--askify-positive)'
                        : 'var(--askify-negative)',
                    }}
                  >
                    {outboundTestResult.ok ? (
                      <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
                    ) : (
                      <XCircle className="h-3.5 w-3.5 shrink-0" />
                    )}
                    <span className="min-w-0 flex-1 break-words">
                      {outboundTestResult.ok
                        ? t('notificationHub.testSuccess', { ms: outboundTestResult.latency_ms })
                        : t('notificationHub.testFailed', { error: outboundTestResult.error })}
                    </span>
                  </div>
                )}

                <div className="flex items-center justify-between gap-2">
                  <button
                    type="button"
                    disabled={outboundTesting || outboundSaving}
                    onClick={() => void handleTestOutbound()}
                    className="inline-flex h-8 items-center gap-1.5 rounded-md border px-3 text-xs font-medium transition-opacity hover:opacity-85 disabled:opacity-40"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <Send className="h-3.5 w-3.5" />
                    <span>
                      {outboundTesting
                        ? t('notificationHub.testingBtn')
                        : t('notificationHub.testSendBtn')}
                    </span>
                  </button>

                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      disabled={outboundSaving || outboundTesting}
                      onClick={() => setOutboundDraft(null)}
                      className="h-8 rounded-md border px-3 text-xs transition-opacity hover:opacity-85 disabled:opacity-40"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-muted)',
                      }}
                    >
                      {t('common.cancel')}
                    </button>
                    <button
                      type="button"
                      disabled={outboundSaving || outboundTesting}
                      onClick={() => void handleSaveOutbound()}
                      className="h-8 rounded-md px-3.5 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-40"
                      style={{
                        background: 'var(--askify-accent)',
                        color: 'var(--askify-accent-fg)',
                      }}
                    >
                      {outboundSaving ? t('common.saving') : t('common.save')}
                    </button>
                  </div>
                </div>
              </div>
            </div>
          </div>,
          document.body,
        )}

      {/* Inbound Webhook Token Portal Modal */}
      {inboundDraft &&
        createPortal(
          <div
            role="dialog"
            aria-modal="true"
            aria-label={
              inboundDraft.id
                ? t('notificationHub.editInboundTitle')
                : t('notificationHub.createInboundTitle')
            }
            className={`fixed inset-0 z-[70] flex items-center justify-center bg-black/50 backdrop-blur-[1px] ${
              inboundFullscreen ? 'p-0' : 'p-4'
            }`}
          >
            <div
              className={`flex flex-col overflow-hidden border shadow-2xl ${
                inboundFullscreen
                  ? 'h-full w-full rounded-none'
                  : 'max-h-[84vh] w-full max-w-lg rounded-2xl'
              }`}
              style={{
                background: 'var(--askify-surface)',
                borderColor: 'var(--askify-border)',
                color: 'var(--askify-text)',
              }}
            >
              <div
                className="flex shrink-0 items-center justify-between gap-2 border-b px-4 py-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <div className="flex min-w-0 items-center gap-2">
                  <KeyRound
                    className="h-4 w-4 shrink-0"
                    style={{ color: 'var(--askify-accent)' }}
                  />
                  <h3 className="truncate text-sm font-semibold">
                    {inboundDraft.id
                      ? t('notificationHub.editInboundTitle')
                      : t('notificationHub.createInboundTitle')}
                  </h3>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  <button
                    type="button"
                    onClick={() => setInboundFullscreen((v) => !v)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md transition-opacity hover:opacity-80"
                    style={{ color: 'var(--askify-muted)' }}
                    title={
                      inboundFullscreen
                        ? t('notificationHub.exitFullscreen')
                        : t('notificationHub.fullscreen')
                    }
                  >
                    {inboundFullscreen ? (
                      <Minimize2 className="h-4 w-4" />
                    ) : (
                      <Maximize2 className="h-4 w-4" />
                    )}
                  </button>
                  <button
                    type="button"
                    disabled={inboundSaving}
                    onClick={() => setInboundDraft(null)}
                    className="inline-flex h-7 w-7 items-center justify-center rounded-md transition-opacity hover:opacity-80 disabled:opacity-40"
                    style={{ color: 'var(--askify-muted)' }}
                    aria-label={t('common.close')}
                  >
                    <X className="h-4 w-4" />
                  </button>
                </div>
              </div>

              <div className="min-h-0 flex-1 space-y-3.5 overflow-y-auto p-4 text-xs">
                {inboundError && (
                  <div
                    className="rounded-lg border px-3 py-2 text-xs"
                    style={{
                      borderColor: 'var(--askify-negative)',
                      background: 'var(--askify-negative-bg)',
                      color: 'var(--askify-negative)',
                    }}
                  >
                    {inboundError}
                  </div>
                )}

                <label className="flex flex-col gap-1">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('notificationHub.inboundNameLabel')}
                  </span>
                  <input
                    type="text"
                    value={inboundDraft.name}
                    onChange={(e) => setInboundDraft({ ...inboundDraft, name: e.target.value })}
                    placeholder={t('notificationHub.inboundNamePlaceholder')}
                    className="h-8 rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </label>

                <label className="flex flex-col gap-1">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('notificationHub.inboundFormatLabel')}
                  </span>
                  <select
                    value={inboundDraft.defaultFormat}
                    onChange={(e) =>
                      setInboundDraft({
                        ...inboundDraft,
                        defaultFormat: e.target.value as InboundWebhookFormat,
                      })
                    }
                    className="h-8 rounded-md border px-2 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    {INBOUND_FORMATS.map((fmt) => (
                      <option key={fmt} value={fmt}>
                        {t(`notificationHub.formats.${fmt}`)}
                      </option>
                    ))}
                  </select>
                </label>

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <label className="flex flex-col gap-1">
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {t('notificationHub.inboundSourceLabel')}
                    </span>
                    <input
                      type="text"
                      value={inboundDraft.defaultSource}
                      onChange={(e) =>
                        setInboundDraft({ ...inboundDraft, defaultSource: e.target.value })
                      }
                      placeholder={t('notificationHub.inboundSourcePlaceholder')}
                      className="h-8 rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </label>

                  <label className="flex flex-col gap-1">
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {t('notificationHub.inboundProjectLabel')}
                    </span>
                    <input
                      type="text"
                      value={inboundDraft.defaultProject}
                      onChange={(e) =>
                        setInboundDraft({ ...inboundDraft, defaultProject: e.target.value })
                      }
                      placeholder={t('notificationHub.inboundProjectPlaceholder')}
                      className="h-8 rounded-md border px-2.5 text-xs outline-none"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-text)',
                      }}
                    />
                  </label>
                </div>

                <label className="flex cursor-pointer items-center gap-2 pt-1">
                  <input
                    type="checkbox"
                    checked={inboundDraft.enabled}
                    onChange={(e) =>
                      setInboundDraft({ ...inboundDraft, enabled: e.target.checked })
                    }
                    className="h-4 w-4 rounded accent-[var(--askify-accent)]"
                  />
                  <span>{t('notificationHub.enableTokenLabel')}</span>
                </label>
              </div>

              <div
                className="flex shrink-0 items-center justify-end gap-2 border-t px-4 py-3"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                <button
                  type="button"
                  disabled={inboundSaving}
                  onClick={() => setInboundDraft(null)}
                  className="h-8 rounded-md border px-3 text-xs transition-opacity hover:opacity-85 disabled:opacity-40"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  {t('common.cancel')}
                </button>
                <button
                  type="button"
                  disabled={inboundSaving}
                  onClick={() => void handleSaveInbound()}
                  className="h-8 rounded-md px-3.5 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-40"
                  style={{
                    background: 'var(--askify-accent)',
                    color: 'var(--askify-accent-fg)',
                  }}
                >
                  {inboundSaving ? t('common.saving') : t('common.save')}
                </button>
              </div>
            </div>
          </div>,
          document.body,
        )}
    </section>
  )
}
