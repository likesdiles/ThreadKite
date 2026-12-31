<script setup lang="ts">
import { computed, ref, onMounted, nextTick, watch } from 'vue'
import {
  QrCode,
  Pause,
  Play,
  FolderPlus,
  Folder,
  X,
  Search,
  ShieldCheck,
  RefreshCw,
  Smartphone,
  Stethoscope,
  LogOut,
  ArrowUp,
  FileUp,
  Download,
  Wifi,
  Terminal,
  Settings as Gear,
  Sparkles,
  Copy,
  Network,
} from '@lucide/vue'
import { native, type Pairing, type Rule, type Settings, type State } from './native'

const logo = '/icon-192.png'
const tabs: { id: Page; label: string; icon: typeof Folder; group?: string }[] = [
  { id: 'projects', label: '共享项目', icon: Folder, group: '工作台' },
  { id: 'devices', label: '设备管理', icon: Smartphone },
  { id: 'network', label: '连接与网络', icon: Network },
  { id: 'codex', label: 'Codex', icon: Terminal, group: '桌面接入' },
  { id: 'gravity', label: 'Antigravity', icon: Sparkles },
  { id: 'settings', label: '通用设置', icon: Gear },
]
type Page = 'projects' | 'devices' | 'network' | 'codex' | 'gravity' | 'settings'

const modes = [
  ['read', '仅查看对话', '查看项目主会话及以往消息。'],
  ['send', '查看与发送', '可用电脑账号发送消息、选择模型和添加附件。'],
  ['create', '仅新建独立对话', '在自动化专用项目中创建和接续对话，不挂载该文件夹。'],
  ['all', '发送与新建独立对话', '包含发送、附件及独立对话，不授予工具审批权限。'],
  ['review', '逐次审批与下一步停止', '包含查看、发送、附件和主会话的逐次审批。'],
  ['review-all', '逐次审批、停止与新建', '另可新建独立对话。独立对话不支持审批或停止。'],
]
const api = () => native.go.main.Desktop
const state = ref<State>()
const draft = ref<Settings>({
  Shared: false,
  Terminal: false,
  Sync: false,
  Projectless: false,
  Energy: 'off',
  Folders: [],
  Ports: '',
  Network: 'lan',
  SiteHost: '',
  Contact: '',
})
const tab = ref<Page>('projects')
const projectFilter = ref('全部')
const searchInput = ref<HTMLInputElement>()
const submit = ref<HTMLButtonElement>()
const awaitingPair = ref(false)
const online = computed(() => !!state.value?.Running && !state.value.RelayPending)
const synced = computed(() => {
  const fixed = new Set(draft.value.Folders.map((path) => path.toLowerCase()))
  return (state.value?.Synced ?? []).filter((path) => !fixed.has(path.toLowerCase()))
})
const search = ref('')
const busy = ref(false)
const issue = ref('')
const notice = ref('')
const mode = ref('read')
const root = ref('*')
const device = ref('')
const dialog = ref<HTMLDialogElement>()
const confirm = ref<{ title: string; detail: string; action: string; run: () => Promise<void> }>()
const choices = ref<string[]>()
const available = ref<string[]>()
const unselected = computed(() => {
  const fixed = new Set(draft.value.Folders.map((path) => path.toLowerCase()))
  return available.value?.filter((path) => !fixed.has(path.toLowerCase())) ?? []
})
const checked = ref<string[]>([])
const pair = ref<Pairing>()
const pairError = ref('')
const pairCopied = ref(false)
const copyingPair = ref(false)
const secondsLeft = ref(300)
let timer: number | undefined
let generation = 0
let hideCount = 0
let resetPending = false
const folders = computed(() => {
  const fixed = draft.value.Folders.map((path) => ({ path, auto: false }))
  const extra = synced.value.map((path) => ({ path, auto: true }))
  const rows =
    projectFilter.value === '固定'
      ? fixed
      : projectFilter.value === '自动同步'
        ? extra
        : [...fixed, ...extra]
  return rows.filter(({ path }) => path.toLowerCase().includes(search.value.trim().toLowerCase()))
})
const owners = computed(() => state.value?.Devices.filter((d) => d.role === 'owner') || [])
const dirty = computed(() => JSON.stringify(draft.value) !== JSON.stringify(state.value?.Settings))
const legacy = computed(() => state.value?.Configured && !state.value?.Managed)
const sharing = computed(() => !!(state.value?.Running && state.value.Settings.Shared))
const rightsChanged = computed(
  () =>
    !!(
      state.value?.Configured &&
      (draft.value.Shared !== state.value.Settings.Shared ||
        draft.value.Terminal !== state.value.Settings.Terminal)
    ),
)
const reviewing = computed(() => mode.value.startsWith('review'))
const explain = computed(() => modes.find((m) => m[0] === mode.value)?.[2])
const pretty = (path: string) => path.split(/[\\/]/).pop() || path
const title = computed(() =>
  state.value?.RelayPending
    ? '正在连接中继'
    : state.value?.Running
      ? '手机入口已就绪'
      : state.value?.Starting
        ? '正在启动主机'
        : legacy.value
          ? '检测到旧版配置'
          : state.value?.Managed
            ? '手机入口已停止'
            : '连接你的手机',
)
const activeRule = computed(() =>
  state.value?.Gravity.Rules.find((a) => a.Device === device.value && a.Root === root.value),
)
function resetDraft(s: State) {
  available.value = undefined
  draft.value = { ...s.Settings, Folders: s.Settings.Folders.slice() }
}
async function refresh() {
  const n = ++generation
  try {
    const s = await api().State()
    if (n !== generation) return
    if (resetPending || !state.value) resetDraft(s)
    resetPending = false
    state.value = s
    if (!s.Settings.Folders.includes(root.value)) root.value = '*'
    if (!owners.value.some((d) => d.id === device.value)) device.value = owners.value[0]?.id || ''
    if (pair.value) {
      const paired = s.Devices.find((d) => d.id === pair.value?.ID)
      if (paired) {
        pair.value = undefined
        dismiss()
        notice.value = '已配对设备 · ' + paired.name
      } else if (!s.Running || s.RelayPending) dismiss()
    }
  } catch (e) {
    if (n === generation) issue.value = String(e)
  }
}
function diagnose() {
  select('network')
  void task(async () => {
    notice.value = await api().Diagnose()
  })
}
function toggle(enabled: boolean) {
  awaitingPair.value = false
  void task(() => api().Enable(enabled))
}
function copyAddress() {
  const url = state.value?.Address
  if (url)
    void task(async () => {
      await navigator.clipboard.writeText(url)
      notice.value = '已复制手机入口地址。'
    })
}
function tray(action: () => void) {
  if (!busy.value && !dialog.value?.open) action()
}
onMounted(() => {
  void refresh()
  native.runtime?.EventsOn('desktop:changed', () => void refresh())
  native.runtime?.EventsOn('desktop:codex', () => tray(() => select('codex')))
  native.runtime?.EventsOn('desktop:pair', () => tray(startPair))
  native.runtime?.EventsOn('desktop:diagnose', () => tray(diagnose))
  native.runtime?.EventsOn('desktop:pause', () => tray(() => toggle(false)))
  native.runtime?.EventsOn('desktop:resume', () => tray(() => toggle(true)))
  function onHide() {
    hideCount++
    awaitingPair.value = false
    if (pair.value) dismiss()
  }
  native.runtime?.EventsOn('desktop:hidden', onHide)
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) onHide()
  })
  document.addEventListener('keydown', (event) => {
    if (!event.ctrlKey || event.altKey || event.shiftKey || event.isComposing || dialog.value?.open)
      return
    const key = event.key.toLowerCase()
    if (!['f', 's', ','].includes(key)) return
    event.preventDefault()
    if (busy.value) return
    if (key === 's') submit.value?.click()
    if (key === ',') select('settings')
    if (key === 'f') {
      select('projects')
      void nextTick(() => searchInput.value?.select())
    }
  })
})
watch([online, busy, awaitingPair, issue, state], () => {
  if (!awaitingPair.value || busy.value) return
  if (document.hidden || issue.value || state.value?.Problem || dialog.value?.open) {
    awaitingPair.value = false
  } else if (online.value) {
    awaitingPair.value = false
    startPair()
  }
})
function select(page: Page) {
  tab.value = page
  issue.value = ''
  notice.value = ''
  void refresh()
}
async function task(run: () => Promise<void>) {
  if (busy.value) return
  issue.value = notice.value = ''
  busy.value = true
  try {
    await run()
    await refresh()
  } catch (e) {
    issue.value = String(e)
  } finally {
    busy.value = false
  }
}
function dismiss() {
  clearInterval(timer)
  if (pair.value) cancelInvite(pair.value.ID)
  dialog.value?.close()
  choices.value = undefined
  checked.value = []
  confirm.value = undefined
  pair.value = undefined
  pairError.value = ''
}
async function ask(title: string, detail: string, action: string, run: () => Promise<void>) {
  confirm.value = { title, detail, action, run }
  await nextTick()
  dialog.value?.showModal()
}
async function accept() {
  const pending = confirm.value
  dismiss()
  if (pending) await task(pending.run)
}
function save() {
  const s = { ...draft.value, Folders: [...draft.value.Folders] }
  const migrate = !!legacy.value
  const first = !state.value?.Configured
  let detail = s.Folders.join('\n') + '\n\n主项目可供已授权的协作者访问，其他项目仅机主可见。'
  if (s.Network === 'file') detail += '\n将连接站点 https://' + s.SiteHost
  if (s.Contact.trim() && s.Contact !== state.value?.Settings.Contact)
    detail += '\n启用 Web Push 后，联系邮箱会提供给推送服务。'
  if (s.Shared) detail += '\n将连接或启动 Codex 官方本地共享服务。独立窗口中的任务不会迁移。'
  if (s.Terminal)
    detail +=
      '\n完整终端将允许机主设备以当前 Windows 账号执行 PowerShell 命令，能读写项目外的文件。'
  if (rightsChanged.value)
    detail +=
      '\n切换共享或终端权限后，原二维码和配对不再有效。请重新配对并按需重新授权 Antigravity。'
  if (state.value?.Configured)
    detail += '\n保存会重启手机入口并结束已有终端。主项目、站点或预览端口变更时需要重新配对。'
  if (s.Projectless)
    detail += '\n已有及新增的无项目会话将同步给机主设备，不额外开放文件工具或终端。'
  if (s.Sync)
    detail +=
      '\n启用后，Codex 桌面版新增的本地项目会自动共享给机主。已有的未选项目保持私密。已开启跟随 Codex 的机主设备也将获得对应的 Antigravity 权限。'
  if (s.Energy === 'always') detail += '\nCodex 任务期间使用电池也会阻止自动睡眠，可能增加耗电。'
  if (migrate) detail += '\n将停止并禁用本账号旧版 ThreadKite 计划任务，保留配对数据库。'
  void ask(migrate ? '接管旧版配置？' : '确认共享范围', detail, '确认并启动', async () => {
    awaitingPair.value = false
    const before = hideCount
    await api().Save(s, migrate)
    resetPending = true
    awaitingPair.value = first && before === hideCount && !document.hidden
    search.value = ''
    projectFilter.value = '全部'
  })
}
function openCodex(mode: 'cli' | 'desktop') {
  void task(async () => {
    notice.value = await api().OpenCodex(mode)
  })
}
function syncChanged(event: Event) {
  available.value = undefined
  if ((event.target as HTMLInputElement).checked) discover(true)
}
function discover(countOnly = false) {
  void task(async () => {
    available.value = undefined
    available.value = await api().Discover()
    if (countOnly) return
    const paths = unselected.value
    if (!paths.length) {
      notice.value = '没有可添加的 Codex 本地项目。也可以手动添加文件夹。'
      return
    }
    choices.value = paths
    await nextTick()
    dialog.value?.showModal()
  })
}
function addChecked() {
  projectFilter.value = '全部'
  draft.value.Folders.push(...checked.value)
  search.value = ''
  dismiss()
}
function add() {
  void task(async () => {
    const path = await api().ChooseFolder()
    if (!path) return
    if (draft.value.Folders.some((p) => p.toLowerCase() === path.toLowerCase()))
      throw Error('已添加该文件夹。')
    pinFolder(path)
  })
}
function pinFolder(path: string) {
  projectFilter.value = '全部'
  draft.value.Folders.push(path)
  search.value = ''
}
function main(path: string) {
  draft.value.Folders = [path, ...draft.value.Folders.filter((p) => p !== path)]
}
function remove(path: string) {
  draft.value.Folders = draft.value.Folders.filter((p) => p !== path)
}
function site() {
  void task(async () => {
    const host = await api().ChooseSite()
    if (host) {
      draft.value.Network = 'file'
      draft.value.SiteHost = host
    }
  })
}
async function changeLogin(event: Event) {
  const box = event.currentTarget as HTMLInputElement
  const enabled = box.checked
  await task(() => api().Login(enabled))
  box.checked = !!state.value?.Login
}
function cancelInvite(id: string) {
  void api()
    .CancelPair(id)
    .catch(() => {
      issue.value = '无法确认二维码已失效。请勿转发，五分钟内留意设备列表。'
    })
}
function startPair() {
  awaitingPair.value = false
  void task(showPair)
}
async function showPair() {
  const before = hideCount
  const invite = await api().Pair()
  if (document.hidden || before !== hideCount) return cancelInvite(invite.ID)
  pairCopied.value = false
  pairError.value = ''
  pair.value = invite
  const expires = Date.now() + 300000
  secondsLeft.value = 300
  await nextTick()
  if (pair.value?.ID !== invite.ID) return
  dialog.value?.showModal()
  timer = window.setInterval(() => {
    secondsLeft.value = Math.max(0, Math.ceil((expires - Date.now()) / 1000))
    if (!secondsLeft.value) {
      dismiss()
      notice.value = '二维码已过期，请重新点击「配对手机」。'
    }
  }, 1000)
}
async function copyPairLink() {
  const id = pair.value?.ID
  if (!id || copyingPair.value) return
  copyingPair.value = true
  pairCopied.value = false
  pairError.value = ''
  try {
    await api().CopyPairLink(id)
    if (pair.value?.ID === id) pairCopied.value = true
  } catch {
    if (pair.value?.ID === id) pairError.value = '复制失败，请检查剪贴板权限或重新配对。'
  } finally {
    copyingPair.value = false
  }
}
async function exportCert() {
  if (busy.value) return
  busy.value = true
  try {
    await api().ExportCertificate()
  } catch (e) {
    pairError.value = String(e)
  } finally {
    busy.value = false
  }
}
function networkGuide() {
  const lan = state.value?.Running && state.value.Settings.Network === 'lan'
  void ask(
    '免服务器连接向导',
    '让手机和电脑接入同一 Wi-Fi，或接入可访问这台电脑局域网地址的 VPN。不要将局域网端口暴露到公网。\n\n选择局域网并启用手机入口。首次使用请先导出公开证书，在手机上核对指纹并信任，再用浏览器扫码。无法访问时请检查访客网络隔离、防火墙和休眠状态。',
    lan ? '显示配对码' : '返回连接设置',
    async () => {
      if (lan) await showPair()
    },
  )
}
function authorize() {
  const d = device.value,
    p = root.value,
    m = mode.value
  const scope = p === '*' ? '全部共享项目 · 跟随 Codex' : p
  let info = scope + '\n设备  ' + d + '\n\n' + explain.value
  if (p === '*') info += '\n包括现在和今后共享的所有项目，单独设置优先。移出共享清单后自动失效。'
  if (m !== 'create') info += '\n自动补齐缺失的 .agents/hooks.json，跳过有冲突的项目。'
  if (m !== 'create' && m !== 'off')
    info += p === '*' ? '\n自动同步已有主会话及历史消息。' : '\n仅登记以后打开或继续的项目主会话。'
  if (reviewing.value)
    info +=
      '\n包括电脑发起的项目主会话。设备能查看可能含敏感信息的完整工具参数，正常等待约 50 秒后无人应答会拒绝本次调用。停止在模型调用前后生效。'
  if (activeRule.value && activeRule.value.Mode !== m) info += '\n更换模式会重建会话列表。'
  void ask('确认 Antigravity 权限', info, '确认授权', async () => {
    notice.value = await api().Gravity(p, d, m)
  })
}
function revoke(r: Rule) {
  void ask(
    r.Mode === 'off' ? '取消排除？' : '撤销项目授权？',
    (r.Root === '*' ? '全部共享项目' : r.Root) +
      '\n设备  ' +
      r.Device +
      (r.Mode === 'off'
        ? '\n该项目可再次跟随 Codex 自动授权。'
        : r.Root === '*'
          ? '\n停止自动授权。单独设置的项目和会话不变。'
          : '\n撤销项目规则。已开启自动授权时会排除此项目。单会话和项目 Hooks 保留。'),
    r.Mode === 'off' ? '取消排除' : '撤销授权',
    async () => {
      notice.value = await api().Gravity(r.Root, r.Device, r.Mode === 'off' ? 'follow' : 'off')
    },
  )
}
function ruleMode(m: string) {
  if (m === 'off') return '已排除'
  return modes.find((a) => a[0] === m)?.[1] || m
}
const channelNotice = '撤销配对不会停发独立通知渠道。如需停发，请先在机主手机的「设备与通知」中暂停或删除渠道。'
function resetDevices() {
  void ask(
    '撤销全部设备？',
    '当前共享范围内的设备和未使用的邀请都将失效。设备需要重新扫码并重新授权 Antigravity。\n' + channelNotice,
    '确认撤销全部',
    async () => {
      awaitingPair.value = false
      await api().RevokeAll()
      notice.value = '已撤销当前共享范围内的配对和邀请。'
    },
  )
}
function unpair(id: string, name: string) {
  void ask(
    '撤销设备配对？',
    name + '\n' + id + '\n该设备将失去访问权限，同时清除它的 Antigravity 项目授权。\n' + channelNotice,
    '撤销配对',
    () => api().Revoke(id),
  )
}
</script>
<template>
  <div class="layout">
    <aside>
      <div class="brand"><img :src="logo" alt="" />ThreadKite</div>
      <div class="identity">
        <strong role="status" :class="{ online }">{{ title }}</strong>
        <span>{{ state?.Address?.replace('https://', '') || 'Windows · 本机主机' }}</span>
      </div>
      <p v-if="state && !state.Configured" class="intro">
        选择要共享的项目，确认后用手机扫码配对。
      </p>
      <div v-else-if="state?.Managed" class="left-actions">
        <button
          class="primary"
          :disabled="!state?.Running || state.RelayPending || busy"
          @click="startPair"
        >
          <QrCode />配对手机
        </button>
        <button
          :disabled="!state?.Managed || busy"
          @click="toggle(!state?.Running && !state?.Starting)"
        >
          <template v-if="state?.Running || state?.Starting"><Pause />暂停手机入口</template
          ><template v-else><Play />启动手机入口</template>
        </button>
      </div>
      <nav aria-label="客户端设置">
        <template v-for="t in tabs" :key="t.id">
          <small v-if="t.group">{{ t.group }}</small>
          <button
            :class="t.id"
            :aria-current="tab === t.id ? 'page' : undefined"
            @click="select(t.id)"
          >
            <component :is="t.icon" />{{ t.label }}
          </button>
        </template>
      </nav>
    </aside>
    <main>
      <div class="body" :key="tab">
        <button
          class="refresh sub"
          title="刷新状态"
          aria-label="刷新状态"
          :disabled="busy"
          @click="task(async () => {})"
        >
          <RefreshCw />
        </button>

        <div v-if="issue || state?.Problem" class="alert" role="alert">
          {{ issue || state?.Problem }}
        </div>
        <div v-if="state?.RelayPending" class="alert" role="status">
          中继尚未连通，正在自动重试。请检查网络和站点配置。
        </div>
        <div v-if="notice" class="notice" role="status">{{ notice }}</div>
        <div v-if="state && !state.Codex" class="alert">
          未找到可用的 Codex CLI。请在当前 Windows 账号下安装并登录
          Codex。若安装后仍未识别，请从托盘退出并重新打开 ThreadKite。
          <div class="launch setup-actions">
            <button :disabled="busy" @click="api().OpenCodexGuide()">查看官方安装指南</button>
            <button :disabled="busy" @click="task(() => api().RetryCodex())">
              <RefreshCw />重新检测
            </button>
          </div>
        </div>
        <section v-if="state && tab === 'projects'" class="projects">
          <header class="project-heading">
            <h1 id="projects">共享项目</h1>
            <span>固定 {{ draft.Folders.length }} · 自动同步 {{ synced.length }}</span>
            <button :disabled="busy || draft.Folders.length >= 256" @click="discover()">
              从 Codex 选择
            </button>
            <button :disabled="busy || draft.Folders.length >= 256" @click="add">
              <FolderPlus />添加文件夹
            </button>
          </header>
          <div class="filters">
            <div class="segments" role="group" aria-label="项目范围">
              <button
                v-for="item in ['全部', '固定', '自动同步']"
                :key="item"
                :aria-pressed="projectFilter === item"
                @click="projectFilter = item"
              >
                {{ item }}
              </button>
            </div>
            <label class="search"
              ><Search /><input
                ref="searchInput"
                v-model="search"
                type="search"
                aria-label="搜索项目"
                placeholder="搜索项目名称或路径"
            /></label>
          </div>
          <div class="list folders">
            <div v-for="{ path, auto } in folders" :key="path" class="row">
              <Folder class="folder" />
              <div class="path" :title="path">
                <b>{{ pretty(path) }}</b><small>{{ path }}</small>
              </div>
              <template v-if="auto">
                <small class="tag">自动同步 · 仅机主</small>
                <button
                  :disabled="busy || draft.Folders.length >= 256"
                  :aria-label="'固定 ' + path"
                  @click="pinFolder(path)"
                >
                  固定
                </button>
              </template>
              <small v-else-if="path === draft.Folders[0]" class="tag">主项目</small>
              <button
                v-else
                class="sub"
                :title="'设为主项目 ' + path"
                :aria-label="'设为主项目 ' + path"
                :disabled="busy"
                @click="main(path)"
              >
                <ArrowUp />
              </button>
              <button
                class="sub"
                v-if="!auto"
                :disabled="busy"
                :aria-label="'移除 ' + path"
                title="移除项目"
                @click="remove(path)"
              >
                <X />
              </button>
            </div>
            <div v-if="!folders.length" class="empty">
              {{
                search
                  ? '没有匹配的项目'
                  : projectFilter === '自动同步'
                    ? '暂无自动同步项目'
                    : '从 Codex 选择项目，或添加一个本地文件夹。'
              }}
            </div>
          </div>
          <p>只有主项目可供已授权的协作者访问，其他项目仅机主可见。</p>
          <label class="autosync"
            ><input type="checkbox" v-model="draft.Sync" :disabled="busy" @change="syncChanged" />自动同步 Codex
            此后新增的本地项目（仅机主）</label
          >
          <p v-if="draft.Sync" role="status">
            已有项目需手动勾选，未选择的目录保持私密。
            <button v-if="unselected.length" :disabled="busy || draft.Folders.length >= 256" @click="discover()">
              选择已有项目（{{ unselected.length }}）
            </button>
            <span v-else-if="available">未发现其他可选的本机目录。</span>
            <span v-else>可点「从 Codex 选择」查看。</span>
          </p>
          <label class="autosync">
            <input type="checkbox" v-model="draft.Projectless" :disabled="busy" />
            同步已有及新增的无项目会话（仅机主）
          </label>
          <p v-if="draft.Projectless">按 Codex 会话 ID 同步，无需添加工作目录。该分组不提供文件工具或终端。</p>
          <p class="alert" v-if="state.SyncIssue">
            无法读取 Codex 项目索引，已暂停自动共享。固定目录仍可用，请检查当前 Windows 账号和 Codex 主目录。
          </p>
          <p v-if="projectFilter === '自动同步'">
            在 Codex 移除项目或关闭同步后，对应的自动授权也会收回。
          </p>
          <button v-if="!state.Configured" class="sub first-network" @click="select('network')">
            <Wifi />{{ draft.Network === 'lan' ? '局域网 · 同一 Wi-Fi' : '跨网访问' }} ·
            更改连接方式
          </button>
        </section>
        <section v-else-if="state && tab === 'network'">
          <header><h1>连接与网络</h1></header>
          <div class="form">
            <label for="network">连接方式</label>
            <div class="inline">
              <select v-model="draft.Network" :disabled="busy" id="network">
                <option value="lan">局域网 · 同一 Wi-Fi</option>
                <option v-if="state.SavedSite" value="saved">跨网 · {{ state.SavedSite }}</option>
                <option v-if="draft.SiteHost" value="file">
                  跨网 · {{ draft.SiteHost }}（待保存）
                </option>
              </select>
              <button :disabled="busy" @click="site"><FileUp />导入站点</button>
            </div>
            <label for="ports">预览端口</label
            ><input
              id="ports"
              v-model="draft.Ports"
              :disabled="busy"
              placeholder="可选，例如 5173,8080"
            />
          </div>
          <p v-if="draft.Network === 'file'">请核对站点 https://{{ draft.SiteHost }}，保存时才会切换。</p>
          <p v-else>同一 Wi-Fi 下可使用局域网。跨网访问可导入 .threadline 站点文件。</p>
          <p>自动查找当前账号在项目内启动的服务。找不到时可手填端口。更改站点或手动端口后，手机可能需要重新配对。</p>
          <div class="group">
            <h2>当前入口</h2>
            <p>{{ state.Address || '启动手机入口后可查看地址。' }}</p>
            <p v-if="!draft.Shared">独立模式能查看本地历史。接续未载入的原会话需启用共享服务，切换后请重新配对。</p>
          <div class="launch">
              <button :disabled="!state.Configured || busy" @click="diagnose">
                <Stethoscope />连接诊断
              </button>
              <button :disabled="busy" @click="networkGuide">免服务器连接向导</button>
              <button v-if="state.Running && state.Settings.Network === 'lan'" :disabled="busy"
                @click="task(() => api().ExportCertificate())">导出公开证书</button>
              <button v-if="state.Address" :disabled="busy" @click="copyAddress">
                <Copy />复制地址
              </button>
            </div>
          </div>
        </section>
        <section v-else-if="state && tab === 'settings'">
          <header><h1>通用设置</h1></header>
          <h2>启动与电源</h2>
          <label class="autosync"
            ><input
              type="checkbox"
              :disabled="!state.Managed || busy"
              :checked="state.Login"
              @change="changeLogin"
            />登录 Windows 后启动</label
          >
          <p v-if="!state.Managed">先保存并启动手机入口，再设置登录启动。</p>
          <div class="form">
            <label for="energy">任务防休眠</label>
            <select v-model="draft.Energy" :disabled="busy" id="energy">
              <option value="off">关闭</option>
              <option value="ac">仅接通电源时</option>
              <option value="always">包括使用电池时</option>
            </select>
          </div>
          <p>只在已接入的 Codex 任务运行或等待审批时保持唤醒，屏幕仍可关闭。</p>
          <h2>通知</h2>
          <div class="form">
            <label for="contact">Web Push 联系邮箱</label>
            <input id="contact" type="email" v-model="draft.Contact" :disabled="busy" maxlength="254"
              autocomplete="off" placeholder="留空关闭 Web Push" />
          </div>
          <p>保存后生效，邮箱会提供给推送服务。清空邮箱不影响安卓后台和独立通知渠道。</p>
          <p>钉钉等渠道由机主在手机「设备与通知」中管理。撤销配对不会停发。</p>
          <div class="group">
            <h2>后台运行</h2>
            <p>关闭窗口后仍可在托盘操作。退出将停止手机入口和终端，断开通过本程序连接的桌面版。</p>
            <button
              @click="
                ask('退出 ThreadKite？', '请先保存工作并确认手机任务已结束。', '退出', () =>
                  api().Exit(),
                )
              "
            >
              <LogOut />退出客户端
            </button>
          </div>
        </section>
        <section v-else-if="state && tab === 'gravity'">
          <header>
            <h1>Antigravity App</h1>
            <span :class="{ good: state.Gravity.Online }">{{
              state.Gravity.Online
                ? '自动化已连接'
                : state.Gravity.Configured
                  ? '自动化未连接'
                  : '尚未配置'
            }}</span>
          </header>
          <p>
            用户级 Hook{{ state.Gravity.UserHook ? '已配置' : '未配置' }}。授权后，在 Antigravity
            App 的「自动化」中开启 ThreadKite，跟随 Codex 并开启发现后会自动同步历史。
          </p>
          <div class="form">
            <label for="project">授权范围</label>
            <select id="project" v-model="root">
              <option value="*">全部共享项目 · 跟随 Codex 自动授权</option>
              <option v-for="p in state.Settings.Folders" :key="p" :value="p">{{ p }}</option>
            </select>
            <label for="device">机主设备</label>
            <select id="device" v-model="device">
              <option v-if="!owners.length" value="">请先启动并配对机主设备</option>
              <option v-for="d in owners" :value="d.id" :key="d.id">
                {{ d.name }} · {{ d.id.slice(-8) }}
              </option>
            </select>
            <label for="mode">项目权限</label>
            <select id="mode" v-model="mode">
              <option v-for="m in modes" :key="m[0]" :value="m[0]">{{ m[1] }}</option>
            </select>
          </div>
          <p class="explain">
            {{ explain }}
            <template v-if="reviewing">工具执行前等待审批，停止在模型调用前后生效。</template>
          </p>
          <header>
            <h2>项目授权</h2>
            <button
              class="primary"
              :disabled="busy || !device || !root || !state.Running"
              @click="authorize"
            >
              <ShieldCheck />{{ activeRule ? '更新授权' : '添加授权' }}
            </button>
          </header>
          <div v-if="state.Gravity.Rules.length" class="list">
            <div v-for="r in state.Gravity.Rules" :key="r.Device + r.Root" class="row">
              <Folder class="folder" />
              <div class="path" :title="r.Root === '*' ? '跟随 Codex 自动授权' : r.Root">
                <b
                  >{{
                    r.Root === '*'
                      ? '跟随 Codex · 自动授权 ' +
                        (r.Projects ?? 0) +
                        ' 个项目 · ' +
                        (r.Workspaces ?? 0) +
                        ' 个可新建'
                      : pretty(r.Root)
                  }}
                  · {{ r.Device.slice(-8) }}</b
                ><small>{{ ruleMode(r.Mode) }} · {{ r.Sessions }} 条会话</small>
                <small v-if="r.Skipped?.length"
                  >请检查目录权限和 Hooks，未同步 {{ r.Skipped.join('、') }}</small
                >
              </div>
              <button :disabled="busy" @click="revoke(r)">
                {{ r.Mode === 'off' ? '取消排除' : '撤销' }}
              </button>
            </div>
          </div>
          <p v-else>尚未授权任何项目。配对本身不会开放 Gemini 对话。</p>
        </section>
        <section v-else-if="state && tab === 'codex'" class="access">
          <header>
            <h1>Codex 共享</h1>
            <span :class="{ good: sharing }">{{
              sharing ? '共享服务已连接' : state.Running ? '独立模式' : '未连接'
            }}</span>
          </header>
          <label class="autosync">
            <input type="checkbox" v-model="draft.Shared" :disabled="busy" />
            连接 Codex 共享服务
          </label>
          <p>
            保存后复用或启动官方本地服务。电脑和手机可在同一会话中接续、审批和中断任务。已在独立窗口运行的任务不会迁移。
          </p>
          <div class="launch">
            <button :disabled="busy || !sharing || dirty" @click="openCodex('cli')">
              <Terminal />打开共享 CLI
            </button>
            <button
              :disabled="busy || !sharing || dirty || state.DesktopConnected"
              @click="openCodex('desktop')"
            >
              打开共享桌面版
            </button>
            <span :class="{ good: state.DesktopConnected }" role="status">{{
              state.DesktopConnected ? '桌面版已连接' : '桌面版未连接'
            }}</span>
          </div>
          <p>
            桌面版为实验功能。请先保存工作并退出原窗口。若 Microsoft Store 版无法连接，可使用共享
            CLI。
          </p>
          <header>
            <h2>PowerShell 终端</h2>
            <span>{{
              state.Running && state.Settings.Terminal ? '仅机主设备可用' : '未开放'
            }}</span>
          </header>
          <label class="autosync">
            <input
              type="checkbox"
              v-model="draft.Terminal"
              :disabled="busy || (!state.TerminalAvailable && !draft.Terminal)"
            />
            允许机主设备使用完整终端
          </label>
          <p v-if="!state.TerminalAvailable" class="alert">
            需要 Windows 10 1809 或更高版本的 ConPTY 和 Windows PowerShell。
          </p>
          <p>
            命令以当前 Windows 账号运行，可读写项目外的文件。每台机主设备独立使用，10
            分钟无输入后关闭。
          </p>
          <div v-if="rightsChanged" class="alert" role="status">更改生效后需要重新配对手机。</div>
        </section>
        <section v-else-if="state">
          <header>
            <h1>设备管理</h1>
            <span>{{ state.Devices.length }} 台</span>
          </header>
          <p v-if="!state.Running">启动手机入口后，可查看当前配对范围内的设备。</p>
          <p v-else-if="!state.Devices.length">
            点击「配对手机」生成一次性二维码，配对完成后会自动更新列表。
          </p>
          <div class="list" v-else>
            <div v-for="d in state.Devices" :key="d.id" class="row">
              <Smartphone />
              <div class="path">
                <b
                  >{{ d.name }} ·
                  {{ d.role === 'owner' ? '机主' : d.role === 'operator' ? '协作者' : '只读' }}</b
                ><small :title="d.id"
                  >{{ d.id.slice(-8)
                  }}{{
                    d.issued
                      ? ' · ' + new Date(d.issued * 1000).toLocaleString('zh-CN') + ' 配对'
                      : ''
                  }}</small
                >
              </div>
              <button :disabled="busy" @click="unpair(d.id, d.name)">撤销配对</button>
            </div>
          </div>
          <p>机主设备可查看共享目录、发送消息和管理其他设备。仅与可信设备配对。</p>
          <button v-if="state.Running" :disabled="busy" @click="resetDevices">撤销全部配对…</button>
        </section>
      </div>
      <footer>
        <span v-if="busy">正在处理…</span>
        <span v-else-if="awaitingPair">入口就绪后将显示配对码。</span>
        <span v-else-if="!state">正在读取设置…</span>
        <span v-else-if="!draft.Folders.length">请先在「共享项目」添加文件夹。</span>
        <span v-else-if="legacy">确认接管后将停用旧登录任务。</span>
        <span v-else-if="!state.Configured">{{
          draft.Network === 'lan' ? '局域网 · 同一 Wi-Fi' : '跨网访问'
        }}</span>
        <span v-else-if="dirty">更改尚未保存</span>
        <span v-else>关闭窗口后，客户端在系统托盘运行。</span>
        <template v-if="state">
          <button v-if="dirty" class="sub" :disabled="busy" @click="resetDraft(state)">还原</button>
          <button
            ref="submit"
            class="primary"
            :disabled="
              busy ||
              !draft.Folders.length ||
              !state.Codex ||
              (!dirty && state.Managed) ||
              (draft.Terminal && !state.TerminalAvailable)
            "
            @click="save"
          >
            {{ legacy ? '接管并启动' : state.Managed ? '保存更改' : '一键启用并配对' }}
          </button>
        </template>
      </footer>
    </main>
  </div>
  <dialog ref="dialog" @cancel.prevent="dismiss" aria-labelledby="dialog-title">
    <template v-if="choices">
      <h2 id="dialog-title">选择 Codex 项目</h2>
      <p>勾选要加入共享列表的本机文件夹。保存设置后生效。</p>
      <div class="choose-list">
        <label v-for="path in choices" :key="path">
          <input
            type="checkbox"
            v-model="checked"
            :value="path"
            :disabled="draft.Folders.length + checked.length >= 256 && !checked.includes(path)"
          />
          <span>{{ path }}</span>
        </label>
      </div>
      <div class="actions">
        <button autofocus @click="dismiss">取消</button>
        <button class="primary" :disabled="!checked.length" @click="addChecked">
          添加所选项目（{{ checked.length }}）
        </button>
      </div>
    </template>
    <template v-else-if="confirm">
      <h2 id="dialog-title">{{ confirm.title }}</h2>
      <p class="detail">{{ confirm.detail }}</p>
      <div class="actions">
        <button autofocus @click="dismiss">取消</button
        ><button class="primary" @click="accept">{{ confirm.action }}</button>
      </div>
    </template>
    <template v-else-if="pair">
      <h2 id="dialog-title">扫码配对手机</h2>
      <img class="qr" :src="pair.Image" alt="五分钟内仅可使用一次的机主配对二维码" />
      <p>
        剩余 {{ Math.floor(secondsLeft / 60) }}:{{ String(secondsLeft % 60).padStart(2, '0') }} ·
        二维码和链接共用一次邀请，请勿转发。关闭后未使用的码将失效，链接也会失效。
      </p>
      <template v-if="pair.Fingerprint"
        ><p>首次使用请先导出公开证书，在手机核对 SHA-256 指纹并信任，再扫码或打开链接。</p>
        <code>{{ pair.Fingerprint }}</code></template
      >
      <p role="status" v-if="pairCopied">已复制配对链接，请保持此窗口打开，直至手机配对完成。</p>
      <p role="alert" v-if="pairError">{{ pairError }}</p>
      <div class="actions">
        <button v-if="pair.Fingerprint" :disabled="busy" @click="exportCert">
          <Download />导出公开证书
        </button>
        <button :disabled="busy || copyingPair" @click="copyPairLink">
          <Copy />复制配对链接
        </button>
        <button class="primary" @click="dismiss">关闭二维码</button>
      </div>
    </template>
  </dialog>
</template>
