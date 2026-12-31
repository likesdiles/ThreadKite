import { test, expect } from '@playwright/test'
import { resolve, join } from 'node:path'

test.use({ viewport: { width: 960, height: 696 }, colorScheme: 'light' })
test.beforeEach(async ({ page }) => {
  const root = resolve('../cmd/threadline/panel/dist')
  await page.route('**/*', (route) => {
    const u = new URL(route.request().url())
    const path = u.pathname === '/' ? '/index.html' : u.pathname
    if (
      u.origin !== 'https://panel.test' ||
      !/^\/(assets\/[\w.-]+|index.html|icon-192.png|favicon.ico)$/.test(path)
    )
      return route.abort()
    return route.fulfill({ path: join(root, path) })
  })
  await page.addInitScript(() => {
    const fresh = location.search === '?new'
    const settings = {
      Folders: fresh ? [] : ['D:\\Projects\\Atlas Studio', 'D:\\Projects\\ThreadKite'],
      Network: fresh ? 'lan' : 'saved',
      Sync: false,
      Projectless: false,
      Shared: false,
      Terminal: false,
      Energy: 'off',
      SiteHost: '',
      Contact: '',
      Ports: fresh ? '' : '5173,8080',
    }
    const state = {
      Settings: settings,
      TerminalAvailable: true,
      DesktopConnected: false,
      Synced: [] as string[],
      copyFailed: false,
      cancelled: [] as string[],
      Configured: !fresh,
      Managed: false,
      SavedSite: fresh ? '' : 'desk.example.org',
      Codex: !fresh,
      Login: false,
      Running: false,
      RelayPending: false,
      Starting: false,
      Address: '',
      Problem: '',
      Devices: fresh
        ? []
        : [
            { role: 'owner', id: '1'.repeat(32), name: '测试手机' },
            { role: 'operator', id: '2'.repeat(32), name: '协作者' },
          ],
      Gravity: {
        Configured: true,
        Online: true,
        UserHook: true,
        Rules: [] as {
          Device: string
          Root: string
          Mode: string
          Sessions: number
          Projects: number
          Workspaces: number
        }[],
      },
    }
    const Desktop = {
      OpenCodexGuide: async () => {
        document.title = 'guide'
      },
      RetryCodex: async () => {
        state.Codex = true
      },
      State: async () => JSON.parse(JSON.stringify(state)),
      Discover: async () => [...settings.Folders, 'D:\\Projects\\临时项目', 'D:\\Projects\\不共享'],
      ChooseFolder: async () => 'D:\\Projects\\数据看板',
      ChooseSite: async () => 'friend.example.org',
      Login: async (v: boolean) => {
        state.Login = v
      },
      Enable: async (v: boolean) => {
        state.Running = v
        state.Address = v ? 'https://desk.example.org' : ''
      },
      Save: async (s: typeof settings, migrate: boolean) => {
        if (state.Configured && !migrate && !state.Managed) throw Error('请确认迁移')
        if (s.Ports === '22') throw Error('端口不可用')
        state.Managed = state.Configured = true
        state.Settings = JSON.parse(JSON.stringify(s))
        if (fresh) state.Starting = true
        else await Desktop.Enable(true)
      },
      OpenCodex: async (mode: string) => {
        if (!state.Settings.Shared || !state.Running) throw Error('共享未开启')
        if (mode === 'desktop') state.DesktopConnected = true
        return mode === 'cli' ? '已打开共享 CLI' : '已请求启动'
      },
      CopyPairLink: async (id: string) => {
        if (id !== '3'.repeat(32) || state.copyFailed) throw Error('private-invitation')
      },
      CancelPair: async (id: string) => {
        state.cancelled.push(id)
      },
      Pair: async () => ({
        ID: '3'.repeat(32),
        Image: '/icon-192.png',
        Fingerprint: 'ABC'.repeat(20),
      }),
      Diagnose: async () => '兼容性检查通过',
      RevokeAll: async () => { state.Devices = [] },
      Revoke: async (id: string) => {
        state.Devices = state.Devices.filter((d) => d.id !== id)
      },
      Gravity: async (r: string, d: string, m: string) => {
        if (d !== '1'.repeat(32) || (r !== '*' && !state.Settings.Folders.includes(r)))
          throw Error('拒绝')
        state.Gravity.Rules =
          m === 'off'
            ? []
            : [{ Device: d, Root: r, Mode: m, Sessions: 1, Projects: 3, Workspaces: 0 }]
        return m === 'off' ? '已撤销' : '已授权'
      },
    }
    const runtime = {
      EventsOn(name: string, action: () => void) {
        window.addEventListener(name, action)
      },
    }
    Object.assign(window, { fixture: state, runtime, go: { main: { Desktop } } })
  })
})
test('Windows 控制面板 · 内嵌页面和模拟的本机绑定', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  await page.goto('https://panel.test/')
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  await button('从 Codex 选择').click()
  const picker = page.getByRole('dialog')
  await expect(picker.getByRole('checkbox')).toHaveCount(2)
  await expect(picker.getByRole('checkbox').first()).not.toBeChecked()
  await picker.getByRole('checkbox').first().check()
  await button('添加所选项目（1）').click()
  await expect(page.getByText('临时项目', { exact: true })).toBeVisible()
  await expect(page.getByText('不共享', { exact: true })).toHaveCount(0)
  await button('移除 D:\\Projects\\临时项目').click()
  await page.getByLabel('自动同步 Codex', { exact: false }).check()
  const loose = page.getByLabel('同步已有及新增的无项目会话')
  await expect(loose).not.toBeChecked()
  await loose.check()
  const existing = button('选择已有项目（2）')
  await expect(existing).toBeVisible()
  await expect(picker).not.toBeVisible()
  await existing.click()
  await expect(picker.getByRole('checkbox', { checked: true })).toHaveCount(0)
  await picker.getByRole('button', { name: '取消' }).click()
  await expect(page.getByText('临时项目', { exact: true })).toHaveCount(0)
  await page.keyboard.press('Control+,')
  await page.getByLabel('任务防休眠').selectOption('always')
  await page.keyboard.press('Control+f')
  await expect(page.getByLabel('搜索项目')).toBeFocused()
  await button('添加文件夹').click()
  await page.getByLabel('搜索项目').fill('没有此项目')
  await expect(page.getByText('没有匹配的项目')).toBeVisible()
  await page.getByLabel('搜索项目').clear()
  await button('连接与网络').click()
  await page.getByLabel('预览端口').fill('22')
  await button('接管并启动').click()
  await expect(page.getByRole('dialog')).toContainText('旧版 ThreadKite 计划任务')
  await expect(page.getByRole('dialog')).toContainText('可能增加耗电')
  await expect(page.getByRole('dialog')).toContainText('已有的未选项目保持私密')
  await button('确认并启动').click()
  await expect(page.getByRole('alert')).toContainText('端口不可用')
  await expect(page.getByLabel('预览端口')).toHaveValue('22')
  await page.getByLabel('预览端口').fill('5173,8080')
  await button('接管并启动').click()
  await button('确认并启动').click()
  await expect(button('暂停手机入口')).toBeEnabled()
  await button('通用设置').click()
  await expect(page.getByLabel('任务防休眠')).toHaveValue('always')
  await page.getByLabel('登录 Windows 后启动').check()
  await expect(page.getByLabel('登录 Windows 后启动')).toBeChecked()
  await button('共享项目').click()
  await expect(page.getByLabel('自动同步 Codex')).toBeChecked()
  await expect(page.getByLabel('同步已有及新增的无项目会话')).toBeChecked()
  await page.screenshot({
    path: resolve('../.local/win-kit/screens/panel-' + test.info().project.name + '.png'),
  })
  await button('Codex').click()
  const share = page.getByLabel('连接 Codex 共享服务')
  const terminal = page.getByLabel('允许机主设备使用完整终端')
  await expect(share).not.toBeChecked()
  await expect(terminal).not.toBeChecked()
  await expect(button('打开共享 CLI')).toBeDisabled()
  await share.check()
  await terminal.check()
  await button('保存更改').click()
  await expect(picker).toContainText('能读写项目外的文件')
  await expect(picker).toContainText('重新配对')
  await button('取消').click()
  await button('还原').click()
  await expect(share).not.toBeChecked()
  await expect(terminal).not.toBeChecked()
  await share.check()
  await button('保存更改').click()
  await button('确认并启动').click()
  await expect(button('打开共享 CLI')).toBeEnabled()
  await button('打开共享 CLI').click()
  await expect(page.getByText('已打开共享 CLI')).toBeVisible()
  await expect(page.getByText('桌面版未连接')).toBeVisible()
  await button('打开共享桌面版').click()
  await expect(page.getByText('桌面版已连接')).toBeVisible()
  await expect(button('打开共享桌面版')).toBeDisabled()
  await terminal.check()
  await button('保存更改').click()
  await button('确认并启动').click()
  await expect(page.getByText('仅机主设备可用')).toBeVisible()
  await expect(terminal).toBeChecked()
  await page.screenshot({
    path: resolve('../.local/win-kit/screens/access-' + test.info().project.name + '.png'),
  })
  for (const width of [640, 390]) {
    await page.setViewportSize({ width, height: 650 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
  }
  await page.setViewportSize({ width: 960, height: 696 })
  await terminal.uncheck()
  await button('保存更改').click()
  await button('确认并启动').click()
  await expect(page.getByText('未开放')).toBeVisible()
  await button('共享项目').click()
  const relay = async (pending: boolean) => {
    await page.evaluate((pending) => {
      ;(window as unknown as { fixture: { RelayPending: boolean } }).fixture.RelayPending = pending
    }, pending)
    await button('刷新状态').click()
  }
  await relay(true)
  await expect(button('配对手机')).toBeDisabled()
  await expect(page.getByText('正在连接中继')).toBeVisible()
  await relay(false)
  await button('配对手机').click()
  await expect(page.getByRole('dialog')).toContainText('公开证书')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await button('Antigravity').click()
  await expect(page.locator('#device option')).toHaveCount(1)
  await expect(page.getByLabel('授权范围')).toHaveValue('*')
  await page.getByLabel('项目权限').selectOption('review')
  await button('添加授权').click()
  await expect(page.getByRole('dialog')).toContainText('50 秒')
  await expect(page.getByRole('dialog')).toContainText('现在和今后共享的所有项目')
  await button('取消').click()
  await expect(button('撤销')).toHaveCount(0)
  await button('添加授权').click()
  await button('确认授权').click()
  await expect(page.getByText('逐次审批与下一步停止 · 1 条会话')).toBeVisible()
  await button('刷新状态').click()
  await page.screenshot({
    path: resolve('../.local/win-kit/screens/gravity-' + test.info().project.name + '.png'),
  })
  for (const width of [640, 390]) {
    await page.setViewportSize({ width, height: 650 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    await page.screenshot({
      path: resolve(
        '../.local/win-kit/screens/gravity-' + width + '-' + test.info().project.name + '.png',
      ),
      fullPage: true,
    })
  }
  await button('撤销').click()
  await button('撤销授权').click()
  await expect(button('撤销')).toHaveCount(0)
  await button('设备管理').click()
  await button('撤销配对').last().click()
  await expect(page.getByRole('dialog')).toContainText('撤销配对不会停发')
  await page.getByRole('dialog').getByRole('button', { name: '撤销配对' }).click()
  await expect(button('撤销配对')).toHaveCount(1)
  await button('撤销全部配对…').click()
  await expect(page.getByRole('dialog')).toContainText('暂停或删除渠道')
  await button('取消').click()
  await expect(button('撤销配对')).toHaveCount(1)
  await button('撤销全部配对…').click()
  await button('确认撤销全部').click()
  await expect(button('撤销配对')).toHaveCount(0)
  await button('暂停手机入口').click()
  await expect(button('启动手机入口')).toBeEnabled()
  await expect(button('配对手机')).toBeDisabled()
  expect(errors).toEqual([])
})

test('Windows 首次启用 · 入口就绪才弹码，托盘操作不覆盖确认框', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.goto('https://panel.test/?new')
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  const tray = (name: string, changes = {}) =>
    page.evaluate(
      ({ name, changes }) => {
        Object.assign((window as unknown as { fixture: object }).fixture, changes)
        window.dispatchEvent(new Event('desktop:' + name))
      },
      { name, changes },
    )
  const launch = button('一键启用并配对')
  await expect(page.getByText(/未找到可用的 Codex CLI/)).toBeVisible()
  await button('添加文件夹').click()
  await expect(launch).toBeDisabled()
  await button('查看官方安装指南').click()
  await expect(page).toHaveTitle('guide')
  await button('重新检测').click()
  await expect(page.getByText(/未找到可用的 Codex CLI/)).toHaveCount(0)
  await expect(page.getByText('数据看板', { exact: true })).toBeVisible()
  await expect(launch).toBeEnabled()
  await expect(button('启动手机入口')).toHaveCount(0)
  await expect(button('配对手机')).toHaveCount(0)
  await page.screenshot({
    path: resolve('../.local/win-kit/screens/first-' + test.info().project.name + '.png'),
  })
  await page.getByLabel('自动同步 Codex').check()
  const loose = page.getByLabel('同步已有及新增的无项目会话（仅机主）')
  await expect(loose).not.toBeChecked()
  await loose.check()
  await page.keyboard.press('Control+s')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('确认共享范围')
  await expect(dialog).toContainText('已有及新增的无项目会话将同步给机主设备')
  await tray('codex')
  await expect(page.getByRole('heading', { name: '共享项目' })).toBeVisible()
  await button('确认并启动').click()
  await expect(page.getByText('正在启动主机')).toBeVisible()
  await expect(dialog).toHaveCount(0)
  await tray('changed', { Running: true, Starting: false, RelayPending: true })
  await expect(page.getByText('正在连接中继')).toBeVisible()
  await expect(dialog).toHaveCount(0)
  await tray('changed', { RelayPending: false, Address: 'https://192.168.1.5:8787' })
  await expect(dialog).toContainText('扫码配对手机')
  await button('复制配对链接').click()
  await expect(dialog).toContainText('已复制配对链接')
  await tray('changed', { Devices: [{ id: '4'.repeat(32), role: 'reader', name: '其它设备' }] })
  await expect(dialog).toContainText('关闭后未使用的码将失效')
  await tray('changed', { Devices: [{ id: '3'.repeat(32), role: 'owner', name: '机主手机' }] })
  await expect(dialog).toHaveCount(0)
  await expect(page.getByText('已配对设备 · 机主手机')).toBeVisible()
  await button('设备管理').click()
  await expect(page.getByText('机主手机 · 机主')).toBeVisible()
  await button('共享项目').click()
  await expect(loose).toBeChecked()
  await tray('changed', { Synced: ['D:\\Projects\\数据看板', 'D:\\Projects\\新应用'] })
  await button('自动同步').click()
  await expect(page.locator('.folders .row')).toHaveCount(1)
  await button('固定 D:\\Projects\\新应用').click()
  await expect(page.getByText('固定 2 · 自动同步 0')).toBeVisible()
  await button('还原').click()
  await expect(page.getByText('固定 1 · 自动同步 1')).toBeVisible()
  await page.screenshot({
    path: resolve('../.local/win-kit/screens/dark-' + test.info().project.name + '.png'),
  })
  for (const label of ['共享项目', '设备管理', '连接与网络', 'Codex', 'Antigravity', '通用设置']) {
    await button(label).click()
    await page.setViewportSize({ width: 640, height: 540 })
    expect(await page.locator('main').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
    expect(await page.locator('.body').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
      true,
    )
  }
  await tray('codex')
  await expect(page.getByRole('heading', { name: 'PowerShell 终端' })).toBeVisible()
  await tray('diagnose')
  await expect(page.getByText('兼容性检查通过')).toBeVisible()
  await tray('pause')
  await expect(button('启动手机入口')).toBeEnabled()
  await tray('resume')
  await expect(button('配对手机')).toBeEnabled()
  const cancellations = () =>
    page.evaluate(
      () => (window as unknown as { fixture: { cancelled: string[] } }).fixture.cancelled,
    )
  expect(await cancellations()).toEqual([])
  await tray('changed', { Devices: [] })
  await tray('pair')
  await expect(dialog).toContainText('扫码配对手机')
  await expect(dialog).not.toContainText('已复制配对链接')
  await tray('changed', { copyFailed: true })
  await button('复制配对链接').click()
  await expect(dialog.getByRole('alert')).toContainText('复制失败')
  await expect(dialog).not.toContainText('private-invitation')
  await button('关闭二维码').click()
  await expect.poll(cancellations).toEqual(['3'.repeat(32)])
  await tray('pair')
  await expect(dialog).toContainText('扫码配对手机')
  await tray('hidden')
  await expect(dialog).toHaveCount(0)
  await expect.poll(cancellations).toHaveLength(2)
  await tray('pair')
  await expect(dialog).toContainText('扫码配对手机')
  await tray('changed', { Running: false })
  await expect(dialog).toHaveCount(0)
  await expect.poll(cancellations).toHaveLength(3)
})

test('Windows 私有站点只显示域名，导入与通知设置保存前可还原', async ({ page }) => {
  await page.goto('https://panel.test/')
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  await button('连接与网络').click()
  await button('免服务器连接向导').click()
  await expect(page.getByRole('dialog')).toContainText('防火墙')
  await button('返回连接设置').click()
  await button('导入站点').click()
  await expect(page.getByLabel('连接方式')).toHaveValue('file')
  await expect(page.getByText(/请核对站点/)).toContainText('https://friend.example.org')
  await button('通用设置').click()
  await expect(page.getByText(/钉钉等渠道/)).toBeVisible()
  await page.getByLabel('Web Push 联系邮箱').fill('owner@example.org')
  await button('接管并启动').click()
  await expect(page.getByRole('dialog')).toContainText('friend.example.org')
  await expect(page.getByRole('dialog')).toContainText('推送服务')
  await button('取消').click()
  await button('还原').click()
  await expect(page.getByLabel('Web Push 联系邮箱')).toHaveValue('')
  await button('连接与网络').click()
  await expect(page.getByLabel('连接方式')).toHaveValue('saved')
})
