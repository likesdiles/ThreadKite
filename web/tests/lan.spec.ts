import { test, expect } from '@playwright/test'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { createInterface } from 'node:readline'
import { createServer } from 'node:net'
import { resolve, join } from 'node:path'
import { mkdtempSync, rmSync, readFileSync } from 'node:fs'
import { X509Certificate } from 'node:crypto'
import { get } from 'node:https'

test('无预览域名的局域网 TLS、审批队列与点选', async ({ browser, browserName }) => {
  const base = resolve('..')
  const dir = mkdtempSync(resolve(base, '.local/lan-proof-'))
  const pick = createServer()
  pick.listen(0, '127.0.0.1')
  await once(pick, 'listening')
  const { port } = pick.address() as { port: number }
  pick.close()
  await once(pick, 'close')
  const app = spawn(
    resolve(base, '.local/threadline'),
    ['-lab', '-lan', '-bind', '127.0.0.1', '-port', String(port), '-data', dir],
    { cwd: base, stdio: ['ignore', 'pipe', 'pipe'] },
  )
  try {
    let url = ''
    for await (const line of createInterface({ input: app.stdout })) {
      if (line.startsWith('https://127.0.0.1:')) {
        url = line
        break
      }
    }
    expect(!!url).toBe(true)
    const ca = new X509Certificate(
      readFileSync(join(dir, 'lan-127.0.0.1', 'Threadline-LAN.cer')),
    ).toString()
    async function trustedStatus(target: string) {
      return new Promise<number | undefined>((done, fail) =>
        get(target, { ca, rejectUnauthorized: true }, (r) => {
          r.resume()
          done(r.statusCode)
        }).on('error', fail),
      )
    }
    expect(await trustedStatus(new URL(url).origin)).toBe(200)
    const page = await browser.newPage({
      ignoreHTTPSErrors: true,
      viewport: { width: 390, height: 844 },
    })
    const button = (name: string) => page.getByRole('button', { name, exact: true })
    await page.goto(url)
    await expect(button('允许一次')).toBeVisible()
    await button('会话列表').click()
    await expect(page.getByText('1 项审批')).toBeVisible()
    await page.screenshot({ path: resolve(base, '.local', browserName + '-queue.png') })
    await page.getByText('1 项审批').click()
    await expect(button('允许一次')).toBeVisible()
    await button('连接详情').click()
    await button('网页预览').click()
    await expect(button('创建公开链接 · 5 小时')).toHaveCount(0)
    await button('打开私有预览').click()
    await button('点选元素').click()
    await page.frameLocator('iframe').getByText('沿途探索').click()
    const child = new URL(
      page
        .frames()
        .find((f) => f !== page.mainFrame())!
        .url(),
    )
    expect(child.protocol).toBe('https:')
    expect(child.hostname).toBe('127.0.0.1')
    expect(child.port).not.toBe(String(port))
    expect(await trustedStatus(child.origin)).toBe(403)
    await expect(page.getByText(/button#explore/)).toBeVisible()
    await page.close()
  } finally {
    if (app.exitCode === null) {
      const closed = once(app, 'exit')
      app.kill('SIGTERM')
      await closed
    }
    rmSync(dir, { recursive: true, force: true })
  }
})
