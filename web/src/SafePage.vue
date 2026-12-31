<script setup lang="ts">
import { computed } from 'vue'
import DOMPurify from 'dompurify'
const props = defineProps<{ html: string }>()
// Keep page markup out of the app DOM. Native controls (details, inputs,
// range sliders) still work, with no forms, navigation or active content.
const content = computed(() => {
  const safe = DOMPurify.sanitize(props.html, {
    ALLOWED_TAGS: (
      'main section article header footer nav div p span b i em strong small h1 h2 h3 h4 h5 h6 ul ol li ' +
      'blockquote code pre hr br table thead tbody tfoot tr th td caption details summary mark ' +
      'label input select option button progress meter dl dt dd time sub sup figure figcaption'
    ).split(' '),
    ALLOWED_ATTR: [
      'title',
      'colspan',
      'rowspan',
      'open',
      'checked',
      'disabled',
      'type',
      'min',
      'max',
      'step',
      'value',
      'placeholder',
      'selected',
    ],
    ALLOW_DATA_ATTR: false,
  })
  return (
    '<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src &apos;none&apos;; form-action &apos;none&apos;; base-uri &apos;none&apos;"><meta name="color-scheme" content="light dark">' +
    safe
  )
})
</script>
<template>
  <span class="notice">隔离预览 · 已禁用脚本、外部资源和提交</span>
  <iframe title="HTML 隔离预览" referrerpolicy="no-referrer" sandbox="" :srcdoc="content" />
</template>
<style scoped>
iframe {
  width: 100%;
  min-height: 280px;
  flex: 1;
  border: 0;
  background: var(--paper);
}
</style>
