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
import { DatabaseSync } from 'node:sqlite'
import { pathToFileURL } from 'node:url'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { once } from 'node:events'
import { createHash } from 'node:crypto'

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true })

test('Antigravity 原会话 · 真实配对和 Sidecar，模拟 agentapi', async ({ page }) => {
  test.setTimeout(160000)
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
    writeFileSync(join(root,'result.png'), readFileSync(resolve('public/icon-192.png')))
    writeFileSync(join(root,'report.csv'),'工作,数量\n同步,20')
    mkdirSync(env.CODEX_HOME)
    mkdirSync(logs, { recursive: true })
    const step = (step_index: number, type: string, source: string, content: string) =>
      JSON.stringify({ step_index, type, source, status: 'DONE', content }) + '\n'
    writeFileSync(
      transcript,
      step(0, 'USER_INPUT', 'USER_EXPLICIT', '<USER_REQUEST>第一轮</USER_REQUEST>PRIVATE') +
        step(1, 'PLANNER_RESPONSE', 'MODEL', '保留了上下文\n\n[查看数据](report.csv)\n\n![桌面配图](result.png)'),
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
else if (op === 'new-conversation' && args[0].startsWith('在本项目中新建')) {
  const files=JSON.parse(args[0].split('\\n').at(-1))
  if(files.length!==1||fs.readFileSync(files[0],'utf8')!=='first upload')process.exit(4)
  console.log(JSON.stringify({response:{newConversation:{conversationId:'${second}',prompt:args[0]}}}))
}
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
} else if(op==='send-message' && args[1]==='${second}'){
  const content=args[2]
  if(!['继续','自动接续'].includes(content))process.exit(2)
  const first=content==='继续'
  fs.appendFileSync(${JSON.stringify(join(otherLogs, 'transcript.jsonl'))},first?
  ${JSON.stringify(step(1, 'USER_INPUT', 'USER_EXPLICIT', '<USER_REQUEST>继续</USER_REQUEST>') + step(2, 'PLANNER_RESPONSE', 'MODEL', '收到回答'))}:
  ${JSON.stringify(step(5, 'USER_INPUT', 'USER_EXPLICIT', '<USER_REQUEST>自动接续</USER_REQUEST>') + step(6, 'PLANNER_RESPONSE', 'MODEL', '已自动接续'))})
  console.log(JSON.stringify({response:{sendMessage:{recipientId:args[1],content}}}))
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
    const entry = page.getByRole('button', { name: /桌面测试.*Antigravity/ })
    const reference = (id: string) =>
      'ag-' + createHash('sha256').update([device, root, id].join('\0')).digest('hex').slice(0, 32)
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
    const conversation = page.getByRole('region', { name: 'Antigravity', exact: true })
    await expect(page.locator('dialog[open]')).toHaveCount(0)
    await expect(page.locator('.sessions')).toBeHidden()
    await expect(page.getByRole('main')).toHaveCount(1)
    await expect(conversation.getByRole('main')).toHaveAttribute('id', 'main-content')
    await expect(conversation.getByText('保留了上下文')).toBeVisible()
    await expect(conversation).not.toContainText('PRIVATE')
    const image = conversation.getByRole('button', {name:'桌面配图'})
    await expect(image.locator('img')).toBeVisible()
    await image.click()
    await expect(page.getByRole('dialog',{name:'查看图片'})).toContainText('192 × 192')
    await page.getByLabel('关闭图片').click()
    await conversation.getByRole('button',{name:'预览 report.csv'}).click()
    await expect(page.locator('dialog.file-view td').last()).toHaveText('20')
    await page.getByRole('button',{name:'关闭文件预览'}).click()
    if (multi) {
      // This WebView fixture sends credentials without the native save port.
      await conversation.locator('.artifact').click()
      await expect(conversation.locator('.file-status')).toContainText('覆盖安装')
    } else {
      const download = page.waitForEvent('download')
      await conversation.locator('.artifact').click()
      expect(readFileSync(await (await download).path(), 'utf8')).toBe('工作,数量\n同步,20')
    }
    await conversation.getByLabel('关闭下载提示').click()
    await expect(conversation.getByText('第一轮')).toBeVisible()
    await conversation.getByRole('button', { name: '填入草稿' }).click()
    await expect(conversation.getByLabel('继续桌面对话')).toHaveValue('第一轮')
    await conversation.getByLabel('会话列表', { exact: true }).click()
    await expect(page.locator('.sessions')).toBeVisible()
    await entry.click()
    await expect(conversation.getByLabel('继续桌面对话')).toHaveValue('第一轮')
    await conversation.getByLabel('本轮模型').selectOption('flash')
    const draft = conversation.getByLabel('继续桌面对话')
    const picker = conversation.getByLabel('桌面对话', { exact: true })
    writeFileSync(join(root, 'mention-target.txt'), 'ok')
    writeFileSync(join(otherRoot, 'mention-private.txt'), 'not selected')
    await draft.fill('查看 @mention-')
    const menu = conversation.getByRole('listbox', { name: '项目文件建议' })
    await expect(menu).toContainText('mention-target.txt')
    await expect(menu).not.toContainText('mention-private.txt')
    await draft.press('Tab')
    await expect(draft).toHaveValue('查看 @mention-target.txt ')
    await draft.fill('/cle')
    await conversation.getByRole('option', { name: /clear/ }).click()
    await expect(draft).toHaveValue('')
    const text = '继续验证 & "第二轮"' + '。'.repeat(480)
    await draft.fill(text)
    await expect(picker).toBeEnabled({ timeout: 1500 })
    await picker.selectOption(reference(second))
    await expect(conversation.getByText('独立对话')).toBeVisible()
    await expect(draft).toHaveValue('')
    await expect(conversation.getByLabel('本轮模型')).toHaveValue('')
    await draft.fill('第二份草稿')
    await page.setViewportSize({ width: 1280, height: 820 })
    await expect(page.locator('.sessions')).toBeVisible()
    const other = page.getByRole('button', { name: /另一个会话.*Antigravity/ })
    await expect(other).toHaveAttribute('aria-current', 'page')
    await entry.click()
    await expect(entry).toHaveAttribute('aria-current', 'page')
    await expect(other).toContainText('草稿')
    await expect(other).not.toContainText('第二份草稿')
    await expect(draft).toHaveValue(text)
    await expect(page.locator('#main-content')).toHaveCount(1)
    await expect(conversation.getByText('保留了上下文')).toBeVisible()
    if (process.env.THREADKITE_AG_SHOTS)
      await page.screenshot({
        path: resolve('../.local/ag-inline/wide-' + test.info().project.name + '.png'),
      })
    if (!multi) {
      const newCodex = page.getByRole('button', { name: '新建 Codex 会话', exact: true })
      await newCodex.click()
      const codex = page.getByLabel('继续对话', { exact: true })
      await expect(conversation).toBeHidden()
      await codex.fill('只留在 Codex 的草稿')
      await entry.click()
      await expect(draft).toHaveValue(text)
      await expect(codex).toBeHidden()
      await expect(page.getByRole('main')).toHaveCount(1)
      await page.keyboard.press('Control+Shift+d')
      await expect(page.locator('.review-drawer')).toHaveCount(0)
      await newCodex.click()
      await expect(codex).toHaveValue('只留在 Codex 的草稿')
      await entry.click()
      await expect(draft).toHaveValue(text)
    }
    await page.keyboard.press('Control+k')
    await expect(page.getByRole('searchbox')).toBeFocused()
    await page.getByRole('button', { name: 'Antigravity', exact: true }).click()
    await expect(page.getByRole('button', { name: '新建 Codex 会话' })).toHaveCount(0)
    await expect(draft).toHaveValue(text)
    await page.getByRole('button', { name: 'Codex', exact: true }).click()
    await expect(entry).toHaveCount(0)
    await expect(draft).toHaveValue(text)
    await page.getByRole('button', { name: '全部来源' }).click()
    await other.click()
    await expect(draft).toHaveValue('第二份草稿')
    await expect(page.locator('dialog[open]')).toHaveCount(0)
    await page.setViewportSize({ width: 390, height: 844 })
    await expect(page.locator('.sessions')).toBeHidden()
    const ref = reference(thread)
    if (multi) {
      expect(
        await page.evaluate(
          (reference) => (window as any).threadKiteOpen('thread', reference),
          ref,
        ),
      ).toBe(true)
    } else await picker.selectOption(reference(thread))
    await expect(draft).toHaveValue(text)
    await expect(conversation.getByLabel('本轮模型')).toHaveValue('flash')
    const send = conversation.getByRole('button', { name: '发送到桌面' })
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
    await expect(conversation.getByRole('status')).toContainText('发送结果未确认')
    await expect(send).toBeDisabled()
    await picker.selectOption(reference(second))
    await expect(draft).toHaveValue('第二份草稿')
    await picker.selectOption(reference(thread))
    await expect(conversation.getByRole('status')).toContainText('发送结果未确认')
    await expect(draft).toHaveValue(text)
    await expect(send).toBeDisabled()
    expect(lost).toBe(1)
    expect(readFileSync(transcript, 'utf8')).not.toContain('继续验证')
    await conversation.getByRole('button', { name: '已核对' }).click()
    deliver = true
    await send.click()
    await expect(conversation.getByText('桌面更新了回复')).toBeVisible()
    await expect(conversation.getByRole('status')).toContainText('本条未发送')
    await expect(draft).toHaveValue(text)
    await expect(send).toBeDisabled()
    expect(readFileSync(transcript, 'utf8')).not.toContain('继续验证')
    await conversation.getByRole('button', { name: '已核对' }).click()
    await send.click()
    await expect(conversation.getByText('接续成功')).toBeVisible()
    await expect(draft).toHaveValue('')
    await expect(conversation.getByRole('status')).toContainText('已收到回复')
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
      await conversation.getByLabel('本轮模型').selectOption('flash')
      await draft.fill('延迟确认' + '。'.repeat(480))
      await send.click()
      await expect(conversation.getByRole('status')).toContainText('正在发送')
      await picker.selectOption(reference(second))
      await expect(conversation.getByText('独立对话')).toBeVisible()
      await expect(draft).toHaveValue('第二份草稿')
    } finally {
      release()
      await page.unrouteAll({ behavior: 'wait' })
    }
    await expect(draft).toHaveValue('第二份草稿')
    await draft.fill('')
    await picker.selectOption(reference(thread))
    await expect(conversation.getByText('追问已处理')).toBeVisible()
    await expect(draft).toHaveValue('')
    await expect(conversation.getByText('接续成功')).toHaveCount(1)
    expect(readFileSync(transcript, 'utf8').match(/延迟确认/g)).toHaveLength(1)
    expect(readFileSync(transcript, 'utf8').match(/继续验证/g)).toHaveLength(1)
    expect(await conversation.evaluate((d) => d.scrollWidth <= d.clientWidth)).toBeTruthy()
    await page.screenshot({ path: resolve('../.local/ag-' + test.info().project.name + '.png') })
    await conversation.getByLabel('会话列表', { exact: true }).click()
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
    await expect(conversation.getByText('接续成功')).toBeVisible()
    share(false)
    await conversation.getByLabel('刷新桌面对话').click()
    await expect(conversation.getByText(/只读/)).toBeVisible()
    await expect(conversation.getByLabel('发送到桌面')).toHaveCount(0)
    writeFileSync(grants, '[]')
    await conversation.getByLabel('刷新桌面对话').click()
    await expect(conversation.getByRole('alert')).toBeVisible()
    await expect(conversation.getByText('接续成功')).toHaveCount(0)
    await conversation.getByLabel('会话列表', { exact: true }).click()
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
    const access = (mode: string, project = root) =>
      execFileSync(
        bin,
        ['-antigravity-access', mode, '-project', project, '-antigravity-device', device],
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
    // Exercise automatic grants through the live host, including the single-root case.
    access('read', '*')
    const automaticCount = () => {
      const status = JSON.parse(
        execFileSync(bin, ['-antigravity-status'], { env, encoding: 'utf8' }),
      )
      return status.Rules.find((r: { Root: string }) => r.Root === '*')?.Projects
    }
    await expect.poll(automaticCount, { timeout: 8000 }).toBe(multi ? 2 : 1)
    expect(existsSync(join(root, '.agents/hooks.json'))).toBe(true)
    expect(existsSync(join(otherRoot, '.agents/hooks.json'))).toBe(multi)
    // An existing thread appears without a SessionStart or PreInvocation event.
    const index = join(home, '.gemini/antigravity/conversation_summaries.db')
    const db = new DatabaseSync(index)
    db.exec(`CREATE TABLE conversation_summaries(conversation_id,workspace_uris,title,last_modified_time,
      parent_conversation_id,nesting_depth,agent_name,app_data_dir,step_count);
      CREATE TABLE conversation_parents(conversation_id,parent_id);
      CREATE TABLE conversations_fts(conversation_id,archived,chunk_index,title);`)
    db.prepare(
      "INSERT INTO conversation_summaries VALUES(?,?,'已有项目历史',1,'',0,'','antigravity',1)",
    ).run(second, JSON.stringify([pathToFileURL(root).href]))
    db.close()
    await reload()
    const search = page.getByRole('searchbox', { name: '搜索会话' })
    await search.fill('已有项目历史')
    const historyRow = page.getByRole('button', { name: /已有项目历史.*Antigravity/ })
    await expect(historyRow).toBeVisible()
    await page.getByRole('button', { name: '置顶 已有项目历史', exact: true }).click()
    await expect(
      page.getByRole('button', { name: '取消置顶 已有项目历史', exact: true }),
    ).toBeVisible()
    await historyRow.click()
    await expect(picker).toContainText('已有项目历史')
    await expect(conversation.getByText('独立对话')).toBeVisible()
    const updated = new DatabaseSync(index)
    updated
      .prepare(
        "INSERT INTO conversation_summaries VALUES(?,?,'自动增加另一条历史',2,'',0,'','antigravity',1)",
      )
      .run(thread, JSON.stringify([pathToFileURL(root).href]))
    updated.close()
    await expect(picker).toContainText('自动增加另一条历史', { timeout: 38000 })
    await expect(picker).toHaveValue(reference(second))
    await expect(conversation.getByText('独立对话')).toBeVisible()
    await expect(conversation.getByLabel('发送到桌面')).toHaveCount(0)
    await conversation.getByLabel('会话列表', { exact: true }).click()
    access('off', '*')
    rmSync(index)
    expect(automaticCount()).toBeUndefined()
    // Review hooks have a different timeout. Merge the fixture's own entry only.
    rmSync(join(root, '.agents/hooks.json'))
    access('review-all', multi ? root : '*')
    if (!multi) await expect.poll(automaticCount, { timeout: 8000 }).toBe(1)
    await reload()
    await page.getByRole('button', { name: '新建 Antigravity 独立对话' }).click()
    await expect(conversation.getByText(/自动化专属项目/)).toBeVisible()
    await conversation.getByLabel('新对话消息').fill('独立新建' + '。'.repeat(470))
    await conversation.getByLabel('本轮模型').selectOption('pro')
    // A disconnected Sidecar never received the request. Preserve the draft,
    // and distinguish that case from a lost acknowledgement after submission.
    const socket = join(home, '.threadkite-ag/app.sock')
    renameSync(socket, socket + '.offline')
    try {
      await send.click()
      await expect(conversation.getByRole('status')).toContainText('未创建对话')
      await expect(conversation.getByLabel('新对话消息')).toHaveValue(/^独立新建/)
      await expect(send).toBeDisabled()
      expect(existsSync(started)).toBe(false)
    } finally {
      renameSync(socket + '.offline', socket)
    }
    await conversation.getByRole('button', { name: '已核对' }).click()
    let starts = 0
    await page.route('**/api/link/*', async (route) => {
      if ((route.request().postDataBuffer()?.length || 0) < 1400) return route.continue()
      starts++
      await route.fetch()
      await route.abort('failed')
    })
    await send.click()
    await expect(conversation.getByText('新会话已收到')).toBeVisible({ timeout: 8000 })
    expect(starts).toBe(1)
    expect(readFileSync(started, 'utf8')).toBe('once')
    await page.unroute('**/api/link/*')
    await expect(picker).toHaveValue(reference(independent))
    await expect(conversation.getByLabel('添加文件或图片')).toHaveCount(0)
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
      await expect(picker).toHaveValue(reference(thread))
    } else {
      await conversation.getByLabel('刷新桌面对话').click()
      await expect(picker.locator('option')).toHaveCount(3)
      await picker.selectOption(reference(thread))
    }
    await expect(conversation.getByText('追问已处理')).toBeVisible()
    await conversation.getByLabel('本轮模型').selectOption('flash')
    await draft.fill('附件测试')
    const [chooser] = await Promise.all([
      page.waitForEvent('filechooser'),
      conversation.getByLabel('添加文件或图片').click(),
    ])
    await chooser.setFiles([
      { name: '示例.txt', mimeType: 'text/plain', buffer: Buffer.from('test bytes') },
      {
        name: '样图.png',
        mimeType: 'image/png',
        buffer: readFileSync(resolve('public/icon-512.png')),
      },
    ])
    await expect(conversation.getByLabel('移除 样图.png')).toBeVisible()
    await picker.selectOption(reference(independent))
    await expect(conversation.getByText('新会话已收到')).toBeVisible()
    await expect(conversation.getByText(/示例.txt/)).toHaveCount(0)
    await picker.selectOption(reference(thread))
    await expect(send).toBeEnabled()
    await expect(conversation.getByLabel('移除 样图.png')).toBeVisible()
    await page.screenshot({
      path: resolve('../.local/ag-attachments-' + test.info().project.name + '.png'),
    })
    await send.click()
    await expect(conversation.getByText('附件内容已验证')).toBeVisible({ timeout: 10000 })
    await expect(conversation.getByText(/附件：示例.txt、样图.png/)).toBeVisible()
    await expect(conversation).not.toContainText('ThreadlineAttachments')
    await expect(conversation.getByLabel('移除 样图.png')).toHaveCount(0)
    await expect(draft).toHaveValue('')
    await draft.fill('翻页保留草稿')
    writeFileSync(
      transcript,
      Array.from({ length: 215 }, (_, i) =>
        step(i, 'PLANNER_RESPONSE', 'MODEL', '已保存的回复 ' + i),
      ).join(''),
    )
    await conversation.getByLabel('刷新桌面对话').click()
    await expect(conversation.getByText('已保存的回复 214', { exact: true })).toBeVisible()
    const older = conversation.getByRole('button', { name: '更早消息' })
    await older.click()
    await expect(conversation.getByText('已保存的回复 114', { exact: true })).toBeVisible()
    await expect(send).toHaveCount(0)
    await older.click()
    await expect(conversation.getByText('已保存的回复 0', { exact: true })).toBeVisible()
    await expect(older).toHaveCount(0)
    await conversation.getByRole('button', { name: '较新消息' }).click()
    await expect(conversation.getByText('已保存的回复 15', { exact: true })).toBeVisible()
    await conversation.getByRole('button', { name: '返回最新' }).click()
    await expect(conversation.getByText('已保存的回复 214', { exact: true })).toBeVisible()
    await expect(draft).toHaveValue('翻页保留草稿')
    await expect(conversation.getByLabel('新建独立对话')).toBeVisible()
    await conversation.getByLabel('新建独立对话').click()
    await expect(conversation.getByLabel('新对话消息')).toHaveValue('')
    await picker.selectOption(reference(thread))
    await expect(conversation.getByText('已保存的回复 214', { exact: true })).toBeVisible()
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
    await conversation.getByLabel('刷新桌面对话').click()
    await draft.fill('第一条排队')
    const enqueue = conversation.getByRole('button', { name: '排队发送' })
    await enqueue.click()
    await conversation.getByText(/消息队列 ·/).click()
    await draft.fill('第二条排队')
    await enqueue.click()
    await conversation.getByRole('button', { name: '移到最前' }).click()
    const queued = conversation.locator('.queued')
    await expect(queued.first()).toContainText('第二条排队')
    await queued.first().getByRole('button', { name: '编辑' }).click()
    await conversation.getByLabel('修改排队消息').fill('修改后的消息')
    await conversation.getByRole('button', { name: '保存修改' }).click()
    await expect(queued.first()).toContainText('修改后的消息')
    for (const count of [1, 0]) {
      await queued.first().getByRole('button', { name: '移除' }).click()
      await expect(queued).toHaveCount(count)
    }
    await draft.fill('补充一条要求')
    await conversation.getByRole('button', { name: '补充指令' }).click()
    await expect(conversation.getByRole('status')).toContainText('补充内容已暂存')
    expect(hook('PreInvocation', { invocationNum: 1 })).toEqual({
      injectSteps: [{ userMessage: '补充一条要求' }],
    })
    expect(hook('PreInvocation')).toEqual({})
    await draft.fill('翻页保留草稿')
    const largeTool = (id: string) =>
      hook('PreToolUse', {
        toolCall: { id, name: 'write_file', args: { content: 'x'.repeat(8193) } },
      })
    expect(largeTool('large')).toEqual({ decision: 'force_ask' })
    const first = invoke('one')
    const review = conversation.getByRole('region', { name: '工具审批' })
    await expect(review).toContainText('approval-one.txt', { timeout: 9500 })
    await expect(review).toContainText('read_file')
    await expect(send).toHaveCount(0)
    await expect(conversation.getByLabel('添加文件或图片')).toHaveCount(0)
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
    await conversation.getByRole('button', { name: '下一步停止' }).click()
    expect((await waiting()).decision).toBe('deny')
    await expect(conversation.getByRole('status')).toContainText('已请求停止')
    expect(largeTool('large-stopped').decision).toBe('deny')
    expect(hook('PostInvocation')).toEqual({ terminationBehavior: 'terminate' })
    hook('Stop', { fullyIdle: true, terminationReason: 'TERMINAL_CUSTOM_HOOK' })
    await conversation.getByLabel('刷新桌面对话').click()
    await expect(conversation.getByRole('status')).toContainText('已在调用边界停止')
    await expect(draft).toHaveValue('翻页保留草稿')
    expect(hook('PreInvocation')).toEqual({})
    const revoke = invoke('four')
    await expect(review).toContainText('approval-four.txt', { timeout: 9000 })
    access('off', multi ? root : '*')
    expect((await revoke()).decision).toBe('deny')
    await conversation.getByLabel('刷新桌面对话').click()
    await expect(conversation.getByRole('alert')).toBeVisible()
    await expect(send).toHaveCount(0)
    await reload()
    await expect(page.getByRole('button', { name: '刷新会话' })).toBeVisible()
    await expect(entry).toHaveCount(0)
    // A workspace worker starts a conversation with an attachment. User hooks
    // then expose control and release a queued turn once when it becomes idle.
    access('all', '*')
    execFileSync(bin, ['-antigravity-install-user-hook'], { env })
    await expect.poll(automaticCount, { timeout: 8000 }).toBe(multi ? 2 : 1)
    const name = execFileSync(bin, ['-antigravity-workspace', '-project', root], {
      env,
      encoding: 'utf8',
    }).trim()
    const key = name.slice('threadkite-'.length)
    const w = spawn(bin, ['-antigravity-worker=' + key], { env, stdio: 'inherit' })
    jobs.push(w)
    await expect.poll(() => existsSync(join(home, '.threadkite-ag', key + '.sock'))).toBeTruthy()
    const installed = JSON.parse(
      execFileSync(bin, ['-antigravity-status'], { env, encoding: 'utf8' }),
    )
    expect(installed.UserHook).toBe(true)
    expect(installed.Rules.find((r: { Root: string }) => r.Root === '*').Workspaces).toBe(1)
    await reload()
    await page.getByRole('button', { name: 'Antigravity', exact: true }).click()
    const startPicker = page.getByRole('button', { name: '新建 Antigravity 对话', exact: true })
    await startPicker.click()
    const options = page.getByRole('group', { name: '选择项目和对话类型' })
    await expect(options).toContainText('独立对话 · 不挂载目录')
    await expect(page.locator('dialog[open]')).toHaveCount(0)
    await page.keyboard.press('Escape')
    await expect(options).toHaveCount(0)
    await expect(startPicker).toBeFocused()
    await startPicker.click()
    await options.getByRole('button', { name: /项目对话 · 可访问项目文件/ }).click()
    await expect(conversation.getByRole('heading', { name: /在「.*」中开始/ })).toBeVisible()
    await expect(picker).toContainText('新建项目对话')
    const val = await picker
      .locator('option')
      .filter({ hasText: '新建项目对话' })
      .getAttribute('value')
    await picker.selectOption(val!)
    await conversation.getByLabel('新对话消息').fill('在本项目中新建')
    const [firstChooser] = await Promise.all([
      page.waitForEvent('filechooser'),
      conversation.getByLabel('添加文件或图片').click(),
    ])
    await firstChooser.setFiles({
      name: 'first.txt',
      mimeType: 'text/plain',
      buffer: Buffer.from('first upload'),
    })
    await expect(conversation.getByLabel('移除 first.txt')).toBeVisible()
    const outfile = join(otherLogs, 'transcript.jsonl')
    writeFileSync(outfile, step(0, 'PLANNER_RESPONSE', 'MODEL', '如何处理？\n1. 继续\n2. 返回'))
    await conversation.getByRole('button', { name: '发送到桌面' }).click()
    await expect(picker).toHaveValue(reference(second))
    await conversation.getByText('回答问题 · 1').click()
    await conversation.getByRole('button', { name: /1.*继续/ }).click()
    await conversation.getByText('提交回答').click()
    await expect(conversation.getByText('收到回答')).toBeVisible()
    const userHook = (hookEventName: string, extra = {}) =>
      execFileSync(bin, ['-antigravity-user-hook'], {
        env,
        input: JSON.stringify({
          conversationId: second,
          hookEventName,
          transcriptPath: join(otherLogs, 'transcript_full.jsonl'),
          workspacePaths: [root],
          invocationNum: 0,
          ...extra,
        }),
      })
    userHook('PreInvocation')
    await conversation.getByLabel('刷新桌面对话').click()
    await conversation.getByLabel('继续桌面对话').fill('自动接续')
    await conversation.getByText('排队发送').click()
    await expect(conversation.getByText(/消息队列 ·/)).toBeVisible()
    userHook('Stop', { fullyIdle: false, terminationReason: 'NO_TOOL_CALL' })
    await conversation.getByLabel('刷新桌面对话').click()
    await expect(conversation.getByRole('status')).toContainText('后台任务仍在运行')
    await expect(conversation.getByText('补充指令', { exact: true })).toHaveCount(0)
    await expect(conversation.getByText('下一步停止')).toHaveCount(0)
    writeFileSync(
      outfile,
      step(3, 'SYSTEM_MESSAGE', 'SYSTEM', '[Message] sender=' + second + '/task-2 priority=HIGH'),
      { flag: 'a' },
    )
    userHook('PreInvocation')
    await conversation.getByLabel('刷新桌面对话').click()
    await expect(conversation.getByText('下一步停止')).toBeVisible()
    expect(readFileSync(outfile, 'utf8')).not.toContain('已自动接续')
    writeFileSync(outfile, step(4, 'PLANNER_RESPONSE', 'MODEL', '后台工作结束'), { flag: 'a' })
    userHook('Stop', { fullyIdle: true, terminationReason: 'NO_TOOL_CALL' })
    await expect(conversation.getByText('已自动接续')).toBeVisible({ timeout: 15000 })
    expect(readFileSync(outfile, 'utf8').split('已自动接续')).toHaveLength(2)
    await draft.fill('/new')
    await draft.press('Enter')
    await expect(picker).toHaveValue(val!)
    await expect(conversation.getByLabel('新对话消息')).toHaveValue('')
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
