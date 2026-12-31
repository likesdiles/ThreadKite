<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue'
import { Check, Copy } from '@lucide/vue'
import { highlight } from './highlight'
import Diff from './Diff.vue'
import JsonTree from './JsonTree.vue'
import SheetView from './SheetView.vue'
import type { Section } from './documents'

const ChartView = defineAsyncComponent(() => import('./ChartView.vue'))
const SafePage = defineAsyncComponent(() => import('./SafePage.vue'))
const props = defineProps<{ text: string; language: string; copied: boolean }>()
defineEmits<{ copy: [] }>()
const lang = computed(() => props.language.toLowerCase())
const block = ref<HTMLElement>()
const near = ref(false)
let io: IntersectionObserver | undefined
onMounted(() => {
  if (!window.IntersectionObserver) {
    near.value = true
    return
  }
  io = new IntersectionObserver(
    (entries) => {
      if (entries.some((e) => e.isIntersecting)) {
        near.value = true
        io?.disconnect()
      }
    },
    { rootMargin: '350px' },
  )
  io.observe(block.value!)
})
onUnmounted(() => io?.disconnect())
const code = ref(true),
  failed = ref(false)
const json = computed(() => {
  if (lang.value === 'json' && props.text.length <= 250000) {
    try {
      return JSON.parse(props.text)
    } catch {
      return undefined
    }
  }
})
const table = ref<Section>()
const mode = computed(() => {
  if (json.value !== undefined) return '树形'
  if (table.value) return '表格'
  if (/^(echarts|plotly)$/.test(lang.value)) return '图表'
  if (/^(html?|svg)$/.test(lang.value)) return '预览'
  return ''
})
watch(
  [lang, () => props.text],
  async ([language, text], _, cleanup) => {
    failed.value = false
    table.value = undefined
    code.value = !/^(json|echarts|plotly|csv|tsv)$/.test(language)
    if (language === 'csv' || language === 'tsv') {
      let stale = false
      cleanup(() => {
        stale = true
      })
      try {
        const { delimited } = await import('./documents')
        if (!stale) table.value = delimited(text, language === 'csv' ? ',' : '\t')
      } catch {
        if (!stale) code.value = true
      }
    }
  },
  { immediate: true },
)
const showSource = computed(() => !mode.value || code.value || failed.value)
const pre = ref<HTMLElement>()
watch(
  [pre, near, lang, () => props.text],
  ([el, visible, language, text], _, cleanup) => {
    if (!el) return
    el.textContent = text
    if (!visible) return
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      const html = await highlight(text, language, controller.signal)
      if (!html || controller.signal.aborted) return
      const template = document.createElement('template')
      // Highlight.js escapes the source. Only admit spans with no attributes
      // other than class, and verify that highlighting preserved every byte.
      template.innerHTML = html
      if (
        template.content.textContent !== text ||
        Array.from(template.content.querySelectorAll('*')).some(
          (n) => n.tagName !== 'SPAN' || n.getAttributeNames().some((a) => a !== 'class'),
        )
      )
        return
      el.replaceChildren(template.content)
    }, 120)
    cleanup(() => {
      clearTimeout(timer)
      controller.abort()
    })
  },
  { flush: 'post' },
)
const svg = computed(() =>
  lang.value === 'svg' && !showSource.value
    ? 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(props.text)
    : '',
)
</script>
<template>
  <section class="snippet" ref="block">
    <div>
      <span>{{ language }}</span>
      <button v-if="mode && !failed" class="code-mode" @click="code = !code">
        {{ showSource ? mode : '源码' }}
      </button>
      <button aria-label="复制代码" @click="$emit('copy')">
        <Check v-if="copied" /><Copy v-else />{{ copied ? '已复制' : '复制' }}
      </button>
    </div>
    <small v-if="failed" class="notice">暂时无法预览，已显示源码。</small>
    <Diff v-if="/^(diff|patch)$/.test(lang)" :text="text" />
    <pre v-else-if="showSource" ref="pre" />
    <aside v-else class="rich-body">
      <JsonTree v-if="json !== undefined" :value="json" />
      <SheetView v-else-if="table" :sections="[table]" />
      <SafePage v-else-if="/^html?$/.test(lang)" :html="text" />
      <img v-else-if="svg" :src="svg" alt="SVG 预览" @error="failed = true" />
      <ChartView v-else-if="near" :raw="text" :kind="lang" @failed="failed = true" />
    </aside>
  </section>
</template>
<style>
.snippet .code-mode {
  margin-left: auto;
  color: var(--link);
}
.snippet .rich-body {
  display: block;
  max-height: 58dvh;
  overflow: auto;
  padding: 0;
  min-height: 40px;
}
.snippet .rich-body img {
  display: block;
  max-width: 100%;
  max-height: 55dvh;
  margin: auto;
}
.snippet .rich-body .sheet-body {
  overflow: auto;
}
.snippet pre :is(.hljs-keyword, .hljs-selector-tag, .hljs-literal) {
  color: light-dark(#813199, #df9bfb);
}
.snippet pre :is(.hljs-string, .hljs-attr, .hljs-addition) {
  color: light-dark(#086647, #8adbb9);
}
.snippet pre :is(.hljs-title, .hljs-built_in, .hljs-name, .hljs-type) {
  color: var(--link);
}
.snippet pre :is(.hljs-number, .hljs-variable, .hljs-attribute) {
  color: light-dark(#974405, #ffb177);
}
.snippet pre .hljs-comment {
  color: var(--sub);
  font-style: italic;
}
</style>
