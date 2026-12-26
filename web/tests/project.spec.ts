import { test, expect } from '@playwright/test'
import { spawn, execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { createServer } from 'node:http'
import { createInterface } from 'node:readline'
import { resolve, join } from 'node:path'
import { mkdtempSync, rmSync, writeFileSync, mkdirSync, statSync } from 'node:fs'

test('独立项目、文件与 Git、终端、断网与持久配对', async ({ page }) => {
  test.setTimeout(60000)
  const base = resolve('..'),
    bin = resolve(base, '.local/threadline')
  const temp = mkdtempSync('/tmp/threadline-check-')
  const project = join(temp, 'workspace'),
    db = join(temp, 'private')
  mkdirSync(project)
  const env = {
    PATH: process.env.PATH,
    HOME: temp,
    CODEX_HOME: temp,
    TMPDIR: temp,
    NO_PROXY: '127.0.0.1,localhost',
    GIT_ALLOW_PROTOCOL: 'file',
    HTTPS_PROXY: 'http://127.0.0.1:1',
    HTTP_PROXY: 'http://127.0.0.1:1',
    RUST_LOG: 'error',
  }
  const git = (...args: string[]) => execFileSync('git', args, { cwd: project, env, stdio: 'ignore' })
  git('init', '-q')
  writeFileSync(join(project, 'Review.md'), 'first line\n')
  git('add', 'Review.md')
  git('-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', 'commit', '-qm', 'fixture')
  writeFileSync(join(project, 'Review.md'), 'first line\nsecond line\n')
  writeFileSync(join(project, '.env'), 'LOCAL_FIXTURE=1')
  const demo = createServer((_, res) => {
    res.setHeader('Content-Type', 'text/html')
    res.end('<h1>project-preview</h1>')
  })
  demo.listen(0, '127.0.0.1')
  await once(demo, 'listening')
  const args = [
    '-project',
    project,
    '-control',
    '-terminal',
    '-data',
    db,
    '-ports',
    String((demo.address() as { port: number }).port),
  ]
  const launch = () => spawn(bin, args, { cwd: temp, env, stdio: ['ignore', 'pipe', 'pipe'] })
  let app = launch()
  async function stop() {
    if (app.exitCode === null && app.signalCode === null) {
      const closed = once(app, 'exit')
      app.kill('SIGTERM')
      await closed
    }
  }
  async function address() {
    for await (const line of createInterface({ input: app.stdout! }))
      if (line.startsWith('http://127.0.0.1:')) return line
    throw Error('agent failed to start')
  }
  try {
    const url = await address()
    const button = (name: string) => page.getByRole('button', { name, exact: true })
    const tools = async (name: string) => {
      await button('连接详情').click()
      await button(name).click()
    }
    await page.goto(url)
    await expect(button('新建会话')).toBeVisible()
    const origin = new URL(url)
    args.push('-port', origin.port)
    const socket = execFileSync(bin, [...args, '-print-socket'], {
      cwd: temp,
      env,
      encoding: 'utf8',
    }).trim()
    expect(statSync(socket).isSocket()).toBe(true)
    await tools('项目文件')
    await expect(page.getByText('.env', { exact: true })).toHaveCount(0)
    await button('Review.md').click()
    await expect(page.getByText(/second line/)).toBeVisible()
    await button('返回').click()
    await tools('Git 改动')
    await expect(page.locator('.patch .added')).toContainText('+second line')
    await button('返回').click()
    await tools('终端')
    await button('启动本机终端').click()
    await page.getByPlaceholder('输入命令').fill("printf 'verified-%d\\n' 17")
    await button('运行命令').click()
    await expect(page.getByText(/verified-17/)).toBeVisible()
    await button('结束终端').click()
    await button('返回').click()
    await page.context().setOffline(true)
    await button('刷新会话').click()
    await expect(page.getByText(/连接中断/)).toBeVisible()
    await page.context().setOffline(false)
    await button('刷新会话').click()
    await expect(page.getByText(/连接中断/)).toHaveCount(0)
    await stop()
    app = launch()
    await address()
    await page.goto(origin.origin)
    await expect(button('新建会话')).toBeVisible()
    await tools('网页预览')
    await button('打开私有预览').click()
    await expect(page.frameLocator('iframe').getByText('project-preview')).toBeVisible()
    const previewOrigin = new URL(
      page
        .frames()
        .find((f) => f !== page.mainFrame())!
        .url(),
    ).origin
    execFileSync(bin, [...args, '-reset-devices'], { cwd: temp, env, stdio: 'ignore' })
    await expect
      .poll(
        async () => {
          try {
            const r = await fetch(previewOrigin, { signal: AbortSignal.timeout(1200) })
            return r.status
          } catch {
            return 0
          }
        },
        { timeout: 6000 },
      )
      .toBe(0)
    await expect(page.getByRole('alert')).toBeVisible({ timeout: 11000 })
  } finally {
    await stop()
    demo.close()
    rmSync(temp, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 })
  }
})
