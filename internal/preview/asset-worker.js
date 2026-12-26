// Static resources only. No cache, no control credentials and no write replay.
self.addEventListener('install', (e) => e.waitUntil(self.skipWaiting()))
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()))
self.addEventListener('fetch', (e) => {
  const r = e.request,
    url = new URL(r.url)
  if (
    r.method !== 'GET' ||
    !e.clientId ||
    url.origin !== self.location.origin ||
    !['script', 'style', 'image', 'font'].includes(r.destination) ||
    !/\.(?:m?js|css|png|jpe?g|webp|avif|gif|woff2?|ico)$/i.test(url.pathname) ||
    /^\/(?:\.|api\/|ws\/)/.test(url.pathname) ||
    r.headers.has('range') ||
    r.headers.has('authorization')
  )
    return
  e.respondWith(
    (async () => {
      const client = await self.clients.get(e.clientId)
      if (!client || client.frameType !== 'nested') return fetch(r)
      const result = await new Promise((resolve) => {
        const channel = new MessageChannel()
        const done = (v) => {
          clearTimeout(timer)
          channel.port1.close()
          resolve(v)
        }
        const timer = setTimeout(() => done(null), 1600)
        channel.port1.onmessage = (e) => done(e.data)
        client.postMessage({ type: 'threadline-asset', path: url.pathname + url.search }, [
          channel.port2,
        ])
      })
      if (!result?.bytes) return fetch(r)
      return new Response(result.bytes, {
        headers: {
          'Content-Type': result.mime,
          'Cache-Control': 'no-store',
          'X-Content-Type-Options': 'nosniff',
        },
      })
    })(),
  )
})
