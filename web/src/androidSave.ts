import { nativeAndroid } from './api'

let port: MessagePort | undefined
let sequence = 0
let saving = false

// Only set from the first device handoff accepted by the paired top-level page.
export function setDocumentPort(value?: MessagePort) {
  port = value
}
export const needsUpgrade = () => nativeAndroid && !port
export const upgradeHelp =
  '请先用已配对的机主浏览器打开本站，在「… → 设备与通知 → 下载安卓客户端」覆盖安装 0.3.3 或更新版，无需卸载。'

export class SaveError extends Error {}
export const saveFailure = (e: unknown) =>
  e instanceof SaveError ? e.message : '文件保存失败，请检查剩余空间后重试。'

// Send exactly one authorized block at a time. No navigation, blob URL or
// bearer token goes to the document provider. The native side owns the picker.
export async function openDocument(name: string, size: number, signal?: AbortSignal) {
  if (!port) throw new SaveError(upgradeHelp)
  const channel = port
  if (saving) throw new SaveError('请先完成当前文件的保存。')
  saving = true
  const id = ++sequence + ':'
  let closed = false
  function close(abort = true) {
    if (closed) return
    saving = false
    closed = true
    channel.onmessage = null
    if (abort) {
      try { channel.postMessage(id + 'abort') } catch { /* host already detached */ }
    }
  }
  function send(command: string, expected: string, timeout = 60000) {
    return new Promise<void>((resolve, reject) => {
      const cancel = () => finish('cancel')
      const timer = window.setTimeout(() => finish('error'), timeout)
      function finish(result: string) {
        clearTimeout(timer)
        signal?.removeEventListener('abort', cancel)
        channel.onmessage = null
        if (result === expected) resolve()
        else reject(new SaveError(result === 'cancel' ? '已取消保存。' : '安卓保存失败，请检查可用空间或更换保存位置。'))
      }
      if (signal?.aborted || closed) return cancel()
      signal?.addEventListener('abort', cancel, { once: true })
      channel.onmessage = ({ data }) => {
        if (typeof data === 'string' && data.startsWith(id)) finish(data.slice(id.length))
      }
      try {
        channel.postMessage(id + command)
      } catch {
        finish('error')
      }
    })
  }
  try {
    await send('open:' + size + ':' + name, '0', 300000)
  } catch (e) {
    close()
    throw e
  }
  return {
    write: (base64: string, end: number) => send('data:' + base64, String(end)),
    async finish() {
      await send('finish', 'done')
      close(false)
    },
    close,
  }
}
