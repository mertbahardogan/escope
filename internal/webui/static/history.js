import {jvmThreads} from './thread-history.js'
import {jvmLabel,heapChange} from './jvm.js'
import {esc,number,percent} from './ui.js'
import {series,metricTone,applyForecast,historyLimit} from './model.js'
import {cachePercent,cacheLimit,cacheETA} from './caches.js'
import {mountChart,sparkline} from './metrics.js'
import {group,action,box,choose,options,grid,quantity,download} from './workbench.js'
import {capturePressure,applyPressureForecast} from './pressure.js'

const limit=1440
const forecastWindow=12, forecastBatch=1000, minimumForecastSamples=4
const keys=['cpu','cpuAvg','cachePeak','heap','memory','disk','search','indexing','gcPressurePeak']
const ranges=[['0','All samples'],['5','5 minutes'],['30','30 minutes'],['60','1 hour'],['360','6 hours']]
const minute=60000

const extraPointKeys=['cpuNode','heapPeak','heapNode','diskPeak','diskNode','gcPressureNode']

function compact(entry) {
  const {point,cluster}=entry.data
  const sample=Object.fromEntries(['at',...keys,'cacheNode',...extraPointKeys].map(k=>[k,point[k]]))
  const slots=new Map(entry.historyNodes.map(([id],i)=>[id,i]))
  if (entry.error) sample.afterOutage=true
  sample.cacheValues=[]
  for (const {ID,Name,SearchPercent} of cluster.raw.VectorCache?.Nodes || []) {
    if (!ID) continue
    const slot=slots.get(ID) ?? entry.historyNodes.length
    slots.set(ID,slot)
    entry.historyNodes[slot]=[ID,Name]
    sample.cacheValues[slot]=SearchPercent ?? null
  }
  if (cluster.raw.JVM?.Nodes) {
    sample.jvm=[]
    sample.gcPressureNode=point.gcPressureNode
    for (const n of cluster.raw.JVM.Nodes) {
      const slot=slots.get(n.NodeID) ?? entry.historyNodes.length
      entry.historyNodes[slot]=[n.NodeID,n.Node]
      sample.jvm[slot]=[n.CPU,n.Heap,n.GCPercent,n.Collections,n.GCTimeMS,n.HeapUsedBytes,n.GCHeapDeltaBytes,n.GCHeapDeltaPoints,n.ElapsedMS]
    }
    const expired=entry.history.at(-historyLimit)
    if (expired) {
      delete expired.jvm
      delete expired.queries
    }
  }
  capturePressure(entry,sample)
  return sample
}

const retentionMS = 24 * 60 * 60 * 1000
const prune24h = samples => {
  const valid = samples.filter(p => Number.isFinite(p?.at))
  if (!valid.length) return []
  const newest = valid.reduce((max, p) => p.at > max ? p.at : max, valid[0].at)
  const cutoff = newest - retentionMS
  return valid.filter(p => p.at >= cutoff)
}

export function remember(entry) {
  const {ClusterUUID,Health}=entry.data.cluster.raw
  const prefix='escope.history.'
  const key=prefix+JSON.stringify([entry.alias,ClusterUUID || Health.ClusterName])
  const legacy=prefix+JSON.stringify([false,entry.alias,Health.ClusterName])
  let migrate=false
  if (entry.historyKey!==key) {
    entry.historyKey=key
    entry.history=[]
    entry.historyNodes=[]
    entry.pressureSources=[]
    entry.pressureState=[]
    try {
      const current=localStorage.getItem(key)
      const stored=JSON.parse(current ?? localStorage.getItem(legacy))
      migrate=current===null && Array.isArray(stored)
      if (Array.isArray(stored?.nodes) && stored.nodes.every(n=>Array.isArray(n) && n.every(v=>typeof v==='string'))) entry.historyNodes=stored.nodes
      if (Array.isArray(stored?.sources) && stored.sources.every(row=>Array.isArray(row) && row.length===4 && row.every(v=>typeof v==='string'))) entry.pressureSources=stored.sources
      if (Array.isArray(stored?.pressureState)) entry.pressureState=stored.pressureState.map(row=>Array.isArray(row) && row.length===4 && row.every(v=>v===null || Number.isFinite(v))?row:null)
      const samples=Array.isArray(stored)?stored:stored?.samples
      if (Array.isArray(samples)) entry.history=prune24h(samples).slice(-limit)
        .map(p=>Object.hasOwn(p,'cpuAvg') ? p : {...p,cpu:null,cpuAvg:p.cpu ?? null})
    } catch {}
  }
  entry.history.push(compact(entry))
  entry.history=prune24h(entry.history)
  if (entry.history.length>limit) entry.history.shift()
  persist(entry)
  if (migrate && !entry.temporary) {
    try {localStorage.removeItem(legacy)} catch {}
  }
}

function persist(entry) {
  try {
    localStorage.setItem(entry.historyKey,JSON.stringify({nodes:entry.historyNodes,sources:entry.pressureSources,pressureState:entry.pressureState,samples:entry.history}))
    entry.temporary=false
  } catch {entry.temporary=true}
}

export function rememberQueries(entry,capture,at) {
  const sample=entry.history.at(-1)
  if (sample?.at!==at || !sample.jvm || !capture?.Nodes) return
  sample.queries=sample.jvm.map((reading,i)=>reading?capture.Nodes[entry.historyNodes[i][0]]?.Queries:null)
  persist(entry)
}

export function jvmSamples(entry,points,id) {
  const slot=entry.historyNodes.findIndex(([key])=>key===id)
  const thresholds=entry.data.cluster.raw.Thresholds
  const window=points.slice(-historyLimit)
  const start=window.findIndex(p=>Array.isArray(p.jvm))
  if (start<0 || slot<0) return []
  const captures=jvmThreads(entry,id)
  return window.slice(start).map(p=>{
    const [cpu,heap,gcPressure,collections,gcMS,heapBytes,heapDeltaBytes,heapDeltaPoints,elapsedMS]=p.jvm?.[slot] || []
    return {at:p.at,queries:p.queries?.[slot],threads:captures.get(p.at),awaiting:entry.awaitingThreads && p.at===entry.data.point.at,
      thresholds,cpu,heap,gcPressure,collections,gcMS,heapBytes,heapDeltaBytes,heapDeltaPoints,elapsedMS,
      breakBefore:!!p.afterOutage || gcPressure==null,gcPressurePeak:gcPressure}
  })
}

export function cacheSamples(entry,points,id) {
  if (!id) return points
  const slot=entry.historyNodes.findIndex(([key])=>key===id)
  const name=entry.historyNodes[slot]?.[1]
  return points.map(p=>({at:p.at,cachePeak:p.cacheValues?.[slot] ?? null,cacheNode:name}))
}

export function forecastWindowFor(entry) {
  const recent=entry.history.slice(-forecastWindow)
  const samples=recent.slice(Math.max(0,recent.findLastIndex(p=>p.afterOutage)))
  const Times=samples.map(p=>p.at)
  const values=[]
  const noBudget=new Set(entry.data.nodes.filter(n=>n.cacheAlert?.critical && n.vectorCache.SearchPercent==null).map(n=>n.raw.ID))
  entry.historyNodes.forEach(([id],i)=>{
    const current=samples.at(-1)?.cacheValues?.[i]
    if (!Number.isFinite(current) && !noBudget.has(id)) return
    const series=samples.map(p=>p.cacheValues?.[i] ?? null)
    if (noBudget.has(id) || current>=cacheLimit || series.some(v=>v!=null && v!==current)) values.push([id,series])
  })
  return {Times,values,noBudget}
}

export function pressureWindowFor(entry) {
  const recent=entry.history.slice(-forecastWindow)
  const Times=recent.map(p=>p.at)
  const values=[]
  entry.pressureState?.forEach((state,slot)=>{
    if (!state) return
    const current=recent.at(-1)?.usage?.[slot]
    if (!(current>0)) return
    if (current<cacheLimit && (Times.length<minimumForecastSamples || !(current>recent.at(-2)?.usage?.[slot]))) return
    const since=state[3]
    const series=recent.map(p=>p.at>=since?p.usage?.[slot] ?? null:null)
    values.push([slot,series])
  })
  return {Times,values}
}

async function project(entry,signal,action,Window) {
  const headers={'Content-Type':'application/json'}
  if (entry.catalog) headers['X-Escope-Catalog']=entry.catalog
  const body=JSON.stringify({Cluster:entry.id,Window})
  const res=await fetch('/api/tools/'+action,{method:'POST',signal,headers,body})
  if (!res.ok) throw Error()
  return res.json()
}

export async function forecastPressure(entry,signal) {
  const {Times,values}=pressureWindowFor(entry)
  const data=entry.data, history=entry.history
  entry.pressureForecastError=false
  if (!values.length) return
  const forecast=Object.create(null)
  try {
    for (let i=0;i<values.length;i+=forecastBatch) {
      const Values=Object.fromEntries(values.slice(i,i+forecastBatch))
      Object.assign(forecast,await project(entry,signal,'pressure-forecast',{Times,Values}))
    }
    if (!signal.aborted && entry.data===data && entry.history===history) applyPressureForecast(entry,forecast)
  } catch {
    if (!signal.aborted) entry.pressureForecastError=true
  }
}

export async function forecastCache(entry,signal) {
  const {Times,values,noBudget}=forecastWindowFor(entry)
  if (!values.length) return
  const data=entry.data, history=entry.history
  const forecast={Nodes:Object.create(null)}
  try {
    for (let i=0;i<values.length;i+=forecastBatch) {
      const Values=Object.fromEntries(values.slice(i,i+forecastBatch))
      const NoBudget=Object.fromEntries(Object.keys(Values).filter(id=>noBudget.has(id)).map(id=>[id,true]))
      const {FirstID,Nodes}=await project(entry,signal,'cache-forecast',{Times,Values,NoBudget})
      Object.assign(forecast.Nodes,Nodes)
      if (FirstID && (!forecast.FirstID || Nodes[FirstID].SecondsToFull<forecast.Nodes[forecast.FirstID].SecondsToFull)) forecast.FirstID=FirstID
    }
    if (!signal.aborted && entry.data===data && entry.history===history && forecast.FirstID) applyForecast(data,forecast)
  } catch {
    if (!signal.aborted) {
      (data.cluster.raw.Unavailable ||= []).push('vector cache forecast')
      applyForecast(data,null)
    }
  }
}

function nodeList(entry) {
  const seen=new Set(), repeated=new Set()
  for (const [,name] of entry.historyNodes) {
    if (seen.has(name)) repeated.add(name)
    seen.add(name)
  }
  return entry.historyNodes.map(([id,name])=>[id,repeated.has(name)?name+' · '+id:name])
}

function trends(nodes,points,selected,forecasts) {
  const rows=nodes.map(([id,name],slot)=>{
    const samples=points.map(p=>({at:p.at,cachePeak:p.cacheValues?.[slot]}))
    const values=samples.map(s=>s.cachePeak).filter(Number.isFinite)
    return {id,name,samples,forecast:forecasts.get(id),peak:Math.max(...values),last:samples.at(-1)?.cachePeak}
  }).filter(r=>Number.isFinite(r.peak)).sort((a,b)=>b.peak-a.peak)
  if (!rows.length) return ''
  return box('Vector cache by node',`<div class="node-trends">${rows.map(r=>
    `<button data-trend="${esc(r.id)}" aria-pressed="${r.id===selected}">
      <span title="${esc(r.name)}">${esc(r.name)}</span>
      <strong class="${r.last>cacheLimit?'over-budget':''}">${esc(cachePercent(r.last))}</strong>
      ${sparkline('cachePeak',r.samples)}
      <small class="${r.peak>cacheLimit?'over-budget':''}">Peak ${esc(cachePercent(r.peak))}</small>
      ${r.forecast?`<small class="cache-prediction ${r.forecast.SecondsToFull?'':'over-budget'}">${r.forecast.SecondsToFull?'↑ To 100% ':''}${esc(cacheETA(r.forecast))}</small>`:''}</button>`).join('')}</div>`)
}

const csvText=str=>'"'+String(str ?? '').replace(/^[=+@-]/,"'$&").replaceAll('"','""')+'"'
export function historyCSV(points,nodes) {
  const numeric=v=>Number.isFinite(v)?v:''
  const headers=metric=>nodes.map(([id,name])=>csvText(`${metric} ${name} (${id})`))
  return [['timestamp,max_cpu_pct,avg_cpu_pct,max_vector_cache_pct,heap_pct,memory_pct,disk_pct,search_per_second,index_per_second,max_gc_pressure_pct,peak_gc_node',
    ...headers('gc_pressure_pct'),'peak_cache_node',...headers('vector_cache_pct')].join(','),
    ...points.map(p=>[new Date(p.at).toISOString(),...keys.map(k=>numeric(p[k])),csvText(p.gcPressureNode),
      ...nodes.map((_,i)=>numeric(p.jvm?.[i]?.[2])),csvText(p.cacheNode),...nodes.map((_,i)=>numeric(p.cacheValues?.[i]))].join(','))].join('\n')
}

export function jvmCSV(points,id) {
  return ['timestamp,node_id,cpu_pct,heap_pct,gc_pressure_pct,collections,gc_ms,heap_used_bytes,gc_heap_delta_bytes,gc_heap_delta_pp,interval_ms,queries',
    ...points.map(p=>[new Date(p.at).toISOString(),csvText(id),p.cpu,p.heap,p.gcPressure,p.collections,p.gcMS,p.heapBytes,p.heapDeltaBytes,p.heapDeltaPoints,p.elapsedMS,csvText(p.queries?JSON.stringify(p.queries):'')].join(','))].join('\n')
}

export function history(ctx) {
  const {content,entry,el,on,value,selection}=ctx
  const titles=keys.map(k=>series[k].label)
  const choices=[['jvm',jvmLabel],...keys.map(k=>[k,k==='cachePeak'?'Vector page cache':series[k].label])]
  content.innerHTML=box('',group(choose('history-series','Metric',choices,'heap')+
    choose('history-node','Node',[])+choose('history-range','Time range',ranges),action('export','Export CSV')+action('clear-history','Clear history','danger'))+
    '<div id="timeline"></div><p id="retention"></p>')+'<div id="trends"></div>'+box('Samples','<div id="readings"></div>')
  let points, nodeSamples
  function draw() {
    const key=value('history-series'), range=value('history-range'), cutoff=Date.now()-Number(range)*minute
    points=(entry.history || []).filter(p=>range==='0' || p.at>=cutoff)
    const cache=key==='cachePeak', gc=key==='gcPressurePeak', nodes=nodeList(entry)
    const picker=el('history-node')
    const combined=key==='jvm'
    picker.parentElement.hidden=!cache && !gc && !combined
    const nodeOptions=combined?nodes:[['','Cluster maximum'],...nodes]
    if (combined && selection.historyNode && !nodes.some(([id])=>id===selection.historyNode)) nodeOptions.unshift([selection.historyNode,'Node unavailable'])
    picker.innerHTML=options(nodeOptions,selection.historyNode)
    const id=(cache || gc || combined) && picker.value
    const thresholds=entry.data.cluster.raw.Thresholds
    let samples=points.map(p=>({...p,thresholds}))
    if (cache) samples=cacheSamples(entry,points,id)
    if (gc && id || combined) samples=jvmSamples(entry,points,id)
    nodeSamples=combined?samples:null
    const storedCount=entry.history?.length || 0
    const firstAt=entry.history?.[0]?.at
    const lastAt=entry.history?.at(-1)?.at
    const spanMin=firstAt && lastAt && lastAt>firstAt ? Math.max(1,Math.round((lastAt-firstAt)/minute)) : 0
    const spanText=spanMin?` · ~${spanMin>=60?Math.round(spanMin/6)/10+'h':spanMin+'m'} window`:''
    el('retention').hidden=false
    el('retention').textContent=entry.temporary
      ? `Tab-only · ${storedCount} samples (max 24h / ${limit} samples)`
      : `24h max retention (${limit} sample cap) · ${storedCount} saved${spanText} (last ${historyLimit} used for forecasts & queries).`
    const forecasts=new Map(entry.data.nodes.map(n=>[n.raw.ID,n.forecast]))
    mountChart(el('timeline'),key,samples,id?'node':'cluster',id?forecasts.get(id):entry.data.cluster.forecast,picker.selectedOptions[0]?.textContent || 'Node',selection,ctx.changed,entry,false)
    el('trends').innerHTML=cache?trends(nodes,points,id,forecasts):''
    if (combined) {
      const rows=samples.map(p=>[quantity(p.at,n=>new Date(n).toLocaleString()),
        ...['cpu','heap','gcPressure'].map(k=>quantity(p[k],percent,metricTone(k,p[k],thresholds))),
        quantity(p.collections,number),quantity(p.gcMS,number),heapChange(p),quantity(p.queries?.Total,number)])
      grid(el('readings'),['Local time','CPU','JVM heap','GC pressure','GCs','GC ms','Net heap after GC','Active searches'],rows.reverse(),false)
      return
    }
    const headers=gc?[...(id?[picker.selectedOptions[0].textContent]:[]),'Max GC pressure','Peak node']:cache?[...(id?[picker.selectedOptions[0].textContent]:[]),series.cachePeak.label,'Peak node']:titles
    const pct=v=>quantity(v,cachePercent,v>cacheLimit)
    const gcSamples=gc && id?new Map(samples.map(p=>[p.at,p.gcPressure])):null
    const gcValue=v=>quantity(v,series.gcPressure.format,metricTone('gcPressure',v,thresholds))
    const rows=points.map((p,i)=>{
      const cells=gc?[...(id?[gcValue(gcSamples.get(p.at))]:[]),gcValue(p.gcPressurePeak),p.gcPressureNode]:cache?[...(id?[pct(samples[i].cachePeak)]:[]),pct(p.cachePeak),p.cacheNode]:
        keys.map(k=>k==='cachePeak'?pct(p[k]):quantity(p[k],series[k].format,metricTone(k,p[k],thresholds)))
      return [quantity(p.at,n=>new Date(n).toLocaleString()),...cells]
    })
    grid(el('readings'),['Local time',...headers],rows.reverse(),false)
  }
  if (choices.some(([key])=>key===selection.series)) el('history-series').value=selection.series
  if (ranges.some(([key])=>key===selection.range)) el('history-range').value=selection.range
  el('history-series').onchange=el('history-range').onchange=el('history-node').onchange=function(){
    delete selection.sampleAt
    selection.series=value('history-series')
    selection.range=value('history-range')
    if (this===el('history-node')) selection.historyNode=value('history-node')
    draw()
    selection.historyNode=value('history-node')
    ctx.changed()
  }
  el('trends').onclick=e=>{
    const button=e.target.closest('[data-trend]')
    if (!button) return
    el('history-node').value=button.dataset.trend
    el('history-node').onchange()
  }
  on('export',()=>download('escope-history.csv',nodeSamples?jvmCSV(nodeSamples,value('history-node')):historyCSV(points,entry.historyNodes)))
  on('clear-history',()=>{
    if (confirm(`Clear stored history for ${entry.label} on this browser?`)) {
      entry.history=[]
      entry.historyNodes=[]
      entry.pressureSources=[]
      entry.pressureState=[]
      applyPressureForecast(entry)
      for (const target of [entry.data.cluster,...entry.data.nodes]) delete target.pressure.recent
      applyForecast(entry.data,null)
      delete selection.sampleAt
      selection.historyNode=''
      ctx.changed()
      persist(entry)
      draw()
    }
  })
  ctx.update=draw
  draw()
}
