import {esc,number,percent,time,icon,sampleCount} from './ui.js'
import {workerIdentity,highShare,elevatedShare,recurringSamples,cpuSampleGap} from './thread-model.js'

export const sampleLimit=360
const stripLength=60
const visibleWorkers=8
const stamp=at=>new Date(at).toLocaleString(undefined,{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit',second:'2-digit'})
const keyOf=(entry,node)=>'escope.cpu.'+JSON.stringify([entry.alias,entry.data.cluster.raw.ClusterUUID || entry.data.cluster.raw.Health.ClusterName,node.raw.ID || node.name])

function readHistory(key) {
  try {
    const {samples,workers}=JSON.parse(localStorage.getItem(key))
    return samples.slice(-sampleLimit).map(([at,rows,jvmAt,interval])=>({
      at,jvmAt,interval,rows:rows.map(([id,value])=>({...workers[id],value}))
    })).filter(s=>Number.isFinite(s.at) && s.rows.every(t=>typeof t.name==='string' && Number.isFinite(t.value)))
  } catch {return []}
}

function persist(history) {
  const workers=[],ids=new Map()
  const samples=history.samples.map(s=>[s.at,s.rows.map(({value,...row})=>{
    const key=JSON.stringify(row)
    if (!ids.has(key)) ids.set(key,workers.push(row)-1)
    return [ids.get(key),value]
  }),s.jvmAt,s.interval])
  try {
    localStorage.setItem(history.key,JSON.stringify({samples,workers}))
    history.temporary=false
  } catch {history.temporary=true}
}

function historyFor(entry,node) {
  entry.workerHistory ||= new Map()
  const key=keyOf(entry,node)
  if (!entry.workerHistory.has(key)) entry.workerHistory.set(key,{key,samples:readHistory(key)})
  return entry.workerHistory.get(key)
}

export function jvmThreads(entry,id) {
  const {samples}=historyFor(entry,{raw:{ID:id}})
  return new Map(samples.filter(s=>Number.isFinite(s.jvmAt)).map(s=>[s.jvmAt,s]))
}

export function rememberThreads(entry,sample,jvmAt) {
  if (!entry.data) return
  const byNode=new Map()
  for (const {node,nodeID,session,name,label,value,frame} of sample?.rows || []) {
    const id=nodeID || node
    if (!byNode.has(id)) byNode.set(id,[])
    byNode.get(id).push({session,name,label,value,frame})
  }
  for (const node of entry.data.nodes) {
    const history=historyFor(entry,node)
    const id=sample?.blocks?.has(node.raw.ID)?node.raw.ID:node.name
    if (sample?.blocks?.has(id) && history.samples.at(-1)?.at!==sample.at) {
      const rows=byNode.get(id) || []
      const linked=node.raw.ID===id && sample.report?.message!=='Unrecognized thread sample.'
      history.samples.push({at:sample.at,rows,jvmAt:linked?jvmAt:undefined,interval:sample.report?.interval})
      if (history.samples.length>sampleLimit) history.samples.shift()
      persist(history)
    }
    delete node.pastHot
    if (!node.hot && history.samples.some(s=>s.rows.some(t=>t.value>=highShare))) {
      node.pastHot=rankWorkers(history.samples,entry.period).find(w=>w.hot>=recurringSamples)
    }
  }
}

export function rankWorkers(samples,period) {
  const workers=new Map()
  const gap=cpuSampleGap(period)
  for (const [index,sample] of samples.entries()) {
    for (const t of sample.rows) {
      const key=JSON.stringify([t.session,t.name])
      if (!workers.has(key)) workers.set(key,{key,name:t.name,hot:0,peak:-1,readings:[],streak:0,longest:0})
      const w=workers.get(key)
      if (t.value>=w.peak) {
        w.peak=t.value
        w.label=t.label
        w.peakAt=sample.at
      }
      if (t.value>=highShare) {
        w.hot++
        w.streak=w.lastIndex===index-1 && sample.at-w.lastHot<=gap?w.streak+1:1
        w.longest=Math.max(w.longest,w.streak)
        w.lastHot=sample.at
      } else w.streak=0
      w.lastIndex=index
      w.readings.push({at:sample.at,value:t.value,index})
    }
  }
  return [...workers.values()].sort((a,b)=>b.hot-a.hot || b.peak-a.peak || b.readings.length-a.readings.length)
}

function sampleStrip(worker,samples) {
  const values=new Map(worker.readings.map(r=>[r.index,r.value]))
  const start=Math.max(0,samples.length-stripLength)
  return `<span class="sample-strip" aria-label="Worker CPU over the last ${sampleCount(samples.length-start)}, oldest first">${
    samples.slice(start).map(({at},i)=>{
      const value=values.get(i+start)
      const level=value==null?'absent':value>=highShare?'hot':value>=elevatedShare?'warm':'seen'
      return `<i class="${level}" title="${time(at)} · ${value==null?'Not reported':percent(value)+' CPU'}"></i>`
    }).join('')
  }</span>`
}

function workerRow(w,samples) {
  const label=[w.label,workerIdentity(w.name)].join(' · ')
  const last=w.lastHot?`Last hot ${stamp(w.lastHot)}`:`Last seen ${stamp(w.readings.at(-1).at)}`
  const now=w.lastIndex===samples.length-1?percent(w.readings.at(-1).value):'Not reported'
  return `<details class="worker-history" data-worker="${esc(w.key)}">
    <summary><span class="worker-title">${icon('right',14)}<b>${esc(label)}</b><strong class="${w.hot?'high':''}">${percent(w.peak)} peak</strong></span>
    ${sampleStrip(w,samples)}
    <span class="worker-line">${number(w.hot)} hot · ${number(w.readings.length)} appearance${w.readings.length===1?'':'s'}</span>
    <small>${last}</small></summary>
    <div class="worker-facts">
    <p>Latest sample · ${now}<br>Peak · ${stamp(w.peakAt)}<br>Longest hot streak · ${w.longest}</p>
    <div class="worker-log">${w.readings.slice().reverse().map(r=>
      `<div><time>${stamp(r.at)}</time><b class="${r.value>=highShare?'high':''}">${percent(r.value)}</b></div>`).join('')}</div>
    </div></details>`
}

export function mountHistory(root,entry,selection) {
  const toggle=root.querySelector('.history-toggle'),resample=root.querySelector('.resample')
  const live=root.querySelector('.thread-live'),panel=root.querySelector('.thread-history')
  let showAll=false,onlyHot=false
  function render() {
    if (panel.hidden) return
    const node=selection()
    const targets=(entry.data?.nodes || []).filter(n=>!node || n.raw.ID===node)
    const opened=new Set([...panel.querySelectorAll('details[open]')].map(d=>d.dataset.worker))
    const positions=new Map([...panel.querySelectorAll('details[open]')].map(d=>[d.dataset.worker,d.querySelector('.worker-log').scrollTop]))
    panel.innerHTML=`<div class="history-label"><b>CPU history</b><button class="link" data-history="hot" aria-pressed="${onlyHot}">${onlyHot?'All workers':'Hot only'}</button></div>`+
      targets.map(n=>{
        const {samples,temporary}=historyFor(entry,n)
        const workers=rankWorkers(samples,entry.period).filter(w=>!onlyHot || w.hot)
        const range=samples.length ? `${time(samples[0].at)} – ${time(samples.at(-1).at)}` : 'Waiting for CPU samples'
        const readings=samples.map((s,index)=>({index,value:s.rows.length?Math.max(...s.rows.map(t=>t.value)):null}))
        const visible=showAll?workers:workers.slice(0,visibleWorkers)
        return `<section>${node?'':`<h3>${esc(n.name)}</h3>`}
          <div class="history-label"><small>${range}</small><small>${sampleCount(samples.length)}</small></div>
          ${samples.length?`<small>Peak worker CPU · last ${sampleCount(Math.min(stripLength,samples.length))}</small>${sampleStrip({readings},samples)}`:''}
          ${temporary?'<p>Browser storage unavailable. History stays in this tab.</p>':''}
          ${visible.map(w=>workerRow(w,samples)).join('') || `<p>${onlyHot?'No hot workers in this period.':'No workers reported in these samples.'}</p>`}
          ${workers.length>visibleWorkers?`<button class="link" data-history="more">${showAll?'Show fewer':'Show all '+workers.length+' workers'}</button>`:''}
          ${samples.length?`<button class="link clear-cpu" data-history="clear" data-id="${esc(n.raw.ID)}">Clear node history</button>`:''}
        </section>`
      }).join('')
    panel.querySelectorAll('details').forEach(d=>{
      d.open=opened.has(d.dataset.worker)
      if (d.open) d.querySelector('.worker-log').scrollTop=positions.get(d.dataset.worker)
    })
  }
  panel.onclick=e=>{
    const d=e.target.closest('[data-history]')?.dataset
    if (!d) return
    if (d.history==='clear') {
      const n=entry.data.nodes.find(n=>n.raw.ID===d.id)
      if (!n || !confirm(`Clear CPU history for ${n.name} in this browser?`)) return
      const history=historyFor(entry,n)
      history.samples=[]
      delete n.pastHot
      persist(history)
    }
    if (d.history==='more') showAll=!showAll
    if (d.history==='hot') onlyHot=!onlyHot
    render()
  }
  toggle.onclick=()=>{
    panel.hidden=!panel.hidden
    live.hidden=resample.hidden=!panel.hidden
    toggle.innerHTML=panel.hidden?icon('clock',15)+'History':icon('back',15)+'Live'
    toggle.setAttribute('aria-expanded',String(!panel.hidden))
    render()
  }
  return render
}
