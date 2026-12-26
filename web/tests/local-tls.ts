import { once } from 'node:events'
import { connect } from 'node:net'
import { createServer as proxyServer } from 'node:http'

export async function localTLSProxy(port: number) {
  // Resolve only the fixture hosts, even on machines with VPN DNS.
  const proxy = proxyServer()
  proxy.on('connect', (req, downstream, head) => {
    const target = req.url || ''
    if (
      !target.endsWith(':' + port) ||
      !/^([a-f0-9]{32}\.view|desk|dev)\.threadline\.test:\d+$/.test(target)
    ) {
      downstream.destroy()
      return
    }
    const upstream = connect(port, '127.0.0.1', () => {
      downstream.write('HTTP/1.1 200 Connection Established\r\n\r\n')
      if (head.length) upstream.write(head)
      upstream.pipe(downstream)
      downstream.pipe(upstream)
    })
    upstream.on('error', () => downstream.destroy())
    downstream.on('error', () => upstream.destroy())
    downstream.on('close', () => upstream.destroy())
  })
  proxy.listen(0, '127.0.0.1')
  await once(proxy, 'listening')
  const proxyPort = (proxy.address() as { port: number }).port
  return { proxy, proxyPort }
}
