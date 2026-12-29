<script setup lang="ts">
import { ref } from 'vue'
import { ArrowUpToLine, ChevronDown, ListOrdered, Pencil, X } from '@lucide/vue'
import type { Prompt, QueueKind } from './thread'
const props = defineProps<{
  items: Prompt[]
  desktop?: boolean
  native: boolean
  more: boolean
  disabled: boolean
  act: (kind: QueueKind, key: string, text?: string) => Promise<boolean | undefined>
}>()
defineEmits<{ copy: [text: string] }>()
const editing = ref(''),
  value = ref('')
function beginEdit(item: Prompt) {
  editing.value = item.key
  value.value = item.text
}
async function save(item: Prompt) {
  if (await props.act('edit', item.key, value.value.trim())) editing.value = ''
}
</script>
<template>
  <details class="prompt-list">
    <summary>
      <ListOrdered />{{ desktop ? '消息队列' : native ? 'Codex 原生队列' : '代理队列' }} ·
      {{ items.some((p) => p.paused) ? '已暂停' : items.length + (more ? '+' : '') + ' 条' }}
      <span>{{ items[0].text }}</span
      ><ChevronDown />
    </summary>
    <div class="prompt-body">
      <small v-if="native"
        >由 Codex 按顺序执行。修改和移除会同步到原会话。{{
          more ? '这里只显示前 8 条，完整队列请在电脑上管理。' : ''
        }}</small
      >
      <small v-else-if="desktop">本轮正常结束后依次发送，沿用桌面模型。主机重启会清空队列。</small>
      <small v-else>当前 Codex 版本不支持原生队列。重启手机代理会清空待发消息。</small>
      <div v-for="(item, i) in items" :key="item.key" class="queued">
        <template v-if="editing === item.key">
          <textarea aria-label="修改排队消息" v-model="value" rows="3" :disabled="disabled" />
          <div class="bar">
            <button @click="editing = ''">取消</button
            ><button :disabled="disabled || !value.trim()" @click="save(item)">保存修改</button>
          </div>
        </template>
        <template v-else>
          <small v-if="native" class="origin">{{
            item.origin === 'phone' ? '此设备' : '电脑端'
          }}</small>
          <p>{{ item.text }}</p>
          <small v-if="item.locked">{{
            desktop ? '正在发送，请稍候。' : '请在电脑上管理此消息。'
          }}</small>
          <small v-else-if="item.paused && !native"
            >{{
              item.uncertain ? '发送结果不明，请先检查会话。' : '上一轮未正常结束或会话已变化。'
            }}不会自动重发。</small
          >
          <div v-if="!item.locked" class="bar">
            <button v-if="item.paused && !native" @click="$emit('copy', item.text)">复制</button>
            <template v-else>
              <button
                v-if="item.canStart"
                :disabled="disabled"
                @click="act('queueStart', item.key)"
              >
                继续执行
              </button>
              <button
                v-if="!more && items.slice(0, i).some((p) => !p.locked && (native || !p.paused))"
                :disabled="disabled"
                @click="act('first', item.key)"
              >
                <ArrowUpToLine />移到最前
              </button>
              <button :disabled="disabled" @click="beginEdit(item)"><Pencil />编辑</button>
            </template>
            <button :disabled="disabled" @click="act('remove', item.key)"><X />移除</button>
          </div>
        </template>
      </div>
    </div>
  </details>
</template>
<style scoped>
.prompt-list {
  padding: 0 10px;
  font-size: 14px;
}
summary {
  color: var(--ink);
  font-weight: 550;
  white-space: nowrap;
}
summary span {
  min-width: 0;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  font-weight: 400;
  color: var(--sub);
}
details[open] summary svg:last-child {
  transform: rotate(180deg);
}
.prompt-body {
  max-height: 30dvh;
  overflow: auto;
  overscroll-behavior: contain;
}
.queued {
  margin: 10px 0;
  border-bottom: 1px solid var(--line);
}
.origin {
  font-size: 12px;
  margin-bottom: 4px;
  color: var(--link);
}
.queued p {
  max-height: 14dvh;
  overflow: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.queued textarea {
  padding: 9px;
  background: var(--soft);
  border-radius: 12px;
}
.bar {
  justify-content: flex-end;
  gap: 15px;
}
.bar button {
  gap: 4px;
  color: var(--link);
  font-size: 13px;
}
.bar svg {
  width: 15px;
}
small {
  line-height: 1.55;
}
</style>
