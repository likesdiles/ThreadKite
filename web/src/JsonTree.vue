<script setup lang="ts">
import { computed, ref } from 'vue'
const props = withDefaults(defineProps<{ value: unknown; field?: string; depth?: number }>(), {
  depth: 0,
})
const open = ref(props.depth === 0)
const count = ref(50)
const entries = computed(() =>
  props.value && typeof props.value === 'object' ? Object.entries(props.value) : null,
)
</script>
<template>
  <div class="json-node">
    <template v-if="entries && depth < 32">
      <button :aria-expanded="open" @click="open = !open">
        {{ open ? '▾' : '▸' }} {{ field ?? (Array.isArray(value) ? '数组' : '对象') }}
        <small>{{ entries.length }} 项</small>
      </button>
      <div v-if="open" class="json-nested">
        <JsonTree
          v-for="[key, v] in entries.slice(0, count)"
          :key="key"
          :value="v"
          :field="key"
          :depth="depth + 1"
        />
        <button v-if="entries.length > count" @click="count += 50">显示更多</button>
      </div>
    </template>
    <template v-else
      ><span v-if="field !== undefined">{{ field }}: </span
      >{{ entries ? '…' : JSON.stringify(value) }}</template
    >
  </div>
</template>
<style scoped>
.json-node {
  font:
    13px/1.7 ui-monospace,
    monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  padding: 2px 8px;
}
.json-node span,
.json-node button {
  color: var(--link);
}
.json-node button {
  min-height: 34px;
  text-align: left;
  word-break: break-word;
}
.json-node small {
  color: var(--sub);
  white-space: nowrap;
}
.json-nested {
  border-left: 1px solid var(--line);
  margin-left: 5px;
}
</style>
