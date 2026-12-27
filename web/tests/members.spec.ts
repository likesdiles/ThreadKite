import { test, expect } from '@playwright/test'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { createInterface } from 'node:readline'
import { resolve } from 'node:path'

test('任务控制成员追加设备、整组撤销和未用邀请失效', async ({ page, browser }) => {
  test.setTimeout(55000)
  const base = resolve('..')
  const app = spawn(resolve(base, '.local/threadline'), ['-lab'], {
    cwd: base,
    stdio: ['ignore', 'pipe', 'inherit'],
  })
  try {
    let url = ''
    for await (const line of createInterface({ input: app.stdout }))
      if (line.startsWith('http://127.0.0.1:')) {
        url = line
        break
      }
    await page.goto(url)
    const btn = (name: string) => page.getByRole('button', { name, exact: true })
    await btn('连接详情').click()
    await btn('设备与通知').click()
    await page.getByLabel('使用者名称').fill('协作')
    await page.getByLabel('权限', {exact:true}).selectOption('operator')
    page.on('dialog', (dialog) => dialog.accept())
    const invitation = page.getByLabel('配对链接')
    const receive = async (old: string) => {
      await expect(invitation).toBeVisible()
      await expect.poll(async () => (await invitation.inputValue()) !== old).toBe(true)
      return invitation.inputValue()
    }
    await btn('生成一次性邀请').click()
    const first = await receive('')
    const op = await browser.newPage()
    await op.goto(first)
    await expect(op.getByRole('button', { name: '允许一次' })).toBeVisible()
    await op.getByRole('button', { name: '连接详情' }).click()
    await expect(op.getByRole('button', { name: '设备与通知' })).toHaveCount(0)
    await expect(op.getByRole('button', { name: '审批与通知' })).toBeVisible()
    await op.keyboard.press('Escape')
    await btn('刷新成员列表').click()
    const group = page.locator('.member').filter({ hasText: '协作' })
    const add = group.getByRole('button', { name: '添加设备' })
    await add.click()
    const second = await receive(first)
    const peer = await browser.newPage()
    await peer.goto(second)
    await expect(peer.getByRole('button', { name: '允许一次' })).toBeVisible()
    await btn('刷新成员列表').click()
    await expect(group.getByText(/2 台/)).toBeVisible()
    await add.click()
    const third = await receive(second)
    await group.getByRole('button', { name: '移除成员' }).click()
    await expect(group).toHaveCount(0)
    const late = await browser.newPage()
    await late.goto(third)
    for (const p of [op, peer, late]) {
      await expect(p.getByRole('alert')).toBeVisible({ timeout: 12000 })
      expect(await p.evaluate(() => localStorage.getItem('tl.device') === null)).toBe(true)
      await expect(p.getByRole('link', { name: '使用原配对连接' })).toHaveCount(0)
      await p.close()
    }
    await btn('返回').click()
    await btn('允许一次').click()
    await expect(page.getByText(/标记只写入了一次/)).toBeVisible()
  } finally {
    if (app.exitCode === null) {
      const end = once(app, 'exit')
      app.kill('SIGTERM')
      await end
    }
  }
})
