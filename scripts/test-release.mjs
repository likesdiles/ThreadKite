// Exercise both the Git checkout and an unpacked source distribution.
import { strict as assert } from 'node:assert'
import { execFileSync, spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { tmpdir } from 'node:os'

const run = (cwd, ...args) => execFileSync(args[0], args.slice(1), { cwd, encoding: 'utf8' })
const list = 'scripts/release-tree.mjs'
run('.', 'node', list, 'check')
const root = mkdtempSync(join(tmpdir(), 'tk-dist-'))
try {
  run('.', 'node', list, 'source', root)
  const samples = ['android/src/local-review.jks', 'docs/local-review.p12', 'scripts/local-review.log', 'docs/random.txt']
  for (const name of samples) writeFileSync(join(root, name), 'canary')
  symlinkSync('local-review.p12', join(root, 'docs', 'link.md'))
  run(root, 'sh', 'scripts/source.sh')
  const files = run(root, 'tar', '-tzf', '.local/packages/threadkite-source.tar.gz')
    .split('\n').filter(f => f && !f.endsWith('/')).map(f => f.replace(/^threadline\//, '')).sort()
  const manifest = readFileSync('scripts/release-files.txt','utf8').trim().split('\n').sort()
  assert.deepEqual(files, manifest)
  for (const mode of ['menu','desktop']) {
    const out = join(root, mode)
    run(root, 'node', list, mode, out)
    const names = readdirSync(out, {recursive:true})
    assert(!names.some(name => /local-review|random\.txt|link\.md/.test(name)))
    if (mode === 'desktop') {
      for (const name of ['README.md', 'README.en.md']) {
        const readme = readFileSync(join(out, name), 'utf8')
        const other = name === 'README.md' ? 'README.en.md' : 'README.md'
        assert(readme.includes('](' + other + ')'), name + ' must link to its bundled translation')
        for (const [,image] of readme.matchAll(/\b(?:src|srcset)="([^"]+)"/g)) {
          assert(existsSync(join(out, image)), name + ' missing ' + image)
        }
      }
    }
    for (const name of names.filter(f => f.endsWith('.md'))) {
      const doc = join(out, name)
      const content = readFileSync(doc,'utf8')
      for (const [,target] of content.matchAll(/\]\(([^)\s#]+)(?:#[^)]*)?\)/g)) {
        if (/^[a-z]+:/i.test(target)) continue
        assert(existsSync(resolve(dirname(doc), target)), name + ' missing ' + target)
      }
    }
  }
  const reject = (cmd, args) => assert.notEqual(spawnSync(cmd, args, {
    cwd: root, env: { ...process.env, THREADKITE_REQUIRE_APK:'1', THREADKITE_DEV_APK:'0' }
  }).status, 0)
  writeFileSync(join(root,'scripts/release-files.txt'), manifest.concat('docs/link.md').join('\n'))
  reject('node',[list,'check'])
  writeFileSync(join(root,'scripts/release-files.txt'), manifest.concat('docs/local-review.p12').join('\n'))
  reject('node',[list,'check'])
  mkdirSync(join(root,'.local/packages'),{recursive:true})
  writeFileSync(join(root,'.local/packages/ThreadKite-android.apk'),'stale')
  reject('sh',['scripts/android-package.sh'])
  reject('node',['scripts/check-release-version.mjs','android/src/main/AndroidManifest.xml'])
  console.log('Verified exact source archive, canaries, bundled links, stale APK and version guard')
} finally {
  rmSync(root, {recursive:true,force:true})
}
