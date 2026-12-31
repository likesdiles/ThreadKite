<script setup lang="ts">
import { Download, Pause, Play, Eye } from '@lucide/vue'
import { previewType } from './artifacts'
import { computed, defineAsyncComponent, ref } from 'vue'
import { downloadFile, pauseDownload, downloadStatus as state, type Source } from './transfers'
const FilePreview = defineAsyncComponent(() => import('./FilePreview.vue'))
const preview = ref(false)
const props = defineProps<{ source: Source; label?: string }>()
const active = computed(() => state.value.active && state.value.path === props.source.path)
const name = computed(() => props.source.path.split(/[\\/]/).pop())
</script>
<template>
  <button
    type="button"
    class="artifact"
    :class="{ named: label }"
    :title="source.path"
    :aria-label="
      label ? undefined : (active ? (state.paused ? '继续下载 ' : '暂停下载 ') : '下载 ') + name
    "
    :disabled="state.active && !active"
    @click.stop.prevent="active ? pauseDownload() : downloadFile(source)"
  >
    <Play v-if="active && state.paused" /><Pause v-else-if="active" /><Download v-else />
    <span v-if="label"
      ><span v-if="!label.includes('下载')" class="sr-only">{{
        active ? (state.paused ? '继续下载 ' : '暂停下载 ') : '下载 '
      }}</span
      >{{ label
      }}<span v-if="label.includes('下载') && active" class="sr-only">
        {{ state.paused ? '继续下载' : '暂停下载' }} </span
      ><small v-if="name && !label.includes(name)">{{ name }}</small></span
    >
  </button>
  <button
    v-if="previewType(source.path)"
    type="button"
    class="peek-file"
    :aria-label="'预览 ' + name"
    @click.stop.prevent="preview = true"
  >
    <Eye /><span v-if="label">预览</span>
  </button>
  <FilePreview v-if="preview" :source="source" @close="preview = false" />
</template>
<style scoped>
.peek-file {
  color: var(--link);
  font-size: 14px;
  padding: 0 8px;
  vertical-align: middle;
  gap: 4px;
}
.peek-file svg {
  width: 17px;
  height: 17px;
}
.artifact {
  flex: none;
  vertical-align: middle;
  color: var(--link);
  min-height: 34px;
  max-width: 100%;
  padding: 0 10px;
}
.artifact.named {
  background: var(--wash);
  border-radius: 11px;
  display: inline-flex;
  gap: 7px;
  text-align: left;
  line-height: 1.4;
  white-space: normal;
  overflow-wrap: anywhere;
  padding: 6px 10px;
}
.artifact svg {
  width: 16px;
  height: 16px;
  flex: none;
}
.artifact.named > span {
  min-width: 0;
}
.artifact small {
  display: block;
  color: var(--sub);
  font-size: 0.84em;
  margin-top: 2px;
}
</style>
