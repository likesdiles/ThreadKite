<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Plus, RefreshCw, Send, Trash2, Pencil, Check, ChevronDown, History } from '@lucide/vue'
import { call } from './api'
import LiveRegion from './LiveRegion.vue'

const events: Record<string, string> = {
  approval: '待审批',
  question: '待回答',
  failed: '任务失败',
  done: '任务结束',
  quota: '额度不足',
}
interface Provider {
  name: string
  target?: string
  secret?: string
  optional?: boolean
  hint: string
}
const providers: Record<string, Provider> = {
  feishu: {
    name: '飞书机器人',
    target: '机器人 Webhook 地址',
    secret: '签名密钥',
    optional: true,
    hint: '在飞书群中添加自定义机器人。启用签名校验后，请一并填写密钥。',
  },
  pushplus: {
    name: '微信 · PushPlus',
    secret: 'PushPlus Token',
    hint: '在 PushPlus 绑定微信，粘贴一对一推送 Token。建议只选审批和失败，减少限流。',
  },
  serverchan: {
    name: '微信 · Server 酱',
    secret: 'SCT SendKey',
    hint: '使用 Server 酱 Turbo 的 SCT 开头 SendKey，先在服务端绑定接收方式。',
  },
  wecom: {
    name: '企业微信群机器人',
    target: '机器人 Webhook 地址',
    hint: '从群机器人复制完整地址，保留链接中的 key 参数。',
  },
  dingtalk: {
    name: '钉钉机器人',
    target: '机器人 Webhook 地址',
    secret: '加签密钥',
    optional: true,
    hint: '使用自定义机器人。如启用关键词校验，请把关键词更新为 ThreadKite。',
  },
  ntfy: {
    name: 'ntfy',
    target: '主题地址',
    secret: '访问令牌',
    optional: true,
    hint: '先订阅同一主题。填写如 https://ntfy.example.com/topic 的完整地址，建议开启访问控制。',
  },
  gotify: {
    name: 'Gotify',
    target: '服务器根地址',
    secret: '应用 Token',
    hint: '从应用设置复制 Token。服务器地址无需附加 /message。',
  },
  bark: {
    name: 'Bark',
    secret: 'Device Key',
    hint: '填入 iPhone 的设备密钥，通过 api.day.app 发送。',
  },
  telegram: {
    name: 'Telegram Bot',
    target: 'Chat ID 或 @频道名',
    secret: 'Bot Token',
    hint: '先与机器人开始对话，并确认工作电脑可访问 Telegram。',
  },
  smtp: {
    name: '邮件 · SMTP',
    target: 'SMTP 主机名',
    secret: '邮箱授权码',
    hint: '使用支持 TLS 的 465 端口。主机名示例为 smtp.qq.com，登录账号使用发件邮箱。',
  },
  webhook: {
    name: '自定义 Webhook',
    target: 'HTTPS 接收地址',
    secret: 'Bearer Token',
    optional: true,
    hint: 'POST 发送 JSON，包含 event、title、message。仅支持公网 HTTPS 443 端口，不跟随重定向。',
  },
}
interface Channel {
  id: string
  version: string
  name: string
  provider: string
  events: string[]
  enabled: boolean
  fallback?: boolean
  at?: number
  event?: string
  result?: string
  pending?: number
  resumeAt?: number
  sending?: string
}
interface Receipt {
  at: number
  event: string
  result: string
  elapsed: number
  skipped?: number
  first?: string
}
interface ChannelResponse {
  channels: Channel[]
  hostChannels?: boolean
  receipts?: Receipt[]
  issue?: string
  testResult?: string
}
const messages: Record<string, string> = {
  accepted: '服务已受理，请在接收端确认',
  overflow: '服务已受理，队列曾满，部分早前提醒已跳过',
  network: '电脑无法连接服务，请检查网络',
  timeout: '等待服务超时，送达情况未知',
  dns: '电脑无法解析服务域名',
  tls: '证书验证失败，请检查域名和证书',
  blocked: '检测到受限或混合网络地址，已停止发送。请检查工作电脑的 DNS 设置。',
  fakeip: '代理返回了 Fake-IP。请在工作电脑的代理设置中将接收域名加入 Fake-IP 排除列表。',
  fakeip_dns: '检测到 Fake-IP，备用解析失败。请检查工作电脑能否连接阿里公共 DNS，或将通知域名加入 Fake-IP 排除列表。',
  response: '未识别服务回执，请核对接入地址',
  rejected: '服务拒绝请求，请核对权限和凭据',
  smtp: '邮件服务未确认接收',
  auth: '邮箱登录失败，请检查授权码和 SMTP 设置',
  mailbox: '邮件地址未被接受，请检查发件和收件邮箱',
  fields: '请填写名称并选择至少一个事件。',
  destination: '请检查地址和凭据格式。使用完整的公网 HTTPS 地址，邮件使用主机名。',
  changed: '渠道已被其他设备修改，请刷新后重试。',
  limit: '最多可以保存 12 条渠道。',
  wait: '请间隔 5 秒再测试。',
  cooldown: '渠道正在等待恢复，请稍后再测试。',
  expired: '排队超过两分钟，已跳过',
}
function describe(code: string) {
  if (code === 'http:401' || code === 'http:403')
    return 'HTTP ' + code.slice(5) + ' · 请核对凭据和发送权限'
  if (code.startsWith('http:5')) return 'HTTP ' + code.slice(5) + ' · 通知服务暂时不可用'
  if (code.startsWith('http:'))
    return (
      '请求失败 · HTTP ' +
      code.slice(5) +
      (code === 'http:429' ? '，服务限流，请降低频率' : '，请检查接收地址和权限')
    )
  if (code.startsWith('code:'))
    return '服务拒绝请求 · 错误码 ' + code.slice(5) + '，请核对凭据、权限和额度'
  return messages[code] || '未能确认发送结果'
}
const list = ref<Channel[]>([])
const hostChannels = ref(false)
const historyId = ref('')
const receipts = ref<Receipt[]>([])
const historyIssue = ref('')
const accepted = computed(() => receipts.value.filter((item) => item.result === 'accepted').length)
const skipped = computed(() => receipts.value.reduce((sum, item) => sum + (item.skipped || 0), 0))
let timer = 0,
  generation = 0
let poll: AbortController | undefined
function stopPolling() {
  generation++
  clearTimeout(timer)
  poll?.abort()
  poll = undefined
}
function applyResponse(res: ChannelResponse) {
  list.value = res.channels
  hostChannels.value = !!res.hostChannels
  if (!list.value.some((c) => c.id === historyId.value)) historyId.value = ''
  receipts.value = res.receipts || []
  historyIssue.value = ''
}
function schedule() {
  clearTimeout(timer)
  if (!historyId.value || busy.value || edit.value || document.hidden) return
  const active = list.value.find((c) => c.id === historyId.value)
  timer = window.setTimeout(
    refreshHistory,
    active?.pending || active?.sending || active?.resumeAt ? 2000 : 8000,
  )
}
async function refreshHistory() {
  stopPolling()
  if (!historyId.value || busy.value || edit.value || document.hidden) return
  const current = generation
  poll = new AbortController()
  try {
    const res = await call<ChannelResponse>(
      'channels.list',
      { historyId: historyId.value },
      poll.signal,
    )
    if (current === generation) applyResponse(res)
  } catch {
    if (current === generation) historyIssue.value = '未能更新，显示上次记录。正在重连…'
  } finally {
    if (current === generation) {
      poll = undefined
      schedule()
    }
  }
}
function toggleHistory(id: string) {
  historyId.value = historyId.value === id ? '' : id
  receipts.value = []
  historyIssue.value = historyId.value ? '正在读取发送记录…' : ''
  void refreshHistory()
}
function eventName(event: string) {
  return event === 'test' ? '测试' : events[event]
}
function duration(ms: number) {
  return ms < 1000 ? ms + ' 毫秒' : (ms / 1000).toFixed(1) + ' 秒'
}
const busy = ref(''),
  notice = ref(''),
  ready = ref(false)
const edit = ref<Channel>()
const replacing = ref(false)
const provider = computed(() => providers[edit.value?.provider || 'feishu'])
const empty = () => ({ target: '', secret: '', sender: '', recipient: '' })
const dest = ref(empty())
function reset() {
  edit.value = undefined
  dest.value = empty()
  replacing.value = false
  notice.value = ''
}
function begin(channel?: Channel) {
  stopPolling()
  historyId.value = ''
  receipts.value = []
  reset()
  edit.value = channel
    ? { ...channel, events: [...channel.events] }
    : {
        name: '',
        id: '',
        version: '',
        provider: 'feishu',
        enabled: true,
        events: Object.keys(events).filter(event => event !== 'quota'),
      }
}
function switchProvider() {
  dest.value = empty()
}
async function run(action: string, body: object = {}, name = '') {
  if (busy.value) return
  stopPolling()
  busy.value = action
  notice.value = action === 'test' ? '正在发送测试通知…' : ''
  try {
    const res = await call<ChannelResponse>('channels.' + action, {
      ...body,
      historyId: historyId.value,
    })
    if (res.issue) {
      notice.value = describe(res.issue)
      return
    }
    applyResponse(res)
    ready.value = true
    reset()
    if (action === 'test') notice.value = name + ' · ' + describe(res.testResult || '')
    else if (action === 'save') notice.value = '已保存，可单独发送测试通知。'
    else if (action === 'delete') notice.value = '渠道已删除。'
  } catch {
    notice.value = '无法确认电脑上的渠道状态，请检查连接后刷新。'
  } finally {
    busy.value = ''
    schedule()
  }
}
function save() {
  const c = edit.value
  if (!c) return
  const fields = !c.id || replacing.value ? dest.value : {}
  void run('save', { ...c, name: c.name.trim() || provider.value.name, ...fields })
}
function remove(c: Channel) {
  if (confirm('删除「' + c.name + '」及其接收凭据？')) void run('delete', c)
}
function time(at: number) {
  return new Date(at * 1000).toLocaleString('zh-CN', {
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}
onMounted(() => {
  document.addEventListener('visibilitychange', refreshHistory)
  void run('list')
})
onUnmounted(() => {
  stopPolling()
  historyId.value = ''
  document.removeEventListener('visibilitychange', refreshHistory)
})
</script>
<template>
  <section class="channels" aria-label="其他通知渠道">
    <div class="line">
      <h2>其他通知渠道</h2>
      <button v-if="!edit" aria-label="刷新通知渠道" :disabled="!!busy" @click="run('list')">
        <RefreshCw />
      </button>
    </div>
    <p class="note">
      由工作电脑直接发送，网页关闭后也能接收。只发事件类型，不含会话内容和报错原文。
    </p>
    <template v-if="!edit">
      <p v-if="hostChannels" class="note">
        渠道按站点保存在这台电脑上。撤销配对后仍会发送通知，如需停发请暂停或删除渠道。
      </p>
      <div v-for="c in list" :key="c.id" class="channel">
        <div class="line">
          <strong>{{ c.name }}</strong>
          <button
            role="switch"
            :aria-label="c.name + ' 通知'"
            :aria-checked="c.enabled"
            :disabled="!!busy"
            @click="run('save', { ...c, enabled: !c.enabled })"
          >
            <span class="toggle"></span>
          </button>
        </div>
        <small>{{ c.enabled ? '' : '已暂停 · ' }}{{ providers[c.provider].name }}</small>
        <small>{{ c.events.map((e) => events[e]).join('、') }}{{ c.fallback ? ' · 安卓优先' : '' }}</small>
        <p v-if="c.resumeAt || c.sending || c.pending" class="activity">
          <template v-if="c.resumeAt">等待恢复至 {{ time(c.resumeAt) }}</template>
          <template v-else-if="c.sending">正在发送 · {{ eventName(c.sending) }}</template>
          <span v-if="c.pending">排队 {{ c.pending }} 条</span>
        </p>
        <p
          v-if="historyId !== c.id && c.at && c.result"
          class="receipt"
          :class="{ ok: c.result === 'accepted' }"
        >
          {{ time(c.at) }} · {{ c.event === 'test' ? '测试' : events[c.event || ''] }} ·
          {{ describe(c.result) }}
        </p>
        <button
          type="button"
          class="history-toggle"
          :disabled="!!busy"
          :aria-expanded="historyId === c.id"
          @click="toggleHistory(c.id)"
        >
          <History />发送记录<ChevronDown />
        </button>
        <div v-if="historyId === c.id" class="delivery">
          <LiveRegion tag="small" :class="{ 'sr-only': !historyIssue && !!receipts.length }">
            {{ historyIssue || (!receipts.length ? '暂无记录，发送测试后可在这里查看结果。' : '') }}
          </LiveRegion>
          <template v-if="receipts.length">
            <div class="metrics">
              <span>最近 {{ receipts.length }} 条</span>
              <span class="ok">已受理 {{ accepted }}</span>
              <span v-if="receipts.length > accepted" class="problem"
                >未确认 {{ receipts.length - accepted }}</span
              >
              <span v-if="skipped">队列已满，另跳过 {{ skipped }} 条</span>
            </div>
            <ol tabindex="0" aria-label="最近发送记录">
              <li v-for="(r, i) in receipts" :key="i">
                <div class="line">
                  <b>{{ eventName(r.event) }}</b><time>{{ time(r.at) }}</time>
                </div>
                <div class="line">
                  <span :class="r.result === 'accepted' ? 'ok' : 'problem'">{{
                    r.result === 'accepted' ? '服务已受理' : describe(r.result)
                  }}</span>
                  <span class="elapsed">{{ duration(r.elapsed) }}</span>
                </div>
                <small v-if="r.first">已重试一次 · 首次 {{ describe(r.first) }}</small>
                <small v-if="r.skipped">此前排队已满，跳过 {{ r.skipped }} 条</small>
              </li>
            </ol>
            <small>耗时含排队和重试。实际展示请在接收端确认。</small>
          </template>
        </div>
        <div class="actions">
          <button :disabled="!!busy" @click="run('test', c, c.name)"><Send />发送测试</button>
          <button :disabled="!!busy" @click="begin(c)"><Pencil />编辑</button>
          <button :disabled="!!busy" :aria-label="'删除 ' + c.name" @click="remove(c)">
            <Trash2 />
          </button>
        </div>
      </div>
      <button class="row" v-if="ready && list.length < 12" :disabled="!!busy" @click="begin()">
        <Plus /><span
          >添加通知渠道<small v-if="!list.length">微信、飞书、ntfy、邮件、Webhook 等</small></span
        >
      </button>
    </template>
    <form v-else @submit.prevent="save" autocomplete="off">
      <label
        >渠道类型<select
          v-model="edit.provider"
          :disabled="!!edit.id || !!busy"
          @change="switchProvider"
        >
          <option v-for="(p, k) in providers" :key="k" :value="k">{{ p.name }}</option>
        </select></label
      >
      <label class="stack"
        >渠道名称<input v-model="edit.name" maxlength="32" :placeholder="provider.name"
      /></label>
      <label v-if="edit.id" class="change"
        ><input
          type="checkbox"
          v-model="replacing"
          @change="switchProvider"
        />更换接收地址与凭据</label
      >
      <div v-if="!edit.id || replacing" :key="edit.provider">
        <p class="note">{{ provider.hint }}</p>
        <small v-if="!['ntfy', 'gotify', 'smtp', 'webhook'].includes(edit.provider)">
          遇到代理 Fake-IP 时，会通过阿里公共 DNS 查询此服务的官方域名。查询不含密钥或通知内容。
        </small>
        <label v-if="provider.target" class="stack"
          >{{ provider.target
          }}<input
            v-model.trim="dest.target"
            type="text"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            required
            maxlength="2048"
        /></label>
        <template v-if="edit.provider === 'smtp'">
          <label class="stack"
            >发件邮箱<input type="email" v-model.trim="dest.sender" required
          /></label>
          <label class="stack"
            >收件邮箱<input type="email" v-model.trim="dest.recipient" required
          /></label>
        </template>
        <label v-if="provider.secret" class="stack"
          >{{ provider.secret }}{{ provider.optional ? '（可选）' : '' }}
          <input
            type="password"
            v-model.trim="dest.secret"
            autocomplete="new-password"
            :required="!provider.optional"
            maxlength="1024"
          />
        </label>
      </div>
      <fieldset>
        <legend>接收事件</legend>
        <div class="choices">
          <button
            v-for="(label, k) in events"
            :key="k"
            type="button"
            :aria-pressed="edit.events.includes(k)"
            @click="
              edit.events = edit.events.includes(k)
                ? edit.events.filter((e) => e !== k)
                : [...edit.events, k]
            "
          >
            <Check v-if="edit.events.includes(k)" />{{ label }}
          </button>
        </div>
      </fieldset>
      <label v-if="edit.events.includes('approval') || edit.events.includes('question')">
        <input type="checkbox" v-model="edit.fallback" /> 安卓优先，超时再发到此渠道
      </label>
      <p v-if="edit.fallback" class="note">
        机主手机可接收时，审批等 1 分钟，提问等 2 分钟。处理后取消补发。手机离线、任务失败或结束时按所选事件直接发送。
      </p>
      <p class="note">
        适用于这台电脑上的全部授权项目。凭据保存在电脑。
        <template v-if="hostChannels">撤销配对后渠道仍会发送通知。要停止发送，请暂停或删除渠道。</template>
        <template v-else>撤销创建渠道的设备时会一同删除渠道。</template>
      </p>
      <div class="actions">
        <button type="button" :disabled="!!busy" @click="reset">取消</button>
        <button class="primary" :disabled="!!busy || !edit.events.length">
          {{ busy ? '正在保存…' : edit.id ? '保存修改' : '保存并启用' }}
        </button>
      </div>
    </form>
    <p role="status" v-if="notice">{{ notice }}</p>
  </section>
</template>
<style scoped>
.channels {
  margin-top: 18px;
}
.line,
.actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.line h2 {
  margin: 0;
}
.line strong {
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: 15px;
}
.channels .note {
  margin: 0 0 10px;
}
.channels svg {
  width: 17px;
  height: 17px;
}
.channel,
form {
  padding: 10px 14px 6px;
  border-radius: 18px;
  border: 1px solid var(--line);
  margin: 10px 0;
}
.channel small,
.receipt {
  display: block;
  font-size: 13px;
  color: var(--sub);
  line-height: 1.6;
}
.receipt {
  margin: 8px 0;
  color: light-dark(#a13726, #ffaa99);
}
.ok {
  color: var(--ok);
}
.problem {
  color: #b85446;
  color: light-dark(#a13726, #ffaa99);
}
.history-toggle {
  width: 100%;
  justify-content: flex-start;
  color: var(--sub);
  font-size: 14px;
}
.history-toggle svg:last-child {
  margin-left: auto;
}
.history-toggle[aria-expanded='true'] svg:last-child {
  transform: rotate(180deg);
}
.delivery,
.activity {
  font-size: 13px;
  line-height: 1.6;
}
.delivery [role='status'] {
  font-size: 13px;
  margin: 0;
  color: var(--sub);
}
.activity,
.metrics {
  display: flex;
  gap: 4px 12px;
  flex-wrap: wrap;
  margin-top: 10px;
}
.activity {
  color: var(--link);
}
.metrics {
  margin-top: 0;
  font-weight: 500;
}
.delivery ol {
  list-style: none;
  padding: 0 12px;
  margin: 8px 0;
  background: var(--soft);
  border-radius: 12px;
  max-height: min(36vh, 300px);
  overflow-y: auto;
  overscroll-behavior: contain;
}
.delivery li {
  padding: 9px 0;
}
.delivery li + li {
  border-top: 1px solid var(--line);
}
.delivery time,
.elapsed {
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
  color: var(--sub);
  font-size: 12px;
}
.delivery .line {
  align-items: baseline;
}
.actions {
  margin-top: 4px;
  border-top: 1px solid var(--line);
  font-size: 14px;
  color: var(--link);
}
.actions button:last-child:not(.primary) {
  color: var(--sub);
}
.channel .actions button {
  background: transparent;
  font-size: 14px;
  font-weight: 500;
}
.channel .actions button:first-child {
  margin-right: auto;
}
.channel .actions button:nth-child(2) {
  padding: 0 8px;
}
.toggle {
  display: flex;
  width: 38px;
  height: 23px;
  border-radius: 16px;
  background: var(--sub);
  padding: 3px;
}
.toggle::before {
  content: '';
  width: 17px;
  border-radius: 50%;
  background: white;
}
[aria-checked='true'] .toggle {
  background: var(--ok);
  justify-content: flex-end;
}
form .stack {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 6px;
  border: none;
  font-size: 14px;
}
form .change {
  justify-content: flex-start;
  border: none;
  font-size: 14px;
}
.change input:not([hidden]) {
  width: 18px;
  height: 18px;
  accent-color: var(--link);
}
.stack input:not([hidden]),
form select {
  font-size: 16px;
}
fieldset {
  border: 0;
  min-width: 0;
  padding: 0;
  margin: 12px 0;
}
legend {
  font-size: 14px;
  margin-bottom: 9px;
  padding: 0;
}
.choices {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}
.choices button {
  border: 1px solid var(--line);
  font-size: 14px;
}
.choices [aria-pressed='true'] {
  background: var(--wash);
  color: var(--link);
  border-color: transparent;
}
form .actions {
  padding: 10px 0 4px;
}
form .primary {
  padding: 0 22px;
  font-size: 15px;
}
</style>
