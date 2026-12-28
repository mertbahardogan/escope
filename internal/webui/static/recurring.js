import {esc,icon,number,percent,time,sampleCount} from './ui.js'
import {historyLimit} from './model.js'
import {elapsed} from './tasks.js'
import {box,choose,field,group} from './workbench.js'

export const recurringTool='recurring-queries'
const groupChoices=[['exact','Exact query'],['pattern','Query pattern']]
const maxCPU=100, minimumSamples=2
const plural=(n,label)=>number(n)+' '+label+(n===1?'':'s')

export function queryWindow(entry,minCPU,points=entry.history) {
  const samples=new Map()
  for (const p of (points || []).slice(-historyLimit)) {
    if (!Array.isArray(p.jvm)) continue
    const Nodes=[]
    p.jvm.forEach((reading,i)=>{
      const CPU=reading?.[0]
      if (!Number.isFinite(CPU) || CPU<minCPU || !entry.historyNodes[i]) return
      const [NodeID,Node]=entry.historyNodes[i]
      Nodes.push({NodeID,Node,CPU,Queries:p.queries?.[i]})
    })
    samples.set(p.at,{At:p.at,Nodes})
  }
  return [...samples.values()].sort((a,b)=>a.At-b.At)
}

async function loadReport(entry,MinCPU,QueryHistory,signal,GroupBy='exact') {
  const headers={'Content-Type':'application/json'}
  if (entry.catalog) headers['X-Escope-Catalog']=entry.catalog
  const body=JSON.stringify({Cluster:entry.id,MinCPU,QueryHistory,GroupBy})
  const res=await fetch('/api/tools/'+recurringTool,{method:'POST',body,headers,signal})
  if (!res.ok) throw Error('Query history unavailable. Refresh to retry.')
  return res.json()
}

export async function markRecurring(root,plot,entry,points,selected,minCPU=entry.data.cluster.raw.Thresholds.HighCPUThreshold,groupBy='exact') {
  const recent=entry.history.filter(p=>p.at>=points[0].at && p.at<=points.at(-1).at)
  const window=queryWindow(entry,minCPU,recent)
  if (window.filter(p=>p.Nodes.some(n=>n.Queries?.Rows?.length)).length<minimumSamples) return
  try {
    const report=await loadReport(entry,minCPU,window,undefined,groupBy)
    if (!root.contains(plot) || !report.Rows.length) return
    const rows=new Map(report.Rows.map(r=>[r.Fingerprint,r]))
    for (const point of points) point.recurring=rows
    const button=root.querySelector('[data-recurring]')
    if (button) button.textContent=(groupBy==='pattern'?'Recurring patterns':'Recurring queries')+' · '+number(rows.size)
    selected()
  } catch {}
}

function targets(row) {
  const indices=esc(row.Indices?.join(', '))
  const requested=row.Targets?.length?'Requested '+esc(row.Targets.join(', ')):''
  return [indices,requested].filter(Boolean).join(' · ') || 'Index unavailable'
}

function occurrence(hit,fp) {
  const variants=hit.Variants?.length?`<small class="query-variants">${esc(hit.Variants.map(fp=>'#'+fp).join(' · '))}</small>`:''
  return `<button class="query-hit" data-query-at="${hit.At}" data-query-node="${esc(hit.NodeID)}" data-match="${esc(fp)}">
    <time>${time(hit.At)}</time><strong title="${esc(hit.NodeID)}">${esc(hit.Node)}</strong><span>${targets(hit)}${variants}</span>
    <b>${percent(hit.CPU)} CPU</b><small>${elapsed(hit.LongestMS)}</small>${icon('arrow',15)}</button>`
}

function rankedQuery(row,report,window,open) {
  const seen=new Set(row.Sightings.map(h=>h.At))
  const strip=window.map(p=>`<i class="${seen.has(p.At)?'match':p.Nodes.length?'hot':''}"></i>`).join('')
  return `<details data-pattern="${esc(row.Fingerprint)}" ${open?'open':''}>
    <summary>
      <div class="query-description"><strong>${esc(row.Summary)}</strong>
        <span>${targets(row)}</span>
        <small>${row.Variants?.length?plural(row.Variants.length,'variant')+' · Pattern ':''}#${esc(row.Fingerprint)} · ${esc(row.Nodes.join(', '))}</small>
      </div>
      <div class="query-frequency">
        <b>${number(row.Samples)} / ${number(report.CapturedSamples)}</b> ${report.MinCPU?'high CPU samples':'samples'}
        <div class="query-strip" aria-hidden="true">${strip}</div>
        <span>${number(row.Requests)} requests · ${number(row.Nodes.length)} ${row.Nodes.length===1?'node':'nodes'}</span>
      </div>
      <div class="query-peak"><b>Peak CPU ${percent(row.PeakCPU)}</b><span>Longest ${elapsed(row.LongestMS)}</span><small>Last ${time(row.LastAt)}</small></div>
      ${icon('down',16)}
    </summary>
    <div class="query-hits">${open?row.Sightings.map(hit=>occurrence(hit,row.Fingerprint)).join(''):''}</div>
  </details>`
}

export function recurrenceList(report,window,filter='',expanded='') {
  const notes=[]
  if (report.MissingCaptures) notes.push(plural(report.MissingCaptures,'missing node capture'))
  if (report.TruncatedCaptures) notes.push(plural(report.TruncatedCaptures,'capped node capture'))
  if (report.MissingPatterns) notes.push(plural(report.MissingPatterns,'search observation')+' without pattern data')
  if (report.Unidentified) notes.push(plural(report.Unidentified,'search observation')+' without a fingerprint')
  const coverage=notes.length?`<p class="query-note">Partial coverage · ${notes.join(' · ')}</p>`:''
  const range=report.Samples?time(report.From)+' – '+time(report.To)+' · '+sampleCount(report.Samples):'Waiting for CPU samples'
  const subject=report.GroupBy==='pattern'?(report.Rows.length===1?'pattern':'patterns'):(report.Rows.length===1?'query':'queries')
  const heading=`<div class="query-period"><strong>${number(report.Rows.length)} recurring ${subject}</strong><span>${range}</span></div>
    <p>Task data at ${number(report.CapturedSamples)} of ${number(report.HighSamples)} samples with node CPU ≥ ${percent(report.MinCPU)}</p>${coverage}`
  const rows=report.Rows.filter(row=>!filter || [row.Summary,'#'+row.Fingerprint,...(row.Variants||[]).map(fp=>'#'+fp),...row.Nodes,...(row.Indices||[]),...(row.Targets||[])].some(v=>v.toLowerCase().includes(filter)))
  if (!rows.length) {
    const why=report.Rows.length?'No matching queries.':!report.HighSamples?'No node reached the CPU threshold.':
      !report.CapturedSamples && report.MissingPatterns?'Choose Exact query or collect new samples for pattern grouping.':
      report.CapturedSamples<minimumSamples?'Waiting for two samples with task data.':'No query repeated across the selected samples.'
    const lower=report.MinCPU && !report.Rows.length?' <button class="link" data-all-cpu>Include all CPU levels</button>':''
    return heading+`<div class="query-empty">${why}${lower}</div>`
  }
  return heading+rows.map(row=>rankedQuery(row,report,window,row.Fingerprint===expanded)).join('')
}

export function recurringQueries(ctx) {
  const {entry,selection,content,el,changed,signal}=ctx
  let threshold=selection.minCPU ?? entry.data.cluster.raw.Thresholds.HighCPUThreshold
  content.innerHTML=group(choose('query-group','Group by',groupChoices,selection.groupBy || 'exact')+
    field('query-cpu','Minimum CPU (%)',threshold,`type="number" min="0" max="${maxCPU}" step="1" required`)+
    field('query-filter','Find a query, node or index','','type="search" placeholder="Filter results…"'))+
    box('','<div id="recurring-list" aria-live="polite">Reading query history…</div>')
  const mode=el('query-group'),input=el('query-cpu'),list=el('recurring-list'),filter=el('query-filter')
  let report,window,version=0,locate=selection.fingerprint
  function draw() {
    if (!report) return
    const active=list.contains(document.activeElement)?document.activeElement:null
    const key=active?.closest('details')?.dataset.pattern
    const top=list.querySelector('details[open] .query-hits')?.scrollTop
    list.innerHTML=recurrenceList(report,window,filter.value.trim().toLowerCase(),selection.fingerprint)
    const hits=list.querySelector('details[open] .query-hits')
    if (hits && top) hits.scrollTop=top
    if (key) {
      const item=[...list.querySelectorAll('details')].find(d=>d.dataset.pattern===key)
      const match=item && [...item.querySelectorAll('.query-hit')].find(hit=>
        hit.dataset.queryAt===active.dataset.queryAt && hit.dataset.queryNode===active.dataset.queryNode)
      const target=match || item?.querySelector('summary')
      target?.focus({preventScroll:true})
    }
    if (hits && locate) {
      hits.closest('details').scrollIntoView({block:'nearest'})
      locate=null
    }
  }
  async function load() {
    const current=++version
    const samples=queryWindow(entry,threshold)
    try {
      const data=await loadReport(entry,threshold,samples,signal,mode.value)
      if (signal.aborted || current!==version) return
      report=data
      window=samples
      draw()
    } catch (error) {
      if (signal.aborted || current!==version) return
      report=null
      list.textContent=error.message
    }
  }
  mode.onchange=()=>{
    selection.groupBy=mode.value
    delete selection.fingerprint
    locate=null
    filter.value=''
    report=null
    list.textContent='Reading query history…'
    changed()
    load()
  }
  input.onchange=()=>{
    if (!input.checkValidity()) {
      ctx.tell('Enter a minimum CPU value between 0 and 100.', true)
      return
    }
    ctx.tell('')
    selection.minCPU=threshold=input.valueAsNumber
    changed()
    load()
  }
  filter.oninput=draw
  list.onclick=e=>{
    if (e.target.closest('[data-all-cpu]')) {
      input.value=0
      input.onchange()
      return
    }
    const item=e.target.closest('summary')?.parentElement
    if (!item) return
    e.preventDefault()
    const previous=list.querySelector('details[open]')
    if (previous) previous.open=false
    if (item===previous) delete selection.fingerprint
    else {
      const fp=item.dataset.pattern
      selection.fingerprint=fp
      const row=report.Rows.find(r=>r.Fingerprint===fp)
      item.querySelector('.query-hits').innerHTML=row.Sightings.map(hit=>occurrence(hit,fp)).join('')
      item.open=true
    }
    changed()
  }
  ctx.update=load
  return load()
}
