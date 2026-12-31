import { call, imageChunks, transferScope } from './api'
import { decodePart, previewBytes, retry, type Source } from './transfers'
import { media, previewType } from './artifacts'

export interface Picture {
  file?: Source
  toolIndex?: number
  inputIndex?: number
  name: string
  path?: string
  turn?: string
  id?: string
}

export function isImageFile(path: string) {
  return /\.(?:png|jpe?g|webp|gif)$/i.test(path)
}

// Decode Markdown destinations once. Never turn remote URLs, raw HTML or
// embedded data into fetches. The agent checks the actual project boundary.
export function localPath(raw?: string | null) {
  if (!raw) return
  try {
    const path = decodeURIComponent(raw.split(/[?#]/, 1)[0])
      .replace(/^sandbox:(?=\/)|^file:\/\/(?=\/)/i, '')
      .replace(/\\/g, '/')
      .replace(/^\/(?=[a-z]:\/)/i, '')
    if (
      /^(?:\/\/|\/[a-z]:|[a-z]:\/\/)/i.test(path) ||
      /[:\x00-\x1f\x7f]/.test(path.replace(/^[a-z]:(?=\/)/i, '')) ||
      path.split('/').includes('..')
    )
      return
    if (path && !path.endsWith('/')) return path.replace(/^\.\//, '')
  } catch {
    return
  }
}
export function imagePath(raw?: string | null) {
  const path = localPath(raw)
  if (path && isImageFile(path)) return path
}

export const issues: Record<string, string> = {
  unreadable: '电脑无法读取这张图片。文件可能已移走或删除。',
  restricted: '图片位于受保护的位置或当前项目之外。',
  record: '无法核实这张截图的原始记录。请刷新会话后再试。',
  changed: '图片已被修改或传输已过期，请重新打开。',
  busy: '电脑正在传输多张原图，请稍后重试。',
  size: '图片超过 12 MiB 或预览像素上限，请缩小后再查看。',
  format: '图片损坏或格式不受支持。可查看 PNG、JPEG、WebP 和 GIF。',
}

const block = 512 * 1024
const maxImage = 12 * 1024 * 1024
type Response = {
  mime: string
  data: string
  issue?: string
  stamp?: string
  size?: number
  offset?: number
}
function source(thread: string, picture: Picture) {
  const { path, turn, id, inputIndex, toolIndex } = picture
  return { thread, path, turn, id, inputIndex, toolIndex }
}

async function request(op: string, body: object, signal: AbortSignal) {
  const load = () => call<Response>(op, body, signal)
  const response = await (op === 'image.chunk' ? retry(load, signal) : load()).catch((error) => {
    if (signal.aborted) throw error
    const reason = error instanceof Error ? error.message : ''
    if (reason === '403') throw Error('当前设备无权查看这张图片，请检查配对和权限。')
    if (reason === 'unavailable') throw Error(issues.record)
    throw Error('图片传输中断，请检查电脑连接后重试。')
  })
  if (signal.aborted) throw Error('aborted')
  if (response.issue) throw Error(issues[response.issue] || issues.unreadable)
  if (
    !['image/png', 'image/jpeg', 'image/webp', 'image/gif'].includes(response.mime) ||
    !response.data ||
    response.data.length > 4 * Math.ceil((op === 'image.chunk' ? block : maxImage) / 3)
  )
    throw Error(issues.format)
  return response
}

// Only the current viewer owns these parts. Keep binary Blobs instead of
// building a second, large Base64 data URL on a mobile JS heap.
export async function originalPicture(
  thread: string,
  picture: Picture,
  signal: AbortSignal,
  progress: (percent: number) => void,
) {
  if (picture.file) {
    const ext = previewType(picture.file.path)
    const mime = media[ext] || (/^hei[cf]$/.test(ext) ? 'image/' + ext : '')
    if (!mime.startsWith('image/')) throw Error(issues.format)
    const bytes = await previewBytes(picture.file, (ext === 'svg' ? 2 : 12) << 20, signal, progress)
    return new Blob([bytes], { type: mime })
  }
  const body = source(thread, picture)
  if (!imageChunks) {
    const image = await request('image', body, signal)
    return new Blob([decodePart(image.data)], { type: image.mime })
  }
  const scope = JSON.stringify(transferScope())
  const parts: Blob[] = []
  let stamp = '',
    mime = '',
    size = 0,
    offset = 0
  try {
    do {
      if (signal.aborted || JSON.stringify(transferScope()) !== scope) throw Error(issues.changed)
      const image = await request('image.chunk', { ...body, offset, stamp }, signal)
      if (offset === 0) {
        stamp = image.stamp || ''
        size = image.size || 0
        mime = image.mime
        if (!Number.isSafeInteger(size) || size <= 0 || size > maxImage || !stamp)
          throw Error(issues.size)
      }
      if (
        (image.offset ?? 0) !== offset ||
        image.size !== size ||
        image.stamp !== stamp ||
        mime !== image.mime
      )
        throw Error(issues.changed)
      const part = new Blob([decodePart(image.data)])
      if (part.size !== Math.min(block, size - offset)) throw Error(issues.changed)
      parts.push(part)
      offset += part.size
      progress(Math.floor((100 * offset) / size))
    } while (offset < size)
    return new Blob(parts, { type: mime })
  } finally {
    if (stamp.startsWith('m-') && JSON.stringify(transferScope()) === scope)
      void call('image.release', { ...body, stamp }).catch(() => {})
  }
}

let active = 0
const pending = new Set<() => void>()
async function fetchPreview(thread: string, picture: Picture, signal: AbortSignal) {
  if (active >= 2) {
    await new Promise<void>((resolve) => {
      const wake = () => {
        pending.delete(wake)
        signal.removeEventListener('abort', wake)
        resolve()
      }
      pending.add(wake)
      signal.addEventListener('abort', wake, { once: true })
    })
  }
  if (signal.aborted) return
  active++
  try {
    if (picture.file) return await originalPicture(thread, picture, signal, () => {})
    const image = await request('image', { ...source(thread, picture), thumbnail: true }, signal)
    return new Blob([decodePart(image.data)], { type: image.mime })
  } finally {
    active--
    pending.values().next().value?.()
  }
}

// A preview is shared only by visible consumers of the same authorized
// record. The last observer frees the URL, removes the key and cancels I/O.
interface Preview {
  users: number
  controller: AbortController
  ready: Promise<string | undefined>
  url?: string
}
const previews = new Map<string, Preview>()
export function previewPicture(thread: string, picture: Picture, signal: AbortSignal) {
  if (signal.aborted) return Promise.resolve(undefined)
  const key = JSON.stringify([transferScope(), source(thread, picture), picture.file])
  let entry = previews.get(key)
  if (!entry) {
    const controller = new AbortController()
    const created: Preview = {
      users: 0,
      controller,
      ready: fetchPreview(thread, picture, controller.signal).then(async (blob) => {
        if (!blob || controller.signal.aborted) return
        const url = await pictureURL(blob, controller.signal)
        if (controller.signal.aborted) {
          URL.revokeObjectURL(url)
          return
        }
        return (created.url = url)
      }),
    }
    previews.set(key, created)
    entry = created
  }
  const held = entry
  held.users++
  signal.addEventListener(
    'abort',
    () => {
      if (--held.users === 0) {
        previews.delete(key)
        held.controller.abort()
        if (held.url) URL.revokeObjectURL(held.url)
      }
    },
    { once: true },
  )
  return held.ready
}

// Keep the original bytes for saving. SVG documents must not inherit the
// paired origin, and HEIF is decoded in a short-lived worker off the UI thread.
export async function pictureURL(blob: Blob, signal: AbortSignal): Promise<string> {
  if (blob.type === 'image/svg+xml')
    return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(await blob.text())
  if (!/^image\/hei[cf]$/.test(blob.type)) return URL.createObjectURL(blob)
  const bytes = new Uint8Array(await blob.arrayBuffer())
  signal.throwIfAborted()
  const decoder = new Worker(new URL('./heif.worker.ts', import.meta.url), { type: 'module' })
  let timer = 0
  let fail: () => void
  const pixels = await new Promise<ImageData>((resolve, reject) => {
    fail = () => reject(Error('此设备无法预览该图片，请下载原件。'))
    timer = window.setTimeout(fail, 15000)
    signal.addEventListener('abort', fail, { once: true })
    decoder.onmessage = ({ data }) => (data ? resolve(data) : fail())
    decoder.onerror = fail
    decoder.postMessage(bytes, [bytes.buffer])
  }).finally(() => {
    window.clearTimeout(timer)
    signal.removeEventListener('abort', fail)
    decoder.terminate()
  })
  signal.throwIfAborted()
  const canvas = document.createElement('canvas')
  canvas.width = pixels.width
  canvas.height = pixels.height
  canvas.getContext('2d')!.putImageData(pixels, 0, 0)
  const png = await new Promise<Blob>((resolve, reject) =>
    canvas.toBlob((b) => (b ? resolve(b) : reject(Error(issues.format)))),
  )
  signal.throwIfAborted()
  return URL.createObjectURL(png)
}
