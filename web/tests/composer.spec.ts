import { test, expect } from '@playwright/test'
import { spawn, execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { resolve, join } from 'node:path'
import {
  existsSync,
  mkdtempSync,
  readFileSync,
  realpathSync,
  rmSync,
  writeFileSync,
  mkdirSync,
  symlinkSync,
} from 'node:fs'

test('composer @file autocomplete, /command palette, and operator boundaries', async ({
  page,
  browser,
}) => {
  test.setTimeout(60000)
  const temp = realpathSync(mkdtempSync('/tmp/threadline-composer-'))
  const project = join(temp, 'workspace')
  const outside = join(temp, 'outside')
  const bin = join(temp, 'composer-fixture')
  mkdirSync(join(project, 'web/src'), { recursive: true })
  mkdirSync(join(project, 'internal/workspace'), { recursive: true })
  mkdirSync(join(project, 'node_modules/pkg'), { recursive: true })
  mkdirSync(outside, { recursive: true })

  const git = (...args: string[]) =>
    execFileSync('git', args, { cwd: project, stdio: 'ignore' })
  git('init', '-q')
  writeFileSync(join(project, 'web/src/App.vue'), '<template>app</template>\n')
  writeFileSync(join(project, 'web/src/ComposerMenu.vue'), '<template>menu</template>\n')
  writeFileSync(join(project, 'internal/workspace/tools.go'), 'package workspace\n')
  writeFileSync(join(project, 'README.md'), '# Demo\n')
  writeFileSync(join(project, '.env'), 'SECRET=1\n')
  writeFileSync(join(project, 'private.key'), 'KEY\n')
  writeFileSync(join(project, 'node_modules/pkg/app.js'), 'module.exports = 1\n')
  writeFileSync(join(outside, 'leak.txt'), 'secret\n')
  symlinkSync(join(outside, 'leak.txt'), join(project, 'linked-app.txt'))
  git('add', 'README.md')
  git('-c', 'user.name=Fixture', '-c', 'user.email=fixture@example.invalid', 'commit', '-qm', 'init')
  writeFileSync(join(project, 'README.md'), '# Demo\nupdated\n')

  execFileSync('go', ['build', '-o', bin, 'tests/composer_fixture.go'])
  const server = spawn(bin, [resolve('dist')], {
    cwd: project,
    stdio: ['ignore', 'ignore', 'inherit'],
  })

  try {
    const ownerInvite = join(project, 'owner-invite')
    const opInvite = join(project, 'operator-invite')
    await expect.poll(() => existsSync(ownerInvite)).toBeTruthy()
    const ownerUrl = readFileSync(ownerInvite, 'utf8')
    const opUrl = readFileSync(opInvite, 'utf8')

    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(ownerUrl)

    const button = (name: string) => page.getByRole('button', { name, exact: true })
    await expect(page.getByText('初始会话').first()).toBeVisible()
    await page.getByRole('button', { name: /初始会话/ }).first().click()

    const editor = page.getByLabel('继续对话')
    await expect(editor).toBeVisible()

    // 1. Email address should NOT open @file menu
    await editor.fill('contact user@app.example')
    await expect(page.getByRole('listbox')).toHaveCount(0)

    // 2. Typing @app opens ranked file search menu and excludes unsafe/symlinked files
    await editor.fill('Inspect @app')
    const fileMenu = page.getByRole('listbox', { name: '项目文件建议' })
    await expect(fileMenu).toBeVisible()
    await expect(fileMenu.getByRole('option', { name: /App\.vue/ })).toBeVisible()
    await expect(fileMenu.getByText('.env')).toHaveCount(0)
    await expect(fileMenu.getByText('private.key')).toHaveCount(0)
    await expect(fileMenu.getByText('node_modules')).toHaveCount(0)
    await expect(fileMenu.getByText('linked-app.txt')).toHaveCount(0)

    if (process.env.CAPTURE_SCREENSHOTS === '1') {
      await page.screenshot({ path: '/tmp/composer-file-search-desktop.png' })
    }

    // 3. Pressing Enter inserts @web/src/App.vue and keeps focus in composer
    await editor.press('Enter')
    await expect(fileMenu).toHaveCount(0)
    await expect(editor).toHaveValue('Inspect @web/src/App.vue ')
    await expect(editor).toBeFocused()

    // 4. Typing / at start opens command palette with all owner commands
    await editor.fill('/')
    const cmdMenu = page.getByRole('listbox', { name: '快捷命令菜单' })
    await expect(cmdMenu).toBeVisible()
    await expect(cmdMenu.getByRole('option', { name: /\/new/ })).toBeVisible()
    await expect(cmdMenu.getByRole('option', { name: /\/model/ })).toBeVisible()
    await expect(cmdMenu.getByRole('option', { name: /\/git/ })).toBeVisible()
    await expect(cmdMenu.getByRole('option', { name: /\/files/ })).toBeVisible()
    await expect(cmdMenu.getByRole('option', { name: /\/shell/ })).toBeVisible()
    await expect(cmdMenu.getByRole('option', { name: /\/preview/ })).toBeVisible()
    await expect(cmdMenu.getByRole('option', { name: /\/rename/ })).toBeVisible()
    await expect(cmdMenu.getByRole('option', { name: /\/clear/ })).toBeVisible()

    if (process.env.CAPTURE_SCREENSHOTS === '1') {
      await page.screenshot({ path: '/tmp/composer-command-palette-desktop.png' })
    }

    // 5. Escape closes menu, then /git + Enter opens Git panel
    await editor.press('Escape')
    await expect(cmdMenu).toHaveCount(0)
    await editor.fill('/git')
    await expect(cmdMenu).toBeVisible()
    await editor.press('Enter')
    await expect(page.locator('.patch .added')).toContainText('+updated')
    await button('返回').click()

    // 6. /files + Tab opens Files panel
    await editor.fill('/files')
    await expect(cmdMenu).toBeVisible()
    await editor.press('Tab')
    await expect(button('README.md')).toBeVisible()
    await button('返回').click()

    // 7. /model + Enter opens model selector dialog
    await editor.fill('/model')
    await expect(cmdMenu).toBeVisible()
    await editor.press('Enter')
    const modelDialog = page.locator('dialog').filter({ hasText: '模型与思考强度' })
    await expect(modelDialog).toBeVisible()
    // A native close event is queued after the dialog restores focus.
    // Deliver it deterministically after the next command has been typed.
    const delayedClose = await modelDialog.evaluateHandle((el) => ({
      ready: new Promise<void>((resolve) => {
        el.addEventListener('close', (e) => {
          e.stopImmediatePropagation()
          resolve()
        }, { once: true, capture: true })
      }),
    }))
    await button('关闭').click()
    await delayedClose.evaluate(({ ready }) => ready)
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(editor).toBeFocused()

    // 8. /rename inline argument updates thread name
    await editor.fill('/rename 新标题')
    const renameOption = cmdMenu.getByRole('option', { name: /新标题/ })
    await expect(renameOption).toBeVisible()
    await modelDialog.dispatchEvent('close')
    await expect(renameOption).toBeVisible()
    await editor.press('Enter')
    await expect(page.getByText('会话名称已更新')).toBeVisible()

    // 9. /clear empties draft
    await editor.fill('/clear')
    await expect(cmdMenu).toBeVisible()
    await editor.press('Enter')
    await expect(editor).toHaveValue('')

    // 10. Mobile viewport: quick-insert @ and / buttons work without clipping
    for (const width of [320, 360, 375]) {
      await page.setViewportSize({ width, height: 667 })
      await expect(button('更多输入工具')).toBeVisible()
      await expect(button('发送')).toBeInViewport({ ratio: 1 })
      expect(await page.locator('form .bar').evaluate(bar =>
        bar.scrollWidth <= bar.clientWidth && bar.querySelector('.model-name')!.clientWidth > 32,
      )).toBe(true)
    }
    await button('更多输入工具').click()
    await expect(button('添加文件')).toBeVisible()
    await expect(button('网页预览')).toBeVisible()
    await expect(button('引用项目文件')).toBeVisible()
    await expect(button('快捷命令')).toBeVisible()
    await button('引用项目文件').click()
    await expect(page.getByRole('dialog', { name: '输入工具' })).toHaveCount(0)
    await expect(fileMenu).toBeVisible()
    await expect(fileMenu.getByRole('option', { name: /ComposerMenu\.vue/ })).toBeVisible()
    if (process.env.CAPTURE_SCREENSHOTS === '1') {
      await page.screenshot({ path: '/tmp/composer-file-search-mobile.png' })
    }
    await editor.press('Escape')

    // 11. Operator device RBAC boundaries
    const op = await browser.newPage({ viewport: { width: 1280, height: 800 } })
    try {
      await op.goto(opUrl)
      await expect(op.getByRole('button', { name: /新标题/ }).first()).toBeVisible()
      await op.getByRole('button', { name: /新标题/ }).first().click()
      const opEditor = op.getByLabel('继续对话')
      await expect(opEditor).toBeVisible()
      // Operator never sees @ quick-insert button
      await expect(op.getByRole('button', { name: '引用项目文件', exact: true })).toHaveCount(0)
      await expect(op.getByRole('button', { name: '快捷命令', exact: true })).toBeVisible()
      // Typing @app as operator does NOT open file menu
      await opEditor.fill('@app')
      await expect(op.getByRole('listbox')).toHaveCount(0)
      // Typing / as operator shows permitted commands and hides owner-only panels
      await opEditor.fill('/')
      const opCmdMenu = op.getByRole('listbox', { name: '快捷命令菜单' })
      await expect(opCmdMenu).toBeVisible()
      await expect(opCmdMenu.getByRole('option', { name: /\/new/ })).toBeVisible()
      await expect(opCmdMenu.getByRole('option', { name: /\/model/ })).toBeVisible()
      await expect(opCmdMenu.getByRole('option', { name: /\/rename/ })).toBeVisible()
      await expect(opCmdMenu.getByRole('option', { name: /\/clear/ })).toBeVisible()
      await expect(opCmdMenu.getByRole('option', { name: /\/git/ })).toHaveCount(0)
      await expect(opCmdMenu.getByRole('option', { name: /\/files/ })).toHaveCount(0)
      await expect(opCmdMenu.getByRole('option', { name: /\/shell/ })).toHaveCount(0)
      await expect(opCmdMenu.getByRole('option', { name: /\/preview/ })).toHaveCount(0)
      await expect(op.getByLabel('审批模式')).toHaveCount(0)
      await expect(page.getByLabel('审批模式')).toBeVisible()
      await editor.fill('请求两项审批')
      await button('发送').click()
      const review = button('核对并批准 (2)')
      await expect(review).toBeVisible()
      await expect(op.getByRole('button', { name: '允许一次' })).toBeVisible({ timeout: 10000 })
      await expect(op.getByRole('button', { name: /核对并批准|本会话均允许/ })).toHaveCount(0)
      const dialog = page.getByRole('dialog', { name: '核对批量审批' })
      await review.click()
      await expect(dialog).toContainText('echo second')
      await expect(dialog).toContainText('echo third')
      await dialog.getByRole('button', { name: '关闭' }).click()
      await expect(dialog).not.toBeVisible()
      for (const id of ['500', '501']) expect(existsSync(join(project, 'decision-' + id))).toBe(false)
      await review.click()
      await dialog.getByRole('button', { name: '确认批准这 2 项' }).click()
      await expect(review).toHaveCount(0)
      for (const id of ['500', '501']) {
        const path = join(project, 'decision-' + id)
        await expect.poll(() => existsSync(path)).toBe(true)
        expect(JSON.parse(readFileSync(path, 'utf8'))).toEqual({ decision: 'accept' })
      }
    } finally {
      await op.close()
    }
  } finally {
    if (server.exitCode === null && server.signalCode === null) {
      const closed = once(server, 'exit')
      server.kill('SIGTERM')
      await closed
    }
    rmSync(temp, { recursive: true, force: true })
  }
})
