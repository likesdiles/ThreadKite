import { test, expect } from '@playwright/test'
import { localTLSProxy } from './local-tls'
import { spawn, execFileSync, type ChildProcess } from 'node:child_process'
import { once } from 'node:events'
import { DatabaseSync } from 'node:sqlite'
import { createServer } from 'node:http'
import { createInterface } from 'node:readline'
import { resolve, join } from 'node:path'
import {
  readFileSync,
  mkdtempSync,
  realpathSync,
  rmSync,
  writeFileSync,
  mkdirSync,
  existsSync,
} from 'node:fs'

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true })
const architecture = `flowchart TD
    A["远程电脑浏览器 / 手机 Web"]
    B["Android 轻量客户端"]
    C["自托管公网服务器<br/>HTTPS + Go Relay"]
    D["Mac 常驻 ThreadKite Agent"]
    E["官方 Codex App Server"]
    F["官方 Codex 桌面客户端"]
    G["本地项目 / Git / 终端"]
    H["本地 Web 开发服务"]
    I["模型 API / 第三方中转站"]

    A <-->|HTTPS 加密请求| C
    B <-->|HTTPS / WebSocket| C
    C <-->|WSS + Yamux 反向隧道| D
    D <-->|Unix Socket + JSON-RPC| E
    F <-->|共享同一服务| E
    E --> I
    E --> G
    D --> G
    D <-->|端口代理| H`
const diagrams = [
  '## 整体技术架构',
  '```mermaid\n' + architecture + '\n```',
  '```Mermaid\nsequenceDiagram\n  Mac->>Web: 已连接\n```',
  '```mermaid\nunsupportedDiagram\n  未支持的格式\n```',
  '```mermaid\ngraph LR\n  A["<img src=https://example.org/tracker.png>"] --> B\n```',
  '```js\nconst ok = true\n```',
].join('\n\n')
// WebKitGTK normalizes spaces when it chooses the file name. Assert the exact
// browser-specific name as well as the unchanged bytes, including large files.
function downloadName(browser: string, name: string) {
  return browser === 'webkit' && process.platform === 'linux' ? name.replaceAll(' ', '_') : name
}
const qa = process.env.TL_QA_DIR
const relayOrigin = 'https://desk.threadline.example.com:' + process.env.TL_QA_PORT
if (qa) {
  test.use({
    ignoreHTTPSErrors: true,
    proxy: async ({}, use) => {
      const { proxy, proxyPort } = await localTLSProxy(Number(process.env.TL_QA_PORT))
      try {
        await use({ server: 'http://127.0.0.1:' + proxyPort })
      } finally {
        proxy.close()
      }
    },
  })
}
async function withProjects(
  run: (url: string, finish: () => void, temp: string) => Promise<void>,
  sync = false,
  push = false,
  speed = false,
  projectless = false,
) {
  const base = resolve('..')
  const temp = realpathSync(mkdtempSync('/tmp/threadline-projects-'))
  const env = {
    HOME: temp,
    CODEX_HOME: temp,
    TMPDIR: temp,
    PATH: process.env.PATH,
    RUST_LOG: 'error',
    HTTP_PROXY: 'http://127.0.0.1:1',
    HTTPS_PROXY: 'http://127.0.0.1:1',
    NO_PROXY: 'localhost,127.0.0.1',
    GIT_ALLOW_PROTOCOL: 'file',
  }
  const exportsDir = join(temp, 'exports')
  mkdirSync(exportsDir)
  const projects = ['项目甲', '项目乙'].map((name, i) => {
    const path = join(temp, 'folder-' + i)
    mkdirSync(path)
    writeFileSync(join(path, 'readme.txt'), name + '的内容')
    return { name, path }
  })
  const png = readFileSync(join(base, 'web/public/icon-512.png'))
  writeFileSync(join(projects[0].path, '样图 1.png'), png)
  const manifest = join(temp, 'projects.json')
  writeFileSync(manifest, JSON.stringify(projects), { mode: 0o600 })
  // Only the loopback fixture answers model requests. Keep selected turns
  // open until the end of the test so the phone sees concurrent work.
  let finish!: () => void
  const pending = new Promise<void>((resolve) => {
    finish = resolve
  })
  let seq = 0
  const fixture = createServer(async (req, res) => {
    if (!req.url?.endsWith('/responses')) {
      res.writeHead(404).end()
      return
    }
    const parts: Buffer[] = []
    for await (const chunk of req) parts.push(chunk)
    const id = 'resp_' + ++seq
    const event = (type: string, data: object) =>
      res.write('event: ' + type + '\ndata: ' + JSON.stringify({ type, ...data }) + '\n\n')
    res.writeHead(200, { 'Content-Type': 'text/event-stream' })
    event('response.created', { response: { id, status: 'in_progress', output: [] } })
    const prompt = Buffer.concat(parts).toString()
    if (speed) writeFileSync(join(temp, 'tier-' + seq), JSON.parse(prompt).service_tier || 'default')
    if (prompt.includes('演示模型失败') && !prompt.includes('恢复任务')) {
      event('response.failed', {
        response: {
          id,
          status: 'failed',
          error: {
            type: 'invalid_request_error',
            code: 'invalid_prompt',
            message: '模拟模型报错 429。token=private-demo-credential',
          },
        },
      })
      res.end()
      return
    }
    if (prompt.includes('核对传输附件')) {
      writeFileSync(join(temp, 'received.json'), prompt)
    }
    if (prompt.includes('检查')) await pending
    const text = projectless && prompt.includes('接着上一轮继续')
      ? '[下载计算结果](file://' + join(temp, 'unshared', '计算%20结果.csv') + ')\n\n![会话配图](result.png)'
      : prompt.includes('核对传输附件')
      ? '[下载交付文件](' +
        projects[0].path +
        '/交付%20结果.zip) · [打包产物](' +
        projects[0].path +
        '/subproject/.local/packages/build.zip) · [导出表格](' + join(exportsDir,'export.csv') + ')'
      : prompt.includes('整理移动端布局')
        ? [
            '已把 **侧栏与对话区** 的显示逻辑拆开。现在调整窗口大小时，可以继续编辑当前草稿。',
            '### 窗口变化时',
            '- 宽屏固定左侧会话栏，当前会话保持高亮。\n- 窄屏保留单栏，点左上角即可返回会话列表。',
            '正文和输入框共用同一条对齐线，阅读宽度限制在 `800px`。',
            '```css\n.history {\n  max-width: 800px;\n  margin-inline: auto;\n}\n```',
            '已在手机竖屏和平板横屏下验证了草稿恢复。',
          ].join('\n\n')
        : prompt.includes('绘制架构图')
          ? diagrams
          : '已处理完成'
    const message = {
      type: 'message',
      role: 'assistant',
      id: 'msg_' + id,
      content: [{ type: 'output_text', text }],
    }
    event('response.output_item.done', { output_index: 0, item: message })
    event('response.completed', { response: { id, status: 'completed', output: [message] } })
    res.end()
  })
  fixture.listen(0, '127.0.0.1')
  await once(fixture, 'listening')
  const port = (fixture.address() as { port: number }).port
  let speedConfig = ''
  if (speed) {
    const catalog = join(temp, 'models.json')
    const model = {
      slug: 'gpt-5', display_name: 'Test', shell_type: 'unified_exec', visibility: 'list',
      supported_in_api: true, priority: 1, base_instructions: 'Local fixture',
      supported_reasoning_levels: [], experimental_supported_tools: [], support_verbosity: false,
      truncation_policy: { mode: 'tokens', limit: 10000 },
    }
    writeFileSync(catalog, JSON.stringify({ models: [
      { ...model, additional_speed_tiers: ['fast'],
        service_tiers: [{ id: 'priority', name: 'Fast', description: 'Fast' }] },
      { ...model, slug: 'standard-only', display_name: 'Standard', priority: 2,
        additional_speed_tiers: [], service_tiers: [] },
    ] }))
    speedConfig = 'service_tier = "fast"\nmodel_catalog_json = "' + catalog + '"\n'
  }
  writeFileSync(
    join(temp, 'config.toml'),
    speedConfig + 'model = "gpt-5"\nmodel_provider = "demo"\n[model_providers.demo]\nname = "isolated"\nbase_url = "http://127.0.0.1:' +
      port +
      '/v1"\nwire_api = "responses"\n',
  )
  const server = spawn('codex', ['app-server', '--listen', 'unix://'], {
    cwd: temp,
    env,
    stdio: 'ignore',
  })
  let app: ChildProcess | undefined
  const stop = async (p?: ChildProcess) => {
    if (p && p.exitCode === null && !p.signalCode) {
      const ended = once(p, 'exit')
      p.kill('SIGTERM')
      await ended
    }
  }
  try {
    await expect
      .poll(() => existsSync(join(temp, 'app-server-control/app-server-control.sock')))
      .toBe(true)
    app = spawn(
      join(base, '.local/threadline'),
      [
        ...(qa
          ? [
              '-origin',
              relayOrigin,
              '-relay',
              '-relay-ip',
              '127.0.0.1',
              '-relay-ca',
              join(qa, 'root.crt'),
            ]
          : []),
        '-socket',
        'auto',
        '-projects',
        manifest,
        '-host-channels',
        ...(projectless ? ['-projectless'] : []),
        ...(sync ? ['-owner-projects', join(temp, 'owner.json')] : []),
        '-control',
        '-terminal',
        '-data',
        join(temp, 'profile'),
      ],
      {
        cwd: temp,
        env: {
          ...env,
          THREADKITE_EXPORT_DIR: exportsDir,
          ...(push ? { THREADLINE_CONTACT: 'test@example.invalid' } : {}),
          ...(qa
            ? {
                THREADLINE_RELAY_KEY: readFileSync(join(qa, '.env'), 'utf8').match(
                  /^THREADLINE_RELAY_KEY=(.+)$/m,
                )?.[1],
              }
            : {}),
        },
        stdio: ['ignore', 'pipe', 'inherit'],
      },
    )
    let url = ''
    for await (const line of createInterface({ input: app.stdout! })) {
      if (line.startsWith(qa ? relayOrigin + '/#' : 'http://127.0.0.1:')) {
        url = line
        break
      }
    }
    expect(!!url).toBeTruthy()
    await run(url, finish, temp)
  } finally {
    finish()
    await stop(app)
    await stop(server)
    fixture.close()
    fixture.closeAllConnections()
    rmSync(temp, { recursive: true, force: true, maxRetries: 5 })
  }
}
for (const projectless of [false, true]) test(projectless ? '无项目会话按 ID 发现、接续和移除，不开放目录工具' : '独立桌面运行时只读同步，释放后机主接续同一会话', async ({ page }, info) => {
  test.skip(process.platform !== 'darwin', 'Requires macOS writer status')
  test.setTimeout(68000)
  await page.setViewportSize({ width: 360, height: 780 })
  await withProjects(async (url, finish, temp) => {
    // A separate stock stdio process and the agent's Unix server share
    // history, but only the former owns this running thread.
    const desktop = spawn('codex', ['app-server', '--listen', 'stdio://'], {
      cwd: temp,
      env: {
        HOME: temp, CODEX_HOME: temp, TMPDIR: temp, PATH: process.env.PATH,
        RUST_LOG: 'error', GIT_ALLOW_PROTOCOL: 'file', NO_PROXY: 'localhost,127.0.0.1',
        HTTPS_PROXY: 'http://127.0.0.1:1', HTTP_PROXY: 'http://127.0.0.1:1',
      },
    })
    const lines = createInterface({ input: desktop.stdout })[Symbol.asyncIterator]()
    let seq = 0
    const rpc = async (method: string, params: object) => {
      const id = ++seq
      desktop.stdin.write(JSON.stringify({ id, method, params }) + '\n')
      while (true) {
        const line = await lines.next()
        if (line.done) throw Error('desktop disconnected')
        const msg = JSON.parse(line.value)
        if (msg.id !== id || msg.method) continue
        if (msg.error) throw Error(method + ' failed')
        return msg.result
      }
    }
    const stopDesktop = async () => {
      if (desktop.exitCode !== null || desktop.signalCode) return
      const ended = once(desktop, 'exit')
      desktop.kill('SIGTERM')
      await ended
    }
    try {
      await rpc('initialize', { clientInfo: { name: 'desktop_fixture', version: '1' } })
      desktop.stdin.write('{"method":"initialized"}\n')
      const cwd = join(temp, projectless ? 'unshared' : 'folder-0')
      if (projectless) {
        mkdirSync(cwd)
        writeFileSync(join(cwd, '计算 结果.csv'), Buffer.alloc(600001, 81))
        writeFileSync(join(cwd, 'result.png'),readFileSync(resolve('public/icon-192.png')))
      }
      const { thread } = await rpc('thread/start', { cwd })
      const syncIDs = (ids: string[]) => {
        const db = new DatabaseSync(join(temp, '.codex-global-state.sqlite'))
        try {
          db.exec('CREATE TABLE IF NOT EXISTS settings(scope TEXT,key TEXT,value TEXT, PRIMARY KEY(scope,key))')
          db.prepare('INSERT OR REPLACE INTO settings VALUES(?,?,?)').run('global','projectless-thread-ids',JSON.stringify(ids))
        } finally { db.close() }
      }
      if (projectless) {
        const other = await rpc('thread/start', { cwd })
        await rpc('turn/start', { threadId: other.thread.id, input: [{ type: 'text', text: '同目录未共享的对话' }] })
        syncIDs([thread.id])
      }
      const title = '检查独立窗口的任务'
      await rpc('turn/start', { threadId: thread.id, input: [{ type: 'text', text: title }] })
      await page.goto(url)
      const item = page.locator('.thread-link').filter({ hasText: title })
      await expect(item).toContainText('电脑运行中', { timeout: 15000 })
      if (projectless) {
        await expect(item).toContainText('无项目会话')
        await expect(page.getByText('同目录未共享的对话')).toHaveCount(0)
      }
      await item.click()
      if (projectless) await expect(page.getByRole('button', { name: '项目工具' })).toHaveCount(0)
      await expect(page.getByText('任务在电脑独立窗口运行')).toBeVisible()
      await expect(page.getByLabel('继续对话')).toHaveCount(0)
      await expect(page.getByRole('button', { name: '中断任务' })).toHaveCount(0)
      await expect(page.getByRole('button', { name: '接续原会话' })).toHaveCount(0)
      await page.locator('.desktop-handoff').screenshot({ path: info.outputPath('external.png') })
      await page.getByRole('button', { name: '如何接续' }).click()
      await expect(page.locator('.handoff-help')).toContainText('打开共享 CLI')
      await expect(page.locator('.handoff-help')).toContainText('重新扫码配对')
      await expect(page.locator('.handoff-help')).toContainText('一键启用 Codex 共享')
      await expect(page.locator('.handoff-help')).toContainText('重开 Codex 时自动连接')
      await page.getByRole('button', { name: '关闭', exact: true }).click()
      finish()
      await expect(page.getByText('已处理完成')).toBeVisible({timeout:16000})
      await expect(page.getByText('原窗口仍占用会话')).toBeVisible()
      await stopDesktop()
      const resume = page.getByRole('button', {name:'接续原会话'})
      await expect(resume).toBeVisible({timeout:16000})
      await resume.click()
      await expect(page.getByLabel('继续对话')).toBeVisible({timeout:10000})
      if (projectless) {
        await page.getByRole('button', { name: '更多输入工具' }).click()
        await expect(page.getByRole('button', { name: '网页预览' })).toHaveCount(0)
        await page.getByRole('button', { name: '快捷命令', exact: true }).click()
        const menu = page.getByRole('listbox', { name: '快捷命令菜单' })
        await expect(menu.getByRole('option', { name: /\/model/ })).toBeVisible()
        await expect(menu.getByRole('option', { name: /\/(shell|preview|files|git|new)/ })).toHaveCount(0)
      }
      await page.getByLabel('继续对话').fill('接着上一轮继续')
      await page.getByRole('button', {name:'发送',exact:true}).click()
      await expect(page.locator('.outgoing')).toHaveText([title,'接着上一轮继续'])
      await expect(page.locator('.reply')).toHaveCount(2)
      if (projectless) {
        const image=page.getByRole('button',{name:'会话配图'})
        await expect(image.locator('img')).toBeVisible({timeout:12000})
        await image.click()
        await expect(page.getByRole('dialog',{name:'查看图片'})).toContainText('192 × 192')
        await page.getByLabel('关闭图片').click()
        const save = page.waitForEvent('download', { timeout: 12000 })
        await page.getByRole('button', { name: /下载计算结果/ }).click()
        const file = await save
        expect(file.suggestedFilename()).toBe('计算 结果.csv')
        expect(readFileSync(await file.path()).equals(Buffer.alloc(600001, 81))).toBe(true)
      }
      await page.getByRole('button',{name:'会话列表'}).click()
      await expect(page.locator('.thread-link')).toHaveCount(1)
      if (projectless) {
        syncIDs([])
        await expect(item).toHaveCount(0, { timeout: 15000 })
      }
    } finally {
      finish()
      await stopDesktop()
    }
  }, false, false, false, projectless)
})
test('安卓按实际能力开启或降级，只有 iOS 普通标签页显示主屏幕指引', async ({
  page,
  browserName,
}) => {
  test.setTimeout(55000)
  await page.setViewportSize({ width: 360, height: 800 })
  await withProjects(
    async (url) => {
      await page.goto(url)
      const manifest = await page.request.get(new URL('/manifest.webmanifest', url).href)
      expect(manifest.headers()['content-type']).toContain('application/manifest+json')
      const button = (name: string) => page.getByRole('button', { name, exact: true })
      const enable = button('开启审批与任务通知')
      const disable = button('停用审批与任务通知')
      const homeScreen = page.getByText(/添加到主屏幕/)
      const open = async () => {
        await button('连接详情').click()
        await button('设备与通知').click()
      }
      // Keep real pairing and subscription storage on loopback. Only stub the browser APIs.
      // Changing ?thread before claim finishes would redirect the first home request.
      await expect(button('连接详情')).toBeVisible()
      await page.evaluate(() => {
        const set = (obj: object, key: string, value: unknown) =>
          Object.defineProperty(obj, key, { value, configurable: true })
        set(navigator, 'userAgent', 'Mozilla/5.0 (Linux; Android 14; OPPO) Mobile HeyTapBrowser')
        set(window, 'PushManager', undefined)
        set(window, 'Notification', undefined)
        set(navigator, 'clipboard', {
          writeText: async (text: string) => sessionStorage.setItem('copied', text),
        })
        history.replaceState(null, '', '/?thread=private#private')
      })
      await open()
      await expect(page.getByText(/当前浏览器不支持后台推送/)).toBeVisible()
      await expect(enable).toHaveCount(0)
      await expect(homeScreen).toHaveCount(0)
      await button('复制站点地址').click()
      expect(
        await page.evaluate(() => sessionStorage.getItem('copied') === location.origin + '/'),
      ).toBe(true)
      await page.screenshot({ path: resolve('../.local', browserName + '-android-push.png') })
      await button('返回').click()
      await page.evaluate(() => {
        const notification = {
          permission: 'denied',
          async requestPermission() {
            sessionStorage.setItem('asked', '1')
            return (this.permission = 'granted')
          },
        }
        const sub = {
          endpoint: 'https://fcm.googleapis.com/mock-local-only',
          keys: { p256dh: 'mock', auth: 'mock' },
          async unsubscribe() {
            current = null
            return true
          },
        }
        let current: typeof sub | null = null
        const manager = {
          getSubscription: async () => current,
          subscribe: async () => (current = sub),
        }
        Object.defineProperty(window, 'Notification', { value: notification, configurable: true })
        Object.defineProperty(navigator, 'serviceWorker', {
          value: {
            ready: Promise.resolve({
              active: {},
              showNotification: async (_title: string, options: NotificationOptions) => {
                sessionStorage.setItem('localTag', options.tag || '')
              },
              pushManager: manager,
            }),
          },
          configurable: true,
        })
      })
      await open()
      await expect(page.getByText(/通知权限已关闭/)).toBeVisible()
      await expect(homeScreen).toHaveCount(0)
      await page.evaluate(() => {
        Object.assign(Notification, { permission: 'default' })
      })
      await button('重新检测通知').click()
      await expect(enable).toBeVisible()
      expect(await page.evaluate(() => sessionStorage.getItem('asked'))).toBeNull()
      await enable.click()
      await expect(disable).toBeVisible()
      await button('测试本机显示').click()
      await expect(page.getByText(/已请求显示本机通知/)).toBeVisible()
      expect(await page.evaluate(() => sessionStorage.getItem('localTag'))).toBe(
        'threadline-local-test',
      )
      // The fixture's dummy subscription has invalid keys. It must fail locally.
      await button('测试远程推送').click()
      await expect(page.getByText(/发送失败，请检查电脑网络/)).toBeVisible()
      await expect(page.getByText(/已请求显示本机通知/)).toBeVisible()
      await button('返回').click()
      await open()
      await expect(disable).toBeVisible()
      await disable.click()
      await expect(enable).toBeVisible()
      await button('返回').click()
      await page.evaluate(() => {
        Object.defineProperty(navigator, 'userAgent', {
          value: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)',
          configurable: true,
        })
        Object.defineProperty(navigator, 'standalone', { value: false, configurable: true })
      })
      await open()
      await expect(homeScreen).toBeVisible()
      await expect(enable).toHaveCount(0)
      await button('返回').click()
      await page.evaluate(() => {
        Object.defineProperty(navigator, 'standalone', { value: true })
      })
      await open()
      await expect(enable).toBeVisible()
      await expect(homeScreen).toHaveCount(0)
    },
    false,
    true,
  )
})

test('桌面 Chrome 推送注册超时可恢复，迟到的订阅必须确认后才保存', async ({ page }) => {
  test.setTimeout(45000)
  await page.setViewportSize({ width: 1366, height: 850 })
  await withProjects(
    async (url) => {
      const btn = (name: string) => page.getByRole('button', { name, exact: true })
      const enable = btn('开启审批与任务通知')
      const disable = btn('停用审批与任务通知')
      async function open() {
        await page.getByRole('button', { name: /电脑连接状态/ }).click()
        await btn('设备与通知').click()
      }
      await page.goto(url)
      await expect(page.getByRole('button', { name: /电脑连接状态/ })).toBeVisible()
      await page.evaluate(() => {
        Object.defineProperty(navigator, 'userAgent', {
          value: 'Mozilla/5.0 Chrome/143.0.0.0 Safari/537.36',
          configurable: true,
        })
        Object.defineProperty(window, 'Notification', {
          value: { permission: 'granted', requestPermission: async () => 'granted' },
          configurable: true,
        })
        let current: object | null = null
        const manager = {
          getSubscription: async () => {
            sessionStorage.setItem('provider-read', '1')
            return current
          },
          subscribe: (options: { applicationServerKey: Uint8Array }) =>
            new Promise((resolve) => {
              sessionStorage.setItem(
                'register',
                String(1 + Number(sessionStorage.getItem('register'))),
              )
              window.addEventListener(
                'finish-registration',
                () => {
                  current = {
                    endpoint: 'https://fcm.googleapis.com/test-only',
                    keys: { auth: 'mock', p256dh: 'mock' },
                    options: { applicationServerKey: options.applicationServerKey.buffer },
                    unsubscribe: async () => {
                      sessionStorage.setItem('removed', '1')
                      current = null
                      return true
                    },
                  }
                  resolve(current)
                },
                { once: true },
              )
            }),
        }
        Object.defineProperty(navigator, 'serviceWorker', {
          configurable: true,
          value: {
            ready: Promise.resolve({
              active: {},
              pushManager: manager,
              showNotification: async () => {},
            }),
          },
        })
      })
      await open()
      await expect(btn('开启直连通知')).toBeEnabled()
      expect(await page.evaluate(() => sessionStorage.getItem('provider-read'))).toBeNull()
      await btn('测试本机显示').click()
      await expect(page.getByText(/已请求显示本机通知/)).toBeVisible()
      await enable.click()
      await expect(page.getByText(/正在向浏览器推送服务注册/)).toBeVisible()
      await expect(enable).toBeDisabled()
      await expect(page.getByText(/推送注册超时.*Google/)).toBeVisible({ timeout: 19000 })
      await expect(enable).toBeEnabled()
      await page.evaluate(() => window.dispatchEvent(new Event('finish-registration')))
      await btn('返回').click()
      await open()
      await expect(enable).toBeEnabled()
      await enable.click()
      await expect(disable).toBeEnabled()
      expect(
        await page.evaluate(() => [
          sessionStorage.getItem('register'),
          sessionStorage.getItem('removed'),
        ]),
      ).toEqual(['1', null])
      await btn('返回').click()
      await open()
      await expect(disable).toBeEnabled()
      await disable.click()
      await expect(enable).toBeEnabled()
    },
    false,
    true,
  )
})

test('直连通知无需推送服务，跨标签去重、冻结后接替并补收任务结果', async ({ page, context }) => {
  test.setTimeout(50000)
  const mock = () => {
    Object.defineProperty(navigator, 'userAgent', {
      value: 'Mozilla/5.0 Chrome/143.0.0.0 Safari/537.36',
      configurable: true,
    })
    Object.defineProperty(window, 'Notification', {
      value: {
        permission: 'default',
        requestPermission: async function () {
          return (this.permission = 'granted')
        },
      },
      configurable: true,
    })
    if (localStorage.getItem('granted')) Object.assign(Notification, { permission: 'granted' })
    const reg = {
      active: {},
      getNotifications: async ({ tag }: { tag: string }) =>
        localStorage.getItem('hideNotice') ? [] : [{ tag }],
      showNotification: async (title: string, options: NotificationOptions) => {
        if (localStorage.getItem('blockDisplay')) throw Error('blocked')
        const entries = JSON.parse(localStorage.getItem('test.notices') || '[]')
        entries.push({ title, options, receiver: sessionStorage.getItem('receiver') })
        localStorage.setItem('test.notices', JSON.stringify(entries))
        localStorage.setItem('granted', '1')
      },
    }
    Object.defineProperty(navigator, 'serviceWorker', {
      value: { ready: Promise.resolve(reg) },
      configurable: true,
    })
  }
  const btn = (tab: typeof page, name: string) => tab.getByRole('button', { name, exact: true })
  const open = async (tab: typeof page) => {
    await btn(tab, '连接详情').click()
    await btn(tab, '设备与通知').click()
  }
  const read = (tab: typeof page) =>
    tab.evaluate(() => JSON.parse(localStorage.getItem('test.notices') || '[]'))
  const simulateOldCursor = async (tab: typeof page) => {
    // Simulate the previous agent's epoch while the only receiver is paused.
    // The real agent will flag this as a gap on the next native.wait request.
    await tab.evaluate(() => {
      document.dispatchEvent(new Event('freeze'))
      const key = Object.keys(localStorage).find((k) => k.startsWith('tl.cursor.'))!
      const saved = JSON.parse(localStorage.getItem(key)!)
      saved.epoch = 'previous-agent'
      localStorage.setItem(key, JSON.stringify(saved))
      document.dispatchEvent(new Event('resume'))
    })
    await expect(btn(tab, '已核对')).toBeVisible()
  }
  await withProjects(async (url, finish) => {
    await page.addInitScript(mock)
    await page.setViewportSize({ width: 1366, height: 850 })
    await page.goto(url)
    await open(page)
    await btn(page, '开启直连通知').click()
    await expect(page.getByText('已连接电脑', { exact: true })).toBeVisible()
    await expect(page.getByText(/上次响应/)).toBeVisible()
    await simulateOldCursor(page)
    await btn(page, '已核对').click()
    await expect(btn(page, '已核对')).toBeHidden()
    await simulateOldCursor(page)
    const reviewer = await context.newPage()
    await reviewer.addInitScript(mock)
    await reviewer.goto(new URL('/', url).href)
    await open(reviewer)
    await btn(reviewer, '已核对').click()
    await expect(btn(page, '已核对')).toBeHidden()
    await reviewer.close()
    await page.evaluate(() => {
      Object.assign(Notification, { permission: 'denied' })
      document.dispatchEvent(new Event('visibilitychange'))
    })
    await expect(page.getByText(/通知权限已关闭/)).toBeVisible()
    await page.evaluate(() => {
      Object.assign(Notification, { permission: 'granted' })
      document.dispatchEvent(new Event('visibilitychange'))
    })
    await expect(page.getByText('已连接电脑', { exact: true })).toBeVisible()
    await page.evaluate(() => localStorage.setItem('blockDisplay', '1'))
    await btn(page, '测试直连通知').click()
    await expect(page.getByText(/直连测试 .*浏览器显示失败/)).toBeVisible()
    await page.evaluate(() => localStorage.removeItem('blockDisplay'))
    await context.setOffline(true)
    await expect(page.getByText('连接中断，正在重连…', { exact: true })).toBeVisible()
    await context.setOffline(false)
    await expect(page.getByText('已连接电脑', { exact: true })).toBeVisible()
    await btn(page, '测试直连通知').click()
    await expect(page.getByText(/直连测试 .* 已收到。往返 .* 毫秒.*已找到此编号/)).toBeVisible()
    await expect.poll(async () => (await read(page)).length).toBe(1)
    await page.screenshot({
      path: resolve('..', '.local', 'desktop-direct-' + test.info().project.name + '.png'),
    })
    const other = await context.newPage()
    await other.addInitScript(mock)
    await other.goto(new URL('/', url).href)
    await open(other)
    await other.evaluate(() => sessionStorage.setItem('receiver', 'second'))
    // Headless shell treats all tabs as visible. Exercise the lifecycle
    // handlers explicitly with the real cross-tab lock and encrypted feed.
    await page.evaluate(() => document.dispatchEvent(new Event('freeze')))
    await btn(other, '测试直连通知').click()
    await expect(other.getByText(/直连测试 .* 已收到/)).toBeVisible()
    expect((await read(other))[1].receiver).toBe('second')
    await page.evaluate(() => document.dispatchEvent(new Event('resume')))
    await expect(page.getByText('已连接电脑', { exact: true })).toBeVisible()
    await page.close()
    await btn(other, '重新连接').click()
    await expect(other.getByText('已连接电脑', { exact: true })).toBeVisible()
    await expect(btn(other, '已核对')).toBeHidden()
    await other.evaluate(() => localStorage.setItem('hideNotice', '1'))
    await btn(other, '测试直连通知').click()
    await expect(other.getByText(/直连测试 .* 已收到.*未找到此编号/)).toBeVisible()
    expect((await read(other)).length).toBe(3)
    await btn(other, '返回').click()
    await other.getByLabel('切换项目').filter({ visible: true }).selectOption({ label: '项目甲' })
    await btn(other, '新建会话').click()
    await other.getByLabel('继续对话').fill('检查私有内容')
    await btn(other, '发送').click()
    await expect(btn(other, '中断任务')).toBeVisible()
    // Suspend the receiver before the real local App Server finishes this turn.
    await other.goto('about:blank')
    finish()
    await other.goto(new URL('/', url).href)
    await expect.poll(async () => (await read(other)).length, { timeout: 10000 }).toBe(4)
    const notices = await read(other)
    expect(notices[3].options.body).toContain('本轮任务已结束')
    expect(notices[3].options.data.thread).toBeTruthy()
    expect(JSON.stringify(notices)).not.toContain('检查私有内容')
    await open(other)
    await btn(other, '停用直连通知').click()
    await expect(btn(other, '开启直连通知')).toBeEnabled()
    await other.reload()
    await open(other)
    await expect(btn(other, '开启直连通知')).toBeEnabled()
    expect((await read(other)).length).toBe(4)
  })
})

test('弱网丢失发送响应后从电脑取回原会话，仅提交一次', async ({ page }, testInfo) => {
  test.setTimeout(40000)
  await withProjects(async (url, finish) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await page.setViewportSize({ width: 360, height: 780 })
    await page.goto(url)
    await expect(btn('新建会话')).toBeVisible()
    // Leave the old document before injecting an outage. WebKit can still
    // issue its sidebar refresh after the first button becomes visible.
    const pairedURL = page.url()
    await page.goto('about:blank')
    await page.addInitScript(() => {
      const original = window.fetch.bind(window)
      // WebKit can bypass route interception on a service-worker-controlled
      // reload. Drop the successful response at the application's fetch boundary.
      window.fetch = async (input, init) => {
        if (typeof input !== 'string' || !input.startsWith('/api/link/')) return original(input, init)
        if (!sessionStorage.getItem('test-back-online')) return new Response('offline', { status: 503 })
        const res = await original(input, init)
        if (init?.body instanceof Uint8Array && init.body.byteLength > 850) {
          const seen = JSON.parse(sessionStorage.getItem('test-dispatches') || '[]')
          sessionStorage.setItem('test-dispatches', JSON.stringify([...seen, res.status]))
          throw new TypeError('connection closed after dispatch')
        }
        return res
      }
    })
    await page.goto(pairedURL, { waitUntil: 'domcontentloaded' })
    await expect(page.getByText('电脑暂时离线，正在重连，无需重新配对。')).toBeVisible()
    await page.evaluate(() => sessionStorage.setItem('test-back-online', '1'))
    await expect(btn('新建会话')).toBeVisible()
    await btn('新建会话').click()
    await btn('项目甲').click()
    const draft = page.getByLabel('继续对话')
    await draft.fill('检查回执测试' + '这是同一条消息'.repeat(48))
    const dispatches = () => page.evaluate(() => JSON.parse(sessionStorage.getItem('test-dispatches') || '[]'))
    await btn('发送').click()
    await expect(page.getByText('已确认 Codex 收到消息')).toBeVisible({ timeout: 12000 })
    // Complete the turn only after the recovered thread has rendered as
    // running. Its completion must not overwrite the delivery confirmation.
    await expect(btn('中断任务')).toBeVisible()
    finish()
    await expect(page.getByText('已处理完成', { exact: true })).toBeVisible()
    await expect(btn('中断任务')).toHaveCount(0)
    await expect(page.getByText('已确认 Codex 收到消息')).toBeVisible()
    await expect(draft).toHaveValue('')
    expect(await dispatches()).toEqual([200])
    await btn('连接详情').click()
    const card = page.getByRole('region', { name: '连接诊断' })
    await expect(card).toContainText('共享会话已接入')
    await expect(card).toContainText('已保存到电脑')
    await btn('重新检查连接').click()
    await expect(btn('重新检查连接')).toBeEnabled()
    expect(await card.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBeTruthy()
    await page.screenshot({ path: testInfo.outputPath('connection.png') })
    await btn('关闭').click()
    await draft.fill('再验证一次' + '继续原始对话'.repeat(60))
    await btn('发送').click()
    await expect(page.getByText('已处理完成', { exact: true })).toHaveCount(2)
    await expect(draft).toHaveValue('')
    expect(await dispatches()).toEqual([200, 200])
  })
})

test('无项目会话隐藏目录工具，刷新后切回项目恢复终端，机主仍能管理设备', async ({ page }) => {
  await withProjects(async (url) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    const picker = page.getByLabel('切换项目').filter({ visible: true })
    await page.goto(url)
    await picker.selectOption({ label: '无项目会话 · 仅机主' })
    await btn('连接详情').click()
    await expect(btn('设备与通知')).toBeVisible()
    for (const name of ['终端', '网页预览', '项目文件', 'Git 改动'])
      await expect(btn(name)).toHaveCount(0)
    await btn('设备与通知').click()
    await page.getByLabel('使用者名称').fill('隔离测试')
    await btn('生成一次性邀请').click()
    await expect(page.getByLabel('配对链接', { exact: true })).toBeVisible()
    await page.reload()
    await expect(picker.locator('option:checked')).toHaveText('无项目会话 · 仅机主')
    await page.setViewportSize({ width: 1200, height: 800 })
    await expect(btn('打开终端')).toHaveCount(0)
    await expect(btn('打开网页预览')).toHaveCount(0)
    await picker.selectOption({ label: '项目甲' })
    await expect(btn('打开终端')).toBeVisible()
    await expect(btn('打开网页预览')).toBeVisible()
  }, false, false, false, true)
})

test('多个项目独立切换、草稿、文件和终端', async ({ page, context }) => {
  test.setTimeout(45000)
  await withProjects(async (url) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    const picker = () => page.getByLabel('切换项目').filter({ visible: true })
    const draft = page.getByLabel('继续对话')
    let documents = 0
    page.on('request', (request) => {
      if (request.resourceType() === 'document') documents++
    })
    await page.goto(url)
    await expect(picker()).toBeVisible()
    await expect(picker().locator('option:checked')).toHaveText('全部项目')
    await btn('连接详情').click()
    await expect(btn('终端')).toHaveCount(0)
    await expect(btn('项目文件')).toHaveCount(0)
    await btn('关闭').click()
    await btn('新建会话').click()
    await btn('项目甲').click()
    await expect(page.locator('header')).toContainText('项目甲')
    await btn('会话列表').click()
    await expect(picker().locator('option:checked')).toHaveText('项目甲')
    const first = page.url()
    await btn('新建会话').click()
    await draft.fill('只保存在项目甲')
    await btn('会话列表').click()
    await btn('返回全部项目').click()
    await expect(picker().locator('option:checked')).toHaveText('全部项目')
    await picker().selectOption({ label: '项目乙' })
    await expect(picker().locator('option:checked')).toHaveText('项目乙')
    await btn('新建会话').click()
    await expect(draft).toHaveValue('')
    const second = await context.newPage()
    await second.goto(first)
    await second.getByRole('button', { name: '新建会话' }).click()
    await expect(second.getByLabel('继续对话')).toHaveValue('只保存在项目甲')
    await btn('连接详情').click()
    await btn('项目文件').click()
    await btn('readme.txt').click()
    await expect(page.getByText('项目乙的内容')).toBeVisible()
    await btn('返回').click()
    await btn('连接详情').click()
    await btn('终端').click()
    await btn('启动本机终端').click()
    await page.getByPlaceholder('输入命令').fill('pwd')
    await btn('运行命令').click()
    await expect(page.getByText(/folder-1/)).toBeVisible()
    await btn('结束终端').click()
    await btn('返回').click()
    await btn('连接详情').click()
    await picker().selectOption({ label: '项目甲' })
    await expect(picker().locator('option:checked')).toHaveText('项目甲')
    await btn('连接详情').click()
    await btn('项目文件').click()
    await btn('readme.txt').click()
    await expect(page.getByText('项目甲的内容')).toBeVisible()
    expect(documents).toBe(1)
  })
})

test('会话首页跨项目展示、置顶去重和返回来源', async ({ page, browserName }) => {
  test.setTimeout(60000)
  const btn = (name: string) => page.getByRole('button', { name, exact: true })
  const picker = page.getByLabel('切换项目').filter({ visible: true })
  const selected = picker.locator('option:checked')
  const rows = page.locator('.inbox .item')
  const row = (name: string) => rows.filter({ hasText: name })
  const first = '设计移动端导航'
  const second = '检查订单同步进度'
  const third = '检查浅色和深色模式下的窄屏布局与横向滚动'
  const search = page.getByLabel('搜索会话')
  await withProjects(async (url, finish) => {
    await page.goto(url)
    await expect(selected).toHaveText('全部项目')
    async function create(title: string, pin = false) {
      await btn('新建会话').click()
      await page.getByLabel('继续对话').fill(title)
      await btn('发送').click()
      await expect(page.locator('.outgoing')).toContainText(title)
      if (title.startsWith('检查')) await expect(btn('中断任务')).toBeVisible()
      else await expect(page.getByText('已处理完成')).toBeVisible()
      await btn('会话列表').click()
      await expect(row(title)).toBeVisible()
      if (pin) await row(title).getByRole('button', { name: /^置顶 / }).click()
    }
    await picker.selectOption({ label: '项目甲' })
    await create(first, true)
    await create('整理变更日志')
    await create(third)
    await picker.selectOption({ label: '项目乙' })
    await create(second, true)
    await create('更新接口文档')
    await create('准备发布说明')
    await expect(rows).toHaveCount(3)
    await expect(row(first)).toHaveCount(0)
    await btn('返回全部项目').click()
    await expect(rows).toHaveCount(6)
    await page.reload()
    await expect(selected).toHaveText('全部项目')
    await expect(rows).toHaveCount(6)
    await expect(page.locator('.inbox h2')).toHaveText(['置顶', '最近'])
    await expect(page.locator('.inbox section').first().locator('.item')).toHaveCount(2)
    await expect(row(second)).toHaveCount(1)
    await expect(row(second)).toContainText('项目乙')
    await expect(row(second)).toContainText('进行中')
    await expect(row(first)).toContainText('项目甲')
    await expect(rows.nth(2)).toContainText(third)
    // Keep local machine names out of screenshots in the documentation.
    await page.locator('.context small').evaluate((label) => {
      label.lastChild!.textContent = '演练电脑'
    })
    await page.screenshot({ path: resolve('..', '.local', browserName + '-overview.png') })
    await search.fill('项目乙')
    await expect(rows).toHaveCount(3)
    await row(second).locator('.thread-link').click()
    await expect(page.locator('.outgoing')).toContainText(second)
    await expect(page.locator('header')).toContainText('项目乙')
    await page.getByLabel('继续对话').fill('保留这条草稿')
    await btn('会话列表').click()
    await expect(selected).toHaveText('全部项目')
    await expect(search).toHaveValue('项目乙')
    await search.clear()
    await row(second).getByRole('button', { name: /^取消置顶 / }).click()
    await expect(rows.nth(1)).toContainText('进行中')
    await expect(row(second)).toHaveCount(1)
    await page.setViewportSize({ width: 320, height: 640 })
    await expect
      .poll(() => page.locator('.inbox').evaluate((el) => el.scrollWidth <= el.clientWidth))
      .toBeTruthy()
    await picker.selectOption({ label: '项目乙' })
    await expect(rows).toHaveCount(3)
    await expect(search).toHaveValue('')
    await row(second).locator('.thread-link').click()
    await expect(page.getByLabel('继续对话')).toHaveValue('保留这条草稿')
    await btn('会话列表').click()
    await expect(selected).toHaveText('项目乙')
    await picker.selectOption({ label: '全部项目' })
    await expect(rows).toHaveCount(6)
    finish()
    await expect(page.locator('.inbox .good')).toHaveCount(0, { timeout: 9000 })
    const pinnedId = await page.evaluate(() => {
      const key = Object.keys(localStorage).find((k) => k.startsWith('tl.pin.'))!
      return JSON.parse(localStorage.getItem(key)!)[0]
    })
    await page.goto(new URL('/?thread=' + encodeURIComponent(pinnedId), url).href)
    await expect(page.locator('.outgoing')).toContainText(first)
    await expect(page.locator('header')).toContainText('项目甲')
    await btn('会话列表').click()
    await expect(selected).toHaveText('全部项目')
  })
})

test('生成图和项目图片随滚动展示，打开原图重新校验', async ({ page, browserName }) => {
  test.setTimeout(45000)
  const btn = (name: string) => page.getByRole('button', { name, exact: true })
  await withProjects(async (url, _, temp) => {
    const id = execFileSync('go', ['run', './web/tests/seed_image.go', temp], {
      cwd: resolve('..'),
      encoding: 'utf8',
    })
    const external: string[] = []
    await page.route('https://example.org/**', (route) => {
      external.push(route.request().url())
      return route.abort()
    })
    const bytes: number[] = []
    page.on('response', async (response) => {
      if (response.request().method() === 'POST') {
        try {
          bytes.push((await response.body()).byteLength)
        } catch {}
      }
    })
    await page.goto(url)
    await expect(btn('新建会话')).toBeVisible()
    await page.goto(new URL('/?thread=' + id, url).href)
    await expect(btn('配色示例')).toBeVisible({ timeout: 10000 })
    await expect(btn('查看生成的图片')).toBeVisible()
    const inline = async (name: string) => {
      const button = btn(name)
      await expect(button).toBeVisible()
      await button.scrollIntoViewIfNeeded()
      const img = button.locator('img')
      await expect(img).toBeVisible()
      await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(512)
      expect(await button.evaluate((el) => el.getBoundingClientRect().right <= innerWidth)).toBe(true)
    }
    await inline('viewed.png')
    await inline('查看原稿')
    await inline('配色示例')
    await inline('查看生成的图片')
    await page.locator('.context small').evaluate((el) => { el.textContent = '项目甲 · 演练电脑' })
    await page.screenshot({ path: resolve('..', '.local', browserName + '-inline.png') })
    const size = readFileSync(resolve('public/icon-512.png')).length
    expect(bytes.length).toBeGreaterThan(0)
    expect(Math.max(...bytes)).toBeGreaterThanOrEqual(size)
    const viewer = page.getByRole('dialog', { name: '查看图片' })
    const check = async (name: string) => {
      const start = bytes.length
      await btn(name).click()
      await expect(viewer.getByText('512 × 512')).toBeVisible()
      await expect.poll(() => bytes.slice(start).some((n) => n >= size)).toBe(true)
      await expect(viewer.locator('img')).toHaveCount(1)
      if (name === '查看生成的图片')
        await page.screenshot({ path: resolve('..', '.local', browserName + '-image.png') })
      await btn('放大图片').click()
      await expect(viewer.locator('.viewer-body.zoom')).toBeVisible()
      await btn('适应屏幕').click()
      await btn('关闭图片').click()
      await expect(viewer).toHaveCount(0)
    }
    await check('查看生成的图片')
    await check('配色示例')
    await check('查看原稿')
    await check('viewed.png')
    await page.setViewportSize({ width: 1366, height: 850 })
    await check('viewed.png')
    const failure = async (name: string, reason: string) => {
      await btn(name).click()
      await expect(viewer.getByRole('alert')).toContainText(reason)
      await expect(viewer.locator('img')).toHaveCount(0)
      await btn('关闭图片').click()
    }
    await failure('直接引用隐藏路径', '受保护')
    await failure('不存在的图', '移走或删除')
    await failure('无效格式', '格式不受支持')
    await failure('文件过大', '超过 12 MiB')
    writeFileSync(join(temp, 'folder-0/nested/.local/screens/viewed.png'), 'replacement')
    await failure('viewed.png', '已被修改')
    await page.setViewportSize({ width: 390, height: 844 })
    await btn('连接详情').click()
    await btn('项目文件').click()
    await check('样图 1.png')
    await btn('返回').click()
    await expect(btn('查看生成的图片')).toBeVisible()
    await btn('会话列表').click()
    await page.locator('.thread-link').first().click()
    await check('查看生成的图片')
    expect(external).toEqual([])
  })
})

test('自定义通知渠道按事件保存、刷新、暂停与删除，地址和令牌不回显', async ({
  page,
  browserName,
}) => {
  await page.setViewportSize({ width: 360, height: 800 })
  await withProjects(async (url, _, temp) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    const open = async () => {
      await btn('连接详情').click()
      await btn('设备与通知').click()
    }
    await page.goto(url)
    await open()
    const section = page.locator('.channels')
    await expect(section).toContainText('撤销配对后仍会发送通知')
    await section.getByRole('button', { name: /添加通知渠道/ }).click()
    const type = section.getByLabel('渠道类型')
    await expect(type.locator('option')).toHaveCount(11)
    await type.selectOption('dingtalk')
    await expect(section).toContainText('阿里公共 DNS')
    await type.selectOption('pushplus')
    await section.getByLabel('PushPlus Token').fill('privateFixtureKey')
    await type.selectOption('webhook')
    await expect(section).not.toContainText('阿里公共 DNS')
    const token = section.getByLabel(/Bearer Token/)
    await expect(token).toHaveValue('')
    await section.getByLabel('渠道名称').fill('机主备用')
    await section.getByLabel('HTTPS 接收地址').fill('https://127.0.0.1/private')
    await token.fill('privateFixtureKey')
    await btn('任务结束').click()
    await btn('保存并启用').click()
    await expect(section.getByRole('status')).toContainText('请检查地址')
    await section.getByLabel('HTTPS 接收地址').fill('https://hooks.example.com/private')
    await btn('保存并启用').click()
    const sw = section.getByRole('switch')
    await expect(sw).toBeChecked()
    await expect(section.locator('.channel')).toContainText('待审批、待回答、任务失败')
    await expect(section.locator('.channel')).not.toContainText('任务结束')
    await sw.click()
    await expect(sw).not.toBeChecked()
    await page.reload()
    await open()
    await expect(sw).not.toBeChecked()
    await expect(section).not.toContainText('private')
    expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]))).not.toContain(
      'privateFixtureKey',
    )
    await btn('编辑').click()
    await section.getByLabel('更换接收地址与凭据').check()
    await expect(token).toHaveValue('')
    await expect(section.getByLabel('HTTPS 接收地址')).toHaveValue('')
    await section.getByLabel('更换接收地址与凭据').uncheck()
    await btn('任务结束').click()
    await btn('保存修改').click()
    await expect(section.locator('.channel')).toContainText('任务结束')
    await sw.click()
    await expect(sw).toBeChecked()
    expect(await section.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
    await section.screenshot({ path: resolve('../.local', browserName + '-channels.png') })
    await btn('发送记录').click()
    await expect(section.locator('.delivery')).toContainText('暂无记录')
    // Only seed the disposable profile. No real credentials, DNS or requests.
    const { DatabaseSync } = await import('node:sqlite')
    const db = new DatabaseSync(join(temp, 'profile', 'devices.sqlite'))
    try {
      db.exec(`PRAGMA busy_timeout=4000;
        INSERT INTO channel_receipts(channel,event,result,first_result,elapsed,skipped,at) SELECT id,'approval','http:401','',220,0,unixepoch()-60 FROM channels;
        INSERT INTO channel_receipts(channel,event,result,first_result,elapsed,skipped,at) SELECT id,'failed','accepted','http:429',1423,2,unixepoch()-30 FROM channels;
        INSERT INTO channel_receipts(channel,event,result,first_result,elapsed,skipped,at) SELECT id,'test','accepted','',180,0,unixepoch() FROM channels;`)
    } finally {
      db.close()
    }
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await expect(section.locator('.delivery li')).toHaveCount(3)
    await expect(section.locator('.delivery li').first()).toContainText('测试')
    await expect(section.locator('.metrics')).toContainText('已受理 2')
    await expect(section.locator('.metrics')).toContainText('未确认 1')
    await expect(section.locator('.metrics')).toContainText('另跳过 2 条')
    await expect(section.locator('.delivery li').nth(1)).toContainText('已重试一次')
    await expect(section.locator('.delivery li').nth(1)).toContainText('1.4 秒')
    await expect(section.locator('.delivery li').last()).toContainText('HTTP 401')
    expect(await section.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
    await section.screenshot({ path: resolve('../.local', browserName + '-receipts.png') })
    const history = new DatabaseSync(join(temp, 'profile', 'devices.sqlite'))
    try {
      history.exec(`PRAGMA busy_timeout=4000;
        INSERT INTO channel_receipts(channel,event,result,elapsed,at) SELECT id,'test','fakeip',12,unixepoch() FROM channels;
        INSERT INTO channel_receipts(channel,event,result,elapsed,at) SELECT id,'test','fakeip_dns',2100,unixepoch() FROM channels;`)
    } finally {
      history.close()
    }
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
    await expect(section.locator('.delivery li').first()).toContainText('备用解析失败')
    await expect(section.locator('.delivery li').nth(1)).toContainText('Fake-IP 排除列表')
    expect(await section.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy()
    await btn('发送记录').click()
    await expect(section.locator('.delivery')).toHaveCount(0)
    await btn('编辑').click()
    await section.getByLabel('更换接收地址与凭据').check()
    await section.getByLabel('HTTPS 接收地址').fill('https://other.example.org/test')
    await btn('保存修改').click()
    await btn('发送记录').click()
    await expect(section.locator('.delivery')).toContainText('暂无记录')
    page.once('dialog', (d) => d.accept())
    await btn('删除 机主备用').click()
    await expect(section.getByRole('status')).toContainText('已删除')
    await expect(sw).toHaveCount(0)
  })
})

test('机主检查默认认证并按会话刷新模型，保留草稿和配对', async ({ page, browserName }) => {
  await withProjects(async (url) => {
    await page.setViewportSize({ width: 360, height: 790 })
    await page.goto(url)
    const button = (name: string) => page.getByRole('button', { name, exact: true })
    const dialog = page.getByRole('dialog')
    await button('连接详情').click()
    await expect(dialog).toContainText('电脑端供应商配置')
    await button('刷新认证状态').click()
    await expect(dialog).toContainText('电脑端供应商配置')
    await button('关闭').click()
    await button('新建会话').click()
    await button('项目甲').click()
    const draft = page.getByLabel('继续对话')
    await draft.fill('保留这条草稿')
    await page.getByRole('button', { name: /选择模型/ }).click()
    await expect(dialog).toContainText('电脑端供应商配置')
    await expect(dialog).toContainText('跟随 Codex 会沿用电脑端设置')
    await button('完成').click()
    await expect(draft).toHaveValue('保留这条草稿')
    await button('发送').click()
    await expect(page.locator('.reply').last()).toContainText('已处理完成')
    await page.getByRole('button', { name: /选择模型/ }).click()
    await expect(dialog).toContainText('跟随 Codex 会沿用电脑端设置')
    await button('刷新认证状态').click()
    await expect(dialog).toContainText('电脑端供应商配置')
    await expect(dialog).toContainText('跟随 Codex 会沿用电脑端设置')
    expect(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth)).toBe(true)
    await page.screenshot({ path: resolve('../.local', browserName + '-codex-auth.png') })
    await button('完成').click()
    await page.reload()
    await expect(button('连接详情')).toBeVisible()
  })
})

test('模型报错随会话同步并脱敏，刷新和下一轮保留失败原因', async ({ page }) => {
  await withProjects(async (url) => {
    await page.goto(url)
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await btn('新建会话').click()
    await btn('项目甲').click()
    await page.getByLabel('继续对话').fill('演示模型失败')
    await btn('发送').click()
    const issue = page.locator('.turn-issue')
    await expect(issue).toContainText('模拟模型报错', { timeout: 15000 })
    await expect(issue).not.toContainText('private-demo-credential')
    await expect(issue).toContainText('本轮任务失败')
    await page.reload()
    await page.getByRole('button', { name: /^演示模型失败/ }).click()
    await expect(issue).toContainText('模拟模型报错')
    await page.getByLabel('继续对话').fill('恢复任务')
    await btn('发送').click()
    await expect(page.locator('.reply').last()).toContainText('已处理完成')
    await expect(issue).toHaveCount(1)
    await expect(issue).toContainText('模拟模型报错')
  })
})

test('Mermaid 架构图按需绘制、双向连接、放大、导出与源码回退', async ({ page }) => {
  await withProjects(async (url) => {
    const workers: string[] = []
    const external: string[] = []
    const errors: string[] = []
    page.on('pageerror', (err) => errors.push(err.name))
    page.on('response', (res) => {
      if (res.url().includes('/assets/diagram.worker-'))
        workers.push(res.headers()['content-encoding'])
    })
    await page.route('https://**/*', (route) => {
      external.push(route.request().url())
      return route.abort()
    })
    await page.goto(url)
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await btn('新建会话').click()
    await btn('项目甲').click()
    await page.getByLabel('继续对话').fill('绘制架构图')
    expect(workers).toEqual([])
    await btn('发送').click()
    const cards = page.locator('.reply .diagram')
    await expect(cards).toHaveCount(4, { timeout: 15000 })
    const first = cards.first()
    const img = first.locator('.preview img')
    await first.scrollIntoViewIfNeeded()
    await expect(img).toBeVisible()
    const svg = await img.evaluate(async (element: HTMLImageElement) => {
      await element.decode()
      return decodeURIComponent(element.src.split(',')[1])
    })
    expect(svg.match(/class="node"/g)).toHaveLength(9)
    expect(svg.match(/marker-start="url\(#arrowhead-start\)"/g)).toHaveLength(6)
    expect(svg).toContain('自托管公网服务器')
    expect(svg).toContain('ThreadKite Agent')
    await first.screenshot({ path: test.info().outputPath('mermaid.png') })
    expect(svg).toContain('HTTPS + Go Relay')
    expect(svg).not.toMatch(/@import|auto-start-reverse|<script/i)
    expect(workers).toEqual(['gzip'])
    await first.getByText('源码', { exact: true }).click()
    await expect(first.locator('pre')).toHaveText(architecture)
    await first.getByText('图表', { exact: true }).click()
    await img.click()
    await expect(btn('适应屏幕')).toBeVisible()
    await btn('适应屏幕').click()
    await btn('放大图表').click()
    await btn('关闭图表').click()
    const wait = page.waitForEvent('download')
    await first.getByLabel('下载图表 PNG').click()
    const file = await wait
    expect(file.suggestedFilename()).toBe('ThreadKite-diagram.png')
    await file.saveAs(test.info().outputPath('architecture.png'))
    expect(
      readFileSync(await file.path())
        .subarray(0, 8)
        .toString('hex'),
    ).toBe('89504e470d0a1a0a')
    for (const width of [320, 390, 1366]) {
      await page.setViewportSize({ width, height: 844 })
      expect(
        await page.locator('.history').evaluate((el) => el.scrollWidth <= el.clientWidth),
      ).toBe(true)
    }
    await cards.nth(1).scrollIntoViewIfNeeded()
    await expect(cards.nth(1).locator('.preview img')).toBeVisible()
    await cards.last().scrollIntoViewIfNeeded()
    await expect(cards.nth(2).locator('pre')).toContainText('未支持的格式')
    await expect(cards.last().locator('pre')).toContainText('tracker.png')
    await expect(
      page.locator('.diagram script, .diagram iframe, .diagram img[src^="https:"]'),
    ).toHaveCount(0)
    await expect(page.locator('.snippet pre')).toContainText('const ok = true')
    expect(external).toEqual([])
    expect(errors).toEqual([])
  })
})

test.describe('宽屏工作区', () => {
  test.use({ viewport: { width: 1366, height: 850 }, hasTouch: false })
  test('文件拖入草稿、上传到电脑并下载原始产物', async ({ page, browserName }) => {
    test.setTimeout(qa ? 110000 : 70000)
    await withProjects(async (url, _, temp) => {
      const btn = (name: string) => page.getByRole('button', { name, exact: true })
      const project = join(temp, 'folder-0')
      const output = Buffer.alloc(qa ? 28 * 1024 * 1024 + 17 : 1100201, 0x86)
      output[9] = 12
      writeFileSync(join(project, '交付 结果.zip'), output)
      const exported = join(temp,'exports','export.csv')
      writeFileSync(exported,'编号,值\n1,测试')
      writeFileSync(join(project,'preview.svg'),'<svg xmlns="http://www.w3.org/2000/svg" width="56" height="38"/>')
      mkdirSync(join(project, 'subproject/.local/packages'), { recursive: true })
      writeFileSync(join(project, 'subproject/.local/packages/build.zip'), output)
      if (qa) {
        await expect
          .poll(async () => (await page.goto(relayOrigin).catch(() => null))?.status(), {
            timeout: 15000,
          })
          .toBe(200)
        await page.goto('about:blank')
      }
      try { await page.goto(url) }
      catch { throw Error('Could not open the attachment fixture') }
      await btn('项目甲').click()
      const draft = page.getByLabel('继续对话')
      await page.locator('.machine > span').evaluate((el) => {
        el.firstChild!.textContent = '演练电脑'
      })
      await draft.fill('核对传输附件')
      await draft.evaluate((el) => {
        const dt = new DataTransfer()
        dt.items.add(new File([new Uint8Array(1100100).fill(37)], '工作表 1.xlsx'))
        dt.items.add(new File(['second'], '备注.txt'))
        for (const type of ['dragenter', 'dragover', 'drop'])
          el.dispatchEvent(
            new DragEvent(type, { dataTransfer: dt, bubbles: true, cancelable: true }),
          )
      })
      await expect(btn('移除 工作表 1.xlsx')).toBeVisible()
      await btn('移除 备注.txt').click()
      await page.locator('input[multiple]').setInputFiles(resolve('public/icon-192.png'))
      await expect(page.locator('.draft-file')).toHaveCount(2)
      expect(existsSync(join(temp, 'received.json'))).toBe(false)
      await page.screenshot({ path: resolve('../.local/files', browserName + '-attachments.png') })
      let largeChunks = 0
      if (!qa)
        await page.route('**/api/link/*', async (route) => {
          if ((route.request().postDataBuffer()?.length || 0) > 600000 && ++largeChunks === 1) {
            // Commit the first chunk, then lose the encrypted acknowledgement.
            const response = await route.fetch()
            expect(response.ok()).toBe(true)
            await route.abort()
          } else await route.continue()
        })
      await btn('发送').click()
      await expect(page.getByRole('button', { name: /下载.*交付 结果\.zip/ })).toBeVisible({ timeout: 20000 })
      await expect(page.locator('.draft-file')).toHaveCount(0)
      if (!qa) expect(largeChunks).toBe(2)
      const received = JSON.parse(readFileSync(join(temp, 'received.json'), 'utf8'))
      const messages = received.input
        .filter((item: any) => item.role === 'user')
        .flatMap((item: any) => item.content)
      const text = messages.find((item: any) => item.text?.includes('[ThreadKite 本机附件]'))?.text
      expect(!!text).toBe(true)
      const paths: string[] = JSON.parse(text.split('[ThreadKite 本机附件]\n')[1].split('\n')[0])
      expect(paths).toHaveLength(2)
      for (const path of paths) expect(path.startsWith(temp + '/')).toBeTruthy()
      expect(readFileSync(paths[0]).equals(Buffer.alloc(1100100, 37))).toBe(true)
      expect(readFileSync(paths[1]).equals(readFileSync(resolve('public/icon-192.png')))).toBe(true)
      expect(messages.some((item: any) => item.type === 'input_image')).toBeTruthy()
      await expect(page.locator('.outgoing').first()).not.toContainText('ThreadlineAttachments')
      await expect(page.locator('.conversation header')).not.toContainText('ThreadKite 本机附件')
      await expect(page.locator('.sent-file')).toHaveCount(2)
      await expect(page.locator('.outgoing .inline-picture img').first()).toBeVisible()
      await page.locator('.machine > span').evaluate((el) => {
        el.firstChild!.textContent = '演练电脑'
      })
      await page.screenshot({ path: resolve('../.local/files', browserName + '-artifacts.png') })
      async function download(name: string, expected: Buffer) {
        const wait = page.waitForEvent('download', { timeout: qa ? 25000 : 10000 })
        await page
          .getByRole('button', {
            name: new RegExp('下载.*' + name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')),
          })
          .click()
        const file = await wait
        expect(file.suggestedFilename()).toBe(downloadName(browserName, name))
        expect(readFileSync(await file.path()).equals(expected)).toBe(true)
      }
      await download('交付 结果.zip', output)
      await download('build.zip', output)
      await download('export.csv', Buffer.from('编号,值\n1,测试'))
      await btn('预览 export.csv').click()
      await expect(page.locator('dialog.file-view td').last()).toHaveText('测试')
      await btn('关闭文件预览').click()
      writeFileSync(exported, 'updated')
      await btn('预览 export.csv').click()
      await expect(page.locator('dialog.file-view')).toContainText('无法预览')
      await btn('关闭文件预览').click()
      await btn('打开项目文件').click()
      await download('readme.txt', Buffer.from('项目甲的内容'))
      await page.locator('.browser-entry .row').filter({hasText:'preview.svg'}).click()
      await expect.poll(()=>page.locator('dialog.file-view img').evaluate((el:HTMLImageElement)=>el.naturalWidth)).toBe(56)
      await btn('关闭文件预览').click()
      await btn('返回').click()
      await page.setViewportSize({ width: 360, height: 800 })
      await page
        .locator('input[multiple]')
        .setInputFiles({ name: 'only.txt', mimeType: 'text/plain', buffer: Buffer.from('extra') })
      await expect(btn('发送')).toBeEnabled()
      await btn('发送').click()
      await expect(page.locator('.outgoing').last()).toContainText('only.txt', { timeout: 12000 })
      expect(await page.evaluate(() => document.body.scrollWidth <= innerWidth)).toBeTruthy()
    })
  })
  test('侧栏筛选不改变对话、草稿和工具的项目，跨断点保持状态', async ({ page, browserName }) => {
    test.setTimeout(60000)
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    const sidebar = page.locator('.sessions')
    const picker = sidebar.getByLabel('切换项目')
    const search = sidebar.getByLabel('搜索会话')
    const draft = page.getByLabel('继续对话')
    const heading = page.locator('.conversation header')
    const row = (name: string) => sidebar.locator('.item').filter({ hasText: name })
    const shot = async (name: string) => {
      await page.mouse.move(730, 5)
      await page.locator('.machine > span').evaluate((el) => {
        el.firstChild!.textContent = '演练电脑'
      })
      await page.screenshot({ path: resolve('..', '.local', browserName + '-' + name + '.png') })
    }
    const first = '设计移动端导航'
    const second = '检查订单同步进度'
    const active = '整理移动端布局，适配平板和桌面窗口'
    const sentence = '请保留现在的选择，在手机和平板上都使用同一份草稿，切换窗口时继续编辑。'
    let documents = 0
    page.on('request', (r) => {
      if (r.resourceType() === 'document') documents++
    })
    await withProjects(async (url, finish) => {
      async function create(prompt: string) {
        await draft.fill(prompt)
        await btn('发送').click()
        await expect(page.locator('.outgoing')).toContainText(prompt)
        if (prompt === second) await expect(btn('中断任务')).toBeVisible()
        else await expect(page.locator('.reply').last()).toBeVisible()
        await expect(row(prompt).locator('[aria-current="page"]')).toBeVisible()
      }
      await page.goto(url)
      await expect(sidebar).toBeVisible()
      await shot('welcome')
      await btn('项目甲').click()
      await expect(draft).toBeVisible()
      await shot('compose')
      await create(first)
      await row(first).getByRole('button', { name: /^置顶 / }).click()
      await btn('新建会话').click()
      await create('更新接口文档')
      await picker.selectOption({ label: '全部项目' })
      await btn('新建会话').click()
      await page.getByRole('dialog').getByRole('button', { name: '项目乙' }).click()
      await create('准备发布说明')
      await btn('新建会话').click()
      await create(second)
      await picker.selectOption({ label: '项目甲' })
      await btn('新建会话').click()
      await create(active)
      await picker.selectOption({ label: '全部项目' })
      await expect(row(second)).toContainText('进行中')
      await expect(row(active)).toContainText('项目甲')
      await expect(page.locator('.reply pre')).toContainText('max-width')
      await expect(page.locator('.thinking')).toHaveCount(0)
      await expect(row(active)).not.toContainText('进行中', { timeout: 10000 })
      await shot('desktop')
      await draft.fill(sentence)
      await picker.selectOption({ label: '项目乙' })
      await expect(row(active)).toHaveCount(0)
      await expect(row(second)).toBeVisible()
      await search.fill('订单')
      await expect(sidebar.locator('.item')).toHaveCount(1)
      await expect(heading).toContainText('项目甲')
      await expect(draft).toHaveValue(sentence)
      await btn('打开项目文件').click()
      await expect(sidebar).toBeVisible()
      await expect(page.locator('.tool-title small')).toHaveText('项目甲')
      await btn('readme.txt').click()
      await expect(page.getByText('项目甲的内容')).toBeVisible()
      await btn('返回').click()
      await btn('打开终端').click()
      await expect(page.locator('.tool-title small')).toHaveText('项目甲')
      await btn('启动本机终端').click()
      await page.getByPlaceholder('输入命令').fill('pwd')
      await btn('运行命令').click()
      await expect(page.getByText(/folder-0/)).toBeVisible()
      await btn('结束终端').click()
      await btn('返回').click()
      await btn('打开网页预览').click()
      await expect(page.locator('.tool-title small')).toHaveText('项目甲')
      await expect(btn('刷新端口')).toBeVisible()
      await row(second).locator('.thread-link').click()
      await expect(heading).toContainText('项目乙')
      await expect(draft).toHaveValue('')
      await picker.selectOption({ label: '全部项目' })
      await row(active).locator('.thread-link').click()
      await expect(draft).toHaveValue(sentence)
      await expect(page.locator('.reply pre')).toBeVisible()
      await search.fill('布局')
      for (const width of [1024, 840, 839, 390, 320, 1440]) {
        await page.setViewportSize({ width, height: width === 840 ? 550 : 810 })
        await expect(sidebar).toHaveCount(width >= 840 ? 1 : 0)
        await expect(btn('会话列表')).toHaveCount(width < 840 ? 1 : 0)
        await expect(draft).toHaveValue(sentence)
        await expect
          .poll(() => draft.evaluate((el) => el.scrollHeight <= el.clientHeight + 1))
          .toBe(true)
        await expect(heading).toContainText('项目甲')
        await expect(page.locator('.outgoing')).toContainText(active)
        await expect
          .poll(() =>
            page.evaluate(() =>
              Array.from(
                document.querySelectorAll(
                  'html, .workspace, .inbox, .surface, .history, footer, form',
                ),
              )
                .filter((el) => el.scrollWidth > el.clientWidth + 1)
                .map((el) => el.className),
            ),
          )
          .toEqual([])
        if (width >= 840) {
          await expect(search).toHaveValue('布局')
          await expect(row(active).locator('[aria-current="page"]')).toBeVisible()
          const left = (await sidebar.boundingBox())!
          const right = (await heading.boundingBox())!
          expect(left.x).toBe(0)
          expect(left.width).toBeGreaterThanOrEqual(264)
          expect(right.x).toBeCloseTo(left.width, 0)
          expect((await draft.boundingBox())!.width).toBeLessThanOrEqual(800)
          if (width === 840) await shot('tablet')
        }
      }
      expect(documents).toBe(1)
      await search.clear()
      await expect(row(second)).toContainText('进行中')
      finish()
      await expect(row(second)).not.toContainText('进行中', { timeout: 12000 })
    })
  })
})

test('机主项目动态加入和移除，保留现有配对和草稿', async ({ page }) => {
  test.setTimeout(70000)
  page.setDefaultTimeout(5000)
  await page.setViewportSize({ width: 1200, height: 800 })
  await withProjects(async (url, _, temp) => {
    const picker = page.locator('.sessions').getByLabel('切换项目')
    const draft = page.getByLabel('继续对话')
    const button = (name: string) => page.getByRole('button', { name, exact: true })
    let documents = 0
    page.on('request', (r) => {
      if (r.resourceType() === 'document') documents++
    })
    await page.goto(url)
    await button('项目甲').click()
    await draft.fill('留在固定项目')
    const folder = join(temp, 'new project')
    mkdirSync(folder)
    writeFileSync(join(folder, 'note.txt'), '仅限机主')
    const syncFile = join(temp, 'owner.json')
    writeFileSync(syncFile, JSON.stringify([{ name: '新增项目', path: folder }]), { mode: 0o600 })
    await expect(picker.locator('option')).toHaveCount(4, { timeout: 24000 })
    await expect(draft).toHaveValue('留在固定项目')
    await picker.selectOption({ label: '新增项目 · 仅机主' })
    await button('新建会话').click()
    await expect(draft).toHaveValue('')
    await button('打开项目文件').click()
    await button('note.txt').click()
    await expect(page.getByText('仅限机主', { exact: true })).toBeVisible()
    await button('返回').click()
    await expect(draft).toBeVisible()
    await draft.fill('新建一个演练任务')
    await expect(draft).toHaveValue('新建一个演练任务')
    await expect(button('发送')).toBeEnabled()
    await button('发送').click()
    await expect(page.getByText('已处理完成')).toBeVisible()
    writeFileSync(syncFile, '[]')
    await expect(picker.locator('option')).toHaveCount(3, { timeout: 25000 })
    await expect(page.locator('.outgoing')).toHaveCount(0)
    await button('项目甲').click()
    await expect(draft).toHaveValue('留在固定项目')
    expect(documents).toBe(1)
  }, true)
})

test('附件粘贴、取消传输保留草稿、切换隔离和图片原件', async ({ page, browserName }) => {
  test.setTimeout(55000)
  await page.setViewportSize({ width: 1180, height: 790 })
  await withProjects(async (url, _, temp) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await page.goto(url)
    await btn('项目甲').click()
    const editor = page.getByLabel('继续对话')
    await editor.fill('核对传输附件')
    await editor.evaluate((el) => {
      const dt = new DataTransfer()
      dt.items.add(new File([new Uint8Array(600000)], '粘贴文件.pdf'))
      const paste = new Event('paste', { bubbles: true, cancelable: true })
      Object.defineProperty(paste, 'clipboardData', { value: dt })
      el.dispatchEvent(paste)
    })
    await expect(btn('移除 粘贴文件.pdf')).toBeVisible()
    let release!: () => void
    const hold = new Promise<void>((resolve) => {
      release = resolve
    })
    let waiting = false
    await page.route('**/api/link/*', async (route) => {
      if ((route.request().postDataBuffer()?.length || 0) > 500000) {
        waiting = true
        await hold
      }
      await route.continue().catch(() => {})
    })
    try {
      await btn('发送').click()
      await expect.poll(() => waiting).toBe(true)
      await btn('取消上传').click()
      await expect(page.getByText(/已取消上传/)).toBeVisible()
      await expect(btn('移除 粘贴文件.pdf')).toBeVisible()
      await expect(editor).toHaveValue('核对传输附件')
      expect(existsSync(join(temp, 'received.json'))).toBe(false)
    } finally {
      release()
    }
    await btn('新建会话').click()
    await expect(page.locator('.draft-file')).toHaveCount(0)
    await btn('打开项目文件').click()
    await btn('样图 1.png').click()
    const wait = page.waitForEvent('download', { timeout: 9000 })
    await btn('下载图片').click()
    const file = await wait
    expect(file.suggestedFilename()).toBe(downloadName(browserName, '样图 1.png'))
    expect(
      readFileSync(await file.path()).equals(readFileSync(resolve('public/icon-512.png'))),
    ).toBeTruthy()
  })
})

test('原图分块丢包仅补传缺块，校验原件，切换版本时停止', async ({ page }) => {
  await withProjects(async (url, _, temp) => {
    const path = join(temp, 'folder-0', '大图.png')
    const data = Buffer.concat([
      readFileSync(resolve('public/icon-512.png')),
      Buffer.alloc(2 * 512 * 1024, 43),
    ])
    writeFileSync(path, data)
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await page.goto(url)
    await btn('新建会话').click()
    await btn('项目甲').click()
    await btn('连接详情').click()
    await btn('项目文件').click()
    let packets = 0,
      changed = false
    await page.route('**/api/link/*', async (route) => {
      const response = await route.fetch()
      const size = (await response.body()).byteLength
      if (size > 600000) {
        expect(size).toBeLessThan(705000)
        packets++
        if (changed && packets === 1) writeFileSync(path, Buffer.concat([data, Buffer.alloc(1)]))
        if (!changed && packets === 2) {
          await route.abort()
          return
        }
      }
      await route.fulfill({ response })
    })
    await btn('大图.png').click()
    const viewer = page.getByRole('dialog', { name: '查看图片' })
    await expect(viewer).toContainText('512 × 512')
    expect(packets).toBe(3)
    const image = viewer.locator('img')
    await expect(image).toHaveAttribute('src', /^blob:/)
    const src = await image.getAttribute('src')
    const saved = page.waitForEvent('download')
    await btn('下载图片').click()
    expect(readFileSync(await (await saved).path()).equals(data)).toBe(true)
    await btn('关闭图片').click()
    await expect
      .poll(() =>
        page.evaluate(
          (url) =>
            fetch(url!).then(
              () => false,
              () => true,
            ),
          src,
        ),
      )
      .toBe(true)
    changed = true
    packets = 0
    await btn('大图.png').click()
    await expect(viewer.getByRole('alert')).toContainText('已被修改')
    await expect(image).toHaveCount(0)
    expect(packets).toBe(1)
  })
})

test('桌面端全局快捷键支持搜索、新建、工具面板、Esc 关闭与中断，且组合输入期间跳过', async ({
  page,
}) => {
  test.setTimeout(55000)
  await page.setViewportSize({ width: 1280, height: 800 })
  await withProjects(async (url) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    const mod = process.platform === 'darwin' ? 'Meta' : 'Control'
    const search = page.getByLabel('搜索会话')
    const draft = page.getByLabel('继续对话')
    const toolTitle = page.locator('.tool-title')
    await page.goto(url)
    await expect(btn('新建会话')).toBeVisible()
    await expect(btn('新建会话')).toHaveAttribute('title', /新建会话 \((?:⌥N|Alt\+N)\)/)

    // Alt+N in overview opens the project selection dialog; native Escape closes it.
    await page.keyboard.press('Alt+n')
    await expect(page.locator('dialog[open]')).toContainText('选择新会话的项目')
    await page.keyboard.press('Escape')
    await expect(page.locator('dialog[open]')).toHaveCount(0)

    // Select a project and check desktop tool shortcut hints.
    await btn('项目甲').click()
    await expect(draft).toBeVisible()
    await expect(btn('打开项目文件')).toHaveAttribute('title', /项目文件 \((?:⌘⇧F|Ctrl\+Shift\+F)\)/)
    await expect(btn('查看 Git 改动')).toHaveAttribute('title', /Git 改动 \((?:⌘⇧D|Ctrl\+Shift\+D)\)/)
    await expect(btn('打开终端')).toHaveAttribute('title', /终端 \((?:⌃`|Ctrl\+`)\)/)

    // Cmd/Ctrl+K focuses and selects existing search query.
    await search.fill('已有关键词')
    await draft.focus()
    await page.keyboard.press(`${mod}+k`)
    await expect(search).toBeFocused()
    expect(
      await search.evaluate((el: HTMLInputElement) =>
        el.value.slice(el.selectionStart ?? 0, el.selectionEnd ?? 0),
      ),
    ).toBe('已有关键词')
    await search.fill('')
    await search.evaluate((el) => el.blur())

    // Tool panel toggles: Files, Git, Shell.
    await page.keyboard.press(`${mod}+Shift+F`)
    await expect(toolTitle).toContainText('项目文件')
    await expect(btn('readme.txt')).toBeVisible()
    await page.keyboard.press(`${mod}+Shift+F`)
    await expect(toolTitle).toHaveCount(0)
    await expect(draft).toBeVisible()

    await page.keyboard.press(`${mod}+Shift+D`)
    const drawer = page.getByRole('complementary', { name: 'Git 改动审阅' })
    await expect(drawer).toBeVisible()
    await expect(drawer.locator('.drawer-title')).toContainText('Git 改动')
    await expect(drawer.getByRole('button', { name: '返回' })).toBeFocused()
    await expect(draft).toBeVisible()
    await page.keyboard.press(`${mod}+Shift+D`)
    await expect(drawer).toHaveCount(0)

    await page.keyboard.press('Control+Backquote')
    await expect(toolTitle).toContainText('终端')
    await expect(btn('启动本机终端')).toBeVisible()
    await page.keyboard.press('Control+Backquote')
    await expect(toolTitle).toHaveCount(0)

    // Escape closes image viewer first, then the underlying tool panel.
    await page.keyboard.press(`${mod}+Shift+F`)
    await expect(btn('样图 1.png')).toBeVisible()
    await btn('样图 1.png').click()
    const viewer = page.getByRole('dialog', { name: '查看图片' })
    await expect(viewer).toBeVisible()
    await page.keyboard.press(`${mod}+Shift+D`)
    await expect(toolTitle).toContainText('项目文件')
    await page.keyboard.press('Escape')
    await expect(viewer).toHaveCount(0)
    await expect(toolTitle).toContainText('项目文件')
    await page.keyboard.press('Escape')
    await expect(toolTitle).toHaveCount(0)
    await expect(draft).toBeVisible()

    // Start a running turn and verify Escape blur, dialog guard, IME guard, and interruption.
    await draft.fill('检查快捷键中断')
    await btn('发送').click()
    await expect(btn('中断任务')).toBeVisible()
    await expect(btn('中断任务')).toHaveAttribute('title', '中断任务 (Esc)')

    // Escape while composer is focused blurs it without interrupting.
    await draft.fill('尚未发送的补充')
    await page.keyboard.press('Alt+n')
    await expect(draft).toHaveValue('尚未发送的补充')
    await draft.evaluate((el) => el.blur())
    await page.keyboard.press('Escape')
    await draft.fill('')
    await draft.focus()
    await expect(draft).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(draft).not.toBeFocused()
    await expect(btn('中断任务')).toBeVisible()

    // Escape while native modal dialog is open closes the dialog without interrupting.
    await btn('连接详情').click()
    await expect(page.locator('dialog[open]')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.locator('dialog[open]')).toHaveCount(0)
    await expect(btn('中断任务')).toBeVisible()

    // IME composing keydown events must be ignored.
    await page.evaluate(() => {
      window.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Escape', isComposing: true, bubbles: true, cancelable: true }),
      )
      window.dispatchEvent(
        new KeyboardEvent('keydown', {
          key: 'F',
          code: 'KeyF',
          ctrlKey: true,
          shiftKey: true,
          isComposing: true,
          bubbles: true,
          cancelable: true,
        }),
      )
    })
    await expect(btn('中断任务')).toBeVisible()
    await expect(toolTitle).toHaveCount(0)

    // Escape with no overlay or focused input interrupts the running turn.
    await page.keyboard.press('Escape')
    await expect(page.getByText('这轮已中断，可以继续发送消息')).toBeVisible({ timeout: 12000 })
    await expect(btn('中断任务')).toHaveCount(0)

    // Alt+N in a selected project opens a new thread composer directly.
    await page.keyboard.press('Alt+n')
    await expect(page.locator('h1')).toHaveText('今天要做什么？')
    await expect(draft).toHaveValue('')
  })
})

test('快速模式在网页和安卓工作台同步，关闭后不继承默认快速档', async ({ page, context }) => {
  test.setTimeout(50000)
  await withProjects(async (url, _, temp) => {
    const button = (name: string) => page.getByRole('button', { name, exact: true })
    const picker = page.getByRole('combobox', { name: '快速模式' })
    const open = (tab: typeof page) => tab.getByRole('button', { name: /选择模型/ }).click()
    const tier = (i: number) => readFileSync(join(temp, 'tier-' + i), 'utf8')
    await page.goto(url)
    await button('新建会话').click()
    await button('项目甲').click()
    await open(page)
    await expect(picker).toContainText('跟随 Codex（已开启）')
    await picker.selectOption('standard')
    await button('完成').click()
    await page.getByLabel('继续对话').fill('同步速度测试')
    await button('发送').click()
    await expect(page.locator('.reply')).toHaveCount(1)
    expect(tier(1)).toBe('default')
    await page.getByLabel('继续对话').fill('保留输入')
    await open(page)
    await expect(picker).toHaveValue('standard')
    const phone = await context.newPage()
    try {
      await phone.addInitScript(() => {
        Object.defineProperty(navigator, 'userAgent', {
          value: 'Android ThreadlineAndroid/5 ThreadKite/0.6.0',
        })
      })
      await phone.goto(new URL('/', url).href)
      await phone.evaluate(() => window.dispatchEvent(new MessageEvent('message', {
        data: 'tl.device:' + localStorage.getItem('tl.device'),
      })))
      await phone.locator('.thread-link').filter({ hasText: '同步速度测试' }).first().click()
      await open(phone)
      const mobile = phone.getByRole('combobox', { name: '快速模式' })
      await expect(mobile).toHaveValue('standard')
      await picker.selectOption('fast')
      await expect(picker).toHaveValue('fast')
      await expect(mobile).toHaveValue('fast')
      await expect(phone.locator('.session-source')).toContainText('已开启')
      await button('完成').click()
      await expect(page.getByLabel('继续对话')).toHaveValue('保留输入')
      await expect(page.locator('.bar .fast-icon')).toBeVisible()
      await expect(page.locator('.bar .source')).toHaveAccessibleName(/快速模式.*选择模型/)
      await expect(page.locator('.bar .source')).not.toContainText('快速')
      await page.setViewportSize({ width: 320, height: 660 })
      await expect(page.locator('.bar .fast-icon')).toBeInViewport({ ratio: 1 })
      await expect(button('发送')).toBeInViewport({ ratio: 1 })
      expect(await page.locator('.bar .model-name').evaluate(el =>
        el.clientWidth >= Math.min(el.scrollWidth, 70),
      )).toBe(true)
      await page.setViewportSize({ width: 390, height: 844 })
      await button('发送').click()
      await expect(page.locator('.reply')).toHaveCount(2)
      expect(tier(2)).toBe('priority')
      await expect(mobile).toBeEnabled()
      await mobile.selectOption('standard')
      await expect(mobile).toHaveValue('standard')
      await expect(page.locator('.bar .fast-icon')).toHaveCount(0)
      await open(page)
      await expect(picker).toHaveValue('standard')
      await button('完成').click()
      await page.getByLabel('继续对话').fill('标准速度')
      await button('发送').click()
      await expect(page.locator('.reply')).toHaveCount(3)
      expect(tier(3)).toBe('default')
      await page.reload()
      await page.locator('.thread-link').filter({ hasText: '同步速度测试' }).first().click()
      await open(page)
      await expect(picker).toHaveValue('standard')
      await button('完成').click()
      await button('会话列表').click()
      await page.getByLabel('切换项目').filter({ visible: true }).selectOption({ label: '项目甲' })
      await button('新建会话').click()
      await open(page)
      await expect(picker).toContainText('跟随 Codex（已开启）')
      await picker.selectOption('fast')
      const model = page.getByRole('combobox', { name: '模型', exact: true })
      await model.selectOption('standard-only')
      await expect(picker.locator('option[value="fast"]')).toBeDisabled()
      await expect(picker).toHaveValue('')
      await expect(page.getByRole('dialog')).toContainText('已恢复跟随 Codex')
      await model.selectOption('gpt-5')
      await expect(page.getByRole('dialog')).not.toContainText('已恢复跟随 Codex')
      await picker.selectOption('fast')
      await button('完成').click()
      await page.getByLabel('继续对话').fill('独立快速会话')
      await button('发送').click()
      await expect(page.locator('.reply')).toHaveCount(1)
      expect(tier(4)).toBe('priority')
      await expect(page.locator('.bar .fast-icon')).toBeVisible()
      await expect(mobile).toHaveValue('standard')
      expect(readFileSync(join(temp, 'config.toml'), 'utf8')).toContain('service_tier = "fast"')
    } finally {
      await phone.close()
    }
  }, false, false, true)
})
