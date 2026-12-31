<script setup lang="ts">
import { ref, watch } from 'vue'

const props = defineProps<{ text: string; display: boolean; source: string }>()
const target = ref<HTMLElement>()

// Render into a dedicated DOM node. Never treat model output as HTML.
watch([target, () => props.source, () => props.display], async ([el], _, cleanup) => {
  if (!el) return
  let stale = false
  cleanup(() => { stale = true })
  el.textContent = props.source
  if (props.text.length > 8192) return
  try {
    const [{ default: katex }] = await Promise.all([
      import('katex'),
      import('katex/dist/katex.min.css'),
    ])
    if (stale) return
    katex.render(props.text, el, {
      displayMode: props.display,
      trust: false,
      throwOnError: true,
      strict: 'ignore',
      maxExpand: 500,
      maxSize: 20,
    })
  } catch {
    if (!stale) el.textContent = props.source
  }
}, { flush: 'post' })
</script>

<template>
  <span ref="target" class="formula" :class="{ display: display }" />
</template>

<style>
.reply .formula {
  display: inline-block;
  max-width: 100%;
  overflow-x: auto;
  vertical-align: middle;
  padding-block: 0.15em;
}
.reply .formula.display {
  display: block;
  margin-block: 0.5em;
}
.reply .formula .katex-display {
  width: max-content;
  margin: 0 auto;
}
.reply .formula .katex {
  font-size: 1.12em;
  white-space: nowrap;
}
</style>
