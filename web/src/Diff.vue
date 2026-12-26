<script setup lang="ts">
import { computed } from 'vue'
const props = defineProps<{ text: string }>()
const lines = computed(() => {
  // Large patches stay readable as one text node without creating thousands of spans.
  if (props.text.length > 120000) return [{ text: props.text, kind: '' }]
  return props.text.split('\n').map((line, i) => {
    let kind = ''
    if (/^(@@|diff --git |--- |\+\+\+ )/.test(line)) kind = 'marker'
    else if (line.startsWith('+')) kind = 'added'
    else if (line.startsWith('-')) kind = 'removed'
    return { text: (i ? '\n' : '') + line, kind }
  })
})
</script>
<template>
  <pre
    class="patch"
  ><span v-for="(line, i) in lines" :key="i" :class="line.kind">{{ line.text }}</span></pre>
</template>
<style scoped>
.patch {
  unicode-bidi: plaintext;
}
.added {
  background: #12a66b19;
  color: #00623e;
}
.removed {
  background: #dc355619;
  color: #9e2140;
}
.marker {
  color: var(--sub);
}
@media (prefers-color-scheme: dark) {
  .added {
    color: #87e4b7;
  }
  .removed {
    color: #ff9cae;
  }
}
</style>
