<script setup lang="ts">
import { ref, defineAsyncComponent, computed, onMounted, onUnmounted, nextTick, useId } from 'vue'
import {
  ArrowLeft,
  ArrowUp,
  ChevronRight,
  File,
  Folder,
  Copy,
  Trash2,
  Download,
  ShieldCheck,
  SquareTerminal,
} from '@lucide/vue'
import DiffReview from './DiffReview.vue'
import FileDownload from './FileDownload.vue'
import { previewType } from './artifacts'
import FileStatus from './FileStatus.vue'
import UpgradeSite from './UpgradeSite.vue'
import { saveBlob } from './transfers'
import { needsUpgrade, saveFailure, upgradeHelp } from './androidSave'
import PushSettings from './PushSettings.vue'
import NotificationChannels from './NotificationChannels.vue'
import { isImageFile } from './pictures'
import { call, nativeAndroid, type Home, type Device } from './api'
const props = defineProps<{ panel: 'devices' | 'files' | 'git' | 'shell'; home: Home }>()
const emit = defineEmits<{ back: []; picture: [path: string]; insert: [text: string] }>()
type Entry = { device: string; op: string; at: number; ok: boolean }
const audit = ref<Entry[]>([])
const labels: Record<string, string> = {
  retry: '重试接续',
  claim: '配对',
  invite: '邀请',
  'member.add': '添加成员设备',
  'member.revoke': '移除成员',
  'action.rename': '重命名会话',
  revoke: '撤销设备',
  subscribe: '推送订阅',
  'push.test': '测试通知',
  'channels.save': '设置通知渠道',
  'channels.delete': '删除通知渠道',
  'channels.test': '测试通知渠道',
  start: '新建会话',
  open: '创建预览',
  close: '关闭预览',
  reopen: '打开预览',
  git: 'Git 改动',
  'git.summary': 'Git 改动摘要',
  'git.file': '查看文件差异',
  files: '浏览文件',
  'file.download': '读取文件',
  'tool.output': '查看工具结果',
  'upload.begin': '上传文件',
  'upload.cancel': '取消上传',
  'shell.start': '启用终端',
  'shell.write': '发送命令',
  'shell.stop': '关闭终端',
  'action.accept': '批准一次',
  'action.decline': '拒绝',
  'action.cancel': '取消',
  'action.interrupt': '中断任务',
  'action.send': '发送消息',
  'action.speed': '调整快速模式',
  'antigravity.approve': '同意 Antigravity 本次工具调用',
  'antigravity.deny': '拒绝 Antigravity 本次工具调用',
  'antigravity.stop': '请求 Antigravity 下一步停止',
  'antigravity.start': '新建 Antigravity 独立对话',
  'antigravity.send': '向 Antigravity 发送消息',
  'action.queue': '加入提示词队列',
  'action.queueStart': '启动原生队列消息',
  'action.remove': '移除排队消息',
  'action.first': '调整排队顺序',
  'action.edit': '修改排队消息',
  'action.answer': '提交回答',
}
const devices = ref<Device[]>([]),
  invite = ref(''),
  name = ref(''),
  role = ref('reader')
const members = computed(() => {
  const byID = new Map<string, Device[]>()
  for (const d of devices.value) {
    const list = byID.get(d.member) || []
    list.push(d)
    byID.set(d.member, list)
  }
  return [...byID.values()]
})
const roles = { owner: '机主', operator: '任务控制', reader: '只读' }
const msg = ref(''),
  busy = ref(false),
  started = ref(false)
const path = ref(''),
  text = ref(''),
  list = ref<{ dir: boolean; name: string }[]>(),
  input = ref(''),
  log = ref<HTMLElement>()
const shellInputId = useId()
let timer: number,
  unmounted = false
async function run(fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  msg.value = ''
  try {
    await fn()
  } catch {
    msg.value = '操作未确认，请检查授权与连接。'
  } finally {
    busy.value = false
  }
}
function downloadAndroid() {
  run(async () => {
    if (needsUpgrade()) {
      msg.value = upgradeHelp
      return
    }
    msg.value = '正在从电脑获取安卓安装包…'
    const data = Uint8Array.from(atob(await call<string>('android.download')), (c) =>
      c.charCodeAt(0),
    )
    const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', data))
    if (
      Array.from(digest, (b) => b.toString(16).padStart(2, '0')).join('') !== props.home.android
    ) {
      msg.value = '安装包校验失败，请刷新后重试。'
      return
    }
    if (unmounted) return
    try {
      await saveBlob(new Blob([data], { type: 'application/vnd.android.package-archive' }), 'ThreadKite-android.apk')
    } catch (error) {
      msg.value = saveFailure(error)
      return
    }
    msg.value =
      '安装包校验通过。仅同一签名且版本兼容的应用可以覆盖安装，若系统提示冲突请保留旧应用并核对来源。首次安装请在「机主」分组点「添加设备」，再复制新邀请。'
  })
}
async function refresh() {
  if (props.home.device.role === 'owner') {
    devices.value = await call<Device[]>('devices')
    audit.value = await call<Entry[]>('audit')
  }
}
function revoke(d: Device) {
  if (!confirm('撤销 ' + d.user + ' 的 ' + d.name + ' 访问权限，并关闭该设备的预览和终端？')) return
  run(async () => {
    await call('revoke', { id: d.id })
    await refresh()
  })
}
function addDevice(d: Device) {
  if (!confirm('为 ' + d.user + ' 生成新的' + roles[d.role] + '邀请？新设备将继承此成员权限。'))
    return
  run(async () => {
    invite.value = await call<string>('member.add', { id: d.member })
    msg.value = '已生成邀请，请使用下方的配对链接。'
  })
}
function removeMember(d: Device) {
  if (!confirm('移除 ' + d.user + ' 的全部设备和未使用的邀请？')) return
  run(async () => {
    await call('member.revoke', { id: d.member })
    invite.value = ''
    await refresh()
  })
}
function create() {
  if (
    role.value === 'operator' &&
    !confirm('任务控制者能发送指令并批准本机命令，可能访问本机数据。只向完全信任的人授权。')
  )
    return
  if (
    role.value === 'owner' &&
    !confirm('机主可控制 Codex、管理设备并使用已开启的工具。只给自己的可信设备配对。确认继续？')
  )
    return
  run(async () => {
    invite.value = await call<string>('invite', { name: name.value.trim(), mode: role.value })
  })
}
async function copy() {
  try {
    await navigator.clipboard.writeText(invite.value)
    msg.value = '配对链接已复制'
  } catch {
    msg.value = '请长按复制链接。'
  }
}
const FilePreview = defineAsyncComponent(() => import('./FilePreview.vue'))
const previewPath = ref('')
function openEntry(file: { name: string; dir: boolean }) {
  const next = [path.value, file.name].filter(Boolean).join('/')
  const kind = previewType(file.name)
  if (!file.dir && isImageFile(file.name)) emit('picture', next)
  else if (
    !file.dir &&
    props.home.device.role === 'owner' &&
    kind &&
    !['txt', 'md', 'csv', 'tsv', 'json', 'htm', 'html'].includes(kind)
  ) {
    previewPath.value = next
  } else browse(next)
}
function browse(next: string) {
  run(async () => {
    const value = await call<string | { dir: boolean; name: string }[]>('files', { path: next })
    path.value = next
    if (typeof value === 'string') {
      list.value = undefined
      text.value = value
    } else {
      list.value = value.sort(
        (a, b) => Number(b.dir) - Number(a.dir) || a.name.localeCompare(b.name),
      )
      text.value = ''
    }
  })
}
async function shell(mode: string, value = '') {
  clearTimeout(timer)
  if (mode === 'read' && document.hidden) return
  if (busy.value) {
    if (mode === 'read') timer = window.setTimeout(() => shell('read'), 500)
    return
  }
  await run(async () => {
    text.value = await call<string>('shell', { mode, input: value })
    started.value = mode !== 'stop'
    if (mode === 'write') input.value = ''
    await nextTick()
    if (log.value) log.value.scrollTop = log.value.scrollHeight
  })
  if (msg.value) started.value = false
  if (started.value && !unmounted && !document.hidden) timer = window.setTimeout(() => shell('read'), 1000)
}
function onVisibility() {
  clearTimeout(timer)
  if (!document.hidden && started.value) void shell('read')
}
onMounted(() => {
  document.addEventListener('visibilitychange', onVisibility)
  if (props.panel === 'devices') run(refresh)
  if (props.panel === 'files') browse('')
})
onUnmounted(() => {
  document.removeEventListener('visibilitychange', onVisibility)
  unmounted = true
  clearTimeout(timer)
})
</script>
<template>
  <div class="surface">
    <header>
      <button aria-label="返回" @click="emit('back')"><ArrowLeft /></button>
      <h1 class="tool-title"
        >{{ { devices: '设备与通知', files: '项目文件', git: 'Git 改动', shell: '终端' }[panel]
        }}<small v-if="panel !== 'devices'">{{ home.folder }}</small></h1
      ><span class="spacer" />
    </header>
    <main tabindex="-1" class="panel">
      <p role="status" v-if="msg">{{ msg }}</p>
      <UpgradeSite v-if="msg === upgradeHelp" />
      <template v-if="panel === 'devices'">
        <button
          v-if="home.android && home.device.role === 'owner'"
          class="row"
          :disabled="busy"
          @click="downloadAndroid"
        >
          <Download /><span>下载安卓客户端<small>独立后台通知 · Android 9 及以上</small></span
          ><ChevronRight />
        </button>
        <a v-if="nativeAndroid" class="row" href="/app/notifications"
          >安卓通知与连接设置<ChevronRight
        /></a>
        <PushSettings v-else :public-key="home.push" />
        <template v-if="home.device.role === 'owner'">
          <NotificationChannels v-if="!home.lab" />
          <h2>已配对设备</h2>
          <details v-if="!home.lab && home.project">
            <summary>本机设备 ID · 用于电脑端授权</summary>
            <code style="overflow-wrap:anywhere;user-select:all">{{ home.device.id }}</code>
          </details>
          <button class="row" :disabled="busy" @click="run(refresh)">刷新成员列表</button>
          <section v-for="group in members" :key="group[0].member" class="member">
            <div class="row" v-for="d in group" :key="d.id">
              <ShieldCheck />
              <span
                >{{ d.user }} · {{ roles[d.role]
                }}<small>{{ d.name }} · {{ d.id.slice(-6) }}</small></span
              >
              <small v-if="d.id === home.device.id">本机</small>
              <button v-else :disabled="busy" :aria-label="'撤销设备 ' + d.user + ' · ' + d.name" @click="revoke(d)">
                <Trash2 />
              </button>
            </div>
            <div class="memberActions">
              <small>{{ group.length }} 台 · {{ group[0].member.slice(-6) }}</small>
              <button :disabled="busy" @click="addDevice(group[0])">添加设备</button>
              <button
                v-if="group[0].member !== home.device.member"
                :disabled="busy"
                @click="removeMember(group[0])"
              >
                移除成员
              </button>
            </div>
          </section>
          <h2>邀请新成员</h2>
          <p v-if="home.projects?.length" class="note">
            此邀请覆盖
            {{ home.projects.filter((p) => role === 'owner' || !p.ownerOnly).length }}
            个已授权项目。<template v-if="home.syncProjects">{{
              role === 'owner' ? '机主设备也会自动获得新增项目。' : '协作者无法访问自动同步的项目。'
            }}</template
            >请只邀请可信设备。
          </p>
          <input v-model="name" maxlength="20" placeholder="使用者名称" aria-label="使用者名称" />
          <label
            >权限<select aria-label="权限" v-model="role">
              <option value="reader">只读会话</option>
              <option v-if="home.control" value="operator">任务控制 · 可执行命令</option>
              <option value="owner">自己的机主设备</option>
            </select></label
          >
          <p class="note">
            同名成员相互独立。只读成员可查看会话与命令输出。任务控制可执行本机操作，其他协作者请使用独立工作站。
          </p>
          <button class="sync primary" :disabled="busy || !name.trim()" @click="create">
            生成一次性邀请
          </button>
          <template v-if="invite">
            <textarea aria-label="配对链接" readonly rows="4" :value="invite" />
            <button class="sync" @click="copy"><Copy />复制链接 · 5 分钟内有效</button>
          </template>
        </template>
        <details v-if="audit.length">
          <summary>最近操作</summary>
          <div v-for="(entry, i) in audit" :key="i" class="row">
            <span
              >{{ labels[entry.op] || entry.op }} · {{ entry.device
              }}<small>{{ new Date(entry.at * 1000).toLocaleString() }}</small></span
            >
            <small>{{ entry.ok ? '已受理' : '未确认' }}</small>
          </div>
        </details>
      </template>
      <template v-if="panel === 'files'">
        <FileStatus />
        <button v-if="path" class="row" @click="browse(path.split('/').slice(0, -1).join('/'))">
          <ArrowLeft />{{ path }}
        </button>
        <p v-else class="note">图片点开后加载，最大 12 MiB。文本显示前 256 KiB。</p>
        <FileDownload
          v-if="home.device.role === 'owner' && !list && path"
          :source="{ path }"
          label="下载完整文件"
        />
        <FilePreview v-if="previewPath" :source="{ path: previewPath }" @close="previewPath = ''" />
        <div class="browser-entry" v-for="f in list" :key="f.name">
          <button class="row" @click="openEntry(f)">
            <Folder v-if="f.dir" /><File v-else /><span>{{ f.name }}</span
            ><ChevronRight />
          </button>
          <FileDownload
            v-if="home.device.role === 'owner' && !f.dir"
            :source="{ path: [path, f.name].filter(Boolean).join('/') }"
          />
        </div>
      </template>
      <template v-if="panel === 'shell'">
        <p class="note">
          此终端拥有电脑当前用户的全部 Shell 权限。退出页面后会保留会话，空闲 10 分钟关闭。
        </p>
        <button :disabled="busy" class="sync" @click="shell(started ? 'stop' : 'start')">
          <SquareTerminal />{{ started ? '结束终端' : '启动本机终端' }}
        </button>
      </template>
      <DiffReview v-if="panel === 'git'" @comment="emit('insert', $event)" />
      <pre v-else-if="text" class="output" ref="log">{{ text }}</pre>
    </main>
    <footer v-if="started">
      <form class="bar" @submit.prevent="shell('write', input + '\n')">
        <label :for="shellInputId" class="sr-only">终端命令</label>
        <input
          :id="shellInputId"
          v-model="input"
          placeholder="输入命令"
          autocapitalize="off"
          autocomplete="off"
          :spellcheck="false"
        />
        <button type="button" aria-label="发送中断信号 (Ctrl+C)" @click="shell('write', '\x03')">^C</button>
        <button class="send" aria-label="运行命令" :disabled="busy"><ArrowUp /></button>
      </form>
    </footer>
  </div>
</template>
