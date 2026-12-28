import { test, expect, type Page } from '@playwright/test'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { existsSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'

async function withFixture(
  initial: string,
  run: (link: string, scenario: (value: string) => void) => Promise<void>,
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
      await run(readFileSync(invite, 'utf8'), scenario)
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

async function expectSingleH1AndSequentialHeadings(page: Page) {
  const headings = await page.evaluate(() => {
    const visible = (el: Element) => {
      const style = getComputedStyle(el)
      if (style.display === 'none' || style.visibility === 'hidden') return false
      const rect = el.getBoundingClientRect()
      return rect.width > 0 && rect.height > 0
    }
    return Array.from(document.querySelectorAll('h1, h2, h3, h4, h5, h6'))
      .filter((el) => !el.closest('dialog:not([open])') && visible(el))
      .map((el) => Number(el.tagName.slice(1)))
  })
  expect(headings.filter((level) => level === 1)).toHaveLength(1)
  for (let i = 1; i < headings.length; i++) {
    expect(headings[i] - headings[i - 1]).toBeLessThanOrEqual(1)
  }
}

test('共享弹窗、实时区域、标题层级、地标与可见标签一致性', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 820 })
  await withFixture('android', async (link) => {
    await page.goto(link)

    // Named sessions sidebar landmark
    const sidebar = page.getByRole('complementary', { name: '会话列表' })
    await expect(sidebar).toBeVisible()

    // Single visible h1 and sequential headings on desktop active chat view
    await expectSingleH1AndSequentialHeadings(page)

    // Session list empty state announces via LiveRegion
    await expect(
      sidebar.locator('[role="status"][aria-live="polite"][aria-atomic="true"]').first(),
    ).toHaveText('暂无会话')

    const visibleText = async (locator: ReturnType<typeof page.locator>) =>
      locator.evaluate((el) => {
        const parts: string[] = []
        const walk = (node: Node) => {
          if (node.nodeType === Node.ELEMENT_NODE && (node as Element).classList.contains('sr-only'))
            return
          if (node.nodeType === Node.TEXT_NODE) {
            const text = (node.textContent || '').trim()
            if (text) parts.push(text)
          } else {
            node.childNodes.forEach(walk)
          }
        }
        walk(el)
        return parts.join(' ').replace(/\s+/g, ' ').trim()
      })

    // Machine status button satisfies Label in Name (contains visible host & status text)
    const machineBtn = page.locator('button.machine')
    await expect(machineBtn).toBeVisible()
    const machineVisible = await visibleText(machineBtn)
    await expect(machineBtn).toHaveAccessibleName(
      new RegExp(machineVisible.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')),
    )

    // FileDownload button satisfies Label in Name (contains visible text)
    const apkBtn = page.getByRole('button', { name: /ThreadKite-android-0\.3\.3\.apk/ })
    await expect(apkBtn).toBeVisible()
    const apkVisible = await visibleText(apkBtn)
    await expect(apkBtn).toHaveAccessibleName(
      new RegExp(apkVisible.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')),
    )

    // Thinking live region stays mounted in the DOM
    await expect(
      page.locator('main.history [role="status"][aria-live="polite"][aria-atomic="true"]').first(),
    ).toBeAttached()

    if (process.env.A11Y_SHOTS) {
      await page.screenshot({ path: '/tmp/a11y-desktop-main.png' })
    }

    // AccessibleDialog in App.vue: aria-labelledby, ConnectionHealth live regions, host label & contextual remove
    await machineBtn.click()
    const dialog = page.getByRole('dialog', { name: '连接详情' })
    await expect(dialog).toBeVisible()
    const labelledBy = await dialog.getAttribute('aria-labelledby')
    expect(labelledBy).toBeTruthy()
    await expect(dialog.locator(`h2[id="${labelledBy}"]`)).toHaveText('连接详情')
    await expect(
      dialog.locator('.health [role="status"][aria-live="polite"][aria-atomic="true"]').first(),
    ).toBeAttached()

    // Host input has explicit label and remove button includes host URL
    await dialog.locator('summary', { hasText: '切换电脑' }).click()
    const hostInput = dialog.getByLabel('电脑站点地址')
    await expect(hostInput).toBeVisible()
    await hostInput.fill('https://desk.example.com')
    await dialog.getByRole('button', { name: '添加电脑', exact: true }).click()
    await expect(
      dialog.getByRole('button', { name: '移除地址 https://desk.example.com', exact: true }),
    ).toBeVisible()

    if (process.env.A11Y_SHOTS) {
      await page.screenshot({ path: '/tmp/a11y-dialog.png' })
    }

    // Escape key dismissal
    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()

    // Backdrop click-to-close
    await machineBtn.click()
    await expect(dialog).toBeVisible()
    await page.mouse.click(4, 4)
    await expect(dialog).toBeHidden()

    // Preview view has single visible h1 and sequential headings
    await page.getByRole('button', { name: '打开网页预览', exact: true }).click()
    await expect(page.locator('h1.tool-title')).toHaveText(/网页预览/)
    await expectSingleH1AndSequentialHeadings(page)
    await page.getByRole('button', { name: '返回', exact: true }).click()

    // Tools (devices) view has single visible h1 and sequential headings
    await page.getByRole('button', { name: '连接详情', exact: true }).click()
    await page.getByRole('button', { name: '设备与通知', exact: true }).click()
    await expect(page.locator('h1.tool-title')).toHaveText('设备与通知')
    await expectSingleH1AndSequentialHeadings(page)
    if (process.env.A11Y_SHOTS) {
      await page.screenshot({ path: '/tmp/a11y-tools-devices.png' })
    }
    await page.getByRole('button', { name: '返回', exact: true }).click()

    // Narrow mobile list view has single visible h1 and named aside landmark
    await page.setViewportSize({ width: 390, height: 844 })
    await page.getByRole('button', { name: '会话列表', exact: true }).click()
    await expect(page.getByRole('complementary', { name: '会话列表' })).toBeVisible()
    await expectSingleH1AndSequentialHeadings(page)
  })
})

test('会话置顶按钮包含会话名称且图片查看器使用 LiveRegion', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 820 })
  await withFixture('many', async (link) => {
    await page.goto(link)
    const pinBtn = page.getByRole('button', { name: /^置顶 / }).first()
    await expect(pinBtn).toBeAttached()
    const name = (await pinBtn.getAttribute('aria-label')) || ''
    expect(name.length).toBeGreaterThan('置顶 '.length)
    await pinBtn.click()
    await expect(
      page.getByRole('button', { name: '取消' + name, exact: true }),
    ).toBeAttached()
  })

  await withFixture('images', async (link) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto(link)
    const tools = page.locator('main.history').getByRole('button', { name: /查看工具图片/ })
    await tools.last().scrollIntoViewIfNeeded()
    // Both placeholders change height when the square previews decode.
    // Wait for the target and its preceding sibling before clicking.
    await expect(tools.locator('img')).toHaveCount(2)
    await tools.last().click()
    const viewer = page.getByRole('dialog', { name: '查看图片' })
    await expect(viewer).toBeVisible()
    await expect(
      viewer.locator('.size [role="status"][aria-live="polite"][aria-atomic="true"]'),
    ).toContainText('512 × 512')
    await page.keyboard.press('Escape')
    await expect(viewer).toBeHidden()
  })
})
