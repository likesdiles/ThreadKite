// No fetch handler or offline cache for privileged documents.
self.addEventListener('install', (event) => event.waitUntil(self.skipWaiting()))

// A receipt is local to open windows. It carries no pairing or project data.
async function reportTest(testId, displayed, tag) {
  if (typeof testId !== 'string' || !/^[a-f0-9]{24}$/.test(testId)) return
  let listed = null
  if (displayed && typeof self.registration.getNotifications === 'function') {
    try {
      const active = await self.registration.getNotifications({ tag })
      listed = active.some((n) => n.tag === tag)
    } catch {
      // Absence of the API is different from a confirmed empty list.
    }
  }
  const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
  for (const client of windows) {
    client.postMessage({ type: 'threadline-test', testId, displayed, listed })
  }
}

self.addEventListener('push', (event) => {
  const data = event.data?.json()
  const messages = {
    approval: 'Codex 正在等待你审批',
    question: 'Codex 有问题需要你回答',
    done: 'Codex 本轮任务已结束',
    failed: 'Codex 本轮任务失败',
    test: '来自电脑的远程推送已到达此浏览器',
    quota5h20: 'Codex 5 小时额度剩余不超过 20%',
    quota5h10: 'Codex 5 小时额度剩余不超过 10%',
    quotaWeek20: 'Codex 每周额度剩余不超过 20%',
    quotaWeek10: 'Codex 每周额度剩余不超过 10%',
    quotaRestored: 'Codex 套餐内额度已恢复可用',
  }
  if (
    !Object.prototype.hasOwnProperty.call(messages, data?.event) ||
    typeof data.thread !== 'string'
  )
    return
  const test = data.event === 'test'
  // Keep the local and remote diagnostics independent. Repeated remote tests
  // should never silently replace the preceding notification.
  const id =
    test && typeof data.testId === 'string' && /^[a-f0-9]{24}$/.test(data.testId) ? data.testId : ''
  const quota = data.event.startsWith('quota')
  const tag = quota ? data.event.replace(/\d+$/, '') : test ? 'threadline-test-' + id : 'thread-' + data.thread
  const title = test ? ('ThreadKite · 远程测试 ' + id.slice(-4)).trim() : 'ThreadKite'
  event.waitUntil(
    (async () => {
      let displayed = false
      try {
        await self.registration.showNotification(title, {
          body: messages[data.event],
          tag,
          renotify: true,
          // Keep the display diagnostic independent of network icon loading.
          ...(!test && { icon: '/icon-192.png?kite', badge: '/badge.png?kite' }),
          ...(quota ? { data: { usage: true } } : test ? {} : { data: { thread: data.thread } }),
        })
        displayed = true
      } finally {
        if (id) await reportTest(id, displayed, tag)
      }
    })(),
  )
})
self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const target = new URL('/', self.location.origin)
  if (event.notification.data?.usage) target.searchParams.set('usage', '1')
  else if (event.notification.data?.thread)
    target.searchParams.set('thread', event.notification.data.thread)
  event.waitUntil(self.clients.openWindow(target.href))
})
