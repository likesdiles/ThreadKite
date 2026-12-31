// Keep at most one layout engine alive, even when opening a long thread.
let worker: Worker | undefined
let idle: number | undefined
let tail = Promise.resolve()

function release() {
  worker?.terminate()
  worker = undefined
}

export function renderDiagram(raw: string, dark: boolean, signal: AbortSignal): Promise<string> {
  if (raw.length > 24000) return Promise.resolve('')
  const text = raw.replace(/^\s*%%.*$/gm, '').trim()
  if (
    text.split(/[\n;]/).length > 300 ||
    !/^(?:(?:graph|flowchart)\s+(?:TD|TB|LR|RL|BT)|sequenceDiagram|stateDiagram(?:-v2)?|classDiagram|erDiagram|pie|timeline|mindmap|gantt|xychart(?:-beta)?)\b/i.test(
      text,
    ) ||
    /<\s*\/?\s*(?:script|iframe|image|img|a|foreignObject|style)\b|(?:^|[;\n])\s*click\s|@import|url\s*\(/i.test(
      text,
    )
  )
    return Promise.resolve('')
  const job = tail
    .then(() => {
      if (signal.aborted) return ''
      window.clearTimeout(idle)
      return new Promise<string>((resolve) => {
        const active = (worker ??= new Worker(new URL('./diagram.worker.ts', import.meta.url), {
          type: 'module',
        }))
        const timeout = window.setTimeout(fail, 12000)
        function fail() {
          release()
          finish('')
        }
        function finish(svg: string) {
          window.clearTimeout(timeout)
          signal.removeEventListener('abort', fail)
          active.onmessage = active.onerror = null
          idle = window.setTimeout(release, 3000)
          resolve(svg)
        }
        signal.addEventListener('abort', fail, { once: true })
        active.onerror = fail
        active.onmessage = (event) => finish(event.data)
        active.postMessage({ text, dark })
      })
    })
    .catch(() => '')
  tail = job.then(() => {})
  return job
}
