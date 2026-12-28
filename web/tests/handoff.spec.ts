import { test, expect } from '@playwright/test'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { createInterface } from 'node:readline'
import { resolve } from 'node:path'

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true })
test('旧版手机浏览器可配对、读取首条审批并在断网后恢复', async ({ page }) => {
  const base = resolve('..')
  const app = spawn(resolve(base, '.local/threadline'), ['-lab'], {
    cwd: base,
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  try {
    let url = ''
    for await (const line of createInterface({ input: app.stdout })) {
      if (line.startsWith('http://127.0.0.1:')) {
        url = line
        break
      }
    }
    expect(!!url).toBeTruthy()
    await page.addInitScript(() => {
      Object.defineProperty(AbortSignal, 'any', { value: undefined })
    })
    const button = (name: string) => page.getByRole('button', { name, exact: true })
    const approval = button('允许一次')
    const disconnected = page.getByText(/连接中断/)
    await page.goto(url)
    await expect(approval.or(disconnected)).toBeVisible({ timeout: 10000 })
    await expect(disconnected).toHaveCount(0)
    await expect(approval).toBeVisible()
    await page.addInitScript(() => {
      Object.defineProperty(AbortSignal, 'timeout', { value: undefined })
    })
    await page.reload()
    await expect(approval).toBeVisible()
    await page.context().setOffline(true)
    await button('会话列表').click()
    await expect(disconnected).toBeVisible()
    await page.context().setOffline(false)
    await expect(disconnected).toHaveCount(0, { timeout: 10000 })
    await page.getByText('1 项审批').click()
    await approval.click()
    await expect(page.getByText(/标记只写入了一次/)).toBeVisible({ timeout: 10000 })
  } finally {
    if (app.exitCode === null) {
      const closed = once(app, 'exit')
      app.kill('SIGTERM')
      await closed
    }
  }
})

test('加密配对、审批、双端同步、预览反馈和撤销', async ({ page, context, browser, browserName }) => {
  const base = resolve('..')
  const app = spawn(resolve(base, '.local/threadline'), ['-lab'], {
    cwd: base,
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  try {
    let url = ''
    for await (const line of createInterface({ input: app.stdout })) {
      if (line.startsWith('http://127.0.0.1:')) {
        url = line
        break
      }
    }
    expect(!!url).toBeTruthy()
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    const button = (name: string) => page.getByRole('button', { name, exact: true })
    const shot = (name: string) =>
      page.screenshot({ path: resolve(base, '.local', browserName + '-' + name + '.png') })
    const sealed: Buffer[] = []
    let endpoint = ''
    page.on('request', (r) => {
      if (r.method() === 'POST') {
        endpoint = r.url()
        sealed.push(r.postDataBuffer()!)
      }
    })
    await page.goto(url)
    const approve = button('允许一次')
    await expect(approve).toBeVisible({ timeout: 10000 })
    const other = await context.newPage()
    await other.goto(url)
    await expect(other.getByText('允许一次')).toBeVisible()
    await expect(page.getByText(/请帮我验证手机接续/)).toBeVisible()
    await page.reload()
    await expect(approve).toBeVisible()
    expect(page.url().includes('#')).toBeFalsy()
    expect(await page.evaluate(() => document.body.scrollWidth <= innerWidth)).toBe(true)
    await shot('approval')
    await button('连接详情').click()
    await expect(page.getByRole('dialog')).toBeVisible()
    await button('关闭').click()
    await approve.click()
    await expect(page.getByText(/验证通过。标记只写入了一次/)).toBeVisible({ timeout: 10000 })
    const draft = page.getByRole('textbox', { name: '继续对话' })
    await draft.fill('请继续核对上次操作')
    await page.reload()
    await expect(draft).toHaveValue('请继续核对上次操作')
    await button('发送').click()
    await expect(other.getByText('请继续核对上次操作')).toBeVisible()
    await expect(page.getByText(/已收到补充指令/)).toBeVisible()
    await expect(button('复制代码')).toBeVisible()
    await expect(page.locator('.snippet pre')).toHaveText('cat proof.txt')
    await shot('result')
    expect(sealed.length).toBeGreaterThan(4)
    expect(sealed.some((buf) => buf.includes('请继续核对上次操作') || buf.includes('timeline'))).toBe(
      false,
    )
    const replay = await context.request.post(endpoint, {
      headers: { Origin: new URL(url).origin, 'Content-Type': 'application/octet-stream' },
      data: sealed[1],
    })
    expect(replay.status()).toBe(403)
    await button('更多输入工具').click()
    await button('网页预览').click()
    await button('打开私有预览').click()
    const site = page.frameLocator('iframe')
    await expect(site.getByText('雨后的小径')).toBeVisible()
    await button('点选元素').click()
    await site.getByText('沿途探索').click()
    await expect(page.getByText(/button#explore/)).toBeVisible()
    await page.getByLabel('改动要求').fill('按钮再大一点')
    await shot('preview')
    await button('放入草稿').click()
    await expect(draft).toHaveValue(/button#explore/)
    await expect(other.getByText(/按钮再大一点/)).toHaveCount(0)
    await page.locator('input[type=file]').setInputFiles(resolve(base, 'web/public/icon-192.png'))
    await button('添加到草稿').click()
    await expect(page.getByAltText('截图草稿')).toBeVisible()
    await button('发送').click()
    await expect(other.getByText(/按钮再大一点/)).toBeVisible()
    await expect(page.locator('.outgoing .inline-picture img').last()).toBeVisible()
    await button('连接详情').click()
    await button('设备与通知').click()
    await page.getByLabel('使用者名称').fill('同事')
    await button('生成一次性邀请').click()
    const invite = await page.getByLabel('配对链接').inputValue()
    const reader = await browser.newPage()
    await reader.goto(invite)
    await expect(reader.getByText(/只读模式/)).toBeVisible()
    await expect(reader.getByText(/按钮再大一点/)).toBeVisible()
    await expect(reader.locator('.outgoing .inline-picture')).toHaveCount(0)
    await expect(reader.getByLabel('继续对话')).toHaveCount(0)
    const reused = await browser.newPage()
    await reused.goto(invite)
    await expect(reused.getByRole('alert')).toBeVisible()
    await reused.close()
    await button('返回').click()
    await button('连接详情').click()
    await button('设备与通知').click()
    page.once('dialog', (d) => d.accept())
    await page.getByRole('button', { name: /^撤销设备 / }).click()
    await expect(reader.getByRole('alert')).toBeVisible({ timeout: 11000 })
    await reader.close()
    await button('返回').click()
    await button('会话列表').click()
    await expect(page.getByRole('button', { name: /^置顶 / })).toBeVisible()
    await page.getByRole('button', { name: /^置顶 / }).click()
    await shot('list')
    await button('新建会话').click()
    await draft.fill('新的独立任务')
    await button('发送').click()
    await expect(page.getByText('新的独立任务')).toBeVisible()
    await expect(other.getByText('新的独立任务')).toHaveCount(0)
    expect(errors).toEqual([])
  } finally {
    if (app.exitCode === null) {
      const closed = once(app, 'exit')
      app.kill('SIGTERM')
      await closed
    }
  }
})
