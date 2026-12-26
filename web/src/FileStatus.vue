<script setup lang="ts">
import UpgradeSite from './UpgradeSite.vue'
import { upgradeHelp } from './androidSave'
import { X, Pause, Play } from '@lucide/vue'
import { downloadFile, downloadStatus as state, pauseDownload, stopDownload } from './transfers'
</script>
<template>
  <div v-if="state.path" class="file-status" role="status">
    <div class="info">
      <span>{{ state.path.split(/[\\/]/).pop() }}</span>
      <small>{{ state.message }}</small>
      <UpgradeSite v-if="state.message === upgradeHelp" />
      <progress
        v-if="state.active && state.percent !== undefined"
        aria-label="下载进度"
        max="100" :value="state.percent"
      />
    </div>
    <button v-if="state.paused" type="button" class="resume" aria-label="继续下载"
      @click="pauseDownload"><Play />继续下载</button>
    <button v-if="state.resume" type="button" class="resume"
      aria-label="继续下载" @click="downloadFile(state.resume)">继续下载</button>
    <button
      type="button"
      :aria-label="state.paused ? '取消下载' : state.active ? '暂停下载' : '关闭下载提示'"
      @click="state.active && !state.paused ? pauseDownload() : stopDownload()"
    >
      <Pause v-if="state.active && !state.paused" /><X v-else />
    </button>
  </div>
</template>
<style scoped>
.file-status {
  display: flex;
  align-items: center;
  gap: 8px;
  background: var(--wash);
  padding: 3px 6px 3px 12px;
  border-radius: 14px;
  font-size: 13px;
  margin: 5px 0;
}
.info {
  min-width: 0;
  flex: 1;
  padding: 4px 0;
}
span {
  display: block;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
small {
  display: block;
  color: var(--sub);
  font-size: 12px;
}
progress {
  display: block;
  width: 100%;
  height: 4px;
  margin-top: 4px;
  accent-color: var(--link);
}
.resume {
  color: var(--link);
  font-size: 13px;
}
button {
  flex: none;
}
</style>
