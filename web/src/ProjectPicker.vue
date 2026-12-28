<script setup lang="ts">
import { ChevronDown, Folder } from '@lucide/vue'
import type { Home } from './api'

const props = defineProps<{ home: Home; busy: boolean; overview: boolean }>()
const emit = defineEmits<{ select: [id: string] }>()
function choose(event: Event) {
  const id = (event.target as HTMLSelectElement).value
  if (props.busy) return
  if (id === '' || props.home.projects?.some((item) => item.id === id)) emit('select', id)
}
</script>

<template>
  <label v-if="home.projects?.length" class="project-picker">
    <Folder />
    <strong>{{ overview ? '全部项目' : home.folder }}</strong>
    <small>{{ home.projects.length }} 个项目</small>
    <ChevronDown />
    <select
      aria-label="切换项目"
      :value="overview ? '' : home.projectId"
      :disabled="busy"
      @change="choose"
    >
      <option v-if="home.projects.length > 1" value="">全部项目</option>
      <option v-for="p in home.projects" :key="p.id" :value="p.id">
        {{ p.name }}{{ p.ownerOnly ? ' · 仅机主' : '' }}
      </option>
    </select>
  </label>
</template>

<style scoped>
.project-picker {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
  min-height: 50px;
  background: var(--soft);
  border-radius: 15px;
  margin: 8px 0 12px;
  font-size: 15px;
}
.project-picker:focus-within {
  outline: var(--focus-ring-width) solid var(--focus-ring-color);
  outline-offset: var(--focus-ring-offset);
}
.project-picker svg:first-child {
  color: var(--link);
}
.project-picker strong {
  flex: 1;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.project-picker select {
  appearance: none;
  position: absolute;
  inset: 0;
  opacity: 0;
  cursor: pointer;
  width: 100%;
  max-width: none;
  height: 100%;
}
</style>
