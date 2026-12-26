<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { Bell, Copy, RefreshCw, Smartphone } from '@lucide/vue'
import { call } from './api'
import DirectSettings from './DirectSettings.vue'
import { directAvailable, directEnabled, randomId } from './direct'

const props = defineProps<{ publicKey: string }>()
const android = /Android/i.test(navigator.userAgent)
const desktopChrome =
  !android && /Chrome\//.test(navigator.userAgent) && !/Edg\//.test(navigator.userAgent)
const appleMobile =
  !android &&
  (/iP(hone|ad|od)/i.test(navigator.userAgent) ||
    (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1))
const standalone =
  window.matchMedia('(display-mode: standalone)').matches ||
  (navigator as Navigator & { standalone?: boolean }).standalone === true
const site = location.origin + '/'
const guidance = {
  checking: '正在检查本机通知能力…',
  disabled: '当前仅有页面内提醒。机主可在 Mac 菜单栏的「设置通知联系人」中启用系统推送。',
  insecure: '请通过受信任的 HTTPS 地址打开本站。',
  install:
    '请在 iOS 或 iPadOS 16.4 及以上系统中，用 Safari 打开本站，点「分享 → 添加到主屏幕」，再从主屏幕图标打开并授权。',
  unsupported: '当前浏览器不支持后台推送。网页打开并保持连接时，仍会显示审批和任务状态。',
  blocked: android
    ? '通知权限已关闭。请在手机「设置 → 通知」中允许浏览器发送通知，并检查浏览器对本站的通知权限。'
    : '通知权限已关闭。请在系统和浏览器设置中允许本站发送通知。',
  worker: '通知服务尚未就绪。请刷新页面后重试，或检查浏览器是否限制了本站的后台服务。',
  disconnected: '暂时无法确认电脑上的订阅状态。请检查连接后重新检测。',
  unreadable: '浏览器未能读取本站的订阅状态。请重新检测。',
  available: '允许通知后，可在锁屏时接收审批和任务结束提醒。',
  enabled: '已订阅。先测试本机能否显示通知，再测试从电脑发来的推送。请在通知栏确认结果。',
}
type State = keyof typeof guidance
const state = ref<State>('checking')
const message = ref('')
const localResult = ref('')
const remoteResult = ref('')
let pendingTest = ''
let timerID: number | undefined
let registration: ServiceWorkerRegistration | undefined
const busy = ref(false)
let manager: PushManager | undefined
const granted = ref(false)
const progress = ref('')
let expired = false
let disposed = false
const stages = {
  permission: [
    '等待通知授权，请查看地址栏旁的权限提示…',
    '等待通知授权超时，请在本站设置中检查通知权限。',
  ],
  read: ['正在读取浏览器订阅…', '读取浏览器订阅超时，请刷新页面后重试。'],
  remove: ['正在移除浏览器的旧订阅…', '移除旧订阅超时，请检查浏览器网络后重试。'],
  register: [
    '通知权限已允许，正在向浏览器推送服务注册…',
    '推送注册超时，尚未向 ThreadKite 提交订阅。',
  ],
}
const registrationHint = desktopChrome
  ? '请检查这台电脑能否访问 Google 推送注册服务。可换网络后重试。'
  : '请检查网络，或换用支持后台推送的浏览器。'

// Browser Push APIs have no abort signal. Bound each wait independently.
// A late browser result can be reused on retry but must never trigger a late save.
class PushTimeout extends Error {}
async function waitFor<T>(step: keyof typeof stages, request: Promise<T>): Promise<T> {
  progress.value = stages[step][0]
  let timeout: number | undefined
  try {
    const result = await Promise.race([
      request,
      new Promise<never>((_, reject) => {
        timeout = window.setTimeout(
          () =>
            reject(
              new PushTimeout(stages[step][1] + (step === 'register' ? registrationHint : '')),
            ),
          step === 'permission' ? 30000 : 15000,
        )
      }),
    ])
    if (disposed) throw Error('closed')
    return result
  } finally {
    clearTimeout(timeout)
    progress.value = ''
  }
}

// Check the actual registration. Some Android browsers have no global
// PushManager constructor even when the registration can subscribe.
async function inspect(): Promise<State> {
  if (!props.publicKey) return 'disabled'
  if (!window.isSecureContext) return 'insecure'
  if (appleMobile && !standalone) return 'install'
  if (
    !window.Notification ||
    typeof Notification.requestPermission !== 'function' ||
    !navigator.serviceWorker?.ready
  )
    return 'unsupported'
  let timer: number | undefined
  try {
    const reg = await Promise.race([
      navigator.serviceWorker.ready,
      new Promise<undefined>((resolve) => {
        timer = window.setTimeout(resolve, 4000)
      }),
    ])
    if (!reg?.active) return 'worker'
    if (
      typeof reg.showNotification !== 'function' ||
      typeof reg.pushManager?.subscribe !== 'function' ||
      typeof reg.pushManager.getSubscription !== 'function'
    )
      return 'unsupported'
    registration = reg
    manager = reg.pushManager
    granted.value = Notification.permission === 'granted'
    if (Notification.permission === 'denied') return 'blocked'
    if (granted.value) {
      if (directAvailable.value && !android && !appleMobile) {
        // A stalled PushManager must not delay direct setup for a device
        // with no saved Web Push subscription.
        try {
          progress.value = '正在核对电脑上的订阅…'
          if (!(await call<boolean>('push.active'))) return 'available'
        } catch {
          return 'disconnected'
        }
      }
      const subscription = await waitFor('read', manager.getSubscription())
      if (subscription) {
        try {
          progress.value = '正在核对电脑上的订阅…'
          if (await call<boolean>('push.status', { subscription })) return 'enabled'
        } catch {
          return 'disconnected'
        }
      }
    }
    return 'available'
  } finally {
    clearTimeout(timer)
  }
}

async function run(action: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  message.value = ''
  try {
    await action()
  } catch (e) {
    const name = (e as Error)?.name
    if (e instanceof PushTimeout) {
      if (state.value === 'checking') state.value = 'unreadable'
      message.value = e.message
    } else if (name === 'NotSupportedError') state.value = 'unsupported'
    else if (window.Notification?.permission === 'denied') state.value = 'blocked'
    else if (state.value === 'checking') state.value = 'worker'
    else if (name === 'NotAllowedError') message.value = '浏览器未允许订阅，请检查本站的通知权限。'
    else message.value = '未能确认操作结果，请检查网络和电脑连接后重试。'
  } finally {
    progress.value = ''
    busy.value = false
  }
}
function check() {
  void run(async () => {
    state.value = 'checking'
    manager = undefined
    granted.value = false
    state.value = await inspect()
  })
}
function toggle() {
  void run(async () => {
    if (!manager) return
    clearTest()
    remoteResult.value = localResult.value = ''
    if (state.value === 'enabled') {
      progress.value = '正在停用电脑上的推送…'
      await call('subscribe', { subscription: null })
      state.value = 'available'
      const sub = await waitFor('read', manager.getSubscription())
      if (sub) await waitFor('remove', sub.unsubscribe())
      return
    }
    // Ask only from a direct tap, before any asynchronous network work.
    const permission =
      Notification.permission === 'default'
        ? await waitFor('permission', Notification.requestPermission())
        : Notification.permission
    granted.value = permission === 'granted'
    if (permission === 'denied') {
      state.value = 'blocked'
      return
    }
    if (permission !== 'granted') {
      message.value = '尚未授权，仍可使用页面内提醒。'
      return
    }
    const key = Uint8Array.from(atob(props.publicKey.replace(/-/g, '+').replace(/_/g, '/')), (c) =>
      c.charCodeAt(0),
    )
    let subscription = await waitFor('read', manager.getSubscription())
    // A timed-out registration or relay failure can leave a valid subscription.
    // Only rotate an expired subscription or one issued to another VAPID key.
    const existingKey = subscription?.options?.applicationServerKey
    if (
      subscription &&
      (expired ||
        !existingKey ||
        existingKey.byteLength !== key.length ||
        !new Uint8Array(existingKey).every((value, i) => value === key[i]))
    ) {
      await waitFor('remove', subscription.unsubscribe())
      subscription = null
    }
    if (!subscription) {
      try {
        subscription = await waitFor(
          'register',
          manager.subscribe({ userVisibleOnly: true, applicationServerKey: key }),
        )
        expired = false
      } catch (e) {
        if (
          e instanceof PushTimeout ||
          ['NotSupportedError', 'NotAllowedError'].includes((e as Error)?.name)
        )
          throw e
        message.value = '浏览器推送注册失败，尚未向 ThreadKite 提交订阅。' + registrationHint
        return
      }
    }
    try {
      progress.value = '浏览器订阅已就绪，正在保存到电脑…'
      await call('subscribe', { subscription })
    } catch (e) {
      message.value =
        (e as Error)?.message === 'unavailable'
          ? '电脑未接受此浏览器的推送订阅。可尝试其他浏览器。'
          : '未能确认电脑已保存订阅。请检查连接后重试。'
      return
    }
    if (disposed) return
    state.value = await inspect()
    if (state.value === 'available') message.value = '电脑与浏览器的订阅未匹配，请重新开启。'
  })
}
function testLocal() {
  void run(async () => {
    if (!registration) return
    const options = {
      body: '本机显示测试 · 这条提醒由浏览器直接发出',
      tag: 'threadline-local-test',
      renotify: true,
    }
    try {
      await registration.showNotification('ThreadKite', options)
      localResult.value =
        '浏览器已请求显示本机通知。若通知栏没有提醒，请检查系统中浏览器的通知权限及本站通知类别。'
    } catch {
      localResult.value = '本机显示失败。请检查系统和本站的通知权限，允许后刷新页面。'
    }
  })
}
function clearTest() {
  pendingTest = ''
  clearTimeout(timerID)
}
function receipt(event: MessageEvent) {
  const data = event.data
  if (
    !pendingTest ||
    event.origin !== location.origin ||
    (event.source as ServiceWorker | null)?.scriptURL !== site + 'sw.js' ||
    data?.type !== 'threadline-test' ||
    data.testId !== pendingTest ||
    typeof data.displayed !== 'boolean'
  )
    return
  clearTest()
  const label = '远程测试 ' + data.testId.slice(-4)
  if (!data.displayed)
    remoteResult.value = label + ' 已到达浏览器，但显示失败。请检查系统和本站的通知权限。'
  else if (data.listed === true)
    remoteResult.value =
      label + ' 已出现在浏览器的通知列表。请下拉通知栏，展开浏览器的通知组，核对编号。'
  else if (data.listed === false)
    remoteResult.value =
      label + ' 已到达浏览器，但在活动通知列表中未找到。请检查浏览器的通知类别和系统限制。'
  else remoteResult.value = label + ' 已到达浏览器，无法读取活动通知列表。请在通知栏核对。'
}
function testPush() {
  void run(async () => {
    clearTest()
    remoteResult.value = ''
    if (!manager) return
    const subscription = await waitFor('read', manager.getSubscription())
    const testId = randomId()
    pendingTest = testId
    remoteResult.value = '正在请求电脑发送测试通知…'
    let result: string
    try {
      result = subscription ? await call<string>('push.test', { subscription, testId }) : 'expired'
    } catch {
      if (pendingTest === testId) remoteResult.value = '无法确认电脑是否发出测试通知。请检查连接。'
      return
    }
    // The browser can report the push before the relay returns the HTTP result.
    if (pendingTest !== testId) return
    if (result === 'accepted') {
      remoteResult.value = '推送服务已受理。请保持此页打开，等待浏览器回执…'
      timerID = window.setTimeout(() => {
        if (pendingTest !== testId) return
        const google =
          subscription && new URL(subscription.endpoint).hostname === 'fcm.googleapis.com'
        remoteResult.value =
          '15 秒内未收到浏览器回执，消息可能延迟。' +
          (google && android
            ? '若本机测试正常，请检查 Google Play 服务、后台联网和 Google 推送连接。'
            : '若本机测试正常，请检查浏览器的后台联网和推送连接。')
      }, 15000)
      return
    }
    clearTest()
    remoteResult.value = ''
    if (result === 'expired') {
      expired = true
      state.value = 'available'
      message.value = '订阅已失效，请重新开启通知。'
    } else {
      message.value = '发送失败，请检查电脑网络和推送配置。'
    }
  })
}
async function copySite() {
  try {
    // Never copy a pairing fragment, project or thread from the current URL.
    await navigator.clipboard.writeText(site)
    message.value = '已复制站点地址，不含配对信息。'
  } catch {
    message.value = '请长按复制站点地址 ' + site
  }
}
function recheck() {
  if (!document.hidden && !directEnabled.value && state.value === 'blocked') check()
}
watch(directEnabled, (enabled) => {
  clearTest()
  if (!enabled) check()
})
onMounted(() => {
  if (!directEnabled.value) check()
  document.addEventListener('visibilitychange', recheck)
  navigator.serviceWorker?.addEventListener?.('message', receipt)
})
onUnmounted(() => {
  disposed = true
  clearTest()
  document.removeEventListener('visibilitychange', recheck)
  navigator.serviceWorker?.removeEventListener?.('message', receipt)
})
</script>

<template>
  <DirectSettings
    v-if="directAvailable && !android && !appleMobile"
    :web-enabled="state === 'enabled'"
    :checking="busy"
  />
  <template v-if="!directEnabled || !directAvailable || android || appleMobile">
    <h2>{{ directAvailable && !android && !appleMobile ? '浏览器推送' : '系统通知' }}</h2>
    <p class="note" aria-live="polite">
      {{
        progress ||
        (granted && state === 'available'
          ? '已允许通知，尚未完成推送订阅。可先测试本机显示。'
          : guidance[state])
      }}
    </p>
    <p v-if="message" role="status">{{ message }}</p>
    <template v-if="state === 'available' || state === 'enabled'">
      <button class="row" :disabled="busy" @click="toggle">
        <Bell /><span>{{ state === 'enabled' ? '停用' : '开启' }}审批与任务通知</span>
      </button>
      <template v-if="state === 'enabled'">
        <button class="row" :disabled="busy" @click="testPush">
          <Bell /><span>测试远程推送</span>
        </button>
        <p v-if="remoteResult" role="status">{{ remoteResult }}</p>
      </template>
    </template>
    <template v-else-if="state === 'unsupported'">
      <p class="note">
        需要锁屏提醒？可用{{
          android ? ' Chrome 或 Firefox ' : '其他支持推送的浏览器'
        }}打开本站，用电脑生成的新邀请配对，再开启通知。原配对可以保留。
      </p>
      <button class="row" @click="copySite"><Copy /><span>复制站点地址</span></button>
    </template>
    <button
      v-else-if="['blocked', 'worker', 'disconnected', 'unreadable'].includes(state)"
      class="row"
      :disabled="busy"
      @click="check"
    >
      <RefreshCw /><span>重新检测通知</span>
    </button>
    <template v-if="granted && !['blocked', 'unsupported'].includes(state)">
      <button class="row" :disabled="busy" @click="testLocal">
        <Smartphone /><span>测试本机显示</span>
      </button>
      <p v-if="localResult" role="status">{{ localResult }}</p>
    </template>
  </template>
</template>
