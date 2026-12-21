import { api, login, logout, refresh } from './client.js'
import { studio } from './studio.js'

const $ = selector => document.querySelector(selector)
const auth = $('#auth')
const modal = $('dialog')
const form = $('#dialog')
const pageSize = 10
let user, spaces = [], active, rows = [], loading, timer
let view = 'spaces', registration = false, page = 1
const channel = new BroadcastChannel('smallmi-account')
channel.onmessage = () => location.reload()

const canManage = ws => user.isPlatformAdmin || ['owner', 'admin'].includes(ws?.role)
const owner = ws => user.isPlatformAdmin || ws.role === 'owner'
const roleName = { owner: '所有者', admin: '管理员', editor: '编辑者', member: '成员', viewer: '访客' }
const key = () => 'smallmi.workspace.' + user.id
const escape = s => String(s).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;')
const clock = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
  hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23'
})
const date = value => /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(value) ? value : clock.format(new Date(value))
const icon = name => '<svg aria-hidden="true"><use href="#' + name + '"/></svg>'
const panels = studio({ $, escape, action, date, promptForm, confirmChange,
  space: () => active, canEdit: () => canManage(active) || active?.role === 'editor',
  canRun: () => user.isPlatformAdmin || active?.role !== 'viewer'
})

function notify(message) {
  clearTimeout(timer)
  $('#toast').textContent = message
  $('#toast').hidden = false
  timer = setTimeout(() => { $('#toast').hidden = true }, 3000)
}
function signIn(message = '') {
  loading?.abort()
  modal.close()
  user = active = null
  view = 'spaces'
  rows = spaces = []
  $('#data').replaceChildren()
  $('#console').hidden = true
  $('#gate').hidden = false
  auth.reset()
  setMode(false)
  $('#auth .error').textContent = message
}
function setMode(on) {
  registration = on
  $('#auth-title').textContent = on ? '创建账号' : '登录 Smallmi'
  $('#auth [type=submit]').textContent = on ? '注册并登录' : '登录'
  $('#auth [name=password]').autocomplete = on ? 'new-password' : 'current-password'
  $('#mode').textContent = on ? '已有账号，去登录' : '注册新账号'
  $('#auth .error').textContent = ''
}
function handle(err) {
  if (err.name === 'AbortError') return
  if (err.status === 401) return signIn('登录已过期，请重新登录')
  if (modal.open) $('#dialog .error').textContent = err.message
  else notify(err.message)
}
$('#mode').onclick = () => setMode(!registration)
auth.onsubmit = async e => {
  e.preventDefault()
  const submit = $('#auth [type=submit]')
  submit.disabled = $('#mode').disabled = true
  try {
    await login(Object.fromEntries(new FormData(auth)), registration)
    channel.postMessage('login')
    auth.reset()
    await start()
  } catch (err) { $('#auth .error').textContent = err.message }
  finally { submit.disabled = $('#mode').disabled = false }
}

async function start() {
  user = await api('user/info')
  await loadSpaces()
  $('#name').textContent = user.username
  $('#avatar').textContent = [...user.username][0].toUpperCase()
  $('#gate').hidden = true
  $('#console').hidden = false
}
async function loadSpaces(preferred = localStorage.getItem(key())) {
  loading?.abort()
  const controller = loading = new AbortController()
  const list = await api('workspace/list', undefined, undefined, controller.signal)
  if (controller.signal.aborted) return
  spaces = list
  const picker = $('#switch')
  picker.replaceChildren(...list.map(item => new Option(item.name, item.id)))
  picker.disabled = list.length === 0
  if (!list.length) picker.add(new Option('暂无工作空间', ''))
  await choose(preferred)
}
async function choose(id) {
  active = spaces.find(item => item.id === id) || spaces[0]
  if (active) {
    localStorage.setItem(key(), active.id)
    $('#switch').value = active.id
  } else {
    localStorage.removeItem(key())
    view = 'spaces'
  }
  for (const button of document.querySelectorAll('nav button')) button.disabled = button.id !== 'spaces' && !active
  $('#audit').hidden = !active || !canManage(active)
  $('#run').hidden = $('#history-label').hidden = !active || (!user.isPlatformAdmin && active.role === 'viewer')
  if ($('#'+view).hidden) view = 'spaces'
  await display(view)
}
async function display(next) {
  loading?.abort()
  const controller = loading = new AbortController()
  view = next
  const panel = panels[next]
  const showMembers = view === 'members'
  $('#console').classList.remove('open')
  for (const button of document.querySelectorAll('nav button')) button.classList.toggle('selected',button.id===view)
  const title = $('#'+view).title
  $('.crumb b').textContent = $('.toolbar h1').textContent = title
  $('#new span').textContent = showMembers ? '添加成员' : '新建'
  $('#new').hidden = panel ? !panel.create?.() : showMembers && !canManage(active)
  $('#import').hidden = view !== 'skill' || $('#new').hidden
  $('#search').placeholder = '搜索' + title
  $('#search').value = ''
  page = 1
  rows = []
  $('footer').hidden = true
  $('#data').textContent = '加载中…'
  try {
    const path = showMembers ? 'workspace/member/list' : next+'/list'
    const data = next === 'spaces' ? spaces : await api(path, undefined, active.id, controller.signal)
    if (controller.signal.aborted) return
    rows = data
    draw()
  } catch (err) {
    if (controller.signal.aborted) return
    $('#data').textContent = '无法加载，请刷新重试'
    if (err.status === 403) { view = 'spaces'; await loadSpaces() }
    handle(err)
  }
}

function action(name, label, id) {
  return '<button class="link" data-action="'+name+'" data-id="'+id+'">'+label+'</button>'
}
function idCell(id) {
  return '<span class="identifier"><code>'+escape(id)+'</code>'+action('copy', icon('copy')+'<span class="sr">复制 ID</span>', id)+'</span>'
}
function spaceCells(ws) {
  const controls = [action('members', '成员', ws.id)]
  if (canManage(ws)) controls.push(action('edit', '编辑', ws.id))
  if (owner(ws)) controls.push(action('delete', '删除', ws.id))
  return ['<strong>'+escape(ws.name)+'</strong>'+(ws.id === active?.id ? '<em>当前</em>' : ''),
    escape(ws.description || '—'),idCell(ws.id),date(ws.createdAt),controls.join('')]
}
function memberCells(row) {
  const controls = []
  if (row.role !== 'owner' && canManage(active) && (row.role !== 'admin' || owner(active))) {
    controls.push(action('role','改角色',row.userId),action('remove','移除',row.userId))
    if (owner(active)) controls.push(action('transfer','转让',row.userId))
  }
  return ['<strong>'+escape(row.username)+'</strong>',roleName[row.role],idCell(row.userId),date(row.createdAt),controls.join('') || '—']
}
function draw() {
  const query = $('#search').value.trim().toLowerCase()
  const filtered = rows.filter(row => [row.name,row.description,row.username,row.id,row.userId,row.agentName,row.targetId,row.action,row.operation].some(v => v?.toLowerCase().includes(query)))
  const panel = panels[view]
  const titles = panel?.titles || (view === 'members' ? ['用户名','角色','用户 ID','加入时间','操作'] : ['名称','描述','ID','创建时间','操作'])
  const items = filtered.slice((page-1)*pageSize, page*pageSize)
  $('footer').hidden = !items.length
  $('#count').textContent = '共 '+filtered.length+' 条'
  $('#page').textContent = page
  $('#prev').disabled = page === 1
  $('#next').disabled = page*pageSize >= filtered.length
  const cells = items.map(row => '<tr>'+ (panel ? panel.cells(row) : view==='members' ? memberCells(row) : spaceCells(row))
    .map((cell,i)=>'<td data-label="'+titles[i]+'">'+cell+'</td>').join('')+'</tr>').join('')
  const empty = query ? '没有匹配的结果' : panel?.empty || '暂无工作空间，点击「新建」创建第一个空间'
  $('#data').innerHTML = '<table><thead><tr>'+titles.map(t=>'<th>'+t+'</th>').join('')+
    '</tr></thead><tbody>'+cells+'</tbody></table>'+(items.length ? '' : '<div class="empty">'+icon('space')+empty+'</div>')
}

function promptForm(title,fields,button,save,danger = false) {
  $('#toast').hidden = true
  $('#dialog h2').textContent = title
  $('#fields').innerHTML = fields
  const submit = $('#dialog [type=submit]')
  submit.hidden = !save
  $('#cancel').textContent = save ? '取消' : '关闭'
  submit.textContent = button
  submit.classList.toggle('danger',danger)
  $('#dialog .error').textContent = ''
  form.onsubmit = async e => {
    e.preventDefault()
    if (!save) return modal.close()
    submit.disabled = true
    $('#dialog .error').textContent = ''
    $('#close').disabled = $('#cancel').disabled = true
    try {
      const preferred = await save(Object.fromEntries(new FormData(form)))
      if (typeof preferred === 'function') { preferred(); return }
      modal.close()
      await loadSpaces(preferred)
      notify('操作成功')
    } catch(err) { handle(err) }
    finally { submit.disabled = $('#close').disabled = $('#cancel').disabled = false }
  }
  if (!modal.open) modal.showModal()
}
modal.oncancel = e => { if ($('#dialog [type=submit]').disabled) e.preventDefault() }
modal.onclose = () => {
  if (modal.open) return
  $('#fields').replaceChildren()
  form.onsubmit = null
}
function edit(ws) {
  promptForm(ws ? '编辑工作空间' : '新建工作空间',
    '<label>名称<input name="name" required maxlength="64" placeholder="工作空间名称"></label>'+
    '<label>描述<textarea name="description" maxlength="500" rows="4" placeholder="简要描述业务或项目（选填）"></textarea></label>',
    ws ? '保存' : '创建', async data => {
      if (ws) { await api('workspace/update',data,ws.id); return active.id }
      return (await api('workspace/create',data)).id
    })
  if (ws) { form.elements.name.value = ws.name; form.elements.description.value = ws.description }
}
function editRole(row) {
  const options = ['viewer','member','editor']
  if (owner(active)) options.push('admin')
  const username = row ? '<p>'+escape(row.username)+'</p>' : '<label>用户名<input name="username" required placeholder="输入已注册的用户名"></label>'
  promptForm(row ? '修改角色' : '添加成员', username+'<label>角色<select name="role">'+
    options.map(k=>'<option value="'+k+'">'+roleName[k]+'</option>').join('')+'</select></label>',
    row ? '保存' : '添加', async data => {
      if (row) data.userId = row.userId
      await api('workspace/member/'+(row?'update-role':'invite'),data,active.id)
      return active.id
    })
  if (row) form.elements.role.value = row.role
}
function confirmChange(title,message,path,data,id) {
  promptForm(title,'<p>'+escape(message)+'</p>','确认'+title, async () => {
    await api('workspace/'+path,data,id)
    return active.id
  },true)
}
$('#data').onclick = async e => {
  const el = e.target.closest('[data-action]')
  if (!el) return
  const { action, id } = el.dataset
  const row = rows.find(x => (x.id || x.userId) === id)
  if (!row) return
  try {
    switch(action) {
      case 'copy': await navigator.clipboard.writeText(id); notify('已复制 ID'); break
      case 'members': view = 'members'; await choose(id); break
      default: await panels[view]?.act(action,row,loading.signal); break
      case 'edit': edit(row); break
      case 'role': editRole(row); break
      case 'delete': confirmChange('删除空间','将永久删除「'+row.name+'」及其成员关系，此操作无法撤销。','delete',{id},id); break
      case 'remove': confirmChange('移除成员','将 '+row.username+' 从「'+active.name+'」中移除？','member/remove',{userId:id},active.id);break
      case 'transfer': confirmChange('转让空间','将「'+active.name+'」转让给 '+row.username+'？原所有者将成为管理员。','transfer',{userId:id},active.id);break
    }
  } catch(err){handle(err)}
}
$('#new').onclick = async () => {
  try {
    if (panels[view]) await panels[view].act('new',null,loading.signal)
    else if (view === 'members') editRole()
    else edit()
  } catch(err) { handle(err) }
}
$('#import').onclick = () => panels.skill.act('import')
$('#switch').onchange = e => choose(e.target.value).catch(handle)
$('#search').oninput = () => {page = 1; draw()}
$('#prev').onclick = () => { page--; draw() }
$('#next').onclick = () => { page++; draw() }
$('#close').onclick = $('#cancel').onclick = () => modal.close()
$('#spaces').onclick = () => { display('spaces'); loadSpaces().catch(handle) }
for (const id of ['members', ...Object.keys(panels)]) $('#'+id).onclick = () => display(id).catch(handle)
$('#toggle').onclick = () => $('#console').classList.toggle(matchMedia('(max-width:760px)').matches ? 'open':'collapsed')
$('#mask').onclick = () => $('#console').classList.remove('open')
$('#account').onclick = () => { $('#dropdown').hidden = !$('#dropdown').hidden }
document.addEventListener('click',e => { if (!e.target.closest('#account')) $('#dropdown').hidden = true })
$('#logout').onclick = async () => {
  try { await logout(); channel.postMessage('logout'); signIn() }
  catch (err) { handle(err) }
}
refresh().then(start).catch(err => signIn(err.status === 401 ? '' : '连接失败，请重试'))
