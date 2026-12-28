<script setup lang="ts" generic="T">
import { computed, nextTick, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'

// A group can be preceded by a variable-height toolbar or another group.
// Observe mounted rows only, keeping precise heights until their page expires.
const props = defineProps<{
  items: T[]
  rowKey: (item: T, index: number) => string
  estimate: number
  timeline?: boolean
}>()
const root = ref<HTMLElement>()
const heights = new Map<string, number>()
const keys = computed(() => props.items.map(props.rowKey))
const start = ref(0)
const end = ref(40)
const offsets = shallowRef<number[]>([0])
const large = computed(() => keys.value.length > (props.timeline ? 100 : 60))
const focusedKey = ref('')
const focusedIndex = computed(() => (focusedKey.value ? keys.value.indexOf(focusedKey.value) : -1))
const rows = computed(() => {
  const total = props.items.length
  if (!total) return [] as { item: T; index: number; key: string; gap: number }[]
  const from = large.value ? Math.min(start.value, total) : 0
  const to = large.value ? Math.min(end.value, total) : total
  const indices: number[] = []
  const fi = large.value ? focusedIndex.value : -1
  if (fi >= 0 && fi < from) indices.push(fi)
  for (let i = from; i < to; i++) indices.push(i)
  if (fi >= to && fi < total) indices.push(fi)
  const sums = offsets.value
  return indices.map((index, pos) => {
    const prev = pos > 0 ? indices[pos - 1] : -1
    const gap =
      large.value && prev >= 0 && index > prev + 1
        ? Math.max(0, (sums[index] ?? 0) - (sums[prev + 1] ?? 0))
        : 0
    return { item: props.items[index], index, key: keys.value[index], gap }
  })
})
const topSpacer = computed(() => {
  if (!large.value || !rows.value.length) return 0
  return offsets.value[rows.value[0].index] ?? 0
})
const bottomSpacer = computed(() => {
  if (!large.value || !rows.value.length) return 0
  const last = rows.value[rows.value.length - 1].index + 1
  return Math.max(0, (offsets.value[props.items.length] ?? 0) - (offsets.value[last] ?? 0))
})
const FOCUSABLE_IN_ROW =
  'button:not([disabled]), a[href], input:not([disabled]):not([hidden]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex="-1"])'
function onFocusIn(event: FocusEvent) {
  const rowEl = (event.target as HTMLElement | null)?.closest<HTMLElement>('[data-row-key]')
  if (rowEl && root.value?.contains(rowEl)) {
    focusedKey.value = rowEl.dataset.rowKey || ''
  }
}
function onFocusOut(event: FocusEvent) {
  const next = event.relatedTarget as Node | null
  if (next && root.value?.contains(next)) return
  if (next) {
    focusedKey.value = ''
    return
  }
  const keyAtBlur = focusedKey.value
  queueMicrotask(() => {
    if (focusedKey.value !== keyAtBlur) return
    const active = document.activeElement
    if (active && root.value?.contains(active)) return
    if (active !== document.body || keys.value.includes(keyAtBlur)) {
      focusedKey.value = ''
    }
  })
}
let scroller: HTMLElement | null
let observer: ResizeObserver | undefined
let frame = 0
function layout(ids: string[]) {
  const sums = [0]
  for (const key of ids) sums.push(sums[sums.length - 1] + (heights.get(key) ?? props.estimate))
  offsets.value = sums
}
function locate(y: number) {
  const sums = offsets.value
  let lo = 0, hi = Math.max(0, sums.length - 2)
  while (lo < hi) {
    const mid = (lo + hi) >> 1
    if (sums[mid + 1] <= y) lo = mid + 1
    else hi = mid
  }
  return lo
}
function viewport() {
  return scroller && root.value
    ? scroller.getBoundingClientRect().top - root.value.getBoundingClientRect().top : 0
}
function range(y = viewport()) {
  if (!large.value) return
  const first = locate(y)
  start.value = Math.max(0, first - 10)
  end.value = Math.min(keys.value.length, locate(y + (scroller?.clientHeight || 900)) + 12)
}
function remember(key: string | undefined, size: number) {
  if (!key || size <= 0 || heights.get(key) === size) return false
  heights.set(key, size)
  return true
}
let pendingLayout = false
function scroll() {
  if (!frame && large.value) frame = requestAnimationFrame(() => {
    frame = 0
    // A scroll frame can precede ResizeObserver after a prepend. Save the
    // rendered heights before replacing those rows with a top spacer.
    if (pendingLayout && root.value && scroller?.clientHeight) {
      pendingLayout = false
      let changed = false
      for (const el of root.value.children) {
        const key = (el as HTMLElement).dataset.rowKey
        if (key && remember(key, el.getBoundingClientRect().height)) changed = true
      }
      if (changed) layout(keys.value)
    }
    range()
  })
}
watch(keys, (ids, old) => {
  const current = new Set(ids)
  const hadFocus = !!focusedKey.value && !!old?.includes(focusedKey.value)
  const oldFocusedIndex = hadFocus ? old!.indexOf(focusedKey.value) : -1
  const focusedRemoved = hadFocus && !current.has(focusedKey.value)
  const activeWasInside =
    !!root.value &&
    (root.value.contains(document.activeElement) || document.activeElement === document.body)
  for (const key of heights.keys()) if (!current.has(key)) heights.delete(key)
  const y = viewport()
  const oldIndex = locate(y)
  const anchor = old?.[oldIndex]
  const oldTop = offsets.value[oldIndex]
  layout(ids)
  const index = anchor ? ids.indexOf(anchor) : -1
  const delta = index >= 0 ? offsets.value[index] - oldTop : 0
  // Keep the old anchor mounted through a prepend. The parent corrects the
  // final visual offset after the new page and its controls have rendered.
  pendingLayout = !!props.timeline && large.value
  range(y + (props.timeline ? delta : 0))
  if (focusedRemoved) {
    focusedKey.value = ''
    if (activeWasInside && ids.length) {
      void nextTick(() => {
        const mounted = rows.value
        if (!mounted.length || !root.value) return
        let nearest = mounted[0]
        let bestDist = Math.abs(nearest.index - oldFocusedIndex)
        for (const row of mounted) {
          const dist = Math.abs(row.index - oldFocusedIndex)
          if (dist < bestDist) {
            bestDist = dist
            nearest = row
          }
        }
        const rowEl = Array.from(root.value.children).find(
          (el) => (el as HTMLElement).dataset.rowKey === nearest.key,
        ) as HTMLElement | undefined
        if (!rowEl) return
        const target = rowEl.querySelector<HTMLElement>(FOCUSABLE_IN_ROW)
        if (target) {
          focusedKey.value = nearest.key
          target.focus()
        } else {
          rowEl.setAttribute('tabindex', '-1')
          focusedKey.value = nearest.key
          rowEl.focus()
        }
      })
    }
  }
  void nextTick(scroll)
}, { immediate: true })

function measure(changes: ResizeObserverEntry[]) {
  if (!large.value || !scroller || !scroller.clientHeight) return
  const y = viewport()
  const bottom = props.timeline && scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 3
  let changed = false
  for (const entry of changes) {
    const el = entry.target as HTMLElement
    if (el.isConnected && remember(el.dataset.rowKey, entry.contentRect.height)) changed = true
  }
  if (!changed) { scroll(); return }
  layout(keys.value)
  // ResizeObserver runs after layout. Mounted rows have already contributed
  // their real height. Applying the estimate delta again shifts a prepended
  // anchor by hundreds of pixels when the first virtual window is created.
  range(y)
  void nextTick(() => {
    if (!scroller) return
    if (bottom) scroller.scrollTop = scroller.scrollHeight
    scroll()
  })
}
const vMeasure = {
  mounted(el: HTMLElement) { observer?.observe(el) },
  unmounted(el: HTMLElement) { observer?.unobserve(el) },
}
// Small lists render every row. Observing the editor viewport in that mode
// can feed a question panel's height change back into the same layout pass.
function syncObserver() {
  observer?.disconnect()
  observer = undefined
  if (!large.value || !root.value || !scroller || typeof ResizeObserver === 'undefined') return
  observer = new ResizeObserver(measure)
  observer.observe(scroller)
  for (const el of root.value.children) if (el.hasAttribute('data-row-key')) observer.observe(el)
  scroll()
}
watch(large, syncObserver, { flush: 'post' })
onMounted(() => {
  scroller = root.value!.closest('.history, .inbox')
  scroller?.addEventListener('scroll', scroll, { passive: true })
  syncObserver()
  range()
})
onUnmounted(() => {
  scroller?.removeEventListener('scroll', scroll)
  scroller = null
  observer?.disconnect()
  cancelAnimationFrame(frame)
})
</script>
<template>
  <div ref="root" class="window-list" @focusin="onFocusIn" @focusout="onFocusOut">
    <div v-if="large" aria-hidden="true" class="window-spacer" :style="{ height: topSpacer + 'px' }"></div>
    <div
      v-for="row in rows"
      :key="row.key"
      v-measure
      :data-row-key="row.key"
      class="window-row"
      :style="row.gap ? { marginTop: row.gap + 'px' } : undefined"
    >
      <slot :item="row.item" :index="row.index" />
    </div>
    <div v-if="large" aria-hidden="true" class="window-spacer" :style="{ height: bottomSpacer + 'px' }"></div>
  </div>
</template>
<style scoped>
.window-row { display: flow-root; min-width: 0; }
.window-spacer { flex: none; }
.window-list { display: flex; flex-direction: column; overflow-anchor: none; }
</style>
