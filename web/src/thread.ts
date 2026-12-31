import {
  CodexRejection,
  isDesktopReference,
  call,
  connect,
  forget,
  linked,
  paired,
  selectProject,
  nativeAndroid,
  unlockAndroid,
  type Home,
  type Summary,
  type Speed,
} from './api'
import { computed, watch, onMounted, onUnmounted, ref, shallowRef } from 'vue'
import { useDirect } from './direct'
import { setDocumentPort } from './androidSave'
import { saveDraft, hasDraftFiles, deleteDraft, readDraft } from './fileDraft'
import { useAttachments, stopDownload } from './transfers'
export interface Item {
  issueHint?: string
  retryText?: string
  retryMedia?: boolean
  attachments?: string[]
  questions?: Question[]
  replies?: { question: string; answer: string }[]
  inputImages?: number
  toolImages?: number
  outputTurn?: string
  imageTurn?: string
  artifactTurn?: string
  viewTurn?: string
  detail?: { cursor: string; turn: string; tag: string }
  label?: string
  id: string
  type: string
  text?: string
  content?: { text: string }[]
  command?: string
  aggregatedOutput?: string
  status?: string
  changes?: { path: string; diff: string }[]
}
export function userPromptText(item?: Item) {
  return item?.content?.map((c) => c.text).filter(Boolean).join('\n').trim() || ''
}
export function userHasMedia(item?: Item) {
  return !!item && ((item.inputImages || 0) > 0 || (item.attachments?.length || 0) > 0)
}
export interface Prompt {
  origin?: 'phone' | 'desktop'
  locked?: boolean
  canStart?: boolean
  key: string
  text: string
  paused?: boolean
  uncertain?: boolean
}
export interface Question {
  id: string
  header: string
  question: string
  options?: { label: string; description: string }[]
}
export type ApprovalPolicy = '' | 'untrusted' | 'on-request' | 'on-failure' | 'never'
export interface Approval {
  type: 'input' | 'file' | 'command' | 'stdin' | 'checkpoint' | 'network' | 'permission' | 'mcp'
  target?: string
  questions?: Question[]
  alternative: 'cancel' | 'decline'
  availableDecisions?: string[]
  key: string
  reason: string
  command: string
  cwd: string
}
interface Thread {
  speed?: Speed
  provider?: string
  providerLoaded?: boolean
  external?: boolean
  resumable?: boolean
  approvalPolicy?: ApprovalPolicy | 'custom'
  asyncInput?: { key: string; questions: Question[] }
  queueMode?: 'native' | 'local' | 'unavailable'
  queueMore?: boolean
  queueFull?: boolean
  queue?: Prompt[]
  before?: string
  stamp?: string
  unchanged?: boolean
  desktop?: number
  plan?: { step: string; status: string }[]
  revision: number
  id: string
  host: string
  name: string
  project: string
  lab: boolean
  model: string
  writable: boolean
  turns: {
    id: string
    status: string
    items: Item[]
    error?: { message: string; retrying?: boolean; hint?: string }
  }[]
  approvals: Approval[]
}
export type QueueKind = 'remove' | 'edit' | 'first' | 'queueStart'
type Kind =
  | 'speed'
  | 'answer'
  | 'asyncAnswer'
  | 'send'
  | 'accept'
  | 'acceptForSession'
  | 'acceptAll'
  | 'declineAll'
  | 'cancel'
  | 'decline'
  | 'interrupt'
  | 'queue'
  | QueueKind
export function useThread() {
  const home = ref<Home>(),
    data = ref<Thread>(),
    threads = ref<Summary[]>([])
  useDirect(home)
  const current = ref(''),
    mode = ref<'list' | 'new' | 'chat'>('list')
  // The sidebar can browse another project without retargeting the active
  // conversation, its draft, approval or terminal.
  const media = window.matchMedia('(min-width: 840px)')
  const wide = ref(media.matches)
  const listProject = ref('')
  const allProjects = computed(() => !listProject.value && (home.value?.projects?.length || 0) > 1)
  const overview = computed(() => mode.value === 'list' && allProjects.value)
  function projectHome(cfg: Home, project: NonNullable<Home['projects']>[number]): Home {
    return {
      ...cfg,
      project: !project.projectless,
      projectId: project.id,
      folder: project.name,
      terminal: !project.projectless && (project.terminal ?? cfg.terminal),
      thread: '',
    }
  }
  const listHome = computed(() => {
    const cfg = home.value
    const project = cfg?.projects?.find((p) => p.id === listProject.value)
    return cfg && project ? projectHome(cfg, project) : cfg
  })
  const listVisible = computed(() => wide.value || mode.value === 'list')
  const listsCurrentProject = computed(
    () => allProjects.value || listProject.value === (home.value?.projectId || ''),
  )
  const listReady = ref(false)
  const listError = ref('')
  let listRequest: AbortController | undefined
  let listTimer: number | undefined
  let creationRetries = 0
  let catalogDue = 0
  const pinned = ref<string[]>([])
  let overviewStamp = ''
  const pinKey = () => 'tl.pin.' + home.value!.device.id
  function readPins() {
    try {
      const ids: unknown = JSON.parse(localStorage.getItem(pinKey()) || '[]')
      pinned.value = Array.isArray(ids) ? ids.filter((id) => typeof id === 'string') : []
    } catch {
      pinned.value = []
    }
  }
  function pin(id: string) {
    pinned.value = pinned.value.includes(id)
      ? pinned.value.filter((v) => v !== id)
      : [...pinned.value, id]
    try {
      localStorage.setItem(pinKey(), JSON.stringify(pinned.value))
    } catch {
      notice.value = '无法在本机保存置顶。'
    }
    if (allProjects.value) void refreshList()
  }
  function syncPins(event: StorageEvent) {
    if (!home.value || event.key !== pinKey()) return
    readPins()
    if (allProjects.value) void refreshList()
  }
  function stopList() {
    listRequest?.abort()
    clearTimeout(listTimer)
  }
  function resetList() {
    stopList()
    creationRetries = 0
    listError.value = ''
    threads.value = []
    listReady.value = false
    overviewStamp = ''
  }
  const last = computed(() => data.value?.turns?.at(-1))
  const running = computed(() => last.value?.status === 'inProgress')
  const interruptedTurnPrompt = computed(() => {
    if (last.value?.status !== 'interrupted') return undefined
    const items = last.value.items || []
    return (
      items.find((i) => i.type === 'userMessage' && userPromptText(i)) ||
      items.find((i) => i.type === 'userMessage')
    )
  })
  const interruptedPrompt = computed(() => userPromptText(interruptedTurnPrompt.value))
  const interruptedHasMedia = computed(() => userHasMedia(interruptedTurnPrompt.value))
  const approval = computed(() => data.value?.approvals?.[0])
  const batchDeclineApprovals = computed(
    () =>
      data.value?.approvals?.filter((item) => item.type !== 'input' && item.type !== 'mcp') || [],
  )
  const batchAcceptApprovals = computed(() =>
    batchDeclineApprovals.value.filter(
      (item) =>
        !!item.command &&
        (!item.availableDecisions?.length || item.availableDecisions.includes('accept')),
    ),
  )
  const answers = ref<string[]>([])
  const asyncAnswers = ref<string[]>([])
  watch(
    () => data.value?.asyncInput,
    (form, before) => {
      if (form?.key === before?.key) return
      const previous = new Map(before?.questions.map((q, i) => [q.id, asyncAnswers.value[i]]))
      asyncAnswers.value = form?.questions.map((q) => previous.get(q.id) || '') || []
    },
  )
  watch(
    () => approval.value?.key,
    () => (answers.value = []),
  )
  const owner = computed(() => home.value?.device.role === 'owner')
  const { files, progress, upload, clearFiles, addFiles, pauseUpload, cancelUpload } = useAttachments()
  watch(
    [() => home.value?.projectId, () => home.value?.device.id],
    () => {
      clearFiles()
      stopDownload()
    },
    { flush: 'sync' },
  )
  const error = ref(''),
    notice = ref(''),
    draft = ref(''),
    image = ref(''),
    model = ref(''),
    effort = ref(''),
    newSpeed = ref<'' | 'standard' | 'fast'>(''),
    approvalPolicy = ref<ApprovalPolicy>('')
  const busy = ref(false),
    online = ref(false),
    loading = ref(nativeAndroid || linked())
  let pendingReview = false
  // History pages are immutable. Avoid making each archived item a deep reactive proxy.
  type Location = { cursor: string; mode: 'page' | 'context' }
  type History = Location & { items: Item[] }
  const pages = shallowRef<History[]>([])
  // When reading far back, keep only the cursors for pages nearer the live tail.
  const newer = shallowRef<Location[]>([])
  const archived = computed(() => newer.value.length > 0)
  const tail = shallowRef<Item[]>([])
  const pageLimit = 5
  const before = ref('')
  const fetching = ref('')
  const expanded = ref(new Map<string, Item>())
  let view = 0
  let historyRequest: AbortController | undefined
  const recent = computed(
    () =>
      data.value?.turns?.flatMap((t) => {
        const items = t.items || []
        if (t.status !== 'failed' && !(t.status === 'inProgress' && t.error)) return items
        const prompt =
          t.status === 'failed'
            ? items.find((i) => i.type === 'userMessage' && userPromptText(i)) ||
              items.find((i) => i.type === 'userMessage')
            : undefined
        const retryText = userPromptText(prompt) || undefined
        return [
          ...items,
          {
            type: 'turnIssue',
            id: 'issue-' + t.id,
            text: t.error?.message || t.error?.hint || 'Codex 未提供具体原因，请在电脑端核对。',
            issueHint: t.error?.message ? t.error.hint : undefined,
            status: t.status === 'failed' ? 'failed' : t.error?.retrying ? 'retrying' : 'error',
            retryText,
            retryMedia: retryText && userHasMedia(prompt) ? true : undefined,
          } as Item,
        ]
      }) || [],
  )
  const content = computed(() =>
    [...pages.value.flatMap((page) => page.items), ...(archived.value ? [] : [...tail.value, ...recent.value])].map((item) =>
      item.detail ? expanded.value.get(item.detail.tag) || item : item,
    ),
  )
  function clearHistory() {
    view++
    historyRequest?.abort()
    pages.value = []
    newer.value = []
    tail.value = []
    expanded.value.clear()
    before.value = fetching.value = ''
  }
  function latest() {
    if (!archived.value) return
    clearHistory()
    before.value = data.value?.before || ''
    void fillContext()
  }
  async function loadEarlier(beforePrepend?: () => void, forward = false) {
    const position: Location | undefined = forward ? newer.value.at(-1)
      : { cursor: before.value, mode: beforePrepend ? 'page' : 'context' }
    if (!position?.cursor || fetching.value) return
    const { cursor, mode } = position, active = view
    fetching.value = forward ? 'newer' : 'older'
    historyRequest = new AbortController()
    try {
      const page = await call<{ items: Item[]; before?: string }>(
        'history',
        {
          thread: current.value,
          cursor,
          mode,
        },
        historyRequest.signal,
      )
      if (view !== active || (!forward && cursor !== before.value)) return
      if (page.before === cursor) throw Error('history cursor did not advance')
      const shown = new Set(content.value.map((i) => i.id))
      const older = page.items.filter((item) => {
        if (!item.id) return true
        if (shown.has(item.id)) return false
        shown.add(item.id)
        return true
      })
      beforePrepend?.()
      const entry = { cursor, mode, items: older }
      if (forward) {
        const next = [...pages.value, entry]
        if (next.length > pageLimit) before.value = next.shift()!.cursor
        pages.value = next
        newer.value = newer.value.slice(0, -1)
      } else {
        const next = [entry, ...pages.value]
        if (next.length > pageLimit) {
          const removed = next.pop()!
          newer.value = [...newer.value, { cursor: removed.cursor, mode: removed.mode }]
        }
        pages.value = next
        before.value = page.before || ''
      }
      return true
    } catch {
      if (view === active) notice.value = '未能加载之前的消息，请再试一次。'
    } finally {
      if (view === active) fetching.value = ''
    }
  }
  // Long desktop runs can fill the first page entirely with tools. Fetch
  // context once per open and keep it separate from the live polling window.
  async function fillContext() {
    const active = view
    for (let i = 0; i < 3 && active === view && before.value; i++) {
      if (
        content.value.some(
          (item) =>
            item.type === 'userMessage' || item.type === 'agentMessage' || item.type === 'plan',
        )
      )
        break
      if (!(await loadEarlier())) break
    }
  }
  async function expand(item: Item) {
    if (!item.detail || fetching.value) return
    const active = view
    fetching.value = item.id
    historyRequest = new AbortController()
    try {
      const full = await call<Item>(
        'history',
        {
          thread: current.value,
          id: item.id,
          ...item.detail,
        },
        historyRequest.signal,
      )
      if (view === active && full.id === item.id) {
        const cache = expanded.value
        cache.set(item.detail.tag, full)
        while (cache.size > 6) cache.delete(cache.keys().next().value!)
      }
    } catch {
      if (view === active) notice.value = '这条记录可能已更新，请刷新会话后再展开。'
    } finally {
      if (view === active) fetching.value = ''
    }
  }
  let timer: number,
    generation = 0,
    stopped = false,
    pending: AbortController | undefined
  const draftKey = () =>
    'tl.draft.' +
    home.value?.device.id +
    '.' +
    (home.value?.projectId ? home.value.projectId + '.' : '') +
    (current.value || 'new')
  // A receipt follows the submitting device, project and conversation.
  // Never retain an attachment, prompt, credential or answer in this record.
  type Pending = { nonce: string; at: number; hash: string; queue: boolean }
  const receipt = ref<Pending>()
  const checking = ref(false)
  const receiptMessage = ref('')
  let receiptTimer = 0
  let receiptRequest: AbortController | undefined
  let receiptAttempts = 0
  let originalFiles: File[] | undefined
  const fileStored = ref(false), fileSaving = ref(false)
  async function localFiles(op: 'save' | 'restore' | 'delete' | 'check') {
    const scope = draftKey()
    if (op !== 'check' && (fileSaving.value || busy.value || receipt.value)) return
    if (op !== 'check') fileSaving.value = true
    try {
      if (op === 'save') await saveDraft(scope, files.value.slice())
      if (op === 'delete') await deleteDraft(scope)
      if (op === 'restore') {
        const saved = await readDraft(scope)
        if (scope !== draftKey() || files.value.length || busy.value || receipt.value) return
        notice.value = saved.length ? addFiles(saved) || '附件已恢复，请核对后再发送。' : '附件草稿已过期。'
      }
      const stored = await hasDraftFiles(scope)
      if (scope !== draftKey()) return
      fileStored.value = stored
      if (op === 'save') notice.value = '附件已加密暂存 15 分钟，仅此设备可恢复。'
    } catch (e) {
      if (op !== 'check' && scope === draftKey())
        notice.value = (e as Error).message === 'limit' ? '暂存附件合计上限为 16 MiB。' : '无法访问本机附件草稿。'
    } finally {
      if (op !== 'check') fileSaving.value = false
    }
  }
  function consumeFiles() {
    clearFiles()
    fileStored.value = false
    void deleteDraft(draftKey()).catch(() => {})
  }
  const receiptKey = () => 'tl.pending.' + draftKey()
  async function draftHash(text: string, picture: string) {
    const bytes = new TextEncoder().encode(text + '\0' + picture)
    return Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', bytes)), b =>
      b.toString(16).padStart(2, '0')).join('')
  }
  function resetReceipt() {
    clearTimeout(receiptTimer)
    receiptRequest?.abort()
    checking.value = false
    receiptMessage.value = ''
    originalFiles = undefined
    receiptAttempts = 0
    receipt.value = undefined
  }
  function dismissReceipt() {
    try { sessionStorage.removeItem(receiptKey()) } catch { /* private browsing */ }
    resetReceipt()
  }
  function restoreReceipt() {
    resetReceipt()
    if (mode.value === 'list') return
    try {
      const stored = JSON.parse(sessionStorage.getItem(receiptKey()) || 'null')
      if (stored && typeof stored.nonce === 'string' && Date.now() - stored.at < 86400000) {
        receipt.value = stored
        void checkReceipt()
      }
    } catch { /* browser storage may be disabled */ }
  }
  async function checkReceipt() {
    const r = receipt.value
    if (!r || stopped || checking.value || busy.value || document.hidden) return
    const key = receiptKey()
    const req = (receiptRequest = new AbortController())
    const valid = () => !req.signal.aborted && key === receiptKey() && r === receipt.value
    checking.value = true
    clearTimeout(receiptTimer)
    receiptMessage.value = '正在核对发送结果…'
    try {
      const result = await call<{ status: string; thread?: string }>(
        'operation.receipt', { nonce: r.nonce }, req.signal,
      )
      if (!valid()) return
      if (result.status === 'accepted') {
        const text = draft.value, picture = image.value
        const hash = await draftHash(text, picture)
        if (!valid()) return
        const sameFiles = originalFiles && originalFiles.length === files.value.length &&
          originalFiles.every((f, i) => f === files.value[i])
        if (hash === r.hash && draft.value === text && image.value === picture &&
            (sameFiles || !files.value.length)) {
          draft.value = image.value = ''
          if (sameFiles || !r.queue && !files.value.length) consumeFiles()
        }
        dismissReceipt()
        if (result.thread && mode.value === 'new') open('chat', result.thread, true)
        else refresh()
        // open() clears the previous view's notices. Protect the recovered
        // receipt in the destination view until dismissal or the next action.
        pendingReview = true
        notice.value = r.queue ? '已确认加入队列' : '已确认 Codex 收到消息'
        return
      }
      if (result.status === 'rejected') {
        dismissReceipt()
        pendingReview = true
        notice.value = 'Codex 未接受这条消息，草稿已保留。'
        return
      }
      receiptMessage.value = result.status === 'missing' ? '还没查到回执，未自动重发。' : '发送结果待确认，未自动重发。'
    } catch {
      if (valid()) receiptMessage.value = '连接恢复后将核对发送结果，不会自动重发。'
    } finally {
      if (valid()) {
        checking.value = false
        if (++receiptAttempts <= 5)
          receiptTimer = window.setTimeout(checkReceipt, Math.min(8000, 800 * 2 ** (receiptAttempts - 1)))
      }
    }
  }
  watch(
    draft,
    (t) => {
      if (!home.value) return
      try {
        if (t) localStorage.setItem(draftKey(), t)
        else localStorage.removeItem(draftKey())
      } catch {
        notice.value = '无法在本机保存草稿。'
      }
    },
    { flush: 'sync' },
  )
  function stop() {
    generation++
    pending?.abort()
    clearTimeout(timer)
  }
  function unauthorized() {
    resetReceipt()
    stop()
    clearHistory()
    forget()
    home.value = undefined
    data.value = undefined
    pinned.value = []
    resetList()
    online.value = false
    image.value = draft.value = ''
    clearFiles()
    error.value = '配对已失效或设备时间不准。请核对时间并使用新邀请。'
  }
  let initTimer = 0
  let retryDelay = 1000
  async function init(input = '') {
    clearTimeout(initTimer)
    stop()
    stopList()
    error.value = ''
    if (!input && !linked()) {
      loading.value = false
      return
    }
    loading.value = true
    try {
      const cfg = await connect(input)
      retryDelay = 1000
      home.value = cfg
      catalogDue = Date.now() + 10000
      resetList()
      readPins()
      online.value = true
      const query = new URLSearchParams(location.search)
      const multi = (cfg.projects?.length || 0) > 1
      listProject.value = multi && query.get('project') !== cfg.projectId ? '' : cfg.projectId || ''
      const requested = query.get('thread') || ''
      const id = isDesktopReference(requested) ? '' : requested || (multi ? '' : cfg.thread)
      selectProject(cfg.projectId || '', allProjects.value)
      open(id ? 'chat' : 'list', id)
    } catch (e) {
      const msg = (e as Error).message
      if (msg === '403') unauthorized()
      else if (!stopped && !home.value && paired() && (e instanceof TypeError ||
        (e instanceof DOMException && e.name === 'AbortError') || msg === 'temporary-denial' || /^(408|429|5\d\d)$/.test(msg))) {
        // Only repeat a read with an existing device credential, never a claim.
        error.value = '电脑暂时离线，正在重连，无需重新配对。'
        initTimer = window.setTimeout(() => {
          if (!stopped && !document.hidden && !home.value && paired()) void init()
        }, retryDelay)
        retryDelay = Math.min(15000, retryDelay * 2)
      }
      else error.value = /[\u4e00-\u9fa5]/.test(msg) ? msg : '连接失败，请检查电脑和网络后重试。'
    } finally {
      loading.value = false
    }
  }
  function targetProject(id: string, all: boolean) {
    const project = home.value?.projects?.find((p) => p.id === id)
    if (!project || !home.value || busy.value) return false
    selectProject(id, all)
    home.value = projectHome(home.value, project)
    return true
  }
  function changeProject(id: string, create = false) {
    const cfg = home.value
    if (!cfg || busy.value) return
    if (id ? !cfg.projects?.some((p) => p.id === id) : create || (cfg.projects?.length || 0) < 2)
      return
    if (create && cfg.projects?.some((p) => p.id === id && p.projectless)) return
    listProject.value = id
    resetList()
    if (wide.value && mode.value !== 'list' && !create) {
      void refreshList()
      return
    }
    open(create ? 'new' : 'list')
  }
  function openThread(item: Summary) {
    if (busy.value) return
    const project = allProjects.value ? item.projectId : listProject.value
    if (home.value?.projects?.length && !targetProject(project || '', allProjects.value)) return
    if (current.value !== item.id) open('chat', item.id)
  }
  function open(next: 'chat' | 'list' | 'new', id = '', created = false) {
    if (busy.value || !home.value) return
    if (next === 'new' && !listHome.value?.project) return
    if (next !== 'chat') {
      if (listProject.value) {
        if (!targetProject(listProject.value, false)) return
      } else if (allProjects.value) {
        if (next === 'new') return
        selectProject(home.value.projectId || '', true)
      }
    }
    creationRetries = created && wide.value && listsCurrentProject.value ? 2 : 0
    stop()
    if (!wide.value) stopList()
    clearHistory()
    current.value = id
    clearFiles()
    stopDownload()
    pendingReview = false
    mode.value = next
    data.value = undefined
    newSpeed.value = ''
    model.value = effort.value = image.value = notice.value = error.value = ''
    approvalPolicy.value = ''
    draft.value = localStorage.getItem(draftKey()) || ''
    restoreReceipt()
    fileStored.value = false
    if (next !== 'list') void localFiles('check')
    // Reuse the sidebar's refresh cycle when moving between listed threads.
    if (next !== 'list' && wide.value && (creationRetries || !listReady.value)) void refreshList()
    refresh()
  }
  // Listing and the long-poll timeline have separate abort lifetimes. A slow
  // sidebar or a pin change must not interrupt sending or answering a prompt.
  async function refreshList() {
    if (document.hidden) return
    stopList()
    if (stopped || !home.value || !listVisible.value) return
    const { signal } = (listRequest = new AbortController())
    try {
      if (home.value.syncProjects && Date.now() >= catalogDue && !busy.value) {
        const projects = await call<NonNullable<Home['projects']>>('catalog', {}, signal)
        if (signal.aborted) return
        catalogDue = Date.now() + 10000
        if (
          !busy.value &&
          projects.length &&
          JSON.stringify(projects) !== JSON.stringify(home.value.projects)
        ) {
          const removed = !projects.some((p) => p.id === home.value?.projectId)
          const lostFilter = listProject.value && !projects.some((p) => p.id === listProject.value)
          home.value = { ...home.value, projects }
          if (removed) {
            listProject.value = projects.length > 1 ? '' : projects[0].id
            targetProject(projects[0].id, projects.length > 1)
            resetList()
            open('list')
            return
          }
          if (lostFilter || (projects.length === 1 && !listProject.value))
            listProject.value = projects.length === 1 ? projects[0].id : ''
          if (allProjects.value || lostFilter || projects.length === 1) {
            threads.value = []
            overviewStamp = ''
            listReady.value = false
          }
        }
      }
      if (allProjects.value) {
        const result = await call<{ items?: Summary[]; stamp: string }>(
          'overview',
          { pinned: pinned.value, stamp: overviewStamp },
          signal,
        )
        if (signal.aborted) return
        if (result.items) threads.value = result.items
        overviewStamp = result.stamp
      } else {
        const list = await call<Summary[]>('list', { projectId: listProject.value }, signal)
        if (signal.aborted) return
        threads.value = list
      }
      listReady.value = true
      listError.value = ''
      if (mode.value === 'list') {
        online.value = true
        error.value = ''
      }
    } catch (e) {
      if (signal.aborted) return
      if ((e as Error).message === '403') return unauthorized()
      if (mode.value === 'list') {
        online.value = false
        listError.value = ''
        error.value =
          (e as Error).message === 'unavailable'
            ? '无法读取，请确认项目范围及会话状态。'
            : '连接中断，正在重新连接…'
      } else listError.value = '会话列表更新失败'
    }
    if (stopped || signal.aborted) return
    let delay = mode.value === 'list' ? 3200 : 8000
    // Codex can acknowledge start before the first message reaches thread/list.
    if (creationRetries && !listError.value) {
      const row = threads.value.find((t) => t.id === current.value)
      if (row && row.name !== '新会话') creationRetries = 0
      else {
        delay = creationRetries === 2 ? 450 : 1400
        creationRetries--
      }
    }
    listTimer = window.setTimeout(refreshList, document.hidden ? 16000 : delay)
  }
  async function refresh(immediate = true) {
    if (stopped || busy.value || !home.value || document.hidden) return
    if (mode.value === 'list') return refreshList()
    stop()
    const active = generation
    pending = new AbortController()
    const signal = pending.signal
    let delay = document.hidden ? 12000 : 3200
    try {
      if (mode.value === 'chat') {
        const value = await call<Thread>(
          'timeline',
          {
            thread: current.value,
            revision: immediate ? 0 : data.value?.revision || 0,
            stamp: data.value?.stamp,
          },
          signal,
        )
        if (active !== generation || value.id !== current.value) return
        if (value.unchanged && data.value) {
          data.value.revision = value.revision
        } else {
          if (
            running.value &&
            last.value?.id === value.turns?.at(-1)?.id &&
            value.turns?.at(-1)?.status === 'completed' &&
            !(pendingReview && notice.value)
          )
            notice.value = '任务已完成'
          else if (notice.value === '任务已完成' && value.turns?.at(-1)?.status !== 'completed')
            notice.value = ''
          const first = value.turns?.flatMap((t) => t.items || [])[0]
          const anchor = first ? recent.value.findIndex((i) => i.id === first.id) : -1
          if (anchor < 0 || tail.value.length + anchor > 96) {
            if (!archived.value) {
              clearHistory()
              before.value = value.before || ''
            } else {
              // The live tail no longer overlaps. Do not imply the two windows
              // are contiguous. Re-enter the live view via the latest button.
              newer.value = [{ cursor: '', mode: 'context' }, ...newer.value.filter(p => p.cursor)]
              tail.value = []
            }
          } else if (anchor > 0) {
            tail.value = [...tail.value, ...recent.value.slice(0, anchor)]
          }
          const firstRead = !data.value
          const statusChanged =
            data.value?.writable !== value.writable ||
            data.value?.external !== value.external ||
            running.value !== (value.turns?.at(-1)?.status === 'inProgress') ||
            approval.value?.key !== value.approvals?.[0]?.key ||
            data.value?.asyncInput?.key !== value.asyncInput?.key ||
            data.value?.name !== value.name
          data.value = value
          if (firstRead) void fillContext()
          else if (wide.value && statusChanged && listsCurrentProject.value) void refreshList()
        }
        delay = document.hidden ? 1600 : 240
      } else await call('home', {}, signal)
      if (active !== generation) return
      if (!online.value && receipt.value) void checkReceipt()
      online.value = true
      error.value = ''
    } catch (e) {
      if (active !== generation) return
      online.value = false
      const message = (e as Error).message
      if (message === '403') {
        unauthorized()
        return
      }
      error.value =
        message === 'temporary-denial' ? '站点暂时拒绝连接，请核对系统时间和代理设置。正在重试…' : message === 'unavailable'
          ? '无法读取，请确认项目范围及会话状态。'
          : '连接中断，正在重新连接…'
      delay = 2800
    }
    if (!stopped) timer = window.setTimeout(() => refresh(false), delay)
  }
  async function act(kind: Kind, key?: string, text?: string) {
    const fresh = mode.value === 'new'
    const tracked = kind === 'send' || kind === 'queue'
    const explicitSend = kind === 'send' && text !== undefined
    const sendText = explicitSend ? text.trim() : draft.value.trim()
    if (tracked && receipt.value) { void checkReceipt(); return }
    if (busy.value || !online.value || !(fresh ? home.value?.control : data.value?.writable)) return
    if (fileSaving.value && kind === 'send' && !explicitSend) return
    if (
      kind === 'send' &&
      (approval.value || (explicitSend ? !sendText : !sendText && !image.value && !files.value.length))
    )
      return
    if (fresh && kind !== 'send') return
    if (kind === 'speed' && (running.value || approval.value || data.value?.desktop || receipt.value)) return
    if (
      (kind === 'acceptForSession' || kind === 'acceptAll' || kind === 'declineAll') &&
      !owner.value
    )
      return
    if (kind === 'acceptAll' && batchAcceptApprovals.value.length < 2) return
    if (kind === 'declineAll' && batchDeclineApprovals.value.length < 2) return
    if (kind === 'asyncAnswer' && (!data.value?.asyncInput || approval.value || data.value.desktop))
      return
    if (kind === 'queue' && (data.value?.queueMode === 'unavailable' || data.value?.queueFull))
      return
    if (kind === 'queue' || kind === 'edit') {
      const value = (text ?? draft.value).trim()
      if (!value || (kind === 'queue' && (!running.value || image.value || files.value.length)))
        return
      if (new TextEncoder().encode(value).length > 4096) {
        notice.value = '排队消息最多 4096 字节，请缩短后重试。'
        return
      }
    }
    stop()
    busy.value = true
    pendingReview = false
    notice.value = ''
    const action = {
      kind,
      answers:
        kind === 'answer' ? answers.value : kind === 'asyncAnswer' ? asyncAnswers.value : undefined,
      patch:
        (kind === 'accept' || kind === 'acceptForSession') &&
        ['file', 'permission'].includes(approval.value?.type || '')
          ? approval.value?.command
          : undefined,
      batch:
        kind === 'acceptAll'
          ? batchAcceptApprovals.value.map((item) => ({
              key: item.key,
              patch: ['file', 'permission'].includes(item.type) ? item.command : undefined,
            }))
          : kind === 'declineAll'
            ? batchDeclineApprovals.value.map((item) => ({ key: item.key }))
            : undefined,
      nonce: crypto.randomUUID(),
      turn: last.value?.id,
      steerOnly: (kind === 'send' || kind === 'asyncAnswer') && running.value,
      key: kind === 'speed' ? undefined : kind === 'asyncAnswer' ? data.value?.asyncInput?.key : (key ?? approval.value?.key),
      speed: kind === 'speed' ? key : fresh ? newSpeed.value || undefined : undefined,
      text: kind === 'queue' ? draft.value.trim() : text,
      ...(kind === 'send'
        ? {
            text: sendText,
            model: model.value,
            effort: effort.value,
            approvalPolicy:
              owner.value && approvalPolicy.value && (fresh || !running.value)
                ? approvalPolicy.value
                : undefined,
            image: explicitSend ? '' : image.value,
          }
        : {}),
    }
    let id = ''
    let uploading = kind === 'send' && !explicitSend && files.value.length > 0
    const submittedText = draft.value, submittedImage = image.value
    try {
      const attachments = uploading ? await upload(fresh ? '' : current.value) : undefined
      uploading = false
      if (tracked) {
        const r = {
          nonce: action.nonce,
          at: Date.now(),
          hash: explicitSend ? '' : await draftHash(submittedText, submittedImage),
          queue: kind === 'queue',
        }
        originalFiles = explicitSend ? undefined : files.value.slice()
        receipt.value = r
        try { sessionStorage.setItem(receiptKey(), JSON.stringify(r)) } catch { /* memory still works */ }
      }
      if (fresh) id = await call<string>('start', { action, files: attachments })
      else await call('action', { thread: current.value, action, files: attachments })
      if (tracked) dismissReceipt()
      // An explicit selection is submitted once. Subsequent turns inherit
      // the session settings, including any update from another client.
      if (action.approvalPolicy) approvalPolicy.value = ''
      if (kind === 'send' && !explicitSend) consumeFiles()
      if (
        !explicitSend &&
        (kind === 'send' || kind === 'queue') &&
        draft.value.trim() === action.text &&
        image.value === (action.image || '')
      )
        draft.value = image.value = ''
      notice.value = {
        answer: '已提交回答',
        asyncAnswer: '已提交回答',
        accept: '已提交单次批准',
        acceptForSession: '已提交本会话批准',
        acceptAll: '已批量批准待处理请求',
        declineAll: '已批量拒绝待处理请求',
        cancel: '已请求取消本轮',
        decline: '已提交拒绝',
        send: '',
        speed: '',
        interrupt: '已请求中断',
        queue: '',
        queueStart: '',
        first: '',
        edit: '',
        remove: '',
      }[kind]
      return true
    } catch (e) {
      if (uploading) {
        notice.value = e instanceof Error ? e.message : '附件上传失败，消息未发送。'
        return
      }
      pendingReview = true
      if (kind === 'speed') {
        notice.value = '未确认快速模式变更，请核对电脑端设置。'
        return
      }
      if (e instanceof CodexRejection) {
        if (tracked) dismissReceipt()
        if (
          kind === 'send' &&
          approvalPolicy.value &&
          /approval.?policy|approvalPolicy/i.test(e.message)
        ) {
          approvalPolicy.value = ''
          notice.value = '当前 Codex 不支持所选审批模式，已恢复默认审批模式。' + e.message
          return
        }
        notice.value = 'Codex 未接受本次请求。' + e.message
        return
      }
      if (tracked && receipt.value) return
      notice.value =
        kind === 'queue'
          ? '排队未确认，请检查队列和当前任务。草稿已保留。'
          : kind === 'asyncAnswer'
            ? '回答未确认，请核对问题和最新记录。不会自动重发。'
            : action.steerOnly
              ? '补充未确认，请核对当前任务。草稿已保留。'
              : '操作未确认，请核对最新记录。不会自动重发。'
    } finally {
      busy.value = false
      if (tracked && receipt.value) void checkReceipt()
      if (id) open('chat', id, true)
      else if (kind === 'speed') await refresh()
      else refresh()
    }
  }
  const reconnect = () => {
    if (document.hidden) {
      stopList()
      stop()
      return
    }
    if (!home.value && !document.hidden && !loading.value && paired()) {
      void init()
      return
    }
    if (receipt.value) void checkReceipt()
    if (mode.value !== 'list' && wide.value) void refreshList()
    void refresh()
  }
  const updateLayout = () => {
    if (wide.value === media.matches) return
    wide.value = media.matches
    if (mode.value !== 'list') void refreshList()
  }
  function unlock(e: MessageEvent) {
    if (!e.source && unlockAndroid(e.data)) {
      setDocumentPort(e.ports[0])
      void init()
    }
  }
  onMounted(() => {
    if (nativeAndroid) window.addEventListener('message', unlock)
    else init()
    document.addEventListener('visibilitychange', reconnect)
    window.addEventListener('online', reconnect)
    media.addEventListener('change', updateLayout)
    window.addEventListener('storage', syncPins)
  })
  onUnmounted(() => {
    clearTimeout(initTimer)
    resetReceipt()
    window.removeEventListener('message', unlock)
    historyRequest?.abort()
    stopped = true
    clearFiles()
    stopDownload()
    stopList()
    stop()
    media.removeEventListener('change', updateLayout)
    document.removeEventListener('visibilitychange', reconnect)
    window.removeEventListener('online', reconnect)
    window.removeEventListener('storage', syncPins)
  })
  return {
    wide,
    allProjects,
    listHome,
    listError,
    refreshList,
    overview,
    listReady,
    pinned,
    pin,
    openThread,
    changeProject,
    content,
    archived,
    latest,
    hasNewer: computed(() => !!newer.value.at(-1)?.cursor),
    before,
    fetching,
    loadEarlier,
    expand,
    answers,
    asyncAnswers,
    home,
    threads,
    current,
    owner,
    mode,
    model,
    effort,
    newSpeed,
    approvalPolicy,
    image,
    files,
    progress,
    fileStored, fileSaving, localFiles,
    pauseUpload,
    cancelUpload,
    addFiles,
    loading,
    init,
    open,
    data,
    online,
    error,
    busy,
    receipt,
    receiptMessage,
    checking,
    checkReceipt,
    dismissReceipt,
    draft,
    notice,
    approval,
    batchAcceptApprovals,
    batchDeclineApprovals,
    running,
    interruptedPrompt,
    interruptedHasMedia,
    refresh,
    act,
  }
}
