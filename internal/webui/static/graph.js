import {$, icon, esc, title, percent, number, size, bytes, getIncludeSystem} from './ui.js'
import {cachePercent,fitText,cacheETA,forecastDetail} from './caches.js'
import {roles, measures, vectorCacheMetric, healthLabels, clusterStatus,resourceStatus,metricTone,visibleIssues} from './model.js'
import {issueTarget,issueCount} from './issues.js'

import {pressureLinks,pressureTarget} from './pressure.js'

const radialLimit=6, stackedWidth=572
const zoomStep = 1.2, minZoom = .45, maxZoom = 4
let fitScale=1
const camera = {x: 0, y: 0, scale: 1}
let drag
let preventClick = false

export function fit() {
  Object.assign(camera, {x: 0, y: 0, scale: 1})
  transform()
}

function transform() {
  $('scene').style.transform = `translate(${camera.x}px,${camera.y}px) scale(${camera.scale})`
  $('viewport').classList.toggle('zoomed',camera.scale>1)
  $('scale').textContent = Math.round(camera.scale * 100) + '%'
}

function zoom(factor, x = 0, y = 0) {
  const next = Math.min(maxZoom/fitScale, Math.max(minZoom, camera.scale * factor))
  camera.x = x + (camera.x - x) * next / camera.scale
  camera.y = y + (camera.y - y) * next / camera.scale
  camera.scale = next
  transform()
}

export function initGraph() {
  const view = $('viewport')
  $('zoom').innerHTML = `<button title="Zoom out" aria-label="Zoom out" id="out">${icon('minus',16)}</button>
    <button title="Reset zoom" id="scale">100%</button>
    <button title="Zoom in" aria-label="Zoom in" id="in">${icon('plus',16)}</button>
    <button title="Fit graph" aria-label="Fit graph" id="fit">${icon('fit',16)}</button>`
  $('in').onclick = () => zoom(zoomStep)
  $('out').onclick = () => zoom(1 / zoomStep)
  $('fit').onclick = $('scale').onclick = fit
  $('expand').innerHTML = icon('expand')
  $('expand').onclick = () => {
    const full = document.body.classList.toggle('expanded')
    $('expand').innerHTML = icon(full ? 'reduce' : 'expand')
    $('expand').title = full ? 'Restore panels' : 'Expand graph'
    $('expand').setAttribute('aria-label', $('expand').title)
    fit()
  }
  view.addEventListener('wheel', e => {
    if (!e.ctrlKey && !document.body.classList.contains('expanded') && matchMedia('(max-width:850px)').matches) return
    e.preventDefault()
    const box = view.getBoundingClientRect()
    zoom(e.deltaY < 0 ? zoomStep : 1 / zoomStep, e.clientX - box.left - box.width / 2, e.clientY - box.top - box.height / 2)
  }, {passive: false})
  view.onpointerdown = e => {
    if (e.button !== 0) return
    preventClick = false
    drag = {x: e.clientX, y: e.clientY, start: {...camera}}
  }
  view.onpointermove = e => {
    if (!drag) return
    const dx = e.clientX - drag.x, dy = e.clientY - drag.y
    if (!preventClick && Math.hypot(dx, dy) < 5) return
    view.setPointerCapture(e.pointerId)
    preventClick = true
    view.classList.add('dragging')
    camera.x = drag.start.x + dx
    camera.y = drag.start.y + dy
    transform()
  }
  view.onpointerup = view.onpointercancel = () => {
    drag = null
    view.classList.remove('dragging')
  }
  view.onclick = e => {
    if (preventClick && e.detail) e.stopPropagation()
    preventClick = false
  }
}

export const defaultFilters = () => ({layer:'nodes', roles:new Set(['data']), warnings:false})

const isSystemIndex = (m, item) => m.cluster.raw.SystemIndices?.[item.name] === true || String(item.name || '').startsWith('.')

export function spokes(m, focus, filters,includeCache=false) {
  const showSys = getIncludeSystem()
  switch (focus.kind) {
    case 'node': return [...focus.indices].filter(i => showSys || !isSystemIndex(m, i)).sort((a, b) => a.name.localeCompare(b.name))
    case 'index': return [...focus.shards].sort((a,b) => Number(a.raw.State === 'STARTED') - Number(b.raw.State === 'STARTED'))
    case 'shard': return [focus.index, focus.node].filter(Boolean)
  }
  const items = filters.layer === 'indices' ? m.indices.filter(i => showSys || !isSystemIndex(m, i)) : m.nodes
  const filtered = items.filter(n => (!n.groups || n.groups.some(r => filters.roles.has(r))) && (!filters.warnings || visibleIssues(n,includeCache).length))
  return filtered
}

export function heatScale(nodes,metric) {
  let low=null,high=null
  for (const n of nodes) {
    const value=n[metric]
    if (!Number.isFinite(value)) continue
    if (low===null || value<low) low=value
    if (high===null || value>high) high=value
  }
  function color(node) {
    const value=node[metric]
    if (!Number.isFinite(value)) return 'var(--muted)'
    if (low===high) return 'var(--blue)'
    const fraction=Math.max(0,Math.min(1,(value-low)/(high-low)))
    if (fraction===0) return 'var(--mint)'
    if (fraction===1) return 'var(--red)'
    if (fraction===.5) return 'var(--gold)'
    const end=fraction<.5?'mint':'red'
    return `color-mix(in srgb,var(--${end}) ${Math.abs(2*fraction-1)*100}%,var(--gold))`
  }
  return {low,high,color}
}

const legendSteps=9
const levels=Array.from({length:legendSteps},(_,value)=>({value}))
const heatStops=levels.map(heatScale(levels,'value').color)
function heatLegend({low,high},metric) {
  const format=v=>esc(metric===vectorCacheMetric?cachePercent(v):percent(v))
  if (low===null) return '<span>No measurements</span>'
  if (low===high) return `<span class="blue heat-range"><i class="dot"></i>${format(low)} · No spread</span>`
  return `<span class="heat-range" title="Lowest to highest across matching nodes">Range ${format(low)}<i>${heatStops.map(color=>`<b style="background:${color}"></b>`).join('')}</i>${format(high)}</span>`
}

function resourceCaption(item, metric) {
  if (item.kind==='node' && metric===vectorCacheMetric) {
    const n=item.vectorCache
    if (!n || n.SearchBytes==null || n.Budget==null) return 'Vector search cache estimate unavailable'
    return `Vector search · ${cachePercent(n.SearchPercent)} · ${bytes(n.SearchBytes)} of ${bytes(n.Budget)} · ${fitText(n.SearchFit,n.SearchShortfall,n.SearchRemainingBytes)} · Full store ${cachePercent(n.FullPercent)}`
  }
  if (item.kind==='node' && metric==='cpu' && item.raw.AvailableProcessors>0) {
    return `${percent(item.cpu)} · ${number(item.raw.AvailableProcessors)} CPUs`
  }
  if (item.kind === 'node') return percent(item[metric]) + ' ' + (metric === 'heap' ? 'heap' : metric === 'cpu' ? 'CPU' : measures[metric].toLowerCase())
  if (item.kind === 'index') return size(item.raw.StoreSize) + ' · ' + number(item.shards.length) + (item.shards.length===1?' shard':' shards')
  return item.raw.Node || title(item.raw.State)
}

const forecastClass=p=>p ? (p.SecondsToFull?' cache-rising':' cache-full') : ''
const forecastTitle=p=>esc(p.name+' · '+forecastDetail(p)+' · Open vector cache history')

function vertex(item, metric, x, y, heat, hub = false) {
  const role = item.role || item.kind
  const vector=metric===vectorCacheMetric
  const level=resourceStatus(item,vector)
  const critical=level==='red',warning=level==='yellow'
  const finding=visibleIssues(item,vector)[0]
  const summary=finding?.cause || finding?.brief || finding?.label || (item.kind==='shard' && (warning || critical)?item.raw.State:'')
  const tone = critical ? 'red' : warning ? 'yellow' : role
  const name = esc(item.name), detail = hub ? '' : esc(resourceCaption(item, metric))
  const value = item[metric]
  const arc = value != null && !hub ? `<svg class="ring" viewBox="0 0 60 60"><circle class="track" cx="30" cy="30" r="28"/><circle cx="30" cy="30" r="28" pathLength="100" stroke-dasharray="${Math.min(value,100)} 100"/></svg>` : ''
  const status=!hub && (warning || critical) ? `<span class="indicator ${level}" aria-label="${healthLabels[level]}">${icon(critical?'critical':'issues',16)}</span>`:''
  const jump=finding?.pressure?' '+pressureTarget(finding.pressure,item.raw.ID,item.pressure[finding.pressure]?.name):''
  const reason=!hub && summary && !finding?.panel && !finding?.thread ? `<span class="vertex-reason ${level}"${jump}>${esc(summary)}</span>`:''
  const symbol = item.kind === 'cluster' ? 'hub' : role
  const gauge=item.kind==='node' && !hub
  const cache=gauge && metric===vectorCacheMetric
  const text=cache?cachePercent(value):percent(value)
  const usageTone=metricTone(cache?'cachePeak':metric,value,item.thresholds)
  const glyph=gauge ? `<span class="gauge measure ${usageTone}${cache?' cache-value':metric==='gcPressure'?' gc-value':''}" style="--digits:${text.length}">${esc(text)}</span>` : icon(symbol,hub?32:20)
  let caption=gauge?measures[metric]:detail
  if (gauge && (metric==='queue' || metric==='breaker')) caption=esc(item.pressure[metric]?.name || 'No finite limit')
  if (gauge && metric==='cpu') {
    if (item.raw.AvailableProcessors>0) caption=`${number(item.raw.AvailableProcessors)} CPUs`
    if (item.jvm?.SustainedCPU && finding?.signal!=='cpu') caption=`<span class="measure red">High ×${number(item.jvm.HighSamples)}</span>`
    if (metricTone('gcPressure',item.gcPressure,item.thresholds) && finding?.metric!=='gcPressure') caption+=` · <span class="measure ${metricTone('gcPressure',item.gcPressure,item.thresholds)}">GC ${percent(item.gcPressure)}</span>`
  }
  if (gauge && metric==='heap' && item.jvm?.RisingHeap) caption='<span class="measure yellow">Heap ↑ after GC</span>'
  if (cache) caption=item.vectorCache?.SearchRemainingBytes==null?'No estimate':bytes(item.vectorCache.SearchRemainingBytes)+' left'
  const alert=vector && item.cacheAlert
  const p=vector && item.forecast
  const forecast=p?`<small data-cache-chart class="cache-flag cache-time" title="${forecastTitle(p)}">${icon(p.PointsPerHour?'rising':'memory',14)}${p.SecondsToFull?'Cache '+esc(cacheETA(p))+' left':alert?.critical?esc(alert.caption):'Cache full'}</small>`:''
  const subtitle=forecast || (alert ? `<small class="cache-flag ${alert.critical?'search-short':'store-short'}">${icon('memory',14)}${alert.caption}</small>` : hub?'':`<small>${caption}</small>`)
  const secondary=gauge && !cache?['cpu','heap','disk'].filter(k=>k!==metric && k!==finding?.metric &&
    (k==='cpu' || k==='heap' && item.jvm?.RisingHeap || metricTone(k,item[k],item.thresholds))):[]
  const vitals=secondary.length?`<small class="node-vitals">${secondary.map(k=>
    `<span class="measure ${k==='heap' && item.jvm?.RisingHeap?'yellow':metricTone(k,item[k],item.thresholds)}">${k==='cpu'?'CPU':title(k)}${k==='heap' && item.jvm?.RisingHeap?' ↑':''} ${percent(item[k])}</span>`).join('')}</small>`:''
  const hot=item.hot?.[0]
  const heatStyle=gauge?';--tone:'+heat.color(item):''
  const cores=item.raw.AvailableProcessors>0 ? ' · '+number(item.raw.AvailableProcessors)+' logical CPU cores':''
  const recurring=hot ? ` · Recurring hot threads · ${esc(hot.label)} · ${percent(hot.value)} CPU · ${hot.streak} samples` : ''
  const earlier=item.pastHot?`<span class="hot-flag past" data-past title="Open CPU history · ${number(item.pastHot.hot)} earlier hot samples">${icon('clock',14)}${number(item.pastHot.hot)}</span>`:''
  const flame=hot ? `<span class="hot-flag" aria-label="Recurring hot threads, ${hot.streak} samples">${icon('flame',14)}${hot.streak}×</span>` : ''
  const tag=item.pressure?'div':'button'
  const open=item.pressure?`<button class="vertex-body" aria-label="Inspect ${name}">`:''
  const clusterHub=hub && item.kind==='cluster'
  const nodeHub=hub && item.kind==='node'
  const overview=nodeHub?`<small class="hub-vitals"><span class="measure ${metricTone('cpu',item.cpu,item.thresholds)}">CPU ${percent(item.cpu)}</span>
    <span class="measure ${item.jvm?.RisingHeap?'yellow':metricTone('heap',item.heap,item.thresholds)}">Heap${item.jvm?.RisingHeap?' ↑':''} ${percent(item.heap)}</span></small>`:''
  const maxCPU=clusterHub && item.point.cpuNode?`<button class="hub-cpu ${item.point.cpuHigh?'red':''}" data-key="node:${esc(item.point.cpuNode)}" data-metric="cpu" title="Hot threads · ${esc(item.point.cpuNode)}">
    <span>Max CPU <b>${percent(item.point.cpu)}</b></span> ${icon('right',13)}</button>`:''
  const close=item.pressure?'</button>'+maxCPU+pressureLinks(item,true,metric):''
  return `<${tag} class="vertex ${hub ? 'hub' : ''} ${tone}${heatStyle?' heated':''}${forecastClass(p)}" data-key="${esc(item.key)}" style="left:calc(50% + ${x}px);top:calc(50% + ${y}px)${heatStyle}" title="${name}${hub ? '' : ' · ' + detail}${summary?' · '+esc(summary):''}${cores}${recurring}${p?' · '+forecastTitle(p):''}${alert?' · '+esc(alert.detail):''}">
    ${open}${reason}<span class="orb">${arc}${glyph}${status}${flame || earlier}</span>
    <strong>${name}</strong>${subtitle}${vitals}${overview}${close}</${tag}>`
}

function edge(tone,x,y,color) {
  const path=`M0 0 C${x*.48} 0 ${x*.52} ${y} ${x} ${y}`
  return `<g class="${tone}"${color?` style="--tone:${color}"`:''}><path d="${path}"/></g>`
}

export function graphLayout(count,width,height,fleet=false,forecast=false,pressure=true,cardHeight=0) {
  const w=Math.max(width-32,1),h=Math.max(height-144,1)
  const dense=count>radialLimit && !fleet
  const cellW=fleet?(width<stackedWidth?304:368):dense?216:188
  const vertical=width<stackedWidth && count<=2
  const cellH=fleet?cardHeight || (vertical?470:540)+(forecast?32:0):dense?(pressure?188:106):(pressure?258:198)
  const hubW=fleet?176:216
  if (!count) return {positions:[],scale:1}
  if (vertical) {
    const hubH=fleet?88:pressure?176:112
    const scale=Math.min(1,w/cellW,h/(cellH*2+hubH))
    const gap=Math.max((cellH+hubH)*scale/2,h*(fleet?.28:.34))
    return {positions:count===1?[[0,gap]]:[[0,-gap],[0,gap]],scale,stacked:fleet}
  }
  const sideCount=Math.ceil(count/2)
  let cols=1
  if (count>radialLimit) {
    const capacity=c=>Math.min(1,w/(2*c*cellW+hubW),h/(Math.ceil(sideCount/c)*cellH))
    for (let c=2;c<=sideCount;c++) {
      if (capacity(c)>capacity(cols)) cols=c
      if (2*c*cellW+hubW>w && Math.ceil(sideCount/c)*cellH<h) break
    }
  }
  const rows=Math.ceil(sideCount/cols)
  const scale=Math.min(1,w/(2*cols*cellW+hubW),h/Math.max(cellH*rows,cellH))
  const first=cols===1?Math.min(w*.33,(w-cellW*scale)/2):((hubW+cellW)/2)*scale
  const step=rows===1?0:Math.min(cellH*scale*1.4,(h-cellH*scale)/(rows-1))
  const positions=Array.from({length:count},(_,i)=>{
    const side=i%2?1:-1,seq=Math.floor(i/2),col=Math.floor(seq/rows)
    const inCol=Math.min(rows,Math.floor((count+(i%2?0:1))/2)-col*rows)
    return [side*(first+col*cellW*scale),(seq%rows-(inCol-1)/2)*step]
  })
  return {positions,scale,dense}
}

export const clusterLayout=(count,w,h,forecast=false,cardHeight=0)=>graphLayout(count,w,h,true,forecast,true,cardHeight)

export function drawGraph(m, focus, filters, metric, trail) {
  const vector=metric===vectorCacheMetric
  const all = spokes(m, focus, filters,vector)
  const peers=focus.kind==='cluster' ? all : spokes(m,m.cluster,{...filters,layer:'nodes'},vector)
  const heat=heatScale(peers,metric)
  const view = $('viewport'), w = view.clientWidth, h = view.clientHeight
  if (!w || !h) return
  const hasPressure=all.some(item=>item.pressure)
  const {positions,scale,dense}=graphLayout(all.length,w,h,false,false,hasPressure)
  fitScale=scale
  const lift=dense?0:hasPressure?36:18
  const [dx,dy]=all.length===1?positions[0].map(v=>-v/2):[0,0]
  let links = '', buttons = ''
  all.forEach((item, i) => {
    const [x, y] = positions[i].map(v=>v/scale)
    const severity=resourceStatus(item,vector)
    const tone=['red','yellow'].includes(severity)?severity:item.role || item.kind
    links += edge(tone, x, y, item.kind==='node'?heat.color(item):null)
    buttons += vertex(item, metric, x, y, heat)
  })
  const center = focus.kind === 'cluster' ? {...focus,point:m.point,status:clusterStatus(m,vector)} : focus
  const active=document.activeElement.closest('.vertex')?.dataset.key
  const pressure=document.activeElement.dataset.pressure
  const projection=document.activeElement.hasAttribute('data-projection')?'[data-projection]':''
  $('scene').innerHTML = `<div class="origin${dense?' dense':''}${hasPressure && w<stackedWidth && all.length<=2?' stacked-nodes':''}" style="left:calc(50% + ${dx}px);top:calc(50% + ${dy-lift*scale}px);transform:scale(${scale})">
    <svg class="edges" aria-hidden="true">${links}</svg>${buttons}${vertex(center,metric,0,0,heat,true)}
    ${all.length ? '' : `<span class="empty">${focus.kind === 'node' ? 'No shards assigned to this node' : focus.kind==='cluster' && filters.layer==='nodes' ? 'No matching nodes · Change roles in Filters' : 'No matching resources'}</span>`}</div>`
  if (active) {
    const vertex=[...$('scene').querySelectorAll('.vertex')].find(b=>b.dataset.key===active)
    const button=pressure && vertex?.querySelector(`button[data-pressure="${pressure}"]${projection}`)
    if (vertex) (button || vertex.querySelector('.vertex-body') || vertex).focus({preventScroll:true})
  }
  const focusStatus = resourceStatus(focus, vector)
  const clusterHealth = clusterStatus(m, vector)
  const unassigned = m.cluster.raw.Health.UnassignedShards || 0
  const trailSteps = trail.filter(key => key !== 'cluster').map(key => m.entities.get(key)).filter(Boolean).map(step => {
    const st = resourceStatus(step, vector)
    return `${icon('right',12)}<button class="crumb-step ${st}" data-key="${esc(step.key)}" title="Jump back to ${esc(step.name)}"><i class="dot"></i>${esc(step.name)}</button>`
  }).join('')
  const clusterCrumb = `<button class="crumb-step ${clusterHealth}" data-key="cluster"><i class="dot"></i>${esc(m.cluster.raw.Health.ClusterName || 'Cluster')}</button>`
  const layerBadge = `<span class="crumb-layer">${filters.layer === 'indices' ? 'Indices' : 'Nodes'}</span>`
  const currentCrumb = focus.kind !== 'cluster'
    ? `${icon('right',12)}<span class="crumb-current ${focusStatus}"><i class="dot"></i><small>${title(focus.kind)}</small>${esc(focus.name)}</span>`
    : layerBadge
  const incidentBar = `<div class="crumb-actions">
    ${unassigned > 0 ? `<button class="crumb-pill ${clusterHealth}" data-tool="distribution" data-dist-filter="unplaced" title="Inspect unassigned shards">${icon('issues',13)}Unplaced <b>${number(unassigned)}</b></button>` : `<button class="crumb-pill" data-tool="distribution">${icon('topology',13)}Distribution</button>`}
    <button class="crumb-pill" data-tool="incident">${icon('critical',13)}Incident actions</button>
    <button class="crumb-pill" data-tool="threads">${icon('cpu',13)}Hot threads</button>
  </div>`
  $('crumbs').innerHTML = `<div class="crumb-trail">
    <button class="crumb-step" data-cluster="all" title="Back to all clusters">${icon('back',13)}All clusters</button>
    ${icon('right',12)}${clusterCrumb}${trailSteps}${currentCrumb}
  </div>${incidentBar}`
  const kinds = focus.kind === 'cluster' && filters.layer === 'nodes' ?
    Object.entries(roles).filter(([r]) => all.some(n => n.role === r)) :
    [...new Set(all.map(i => i.role || i.kind))].map(k => [k, title(k)])
  const hasNodes=kinds.some(([key])=>key in roles)
  const states=new Set(all.map(item=>resourceStatus(item,vector)))
  const flags=[['yellow','issues'],['red','critical']].filter(([key])=>states.has(key))
    .map(([key,symbol])=>`<span class="${key}">${icon(symbol,16)}${healthLabels[key]}</span>`).join('')
  const recurring=all.some(item=>item.hot)?`<span class="red">${icon('flame',16)}Recurring</span>`:''
  const legend=hasNodes?heatLegend(heat,metric):kinds.map(([key,label])=>`<span class="${key}">${icon(key,16)}${label}</span>`).join('')
  $('legend').innerHTML=legend+flags+recurring
  $('filter').hidden = !!trail.length
  $('metric').hidden = !hasNodes
}

function peakLink(c,key,label) {
  const value=c.point[key+'Peak'], node=c.point[key+'Node']
  const tone=metricTone(key,value,c.point.thresholds)
  const reading=`<span>${label}</span><b>${percent(value)}</b>`
  if (!node) return `<div class="node-peak">${reading}</div>`
  return `<button class="node-peak ${tone}" data-resource="node:${esc(node)}" data-metric="${key}" title="Inspect ${esc(node)} · ${label} ${percent(value)}" aria-label="${label} ${percent(value)} on ${esc(node)}">${reading}</button>`
}

function jvmSignals(c) {
  const {sustainedCPU:cpu,risingHeap:heap}=c.point
  const links=[]
  if (cpu && c.topIssue?.signal!=='cpu') {
    links.push(`<button class="red" data-resource="node:${esc(cpu.Node)}" data-metric="cpu" title="Sustained CPU · ${esc(cpu.Node)} · Open hot threads"><b>CPU ×${number(cpu.HighSamples)}</b><span>${esc(cpu.Node)}</span></button>`)
  }
  if (heap && c.topIssue?.signal!=='heap') {
    links.push(`<button class="yellow" data-resource="node:${esc(heap.Node)}" data-metric="heap" title="${esc(heap.Node)} · Heap lows after GC · ${heap.HeapLows.map(percent).join(' → ')}"><b>Heap ↑ after GC</b><span>${esc(heap.Node)}</span></button>`)
  }
  return links.length?`<div class="jvm-signals">${links.join('')}</div>`:''
}

function allocation(health) {
  const unassigned=health.UnassignedShards, pending=health.NumberOfPendingTasks
  if (!unassigned && !pending) return ''
  return `<div class="allocation">
    <button ${unassigned?'':'hidden'} data-inspect="shards" class="${unassigned?health.Status:''}" title="Inspect unassigned shards">Unassigned <b>${number(unassigned)}</b></button>
    <button ${pending?'':'hidden'} data-inspect="overview" class="${pending?'yellow':''}" title="Inspect pending tasks">Pending <b>${number(pending)}</b></button>
  </div>`
}

export function clusterVertex(c,x,y,scale,vector=false,metric='cpu',sharedWith=[]) {
  const count=c.nodes
  const label=c.issueCount && count!=null?issueCount(c.issueCount):healthLabels[c.status]
  const issue=c.topIssue
  const cause=issue?`<button class="cluster-cause ${issue.tone}" ${issueTarget(issue)} title="${esc([issue.label,issue.detail,issue.target?.name].filter(Boolean).join(' · '))}">
    ${icon(issue.critical?'critical':issue.tone==='offline'?'offline':'issues',16)}<span>${esc(issue.cause || issue.brief || issue.label)}</span>
    ${issue.target && issue.target.kind!=='cluster'?`<b>${esc(issue.target.name)}</b>`:''}${icon('right',14)}</button>`:''
  const nodes=count==null?'':`${count} node${count===1?'':'s'} · ${number(c.health.ActiveShards)} active shards`
  const node=esc(c.point?.cpuNode)
  const cache=vector && c.cacheNodes?`<span class="cache-count ${c.searchShort?'search-short':'store-short'}" title="Nodes over the shared page cache budget">${icon('memory',16)} ${c.cacheNodes}</span>`:''
  const peak=node ? `<button class="cpu-node" data-resource="node:${node}" title="Open hot threads for ${node}" aria-label="Open hot threads for ${node} in ${esc(c.label)}">
    ${icon('node',14)}<span>${node}</span><span>Hot threads ${icon('arrow',14)}</span>
  </button>` : ''
  const cacheNode=vector && esc(c.point?.cacheNode)
  const breakdown=cacheNode ? `<button class="cache-node" data-resource="node:${cacheNode}" data-panel="cache" title="Open vector cache breakdown for ${cacheNode}" aria-label="Open vector cache breakdown for ${cacheNode} in ${esc(c.label)}">
    ${icon('memory',14)}<span>${cacheNode}</span><span>Breakdown ${icon('arrow',14)}</span>
  </button>` : ''
  const p=vector && c.forecast
  const prediction=p?`<button class="cache-estimate" data-resource="node:${esc(p.name)}" data-chart="cachePeak" title="${forecastTitle(p)}" aria-label="${forecastTitle(p)}">
    ${icon(p.PointsPerHour?'rising':'memory',16)}<span>${esc(p.name)}</span><b>${p.SecondsToFull?esc(cacheETA(p))+' to full':'Full now'}</b>${icon('arrow',14)}
  </button>`:''
  const meter=(key,title)=>{
    const v=c.point?.[key]
    const vector=key==='cachePeak'
    const tone=vector?(v>100?'cache-peak cache-high':'cache-peak'):c.point.cpuHigh?'cpu-high':''
    const value=vector?esc(cachePercent(v)):percent(v)
    return `<span class="cluster-meter ${tone}"><span>${title}</span><i><span style="width:${Math.min(100,v || 0)}%"></span></i><b>${value}</b></span>`
  }
  return `<div class="cluster-vertex ${c.status}${forecastClass(p)}" data-cluster="${c.id}" style="left:${x}px;top:${y}px;--fit:${scale}" title="${esc(c.label)} · ${esc(c.name)} · ${label}">
    <button class="cluster-name"><i class="dot"></i><strong>${esc(c.label)}</strong>${sharedWith.length?`<span class="same-host-badge" title="Same cluster UUID as: ${esc(sharedWith.join(', '))}">Same host</span>`:''}${icon('right',16)}</button>
    <small>${nodes}${cache}${c.hotNodes?`<span class="heat-count" title="Nodes with recurring hot threads">${icon('flame',16)} ${c.hotNodes}</span>`:''}<b>${label}</b></small>
    ${cause}
    ${c.point?`<div class="cluster-cpu">${meter('cpu','Max CPU')}<span>Avg CPU ${percent(c.point.cpuAvg)}</span></div>${peak}${jvmSignals(c)}
    ${vector?`${meter('cachePeak','Max vector cache')}${breakdown}${prediction}`:
    `${metric==='pressure'?'':`<div class="cluster-peaks">${peakLink(c,'heap','Max heap')}${peakLink(c,'gcPressure','GC pressure')}${peakLink(c,'disk','Max disk')}</div>`}${allocation(c.health)}`}
    ${pressureLinks(c,false,metric)}`:''}</div>`
}

export function drawOverview(m, status, metric) {
  const issues=visibleIssues(m,m.includeCache)
  const all = m.clusters.filter(c => !status || status === c.status)
  const byUUID=new Map()
  for (const c of m.clusters) {
    if (!c.uuid) continue
    if (!byUUID.has(c.uuid)) byUUID.set(c.uuid,[])
    byUUID.get(c.uuid).push(c.label)
  }
  const view = $('viewport'), w = view.clientWidth, h = view.clientHeight
  if (!w || !h) return
  const hubAction=status?'data-status-filter=""':'data-view="issues"'
  const overviewHub = $('crumbs')
  if (overviewHub) {
    overviewHub.innerHTML = `<div class="crumb-trail"><span class="crumb-current"><small>Overview</small>${all.length} cluster${all.length === 1 ? '' : 's'}</span>${issues.length ? `<button class="crumb-pill ${m.counts.red ? 'red' : 'yellow'}" data-view="issues">${icon('issues',13)}${number(issues.length)} active issue${issues.length === 1 ? '' : 's'}</button>` : '<span class="crumb-pill ok">All healthy</span>'}</div>`
  }
  const active = document.activeElement.closest('.cluster-vertex')?.dataset.cluster
  const focusedCard=document.activeElement.closest('.cluster-vertex')
  const pressure=document.activeElement.dataset.pressure
  const projection=document.activeElement.hasAttribute('data-projection')?'[data-projection]':''
  const focusedIndex=focusedCard && [...focusedCard.querySelectorAll('button')].indexOf(document.activeElement)
  const stacked=w<stackedWidth && all.length<=2
  const buttons=all.map(c=>clusterVertex(c,0,0,1,m.includeCache,metric,(byUUID.get(c.uuid)||[]).filter(name=>name!==c.label))).join('')
  $('scene').innerHTML = `<div class="origin${stacked?' stacked':''}">
    <svg class="edges" aria-hidden="true"></svg>${buttons}
    <button class="overview-hub" ${hubAction}>
      <img src="logo.png?v=3" alt="escope logo" style="width:34px;height:34px;object-fit:contain"><strong>${all.length} cluster${all.length === 1 ? '' : 's'}</strong>
      <span class="${status?'reset-filter':m.counts.red?'red':m.counts.offline?'offline':issues.length?'yellow':'green'}">${status?'Clear filter':issues.length?issueCount(issues.length):m.counts.pending?'Checking':'Healthy'}</span>
    </button></div>`
  const origin=$('scene').firstElementChild
  const cards=[...origin.querySelectorAll('.cluster-vertex')]
  const gutter=24
  const cardHeight=cards.reduce((tallest,el)=>Math.max(tallest,el.offsetHeight),0)+gutter
  const {positions,scale}=clusterLayout(all.length,w,h,false,cardHeight)
  fitScale=scale
  const [dx,dy]=positions.length===1?positions[0].map(v=>-v/2):[0,0]
  origin.style.left=`calc(50% + ${dx}px)`
  origin.style.top=`calc(50% + ${dy}px)`
  origin.querySelector('.overview-hub').style.setProperty('--fit',Math.min(1,scale*(stacked?.85:1)))
  origin.querySelector('.edges').innerHTML=cards.map((card,i)=>{
    const [x,y]=positions[i]
    card.style.left=x+'px'
    card.style.top=y+'px'
    card.style.setProperty('--fit',scale)
    return edge(all[i].status,x,y)
  }).join('')
  if (active) {
    const card = $('scene').querySelector(`[data-cluster="${active}"]`)
    const button=pressure && card?.querySelector(`.pressure-links button[data-pressure="${pressure}"]${projection}`)
    const target = button || card?.querySelectorAll('button')[focusedIndex] || card?.querySelector('.cluster-name')
    target?.focus({preventScroll:true})
  }
  $('legend').innerHTML = Object.keys(healthLabels).filter(k => k !== 'pending').map(k =>
    `<span class="${k}"><i class="dot"></i>${healthLabels[k]}</span>`).join('')
  $('filter').hidden = true
  $('metric').hidden = false
}
