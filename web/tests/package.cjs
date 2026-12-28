const { chromium } = require('playwright')
const { spawn } = require('node:child_process')
const { once } = require('node:events')
const { createInterface } = require('node:readline')
const { existsSync, readFileSync } = require('node:fs')
const { join } = require('node:path')

;(async () => {
  const cwd = process.argv[2]
  const app = spawn('./threadline', ['-lab'], { cwd, stdio: ['ignore', 'pipe', 'inherit'] })
  let browser
  try {
    let url = ''
    for await (const line of createInterface({ input: app.stdout }))
      if (line.startsWith('http://127.0.0.1:')) {
        url = line
        break
      }
    if (!url) throw Error('missing address')
    browser = await chromium.launch()
    const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
    await page.goto(url)
    await page.getByRole('button', { name: '允许一次' }).click({ timeout: 11000 })
    await page.getByText(/标记只写入了一次/).waitFor({ timeout: 11000 })
    await page.getByRole('button', { name: '更多输入工具' }).click()
    await page.getByRole('button', { name: '网页预览', exact: true }).click()
    await page.getByText('打开私有预览').click()
    await page.getByRole('button', { name: '点选元素' }).click({ timeout: 11000 })
    await page.frameLocator('iframe').getByText('沿途探索').click()
    await page.getByText(/button#explore/).waitFor({ timeout: 6000 })
    console.log('Extracted macOS package lab: approval, marker and preview selection passed')
    const apk = join(cwd, 'ThreadKite-android.apk')
    if (existsSync(apk)) {
      await page.reload()
      await page.getByRole('button', { name: '连接详情' }).click({ timeout: 11000 })
      await page.getByRole('button', { name: '设备与通知' }).click()
      const download = page.waitForEvent('download', { timeout: 15000 })
      await page.getByRole('button', { name: /下载安卓客户端/ }).click()
      const saved = await (await download).path()
      if (!readFileSync(saved).equals(readFileSync(apk))) throw Error('apk mismatch')
      console.log('Encrypted owner download matches bundled APK')
    }
  } finally {
    if (browser) await browser.close()
    if (app.exitCode === null) {
      const closed = once(app, 'exit')
      app.kill('SIGTERM')
      await closed
    }
  }
})().catch(() => {
  console.error('package smoke test failed')
  process.exitCode = 1
})
