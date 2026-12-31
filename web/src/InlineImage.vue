<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { ImageIcon, ImageOff, Maximize2 } from '@lucide/vue'
import { previewPicture, type Picture } from './pictures'

const props = defineProps<{ picture: Picture; thread: string; label?: string }>()
const emit = defineEmits<{ open: [picture: Picture] }>()
const frame = ref<HTMLButtonElement>()
const src = ref('')
const failed = ref(false)
const size = ref('')
let observer: IntersectionObserver | undefined
let request: AbortController | undefined
let near = false

// Keep the visible messages still when a placeholder above them changes height.
function resize(update: () => void) {
  const el = frame.value
  const history = el?.closest('.history')
  const rect = el?.getBoundingClientRect()
  const atBottom = history && history.scrollHeight - history.scrollTop - history.clientHeight < 3
  const above = history && rect && rect.bottom <= history.getBoundingClientRect().top
  update()
  if (history && el && rect && (atBottom || above)) {
    void nextTick(() => {
      if (!el.isConnected || el !== frame.value) return
      if (atBottom) history.scrollTop = history.scrollHeight
      else history.scrollTop += el.getBoundingClientRect().height - rect.height
    })
  }
}

async function load() {
  if (!near || request || src.value || failed.value) return
  const controller = (request = new AbortController())
  try {
    const url = await previewPicture(props.thread, props.picture, controller.signal)
    if (!url || controller.signal.aborted) return
    const image = new Image()
    image.src = url
    await image.decode()
    if (controller.signal.aborted) return
    resize(() => {
      size.value = image.naturalWidth + ' / ' + image.naturalHeight
      src.value = url
    })
  } catch {
    if (!controller.signal.aborted) {
      controller.abort()
      if (controller === request) request = undefined
      resize(() => {
        failed.value = true
      })
    }
  }
}

function release() {
  request?.abort()
  request = undefined
  src.value = ''
}

watch(
  () =>
    [
      props.thread,
      props.picture.path,
      props.picture.file?.projectId,
      props.picture.file?.thread,
      props.picture.turn,
      props.picture.id,
      props.picture.inputIndex,
      props.picture.toolIndex,
    ].join('\0'),
  () => {
    release()
    size.value = ''
    failed.value = false
    void load()
  },
)
onMounted(() => {
  if (!('IntersectionObserver' in window)) {
    near = true
    void load()
    return
  }
  observer = new IntersectionObserver(
    (entries) => {
      near = entries[entries.length - 1].isIntersecting
      if (near) void load()
      else {
        release()
      }
    },
    { root: frame.value?.closest('.history'), rootMargin: '560px 0px' },
  )
  observer.observe(frame.value!)
})
onUnmounted(() => {
  observer?.disconnect()
  release()
})
</script>

<template>
  <button
    type="button"
    class="inline-picture"
    :class="{ failed }"
    ref="frame"
    :aria-label="label || picture.name"
    @click.prevent.stop="emit('open', picture)"
  >
    <span v-if="!failed" class="canvas" :style="{ aspectRatio: size || '16 / 9' }">
      <img v-if="src" :src="src" :alt="picture.name" decoding="async" />
      <span v-else class="loading"><ImageIcon />加载图片中…</span>
    </span>
    <span class="legend">
      <ImageOff v-if="failed" />
      <span>{{ picture.name }}</span>
      <small v-if="failed">预览不可用，点按查看</small>
      <Maximize2 v-else />
    </span>
  </button>
  <slot v-if="failed" name="fallback" />
</template>

<style scoped>
.inline-picture {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  width: min(100%, 480px);
  margin: 10px 0;
  padding: 0;
  gap: 0;
  background: var(--paper);
  border-radius: 14px;
  box-shadow: 0 0 0 1px var(--line) inset;
  overflow: hidden;
  text-align: left;
  white-space: normal;
}
.outgoing .inline-picture {
  width: min(56vw, 300px);
  max-width: 100%;
  margin: 8px 0 4px;
}
.canvas {
  display: grid;
  place-items: center;
  background: var(--soft);
  max-height: min(58vh, 480px);
  min-height: 48px;
  width: 100%;
  overflow: hidden;
  position: relative;
}
.canvas img {
  position: absolute;
  width: 100%;
  height: 100%;
  inset: 0;
  object-fit: contain;
}
.loading,
.legend {
  display: flex;
  gap: 8px;
  align-items: center;
  color: var(--sub);
  font-size: 13px;
  line-height: 1.45;
}
.legend {
  padding: 9px 12px;
}
.legend span {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.legend svg {
  width: 16px;
  height: 16px;
}
.legend small {
  font-size: 12px;
  color: var(--link);
}
@media (hover: hover) {
  .inline-picture:hover .legend {
    color: var(--link);
  }
}
</style>
