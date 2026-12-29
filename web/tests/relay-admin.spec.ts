import { test, expect } from '@playwright/test'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { createServer } from 'node:net'
import { resolve, join } from 'node:path'
import { mkdtempSync, rmSync, readFileSync } from 'node:fs'

async function port() {
  const socket = createServer().listen(0, '127.0.0.1')
  await once(socket, 'listening')
  const { port } = socket.address() as { port: number }
  socket.close()
  await once(socket, 'close')
  return String(port)
}

test('私有站点管理、下载、停用、重签和删除', async ({ page, request }) => {
  const base = resolve('..')
  const dir = mkdtempSync(join(base, '.local/admin-proof-'))
  const admin = await port()
  const url = 'http://127.0.0.1:' + admin
  const app = spawn(join(base, '.local/threadline'), ['-relay-server', '-port', await port(), '-admin-port', admin], {
    env: { PATH: process.env.PATH, HOME: dir, THREADLINE_ADMIN_DIR: dir, THREADLINE_SITE_DOMAIN: 'pool.example.org' },
    cwd: base,
  })
  try {
    await expect(async () => expect((await request.get(url)).status()).toBe(200)).toPass({ timeout: 6000 })
    await page.goto(url)
    const click = (id: string) => page.locator('#' + id).click()
    const login = async (key: string) => {
      await page.fill('#key', key)
      await page.click('#login button')
    }
    await login('wrong')
    await expect(page.locator('#notice')).toContainText('密钥无效')
    await login(readFileSync(join(dir, 'admin.key'), 'utf8').trim())
    await expect(page.locator('#empty')).toContainText('还没有')
    async function download() {
      const file = page.waitForEvent('download')
      await click('download')
      const item = await file
      const name = item.suggestedFilename()
      expect(name).toMatch(/^u-[a-f0-9]{24}\.pool\.example\.org\.threadline$/)
      const body = readFileSync(await item.path(), 'utf8')
      expect(body.startsWith('DESK_HOST=' + name.replace(/\.threadline$/, '') + '\n')).toBe(true)
      expect(/\nTHREADLINE_RELAY_KEY=[a-f0-9]{64}\nTHREADLINE_MANAGED_SITE=1\n$/.test(body)).toBe(true)
      await click('cancel')
      return body
    }
    for (const name of ['林川', '周雨', '夏明']) {
      await click('add')
      await page.fill('#name', name)
      await click('confirm')
      await download()
    }
    const row = page.locator('#rows .row').filter({ hasText: '林川' })
    await expect(row.getByText('删除')).toHaveCount(0)
    await row.getByText('停用').click()
    await click('confirm')
    await expect(row.locator('.state')).toHaveText('已停用')
    await page.click('[data-filter=paused]')
    await expect(page.locator('#rows .row')).toHaveCount(1)
    await page.click('[data-filter=all]')
    if (process.env.THREADKITE_ADMIN_SHOTS) {
      await page.screenshot({ path: join(process.env.THREADKITE_ADMIN_SHOTS, 'admin.png') })
    }
    await page.setViewportSize({ width: 375, height: 790 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
    if (process.env.THREADKITE_ADMIN_SHOTS) {
      await page.screenshot({ path: join(process.env.THREADKITE_ADMIN_SHOTS, 'mobile.png'), fullPage: true })
    }
    await row.getByText('删除').click()
    await expect(page.locator('#title')).toHaveText('永久删除「林川」？')
    await expect(page.locator('#detail')).toContainText(await row.locator('.host').innerText())
    await expect(page.locator('#cancel')).toBeFocused()
    await click('cancel')
    await expect(row.locator('.state')).toHaveText('已停用')
    await row.getByText('重新启用').click()
    await click('confirm')
    await expect(row.locator('.state')).toHaveText('离线')
    await page.fill('#search', '林川')
    await expect(page.locator('#rows .row')).toHaveCount(1)
    await row.getByText('重签配置').click()
    await click('confirm')
    await download()
    await row.getByText('停用').click()
    await click('confirm')
    await row.getByText('删除').click()
    await expect(page.locator('#confirm')).toHaveText('确认删除')
    await click('confirm')
    await expect(row).toHaveCount(0)
    await expect(page.locator('#rows .row')).toHaveCount(2)
    await expect(page.locator('#domain')).toContainText('已分配 2')
    await page.reload()
    await login(readFileSync(join(dir, 'admin.key'), 'utf8').trim())
    await expect(page.locator('#rows .row')).toHaveCount(2)
    await expect(row).toHaveCount(0)
    await click('exit')
    await expect(page.locator('#key')).toBeVisible()
    await expect(page.locator('#key')).toHaveValue('')
    expect(await page.evaluate(() => localStorage.length + sessionStorage.length)).toBe(0)
  } finally {
    if (app.exitCode === null && !app.signalCode) {
      const exit = once(app, 'exit')
      app.kill()
      await exit
    }
    rmSync(dir, { recursive: true, force: true })
  }
})
