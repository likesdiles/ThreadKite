<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import {
  ArrowLeft,
  ArrowUpRight,
  Check,
  Copy,
  Globe,
  MousePointerClick,
  RefreshCw,
  Shield,
  Trash2,
} from '@lucide/vue'
import { route } from './peer'
import { call } from './api'
interface View {
  id: string
  public: boolean
  url: string
  origin: string
  until: number
  root: number
}
const props = defineProps<{ share: boolean; writable: boolean; folder?: string }>()
const emit = defineEmits<{ back: []; insert: [value: string] }>()
const root = ref(0),
  api = ref(0),
  ws = ref(0),
  ports = ref<number[]>([]),
  views = ref<View[]>([])
const busy = ref(false),
  msg = ref(''),
  view = ref<View>(),
  frame = ref<HTMLIFrameElement>()
const picking = ref(false),
  ready = ref(false),
  selection = ref(''),
  note = ref(''),
  shareLink = ref('')
async function execute(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  msg.value = ''
  try {
    await fn()
  } catch {
    msg.value = '操作未确认。请核对端口、预览域名和连接状态。'
  } finally {
    busy.value = false
  }
}
async function list() {
  const data = await call<{ ports: number[]; views: View[] }>('ports')
  ports.value = data.ports
  views.value = data.views
  if (!ports.value.includes(root.value)) root.value = ports.value[0] || 0
  if (!ports.value.includes(api.value)) api.value = 0
  if (!ports.value.includes(ws.value)) ws.value = 0
}
function show(v?: View) {
  view.value =
    v && !v.public && (route.value === 'lan' || route.value === 'p2p')
      ? { ...v, url: v.url + '?fast=1' }
      : v
  ready.value = picking.value = false
  selection.value = note.value = msg.value = ''
}
function create(share: boolean) {
  if (share && !confirm('任何获得链接的人都能访问所选服务和接口，可能修改数据。确认公开 5 小时？'))
    return
  execute(async () => {
    const v = await call<View>('open', {
      routes: { root: root.value, api: api.value, ws: ws.value, public: share },
    })
    views.value.unshift(v)
    if (share) shareLink.value = v.url
    else show(v)
  })
}
async function copy(v: View) {
  shareLink.value = v.url
  try {
    await navigator.clipboard.writeText(v.url)
    msg.value = '分享链接已复制'
  } catch {
    msg.value = '请长按复制下方链接'
  }
}
function close(v: View) {
  execute(async () => {
    await call('close', { id: v.id })
    if (shareLink.value === v.url) shareLink.value = ''
    await list()
  })
}
function pick(active: boolean) {
  if (!view.value || view.value.public) return
  picking.value = active
  selection.value = ''
  frame.value?.contentWindow?.postMessage({ type: 'threadline-pick', active }, view.value.origin)
}
async function message(e: MessageEvent) {
  if (
    !view.value ||
    !frame.value ||
    e.origin !== view.value.origin ||
    e.source !== frame.value.contentWindow
  )
    return
  const p = e.data
  if (p?.type === 'threadline-asset' && !view.value.public && e.ports.length === 1) {
    const port = e.ports[0]
    try {
      if (typeof p.path !== 'string' || p.path.length > 4096) throw Error()
      const grant = view.value
      const res = await call<{ data: string; mime: string }>('preview.asset', {
        id: grant.id,
        path: p.path,
      })
      if (view.value !== grant) throw Error()
      const bytes = Uint8Array.from(atob(res.data), (c) => c.charCodeAt(0))
      port.postMessage({ bytes, mime: res.mime }, [bytes.buffer])
    } catch {
      port.postMessage(null)
    } finally {
      port.close()
    }
    return
  }
  if (!props.writable) return
  if (p?.type === 'threadline-ready') {
    ready.value = true
    return
  }
  if (p?.type !== 'threadline-element' || !picking.value) return
  if (
    ![p.path, p.selector, p.color, p.font].every(
      (x) => typeof x === 'string' && x.length <= 200 && !/[\r\n]/.test(x),
    ) ||
    ![p.width, p.height].every(Number.isSafeInteger)
  )
    return
  selection.value =
    '预览元素（页面提供的数据）\n' +
    p.path +
    ' · ' +
    p.selector +
    '\n' +
    p.width +
    ' × ' +
    p.height +
    ' px · ' +
    p.color +
    ' · ' +
    p.font
  picking.value = false
}
onMounted(() => {
  window.addEventListener('message', message)
  execute(list)
})
onUnmounted(() => window.removeEventListener('message', message))
function onFrameLoad() {
  ready.value = false
  pick(false)
}
</script>
<template>
  <div class="surface preview">
    <header>
      <button aria-label="返回" @click="view ? show() : emit('back')"><ArrowLeft /></button>
      <strong class="tool-title"
        >{{ view ? '本机端口 ' + view.root : '网页预览' }}<small>{{ folder }}</small></strong
      >
      <button v-if="!view" :disabled="busy" aria-label="刷新端口" @click="execute(list)">
        <RefreshCw />
      </button>
      <a
        v-else
        :href="view.origin"
        target="_blank"
        rel="noopener noreferrer"
        aria-label="新窗口打开"
        ><ArrowUpRight
      /></a>
    </header>
    <template v-if="view">
      <iframe
        title="私有预览"
        ref="frame"
        :src="view.url"
        sandbox="allow-scripts allow-same-origin allow-forms allow-modals"
        referrerpolicy="no-referrer"
        @load="onFrameLoad"
      />
      <footer v-if="writable" class="feedback">
        <template v-if="selection">
          <pre>{{ selection }}</pre>
          <textarea v-model="note" rows="2" placeholder="希望这里怎么改？" aria-label="改动要求" />
          <div class="actions">
            <button @click="pick(true)">重新选择</button
            ><button class="primary" @click="emit('insert', selection + '\n' + note)">
              <Check />放入草稿
            </button>
          </div>
        </template>
        <button
          v-else
          class="sync"
          :class="{ primary: picking }"
          :disabled="!ready"
          @click="pick(!picking)"
        >
          <MousePointerClick />{{
            !ready ? '此页面暂不支持点选' : picking ? '请点选页面元素 · 取消' : '点选元素'
          }}
        </button>
      </footer>
    </template>
    <main v-else tabindex="-1" class="panel">
      <h2>开发服务</h2>
      <template v-if="ports.length">
        <label
          >网页 /
          <select v-model="root">
            <option v-for="p in ports" :value="p" :key="p">{{ p }}</option>
          </select></label
        >
        <details>
          <summary>组合路由 · 可选</summary>
          <label
            >接口 /api<select v-model="api">
              <option :value="0">跟随网页</option>
              <option v-for="p in ports" :value="p" :key="p">{{ p }}</option>
            </select></label
          >
          <label
            >实时连接 /ws<select v-model="ws">
              <option :value="0">跟随网页</option>
              <option v-for="p in ports" :value="p" :key="p">{{ p }}</option>
            </select></label
          >
        </details>
        <button class="primary sync" :disabled="busy" @click="create(false)">
          <Shield />打开私有预览
        </button>
        <button v-if="share" class="sync" :disabled="busy" @click="create(true)">
          <Globe />创建公开链接 · 5 小时
        </button>
        <p class="note" v-else>仅限私有预览。公开分享需要单独配置预览域名。</p>
      </template>
      <p v-else class="note">
        {{
          busy ? '正在查找开发服务…' : '未发现服务。请在项目内启动 HTTP 服务，或在电脑端指定端口。'
        }}
      </p>
      <p role="status" v-if="msg">{{ msg }}</p>
      <textarea v-if="shareLink" readonly rows="4" :value="shareLink" aria-label="分享链接" />
      <h2 v-if="views.length">已开启的预览</h2>
      <div v-for="v in views" :key="v.id" class="row">
        <span
          >{{ v.public ? '公开' : '私有' }} · {{ v.root
          }}<small>{{ new Date(v.until * 1000).toLocaleString() }} 到期</small></span
        >
        <button v-if="v.public" aria-label="复制分享链接" @click="copy(v)"><Copy /></button>
        <button v-else @click="execute(async () => show(await call<View>('reopen', { id: v.id })))">
          查看
        </button>
        <button :disabled="busy" aria-label="撤销预览" @click="close(v)"><Trash2 /></button>
      </div>
    </main>
  </div>
</template>
