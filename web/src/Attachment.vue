<script setup lang="ts">
import { onUnmounted, ref, useId } from 'vue'
import { screenshotSize } from './screenshot'
import { ImagePlus, Undo2, X } from '@lucide/vue'
const image = defineModel<string>({ required: true })
const emit = defineEmits<{ error: [value: string] }>()
const file = ref<HTMLInputElement>(),
  canvas = ref<HTMLCanvasElement>(),
  dialog = ref<HTMLDialogElement>()
const titleId = useId()
const hintId = useId()
const statusText = ref('')
interface Ellipse {
  cx: number
  cy: number
  rx: number
  ry: number
}
let original: ImageBitmap | undefined,
  start: [number, number] | undefined,
  moved = false,
  anchor: [number, number] | undefined,
  ellipse: Ellipse | undefined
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
function render(includeAnchor = true) {
  const c = canvas.value
  if (!c || !original) return
  const ctx = c.getContext('2d')!
  ctx.fillStyle = '#fff'
  ctx.fillRect(0, 0, c.width, c.height)
  ctx.drawImage(original, 0, 0, c.width, c.height)
  const lineWidth = Math.max(3, c.width / 150)
  if (ellipse && ellipse.rx > 0 && ellipse.ry > 0) {
    ctx.lineWidth = lineWidth
    ctx.strokeStyle = '#ff3434'
    ctx.beginPath()
    ctx.ellipse(ellipse.cx, ellipse.cy, ellipse.rx, ellipse.ry, 0, 0, Math.PI * 2)
    ctx.stroke()
  }
  if (includeAnchor && anchor) {
    const [ax, ay] = anchor
    const arm = Math.max(10, c.width / 60)
    ctx.lineWidth = Math.max(2, lineWidth * 0.75)
    ctx.strokeStyle = '#ff3434'
    ctx.beginPath()
    ctx.moveTo(ax - arm, ay)
    ctx.lineTo(ax + arm, ay)
    ctx.moveTo(ax, ay - arm)
    ctx.lineTo(ax, ay + arm)
    ctx.stroke()
  }
}
function reset() {
  ellipse = undefined
  anchor = undefined
  start = undefined
  moved = false
  statusText.value = ''
  render(false)
}
function setEllipseFromCorners([a, b]: [number, number], [x, y]: [number, number], minRadius = 0) {
  ellipse = {
    cx: (a + x) / 2,
    cy: (b + y) / 2,
    rx: Math.max(minRadius, Math.abs(a - x) / 2),
    ry: Math.max(minRadius, Math.abs(b - y) / 2),
  }
}
function pos(e: PointerEvent): [number, number] {
  const c = canvas.value!,
    r = c.getBoundingClientRect()
  return [((e.clientX - r.left) * c.width) / r.width, ((e.clientY - r.top) * c.height) / r.height]
}
function draw(e: PointerEvent) {
  if (!start) return
  const current = pos(e)
  if (!moved) {
    const dx = current[0] - start[0]
    const dy = current[1] - start[1]
    const threshold = Math.max(6, (canvas.value?.width || 300) / 120)
    if (Math.hypot(dx, dy) < threshold) return
    moved = true
    anchor = undefined
  }
  setEllipseFromCorners(start, current)
  render(false)
}
function save() {
  render(false)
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
  moved = false
  anchor = undefined
  ellipse = undefined
  statusText.value = ''
}
onUnmounted(release)
function beginMark(e: PointerEvent) {
  canvas.value?.focus()
  canvas.value?.setPointerCapture(e.pointerId)
  start = pos(e)
  moved = false
}
function endMark(e: PointerEvent) {
  if (!start) return
  const end = pos(e)
  if (moved) {
    setEllipseFromCorners(start, end)
    render(false)
    statusText.value = '已圈选截图区域。'
  } else if (!anchor) {
    anchor = end
    render(true)
    statusText.value = '已选定起点，请再点击一次确定对角位置。'
  } else {
    const minRadius = Math.max(12, Math.round((canvas.value?.width || 300) * 0.03))
    setEllipseFromCorners(anchor, end, minRadius)
    anchor = undefined
    render(false)
    statusText.value = '已放置圈选标记，可用方向键微调或添加到草稿。'
  }
  start = undefined
  moved = false
}
function cancelMark() {
  start = undefined
  moved = false
}
function ensureEllipse() {
  const c = canvas.value
  if (!c) return
  if (!ellipse) {
    anchor = undefined
    ellipse = {
      cx: c.width / 2,
      cy: c.height / 2,
      rx: Math.max(24, Math.round(c.width * 0.18)),
      ry: Math.max(24, Math.round(c.height * 0.18)),
    }
  }
}
function onCanvasKeydown(e: KeyboardEvent) {
  const c = canvas.value
  if (!c || !original) return
  if (e.key === 'Backspace' || e.key === 'Delete') {
    e.preventDefault()
    reset()
    statusText.value = '已清除标记。'
    return
  }
  if (e.key === 'Enter') {
    e.preventDefault()
    if (!ellipse) {
      ensureEllipse()
      render(false)
      statusText.value = '已放置圈选标记，方向键可移动，Shift 加方向键可缩放，再按 Enter 添加到草稿。'
      return
    }
    save()
    return
  }
  if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(e.key)) return
  e.preventDefault()
  const created = !ellipse
  ensureEllipse()
  if (!ellipse) return
  const step = Math.max(8, Math.round(Math.min(c.width, c.height) * 0.04))
  const minR = Math.max(12, Math.round(Math.min(c.width, c.height) * 0.03))
  if (e.shiftKey) {
    if (e.key === 'ArrowRight') ellipse.rx = Math.min(c.width / 2, ellipse.rx + step)
    if (e.key === 'ArrowLeft') ellipse.rx = Math.max(minR, ellipse.rx - step)
    if (e.key === 'ArrowDown') ellipse.ry = Math.min(c.height / 2, ellipse.ry + step)
    if (e.key === 'ArrowUp') ellipse.ry = Math.max(minR, ellipse.ry - step)
    ellipse.cx = Math.min(c.width - ellipse.rx, Math.max(ellipse.rx, ellipse.cx))
    ellipse.cy = Math.min(c.height - ellipse.ry, Math.max(ellipse.ry, ellipse.cy))
    statusText.value = `已调整圈选大小为 ${Math.round(ellipse.rx * 2)} × ${Math.round(ellipse.ry * 2)}。`
  } else {
    if (e.key === 'ArrowLeft') ellipse.cx = Math.max(ellipse.rx, ellipse.cx - step)
    if (e.key === 'ArrowRight') ellipse.cx = Math.min(c.width - ellipse.rx, ellipse.cx + step)
    if (e.key === 'ArrowUp') ellipse.cy = Math.max(ellipse.ry, ellipse.cy - step)
    if (e.key === 'ArrowDown') ellipse.cy = Math.min(c.height - ellipse.ry, ellipse.cy + step)
    statusText.value = created
      ? '已放置并移动圈选标记。'
      : `已移动圈选标记到 (${Math.round(ellipse.cx)}, ${Math.round(ellipse.cy)})。`
  }
  render(false)
}
</script>
<template>
  <button type="button" aria-label="添加截图" :disabled="decoding" @click="file?.click()"><ImagePlus /></button>
  <input hidden type="file" accept="image/png,image/jpeg,image/webp" ref="file" @change="load" />
  <dialog
    ref="dialog"
    :aria-labelledby="titleId"
    @close="release"
  >
    <section>
      <div class="dialog-title">
        <b :id="titleId">拖动圈选截图</b
        ><button type="button" aria-label="关闭" @click="dialog?.close()"><X /></button>
      </div>
      <canvas
        ref="canvas"
        tabindex="0"
        role="application"
        aria-label="截图标记画布"
        :aria-describedby="hintId"
        @pointerdown="beginMark"
        @pointermove="draw"
        @pointerup="endMark"
        @pointercancel="cancelMark"
        @keydown="onCanvasKeydown"
      />
      <p :id="hintId" class="note">
        支持拖动、两次点击对角，或聚焦画布后用方向键移动、Shift 加方向键缩放、Enter 确认、Delete 清除。
      </p>
      <p v-if="statusText" role="status" aria-live="polite" class="note">{{ statusText }}</p>
      <div class="actions">
        <button type="button" @click="reset"><Undo2 />清除标记</button
        ><button type="button" class="primary" @click="save">添加到草稿</button>
      </div>
    </section>
  </dialog>
</template>
