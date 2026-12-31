<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import {
  ArrowUp,
  ArrowDown,
  ArrowLeft,
  ListPlus,
  ListChecks,
  Check,
  ChevronDown,
  ChevronRight,
  CircleCheck,
  CircleSlash,
  Copy,
  Ellipsis,
  Folder,
  Laptop,
  LockKeyhole,
  MessageSquare,
  MessageCircleQuestion,
  PanelLeft,
  RefreshCw,
  ShieldCheck,
  Square,
  SquareTerminal,
  Zap,
  X,
  Globe,
  Pin,
  PenSquare,
  Search,
  Smartphone,
  GitBranch,
  Monitor,
  Plus,
  Paperclip,
  FileText,
} from '@lucide/vue'
import {
  useThread,
  userHasMedia,
  userPromptText,
  type Approval,
  type ApprovalPolicy,
  type Item,
} from './thread'
import PromptQueue from './PromptQueue.vue'
import UsageCard from './UsageCard.vue'
import ConnectionHealth from './ConnectionHealth.vue'
import QuestionSteps from './QuestionSteps.vue'
import QuestionHistory from './QuestionHistory.vue'
import { call, canResumePairing, isDesktopReference, linked, nativeAndroid, type Model, type Speed, type Summary } from './api'
import FileDownload from './FileDownload.vue'
import FileStatus from './FileStatus.vue'
import { sizeLabel, downloadStatus, recentTransfers } from './transfers'
import TransferCenter from './TransferCenter.vue'
import ToolOutput from './ToolOutput.vue'
import Reply from './Reply.vue'
import Diff from './Diff.vue'
import DiffReview from './DiffReview.vue'
import Preview from './Preview.vue'
import WindowList from './WindowList.vue'
import Tools from './Tools.vue'
import Attachment from './Attachment.vue'
import Antigravity from './Antigravity.vue'
import ProjectPicker from './ProjectPicker.vue'
import InlineImage from './InlineImage.vue'
import ImageViewer from './ImageViewer.vue'
import ComposerTools from './ComposerTools.vue'
import ComposerMenu from './ComposerMenu.vue'
import {
  applyFileMention,
  detectComposerTrigger,
  filterCommands,
  parseSlashSubmission,
  type ComposerCapabilities,
  type ComposerCommandId,
  type ComposerMenuItem,
  type ComposerTrigger,
} from './composer'
import AccessibleDialog from './AccessibleDialog.vue'
import LiveRegion from './LiveRegion.vue'
import { isImageFile, type Picture } from './pictures'
import { useFocusRestoration } from './useFocusRestoration'
const {
  changeProject,
  overview,
  wide,
  allProjects,
  listHome,
  listError,
  refreshList,
  listReady,
  pinned,
  pin,
  openThread,
  content,
  archived,
  latest,
  hasNewer,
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
  addFiles,
  pauseUpload,
  cancelUpload,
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
} = useThread()
const sheet = ref<InstanceType<typeof AccessibleDialog>>()
const desktop = ref<InstanceType<typeof Antigravity>>()
const inGravity = computed(() => !!desktop.value?.shown)
const selectedRow = computed(() => inGravity.value ? desktop.value?.selected?.reference : current.value)
function showGravity(reference: string) {
  if (!desktop.value || batchDialog.value?.open) return false
  gravityMenu.value = false
  full('')
  picture.value = undefined
  panelFocus.clear()
  closeComposerMenu(true)
  return desktop.value.openNotice(reference)
}
function leaveGravity() {
  desktop.value?.close()
  if (!wide.value && mode.value !== 'list') open('list')
}
function refreshSessions() {
  void refreshList()
  void desktop.value?.syncList()
}
const initialDesktop = new URLSearchParams(location.search).get('thread') || ''
if (isDesktopReference(initialDesktop)) {
  watch(desktop, instance => instance && showGravity(initialDesktop), { once: true, flush: 'post' })
}
const hostInputId = useId()
const workspaceEl = ref<HTMLElement>()
let sheetTrigger: HTMLElement | null = null
const panelFocus = useFocusRestoration({
  fallback: () => document.getElementById('main-content'),
})
const picture = ref<Picture>()
watch([current, () => home.value?.device.id, () => home.value?.projectId], () => {
  picture.value = undefined
  panel.value = ''
  panelFocus.clear()
})
function viewFile(path: string) {
  picture.value = localPicture(path)
}
function localPicture(path: string, item?: Item): Picture {
  return {
    name: path.split('/').pop() || '图片',
    path,
    turn: item?.viewTurn,
    id: item?.id,
  }
}
function viewable(item: Item) {
  return (
    (item.imageTurn && (item.type === 'imageGeneration' || (item.toolImages && owner.value))) ||
    (owner.value && item.type === 'imageView' && item.text && isImageFile(item.text))
  )
}
const history = ref<HTMLElement>()
const editor = ref<HTMLTextAreaElement>()
const searchInput = ref<HTMLInputElement>()
const isMac = /Mac|iPhone|iPad|iPod/i.test(navigator.platform || navigator.userAgent)
const shortcut = {
  newThread: isMac ? '⌥N' : 'Alt+N',
  files: isMac ? '⌘⇧F' : 'Ctrl+Shift+F',
  git: isMac ? '⌘⇧D' : 'Ctrl+Shift+D',
  shell: isMac ? '⌃`' : 'Ctrl+`',
  search: isMac ? '⌘K' : 'Ctrl+K',
  stop: 'Esc',
}
const away = ref(false)
const queueOpen = ref(false)
const waiting = computed(() => !!(approval.value || data.value?.desktop))
const collapsed = ref(true)
const optional = computed(() =>
  !waiting.value && data.value?.writable ? data.value.asyncInput : undefined,
)
const answering = computed(() => !!optional.value && !collapsed.value)
watch(
  () => data.value?.asyncInput?.key,
  (key, old) => {
    if (!key || !old)
      collapsed.value =
        !key ||
        !running.value ||
        !!draft.value ||
        !!image.value ||
        !!files.value.length ||
        document.activeElement === editor.value
  },
)
watch(running, (active) => {
  // A response to a completed turn starts a new one. Require a deliberate reopen.
  if (!active && data.value?.asyncInput) collapsed.value = true
})
const asking = computed(() => approval.value?.type === 'input' || approval.value?.type === 'mcp')
// A numbered question in ordinary prose is not a server request. These
// shortcuts only put the selected line into the existing draft.
const suggestions = computed(() => {
  const last = content.value.at(-1)
  if (
    archived.value ||
    last?.type !== 'agentMessage' ||
    last.questions?.length ||
    last.detail ||
    !last.text ||
    waiting.value ||
    !data.value?.writable ||
    data.value.turns.at(-1)?.status !== 'completed'
  )
    return []
  const lines = last.text
    .trim()
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean)
  const choices: string[] = []
  while (lines.length && choices.length <= 5) {
    const match = lines.at(-1)?.match(/^([1-5A-E])[.、)）]\s*(.{1,60})$/)
    if (!match) break
    choices.unshift(match[2].replace(/\*\*/g, ''))
    lines.pop()
  }
  return choices.length >= 2 && choices.length <= 5 && /[?？]\**$/.test(lines.at(-1) || '')
    ? choices
    : []
})
function chooseSuggestion(value: string) {
  insert(value)
  editor.value?.focus()
}
const rows = computed(() => {
  const result: { work: boolean; items: Item[] }[] = []
  for (const item of content.value) {
    const work =
      (!viewable(item) && !!item.label) ||
      item.type === 'commandExecution' ||
      item.type === 'fileChange'
    if (work && result.at(-1)?.work && result.at(-1)!.items.length < 24) result.at(-1)!.items.push(item)
    else result.push({ work, items: [item] })
  }
  return result
})
function bottom() {
  if (archived.value) {
    latest()
    void nextTick(bottom)
    return
  }
  const el = history.value
  if (el) el.scrollTop = el.scrollHeight
  away.value = false
}
function trackScroll() {
  const el = history.value
  away.value = !!el && el.scrollHeight - el.clientHeight - el.scrollTop > 140
}
watch([current, waiting], () => {
  queueOpen.value = false
  away.value = false
})
const panel = ref<'' | 'devices' | 'files' | 'git' | 'shell' | 'preview'>('')
const dockMedia = window.matchMedia('(min-width: 1200px)')
const canDock = ref(dockMedia.matches)
const updateDock = () => {
  canDock.value = dockMedia.matches
}
const dockedGit = computed(() => panel.value === 'git' && canDock.value && wide.value)
const chatHidden = computed(() => inGravity.value || (!!panel.value && !dockedGit.value))
function fitEditor() {
  const el = editor.value
  if (!el || chatHidden.value) return
  el.style.height = 'auto'
  // v-show can still be hidden while the return from a tool is committing.
  const height = el.scrollHeight
  if (height) el.style.height = height + 'px'
}
function resizeContent() {
  if (chatHidden.value) return
  fitEditor()
  // A resize may arrive before the scroll event for a reader moving up.
  // Measure the new position without forcing the timeline to the bottom.
  trackScroll()
}
watch(
  [draft, editor],
  () => {
    fitEditor()
    if (editor.value && !chatHidden.value && !away.value && !waiting.value && !archived.value) bottom()
  },
  { flush: 'post' },
)
function onKeydown(e: KeyboardEvent) {
  // All modal dialogs own their keyboard events, including the image viewer,
  // screenshot editor and full-screen diagrams. Let native Escape close them.
  if (!home.value || !wide.value || e.isComposing || e.keyCode === 229 || e.repeat ||
      e.defaultPrevented || document.querySelector('dialog[open]')) return
  const target = e.target instanceof HTMLElement ? e.target : document.activeElement
  const editing = target instanceof HTMLElement &&
    (target.matches('input, textarea, select') || target.isContentEditable)
  if (e.key === 'Escape' && !e.metaKey && !e.ctrlKey && !e.altKey && !e.shiftKey) {
    if (panel.value) {
      e.preventDefault()
      full('')
      return
    }
    if (editing) {
      target.blur()
      return
    }
    if (!inGravity.value && running.value && !waiting.value && !hasDraft.value && !receipt.value &&
        !data.value?.asyncInput && online.value && !busy.value && data.value?.writable) {
      e.preventDefault()
      void act('interrupt')
    }
    return
  }
  const key = e.key.toLowerCase()
  const mod = (e.metaKey || e.ctrlKey) && !e.altKey
  if (mod && !e.shiftKey && key === 'k') {
    if (searchInput.value) {
      e.preventDefault()
      searchInput.value.focus()
      searchInput.value.select()
    }
    return
  }
  // Option+N is a dead key in several macOS input layouts.
  if (editing) return
  if (e.altKey && !e.metaKey && !e.ctrlKey && !e.shiftKey && (e.code === 'KeyN' || key === 'n')) {
    if (inGravity.value || gravityOnly.value) {
      e.preventDefault()
      if (inGravity.value && desktop.value?.starter) showGravity(desktop.value.starter.reference)
      else if (gravityTrigger.value) startGravity()
    } else if ((listHome.value?.project || allProjects.value) && home.value.control && !busy.value) {
      e.preventDefault()
      startNew()
    }
    return
  }
  if (inGravity.value || !owner.value || overview.value) return
  if (mod && e.shiftKey && (key === 'd' || e.code === 'KeyD')) {
    if (home.value.project && !home.value.lab) {
      e.preventDefault()
      full(panel.value === 'git' ? '' : 'git')
    }
    return
  }
  if (mod && e.shiftKey && (key === 'f' || e.code === 'KeyF')) {
    if (home.value.project && !home.value.lab) {
      e.preventDefault()
      full(panel.value === 'files' ? '' : 'files')
    }
    return
  }
  if (e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && (e.key === '`' || e.code === 'Backquote')) {
    if (home.value.terminal) {
      e.preventDefault()
      full(panel.value === 'shell' ? '' : 'shell')
    }
  }
}
watch([wide, panel, dockedGit, inGravity], () => nextTick(resizeContent))
onMounted(() => {
  window.addEventListener('resize', resizeContent)
  window.addEventListener('keydown', onKeydown)
  dockMedia.addEventListener('change', updateDock)
})
onUnmounted(() => {
  window.removeEventListener('resize', resizeContent)
  window.removeEventListener('keydown', onKeydown)
  dockMedia.removeEventListener('change', updateDock)
})
const filePicker = ref<HTMLInputElement>()
const dragging = ref(false)
const canDownload = computed(() => owner.value && home.value?.project && !home.value.lab)
const transfer = computed(() => canDownload.value && (!nativeAndroid || /ThreadlineAndroid\/(?:[4-9]|\d{2,})\b/.test(navigator.userAgent)))
const canAttach = computed(
  () =>
    transfer.value &&
    !busy.value &&
    !waiting.value &&
    !answering.value &&
    !chatHidden.value &&
    (mode.value === 'new' || (mode.value === 'chat' && data.value?.writable)),
)
const hasDraft = computed(() => !!draft.value.trim() || !!image.value || !!files.value.length)
function attach(list?: FileList | null) {
  if (!list?.length || !canAttach.value) return
  notice.value = addFiles(list)
  editor.value?.focus()
}
function pickFiles(e: Event) {
  const input = e.target as HTMLInputElement
  attach(input.files)
  input.value = ''
}
function drag(e: DragEvent) {
  if (!e.dataTransfer?.types.includes('Files')) return
  e.preventDefault()
  e.dataTransfer.dropEffect = canAttach.value ? 'copy' : 'none'
  dragging.value = !!canAttach.value
}
function drop(e: DragEvent) {
  dragging.value = false
  if (!e.dataTransfer?.types.includes('Files')) return
  e.preventDefault()
  if (!canAttach.value) return
  if (Array.from(e.dataTransfer.items || []).some((i) => i.webkitGetAsEntry?.()?.isDirectory)) {
    notice.value = '文件夹请先压缩为 ZIP 再添加。'
    return
  }
  attach(e.dataTransfer.files)
}
function paste(e: ClipboardEvent) {
  if (!canAttach.value || !e.clipboardData?.files.length) return
  e.preventDefault()
  attach(e.clipboardData.files)
}
watch(canAttach, () => {
  dragging.value = false
})
async function submit() {
  const slash = parseSlashSubmission(draft.value, composerCap.value)
  if (slash) {
    await runComposerCommand(slash.id, slash.arg)
    return
  }
  closeComposerMenu(false)
  if (waiting.value) {
    if (await act('queue')) queueOpen.value = false
  } else if (await act('send')) bottom()
}
const canSearchFiles = computed(
  () => !!(owner.value && home.value?.project && !home.value.lab && !overview.value),
)
// Single-thread and lab hosts can still preview without a project folder.
const canPreview = computed(() => {
  const cfg = home.value
  return !!cfg && owner.value && !overview.value &&
    !cfg.projects?.some((p) => p.id === cfg.projectId && p.projectless)
})
const composerCap = computed<ComposerCapabilities>(() => ({
  owner: owner.value,
  project: !!home.value?.project,
  lab: !!home.value?.lab,
  overview: overview.value,
  terminal: !!home.value?.terminal,
  preview: canPreview.value,
  control: !!home.value?.control,
  writableChat: mode.value === 'chat' && !!data.value?.writable,
  running: running.value,
}))
const composerTrigger = ref<ComposerTrigger | null>(null)
const composerDismissed = ref('')
const fileMatches = ref<string[]>([])
const fileSearching = ref(false)
const menuIndex = ref(0)
let fileSearchTimer: number | undefined
let fileSearchRequest: AbortController | undefined
function triggerKey(t: ComposerTrigger) {
  return `${t.type}:${t.start}:${t.query}`
}
function cancelFileSearch() {
  if (fileSearchTimer !== undefined) {
    window.clearTimeout(fileSearchTimer)
    fileSearchTimer = undefined
  }
  fileSearchRequest?.abort()
  fileSearchRequest = undefined
  fileSearching.value = false
}
function closeComposerMenu(dismiss = false) {
  if (dismiss && composerTrigger.value) {
    composerDismissed.value = triggerKey(composerTrigger.value)
  }
  composerTrigger.value = null
  fileMatches.value = []
  cancelFileSearch()
}
const menuItems = computed<ComposerMenuItem[]>(() => {
  const t = composerTrigger.value
  if (!t) return []
  if (t.type === 'command') return filterCommands(t.query, t.arg, composerCap.value)
  return fileMatches.value.map((p) => ({ id: 'file:' + p, label: p, path: p }))
})
const menuOpen = computed(() => !!(composerTrigger.value && !busy.value && !panel.value))
watch(menuItems, (items) => {
  if (menuIndex.value >= items.length) menuIndex.value = 0
})
function scheduleFileSearch(q: string) {
  cancelFileSearch()
  if (!canSearchFiles.value) {
    fileMatches.value = []
    return
  }
  fileSearching.value = true
  fileSearchTimer = window.setTimeout(async () => {
    fileSearchTimer = undefined
    const req = (fileSearchRequest = new AbortController())
    try {
      const results = await call<string[]>('files.search', { input: q }, req.signal)
      if (req.signal.aborted) return
      fileMatches.value = Array.isArray(results) ? results : []
    } catch {
      if (!req.signal.aborted) fileMatches.value = []
    } finally {
      if (fileSearchRequest === req) {
        fileSearchRequest = undefined
        fileSearching.value = false
      }
    }
  }, 120)
}
function updateComposerMenu() {
  const el = editor.value
  if (!el || el.selectionStart !== el.selectionEnd) {
    closeComposerMenu(false)
    return
  }
  const next = detectComposerTrigger(draft.value, el.selectionStart, canSearchFiles.value)
  if (!next) {
    composerDismissed.value = ''
    closeComposerMenu(false)
    return
  }
  const key = triggerKey(next)
  if (key === composerDismissed.value) {
    composerTrigger.value = null
    cancelFileSearch()
    return
  }
  composerDismissed.value = ''
  const prev = composerTrigger.value
  const changed = !prev || prev.type !== next.type || prev.query !== next.query
  composerTrigger.value = next
  if (changed) menuIndex.value = 0
  if (next.type === 'file') {
    if (changed) scheduleFileSearch(next.query)
  } else {
    cancelFileSearch()
  }
}
async function runComposerCommand(id: ComposerCommandId, arg = '') {
  draft.value = ''
  closeComposerMenu(false)
  switch (id) {
    case 'new':
      startNew()
      break
    case 'model':
      void details(true)
      break
    case 'git':
      full('git')
      break
    case 'files':
      full('files')
      break
    case 'shell':
      full('shell')
      break
    case 'preview':
      full('preview')
      break
    case 'rename':
      if (arg) {
        editingName.value = arg
        await rename()
      } else {
        await details(false)
        startRename()
      }
      break
    case 'stop':
      void act('interrupt')
      break
    case 'clear':
      draft.value = ''
      await nextTick()
      editor.value?.focus()
      break
  }
}
function selectComposerItem(item: ComposerMenuItem) {
  const active = composerTrigger.value
  if (item.commandId) {
    const arg = active?.type === 'command' ? active.arg : ''
    void runComposerCommand(item.commandId, arg)
    return
  }
  if (item.path && active?.type === 'file') {
    const applied = applyFileMention(draft.value, active.start, active.end, item.path)
    draft.value = applied.text
    closeComposerMenu(false)
    void nextTick(() => {
      const el = editor.value
      if (el) {
        el.focus()
        el.setSelectionRange(applied.caret, applied.caret)
      }
    })
  }
}
function insertTrigger(char: '@' | '/') {
  if (char === '@' && !canSearchFiles.value) return
  if (menuOpen.value && composerTrigger.value?.type === (char === '@' ? 'file' : 'command')) {
    closeComposerMenu(true)
    editor.value?.focus()
    return
  }
  composerDismissed.value = ''
  const el = editor.value
  if (char === '/') {
    if (!draft.value.startsWith('/')) draft.value = '/' + draft.value
    void nextTick(() => {
      if (el) {
        el.focus()
        el.setSelectionRange(1, 1)
        updateComposerMenu()
      }
    })
    return
  }
  const start = el ? el.selectionStart : draft.value.length
  const end = el ? el.selectionEnd : draft.value.length
  const before = draft.value.slice(0, start)
  const prefix = before.length > 0 && !/\s$/.test(before) ? ' @' : '@'
  const nextPos = start + prefix.length
  draft.value = before + prefix + draft.value.slice(end)
  void nextTick(() => {
    if (el) {
      el.focus()
      el.setSelectionRange(nextPos, nextPos)
      updateComposerMenu()
    }
  })
}
function onEditorKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  if (menuOpen.value) {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      if (menuItems.value.length) menuIndex.value = (menuIndex.value + 1) % menuItems.value.length
      return
    }
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      if (menuItems.value.length)
        menuIndex.value = (menuIndex.value - 1 + menuItems.value.length) % menuItems.value.length
      return
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      closeComposerMenu(true)
      return
    }
    if (e.key === 'Tab' && menuItems.value.length) {
      e.preventDefault()
      selectComposerItem(menuItems.value[menuIndex.value] || menuItems.value[0])
      return
    }
    if (e.key === 'Enter') {
      if (menuItems.value.length) {
        e.preventDefault()
        selectComposerItem(menuItems.value[menuIndex.value] || menuItems.value[0])
        return
      }
      if ((e.metaKey || e.ctrlKey) && composerTrigger.value?.type === 'command') {
        e.preventDefault()
        return
      }
    }
  }
  if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
    e.preventDefault()
    void submit()
  }
}
function onEditorKeyup(e: KeyboardEvent) {
  if (e.key === 'ArrowLeft' || e.key === 'ArrowRight' || e.key === 'Home' || e.key === 'End') {
    updateComposerMenu()
  }
}
// Keep the active heading when the sidebar is filtered to another project.
const activeName = ref('')
watch([current, threads], ([id, list], [previous]) => {
  if (id !== previous) activeName.value = ''
  const name = list.find((t) => t.id === id)?.name
  if (name) activeName.value = name
})
const host = computed(() => (home.value?.lab ? '演练电脑' : home.value?.host))
const title = computed(() =>
  mode.value === 'list'
    ? '会话'
    : mode.value === 'new'
      ? '新建会话'
      : data.value?.name || activeName.value || '当前会话',
)
const provider = computed(() => {
  const id = data.value?.provider
  if (!id) return '未报告'
  if (id === 'openai') return 'OpenAI'
  return id === 'other' ? '自定义' : '自定义（' + id + '）'
})
const status = computed(() =>
  !online.value
    ? '离线'
    : data.value?.external
      ? running.value ? '电脑运行中 · 只读' : '电脑占用 · 只读'
    : !home.value?.control || (data.value && !data.value.writable)
      ? '只读'
      : approval.value
        ? asking.value
          ? '等待回答'
          : '等待审批'
        : running.value
          ? '正在执行'
          : '已连接',
)
const creating = ref(false)
function selectThread(item: Summary) {
  if (busy.value) return
  gravityMenu.value = false
  panel.value = ''
  desktop.value?.close()
  if (item.projectId && item.projectId !== home.value?.projectId) models.value = []
  openThread(item)
}
function startCodex() {
  gravityMenu.value = false
  if (listProvider.value === 'Antigravity') listProvider.value = 'Codex'
  desktop.value?.close()
}
function startNew() {
  if (busy.value || (!allProjects.value && !listHome.value?.project)) return
  if (!allProjects.value) {
    startCodex()
    panel.value = ''
    models.value = []
    open('new')
    return
  }
  creating.value = true
  showModels.value = false
  sheet.value?.showModal()
}
function switchProject(id: string, create = false) {
  if (busy.value) return
  sheet.value?.close()
  renaming.value = false
  query.value = ''
  if (create || !wide.value || mode.value === 'list') {
    models.value = []
    panel.value = ''
  }
  if (create) startCodex()
  changeProject(id, create)
}
let prepending = false
async function earlier(forward = false) {
  const el = history.value
  if (!el || fetching.value || prepending) return
  let restore: (() => void) | undefined
  await loadEarlier(() => {
    // Measure when the reply arrives. The reader and live tail may both
    // have moved while the Mac was collecting the page.
    if (history.value !== el) return
    prepending = true
    const old = el.scrollHeight
    const top = el.scrollTop
    const edge = el.getBoundingClientRect().top
    const anchor = Array.from(el.querySelectorAll('article .reply, article .outgoing, article .work-group, article .turn-issue')).find(
      row => row.getBoundingClientRect().bottom > edge,
    )
    const y = anchor?.getBoundingClientRect().top
    restore = () => {
      if (history.value !== el) return
      el.scrollTop = anchor?.isConnected && y !== undefined
        ? el.scrollTop + anchor.getBoundingClientRect().top - y
        : top + el.scrollHeight - old
      trackScroll()
    }
  }, forward)
  if (!restore) return
  try {
    await nextTick()
    restore()
  } finally {
    prepending = false
  }
}
const copying = ref(''),
  pair = ref(''),
  query = ref(''),
  models = ref<Model[]>([]),
  showModels = ref(false)
const modelErr = ref(''),
  newHost = ref('')
const showAccount = ref(false)
const defaultSpeed = ref<Speed | ''>('')
const speedError = ref('')
const changingSpeed = ref(false)
const speedLabel = (v?: string) =>
  v === 'fast' ? '已开启' : v === 'standard' ? '已关闭' : v === 'other' ? '其他服务档位' : '未报告'
const speed = computed(() => mode.value === 'new' ? newSpeed.value : data.value?.speed || '')
const speedModel = computed(() => {
  const name = model.value || data.value?.model
  return models.value.find(m => name ? m.model === name : m.isDefault)
})
const follows = computed(() => {
  const value = defaultSpeed.value || speedModel.value?.defaultSpeed
  return value === 'fast' && speedModel.value?.supportsFast === false ? '' : value
})
async function changeSpeed(event: Event) {
  const el = event.target as HTMLSelectElement
  const value = el.value
  if (mode.value === 'new') {
    speedError.value = ''
    if (value === '' || value === 'fast' || value === 'standard') newSpeed.value = value
    return
  }
  // Keep the confirmed value selected until the shared App Server replies.
  el.value = speed.value
  if (changingSpeed.value || (value !== 'fast' && value !== 'standard')) return
  const target = current.value
  speedError.value = ''
  changingSpeed.value = true
  try {
    const ok = await act('speed', value)
    if (target === current.value && (!ok || data.value?.speed !== value))
      speedError.value = '未确认变更，请检查 Codex 版本、模型和账号权限。'
  } finally {
    changingSpeed.value = false
  }
}
watch([current, mode, () => home.value?.projectId, () => home.value?.device.id], () => {
  defaultSpeed.value = ''
  speedError.value = ''
})
watch(() => data.value?.speed, () => { speedError.value = '' })
watch(speedModel, selected => {
  if (selected) speedError.value = ''
  if (mode.value === 'new' && newSpeed.value === 'fast' && selected?.supportsFast === false) {
    newSpeed.value = ''
    speedError.value = '所选模型不支持快速模式，已恢复跟随 Codex。'
  }
})
let modelsRequest: AbortController | undefined
function cancelChecks() {
  showAccount.value = false
  modelsRequest?.abort()
}
// Dialog close events can arrive after focus returns and typing resumes.
// Only a context change should also discard the new composer suggestions.
function resetContext() {
  cancelChecks()
  closeComposerMenu(false)
}
onUnmounted(resetContext)
watch([current, () => home.value?.device.id, () => home.value?.projectId], resetContext)
const nativeV5 = /ThreadlineAndroid\/(?:[5-9]|\d{2,})\b/.test(navigator.userAgent)
const shared = ref(0)
function onShare(event: Event) {
  shared.value = Number((event as CustomEvent).detail) || 0
}
function onText(event: Event) {
  const text = (event as CustomEvent).detail
  if (canAttach.value && typeof text === 'string') insert(text)
}
watch([current, () => home.value?.device.id, () => home.value?.projectId], () => {
  recentTransfers.value = []
})
onMounted(() => {
  if (!nativeV5) return
  window.addEventListener('threadkite-share', onShare)
  window.addEventListener('threadkite-text', onText)
  Object.assign(window, {
    threadKiteState: {
      get dirty() {
        return !!(desktop.value?.dirty || hasDraft.value || busy.value || receipt.value || progress.value ||
          downloadStatus.value.active || downloadStatus.value.resume)
      },
    },
    threadKiteOpen(command: string, id: string) {
      if (!home.value) return false
      if (command === 'thread' && isDesktopReference(id)) {
        return showGravity(id)
      }
      if (command === 'thread' && id && id === current.value && mode.value === 'chat') {
        desktop.value?.close()
        full('')
        picture.value = undefined
        return true
      }
      if (command === 'usage' && owner.value) { void details(); return true }
      if (command === 'devices' && owner.value) { full('devices'); return true }
      return false
    },
  })
})
onUnmounted(() => {
  window.removeEventListener('threadkite-share', onShare)
  window.removeEventListener('threadkite-text', onText)
  if (nativeV5) {
    Reflect.deleteProperty(window, 'threadKiteOpen')
    Reflect.deleteProperty(window, 'threadKiteState')
  }
})
const showDevices = nativeV5 && new URLSearchParams(location.search).get('devices') === '1'
if (showDevices || new URLSearchParams(location.search).get('usage') === '1') {
  const stop = watch(home, async (cfg) => {
    if (!cfg) return
    stop()
    await nextTick()
    if (owner.value && !cfg.lab && sheet.value) {
      if (showDevices) full('devices')
      else void details()
    }
  })
}
const peers = ref<{ host: string; online: boolean }[]>([])
async function fetchPeers() {
  if (!owner.value) return
  try {
    const devices = await call<{ host: string; online: boolean }[] | null>('machines')
    peers.value = (devices || []).filter((d) => /^[a-z0-9.-]+$/.test(d.host))
  } catch {
    peers.value = []
  }
}
function peerURL(host: string) {
  const url = new URL(location.origin)
  url.hostname = host
  return url.origin
}
const hosts = ref<string[]>(JSON.parse(localStorage.getItem('tl.hosts') || '[]'))
watch(home, (h) => {
  if (!h) {
    sheet.value?.close()
    panel.value = ''
    query.value = ''
  }
})
const projects = computed(() => new Map(home.value?.projects?.map((p) => [p.id, p.name])))
const projectName = (item: Summary) => projects.value.get(item.projectId || '') || ''
const folder = computed(() =>
  home.value?.projectId ? home.value.folder : data.value?.project || home.value?.folder,
)
function updatedAt(seconds: number) {
  const date = new Date(seconds * 1000)
  return date.toDateString() === new Date().toDateString()
    ? date.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
    : date.toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' })
}
const states = ['全部','待处理','运行中','失败','已完成']
const stateFilter = ref('全部')
const listProvider = ref('全部来源')
const gravityOnly = computed(() => listProvider.value === 'Antigravity')
const gravityMenu = ref(false)
const gravityTrigger = ref<HTMLButtonElement>()
const gravityOptions = ref<HTMLElement>()
watch([listProvider, () => listHome.value?.projectId, allProjects, wide], () => {
  gravityMenu.value = false
})
const codexNewLabel = computed(() => desktop.value?.choices.length ? '新建 Codex 会话' : '新建会话')
watch(() => desktop.value?.choices.length, count => {
  if (!count) listProvider.value = '全部来源'
})
const desktopPins = ref<string[]>([])
const desktopPinKey = () => 'tl.gravity.pin.' + home.value?.device.id
watch(() => home.value?.device.id, () => {
  listProvider.value = '全部来源'
  desktopPins.value = []
  try {
    const pins = JSON.parse(localStorage.getItem(desktopPinKey()) || '[]')
    if (Array.isArray(pins)) desktopPins.value = pins.filter(isDesktopReference)
  } catch { /* Browser storage is optional. */ }
}, {immediate:true})
function pinRow(id: string) {
  if (!isDesktopReference(id)) return pin(id)
  desktopPins.value = desktopPins.value.includes(id)
    ? desktopPins.value.filter(v => v !== id) : [...desktopPins.value, id]
  try { localStorage.setItem(desktopPinKey(), JSON.stringify(desktopPins.value)) } catch { /* session only */ }
}
const allPins = computed(() => new Set([...pinned.value, ...desktopPins.value]))
const gravityThreads = computed<Summary[]>(() => (desktop.value?.choices || [])
  .filter(t => (!t.kind || t.kind === 'independent') &&
    (allProjects.value || (listHome.value?.projectId || '') === (t.projectId || '')))
  .map(t => ({
    id: t.reference, name: t.name, projectId: t.projectId, updatedAt: t.updatedAt || 0,
    pending: t.state === 'pending' ? 1 : 0,
    outcome: t.state === 'failed' ? 'failed' : t.state === 'done' ? 'completed' : '',
    status: {type: ['running','tool'].includes(t.state || '') ? 'active' : t.state || ''}
  })))
const gravityStarts = computed(() => (desktop.value?.choices || []).filter(t =>
  (t.kind === 'workspace' || t.kind === 'create') &&
  (allProjects.value || (t.projectId || '') === (listHome.value?.projectId || ''))))
watch(() => gravityStarts.value.length, count => {
  if (count < 2) gravityMenu.value = false
})
function startGravity() {
  if (gravityStarts.value.length === 1) {
    showGravity(gravityStarts.value[0].reference)
    return
  }
  gravityMenu.value = !gravityMenu.value
  if (gravityMenu.value) void nextTick(() => gravityOptions.value?.querySelector('button')?.focus())
}
function closeGravityMenu() {
  gravityMenu.value = false
  gravityTrigger.value?.focus()
}
function taskState(t: Summary) {
  if (t.pending) return '待处理'
  if (t.status?.type === 'active') return '运行中'
  if (t.outcome === 'failed' || t.status?.type === 'systemError') return '失败'
  if (t.outcome === 'completed') return '已完成'
  return ''
}
const priority = (item: Summary) => (item.pending ? 2 : item.status?.type === 'active' ? 1 : 0)
const groups = computed(() => {
  const term = query.value.trim().toLowerCase()
  const pins = allPins.value
  const top: Summary[] = [],
    rest: Summary[] = []
  const entries = listProvider.value === 'Antigravity' ? gravityThreads.value
    : listProvider.value === 'Codex' || !gravityThreads.value.length ? threads.value
    : [...threads.value, ...gravityThreads.value].sort((a,b) => b.updatedAt - a.updatedAt)
  for (const t of entries) {
    if (stateFilter.value !== '全部' && taskState(t) !== stateFilter.value) continue
    if (
      term &&
      !t.name.toLowerCase().includes(term) &&
      !(isDesktopReference(t.id) && 'antigravity'.includes(term)) &&
      !(allProjects.value && projectName(t).toLowerCase().includes(term))
    )
      continue
    if (pins.has(t.id)) top.push(t)
    else rest.push(t)
  }
  const result = [{ name: '置顶', items: top }]
  if (allProjects.value) {
    rest.sort((a, b) => priority(b) - priority(a))
    result.push({ name: '最近', items: rest })
  } else {
    const today = new Date().setHours(0, 0, 0, 0)
    result.push(
      { name: '待处理', items: rest.filter((t) => t.pending) },
      { name: '今天', items: rest.filter((t) => !t.pending && t.updatedAt * 1000 >= today) },
      { name: '更早', items: rest.filter((t) => !t.pending && t.updatedAt * 1000 < today) },
    )
  }
  return result.filter(
    (g) =>
      g.items.length || (allProjects.value && !term && threads.value.length && g.name === '置顶'),
  )
})
function setHosts(value?: string) {
  try {
    if (value) hosts.value = hosts.value.filter((h) => h !== value)
    else {
      const u = new URL(newHost.value)
      if (u.protocol !== 'https:' || u.origin === location.origin || u.username || u.password)
        throw Error()
      hosts.value = [...new Set([...hosts.value, u.origin])]
      newHost.value = ''
    }
    localStorage.setItem('tl.hosts', JSON.stringify(hosts.value))
  } catch {
    notice.value = '请填写另一台电脑的 HTTPS 站点地址。'
  }
}
function full(p: typeof panel.value) {
  if (p) {
    if (!panel.value) {
      const active = document.activeElement instanceof HTMLElement ? document.activeElement : null
      const trigger =
        sheet.value?.open && active && sheet.value.contains(active) ? sheetTrigger : active
      panelFocus.capture(trigger)
    }
    sheet.value?.close()
    panel.value = p
    void panelFocus.focusInto(() =>
      workspaceEl.value?.querySelector<HTMLElement>(
        dockedGit.value ? ':scope > .review-drawer' : ':scope > .surface:not(.conversation)',
      ),
    )
    return
  }
  sheet.value?.close()
  const wasOpen = !!panel.value
  panel.value = ''
  if (wasOpen) void panelFocus.restore()
}
function skipToMain() {
  const main = !panel.value || dockedGit.value
    ? document.getElementById('main-content')
    : workspaceEl.value?.querySelector<HTMLElement>(':scope > .surface:not(.conversation) main')
  main?.focus()
}
async function details(modelSheet = false) {
  if (!sheet.value?.open && document.activeElement instanceof HTMLElement) {
    sheetTrigger = document.activeElement
  }
  cancelChecks()
  creating.value = false
  showModels.value = modelSheet
  if (!modelSheet) void fetchPeers()
  showAccount.value = true
  if (!sheet.value?.open) sheet.value?.showModal()
  if (modelSheet) {
    const req = (modelsRequest = new AbortController())
    models.value = []
    modelErr.value = '正在从 Codex 读取模型…'
    try {
      const reply = await call<Model[] | { models: Model[]; speed: Speed | '' }>(
        'models', { thread: current.value, mode: 'speed' }, req.signal,
      )
      if (req.signal.aborted) return
      const available = Array.isArray(reply) ? reply : reply.models
      defaultSpeed.value = Array.isArray(reply) ? '' : reply.speed
      models.value = available
      modelErr.value = ''
      const selected = available.find((v) => v.model === model.value)
      if (model.value && !selected) {
        model.value = effort.value = ''
        modelErr.value = '原模型已不在当前列表，已改为跟随 Codex。'
      } else if (
        effort.value &&
        !selected?.supportedReasoningEfforts?.some((e) => e.reasoningEffort === effort.value)
      ) {
        effort.value = ''
        modelErr.value = '当前模型不再支持原思考强度，已恢复默认。'
      }
    } catch {
      if (!req.signal.aborted) modelErr.value = '无法读取模型列表，已保留当前选择。请检查电脑端配置。'
    }
  }
}
async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copying.value = text
    setTimeout(() => (copying.value = ''), 1800)
  } catch {
    notice.value = '无法复制，请长按选择文本。'
  }
}
const handoffHelp = computed(() => !inGravity.value && !home.value?.lab && home.value?.control &&
  (data.value ? !data.value.writable && !data.value.resumable : threads.value.some(t => t.external)))
const readOnlyLabel = computed(() => {
  if (!home.value?.control) return '只读模式 · 当前连接未开放控制'
  if (!owner.value) return '只读模式 · 请机主先接入原会话'
  if (!home.value.shared && !home.value.lab) return '只读模式 · 未连接共享服务'
  return '只读模式 · 原会话尚未接入'
})
async function retry() {
  if (busy.value) return
  const restore = !!data.value?.resumable && owner.value
  busy.value = true
  try {
    await call(restore ? 'thread.restore' : 'retry', { thread: current.value })
    notice.value = '已接入原会话'
  } catch {
    notice.value = '暂时无法接续。请核对登录账号和共享服务，等原窗口释放会话后再试。'
  } finally {
    busy.value = false
    refresh()
  }
}
function insert(text: string, keepDrawer = false) {
  draft.value = [draft.value, text].filter(Boolean).join('\n')
  if (!keepDrawer) {
    panel.value = ''
    panelFocus.clear()
  }
  notice.value = '已放入草稿，核对后再发送。'
  void nextTick(() => editor.value?.focus())
}
const canRetry = computed(
  () =>
    online.value &&
    !busy.value &&
    !running.value &&
    !waiting.value &&
    !receipt.value &&
    !!data.value?.writable,
)
async function retryPrompt(text: string, hasMedia = false) {
  const prompt = text.trim()
  if (!prompt || !canRetry.value) return
  if (await act('send', undefined, prompt)) {
    if (hasMedia) notice.value = '已重新发送文字内容，原图片或附件未包含。'
    bottom()
  }
}
function editPrompt(text: string, hasMedia = false) {
  const prompt = text.trim()
  if (!prompt || !data.value?.writable) return
  if (draft.value.trim() !== prompt) {
    draft.value = [draft.value, prompt].filter(Boolean).join('\n')
  }
  panel.value = ''
  notice.value = hasMedia
    ? '已将文字内容填入草稿（不含原图片或附件），核对后再发送。'
    : '已放入草稿，核对后再发送。'
  void nextTick(() => editor.value?.focus())
}
watch(
  () => [content.value.length, approval.value?.key, content.value.at(-1)?.text],
  async () => {
    if (prepending || archived.value) return
    const el = history.value
    const nearBottom = !el || el.scrollHeight - el.scrollTop - el.clientHeight < 110
    await nextTick()
    if (
      nearBottom &&
      history.value &&
      mode.value === 'chat' &&
      (!fetching.value || fetching.value === 'older')
    )
      history.value.scrollTop = history.value.scrollHeight
  },
)
function refreshAndClose() {
  refresh()
  sheet.value?.close()
}
const editingName = ref('')
const activityStatus: Record<string, string> = {
  completed: '已完成',
  failed: '未完成',
  inProgress: '进行中',
}
const renaming = ref(false)
function startRename() {
  editingName.value = title.value
  renaming.value = true
}
async function rename() {
  if (!data.value?.writable || busy.value || !editingName.value.trim()) return
  busy.value = true
  try {
    await call('action', {
      thread: current.value,
      action: {
        kind: 'rename',
        nonce: crypto.randomUUID(),
        text: editingName.value.trim(),
        turn: data.value.turns.at(-1)?.id,
      },
    })
    notice.value = '会话名称已更新'
  } catch {
    notice.value = '名称未确认，请刷新后检查。'
  } finally {
    renaming.value = false
    sheet.value?.close()
    busy.value = false
    refresh()
  }
}
const approvalTitle = {
  mcp: '扩展工具询问',
  command: '允许执行这条命令吗？',
  file: '允许修改这些文件吗？',
  checkpoint: '请亲自确认这条命令',
  stdin: '向运行中的终端写入？',
  network: '允许这次网络访问吗？',
  permission: '授予权限？',
  input: '回答问题',
}
const approvalKindLabel: Record<Approval['type'], string> = {
  mcp: 'MCP',
  command: '命令',
  file: '文件',
  checkpoint: '确认',
  stdin: '终端',
  network: '网络',
  permission: '权限',
  input: '问题',
}
const policyLabels: Record<Exclude<ApprovalPolicy, ''>, string> = {
  untrusted: '仅信任安全命令',
  'on-request': '按需审批',
  'on-failure': '失败时审批',
  never: '从不询问',
}
function policyLabel(policy?: string) {
  if (policy === 'custom') return '自定义审批'
  return policy && policy in policyLabels
    ? policyLabels[policy as Exclude<ApprovalPolicy, ''>]
    : policy || '默认审批'
}
const canAcceptOnce = computed(
  () =>
    !!approval.value &&
    (!approval.value.availableDecisions?.length ||
      approval.value.availableDecisions.includes('accept')),
)
const canAcceptSession = computed(
  () =>
    owner.value &&
    !!approval.value?.availableDecisions?.includes('acceptForSession'),
)
const batchDialog = ref<InstanceType<typeof AccessibleDialog>>()
const reviewedBatch = ref('')
const batchContents = computed(() =>
  owner.value && online.value && batchAcceptApprovals.value.length >= 2
    ? JSON.stringify([current.value, batchAcceptApprovals.value])
    : '',
)
watch(batchContents, (value) => {
  if (reviewedBatch.value && value !== reviewedBatch.value) batchDialog.value?.close()
})
function reviewBatch() {
  if (!batchContents.value) return
  reviewedBatch.value = batchContents.value
  batchDialog.value?.showModal()
}
function confirmBatch() {
  if (!reviewedBatch.value || reviewedBatch.value !== batchContents.value) return
  batchDialog.value?.close()
  reviewedBatch.value = ''
  void act('acceptAll')
}
function approvalPreview(item: Approval) {
  const raw = item.target || item.command || item.reason || approvalTitle[item.type]
  const line = raw.split(/\r?\n/)[0]?.trim() || approvalTitle[item.type]
  return line.length > 64 ? line.slice(0, 64) + '…' : line
}
const listStatus = computed(() => {
  if (!listReady.value && !listError.value && (mode.value !== 'list' || !error.value))
    return '正在读取会话…'
  if (listProvider.value === 'Antigravity' && !gravityThreads.value.length)
    return '还没有可显示的 Antigravity 会话'
  if (listReady.value && !groups.value.some(g => g.items.length))
    return query.value ? '没有匹配的会话' : '暂无会话'
  return ''
})
const queueHint = computed(() => {
  if (running.value && (image.value || files.value.length)) return '附件仅支持立即补充'
  if (files.value.length && !progress.value)
    return '发送时上传到电脑。切换前可暂存 16 MiB 以内的附件。'
  if (running.value && (data.value?.queueFull || (data.value?.queue?.length || 0) >= 8))
    return '队列已满，请先移除一条消息。'
  if (running.value && draft.value.trim() && data.value?.queueMode === 'native')
    return '排队后将同步到 Codex 原生队列'
  if (running.value && draft.value.trim() && data.value?.queueMode === 'local')
    return '当前版本使用代理队列，待发消息仅本机可见'
  return ''
})
</script>
<template>
  <svg width="0" height="0" aria-hidden="true" class="symbols">
    <symbol id="kite" viewBox="0 0 32 32">
      <path fill="currentColor" fill-rule="evenodd" d="M22 1 30.6 11 16.65 22.78 C16.18 26.13 14.06 28.31 9.65 27.61 C6.3 27.11 4.1 28.08 1.4 31 V27.62 C4.2 24.63 6.7 24.55 9.47 25.06 C12.28 25.56 15.3 25.12 16.12 22.19 L10.83 10.82 Z M18.26 5.53 V8.23 L22.96 11 18.26 13.82 V16.53 L25.93 11.68 V10.34 Z" />
    </symbol>
    <symbol id="kite-small" viewBox="0 0 32 32">
      <path fill="currentColor" fill-rule="evenodd" d="M22 0 32 11 17.65 23.5 C16.1 28.61 12.35 28.38 8.85 28.12 C5.65 27.88 3 29.2 0 32 V27.1 C3.6 23.57 6.1 23.45 9.55 24.05 C12 24.4 13.95 24.05 14.9 22.1 L9 10.7 Z M17.3 4.95 V8.85 L21.23 11.35 17.3 13.95 V17.85 L26.15 12.45 V10.25 Z" />
    </symbol>
  </svg>
  <div ref="workspaceEl" class="workspace" :class="{ split: wide && home }">
    <a v-if="wide && home" href="#main-content" class="skip-link" @click.prevent="skipToMain">
      跳到主内容
    </a>
    <main v-if="!home">
      <section class="empty pair">
        <svg class="logo" aria-hidden="true"><use href="#kite" /></svg>
        <h1>ThreadKite</h1>
        <p v-if="loading">正在连接电脑…</p>
        <template v-else-if="nativeAndroid">
          <p role="alert">{{ error || '无法连接电脑，请检查网络与站点。' }}</p>
          <template v-if="nativeV5">
            <a class="native-action" href="/app/retry">重新连接</a>
            <a class="native-action" href="/app/repair">使用新邀请重新配对</a>
          </template>
          <p v-else>请返回应用设置重新配对，或升级 Android 客户端。</p>
        </template>
        <template v-else>
          <p>扫描电脑上的二维码，或粘贴本站配对链接。</p>
          <details>
            <summary>在哪里获取配对链接？<ChevronDown /></summary>
            <p>在电脑上生成一次性邀请，5 分钟内有效。请勿转发。</p>
            <p><strong>Windows</strong> · 在安装包目录打开 PowerShell<code>.\install-windows.ps1 pair</code></p>
            <p><strong>Linux</strong> · 在安装包目录运行<code>./install-linux.sh pair</code></p>
            <p><strong>macOS</strong> · 在菜单栏打开 ThreadKite，选择「配对手机」。</p>
          </details>
          <input
            v-model="pair"
            type="password"
            autocomplete="off"
            aria-label="配对链接"
            placeholder="一次性配对链接"
            @keydown.enter="init(pair)"
          />
          <button class="primary sync" :disabled="!pair && !linked()" @click="init(pair)">
            连接电脑
          </button>
          <p role="alert" v-if="error">{{ error }}</p>
          <a v-if="error && canResumePairing()" class="native-action" href="/">使用原配对连接</a>
        </template>
      </section>
    </main>
    <template v-else>
      <aside v-if="listHome && (wide || (mode === 'list' && !panel && !inGravity))" class="sessions" aria-label="会话列表">
        <template v-if="wide">
          <div class="sidebar-brand">
            <svg class="logo" aria-hidden="true"><use href="#kite-small" /></svg>
            <strong>ThreadKite</strong>
            <button aria-label="刷新会话" title="刷新会话" @click="refreshSessions">
              <RefreshCw />
            </button>
          </div>
          <button
            v-if="(listHome?.project || allProjects) && home.control && !gravityOnly"
            class="new-thread"
            :title="inGravity ? codexNewLabel : `${codexNewLabel} (${shortcut.newThread})`"
            :disabled="busy"
            @click="startNew"
          >
            <PenSquare />{{ codexNewLabel }}
          </button>
        </template>
        <header v-else>
          <button
            v-if="!allProjects && projects.size > 1"
            aria-label="返回全部项目"
            @click="switchProject('')"
          >
            <ArrowLeft />
          </button>
          <button v-else aria-label="刷新会话" @click="refreshSessions"><RefreshCw /></button>
          <h1 class="context-heading">
            <button class="context" @click="details()">
              <strong>会话</strong>
              <small
                ><i :class="{ off: !online }" /><template v-if="!allProjects"
                  >{{ folder }} · </template
                >{{ host }}</small
              >
            </button>
          </h1>
          <button aria-label="连接详情" @click="details()"><Ellipsis /></button>
        </header>
        <nav class="inbox" aria-label="会话" :key="allProjects ? 'all' : listHome.projectId">
          <div class="list-controls">
            <ProjectPicker
              :home="listHome"
              :busy="busy"
              :overview="allProjects"
              @select="switchProject"
            />
            <div v-if="desktop?.choices.length" class="gravity-switch" aria-label="会话来源">
              <button v-for="p in ['全部来源','Codex','Antigravity']" :key="p"
                :aria-pressed="listProvider === p" @click="listProvider = p">{{ p }}</button>
            </div>
            <template v-if="listProvider !== 'Codex'">
              <div v-if="gravityStarts.length" @keydown.esc.stop.prevent="closeGravityMenu">
                <button ref="gravityTrigger" class="gravity-start" :class="{ primary: gravityOnly }"
                  :aria-expanded="gravityStarts.length > 1 ? gravityMenu : undefined"
                  @click="startGravity">
                  <PenSquare />新建 Antigravity {{ gravityStarts.length > 1 ? '' : gravityStarts[0].kind === 'workspace' ? '项目' : '独立' }}对话
                  <ChevronDown v-if="gravityStarts.length > 1" />
                  <small v-else>{{ desktop?.composerHint(gravityStarts[0].reference) }}</small>
                </button>
                <div v-if="gravityMenu" ref="gravityOptions" class="gravity-options" role="group" aria-label="选择项目和对话类型">
                  <button v-for="t in gravityStarts" :key="t.reference" @click="showGravity(t.reference)">
                    <Folder v-if="t.kind === 'workspace'" /><MessageSquare v-else />
                    <span>{{ projects.get(t.projectId) || home.folder }}
                      <small>{{ t.kind === 'workspace' ? '项目对话 · 可访问项目文件' : '独立对话 · 不挂载目录' }}</small>
                    </span>
                    <small v-if="desktop?.composerHint(t.reference)">{{ desktop.composerHint(t.reference) }}</small>
                  </button>
                </div>
              </div>
              <p v-else-if="gravityOnly" class="pin-tip">当前范围没有新建权限，可打开已授权的会话。</p>
              <small v-if="desktop?.badge" class="list-error">Antigravity · {{ desktop.badge }}</small>
            </template>
            <div class="filter">
              <select aria-label="任务状态" v-model="stateFilter" class="state-filter">
                <option v-for="s in states" :key="s" :value="s">{{ s }}</option>
              </select>
              <Search /><input
                ref="searchInput"
                type="search"
                v-model="query"
                aria-label="搜索会话"
                :title="wide ? `搜索会话 (${shortcut.search})` : undefined"
                :placeholder="allProjects ? '按会话或项目名筛选' : '搜索会话'"
              />
            </div>
          </div>
          <p v-if="stateFilter !== '全部' && !groups.some(g => g.items.length)" class="pin-tip">暂无匹配的会话。结果仅统计已接收的任务状态。</p>
          <p v-if="listError" class="list-error" role="status">
            {{ listError }} <button @click="refreshList">重试</button>
          </p>
          <section v-for="g in groups" :key="g.name">
            <h2>{{ g.name }}</h2>
            <p v-if="!g.items.length" class="pin-tip">点会话右侧的图钉，即可在这里快速打开。</p>
            <WindowList :items="g.items" :row-key="(t) => t.id" :estimate="wide ? 46 : 54" v-slot="{ item: t }">
            <div class="row item" :class="{ selected: t.id === selectedRow }">
              <button
                class="thread-link"
                :aria-current="t.id === selectedRow ? 'page' : undefined"
                :title="t.name"
                :disabled="busy"
                @click="isDesktopReference(t.id) ? showGravity(t.id) : selectThread(t)"
              >
                <MessageSquare v-if="!allProjects && !wide" /><span
                  >{{ t.name
                  }}<small v-if="allProjects || isDesktopReference(t.id)" class="thread-project">{{
                    [isDesktopReference(t.id) ? 'Antigravity' : '', desktop?.composerHint(t.id), allProjects ? projectName(t) : ''].filter(Boolean).join(' · ')
                  }}</small></span
                >
                <small v-if="t.questions" class="pending-count">{{
                  t.pending === 1 ? t.questions + ' 题待回答' : t.pending + ' 项待处理'
                }}</small>
                <small v-else-if="t.pending" class="pending-count">{{ t.pending }} 项审批</small
                ><small v-else-if="t.status?.type === 'active'" class="good">{{ t.external ? '电脑运行中' : '进行中' }}</small
                ><small v-else-if="taskState(t)==='失败'">任务失败</small
                ><small v-else-if="t.external">电脑占用</small
                ><small v-else-if="t.status?.type === 'indexed'">只读</small>
                <small v-else>{{ t.updatedAt ? updatedAt(t.updatedAt) : '' }}</small>
              </button>
              <button
                :aria-label="(allPins.has(t.id) ? '取消置顶 ' : '置顶 ') + t.name"
                :class="{ pinned: allPins.has(t.id) }"
                @click="pinRow(t.id)"
              >
                <Pin />
              </button>
            </div>
            </WindowList>
          </section>
          <LiveRegion tag="p" :class="listStatus ? 'caption' : 'sr-only'">
            {{ listStatus }}
          </LiveRegion>
        </nav>

        <button v-if="wide" class="machine" @click="details()">
          <Laptop /><span
            >{{ host
            }}<small><i :class="{ off: !online }" />{{ online ? '已连接' : '离线' }}</small
            ><span class="sr-only"> 电脑连接状态</span></span
          ><ChevronRight />
        </button>
        <footer v-else>
          <div role="status" class="message" v-if="error || notice">
            {{ error || notice
            }}<button aria-label="关闭提示" v-if="!error" @click="notice = ''"><X /></button>
          </div>
          <button v-if="(listHome?.project || allProjects) && home.control && !gravityOnly" class="sync primary" @click="startNew">
            <PenSquare />{{ codexNewLabel }}
          </button>
        </footer>
      </aside>
      <Antigravity
        v-if="owner && home.antigravity?.length"
        ref="desktop"
        :key="home.device.id"
        :home="home"
        :wide="wide"
        :covered="!!panel"
        @back="leaveGravity"
      />
      <Preview
        v-if="panel === 'preview'"
        :folder="folder"
        :share="home.public"
        :writable="!!data?.writable || mode === 'new'"
        @back="full('')"
        @insert="insert"
      />
      <Tools
        v-else-if="panel && !dockedGit"
        :key="panel"
        :panel="panel"
        :home="home"
        @back="full('')"
        @picture="viewFile"
        @insert="insert"
      />
      <ImageViewer
        v-if="picture"
        :picture="picture"
        :thread="current"
        @close="picture = undefined"
      />
      <div
        v-if="wide || mode !== 'list'"
        class="surface conversation"
        :class="{ compose: mode === 'new' }"
        v-show="!chatHidden"
        @dragover="drag"
        @dragenter="drag"
        @drop="drop"
        @dragleave="
          !($event.currentTarget as HTMLElement).contains($event.relatedTarget as Node | null) &&
          (dragging = false)
        "
      >
        <div v-if="dragging" class="file-drop">
          <Paperclip />松开添加到草稿<small>发送时传到 {{ home.folder }}</small>
        </div>
        <header>
          <button v-if="!wide" aria-label="会话列表" :disabled="busy" @click="open('list')">
            <PanelLeft />
          </button>
          <h1 v-if="mode !== 'list' && data" class="context-heading">
            <button class="context" @click="details()">
              <strong>{{ title }}</strong>
              <small v-if="!wide"><i :class="{ off: !online }" />{{ folder }} · {{ host }}</small>
              <small v-else>{{ folder }}</small>
            </button>
          </h1>
          <button v-else class="context" @click="details()">
            <strong>{{
              wide && mode === 'list' ? (overview ? '全部项目' : folder) : title
            }}</strong>
            <small v-if="!wide"><i :class="{ off: !online }" />{{ folder }} · {{ host }}</small>
            <small v-else-if="mode !== 'list'">{{ folder }}</small>
          </button>
          <div class="workspace-actions" v-if="wide && owner && !overview">
            <button
              v-if="home.project && !home.lab"
              aria-label="打开项目文件"
              :title="`项目文件 (${shortcut.files})`"
              @click="full('files')"
            >
              <Folder />
            </button>
            <button
              v-if="home.project && !home.lab"
              aria-label="查看 Git 改动"
              :title="`Git 改动 (${shortcut.git})`"
              :class="{ active: dockedGit }"
              :aria-pressed="dockedGit"
              @click="full(panel === 'git' ? '' : 'git')"
            >
              <GitBranch />
            </button>
            <button
              v-if="home.terminal"
              aria-label="打开终端"
              :title="`终端 (${shortcut.shell})`"
              @click="full('shell')"
            >
              <SquareTerminal />
            </button>
            <button v-if="canPreview" aria-label="打开网页预览" title="网页预览" @click="full('preview')">
              <Globe />
            </button>
          </div>
          <button aria-label="连接详情" title="连接详情" @click="details()"><Ellipsis /></button>
        </header>
        <main v-if="mode === 'list'" :id="inGravity ? undefined : 'main-content'" tabindex="-1" class="welcome">
          <section v-if="gravityOnly">
            <svg class="logo" aria-hidden="true"><use href="#kite" /></svg>
            <h1>Antigravity</h1>
            <p>{{ gravityStarts.length ? '从侧栏选择会话，或新建 Gemini 对话。' : '从侧栏选择已授权的 Gemini 会话。' }}</p>
          </section>
          <section v-else>
            <svg class="logo" aria-hidden="true"><use href="#kite" /></svg>
            <h1>{{ home.control && (overview || home.project) ? '今天要做什么？' : '选择会话' }}</h1>
            <template v-if="home.control && (overview || home.project)">
              <p v-if="overview">选择一个项目，开始新会话</p>
              <div v-if="overview" class="project-grid">
                <button
                  v-for="p in home.projects?.filter(p => !p.projectless)"
                  :key="p.id"
                  @click="switchProject(p.id, true)"
                  :title="p.name"
                >
                  <Folder /><span>{{ p.name }}</span
                  ><ChevronRight />
                </button>
              </div>
              <button v-else class="project-start" @click="startNew">
                <PenSquare />在当前项目新建会话
              </button>
            </template>
            <p v-else>从左侧打开要查看的对话</p>
          </section>
        </main>
        <main v-else :id="inGravity ? undefined : 'main-content'" tabindex="-1" ref="history" class="history" @scroll.passive="trackScroll">
          <section v-if="!data" class="empty">
            <svg class="logo" aria-hidden="true"><use href="#kite" /></svg>
            <h1>{{ mode === 'new' ? '今天要做什么？' : '正在读取会话' }}</h1>
            <p v-if="mode === 'new'">
              {{ home.folder }}<template v-if="!wide"> · {{ host }}</template>
            </p>
            <button v-else-if="error" @click="refresh()"><RefreshCw />重新连接</button>
          </section>
          <template v-else>
            <button v-if="before" class="earlier" :disabled="!!fetching" @click="earlier()">
              {{ fetching === 'older' ? '正在读取上一页…' : '加载更早的记录' }}
            </button>
            <div class="caption">
              <span v-if="data.lab">本地演练 · 模型回复由测试服务提供</span>
              <span v-else
                >{{ data.external ? '电脑独立窗口 · 只读同步' : data.writable ? '已连接原会话' : '只读会话'
                }}<template v-if="data.approvalPolicy"> · 审批模式：{{ policyLabel(data.approvalPolicy) }}</template></span
              >
            </div>
            <WindowList :key="current" :items="rows" :row-key="(row, i) => row.items[0].id || String(i)"
              :estimate="112" timeline v-slot="{ item: row, index }">
            <article :class="{ archived: index < rows.length - 36 }">
              <div
                class="author"
                v-if="
                  row.items[0].type !== 'userMessage' &&
                  (!index || rows[index - 1].items[0].type === 'userMessage')
                "
              >
                <svg class="logo" aria-hidden="true"><use href="#kite-small" /></svg>Codex
              </div>
              <component
                :is="row.work && row.items.length > 1 ? 'details' : 'div'"
                :class="{ 'work-group': row.work }"
              >
                <summary v-if="row.work && row.items.length > 1">
                  <ListChecks />{{
                    row.items.some((i) => i.status === 'inProgress') ? '正在执行' : '工作记录'
                  }}
                  · {{ row.items.length }} 项
                  <small v-if="row.items.some((i) => i.status === 'failed')">含失败项</small
                  ><ChevronRight />
                </summary>
                <div v-for="item in row.items" :key="item.id">
                  <div
                    v-if="item.type === 'turnIssue'"
                    class="turn-issue"
                    role="status"
                    :class="{ retrying: item.status === 'retrying' }"
                  >
                    <strong
                      ><RefreshCw v-if="item.status === 'retrying'" /><CircleSlash v-else />{{
                        item.status === 'retrying'
                          ? 'Codex 正在重试'
                          : item.status === 'failed'
                            ? '本轮任务失败'
                            : 'Codex 遇到错误'
                      }}
                      <button v-if="item.text" aria-label="复制报错" @click="copy(item.text)">
                        <Check v-if="copying === item.text" /><Copy v-else />
                      </button>
                    </strong>
                    <p v-if="item.issueHint" class="issue-hint">{{ item.issueHint }}</p>
                    <p>{{ item.text }}</p>
                    <div
                      v-if="item.status === 'failed' && item.retryText && data.writable"
                      class="turn-issue-actions"
                    >
                      <button
                        class="primary"
                        :disabled="!canRetry"
                        @click="retryPrompt(item.retryText, item.retryMedia)"
                      >
                        <RefreshCw />重试
                      </button>
                      <button @click="editPrompt(item.retryText, item.retryMedia)">
                        <PenSquare />编辑后重发
                      </button>
                    </div>
                  </div>
                  <template v-else-if="item.type === 'userMessage'">
                    <QuestionHistory v-if="item.replies?.length" :item="item" />
                    <div
                      v-if="!item.replies?.length || item.content?.some((c) => c.text.trim()) || (owner && item.inputImages)"
                      class="outgoing"
                    >
                      <template v-if="owner && item.inputImages && item.imageTurn">
                        <InlineImage
                          v-for="n in item.inputImages"
                          :key="n"
                          :thread="current"
                          :picture="{id: item.id, turn: item.imageTurn, inputIndex: n - 1, name: '发送的图片 ' + n}"
                          @open="picture = $event"
                        />
                      </template>
                      <Reply
                        prompt
                        :text="item.content?.map((c) => c.text).filter(Boolean).join('\n') || ''"
                        :allow-images="owner"
                        :thread="current"
                        :copied="copying"
                        @picture="picture = $event"
                      /><span class="sent-file" v-for="(name, i) in item.attachments" :key="i"
                        ><FileText />{{ name }}</span
                      >
                    </div>
                    <div v-if="userPromptText(item)" class="outgoing-actions">
                      <button
                        aria-label="复制消息"
                        @click="copy(userPromptText(item))"
                      >
                        <Check v-if="copying === userPromptText(item)" /><Copy v-else />
                      </button>
                      <button
                        v-if="data.writable"
                        aria-label="填入草稿"
                        @click="editPrompt(userPromptText(item), userHasMedia(item))"
                      >
                        <PenSquare />
                      </button>
                    </div>
                  </template>
                  <template v-else>
                    <QuestionHistory v-if="item.questions?.length" :item="item" />
                    <Reply
                      v-else-if="item.type === 'agentMessage' || item.type === 'plan'"
                      :text="item.text || ''"
                      :copied="copying"
                      :allow-images="owner"
                      :thread="current"
                      :linked-only="!canDownload"
                      :download="
                        canDownload || (owner && !home?.lab && item.artifactTurn)
                          ? { thread: current, turn: item.artifactTurn, id: item.id }
                          : undefined
                      "
                      @picture="picture = $event"
                      @copy="copy"
                    />
                    <button
                      v-if="
                        item.type === 'agentMessage' &&
                        item.text &&
                        !item.detail &&
                        !item.questions?.length
                      "
                      aria-label="复制回复"
                      class="copy-reply"
                      @click="copy(item.text)"
                    >
                      <Check v-if="copying === item.text" /><Copy v-else />
                    </button>
                    <template v-if="item.toolImages && item.imageTurn && owner">
                      <InlineImage
                        v-for="n in item.toolImages"
                        :key="n"
                        :thread="current"
                        :label="'查看工具图片' + (item.toolImages > 1 ? ' ' + n : '')"
                        :picture="{ id: item.id, turn: item.imageTurn, name: '工具输出图片 ' + n, toolIndex: n - 1 }"
                        @open="picture = $event"
                      />
                    </template>
                    <InlineImage
                      v-else-if="viewable(item)"
                      :thread="current"
                      :label="item.imageTurn ? '查看生成的图片' : undefined"
                      :picture="item.imageTurn
                        ? { id: item.id, turn: item.imageTurn, name: '生成的图片' }
                        : localPicture(item.text!, item)"
                      @open="picture = $event"
                    />
                    <details v-if="item.label && (!viewable(item) || item.toolImages)">
                      <summary>
                        {{ item.label }}<small>{{ activityStatus[item.status || ''] }}</small
                        ><ChevronRight />
                      </summary>
                      <pre v-if="item.text || !item.outputTurn || !owner">{{ item.text || '更多信息可在电脑端查看。' }}</pre>
                      <ToolOutput v-if="owner && item.outputTurn" :key="JSON.stringify([current,item.outputTurn,item.id])"
                        :thread="current" :turn="item.outputTurn" :id="item.id" :search="item.type==='webSearch'" :copied="copying" @copy="copy"/>
                    </details>
                    <details
                      v-if="
                        item.type === 'commandExecution' &&
                        (!approval || item.status !== 'inProgress')
                      "
                    >
                      <summary>
                        <CircleCheck v-if="item.status === 'completed'" class="good" /><CircleSlash
                          v-else-if="item.status === 'declined'"
                        /><SquareTerminal v-else />{{
                          item.status === 'completed'
                            ? '已执行命令'
                            : item.status === 'declined'
                              ? '已拒绝命令'
                              : item.status === 'inProgress'
                                ? '正在执行命令'
                                : '命令未完成'
                        }}<ChevronRight />
                      </summary>
                      <pre>{{item.command}}<template v-if="item.aggregatedOutput">{{'\n'+item.aggregatedOutput}}</template></pre>
                    </details>
                    <details v-for="file in item.changes" :key="file.path">
                      <summary>{{ file.path }}<ChevronRight /></summary>
                      <FileDownload
                        v-if="canDownload"
                        label="下载当前文件"
                        :source="{ path: file.path }"
                      />
                      <Diff :text="file.diff" />
                    </details>
                  </template>
                  <button
                    v-if="item.detail"
                    class="expand-item"
                    :disabled="!!fetching"
                    @click="expand(item)"
                  >
                    {{
                      fetching === item.id
                        ? '正在读取…'
                        : item.type === 'commandExecution'
                          ? '加载完整命令和输出'
                          : '加载完整内容'
                    }}
                  </button>
                </div>
              </component>
            </article>
            </WindowList>
            <button v-if="hasNewer" class="earlier newer" :disabled="!!fetching" @click="earlier(true)">
              {{ fetching === 'newer' ? '正在读取下一页…' : '加载较新的记录' }}
            </button>
            <p v-else-if="archived" class="caption">实时记录已更新，请回到最新消息。</p>
            <div v-if="suggestions.length" class="suggestions" aria-label="快速回复">
              <small>点选填入草稿</small>
              <button
                v-for="(value, i) in suggestions"
                :key="i"
                :disabled="busy"
                @click="chooseSuggestion(value)"
              >
                {{ value }}
              </button>
            </div>
            <details class="planSteps" v-if="data.plan?.length" :open="running">
              <summary>
                任务计划 · {{ data.plan.filter((p) => p.status === 'completed').length }} /
                {{ data.plan.length }}<ChevronDown />
              </summary>
              <p v-for="(step, i) in data.plan" :key="i">
                <CircleCheck v-if="step.status === 'completed'" class="good" /><span v-else>{{
                  step.status === 'inProgress' ? '进行中' : '待办'
                }}</span
                >{{ step.step }}
              </p>
            </details>
            <LiveRegion :class="running && !approval && !data.desktop ? 'thinking' : 'sr-only'">
              <template v-if="running && !approval && !data.desktop"
                ><i />{{ data.external ? '电脑正在处理 · 同步已保存的进度' : '正在处理' }}</template
              >
            </LiveRegion>
            <template v-if="data.turns?.at(-1)?.status === 'interrupted'">
              <p class="caption">这轮已中断，可以继续发送消息</p>
              <div v-if="interruptedPrompt && data.writable" class="interrupted-actions">
                <button
                  class="primary"
                  :disabled="!canRetry"
                  @click="retryPrompt(interruptedPrompt, interruptedHasMedia)"
                >
                  <RefreshCw />重新发送
                </button>
                <button @click="editPrompt(interruptedPrompt, interruptedHasMedia)">
                  <PenSquare />编辑后重发
                </button>
              </div>
            </template>
          </template>
        </main>
        <div v-if="(away || archived) && mode === 'chat' && data" class="jump">
          <button aria-label="回到最新消息" @click="bottom"><ArrowDown /></button>
        </div>
        <footer>
          <FileStatus />
          <div v-if="receipt && !busy" class="receipt-bar" role="status">
            <span>{{ receiptMessage || '消息回执待核对' }}</span>
            <button :disabled="checking" @click="checkReceipt">查回执</button>
            <button @click="dismissReceipt">我已核对</button>
          </div>
          <PromptQueue
            v-if="data?.queue?.length"
            :key="current"
            :items="data.queue"
            :native="data.queueMode === 'native'"
            :more="!!data.queueMore"
            :disabled="!online || busy"
            :act="act"
            @copy="copy"
          />
          <small v-if="data?.queueMode === 'unavailable'" class="queue-hint" role="status">
            暂时无法读取 Codex 队列，排队已停用。请在电脑端核对待发消息。
          </small>
          <div role="status" class="message" v-if="error || notice">
            {{ error || notice
            }}<button aria-label="关闭提示" v-if="!error" @click="notice = ''"><X /></button>
          </div>
          <template v-if="optional">
            <button v-if="collapsed" class="resume-questions" @click="collapsed = false">
              <MessageCircleQuestion />{{ optional.questions.length }} 个问题待回答<ChevronRight />
            </button>
            <section v-show="!collapsed" class="approval">
              <QuestionSteps
                :key="optional.key"
                :questions="optional.questions"
                v-model="asyncAnswers"
                :disabled="busy || !online"
                :mcp="false"
                optional
                :continuation="!running"
                @later="collapsed = true"
                @submit="act('asyncAnswer')"
              />
            </section>
          </template>
          <section v-if="approval && data" class="approval" :key="approval.key">
            <div v-if="data.approvals.length > 1" class="approval-queue">
              <p class="approval-queue-head">
                共 {{ data.approvals.length }} 项待处理{{
                  owner && batchAcceptApprovals.length >= 2
                    ? `（其中 ${batchAcceptApprovals.length} 项可批量批准）`
                    : '，请逐项处理。'
                }}
              </p>
              <ul>
                <li v-for="item in data.approvals" :key="item.key" :class="{ active: item.key === approval.key }">
                  <span class="approval-badge">{{ approvalKindLabel[item.type] }}</span>
                  <code>{{ approvalPreview(item) }}</code>
                </li>
              </ul>
              <div
                v-if="owner && (batchAcceptApprovals.length >= 2 || batchDeclineApprovals.length >= 2)"
                class="batch-actions"
              >
                <button
                  v-if="batchDeclineApprovals.length >= 2"
                  :disabled="busy || !online"
                  @click="act('declineAll')"
                >
                  全部拒绝 ({{ batchDeclineApprovals.length }})
                </button>
                <button
                  v-if="batchAcceptApprovals.length >= 2"
                  class="primary"
                  :disabled="busy || !online"
                  @click="reviewBatch"
                >
                  <Check />核对并批准 ({{ batchAcceptApprovals.length }})
                </button>
              </div>
            </div>
            <QuestionSteps
              v-if="asking && approval.questions?.length"
              :key="approval.key"
              :questions="approval.questions"
              :mcp="approval.type === 'mcp'"
              :target="approval.target"
              :reason="approval.reason"
              v-model="answers"
              :disabled="busy || !online"
              @submit="act('answer')"
              @decline="act('decline')"
            />
            <template v-else>
              <div class="decision">
                <span><ShieldCheck /></span>{{ approvalTitle[approval.type] }}
              </div>
              <p v-if="approval.target">目标地址 · {{ approval.target }}</p>
              <p v-if="approval.type === 'network'">同一目标的多个待处理连接可能会一并放行。</p>
              <p>
                {{
                  approval.reason ||
                  (approval.type === 'file'
                    ? '请核对每处文件改动。'
                    : approval.type === 'permission'
                      ? canAcceptSession
                        ? '请检查权限范围，可选择仅本轮或本会话生效。'
                        : '请检查权限范围，有效期至本轮结束。'
                      : '请核对命令和执行目录。')
                }}
              </p>
              <div class="code">
                <div>
                  <SquareTerminal />
                  {{
                    approval.type === 'file'
                      ? 'Diff'
                      : approval.type === 'permission'
                        ? canAcceptSession
                          ? '权限范围'
                          : '本轮权限'
                        : approval.type === 'network'
                          ? '网络'
                          : 'Shell'
                  }}
                  <button aria-label="复制命令" @click="copy(approval.command)">
                    <Check v-if="copying === approval.command" /><Copy v-else />
                  </button>
                </div>
                <Diff
                  v-if="approval.type === 'file' && approval.command"
                  :text="approval.command"
                />
                <pre v-else>{{ approval.command || '没有完整差异，请回电脑端审批。' }}</pre>
                <details v-if="approval.cwd">
                  <summary><Folder />{{ data.project }}<ChevronDown /></summary>
                  <code>{{ approval.cwd }}</code>
                </details>
              </div>
              <p v-if="!canAcceptOnce && !canAcceptSession" class="session-only-hint">
                此请求仅支持本会话批准，请由机主设备处理或拒绝。
              </p>
              <div class="actions" :class="{ three: canAcceptOnce && canAcceptSession }">
                <button :disabled="busy || !online" @click="act(approval.alternative)">
                  {{ approval.alternative === 'cancel' ? '取消本轮' : '拒绝' }}
                </button>
                <button
                  v-if="canAcceptOnce"
                  class="primary"
                  :disabled="busy || !online || !approval.command"
                  @click="act('accept')"
                >
                  <Check />{{ approval.type === 'permission' ? '允许本轮' : '允许一次' }}
                </button>
                <button
                  v-if="canAcceptSession"
                  :class="canAcceptOnce ? 'session' : 'primary'"
                  :disabled="busy || !online || !approval.command"
                  @click="act('acceptForSession')"
                >
                  <Check />{{ approval.type === 'permission' ? '本会话允许' : '本会话均允许' }}
                </button>
              </div>
            </template>
          </section>
          <p v-else-if="data?.desktop" class="readonly">
            <LockKeyhole />有 {{ data.desktop }} 项请求需在原电脑处理。处理后会自动刷新。
          </p>
          <button
            v-if="waiting && running && data?.writable && data.queueMode !== 'unavailable'"
            class="queue-toggle"
            @click="queueOpen = !queueOpen"
          >
            <X v-if="queueOpen" /><ListPlus v-else />{{
              queueOpen ? '收起输入框' : '排队下一条提示词'
            }}
          </button>
          <ComposerMenu
            v-if="(data?.writable && !answering && (!waiting || queueOpen)) || mode === 'new'"
            :open="menuOpen"
            :mode="composerTrigger?.type === 'file' ? 'file' : 'command'"
            :items="menuItems"
            :active-index="menuIndex"
            :loading="fileSearching"
            @hover="(i) => (menuIndex = i)"
            @select="selectComposerItem"
          />
          <form
            v-if="(data?.writable && !answering && (!waiting || queueOpen)) || mode === 'new'"
            @submit.prevent="submit"
          >
            <div v-if="shared && canAttach" class="upload-progress">
              <a class="native-action" v-if="shared < 0" href="/app/import-text">将分享的文字放入草稿</a>
              <label v-else class="native-action">
                导入分享的 {{ shared }} 个文件
                <input hidden type="file" multiple accept="application/x-threadkite-import" @change="pickFiles" />
              </label>
              <a class="native-action" href="/app/discard-share">忽略</a>
            </div>
            <div class="draft-files" v-if="files.length">
              <div v-for="(file, index) in files" :key="index" class="draft-file">
                <FileText />
                <div>
                  <strong :title="file.name">{{ file.name }}</strong><small>{{
                    sizeLabel(file.size)
                  }}</small>
                </div>
                <button
                  type="button"
                  :aria-label="'移除 ' + file.name"
                  :disabled="busy"
                  @click="files = files.filter((_, i) => i !== index)"
                >
                  <X />
                </button>
              </div>
            </div>
            <div v-if="canAttach && (files.length || fileStored) && !progress && !receipt" class="upload-progress">
              <button v-if="files.length" type="button" :disabled="fileSaving" @click="localFiles('save')">
                {{ fileStored ? '更新暂存' : '加密暂存 15 分钟' }}
              </button>
              <button v-else type="button" :disabled="fileSaving" @click="localFiles('restore')">恢复暂存附件</button>
              <button v-if="fileStored" type="button" :disabled="fileSaving" @click="localFiles('delete')">删除暂存</button>
            </div>
            <div v-if="progress" role="status" class="upload-progress">
              <span>{{ progress }}</span>
              <button type="button" aria-label="暂停上传" @click="pauseUpload">暂停</button>
              <button type="button" aria-label="取消上传" @click="cancelUpload">取消</button>
            </div>
            <div class="attachment" v-if="image">
              <img :src="image" alt="截图草稿" /><button
                type="button"
                aria-label="移除截图"
                @click="image = ''"
              >
                <X />
              </button>
            </div>
            <textarea
              v-model="draft"
              ref="editor"
              rows="1"
              :disabled="busy"
              :placeholder="
                mode === 'new'
                  ? '描述一个任务…'
                  : running
                    ? waiting
                      ? '本轮完成后发送…'
                      : '补充当前任务，或排到下一轮…'
                    : '继续向 Codex 发送指令…'
              "
              aria-label="继续对话"
              @paste="paste"
              @input="updateComposerMenu"
              @click="updateComposerMenu"
              @keyup="onEditorKeyup"
              @keydown="onEditorKeydown"
              @blur="closeComposerMenu(false)"
            />
            <div class="bar">
              <ComposerTools v-if="!waiting">
                <button
                  v-if="transfer"
                  type="button"
                  aria-label="添加文件"
                  title="选择或拖入文件，每个最多 512 MiB"
                  :disabled="busy"
                  @click="filePicker?.click()"
                >
                  <Paperclip /><span class="tool-label">添加文件</span>
                </button>
                <button
                  v-if="canSearchFiles"
                  type="button"
                  class="composer-trigger"
                  aria-label="引用项目文件"
                  title="引用项目文件 (@)"
                  :disabled="busy"
                  @mousedown.prevent
                  @click="insertTrigger('@')"
                >
                  <span class="trigger-mark">@</span><span class="tool-label">引用项目文件</span>
                </button>
                <button
                  type="button"
                  class="composer-trigger"
                  aria-label="快捷命令"
                  title="快捷命令 (/)"
                  :disabled="busy"
                  @mousedown.prevent
                  @click="insertTrigger('/')"
                >
                  <span class="trigger-mark">/</span><span class="tool-label">快捷命令</span>
                </button>
                <button
                  v-if="!wide && canPreview"
                  type="button"
                  aria-label="网页预览"
                  @click="full('preview')"
                >
                  <Globe /><span class="tool-label">网页预览</span>
                </button>
              </ComposerTools>
              <input
                v-if="transfer && !waiting"
                hidden
                multiple
                ref="filePicker"
                type="file"
                aria-label="选择附件"
                @change="pickFiles"
              />
              <Attachment v-if="!waiting" v-model="image" @error="(t) => (notice = t)" />
              <button
                type="button"
                v-if="!waiting && !(running && hasDraft)"
                :disabled="running"
                class="source"
                @click="details(true)"
              >
                <Zap v-if="speed === 'fast'" class="fast-icon" role="img" aria-label="快速模式" />
                <span class="model-name">{{ model || data?.model || '当前模型' }} {{ effort }}</span>
                <span class="sr-only"> 选择模型</span><ChevronDown class="model-chevron" />
              </button>
              <label
                v-if="owner && !waiting && !(running && hasDraft)"
                class="policy-control"
                :class="{ changed: approvalPolicy, disabled: running || busy }"
                :title="policyLabel(approvalPolicy || data?.approvalPolicy)"
              >
                <ShieldCheck aria-hidden="true" />
                <select
                  v-model="approvalPolicy"
                  :disabled="running || busy"
                  class="policy-select"
                  aria-label="审批模式"
                  title="审批模式"
                >
                  <option value="">
                    {{ data?.approvalPolicy ? `模式：${policyLabel(data.approvalPolicy)}` : '审批：默认' }}
                  </option>
                  <option value="untrusted">仅信任安全命令</option>
                  <option value="on-request">按需审批</option>
                  <option value="on-failure">失败时审批</option>
                  <option value="never">从不询问</option>
                </select>
              </label>
              <button
                type="button"
                v-if="!waiting && running && !hasDraft"
                aria-label="中断任务"
                :title="wide ? `中断任务 (${shortcut.stop})` : '中断任务'"
                class="send"
                :disabled="!online || busy"
                @click="act('interrupt')"
              >
                <Square />
              </button>
              <template v-else-if="running">
                <button
                  type="button"
                  class="queue-button"
                  :disabled="
                    !online ||
                    !!receipt ||
                    busy ||
                    !!image ||
                    !!files.length ||
                    !draft.trim() ||
                    data?.queueMode === 'unavailable' ||
                    data?.queueFull ||
                    (data?.queue?.length || 0) >= 8
                  "
                  @click="waiting ? submit() : act('queue')"
                >
                  <ListPlus />{{ waiting ? '加入队列' : '排队' }}
                </button>
                <button
                  v-if="!waiting"
                  class="send steer"
                  type="submit"
                  :disabled="!online || busy || !!receipt || !hasDraft"
                >
                  补充<ArrowUp />
                </button>
                <small v-else>本轮成功后发送</small>
              </template>
              <button
                v-else
                aria-label="发送"
                type="submit"
                class="send"
                :disabled="!online || busy || !!receipt || !hasDraft"
              >
                <ArrowUp />
              </button>
            </div>
            <LiveRegion tag="small" :class="queueHint ? 'queue-hint' : 'sr-only'">
              {{ queueHint }}
            </LiveRegion>
          </form>
          <div v-else-if="data?.external && home.control" class="desktop-handoff">
            <div><b>{{ running ? '任务在电脑独立窗口运行' : '原窗口仍占用会话' }}</b>
              <small>{{ running ? '可查看已保存的进度。审批和发送请在电脑操作。' : '桌面仍持有会话。释放后可在这里接续。' }}</small>
            </div>
            <button @click="details()">如何接续</button>
          </div>
          <p v-else-if="data && !data.writable" class="readonly">
            <LockKeyhole />{{ data.resumable ? '可在此继续原会话' : readOnlyLabel }}
            <button v-if="handoffHelp" @click="details()">如何接续</button>
            <button
              v-if="home.control && (data.resumable || home.shared || home.lab)"
              :disabled="busy || !online"
              @click="retry"
            >
              {{ data.resumable ? '接续原会话' : '重试接续' }}
            </button>
          </p>
        </footer>
      </div>
      <aside v-if="dockedGit" class="review-drawer" aria-label="Git 改动审阅">
        <DiffReview
          docked
          :folder="folder"
          @back="full('')"
          @comment="(t) => insert(t, true)"
        />
      </aside>
      <AccessibleDialog
        ref="batchDialog"
        title="核对批量审批"
        section-class="panel batch-review"
        @close="reviewedBatch = ''"
      >
        <template v-if="reviewedBatch">
          <p class="note">只批准下列请求。临时权限仅本轮有效，不授予会话权限。</p>
          <div v-for="(item, index) in batchAcceptApprovals" :key="item.key">
            <strong>{{ index + 1 }} · {{ approvalKindLabel[item.type] }}</strong>
            <p v-if="item.reason">{{ item.reason }}</p>
            <code v-if="item.cwd">{{ item.cwd }}</code>
            <p v-if="item.target">目标地址 · {{ item.target }}</p>
            <pre>{{ item.command }}</pre>
          </div>
          <button
            class="primary"
            :disabled="busy || !reviewedBatch || reviewedBatch !== batchContents"
            @click="confirmBatch"
          >
            确认批准这 {{ batchAcceptApprovals.length }} 项
          </button>
        </template>
      </AccessibleDialog>
      <AccessibleDialog
        ref="sheet"
        :title="creating ? '选择新会话的项目' : showModels ? '模型与思考强度' : '连接详情'"
        :section-class="showModels ? 'panel model-panel' : 'panel'"
        @close="renaming = false; cancelChecks()"
      >
          <section v-if="data && !inGravity && !creating && !home.lab" class="session-source" aria-label="会话模型来源">
            <div>{{ data.providerLoaded ? '当前会话提供方' : '会话记录的提供方' }}<strong>{{ provider }}</strong></div>
            <div>会话模型<strong>{{ data.model || '未报告' }}</strong></div>
            <div>快速模式<strong aria-live="polite">{{ speedLabel(data.speed) }}</strong></div>
            <div v-if="data.approvalPolicy">审批模式<strong>{{ policyLabel(data.approvalPolicy) }}</strong></div>
            <small>默认登录变更后，旧会话可能沿用原配置。实际请求地址请在电脑端核对。</small>
          </section>
          <UsageCard
            v-if="showAccount && !inGravity && !creating && owner && !home.lab"
            @refresh="refresh(); showModels && details(true)"
          />
          <template v-if="creating">
            <button
              class="row"
              v-for="p in home.projects?.filter(p => !p.projectless)"
              :key="p.id"
              @click="switchProject(p.id, true)"
            >
              <Folder />{{ p.name }}<ChevronRight />
            </button>
          </template>
          <template v-else-if="showModels">
            <label
              >模型<select v-model="model" @change="effort = ''">
                <option value="">跟随 Codex</option>
                <option v-if="model && !models.some((m) => m.model === model)" :value="model">
                  {{ model }}
                </option>
                <option v-for="m in models" :key="m.model" :value="m.model">
                  {{ m.displayName || m.model }}
                </option>
              </select></label
            >
            <label
              >思考强度<select v-model="effort">
                <option value="">默认</option>
                <option
                  v-for="e in models.find((m) => m.model === model)?.supportedReasoningEfforts"
                  :key="e.reasoningEffort"
                >
                  {{ e.reasoningEffort }}
                </option>
              </select></label
            >
            <template v-if="!home.lab">
              <label>快速模式
                <select aria-label="快速模式" :value="speed" @change="changeSpeed"
                  :disabled="!online || busy || changingSpeed || running || waiting || !!receipt ||
                    (mode !== 'new' && (!data?.writable || speed === 'other'))">
                  <option v-if="mode === 'new'" value="">跟随 Codex{{ follows ? '（' + speedLabel(follows) + '）' : '' }}</option>
                  <option v-else-if="!speed || speed === 'other'" :value="speed" disabled>{{ speedLabel(speed) }}</option>
                  <option value="standard">关闭</option>
                  <option value="fast" :disabled="speedModel?.supportsFast === false">开启</option>
                </select>
              </label>
              <p class="note" aria-live="polite">
                {{ changingSpeed ? '正在同步到 Codex…' : speedError ||
                  (speedModel?.supportsFast === false ? '所选模型未提供快速模式。' :
                    mode === 'new' ? '仅用于新会话。快速模式可能消耗更多额度。' :
                    '同步到当前会话，从下一轮起生效。快速模式可能消耗更多额度。') }}
              </p>
            </template>
            <p class="note">{{ modelErr || '跟随 Codex 会沿用电脑端设置。' }}</p>
            <button class="sync primary" @click="sheet?.close()">完成</button>
          </template>
          <template v-else>
            <p>
              <Laptop />{{ home.host }}<span>{{ inGravity ? 'Antigravity' : status }}</span>
            </p>
            <p v-if="inGravity && desktop?.selected">
              <Folder />{{ projects.get(desktop.selected.projectId) || home.folder }}<span>{{ desktop.selected.name }}</span>
            </p>
            <p v-else-if="!inGravity && !overview">
              <Folder />{{ folder }}<span v-if="data">当前页 {{ data.turns?.length || 0 }} 轮</span>
            </p>
            <TransferCenter v-if="transfer && !inGravity" :files="files" :progress="progress"
              :ready="!!(canAttach && online && !receipt)" @pause="pauseUpload"
              @cancel="cancelUpload" @send="sheet?.close(); submit()" />
            <ConnectionHealth v-if="showAccount && owner && !home.lab" />
            <div v-if="handoffHelp" class="handoff-help">
              <b>{{ home.shared ? '在共享服务中接续原会话' : '当前主机未连接共享服务' }}</b>
              <p v-if="!owner">请机主先在电脑的共享窗口打开原对话。只有机主可从手机载入历史会话。</p>
              <p>确认电脑已登录原账号。等任务结束并保存工作后，退出原来的独立窗口。</p>
              <p>Windows 在 ThreadKite 的「Codex」中开启「连接 Codex 共享服务」。切换模式后需重新扫码配对。选择「打开共享 CLI」或「打开共享桌面版」并打开原会话。</p>
              <p>Mac 在菜单栏选择「ThreadKite → 一键启用 Codex 共享」，按提示重开 Codex。</p>
              <p>在共享窗口打开原对话，手机会自动接入。原窗口释放会话后，机主也可在手机点「接续原会话」。</p>
              <p>Mac 想从原图标启动时也能接入，请在 ThreadKite 菜单勾选「重开 Codex 时自动连接」。已打开的独立窗口需要完全退出并重开一次。</p>
            </div>
            <p v-else-if="!home.lab && !owner" class="note">
              {{ home.shared ? '已连接共享 App Server' : '由 ThreadKite 启动的 App Server' }} ·
              {{ home.control ? '已开启审批监听' : '只读会话' }}
            </p>
            <p v-if="home.lab" class="note">
              本机 Codex 连接到隔离的模拟中转。演练结束后，临时目录和对话会被清除。
            </p>
            <ProjectPicker
              v-if="!wide"
              :home="home"
              :busy="busy"
              :overview="overview"
              @select="switchProject"
            />
            <template v-if="data?.writable && !inGravity && !home.lab">
              <button v-if="!renaming" class="row" @click="startRename">
                <PenSquare />重命名会话<ChevronRight />
              </button>
              <div v-else class="row">
                <input
                  maxlength="100"
                  v-model="editingName"
                  aria-label="会话名称"
                  @keydown.enter="rename"
                />
                <button :disabled="busy || !editingName.trim()" @click="rename">保存</button>
              </div>
            </template>
            <button v-if="home.device.role === 'operator'" class="row" @click="full('devices')">
              <Smartphone />审批与通知<ChevronRight />
            </button>
            <template v-if="owner">
              <button v-if="!inGravity && canPreview" class="row" @click="full('preview')">
                <Globe />网页预览<ChevronRight />
              </button>
              <button class="row" @click="full('devices')">
                <Smartphone />设备与通知<ChevronRight />
              </button>
              <template v-if="!inGravity && !overview && !home.lab && home.project">
                <button class="row" @click="full('files')">
                  <Folder />项目文件<ChevronRight />
                </button>
                <button class="row" @click="full('git')">
                  <GitBranch />Git 改动<ChevronRight />
                </button>
              </template>
              <button class="row" v-if="!inGravity && !overview && home.terminal" @click="full('shell')">
                <SquareTerminal />终端<ChevronRight />
              </button>
            </template>
            <details>
              <summary><Monitor />切换电脑<ChevronDown /></summary>
              <div v-if="peers.length" class="fleet">
                <h2>同组电脑</h2>
                <a
                  v-for="peer in peers"
                  :key="peer.host"
                  class="row"
                  :href="peerURL(peer.host)"
                  rel="noreferrer"
                  ><Laptop /><span>{{ peer.host }}</span
                  ><small :class="{ good: peer.online }">{{ peer.online ? '在线' : '离线' }}</small
                  ><ChevronRight
                /></a>
              </div>
              <p class="note">每台电脑独立配对。手动添加的站点仅保存在本机。</p>
              <div class="row" v-for="h in hosts" :key="h">
                <a :href="h" rel="noreferrer">{{ h }}</a><button
                  :aria-label="'移除地址 ' + h"
                  @click="setHosts(h)"
                >
                  <X />
                </button>
              </div>
              <div class="bar">
                <label :for="hostInputId" class="sr-only">电脑站点地址</label>
                <input :id="hostInputId" v-model="newHost" placeholder="https://desk.example.com" /><button
                  aria-label="添加电脑"
                  @click="setHosts()"
                >
                  <Plus />
                </button>
              </div>
            </details>
            <button class="sync" @click="refreshAndClose"><RefreshCw />刷新状态</button>
          </template>
      </AccessibleDialog>
    </template>
  </div>
</template>

<style scoped>
.native-action { color: var(--link); padding-block: 10px; display: inline-block; }
</style>

<style scoped>
.gravity-switch {
  display: flex;
  padding: 3px;
  gap: 3px;
  border-radius: 12px;
  background: var(--soft);
}
.gravity-switch button {
  flex: auto;
  justify-content: center;
  color: var(--sub);
  font-size: 13px;
  min-height: 36px;
  border-radius: 9px;
}
.gravity-switch button[aria-pressed='true'] {
  background: var(--paper);
  color: var(--ink);
  font-weight: 600;
}
.gravity-start {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  width: 100%;
  min-height: 42px;
  margin-top: 5px;
  border: none;
  border-radius: 10px;
  color: var(--link);
  font: inherit;
  font-size: 14px;
  background: transparent;
}
.gravity-start.primary { color: var(--paper); background: var(--ink); }
.gravity-start:not(.primary):hover, .gravity-options button:hover { background: var(--soft); }
.gravity-start svg, .gravity-options svg { width: 17px; flex: none; }
.gravity-options {
  max-height: min(30dvh, 260px);
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 5px;
}
.gravity-options button {
  justify-content: flex-start;
  width: 100%;
  text-align: left;
  padding: 8px;
  font-size: 14px;
}
.gravity-options span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.gravity-options small { display: block; margin-top: 3px; font-size: 12px; color: var(--sub); }
</style>
