<script setup lang="ts">
import { onUnmounted, ref } from 'vue'
import { Plus } from '@lucide/vue'
import AccessibleDialog from './AccessibleDialog.vue'

const narrow = window.matchMedia('(max-width: 600px)')
const compact = ref(narrow.matches)
const dialog = ref<InstanceType<typeof AccessibleDialog>>()
function resize() {
  dialog.value?.close()
  compact.value = narrow.matches
}
narrow.addEventListener('change', resize)
onUnmounted(() => narrow.removeEventListener('change', resize))

// Return focus before the action opens a file picker or focuses the editor.
function choose(event: MouseEvent) {
  if (event.target instanceof Element && event.target.closest('button')) dialog.value?.close()
}
</script>

<template>
  <template v-if="compact">
    <button type="button" aria-label="更多输入工具" aria-haspopup="dialog" @click="dialog?.showModal()">
      <Plus />
    </button>
    <AccessibleDialog ref="dialog" title="输入工具">
      <div class="input-tools" @click.capture="choose"><slot /></div>
    </AccessibleDialog>
  </template>
  <slot v-else />
</template>
