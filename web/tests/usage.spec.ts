import { test, expect } from '@playwright/test'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { existsSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'

async function withFixture(
  initial: string,
  run: (link: string, scenario: (value: string) => void, root: string) => Promise<void>,
) {
  const temp = realpathSync(mkdtempSync('/tmp/tl-usage-'))
  const bin = join(temp, 'fixture')
  const invite = join(temp, 'invite')
  const scenario = (name: string) => writeFileSync(join(temp, 'scenario'), name)
  try {
    scenario(initial)
    execFileSync('go', ['build', '-o', bin, 'tests/usage_fixture.go'])
    const server = spawn(bin, [resolve('dist')], {
      cwd: temp,
      stdio: ['ignore', 'ignore', 'inherit'],
    })
    try {
      await expect.poll(() => existsSync(invite)).toBeTruthy()
      await run(readFileSync(invite, 'utf8'), scenario, temp)
    } finally {
      if (server.exitCode === null) {
        const exited = once(server, 'exit')
        scenario('stop')
        await exited
      }
    }
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
}

test('工具密集会话一次加载上一页，保留阅读位置和每条长消息的展开位置', async ({
  page,
  browserName,
}) => {
  await withFixture('history', async (link, scenario) => {
    await page.setViewportSize({ width: browserName === 'chromium' ? 360 : 1024, height: 780 })
    await page.goto(link)
    const older = page.getByRole('button', { name: '加载更早的记录' })
    const messages = page.locator('.history .reply')
    await expect(messages).toHaveCount(1)
    const original = messages.last()
    const offset = () => original.evaluate((el) => el.getBoundingClientRect().top)
    await page.locator('.history').evaluate((el) => {
      el.scrollTop = 0
    })
    await expect(older).toBeInViewport()
    const top = await offset()
    await older.click()
    await expect(messages).toHaveCount(13)
    await expect.poll(async () => Math.abs((await offset()) - top)).toBeLessThan(2)
    await expect(messages.first()).toContainText('对话编号 04')
    await expect(messages.last()).toContainText('对话编号 16')
    await expect(page.locator('.history .work-group')).toHaveCount(13)
    await page.locator('.history').evaluate((el) => {
      el.scrollTop = 0
    })
    await older.click()
    await expect(older).toHaveCount(0)
    await expect(messages).toHaveCount(16)
    expect((await messages.allTextContents()).map((text) => text.slice(0, 7))).toEqual(
      Array.from({ length: 16 }, (_, i) => '对话编号 ' + String(i + 1).padStart(2, '0')),
    )
    await expect(messages.nth(8)).not.toContainText('完整结尾')
    await page.locator('.history .expand-item').click()
    await expect(messages.nth(8)).toContainText('完整结尾')

    // A short initial screen cannot be anchored beyond the bottom scroll
    // limit. Its original message must still be visible after the prepend.
    scenario('history-short')
    await page.reload()
    await expect(messages).toHaveCount(1)
    await expect(original).toBeInViewport()
    await older.click()
    await expect(messages).toHaveCount(13)
    await expect(original).toBeInViewport()
  })
})

test('机主额度按时长显示、刷新和通知跳转，缺失窗口不冒充满额', async ({
  page,
  browserName,
}, info) => {
  test.setTimeout(55000)
  await withFixture('', async (link, scenario) => {
    await page.setViewportSize({ width: browserName === 'chromium' ? 360 : 390, height: 780 })
    await page.goto(link)
    await page.getByRole('button', { name: '连接详情' }).click()
    const card = page.locator('.quota-card')
    const refresh = card.getByRole('button', { name: '刷新认证状态' })
    const toggle = card.getByRole('switch', { name: '本机额度提醒' })
    await expect(card).toContainText('ChatGPT 账号已登录Pro')
    await expect(card).toContainText('额外积分 12.50')
    await expect(card).toContainText('2 小时后重置')
    await expect(card).toContainText('3 天后重置')
    await expect(card).not.toContainText('private')
    await expect(card.getByRole('progressbar', { name: '5 小时额度剩余' })).toHaveAttribute(
      'aria-valuenow',
      '82',
    )
    await expect(card.getByRole('progressbar', { name: '每周额度剩余' })).toHaveAttribute(
      'aria-valuenow',
      '46',
    )
    await expect(toggle).not.toBeChecked()
    expect(await card.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
    await card.screenshot({ path: info.outputPath('quota.png') })
    await toggle.click()
    await expect(toggle).toBeChecked()
    await page.goto(new URL('/?usage=1', link).href)
    await expect(toggle).toBeChecked()
    const signOut = async () => {
      scenario('signedout')
      await refresh.click()
      await expect(card).toContainText('需要在电脑端登录')
      await expect(card.getByRole('progressbar')).toHaveCount(0)
      await expect(card).not.toContainText('12.50')
    }
    await signOut()
    await expect(card).toContainText('已暂停')
    scenario('low')
    await refresh.click()
    await expect(card).toContainText('剩余 18%')
    await expect(card).toContainText('剩余 8%')
    await card.screenshot({ path: info.outputPath('low.png') })
    await toggle.click()
    await expect(toggle).not.toBeChecked()
    await signOut()
    scenario('partial')
    await refresh.click()
    await expect(card.getByRole('progressbar')).toHaveCount(1)
    await expect(card).toContainText('暂未提供')
    await signOut()
    scenario('offline')
    await refresh.click()
    await expect(card).toContainText('暂时无法读取官方额度')
    scenario('provider')
    await refresh.click()
    await expect(card).toContainText('电脑端供应商配置')
    await expect(toggle).toHaveCount(0)
  })
})

test('配对后 ICE 直连传输、私有预览资源与断开回退', async ({ page, browserName }) => {
  const supported = await page.evaluate(() => !!window.RTCPeerConnection)
  await page.setViewportSize({ width: 390, height: 810 })
  await page.addInitScript(() => {
    if (!window.RTCDataChannel) return
    const original = RTCDataChannel.prototype.send
    RTCDataChannel.prototype.send = function (buf: any) {
      ;(window as any).pipe = this
      ;(window as any).writes = 1 + ((window as any).writes || 0)
      return original.call(this, buf)
    }
  })
  await withFixture('peer', async (link) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await page.goto(link)
    await btn('连接详情').click()
    if (supported)
      await expect(page.locator('.health')).toContainText(/局域网直连|P2P 直连/, { timeout: 14000 })
    else await expect(page.locator('.health')).toContainText('HTTPS 中继')
    await btn('项目文件').click()
    const download = async () => {
      const wait = page.waitForEvent('download')
      await btn('下载 bulk.bin').click()
      const file = readFileSync(await (await wait).path())
      expect(file.length).toBe(3 * 1024 * 1024 + 37)
      expect(file.every((n) => n === 0)).toBe(true)
    }
    await download()
    if (!supported) return
    const sentBeforeImage = await page.evaluate(() => (window as any).writes)
    expect(sentBeforeImage).toBeGreaterThanOrEqual(7)
    await btn('direct.png').click()
    await expect(page.getByRole('dialog', { name: '查看图片' })).toContainText('512 × 512')
    expect(await page.evaluate(() => (window as any).writes)).toBeGreaterThanOrEqual(
      sentBeforeImage + 3,
    )
    await btn('关闭图片').click()
    await btn('返回').click()
    await btn('连接详情').click()
    await btn('网页预览').click()
    await btn('打开私有预览').click()
    const frame = page.frameLocator('iframe[title="私有预览"]')
    await expect(frame.locator('#check')).toBeVisible()
    await expect
      .poll(() => frame.locator('body').evaluate(() => !!navigator.serviceWorker.controller))
      .toBe(true)
    const before = await page.evaluate(() => (window as any).writes)
    await frame.locator('#check').click()
    await expect(frame.locator('body')).toHaveAttribute('data-loaded', 'yes')
    expect(await page.evaluate(() => (window as any).writes)).toBeGreaterThan(before)
    await page.evaluate(() => (window as any).pipe.close())
    await btn('返回').click()
    await btn('返回').click()
    await btn('连接详情').click()
    await expect(page.locator('.health')).toContainText('HTTPS 中继')
    await btn('项目文件').click()
    await download()
    await btn('返回').click()
    await btn('连接详情').click()
    await btn('重试直连').click()
    await expect(page.locator('.health')).toContainText(/局域网直连|P2P 直连/, { timeout: 14000 })
    await btn('项目文件').click()
    const count = await page.evaluate(() => (window as any).writes)
    await download()
    expect(await page.evaluate(() => (window as any).writes)).toBeGreaterThan(count)
  })
})

test('下载断线后只重读版本块并从已确认的位置继续', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 810 })
  await withFixture('transfer', async (link) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await page.goto(link)
    await btn('连接详情').click()
    await btn('项目文件').click()
    const button = btn('下载 bulk.bin')
    let chunks = 0,
      online = false
    await page.route('**/api/link/*', async (route) => {
      const response = await route.fetch()
      if ((await response.body()).length > 600000) {
        chunks++
        if (chunks > 2 && !online) return route.abort()
      }
      await route.fulfill({ response })
    })
    await button.click()
    await expect(page.locator('.file-status')).toContainText('再次点击下载可续传', {
      timeout: 15000,
    })
    online = true
    chunks = 0
    const wait = page.waitForEvent('download')
    await btn('继续下载').click()
    const file = readFileSync(await (await wait).path())
    expect(file.length).toBe(3 * 1024 * 1024 + 37)
    // Let in-flight fixture requests finish before the host shuts down.
    await page.unrouteAll({ behavior: 'wait' })
    expect(chunks).toBe(5) // 1 preflight + blocks 3..6, final short block is separate
  })
})

test('暂停下载保留直连，丢弃延迟响应后继续同一文件', async ({ page }) => {
  test.setTimeout(50000)
  await page.setViewportSize({ width: 360, height: 800 })
  await page.addInitScript(() => {
    if (!window.RTCDataChannel) return
    const orig = RTCDataChannel.prototype.send
    const state = window as any
    RTCDataChannel.prototype.send = function (frame: any) {
      state.pipe = this
      if (state.holdNext) {
        state.holdNext = false
        state.releaseFrame = () => orig.call(this, frame)
        return
      }
      return orig.call(this, frame)
    }
  })
  await withFixture('peer', async (link) => {
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await page.goto(link)
    await btn('连接详情').click()
    await expect(page.locator('.health')).toContainText(/局域网直连|P2P 直连/, { timeout: 14000 })
    await btn('项目文件').click()
    await expect(btn('下载 bulk.bin')).toBeVisible()
    await page.evaluate(() => ((window as any).holdNext = true))
    await btn('下载 bulk.bin').click()
    await page.waitForFunction(() => !!(window as any).releaseFrame)
    await btn('暂停下载').click()
    await expect(btn('继续下载')).toBeVisible()
    expect(await page.evaluate(() => (window as any).pipe.readyState)).toBe('open')
    await page.evaluate(() => (window as any).releaseFrame())
    const wait = page.waitForEvent('download')
    await btn('继续下载').click()
    const data = readFileSync(await (await wait).path())
    expect(data.length).toBe(3 * 1024 * 1024 + 37)
    expect(data.every((v) => v === 0)).toBe(true)
    await btn('返回').click()
    await btn('连接详情').click()
    await expect(page.locator('.health')).toContainText(/局域网直连|P2P 直连/)
  })
})

test('不支持 WebRTC 时明确显示回退原因，下载仍然可用', async ({ page }) => {
  await page.addInitScript(() =>
    Object.defineProperty(window, 'RTCPeerConnection', { value: undefined }),
  )
  await withFixture('relay', async (link) => {
    await page.goto(link)
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await btn('连接详情').click()
    await expect(page.locator('.health')).toContainText('当前浏览器不支持 WebRTC')
    await expect(btn('重试直连')).toHaveCount(0)
    await btn('项目文件').click()
    let inFlight = 0,
      high = 0,
      blocks = 0
    await page.route('**/api/link/*', async (req) => {
      const response = await req.fetch()
      const large = (await response.body()).length > 600000
      if (large) {
        high = Math.max(high, ++inFlight)
        // Hold the second block until another one arrives. The saving
        // loop must still produce the exact bytes in original order.
        if (++blocks === 2) {
          await expect.poll(() => blocks).toBeGreaterThan(2)
        }
        inFlight--
      }
      await req.fulfill({ response })
    })
    const wait = page.waitForEvent('download')
    await btn('下载 bulk.bin').click()
    const data = readFileSync(await (await wait).path())
    expect(data.length).toBe(3 * 1024 * 1024 + 37)
    expect(high).toBe(2)
    expect(data.every((v, i) => v === i >> 19)).toBe(true)
  })
})

test('长会话中的图片靠近视口才加载，滚远后释放，纯图片消息和多张工具图可见', async ({ page }) => {
  await withFixture('images', async (link) => {
    await page.setViewportSize({ width: 360, height: 780 })
    await page.goto(link)
    const history = page.locator('main.history')
    const sent = history.locator('.outgoing').first().locator('.inline-picture')
    await expect(sent).toHaveCount(1)
    await expect(history.locator('.outgoing').last().locator('.inline-picture')).toHaveCount(1)
    const project = history.getByRole('button', { name: '纸鸢图标' }).locator('img')
    const repeated = history.getByRole('button', { name: '同一图标' }).locator('img')
    await expect(repeated).toBeInViewport()
    await expect(project).toHaveAttribute('src', /^blob:/)
    const shared = await project.getAttribute('src')
    await expect(repeated).toHaveAttribute('src', shared!)
    const tools = history.getByRole('button', { name: /查看工具图片/ })
    await tools.first().scrollIntoViewIfNeeded()
    await expect(tools.locator('img')).toHaveCount(2)
    await expect(sent.locator('img')).toHaveCount(0)
    await history.evaluate((el) => {
      el.scrollTop = 0
    })
    await expect(sent.locator('img')).toBeInViewport()
    await expect(project).toHaveCount(0)
    await expect(repeated).toHaveCount(0)
    await expect
      .poll(() =>
        page.evaluate(
          (url) =>
            fetch(url!).then(
              () => false,
              () => true,
            ),
          shared,
        ),
      )
      .toBe(true)
    await history.evaluate((el) => {
      el.scrollTop = el.scrollHeight
    })
    await expect(repeated).toBeInViewport()
    await expect(project).not.toHaveAttribute('src', shared!)
    await tools.last().click()
    await expect(page.getByRole('dialog')).toContainText('512 × 512')
    const saved = page.waitForEvent('download')
    await page.getByRole('button', { name: '下载图片' }).click()
    expect(
      readFileSync(await (await saved).path()).equals(
        Buffer.concat([readFileSync(resolve('public/icon-512.png')), Buffer.alloc(1024 * 1024)]),
      ),
    ).toBe(true)
  })
})

test('多次向前翻页后能回到最新消息，离屏历史可以再次查看', async ({ page }) => {
  await withFixture('history-long', async (link) => {
    await page.setViewportSize({ width: 360, height: 755 })
    await page.goto(link)
    const older = page.getByRole('button', { name: '加载更早的记录' })
    const history = page.locator('main.history')
    const messages = history.locator('.reply')
    await expect(messages).toHaveCount(1)
    for (const count of [13, 25, 37, 49]) {
      await history.evaluate((el) => {
        el.scrollTop = 0
      })
      await older.click()
      await expect(messages).toHaveCount(count)
    }
    await expect(history.locator('article.archived').first()).toBeAttached()
    await history.evaluate((el) => {
      el.scrollTop = 0
    })
    await expect(messages.first()).toBeInViewport()
    await expect(messages.first()).toContainText('对话编号 01')
    await page.getByRole('button', { name: '回到最新消息' }).click()
    await expect(messages.last()).toBeInViewport()
    await expect(messages.last()).toContainText('对话编号 49')
    expect(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight)).toBe(true)
  })
})

test('安卓会话只留一次顶部安全区，旧版提示升级，新版按确认顺序保存文件', async ({ page }) => {
  await withFixture('android', async (link) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto(link)
    const apk = page.getByRole('button', { name: /ThreadKite-android-0\.3\.3\.apk/ })
    await expect(apk).toBeVisible()
    const header = page.locator('.conversation > header')
    // Simulate a WebView that forwards the 39px inset already applied by its host.
    const inset = () => page.evaluate(() => {
      const sheet = document.styleSheets[0]
      sheet.insertRule(':root { --safe-top: 39px }', sheet.cssRules.length)
    })
    await inset()
    await expect(header).toHaveCSS('padding-top', '50px')

    // Use only the isolated test fixture's synthetic owner in this context.
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'userAgent', { value: 'Android ThreadlineAndroid/2' })
    })
    await page.reload()
    await inset()
    await page.evaluate(() => {
      window.dispatchEvent(new MessageEvent('message', { data: 'tl.device:' + localStorage.getItem('tl.device') }))
    })
    await expect(header).toHaveCSS('padding-top', '5px')
    expect((await header.boundingBox())!.height).toBeLessThanOrEqual(56)
    await expect(header.getByRole('button', { name: '会话列表' })).toHaveCSS('min-height', '44px')
    await apk.click()
    await expect(page.locator('.file-status')).toContainText('覆盖安装')
    await expect(page.getByRole('button', { name: '复制站点地址' })).toBeVisible()

    await page.reload()
    await page.evaluate(() => {
      // The port, not the UA version, negotiates support.
      const { port1, port2 } = new MessageChannel()
      let count = 0, bytes = 0
      port2.onmessage = ({ data }) => {
        const [id, op, arg, name] = data.split(':')
        const ack = (value: string) => port2.postMessage(id + ':' + value)
        if (op === 'open') {
          bytes = 0
          document.body.dataset.name = name
          ack(++count === 1 ? 'cancel' : '0')
        } else if (op === 'data') {
          const raw = atob(arg)
          if (raw.length > 524288 || raw.charCodeAt(0) !== (bytes >> 19)) return ack('error')
          bytes += raw.length
          document.body.dataset.written = String(bytes)
          if (count === 2) return ack('1') // an incorrect native write receipt
          if (bytes === 524288) {
            window.addEventListener('ack', () => ack(String(bytes)), { once: true })
          } else ack(String(bytes))
        } else if (op === 'finish') {
          ack(bytes === 1048613 ? 'done' : 'error')
        }
      }
      window.dispatchEvent(new MessageEvent('message', {
        data: 'tl.device:' + localStorage.getItem('tl.device'), ports: [port1],
      }))
      localStorage.clear()
    })
    const status = page.locator('.file-status')
    await apk.click()
    await expect(status).toContainText('已取消保存')
    await apk.click()
    await expect(status).toContainText('安卓保存失败')
    await page.locator('body').evaluate((body) => { delete body.dataset.written })
    await apk.click()
    await expect(page.locator('body')).toHaveAttribute('data-name', 'ThreadKite-android-0.3.3.apk')
    await expect(page.locator('body')).toHaveAttribute('data-written', '524288')
    await status.getByRole('button', { name: '暂停下载' }).click()
    await page.evaluate(() => window.dispatchEvent(new Event('ack')))
    await expect(status).toContainText('已暂停')
    await expect(page.locator('body')).toHaveAttribute('data-written', '524288')
    await status.getByRole('button', { name: '继续下载' }).click()
    await expect(status).toContainText('已保存')
    await expect(page.locator('body')).toHaveAttribute('data-written', '1048613')
    await expect(page.getByRole('button', { name: '添加文件' })).toHaveCount(0)
    await page.setViewportSize({ width: 1000, height: 630 })
    await inset()
    await expect(header).toHaveCSS('padding-top', '0px')
    await expect(page.locator('.sidebar-brand')).toHaveCSS('padding-top', '0px')
  })
})

test('会话提供方与登录分开，导出内容与脱敏预览一致', async ({ page, browserName }) => {
  await withFixture('history', async (link, scenario) => {
    await page.setViewportSize({ width: 375, height: 780 })
    await page.goto(link)
    const menu = page.getByRole('button', { name: '连接详情' })
    await menu.click()
    await expect(page.locator('.quota-card')).toContainText('ChatGPT 账号已登录')
    await expect(page.locator('.session-source')).toContainText('会话记录的提供方自定义（custom）')
    await expect(page.locator('.session-source')).toContainText('sample-model')
    await page.getByText('版本与更新', { exact: true }).click()
    const version = page.locator('.versions')
    await expect(version).toContainText('未指定发布仓库')
    await expect(version.locator('dd').first()).toHaveText(/^\d+\.\d+\.\d+$/)
    await page.getByText('预览脱敏诊断包').click()
    const preview = page.locator('.diagnostics pre')
    await expect(preview).toContainText('"connection"')
    const report = (await preview.textContent())!
    expect(report).not.toMatch(/private|Test Mac|example|sample-model|custom|history-stress|tl-usage|https?:|[0-9a-f]{32}/)
    expect(JSON.parse(report).web).toBe(JSON.parse(report).agent)
    await page.screenshot({ path: resolve('..', '.local', browserName + '-versions.png') })
    const event = page.waitForEvent('download')
    await page.getByRole('button', { name: '保存诊断包' }).click()
    const download = await event
    expect(readFileSync(await download.path(), 'utf8')).toBe(report)
    scenario('history-openai')
    await page.reload()
    await menu.click()
    await expect(page.locator('.session-source')).toContainText('当前会话提供方OpenAI')
  })
})

test('长会话窗口往返 3480 条原始记录，限制节点并可按游标回读', async ({ page }) => {
  test.setTimeout(55000)
  await withFixture('history-stress', async (link) => {
    await page.setViewportSize({ width: 375, height: 750 })
    await page.goto(link)
    const main = page.locator('.history')
    const older = main.getByRole('button', { name: '加载更早的记录' })
    const newer = main.getByRole('button', { name: '加载较新的记录' })
    const replies = main.locator('.reply')
    const top = () => main.evaluate(el => { el.scrollTop = 0 })
    await expect(replies.last()).toContainText('对话编号 145')
    for (let n = 133; n >= 1; n -= 12) {
      await top()
      await expect(older).toBeInViewport()
      const anchor = replies.filter({ hasText: '对话编号 ' + (n + 12) }).first()
      await expect(anchor).toBeInViewport()
      const before = await anchor.evaluate(el => el.getBoundingClientRect().top)
      await older.click()
      await expect(main.getByRole('button', { name: '正在读取上一页…' })).toHaveCount(0)
      if (n < 133) {
        // The initial single reply is shorter than the viewport. Subsequent
        // prepends must remain stable even after windowing and measurement.
        const after = await anchor.evaluate(el => new Promise<number>(resolve =>
          requestAnimationFrame(() => requestAnimationFrame(() => resolve(el.getBoundingClientRect().top)))))
        expect(Math.abs(after - before)).toBeLessThan(2)
      }
      await top()
      await expect(replies.first()).toContainText('对话编号 ' + String(n).padStart(2, '0'))
      await expect(replies.first()).toBeInViewport()
    }
    await expect(older).toHaveCount(0)
    expect(await main.locator('article').count()).toBeLessThan(50)
    await main.evaluate(el => { el.scrollTop = el.scrollHeight })
    await expect(replies.last()).toContainText('对话编号 60')
    await newer.click()
    await expect(main.getByRole('button', { name: '正在读取下一页…' })).toHaveCount(0)
    await main.evaluate(el => { el.scrollTop = el.scrollHeight })
    await expect(replies.last()).toContainText('对话编号 72')
    await top()
    await expect(replies.first()).toContainText('对话编号 13')
    await page.getByRole('button', { name: '回到最新消息' }).click()
    await expect(replies.last()).toContainText('对话编号 145')
    await expect(replies.last()).toBeInViewport()
  })
})

test('一千个会话滚动、筛选和重新定位', async ({ page }) => {
  await withFixture('many', async link => {
    await page.goto(link)
    const list = page.locator('.inbox')
    const buttons = list.locator('.thread-link')
    await expect(buttons.first()).toContainText('测试会话-0999')
    expect(await buttons.count()).toBeLessThan(60)
    await list.evaluate(el => { el.scrollTop = el.scrollHeight })
    await expect(buttons.last()).toContainText('测试会话-0000')
    await list.getByRole('searchbox').fill('测试会话-0777')
    await expect(buttons).toHaveCount(1)
    await expect(buttons.first()).toContainText('测试会话-0777')
  })
})

test('新版安卓多文件入口，超高像素截图在解码前拒绝', async ({ page }) => {
  await withFixture('transfer', async link => {
    await page.setViewportSize({ width: 375, height: 760 })
    await page.goto(link)
    await expect(page.getByRole('button', { name: '新建会话', exact: true })).toBeVisible()
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'userAgent', { value: 'Android ThreadlineAndroid/4 ThreadKite/0.4.0' })
      const decode = window.createImageBitmap
      window.createImageBitmap = ((...args: Parameters<typeof decode>) => {
        document.body.dataset.decoded = 'yes'
        return decode(...args)
      }) as typeof decode
    })
    await page.reload()
    await page.evaluate(() => window.dispatchEvent(new MessageEvent('message', {
      data: 'tl.device:' + localStorage.getItem('tl.device'),
    })))
    await page.getByRole('button', { name: '新建会话', exact: true }).click()
    await page.locator('input[multiple]').setInputFiles([
      { name: 'report.txt', mimeType: 'text/plain', buffer: Buffer.from('report') },
      { name: 'data.csv', mimeType: 'text/csv', buffer: Buffer.from('a,b') },
    ])
    await expect(page.locator('.draft-file')).toHaveCount(2)
    const huge = readFileSync(resolve('public/icon-192.png'))
    huge.writeUInt32BE(8000, 16)
    huge.writeUInt32BE(8000, 20)
    const input = page.locator('input[type=file]:not([multiple])')
    await input.setInputFiles({ name: 'large.png', mimeType: 'image/png', buffer: huge })
    await expect(page.getByText(/1200 万像素/)).toBeVisible()
    expect(await page.locator('body').getAttribute('data-decoded')).toBeNull()
    await input.setInputFiles(resolve('public/icon-192.png'))
    await expect(page.locator('dialog[open] canvas')).toBeVisible()
    await page.getByRole('button', { name: '添加到草稿' }).click()
    await expect(page.getByAltText('截图草稿')).toBeVisible()
    await expect(page.locator('dialog canvas')).toHaveAttribute('width', '0')
  })
})

test('Android 通知复用当前会话，分享只进入草稿，传输中心保留附件', async ({ page }) => {
  await withFixture('history-native', async link => {
    await page.setViewportSize({ width: 375, height: 780 })
    await page.goto(link)
    await expect(page.locator('.history .reply')).toHaveCount(1)
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'userAgent', { value: 'Android ThreadlineAndroid/5 ThreadKite/0.4.1' })
    })
    await page.reload()
    await page.evaluate(() => window.dispatchEvent(new MessageEvent('message', {
      data: 'tl.device:' + localStorage.getItem('tl.device'),
    })))
    const send = page.getByRole('button', {name: '发送', exact: true})
    await expect(send).toBeDisabled()
    // The hidden live region after the last row must not extend the page.
    // Only the timeline and a multiline draft should have scroll range.
    const editor = page.getByLabel('继续对话')
    await editor.fill('第一行\n第二行\n第三行')
    for (const height of [348, 755]) {
      await page.setViewportSize({ width: 360, height })
      await expect.poll(() => page.evaluate(() => {
        window.scrollTo(0, document.documentElement.scrollHeight)
        const footer = document.querySelector('.conversation footer')!
        const form = footer.querySelector('form')!
        const padding = parseFloat(getComputedStyle(footer).paddingBottom)
        return [window.scrollY, Math.round(innerHeight - form.getBoundingClientRect().bottom - padding)]
      })).toEqual([0, 0])
    }
    await editor.fill('长草稿\n'.repeat(36))
    expect(await editor.evaluate(el => el.scrollHeight > el.clientHeight)).toBe(true)
    await expect(page.getByRole('button', { name: '发送', exact: true })).toBeInViewport({ ratio: 1 })
    await editor.fill('')
    await page.setViewportSize({ width: 375, height: 780 })
    await page.locator('input[type=file]:not([multiple])').setInputFiles(resolve('public/icon-192.png'))
    await page.getByRole('button', { name: '添加到草稿' }).click()
    await expect(send).toBeEnabled()
    await page.getByRole('button', { name: '移除截图' }).click()
    await expect(send).toBeDisabled()
    await page.evaluate(() => window.dispatchEvent(new CustomEvent('threadkite-share', {detail: 1})))
    await expect(page.getByText('导入分享的 1 个文件')).toBeVisible()
    await page.locator('input[accept="application/x-threadkite-import"]').setInputFiles({
      name: 'review.txt', mimeType: 'text/plain', buffer: Buffer.from('sample'),
    })
    expect(await page.evaluate(() => {
      const w = window as Window & {
        threadKiteOpen: (k: string, id: string) => boolean
        threadKiteState: {dirty: boolean}
      }
      return [w.threadKiteState.dirty, w.threadKiteOpen('thread', 'history'), w.threadKiteOpen('thread', 'other')]
    })).toEqual([true,true,false])
    await expect(page.locator('.draft-file')).toContainText('review.txt')
    await page.getByRole('button',{ name:'加密暂存 15 分钟' }).click()
    await expect(page.getByRole('button',{ name:'删除暂存' })).toBeVisible()
    await page.reload()
    await page.evaluate(() => window.dispatchEvent(new MessageEvent('message', {
      data: 'tl.device:' + localStorage.getItem('tl.device'),
    })))
    await expect(page.locator('.draft-file')).toHaveCount(0)
    await page.getByRole('button',{ name:'恢复暂存附件' }).click()
    await expect(page.locator('.draft-file')).toContainText('review.txt')
    await page.getByRole('button',{ name:'删除暂存' }).click()
    await expect(page.getByRole('button',{ name:'删除暂存' })).toHaveCount(0)
    await page.getByRole('button', { name: '连接详情' }).click()
    await page.getByText('传输中心').click()
    await expect(page.getByRole('button',{ name: '上传附件并发送当前草稿' })).toBeVisible()
  })
})

test('公式按数学排版，窄屏可横滑，Codex 本地链接保存原文件', async ({ page, browserName }) => {
  await withFixture('history-math', async (link) => {
    await page.setViewportSize({ width: 340, height: 780 })
    await page.goto(link)
    const reply = page.locator('.reply')
    await expect(reply.locator('.formula .katex math')).toHaveCount(6)
    await expect(reply.locator('.formula.display .katex-display')).toHaveCount(3)
    await expect(reply.locator('.formula .mfrac').first()).toBeVisible()
    await expect(reply).toContainText('价格 $12 和 $20')
    await expect(reply).toContainText('$\\badcommand{x}$')
    await expect(reply.locator('code')).toHaveText('$z$')
    await expect(reply.locator('pre')).toHaveText('$$a$$')
    await expect(reply.locator('a')).toHaveCount(1)
    await expect(reply.locator('a')).toHaveAttribute('href', 'https://example.org/ok')
    await expect(reply.locator('.artifact')).toHaveCount(3)
    const image=reply.locator('.inline-picture img')
    await expect(image).toBeVisible()
    await expect.poll(()=>image.evaluate((el:HTMLImageElement)=>el.naturalWidth)).toBe(192)
    await expect(reply.locator('.peek-file[aria-label="预览 样图.png"]')).toHaveCount(0)
    await page.evaluate(() => document.fonts.ready)
    expect(await reply.locator('.formula.display').nth(1).evaluate(el => el.scrollWidth > el.clientWidth)).toBe(true)
    expect(await page.locator('main.history').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
    await page.screenshot({ path: resolve('../.local', browserName + '-math.png') })
    await image.click()
    const viewer=page.getByRole('dialog',{name:'查看图片'})
    await expect(viewer).toContainText('192 × 192')
    const saving=page.waitForEvent('download')
    await viewer.getByRole('button',{name:'下载图片'}).click()
    const png=await saving
    expect(png.suggestedFilename()).toBe('样图.png')
    expect(readFileSync(await png.path())).toEqual(readFileSync(resolve('dist/icon-192.png')))
    await viewer.getByLabel('关闭图片').click()
    for (const name of ['报告 (终稿).pdf', '数据 表.csv']) {
      const wait = page.waitForEvent('download')
      await reply.locator('.artifact').filter({hasText:name}).click()
      const file = await wait
      expect(file.suggestedFilename()).toBe(browserName === 'webkit' && process.platform === 'linux' ? name.replaceAll(' ', '_') : name)
      expect(readFileSync(await file.path()).toString()).toBe('fixture:' + name)
    }
    await reply.locator('.artifact').filter({hasText:'missing.pdf'}).click()
    await expect(page.locator('.file-status')).toContainText('无法读取原文件')
  })
})

function testPDF(){
  const draw='0 0 1 rg 20 20 60 60 re f\n'
  const page='<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources <<>> /Contents 5 0 R >>'
  const objects=['<< /Type /Catalog /Pages 2 0 R >>','<< /Type /Pages /Count 2 /Kids [3 0 R 4 0 R] >>',page,page,
    '<< /Length '+draw.length+' >>\nstream\n'+draw+'endstream']
  let text='%PDF-1.4\n', xref='xref\n0 6\n0000000000 65535 f \n'
  for(const [i,obj] of objects.entries()){
    xref+=String(text.length).padStart(10,'0')+' 00000 n \n'
    text+=(i+1)+' 0 obj\n'+obj+'\nendobj\n'
  }
  return text+xref+'trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n'+text.length+'\n%%EOF\n'
}

test('手机按需预览文档、音频与图片，保留原文件下载', async ({page,browserName})=>{
  test.setTimeout(90000)
  await withFixture('history-rich',async(link,_,dir)=>{
    const { zipSync, strToU8 }=await import('fflate')
    const names:string[]=[]
    const add=(name:string,data:string|Uint8Array)=>{writeFileSync(join(dir,name),data);names.push(name)}
    const doc=(text:string)=>strToU8('<doc><p><t>'+text+'</t></p></doc>')
    add('a.docx',zipSync({'word/document.xml':doc('测试正文')}))
    add('b.pptx',zipSync({'ppt/slides/slide1.xml':doc('第一页'),'ppt/slides/slide2.xml':doc('第二页')}))
    add('c.xlsx',zipSync({'xl/sharedStrings.xml':strToU8('<sst><si><t>合计</t></si></sst>'),
      'xl/worksheets/sheet1.xml':strToU8('<sheet><row><c t="s"><v>0</v></c><c r="C1"><v>42</v></c></row></sheet>')}))
    add('d.csv','名称,说明\r\n测试,"含,逗号"')
    add('e.pdf',testPDF())
    add('f.svg','<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32"><rect width="30" height="30"/></svg>')
    const wav=Buffer.alloc(8044,128)
    wav.write('RIFF');wav.writeUInt32LE(8036,4);wav.write('WAVEfmt ',8);wav.writeUInt32LE(16,16)
    wav.writeUInt16LE(1,20);wav.writeUInt16LE(1,22);wav.writeUInt32LE(8000,24);wav.writeUInt32LE(8000,28)
    wav.writeUInt16LE(1,32);wav.writeUInt16LE(8,34);wav.write('data',36);wav.writeUInt32LE(8000,40)
    add('g.wav',wav)
    if(browserName==='chromium'){
      const clip=await page.evaluate(async()=>{
        const el=document.createElement('canvas')
        el.width=64
        el.height=48
        const stream=el.captureStream(12)
        const recorder=new MediaRecorder(stream,{mimeType:'video/webm;codecs=vp8'})
        const done=new Promise<Blob>(resolve=>{recorder.ondataavailable=e=>resolve(e.data)})
        recorder.start()
        el.getContext('2d')!.fillRect(0,0,64,48)
        await new Promise(resolve=>setTimeout(resolve,350))
        recorder.stop()
        stream.getTracks().forEach(t=>t.stop())
        return Array.from(new Uint8Array(await (await done).arrayBuffer()))
      })
      add('clip.webm',Uint8Array.from(clip))
    }
    if(process.platform==='darwin'){
      execFileSync('sips',['-s','format','heic',resolve('dist/icon-180.png'),'--out',join(dir,'h.heic')])
      names.push('h.heic')
    }
    writeFileSync(join(dir,'reply.md'),names.map(n=>'[查看]('+n+')').join('\n\n'))
    await page.setViewportSize({width:350,height:710})
    await page.goto(link)
    const dialog=page.locator('dialog.file-view')
    for(const n of names){
      if(n==='f.svg' || n==='h.heic') {
        const image=page.locator('.inline-picture img').nth(n==='f.svg'?0:1)
        await image.scrollIntoViewIfNeeded()
        await expect.poll(()=>image.evaluate((el:HTMLImageElement)=>el.naturalWidth)).toBe(n==='f.svg'?32:180)
        await image.click()
        const viewer=page.getByRole('dialog',{name:'查看图片'})
        await expect(viewer.getByLabel('放大图片')).toBeVisible()
        const saving=page.waitForEvent('download')
        await viewer.getByRole('button',{name:'下载图片'}).click()
        const result=await saving
        expect(result.suggestedFilename()).toBe(n)
        expect(readFileSync(await result.path())).toEqual(readFileSync(join(dir,n)))
        await viewer.getByLabel('关闭图片').click()
        continue
      }
      await page.getByRole('button',{name:'预览 '+n,exact:true}).click()
      await expect(dialog).toBeVisible()
      if(n==='a.docx') await expect(dialog).toContainText('测试正文')
      if(n==='b.pptx'){
        await dialog.getByText('第 2 张').click()
        await expect(dialog).toContainText('第二页')
      }
      if(n==='c.xlsx') await expect(dialog.locator('td')).toHaveText(['合计','','42'])
      if(n==='d.csv') await expect(dialog.locator('td').last()).toHaveText('含,逗号')
      if(n==='e.pdf'){
        await expect(dialog.locator('[aria-busy=false]')).toBeVisible()
        await dialog.getByLabel('下一页').click()
        await dialog.getByLabel('放大页面').click()
        await expect(dialog.locator('[aria-busy=false] canvas')).toHaveAttribute('aria-label','PDF 第 2 页')
        await expect.poll(()=>dialog.locator('canvas').evaluate(el=>el.getContext('2d')!.getImageData(1100,1100,1,1).data[0])).toBe(0)
      }
      if(n==='g.wav') await expect.poll(()=>dialog.locator('audio').evaluate(el=>el.duration)).toBe(1)
      if(n==='clip.webm') await expect.poll(()=>dialog.locator('video').evaluate(el=>el.videoWidth)).toBe(64)
      await dialog.getByLabel('关闭文件预览').click()
      await expect(dialog).toHaveCount(0)
    }
    const wait=page.waitForEvent('download')
    await page.locator('.artifact').filter({hasText:'e.pdf'}).click()
    expect(readFileSync(await (await wait).path(),'utf8')).toBe(testPDF())
  })
})

test('富文本、隔离网页、图表与按需读取的工具来源',async({page,browserName})=>{
  test.setTimeout(80000)
  await withFixture('history-rich',async(link,_,dir)=>{
    const fence=(lang:string,code:string)=>'```'+lang+'\n'+code+'\n```'
    writeFileSync(join(dir,'reply.md'),[
      '::code-comment{title="代码建议" body="测试内容" file="main.go" start=3}',
      fence('js','const total = 42'),
      fence('json','{"列表":[{"id":4}]}'),
      fence('html','<h2>隔离内容</h2><script>alert(1)</script><img src="https://invalid.example/x"><form><input></form>'),
      fence('csv','值,计数\nA,12'),
      fence('echarts','{"xAxis":{"data":["A","B"]},"series":[{"type":"bar","data":[3,5]}]}'),
      fence('plotly','{"data":[{"type":"pie","labels":["A","B"],"values":[15,35]}]}'),
      ...['pie showData title 占比\n"A":4\n"B":5','mindmap\n root((主题))\n   分支一\n   分支二','timeline\n title 时间轴\n 2026 : 设计\n 2027 : 开发',
          'gantt\n title 工期\n dateFormat YYYY-MM-DD\n section 一期\n 设计 :done,t1,2026-01-01,3d\n 开发 :after t1,5d'].map(t=>fence('mermaid',t))
    ].join('\n\n'))
    const requests:string[]=[]
    page.on('request',r=>{if(r.url().includes('invalid.example'))requests.push(r.url())})
    await page.setViewportSize({width:360,height:780})
    await page.goto(link)
    await expect(page.locator('.output-note')).toContainText('main.go#3')
    await page.locator('.snippet').first().scrollIntoViewIfNeeded()
    await expect(page.locator('.hljs-keyword')).toHaveText('const')
    await page.getByRole('button',{name:/列表.*1 项/}).click()
    await expect(page.locator('.json-node button')).toHaveCount(3)
    await page.locator('.snippet').nth(2).getByText('预览').click()
    const frame=page.frameLocator('iframe[title="HTML 隔离预览"]')
    await expect(frame.locator('h2')).toHaveText('隔离内容')
    await expect(frame.locator('img,script,form')).toHaveCount(0)
    expect(requests).toEqual([])
    await expect(page.locator('.grid-data td').last()).toHaveText('12')
    for(let i=4;i<6;i++){
      const snippet=page.locator('.snippet').nth(i)
      await snippet.scrollIntoViewIfNeeded()
      await expect(snippet.locator('canvas')).toBeVisible()
    }
    for(let i=0;i<4;i++){
      const diagram=page.locator('.diagram').nth(i)
      await diagram.scrollIntoViewIfNeeded()
      await expect(diagram.locator('img').first()).toBeVisible()
    }
    await page.screenshot({path:resolve('../.local',browserName+'-rich.png')})
    await page.locator('details.work-group > summary').click()
    await page.locator('summary').filter({hasText:'网页搜索'}).click()
    await page.getByRole('button',{name:'查看来源'}).click()
    await expect(page.locator('.tool-output a')).toHaveAttribute('href','https://example.org/docs')
    await page.locator('summary').filter({hasText:'MCP 工具'}).click()
    await expect(page.locator('.tool-output')).toHaveCount(2)
    await page.locator('.tool-output').getByText('查看结果').click()
    await expect(page.locator('.tool-output strong')).toHaveText('工具返回')
    await expect(page.locator('.tool-output .katex')).toHaveCount(1)
    await expect(page.locator('.tool-output .json-node').first()).toContainText('数量')
    await expect(page.locator('.history')).not.toContainText('PRIVATE')
    expect(await page.locator('main.history').evaluate(el=>el.scrollWidth<=el.clientWidth)).toBe(true)
  })
})

test('超长回复展开后保留末尾的公式与文件',async({page})=>{
  await withFixture('history-rich',async(link,_,dir)=>{
    writeFileSync(join(dir,'reply.md'),'阅读段落。'.repeat(25000)+'\n\n**完整结尾** $y^2$ [报告](report.pdf)')
    await page.goto(link)
    await page.locator('.expand-item').click()
    await expect(page.locator('.reply strong')).toHaveText('完整结尾')
    await expect(page.locator('.reply .katex')).toHaveCount(1)
    await expect(page.locator('.reply .artifact')).toContainText('report.pdf')
  })
})
