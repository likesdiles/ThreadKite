import { readFileSync } from 'node:fs'
import { createHash } from 'node:crypto'
import { join } from 'node:path'
const read = path => readFileSync(path,'utf8').trim()
const repo = process.env.GITHUB_REPOSITORY
const version = read('internal/buildinfo/VERSION')
const android = read('android/src/main/AndroidManifest.xml').match(/android:versionName="([\d.]+)"/)?.[1]
if (!/^[\w.-]+\/[\w.-]+$/.test(repo) || !android || process.env.GITHUB_REF_NAME !== 'v'+version)
  throw Error('release context mismatch')
const heading = '## '+version+' · Android '+android
const changes = read('CHANGELOG.md').split(heading+'\n')[1]?.split('\n## ')[0].trim()
if (!changes) throw Error('Missing release notes')
const apk = 'ThreadKite-android-'+android+'.apk'
const files = [
  ['Windows 10 / 11 · 自动选择 x64 或 ARM64','ThreadKite-Setup.exe'],
  ['Android 9+ · '+android,apk],
  ['macOS 13+ · Apple Silicon','threadkite-darwin-arm64.tar.gz'],
  ...['windows-amd64','windows-arm64','linux-amd64','linux-arm64'].map(target => [
    target.replace('windows','Windows 便携版').replace('linux','Linux').replace('-amd64',' x64').replace('-arm64',' ARM64'),
    'threadkite-'+version+'-'+target+(target.startsWith('windows')?'.zip':'.tar.gz')
  ]),
  ['源码','threadkite-source.tar.gz'],
  ['依赖清单 · CycloneDX','threadkite-'+version+'-sbom.cdx.json'],
]
console.log(heading+'\n\n'+changes+'\n\n## 下载\n\nWindows 用户下载 ThreadKite-Setup.exe，双击并选择「安装并打开」。需要已登录的 Codex 和 WebView2。\n\n| 平台 | 安装包 | SHA-256 |\n|---|---|---|')
const dir = process.argv[2] || 'packages'
for (const [name,file] of files) {
  const hash = createHash('sha256').update(readFileSync(join(dir,file))).digest('hex')
  if (read(join(dir,file+'.sha256')) !== hash+'  '+file) throw Error('Checksum mismatch '+file)
  const url = 'https://github.com/'+repo+'/releases/download/v'+version+'/'+file
  console.log('| '+name+' | [下载]('+url+') | ['+hash.slice(0,12)+'…]('+url+'.sha256) |')
}
console.log('\n## 验证范围\n\n- [本次构建与测试记录](https://github.com/'+repo+'/actions/runs/'+process.env.GITHUB_RUN_ID+')')
console.log('- Android API 28–36 正式包安装与启动，API 36 测试签名配对、附件、断网与授权恢复。')
console.log('- macOS arm64 打包与自检，Windows 和 Linux x64 启动检查，ARM64 交叉构建。')
console.log('- 桌面包未使用 Apple Developer ID 公证或 Windows Authenticode。厂商省电、真实响铃和过夜耗电不在自动验证范围内。')
console.log('\nAndroid 签名证书 SHA-256\n\n\x60'+read('android/release-cert.sha256')+'\x60')
