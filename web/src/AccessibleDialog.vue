<script setup lang="ts">
import { ref, useId } from 'vue'
import { X } from '@lucide/vue'

const props = withDefaults(
  defineProps<{
    title: string
    sectionClass?: string
    closeLabel?: string
    closeOnBackdrop?: boolean
  }>(),
  {
    closeLabel: '关闭',
    closeOnBackdrop: true,
  },
)

const emit = defineEmits<{ close: [] }>()
const titleId = useId()
const dialog = ref<HTMLDialogElement>()

function showModal() {
  if (dialog.value && !dialog.value.open) dialog.value.showModal()
}

function close() {
  dialog.value?.close()
}

function onBackdropClick() {
  if (props.closeOnBackdrop) close()
}

defineExpose({
  showModal,
  close,
  contains(node: Node | null) {
    return !!dialog.value?.contains(node)
  },
  get open() {
    return !!dialog.value?.open
  },
})
</script>

<template>
  <dialog
    ref="dialog"
    :aria-labelledby="titleId"
    @click.self="onBackdropClick"
    @close="emit('close')"
  >
    <section :class="sectionClass">
      <div class="dialog-title">
        <h2 :id="titleId">{{ title }}</h2>
        <button type="button" :aria-label="closeLabel" @click="close()">
          <X />
        </button>
      </div>
      <slot />
    </section>
  </dialog>
</template>
