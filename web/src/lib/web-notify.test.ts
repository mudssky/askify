import { describe, expect, it, vi } from 'vitest'
import {
  dispatchWebItemNotification,
  getWebNotifyCapability,
  installLaunchQueueHandler,
  isWebNotifyEnabled,
  parseLaunchTargetURL,
  setWebNotifyEnabled,
  WEB_NOTIFY_STORAGE_KEY,
} from './web-notify'

describe('web-notify 浏览器通知与 PWA launchQueue', () => {
  it('能准确区分安全上下文、不支持环境与已授权环境', () => {
    expect(getWebNotifyCapability({ isSecureContext: true, Notification: undefined })).toEqual({
      status: 'unsupported',
    })

    const FakeNotification = Object.assign(vi.fn(), {
      permission: 'granted' as NotificationPermission,
      requestPermission: vi.fn(),
    })

    expect(
      getWebNotifyCapability({
        isSecureContext: false,
        Notification: FakeNotification as unknown as typeof Notification,
      }),
    ).toEqual({ status: 'insecure-context' })

    expect(
      getWebNotifyCapability({
        isSecureContext: true,
        Notification: FakeNotification as unknown as typeof Notification,
      }),
    ).toEqual({ status: 'supported', permission: 'granted' })
  })

  it('后台收到新待办时弹出浏览器通知，点击调用 window.focus 并定位条目', () => {
    const mem = new Map<string, string>()
    const storage = {
      getItem: (k: string) => mem.get(k) ?? null,
      setItem: (k: string, v: string) => {
        mem.set(k, v)
      },
    }
    setWebNotifyEnabled(true, storage)
    expect(isWebNotifyEnabled(storage)).toBe(true)
    expect(mem.get(WEB_NOTIFY_STORAGE_KEY)).toBe('1')

    const instances: Array<{
      title: string
      options?: NotificationOptions
      onclick?: (() => void) | null
      close: ReturnType<typeof vi.fn>
    }> = []

    class MockNotification {
      static permission: NotificationPermission = 'granted'
      onclick: (() => void) | null = null
      close = vi.fn()
      constructor(title: string, options?: NotificationOptions) {
        const self = this
        instances.push({
          title,
          options,
          close: this.close,
          get onclick() {
            return self.onclick
          },
          set onclick(fn) {
            self.onclick = fn
          },
        })
      }
    }

    const focusSpy = vi.fn()
    const onFocusItem = vi.fn()

    // 页面在前台时不重复弹窗
    expect(
      dispatchWebItemNotification(
        { id: 'ask-1', title: '确认方案', project: 'kora' },
        onFocusItem,
        {
          doc: { hidden: false },
          win: {
            isSecureContext: true,
            focus: focusSpy,
            Notification: MockNotification as unknown as typeof Notification,
          },
          storage,
        },
      ),
    ).toBe(false)

    // 页面在后台时弹出，点击触发 window.focus + 定位条目 + 关闭通知
    expect(
      dispatchWebItemNotification(
        { id: 'ask-2', title: '确认上线', summary: '共 2 项改动', project: 'kora' },
        onFocusItem,
        {
          doc: { hidden: true },
          win: {
            isSecureContext: true,
            focus: focusSpy,
            Notification: MockNotification as unknown as typeof Notification,
          },
          storage,
        },
      ),
    ).toBe(true)
    expect(instances).toHaveLength(1)
    expect(instances[0]?.title).toBe('[kora] 确认上线')
    expect(instances[0]?.options?.tag).toBe('askify-item:ask-2')

    instances[0]?.onclick?.()
    expect(focusSpy).toHaveBeenCalledTimes(1)
    expect(onFocusItem).toHaveBeenCalledWith('ask-2')
    expect(instances[0]?.close).toHaveBeenCalledTimes(1)
  })

  it('能解析 PWA launchQueue 目标 URL 并回调给单窗聚焦处理器', () => {
    expect(parseLaunchTargetURL('http://127.0.0.1:4173/?item=ask-99&tab=workbench')).toEqual({
      itemId: 'ask-99',
      tab: 'workbench',
    })
    expect(parseLaunchTargetURL('http://127.0.0.1:4173/')).toBeNull()

    const consumers: Array<(params: { targetURL?: string }) => void> = []
    const received: Array<{ itemId?: string; tab?: string }> = []
    const ok = installLaunchQueueHandler((target) => received.push(target), {
      launchQueue: {
        setConsumer: (fn: (params: { targetURL?: string }) => void) => {
          consumers.push(fn)
        },
      },
    })
    expect(ok).toBe(true)
    consumers[0]?.({ targetURL: 'http://127.0.0.1:4173/?item=ask-100' })
    expect(received).toEqual([{ itemId: 'ask-100' }])
  })
})
