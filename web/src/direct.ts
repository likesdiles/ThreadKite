import { computed, ref, watch, type Ref } from 'vue'
import { call, currentBrowserDevice, nativeAndroid, type Home } from './api'

type Kind = keyof typeof body | 'clear'
interface Event {
  kind: Kind
  thread: string
  seq: number
  testId?: string
}
interface Batch {
  epoch: string
  after: number
  events: Event[]
  gap?: boolean
}
type Phase =
  | 'connecting'
  | 'online'
  | 'reconnecting'
  | 'permission'
  | 'display'
  | 'worker'
  | 'denied'
  | 'storage'
interface Status {
  phase: Phase
  epoch?: string
  after?: number
  lastContact?: number
  testId?: string
  testFailed?: boolean
  testListed?: boolean
  testReceived?: number
  // Older receivers persisted true. New gaps have independent identifiers.
  gap?: string | true
}
const device = ref('')
const session = ref('')
const reviewed = ref('')
export const directStatus = ref<Status>({ phase: 'connecting' })
export const directGap = computed(() => {
  const gap = directStatus.value.gap
  return !!gap && String(gap) !== reviewed.value
})
export const directEnabled = computed(() => !!session.value)
export const directAvailable = computed(
  () =>
    !!device.value &&
    !!navigator.locks?.request &&
    !!navigator.serviceWorker &&
    typeof window.Notification?.requestPermission === 'function',
)

const setting = (id: string) => 'tl.direct.' + id
const checkpoint = (id: string) => 'tl.cursor.' + id
const retryKey = (id: string) => 'tl.retry.' + id
const reviewedKey = (id: string) => 'tl.reviewed.' + id
const restart = ref(0)
export const staleAfter = 25000
const body = {
  approval: 'Codex 正在等待你审批',
  question: 'Codex 有问题需要你回答',
  done: 'Codex 本轮任务已结束',
  agApproval: 'Antigravity 有工具调用等待审批',
  agDone: 'Antigravity 任务已完成',
  agFailed: 'Antigravity 任务失败',
  failed: 'Codex 本轮任务失败',
  test: '直连测试已到达此浏览器',
  quota5h20: 'Codex 5 小时额度剩余不超过 20%',
  quota5h10: 'Codex 5 小时额度剩余不超过 10%',
  quotaWeek20: 'Codex 每周额度剩余不超过 20%',
  quotaWeek10: 'Codex 每周额度剩余不超过 10%',
  quotaRestored: 'Codex 套餐内额度已恢复可用',
}

// Keep only an opaque feed position and health state. No threads, message
// contents, credentials or notification text are persisted by this receiver.
function read(id: string, generation: string): Status {
  try {
    const saved = JSON.parse(localStorage.getItem(checkpoint(id)) || 'null')
    if (saved?.generation === generation) return saved
  } catch {
    /* Start at the current end of the feed on corrupt storage. */
  }
  return { phase: 'connecting' }
}
function sync() {
  const id = device.value
  const current = id && currentBrowserDevice(id) ? localStorage.getItem(setting(id)) || '' : ''
  session.value = current
  reviewed.value = current ? localStorage.getItem(reviewedKey(id)) || '' : ''
  directStatus.value = current ? read(id, current) : { phase: 'connecting' }
}
// Do not overwrite the receiving tab's cursor when reviewing from another tab.
export function reviewDirectGap() {
  const gap = directStatus.value.gap
  if (!gap || !session.value || !currentBrowserDevice(device.value)) return
  localStorage.setItem(reviewedKey(device.value), String(gap))
  reviewed.value = String(gap)
}
export function setDirect(enabled: boolean) {
  const id = device.value
  if (!id || !currentBrowserDevice(id)) throw Error('pairing')
  if (enabled) {
    if (Notification.permission !== 'granted') throw Error('permission')
    localStorage.setItem(setting(id), randomId())
  } else {
    localStorage.removeItem(setting(id))
    localStorage.removeItem(checkpoint(id))
    localStorage.removeItem(retryKey(id))
    localStorage.removeItem(reviewedKey(id))
  }
  sync()
}
// Restart all contenders without clearing the last acknowledged sequence.
export function reconnectDirect() {
  if (!session.value || !currentBrowserDevice(device.value)) return
  localStorage.setItem(retryKey(device.value), randomId())
  restart.value++
}
export function randomId() {
  return Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) =>
    b.toString(16).padStart(2, '0'),
  ).join('')
}

// An unresponsive notification center must not block the next event.
async function bounded<T>(request: Promise<T>, ms: number) {
  let timer: number | undefined
  try {
    return await Promise.race([
      request,
      new Promise<never>((_, reject) => {
        timer = window.setTimeout(() => reject(Error('timeout')), ms)
      }),
    ])
  } finally {
    clearTimeout(timer)
  }
}
async function display(worker: ServiceWorkerRegistration, id: string, event: Event) {
  const test = event.kind === 'test'
  const quota = event.kind.startsWith('quota')
  const tag = 'tl-direct-' + id + '-' + (quota ? event.kind.replace(/\d+$/, '') : test ? 'test-' + event.testId : event.thread)
  if (event.kind === 'clear') {
    if (!worker.getNotifications) return
    for (const notice of await bounded(worker.getNotifications({ tag }), 1500)) {
      if (notice.data?.pending) notice.close()
    }
    return
  }
  if (!Object.prototype.hasOwnProperty.call(body, event.kind)) return
  const pending = event.kind === 'agApproval' || event.kind === 'approval' || event.kind === 'question'
  const options = {
    body: body[event.kind],
    tag,
    renotify: true,
    ...(!test && { icon: '/icon-192.png?kite', badge: '/badge.png?kite' }),
    ...(quota ? { data: { usage: true } } : test ? {} : { data: { thread: event.thread, pending } }),
  }
  await bounded(
    worker.showNotification(
      test ? 'ThreadKite · 直连测试 ' + (event.testId || '').slice(-4) : 'ThreadKite',
      options,
    ),
    5000,
  )
  if (test && worker.getNotifications) {
    try {
      return (await bounded(worker.getNotifications({ tag }), 1500)).some((n) => n.tag === tag)
    } catch {
      // A browser may allow display but not enumeration.
    }
  }
}

// native.wait is the same encrypted event feed used by the Android client.
// Its HTTPS long poll completes immediately when an event is published.
async function receive(id: string, generation: string, signal: AbortSignal) {
  const active = () =>
    !signal.aborted && currentBrowserDevice(id) && localStorage.getItem(setting(id)) === generation
  let cursor = read(id, generation)
  function save(change: Partial<Status>) {
    if (!active()) return
    cursor = { ...cursor, ...change }
    localStorage.setItem(checkpoint(id), JSON.stringify({ ...cursor, generation }))
    directStatus.value = cursor
  }
  if (!active()) return
  save({ phase: 'connecting' })
  if (!window.Notification || Notification.permission !== 'granted') {
    save({ phase: 'permission' })
    return
  }
  const worker = await bounded(navigator.serviceWorker.ready, 5000).catch(() => undefined)
  if (!worker?.active || !worker.showNotification) {
    save({ phase: 'worker' })
    return
  }
  let retry = 1000
  while (active()) {
    if (Notification.permission !== 'granted') {
      save({ phase: 'permission' })
      return
    }
    let batch: Batch
    try {
      batch = await call<Batch>(
        'native.wait',
        {
          epoch: cursor.epoch,
          after: cursor.after,
          latest: true,
          antigravity: true,
          immediate: cursor.phase !== 'online' && cursor.phase !== 'display',
        },
        signal,
      )
      if (!batch.epoch || !Array.isArray(batch.events) || !Number.isSafeInteger(batch.after))
        throw Error('feed')
    } catch (error) {
      if (!active()) return
      if ((error as Error).message === '403') {
        save({ phase: 'denied' })
        return
      }
      save({ phase: 'reconnecting' })
      await new Promise<void>((resolve) => {
        const resume = () => {
          clearTimeout(timer)
          signal.removeEventListener('abort', resume)
          resolve()
        }
        const timer = window.setTimeout(resume, retry)
        signal.addEventListener('abort', resume, { once: true })
      })
      retry = Math.min(15000, retry * 2)
      continue
    }
    retry = 1000
    const received = Date.now()
    const gap = batch.gap ? randomId() : cursor.gap
    let phase: Phase = cursor.phase === 'display' ? 'display' : 'online'
    for (const event of batch.events) {
      if (!active()) return
      const ack = event.kind === 'test' ? event.testId : undefined
      let listed: boolean | undefined
      try {
        listed = await display(worker, id, event)
        if (event.kind !== 'clear') phase = 'online'
      } catch {
        phase = 'display'
      }
      save({
        epoch: batch.epoch,
        after: event.seq,
        phase,
        lastContact: received,
        ...(ack
          ? {
              testId: ack,
              testFailed: phase === 'display',
              testReceived: received,
              testListed: listed,
            }
          : {}),
        gap,
      })
    }
    save({
      epoch: batch.epoch,
      after: batch.after,
      lastContact: received,
      phase,
      gap,
    })
  }
}

// The listener belongs to the signed-in page, never the settings panel.
// Queue other tabs behind an exclusive Web Lock so one tab displays the
// notification and the next inherits its acknowledged position on close.
export function useDirect(home: Ref<Home | undefined>) {
  if (nativeAndroid) return
  const suspended = ref(false)
  watch(
    () => home.value?.device,
    (owner, _, cleanup) => {
      device.value = owner && ['owner', 'operator'].includes(owner.role) ? owner.id : ''
      sync()
      if (!device.value) return
      function storage(e: StorageEvent) {
        if (e.key === retryKey(device.value) && e.newValue) restart.value++
        if (
          !e.key ||
          e.key === 'tl.device' ||
          e.key === reviewedKey(device.value) ||
          e.key === setting(device.value) ||
          e.key === checkpoint(device.value)
        )
          sync()
      }
      function suspend() {
        suspended.value = true
      }
      function resume() {
        sync()
        suspended.value = false
      }
      function visible() {
        if (document.hidden || suspended.value || !directEnabled.value || !directAvailable.value)
          return
        sync()
        const { phase, lastContact } = directStatus.value
        if (
          (phase === 'permission' && Notification.permission === 'granted') ||
          (phase === 'online' &&
            (Notification.permission !== 'granted' ||
              !lastContact ||
              Date.now() - lastContact > staleAfter)) ||
          phase === 'worker' ||
          phase === 'reconnecting'
        )
          restart.value++
      }
      window.addEventListener('storage', storage)
      window.addEventListener('pagehide', suspend)
      window.addEventListener('pageshow', resume)
      document.addEventListener('freeze', suspend)
      document.addEventListener('resume', resume)
      document.addEventListener('visibilitychange', visible)
      cleanup(() => {
        window.removeEventListener('storage', storage)
        window.removeEventListener('pagehide', suspend)
        window.removeEventListener('pageshow', resume)
        document.removeEventListener('freeze', suspend)
        document.removeEventListener('resume', resume)
        document.removeEventListener('visibilitychange', visible)
      })
    },
    { immediate: true },
  )
  watch(
    [device, session, suspended, restart],
    ([id, generation, paused], _, cleanup) => {
      if (!id || !generation || paused || !directAvailable.value) return
      let controller: AbortController | undefined
      const stop = () => {
        controller?.abort()
        controller = undefined
      }
      function offline() {
        stop()
        directStatus.value = { ...directStatus.value, phase: 'reconnecting' }
        // A LAN agent may still be reachable without internet access.
        start()
      }
      function online() {
        if (directStatus.value.phase === 'reconnecting') {
          stop()
          start()
        }
      }
      function start() {
        if (controller) return
        controller = new AbortController()
        const { signal } = controller
        void navigator.locks
          .request(setting(id), { signal }, () => {
            // Release the lock on freeze even if a browser API never settles.
            // receive() guards late replies and cursor writes with this signal.
            if (signal.aborted) return
            return Promise.race([
              receive(id, generation, signal),
              new Promise<void>((resolve) =>
                signal.addEventListener('abort', () => resolve(), { once: true }),
              ),
            ])
          })
          .catch(() => {
            if (!signal.aborted) directStatus.value = { phase: 'storage' }
          })
      }
      start()
      window.addEventListener('offline', offline)
      window.addEventListener('online', online)
      cleanup(() => {
        stop()
        window.removeEventListener('offline', offline)
        window.removeEventListener('online', online)
      })
    },
    { flush: 'sync' },
  )
}
