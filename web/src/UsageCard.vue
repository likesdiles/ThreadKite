<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { Bell, RefreshCw } from '@lucide/vue'
import { call, nativeAndroid } from './api'

const emit = defineEmits<{ refresh: [] }>()
const labels = {
  chatgpt: 'ChatGPT 账号已登录',
  apiKey: 'API Key',
  provider: '电脑端供应商配置',
  required: '需要在电脑端登录',
  unknown: '暂时无法确认',
  loading: '正在检查…',
}
type Limit = { remaining: number; reset?: number }
type Usage = {
  mode: keyof typeof labels
  five?: Limit
  week?: Limit
  credits?: string
  plan?: string
  allowed?: boolean
  checked?: number
}
const windows = [
  { key: 'five', label: '5 小时额度' },
  { key: 'week', label: '每周额度' },
] as const
const usage = ref<Usage>({ mode: 'loading' })
const alerts = ref(false)
const busy = ref(false)
const saving = ref(false)
const error = ref('')
const now = ref(Date.now())
const legacy = nativeAndroid && !/ThreadlineAndroid\/(?:[2-9]|\d{2,})\b/.test(navigator.userAgent)
let timer: number | undefined
let request: AbortController | undefined
let disposed = false

function stamp(value: number, date = false) {
  const d = new Date(value * 1000)
  const two = (n: number) => String(n).padStart(2, '0')
  return (date ? (d.getMonth() + 1) + ' 月 ' + d.getDate() + ' 日 ' : '') +
    two(d.getHours()) + ':' + two(d.getMinutes())
}
function reset(value?: number) {
  if (!value) return '重置时间暂未提供'
  const mins = Math.ceil((value * 1000 - now.value) / 60000)
  if (mins <= 0) return '已到重置时间，等待官方更新'
  const duration = mins < 60 ? mins + ' 分钟' :
    mins < 1440 ? Math.floor(mins / 60) + ' 小时' + (mins % 60 ? ' ' + mins % 60 + ' 分' : '') :
    Math.floor(mins / 1440) + ' 天' + (Math.floor(mins / 60) % 24 ? ' ' + Math.floor(mins / 60) % 24 + ' 小时' : '')
  return duration + '后重置 · ' + stamp(value, true)
}
function schedule() {
  window.clearTimeout(timer)
  if (!disposed && !document.hidden && (usage.value.mode === 'chatgpt' || usage.value.mode === 'unknown' || alerts.value)) {
    timer = window.setTimeout(() => refresh(), 30000)
  }
}
async function refresh(manual = false) {
  if (busy.value || saving.value || disposed) return
  if (manual) emit('refresh')
  busy.value = true
  const controller = (request = new AbortController())
  try {
    const res = await call<{ usage: Usage; alerts: boolean }>('codex.usage', {}, controller.signal)
    if (controller.signal.aborted) return
    usage.value = res.usage
    alerts.value = res.alerts
    now.value = Date.now()
    error.value = ''
  } catch {
    if (!controller.signal.aborted) usage.value = { mode: 'unknown' }
  } finally {
    if (request === controller) {
      busy.value = false
      schedule()
    }
  }
}
async function toggle() {
  if (saving.value || busy.value) return
  saving.value = true
  window.clearTimeout(timer)
  error.value = ''
  try {
    alerts.value = await call<boolean>('codex.usage.alerts', { enabled: !alerts.value })
  } catch {
    error.value = '未确认保存，请刷新查看设备设置。'
  } finally {
    saving.value = false
    if (!document.hidden && usage.value.mode === 'loading') void refresh()
    else schedule()
  }
}
function visibility() {
  if (!document.hidden) {
    void refresh()
    return
  }
  window.clearTimeout(timer)
  request?.abort()
  request = undefined
  busy.value = false
  usage.value = { mode: 'loading' }
}
onMounted(() => {
  document.addEventListener('visibilitychange', visibility)
  if (!document.hidden) void refresh()
})
onUnmounted(() => {
  disposed = true
  request?.abort()
  window.clearTimeout(timer)
  document.removeEventListener('visibilitychange', visibility)
})
</script>

<template>
  <div class="quota-card">
    <div class="account-check">
      <div aria-live="polite">
        <small>Codex 默认认证</small>
        <strong>{{ labels[usage.mode] }}<em v-if="usage.plan">{{ usage.plan }}</em></strong>
        <small v-if="usage.mode === 'required'">在电脑端完成登录后刷新即可，无需重新配对。</small>
        <small v-else-if="usage.mode === 'unknown'">请在电脑端核对登录状态，仍可尝试原操作。</small>
      </div>
      <button aria-label="刷新认证状态" :disabled="busy || saving" @click="refresh(true)">
        <RefreshCw />
      </button>
    </div>
    <div v-if="usage.mode === 'chatgpt'" class="usage" aria-label="Codex 账号额度">
      <small v-if="!usage.checked" role="status">暂时无法读取官方额度，请稍后刷新。</small>
      <template v-else>
        <div v-for="{ key, label } in windows" :key="key" class="limit">
          <div class="line">
            <b>{{ label }}</b>
            <strong v-if="usage[key]" :class="{ low: usage[key].remaining <= 20 }">
              剩余 {{ usage[key].remaining }}%
            </strong>
            <small v-else>暂未提供</small>
          </div>
          <template v-if="usage[key]">
            <div class="meter" role="progressbar" :aria-label="label + '剩余'"
              :aria-valuenow="usage[key].remaining" aria-valuemin="0" aria-valuemax="100">
              <div :class="{ low: usage[key].remaining <= 20 }"
                :style="{ width: usage[key].remaining + '%' }"></div>
            </div>
            <small>{{ reset(usage[key].reset) }}</small>
          </template>
        </div>
        <small v-if="usage.allowed === false" class="low">官方当前未允许使用套餐内额度。</small>
        <div class="line">
          <small>{{ usage.credits ? '额外积分 ' + usage.credits : '账号共享额度' }}</small>
          <small>{{ stamp(usage.checked) }} 更新</small>
        </div>
      </template>
    </div>
    <div v-if="usage.mode === 'chatgpt' || alerts" class="alert">
      <small v-if="legacy && !alerts">升级安卓客户端至 0.3.1 后可开启后台额度提醒。</small>
      <template v-else>
        <button role="switch" :aria-checked="alerts" :disabled="saving || busy" @click="toggle">
          <Bell />本机额度提醒<i></i>
        </button>
        <small v-if="error" role="alert">{{ error }}</small>
        <small v-else-if="alerts && usage.mode !== 'chatgpt'">已暂停，电脑端恢复 ChatGPT 登录后继续。</small>
        <small v-else-if="alerts">{{ nativeAndroid ? '请保持安卓后台连接开启。' : '请在「设备与通知」启用直连或浏览器推送。' }}</small>
        <small v-else>剩余降至 20%、10% 或官方确认恢复时提醒。</small>
      </template>
    </div>
  </div>
</template>

<style scoped>
.quota-card {
  margin: 10px 0;
  border-radius: 16px;
  background: var(--soft);
  font-size: 14px;
  font-variant-numeric: tabular-nums;
  line-height: 1.45;
}
.account-check { margin: 0 }
em {
  font-size: 12px;
  font-style: normal;
  padding: 2px 7px;
  margin-left: 7px;
  background: var(--wash);
  color: var(--link);
  border-radius: 6px;
}
small { color: var(--sub); font-size: 12px; display: block }
.usage, .alert { margin: 0 15px; border-top: 1px solid var(--line); padding: 12px 0 }
.limit { margin-bottom: 13px }
.line { display: flex; align-items: baseline; justify-content: space-between; gap: 5px; flex-wrap: wrap }
strong { font-weight: 600 }
.limit strong { color: var(--ok) }
.meter { background: var(--line); margin: 7px 0; border-radius: 8px; overflow: hidden }
.meter > div { height: 6px; background: currentColor; color: var(--ok); border-radius: inherit }
.quota-card .low { color: #b1490b }
.alert { padding-top: 0 }
.alert button { width: 100%; font-weight: 500 }
.alert svg { width: 16px }
.alert i {
  margin-left: auto;
  width: 36px;
  height: 22px;
  border-radius: 14px;
  background: var(--sub);
  padding: 3px;
}
.alert i::before { display: block; content: ''; height: 16px; width: 16px; background: white; border-radius: 50% }
[aria-checked="true"] i { background: var(--indigo) }
[aria-checked="true"] i::before { margin-left: auto }
@media (prefers-color-scheme: dark) {
  .quota-card .low { color: #ffb079 }
}
</style>
