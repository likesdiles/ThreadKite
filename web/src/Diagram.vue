<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Check, Copy, Download, Expand, ZoomIn, ZoomOut, X } from '@lucide/vue'
import { saveFailure } from './androidSave'
import { renderDiagram } from './diagrams'
import { saveBlob } from './transfers'

const props = defineProps<{ text: string; copied: boolean }>()
defineEmits<{ copy: [] }>()
const card = ref<HTMLElement>()
const full = ref<HTMLDialogElement>()
const canvas = ref<HTMLElement>()
const image = ref<HTMLImageElement>()
const src = ref('')
const code = ref(false)
const failed = ref(false)
const zoom = ref(false)
const visible = ref(false)
const exportError = ref('')
const media = matchMedia('(prefers-color-scheme: dark)')
const dark = ref(media.matches)
function theme() {
  dark.value = media.matches
}
let observer: IntersectionObserver | undefined
onMounted(() => {
  media.addEventListener('change', theme)
  if (!window.IntersectionObserver) {
    visible.value = true
    return
  }
  observer = new IntersectionObserver(
    ([entry]) => {
      if (!entry.isIntersecting) return
      visible.value = true
      observer?.disconnect()
    },
    { rootMargin: '280px' },
  )
  observer.observe(card.value!)
})
onUnmounted(() => {
  observer?.disconnect()
  media.removeEventListener('change', theme)
})

watch([visible, () => props.text, dark], ([ready, text, night], _, cleanup) => {
  if (!ready) return
  failed.value = false
  exportError.value = ''
  const request = new AbortController()
  // Let a burst of streamed Markdown settle before laying it out.
  const timer = window.setTimeout(async () => {
    const svg = await renderDiagram(text, night, request.signal)
    if (request.signal.aborted) return
    src.value = svg ? 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg) : ''
    failed.value = !svg
  }, 160)
  cleanup(() => {
    window.clearTimeout(timer)
    request.abort()
  })
})
async function open(readable = false) {
  zoom.value = readable && (image.value?.naturalWidth || 0) > window.innerWidth
  full.value?.showModal()
  await nextTick()
  if (canvas.value) {
    canvas.value.scrollTop = 0
    canvas.value.scrollLeft = (canvas.value.scrollWidth - canvas.value.clientWidth) / 2
  }
}
function save() {
  const img = image.value
  if (!img?.naturalWidth) return
  // Only rasterize for an explicit download. A bounded canvas avoids
  // allocating a full-size bitmap for a very large graph.
  const scale = Math.min(3, 4096 / Math.max(img.naturalWidth, img.naturalHeight))
  try {
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(img.naturalWidth * scale))
    canvas.height = Math.max(1, Math.round(img.naturalHeight * scale))
    const ctx = canvas.getContext('2d')
    if (!ctx) throw Error()
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
    canvas.toBlob((blob) => {
      if (!blob) {
        exportError.value = '图片保存失败，请复制源码。'
        return
      }
      exportError.value = ''
      void saveBlob(blob, 'ThreadKite-diagram.png').catch((error) => {
        exportError.value = saveFailure(error)
      })
    })
  } catch {
    exportError.value = '图片保存失败，请复制源码。'
  }
}
</script>

<template>
  <section ref="card" class="diagram" aria-label="Mermaid 图表">
    <div class="tools">
      <button :aria-pressed="!code && !failed" :disabled="failed" @click="code = false">
        图表
      </button>
      <button :aria-pressed="code || failed" @click="code = true">源码</button>
      <div class="diagram-actions">
        <button
          :aria-label="copied ? '已复制图表源码' : '复制图表源码'"
          title="复制源码"
          @click="$emit('copy')"
        >
          <Check v-if="copied" /><Copy v-else />
        </button>
        <button
          v-if="src && !failed"
          aria-label="下载图表 PNG"
          title="下载 PNG"
          @click="save"
        >
          <Download />
        </button>
        <button v-if="src && !failed" aria-label="全屏查看图表" title="全屏" @click="open()">
          <Expand />
        </button>
      </div>
    </div>
    <div v-if="failed" class="hint" role="status">暂时无法绘制此图，已显示源码。</div>
    <div v-if="exportError" class="hint" role="status">{{ exportError }}</div>
    <pre v-if="code || failed">{{ text }}</pre>
    <button
      v-show="!code && !failed"
      class="preview"
      aria-label="打开图表"
      @click="open(true)"
      :disabled="!src"
    >
      <img v-if="src" ref="image" :src="src" alt="Mermaid 图表" @error="failed = true" />
      <span v-else role="status">正在绘制图表…</span>
    </button>
    <dialog ref="full" aria-label="查看图表" @close="zoom = false">
      <div class="tools">
        <button aria-label="关闭图表" @click="full?.close()"><X /></button>
        <strong>Mermaid 图表</strong>
        <button :aria-label="zoom ? '适应屏幕' : '放大图表'" @click="zoom = !zoom">
          <ZoomOut v-if="zoom" /><ZoomIn v-else />
        </button>
      </div>
      <div ref="canvas" class="canvas" :class="{ zoom }">
        <img v-if="src" :src="src" alt="Mermaid 图表" @click="zoom = !zoom" />
      </div>
    </dialog>
  </section>
</template>

<style scoped>
.diagram {
  border: 1px solid var(--line);
  border-radius: 15px;
  overflow: hidden;
  max-width: 100%;
  background: var(--paper);
}
.tools,
.diagram-actions {
  display: flex;
  align-items: center;
}
.tools {
  background: var(--soft);
  color: var(--sub);
  padding: 0 5px;
  font-size: 13px;
  gap: 2px;
  justify-content: space-between;
}
.diagram-actions {
  margin-left: auto;
}
.tools button {
  min-width: 38px;
  min-height: 42px;
  border-radius: 9px;
}
.tools button[aria-pressed] {
  padding: 0 10px;
  font-weight: 550;
}
.tools button[aria-pressed='true'] {
  color: var(--link);
  background: var(--paper);
  min-height: 32px;
  box-shadow: var(--shadow);
}
.tools svg {
  width: 17px;
  height: 17px;
}
.tools button:enabled:hover {
  color: var(--link);
}
.diagram pre {
  max-height: 46dvh;
  overflow: auto;
  white-space: pre;
  border-radius: 0;
  margin: 0;
  padding: 14px;
  background: var(--paper);
}
.hint {
  padding: 10px 12px 0;
  font-size: 13px;
  color: var(--sub);
}
.preview {
  width: 100%;
  min-height: 112px;
  border-radius: 0;
  font-size: 13px;
  color: var(--sub);
  cursor: zoom-in;
}
img {
  display: block;
  max-width: 100%;
  object-fit: contain;
}
.preview img {
  width: 100%;
  max-height: min(65dvh, 720px);
}
dialog[open] {
  position: fixed;
  inset: 0;
  width: 100%;
  height: 100%;
  max-width: 100%;
  max-height: 100%;
  margin: 0;
  border-radius: 0;
  display: grid;
  grid-template-rows: auto minmax(0, 1fr);
  padding: var(--safe-top) 0 env(safe-area-inset-bottom);
}
.canvas {
  overflow: auto;
  overscroll-behavior: contain;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: zoom-in;
}
.canvas img {
  width: 100%;
  height: 100%;
}
.canvas.zoom {
  display: block;
  cursor: zoom-out;
}
.zoom img {
  max-width: none;
  width: max(160%, 820px);
  height: auto;
  margin: auto;
}
</style>
