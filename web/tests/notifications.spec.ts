import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'

test('通知文案和点击回到原会话，测试通知回到首页', async ({ page }) => {
  // Run the actual service worker handlers with an in-memory notification center.
  const events = await page.evaluate(
    async (source) => {
      const handlers: Record<string, (event: unknown) => void> = {}
      const notifications: NotificationOptions[] = []
      const titles: string[] = []
      const opened: string[] = []
      const receipts: unknown[] = []
      let reject = false
      const worker = {
        location: { origin: 'https://desk.example.com' },
        addEventListener(name: string, fn: (event: unknown) => void) {
          handlers[name] = fn
        },
        registration: {
          async getNotifications({ tag }: { tag: string }) {
            return notifications.filter((n) => n.tag === tag)
          },
          async showNotification(title: string, options: NotificationOptions) {
            if (reject) throw Error('blocked')
            titles.push(title)
            notifications.push(options)
          },
        },
        clients: {
          async matchAll() {
            return [{ postMessage: (data: unknown) => receipts.push(data) }]
          },
          async openWindow(url: string) {
            opened.push(url)
          },
        },
      }
      new Function('self', source)(worker)
      let pending = Promise.resolve()
      const waitUntil = (p: Promise<void>) => {
        pending = p
      }
      for (const event of ['approval', 'done', 'test', 'question', 'failed', 'quota5h20', 'quotaWeek10', 'quotaRestored', 'other']) {
        handlers.push({
          data: {
            json: () => ({
              event,
              thread: event === 'test' ? '' : 'abc&other=1',
              testId: 'a'.repeat(24),
            }),
          },
          waitUntil,
        })
        await pending
      }
      for (const notification of notifications) {
        handlers.notificationclick({ notification: { ...notification, close() {} }, waitUntil })
      }
      reject = true
      for (const testId of ['b'.repeat(24), 'invalid', undefined]) {
        handlers.push({ data: { json: () => ({ event: 'test', thread: '', testId }) }, waitUntil })
        await pending.catch(() => {})
      }
      return { notifications, opened, receipts, titles }
    },
    readFileSync('public/sw.js', 'utf8'),
  )
  expect(events.notifications.map((n) => n.body)).toEqual([
    'Codex 正在等待你审批',
    'Codex 本轮任务已结束',
    '来自电脑的远程推送已到达此浏览器',
    'Codex 有问题需要你回答',
    'Codex 本轮任务失败',
    'Codex 5 小时额度剩余不超过 20%',
    'Codex 每周额度剩余不超过 10%',
    'Codex 套餐内额度已恢复可用',
  ])
  expect(events.notifications.every((n) => n.renotify)).toBe(true)
  expect(events.titles.every((title) => title.startsWith('ThreadKite'))).toBe(true)
  expect(events.notifications[0]).toMatchObject({ icon: '/icon-192.png?kite', badge: '/badge.png?kite' })
  expect(events.notifications[2].tag).toBe('threadline-test-' + 'a'.repeat(24))
  expect(events.notifications[2]).not.toHaveProperty('icon')
  expect(events.receipts).toEqual([
    { type: 'threadline-test', testId: 'a'.repeat(24), displayed: true, listed: true },
    { type: 'threadline-test', testId: 'b'.repeat(24), displayed: false, listed: null },
  ])
  expect(events.opened).toEqual([
    'https://desk.example.com/?thread=abc%26other%3D1',
    'https://desk.example.com/?thread=abc%26other%3D1',
    'https://desk.example.com/',
    'https://desk.example.com/?thread=abc%26other%3D1',
    'https://desk.example.com/?thread=abc%26other%3D1',
    'https://desk.example.com/?usage=1',
    'https://desk.example.com/?usage=1',
    'https://desk.example.com/?usage=1',
  ])
})
