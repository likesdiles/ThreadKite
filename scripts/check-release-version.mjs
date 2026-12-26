import {readFileSync} from 'node:fs'
const xml=readFileSync('android/src/main/AndroidManifest.xml','utf8')
const version=xml.match(/android:versionName="(\d+\.\d+\.\d+)"/)?.[1]
const code=Number(xml.match(/android:versionCode="(\d+)"/)?.[1])
const prev=JSON.parse(readFileSync('android/previous-release.json','utf8'))
const old=prev.version.split('.').map(Number)
const delta=version?.split('.').map((v,i)=>Number(v)-old[i]).find(v=>v)
const reuse=process.env.THREADKITE_REUSE_APK==='1'
if(reuse && (!process.argv[2] || !version || version!==prev.version || !Number.isSafeInteger(code) || code!==prev.code)) throw Error('Desktop-only reuse requires the exact previous version and manifest')
if (!reuse && (!version || !Number.isSafeInteger(code) || code<=prev.code || !(delta>0))) throw Error('Bump Android versionCode and versionName above the previous release')
if (process.argv[2]) {
  const last=readFileSync(process.argv[2],'utf8')
  if (!last.includes('android:versionName="'+prev.version+'"') || !last.includes('android:versionCode="'+prev.code+'"'))
    throw Error('Refresh previous-release.json before signing')
  if (!reuse && code<=Number(last.match(/android:versionCode="(\d+)"/)?.[1])) throw Error('Android versionCode must increase from previous tag')
}
console.log('Android',version,code)
