<script setup lang="ts">
import { ref } from 'vue'
import { ChevronRight } from '@lucide/vue'
import FileStatus from './FileStatus.vue'
import LiveRegion from './LiveRegion.vue'
import { downloadStatus, recentTransfers, sizeLabel } from './transfers'

defineProps<{ files: File[]; progress: string; ready: boolean }>()
defineEmits<{ pause: []; cancel: []; send: [] }>()
const expanded = ref(false)
</script>

<template>
  <details @toggle="expanded = ($event.target as HTMLDetailsElement).open">
    <summary>传输中心 <small v-if="progress || downloadStatus.active">传输中</small><ChevronRight /></summary>
    <section v-if="expanded">
      <div v-for="(file, index) of files" :key="index" class="item">
        <span>{{ file.name }}</span><small>{{ sizeLabel(file.size) }}</small>
      </div>
      <div :class="progress ? 'item' : 'sr-only'">
        <LiveRegion tag="small">{{ progress }}</LiveRegion>
        <template v-if="progress">
          <button @click="$emit('pause')">暂停上传</button>
          <button @click="$emit('cancel')">取消上传</button>
        </template>
      </div>
      <template v-if="!progress && files.length">
        <small>文件仍在草稿中。暂停后 15 分钟内可以续传。</small>
        <button :disabled="!ready" @click="$emit('send')">上传附件并发送当前草稿</button>
      </template>
      <FileStatus />
      <p v-if="!files.length && !downloadStatus.path">暂无传输任务</p>
      <template v-if="recentTransfers.length">
        <div class="item"><small>当前会话最近记录</small><button @click="recentTransfers = []">清空记录</button></div>
        <div v-for="(row, index) of recentTransfers" :key="index" class="item">
          <span>{{ row.name }}</span><small>{{ row.message }} · {{ row.time }}</small>
        </div>
      </template>
    </section>
  </details>
</template>

<style scoped>
details { border-top: 1px solid var(--line); font-size: 14px; }
summary { font-weight: 550; color: var(--ink); line-height: 32px; }
summary svg { margin-left: auto; color: var(--sub); }
details[open] summary svg { transform: rotate(90deg); }
.item { display: flex; gap: 10px; align-items: center; justify-content: space-between; padding: 6px 0; }
span { min-width: 0; text-overflow: ellipsis; white-space: nowrap; overflow: hidden; }
small, p { color: var(--sub); font-size: 13px; }
.item [role='status'] { font-size: 13px; margin: 0; color: var(--sub); }
button { color: var(--link); min-height: 42px; flex: none; }
</style>
