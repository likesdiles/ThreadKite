import { draftCipher } from './api'

// Store a single opt-in encrypted snapshot per conversation. Opening a draft
// never attaches files automatically, even after an ambiguous send.
const age = 15 * 60 * 1000
const limit = 16 * 1024 * 1024
const encoder = new TextEncoder()
type Part = { iv: Uint8Array<ArrayBuffer>; bytes: ArrayBuffer }
type Snapshot = { expires: number; parts: Part[] }
async function row(scope: string, update?: Snapshot | null): Promise<Snapshot | undefined> {
  const key = await crypto.subtle.digest('SHA-256', encoder.encode(scope))
  const db = await new Promise<IDBDatabase>((resolve, reject) => {
    const open = indexedDB.open('tk-local-files', 1)
    open.onupgradeneeded = () => open.result.createObjectStore('drafts').createIndex('expires', 'expires')
    open.onerror = () => reject(open.error)
    open.onsuccess = () => resolve(open.result)
  })
  try {
    return await new Promise<Snapshot | undefined>((resolve, reject) => {
      const tx = db.transaction('drafts','readwrite')
      const table = tx.objectStore('drafts')
      const old = table.index('expires').openKeyCursor(IDBKeyRange.upperBound(Date.now()))
      old.onsuccess = () => {
        const cursor = old.result
        if (cursor) { table.delete(cursor.primaryKey); cursor.continue() }
        else if (update === null) table.delete(key)
        else if (update) table.put(update, key)
      }
      const get = update === undefined ? table.get(key) : undefined
      tx.oncomplete = () => resolve(get?.result?.expires > Date.now() ? get?.result : undefined)
      tx.onabort = () => reject(tx.error)
    })
  } finally { db.close() }
}
export async function saveDraft(scope: string, files: File[]) {
  if (!files.length || files.length > 8 || files.reduce((n,f) => n + f.size,0) > limit)
    throw Error('limit')
  const key = await draftCipher(scope)
  const snapshot: Snapshot = {expires: Date.now()+age, parts: []}
  for (const file of files) {
    const iv = crypto.getRandomValues(new Uint8Array(12))
    const meta = JSON.stringify([file.name, file.type, file.lastModified]) + '\n'
    const additionalData = encoder.encode([snapshot.expires,files.length,snapshot.parts.length].join('/'))
    const bytes = await crypto.subtle.encrypt({name:'AES-GCM',iv,additionalData},key,await new Blob([meta,file]).arrayBuffer())
    snapshot.parts.push({iv,bytes})
  }
  await row(scope,snapshot)
  window.setTimeout(() => { void row(scope).catch(() => {}) }, age+1000)
}
export async function hasDraftFiles(scope: string) { return !!await row(scope) }
export async function deleteDraft(scope: string) { await row(scope,null) }
export async function readDraft(scope: string) {
  const snapshot = await row(scope)
  if (!snapshot || snapshot.parts.length > 8) return []
  const key = await draftCipher(scope)
  const files: File[] = []
  for (const {iv,bytes} of snapshot.parts) {
    const additionalData = encoder.encode([snapshot.expires,snapshot.parts.length,files.length].join('/'))
    const raw = new Uint8Array(await crypto.subtle.decrypt({name:'AES-GCM',iv,additionalData},key,bytes))
    const end = raw.indexOf(10)
    const [name,type,lastModified] = JSON.parse(new TextDecoder().decode(raw.subarray(0,end)))
    files.push(new File([raw.subarray(end+1)],name,{type,lastModified}))
  }
  return files
}
