<script setup lang="ts">
import { computed, markRaw, nextTick, onUnmounted, reactive, ref, watch } from 'vue'
import ComposerMenu from './ComposerMenu.vue'
import {
  applyFileMention,
  detectComposerTrigger,
  type ComposerMenuItem,
  type ComposerTrigger,
} from './composer'
import PromptQueue from './PromptQueue.vue'
import QuestionSteps from './QuestionSteps.vue'
import Reply from './Reply.vue'
import type { Picture } from './pictures'
import ImageViewer from './ImageViewer.vue'
import FileStatus from './FileStatus.vue'
import type { Prompt, QueueKind, Question } from './thread'
import {
  ArrowDown,
  ArrowUp,
  Check,
  ChevronDown,
  Copy,
  Gauge,
  PanelLeft,
  Paperclip,
  PenSquare,
  Plus,
  RefreshCw,
  X,
} from '@lucide/vue'
import { call, type DesktopThread, type Home } from './api'
import { useAttachments, sizeLabel } from './transfers'

interface Proposal {
  id: string
  tool: string
  args: string
  expires: number
}
interface Snapshot {
  queue?: Prompt[]
  control?: {
    background?: boolean
    steering?: boolean
    turn: string
    stopping?: boolean
    pending?: Proposal[]
  }
  stamp: string
  revision: number
  state: string
  model?: string
  truncated?: boolean
  before?: string
  writable: boolean
  items: { step: number; role: string; text: string }[]
}
const props = defineProps<{ home: Home; wide: boolean; covered: boolean }>()
const emit = defineEmits<{ back: [] }>()
const catalog = ref(props.home.antigravity || [])
const choices = computed(() =>
  catalog.value.filter(
    (t) => !t.projectId || props.home.projects?.some((p) => p.id === t.projectId),
  ),
)
// The same desktop thread may be granted through different projects.
const reference = ref('')
const selected = computed(() => choices.value.find((t) => t.reference === reference.value))
function projectName(t: DesktopThread) {
  return props.home.projects?.find((p) => p.id === t.projectId)?.name || props.home.folder
}
function startKind(t: DesktopThread | undefined) {
  return t?.kind === 'create' || t?.kind === 'workspace'
}
const creating = computed(() => startKind(selected.value))
const starter = computed(
  () =>
    selected.value &&
    (choices.value.find(
      (t) => t.kind === 'workspace' && t.projectId === selected.value?.projectId,
    ) ||
      choices.value.find((t) => t.kind === 'create' && t.projectId === selected.value?.projectId)),
)
const filePicker = ref<HTMLInputElement>()
let pickerTarget = ''
const log = ref<HTMLElement>()
const away = ref(false)
function trackScroll() {
  const el = log.value
  away.value = !!el && el.scrollHeight - el.scrollTop - el.clientHeight > 96
}
function bottom() {
  if (log.value) log.value.scrollTop = log.value.scrollHeight
  away.value = false
}
const shown = ref(false)
const picture = ref<Picture>()
watch([reference, shown], () => { picture.value = undefined })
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
  supplement?: string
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
    canAttach.value &&
    !session.value.uncertain &&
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
type Credits = { available: number; monthly: number }
type Plan = { updatedAt: string; promptCredits?: Credits; flowCredits?: Credits }
const plan = ref<Plan>()
const usageShown = ref(false)
async function usage() {
  usageShown.value = !usageShown.value
  if (usageShown.value) plan.value = await call<Plan>('antigravity.usage').catch(() => undefined)
}
const copied = ref('')
async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = text
    window.setTimeout(() => {
      if (copied.value === text) copied.value = ''
    }, 1800)
  } catch {
    session.value.issue = '请长按选择文本复制。'
  }
}
function acceptFiles(e: DragEvent | ClipboardEvent) {
  const items = 'dataTransfer' in e ? e.dataTransfer?.files : e.clipboardData?.files
  if (!items?.length) return
  e.preventDefault()
  if (!editor.value || !canAttach.value || session.value.sending || session.value.uncertain) return
  session.value.issue = session.value.transfer.addFiles(items)
}
const pages = ref<string[]>([])
const reviewing = computed(() => pages.value.length > 0)
const control = computed(() => (reviewing.value ? undefined : snapshot.value?.control))
const projectChat = computed(
  () =>
    selected.value?.kind === 'workspace' || (!!snapshot.value?.writable && !selected.value?.kind),
)
const canAttach = computed(() => projectChat.value && !control.value && !reviewing.value)
const approvals = computed(() => control.value?.pending || [])
const canStop = computed(
  () =>
    control.value &&
    !control.value.background &&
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
// Only expose the state label to the shared list. Draft text and file names
// stay in the composer scoped to this device, project and conversation.
function composerHint(key: string) {
  const c = composers.get(key)
  if (!c) return ''
  if (c.sending) return '发送中'
  if (c.uncertain) return c.uncertain.rejected ? '未发送' : '待核对'
  if (c.pending || c.created) return '同步中'
  return c.draft.trim() || c.transfer.files.value.length ? '草稿' : ''
}
const dirty = computed(() => [...composers.keys()].some(composerHint))
const statuses: Record<string, string> = {
  done: '任务已完成',
  reply: '已收到回复',
  indexed: '旧版索引 · 只读，部分消息可能缺失',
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
  if (control.value?.background) return '后台任务仍在运行，排队消息会等任务完成后发送。'
  if (control.value?.steering) return '补充内容已暂存，等待本轮下一次模型调用'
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
    !localCommand.value &&
    !deciding.value &&
    !control.value &&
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
const turnText = computed(
  () =>
    !!control.value &&
    !localCommand.value &&
    !control.value.stopping &&
    !deciding.value &&
    !session.value.sending &&
    !session.value.uncertain &&
    !session.value.pending &&
    !attachments.value.length &&
    !session.value.model &&
    bytes.value > 0 &&
    bytes.value <= 16384,
)
const editor = ref<HTMLTextAreaElement>()
function fitEditor() {
  const el = editor.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = el.scrollHeight + 'px'
}
watch(
  [editor, () => session.value.draft, () => props.wide, () => props.covered],
  () => {
    fitEditor()
    if (!away.value && !props.covered && !reviewing.value) bottom()
  },
  { flush: 'post' },
)
function reusePrompt(text: string) {
  if (!editor.value || session.value.draft || session.value.sending || session.value.uncertain)
    return
  session.value.draft = text
  editor.value.focus()
}
const modelPicker = ref<HTMLSelectElement>()
const trigger = ref<ComposerTrigger | null>(null)
const menuIndex = ref(0)
const searching = ref(false)
const searchError = ref('')
const matches = ref<ComposerMenuItem[]>([])
const workspaceStart = computed(() =>
  starter.value?.kind === 'workspace' ? starter.value : undefined,
)
const commands = computed<ComposerMenuItem[]>(() => {
  const list: ComposerMenuItem[] = []
  if (workspaceStart.value && !creating.value)
    list.push({ id: 'new', label: '/new', detail: '在当前项目新建对话' })
  if (!control.value) list.push({ id: 'model', label: '/model', detail: '选择本轮模型' })
  if (canStop.value) list.push({ id: 'stop', label: '/stop', detail: '在调用边界停止' })
  list.push(
    { id: 'usage', label: '/usage', detail: '查看用量快照' },
    { id: 'clear', label: '/clear', detail: '清空草稿和附件' },
  )
  return list
})
const suggestions = computed(() => {
  const t = trigger.value
  if (t?.type !== 'command') return matches.value
  return commands.value.filter((item) => item.label.startsWith('/' + t.query))
})
// Never forward a local shortcut to the model if its turn or worker disappears.
const localCommand = computed(() =>
  /^\/(new|model|clear|usage|stop)$/i.test(session.value.draft.trim()),
)
const slash = computed(() =>
  commands.value.find((c) => c.label === session.value.draft.trim().toLowerCase()),
)
function dismiss() {
  trigger.value = null
  menuIndex.value = 0
  matches.value = []
  searching.value = false
  searchError.value = ''
}
watch(
  [
    () => selected.value?.reference,
    shown,
    reviewing,
    () => session.value.sending,
    () => control.value?.turn,
  ],
  dismiss,
)
// A restored draft can be edited before the first snapshot supplies file permissions.
watch(
  projectChat,
  (allowed) => {
    if (allowed && editor.value && document.activeElement === editor.value) updateMenu()
    else dismiss()
  },
  { flush: 'post' },
)
function recoverSupplement() {
  const c = session.value
  if (!c.supplement || c.draft) return
  c.draft = c.supplement
  c.supplement = undefined
  editor.value?.focus()
}
function editDraft() {
  session.value.issue = ''
  updateMenu()
}
function updateMenu() {
  dismiss()
  const input = editor.value
  if (!input || input.selectionStart !== input.selectionEnd) return
  const t = detectComposerTrigger(input.value, input.selectionStart, projectChat.value)
  if (
    t?.type === 'command' &&
    (t.end !== input.value.length || !commands.value.some((c) => c.label.startsWith('/' + t.query)))
  )
    return
  trigger.value = t
}
watch(trigger, (t, _, cleanup) => {
  if (t?.type !== 'file' || !selected.value) return
  const projectId = selected.value.projectId
  const abort = new AbortController()
  searching.value = true
  const timer = window.setTimeout(async () => {
    try {
      const paths = await call<string[]>(
        'files.search',
        { projectId, input: t.query },
        abort.signal,
      )
      if (trigger.value === t)
        matches.value = paths.map((path) => ({ id: path, label: path, path }))
    } catch {
      if (trigger.value === t) searchError.value = '项目文件搜索失败，请重试'
    } finally {
      if (trigger.value === t) searching.value = false
    }
  }, 120)
  cleanup(() => {
    window.clearTimeout(timer)
    abort.abort()
  })
})
function choose(item: ComposerMenuItem) {
  const t = trigger.value
  const active = session.value
  if (active.sending || active.uncertain || !shown.value || document.hidden) return
  dismiss()
  if (item.path && t?.type === 'file' && projectChat.value) {
    const applied = applyFileMention(active.draft, t.start, t.end, item.path)
    active.draft = applied.text
    void nextTick(() => {
      if (active === session.value) {
        editor.value?.focus()
        editor.value?.setSelectionRange(applied.caret, applied.caret)
      }
    })
    return
  }
  if (!commands.value.includes(item)) return
  active.draft = ''
  if (item.id === 'new' && workspaceStart.value) reference.value = workspaceStart.value.reference
  if (item.id === 'clear') {
    active.supplement = undefined
    active.transfer.clearFiles()
    active.issue = ''
  }
  if (item.id === 'model') modelPicker.value?.focus()
  if (item.id === 'usage') void usage()
  if (item.id === 'stop' && control.value) void decide('stop', control.value.turn)
}
function submit() {
  if (slash.value) return choose(slash.value)
  if (localCommand.value) return
  dismiss()
  if (control.value) void manage('queue')
  else void send()
}
function keydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  const rows = suggestions.value
  if (trigger.value && e.key === 'Escape') {
    e.preventDefault()
    e.stopPropagation()
    dismiss()
  } else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault()
    submit()
  } else if (trigger.value && rows.length && !e.shiftKey) {
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
      e.preventDefault()
      menuIndex.value =
        (menuIndex.value + (e.key === 'ArrowUp' ? -1 : 1) + rows.length) % rows.length
    } else if (e.key === 'Tab' || e.key === 'Enter') {
      e.preventDefault()
      choose(rows[menuIndex.value] || rows[0])
    }
  }
}
function nonce() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
    b.toString(16).padStart(2, '0'),
  ).join('')
}
async function manage(kind: QueueKind | 'queue' | 'steer', key = '', text?: string) {
  const target = selected.value
  const active = session.value
  const adding = kind === 'steer' || kind === 'queue'
  if (!target || deciding.value || active.sending || (adding && !turnText.value)) return false
  const input = adding ? active.draft.trim() : text
  stop()
  active.sending = true
  active.issue = ''
  try {
    await call(kind === 'steer' ? 'antigravity.steer' : 'antigravity.queue', {
      projectId: target.projectId,
      thread: target.thread,
      input,
      name: kind,
      turn: control.value?.turn,
      id: kind === 'steer' ? control.value?.turn : key,
      nonce: nonce(),
    })
    if (kind === 'steer') active.supplement = input
    if (adding && active.draft.trim() === input) active.draft = ''
    return true
  } catch {
    active.issue = '操作未确认，请查看最新消息和队列后再操作。'
    return false
  } finally {
    active.sending = false
    if (session.value === active) void refresh()
  }
}
const questions = computed<Question[]>(() => {
  const snap = snapshot.value,
    item = snap?.items.at(-1)
  if (
    !snap?.writable ||
    reviewing.value ||
    control.value ||
    item?.role !== 'assistant' ||
    !['reply', 'done'].includes(snap.state) ||
    item.text.includes('```')
  )
    return []
  const lines = item.text
    .trim()
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean)
  const result: Question[] = []
  for (const line of lines) {
    if (line.length <= 240 && /[?？][*]*$/.test(line)) {
      result.push({ id: String(result.length), header: '', question: line, options: [] })
    } else {
      const m = /^(?:[-*]|[A-Ha-h0-9][.)、])\s+(.{1,120})$/.exec(line)
      if (m && result.length && result.at(-1)!.options!.length < 8)
        result.at(-1)!.options!.push({ label: m[1], description: '' })
    }
  }
  return result.slice(-6)
})
const answering = ref(false)
const answers = ref<string[]>([])
watch(
  () => [selected.value?.reference, snapshot.value?.stamp].join('/'),
  () => {
    answering.value = false
    answers.value = []
  },
)
async function submitAnswers() {
  if (
    !questions.value.length ||
    session.value.draft ||
    !questions.value.every((_, i) => answers.value[i]?.trim())
  )
    return
  session.value.draft = questions.value
    .map((_, i) => (questions.value.length === 1 ? '' : i + 1 + '. ') + answers.value[i].trim())
    .join('\n')
  answering.value = false
  if (canSend.value) await send()
}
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
        error.value = '这条对话已不可用，请核对项目授权。'
        return
      }
      reference.value = target.reference
    }
    await nextTick()
    if (ticket !== generation) return
    if (!selected.value) {
      snapshot.value = undefined
      error.value = '无法读取。请检查电脑上的项目授权。'
      return
    }
    const createdThread =
      session.value.created &&
      choices.value.find(
        (t) => t.thread === session.value.created && t.projectId === selected.value?.projectId,
      )
    if (createdThread) {
      session.value.created = undefined
      reference.value = createdThread.reference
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
    if (startKind(target)) {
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
    const follow = !snapshot.value || !away.value
    if (reviewing.value) {
      error.value = ''
      snapshot.value = data
      if (follow) {
        await nextTick()
        if (generation === ticket) bottom()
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
      if (generation === ticket) bottom()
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
      if (!startKind(target) && (shown.value || session.value.watching))
        timer = window.setTimeout(refresh, error.value ? 10000 : 3500)
    }
  }
}
// Keep the shared sidebar up to date without interrupting a
// transcript read, switching the selected conversation or clearing a draft.
let listBusy = false
let listTimer: number | undefined
async function syncList() {
  if (document.hidden || loading.value || session.value.sending || listBusy) return
  listBusy = true
  const ticket = generation
  const list = await call<DesktopThread[] | null>('antigravity.list', {}).catch(() => undefined)
  listBusy = false
  if (ticket !== generation || list === undefined || session.value.sending) return
  catalog.value = list || []
}
listTimer = window.setInterval(syncList, 15000)
function close() {
  if (!shown.value) return
  dismiss()
  confirming.value = decisionError.value = ''
  usageShown.value = false
  pendingNotice = ''
  pages.value = []
  shown.value = false
  snapshot.value = undefined
  if (!session.value.watching) stop()
}
watch(
  () => selected.value?.reference,
  () => {
    // openNotice owns the list request until the reference is resolved.
    if (pendingNotice) return
    stop()
    snapshot.value = undefined
    error.value = badge.value = ''
    pages.value = []
    away.value = false
    usageShown.value = false
    if (!selected.value) {
      if (shown.value) error.value = '无法读取。请检查电脑上的项目授权。'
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
    dismiss()
    stop()
    snapshot.value = undefined
  } else if (shown.value && pendingNotice) {
    if (!loading.value) void reloadList(pendingNotice)
  } else if (shown.value || session.value.watching) void refresh()
}
document.addEventListener('visibilitychange', visible)
window.addEventListener('online', visible)
onUnmounted(() => {
  window.clearInterval(listTimer)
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
  const start = startKind(target)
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
      ? await active.transfer.upload(
          'desktop:' + (target.kind === 'workspace' ? 'workspace' : target.thread),
          target.projectId,
        )
      : undefined
    if (composers.get(target.reference) !== active) return
    dispatched = true
    const reply = await call<string | boolean>(start ? 'antigravity.start' : 'antigravity.send', {
      thread: start ? '' : target.thread,
      name: target.kind === 'workspace' ? 'workspace' : undefined,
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
function openNotice(target: string) {
  if (shown.value && selected.value?.reference === target && !reviewing.value && !error.value) {
    if (!document.hidden && !loading.value && !session.value.sending) void refresh()
    return true
  }
  stop()
  pages.value = []
  snapshot.value = undefined
  shown.value = true
  away.value = usageShown.value = false
  badge.value = error.value = ''
  pendingNotice = target
  reference.value = target
  // A notification can arrive before discovery, or while Android is hidden.
  // Never fall back to a different conversation when the grant has gone away.
  if (!document.hidden) void reloadList(target)
  return true
}
defineExpose({ openNotice, close, shown, selected, starter, dirty, composerHint, badge, choices, syncList })
</script>

<template>
  <section
    v-if="shown"
    v-show="!covered"
    class="surface conversation ag"
    aria-label="Antigravity"
    @dragover.prevent
    @drop.prevent="acceptFiles"
  >
    <header>
      <button v-if="!wide" aria-label="会话列表" @click="emit('back')"><PanelLeft /></button>
      <h1 class="context-heading">
        <label class="context ag-context">
          <strong
            >{{ selected?.name || 'Antigravity' }} <ChevronDown v-if="choices.length > 1"
          /></strong>
          <small
            >Antigravity<template v-if="selected"> · {{ projectName(selected) }}</template></small
          >
          <select
            v-if="choices.length"
            v-model="reference"
            aria-label="桌面对话"
            @change="pendingNotice = ''"
          >
            <option v-for="t in choices" :key="t.reference" :value="t.reference">
              {{ [projectName(t), t.name, composerHint(t.reference)].filter(Boolean).join(' · ') }}
            </option>
          </select>
        </label>
      </h1>
      <div class="workspace-actions">
        <button
          v-if="starter && !creating"
          :aria-label="starter.kind === 'workspace' ? '新建项目对话' : '新建独立对话'"
          @click="reference = starter.reference"
        >
          <Plus />
        </button>
        <button
          aria-label="刷新桌面对话"
          :disabled="session.sending || loading"
          @click="reloadList(pendingNotice)"
        >
          <RefreshCw />
        </button>
        <button aria-label="Antigravity 额度" :aria-expanded="usageShown" @click="usage">
          <Gauge />
        </button>
      </div>
    </header>
    <div v-if="usageShown" class="ag-credits">
      <template v-if="plan">
        <strong>本地额度快照 · {{ new Date(plan.updatedAt).toLocaleString() }}</strong>
        <small>仅供参考，当前模型限制以 Antigravity 为准。</small>
        <span v-if="plan.promptCredits"
          >Prompt 剩余 {{ plan.promptCredits.available }} / 每月
          {{ plan.promptCredits.monthly }}</span
        >
        <span v-if="plan.flowCredits"
          >Flow 剩余 {{ plan.flowCredits.available }} / 每月 {{ plan.flowCredits.monthly }}</span
        >
      </template>
      <small v-else>暂无额度快照，请在电脑的 Antigravity 中查看。</small>
    </div>
    <main
      ref="log"
      id="main-content"
      class="history ag-log"
      tabindex="-1"
      aria-label="桌面消息"
      @scroll.passive="trackScroll"
    >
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
      <small v-if="snapshot?.truncated">本页仅展示部分记录，完整内容请在电脑查看。</small>
      <p v-if="error" role="alert">{{ error }}</p>
      <section v-else-if="creating && selected" class="empty">
        <svg class="logo" aria-hidden="true"><use href="#kite" /></svg>
        <h2>{{ selected.kind === 'workspace' ? '在「' + projectName(selected) + '」中开始' : '新建独立对话' }}</h2>
        <p v-if="selected.kind === 'workspace'">Gemini 可使用这个项目的文件。输入 @ 引用文件，或添加附件。</p>
        <p v-else>对话保存在自动化专属项目中，无法访问「{{ projectName(selected) }}」的文件。</p>
        <small>使用电脑上的 Antigravity 账号和额度</small>
      </section>
      <p v-else-if="selected?.kind === 'waiting'">这个项目暂无可显示的对话。列表会自动更新。</p>
      <p v-else-if="!snapshot">正在读取桌面消息…</p>
      <article v-for="item in snapshot?.items" :key="item.step">
        <div v-if="item.role === 'event'" class="event">{{ item.text }}</div>
        <template v-else>
          <template v-if="item.role === 'assistant'">
            <div class="author">
              <svg class="logo" aria-hidden="true"><use href="#kite-small" /></svg>Gemini
            </div>
            <Reply
              :text="item.text"
              :copied="copied"
              :thread="selected?.thread || ''"
              :allow-images="!!selected && !selected.kind && home.device.role === 'owner'"
              @picture="picture = $event"
              :download="selected && !selected.kind && home.device.role === 'owner'
                ? { projectId: selected.projectId, thread: 'desktop:' + selected.thread } : undefined"
              @copy="copy"
            />
          </template>
          <div v-else class="outgoing">{{ item.text }}</div>
          <div :class="item.role === 'user' ? 'outgoing-actions' : 'ag-copy'">
            <button aria-label="复制消息" @click="copy(item.text)">
              <Check v-if="copied === item.text" /><Copy v-else />
            </button>
            <button
              v-if="item.role === 'user' && editor && !session.draft && !session.uncertain"
              aria-label="填入草稿"
              :disabled="session.sending"
              @click="reusePrompt(item.text)"
            >
              <PenSquare />
            </button>
          </div>
        </template>
      </article>
    </main>
    <ImageViewer v-if="picture" :picture="picture" :thread="selected?.thread || ''" @close="picture = undefined" />
    <div v-if="snapshot && (away || reviewing)" class="jump">
      <button aria-label="回到最新消息" @click="reviewing ? turnPage('latest') : bottom()">
        <ArrowDown />
      </button>
    </div>
    <footer>
      <FileStatus />
      <section v-if="approvals.length" aria-label="工具审批" class="ag-review approval">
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
      <PromptQueue
        v-if="!reviewing && snapshot?.queue?.length"
        :key="reference"
        desktop
        :items="snapshot.queue"
        :native="false"
        :more="false"
        :disabled="session.sending || deciding"
        :act="manage"
        @copy="copy"
      />
      <QuestionSteps
        v-if="answering && questions.length"
        v-model="answers"
        title="回答 Gemini 的问题"
        :questions="questions"
        :mcp="false"
        optional
        :disabled="session.sending"
        @later="answering = false"
        @submit="submitAnswers"
      />
      <button
        v-else-if="questions.length && !session.draft && !attachments.length"
        class="ag-answer"
        @click="answering = true"
      >
        回答问题 · {{ questions.length }}
      </button>
      <ComposerMenu
        :open="!!trigger && !!editor"
        :mode="trigger?.type || 'file'"
        :items="suggestions"
        :active-index="menuIndex"
        :loading="searching"
        :empty-text="searchError"
        @select="choose"
        @hover="menuIndex = $event"
      />
      <form
        @paste="acceptFiles"
        v-if="
          !answering &&
          !reviewing &&
          !approvals.length &&
          (creating || snapshot?.writable || session.draft || session.sending)
        "
        @submit.prevent="submit"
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
        <button
          type="button"
          v-if="
            session.supplement &&
            !session.draft &&
            !session.sending &&
            !session.uncertain &&
            !control?.steering
          "
          @click="recoverSupplement"
        >
          取回上次补充到草稿
        </button>
        <textarea
          ref="editor"
          v-model="session.draft"
          :disabled="session.sending"
          rows="1"
          @input="editDraft"
          @click="updateMenu"
          @keydown="keydown"
          @keyup.left="updateMenu"
          @keyup.right="updateMenu"
          @compositionend="updateMenu"
          :placeholder="
            (creating ? '描述一个任务…' : '继续向 Gemini 发送指令…') +
            (projectChat ? ' · @文件' : '') +
            ' · /命令'
          "
          :aria-label="creating ? '新对话消息' : '继续桌面对话'"
        />
        <small v-if="localCommand && !slash">当前会话暂时无法使用这个命令。</small>
        <small v-else-if="bytes > (attachments.length ? 12288 : 16384)"
          >内容超过 {{ attachments.length ? 12 : 16 }} KiB，请分段发送。</small
        >
        <small v-else-if="session.draft.trim().startsWith('-')"
          >请在短横线前添加说明，避免被识别为命令选项。</small
        >
        <div class="bar ag-actions">
          <template v-if="control && !slash">
            <small>沿用桌面模型</small>
            <button
              type="button"
              v-if="!control.background"
              :disabled="!turnText || control.steering"
              @click="manage('steer')"
            >
              补充指令
            </button>
            <button
              type="button"
              :disabled="
                !turnText ||
                session.draft.trim().startsWith('-') ||
                (snapshot?.queue?.length || 0) >= 8
              "
              @click="manage('queue')"
            >
              排队发送
            </button>
          </template>
          <template v-if="canAttach">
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
          <select
            v-if="!control || session.model"
            ref="modelPicker"
            v-model="session.model"
            aria-label="本轮模型"
            :disabled="session.sending"
          >
            <option value="">沿用桌面模型</option>
            <option value="flash">Flash</option>
            <option value="flash_lite">Flash Lite</option>
            <option value="pro">Pro</option>
          </select>
          <button
            v-if="slash"
            class="send"
            aria-label="执行快捷命令"
            :disabled="session.sending || !!session.uncertain"
          >
            <ArrowUp />
          </button>
          <button v-else-if="!control" class="send" aria-label="发送到桌面" :disabled="!canSend">
            <ArrowUp />
          </button>
        </div>
      </form>
      <small v-if="snapshot && !snapshot.writable && !reviewing" class="ag-hint"
        >只读 · 请在电脑上操作</small
      >
      <small v-else-if="control" class="ag-hint"
        >补充在本轮下次调用前生效。停止不会强制终止已运行的命令。</small
      >
      <small v-else-if="snapshot?.model" class="ag-hint">{{ snapshot.model }}</small>
    </footer>
  </section>
</template>

<style scoped>
header {
  flex: none;
}
.ag-context {
  position: relative;
  padding: 3px;
  cursor: pointer;
}
.ag-context:focus-within {
  outline: 2px solid var(--link);
  border-radius: 8px;
}
.ag-context svg {
  width: 15px;
  height: 15px;
  vertical-align: middle;
}
.ag-context select {
  position: absolute;
  inset: 0;
  height: 100%;
  width: 100%;
  opacity: 0;
  cursor: pointer;
}
.ag-log .empty h2 {
  margin: 12px 0;
  font-size: clamp(21px, 3vw, 28px);
  overflow-wrap: anywhere;
}
.ag-log .empty p {
  max-width: 34em;
  overflow-wrap: anywhere;
}
.ag-log {
  overscroll-behavior: contain;
}
.ag-copy {
  display: flex;
  color: var(--sub);
}
.ag-copy svg {
  width: 17px;
  height: 17px;
}
.ag-hint,
.ag-status {
  display: block;
  text-align: center;
  margin-block: 5px;
}
.ag-status:empty {
  display: none;
}
.event {
  white-space: pre-wrap;
  margin-block: 10px;
}
.ag-credits {
  max-height: 25dvh;
  overflow: auto;
  flex: none;
  display: grid;
  gap: 4px;
  font-size: 14px;
  padding: 10px;
  background: var(--soft);
  border-radius: 12px;
}
.ag-actions button:not(.send),
.ag-answer {
  color: var(--link);
  min-height: 40px;
  padding: 0 7px;
}
.ag-actions {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}
.ag-actions small {
  margin-right: auto;
}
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
  margin-right: auto;
  color: var(--sub);
  font: inherit;
  font-size: 14px;
  background: transparent;
  border: none;
  border-radius: 12px;
  padding: 10px;
  min-width: 0;
  max-width: 100%;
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
  flex-shrink: 1;
  text-overflow: ellipsis;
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
</style>
