<script setup lang="ts">
import { ref, computed } from 'vue'
import type { Section } from './documents'
const props = defineProps<{ sections: Section[] }>()
const index = ref(0)
const sheet = computed(() => props.sections[index.value])
</script>
<template>
  <nav v-if="sections.length > 1" class="sheet-tabs">
    <button v-for="(part, i) in sections" :key="i" :aria-pressed="index === i" @click="index = i">
      {{ part.title }}
    </button>
  </nav>
  <div v-if="sheet" :key="index" class="sheet-body">
    <p v-if="sheet.limited" class="notice">仅显示部分内容，下载可查看完整文件。</p>
    <p v-if="!sheet.rows.length" class="notice">没有可预览的文字或数据。</p>
    <article v-else-if="sheet.prose" class="document-prose">
      <p v-for="(row, i) in sheet.rows" :key="i">{{ row[0] }}</p>
    </article>
    <table v-else class="grid-data">
      <tbody>
        <tr v-for="(row, i) in sheet.rows" :key="i">
          <th scope="row">{{ i + 1 }}</th>
          <td v-for="(value, j) in row" :key="j">{{ value }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
<style scoped>
.sheet-tabs {
  display: flex;
  overflow: auto;
  flex: none;
  border-bottom: 1px solid var(--line);
}
.sheet-tabs button {
  padding: 0 14px;
  white-space: nowrap;
  color: var(--sub);
  border-radius: 0;
  font-size: 14px;
}
.sheet-tabs button[aria-pressed='true'] {
  box-shadow: inset 0 -2px var(--link);
  color: var(--link);
}
.document-prose {
  padding: 16px 20px;
  line-height: 1.8;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.document-prose p {
  margin: 0 0 0.8em;
  color: var(--ink);
}
.document-prose p:first-child {
  font-size: 1.15em;
  font-weight: 650;
}
.grid-data {
  width: 100%;
  border-spacing: 0;
  font-size: 14px;
  font-variant-numeric: tabular-nums;
  text-align: left;
}
.grid-data :is(th, td) {
  padding: 9px 12px;
  border: solid var(--line);
  border-width: 0 1px 1px 0;
  white-space: pre;
  max-width: 70vw;
  overflow: auto;
}
.grid-data th {
  position: sticky;
  left: 0;
  text-align: right;
  font-weight: 400;
  color: var(--sub);
  background: var(--soft);
}
.grid-data tr:first-child td {
  position: sticky;
  top: 0;
  background: var(--wash);
  font-weight: 600;
}
</style>
