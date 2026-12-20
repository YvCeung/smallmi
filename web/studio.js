import { api } from './client.js'

const operations = {
  trim: '去除首尾空白', unique_lines: '按行去重', format_json: '格式化 JSON',
  uppercase: '转为大写', count: '统计字符数'
}
const state = { running:'运行中', succeeded:'成功', failed:'失败', denied:'拒绝' }
const names = { skill:'Skill', tool:'Tool', agent:'Agent' }

export function studio({ $, escape: esc, action, date, promptForm, confirmChange, space, canEdit, canRun }) {
  const get = (path,signal) => api(path, undefined, space().id, signal)
  const post = (path,data) => api(path, data, space().id)
  const read = (title,body) => promptForm(title, body, '', null)
  const badge = status => '<span class="badge '+esc(status)+'">'+esc(state[status] || status)+'</span>'
  const option = (value,text) => '<option value="'+esc(value)+'">'+esc(text)+'</option>'
  const title = name => '<strong>'+esc(name)+'</strong>'
  const value = text => '<pre>'+esc(text)+'</pre>'
  const field = (label,name,content,required=false) => '<label>'+label+'<textarea name="'+name+'" '+
    (required ? 'required ' : '')+'rows="3" maxlength="'+(name==='description'?500:8000)+'">'+esc(content || '')+'</textarea></label>'

  function resource(kind) {
    const agent = kind === 'agent'
    return {
      create: canEdit,
      titles:['名称','描述',agent?'状态':kind==='tool'?'操作类型':'内容','更新时间','操作'],
      empty:'暂无 '+names[kind],
      cells(row) {
        const links = [action('inspect','详情',row.id)]
        if (canEdit()) {
          links.push(action('modify','编辑',row.id))
          if (agent) {
            links.push(action('clone','复制',row.id))
            if (!row.published) links.push(action('publish','发布',row.id))
          }
          if (kind === 'skill') links.push(action('export','导出',row.id))
        }
        if (agent && row.published && canRun()) links.push(action('execute','运行',row.id))
        if (canEdit()) links.push(action('drop','删除',row.id))
        const detail = agent ? '<em>'+(row.published?'已发布':'草稿')+'</em> '+(row.mode==='model'?'模型':'本地') :
          kind==='tool' ? esc(operations[row.operation]) : esc(row.content.slice(0,36)+(row.content.length>36?'…':''))
        return [title(row.name),esc(row.description || '—'), detail, date(row.updatedAt), links.join('')]
      },
      async act(key,row,signal) {
        if (key === 'import') return importSkill()
        if (key === 'export') {
          const data = await get('skill/export?id='+row.id,signal)
          const a = document.createElement('a')
          a.href = URL.createObjectURL(new Blob([JSON.stringify(data,null,2)],{type:'application/json'}))
          a.download = 'skill-'+row.id+'.json'
          a.click()
          setTimeout(() => URL.revokeObjectURL(a.href),1000)
          return
        }
        if (key === 'drop') return confirmChange('删除 '+names[kind],'确认删除「'+row.name+'」？',kind+'/delete',{id:row.id},space().id)
        if (key === 'clone') return promptForm('复制 Agent','<label>副本名称<input name="name" required maxlength="64" value="'+esc(row.name.slice(0,60))+' 副本"></label>', '复制',
          async data => { await post('agent/clone',{id:row.id,...data}) })
        if (key === 'execute') return runAgent(row)
        const record = row ? await get(kind+'/detail?id='+row.id,signal) : {}
        let options
        if (agent) {
          const [tools,skills,settings] = await Promise.all(['tool/list','skill/list','agent/options'].map(path=>get(path,signal)))
          options = {tools,skills,...settings}
        }
        if (signal?.aborted) return
        if (key === 'inspect' || key === 'publish') return inspect(kind,record,options,key === 'publish')
        edit(kind,record,options)
      }
    }
  }

  function inspect(kind,row,options,publish) {
    let body = '<p>'+esc(row.description || '暂无描述')+'</p>'
    if (kind === 'agent') {
      const chain = (ids,items) => (ids || []).map(id=>items.find(x=>x.id===id)?.name || id).join(' → ') || '无'
      body += '<p>工具顺序</p>'+value(chain(row.toolIds,options.tools))+
        '<p>Skill 顺序</p>'+value(chain(row.skillIds,options.skills))+
        '<p>'+(row.mode==='model'?'模型 · '+esc(options.model || '未配置'):'本地模板')+'</p>'+value(row.instructions || '—')
    } else body += value(kind==='tool'?operations[row.operation]:row.content)
    body += '<p class="hint">ID '+esc(row.id)+'</p>'
    if (publish) return promptForm('发布 '+row.name,body+'<p>发布后，成员可以运行这个 Agent。</p>','确认发布',
      async () => {await post('agent/publish',{id:row.id})})
    read(row.name,body)
  }

  // 按选择先后保留执行顺序。
  function bindList(id,items,initial = []) {
    const root = $('#'+id)
    const ids = [...initial]
    function draw() {
      const picker = document.createElement('select')
      picker.setAttribute('aria-label',id==='toolIds'?'添加工具':'添加 Skill')
      picker.add(new Option(items.length ? '按顺序添加（可选）' : '暂无资源，请先在侧栏创建',''))
      for (const item of items) if (!ids.includes(item.id)) picker.add(new Option(item.name,item.id))
      picker.disabled = ids.length >= 10 || picker.options.length === 1
      picker.onchange = () => { if (picker.value) {ids.push(picker.value); draw()} }
      root.replaceChildren(picker)
      ids.forEach((itemID,i) => {
        const button = document.createElement('button')
        button.type = 'button'
        button.textContent = (i+1)+'. '+(items.find(x=>x.id===itemID)?.name || itemID)+' ×'
        button.title = '移除绑定'
        button.onclick = () => {ids.splice(i,1);draw()}
        root.append(button)
      })
    }
    draw()
    return ids
  }

  function edit(kind,row,options) {
    let body = '<label>名称<input name="name" required maxlength="64" value="'+esc(row.name || '')+'"></label>'+
      field('描述','description',row.description)
    let toolIds,skillIds
    if (kind==='tool') body+='<label>操作类型<select name="operation">'+Object.entries(operations).map(([op,label])=>option(op,label)).join('')+'</select></label>'
    if (kind==='skill') body+=field('内容模板','content',row.content,true)+'<p class="hint">用 {{input}} 插入输入，省略时将输入追加到末尾。</p>'
    if (kind==='agent') {
      body+='<label>执行方式<select name="mode">'+option('local','本地处理')+
        (options.model || row.mode==='model'?option('model',options.model || '模型未配置'):'')+'</select></label>'+
        '<div class="bindings"><div class="binding">工具<div id="toolIds"></div></div><div class="binding">Skills<div id="skillIds"></div></div></div>'+
        field('本地输出模板 / 模型指令','instructions',row.instructions)+
        '<p class="hint" id="mode-hint"></p>'
    }
    if (row.id && kind!=='agent') body+='<p class="hint">保存后，使用此资源的 Agent 将退回草稿。</p>'
    promptForm((row.id?'编辑 ':'新建 ')+names[kind],body,kind==='agent'?'保存草稿':'保存',async data=>{
      if (row.id) data.id = row.id
      if (kind === 'agent') Object.assign(data,{toolIds,skillIds})
      await post(kind+(row.id?'/update':'/create'),data)
    })
    if (kind==='tool' && row.operation) $('#fields select').value = row.operation
    if (kind==='agent') {
      toolIds = bindList('toolIds',options.tools,row.toolIds)
      skillIds = bindList('skillIds',options.skills,row.skillIds)
      const mode = $('#fields [name=mode]')
      mode.value = row.mode || 'local'
      mode.onchange = () => {
        $('#mode-hint').textContent = mode.value==='local'?'依次运行工具和 Skill，再用 {{input}} 插入处理结果。':'处理结果将发送到本空间配置的模型，指令作为系统消息。'
      }
      mode.onchange()
    }
  }

  function runAgent(row) {
    const note = row.mode==='model'?'将把处理结果发送到本空间配置的模型。':'仅使用当前空间绑定的本地资源。'
    promptForm('运行 '+row.name,field('输入','input','',true)+'<p class="hint">'+note+'运行记录只保存元数据，请自行保留输出。</p>','开始运行',async data=>{
      const result = await post('agent/execute',{id:row.id,mode:row.mode,...data})
      return () => read(result.status==='failed'?'运行失败':'运行结果',
        value(result.error || result.output || '（空输出）')+'<p class="hint">运行 ID '+esc(result.id)+'</p>')
    })
  }

  function importSkill() {
    promptForm('导入 Skill','<label>选择导出的 JSON 文件<input type="file" name="file" accept=".json" required></label>','导入',async ({file})=>{
      if (file.size > 32768) throw new Error('文件大小不能超过 32 KiB')
      let data
      try { data=JSON.parse(await file.text()) } catch { throw new Error('JSON 格式无效') }
      if (typeof data?.name!=='string'||typeof data?.content!=='string') throw new Error('缺少名称或内容')
      await post('skill/import',data)
    })
  }

  return {
    agent:resource('agent'),tool:resource('tool'),skill:resource('skill'),
    run:{
      titles:['Agent','发起人','状态','运行时间','操作'], empty:'暂无运行记录',
      cells:r=>[title(r.agentName),esc(r.username),badge(r.status),date(r.createdAt),action('inspect','详情',r.id)],
      act:(_,r)=>read(r.agentName,'<p>'+badge(r.status)+'</p>'+value(r.error || '运行 ID '+r.id)+
        '<p>发起人 '+esc(r.username)+'</p><p>开始时间 '+date(r.createdAt)+'</p><p>结束时间 '+(r.finishedAt?date(r.finishedAt):'—')+'</p>')
    },
    audit:{
      titles:['操作','操作者','目标 ID','时间','结果'], empty:'暂无审计日志',
      cells:r=>[title(r.action),esc(r.username),'<code>'+esc(r.targetId)+'</code>',date(r.createdAt),badge(r.status)]
    }
  }
}
