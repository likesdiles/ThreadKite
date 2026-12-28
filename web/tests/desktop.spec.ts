import { test, expect } from '@playwright/test'
import { resolve, join } from 'node:path'

test.use({ viewport: { width: 960, height: 696 }, colorScheme: 'light' })
test('Windows 控制面板 · 内嵌页面和模拟的本机绑定', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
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
    const settings = {
      Folders: ['D:\\Projects\\Atlas Studio', 'D:\\Projects\\ThreadKite'],
      Network: 'saved',
      Sync: false,
      Shared: false,
      Terminal: false,
      Energy: 'off',
      SavedSite: '',
      SiteFile: '',
      Ports: '5173,8080',
    }
    const state = {
      Settings: settings,
      TerminalAvailable: true,
      DesktopConnected: false,
      Configured: true,
      Managed: false,
      SavedSite: 'desk.example.org',
      Codex: true,
      Login: false,
      Running: false,
      RelayPending: false,
      Starting: false,
      Address: '',
      Problem: '',
      Devices: [
        { role: 'owner', id: '1'.repeat(32), name: '测试手机' },
        { role: 'operator', id: '2'.repeat(32), name: '协作者' },
      ],
      Gravity: {
        Configured: true,
        Online: true,
        Rules: [] as { Device: string; Root: string; Mode: string; Sessions: number }[],
      },
    }
    const Desktop = {
      State: async () => JSON.parse(JSON.stringify(state)),
      Discover: async () => [...settings.Folders, 'D:\\Projects\\临时项目', 'D:\\Projects\\不共享'],
      ChooseFolder: async () => 'D:\\Projects\\数据看板',
      ChooseSite: async () => 'D:\\example.threadline',
      Login: async (v: boolean) => {
        state.Login = v
      },
      Enable: async (v: boolean) => {
        state.Running = v
        state.Address = v ? 'https://desk.example.org' : ''
      },
      Save: async (s: typeof settings, migrate: boolean) => {
        if (!migrate && !state.Managed) throw Error('请确认迁移')
        if (s.Ports === '22') throw Error('端口不可用')
        state.Managed = true
        state.Settings = JSON.parse(JSON.stringify(s))
        await Desktop.Enable(true)
      },
      OpenCodex: async (mode: string) => {
        if (!state.Settings.Shared || !state.Running) throw Error('共享未开启')
        if (mode === 'desktop') state.DesktopConnected = true
        return mode === 'cli' ? '已打开共享 CLI' : '已请求启动'
      },
      Pair: async () => ({ Image: '/icon-192.png', Fingerprint: 'ABC'.repeat(20) }),
      Diagnose: async () => '兼容性检查通过',
      Revoke: async (id: string) => {
        state.Devices = state.Devices.filter((d) => d.id !== id)
      },
      Gravity: async (r: string, d: string, m: string) => {
        if (d !== '1'.repeat(32) || !state.Settings.Folders.includes(r)) throw Error('拒绝')
        state.Gravity.Rules = m === 'off' ? [] : [{ Device: d, Root: r, Mode: m, Sessions: 1 }]
        return m === 'off' ? '已撤销' : '已授权'
      },
    }
    Object.assign(window, { fixture: state, go: { main: { Desktop } } })
  })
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
  await page.getByLabel('任务防休眠').selectOption('always')
  await button('添加文件夹').click()
  await page.getByLabel('搜索项目').fill('没有此项目')
  await expect(page.getByText('没有匹配的项目')).toBeVisible()
  await page.getByLabel('搜索项目').clear()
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
  await expect(page.getByLabel('任务防休眠')).toHaveValue('always')
  await expect(page.getByLabel('自动同步 Codex')).toBeChecked()
  await page.getByLabel('登录 Windows 后启动').check()
  await expect(page.getByLabel('登录 Windows 后启动')).toBeChecked()
  await page.screenshot({
    path: resolve('../.local/win-kit/screens/panel-' + test.info().project.name + '.png'),
  })
  await button('Codex 与终端').click()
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
  await page.getByLabel('项目权限').selectOption('review')
  await button('添加授权').click()
  await expect(page.getByRole('dialog')).toContainText('50 秒')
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
  await button('配对设备').click()
  await button('撤销配对').last().click()
  await page.getByRole('dialog').getByRole('button', { name: '撤销配对' }).click()
  await expect(button('撤销配对')).toHaveCount(1)
  await button('暂停手机入口').click()
  await expect(button('启动手机入口')).toBeEnabled()
  await expect(button('配对手机')).toBeDisabled()
  expect(errors).toEqual([])
})
