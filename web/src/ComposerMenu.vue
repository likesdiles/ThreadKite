<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { FileText, Terminal } from '@lucide/vue'
import type { ComposerMenuItem } from './composer'

const props = defineProps<{
  open: boolean
  mode: 'file' | 'command'
  items: ComposerMenuItem[]
  activeIndex: number
  loading?: boolean
  emptyText?: string
}>()

const emit = defineEmits<{
  select: [item: ComposerMenuItem]
  hover: [index: number]
}>()

const listEl = ref<HTMLElement>()

watch(
  () => [props.open, props.activeIndex, props.items.length],
  async () => {
    if (!props.open) return
    await nextTick()
    const row = listEl.value?.querySelector<HTMLElement>('[aria-selected="true"]')
    row?.scrollIntoView({ block: 'nearest' })
  },
)

function dirPart(path?: string) {
  if (!path) return ''
  const idx = path.lastIndexOf('/')
  return idx === -1 ? '' : path.slice(0, idx + 1)
}

function filePart(path?: string) {
  if (!path) return ''
  const idx = path.lastIndexOf('/')
  return idx === -1 ? path : path.slice(idx + 1)
}
</script>

<template>
  <div
    v-if="open"
    class="composer-menu"
    role="listbox"
    :aria-label="mode === 'file' ? '项目文件建议' : '快捷命令菜单'"
    @mousedown.prevent
  >
    <div class="composer-menu-head">
      <span>{{ mode === 'file' ? '引用项目文件' : '快捷命令' }}</span>
      <small>↑↓ 选择 · Enter / Tab 确认 · Esc 关闭</small>
    </div>
    <div ref="listEl" class="composer-menu-list">
      <div v-if="loading && !items.length" class="composer-menu-empty">正在搜索项目文件…</div>
      <div v-else-if="!items.length" class="composer-menu-empty">
        {{ emptyText || (mode === 'file' ? '没有匹配的项目文件' : '没有可用命令') }}
      </div>
      <button
        v-for="(item, index) in items"
        :key="item.id"
        type="button"
        role="option"
        class="composer-menu-item"
        :class="{ active: index === activeIndex }"
        :aria-selected="index === activeIndex"
        @mousedown.prevent
        @mouseenter="emit('hover', index)"
        @click="emit('select', item)"
      >
        <FileText v-if="mode === 'file'" class="composer-menu-icon" />
        <Terminal v-else class="composer-menu-icon" />
        <span class="composer-menu-main">
          <template v-if="mode === 'file' && item.path">
            <strong class="composer-menu-name">{{ filePart(item.path) }}</strong>
            <small v-if="dirPart(item.path)" class="composer-menu-path">{{ dirPart(item.path) }}</small>
          </template>
          <template v-else>
            <strong class="composer-menu-name">{{ item.label }}</strong>
            <small v-if="item.detail" class="composer-menu-detail">{{ item.detail }}</small>
          </template>
        </span>
      </button>
    </div>
  </div>
</template>

<style scoped>
.composer-menu {
  margin-bottom: 8px;
  border: 1px solid var(--line);
  border-radius: 18px;
  background: var(--paper);
  box-shadow: 0 8px 26px #1f325514;
  overflow: hidden;
}
.composer-menu-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 14px;
  border-bottom: 1px solid var(--line);
  font-size: 12px;
  font-weight: 600;
  color: var(--sub);
}
.composer-menu-head small {
  font-weight: 400;
  font-size: 11px;
}
.composer-menu-list {
  max-height: min(240px, 36dvh);
  overflow-y: auto;
  padding: 4px;
  overscroll-behavior: contain;
}
.composer-menu-item {
  width: 100%;
  min-height: 44px;
  padding: 8px 12px;
  border-radius: 12px;
  justify-content: flex-start;
  text-align: left;
  gap: 10px;
}
.composer-menu-item.active {
  background: var(--wash);
  color: var(--ink);
}
.composer-menu-item.active .composer-menu-icon {
  color: var(--link);
}
.composer-menu-icon {
  width: 17px;
  height: 17px;
  color: var(--sub);
  flex: none;
}
.composer-menu-main {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
  flex: 1;
  flex-wrap: wrap;
}
.composer-menu-name {
  font-size: 14px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 100%;
}
.composer-menu-path,
.composer-menu-detail {
  font-size: 12px;
  color: var(--sub);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
  flex: 1;
}
.composer-menu-empty {
  padding: 14px 12px;
  font-size: 13px;
  color: var(--sub);
  text-align: center;
}
@media (max-width: 520px) {
  .composer-menu-head small {
    display: none;
  }
}
</style>
