import { ref, shallowRef } from 'vue'
import { call, nativeAndroid, transferScope } from './api'
import { needsUpgrade, openDocument, SaveError, upgradeHelp } from './androidSave'
import { route } from './peer'

const MiB = 1024 * 1024
const block = MiB / 2
export function sizeLabel(n: number) {
  if (n < 1024) return Math.round(n) + ' B'
  if (n < MiB) return (n / 1024).toFixed(1) + ' KiB'
  if (n >= 1024 * MiB) return (n / (1024 * MiB)).toFixed(2) + ' GiB'
  return (n / MiB).toFixed(1) + ' MiB'
}

function encode(b: Blob) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result).split(',')[1])
    reader.onerror = reject
    reader.readAsDataURL(b)
  })
}

// Hash a fixed sequence of chunk digests, never a whole file in RAM.
// A reselected file with the same name, length and mtime can have new bytes.
async function digest(b: BufferSource) {
  return new Uint8Array(await crypto.subtle.digest('SHA-256', b))
}
async function identifier(parts: unknown[]) {
  const hash = await digest(new TextEncoder().encode(JSON.stringify(parts)))
  return Array.from(hash, (v) => v.toString(16).padStart(2, '0')).join('')
}
async function fingerprint(file: File, index: number, thread: string, signal: AbortSignal, report: (pct:number)=>void) {
  let last = -1
  const sums = new Uint8Array(32 * Math.ceil(file.size / block))
  for (let at = 0; at < file.size; at += block) {
    if (signal.aborted) throw Error('aborted')
    const pct = Math.floor(at * 100 / file.size)
    if (last !== pct) { report(pct); last = pct }
    sums.set(await digest(await file.slice(at, at + block).arrayBuffer()), 32 * (at / block))
  }
  return (
    'tl.upload.' +
    (await identifier([
      ...transferScope(),
      thread,
      file.name,
      file.size,
      index,
      Array.from(await digest(sums)),
    ]))
  )
}
// Only opaque upload IDs and a hash of the device, context and content.
function checkpointStore() { return nativeAndroid ? localStorage : sessionStorage }
if (nativeAndroid) {
  try {
    for (const key of Object.keys(localStorage).filter(k => /^tl\.upload\.[a-f0-9]{64}$/.test(k))) {
      const time = JSON.parse(localStorage.getItem(key) || '[]')[1]
      if (!(time > Date.now()-900000)) localStorage.removeItem(key)
    }
  } catch { /* Storage may be unavailable */ }
}
const held = new Map<string, [string, number]>()
function checkpoint(key: string, id?: string) {
  const now = Date.now()
  for (const [name, [, time]] of held) {
    if (time <= now - 900000) held.delete(name)
  }
  if (id) held.set(key, [id, now])
  try {
    if (id) checkpointStore().setItem(key, JSON.stringify([id, now]))
    const [value, time] = JSON.parse(checkpointStore().getItem(key) || '[]')
    if (typeof value === 'string' && time > now - 900000) return value
    checkpointStore().removeItem(key)
  } catch {
    /* Private browsing may disable storage. */
  }
  return held.get(key)?.[0]
}
function release(key: string) {
  held.delete(key)
  try {
    checkpointStore().removeItem(key)
  } catch {
    /* unavailable */
  }
}
export async function retry<T>(fn: () => Promise<T>, signal: AbortSignal) {
  for (let attempt = 0; ; attempt++) {
    if (signal.aborted) throw Error('aborted')
    try {
      return await fn()
    } catch (e) {
      if (signal.aborted || attempt >= 3 || /^(403|unavailable)$/.test((e as Error).message))
        throw e
      await new Promise((resolve) => setTimeout(resolve, 350 * 2 ** attempt))
    }
  }
}

// Only the last ten outcomes in this page and context. Never persist file names.
export const recentTransfers = shallowRef<{ name: string; message: string; time: string }[]>([])
function recordTransfer(name: string, message: string) {
  const time = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
  recentTransfers.value = [{ name, message, time }, ...recentTransfers.value.slice(0, 9)]
}
export function useAttachments() {
  const files = shallowRef<File[]>([])
  const progress = ref('')
  let active: AbortController | undefined
  function addFiles(items: FileList | File[]) {
    const next = files.value.slice()
    for (const f of items) {
      if (f.size > 512 * MiB) return '单个文件不能超过 512 MiB。'
      if (
        !f.name ||
        /^[.]/.test(f.name) ||
        /[\\/:\p{Cc}\p{Cf}]/u.test(f.name) ||
        new TextEncoder().encode(f.name).length > 220
      )
        return '请使用普通文件，文件名不能隐藏、过长或包含特殊路径字符。'
      if (!next.includes(f)) next.push(f)
    }
    if (next.length > 8 || next.reduce((n, f) => n + f.size, 0) > 1024 * MiB)
      return '每条消息最多 8 个文件，合计不能超过 1 GiB。'
    files.value = next
    return ''
  }
  function pauseUpload() {
    active?.abort('pause')
  }
  function cancelUpload() {
    active?.abort()
  }
  function clearFiles() {
    cancelUpload()
    files.value = []
  }
  async function upload(thread: string, desktopProject?: string) {
    const scope = desktopProject === undefined ? { thread } : { thread, projectId: desktopProject }
    const controller = new AbortController()
    active = controller
    const items = files.value
    const ids: string[] = []
    const total = items.reduce((n, f) => n + f.size, 0)
    let sent = 0, measured = 0, sample = performance.now(), rate = 0
    const keys: string[] = []
    let renewed = 0
    function renew() {
      ids.forEach((id, i) => checkpoint(keys[i], id))
      renewed = Date.now()
    }
    try {
      for (const source of items) {
        const signal = controller.signal
        if (signal.aborted) throw Error('aborted')
        // Reuse one bounded snapshot for both passes over a document provider.
        // Larger files remain streamed in fixed blocks.
        let f = source
        if (nativeAndroid && source.size > 0 && source.size <= 4 * MiB) {
          progress.value = '正在读取附件 · ' + (ids.length + 1) + '/' + items.length
          f = new File([await source.arrayBuffer()], source.name, {type:source.type, lastModified:source.lastModified})
          if (f.size !== source.size) throw Error('unavailable')
        }
        progress.value = '正在传到电脑 · ' + (ids.length + 1) + '/' + items.length
        const key = await fingerprint(f, ids.length, thread, signal, pct => {
          if (f.size > block) progress.value = '核对文件 ' + (ids.length + 1) + '/' + items.length + ' · ' + pct + '%'
        })
        if (signal.aborted) throw Error('aborted')
        progress.value = '正在传到电脑 · ' + (ids.length + 1) + '/' + items.length
        keys.push(key)
        const meta = { name: f.name, size: f.size, ...scope }
        let id = checkpoint(key)
        const status = () => call<number>('upload.status', { ...meta, id }, signal)
        let offset = 0
        if (id) {
          try {
            offset = await retry(status, signal)
          } catch (error) {
            if ((error as Error).message !== 'unavailable') throw error
            id = undefined
          }
        }
        if (!id) {
          id = await call<string>('upload.begin', meta, signal)
          checkpoint(key, id)
        }
        if (!Number.isSafeInteger(offset) || offset < 0 || offset > f.size) throw Error('offset')
        const completed = ids.slice()
        ids.push(id)
        renew()
        sent += offset
        while (offset < f.size) {
          const slice = f.slice(offset, offset + block)
          const data = await encode(slice)
          const end = offset + slice.size
          let reconcile = false
          const done = await retry(async () => {
            if (reconcile) {
              const server = await status()
              if (server === end) return server
              if (server !== offset) throw Error('unavailable')
            }
            reconcile = true
            try {
              return await call<number>('upload.chunk', { id, ...scope, offset, data, files: completed }, signal)
            } catch (e) {
              // A direct write can land between the status check and its HTTPS retry.
              if ((e as Error).message === 'unavailable' && (await status()) === end) return end
              throw e
            }
          }, signal)
          if (done !== end) throw Error('chunk')
          offset = done
          if (Date.now() - renewed > 30000) renew()
          sent += slice.size
          measured += slice.size
          const now = performance.now()
          if (now - sample >= 750) {
            rate = measured * 1000 / (now - sample)
            sample = now
            measured = 0
          }
          progress.value =
            '已上传 ' +
            Math.floor((100 * sent) / total) +
            '% · ' +
            sizeLabel(sent) +
            ' / ' +
            sizeLabel(total) +
            (rate ? ' · ' + sizeLabel(rate) + '/s · 约 ' + Math.ceil((total-sent)/rate) + ' 秒' : '')
        }
      }
      if (controller.signal.aborted) throw Error()
      // Submission consumes these IDs once. Never replay a prompt on a network error.
      keys.forEach(release)
      if (items.length) recordTransfer(items.map(f => f.name).join('、'), '附件已上传')
      return ids
    } catch {
      recordTransfer(items.map(f => f.name).join('、'), controller.signal.reason === 'pause'
        ? '上传已暂停' : controller.signal.aborted ? '上传已取消' : '上传中断')
      if (!controller.signal.aborted || controller.signal.reason === 'pause') renew()
      if (controller.signal.reason === 'pause')
        throw Error('已暂停上传。15 分钟内再点发送可从断点继续。')
      if (controller.signal.aborted) {
        keys.forEach(release)
        for (const id of ids) void call('upload.cancel', { id, ...scope }).catch(() => {})
        throw Error('已取消上传，文件仍在草稿中。')
      }
      throw Error('上传中断，消息未发送。15 分钟内重试发送可续传原文件。')
    } finally {
      active = undefined
      progress.value = ''
    }
  }
  return { files, progress, upload, pauseUpload, cancelUpload, clearFiles, addFiles }
}

export type Source = { path: string; projectId?: string; thread?: string; turn?: string; id?: string }
type Part = { size: number; stamp: string; data: string }
export function decodePart(s: string) {
  const native = (Uint8Array as typeof Uint8Array & {
    fromBase64?: (s: string) => Uint8Array<ArrayBuffer>
  }).fromBase64
  if (native) return native(s)
  const raw = atob(s)
  const bytes = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i)
  return bytes
}
export const downloadStatus = ref<{
  path: string
  message: string
  active: boolean
  percent?: number
  resume?: Source
  paused?: boolean
}>({ path: '', message: '', active: false })
let download: AbortController | undefined
// Private WebKit windows can deny origin-private storage. Retain at most
// one bounded prefix in this page, without writing it to persistent storage.
let prefix: { key: string; blocks: Blob[]; until: number } | undefined
let expire = 0
// While the picker grant is live, keep the stream open for an in-page pause.
// No second copy of a large file is needed in the WebView's private storage.
let heldDocument: { wait: Promise<void>; resume: () => void } | undefined
export function pauseDownload() {
  if (!download) return
  if (nativeAndroid) {
    if (heldDocument) {
      heldDocument.resume()
      return
    }
    const state = downloadStatus.value
    state.paused = true
    state.message = '已暂停，可在 15 分钟内继续'
    let wake!: () => void
    const wait = new Promise<void>((resolve) => { wake = resolve })
    const timeout = window.setTimeout(stopDownload, 900000)
    heldDocument = { wait, resume() {
      window.clearTimeout(timeout)
      heldDocument = undefined
      state.paused = false
      if (!download?.signal.aborted) state.message = '正在继续下载…'
      wake()
    } }
    return
  }
  downloadStatus.value.message = '正在保存断点…'
  download.abort('pause')
}
export function stopDownload() {
  if (download) recordTransfer(downloadStatus.value.path.split(/[\\/]/).pop() || '文件', '下载已取消')
  download?.abort()
  heldDocument?.resume()
  download = undefined
  prefix = undefined
  window.clearTimeout(expire)
  downloadStatus.value = { path: '', message: '', active: false }
}

export async function saveBlob(file: Blob, name: string) {
  if (!nativeAndroid) {
    const url = URL.createObjectURL(file)
    saveURL(url, name)
    window.setTimeout(() => URL.revokeObjectURL(url), 90000)
    return
  }
  const doc = await openDocument(name, file.size)
  try {
    for (let at = 0; at < file.size; at += block) {
      const end = Math.min(at + block, file.size)
      await doc.write(await encode(file.slice(at, end)), end)
    }
    await doc.finish()
  } finally {
    doc.close()
  }
}

function saveURL(url: string, name: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.append(a)
  a.click()
  a.remove()
}

// Origin-private disk, one writer per download. Only an opaque key and the
// current random filename survive a pause in this tab. Never trust stored size.
async function disk(key: string) {
  const root = await navigator.storage.getDirectory()
  const dir = await root.getDirectoryHandle('threadline-parts', { create: true })
  for await (const name of (
    dir as FileSystemDirectoryHandle & { keys(): AsyncIterable<string> }
  ).keys()) {
    if (/^part-\d+-[\da-f-]+$/.test(name) && Number(name.split('-')[1]) < Date.now() - 86400000)
      await dir.removeEntry(name).catch(() => {})
  }
  const saved = sessionStorage.getItem(key)
  const name =
    saved && /^part-\d+-[\da-f-]+$/.test(saved)
      ? saved
      : 'part-' + Date.now() + '-' + crypto.randomUUID()
  const file = await dir.getFileHandle(name, { create: true })
  const offset = (await file.getFile()).size
  sessionStorage.setItem(key, name)
  const writer = await file.createWritable({ keepExistingData: offset > 0 })
  return { file, writer, offset, remove: () => dir.removeEntry(name).catch(() => {}) }
}

// On-demand previews use the same authorized reads as downloads. Keep the
// source pinned across chunks, including in a separate Antigravity project.
export async function previewBytes(source: Source, limit: number, signal: AbortSignal, progress: (n: number) => void) {
  const scope = JSON.stringify(transferScope())
  let stamp = ''
  let bytes: Uint8Array<ArrayBuffer> | undefined
  let offset = 0
  do {
    const check = () => {
      if (signal.aborted || scope !== JSON.stringify(transferScope())) throw new Error('changed')
    }
    const part = await retry(() => {
      check()
      return call<Part>('file.download', { ...source, offset, stamp }, signal)
    }, signal)
    check()
    if (!Number.isSafeInteger(part.size) || part.size < 1 || !part.stamp) throw new Error('invalid')
    if (part.size > limit) throw new SaveError('预览最大支持 ' + sizeLabel(limit) + '，请下载原文件查看。')
    if (!bytes) {
      stamp = part.stamp
      bytes = new Uint8Array(part.size)
    }
    if (stamp !== part.stamp || bytes.length !== part.size) throw new Error('changed')
    const chunk = decodePart(part.data)
    if (chunk.length !== Math.min(block, bytes.length - offset)) throw new Error('size')
    bytes.set(chunk, offset)
    offset += chunk.length
    progress(Math.round(offset * 100 / bytes.length))
  } while (offset < bytes.length)
  return bytes
}

export async function downloadFile(source: Source) {
  if (download) return
  const controller = (download = new AbortController())
  const { signal } = controller
  const { path } = source
  const name = path.split(/[\\/]/).pop() || 'download'
  downloadStatus.value = { path, message: '准备下载…', active: true }
  let doc: Awaited<ReturnType<typeof openDocument>> | undefined
  let store: Awaited<ReturnType<typeof disk>> | undefined
  let key = ''
  let interrupted = false
  let diskFull = false
  let buffers: Blob[] = []
  try {
    if (needsUpgrade()) throw new SaveError(upgradeHelp)
    // A paused transfer can outlive the current sidebar selection. Keep
    // its original project for reads, retries and the resume button.
    const [device, selected] = transferScope()
    source = { ...source, projectId: source.projectId ?? selected }
    const scope = [device, source.projectId]
    const read = (offset: number, stamp: string) =>
      retry(() => {
        if (transferScope()[0] !== device) throw new SaveError('设备已切换，请重新下载。')
        return call<Part>('file.download', { ...source, offset, stamp }, signal)
      }, signal)
    const first = await read(0, '').catch((error) => {
      if (!signal.aborted && source.id && /^(temporary-denial|unavailable)$/.test(error?.message)) {
        throw new SaveError('无法读取原文件。请让 Codex 在当前会话的工作目录内重新生成文件并发送下载链接。')
      }
      throw error
    })
    const { stamp, size } = first
    if (signal.aborted) return
    if (size > 2048 * MiB) {
      downloadStatus.value.message = '文件超过 2 GiB 下载上限。'
      return
    }
    if (!stamp || !Number.isSafeInteger(size) || size < 0) throw Error()
    if (nativeAndroid) {
      downloadStatus.value.message = '请选择保存位置…'
      doc = await openDocument(name, size, signal)
    } else {
      key = 'tl.part.' + (await identifier([...scope, source, stamp, size]))
      if (size > block) store = await disk(key).catch((e) => {
        if (e?.name === 'QuotaExceededError' && size > 64 * MiB) throw e
        return undefined
      })
    }
    if (signal.aborted) return
    if (!doc && !store && size > 64 * MiB) {
      downloadStatus.value.message =
        '大文件需要浏览器本地文件存储。请用新版 Chrome 或 Safari，检查可用空间。'
      return
    }
    if (!store && prefix?.key === key && prefix.until > Date.now()) buffers = prefix.blocks
    prefix = undefined
    let offset = store?.offset ?? buffers.reduce((n, b) => n + b.size, 0)
    if (store) {
      if (offset >= size || offset % block) {
        offset = 0
        await store.writer.truncate(0)
      }
      await store.writer.seek(offset)
      if (offset) downloadStatus.value.message = '继续下载 · ' + sizeLabel(offset)
    }
    // Overlap two 512 KiB reads on a slow relay. Always commit in order,
    // and return to one in-flight read as soon as the direct pipe is ready.
    const ahead = new Map<number, Promise<Part | undefined>>()
    let last = performance.now(), lastOffset = offset, rate = ''
    do {
      if (heldDocument) await heldDocument.wait
      if (signal.aborted) return
      const current = offset ? ahead.get(offset) || read(offset, stamp) : first
      ahead.delete(offset)
      if (route.value === 'relay' && offset + block < size) {
        ahead.set(offset + block, read(offset + block, stamp).catch(() => undefined))
      }
      const part = await current
      if (signal.aborted) return
      if (!part || part.stamp !== stamp || part.size !== size) throw Error()
      const length = Math.min(block, size - offset)
      if (doc) {
        // The native ACK includes the byte count after decoding and writing.
        if (length) await doc.write(part.data, offset + length)
        else if (part.data) throw Error()
      } else {
        const bytes = decodePart(part.data)
        if (bytes.length !== length) throw Error()
        if (store) await store.writer.write(bytes)
        else buffers.push(new Blob([bytes]))
      }
      if (signal.aborted) return
      offset += length
      const now = performance.now()
      if (now - last >= 800) {
        rate = ' · ' + sizeLabel(((offset - lastOffset) * 1000) / (now - last)) + '/s'
        last = now
        lastOffset = offset
      }
      const percent = Math.floor((100 * offset) / Math.max(1, size))
      downloadStatus.value.percent = percent
      if (!heldDocument) downloadStatus.value.message = '下载中 ' + percent + '% · ' + sizeLabel(size) + rate
    } while (offset < size)
    if (doc) {
      if (heldDocument) await heldDocument.wait
      if (signal.aborted) return
      await doc.finish()
      if (download === controller) downloadStatus.value.message = '已保存 · ' + sizeLabel(size)
      return
    }
    if (store) await store.writer.close()
    const file = store
      ? await store.file.getFile()
      : new Blob(buffers, { type: 'application/octet-stream' })
    if (signal.aborted) return
    if (file.size !== size) throw Error('size')
    const url = URL.createObjectURL(file)
    saveURL(url, name)
    const finished = store
    store = undefined
    try {
      if (finished) sessionStorage.removeItem(key)
    } catch { /* storage settings may have changed */ }
    window.setTimeout(() => {
      URL.revokeObjectURL(url)
      void finished?.remove()
    }, 60000)
    downloadStatus.value.message = '已交给浏览器保存 · ' + sizeLabel(size)
  } catch (error) {
    if (nativeAndroid || error instanceof SaveError) {
      if (download === controller)
        downloadStatus.value.message = error instanceof SaveError
          ? error.message : '下载失败，请核对文件位置、权限和网络后重试。'
      controller.abort()
      return
    }
    interrupted = !signal.aborted
    if (interrupted) controller.abort('failed')
    diskFull = (error as Error)?.name === 'QuotaExceededError'
    if (interrupted && download === controller)
      downloadStatus.value.message =
        diskFull ? '浏览器存储空间不足，请清理后重试。' : store || buffers.length
          ? '下载中断。再次点击下载可续传，文件已改变时会重新开始。'
          : '下载失败，请核对文件位置、权限、可用空间和网络。'
  } finally {
    doc?.close()
    if (store) {
      // Commit the verified prefix, including on a manual pause.
      await store.writer.close().catch((error) => {
        if (error?.name === 'QuotaExceededError') diskFull = true
      })
    }
    if (download === controller) {
      heldDocument?.resume()
      if (
        !store &&
        buffers.length &&
        buffers.every((b) => b.size === block) &&
        (signal.reason === 'pause' || interrupted)
      ) {
        prefix = { key, blocks: buffers, until: Date.now() + 900000 }
        window.clearTimeout(expire)
        expire = window.setTimeout(() => {
          prefix = undefined
        }, 900000)
      }
      if (signal.reason === 'pause') {
        downloadStatus.value.message = '已暂停' +
          (downloadStatus.value.percent ? ' · ' + downloadStatus.value.percent + '%' : '')
      }
      if (diskFull) downloadStatus.value.message = '浏览器存储空间不足，请清理后重试。'
      if (interrupted || signal.reason === 'pause') downloadStatus.value.resume = { ...source }
      download = undefined
      downloadStatus.value.active = false
      recordTransfer(path.split(/[\\/]/).pop() || '文件', downloadStatus.value.message)
    }
  }
}
