import {esc, icon, percent, bytes, time} from './ui.js'
import {mountHistory,rememberThreads} from './thread-history.js'
import {options} from './workbench.js'
import {reports,workerIdentity,highShare,elevatedShare,cpuSample,cpuSampleGap,workerKey} from './thread-model.js'

const sidebarLimit=3

async function sample(entry,signal,node,mode) {
  const query=new URLSearchParams({type:mode,format:'summary'})
  if (node) query.set('node',node)
  const headers=entry.catalog?{'X-Escope-Catalog':entry.catalog}:{}
  const res=await fetch(`/api/clusters/${entry.id}/hot-threads?${query}`,{signal,headers})
  if (!res.ok) throw Error((await res.text()).trim())
  return res.json()
}

export async function captureCPU(entry,signal) {
  try {
    const report=await sample(entry,signal,'','cpu')
    signal.throwIfAborted()
    const previous=entry.cpuSample
    const fresh=previous && !previous.error && Date.now()-previous.at<=cpuSampleGap(entry.period)
    return cpuSample(report,fresh ? previous : null)
  } catch (error) {
    return {error:error.message,at:Date.now()}
  }
}

export function threadRow(t,peak,showNode) {
  const memory=t.mode==='mem', waiting=t.mode==='wait'
  const share=memory ? (peak?t.value/peak*100:0) : t.value
  const tone=memory?'purple':waiting?'cyan':share>=highShare?'red':share>=elevatedShare?'gold':'blue'
  const score=memory?bytes(t.value):percent(t.value)
  const identity=[showNode?t.node:'',workerIdentity(t.name)].filter(Boolean).join(' · ')
  const recurring=t.mode==='cpu' && t.repeated
  const parts=[]
  if (recurring) parts.push(t.streak ? `${t.streak} consecutive samples` : 'Repeated high CPU')
  else if (t.mode==='cpu' && share>=highShare) parts.push('High CPU')
  if (t.mode==='block' && share>=highShare) parts.push(t.repeated?'Repeated blocking':'High blocking')
  if (t.other>0) parts.push(percent(t.other)+' other')
  if (t.idle>0) parts.push(percent(t.idle)+' idle')
  if (t.elapsed && (waiting || t.mode==='block')) parts.push(t.elapsed+' of '+t.interval)
  return `<div class="thread-row ${tone}">
    <span class="thread-title"><strong>${recurring?icon('flame',14):''}${esc(t.label)}</strong><small>${esc(identity)}</small><b>${score}</b></span>
    <span class="thread-meter"><i style="width:${Math.min(100,share)}%"></i></span>
    ${parts.length?`<span class="thread-stats">${esc(parts.join(' · '))}</span>`:''}
    ${t.hint && (recurring || tone==='red')?`<span class="thread-hint">${esc(t.hint)}</span>`:''}
  </div>`
}

export function mountThreads(root,entry,signal,selected,state={},changed=()=>{}) {
  const cluster=root.id==='cluster-threads'
  const compact=!!selected || cluster
  const nodes=entry.data?.nodes || []
  const targets=nodes.filter(n=>n.raw.ID).map(n=>[n.raw.ID,n.name])
  let mode=state.mode || 'cpu',node=cluster?'':selected?.ID || targets.find(([,name])=>name===state.threadNode)?.[0] || ''
  let pending,rows=[],report,at,lastSample
  root.classList.add('threads')
  root.innerHTML=`<div class="thread-head">
    ${compact?`<h3>${icon('cpu',17)}Hot threads</h3>`:`<label>Node<select class="thread-node">${options([['','All nodes'],...targets],node)}</select></label>`}
    <button type="button" class="link history-toggle" aria-expanded="false">${icon('clock',15)}History</button>
    <button type="button" data-action="sample" class="link resample">${icon('refresh',15)}Resample</button>
  </div>
  <div class="thread-history" hidden></div>
  <div class="thread-live">
  <div class="thread-modes" role="group" aria-label="Hot thread measurement">${Object.entries(reports).map(([key,label])=>
    `<button data-mode="${key}">${label}</button>`).join('')}</div>
  ${compact?'':'<input type="search" class="thread-filter" aria-label="Filter threads" placeholder="Filter by node, worker or activity…">'}
  <div class="thread-meta" role="status"></div>
  <div class="thread-list"></div>
  </div>`
  const all=cluster?'<button class="link" data-tool="threads">All hot threads '+icon('arrow',14)+'</button>':''
  root.insertAdjacentHTML('beforeend','<div class="query-links">'+all+'<button class="link" data-recurring>Recurring queries '+icon('arrow',14)+'</button></div>')
  const find=selector=>root.querySelector(selector)
  const list=find('.thread-list'), meta=find('.thread-meta'), filter=find('.thread-filter')
  const refresh=find('.resample')
  const history=mountHistory(root,entry,()=>node)
  const toggle=find('.history-toggle')
  if (state.history) toggle.click()
  toggle.addEventListener('click',()=>{
    state.history=toggle.getAttribute('aria-expanded')==='true'
    changed()
  })
  function render() {
    const query=filter?.value.trim().toLowerCase() || ''
    const matches=text=>text.toLowerCase().includes(query)
    const visible=rows.filter(t=>!query || [t.node,t.name,t.label].some(matches) || matches(t.frame || ''))
    const interval=rows[0]?.interval || report?.interval
    meta.textContent=[time(at),entry.period?'Auto '+entry.period+'s':'Paused',interval,mode==='cpu'?'CPU per core':mode==='mem'?'Bytes allocated':reports[mode]+' time'].filter(Boolean).join(' · ')
    if (!rows.length) {
      const message=report?.message || 'No active threads.'
      list.innerHTML=`<p>${esc(message)}</p>`
    } else {
      const shown=cluster?visible.slice(0,sidebarLimit):visible
      list.innerHTML=visible.length ? shown.map(t=>{
        const row=threadRow(t,rows[0].value,!node)
        return cluster?`<button class="thread-target" data-key="node:${esc(t.node)}">${row}</button>`:row
      }).join('') : '<p>No matching threads.</p>'
    }
  }
  async function load(compare=false,cached=null) {
    if (cached && cached===lastSample) return
    pending?.abort()
    const controller=new AbortController()
    pending=controller
    const previous=new Set(compare?rows.filter(t=>t.value>=highShare).map(workerKey):[])
    if (!compare) {
      rows=[]
      report=null
      list.replaceChildren()
    }
    refresh.disabled=true
    meta.textContent='Sampling '+reports[mode]+'…'
    root.querySelectorAll('[data-mode]').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.mode===mode)))
    try {
      if (selected && !node) throw Error('Node ID unavailable. Refresh the cluster and try again.')
      lastSample=cached
      if (cached?.error) throw Error(cached.error)
      if (cached) {
        const name=selected?.Name || nodes.find(n=>n.raw.ID===node)?.name
        report=node && !cached.blocks.has(node) && !cached.blocks.has(name)?{message:'No sample returned.'}:cached.report
        rows=node ? cached.rows.filter(t=>t.nodeID ? t.nodeID===node : t.node===name) : cached.rows
        at=cached.at
      } else {
        const result=await sample(entry,controller.signal,node,mode)
        if (controller.signal.aborted) return
        at=Date.now()
        report=result
        const cpu=mode==='cpu'?cpuSample(report,null,at):null
        rows=cpu?.rows || report.rows
        if (cpu) rememberThreads(entry,cpu)
        for (const t of rows) t.repeated=previous.has(workerKey(t))
      }
      render()
    } catch(e) {
      if (controller.signal.aborted) return
      rows=[]
      report=null
      meta.textContent='Sample unavailable'
      list.innerHTML=`<p class="thread-error">${esc(e.message)}</p>`
    } finally {
      if (pending===controller) {
        history()
        refresh.disabled=false
        pending=null
      }
    }
  }
  const latest=()=>mode==='cpu' ? entry.cpuSample : null
  function update(periodChanged) {
    if (pending) return
    if (periodChanged) {
      if (report) render()
      return
    }
    load(true,latest())
  }
  entry.threadListeners ||= new Set()
  entry.threadListeners.add(update)
  signal.addEventListener('abort',()=>{
    pending?.abort()
    entry.threadListeners.delete(update)
  },{once:true})
  refresh.onclick=()=>load(true)
  find('.thread-modes').onclick=e=>{
    const button=e.target.closest('[data-mode]')
    if (!button || mode===button.dataset.mode) return
    mode=button.dataset.mode
    state.mode=mode
    changed()
    lastSample=null
    load(false,latest())
  }
  if (filter) {
    filter.oninput=()=>{if (!refresh.disabled && report) render()}
    find('.thread-node').onchange=e=>{
      node=e.target.value
      state.threadNode=targets.find(([id])=>id===node)?.[1]
      changed()
      lastSample=null
      load(false,latest())
    }
  }
  if (mode==='cpu' && entry.awaitingThreads) {
    meta.textContent='Sampling CPU…'
    refresh.disabled=true
    find('[data-mode="cpu"]').setAttribute('aria-pressed','true')
  } else load(false,latest())
}
