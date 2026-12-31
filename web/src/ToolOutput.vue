<script setup lang="ts">
import { onUnmounted, ref } from 'vue'
import { call, nativeAndroid, transferScope } from './api'
import Reply from './Reply.vue'
import RichCode from './RichCode.vue'

type Part = { kind: string; text: string; url?: string; mime?: string; host?: string }
const props = defineProps<{
  thread: string
  turn: string
  id: string
  search: boolean
  copied: string
}>()
defineEmits<{ copy: [text: string] }>()
const parts = ref<Part[]>(),
  loading = ref(false),
  error = ref(false)
const controller = new AbortController()
const blobs: string[] = []
async function read() {
  error.value = false
  loading.value = true
  const scope = JSON.stringify(transferScope())
  try {
    const { thread, turn, id } = props
    const output = await call<Part[]>('tool.output', { thread, turn, id }, controller.signal)
    if (controller.signal.aborted || scope !== JSON.stringify(transferScope())) return
    parts.value = output.map((p) => {
      if (p.kind === 'source' && p.url) {
        const u = new URL(p.url)
        if (!['https:', 'http:'].includes(u.protocol) || u.username || u.password) throw Error()
        p.host = u.hostname
      }
      if (p.kind === 'audio') {
        p.url = URL.createObjectURL(
          new Blob([Uint8Array.from(atob(p.text), (c) => c.charCodeAt(0))], { type: p.mime }),
        )
        blobs.push(p.url)
      }
      if (p.kind === 'json') {
        try {
          const value = JSON.parse(p.text)
          if (Array.isArray(value?.series) && value.series[0]?.type) p.kind = 'echarts'
          else if (Array.isArray(value?.data) && value.data[0]?.type && value.layout)
            p.kind = 'plotly'
        } catch {
          /* display as source */
        }
      }
      return p
    })
  } catch {
    error.value = true
  } finally {
    loading.value = false
  }
}
onUnmounted(() => {
  controller.abort()
  blobs.forEach((s) => URL.revokeObjectURL(s))
})
</script>
<template>
  <section class="tool-output">
    <button v-if="!parts" @click="read" :disabled="loading">
      {{ loading ? '正在读取…' : error ? '读取失败，重试' : search ? '查看来源' : '查看结果' }}
    </button>
    <small v-else-if="!parts.length">没有可展示的内容，请在电脑上查看。</small>
    <template v-for="(part, i) in parts" :key="i">
      <a
        v-if="part.kind === 'source'"
        :href="part.url"
        :target="nativeAndroid ? '_self' : '_blank'"
        rel="noreferrer noopener"
      >
        {{ part.text }}<small>{{ part.host }} ↗</small>
      </a>
      <Reply
        v-else-if="part.kind === 'text'"
        :allow-images="false"
        :thread="thread"
        :text="part.text"
        :copied="copied"
        @copy="$emit('copy', $event)"
      />
      <audio v-else-if="part.kind === 'audio'" :src="part.url" controls />
      <small v-else-if="part.kind === 'app'"
        >{{ part.text }} · 只读结果，交互操作请在电脑上完成</small
      >
      <small v-else-if="part.kind === 'notice'">{{ part.text }}</small>
      <RichCode
        v-else
        :text="part.text"
        :language="part.kind"
        :copied="copied === part.text"
        @copy="$emit('copy', part.text)"
      />
    </template>
  </section>
</template>
<style scoped>
.tool-output {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
  padding-block: 8px;
  overflow-wrap: anywhere;
}
.tool-output > button {
  color: var(--link);
  justify-self: start;
  padding: 0 12px;
  border-radius: 10px;
  background: var(--wash);
}
.tool-output a {
  padding: 10px 14px;
  border: 1px solid var(--line);
  border-radius: 12px;
  color: var(--ink);
  font-weight: 550;
}
.tool-output small {
  display: block;
  color: var(--sub);
  font-size: 13px;
  font-weight: 400;
}
audio {
  max-width: 100%;
}
</style>
