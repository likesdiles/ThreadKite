<script setup lang="ts">
import { onMounted, onUnmounted, ref, shallowRef, defineAsyncComponent, watch } from 'vue'
import { X } from '@lucide/vue'
import { previewBytes, type Source } from './transfers'
import { SaveError } from './androidSave'
import { pictureURL } from './pictures'
import { media, previewType } from './artifacts'
import type { Section } from './documents'
import SheetView from './SheetView.vue'
import JsonTree from './JsonTree.vue'
import SafePage from './SafePage.vue'

const PdfPages = defineAsyncComponent(() => import('./PdfPages.vue'))
const props = defineProps<{ source: Source }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const progress = ref(0),
  error = ref('')
const name = props.source.path.split(/[\\/]/).pop() || '文件'
const ext = previewType(name)
const mime = media[ext] || ''
const url = ref(''),
  text = ref<string>()
const sections = shallowRef<Section[]>()
const pdf = shallowRef<Uint8Array<ArrayBuffer>>()
const json = shallowRef<unknown>()
const controller = new AbortController()
const { signal } = controller
const unsupported = () => {
  error.value = '此设备无法预览该格式，请下载原文件查看。'
}
watch(
  () => JSON.stringify(props.source),
  () => dialog.value?.close(),
)
onMounted(async () => {
  dialog.value!.showModal()
  try {
    const limit = /^(audio|video)/.test(mime)
      ? 64
      : ext === 'pdf'
        ? 32
        : /^(htm|html|json|md|txt|svg)$/.test(ext)
          ? 2
          : 12
    const bytes = await previewBytes(props.source, limit << 20, signal, (n) => {
      progress.value = n
    })
    if (signal.aborted) return
    if (ext === 'pdf') pdf.value = bytes
    else if (mime || ext === 'heic' || ext === 'heif') {
      const src = await pictureURL(new Blob([bytes], { type: mime || 'image/' + ext }), signal)
      if (signal.aborted) {
        URL.revokeObjectURL(src)
        return
      }
      url.value = src
    } else if (['xlsx', 'pptx', 'docx', 'csv', 'tsv'].includes(ext)) {
      const { office, delimited } = await import('./documents')
      if (signal.aborted) return
      const parsed =
        ext === 'csv' || ext === 'tsv'
          ? [delimited(new TextDecoder().decode(bytes), ext === 'tsv' ? '\t' : ',')]
          : office(bytes, ext)
      if (!parsed.length) throw Error()
      sections.value = parsed
    } else {
      const raw = new TextDecoder().decode(bytes)
      if (ext === 'json') json.value = JSON.parse(raw)
      else text.value = raw
    }
  } catch (e) {
    if (!signal.aborted)
      error.value =
        e instanceof SaveError ? e.message : '无法预览。请检查文件和权限，或下载后查看。'
  }
})
onUnmounted(() => {
  controller.abort()
  if (url.value.startsWith('blob:')) URL.revokeObjectURL(url.value)
})
</script>
<template>
  <Teleport to="body">
    <dialog
      class="file-view"
      ref="dialog"
      :aria-label="'预览 ' + name"
      @close="emit('close')"
      @click.self="dialog?.close()"
    >
      <div class="viewer">
        <div class="file-heading">
          <strong>{{ name }}</strong>
          <button aria-label="关闭文件预览" @click="dialog?.close()"><X /></button>
        </div>
        <p v-if="error" role="status" class="notice">{{ error }}</p>
        <PdfPages v-else-if="pdf" :bytes="pdf" />
        <SheetView v-else-if="sections" :sections="sections" />
        <div v-else-if="json !== undefined" class="sheet-body"><JsonTree :value="json" /></div>
        <SafePage v-else-if="text !== undefined && /^html?$/.test(ext)" :html="text" />
        <pre v-else-if="text !== undefined" class="sheet-body">{{ text }}</pre>
        <div v-else-if="url" class="media-stage">
          <img
            v-if="!mime || mime.startsWith('image/')"
            :src="url"
            :alt="name"
            @error="unsupported"
          />
          <video
            v-else-if="mime.startsWith('video/')"
            :src="url"
            controls
            playsinline
            @error="unsupported"
          />
          <audio v-else :src="url" controls @error="unsupported" />
        </div>
        <p v-else role="status" class="notice">
          {{ progress === 100 ? '正在解码…' : '正在读取 ' + progress + '%' }}
        </p>
      </div>
    </dialog>
  </Teleport>
</template>
<style>
dialog.file-view {
  width: min(100%, 960px);
  margin: auto;
  max-height: 94dvh;
  border-radius: 18px;
}
.file-view .viewer {
  height: min(85dvh, 940px);
  display: flex;
  flex-direction: column;
  padding-bottom: env(safe-area-inset-bottom);
}
.file-heading,
.page-controls {
  display: flex;
  align-items: center;
  padding: 4px 10px;
  flex: none;
  border-bottom: 1px solid var(--line);
  gap: 8px;
}
.file-heading strong {
  flex: 1;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 16px;
  padding-left: 6px;
}
.page-controls {
  justify-content: center;
  font-variant-numeric: tabular-nums;
  font-size: 14px;
}
.file-view .sheet-body {
  flex: 1;
  overflow: auto;
  overscroll-behavior: contain;
  max-height: none;
}
.file-view .notice,
.reply .notice {
  display: block;
  padding: 12px 16px;
  font-size: 14px;
  color: var(--sub);
}
.media-stage {
  display: grid;
  flex: 1;
  place-items: center;
  overflow: auto;
  background: var(--soft);
}
.media-stage :is(img, canvas, video, audio) {
  max-width: 100%;
  max-height: 74dvh;
  min-width: 0;
  object-fit: contain;
}
@media (max-width: 680px) {
  dialog.file-view {
    margin: auto auto 0;
    border-radius: 18px 18px 0 0;
  }
}
</style>
