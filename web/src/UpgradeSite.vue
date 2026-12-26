<script setup lang="ts">
import { ref } from 'vue'
import { Copy } from '@lucide/vue'
const label = ref('复制站点地址')
async function copySite() {
  // Always copy the public homepage, never an invitation or the selected project.
  const homepage = location.origin + '/'
  try {
    await navigator.clipboard.writeText(homepage)
    label.value = '已复制，请粘贴到浏览器'
  } catch {
    label.value = homepage
  }
}
</script>
<template>
  <button type="button" class="upgrade-site" @click="copySite"><Copy />{{ label }}</button>
</template>
<style scoped>
.upgrade-site {
  font-size: 13px;
  color: var(--link);
  overflow-wrap: anywhere;
  user-select: text;
}
.upgrade-site svg { width: 15px; }
</style>
