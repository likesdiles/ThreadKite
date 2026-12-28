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

test('focus tokens, desktop search ring, non-form textareas, and skip link in light and dark modes', async ({
  page,
}) => {
  await withFixture('transfer', async (link) => {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(link)
    await expect(page.locator('.workspace.split')).toBeVisible()

    for (const scheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme: scheme })

      // Verify focus CSS tokens
      const tokens = await page.evaluate(() => {
        const s = getComputedStyle(document.documentElement)
        return {
          color: s.getPropertyValue('--focus-ring-color').trim(),
          width: s.getPropertyValue('--focus-ring-width').trim(),
          offset: s.getPropertyValue('--focus-ring-offset').trim(),
        }
      })
      expect(tokens.width).toBe('2px')
      expect(tokens.offset).toBe('2px')
      expect(tokens.color).toBe(scheme === 'light' ? '#424bca' : '#abb0ff')

      // Verify desktop split-mode skip link appears on first Tab and moves focus to #main-content
      // Start from the document on each pass, independent of the previous tab position.
      await page.reload()
      await expect(page.locator('.workspace.split .skip-link')).toBeAttached()
      await page.keyboard.press('Tab')
      const skipLink = page.locator('.skip-link')
      await expect(skipLink).toBeFocused()
      const skipBox = await skipLink.boundingBox()
      expect(skipBox).not.toBeNull()
      expect(skipBox!.width).toBeGreaterThan(40)
      expect(skipBox!.height).toBeGreaterThanOrEqual(44)
      if (scheme === 'light') {
        if (process.env.A11Y_SHOTS) await page.screenshot({ path: test.info().outputPath('a11y-skip-link-light.png') })
      }
      await page.keyboard.press('Enter')
      await expect.poll(() => page.evaluate(() => document.activeElement?.id)).toBe('main-content')

      // Verify desktop search input container shows 2px focus ring
      const search = page.getByLabel('搜索会话')
      await search.focus()
      const filterOutline = await page.locator('.split .filter').evaluate((el) => {
        const s = getComputedStyle(el)
        return { style: s.outlineStyle, width: s.outlineWidth }
      })
      expect(filterOutline.style).toBe('solid')
      expect(filterOutline.width).toBe('2px')
      if (scheme === 'dark') {
        if (process.env.A11Y_SHOTS) await page.screenshot({ path: test.info().outputPath('a11y-search-focus-dark.png') })
      }

      // Verify standalone (non-form) textarea receives 2px :focus-visible outline while form textarea delegates to form:focus-within
      const textareaCheck = await page.evaluate(() => {
        const standalone = document.createElement('textarea')
        standalone.setAttribute('aria-label', 'test-standalone')
        document.body.appendChild(standalone)
        standalone.focus({ focusVisible: true } as FocusOptions)
        const standaloneStyle = getComputedStyle(standalone)
        const standaloneResult = {
          style: standaloneStyle.outlineStyle,
          width: standaloneStyle.outlineWidth,
        }
        standalone.remove()
        return standaloneResult
      })
      expect(textareaCheck.style).toBe('solid')
      expect(textareaCheck.width).toBe('2px')
    }
  })
})

test('opening and closing Preview and Tools panels moves and restores focus', async ({ page }) => {
  await withFixture('transfer', async (link) => {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(link)
    await expect(page.locator('.workspace.split')).toBeVisible()

    // Tools panel (项目文件)
    const filesBtn = page.getByRole('button', { name: '打开项目文件', exact: true })
    await filesBtn.focus()
    await page.keyboard.press('Enter')
    const toolsBack = page.locator('.surface:not(.conversation) header button[aria-label="返回"]')
    await expect(toolsBack).toBeVisible()
    await expect(toolsBack).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(filesBtn).toBeFocused()

    // Preview panel (网页预览)
    const previewBtn = page.getByRole('button', { name: '打开网页预览', exact: true })
    await previewBtn.focus()
    await page.keyboard.press('Enter')
    const previewBack = page.locator('.surface.preview header button[aria-label="返回"]')
    await expect(previewBack).toBeVisible()
    await expect(previewBack).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(previewBtn).toBeFocused()
  })
})

test('virtualized WindowList preserves focus across scrolling in sidebar (>60 items)', async ({
  page,
}) => {
  await withFixture('many', async (link) => {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(link)
    const list = page.locator('.inbox')
    const firstBtn = list.locator('.thread-link').first()
    await expect(firstBtn).toContainText('测试会话-0999')

    await firstBtn.focus()
    await expect(firstBtn).toBeFocused()

    const initialHeight = await list.evaluate((el) => el.scrollHeight)
    await list.evaluate((el) => {
      el.scrollTop = el.scrollHeight
    })
    await expect(list.locator('.thread-link').last()).toContainText('测试会话-0000')

    // Focused element must stay on the focused row button, never reset to document.body
    const activeInfo = await page.evaluate(() => ({
      tag: document.activeElement?.tagName,
      text: document.activeElement?.textContent?.trim(),
      isBody: document.activeElement === document.body,
    }))
    expect(activeInfo.isBody).toBe(false)
    expect(activeInfo.tag).toBe('BUTTON')
    expect(activeInfo.text).toContain('测试会话-0999')

    const scrolledHeight = await list.evaluate((el) => el.scrollHeight)
    expect(Math.abs(scrolledHeight - initialHeight)).toBeLessThan(200)
  })
})

test('virtualized WindowList preserves focus across scrolling in timeline (>100 rows)', async ({
  page,
}) => {
  test.setTimeout(55000)
  await withFixture('history-stress', async (link) => {
    await page.setViewportSize({ width: 375, height: 750 })
    await page.goto(link)
    const main = page.locator('.history')
    const older = main.getByRole('button', { name: '加载更早的记录' })
    await expect(main.locator('.reply').last()).toContainText('对话编号 145')

    // Load enough pages to exceed the 100-row timeline virtualization threshold
    for (let i = 0; i < 6; i++) {
      await main.evaluate((el) => {
        el.scrollTop = 0
      })
      await expect(older).toBeInViewport()
      await older.click()
      await expect(main.getByRole('button', { name: '正在读取上一页…' })).toHaveCount(0)
    }

    // Focus a copy-reply button near the top of the timeline
    await main.evaluate((el) => {
      el.scrollTop = 0
    })
    // Wait until the virtualizer has actually mounted the first visible row.
    await expect.poll(() => main.evaluate((el) => el.scrollTop)).toBe(0)
    const firstCopyBtn = main.locator('article .copy-reply').first()
    await expect(firstCopyBtn).toBeVisible()
    await firstCopyBtn.focus()
    await expect(firstCopyBtn).toBeFocused()

    // Scroll to the very bottom of the virtualized timeline
    await main.evaluate((el) => {
      el.scrollTop = el.scrollHeight
    })
    await page.waitForTimeout(200)

    const activeState = await page.evaluate(() => ({
      isBody: document.activeElement === document.body,
      ariaLabel: document.activeElement?.getAttribute('aria-label'),
    }))
    expect(activeState.isBody).toBe(false)
    expect(activeState.ariaLabel).toBe('复制回复')
  })
})

test('Attachment dialog exposes aria-labelledby and supports keyboard and two-click markup', async ({
  page,
}) => {
  await withFixture('transfer', async (link) => {
    await page.setViewportSize({ width: 1280, height: 800 })
    await page.goto(link)
    await page.getByRole('button', { name: '新建会话', exact: true }).click()

    const fileInput = page.locator('input[type=file]:not([multiple])')
    await fileInput.setInputFiles(resolve('public/icon-192.png'))

    const dialog = page.locator('dialog[open]')
    await expect(dialog).toBeVisible()

    // Check aria-labelledby wiring (WCAG ARIA16)
    const labelledBy = await dialog.getAttribute('aria-labelledby')
    expect(labelledBy).toBeTruthy()
    const headingText = await page.locator(`#${labelledBy}`).textContent()
    expect(headingText?.trim()).toBe('拖动圈选截图')

    const canvas = dialog.locator('canvas')
    await expect(canvas).toHaveAttribute('tabindex', '0')
    await expect(canvas).toHaveAttribute('aria-label', '截图标记画布')

    const countRedPixels = () =>
      canvas.evaluate((el: HTMLCanvasElement) => {
        const ctx = el.getContext('2d')!
        const data = ctx.getImageData(0, 0, el.width, el.height).data
        let red = 0
        for (let i = 0; i < data.length; i += 4) {
          if (data[i] > 200 && data[i + 1] < 90 && data[i + 2] < 90) red++
        }
        return red
      })

    const baselineRed = await countRedPixels()

    // 1) Keyboard-only placing, moving, resizing, clearing, and saving
    await canvas.focus()
    await expect(canvas).toBeFocused()
    await page.keyboard.press('ArrowRight')
    const afterPlaceRed = await countRedPixels()
    expect(afterPlaceRed).toBeGreaterThan(baselineRed)

    await page.keyboard.press('Shift+ArrowRight')
    await page.keyboard.press('Shift+ArrowDown')
    if (process.env.A11Y_SHOTS) await page.screenshot({ path: test.info().outputPath('a11y-attachment-keyboard.png') })
    const afterResizeRed = await countRedPixels()
    expect(afterResizeRed).toBeGreaterThan(afterPlaceRed)

    // Clear with Delete key
    await page.keyboard.press('Delete')
    expect(await countRedPixels()).toBe(baselineRed)

    // Place with ArrowDown and confirm/save with Enter
    await page.keyboard.press('ArrowDown')
    expect(await countRedPixels()).toBeGreaterThan(baselineRed)
    await page.keyboard.press('Enter')
    await expect(dialog).toHaveCount(0)
    await expect(page.getByAltText('截图草稿')).toBeVisible()

    // Remove draft screenshot and test two-click single-pointer placement (no dragging)
    await page.getByRole('button', { name: '移除截图' }).click()
    await fileInput.setInputFiles(resolve('public/icon-192.png'))
    await expect(dialog).toBeVisible()

    const box = (await canvas.boundingBox())!
    await page.mouse.click(box.x + box.width * 0.25, box.y + box.height * 0.25)
    await expect(dialog.getByRole('status')).toContainText('已选定起点')
    await page.mouse.click(box.x + box.width * 0.75, box.y + box.height * 0.75)
    await expect(dialog.getByRole('status')).toContainText('已放置圈选标记')
    expect(await countRedPixels()).toBeGreaterThan(baselineRed)

    await dialog.getByRole('button', { name: '添加到草稿' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.getByAltText('截图草稿')).toBeVisible()
  })
})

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
      if (process.env.A11Y_SHOTS) await page.screenshot({ path: test.info().outputPath('a11y-desktop-main.png') })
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
      if (process.env.A11Y_SHOTS) await page.screenshot({ path: test.info().outputPath('a11y-dialog.png') })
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
      if (process.env.A11Y_SHOTS) await page.screenshot({ path: test.info().outputPath('a11y-tools-devices.png') })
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
