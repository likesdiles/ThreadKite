<script setup lang="ts">
import { computed } from 'vue'

export interface DiffCommentTarget {
  path: string
  line: number
  side: 'old' | 'new'
  snippet: string
}

interface ParsedRow {
  kind: 'marker' | 'hunk' | 'added' | 'removed' | 'unchanged'
  text: string
  oldNum: number | null
  newNum: number | null
  side: 'old' | 'new'
  lineNum: number | null
}

const props = defineProps<{
  text: string
  structured?: boolean
  path?: string
  commentable?: boolean
  activeComment?: { line: number; side: 'old' | 'new' } | null
}>()

const emit = defineEmits<{
  comment: [target: DiffCommentTarget]
}>()

const MAX_COLOR_BYTES = 262144

const rawLines = computed(() => {
  if (props.structured) return []
  // Large patches stay readable as one text node without creating thousands of spans.
  if (props.text.length > MAX_COLOR_BYTES) return [{ text: props.text, kind: '' }]
  return props.text.split('\n').map((line, i) => {
    let kind = ''
    if (/^(@@|diff --git |--- |\+\+\+ )/.test(line)) kind = 'marker'
    else if (line.startsWith('+')) kind = 'added'
    else if (line.startsWith('-')) kind = 'removed'
    return { text: (i ? '\n' : '') + line, kind }
  })
})

const hunkRows = computed<ParsedRow[]>(() => {
  if (!props.structured || !props.text) return []
  const raw = props.text.endsWith('\n') ? props.text.slice(0, -1) : props.text
  const split = raw.split('\n')
  const out: ParsedRow[] = []
  let oldLine = 0
  let newLine = 0
  let inHunk = false

  for (const line of split) {
    const hunkMatch = line.match(/^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/)
    if (hunkMatch) {
      oldLine = Number(hunkMatch[1])
      newLine = Number(hunkMatch[2])
      inHunk = true
      out.push({ kind: 'hunk', text: line, oldNum: null, newNum: null, side: 'new', lineNum: null })
      continue
    }
    if (
      !inHunk &&
      /^(diff --git |index |--- |\+\+\+ |new file mode |deleted file mode |old mode |new mode |rename from |rename to |similarity index |Binary files )/.test(
        line,
      )
    ) {
      out.push({ kind: 'marker', text: line, oldNum: null, newNum: null, side: 'new', lineNum: null })
      continue
    }
    if (line.startsWith('\\ ')) {
      out.push({ kind: 'marker', text: line, oldNum: null, newNum: null, side: 'new', lineNum: null })
      continue
    }
    if (inHunk && line.startsWith('+')) {
      const n = newLine++
      out.push({ kind: 'added', text: line, oldNum: null, newNum: n, side: 'new', lineNum: n })
    } else if (inHunk && line.startsWith('-')) {
      const o = oldLine++
      out.push({ kind: 'removed', text: line, oldNum: o, newNum: null, side: 'old', lineNum: o })
    } else if (inHunk) {
      const o = oldLine++
      const n = newLine++
      out.push({ kind: 'unchanged', text: line, oldNum: o, newNum: n, side: 'new', lineNum: n })
    } else {
      out.push({ kind: 'marker', text: line, oldNum: null, newNum: null, side: 'new', lineNum: null })
    }
  }
  return out
})

function isActive(row: ParsedRow) {
  return (
    !!props.activeComment &&
    row.lineNum !== null &&
    props.activeComment.line === row.lineNum &&
    props.activeComment.side === row.side
  )
}

function selectLine(row: ParsedRow) {
  if (!props.commentable || row.lineNum === null) return
  emit('comment', {
    path: props.path || '',
    line: row.lineNum,
    side: row.side,
    snippet: row.text.slice(1).trim(),
  })
}
</script>
<template>
  <div v-if="structured" class="patch structured" role="region" :aria-label="path ? path + ' 差异' : '代码差异'">
    <div v-for="(row, i) in hunkRows" :key="i" class="diff-block">
      <div class="diff-row" :class="[row.kind, { active: isActive(row) }]">
        <template v-if="row.lineNum !== null && commentable">
          <button
            type="button"
            class="gutter"
            :aria-label="`评论第 ${row.lineNum} 行`"
            :title="`点击评论第 ${row.lineNum} 行`"
            @click="selectLine(row)"
          >
            <span class="num old">{{ row.oldNum ?? '' }}</span>
            <span class="num new">{{ row.newNum ?? '' }}</span>
          </button>
        </template>
        <div v-else class="gutter static" aria-hidden="true">
          <span class="num old">{{ row.oldNum ?? '' }}</span>
          <span class="num new">{{ row.newNum ?? '' }}</span>
        </div>
        <span class="code-line">{{ row.text || ' ' }}</span>
      </div>
      <div v-if="isActive(row)" class="inline-comment-slot">
        <slot name="comment" :row="row" />
      </div>
    </div>
  </div>
  <pre
    v-else
    class="patch"
  ><span v-for="(line, i) in rawLines" :key="i" :class="line.kind">{{ line.text }}</span></pre>
</template>
<style scoped>
.patch {
  unicode-bidi: plaintext;
}
.patch.structured {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12.5px;
  line-height: 1.55;
  overflow-x: auto;
  background: var(--paper);
  border: 1px solid var(--line);
  border-radius: 12px;
}
.diff-block {
  min-width: max-content;
}
.diff-row {
  display: flex;
  align-items: stretch;
  min-height: 22px;
}
.diff-row.active {
  outline: 1px solid var(--link);
  outline-offset: -1px;
}
.gutter {
  display: inline-flex;
  align-items: stretch;
  flex: none;
  min-width: 0;
  min-height: 0;
  padding: 0;
  gap: 0;
  border-radius: 0;
  border-right: 1px solid var(--line);
  background: color-mix(in srgb, var(--soft) 72%, transparent);
  color: var(--sub);
  user-select: none;
  font-variant-numeric: tabular-nums;
}
button.gutter:hover {
  background: var(--wash);
  color: var(--link);
}
button.gutter:active {
  transform: none;
}
.num {
  width: 38px;
  padding: 0 6px;
  text-align: right;
  font-size: 11.5px;
  line-height: 22px;
}
.num.old {
  border-right: 1px solid color-mix(in srgb, var(--line) 65%, transparent);
}
.code-line {
  flex: 1;
  padding: 0 10px;
  white-space: pre;
  line-height: 22px;
}
.added {
  background: #12a66b19;
  color: #00623e;
}
.removed {
  background: #dc355619;
  color: #9e2140;
}
.marker {
  color: var(--sub);
}
.hunk {
  background: color-mix(in srgb, var(--wash) 70%, transparent);
  color: var(--link);
}
.inline-comment-slot {
  position: sticky;
  left: 0;
  border-top: 1px solid var(--line);
  border-bottom: 1px solid var(--line);
  background: var(--soft);
  padding: 10px 12px;
  font-family: -apple-system, BlinkMacSystemFont, 'PingFang SC', 'Noto Sans CJK SC', sans-serif;
}
@media (prefers-color-scheme: dark) {
  .added {
    color: #87e4b7;
  }
  .removed {
    color: #ff9cae;
  }
}
</style>
