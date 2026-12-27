<script setup lang="ts">
withDefaults(
  defineProps<{
    politeness?: 'polite' | 'assertive'
    tag?: string
    atomic?: boolean
  }>(),
  {
    politeness: 'polite',
    tag: 'div',
    atomic: true,
  },
)
</script>

<template>
  <component
    :is="tag"
    :role="politeness === 'assertive' ? 'alert' : 'status'"
    :aria-live="politeness === 'assertive' ? 'assertive' : 'polite'"
    :aria-atomic="atomic ? 'true' : undefined"
  >
    <slot />
  </component>
</template>
