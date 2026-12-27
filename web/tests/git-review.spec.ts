import { test, expect } from '@playwright/test'
import { spawn, execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { createInterface } from 'node:readline'
import { resolve, join } from 'node:path'
import { mkdtempSync, rmSync, writeFileSync, mkdirSync } from 'node:fs'

test('桌面端分栏 Git 审阅抽屉、行内评论与移动端全屏审阅', async ({ page }) => {
  test.setTimeout(60000)
  const base = resolve('..')
  const bin = resolve(base, '.local/threadline')
  const temp = mkdtempSync('/tmp/threadline-diff-review-')
  const project = join(temp, 'workspace')
  const db = join(temp, 'private')
  mkdirSync(join(project, 'src'), { recursive: true })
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
  writeFileSync(
    join(project, 'src/app.ts'),
    'export function greet(name: string) {\n  return `Hello, ${name}`\n}\n',
  )
  writeFileSync(join(project, 'README.md'), '# Demo\n\nInitial docs.\n')
  git('add', '.')
  git('-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', 'commit', '-qm', 'init')

  // Multi-file edits: modified, untracked, and secret dotfile (which must be filtered out)
  writeFileSync(
    join(project, 'src/app.ts'),
    'export function greet(name: string, excited = false) {\n  const suffix = excited ? "!" : ""\n  return `Hello, ${name}${suffix}`\n}\n',
  )
  writeFileSync(
    join(project, 'README.md'),
    '# Demo\n\nInitial docs.\n\n## Changes\nStructured diff review.\n',
  )
  writeFileSync(join(project, 'src/notes.ts'), 'export const VERSION = "1.0.0"\nexport const READY = true\n')
  writeFileSync(join(project, '.env'), 'SECRET_TOKEN=hidden\n')

  const args = ['-project', project, '-control', '-data', db]
  const app = spawn(bin, args, { cwd: temp, env, stdio: ['ignore', 'pipe', 'pipe'] })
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

    // 1. Desktop (>= 1200px): split-pane review drawer beside conversation
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(url)
    await expect(button('新建会话')).toBeVisible()
    await button('新建会话').click()
    const composer = page.getByLabel('继续对话')
    await expect(composer).toBeVisible()

    // Open docked Git changes drawer
    await page.getByRole('button', { name: '查看 Git 改动' }).click()
    const drawer = page.locator('.review-drawer')
    await expect(drawer).toBeVisible()
    await expect(page.locator('.surface.conversation')).toBeVisible()
    await expect(composer).toBeVisible()

    // Verify summary counts and file list (.env excluded)
    await expect(drawer.getByText('3 个文件')).toBeVisible()
    await expect(drawer.getByText('.env', { exact: true })).toHaveCount(0)

    // Select src/app.ts and verify unified hunk with line numbers and tinting
    await drawer.getByRole('button', { name: /src\/app\.ts/ }).click()
    await expect(drawer.locator('.patch.structured .hunk')).toBeVisible()
    await expect(drawer.locator('.patch.structured .added').first()).toContainText('+')
    await expect(drawer.locator('.patch.structured .removed').first()).toContainText('-')

    // Click line 2 in the gutter to open inline comment box
    await drawer.getByRole('button', { name: '评论第 2 行' }).first().click()
    const commentBox = drawer.getByLabel('行内评论内容')
    await expect(commentBox).toBeVisible()
    await commentBox.fill('请避免使用默认参数导致调用方歧义')

    if (process.env.CAPTURE_SCREENSHOTS === '1') {
      await page.screenshot({ path: '/tmp/diff-review-desktop.png', fullPage: false })
    }

    // Submit inline comment -> inserts into draft and keeps desktop drawer open
    await drawer.getByRole('button', { name: '插入草稿' }).click()
    await expect(composer).toHaveValue(/src\/app\.ts:L2\n请避免使用默认参数导致调用方歧义/)
    await expect(drawer).toBeVisible()

    // Switch to untracked file src/notes.ts
    await drawer.getByRole('button', { name: /src\/notes\.ts/ }).click()
    await expect(drawer.locator('.patch.structured .added').first()).toContainText('+export const VERSION')

    // Close drawer
    await drawer.getByRole('button', { name: '返回' }).click()
    await expect(drawer).toHaveCount(0)

    // 2. Mobile (< 1200px): full-screen Git review surface
    await page.setViewportSize({ width: 390, height: 844 })
    await composer.fill('')
    await page.getByRole('button', { name: '连接详情' }).click()
    await button('Git 改动').click()
    await expect(page.locator('.review-drawer')).toHaveCount(0)
    await expect(page.locator('.diff-review')).toBeVisible()
    await expect(page.getByText('3 个文件')).toBeVisible()

    // Select README.md and add a line comment -> inserts into draft and returns to composer
    await page.getByRole('button', { name: /README\.md/ }).click()
    await page.getByRole('button', { name: '评论第 5 行' }).first().click()
    const mobileComment = page.getByLabel('行内评论内容')
    await expect(mobileComment).toBeVisible()
    await mobileComment.fill('补充使用示例')

    if (process.env.CAPTURE_SCREENSHOTS === '1') {
      await page.screenshot({ path: '/tmp/diff-review-mobile.png', fullPage: false })
    }

    await page.getByRole('button', { name: '插入草稿' }).click()
    await expect(composer).toBeVisible()
    await expect(composer).toHaveValue(/README\.md:L5\n补充使用示例/)
  } finally {
    await stop()
    rmSync(temp, { recursive: true, force: true, maxRetries: 5, retryDelay: 200 })
  }
})
