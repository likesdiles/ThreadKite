<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight, ZoomIn, ZoomOut } from '@lucide/vue'
import { getDocument, GlobalWorkerOptions, type PDFDocumentProxy } from 'pdfjs-dist'
import pdfWorker from 'pdfjs-dist/build/pdf.worker.min.mjs?url'

GlobalWorkerOptions.workerSrc = pdfWorker
const props = defineProps<{ bytes: Uint8Array<ArrayBuffer> }>()
const canvas = ref<HTMLCanvasElement>()
const page = ref(1),
  pages = ref(0),
  zoom = ref(false),
  failed = ref(false),
  loading = ref(true)
let closed = false
let doc: PDFDocumentProxy | undefined
const task = getDocument({
  data: props.bytes,
  isEvalSupported: false,
  useWasm: false,
  enableXfa: false,
  maxImageSize: 16000000,
  disableFontFace: true,
  useSystemFonts: true,
  useWorkerFetch: false,
})
task.promise
  .then((value) => {
    if (!closed) {
      doc = value
      pages.value = value.numPages
    }
  })
  .catch(() => {
    failed.value = true
  })
watch([canvas, pages, page, zoom], async (_, __, cleanup) => {
  const el = canvas.value
  if (!doc || !el) return
  let stale = false
  let render: ReturnType<Awaited<ReturnType<PDFDocumentProxy['getPage']>>['render']> | undefined
  cleanup(() => {
    stale = true
    render?.cancel()
  })
  loading.value = true
  try {
    const sheet = await doc.getPage(page.value)
    if (stale) return
    const size = sheet.getViewport({ scale: 1 })
    const scale = Math.min((zoom.value ? 2400 : 1440) / size.width, 3600 / size.height)
    const viewport = sheet.getViewport({ scale })
    el.width = viewport.width
    el.height = viewport.height
    render = sheet.render({ canvas: el, viewport })
    await render.promise
    if (!stale) {
      sheet.cleanup()
      loading.value = false
    }
  } catch {
    if (!stale) failed.value = true
  }
})
onUnmounted(() => {
  closed = true
  void task.destroy()
})
</script>
<template>
  <p v-if="failed" role="status">无法打开此 PDF，请下载后查看。</p>
  <template v-else>
    <div class="page-controls">
      <button aria-label="上一页" :disabled="page <= 1" @click="page--"><ChevronLeft /></button>
      <span>{{ pages ? page + ' / ' + pages : '正在打开…' }}</span>
      <button aria-label="下一页" :disabled="page >= pages" @click="page++">
        <ChevronRight />
      </button>
      <button :aria-label="zoom ? '适应宽度' : '放大页面'" @click="zoom = !zoom">
        <ZoomOut v-if="zoom" /><ZoomIn v-else />
      </button>
    </div>
    <div class="sheet-body" :aria-busy="loading">
      <canvas
        ref="canvas"
        :style="{ width: zoom ? '180%' : '100%' }"
        :aria-label="'PDF 第 ' + page + ' 页'"
      />
    </div>
  </template>
</template>
