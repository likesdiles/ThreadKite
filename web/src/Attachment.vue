<script setup lang="ts">
import { onUnmounted, ref } from 'vue'
import { screenshotSize } from './screenshot'
import { ImagePlus, Undo2, X } from '@lucide/vue'
const image = defineModel<string>({ required: true })
const emit = defineEmits<{ error: [value: string] }>()
const file = ref<HTMLInputElement>(),
  canvas = ref<HTMLCanvasElement>(),
  dialog = ref<HTMLDialogElement>()
let original: ImageBitmap | undefined, start: [number, number] | undefined
let generation = 0
const decoding = ref(false)
async function load() {
  const f = file.value?.files?.[0]
  if (!f) return
  file.value!.value = ''
  if (decoding.value) return
  const request = ++generation
  decoding.value = true
  try {
    const { width, height } = await screenshotSize(f)
    if (request !== generation) return
    const bitmap = await createImageBitmap(f, {
      resizeWidth: width, resizeHeight: height, resizeQuality: 'high',
    })
    if (request !== generation || !canvas.value) {
      bitmap.close()
      return
    }
    original = bitmap
    const factor = Math.min(1440 / Math.max(bitmap.width, bitmap.height), 1)
    canvas.value.width = Math.max(1, Math.round(bitmap.width * factor))
    canvas.value.height = Math.max(1, Math.round(bitmap.height * factor))
    reset()
    dialog.value?.showModal()
  } catch {
    if (request !== generation) return
    release()
    emit('error', '请使用不超过 12 MiB、1200 万像素的 PNG、JPEG 或静态 WebP 截图。')
  } finally {
    decoding.value = false
  }
}
function reset() {
  const c = canvas.value!
  const ctx = c.getContext('2d')!
  ctx.fillStyle = '#fff'
  ctx.fillRect(0, 0, c.width, c.height)
  ctx.drawImage(original!, 0, 0, c.width, c.height)
}
function pos(e: PointerEvent): [number, number] {
  const c = canvas.value!,
    r = c.getBoundingClientRect()
  return [((e.clientX - r.left) * c.width) / r.width, ((e.clientY - r.top) * c.height) / r.height]
}
function draw(e: PointerEvent) {
  if (!start) return
  const [a, b] = start,
    [x, y] = pos(e),
    c = canvas.value!,
    ctx = c.getContext('2d')!
  reset()
  ctx.lineWidth = Math.max(3, c.width / 150)
  ctx.strokeStyle = '#ff3434'
  ctx.beginPath()
  ctx.ellipse((a + x) / 2, (b + y) / 2, Math.abs(a - x) / 2, Math.abs(b - y) / 2, 0, 0, Math.PI * 2)
  ctx.stroke()
}
function save() {
  const s = canvas.value!.toDataURL('image/jpeg', 0.82)
  if (s.length < 2400000) image.value = s
  else emit('error', '截图过大，请裁剪后再试。')
  dialog.value?.close()
}
function release() {
  generation++
  original?.close()
  original = undefined
  if (canvas.value) canvas.value.width = canvas.value.height = 0
  start = undefined
}
onUnmounted(release)
function beginMark(e: PointerEvent) {
  canvas.value?.setPointerCapture(e.pointerId)
  start = pos(e)
}
function endMark(e: PointerEvent) {
  draw(e)
  start = undefined
}
</script>
<template>
  <button type="button" aria-label="添加截图" :disabled="decoding" @click="file?.click()"><ImagePlus /></button>
  <input hidden type="file" accept="image/png,image/jpeg,image/webp" ref="file" @change="load" />
  <dialog
    ref="dialog"
    @close="release"
  >
    <section>
      <div class="dialog-title">
        <b>拖动圈选截图</b
        ><button type="button" aria-label="关闭" @click="dialog?.close()"><X /></button>
      </div>
      <canvas
        ref="canvas"
        @pointerdown="beginMark"
        @pointermove="draw"
        @pointerup="endMark"
        @pointercancel="start = undefined"
      />
      <div class="actions">
        <button type="button" @click="reset"><Undo2 />清除标记</button
        ><button type="button" class="primary" @click="save">添加到草稿</button>
      </div>
    </section>
  </dialog>
</template>
