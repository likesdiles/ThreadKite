// Exact paths also work when building from a tarball without Git metadata.
import { readFileSync, lstatSync, mkdirSync, copyFileSync, writeFileSync, existsSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { execFileSync } from 'node:child_process'
const [mode, target] = process.argv.slice(2)
if (!['check','source','desktop','menu'].includes(mode)) throw Error('invalid release mode')
const paths = readFileSync('scripts/release-files.txt','utf8').trim().split('\n')
const listed = new Set(paths)
if (listed.size !== paths.length) throw Error('duplicate path')
for (const name of paths) {
  if (/(^|\/)(\.local|node_modules|\.git|\.env[^/]*|private)(\/|$)|\.(apk|p12|jks|keystore|pfx|log|pem|key|threadline|db|sqlite[^/]*)$/i.test(name))
    throw Error('private file class in release list')
  let file = '.'
  for (const part of name.split('/')) {
    if (!part || part === '..' || part === '.' || part.includes('\\')) throw Error('unsafe release path')
    file = join(file, part)
    if (lstatSync(file).isSymbolicLink()) throw Error('symbolic link in release list')
  }
  if (!lstatSync(name).isFile()) throw Error(name)
}
if (mode === 'check') {
  if (existsSync('.git')) {
    const tracked = execFileSync('git',['ls-files','-z','--cached'],{encoding:'utf8'}).split('\0').filter(Boolean)
    if (tracked.length && (tracked.length !== paths.length || tracked.some(p => !listed.has(p)))) throw Error('Review tracked files against scripts/release-files.txt')
  }
  console.log('Verified release list', paths.length)
} else {
  if (!target || resolve(target) === process.cwd()) throw Error('missing staging directory')
  for (const name of paths) {
    const docs = name.startsWith('docs/') && !name.endsWith('open-source-review.md')
    if (mode !== 'source' && !docs && !(mode === 'desktop' && ['LICENSE','README.md','android/release-cert.sha256','CHANGELOG.md'].includes(name))) continue
    const out = join(target, mode === 'menu' ? name.slice(5) : name)
    mkdirSync(dirname(out),{recursive:true})
    if (mode !== 'source' && name.endsWith('.md')) {
      const text = readFileSync(name,'utf8').replace(/\[([^\]]+)\]\((?:\.\.\/)?\.github\/workflows\/release.yml\)/g, '$1（见源码包）')
      writeFileSync(out,mode === 'menu' ? text.replace(/\[([^\]]+)\]\(\.\.\/android\/release-cert.sha256\)/g,'$1（见安装包）') : text)
    } else copyFileSync(name,out)
  }
}
