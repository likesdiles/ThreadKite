'use strict'
const $ = id => document.getElementById(id)
const dialog = $('dialog')
const filters = document.querySelectorAll('[data-filter]')
const labels = {online:'在线', offline:'离线', paused:'已停用'}
let fixedHosts = false
let token = '', users = [], filter = 'all', pending, download, busy = false, sequence = 0
const statusOf = user => user.enabled ? user.online ? 'online' : 'offline' : 'paused'
function element(tag, cls, value) {
  const el = document.createElement(tag)
  el.className = cls
  el.textContent = value
  return el
}
function render() {
  for (const tab of filters) {
    const key = tab.dataset.filter
    tab.setAttribute('aria-pressed', String(filter === key))
    tab.querySelector('span').textContent = users.filter(u => key === 'all' || statusOf(u) === key).length
  }
  const term = $('search').value.toLowerCase().trim()
  const rows = users.filter(u => (filter === 'all' || filter === statusOf(u)) &&
    (u.name.toLowerCase().includes(term) || u.host.includes(term)))
  $('rows').replaceChildren()
  $('empty').hidden = rows.length !== 0
  $('empty').replaceChildren(element('strong','',users.length ? '没有匹配的用户' : '还没有站点用户'),
    users.length ? '试试其他名称或连接状态。' : '添加第一位朋友，生成专属站点配置文件。')
  for (const user of rows) {
    const row = element('div','row','')
    const who = element('div','user','')
    const info = element('div','','')
    info.append(element('strong','',user.name), element('div','host',user.host))
    who.append(element('span','avatar',Array.from(user.name)[0]),info)
    const state = statusOf(user)
    const actions = element('div','buttons','')
    function action(label, op, cls='') {
      const btn = element('button',cls,label)
      btn.onclick = () => show(op,user)
      actions.append(btn)
    }
    action('重签配置','rotate')
    if (user.enabled) {
      action('停用','disable','stop')
    } else {
      action('重新启用','enable')
      action('删除','delete','stop')
    }
    const date = new Date(user.created).toLocaleDateString('zh-CN',{year:'numeric',month:'2-digit',day:'2-digit'})
    row.append(who,element('div','state '+state,labels[state]),element('time','date',date),actions)
    $('rows').append(row)
  }
}
function lock() {
  sequence++
  token = ''
  users = []
  $('key').value = $('search').value = $('domain').textContent = ''
  $('workspace').hidden = $('exit').hidden = true
  $('login').hidden = false
  $('rows').replaceChildren()
  if (dialog.open) dialog.close()
  $('key').focus()
}
async function request(body) {
  const res = await fetch('/api/sites', {
    method:body ? 'POST':'GET', credentials:'omit', redirect:'error', cache:'no-store',
    headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},
    body:body ? JSON.stringify(body):undefined
  })
  if (res.status === 401) lock()
  if (!res.ok) throw Error(await res.text())
  return res
}
async function refresh() {
  if (!token) return
  const n = ++sequence
  try {
    const data = await (await request()).json()
    if (n !== sequence) return
    fixedHosts = data.fixedHosts
    $('domain').textContent = data.domain + ' · 已分配 ' + data.sites.length + ' · 可新建 ' + (data.capacity - data.sites.length)
    $('workspace').hidden = $('exit').hidden = false
    $('login').hidden = true
    $('notice').textContent = ''
    if (JSON.stringify(users) !== JSON.stringify(data.sites) || !$('rows').childElementCount) {
      users = data.sites
      render()
    }
  } catch (e) {
    if (n === sequence || !token) $('notice').textContent = e.message
  }
}
function show(action,user) {
  const name = user?.name
  const [title,detail,ok] = {
    create:['添加用户','自动分配独立域名和密钥。关闭下载窗口后，如需新文件，请重签。','创建站点'],
    disable:['停用「'+name+'」？','这台电脑的中继连接会立即断开。重新启用后，原配置仍然有效。','确认停用'],
    delete:['永久删除「'+name+'」？', user?.host+'\n\n此操作不可撤销。将删除站点记录并永久作废原配置。'+(fixedHosts ? '旧网址不再分配，新用户将使用其他网址。' : '')+'朋友电脑上的项目和会话会保留。','确认删除'],
    enable:['重新启用「'+name+'」？','该用户可使用原配置重新连接。','重新启用'],
    rotate:['重签「'+name+'」的配置？',user?.enabled ? '现有连接会断开，旧配置永久失效。请将新文件交给同一位用户。' : '旧配置永久失效。站点会保持停用，直到你重新启用。',user?.enabled ? '重签并断开' : '重签配置']
  }[action]
  pending = {action,host:user?.host,revision:user?.revision}
  $('title').textContent = title
  $('detail').textContent = detail
  $('identity').hidden = action !== 'create'
  $('name').required = action === 'create'
  $('name').value = $('error').textContent = ''
  $('confirm').classList.toggle('stop',['disable','rotate','delete'].includes(action))
  $('confirm').hidden = false
  $('confirm').textContent = ok
  $('cancel').textContent = '取消'
  $('download').hidden = true
  dialog.showModal()
  if (action === 'create') $('name').focus()
  if (action === 'delete') $('cancel').focus()
}
$('action').onsubmit = async e => {
  e.preventDefault()
  if (busy || !pending) return
  busy = $('cancel').disabled = $('confirm').disabled = true
  $('error').textContent = ''
  try {
    const res = await request({...pending,name:$('name').value.trim()})
    if (res.status === 204) dialog.close()
    else {
      const filename = /filename="([^"]+)"/.exec(res.headers.get('Content-Disposition'))[1]
      download = URL.createObjectURL(await res.blob())
      $('download').href = download
      $('download').download = filename
      $('title').textContent = '配置文件已生成'
      $('detail').textContent = filename+'\n\n请通过可信渠道单独发送。朋友在「连接与网络」导入文件，选择项目后用手机扫码。关闭此窗口后只能重签。'
      $('identity').hidden = $('confirm').hidden = true
      $('download').hidden = false
      $('cancel').textContent = '完成'
      $('download').focus()
      pending = null
    }
    filter = 'all'
    $('search').value = ''
    await refresh()
    render()
  } catch (err) {
    $(dialog.open ? 'error':'notice').textContent = err.message
  } finally {
    busy = $('cancel').disabled = $('confirm').disabled = false
  }
}
dialog.oncancel = e => {if (busy) e.preventDefault()}
dialog.onclose = () => {
  if (download) URL.revokeObjectURL(download)
  download = pending = null
  $('download').removeAttribute('href')
  $('detail').textContent = $('title').textContent = $('name').value = ''
}
$('login').onsubmit = e => {
  e.preventDefault()
  token = $('key').value.trim()
  $('key').value = ''
  refresh()
}
$('cancel').onclick = () => dialog.close()
$('exit').onclick = () => {lock(); $('notice').textContent = ''; filter='all'}
$('add').onclick = () => show('create')
$('refresh').onclick = refresh
$('search').oninput = render
for (const btn of filters) btn.onclick = () => {filter=btn.dataset.filter;render()}
setInterval(() => {if (token && !document.hidden && !dialog.open && $('login').hidden) refresh()},10000)
