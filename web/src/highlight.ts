let worker: Worker | undefined
let queue = Promise.resolve('')
let idle = 0
function release() {
  worker?.terminate()
  worker = undefined
}
export function highlight(text: string, language: string, signal: AbortSignal) {
  if (text.length > 64000 || !language || /^(txt|text|代码|plaintext)$/.test(language))
    return Promise.resolve('')
  queue = queue
    .then(
      () =>
        new Promise<string>((resolve) => {
          if (signal.aborted) return resolve('')
          window.clearTimeout(idle)
          const job = (worker ??= new Worker(new URL('./highlight.worker.ts', import.meta.url), {
            type: 'module',
          }))
          const timer = window.setTimeout(fail, 3500)
          function fail() {
            release()
            finish('')
          }
          function finish(value: string) {
            clearTimeout(timer)
            job.onmessage = job.onerror = null
            idle = window.setTimeout(release, 8000)
            resolve(value)
          }
          job.onmessage = (e) => finish(e.data)
          job.onerror = fail
          job.postMessage({ text, language })
        }),
    )
    .catch(() => '')
  return queue
}
