import { execFileSync } from 'node:child_process'
import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'

function include(name, dir) {
  const files = readdirSync(dir).filter((s) =>
    /^(license|licence|copying|notice)([.-].+)?$/i.test(s),
  )
  if (!files.length) throw Error('Missing license for ' + name)
  for (const file of files) {
    console.log('\n--- ' + name + ' / ' + file + ' ---\n')
    console.log(readFileSync(join(dir, file), 'utf8'))
  }
}
const go = (...args) => execFileSync('go', args, { encoding: 'utf8' }).trim()
include('Go', go('env', 'GOROOT'))
const deps = go(
  'list',
  '-tags',
  process.env.THREADKITE_PANEL_NOTICES ? 'webui,desktop,production' : 'webui',
  '-deps',
  '-f',
  '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}{{end}}',
  './cmd/threadline',
)
for (const line of [...new Set(deps.split('\n'))].sort()) {
  if (!line.trim()) continue
  const [id, version, ...path] = line.split(' ')
  include(id + ' ' + version, path.join(' '))
}
for (const name of [
  'vue',
  '@vue/runtime-core',
  '@vue/runtime-dom',
  '@vue/reactivity',
  '@vue/shared',
  '@lucide/vue',
  'dompurify',
  'echarts',
  'zrender',
  'tslib',
  'fflate',
  'highlight.js',
  'libheif-js',
  'pdfjs-dist',
  'katex',
  'markdown-it',
  'markdown-it/node_modules/entities',
  'beautiful-mermaid',
  'entities',
  'elkjs',
  'linkify-it',
  'mdurl',
  'punycode.js',
  'uc.micro',
]) {
  const dir = join('web/node_modules', name)
  const pkg = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8'))
  include(pkg.name + ' ' + pkg.version, dir)
  if (name === 'libheif-js') {
    include('libheif', join(dir, 'libheif'))
    console.log('libheif-js sources and build instructions: https://github.com/catdad-experiments/libheif-js/tree/v' + pkg.version)
  }
  if (name === 'elkjs') console.log('ELK source (EPL-2.0): https://github.com/kieler/elkjs/tree/v' + pkg.version)
}

if (process.env.THREADKITE_PANEL_NOTICES) {
  console.log('Figtree / OFL')
  console.log(readFileSync('web/desktop/public/OFL.txt','utf8'))
}
