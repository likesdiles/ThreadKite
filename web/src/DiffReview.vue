<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { ChevronDown, ChevronRight, RefreshCw, X } from '@lucide/vue'
import Diff, { type DiffCommentTarget } from './Diff.vue'
import { call } from './api'

interface GitFileSummary {
  path: string
  oldPath?: string
  status: string
  additions: number
  deletions: number
  binary: boolean
}

interface GitSummary {
  repoPrefix: string
  files: GitFileSummary[]
}

interface GitFileDiff {
  repoPrefix: string
  path: string
  diff: string
  truncated: boolean
  binary: boolean
}

const props = defineProps<{
  docked?: boolean
  folder?: string
}>()

const emit = defineEmits<{
  back: []
  comment: [text: string]
}>()

const loading = ref(false)
const fileLoading = ref(false)
const error = ref('')
const summary = ref<GitSummary>({ repoPrefix: '', files: [] })
const selectedPath = ref('')
const cache = ref<Record<string, GitFileDiff>>({})
const listOpen = ref(true)

const activeComment = ref<DiffCommentTarget | null>(null)
const note = ref('')
const commentInput = ref<HTMLTextAreaElement>()

const totals = computed(() => {
  let additions = 0
  let deletions = 0
  for (const f of summary.value.files) {
    additions += f.additions || 0
    deletions += f.deletions || 0
  }
  return { count: summary.value.files.length, additions, deletions }
})

const selectedFile = computed(() =>
  summary.value.files.find((f) => f.path === selectedPath.value),
)

const activeDiff = computed(() =>
  selectedPath.value ? cache.value[selectedPath.value] : undefined,
)

function displayPath(path: string) {
  return summary.value.repoPrefix ? `${summary.value.repoPrefix}/${path}` : path
}

function statusLabel(status: string) {
  switch (status) {
    case 'A':
      return '新增'
    case 'D':
      return '删除'
    case 'R':
      return '重命名'
    case 'U':
      return '未跟踪'
    default:
      return '修改'
  }
}

async function selectFile(path: string) {
  selectedPath.value = path
  activeComment.value = null
  note.value = ''
  if (cache.value[path]) return
  fileLoading.value = true
  error.value = ''
  try {
    const res = await call<GitFileDiff>('git.file', { path })
    cache.value = { ...cache.value, [path]: res }
  } catch {
    error.value = '无法读取该文件的差异，请刷新后重试。'
  } finally {
    fileLoading.value = false
  }
}

async function loadSummary() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  activeComment.value = null
  note.value = ''
  cache.value = {}
  try {
    const res = await call<GitSummary>('git.summary')
    summary.value = {
      repoPrefix: res?.repoPrefix || '',
      files: Array.isArray(res?.files) ? res.files : [],
    }
    if (!summary.value.files.length) {
      selectedPath.value = ''
      return
    }
    const keep = summary.value.files.some((f) => f.path === selectedPath.value)
    const nextPath = keep ? selectedPath.value : summary.value.files[0].path
    await selectFile(nextPath)
  } catch {
    error.value = '无法读取 Git 改动，请检查项目是否为 Git 仓库。'
  } finally {
    loading.value = false
  }
}

async function openComment(target: DiffCommentTarget) {
  if (
    activeComment.value &&
    activeComment.value.line === target.line &&
    activeComment.value.side === target.side &&
    activeComment.value.path === target.path
  ) {
    activeComment.value = null
    note.value = ''
    return
  }
  activeComment.value = target
  note.value = ''
  await nextTick()
  commentInput.value?.focus()
}

function cancelComment() {
  activeComment.value = null
  note.value = ''
}

function submitComment() {
  if (!activeComment.value) return
  const refLabel = `${activeComment.value.path}:L${activeComment.value.line}`
  const body = note.value.trim()
  const formatted = body ? `${refLabel}\n${body}` : refLabel
  emit('comment', formatted)
  activeComment.value = null
  note.value = ''
}

onMounted(() => {
  void loadSummary()
})
</script>

<template>
  <div class="diff-review" :class="{ docked }">
    <header v-if="docked" class="drawer-header">
      <h2 class="drawer-title tool-title">
        <strong>Git 改动</strong>
        <small v-if="folder">{{ folder }}<template v-if="summary.repoPrefix"> / {{ summary.repoPrefix }}</template></small>
      </h2>
      <div class="drawer-actions">
        <button
          type="button"
          aria-label="刷新改动"
          title="刷新改动"
          :disabled="loading"
          @click="loadSummary"
        >
          <RefreshCw :class="{ spin: loading }" />
        </button>
        <button type="button" aria-label="返回" title="关闭改动面板" @click="emit('back')">
          <X />
        </button>
      </div>
    </header>

    <div class="summary-bar">
      <button
        type="button"
        class="list-toggle"
        :aria-expanded="listOpen"
        @click="listOpen = !listOpen"
      >
        <ChevronDown v-if="listOpen" /><ChevronRight v-else />
        <span>{{ totals.count }} 个文件</span>
        <span class="stat-add">+{{ totals.additions }}</span>
        <span class="stat-del">-{{ totals.deletions }}</span>
      </button>
      <span v-if="!docked && summary.repoPrefix" class="repo-badge">{{ summary.repoPrefix }}/</span>
      <button
        v-if="!docked"
        type="button"
        class="refresh-btn"
        aria-label="刷新改动"
        title="刷新改动"
        :disabled="loading"
        @click="loadSummary"
      >
        <RefreshCw :class="{ spin: loading }" />
      </button>
    </div>

    <p v-if="error" role="status" class="review-status">{{ error }}</p>
    <p v-else-if="loading && !summary.files.length" class="review-status">正在读取改动…</p>
    <p v-else-if="!summary.files.length" class="review-status">工作区干净</p>

    <template v-else>
      <nav v-show="listOpen" class="file-list" aria-label="改动文件列表">
        <button
          v-for="file in summary.files"
          :key="file.path"
          type="button"
          class="file-item"
          :class="{ selected: file.path === selectedPath }"
          :title="file.oldPath ? `${file.oldPath} → ${file.path}` : file.path"
          @click="selectFile(file.path)"
        >
          <span class="status-badge" :class="'st-' + file.status.toLowerCase()" :title="statusLabel(file.status)">
            {{ file.status }}
          </span>
          <span class="file-path">{{ file.path }}</span>
          <span v-if="file.binary" class="stat-bin">Binary</span>
          <span v-else class="file-stats">
            <span v-if="file.additions" class="stat-add">+{{ file.additions }}</span>
            <span v-if="file.deletions" class="stat-del">-{{ file.deletions }}</span>
          </span>
        </button>
      </nav>

      <section v-if="selectedFile" class="file-diff-pane">
        <div class="diff-file-header">
          <strong class="diff-file-path" :title="displayPath(selectedFile.path)">
            {{ displayPath(selectedFile.path) }}
          </strong>
          <small class="comment-tip">点行号可添加评论</small>
        </div>

        <p v-if="fileLoading" class="review-status">正在读取差异…</p>
        <p v-else-if="activeDiff?.binary" class="review-status">二进制文件，暂不展示文本差异。</p>
        <template v-else-if="activeDiff">
          <p v-if="activeDiff.truncated" class="truncation-note" role="status">
            单文件差异超过 256 KiB，已截断显示。
          </p>
          <Diff
            v-if="activeDiff.diff"
            structured
            commentable
            :path="displayPath(selectedFile.path)"
            :text="activeDiff.diff"
            :active-comment="activeComment ? { line: activeComment.line, side: activeComment.side } : null"
            @comment="openComment"
          >
            <template #comment>
              <form class="inline-comment-form" @submit.prevent="submitComment">
                <div class="inline-comment-meta">
                  <code>{{ activeComment?.path }}:L{{ activeComment?.line }}</code>
                </div>
                <textarea
                  ref="commentInput"
                  v-model="note"
                  rows="2"
                  placeholder="输入针对此行的修改建议…"
                  aria-label="行内评论内容"
                  @keydown.meta.enter.prevent="submitComment"
                  @keydown.ctrl.enter.prevent="submitComment"
                  @keydown.esc.prevent="cancelComment"
                />
                <div class="inline-comment-actions">
                  <button type="button" class="btn-cancel" @click="cancelComment">取消</button>
                  <button type="submit" class="btn-submit">插入草稿</button>
                </div>
              </form>
            </template>
          </Diff>
          <p v-else class="review-status">无文本差异</p>
        </template>
      </section>
    </template>
  </div>
</template>

<style scoped>
.diff-review {
  display: flex;
  flex-direction: column;
  min-height: 0;
  gap: 10px;
}
.diff-review.docked {
  height: 100%;
  gap: 0;
}
.drawer-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: calc(64px + var(--safe-top));
  padding: var(--safe-top) 12px 0 16px;
  border-bottom: 1px solid var(--line);
  flex: none;
}
.drawer-header .drawer-title {
  min-width: 0;
  margin: 0;
  font-size: 15px;
  font-weight: 600;
}
.drawer-title strong {
  display: block;
  font-size: 15px;
}
.drawer-title small {
  display: block;
  margin-top: 2px;
  color: var(--sub);
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.drawer-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  flex: none;
}
.drawer-actions button {
  border-radius: 10px;
  color: var(--sub);
}
.drawer-actions button:hover {
  background: var(--hover, var(--soft));
}
.drawer-actions svg,
.refresh-btn svg {
  width: 17px;
  height: 17px;
}
.summary-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  border-bottom: 1px solid var(--line);
  background: var(--soft);
  flex: none;
}
.diff-review:not(.docked) .summary-bar {
  border-radius: 12px;
  border: 1px solid var(--line);
}
.list-toggle {
  justify-content: flex-start;
  min-height: 32px;
  min-width: 0;
  padding: 2px 6px;
  border-radius: 8px;
  font-size: 13px;
  font-weight: 550;
  gap: 6px;
  margin-right: auto;
}
.list-toggle svg {
  width: 15px;
  height: 15px;
  color: var(--sub);
}
.repo-badge {
  font-size: 12px;
  color: var(--sub);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.refresh-btn {
  min-width: 34px;
  min-height: 34px;
  border-radius: 8px;
  color: var(--sub);
}
.stat-add {
  color: #00623e;
  font-variant-numeric: tabular-nums;
}
.stat-del {
  color: #9e2140;
  font-variant-numeric: tabular-nums;
}
.stat-bin {
  font-size: 11px;
  color: var(--sub);
  background: var(--soft);
  padding: 1px 6px;
  border-radius: 6px;
  flex: none;
}
.file-list {
  display: flex;
  flex-direction: column;
  max-height: 220px;
  overflow-y: auto;
  border-bottom: 1px solid var(--line);
  flex: none;
}
.diff-review:not(.docked) .file-list {
  border: 1px solid var(--line);
  border-radius: 12px;
  max-height: 260px;
}
.file-item {
  justify-content: flex-start;
  min-height: 36px;
  padding: 6px 12px;
  gap: 8px;
  border-radius: 0;
  font-size: 13px;
  text-align: left;
  border-bottom: 1px solid color-mix(in srgb, var(--line) 55%, transparent);
}
.file-item:last-child {
  border-bottom: 0;
}
.file-item:hover {
  background: var(--hover, var(--soft));
}
.file-item.selected {
  background: var(--wash);
}
.file-item:active {
  transform: none;
}
.status-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border-radius: 5px;
  font-size: 11px;
  font-weight: 650;
  flex: none;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.st-m {
  background: #d9770624;
  color: #b45309;
}
.st-a,
.st-u {
  background: #12a66b24;
  color: #00623e;
}
.st-d {
  background: #dc355624;
  color: #9e2140;
}
.st-r {
  background: #4741f224;
  color: var(--link);
}
.file-path {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12.5px;
}
.file-stats {
  display: inline-flex;
  gap: 6px;
  font-size: 12px;
  flex: none;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.file-diff-pane {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  padding: 10px 12px 16px;
  gap: 8px;
}
.diff-review:not(.docked) .file-diff-pane {
  padding: 0;
  overflow: visible;
}
.diff-file-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.diff-file-path {
  font-size: 13px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}
.comment-tip {
  font-size: 11.5px;
  color: var(--sub);
  flex: none;
}
.review-status,
.truncation-note {
  font-size: 13px;
  color: var(--sub);
  padding: 12px 14px;
}
.truncation-note {
  background: var(--soft);
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 8px 12px;
}
.inline-comment-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-width: 480px;
  padding: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  box-shadow: none;
}
.inline-comment-form:focus-within {
  border: 0;
  box-shadow: none;
}
.inline-comment-meta code {
  font-size: 12px;
  color: var(--link);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.inline-comment-form textarea {
  width: 100%;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--paper);
  color: var(--ink);
  font-size: 13px;
  line-height: 1.45;
  resize: vertical;
}
.inline-comment-form textarea:focus {
  outline: 2px solid var(--link);
  outline-offset: -1px;
}
.inline-comment-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
.inline-comment-actions button {
  min-height: 32px;
  min-width: 0;
  padding: 0 12px;
  border-radius: 8px;
  font-size: 13px;
}
.btn-cancel {
  color: var(--sub);
  background: var(--paper);
  border: 1px solid var(--line);
}
.btn-submit {
  background: var(--ink);
  color: var(--paper);
  font-weight: 550;
}
.spin {
  animation: spin 0.9s linear infinite;
}
@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}
@media (prefers-color-scheme: dark) {
  .stat-add,
  .st-a,
  .st-u {
    color: #87e4b7;
  }
  .stat-del,
  .st-d {
    color: #ff9cae;
  }
  .st-m {
    color: #fbbf24;
  }
}
</style>
