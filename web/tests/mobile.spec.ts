import { test, expect, type Page } from '@playwright/test'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { existsSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { createInterface } from 'node:readline'
import { join, resolve } from 'node:path'

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true })
const base = resolve('..')
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
async function lab(page: Page, run: () => Promise<void>) {
  const app = spawn(resolve(base, '.local/threadline'), ['-lab'], {
    cwd: base,
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  try {
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    for await (const line of createInterface({ input: app.stdout })) {
      if (line.startsWith('http://127.0.0.1:')) {
        await page.goto(line)
        break
      }
    }
    await expect(button(page, '允许一次')).toBeVisible({ timeout: 10000 })
    await run()
    expect(errors).toEqual([])
  } finally {
    if (app.exitCode === null) {
      const done = once(app, 'exit')
      app.kill('SIGTERM')
      await done
    }
  }
}
async function send(page: Page, text: string) {
  await button(page, '允许一次').click()
  await expect(page.getByText(/标记只写入了一次/)).toBeVisible({ timeout: 10000 })
  // A final delta can arrive before the actual turn/completed event.
  await expect(button(page, '中断任务')).toHaveCount(0)
  await page.getByLabel('继续对话').fill(text)
  await button(page, '发送').click()
}
const shot = (page: Page, name: string) =>
  page.screenshot({ path: resolve(base, '.local', name + '.png') })
test('Markdown、窄屏表格、代码与安全边界', async ({ page, browserName }) => {
  await lab(page, async () => {
    const outbound: string[] = []
    await page.route('https://example.org/**', (route) => {
      outbound.push(route.request().url())
      return route.abort()
    })
    await send(page, '检查移动排版')
    const reply = page.locator('.reply').last()
    await expect(reply.locator('h2')).toHaveText('移动端布局已更新')
    await expect(reply.locator('strong')).toHaveText('首页')
    await expect(reply.locator('blockquote')).toContainText('手机')
    await expect(reply.locator('ol li')).toHaveCount(2)
    await expect(reply.locator('.task-check')).toHaveCount(2)
    await expect(reply.locator('a')).toHaveCount(1)
    await expect(reply.locator('a')).toHaveAttribute('href', 'https://example.org/guide')
    await expect(reply.locator('img,script,iframe')).toHaveCount(0)
    await expect(reply.locator('table')).toBeVisible()
    await expect(reply.locator('.snippet pre')).toContainText('printf')
    await expect(reply.getByLabel('复制代码')).toBeVisible()
    await expect(button(page, '复制回复').last()).toBeVisible()
    await page.setViewportSize({ width: 390, height: 784 })
    await expect(page.locator('.thinking')).toHaveCount(0)
    await page
      .locator('.outgoing')
      .last()
      .evaluate((e) => e.scrollIntoView())
    await page.locator('main.history').evaluate((e) => e.scrollBy(0, -12))
    await shot(page, browserName + '-markdown')
    await page.setViewportSize({ width: 320, height: 640 })
    await expect
      .poll(() => page.locator('main.history').evaluate((el) => el.scrollWidth <= el.clientWidth))
      .toBe(true)
    expect(
      await reply.locator('.table-scroll').evaluate((el) => el.scrollWidth > el.clientWidth),
    ).toBe(true)
    await page.locator('main.history').evaluate((el) => (el.scrollTop = 0))
    await expect(button(page, '回到最新消息')).toBeVisible()
    await page.setViewportSize({ width: 840, height: 640 })
    await expect(page.locator('.sessions')).toBeVisible()
    await expect(button(page, '回到最新消息')).toBeVisible()
    await page.setViewportSize({ width: 320, height: 640 })
    await expect(page.locator('.sessions')).toHaveCount(0)
    await expect.poll(() => page.locator('main.history').evaluate((el) => el.scrollTop)).toBe(0)
    await button(page, '回到最新消息').click()
    await expect(button(page, '回到最新消息')).toHaveCount(0)
    expect(outbound).toEqual([])
  })
})
test('审批中排队、刷新后调整再按序执行', async ({ page, browserName }) => {
  await lab(page, async () => {
    for (const value of ['更新文档', '检查断线重连', '移除这条']) {
      await button(page, '排队下一条提示词').click()
      await page.getByLabel('继续对话').fill(value)
      await button(page, '加入队列').click()
      await expect(page.locator('.queued p').last()).toHaveText(value)
    }
    await page.reload()
    await expect(page.locator('.prompt-list summary')).toContainText('Codex 原生队列')
    await page.locator('.prompt-list summary').click()
    await page.locator('.queued').last().getByText('移除', { exact: true }).click()
    await expect(page.locator('.queued')).toHaveCount(2)
    await button(page, '移到最前').click()
    await expect(page.locator('.queued p').first()).toHaveText('检查断线重连')
    await button(page, '编辑').last().click()
    await page.getByLabel('修改排队消息').fill('把验证步骤写到 README')
    await button(page, '保存修改').click()
    await expect(page.locator('.queued p').last()).toHaveText('把验证步骤写到 README')
    await shot(page, browserName + '-prompts')
    await page.locator('.prompt-list summary').click()
    await button(page, '允许一次').click()
    await expect(page.locator('.outgoing')).toHaveText(
      [/请帮我验证手机接续/, '检查断线重连', '把验证步骤写到 README'],
      {
        timeout: 10000,
      },
    )
    await expect(page.locator('.prompt-list')).toHaveCount(0)
  })
})
test('分步问答可返回、选择和自定义后确认提交', async ({ page, browserName }) => {
  await page.addInitScript(() => {
    const observe = ResizeObserver.prototype.observe
    ResizeObserver.prototype.observe = function (element, options) {
      if (element.matches('.history, .history .window-row')) {
        document.documentElement.dataset.measuredHistory = 'yes'
      }
      return observe.call(this, element, options)
    }
  })
  await lab(page, async () => {
    await send(page, '确认设计选项')
    await expect(page.locator('.questions')).toBeVisible({ timeout: 8000 })
    await expect(button(page, '下一题')).toBeDisabled()
    await page.getByText('手机优先', { exact: false }).first().click()
    await shot(page, browserName + '-questions')
    await button(page, '下一题').click()
    await page.getByLabel('外观', { exact: true }).fill('自定义验证')
    await button(page, '上一题').click()
    await expect(page.locator('.option').first()).toHaveAttribute('aria-pressed', 'true')
    await button(page, '下一题').click()
    await expect(page.getByLabel('外观', { exact: true })).toHaveValue('自定义验证')
    await button(page, '提交回答').click()
    await expect(page.getByText('已收到两项选择。')).toBeVisible()
    expect(await page.locator('html').getAttribute('data-measured-history')).toBeNull()
  })
})
test('执行期间排队，中断后不自动提交', async ({ page, browserName }) => {
  await lab(page, async () => {
    await send(page, '等待中断')
    await expect(button(page, '中断任务')).toBeVisible()
    await page.getByLabel('继续对话').fill('也检查一下深色模式')
    await shot(page, browserName + '-steer')
    await button(page, '加入队列').click()
    await expect(page.locator('.prompt-list')).toBeVisible()
    await button(page, '中断任务').click()
    await expect(page.locator('.prompt-list summary')).toContainText('暂停')
    await expect(page.locator('.outgoing')).toHaveCount(2)
    await page.locator('.prompt-list summary').click()
    await button(page, '继续执行').click()
    await expect(page.locator('.outgoing')).toHaveCount(3)
    await expect(page.locator('.prompt-list')).toHaveCount(0)
  })
})
test('异步提问支持稍后回答、逐题选择、继续当前任务和回看', async ({ page, browserName }) => {
  test.setTimeout(42000)
  await lab(page, async () => {
    await send(page, '测试异步选项')
    await expect(button(page, '稍后回答')).toBeVisible()
    await expect(button(page, '下一题')).toBeDisabled()
    const first = page.locator('.option').filter({ hasText: '没有任何提示' })
    await first.click()
    await button(page, '下一题').click()
    await page.getByLabel('自定义回答').fill('自定义网络')
    await button(page, '稍后回答').click()
    await page.getByLabel('继续对话').fill('保持我的草稿')
    await button(page, '2 个问题待回答').click()
    await expect(page.getByLabel('自定义回答')).toHaveValue('自定义网络')
    await button(page, '上一题').click()
    await expect(first).toHaveAttribute('aria-pressed', 'true')
    await shot(page, browserName + '-async-questions')
    await button(page, '下一题').click()
    await button(page, '提交回答').click()
    await expect(page.getByText('已提交回答', { exact: true })).toBeVisible()
    await expect(page.getByLabel('继续对话')).toHaveValue('保持我的草稿')
    await expect(page.getByLabel('我的回答')).toContainText('自定义网络', { timeout: 18000 })
    await expect(page.getByLabel('我的回答')).toContainText('没有任何提示')
    await expect(page.getByText('已收到异步回答。')).toBeVisible()
    await expect(button(page, '稍后回答')).toHaveCount(0)
    await page.reload()
    await expect(page.getByLabel('我的回答')).toBeVisible()
    await expect(page.locator('body')).not.toContainText('send_user_message_question_reply')
    await expect(page.locator('body')).not.toContainText('questionItemId')
    await expect(page.locator('.resume-questions')).toHaveCount(0)
    await shot(page, browserName + '-async-replies')
  })
})
test('异步提问先完成时需明确继续会话，其他页面跟随收起', async ({ page, context }) => {
  await lab(page, async () => {
    await send(page, '测试异步选项，先完成')
    const resume = button(page, '2 个问题待回答')
    await expect(resume).toBeVisible()
    await expect(button(page, '中断任务')).toHaveCount(0)
    await page.reload()
    await resume.click()
    await expect(button(page, '下一题')).toBeDisabled()
    const other = await context.newPage()
    try {
      await other.setViewportSize({ width: 1150, height: 780 })
      await other.goto(new URL('/', page.url()).href)
      await button(other, '2 个问题待回答').click()
      await other.locator('.option').filter({ hasText: '没有任何提示' }).click()
      await button(other, '下一题').click()
      await other.getByLabel('自定义回答').fill('自定义网络')
      await expect(button(other, '提交回答')).toHaveCount(0)
      await button(other, '回答并继续会话').click()
      await expect(page.getByText('已收到异步回答。')).toBeVisible()
      await expect(page.getByLabel('我的回答')).toHaveCount(1)
      await expect(button(page, '稍后回答')).toHaveCount(0)
      await expect(resume).toHaveCount(0)
    } finally {
      await other.close()
    }
  })
})
test('正文中的选项只追加到草稿，不直接提交', async ({ page }) => {
  await lab(page, async () => {
    await send(page, '给我两个选项')
    await page.getByLabel('继续对话').fill('先检查')
    await button(page, '手机排版').click()
    await expect(page.getByLabel('继续对话')).toHaveValue('先检查\n手机排版')
    await expect(page.locator('.outgoing')).toHaveCount(2)
  })
})

test('宽屏审批随窗口缩放保留，侧栏刷新不打断问答', async ({ page, browserName }) => {
  await lab(page, async () => {
    const accept = button(page, '允许一次')
    for (const width of [1024, 839, 840, 900]) {
      await page.setViewportSize({ width, height: width === 900 ? 420 : 768 })
      await expect(page.locator('.sessions')).toHaveCount(width >= 840 ? 1 : 0)
      if (width >= 840) {
        await page.getByLabel('搜索会话').fill('筛选')
        await button(page, '刷新会话').click()
        await page.getByLabel('搜索会话').clear()
      }
      await expect(accept).toBeVisible()
      if (width === 1024) await shot(page, browserName + '-split-approval')
      if (width === 900) {
        await expect
          .poll(() =>
            page.locator('.approval').evaluate((el) => el.clientHeight >= el.scrollHeight - 1),
          )
          .toBe(true)
        await shot(page, browserName + '-landscape')
      }
    }
    await send(page, '检查移动排版')
    await expect(page.locator('.reply').last().locator('table')).toBeVisible()
    await expect(page.locator('.sessions .pending-count')).toHaveCount(0)
    await expect(page.locator('.reply').last().locator('.snippet pre')).toContainText('printf')
    await expect
      .poll(() => page.locator('.history').evaluate((el) => el.scrollWidth <= el.clientWidth))
      .toBeTruthy()
    await expect(button(page, '发送')).toBeVisible()
  })
})

test('纸鸢标识、主屏幕图标与已有安装标识', async ({ page, browser, browserName }, info) => {
  await lab(page, async () => {
    await expect(page).toHaveTitle('ThreadKite')
    await expect(page.locator('.conversation .logo use').first()).toHaveAttribute('href', '#kite-small')
    const fresh = await browser.newPage({
      viewport: { width: 390, height: 844 },
      colorScheme: browserName === 'webkit' ? 'dark' : 'light',
    })
    try {
      await fresh.goto(new URL(page.url()).origin)
      await expect(fresh.getByRole('heading', { name: 'ThreadKite' })).toBeVisible()
      await expect(fresh.locator('.pair .logo use')).toHaveAttribute('href', '#kite')
      await expect(fresh.getByLabel('配对链接')).toBeVisible()
      const manifest = await fresh.evaluate(async () =>
        (await fetch(document.querySelector<HTMLLinkElement>('link[rel=manifest]')!.href)).json(),
      )
      expect(manifest).toMatchObject({ id: '/', scope: '/', name: 'ThreadKite', short_name: 'ThreadKite' })
      expect(manifest.icons).toContainEqual(expect.objectContaining({ purpose: 'maskable' }))
      const sizes = await fresh.evaluate(async (icons) => {
        const urls: string[] = icons.map((icon: { src: string }) => icon.src)
        for (const link of document.querySelectorAll<HTMLLinkElement>('link[rel$="icon"]')) urls.push(link.href)
        return Promise.all(urls.map(async (src) => {
          const image = new Image()
          image.src = src
          await image.decode()
          return image.naturalWidth
        }))
      }, manifest.icons)
      expect(sizes.slice(0, 5)).toEqual([192, 512, 512, 180, 32])
      await fresh.screenshot({ path: info.outputPath('pair.png') })
      await fresh.setViewportSize({ width: 320, height: 460 })
      const guide = fresh.locator('.pair details')
      await guide.locator('summary').click()
      await expect(guide).toContainText('install-windows.ps1 pair')
      await expect(guide).toContainText('install-linux.sh pair')
      await expect(guide).toContainText('配对手机')
      await expect(fresh.getByRole('heading', { name: 'ThreadKite' })).toBeInViewport()
      const main = fresh.locator('main')
      expect(await main.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
      await button(fresh, '连接电脑').scrollIntoViewIfNeeded()
      await expect(button(fresh, '连接电脑')).toBeInViewport()
      await fresh.screenshot({ path: info.outputPath('pair-guide.png') })
    } finally {
      await fresh.close()
    }
  })
})

test('失效的新邀请不清除原配对，也不自动切回原设备', async ({ page }) => {
  await lab(page, async () => {
    const origin = new URL(page.url()).origin
    const hasPair = () => page.evaluate(() => !!localStorage.getItem('tl.device'))
    expect(await hasPair()).toBe(true)
    await page.goto('about:blank')
    // The lab does not issue this synthetic invitation. The server will return
    // a real 403 with the revoked header for this ID, not the original device.
    await page.goto(origin + '/#' + 'a'.repeat(32) + '.' + 'b'.repeat(64))
    await expect(page.getByRole('alert')).toBeVisible()
    expect(await hasPair()).toBe(true)
    expect(new URL(page.url()).hash).toBe('')
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    await expect(page.getByRole('alert')).toContainText('邀请')
    // Even a truncated link for the current device must not silently sign in.
    const id = await page.evaluate(() => localStorage.getItem('tl.device')!.split('.')[0])
    await page.getByLabel('配对链接').fill(origin + '/#' + id + '.abc')
    await button(page, '连接电脑').click()
    await expect(page.getByRole('alert')).toHaveText('请输入完整配对链接。')
    await page.getByRole('link', { name: '使用原配对连接' }).click()
    await expect(button(page, '允许一次')).toBeVisible()
    expect(await hasPair()).toBe(true)
  })
})

async function withRetryFixture(
  initial: string,
  run: (link: string) => Promise<void>,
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
      await run(readFileSync(invite, 'utf8'))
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

test('失败轮次支持一键重试（保留草稿）、填入草稿与复制用户消息', async ({ page }) => {
  await withRetryFixture('retry-failed', async (link) => {
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: {
          writeText: async (text: string) => {
            ;(window as unknown as { __copied?: string }).__copied = text
          },
        },
      })
    })
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    await page.goto(link)
    const issue = page.locator('.turn-issue')
    await expect(issue).toBeVisible({ timeout: 10000 })
    await expect(issue).toContainText('本轮任务失败')
    await expect(issue).toContainText('upstream rate limit exceeded')
    await expect(issue.getByRole('button', { name: '重试', exact: true })).toBeVisible()
    await expect(issue.getByRole('button', { name: '编辑后重发', exact: true })).toBeVisible()

    // Copy outgoing user prompt
    await page.locator('.outgoing-actions').getByRole('button', { name: '复制消息', exact: true }).click()
    await expect.poll(() => page.evaluate(() => (window as unknown as { __copied?: string }).__copied)).toBe(
      '修复构建脚本的超时问题',
    )

    // Keep unsent composer draft intact when clicking one-click Retry
    const draftBox = page.getByLabel('继续对话')
    await draftBox.fill('我的未发送草稿')
    await issue.getByRole('button', { name: '重试', exact: true }).click()
    await expect(page.locator('.reply').last()).toContainText('已重试成功：修复构建脚本的超时问题', {
      timeout: 10000,
    })
    await expect(draftBox).toHaveValue('我的未发送草稿')

    // Load prompt into draft editor via Edit-in-draft button
    await draftBox.clear()
    await issue.getByRole('button', { name: '编辑后重发', exact: true }).click()
    await expect(draftBox).toHaveValue('修复构建脚本的超时问题')

    // Load prompt into draft editor via outgoing message action
    await draftBox.clear()
    await page
      .locator('.outgoing-actions')
      .first()
      .getByRole('button', { name: '填入草稿', exact: true })
      .click()
    await expect(draftBox).toHaveValue('修复构建脚本的超时问题')

    await expect
      .poll(() => page.locator('main.history').evaluate((el) => el.scrollWidth <= el.clientWidth))
      .toBe(true)
    expect(errors).toEqual([])
  })
})

test('含图片的失败轮次重试时提示仅重发文字内容', async ({ page }) => {
  await withRetryFixture('retry-failed-media', async (link) => {
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    await page.goto(link)
    const issue = page.locator('.turn-issue')
    await expect(issue).toBeVisible({ timeout: 10000 })
    await issue.getByRole('button', { name: '重试', exact: true }).click()
    await expect(page.locator('.reply').last()).toContainText('已重试成功：检查这张截图里的按钮对齐', {
      timeout: 10000,
    })
    await expect(page.locator('.message')).toContainText('原图片或附件未包含')
    expect(errors).toEqual([])
  })
})

test('中断轮次显示重新发送与编辑后重发按钮', async ({ page }) => {
  await withRetryFixture('retry-interrupted', async (link) => {
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    await page.goto(link)
    await expect(page.getByText('这轮已中断，可以继续发送消息')).toBeVisible({ timeout: 10000 })
    const actions = page.locator('.interrupted-actions')
    await expect(actions.getByRole('button', { name: '重新发送', exact: true })).toBeVisible()
    await expect(actions.getByRole('button', { name: '编辑后重发', exact: true })).toBeVisible()
    await actions.getByRole('button', { name: '编辑后重发', exact: true }).click()
    await expect(page.getByLabel('继续对话')).toHaveValue('把变更整理成发布说明')
    await page.getByLabel('继续对话').clear()
    await actions.getByRole('button', { name: '重新发送', exact: true }).click()
    await expect(page.locator('.reply').last()).toContainText('已重试成功：把变更整理成发布说明', {
      timeout: 10000,
    })
    expect(errors).toEqual([])
  })
})

test('只读会话隐藏重试与编辑按钮，但保留复制用户消息', async ({ page }) => {
  await withRetryFixture('retry-readonly', async (link) => {
    await page.addInitScript(() => {
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: {
          writeText: async (text: string) => {
            ;(window as unknown as { __copied?: string }).__copied = text
          },
        },
      })
    })
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    await page.goto(link)
    const issue = page.locator('.turn-issue')
    await expect(issue).toBeVisible({ timeout: 10000 })
    await expect(page.locator('.turn-issue-actions')).toHaveCount(0)
    await expect(page.getByRole('button', { name: '重试', exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: '编辑后重发', exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: '填入草稿', exact: true })).toHaveCount(0)
    const copyBtn = page.locator('.outgoing-actions').getByRole('button', { name: '复制消息', exact: true })
    await expect(copyBtn).toBeVisible()
    await copyBtn.click()
    await expect.poll(() => page.evaluate(() => (window as unknown as { __copied?: string }).__copied)).toBe(
      '修复构建脚本的超时问题',
    )
    expect(errors).toEqual([])
  })
})
