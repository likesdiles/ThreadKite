<script setup lang="ts">
import { computed, ref, onMounted, nextTick } from 'vue'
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
  Check,
  ArrowUp,
  FileUp,
  Download,
  Wifi,
  Terminal,
  ChevronRight,
} from '@lucide/vue'
import { native, type Pairing, type Rule, type Settings, type State } from './native'

const logo = '/icon-192.png'
const tabs = ['共享项目', 'Antigravity', '配对设备', 'Codex 与终端']
const modes = [
  ['read', '仅查看对话', '查看项目里打开或继续的主会话及以往消息。'],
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
  Energy: 'off',
  Folders: [],
  Ports: '',
  Network: 'lan',
  SiteFile: '',
})
const tab = ref(0)
const search = ref('')
const busy = ref(false)
const issue = ref('')
const notice = ref('')
const mode = ref('read')
const root = ref('')
const device = ref('')
const dialog = ref<HTMLDialogElement>()
const confirm = ref<{ title: string; detail: string; action: string; run: () => Promise<void> }>()
const choices = ref<string[]>()
const checked = ref<string[]>([])
const pair = ref<Pairing>()
const pairError = ref('')
let timer: number | undefined
let generation = 0
const folders = computed(() =>
  draft.value.Folders.filter((p) => p.toLowerCase().includes(search.value.trim().toLowerCase())),
)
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
  draft.value = { ...s.Settings, Folders: s.Settings.Folders.slice() }
}
async function refresh(reset = false) {
  const n = ++generation
  try {
    const s = await api().State()
    if (n !== generation) return
    if (reset || !state.value) resetDraft(s)
    state.value = s
    if (!s.Settings.Folders.includes(root.value)) root.value = s.Settings.Folders[0] || ''
    if (!owners.value.some((d) => d.id === device.value)) device.value = owners.value[0]?.id || ''
    if ((!s.Running || s.RelayPending) && pair.value) dismiss()
  } catch (e) {
    if (n === generation) issue.value = String(e)
  }
}
onMounted(() => {
  void refresh(true)
  native.runtime?.EventsOn('desktop:changed', () => void refresh())
  native.runtime?.EventsOn('desktop:gravity', () => select(1))
  document.addEventListener('visibilitychange', () => {
    if (document.hidden && pair.value) dismiss()
  })
})
function select(i: number) {
  tab.value = i
  issue.value = ''
  notice.value = ''
  if (i !== 0) void refresh()
}
async function task(run: () => Promise<void>, reset = false) {
  if (busy.value) return
  issue.value = notice.value = ''
  busy.value = true
  try {
    await run()
    await refresh(reset)
  } catch (e) {
    issue.value = String(e)
  } finally {
    busy.value = false
  }
}
function dismiss() {
  clearTimeout(timer)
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
  let detail = s.Folders.join('\n') + '\n\n主项目可供已授权的协作者访问，其他项目仅机主可见。'
  if (s.Shared) detail += '\n将连接或启动 Codex 官方本地共享服务。独立窗口中的任务不会迁移。'
  if (s.Terminal)
    detail +=
      '\n完整终端将允许机主设备以当前 Windows 账号执行 PowerShell 命令，能读写项目外的文件。'
  if (rightsChanged.value)
    detail +=
      '\n切换共享或终端权限后，原二维码和配对不再有效。请重新配对并按需重新授权 Antigravity。'
  if (state.value?.Configured)
    detail += '\n保存会重启手机入口并结束已有终端。主项目、站点或预览端口变更时需要重新配对。'
  if (s.Sync)
    detail +=
      '\n启用后，Codex 桌面版新增的本地项目会自动共享给机主。已有的未选项目保持私密。Antigravity 仍需另行授权。'
  if (s.Energy === 'always') detail += '\nCodex 任务期间使用电池也会阻止自动睡眠，可能增加耗电。'
  if (migrate) detail += '\n将停止并禁用本账号旧版 ThreadKite 计划任务，保留配对数据库。'
  void ask(migrate ? '接管旧版配置？' : '确认共享范围', detail, '确认并启动', async () => {
    await api().Save(s, migrate)
    await refresh(true)
    search.value = ''
  })
}
function openCodex(mode: 'cli' | 'desktop') {
  void task(async () => {
    notice.value = await api().OpenCodex(mode)
  })
}
function discover() {
  void task(async () => {
    const fixed = new Set(draft.value.Folders.map((p) => p.toLowerCase()))
    const paths = (await api().Discover()).filter((p) => !fixed.has(p.toLowerCase()))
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
    draft.value.Folders.push(path)
    search.value = ''
  })
}
function main(path: string) {
  draft.value.Folders = [path, ...draft.value.Folders.filter((p) => p !== path)]
}
function remove(path: string) {
  draft.value.Folders = draft.value.Folders.filter((p) => p !== path)
}
function site() {
  void task(async () => {
    const path = await api().ChooseSite()
    if (path) {
      draft.value.Network = 'file'
      draft.value.SiteFile = path
    }
  })
}
async function changeLogin(event: Event) {
  const box = event.currentTarget as HTMLInputElement
  const enabled = box.checked
  await task(() => api().Login(enabled))
  box.checked = !!state.value?.Login
}
function finishPair() {
  dismiss()
  void refresh()
}
function startPair() {
  void task(async () => {
    pair.value = await api().Pair()
    await nextTick()
    dialog.value?.showModal()
    timer = window.setTimeout(dismiss, 300000)
  })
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
function authorize() {
  const d = device.value,
    p = root.value,
    m = mode.value
  let info = p + '\n设备  ' + d + '\n\n' + explain.value
  if (reviewing.value)
    info +=
      '\n包括电脑发起的项目主会话。设备能查看可能含敏感信息的完整工具参数，正常等待约 50 秒后无人应答会拒绝本次调用。停止在模型调用前后生效。'
  if (activeRule.value && activeRule.value.Mode !== m)
    info += '\n更换模式会重建会话列表，需在电脑重新打开项目对话。'
  void ask('确认 Antigravity 权限', info, '确认授权', async () => {
    notice.value = await api().Gravity(p, d, m)
  })
}
function revoke(r: Rule) {
  void ask(
    '撤销项目授权？',
    r.Root + '\n设备  ' + r.Device + '\n只撤销该条项目规则。保留手动指定的单会话和项目 Hooks。',
    '撤销授权',
    async () => {
      notice.value = await api().Gravity(r.Root, r.Device, 'off')
    },
  )
}
function ruleMode(m: string) {
  return modes.find((a) => a[0] === m)?.[1] || m
}
function unpair(id: string, name: string) {
  void ask(
    '撤销设备配对？',
    name + '\n' + id + '\n该设备将失去访问权限，同时清除它的 Antigravity 项目授权。',
    '撤销配对',
    () => api().Revoke(id),
  )
}
</script>
<template>
  <div class="layout">
    <aside>
      <div class="brand"><img :src="logo" alt="" />ThreadKite</div>
      <svg class="devices" viewBox="0 0 205 146" fill="none" aria-hidden="true">
        <circle cx="98" cy="72" r="68" fill="#e4e7fc" />
        <g stroke="#28304a" stroke-width="3.5" stroke-linejoin="round">
          <rect x="15" y="24" width="145" height="93" rx="9" fill="white" />
          <rect x="22" y="31" width="131" height="77" rx="4" stroke="none" fill="#f0f2ff" />
          <path d="M5 117h165l-5 7H10Z" fill="white" />
          <path d="M65 117h39" stroke-linecap="round" />
          <rect x="135" y="45" width="55" height="91" rx="10" fill="white" />
          <path d="M155 52h15m-16 77h17" stroke-linecap="round" />
        </g>
        <g stroke="#4944dc" stroke-width="3" stroke-linecap="round" stroke-linejoin="round">
          <rect x="43" y="46" width="51" height="42" rx="6" />
          <path d="m53 57 8 7-8 7m12 0h12" />
          <path d="M103 70h23" stroke-dasharray="2 7" />
        </g>
        <circle
          cx="162"
          cy="90"
          r="15"
          :fill="state?.Running && !state.RelayPending ? '#15845f' : '#534deb'"
        />
        <path
          v-if="state?.Running && !state.RelayPending"
          d="m155 90 5 5 9-10"
          stroke="white"
          stroke-linejoin="round"
          stroke-linecap="round"
          stroke-width="3"
        />
        <g v-else transform="translate(152,80)" color="white"><Wifi :size="20" /></g>
      </svg>
      <div class="identity">
        <strong role="status">{{ title }}</strong>
        <span>{{ state?.Address?.replace('https://', '') || 'Windows · 本机主机' }}</span>
      </div>
      <div class="left-actions">
        <button
          class="primary"
          :disabled="!state?.Running || state.RelayPending || busy"
          @click="startPair"
        >
          <QrCode />配对手机
        </button>
        <button
          :disabled="!state?.Managed || busy"
          @click="task(() => api().Enable(!state?.Running && !state?.Starting))"
        >
          <template v-if="state?.Running || state?.Starting"><Pause />暂停手机入口</template
          ><template v-else><Play />启动手机入口</template>
        </button>
      </div>
      <div class="minor">
        <label
          ><input
            type="checkbox"
            :disabled="!state?.Managed || busy"
            :checked="state?.Login"
            @change="changeLogin"
          />登录 Windows 后启动</label
        >
        <button
          :disabled="!state?.Configured || busy"
          @click="
            task(async () => {
              notice = await api().Diagnose()
            })
          "
        >
          <Stethoscope />连接诊断
        </button>
        <button
          @click="
            ask(
              '退出 ThreadKite？',
              '退出将停止手机入口和终端，并断开经本程序连接的桌面版。关闭窗口可保留托盘运行。',
              '退出',
              () => api().Exit(),
            )
          "
        >
          <LogOut />退出客户端
        </button>
      </div>
    </aside>
    <main>
      <nav aria-label="客户端设置">
        <button
          v-for="(t, i) in tabs"
          :key="t"
          :aria-current="tab === i ? 'page' : undefined"
          @click="select(i)"
        >
          {{ t }}
        </button>
        <button
          class="refresh"
          title="刷新状态"
          aria-label="刷新状态"
          :disabled="busy"
          @click="task(async () => {})"
        >
          <RefreshCw />
        </button>
      </nav>
      <div class="body">
        <div v-if="issue || state?.Problem" class="alert" role="alert">
          {{ issue || state?.Problem }}
        </div>
        <div v-if="state?.RelayPending" class="alert" role="status">
          中继尚未连通，正在自动重试。请检查网络和站点配置。
        </div>
        <div v-if="notice" class="notice" role="status">{{ notice }}</div>
        <div v-if="state && !state.Codex" class="alert">
          未找到 Codex CLI。请先安装并登录，再重新打开客户端。
        </div>
        <section v-if="state && tab === 0" class="projects">
          <header class="project-heading">
            <h1>共享项目</h1>
            <span>{{ draft.Folders.length }} / 256</span>
            <button :disabled="busy || draft.Folders.length >= 256" @click="discover">
              从 Codex 选择
            </button>
            <button :disabled="busy || draft.Folders.length >= 256" @click="add">
              <FolderPlus />添加文件夹
            </button>
          </header>
          <label class="search"
            ><Search /><input
              v-model="search"
              type="search"
              aria-label="搜索项目"
              placeholder="搜索项目名称或路径"
          /></label>
          <div class="list folders">
            <div v-for="path in folders" :key="path" class="row">
              <Folder class="folder" />
              <div class="path" :title="path">
                <b>{{ pretty(path) }}</b><small>{{ path }}</small>
              </div>
              <small v-if="path === draft.Folders[0]" class="tag">主项目</small>
              <button
                v-else
                class="sub"
                :title="'设为主项目 ' + path"
                :aria-label="'设为主项目 ' + path"
                @click="main(path)"
              >
                <ArrowUp />
              </button>
              <button
                class="sub"
                :aria-label="'移除 ' + path"
                title="移除项目"
                @click="remove(path)"
              >
                <X />
              </button>
            </div>
            <div v-if="!folders.length" class="empty">
              {{ draft.Folders.length ? '没有匹配的项目' : '添加一个本地项目，即可开始配置。' }}
            </div>
          </div>
          <p>主项目沿用原有配对范围，新增目录仅机主设备可见。</p>
          <label class="autosync"
            ><input type="checkbox" v-model="draft.Sync" />自动同步 Codex
            此后新增的本地项目（仅机主）</label
          >
          <p class="alert" v-if="state.SyncIssue">
            项目列表读取失败，已暂停自动共享。手动添加的目录仍可使用。
          </p>
          <details v-if="state.Synced?.length">
            <summary>已自动共享 {{ state.Synced.length }} 个项目</summary>
            <p>
              在 Codex 中移除项目或关闭同步即可收回。要配置 Antigravity，先将该项目添加到固定列表。
            </p>
            <div v-for="item in state.Synced" :key="item">{{ item }}</div>
          </details>
          <div class="form">
            <label for="network">连接方式</label>
            <div class="inline">
              <select v-model="draft.Network" id="network">
                <option value="lan">局域网 · 同一 Wi-Fi</option>
                <option v-if="state.SavedSite" value="saved">跨网 · {{ state.SavedSite }}</option>
                <option v-if="draft.SiteFile" value="file">
                  跨网 · {{ pretty(draft.SiteFile) }}
                </option>
              </select>
              <button :disabled="busy" @click="site"><FileUp />导入站点</button>
            </div>
            <label for="ports">预览端口</label
            ><input id="ports" v-model="draft.Ports" placeholder="可选，例如 5173,8080" />
            <label for="energy">任务防休眠</label>
            <select v-model="draft.Energy" id="energy">
              <option value="off">关闭</option>
              <option value="ac">仅接通电源时</option>
              <option value="always">包括使用电池时</option>
            </select>
          </div>
          <div class="line">
            <Terminal />Codex CLI
            <span>{{
              state.Codex
                ? sharing
                  ? '共享服务已连接'
                  : '已检测到 · 沿用本机账号和模型配置'
                : '未检测到'
            }}</span>
          </div>
        </section>
        <section v-else-if="state && tab === 1">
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
          <p>授权后，在 Antigravity App 的「自动化」中开启 ThreadKite，再打开项目主会话。</p>
          <div class="form">
            <label for="project">已保存项目</label>
            <select id="project" v-model="root">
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
              <div class="path" :title="r.Root">
                <b>{{ pretty(r.Root) }} · {{ r.Device.slice(-8) }}</b
                ><small>{{ ruleMode(r.Mode) }} · {{ r.Sessions }} 条会话</small>
              </div>
              <button :disabled="busy" @click="revoke(r)">撤销</button>
            </div>
          </div>
          <p v-else>尚未授权任何项目。配对本身不会开放 Gemini 对话。</p>
        </section>
        <section v-else-if="state && tab === 3" class="access">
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
            <h1>配对设备</h1>
            <span>{{ state.Devices.length }} 台</span>
          </header>
          <p v-if="!state.Running">启动手机入口后，可查看当前配对范围内的设备。</p>
          <p v-else-if="!state.Devices.length">
            点击「配对手机」生成一次性二维码，配对完成后刷新列表。
          </p>
          <div class="list" v-else>
            <div v-for="d in state.Devices" :key="d.id" class="row">
              <Smartphone />
              <div class="path">
                <b
                  >{{ d.name }} ·
                  {{ d.role === 'owner' ? '机主' : d.role === 'operator' ? '协作者' : '只读' }}</b
                ><small>{{ d.id }}</small>
              </div>
              <button :disabled="busy" @click="unpair(d.id, d.name)">撤销配对</button>
            </div>
          </div>
          <p>机主设备可查看共享目录、发送消息和管理其他设备。仅与可信设备配对。</p>
        </section>
      </div>
      <footer>
        <span v-if="busy">正在处理…</span>
        <span v-else-if="tab === 3 && !draft.Folders.length">请先在「共享项目」添加文件夹。</span>
        <span v-else-if="legacy">确认接管后将停用旧登录任务。</span>
        <span v-else-if="dirty && state">项目设置尚未保存</span>
        <span v-else>关闭窗口后，客户端在系统托盘运行。</span>
        <template v-if="(tab === 0 || tab === 3) && state">
          <button v-if="dirty" class="sub" :disabled="busy" @click="resetDraft(state)">还原</button>
          <button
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
            {{ legacy ? '接管并启动' : state.Managed ? '保存更改' : '保存并启动' }}
          </button>
        </template>
        <button v-else-if="dirty" class="sub" @click="select(0)">返回项目<ChevronRight /></button>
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
      <p>二维码五分钟内有效，仅可使用一次。请勿转发。</p>
      <template v-if="pair.Fingerprint"
        ><p>首次使用请先导出公开证书，在手机核对 SHA-256 指纹并信任，再扫码。</p>
        <code>{{ pair.Fingerprint }}</code></template
      >
      <p role="alert" v-if="pairError">{{ pairError }}</p>
      <div class="actions">
        <button v-if="pair.Fingerprint" :disabled="busy" @click="exportCert">
          <Download />导出公开证书
        </button>
        <button class="primary" @click="finishPair"><Check />完成</button>
      </div>
    </template>
  </dialog>
</template>
