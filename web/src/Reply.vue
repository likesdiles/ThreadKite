<script setup lang="ts">
import { computed, h, type VNodeChild } from 'vue'
import MarkdownIt, { type Token } from 'markdown-it'
import { Check, Copy } from '@lucide/vue'
import InlineImage from './InlineImage.vue'
import { imagePath, localPath, type Picture } from './pictures'
import FileDownload from './FileDownload.vue'
import type { Source } from './transfers'
import { nativeAndroid } from './api'
import Diff from './Diff.vue'
import Diagram from './Diagram.vue'

const props = defineProps<{
  text: string
  copied: string
  thread: string
  prompt?: boolean
  allowImages: boolean
  download?: Omit<Source, 'path'>
}>()
function artifact(path: string | undefined, label = '') {
  if (
    !path ||
    !props.download ||
    !/\.[a-z0-9]{1,16}$/i.test(path) ||
    /(?:^|\/)\.(?!local\/packages\/)/.test(path)
  )
    return
  return h(FileDownload, {
    source: { ...props.download, path },
    label: label || path.split('/').pop(),
  })
}
const emit = defineEmits<{ copy: [text: string]; picture: [picture: Picture] }>()
function imageLink(path: string, label: string) {
  return h(InlineImage, {
    thread: props.thread,
    picture: { path, name: label || path.split('/').pop() || '图片' },
    onOpen: (picture: Picture) => emit('picture', picture),
  })
}
const tokens = computed(() => {
  // Expanded traces can be megabytes. Keep those as one selectable text node.
  if (props.text.length > 120000 || (props.prompt && !props.text.includes(']('))) return null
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
  if (language.toLowerCase() === 'mermaid') {
    return h(Diagram, { text, copied, onCopy: () => emit('copy', text) })
  }
  return h('section', { class: 'snippet' }, [
    h('div', [
      h('span', language),
      h('button', { 'aria-label': '复制代码', onClick: () => emit('copy', text) }, [
        h(copied ? Check : Copy),
        copied ? '已复制' : '复制',
      ]),
    ]),
    /^(diff|patch)$/i.test(language) ? h(Diff, { text }) : h('pre', text),
  ])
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
          const path = props.allowImages && imagePath(raw)
          if (path) {
            result.push(imageLink(path, children.filter((c) => typeof c === 'string').join('')))
            continue
          }
          const file = artifact(
            localPath(raw),
            children.filter((c) => typeof c === 'string').join(''),
          )
          if (file) {
            result.push(file)
            continue
          }
          const href = safeURL(raw)
          result.push(
            href
              ? h('a', { href, target: nativeAndroid ? '_self' : '_blank', rel: 'noreferrer noopener' }, children)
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
        case 'inline':
          result.push(...renderTokens(t.children || [], inList && !result.length))
          break
        case 'code_inline': {
          const path =
            props.allowImages &&
            /^(?:\/|\.\/|[\p{L}\d_-]+\/)/u.test(t.content) &&
            imagePath(t.content)
          if (path) {
            result.push(imageLink(path, ''))
            break
          }
          result.push(
            (!inList &&
              /^(?:\/|\.\/|[\p{L}\d_-]+\/)[^`\n]+$/u.test(t.content) &&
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
          const path = props.allowImages && imagePath(linkAttribute(t, 'src'))
          result.push(
            path
              ? imageLink(path, t.content)
              : h('span', { class: 'image-alt' }, t.content || '图片'),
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
const Markdown = () => {
  if (props.prompt) return [props.text, ...promptImages()]
  return tokens.value
    ? h('div', { class: 'reply' }, renderTokens(tokens.value))
    : h('p', { class: 'reply plain' }, props.text)
}
</script>
<script lang="ts">
const parser = new MarkdownIt({ html: false, linkify: true })
parser.linkify.set({ fuzzyLink: false, fuzzyEmail: false })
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
