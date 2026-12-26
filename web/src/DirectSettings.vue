<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { Bell, Laptop, RefreshCw } from '@lucide/vue'
import { call } from './api'
import {
  directEnabled,
  directGap,
  directStatus,
  randomId,
  reconnectDirect,
  reviewDirectGap,
  setDirect,
  staleAfter,
} from './direct'

defineProps<{ webEnabled: boolean; checking: boolean }>()
const labels = {
  connecting: '正在连接电脑…',
  online: '已连接电脑',
  reconnecting: '连接中断，正在重连…',
  permission: '通知权限已关闭。请允许本站通知后重新连接。',
  display: '已连接，浏览器显示通知失败',
  worker: '浏览器通知服务尚未就绪，请重新连接。',
  denied: '无法验证当前配对，请检查设备授权和系统时间。',
  storage: '浏览器无法保存连接状态，请检查站点权限。',
  stale: '电脑长时间未响应，请重新连接。',
}
const stale = ref(false)
const phase = computed(() =>
  stale.value && ['online', 'display'].includes(directStatus.value.phase)
    ? 'stale'
    : directStatus.value.phase,
)
const contact = computed(() =>
  directStatus.value.lastContact
    ? new Date(directStatus.value.lastContact).toLocaleTimeString('zh-CN', { hour12: false })
    : '',
)
watch(
  () => directStatus.value.lastContact,
  (at, _, cleanup) => {
    const remaining = at ? at + staleAfter - Date.now() : 0
    stale.value = remaining <= 0
    if (remaining > 0) {
      const timer = window.setTimeout(() => (stale.value = true), remaining)
      cleanup(() => clearTimeout(timer))
    }
  },
  { immediate: true },
)
const message = ref('')
const busy = ref(false)
const testId = ref('')
let timer: number | undefined
let closed = false
let sentAt = 0
function reset() {
  clearTimeout(timer)
  testId.value = ''
}
watch(
  () => directStatus.value.testId,
  (id) => {
    if (!id || id !== testId.value) return
    reset()
    const { testReceived, testListed, testFailed } = directStatus.value
    const elapsed = testReceived ? testReceived - sentAt : -1
    const timing = elapsed >= 0 ? '往返 ' + elapsed + ' 毫秒。' : ''
    let result = '已请求显示，请核对系统通知。'
    if (testFailed) result = '浏览器显示失败，请检查通知权限。'
    else if (testListed === true) result = '浏览器通知列表中已找到此编号，请核对系统通知。'
    else if (testListed === false)
      result = '浏览器通知列表中未找到此编号，请检查通知设置和勿扰模式。'
    message.value = '直连测试 ' + id.slice(-4) + ' 已收到。' + timing + result
  },
)
watch(directEnabled, () => {
  reset()
  message.value = ''
})
onUnmounted(() => {
  closed = true
  reset()
})
async function toggle() {
  message.value = ''
  busy.value = true
  let deadline: number | undefined
  try {
    if (directEnabled.value) return setDirect(false)
    let permission = Notification.permission
    if (permission === 'default') {
      message.value = '等待通知授权，请查看地址栏旁的权限提示…'
      permission = await Promise.race([
        Notification.requestPermission(),
        new Promise<NotificationPermission>((resolve) => {
          deadline = window.setTimeout(() => resolve('default'), 30000)
        }),
      ])
    }
    if (closed || directEnabled.value) return
    if (permission !== 'granted') {
      message.value = '请在浏览器地址栏旁的站点设置里允许通知。'
      return
    }
    setDirect(true)
  } catch {
    message.value = '无法切换直连通知，请检查本站的通知和存储权限。'
  } finally {
    clearTimeout(deadline)
    busy.value = false
  }
}
async function test() {
  const id = randomId()
  sentAt = Date.now()
  testId.value = id
  message.value = '正在等待电脑返回直连测试…'
  timer = window.setTimeout(() => {
    if (testId.value === id) {
      reset()
      message.value = '15 秒内没有确认显示，请检查连接和系统通知权限。'
    }
  }, 15000)
  try {
    await call('native.test', { testId: id })
  } catch {
    if (testId.value === id) {
      reset()
      message.value = '无法确认测试请求是否送达电脑，请检查连接。'
    }
  }
}
function reconnect() {
  reset()
  message.value = ''
  try {
    reconnectDirect()
  } catch {
    message.value = labels.storage
  }
}
function review() {
  try {
    reviewDirectGap()
  } catch {
    message.value = labels.storage
  }
}
</script>
<template>
  <h2>直连通知</h2>
  <p class="note">
    通过本站接收审批、提问和任务结果，无需 Google 服务。请保留至少一个可运行的 ThreadKite 标签页。
  </p>
  <template v-if="directEnabled">
    <div class="health">
      <div>
        <strong role="status" :class="{ live: phase === 'online' }">{{ labels[phase] }}</strong>
        <small v-if="contact">上次响应 {{ contact }}</small>
      </div>
      <button :disabled="phase === 'connecting'" @click="reconnect"><RefreshCw />重新连接</button>
    </div>
    <div v-if="directGap" class="gap-note">
      <p class="note">断线期间可能有遗漏，请核对会话中的最新状态。</p>
      <button @click="review">已核对</button>
    </div>
    <button
      class="row"
      :disabled="!!testId || !['online', 'display'].includes(phase)"
      @click="test"
    >
      <Laptop /><span>测试直连通知</span>
    </button>
  </template>
  <p v-else-if="webEnabled" class="note">请先停用下方的浏览器推送，避免重复提醒。</p>
  <button
    class="row"
    :disabled="busy || (!directEnabled && (webEnabled || checking))"
    @click="toggle"
  >
    <Bell /><span>{{ directEnabled ? '停用直连通知' : '开启直连通知' }}</span>
  </button>
  <p v-if="message" role="status">{{ message }}</p>
</template>
<style scoped>
.health {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  background: var(--soft);
  border-radius: 14px;
  padding: 12px 14px;
  margin: 14px 0 4px;
}
.health strong {
  display: flex;
  align-items: center;
  gap: 9px;
  font-size: 14px;
  font-weight: 550;
  color: var(--ink);
}
.health strong::before {
  content: '';
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--sub);
  flex: none;
}
.health .live::before {
  background: var(--ok);
}
.health small {
  display: block;
  margin: 4px 0 0 17px;
  color: var(--sub);
  font-variant-numeric: tabular-nums;
}
.gap-note {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-right: 14px;
}
.gap-note button,
.health button {
  font-size: 14px;
  flex: none;
  color: var(--link);
  gap: 6px;
}
.health svg {
  width: 16px;
  height: 16px;
}
</style>
