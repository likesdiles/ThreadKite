import { ref } from 'vue'

type Config = { stun: string }
type Answer = (offer: string, signal: AbortSignal) => Promise<string>
const frameSize = 16384
const maximum = 3 * 1024 * 1024
const permitted = new Set([
  'file.download',
  'image.chunk',
  'upload.chunk',
  'upload.status',
  'preview.asset',
  'overview',
  'list',
  'files',
  'connection.health',
])
export const route = ref<'lan' | 'p2p' | 'connecting' | 'relay' | ''>('')
export const directBytes = ref(0)
export const peerHint = ref('')
export const canRetryPeer = ref(false)
let device = ''
let config: Config | undefined
let answer: Answer | undefined
let pc: RTCPeerConnection | undefined
let pipe: RTCDataChannel | undefined
let retryAt = 0
let failures = 0
let generation = 0
let timer = 0
let shutdown: AbortController | undefined
let pending: { resolve: (b: ArrayBuffer) => void; reject: () => void } | undefined

function close(hint = '') {
  generation++
  clearTimeout(timer)
  shutdown?.abort()
  shutdown = undefined
  pending?.reject()
  pending = undefined
  pipe?.close()
  pc?.close()
  pc = pipe = undefined
  route.value = config ? 'relay' : ''
  peerHint.value = hint
  canRetryPeer.value = !!config && !!window.RTCPeerConnection
  retryAt = Date.now() + Math.min(120000, 10000 * 2 ** failures)
  failures = Math.min(4, failures + 1)
}

export function setPeer(id = '', info?: Config, exchange?: Answer) {
  if (device === id && info && config?.stun === info.stun && pc) return
  device = id
  config = info
  answer = exchange
  directBytes.value = 0
  close()
  failures = 0
  retryAt = 0
  void establish()
}

// A manual retry only renegotiates ICE. It never resubmits a user action.
export function retryPeer() {
  if (route.value !== 'relay' || !canRetryPeer.value) return
  retryAt = 0
  void establish()
}

async function establish() {
  if (!config || !answer || pc || document.hidden) return
  if (!window.RTCPeerConnection) {
    peerHint.value = '当前浏览器不支持 WebRTC，已使用中继。'
    return
  }
  if (Date.now() < retryAt || !navigator.onLine) return
  const gen = generation
  const controller = (shutdown = new AbortController())
  let reason = '未能建立直连，已使用中继。'
  const fail = () => {
    if (gen === generation) close(reason)
  }
  route.value = 'connecting'
  peerHint.value = ''
  canRetryPeer.value = false
  timer = window.setTimeout(fail, 11000)
  try {
    const conn = (pc = new RTCPeerConnection({
      iceServers: config.stun ? [{ urls: config.stun }] : [],
    }))
    const dc = conn.createDataChannel('threadline-v1', { ordered: true })
    dc.binaryType = 'arraybuffer'
    dc.onclose = dc.onerror = fail
    conn.onconnectionstatechange = () => {
      if (['disconnected', 'failed', 'closed'].includes(conn.connectionState)) fail()
    }
    let frames: Uint8Array[] = [],
      length = 0
    dc.onmessage = ({ data }) => {
      if (gen !== generation) return
      if (!pipe && (data === 'lan' || data === 'p2p')) {
        clearTimeout(timer)
        pipe = dc
        failures = 0
        reason = '直连已断开，当前使用中继。'
        route.value = data
        return
      }
      if (
        !pending ||
        !(data instanceof ArrayBuffer) ||
        data.byteLength < 2 ||
        data.byteLength > frameSize
      )
        return fail()
      const frame = new Uint8Array(data)
      length += frame.length - 1
      if (length > maximum || frame[0] > 1) return fail()
      frames.push(frame.subarray(1))
      if (!frame[0]) return
      const bytes = new Uint8Array(length)
      let i = 0
      for (const part of frames) {
        bytes.set(part, i)
        i += part.length
      }
      directBytes.value += length
      frames = []
      length = 0
      pending.resolve(bytes.buffer)
      pending = undefined
    }
    await conn.setLocalDescription(await conn.createOffer())
    if (conn.iceGatheringState !== 'complete')
      await new Promise<void>((resolve) => {
        const done = () => {
          clearTimeout(deadline)
          conn.onicegatheringstatechange = null
          resolve()
        }
        const deadline = window.setTimeout(done, 1800)
        conn.onicegatheringstatechange = () => {
          if (conn.iceGatheringState === 'complete') done()
        }
      })
    if (gen !== generation) return
    const offer = conn.localDescription!.sdp
    reason = '直连协商未完成，已使用中继。'
    const sdp = await answer(offer, controller.signal)
    if (gen !== generation) return
    // Only report what the exchanged candidates show. A missing mapping
    // can also mean a public interface, not necessarily a blocked port.
    const mapped = / typ srflx\b/
    reason = !config?.stun
      ? '未找到可直连的本地地址。'
      : mapped.test(offer) && mapped.test(sdp)
        ? '两端已获取地址映射，直连未建立。可检查网络的 UDP 限制。'
        : '未检测到双端地址映射。可检查 STUN 和两端网络。'
    await conn.setRemoteDescription({ type: 'answer', sdp })
  } catch {
    fail()
  }
}

// One bounded request at a time. Parallel requests can still use HTTPS.
export function direct(id: string, op: string, wire: Uint8Array, signal: AbortSignal) {
  if (id !== device || !permitted.has(op) || signal.aborted || wire.length > maximum) return
  if (!pipe) {
    void establish()
    return
  }
  if (pending || pipe.readyState !== 'open') return
  const channel = pipe
  return new Promise<ArrayBuffer>((resolve, reject) => {
    const timeout = window.setTimeout(() => {
      if (pipe === channel) close('直连响应超时，已使用中继。')
    }, 6500)
    // The ordered channel has no per-request IDs. Cancel only the caller,
    // then drain this response before reusing the channel for another RPC.
    const abort = () => reject(Error('aborted'))
    const cleanup = () => {
      clearTimeout(timeout)
      signal.removeEventListener('abort', abort)
    }
    signal.addEventListener('abort', abort, { once: true })
    pending = {
      reject() {
        cleanup()
        reject(Error('direct'))
      },
      resolve(b) {
        cleanup()
        resolve(b)
      },
    }
    try {
      for (let offset = 0; offset < wire.length; offset += frameSize - 1) {
        const part = wire.subarray(offset, offset + frameSize - 1)
        const frame = new Uint8Array(part.length + 1)
        if (offset + part.length === wire.length) frame[0] = 1
        frame.set(part, 1)
        channel.send(frame)
      }
      directBytes.value += wire.length
    } catch {
      close()
    }
  })
}
window.addEventListener('pagehide', () => close())
window.addEventListener('pageshow', (e) => {
  if (e.persisted) retryPeer()
})
window.addEventListener('offline', () => close('网络已断开，恢复后会重新尝试直连。'))
window.addEventListener('online', () => {
  if (pc && !pipe) close()
  failures = 0
  retryAt = 0
  void establish()
})
document.addEventListener('visibilitychange', () => {
  if (!document.hidden) void establish()
})
