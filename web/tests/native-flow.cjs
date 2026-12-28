// Opt-in macOS test helper. Run via make verify-native, never against a personal profile.
const { createServer } = require('node:http')
const { join } = require('node:path')
const dir = process.env.HOME
if (!dir.startsWith('/private/tmp/tl-native-') || process.env.CODEX_HOME !== join(dir, '.codex'))
  throw Error('isolated fixture required')
const pushes = []
const server = createServer((req, res) => {
  if (req.url === '/notify' && req.method === 'POST') {
    let payload = ''
    req.on('data', (chunk) => (payload += chunk))
    req.on('end', () => {
      if (!['{"event":"done"}', '{"event":"approval"}'].includes(payload))
        throw Error('unexpected webhook fields')
      pushes.push(JSON.parse(payload).event)
      res.end()
    })
    return
  }
  if (!req.url.endsWith('/responses')) {
    res.writeHead(404)
    res.end()
    return
  }
  let b = ''
  req.on('data', (chunk) => (b += chunk))
  req.on('end', () => {
    const i = ++count,
      id = 'resp_native_' + i
    const last = JSON.parse(b).input || []
    const seen = (t) => JSON.stringify(last).includes(t)
    const submitted = last.filter((v) => v.role === 'user').at(-1)
    const user = JSON.stringify(submitted || '')
    const call = last.some((v) => v.type === 'function_call_output' && v.call_id === 'call_marker')
    const start = user.includes('TL_DESKTOP_START')
    const slow = user.includes('TL_INTERRUPT')
    const steer = user.includes('TL_STEER')
    const ask = start && !call && i < 4
    if (user.includes('TL_MOBILE_NEXT'))
      assert.ok(seen('TL_DESKTOP_START'), 'missing first turn context')
    if (i > 12) throw Error('unexpected model request loop')
    res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' })
    const event = (type, fields) =>
      res.write('event: ' + type + '\ndata: ' + JSON.stringify({ type, ...fields }) + '\n\n')
    event('response.created', { response: { id, status: 'in_progress', output: [] } })
    const msg = (text) => ({
      type: 'message',
      id: 'msg_' + i,
      role: 'assistant',
      content: [{ type: 'output_text', text }],
    })
    const tool = JSON.parse(b).tools?.some((t) => t.name === 'shell_command')
      ? 'shell_command'
      : 'exec_command'
    const args = {
      sandbox_permissions: 'require_escalated',
      justification: 'ThreadKite 临时项目审批演练，向 proof.txt 追加一次记录。',
    }
    args[tool === 'shell_command' ? 'command' : 'cmd'] = 'printf threadline-once >> proof.txt'
    const item = ask
      ? {
          type: 'function_call',
          id: 'fc_native',
          name: tool,
          call_id: 'call_marker',
          arguments: JSON.stringify(args),
        }
      : msg(
          user.includes('TL_MOBILE_NEXT')
            ? 'TL_MOBILE_ACK'
            : start && call
              ? 'TL_APPROVAL_ACK'
              : steer
                ? 'TL_STEER_ACK'
                : slow
                  ? 'TL_SLOW_ACK'
                  : 'TL_LOCAL_REPLY',
        )
    const finish = () => {
      if (res.destroyed) return
      event('response.output_item.done', { item, output_index: 0 })
      event('response.completed', {
        response: {
          id,
          status: 'completed',
          output: [item],
          usage: { input_tokens: 1, output_tokens: 1, total_tokens: 2 },
        },
      })
      res.end()
    }
    if (slow || steer) setTimeout(finish, slow ? 30000 : 3500).unref()
    else finish()
  })
})
let count = 0
const { chromium } = require('playwright')
const { readFileSync, writeFileSync, existsSync } = require('node:fs')
const assert = require('node:assert/strict')
const { once } = require('node:events')
const findUrl = () =>
  existsSync(join(dir, 'agent.log')) &&
  readFileSync(join(dir, 'agent.log'), 'utf8').match(
    /^http:\/\/127\.0\.0\.1:\d+\/#[a-f0-9]+\.[a-f0-9]+/m,
  )?.[0]
const marker = join(dir, 'project', 'proof.txt')
;(async () => {
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  writeFileSync(join(dir, 'port'), String(server.address().port))
  const browser = await chromium.launch()
  const options = { viewport: { width: 390, height: 844 }, hasTouch: true }
  const context = await browser.newContext(options)
  const page = await context.newPage()
  const button = (p, n) => p.getByRole('button', { name: n, exact: true })
  const approve = (p) => button(p, '允许一次')
  const shot = (p, n) =>
    p.screenshot({
      path: join(__dirname, '../../.local/native-' + n + '.png'),
      mask: [p.locator('header small')],
      maskColor: '#969ba5',
    })
  const getSession = async (p) => {
    const badge = p.getByText('1 项审批', { exact: true })
    await badge.waitFor({ timeout: 12500 })
    await badge.click()
    await approve(p).waitFor()
    assert.match(await p.locator('body').innerText(), /TL_DESKTOP_START/)
    assert.match(
      await p.locator('.approval pre').innerText(),
      /printf threadline-once >> proof\.txt/,
    )
  }
  const send = async (text, action = '发送') => {
    await page.getByLabel('继续对话').fill(text)
    await button(page, action).click()
    await page.getByText(text, { exact: true }).waitFor()
  }
  try {
    page.setDefaultTimeout(10000)
    for (let i = 0; i < 140 && !findUrl(); i++)
      await new Promise((resolve) => setTimeout(resolve, 100))
    const url = findUrl()
    if (!url) throw new Error('no test URL')
    await page.goto(url)
    await button(page, '新建会话').waitFor()
    writeFileSync(join(dir, 'paired'), 'yes')
    console.log('phone paired, waiting for approval')
    await page.getByText('1 项审批', { exact: true }).waitFor({ timeout: 40000 })
    await getSession(page)
    await shot(page, 'approval')
    assert.ok(!existsSync(marker))
    console.log('first approval with no side effects')
    await page.context().setOffline(true)
    assert.equal(
      await page.evaluate(async () => {
        try {
          await fetch('/', { cache: 'no-store' })
          return false
        } catch (e) {
          return !navigator.onLine && e instanceof TypeError
        }
      }),
      true,
      'browser still reachable during network loss',
    )
    await assert.rejects(page.reload(), /ERR_INTERNET_DISCONNECTED/)
    await page.context().setOffline(false)
    await page.goto(new URL(url).origin)
    await page.reload()
    await getSession(page)
    console.log('phone reconnect pending')
    const second = await page.context().newPage()
    second.setDefaultTimeout(12000)
    await second.goto(new URL(url).origin)
    await getSession(second)
    assert.ok(!existsSync(marker))
    await Promise.all([
      approve(page).click({ timeout: 3500 }),
      approve(second).click({ timeout: 3500 }),
    ])
    console.log('both approval buttons clicked')
    await page.getByText('TL_APPROVAL_ACK', { exact: true }).waitFor()
    await second.getByText('TL_APPROVAL_ACK', { exact: true }).waitFor()
    assert.equal(readFileSync(marker, 'utf8'), 'threadline-once')
    console.log('two pages saw completion, one side effect')
    await send('TL_MOBILE_NEXT')
    await second.getByText('TL_MOBILE_NEXT', { exact: true }).waitFor()
    await page.getByText('TL_MOBILE_ACK', { exact: true }).waitFor()
    await shot(page, 'continued')
    await button(page, '连接详情').click()
    await button(page, '重命名会话').click()
    await page.getByLabel('会话名称').fill('TL_NAMED_THREAD')
    await button(page, '保存').click()
    await second
      .locator('header')
      .getByText('TL_NAMED_THREAD', { exact: true })
      .waitFor({ timeout: 14000 })
    console.log('renamed on original thread')
    console.log('follow-up passed')
    await send('TL_INTERRUPT')
    await button(page, '中断任务').waitFor()
    await button(page, '中断任务').click()
    await button(page, '中断任务').waitFor({ state: 'hidden' })
    await page.getByLabel('继续对话').waitFor()
    console.log('interrupted, input restored')
    await send('TL_STEER')
    await button(page, '中断任务').waitFor()
    // Waiting for 发送 here would start a fifth turn once the slow response finishes.
    await send('TL_SUPPLEMENT', '补充')
    await second.getByText('TL_SUPPLEMENT', { exact: true }).waitFor({ timeout: 16000 })
    await page.getByText('TL_LOCAL_REPLY', { exact: true }).waitFor()
    await shot(page, 'final')
    for (let i = 0; i < 40 && pushes.length < 5; i++)
      await new Promise((resolve) => setTimeout(resolve, 100))
    assert.deepEqual(pushes, ['approval', 'done', 'done', 'done', 'done'])
    console.log('local event receipts', pushes)
    console.log('steer and peer update passed')
    assert.equal(readFileSync(marker, 'utf8'), 'threadline-once')
  } catch (e) {
    console.error(
      String(e)
        .replace(/[a-f0-9]{25,}/g, '***')
        .slice(0, 390),
    )
    await shot(page, 'failure').catch(() => {})
    process.exitCode = 1
  } finally {
    await browser.close()
    server.close()
  }
})().catch(() => {
  server.close()
  process.exitCode = 1
})
