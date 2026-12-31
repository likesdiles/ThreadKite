import { direct, setPeer } from './peer'
export class CodexRejection extends Error {}
export interface Device {
  id: string
  name: string
  user: string
  role: 'owner' | 'reader' | 'operator'
  member: string
  issued: number
}
export let imageChunks = false
export function isDesktopReference(id: string) {
  return /^ag-[0-9a-f]{32}$/.test(id)
}
export interface DesktopThread {
  kind?: 'create' | 'waiting' | 'independent' | 'workspace'
  updatedAt?: number
  state?: string
  reference: string
  thread: string
  projectId: string
  name: string
}
export interface Home {
  antigravity?: DesktopThread[]
  imageChunks?: boolean
  peer?: { stun: string }
  android?: string
  syncProjects?: boolean
  projects?: { id: string; name: string; ownerOnly?: boolean; projectless?: boolean; terminal?: boolean }[]
  projectId?: string
  device: Device
  host: string
  thread: string
  lab: boolean
  shared: boolean
  project: boolean
  control: boolean
  push: string
  public: boolean
  terminal: boolean
  folder: string
}
export interface Summary {
  outcome?: string
  external?: boolean
  projectId?: string
  id: string
  name: string
  updatedAt: number
  pending?: number
  questions?: number
  joined?: boolean
  status: { type: string }
}
export type Speed = 'fast' | 'standard' | 'other'
export interface Model {
  supportsFast?: boolean
  isDefault?: boolean
  defaultSpeed?: Speed
  model: string
  displayName: string
  supportedReasoningEfforts: { reasoningEffort: string }[]
}
const codec = new TextEncoder()
const valid = /^[a-f0-9]{32}\.[a-f0-9]{64}$/
const storage = 'tl.device'
// A paired native WebView receives its token through an origin-targeted
// WebMessage. It must never persist that token in web storage or a URL.
export const nativeAndroid = navigator.userAgent.includes('ThreadlineAndroid/')
let token = nativeAndroid ? '' : localStorage.getItem(storage) || ''
export function currentBrowserDevice(id: string) {
  return token.startsWith(id + '.') && localStorage.getItem(storage) === token
}
export function unlockAndroid(data: unknown) {
  if (!nativeAndroid || token || typeof data !== 'string' || !data.startsWith('tl.device:'))
    return false
  const value = data.slice(10)
  if (!valid.test(value)) return false
  token = value
  return true
}
let projectId = ''
// Separate, non-exportable key for explicitly saved local attachment drafts.
export async function draftCipher(scope: string) {
  if (!valid.test(token)) throw Error('unpaired')
  const material = await crypto.subtle.importKey('raw', codec.encode(token.split('.')[1]), 'HKDF', false, ['deriveKey'])
  return crypto.subtle.deriveKey(
    { name: 'HKDF', hash: 'SHA-256', salt: codec.encode('ThreadKite.local.files.v1'), info: codec.encode(scope) },
    material, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt'],
  )
}
export const transferScope = () => [token.split('.')[0], projectId]
export function selectProject(id: string, overview = false) {
  projectId = id
  history.replaceState(null, '', id && !overview ? '/?project=' + encodeURIComponent(id) : '/')
}
let invitation = location.hash.slice(1)
if (location.hash) history.replaceState(null, '', location.pathname + location.search)
export const linked = () => valid.test(token) || !!invitation
export const paired = () => valid.test(token) && !invitation
export const canResumePairing = () =>
  !nativeAndroid && !!invitation && valid.test(token) && localStorage.getItem(storage) === token
export function forget() {
  imageChunks = false
  setPeer()
  if (localStorage.getItem(storage) === token) localStorage.removeItem(storage)
  invitation = token = ''
  projectId = ''
}
export async function connect(input = '') {
  if (!crypto.subtle) throw Error('请使用可信 HTTPS 地址打开。')
  if (nativeAndroid) invitation = input = ''
  if (input) {
    const u = new URL(input.trim(), location.origin)
    if (u.origin !== location.origin) throw Error('请在邀请链接对应的站点配对。')
    if (!u.hash) throw Error('请输入完整配对链接。')
    invitation = u.hash.slice(1)
  }
  if (invitation && !valid.test(invitation)) throw Error('请输入完整配对链接。')
  if (invitation && (!valid.test(token) || token.split('.')[0] !== invitation.split('.')[0])) {
    const name = /iPhone|iPad/.test(navigator.userAgent)
      ? 'iOS 浏览器'
      : /Android/.test(navigator.userAgent)
        ? 'Android 浏览器'
        : '桌面浏览器'
    const result = await call<{ token: string }>('claim', { name }, undefined, invitation)
    if (!valid.test(result.token)) throw Error('无效配对信息')
    token = result.token
    localStorage.setItem(storage, token)
  }
  const query = new URLSearchParams(location.search)
  projectId = invitation || input ? '' : query.get('project') || ''
  invitation = ''
  const thread = query.get('thread') || ''
  const home = await call<Home>('home', { thread: isDesktopReference(thread) ? '' : thread })
  imageChunks = home.imageChunks === true
  projectId = home.projectId || ''
  const enrolled = token
  setPeer(home.device.id, home.peer, (input, signal) =>
    call<string>('peer.offer', { input }, signal, enrolled),
  )
  return home
}
export async function call<T = unknown>(
  op: string,
  body: object = {},
  signal?: AbortSignal,
  credential = token,
  fixed?: object,
): Promise<T> {
  if (!valid.test(credential)) throw Error('403')
  // Capture the tab's selection before any async work, including key import.
  // The sidebar and the desktop conversation picker carry their own project selection.
  const explicitProject =
    ['claim', 'overview', 'list'].includes(op) || op.startsWith('antigravity.') ||
    ((op.startsWith('upload.') || op === 'files.search' || op === 'file.download') && 'projectId' in body) ||
    (op === 'operation.receipt' && 'projectId' in body)
  const selected = fixed ?? (projectId && !explicitProject ? { ...body, projectId } : body)
  const [id, secret] = credential.split('.')
  const key = await crypto.subtle.importKey(
    'raw',
    Uint8Array.from(secret.match(/../g)!, (h) => parseInt(h, 16)),
    'AES-GCM',
    false,
    ['encrypt', 'decrypt'],
  )
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const encoded = codec.encode(
    JSON.stringify({ op, at: Math.floor(Date.now() / 1000), body: selected }),
  )
  const sealed = await crypto.subtle.encrypt(
    { name: 'AES-GCM', iv, additionalData: codec.encode('tl1:request:' + id) },
    key,
    encoded,
  )
  const wire = new Uint8Array(12 + sealed.byteLength)
  wire.set(iv)
  wire.set(new Uint8Array(sealed), 12)
  // Some Android browsers can pair but lack AbortSignal.any for the first poll.
  const controller = new AbortController()
  const cancel = () => controller.abort()
  if (signal?.aborted) cancel()
  else signal?.addEventListener('abort', cancel, { once: true })
  const timer = window.setTimeout(
    cancel,
    op === 'image' || op === 'image.chunk' || op === 'android.download' || op === 'file.download' || op === 'upload.chunk'
      ? 90000
      : 20000,
  )
  let response: ArrayBuffer
  try {
    const peer = !fixed && direct(id, op, wire, controller.signal)
    if (peer) {
      try {
        response = await peer
      } catch (e) {
        // Generate a fresh nonce for read retries. Uploads reconcile the
        // acknowledged offset before resending, never repeat a write here.
        if (controller.signal.aborted || op === 'upload.chunk' || op === 'preview.asset') throw e
        return call<T>(op, body, signal, credential, selected)
      }
    } else {
      if (op === 'preview.asset') throw Error('relay')
      const res = await fetch('/api/link/' + id, {
        method: 'POST',
        body: wire,
        headers: { 'Content-Type': 'application/octet-stream' },
        signal: controller.signal,
        cache: 'no-store',
        redirect: 'error',
        credentials: 'omit',
      })
      if (res.status === 403) {
        // A claim concerns the invitation ID. Even a confirmed revocation
        // of that ID says nothing about a previously paired device.
        if (op === 'claim') throw Error('邀请无法使用，请检查系统时间或向电脑申请新邀请。')
        if (res.headers.get('X-ThreadKite-Pairing') !== 'revoked') throw Error('temporary-denial')
      }
      if (!res.ok) throw Error(String(res.status))
      response = await res.arrayBuffer()
    }
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', cancel)
  }
  const payload = new Uint8Array(response)
  const nonce = Array.from(iv, (v) => v.toString(16).padStart(2, '0')).join('')
  const plain = await crypto.subtle.decrypt(
    {
      name: 'AES-GCM',
      iv: payload.slice(0, 12),
      additionalData: codec.encode('tl1:response:' + id + ':' + nonce),
    },
    key,
    payload.slice(12),
  )
  const result = JSON.parse(new TextDecoder().decode(plain))
  if (result.error === 'codex_rejected' && typeof result.detail === 'string')
    throw new CodexRejection(result.detail)
  if (result.error) throw Error(result.error)
  return result.value
}
