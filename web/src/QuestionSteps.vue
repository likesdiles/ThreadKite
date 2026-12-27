<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { Check, ChevronDown, ChevronLeft, ChevronRight, MessageCircleQuestion } from '@lucide/vue'
import type { Question } from './thread'
import LiveRegion from './LiveRegion.vue'

const props = defineProps<{
  questions: Question[]
  target?: string
  reason?: string
  disabled: boolean
  mcp: boolean
  optional?: boolean
  continuation?: boolean
}>()
const answers = defineModel<string[]>({ required: true })
defineEmits<{ submit: []; decline: []; later: [] }>()
const index = ref(0)
const current = computed(() => props.questions[index.value])
const last = computed(() => index.value === props.questions.length - 1)
const valid = (n: number) =>
  !!answers.value[n]?.trim() && new TextEncoder().encode(answers.value[n]).length <= 4000
const errorId = useId()
const tooLong = computed(() => !!answers.value[index.value]?.trim() && !valid(index.value))
const box = ref<HTMLElement>()
function move(delta: number) {
  index.value += delta
  if (box.value) box.value.scrollTop = 0
}
function recommended(label: string) {
  return !props.mcp && /[（(](推荐|recommended)[)）]$/i.test(label)
}
</script>
<template>
  <div v-if="current" class="questions">
    <div class="step-head">
      <MessageCircleQuestion />
      <b>{{ mcp ? 'MCP · ' + target : 'Codex 需要你的回答' }}</b>
      <span>{{ index + 1 }} / {{ questions.length }}</span>
      <button v-if="optional" :disabled="disabled" @click="$emit('later')">
        稍后回答<ChevronDown />
      </button>
    </div>
    <div class="question-body" ref="box">
      <p v-if="mcp">{{ reason }}</p>
      <small v-if="current.header && !mcp">{{ current.header }}</small>
      <h2 aria-live="polite">{{ current.question }}</h2>
      <button
        v-for="(o, i) in current.options"
        :key="current.id + i"
        class="option"
        :aria-pressed="answers[index] === o.label"
        :disabled="disabled"
        @click="answers[index] = o.label"
      >
        <span class="number"
          ><Check v-if="answers[index] === o.label" /><template v-else>{{ i + 1 }}</template></span
        >
        <span
          >{{
            recommended(o.label)
              ? o.label.replace(/\s*[（(](推荐|recommended)[)）]$/i, '')
              : o.label
          }}
          <em v-if="recommended(o.label)">推荐</em>
          <small v-if="o.description">{{ o.description }}</small></span
        >
      </button>
      <textarea
        v-if="!mcp"
        :key="current.id"
        :aria-label="current.header || '自定义回答'"
        :aria-invalid="tooLong ? 'true' : undefined"
        :aria-describedby="tooLong ? errorId : undefined"
        :value="
          current.options?.some((o) => o.label === answers[index]) ? '' : answers[index] || ''
        "
        :placeholder="current.options?.length ? '或输入自己的回答…' : '输入回答…'"
        rows="2"
        :disabled="disabled"
        @input="answers[index] = ($event.target as HTMLTextAreaElement).value"
      />
      <LiveRegion
        :id="errorId"
        tag="small"
        politeness="assertive"
        :class="{ 'sr-only': !tooLong }"
      >
        {{ tooLong ? '回答过长，请缩短到 4000 字节以内。' : '' }}
      </LiveRegion>
    </div>
    <div class="step-nav">
      <button v-if="mcp" :disabled="disabled" @click="$emit('decline')">拒绝请求</button>
      <button v-if="index" :disabled="disabled" @click="move(-1)"><ChevronLeft />上一题</button>
      <button v-if="!last" class="primary" :disabled="disabled || !valid(index)" @click="move(1)">
        下一题<ChevronRight />
      </button>
      <button
        v-else
        class="primary"
        :disabled="disabled || questions.some((_, i) => !valid(i))"
        @click="$emit('submit')"
      >
        {{ continuation ? '回答并继续会话' : '提交回答' }}
      </button>
    </div>
  </div>
</template>
<style scoped>
.questions {
  display: flex;
  flex-direction: column;
  max-height: 53dvh;
  overflow-wrap: anywhere;
}
.step-head,
.step-nav,
.option {
  display: flex;
  align-items: center;
  gap: 9px;
  font-size: 14px;
}
.step-head {
  color: var(--sub);
  padding-bottom: 12px;
}
.step-head svg {
  color: var(--link);
}
.step-head span {
  white-space: nowrap;
  margin-left: auto;
  font-variant-numeric: tabular-nums;
}
.step-head button {
  color: var(--link);
  gap: 2px;
  min-height: 40px;
  margin-block: -8px;
  white-space: nowrap;
  font-size: 13px;
}
.step-head button svg {
  width: 15px;
}
.step-head b {
  min-width: 0;
}
.option > span:last-child {
  min-width: 0;
  white-space: pre-wrap;
}
.question-body {
  overflow: auto;
  overscroll-behavior: contain;
  min-height: 64px;
  padding: 2px;
}
h2 {
  margin: 4px 0 14px;
  white-space: pre-wrap;
  font-size: 17px;
  line-height: 1.48;
  font-weight: 610;
}
.option {
  text-align: left;
  width: 100%;
  justify-content: start;
  line-height: 1.5;
  padding: 11px 12px;
  border-radius: 14px;
  border: 1px solid var(--line);
  margin-bottom: 9px;
  font-size: 15px;
}
.option small {
  font-size: 13px;
  margin-top: 3px;
  white-space: pre-wrap;
}
.option[aria-pressed='true'] {
  background: var(--wash);
  border-color: var(--link);
}
.number {
  display: grid;
  place-items: center;
  width: 23px;
  height: 23px;
  border-radius: 50%;
  background: var(--soft);
  font-size: 12px;
  flex: none;
  align-self: flex-start;
}
.option[aria-pressed='true'] .number {
  background: var(--indigo);
  color: white;
}
.number svg {
  width: 15px;
}
em {
  font-size: 12px;
  margin-left: 5px;
  font-style: normal;
  color: var(--link);
}
textarea {
  display: block;
  padding: 10px 12px;
  border-radius: 14px;
  background: var(--soft);
  border: 1px solid transparent;
}
textarea:focus {
  border-color: var(--link);
}
.step-nav {
  padding-top: 10px;
  flex-wrap: wrap;
}
.step-nav .primary {
  flex: 1;
  margin-left: auto;
  max-width: 180px;
  min-width: 90px;
  font-weight: 600;
}
.step-nav svg {
  width: 15px;
}
</style>
