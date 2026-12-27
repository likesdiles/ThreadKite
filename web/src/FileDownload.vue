<script setup lang="ts">
import { Download, Pause, Play } from '@lucide/vue'
import { computed } from 'vue'
import { downloadFile, pauseDownload, downloadStatus as state, type Source } from './transfers'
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
    :aria-label="label ? undefined : (active ? (state.paused ? '继续下载 ' : '暂停下载 ') : '下载 ') + name"
    :disabled="state.active && !active"
    @click.stop.prevent="active ? pauseDownload() : downloadFile(source)"
  >
    <Play v-if="active && state.paused" /><Pause v-else-if="active" /><Download v-else />
    <span v-if="label"
      ><span v-if="!label.includes('下载')" class="sr-only">{{
        active ? (state.paused ? '继续下载 ' : '暂停下载 ') : '下载 '
      }}</span
      >{{ label
      }}<span v-if="(label.includes('下载') && active) || (name && !label.includes(name))" class="sr-only"
        >（{{ active && label.includes('下载') ? (state.paused ? '继续下载 ' : '暂停下载 ') : '' }}{{ name }}）</span
      ></span
    >
  </button>
</template>
<style scoped>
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
</style>
