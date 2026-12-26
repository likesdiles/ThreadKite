<script setup lang="ts">
import { computed, ref } from 'vue'
import { ChevronRight } from '@lucide/vue'
import { call, nativeAndroid } from './api'
import { saveBlob } from './transfers'
import { saveFailure } from './androidSave'
import version from '../../internal/buildinfo/VERSION?raw'

const props = defineProps<{
  health?: {
    agent?: string
    android?: string
    androidChanges?: string
    releases?: string
    reachable: boolean
    control: boolean
    shared: boolean
    relay: boolean
    journal: boolean
  }
  compat?: { version?: string; loaded: boolean; history: boolean; models: boolean; account: boolean }
}>()
const web = version.trim()
const app = navigator.userAgent.match(/\bThreadKite\/(\d+\.\d+\.\d+)\b/)?.[1]
const releasePage = computed(() => {
  const address = props.health?.releases || ''
  return /^https:\/\/github\.com\/[\w-]+\/[\w.-]+\/releases\/latest$/.test(address) ? address : ''
})
const checking = ref(false)
const message = ref('')
const preview = ref('')
const saving = ref(false)
const result = ref('')
function newer(candidate?: string, installed?: string) {
  if (!candidate || !installed) return false
  const parts = installed.split('.').map(Number)
  for (const [i, v] of candidate.split('.').entries())
    if (+v !== parts[i]) return +v > parts[i]
  return false
}
async function checkUpdate() {
  checking.value = true
  message.value = ''
  try {
    const latest = await call<string>('release.check')
    message.value = newer(latest, props.health?.agent)
      ? '电脑端可更新至 ' + latest
      : '最新正式版为 ' + latest
  } catch {
    message.value = '无法从 GitHub 获取正式版，请稍后重试或查看发布页。'
  } finally {
    checking.value = false
  }
}
function showPreview() {
  const h = props.health, c = props.compat
  const safe = (value?: string) =>
    value && /^\d{1,5}\.\d{1,5}\.\d{1,5}(?:-(?:alpha|rc|beta)(?:\.\d+)*)?$/.test(value) ? value : null
  // Freeze exactly the allowlisted snapshot the owner will see. Avoid serialising
  // raw responses or the full user agent, even if the schema changes later.
  preview.value = JSON.stringify({
    format: 1, web: safe(web), agent: safe(h?.agent), android: safe(app),
    bundledAndroid: safe(h?.android), codex: safe(c?.version),
    connection: h ? {
      reachable: !!h.reachable, shared: !!h.shared, control: !!h.control,
      relay: !!h.relay, persistentNotifications: !!h.journal,
    } : null,
    capabilities: c ? {
      loaded: !!c.loaded, history: !!c.history, models: !!c.models, account: !!c.account,
    } : null,
  }, null, 2)
  result.value = ''
}
async function save() {
  saving.value = true
  try {
    await saveBlob(new Blob([preview.value], { type: 'application/json' }), 'ThreadKite-diagnostics.json')
    result.value = '已提交保存请求'
  } catch (e) {
    result.value = saveFailure(e)
  } finally { saving.value = false }
}
</script>

<template>
  <details class="versions">
    <summary>版本与更新<ChevronRight /></summary>
    <dl>
      <dt>电脑端</dt><dd>{{ health?.agent || '未报告' }}</dd>
      <dt>网页</dt><dd>{{ web }}</dd>
      <dt>Codex</dt><dd>{{ compat?.version || '未报告' }}</dd>
      <dt v-if="nativeAndroid">本机 Android</dt><dd v-if="nativeAndroid">{{ app || '旧版未报告' }}</dd>
      <dt>随附 Android</dt><dd>{{ health?.android || '未提供版本' }}</dd>
    </dl>
    <p v-if="health?.agent && web !== health.agent">网页和电脑端版本不同，请先保留草稿，再刷新页面。</p>
    <p v-if="nativeAndroid && !app && health?.android">当前应用未报告版本。多文件上传需要 Android 0.4.0 或更新版本。请在「设备与通知」下载新版 APK，核对签名后覆盖安装。</p>
    <p v-if="newer(health?.android, app)">有新版安卓客户端。在「设备与通知」下载 APK，核对签名后覆盖安装。</p>
    <p v-if="nativeAndroid && health?.androidChanges">{{ health.androidChanges }}</p>
    <p v-if="releasePage">手动检查时电脑会访问 GitHub，结果缓存 2 分钟。升级会短暂断开连接，请先完成传输并保留原安装包。Mac 安装器会备份旧版。</p>
    <p v-else>此构建未指定发布仓库。请在安装包来源核对最新版本和 SHA-256。</p>
    <div v-if="releasePage" class="controls">
      <button :disabled="checking" @click="checkUpdate">{{ checking ? '正在检查…' : '检查更新' }}</button>
      <a :href="releasePage" :target="nativeAndroid ? '_self' : '_blank'" rel="noopener noreferrer">查看发布页</a>
    </div>
    <p v-if="message" role="status">{{ message }}</p>
  </details>
  <details class="diagnostics" @toggle="($event.target as HTMLDetailsElement).open ? showPreview() : (preview = '')">
    <summary>预览脱敏诊断包<ChevronRight /></summary>
    <p>仅保存以下版本、连接和接口状态。文件保存在本机，由你决定是否分享。</p>
    <pre>{{ preview }}</pre>
    <div class="controls">
      <button :disabled="saving" @click="save">保存诊断包</button>
      <button :disabled="saving" @click="showPreview">刷新预览</button>
    </div>
    <p v-if="result" role="status">{{ result }}</p>
  </details>
</template>

<style scoped>
details { border-top: 1px solid var(--line); font-size: 14px; }
summary { font-weight: 550; line-height: 32px; color: var(--ink); }
summary svg { margin-left: auto; color: var(--sub); }
details[open] summary svg { transform: rotate(90deg); }
dl { display: grid; grid-template-columns: auto 1fr; gap: 7px 14px; }
dt, p { color: var(--sub); }
dd { text-align: right; margin: 0; font-variant-numeric: tabular-nums; }
p { line-height: 1.6; font-size: 13px; }
pre { font-size: 12px; overflow-wrap: anywhere; white-space: pre-wrap; margin: 10px 0 0; }
.controls { display: flex; gap: 20px; align-items: center; }
button, a { color: var(--link); }
</style>
