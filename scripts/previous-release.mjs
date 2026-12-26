// Run before preparing a new version. Check the pinned certificate on the
// previous APK separately via the upgrade matrix and verify-android.sh.
import {execFileSync} from 'node:child_process'
import {writeFileSync} from 'node:fs'
const latest=JSON.parse(execFileSync('gh',['api','repos/{owner}/{repo}/releases/latest']))
const tag=latest.tag_name
if(!/^v\d+\.\d+\.\d+$/.test(tag)||latest.draft||latest.prerelease)throw Error('Invalid release')
const xml=execFileSync('git',['show',tag+':android/src/main/AndroidManifest.xml'],{encoding:'utf8'})
const code=Number(xml.match(/android:versionCode="(\d+)"/)?.[1])
const version=xml.match(/android:versionName="(\d+\.\d+\.\d+)"/)?.[1]
const sha256=latest.assets.find(a=>a.name==='ThreadKite-android-'+version+'.apk')?.digest?.match(/^sha256:([a-f0-9]{64})$/)?.[1]
if(!Number.isSafeInteger(code)||code<1||!version||!sha256)throw Error('Missing release metadata')
writeFileSync('android/previous-release.json',JSON.stringify({code,version,tag,sha256})+'\n')
