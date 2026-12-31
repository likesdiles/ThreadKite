<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { X, ZoomIn, ZoomOut, RefreshCw, Download } from '@lucide/vue'
import { saveFailure } from './androidSave'
import { saveBlob } from './transfers'
import { originalPicture, pictureURL, issues, type Picture } from './pictures'
import LiveRegion from './LiveRegion.vue'

const props = defineProps<{ picture: Picture; thread: string }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const src = ref('')
const progress = ref(0)
let original: Blob | undefined
const saved = ref('')
function release() {
  original = undefined
  saved.value = ''
  request?.abort()
  if (src.value) URL.revokeObjectURL(src.value)
  src.value = ''
}
const dimensions = ref('')
const zoom = ref(false)
const failure = ref('')
async function savePicture() {
  if (!original) return
  const suffix = original.type.slice(6).replace('jpeg', 'jpg')
  const name = props.picture.path?.split(/[\\/]/).pop() || props.picture.name
  try {
    await saveBlob(
      original,
      /\.(?:png|jpe?g|webp|gif|avif|svg|heic|heif)$/i.test(name) ? name : name + '.' + suffix,
    )
    saved.value = ''
  } catch (error) {
    saved.value = saveFailure(error)
  }
}
let request: AbortController | undefined

async function load() {
  release()
  progress.value = 0
  const controller = (request = new AbortController())
  failure.value = ''
  zoom.value = false
  src.value = dimensions.value = ''
  try {
    const blob = await originalPicture(
      props.thread,
      props.picture,
      controller.signal,
      (percent) => {
        progress.value = percent
      },
    )
    if (!controller.signal.aborted) {
      const url = await pictureURL(blob, controller.signal)
      if (controller.signal.aborted) {
        URL.revokeObjectURL(url)
        return
      }
      original = blob
      src.value = url
    }
  } catch (error) {
    if (!controller.signal.aborted) failure.value = (error as Error).message
  }
}
function ready(event: Event) {
  const img = event.target as HTMLImageElement
  dimensions.value = img.naturalWidth + ' × ' + img.naturalHeight
}
onMounted(() => {
  dialog.value?.showModal()
  void load()
})
onUnmounted(release)
</script>

<template>
  <dialog class="viewer" ref="dialog" aria-label="查看图片" @close="emit('close')">
    <div class="viewer-title">
      <button aria-label="关闭图片" @click="dialog?.close()"><X /></button>
      <strong>{{ picture.name }}</strong>
      <button v-if="dimensions" :aria-label="zoom ? '适应屏幕' : '放大图片'" @click="zoom = !zoom">
        <ZoomOut v-if="zoom" /><ZoomIn v-else />
      </button>
      <span v-else />
    </div>
    <div class="viewer-body" :class="{ zoom }">
      <div v-if="failure" class="failure" role="alert">
        <strong>暂时无法查看图片</strong>
        <p>{{ failure }}</p>
        <button @click="load"><RefreshCw />重试</button>
      </div>
      <template v-else>
        <div v-if="!dimensions" role="status">
          正在读取图片…{{ progress ? ' ' + progress + '%' : '' }}
        </div>
        <img
          v-if="src"
          :src="src"
          :alt="picture.name"
          @load="ready"
          @error="failure = issues.format"
          @click="zoom = !zoom"
        />
      </template>
    </div>
    <div class="size">
      <LiveRegion tag="span">{{ saved || dimensions }}</LiveRegion><button
        v-if="dimensions"
        @click="savePicture"
      >
        <Download />下载图片
      </button>
    </div>
  </dialog>
</template>

<style scoped>
.viewer[open] {
  width: 100%;
  max-width: none;
  height: 100%;
  max-height: none;
  margin: 0;
  border-radius: 0;
  background: #101113;
  color: #fafafa;
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  padding: var(--safe-top) 0 env(safe-area-inset-bottom);
}
.viewer-title {
  display: grid;
  grid-template-columns: 44px minmax(0, 1fr) 44px;
  align-items: center;
  padding: 8px;
}
.viewer-title strong {
  text-align: center;
  font-size: 15px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.viewer-body {
  min-width: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: auto;
  overscroll-behavior: contain;
}
.viewer-body img {
  display: block;
  max-width: 100%;
  max-height: 100%;
  cursor: zoom-in;
}
.viewer-body.zoom {
  display: block;
}
.zoom img {
  margin: auto;
  width: 200%;
  max-width: none;
  max-height: none;
  cursor: zoom-out;
}
.size,
.failure,
[role='status'] {
  text-align: center;
  color: #babdc4;
  font-size: 14px;
}
.failure strong {
  color: white;
  font-size: 16px;
}
.failure p {
  padding-inline: 20px;
}
.failure button {
  color: white;
  background: #303338;
  padding: 0 18px;
}
.size {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 16px;
  min-height: 50px;
  padding-top: 10px;
  font-variant-numeric: tabular-nums;
}
.size button {
  color: white;
  background: #303338;
  gap: 6px;
  padding: 0 14px;
}
</style>
