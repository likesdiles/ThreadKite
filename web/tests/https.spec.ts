import { test, expect } from '@playwright/test'
import { spawn, execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { createInterface } from 'node:readline'
import { createServer } from 'node:net'
import { localTLSProxy } from './local-tls'
import { resolve, join } from 'node:path'
import { mkdtempSync, rmSync, readFileSync } from 'node:fs'

test('隔离 HTTPS 子域、访客链接和即时撤销', async ({ browserName, playwright }) => {
  if (process.env.TL_QA_DIR) test.setTimeout(95000)
  const base = resolve('..')
  const dir = mkdtempSync(resolve(base, '.local/tls-'))
  const key = join(dir, 'key.pem'),
    cert = join(dir, 'cert.pem')
  execFileSync(
    'openssl',
    [
      'req',
      '-x509',
      '-newkey',
      'rsa:2048',
      '-nodes',
      '-keyout',
      key,
      '-out',
      cert,
      '-days',
      '1',
      '-subj',
      '/CN=desk.threadline.example.com',
    ],
    { stdio: 'ignore' },
  )
  const portPicker = createServer()
  portPicker.listen(0, '127.0.0.1')
  await once(portPicker, 'listening')
  const qa = process.env.TL_QA_DIR
  const port = qa ? Number(process.env.TL_QA_PORT) : (portPicker.address() as { port: number }).port
  portPicker.close()
  await once(portPicker, 'close')
  const origin = 'https://desk.threadline.example.com:' + port
  const { proxy, proxyPort } = await localTLSProxy(port)
  const browser = await playwright[browserName].launch({
    proxy: { server: 'http://127.0.0.1:' + proxyPort },
  })
  function start(host: string, domain: string, file: string) {
    const flags = qa
      ? ['-relay', '-relay-ip', '127.0.0.1', '-relay-ca', join(qa, 'root.crt')]
      : ['-port', String(port), '-cert', cert, '-key', key]
    const secret = qa
      ? readFileSync(join(qa, file), 'utf8').match(/^THREADLINE_RELAY_KEY=(.+)$/m)?.[1]
      : ''
    const child = spawn(
      resolve(base, '.local/threadline'),
      ['-lab', '-origin', host, '-preview-domain', domain, ...flags],
      {
        cwd: base,
        env: { ...process.env, THREADLINE_RELAY_KEY: secret },
        stdio: ['ignore', 'pipe', 'inherit'],
      },
    )
    // A worker timeout must not leave an agent occupying the next test's route.
    const stop = () => { if (child.exitCode === null && !child.signalCode) child.kill('SIGTERM') }
    process.once('exit', stop)
    child.once('exit', () => process.off('exit',stop))
    return child
  }
  const app = start(origin, 'view.threadline.example.com', '.env')
  const otherOrigin = 'https://dev.threadline.example.com:' + port
  const other = qa
    ? start(otherOrigin, 'second.threadline.example.com', 'private/dev.threadline.example.com.env')
    : undefined
  try {
    let url = ''
    for await (const line of createInterface({ input: app.stdout })) {
      if (line.startsWith(origin + '/#')) {
        url = line
        break
      }
    }
    expect(!!url).toBe(true)
    const page = await browser.newPage({
      ignoreHTTPSErrors: true,
      viewport: { width: 390, height: 844 },
    })
    // Never log the preview URL or the invite, even on a failed hosted run.
    const loads: string[] = []
    const previewHost = (url: string) => new URL(url).hostname.endsWith('.view.threadline.example.com')
    page.on('response', r => {
      if (!previewHost(r.url())) return
      const kind = ['pick.js', 'setup.js', 'assets.js'].find(name => new URL(r.url()).pathname === '/.threadline/' + name)
      loads.push((kind || r.request().resourceType()) + ' ' + r.status())
    })
    page.on('requestfailed', r => {
      if (previewHost(r.url())) {
        const reason = r.failure()?.errorText.match(/net::ERR_[A-Z_]+/)?.[0] || 'transport'
        loads.push(r.resourceType() + ' failed ' + reason)
      }
    })
    async function ready() {
      try {
        const wait = () => expect(button('点选元素')).toBeEnabled({ timeout: qa ? 18000 : 12000 })
        try { await wait() }
        catch (error) {
          // Only a failed document transport can acquire a replacement grant.
          // Authorization failures and missing editor scripts must fail the gate.
          if (!qa || !loads.some(x => x.startsWith('document failed '))) throw error
          console.warn('Reconnecting private preview after failed document',loads)
          loads.length = 0
          await button('返回').click()
          await button('查看').click()
          await wait()
        }
        loads.length = 0
      } catch (e) {
        console.error('Private preview responses', loads, 'child frames', page.frames().length - 1)
        throw e
      }
    }
    const button = (name: string) => page.getByRole('button', { name, exact: true })
    if (qa) {
      for (const address of [origin, otherOrigin]) {
        await expect
          .poll(
            async () => {
              try {
                return (await page.goto(address))?.status()
              } catch {
                return 0
              }
            },
            { timeout: 15000 },
          )
          .toBe(200)
      }
      await page.goto('about:blank')
    }
    // Docker network changes can interrupt Chromium before the initial
    // document loads. Retry only that navigation, never a pairing response.
    for (let attempt = 0; ; attempt++) {
      try {
        await page.goto(url, { waitUntil: 'commit' })
        break
      } catch (error) {
        if (qa && attempt === 0 &&
            String(error).includes('net::ERR_NETWORK_CHANGED')) continue
        const reason = String(error).match(/net::ERR_[A-Z_]+/)?.[0] || 'navigation failed'
        throw new Error('Initial HTTPS document unavailable: ' + reason)
      }
    }
    await expect(button('允许一次')).toBeVisible()
    await button('连接详情').click()
    if (qa) {
      await page.getByText('切换电脑').click()
      await expect(page.getByRole('link', { name: /dev.threadline.example.com.*在线/ })).toBeVisible()
      await expect(page.getByText(/third.threadline.example.com/)).toHaveCount(0)
      await page.getByText('切换电脑').click()
    }
    await button('网页预览').click()
    await button('打开私有预览').click()
    await ready()
    await button('返回').click()
    await button('查看').click()
    await ready()
    await button('返回').click()
    await button('撤销预览').click()
    await expect(button('撤销预览')).toHaveCount(0)
    page.once('dialog', (d) => d.accept())
    await button('创建公开链接 · 5 小时').click()
    const shared = await page.getByLabel('分享链接', { exact: true }).inputValue()
    const guest = await browser.newPage({ ignoreHTTPSErrors: true })
    const guestOrigin = new URL(shared).origin
    expect(guestOrigin).not.toBe(origin)
    expect((await guest.goto(guestOrigin))?.status()).toBe(403)
    try { await guest.goto(shared) }
    catch { throw new Error('Public preview navigation failed') }
    await expect(guest.getByText('沿途探索')).toBeVisible()
    await expect(guest.locator('script[src*="pick.js"]')).toHaveCount(0)
    expect(await guest.content()).not.toContain('threadline-element')
    await guest.goto(origin)
    await expect(guest.getByText('连接电脑')).toBeVisible()
    await button('撤销预览').click()
    await expect(button('撤销预览')).toHaveCount(0)
    expect((await guest.goto(guestOrigin))?.status()).toBe(404)
  } finally {
    if (other && other.exitCode === null) {
      const exited = once(other, 'exit')
      other.kill('SIGTERM')
      await exited
    }
    if (app.exitCode === null) {
      const closed = once(app, 'exit')
      app.kill('SIGTERM')
      await closed
    }
    await browser.close()
    proxy.close()
    rmSync(dir, { recursive: true, force: true })
  }
})
