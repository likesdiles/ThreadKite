<script setup lang="ts">
import { computed, h, type VNodeChild } from 'vue'
import MarkdownIt, { type Token } from 'markdown-it'
import RichCode from './RichCode.vue'
import InlineImage from './InlineImage.vue'
import { imagePath, isImageFile, localPath, type Picture } from './pictures'
import FileDownload from './FileDownload.vue'
import type { Source } from './transfers'
import { nativeAndroid } from './api'
import { previewType } from './artifacts'
import Diagram from './Diagram.vue'
import Formula from './Formula.vue'

const props = defineProps<{
  text: string
  copied: string
  thread: string
  prompt?: boolean
  allowImages: boolean
  linkedOnly?: boolean
  download?: Omit<Source, 'path'>
}>()
function artifact(path: string | undefined, label = '') {
  if (
    !path ||
    !props.download ||
    (!label && !/\.[a-z0-9]{1,16}$/i.test(path)) ||
    /\.(?:pem|key)$/i.test(path) ||
    /(?:^|\/)\.(?!local\/packages\/)/.test(path)
  )
    return
  return h(FileDownload, {
    source: { ...props.download, path },
    label: label || path.split('/').pop(),
  })
}
const emit = defineEmits<{ copy: [text: string]; picture: [picture: Picture] }>()
function linkedImage(path?: string) {
  if (!path || !props.allowImages) return
  if (isImageFile(path) || (props.download && /\.(svg|avif|heic|heif)$/i.test(path))) return path
}
function imageLink(path: string, label: string, fallback?: VNodeChild) {
  const link =
    fallback || props.download?.thread?.startsWith('desktop:') ? props.download : undefined
  const name = label && !/下载|download/i.test(label) ? label : path.split('/').pop() || '图片'
  const file =
    link && (!isImageFile(path) || link.thread?.startsWith('desktop:'))
      ? { ...link, path }
      : undefined
  return h(
    InlineImage,
    {
      thread: props.thread,
      picture: { path, name, file, turn: link?.turn, id: link?.id },
      onOpen: (picture: Picture) => emit('picture', picture),
    },
    fallback ? { fallback: () => fallback } : undefined,
  )
}
const tokens = computed(() => {
  if (props.prompt && !props.text.includes('](')) return null
  try {
    return parser.parse(props.text, {})
  } catch {
    return null
  }
})

function linkAttribute(token: Token, name: 'src' | 'href') {
  const value = token.attrGet(name)
  return typeof value === 'string' ? value : null
}

function snippet(token: Token) {
  const language = token.info.trim().split(/\s+/)[0]?.slice(0, 32) || '代码'
  const text = token.content.replace(/\n$/, '')
  const copied = props.copied === text
  if (language.toLowerCase() === 'math') {
    return h(Formula, { text, display: true, source: text })
  }
  if (language.toLowerCase() === 'mermaid') {
    return h(Diagram, { text, copied, onCopy: () => emit('copy', text) })
  }
  return h(RichCode, { text, language, copied, onCopy: () => emit('copy', text) })
}

// Only construct known elements. Token attributes, raw HTML, local paths and
// remote image sources must never be passed through to the browser.
function renderTokens(list: Token[], task = false): VNodeChild[] {
  let index = 0
  function group(inList: boolean): VNodeChild[] {
    const result: VNodeChild[] = []
    while (index < list.length) {
      const t = list[index++]
      if (t.nesting < 0) break
      if (t.nesting > 0) {
        const taskItem =
          t.tag === 'li' &&
          list[index]?.tag === 'p' &&
          /^\[([ xX])\]\s+/.test(list[index + 1]?.content || '')
        const children = group(t.tag === 'li' || (inList && t.tag === 'p'))
        if (t.hidden) result.push(...children)
        else if (t.tag === 'a') {
          const raw = linkAttribute(t, 'href')
          const label = children.filter((c) => typeof c === 'string').join('')
          const local = localPath(raw)
          const path = linkedImage(local)
          const file = artifact(local, label)
          if (path || file) {
            result.push(path ? imageLink(path, label, file) : file)
            continue
          }
          const href = safeURL(raw)
          result.push(
            href
              ? h(
                  'a',
                  { href, target: nativeAndroid ? '_self' : '_blank', rel: 'noreferrer noopener' },
                  children,
                )
              : h('span', children),
          )
        } else if (t.tag === 'table') {
          result.push(h('div', { class: 'table-scroll', tabindex: 0 }, [h('table', children)]))
        } else if (t.tag === 'ol') {
          result.push(h('ol', { start: Number(t.attrGet('start') ?? 1) }, children))
        } else if (taskItem) {
          result.push(h('li', { class: 'task' }, children))
        } else if (containers.has(t.tag)) result.push(h(t.tag, children))
        else result.push(...children)
        continue
      }
      switch (t.type) {
        case 'directive': {
          const { title, body, file, start, url } = t.meta as Record<string, string>
          const href = safeURL(url)
          result.push(
            h('section', { class: 'output-note' }, [
              h('strong', title || t.markup),
              body && h('p', body),
              file && h('code', file + (start ? '#' + start : '')),
              href &&
                h(
                  'a',
                  { href, target: nativeAndroid ? '_self' : '_blank', rel: 'noreferrer noopener' },
                  new URL(href).hostname,
                ),
            ]),
          )
          break
        }
        case 'formula':
          result.push(
            h(Formula, {
              text: t.content.trim(),
              display: t.markup === '$$' || t.markup === '\\[',
              source: String(t.meta?.source ?? t.content),
            }),
          )
          break
        case 'inline':
          result.push(...renderTokens(t.children || [], inList && !result.length))
          break
        case 'code_inline': {
          const path =
            !props.linkedOnly &&
            /^(?:\/|\.\/|[\p{L}\d_-]+\/)/u.test(t.content) &&
            linkedImage(localPath(t.content))
          if (path) {
            result.push(imageLink(path, '', artifact(path)))
            break
          }
          result.push(
            (!props.linkedOnly &&
              /^(?:\/|\.\/|[\p{L}\d_-]+\/|[a-z]:[\\/]|file:\/\/\/|sandbox:\/)[^\n]+$/iu.test(
                t.content,
              ) &&
              artifact(localPath(t.content))) ||
              h('code', t.content),
          )
          break
        }
        case 'fence':
        case 'code_block':
          result.push(snippet(t))
          break
        case 'hardbreak':
        case 'softbreak':
          result.push(h('br'))
          break
        case 'hr':
          result.push(h('hr'))
          break
        case 'image': {
          const src = linkAttribute(t, 'src')
          const local = localPath(src)
          const path = linkedImage(local)
          const file = local && previewType(local) && artifact(local, t.content)
          const url = safeURL(src)
          result.push(
            path
              ? imageLink(path, t.content, file)
              : file ||
                  (url
                    ? h(
                        'button',
                        {
                          class: 'remote-image',
                          title: new URL(url).hostname,
                          onClick: () =>
                            window.open(
                              url,
                              nativeAndroid ? '_self' : '_blank',
                              'noopener,noreferrer',
                            ),
                        },
                        (t.content || '图片') + ' · ' + new URL(url).hostname,
                      )
                    : h('span', { class: 'image-alt' }, t.content || '图片')),
          )
          break
        }
        default: {
          const match = task && index === 1 && t.content.match(/^\[([ xX])\]\s+/)
          if (match) {
            const done = match[1] !== ' '
            result.push(
              h(
                'span',
                { class: 'task-check', 'aria-label': done ? '已完成' : '未完成' },
                done ? '☑' : '☐',
              ),
              t.content.slice(match[0].length),
            )
          } else result.push(t.content)
        }
      }
    }
    return result
  }
  return group(false)
}
// Prompts stay literal, including code and instructions. Only explicitly
// linked local pictures get an additional preview under the prompt.
function promptImages() {
  if (!props.allowImages || !tokens.value) return []
  const paths = new Set<string>()
  for (const block of tokens.value) {
    for (const token of block.children || []) {
      if (token.type !== 'image' && token.type !== 'link_open') continue
      const path = imagePath(linkAttribute(token, token.type === 'image' ? 'src' : 'href'))
      if (path) paths.add(path)
    }
  }
  return Array.from(paths, (path) => imageLink(path, ''))
}
// Split only at complete block boundaries. Preserve references, code fences,
// lists and display math while skipping offscreen layout in long histories.
function blocks(list: Token[]) {
  if (props.text.length < 48000) return renderTokens(list)
  const groups = []
  let start = 0,
    size = 0
  for (let i = 0; i < list.length; i++) {
    const t = list[i]
    if (t.level === 0 && t.nesting >= 0 && (size >= 16000 || i - start >= 250)) {
      groups.push(h('div', { class: 'reply-part' }, renderTokens(list.slice(start, i))))
      start = i
      size = 0
    }
    size += t.content.length
  }
  groups.push(h('div', { class: 'reply-part' }, renderTokens(list.slice(start))))
  return groups
}
const Markdown = () => {
  if (props.prompt) return [props.text, ...promptImages()]
  return tokens.value
    ? h('div', { class: 'reply' }, blocks(tokens.value))
    : h('p', { class: 'reply plain' }, props.text)
}
</script>
<script lang="ts">
const parser = new MarkdownIt({ html: false, linkify: true })
parser.linkify.set({ fuzzyLink: false, fuzzyEmail: false })
// Consume delimiters before Markdown escapes, emphasis and links. Code spans
// and fences already own their contents, so examples remain literal.
parser.inline.ruler.before('escape', 'formula', (state, silent) => {
  const { src, pos, posMax } = state
  if (src[pos] !== '$' && src[pos] !== '\\') return false
  const pair = src.slice(pos, pos + 2)
  const open = pair === '\\(' || pair === '\\[' || pair === '$$' ? pair : src[pos]
  if (open === '\\') return false
  const close = open === '\\(' ? '\\)' : open === '\\[' ? '\\]' : open
  const start = pos + open.length
  if (open === '$' && (src[pos - 1] === '$' || /\s/.test(src[start]))) return false
  for (let i = start; i < Math.min(posMax, start + 8192); i++) {
    if (open === '$' && src[i] === '\n') return false
    if (!src.startsWith(close, i)) {
      if (src[i] === '\\') i++
      continue
    }
    if (i === start || i + close.length > posMax) return false
    if (open === '$' && (/\s/.test(src[i - 1]) || /[\d$]/.test(src[i + 1]))) return false
    state.pos = i + close.length
    if (!silent) {
      const token = state.push('formula', '', 0)
      token.content = src.slice(start, i)
      token.markup = open
      token.meta = { source: src.slice(pos, state.pos) }
    }
    return true
  }
  return false
})
// A standalone display may contain blank lines, alignment or Markdown-like
// list markers. Keep the entire environment together until the closing line.
parser.block.ruler.before(
  'paragraph',
  'formula',
  (state, start, end, silent) => {
    const line = (n: number) =>
      state.src.slice(state.bMarks[n] + state.tShift[n], state.eMarks[n]).trim()
    const open = line(start)
    if (open !== '$$' && open !== '\\[') return false
    const close = open === '$$' ? '$$' : '\\]'
    for (let n = start + 1; n < end && state.eMarks[n] - state.bMarks[start] <= 8192; n++) {
      if (line(n) !== close) continue
      if (silent) return true
      const token = state.push('formula', '', 0)
      token.markup = open
      token.content = state.getLines(start + 1, n, state.blkIndent, false)
      token.meta = { source: state.getLines(start, n + 1, state.blkIndent, false) }
      state.line = n + 1
      return true
    }
    return false
  },
  { alt: ['paragraph'] },
)

// Known desktop notices are passive. They cannot invoke an app action.
parser.block.ruler.before(
  'paragraph',
  'directive',
  (state, start, _end, silent) => {
    const line = state.src.slice(state.bMarks[start] + state.tShift[start], state.eMarks[start])
    const m =
      /^::(code-comment|inbox-item|browser-complete|create-pull-request)\{(.{1,4096})\}\s*$/.exec(
        line,
      )
    if (!m) return false
    const fields: Record<string, string> = Object.create(null)
    for (const pair of m[2].matchAll(/(\w+)=("(?:[^"\\]|\\.)*"|\d+)/g)) {
      try {
        fields[pair[1]] = String(JSON.parse(pair[2]))
      } catch {
        return false
      }
    }
    if (!fields.title && !fields.body) return false
    if (silent) return true
    const token = state.push('directive', '', 0)
    token.meta = fields
    token.markup = m[1]
    state.line = start + 1
    return true
  },
  { alt: ['paragraph'] },
)

// Markdown rejects file: URLs and unquoted spaces. Capture these only as
// local destinations, never as navigable URLs or browser file requests.
parser.inline.ruler.after('link', 'local_file', (state, silent) => {
  const { src, pos, posMax } = state
  if (src[pos] !== '[' || state.linkLevel) return false
  const end = state.md.helpers.parseLinkLabel(state, pos, true)
  if (end < 0 || src[end + 1] !== '(') return false
  const start = end + 2
  let depth = 0
  for (let i = start; i < Math.min(posMax, start + 4096); i++) {
    if (src[i] === '\n') break
    if (src[i] === '(') depth++
    if (src[i] !== ')' || depth-- > 0) continue
    const raw = src
      .slice(start, i)
      .trim()
      .replace(/^<(.+)>$/, '$1')
    if (!localPath(raw)) return false
    if (!silent) {
      state.push('link_open', 'a', 1).attrSet('href', raw)
      state.push('text', '', 0).content = src.slice(pos + 1, end)
      state.push('link_close', 'a', -1)
    }
    state.pos = i + 1
    return true
  }
  return false
})
const containers = new Set([
  'p',
  'strong',
  'em',
  's',
  'ul',
  'li',
  'blockquote',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'thead',
  'tbody',
  'tr',
  'th',
  'td',
])
function safeURL(raw: string | null) {
  if (!raw || !/^https?:\/\//i.test(raw)) return
  try {
    const url = new URL(raw)
    if (!url.username && !url.password) return url.href
  } catch {
    return
  }
}
</script>
<template><Markdown /></template>
<style>
.reply {
  line-height: 1.72;
  margin: 0;
  white-space: normal;
  overflow-wrap: anywhere;
}
.reply .output-note {
  border-left: 3px solid var(--link);
  padding: 8px 12px;
  background: var(--soft);
  margin-block: 10px;
}
.reply .output-note > * {
  display: block;
}
.reply-part {
  content-visibility: auto;
  contain-intrinsic-block-size: auto 420px;
}
.reply .remote-image {
  color: var(--link);
  font-size: inherit;
  padding-inline: 4px;
  overflow-wrap: anywhere;
}
.reply.plain {
  white-space: pre-wrap;
}
.reply :is(h1, h2, h3, h4, h5, h6) {
  font-weight: 650;
  font-size: 1.055em;
  line-height: 1.43;
  letter-spacing: -0.015em;
  color: var(--ink);
  margin: 1.15em 0 0.55em;
}
.reply h1 {
  font-size: 1.35em;
}
.reply h2 {
  font-size: 1.2em;
}
.reply :is(p, ol, ul, blockquote, .snippet, .diagram, .table-scroll) {
  margin: 0.78em 0;
}
.reply :is(ul, ol) {
  padding-left: 1.45em;
}
.reply li {
  margin: 0.32em 0;
  padding-left: 0.15em;
}
.reply li::marker {
  color: var(--sub);
}
.reply li.task {
  list-style: none;
  margin-left: -1.45em;
}
.reply li :is(ul, ol) {
  margin-block: 0.25em;
}
.reply blockquote {
  border-left: 3px solid var(--line);
  padding-left: 14px;
  color: var(--sub);
}
.reply hr {
  height: 1px;
  border: none;
  background: var(--line);
  margin: 1.3em 0;
}
.reply a {
  text-decoration: underline;
  text-underline-offset: 3px;
}
.reply .task-check {
  margin-right: 0.4em;
  color: var(--link);
}
.reply .image-alt {
  color: var(--sub);
  font-style: italic;
}
.reply .table-scroll {
  overflow-x: auto;
  max-width: 100%;
  border-block: 1px solid var(--line);
}
.reply table {
  border-collapse: collapse;
  min-width: 100%;
  font-size: 14px;
  line-height: 1.55;
}
.reply th,
.reply td {
  text-align: left;
  padding: 10px;
  min-width: 6.8em;
  vertical-align: top;
  border-bottom: 1px solid var(--line);
}
.reply th {
  background: var(--soft);
  font-weight: 600;
}
.reply tbody tr:last-child td {
  border-bottom: 0;
}
.reply > :first-child {
  margin-top: 0;
}
.reply > :last-child {
  margin-bottom: 0;
}
.snippet {
  background: var(--soft);
  border-radius: 15px;
  overflow: hidden;
}
.snippet > div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 6px 0 14px;
  color: var(--sub);
  font-size: 13px;
  border-bottom: 1px solid var(--line);
}
.snippet button {
  flex: none;
  padding: 0 9px;
  gap: 5px;
}
.snippet button svg {
  width: 15px;
  height: 15px;
}
.snippet pre {
  margin: 0;
  overflow: auto;
  white-space: pre;
  border-radius: 0;
  max-height: 46dvh;
}
.reply code {
  background: var(--soft);
  border-radius: 5px;
  padding: 2px 4px;
  font-size: 0.89em;
}
</style>
