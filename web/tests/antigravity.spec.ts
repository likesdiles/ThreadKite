import { test, expect } from '@playwright/test'
import { spawn, execFileSync } from 'node:child_process'
import { createInterface } from 'node:readline'
import {
  mkdtempSync,
  realpathSync,
  mkdirSync,
  writeFileSync,
  readFileSync,
  renameSync,
  rmSync,
  existsSync,
} from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { once } from 'node:events'
import { createHash } from 'node:crypto'

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true })

test('Antigravity 原会话 · 真实配对和 Sidecar，模拟 agentapi', async ({ page }) => {
  test.setTimeout(95000)
  test.skip(process.platform === 'win32', 'local Unix socket')
  const home = realpathSync(
    mkdtempSync(join(process.platform === 'darwin' ? '/tmp' : tmpdir(), 'tk-ag-')),
  )
  const bin = resolve('../.local/threadline')
  const root = join(home, 'shared dir')
  const thread = '22222222-3333-4444-5555-666666666666'
  const second = '33333333-3333-4444-5555-666666666666'
  const independent = '66666666-3333-4444-5555-666666666666'
  const started = join(home, 'created')
  const independentLogs = join(
    home,
    '.gemini/antigravity/brain',
    independent,
    '.system_generated/logs',
  )
  const logs = join(home, '.gemini/antigravity/brain', thread, '.system_generated/logs')
  const transcript = join(logs, 'transcript.jsonl')
  const env = {
    TMPDIR: home,
    HTTP_PROXY: 'http://127.0.0.1:1',
    HTTPS_PROXY: 'http://127.0.0.1:1',
    NO_PROXY: 'localhost,127.0.0.1',
    GIT_ALLOW_PROTOCOL: 'file',
    HOME: home,
    CODEX_HOME: join(home, '.codex'),
    PATH: home + ':' + process.env.PATH,
  }
  const jobs: ReturnType<typeof spawn>[] = []
  try {
    mkdirSync(root)
    mkdirSync(env.CODEX_HOME)
    mkdirSync(logs, { recursive: true })
    const step = (step_index: number, type: string, source: string, content: string) =>
      JSON.stringify({ step_index, type, source, status: 'DONE', content }) + '\n'
    writeFileSync(
      transcript,
      step(0, 'USER_INPUT', 'USER_EXPLICIT', '<USER_REQUEST>第一轮</USER_REQUEST>PRIVATE') +
        step(1, 'PLANNER_RESPONSE', 'MODEL', '保留了上下文'),
    )
    const otherLogs = join(home, '.gemini/antigravity/brain', second, '.system_generated/logs')
    mkdirSync(otherLogs, { recursive: true })
    writeFileSync(
      join(otherLogs, 'transcript.jsonl'),
      step(0, 'PLANNER_RESPONSE', 'MODEL', '独立对话'),
    )
    const unavailable = join(home, 'busy')
    const attempted = join(home, 'observed')
    const executable = join(home, 'agentapi')
    writeFileSync(
      executable,
      `#!/usr/bin/env node
const fs = require('fs')
const [op, ...args] = process.argv.slice(2)
if (op === '--help') console.log('get-conversation-metadata new-conversation send-message --as-user')
else if (op === 'new-conversation') {
  if (args.length !== 2 || args[0] !== '--model=pro' || !args[1].startsWith('独立新建')) process.exit(2)
  fs.appendFileSync(${JSON.stringify(started)},'once')
  fs.mkdirSync(${JSON.stringify(independentLogs)},{recursive:true})
  fs.writeFileSync(${JSON.stringify(join(independentLogs, 'transcript.jsonl'))},${JSON.stringify(step(0, 'PLANNER_RESPONSE', 'MODEL', '新会话已收到'))})
  console.log(JSON.stringify({response:{newConversation:{conversationId:'${independent}',prompt:args[1]}}}))
}
else if (op === 'get-conversation-metadata') {
  if (fs.existsSync(${JSON.stringify(unavailable)})) {
    fs.writeFileSync(${JSON.stringify(attempted)}, '')
    process.exit(1)
  }
  const metadata = {rootConversationId:args[0],workspaces:[{workspaceFolderAbsoluteUri:require('url').pathToFileURL(${JSON.stringify(root)}).href}]}
  if (args[0] === '${independent}') metadata.workspaces=[]
  console.log(JSON.stringify({response:{conversationMetadata:{metadata}}}))
} else if (op === 'send-message') {
  if (args[0] !== '--as-user' || args[1] !== '--model=flash' || args[2] !== '${thread}') process.exit(2)
  if (args[3].startsWith('附件测试')) {
    const [text,image] = JSON.parse(args[3].split('\\n').at(-1))
    if (fs.readFileSync(text, 'utf8') !== 'test bytes' || fs.readFileSync(image).readUInt32BE(0) !== 0x89504e47) process.exit(4)
    const user = {step_index:6,type:'USER_INPUT',source:'USER_EXPLICIT',status:'DONE',content:'<USER_REQUEST>'+args[3]+'</USER_REQUEST>'}
    fs.appendFileSync(${JSON.stringify(transcript)}, JSON.stringify(user)+'\\n'+${JSON.stringify(step(7, 'PLANNER_RESPONSE', 'MODEL', '附件内容已验证'))})
    console.log(JSON.stringify({response:{sendMessage:{recipientId:args[2],content:args[3]}}}))
  } else {
  const followUp = args[3].startsWith('延迟确认')
  const user = {step_index:followUp?4:2,type:'USER_INPUT',source:'USER_EXPLICIT',status:'DONE',content:'<USER_REQUEST>'+args[3]+'</USER_REQUEST>'}
  const reply = followUp ? ${JSON.stringify(step(5, 'PLANNER_RESPONSE', 'MODEL', '追问已处理'))} : ${JSON.stringify(step(3, 'PLANNER_RESPONSE', 'MODEL', '接续成功'))}
  fs.appendFileSync(${JSON.stringify(transcript)}, JSON.stringify(user)+'\\n'+reply)
  console.log(JSON.stringify({response:{sendMessage:{recipientId:args[2],content:args[3]}}}))
  }
} else process.exit(3)
`,
      { mode: 0o700 },
    )
    execFileSync(bin, ['-antigravity-setup'], { env })
    const sidecar = spawn(bin, ['-antigravity-sidecar'], { env, stdio: 'inherit' })
    jobs.push(sidecar)
    await expect.poll(() => existsSync(join(home, '.threadkite-ag/app.sock'))).toBeTruthy()
    // In the Android fixture the Codex tab selects a different project.
    // Desktop reads, sends and receipt lookups must all target the shared dir.
    const multi = test.info().project.name === 'chromium'
    const otherRoot = join(home, 'codex')
    const manifest = join(home, 'projects.json')
    mkdirSync(otherRoot)
    writeFileSync(
      manifest,
      JSON.stringify([
        { name: '默认项目', path: otherRoot },
        { name: '共享项目', path: root },
      ]),
      { mode: 0o600 },
    )
    const host = spawn(
      bin,
      [
        '-socket',
        'stdio',
        ...(multi ? ['-projects', manifest] : ['-project', root]),
        '-control',
        '-data',
        join(home, 'data'),
      ],
      { env, cwd: root, stdio: ['ignore', 'pipe', 'inherit'] },
    )
    jobs.push(host)
    let invite = ''
    for await (const line of createInterface({ input: host.stdout })) {
      if (line.startsWith('http://127.0.0.1:')) {
        invite = line
        break
      }
    }
    if (!invite) throw Error('host did not start')
    const grants = join(home, '.threadkite-ag/grants.json')
    const device = new URL(invite).hash.slice(1, 33)
    const share = (send: boolean) =>
      writeFileSync(
        grants,
        JSON.stringify([
          { device, root, thread, name: '桌面测试', send },
          { device, root, thread: second, name: '另一个会话', send },
        ]),
      )
    share(true)
    if (!multi) {
      await page.addInitScript(() => {
        Object.defineProperty(window, 'Notification', {
          value: { permission: 'granted', requestPermission: async () => 'granted' },
        })
        Object.defineProperty(navigator, 'serviceWorker', {
          value: {
            ready: Promise.resolve({
              active: {},
              showNotification: async (_title: string, options: NotificationOptions) => {
                const list = JSON.parse(sessionStorage.getItem('notifications') || '[]')
                sessionStorage.setItem('notifications', JSON.stringify([...list, options]))
              },
            }),
          },
        })
      })
    }
    await page.goto(invite)
    const entry = page.getByRole('button', { name: /Antigravity App/ })
    await expect(entry).toBeVisible()
    // Emulate the Android WebView's native credential message in Chromium.
    if (multi) {
      await page.addInitScript(() => {
        Object.defineProperty(navigator, 'userAgent', {
          value: 'Android ThreadlineAndroid/5 ThreadKite/0.6.0',
        })
      })
      await page.reload()
      await page.evaluate(() =>
        window.dispatchEvent(
          new MessageEvent('message', {
            data: 'tl.device:' + localStorage.getItem('tl.device'),
          }),
        ),
      )
    }
    await entry.click()
    const dialog = page.getByRole('dialog', { name: 'Antigravity App' })
    await expect(dialog.getByText('保留了上下文')).toBeVisible()
    await expect(dialog).not.toContainText('PRIVATE')
    await expect(dialog.getByText('第一轮')).toBeVisible()
    await dialog.getByLabel('本轮模型').selectOption('flash')
    const draft = dialog.getByLabel('继续桌面对话')
    const picker = dialog.getByLabel('桌面对话', { exact: true })
    const text = '继续验证 & "第二轮"' + '。'.repeat(480)
    await draft.fill(text)
    await expect(picker).toBeEnabled({ timeout: 1500 })
    await picker.selectOption(second)
    await expect(dialog.getByText('独立对话')).toBeVisible()
    await expect(draft).toHaveValue('')
    await expect(dialog.getByLabel('本轮模型')).toHaveValue('')
    await draft.fill('第二份草稿')
    const ref =
      'ag-' +
      createHash('sha256').update([device, root, thread].join('\0')).digest('hex').slice(0, 32)
    if (multi) {
      expect(
        await page.evaluate(
          (reference) => (window as any).threadKiteOpen('thread', reference),
          ref,
        ),
      ).toBe(true)
    } else await picker.selectOption(thread)
    await expect(draft).toHaveValue(text)
    await expect(dialog.getByLabel('本轮模型')).toHaveValue('flash')
    const send = dialog.getByRole('button', { name: '发送到桌面' })
    let lost = 0
    let deliver = false
    await page.route('**/api/link/*', async (route) => {
      // The long encrypted prompt is the only large request in this fixture.
      if ((route.request().postDataBuffer()?.length || 0) < 1400) return route.continue()
      lost++
      if (deliver) {
        if (lost === 2) {
          // The last reply changes between the phone's read and its send.
          writeFileSync(
            transcript,
            readFileSync(transcript, 'utf8').replace('保留了上下文', '桌面更新了回复'),
          )
        }
        await route.fetch()
      }
      await route.abort('failed')
    })
    await send.click()
    await expect(dialog.getByRole('status')).toContainText('发送结果未确认')
    await expect(send).toBeDisabled()
    await picker.selectOption(second)
    await expect(draft).toHaveValue('第二份草稿')
    await picker.selectOption(thread)
    await expect(dialog.getByRole('status')).toContainText('发送结果未确认')
    await expect(draft).toHaveValue(text)
    await expect(send).toBeDisabled()
    expect(lost).toBe(1)
    expect(readFileSync(transcript, 'utf8')).not.toContain('继续验证')
    await dialog.getByRole('button', { name: '已核对' }).click()
    deliver = true
    await send.click()
    await expect(dialog.getByText('桌面更新了回复')).toBeVisible()
    await expect(dialog.getByRole('status')).toContainText('本条未发送')
    await expect(draft).toHaveValue(text)
    await expect(send).toBeDisabled()
    expect(readFileSync(transcript, 'utf8')).not.toContain('继续验证')
    await dialog.getByRole('button', { name: '已核对' }).click()
    await send.click()
    await expect(dialog.getByText('接续成功')).toBeVisible()
    await expect(draft).toHaveValue('')
    await expect(dialog.getByRole('status')).toContainText('已收到回复')
    expect(lost).toBe(3)
    if (multi) expect(await page.evaluate(() => (window as any).threadKiteState.dirty)).toBe(true)
    expect(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage]))).not.toContain(
      '第二份草稿',
    )
    await page.unroute('**/api/link/*')
    // Hold a successful response until the user switches to the other conversation.
    let release!: () => void
    const hold = new Promise<void>((resolve) => {
      release = resolve
    })
    await page.route('**/api/link/*', async (route) => {
      if ((route.request().postDataBuffer()?.length || 0) < 1400) return route.continue()
      const response = await route.fetch()
      await hold
      await route.fulfill({ response })
    })
    try {
      await dialog.getByLabel('本轮模型').selectOption('flash')
      await draft.fill('延迟确认' + '。'.repeat(480))
      await send.click()
      await expect(dialog.getByRole('status')).toContainText('正在发送')
      await picker.selectOption(second)
      await expect(dialog.getByText('独立对话')).toBeVisible()
      await expect(draft).toHaveValue('第二份草稿')
    } finally {
      release()
      await page.unrouteAll({ behavior: 'wait' })
    }
    await expect(draft).toHaveValue('第二份草稿')
    await draft.fill('')
    await picker.selectOption(thread)
    await expect(dialog.getByText('追问已处理')).toBeVisible()
    await expect(draft).toHaveValue('')
    await expect(dialog.getByText('接续成功')).toHaveCount(1)
    expect(readFileSync(transcript, 'utf8').match(/延迟确认/g)).toHaveLength(1)
    expect(readFileSync(transcript, 'utf8').match(/继续验证/g)).toHaveLength(1)
    expect(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth)).toBeTruthy()
    await page.screenshot({ path: resolve('../.local/ag-' + test.info().project.name + '.png') })
    await dialog.getByLabel('返回 Codex').click()
    if (!multi) {
      const button = (name: string) => page.getByRole('button', { name, exact: true })
      await button('连接详情').click()
      await button('设备与通知').click()
      await button('开启直连通知').click()
      await expect(page.getByText('已连接电脑', { exact: true })).toBeVisible()
      writeFileSync(unavailable, '')
      execFileSync(bin, ['-antigravity-hook'], {
        env,
        input: JSON.stringify({
          hookEventName: 'Stop',
          conversationId: thread,
          workspacePaths: [root],
          fullyIdle: true,
          terminationReason: 'NO_TOOL_CALL',
        }),
      })
      await expect.poll(() => existsSync(attempted), { timeout: 8000 }).toBeTruthy()
      const notices = () =>
        page.evaluate(() => JSON.parse(sessionStorage.getItem('notifications') || '[]'))
      expect(await notices()).toHaveLength(0)
      rmSync(unavailable)
      await expect.poll(notices, { timeout: 9000 }).toHaveLength(1)
      const [notice] = await notices()
      expect(notice.body).toBe('Antigravity 任务已完成')
      expect(notice.data.thread).toBe(ref)
      expect(JSON.stringify(notice)).not.toContain(thread)
    }
    await page.goto(new URL('/?thread=' + ref, invite).href)
    if (multi) {
      await page.evaluate(() =>
        window.dispatchEvent(
          new MessageEvent('message', {
            data: 'tl.device:' + localStorage.getItem('tl.device'),
          }),
        ),
      )
    }
    await expect(dialog.getByText('接续成功')).toBeVisible()
    share(false)
    await dialog.getByLabel('刷新桌面对话').click()
    await expect(dialog.getByText(/只读/)).toBeVisible()
    await expect(dialog.getByLabel('发送到桌面')).toHaveCount(0)
    writeFileSync(grants, '[]')
    await dialog.getByLabel('刷新桌面对话').click()
    await expect(dialog.getByRole('alert')).toBeVisible()
    await expect(dialog.getByText('接续成功')).toHaveCount(0)
    await dialog.getByLabel('返回 Codex').click()
    await page.reload()
    if (multi) {
      await page.evaluate(() =>
        window.dispatchEvent(
          new MessageEvent('message', {
            data: 'tl.device:' + localStorage.getItem('tl.device'),
          }),
        ),
      )
    }
    await expect(page.getByRole('button', { name: '刷新会话' })).toBeVisible()
    await expect(entry).toHaveCount(0)

    // A new local rule is required even for an existing paired owner.
    const access = (mode: string) =>
      execFileSync(
        bin,
        ['-antigravity-access', mode, '-project', root, '-antigravity-device', device],
        { env },
      )
    const reload = async () => {
      await page.reload()
      if (multi)
        await page.evaluate(() =>
          window.dispatchEvent(
            new MessageEvent('message', {
              data: 'tl.device:' + localStorage.getItem('tl.device'),
            }),
          ),
        )
    }
    access('review-all')
    await reload()
    await entry.click()
    await expect(dialog.getByText(/自动化专属项目/)).toBeVisible()
    await dialog.getByLabel('新对话消息').fill('独立新建' + '。'.repeat(470))
    await dialog.getByLabel('本轮模型').selectOption('pro')
    // A disconnected Sidecar never received the request. Preserve the draft,
    // and distinguish that case from a lost acknowledgement after submission.
    const socket = join(home, '.threadkite-ag/app.sock')
    renameSync(socket, socket + '.offline')
    try {
      await send.click()
      await expect(dialog.getByRole('status')).toContainText('未创建对话')
      await expect(dialog.getByLabel('新对话消息')).toHaveValue(/^独立新建/)
      await expect(send).toBeDisabled()
      expect(existsSync(started)).toBe(false)
    } finally {
      renameSync(socket + '.offline', socket)
    }
    await dialog.getByRole('button', { name: '已核对' }).click()
    let starts = 0
    await page.route('**/api/link/*', async (route) => {
      if ((route.request().postDataBuffer()?.length || 0) < 1400) return route.continue()
      starts++
      await route.fetch()
      await route.abort('failed')
    })
    await send.click()
    await expect(dialog.getByText('新会话已收到')).toBeVisible({ timeout: 8000 })
    expect(starts).toBe(1)
    expect(readFileSync(started, 'utf8')).toBe('once')
    await page.unroute('**/api/link/*')
    await expect(picker).toHaveValue(independent)
    await expect(dialog.getByLabel('添加文件或图片')).toHaveCount(0)
    await expect(picker.locator('option')).toHaveCount(2)
    for (const hookEventName of ['SessionStart', 'Stop'])
      execFileSync(bin, ['-antigravity-hook'], {
        env,
        input: JSON.stringify({
          hookEventName,
          conversationId: thread,
          workspacePaths: [root],
          fullyIdle: true,
          terminationReason: 'NO_TOOL_CALL',
        }),
      })
    if (multi) {
      // The notification is for a conversation observed after pairing.
      expect(
        await page.evaluate((reference) => {
          const accepted = (window as any).threadKiteOpen('thread', reference)
          document.dispatchEvent(new Event('visibilitychange'))
          return accepted
        }, ref),
      ).toBe(true)
      await expect(picker).toHaveValue(thread)
    } else {
      await dialog.getByLabel('刷新桌面对话').click()
      await expect(picker.locator('option')).toHaveCount(3)
      await picker.selectOption(thread)
    }
    await expect(dialog.getByText('追问已处理')).toBeVisible()
    await dialog.getByLabel('本轮模型').selectOption('flash')
    await draft.fill('附件测试')
    const [chooser] = await Promise.all([
      page.waitForEvent('filechooser'),
      dialog.getByLabel('添加文件或图片').click(),
    ])
    await chooser.setFiles([
      { name: '示例.txt', mimeType: 'text/plain', buffer: Buffer.from('test bytes') },
      {
        name: '样图.png',
        mimeType: 'image/png',
        buffer: readFileSync(resolve('public/icon-512.png')),
      },
    ])
    await expect(dialog.getByLabel('移除 样图.png')).toBeVisible()
    await picker.selectOption(independent)
    await expect(dialog.getByText('新会话已收到')).toBeVisible()
    await expect(dialog.getByText(/示例.txt/)).toHaveCount(0)
    await picker.selectOption(thread)
    await expect(send).toBeEnabled()
    await expect(dialog.getByLabel('移除 样图.png')).toBeVisible()
    await page.screenshot({
      path: resolve('../.local/ag-attachments-' + test.info().project.name + '.png'),
    })
    await send.click()
    await expect(dialog.getByText('附件内容已验证')).toBeVisible({ timeout: 10000 })
    await expect(dialog.getByText(/附件：示例.txt、样图.png/)).toBeVisible()
    await expect(dialog).not.toContainText('ThreadlineAttachments')
    await expect(dialog.getByLabel('移除 样图.png')).toHaveCount(0)
    await expect(draft).toHaveValue('')
    await draft.fill('翻页保留草稿')
    writeFileSync(
      transcript,
      Array.from({ length: 215 }, (_, i) =>
        step(i, 'PLANNER_RESPONSE', 'MODEL', '已保存的回复 ' + i),
      ).join(''),
    )
    await dialog.getByLabel('刷新桌面对话').click()
    await expect(dialog.getByText('已保存的回复 214', { exact: true })).toBeVisible()
    const older = dialog.getByRole('button', { name: '更早消息' })
    await older.click()
    await expect(dialog.getByText('已保存的回复 114', { exact: true })).toBeVisible()
    await expect(send).toHaveCount(0)
    await older.click()
    await expect(dialog.getByText('已保存的回复 0', { exact: true })).toBeVisible()
    await expect(older).toHaveCount(0)
    await dialog.getByRole('button', { name: '较新消息' }).click()
    await expect(dialog.getByText('已保存的回复 15', { exact: true })).toBeVisible()
    await dialog.getByRole('button', { name: '返回最新' }).click()
    await expect(dialog.getByText('已保存的回复 214', { exact: true })).toBeVisible()
    await expect(draft).toHaveValue('翻页保留草稿')
    await expect(dialog.getByLabel('新建独立对话')).toBeVisible()
    await dialog.getByLabel('新建独立对话').click()
    await expect(dialog.getByLabel('新对话消息')).toHaveValue('')
    await picker.selectOption(thread)
    await expect(dialog.getByText('已保存的回复 214', { exact: true })).toBeVisible()
    const input = (hookEventName: string, extra: object = {}) =>
      JSON.stringify({
        hookEventName,
        conversationId: thread,
        rootConversationId: thread,
        transcriptPath: transcript,
        workspacePaths: [root],
        invocationNum: 0,
        ...extra,
      })
    const hook = (event: string, extra: object = {}) =>
      JSON.parse(
        execFileSync(bin, ['-antigravity-hook'], {
          env,
          input: input(event, extra),
          encoding: 'utf8',
        }),
      )
    const invoke = (id: string) => {
      const proc = spawn(bin, ['-antigravity-hook'], { env, stdio: ['pipe', 'pipe', 'inherit'] })
      jobs.push(proc)
      let answer = ''
      proc.stdout.on('data', (chunk) => {
        answer += chunk.toString()
      })
      const closed = once(proc, 'close')
      proc.stdin.end(
        input('PreToolUse', {
          stepIdx: 215,
          toolCall: { id, name: 'read_file', args: { Path: 'approval-' + id + '.txt' } },
        }),
      )
      return async () => {
        await closed
        return JSON.parse(answer)
      }
    }
    expect(hook('PreInvocation')).toEqual({})
    const largeTool = (id: string) =>
      hook('PreToolUse', {
        toolCall: { id, name: 'write_file', args: { content: 'x'.repeat(8193) } },
      })
    expect(largeTool('large')).toEqual({ decision: 'force_ask' })
    const first = invoke('one')
    const review = dialog.getByRole('region', { name: '工具审批' })
    await expect(review).toContainText('approval-one.txt', { timeout: 9500 })
    await expect(review).toContainText('read_file')
    await expect(send).toHaveCount(0)
    await expect(dialog.getByLabel('添加文件或图片')).toHaveCount(0)
    if (!multi) {
      await expect
        .poll(
          () =>
            page.evaluate(() =>
              JSON.parse(sessionStorage.getItem('notifications') || '[]').some(
                (n: NotificationOptions) =>
                  n.body === 'Antigravity 有工具调用等待审批' && n.data?.pending,
              ),
            ),
          { timeout: 10000 },
        )
        .toBeTruthy()
      expect(
        await page.evaluate(() => JSON.stringify([localStorage, sessionStorage])),
      ).not.toContain('approval-one.txt')
    }
    await page.screenshot({
      path: resolve('../.local/ag-review-' + test.info().project.name + '.png'),
    })
    await review.getByRole('button', { name: '同意本次', exact: true }).click()
    await review.getByRole('button', { name: '确认同意本次' }).click()
    expect(await first()).toEqual({ decision: 'auto_approve' })
    await expect(review).toHaveCount(0)
    const next = invoke('two')
    await expect(review).toContainText('approval-two.txt', { timeout: 9000 })
    await expect(review.getByRole('button', { name: '确认同意本次' })).toHaveCount(0)
    await review.getByRole('button', { name: '拒绝本次' }).click()
    expect((await next()).decision).toBe('deny')
    await expect(review).toHaveCount(0)
    const waiting = invoke('three')
    await expect(review).toContainText('approval-three.txt', { timeout: 9000 })
    await dialog.getByRole('button', { name: '下一步停止' }).click()
    expect((await waiting()).decision).toBe('deny')
    await expect(dialog.getByRole('status')).toContainText('已请求停止')
    expect(largeTool('large-stopped').decision).toBe('deny')
    expect(hook('PostInvocation')).toEqual({ terminationBehavior: 'terminate' })
    hook('Stop', { fullyIdle: true, terminationReason: 'TERMINAL_CUSTOM_HOOK' })
    await dialog.getByLabel('刷新桌面对话').click()
    await expect(dialog.getByRole('status')).toContainText('已在调用边界停止')
    await expect(draft).toHaveValue('翻页保留草稿')
    expect(hook('PreInvocation')).toEqual({})
    const revoke = invoke('four')
    await expect(review).toContainText('approval-four.txt', { timeout: 9000 })
    access('off')
    expect((await revoke()).decision).toBe('deny')
    await dialog.getByLabel('刷新桌面对话').click()
    await expect(dialog.getByRole('alert')).toBeVisible()
    await expect(send).toHaveCount(0)
    await reload()
    await expect(page.getByRole('button', { name: '刷新会话' })).toBeVisible()
    await expect(entry).toHaveCount(0)
  } finally {
    for (const job of jobs.reverse())
      if (job.exitCode === null && job.signalCode === null) {
        const exited = once(job, 'exit')
        job.kill('SIGTERM')
        await exited
      }
    rmSync(home, { recursive: true, force: true })
  }
})
