<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted } from 'vue'
import ReleasePanel from './ReleasePanel.vue'
import LiveRegion from './LiveRegion.vue'
import { RefreshCw } from '@lucide/vue'
import { route, directBytes, peerHint, canRetryPeer, retryPeer } from './peer'
import { sizeLabel } from './transfers'
import { call } from './api'

const power = {
  off: '关闭',
  ac: '接电时按需启用',
  always: '执行任务时启用',
  battery: '未确认外接电源，已暂停',
  awake: '正在阻止自动睡眠',
  failed: '未能阻止自动睡眠',
}
interface Health {
  agent?: string
  android?: string
  androidChanges?: string
  releases?: string
  shared: boolean
  control: boolean
  relay: boolean
  journal: boolean
  reachable: boolean
  joined: number
  active: number
  external: number
  energy?: keyof typeof power
}
const result = ref<Health>()
type Compatibility = {
  version?: string
  loaded: boolean
  history: boolean
  models: boolean
  account: boolean
}
const compat = ref<Compatibility>()
const issues = computed(() => {
  const c = compat.value
  if (!c) return ''
  return [!c.loaded && '接续', !c.history && '历史', !c.models && '模型', !c.account && '认证']
    .filter(Boolean)
    .join('、')
})
const pending = ref(false)
const checked = ref('')
const elapsed = ref(0)
let request: AbortController | undefined
let timer = 0
const title = computed(() => {
  if (!result.value) return pending.value ? '正在检查连接…' : '电脑暂时无法连接'
  if (!result.value.reachable) return '电脑在线，Codex 未响应'
  if (!result.value.control) return '只读连接'
  if (result.value.external) return '部分会话由独立窗口占用'
  if (!result.value.shared) return '独立服务已连接'
  return result.value.joined ? '共享会话已接入' : '共享服务在线，等待会话'
})
async function check() {
  clearTimeout(timer)
  request?.abort()
  if (document.hidden) {
    pending.value = false
    return
  }
  const controller = (request = new AbortController())
  pending.value = true
  const start = performance.now()
  try {
    const data = await call<Health>('connection.health', {}, controller.signal)
    if (controller.signal.aborted) return
    result.value = data
    void call<Compatibility>('codex.compatibility', {}, controller.signal)
      .then((c) => {
        if (!controller.signal.aborted) compat.value = c
      })
      .catch(() => {
        if (!controller.signal.aborted) compat.value = undefined
      })
    elapsed.value = Math.round(performance.now() - start)
  } catch {
    if (!controller.signal.aborted) result.value = undefined
  } finally {
    if (!controller.signal.aborted) {
      checked.value = new Date().toLocaleTimeString('zh-CN', { hour12: false })
      pending.value = false
      timer = window.setTimeout(check, result.value?.reachable ? 30000 : 5000)
    }
  }
}
onMounted(() => {
  void check()
  document.addEventListener('visibilitychange', check)
  window.addEventListener('online', check)
})
onUnmounted(() => {
  clearTimeout(timer)
  request?.abort()
  document.removeEventListener('visibilitychange', check)
  window.removeEventListener('online', check)
})
</script>

<template>
  <section class="health" aria-label="连接诊断">
    <div class="headline">
      <i :class="{ up: result?.reachable && !result.external }" />
      <LiveRegion tag="strong">{{ title }}</LiveRegion>
      <button aria-label="重新检查连接" :disabled="pending" @click="check"><RefreshCw /></button>
    </div>
    <template v-if="result">
      <div v-if="result.reachable" class="summary">
        已接入 {{ result.joined }} · 运行中 {{ result.active }} · 电脑占用 {{ result.external }}
      </div>
      <div v-if="result.energy" class="entry">
        <span>Mac 防休眠</span>{{ power[result.energy] }}
      </div>
      <div class="entry">
        <span>通知补收</span>{{ result.journal ? '已保存到电脑' : '仅保存在内存' }}
      </div>
      <div v-if="compat" class="entry">
        <span>Codex {{ compat.version }}</span
        >{{ issues ? '部分接口不可用' : '接口检查通过' }}
      </div>
      <div v-if="issues" class="summary">
        {{ issues }}接口未通过检查。请在电脑上核对 Codex 版本和服务状态。
      </div>
      <div v-if="route" class="entry">
        <span>文件与预览</span>
        {{
          route === 'lan'
            ? '局域网直连'
            : route === 'p2p'
              ? 'P2P 直连'
              : route === 'connecting'
                ? '正在尝试直连'
                : 'HTTPS 中继'
        }}
        <button v-if="canRetryPeer" class="retry" @click="retryPeer">重试直连</button>
      </div>
      <div v-if="peerHint" class="summary">{{ peerHint }}</div>
      <div v-if="directBytes" class="summary">本次直连流量 · {{ sizeLabel(directBytes) }}</div>
      <div class="foot">
        {{ result.relay ? '控制通道经中继' : '控制通道直连' }} · 检查用时 {{ elapsed }} ms · {{ checked }}
      </div>
    </template>
    <LiveRegion :class="!result && !pending ? 'summary' : 'sr-only'">
      {{ !result && !pending ? '请检查网络和电脑上的 ThreadKite。连接恢复后会自动重试。' : '' }}
    </LiveRegion>
    <ReleasePanel :health="result" :compat="compat" />
  </section>
</template>

<style scoped>
.health {
  margin: 6px 0 12px;
  padding: 2px 14px 12px;
  border: 1px solid var(--line);
  border-radius: 16px;
  font-size: 13px;
  line-height: 1.55;
}
.headline,
.entry {
  display: flex;
  align-items: center;
  gap: 8px;
}
.headline strong {
  font-size: 14px;
  flex: 1;
  margin: 0;
  color: var(--ink);
}
.headline i {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #bd8027;
}
.headline i.up {
  background: var(--ok);
}
.headline button {
  margin-right: -10px;
  color: var(--sub);
}
.headline svg {
  width: 16px;
}
.entry {
  justify-content: space-between;
  margin-top: 6px;
}
.entry span,
.foot,
.summary {
  color: var(--sub);
}
.retry {
  color: var(--link);
  font-size: 13px;
  min-height: 32px;
  padding: 0 4px;
}
.summary {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--sub);
  overflow-wrap: anywhere;
}
.foot {
  padding-top: 9px;
  border-top: 1px solid var(--line);
  margin-top: 10px;
  font-size: 12px;
}
</style>
