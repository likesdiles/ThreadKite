<script setup lang="ts">
import { Check, ChevronRight, MessageCircleQuestion } from '@lucide/vue'
import type { Item } from './thread'

defineProps<{ item: Item }>()
</script>

<template>
  <details v-if="item.questions?.length" class="asked">
    <summary>
      <MessageCircleQuestion />Codex 提问 · {{ item.questions.length }} 题<ChevronRight />
    </summary>
    <div v-for="q in item.questions" :key="q.id">
      <b>{{ q.question }}</b>
      <ul v-if="q.options?.length">
        <li v-for="(o, i) in q.options" :key="i">{{ o.label }}</li>
      </ul>
    </div>
  </details>
  <section v-else-if="item.replies?.length" class="answered" aria-label="我的回答">
    <div><Check />我的回答</div>
    <dl v-for="(r, i) in item.replies" :key="i">
      <dt>{{ r.question }}</dt>
      <dd>{{ r.answer }}</dd>
    </dl>
  </section>
</template>

<style scoped>
.asked,
.answered {
  overflow-wrap: anywhere;
  border-radius: 18px;
  margin: 14px 0;
  padding: 3px 15px;
  font-size: 15px;
  line-height: 1.55;
}
.asked {
  border: 1px solid var(--line);
}
.asked > div {
  padding: 10px 0;
  border-top: 1px solid var(--line);
}
.asked ul {
  margin: 6px 0 0;
  padding-left: 20px;
  color: var(--sub);
  font-size: 14px;
}
.asked summary svg:first-child {
  color: var(--link);
}
.asked summary svg:last-child {
  margin-left: auto;
}
.answered {
  margin-left: auto;
  width: fit-content;
  max-width: min(94%, 580px);
  background: var(--soft);
  padding-block: 13px;
}
.answered > div {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 13px;
  font-weight: 550;
  color: var(--ok);
}
.answered > div svg {
  width: 16px;
  height: 16px;
}
dl {
  margin: 9px 0 0;
}
dl + dl {
  border-top: 1px solid var(--line);
  padding-top: 10px;
  margin-top: 12px;
}
dt,
dd,
b,
li {
  white-space: pre-wrap;
}
dt {
  color: var(--sub);
  font-size: 13px;
}
dd {
  margin: 4px 0 0;
  font-weight: 510;
}
</style>
