import {esc,icon,number,time} from './ui.js'

const second=1000, minute=60*second, hour=60*minute, day=24*hour
const taskPreview=2, background='Background', search='Search'

export function elapsed(ms) {
  if (!Number.isFinite(ms) || ms<0) return '—'
  if (ms<1) return '&lt;1 ms'
  if (ms<second) return number(ms)+' ms'
  if (ms<minute) return number(ms/second,2)+' s'
  if (ms<hour) return Math.floor(ms/minute)+'m '+Math.floor(ms%minute/second)+'s'
  if (ms<day) return Math.floor(ms/hour)+'h '+Math.floor(ms%hour/minute)+'m'
  return Math.floor(ms/day)+'d '+Math.floor(ms%day/hour)+'h'
}

function taskTime(row,slow) {
  const long=(!row.Kind || row.Kind===search) && row.RunningMS>=slow
  return `<b class="task-time${long?' slow-task':''}">${elapsed(row.RunningMS)}</b>`
}

function queryRow(q,slow,p) {
  const targets=q.Indices?.length?q.Indices.join(', '):'Index unavailable'
  const scope=q.Shards?number(q.Shards)+(q.Shards===1?' local shard':' local shards'):'Request target'
  const request=q.ID?' · Request '+q.ID.split(':').at(-1):''
  const fingerprint=q.Fingerprint?' · #'+q.Fingerprint:''
  const key=p.pattern?q.Pattern:q.Fingerprint
  const match=p.recurring?.get(key)
  const recurrence=match?`<button class="link repeat-link" data-recurring data-match="${esc(key)}">${p.pattern?'Pattern · ':''}${number(match.Samples)} ${p.minCPU===0?'samples':'high CPU samples'} · ${number(match.Requests)} requests · ${number(match.Nodes.length)} ${match.Nodes.length===1?'node':'nodes'} ${icon('arrow',14)}</button>`:''
  const selected=p.fingerprint && key===p.fingerprint
  return `<div class="query-row${selected?' selected-query':''}" title="Request ${esc(q.ID)}">
    <strong>${esc(targets)}</strong>${taskTime(q,slow)}
    <span>${esc(q.Summary)}</span><small>${esc(scope+request+fingerprint)}</small>${recurrence}</div>`
}

export function spikeQueries(p) {
  const q=p.queries
  const count=q?.Total?' · '+number(q.Total):''
  const at=q?.At?time(q.At):''
  const heading=`<div class="spike-heading"><h3>Queries${count}</h3><small>${at}${q?.Total?' · Elapsed':''}</small></div>`
  if (!q) return heading+`<p>${p.awaiting?'Sampling queries…':'No query capture for this sample.'}</p>`
  if (!q.Total) return heading+'<p>No active searches observed.</p>'
  const omitted=q.Total>q.Rows.length?`<small>Showing the ${number(q.Rows.length)} longest running</small>`:''
  const matches=row=>(p.pattern?row.Pattern:row.Fingerprint)===p.fingerprint
  const rows=p.fingerprint?[...q.Rows].sort((a,b)=>matches(b)-matches(a)):q.Rows
  return heading+omitted+`<div class="query-rows">${rows.map(row=>queryRow(row,p.thresholds?.SlowQueryMS,p)).join('')}</div>`
}

function taskRow(row,slow,expanded) {
  const where=[row.Indices?.join(', '),row.Shard?'Shard '+row.Shard:''].filter(Boolean).join(' · ')
  const detail=[where,row.Summary].filter(Boolean).map(v=>`<span>${esc(v)}</span>`).join('')
  const id=row.ID.split(':').at(-1)
  const request=row.RequestID && row.ID!==row.RequestID?'Request '+row.RequestID.split(':').at(-1):''
  const meta=[row.Kind,'Task '+id,request,row.Start?'Started '+time(row.Start):'',row.Fingerprint?'#'+row.Fingerprint:''].filter(Boolean)
  return `<div class="task-row">
    <strong>${esc(row.Label)}</strong>${taskTime(row,slow)}${detail}
    ${expanded?`<small>${esc(meta.join(' · '))}</small>`:''}</div>`
}

export function mountTasks(root,entry,id,signal,read) {
  root.innerHTML=`<div class="thread-head"><h3>${icon('bars',16)} Active tasks <span></span></h3>
    <button type="button" class="link" aria-label="Refresh active tasks" title="Refresh active tasks">${icon('refresh',16)}</button></div>
    <div class="task-meta"></div><div class="task-filter"></div><div class="task-rows"></div>
    <button class="link task-toggle" hidden></button>`
  const refresh=root.querySelector('.thread-head button'), toggle=root.querySelector('.task-toggle')
  const meta=root.querySelector('.task-meta'), rows=root.querySelector('.task-rows'), filter=root.querySelector('.task-filter')
  let capture,expanded=false,kind='',pending=false,version=0
  function draw() {
    const tasks=capture?.Nodes?.[id]?.Tasks
    const count=tasks?.length || 0
    const counts=new Map()
    for (const t of tasks || []) counts.set(t.Kind,(counts.get(t.Kind)||0)+1)
    const active=count-(counts.get(background)||0)
    const caption=active ? [counts.get(search)?number(counts.get(search))+(counts.get(search)===1?' search task':' search tasks'):'',counts.get(background)?number(counts.get(background))+' background':''].filter(Boolean).join(' · '):count?'Background only':'No active tasks'
    root.querySelector('h3 span').textContent=tasks?number(count):''
    refresh.disabled=pending
    meta.textContent=tasks?[caption,time(capture.At)].filter(Boolean).join(' · '):pending?'Reading tasks…':capture?.error || 'No task sample for this node.'
    if (!counts.has(kind)) kind=''
    const canExpand=count>0
    toggle.hidden=!canExpand
    toggle.innerHTML=expanded?'Show less '+icon('reduce',14):(count>taskPreview?'All '+number(count)+' tasks':'Task details')+' '+icon('expand',14)
    toggle.setAttribute('aria-expanded',expanded)
    const groups=expanded && counts.size>1?[['',count],...counts]:[]
    filter.innerHTML=groups.map(([key,n])=>`<button data-task-kind="${esc(key)}" aria-pressed="${kind===key}">${esc(key||'All')} ${number(n)}</button>`).join('')
    const visible=expanded?(kind?tasks?.filter(t=>t.Kind===kind):tasks):tasks?.slice(0,taskPreview)
    const top=rows.scrollTop
    rows.innerHTML=(visible||[]).map(t=>taskRow(t,entry.data.cluster.raw.Thresholds?.SlowQueryMS,expanded)).join('')
    rows.scrollTop=top
  }
  async function update(promise) {
    const current=++version
    pending=true
    draw()
    const latest=await promise
    if (signal.aborted || current!==version) return
    capture=latest
    pending=false
    draw()
  }
  refresh.onclick=()=>update(read(signal))
  toggle.onclick=()=>{
    expanded=!expanded
    kind=''
    draw()
  }
  filter.onclick=e=>{
    const key=e.target.closest('button')?.dataset.taskKind
    if (key==null) return
    kind=key
    rows.scrollTop=0
    draw()
    filter.querySelector('[aria-pressed=true]')?.focus({preventScroll:true})
  }
  update(entry.taskPending || read(signal))
  return update
}
