// Inventory the exact Go modules, web lockfile and hand-pinned Android JARs.
// Do not read caches, local paths, credentials or environment metadata.
import {readFileSync,writeFileSync} from 'node:fs'
import {createHash} from 'node:crypto'
import {join} from 'node:path'
const read = p => readFileSync(p,'utf8')
const version=read('internal/buildinfo/VERSION').trim()
const components = new Map()
function add(purl,name,version,extra={}) {
  if (!version || !name) throw Error('Incomplete component')
  components.set(purl,{type:'library',name,version,purl,...extra})
}
for(const [,name,ver] of read('go.mod').matchAll(/^\s+([\w./-]+) (v\S+)/gm)){
  add('pkg:golang/'+name+'@'+ver,name,ver)
}
for(const [path,p] of Object.entries(JSON.parse(read('web/package-lock.json')).packages)){
  if(!path)continue
  const name=p.name||path.split('node_modules/').pop()
  const extra=p.dev?{scope:'optional'}:{}
  if(p.integrity?.startsWith('sha512-')) extra.hashes=[{alg:'SHA-512',content:Buffer.from(p.integrity.slice(7),'base64').toString('hex')}]
  add('pkg:npm/'+name.replace(/^@/,'%40')+'@'+encodeURIComponent(p.version),name,p.version,extra)
}
const jars=read('scripts/android.sh').split('\n').filter(line=>line.startsWith('fetch '))
if(!jars.length)throw Error('Missing Android dependencies')
for(const line of jars){
  const [,path,hash]=line.split(' ')
  if(!/^[0-9a-f]{64}$/.test(hash))throw Error('Missing SHA-256')
  const fields=path.split('/'), [name,ver]=fields.slice(-3),group=fields.slice(0,-3).join('.')
  add('pkg:maven/'+group+'/'+name+'@'+ver,name,ver,{group,hashes:[{alg:'SHA-256',content:hash}]})
}
const doc={bomFormat:'CycloneDX',specVersion:'1.5',version:1,metadata:{component:{type:'application',name:'ThreadKite',version}},
  components:[...components.keys()].sort().map(k=>components.get(k))}
const file='threadkite-'+version+'-sbom.cdx.json'
const data=JSON.stringify(doc,null,2)+'\n'
writeFileSync(join(process.argv[2],file),data)
writeFileSync(join(process.argv[2],file+'.sha256'),createHash('sha256').update(data).digest('hex')+'  '+file+'\n')
console.log('SBOM components',components.size)
