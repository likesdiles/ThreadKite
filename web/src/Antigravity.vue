<script setup lang="ts">
import { computed, markRaw, nextTick, onUnmounted, reactive, ref, watch } from 'vue'
import { ArrowUp, Paperclip, Plus, RefreshCw, X } from '@lucide/vue'
import { call, type DesktopThread, type Home } from './api'
import { useAttachments, sizeLabel } from './transfers'

interface Proposal {
  id: string
  tool: string
  args: string
  expires: number
}
interface Snapshot {
  control?: { turn: string; stopping?: boolean; pending?: Proposal[] }
  stamp: string
  revision: number
  state: string
  model?: string
  truncated?: boolean
  before?: string
  writable: boolean
  items: { step: number; role: string; text: string }[]
}
const props = defineProps<{ home: Home }>()
const catalog = ref(props.home.antigravity || [])
const choices = computed(() =>
  catalog.value.filter(
    (t) => !t.projectId || props.home.projects?.some((p) => p.id === t.projectId),
  ),
)
const id = ref(choices.value[0]?.thread || '')
const selected = computed(() => choices.value.find((t) => t.thread === id.value))
const creating = computed(() => selected.value?.kind === 'create')
const starter = computed(
  () =>
    choices.value.find((t) => t.kind === 'create' && t.projectId === selected.value?.projectId) ||
    choices.value.find((t) => t.kind === 'create'),
)
const modal = ref<HTMLDialogElement>()
const filePicker = ref<HTMLInputElement>()
let pickerTarget = ''
const log = ref<HTMLDivElement>()
const shown = ref(false)
interface Submission {
  rejected?: boolean
  nonce: string
  revision: number
  draft: string
  model: string
}
function newTransfer() {
  return markRaw(useAttachments())
}
interface Composer {
  transfer: ReturnType<typeof newTransfer>
  issue: string
  created?: string
  draft: string
  model: string
  sending: boolean
  pending: number
  uncertain?: Submission
  watching: boolean
}
function emptyComposer(): Composer {
  return {
    transfer: newTransfer(),
    issue: '',
    draft: '',
    model: '',
    sending: false,
    pending: 0,
    watching: false,
  }
}
// Keep drafts in this paired view only. References include device, root and thread.
const composers = reactive(new Map<string, Composer>())
watch(
  choices,
  (list) => {
    const allowed = new Set(list.map((t) => t.reference))
    for (const [key, value] of composers) {
      if (allowed.has(key)) continue
      value.transfer.clearFiles()
      composers.delete(key)
    }
    for (const key of allowed) if (!composers.has(key)) composers.set(key, emptyComposer())
  },
  { immediate: true },
)
const session = computed(() => composers.get(selected.value?.reference || '') || emptyComposer())
const attachments = computed(() => session.value.transfer.files.value)
const progress = computed(() => session.value.transfer.progress.value)
function selectFiles() {
  pickerTarget = selected.value?.reference || ''
  filePicker.value?.click()
}
function picked(event: Event) {
  const input = event.target as HTMLInputElement
  if (
    pickerTarget &&
    selected.value?.reference === pickerTarget &&
    !session.value.sending &&
    input.files
  )
    session.value.issue = session.value.transfer.addFiles(input.files)
  input.value = ''
}
function removeFile(index: number) {
  session.value.transfer.files.value = attachments.value.filter((_, i) => i !== index)
  session.value.issue = ''
}
const snapshot = ref<Snapshot>()
const pages = ref<string[]>([])
const reviewing = computed(() => pages.value.length > 0)
const control = computed(() => (reviewing.value ? undefined : snapshot.value?.control))
const approvals = computed(() => control.value?.pending || [])
const canStop = computed(
  () =>
    control.value &&
    !control.value.stopping &&
    ['running', 'tool', 'check'].includes(snapshot.value?.state || ''),
)
const confirming = ref('')
const deciding = ref(false)
const decisionError = ref('')
watch(
  () => selected.value?.reference,
  () => {
    confirming.value = decisionError.value = ''
  },
)
watch(approvals, (requests) => {
  if (!requests.some((p) => p.id === confirming.value)) confirming.value = ''
})
// Bind every gesture to the actual displayed ticket. Never reissue a decision
// after reconnect or use a replacement card to complete an old confirmation.
async function decide(action: 'approve' | 'deny' | 'stop', ticket: string) {
  const target = selected.value
  if (!target || deciding.value || document.hidden || !shown.value || !ticket) return
  if (action === 'stop') {
    if (!canStop.value || control.value?.turn !== ticket) return
  } else if (
    !approvals.value.some((p) => p.id === ticket) ||
    (action === 'approve' && confirming.value !== ticket)
  )
    return
  stop()
  confirming.value = decisionError.value = ''
  deciding.value = true
  try {
    await call('antigravity.' + action, {
      thread: target.thread,
      projectId: target.projectId,
      id: ticket,
    })
  } catch {
    if (selected.value?.reference === target.reference)
      decisionError.value = '操作未确认，请检查最新状态。请求可能已过期或由其他设备处理。'
  } finally {
    deciding.value = false
    if (shown.value && selected.value?.reference === target.reference) void refresh()
  }
}
function preview(value: string) {
  // Keep all JSON fields, including duplicate keys. Make directional
  // controls visible so a path or command cannot reorder the review text.
  return value.replace(
    /[\p{Cf}\u2028\u2029]/gu,
    (c) => '\\u' + c.codePointAt(0)!.toString(16).padStart(4, '0'),
  )
}
function turnPage(direction: 'older' | 'newer' | 'latest') {
  if (session.value.sending) return
  if (direction === 'latest') pages.value = []
  else if (direction === 'newer') pages.value.pop()
  else if (snapshot.value?.before) pages.value.push(snapshot.value.before)
  snapshot.value = undefined
  void refresh()
}
const loading = ref(false)
const error = ref('')
const badge = ref('')
const dirty = computed(() =>
  [...composers.values()].some(
    (s) =>
      s.sending ||
      s.draft.trim() ||
      s.transfer.files.value.length ||
      s.pending ||
      s.uncertain ||
      s.created,
  ),
)
const statuses: Record<string, string> = {
  done: '任务已完成',
  reply: '已收到回复',
  tool: '正在使用工具',
  running: '正在处理',
  canceled: '已取消',
  stopped: '已在调用边界停止',
  failed: '执行失败',
  check: '请在电脑核对运行状态',
}
const status = computed(() => {
  if (reviewing.value) return '正在查看历史记录'
  if (deciding.value) return '正在提交操作…'
  if (control.value?.stopping) return '已请求停止，等待本次调用结束。'
  if (approvals.value.length) return '等待审批 · 超时后拒绝本次调用'
  if (progress.value) return progress.value
  if (session.value.sending) return '正在发送…'
  if (session.value.created) return '对话已创建，正在读取…'
  if (session.value.issue) return session.value.issue
  if (session.value.uncertain?.rejected)
    return creating.value
      ? '未创建对话。请检查电脑上的自动化、授权和会话数量。'
      : '本条未发送。请核对桌面最新内容、授权和附件。'
  if (creating.value && session.value.uncertain)
    return '新建结果未确认，请先在电脑核对，避免重复创建。'
  if (session.value.uncertain) return '发送结果未确认，请核对原会话，避免重复发送。'
  if (session.value.pending) return '已提交，等待桌面同步…'
  return snapshot.value ? statuses[snapshot.value.state] || '状态待核对' : ''
})
const bytes = computed(() => new TextEncoder().encode(session.value.draft.trim()).length)
const canSend = computed(
  () =>
    !reviewing.value &&
    !deciding.value &&
    !control.value?.stopping &&
    !approvals.value.length &&
    !(creating.value && loading.value) &&
    (creating.value || snapshot.value?.writable) &&
    !session.value.created &&
    !session.value.sending &&
    !session.value.pending &&
    !session.value.uncertain &&
    !error.value &&
    (creating.value ||
      ['done', 'reply', 'canceled', 'failed', 'stopped'].includes(snapshot.value?.state || '')) &&
    bytes.value > 0 &&
    bytes.value <= (attachments.value.length ? 12288 : 16384) &&
    !session.value.draft.trim().startsWith('-'),
)
let timer = 0
let poll: AbortController | undefined
let generation = 0
// Android can deliver an intent before WebView becomes visible. Retain the
// device-scoped target until the fresh list has actually resolved it.
let pendingNotice = ''
function stop() {
  clearTimeout(timer)
  poll?.abort()
  generation++
  loading.value = false
}
// Reload the authorized list on demand, independently of Codex project selection.
async function reloadList(notice?: string) {
  stop()
  const ticket = generation
  poll = new AbortController()
  loading.value = true
  try {
    const list = await call<DesktopThread[] | null>('antigravity.list', {}, poll.signal)
    if (ticket !== generation) return
    catalog.value = list || []
    if (notice) {
      pendingNotice = ''
      const target = choices.value.find((t) => t.reference === notice)
      if (!target) {
        snapshot.value = undefined
        error.value = '通知对应的对话已不可用，请核对项目授权。'
        return
      }
      id.value = target.thread
    }
    await nextTick()
    if (ticket !== generation) return
    if (!selected.value) id.value = choices.value[0]?.thread || ''
    if (!selected.value) {
      snapshot.value = undefined
      error.value = '无法读取。请检查电脑上的项目授权。'
      return
    }
    if (session.value.created && choices.value.some((t) => t.thread === session.value.created)) {
      const thread = session.value.created
      session.value.created = undefined
      id.value = thread
      return
    }
    error.value = ''
    void refresh()
  } catch {
    if (ticket === generation) {
      snapshot.value = undefined
      error.value = '无法读取桌面对话列表，请检查连接后刷新。'
    }
  } finally {
    if (ticket === generation) loading.value = false
  }
}
async function refresh() {
  stop()
  const ticket = generation
  const target = selected.value
  if (!target || session.value.sending || (!shown.value && !session.value.watching)) return
  if (document.hidden) return
  if (target.kind === 'waiting') return
  if (creating.value && !session.value.uncertain) return
  loading.value = true
  const active = session.value
  const check = active.uncertain
  poll = new AbortController()
  try {
    if (target.kind === 'create') {
      if (!check || check.rejected) return
      const receipt = await call<{ status: string; thread?: string }>(
        'operation.receipt',
        { projectId: target.projectId, nonce: check.nonce },
        poll.signal,
      )
      if (generation !== ticket || session.value !== active || active.uncertain !== check) return
      if (receipt.status === 'rejected') check.rejected = true
      else if (receipt.status === 'accepted' && receipt.thread) {
        created(active, check, receipt.thread)
        void reloadList()
      }
      return
    }
    const [data, receipt] = await Promise.all([
      call<Snapshot>(
        'antigravity.read',
        { thread: target.thread, projectId: target.projectId, cursor: pages.value.at(-1) },
        poll.signal,
      ).catch(() => undefined),
      check && !check.rejected
        ? call<{ status: string }>(
            'operation.receipt',
            { projectId: target.projectId, nonce: check.nonce },
            poll.signal,
          ).catch(() => undefined)
        : undefined,
    ])
    if (generation !== ticket || session.value !== active) return
    if (check && active.uncertain === check) {
      if (receipt?.status === 'accepted') accepted(active, check)
      if (receipt?.status === 'rejected') check.rejected = true
    }
    // Even when the desktop is offline, the host may know it never dispatched.
    if (!data) throw Error('desktop unavailable')
    const el = log.value
    const follow = !snapshot.value || !el || el.scrollHeight - el.scrollTop - el.clientHeight < 72
    if (reviewing.value) {
      error.value = ''
      snapshot.value = data
      if (follow) {
        await nextTick()
        if (generation === ticket && log.value) log.value.scrollTop = log.value.scrollHeight
      }
      return
    }
    if (!shown.value && data.control?.pending?.length) badge.value = '等待审批'
    if (data.revision > active.pending) active.pending = 0
    if (
      !active.pending &&
      active.watching &&
      ['reply', 'done', 'canceled', 'failed', 'stopped'].includes(data.state)
    ) {
      active.watching = false
      if (!shown.value) badge.value = statuses[data.state]
    }
    error.value = ''
    snapshot.value = data
    if (follow) {
      await nextTick()
      if (generation === ticket && log.value) log.value.scrollTop = log.value.scrollHeight
    }
  } catch {
    if (generation !== ticket) return
    snapshot.value = undefined
    error.value = reviewing.value
      ? '无法读取这页历史记录，请返回最新消息后重试。'
      : '无法读取。请确认电脑上的 ThreadKite 自动化已开启，且本机仍获授权。'
    if (!shown.value) {
      active.watching = false
      badge.value = '请检查连接'
    }
  } finally {
    if (generation === ticket) {
      loading.value = false
      if (target.kind !== 'create' && (shown.value || session.value.watching))
        timer = window.setTimeout(refresh, error.value ? 10000 : 3500)
    }
  }
}
function open() {
  shown.value = true
  badge.value = ''
  modal.value?.showModal()
  void reloadList()
}
function closed() {
  pendingNotice = ''
  pages.value = []
  shown.value = false
  snapshot.value = undefined
  if (!session.value.watching) stop()
}
watch(
  () => selected.value?.reference,
  () => {
    stop()
    snapshot.value = undefined
    error.value = badge.value = ''
    pages.value = []
    if (!selected.value) {
      id.value = choices.value[0]?.thread || ''
      if (!id.value) error.value = '无法读取。请检查电脑上的项目授权。'
      return
    }
    if (shown.value) {
      if (session.value.created) void reloadList()
      else void refresh()
    }
  },
)
function visible() {
  if (document.hidden) {
    stop()
    snapshot.value = undefined
  } else if (shown.value && pendingNotice) {
    if (!loading.value) void reloadList(pendingNotice)
  } else if (shown.value || session.value.watching) void refresh()
}
document.addEventListener('visibilitychange', visible)
window.addEventListener('online', visible)
onUnmounted(() => {
  stop()
  for (const c of composers.values()) c.transfer.clearFiles()
  composers.clear()
  document.removeEventListener('visibilitychange', visible)
  window.removeEventListener('online', visible)
})
function accepted(active: Composer, submission: Submission) {
  active.pending = submission.revision
  active.uncertain = undefined
  active.watching = true
  // A delayed receipt must not erase the user's next draft.
  if (active.draft === submission.draft && active.model === submission.model) {
    active.draft = active.model = ''
    active.transfer.clearFiles()
  }
}
function created(active: Composer, submission: Submission, thread: string) {
  accepted(active, submission)
  active.watching = false
  active.created = thread
}
async function send() {
  const target = selected.value
  if (!target || !canSend.value) return
  const start = target.kind === 'create'
  const stamp = snapshot.value?.stamp
  stop()
  const active = session.value
  const submission = {
    nonce: Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
      b.toString(16).padStart(2, '0'),
    ).join(''),
    revision: snapshot.value?.revision || 0,
    draft: active.draft,
    model: active.model,
  }
  active.sending = true
  active.issue = ''
  let dispatched = false
  try {
    const files = active.transfer.files.value.length
      ? await active.transfer.upload('desktop:' + target.thread, target.projectId)
      : undefined
    if (composers.get(target.reference) !== active) return
    dispatched = true
    const reply = await call<string | boolean>(start ? 'antigravity.start' : 'antigravity.send', {
      thread: start ? '' : target.thread,
      projectId: target.projectId,
      input: submission.draft.trim(),
      mode: submission.model,
      revision: submission.revision,
      stamp,
      files,
      nonce: submission.nonce,
    })
    if (start) {
      if (typeof reply !== 'string') throw Error('missing conversation')
      created(active, submission, reply)
    } else accepted(active, submission)
  } catch (e) {
    if (dispatched) active.uncertain = submission
    else active.issue = e instanceof Error ? e.message : '上传失败，消息未发送。'
  } finally {
    active.sending = false
    if (session.value === active) {
      if (active.created && shown.value) void reloadList()
      else void refresh()
    }
  }
}
function acknowledge() {
  session.value.uncertain = undefined
  session.value.pending = 0
  session.value.watching = false
}
function openNotice(reference: string) {
  pages.value = []
  snapshot.value = undefined
  shown.value = true
  badge.value = ''
  modal.value?.showModal()
  pendingNotice = reference
  stop()
  if (!document.hidden) void reloadList(reference)
  return true
}
defineExpose({ open, openNotice, dirty, badge })
</script>

<template>
  <dialog ref="modal" aria-label="Antigravity App" class="ag" @close="closed">
    <div class="ag-body">
      <div class="ag-title">
        <strong>Antigravity App</strong>
        <button v-if="starter && !creating" aria-label="新建独立对话" @click="id = starter.thread">
          <Plus />
        </button>
        <button
          aria-label="刷新桌面对话"
          :disabled="session.sending || loading"
          @click="reloadList(pendingNotice)"
        >
          <RefreshCw />
        </button>
        <button aria-label="返回 Codex" @click="modal?.close()"><X /></button>
      </div>
      <select v-if="choices.length" v-model="id" aria-label="桌面对话">
        <option v-for="t in choices" :key="t.thread" :value="t.thread">
          {{ home.projects?.find((p) => p.id === t.projectId)?.name || home.folder }} · {{ t.name }}
        </option>
      </select>
      <div v-if="snapshot?.before || reviewing" class="ag-history">
        <button
          type="button"
          v-if="snapshot?.before"
          :disabled="session.sending"
          @click="turnPage('older')"
        >
          更早消息
        </button>
        <button type="button" v-if="pages.length > 1" @click="turnPage('newer')">较新消息</button>
        <button type="button" v-if="reviewing" @click="turnPage('latest')">返回最新</button>
      </div>
      <div ref="log" class="ag-log" tabindex="0" aria-label="桌面消息">
        <small v-if="snapshot?.truncated">本页仅展示部分记录，完整内容请在电脑查看。</small>
        <p v-if="error" role="alert">{{ error }}</p>
        <p v-else-if="creating">
          在 Antigravity
          的自动化专属项目中开启新对话。不会打开所选项目的文件夹，发送后使用桌面账号额度。
        </p>
        <p v-else-if="selected?.kind === 'waiting'">
          在电脑上的这个项目里打开或继续一个对话，再点右上角刷新。
        </p>
        <p v-else-if="!snapshot">正在读取桌面消息…</p>
        <div v-for="item in snapshot?.items" :key="item.step" :class="item.role">
          <small v-if="item.role !== 'event'">{{ item.role === 'user' ? '你' : 'Gemini' }}</small>
          <div>{{ item.text }}</div>
        </div>
      </div>
      <section v-if="approvals.length" aria-label="工具审批" class="ag-review">
        <article v-for="request in approvals" :key="request.id">
          <strong>审批工具调用 · {{ preview(request.tool) }}</strong>
          <pre tabindex="0" dir="ltr">{{ preview(request.args) }}</pre>
          <small
            >请核对完整参数。{{ new Date(request.expires).toLocaleTimeString() }} 前有效。</small
          >
          <div class="ag-actions">
            <button type="button" :disabled="deciding" @click="decide('deny', request.id)">
              拒绝本次
            </button>
            <button
              v-if="confirming === request.id"
              type="button"
              class="permit"
              :disabled="deciding"
              @click="decide('approve', request.id)"
            >
              确认同意本次
            </button>
            <button
              v-else
              type="button"
              class="permit"
              :disabled="deciding"
              @click="confirming = request.id"
            >
              同意本次
            </button>
          </div>
        </article>
      </section>
      <small v-if="decisionError" role="alert">{{ decisionError }}</small>
      <div class="ag-status" role="status">
        {{ status }}
        <button
          v-if="canStop && control"
          type="button"
          :disabled="deciding"
          @click="decide('stop', control.turn)"
        >
          下一步停止
        </button>
        <button v-if="progress" @click="session.transfer.pauseUpload">暂停上传</button>
        <button v-if="!reviewing && (session.uncertain || session.pending)" @click="acknowledge">
          已核对
        </button>
      </div>
      <form
        v-if="
          !reviewing &&
          !approvals.length &&
          (creating || snapshot?.writable || session.draft || session.sending)
        "
        @submit.prevent="send"
      >
        <div v-if="attachments.length" class="ag-files">
          <button
            v-for="(file, i) in attachments"
            :key="i"
            type="button"
            :disabled="session.sending || !!session.uncertain"
            :aria-label="'移除 ' + file.name"
            @click="removeFile(i)"
          >
            <span>{{ file.name }} · {{ sizeLabel(file.size) }}</span
            ><X />
          </button>
          <small>文件传到电脑后，Gemini 按路径读取，可能需要在电脑确认。</small>
        </div>
        <textarea
          v-model="session.draft"
          :disabled="session.sending"
          rows="2"
          :placeholder="creating ? '输入第一条消息' : '继续桌面对话'"
          :aria-label="creating ? '新对话消息' : '继续桌面对话'"
        />
        <small v-if="bytes > (attachments.length ? 12288 : 16384)"
          >内容超过 {{ attachments.length ? 12 : 16 }} KiB，请分段发送。</small
        >
        <small v-else-if="session.draft.trim().startsWith('-')"
          >请在短横线前添加说明，避免被识别为命令选项。</small
        >
        <div class="ag-actions">
          <template v-if="snapshot?.writable && !selected?.kind">
            <input ref="filePicker" type="file" multiple hidden @change="picked" />
            <button
              type="button"
              aria-label="添加文件或图片"
              :disabled="session.sending || !!session.uncertain"
              @click="selectFiles"
            >
              <Paperclip />
            </button>
          </template>
          <select v-model="session.model" aria-label="本轮模型" :disabled="session.sending">
            <option value="">沿用桌面模型</option>
            <option value="flash">Flash</option>
            <option value="flash_lite">Flash Lite</option>
            <option value="pro">Pro</option>
          </select>
          <button class="send" aria-label="发送到桌面" :disabled="!canSend"><ArrowUp /></button>
        </div>
      </form>
      <small
        >{{ !reviewing && snapshot && !snapshot.writable ? '只读 · ' : ''
        }}{{
          control
            ? '停止在模型调用前后生效，已运行的命令可能继续。'
            : '原生审批弹窗和即时中断请在电脑操作。'
        }}{{ snapshot?.model }}</small
      >
    </div>
  </dialog>
</template>

<style scoped>
.ag-review {
  overflow-y: auto;
  flex: none;
  max-height: min(47dvh, 420px);
  padding: 12px;
  border: 1px solid var(--line);
  border-radius: 14px;
  background: var(--soft);
  overflow-wrap: anywhere;
}
.ag-review article + article {
  margin-top: 16px;
  border-top: 1px solid var(--line);
  padding-top: 12px;
}
.ag-review pre {
  font:
    13px/1.5 ui-monospace,
    monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  margin: 8px 0;
  padding: 10px;
  border-radius: 8px;
  background: var(--paper);
}
.ag-review button {
  margin-top: 6px;
  min-height: 44px;
  border-radius: 12px;
  padding: 4px 12px;
  background: var(--paper);
}
.ag-review .permit {
  color: white;
  background: var(--brand);
}

.ag-history {
  display: flex;
  justify-content: space-between;
  color: var(--link);
  font-size: 14px;
}
.ag-history button {
  padding: 0 8px;
}
.ag-files {
  max-height: 128px;
  overflow-y: auto;
  margin-bottom: 8px;
}
.ag-files button {
  width: 100%;
  justify-content: space-between;
  padding: 4px;
  font-size: 13px;
}
.ag-files span {
  white-space: nowrap;
  text-overflow: ellipsis;
  overflow: hidden;
}
.ag-files svg {
  flex: none;
}
.ag-actions select {
  flex-shrink: 1;
}
.ag {
  width: min(100%, 720px);
  max-height: 94dvh;
}
.ag-body {
  min-height: min(365px, 90dvh);
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  height: min(90dvh, 850px);
  padding: 10px 18px max(15px, env(safe-area-inset-bottom));
  gap: 10px;
}
.ag-title,
.ag-actions {
  display: flex;
  align-items: center;
  gap: 5px;
}
.ag-title strong,
.ag-actions select {
  margin-right: auto;
}
select,
textarea {
  color: var(--ink);
  font: inherit;
  background: var(--soft);
  border: none;
  border-radius: 12px;
  padding: 10px;
  min-width: 0;
  max-width: 100%;
}
select {
  appearance: none;
  background-image:
    linear-gradient(45deg, transparent 50%, var(--sub) 50%),
    linear-gradient(135deg, var(--sub) 50%, transparent 50%);
  background-size: 5px 5px;
  background-repeat: no-repeat;
  background-position:
    right 15px center,
    right 10px center;
  padding-right: 32px;
  min-height: 44px;
  flex-shrink: 0;
  text-overflow: ellipsis;
}
.ag-log {
  flex: 1;
  overflow-y: auto;
  overscroll-behavior: contain;
  min-height: 0;
  padding: 4px;
}
.ag-log > div {
  max-width: 97%;
  margin: 0 0 16px;
  line-height: 1.6;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.ag-log .user {
  width: fit-content;
  margin-left: auto;
  background: var(--wash);
  padding: 8px 14px;
  border-radius: 16px;
}
small,
.event,
.ag-status {
  font-size: 13px;
  color: var(--sub);
  overflow-wrap: anywhere;
}
.ag-status {
  color: var(--link);
}
.ag-status button {
  padding: 0 8px;
  text-decoration: underline;
}
textarea {
  display: block;
  width: 100%;
  resize: none;
  margin-bottom: 6px;
}
@media (min-width: 800px) {
  .ag {
    margin: auto;
    border-radius: 22px;
  }
}
</style>
