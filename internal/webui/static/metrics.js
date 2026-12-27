import {icon, esc, time, size, number, percent, title, badge, select, sampleCount} from './ui.js'
import {series,resourceStatus,metricTone,metricLimit,healthLabels,healthPriority} from './model.js'
import {jvmPreview,jvmChart,inspectJVM,nearestSample} from './jvm.js'
import {markRecurring} from './recurring.js'
import {meter} from './issues.js'
import {clusterMetrics} from './details.js'
import {cacheTables,forecastDetail,cacheLimit,cachePercent} from './caches.js'

const pageSize = 50
const chartKeys = {
  cluster: ['cpu', 'heapPeak', 'diskPeak', 'search', 'indexing'],
  node: ['cpu', 'heap', 'gcPressure', 'disk', 'memory'],
  index: ['search', 'indexing', 'queryLatency', 'writeLatency'],
  overview: ['cpu', 'heapPeak', 'diskPeak', 'search', 'indexing', 'memory', 'cachePeak']
}
const nearLimit=0.8
const gcCritical=(key,points)=>key==='gcPressure' || key==='gcPressurePeak'?points.at(-1)?.thresholds?.GCCriticalPercent:null
const plotTone=key=>key==='cpu' || key==='cachePeak'?'red':'yellow'
const chartTone=(key,p)=>key==='cpu' && p.cpuHigh?'red':metricTone(key,p[key],p.thresholds)

export function sparkline(key, points, large=false) {
  const values=points.map(p=>p[key]).filter(Number.isFinite)
  if (!values.length) return '<span class="waiting">No readings</span>'
  const ceiling=metricLimit(key,points.at(-1).thresholds)
  const showLimit=Number.isFinite(ceiling) && Math.max(...values)>=nearLimit*ceiling
  if (showLimit) values.push(ceiling)
  const critical=gcCritical(key,points)
  const showCritical=large && showLimit && Number.isFinite(critical) && Math.max(...values)>=nearLimit*critical
  if (showCritical) values.push(critical)
  const low = Math.min(...values), high = Math.max(...values)
  const start = points[0].at, duration = points.at(-1).at - start
  const w=800,h=180
  const y=value=>(high>low ? h*(.85-(value-low)*.73/(high-low)) : h/2).toFixed(1)
  const threshold=showLimit?y(ceiling):null
  const tone=plotTone(key)
  const color=tone==='red'?'var(--red)':'var(--gold)'
  const limit=showLimit?`<path class="${key==='cachePeak'?'cache-limit':'metric-limit '+tone}" d="M0 ${threshold}H${w}" vector-effect="non-scaling-stroke"/>`:''
  const criticalLine=showCritical?`<path class="metric-limit red" d="M0 ${y(critical)}H${w}" vector-effect="non-scaling-stroke"/>`:''
  const criticalStops=showCritical?`<stop offset="${y(critical)/threshold}" stop-color="var(--red)"/><stop offset="${y(critical)/threshold}" stop-color="${color}"/>`:''
  const alert=large && showLimit && high>ceiling
  const gradient=alert?`<linearGradient id="plot-colors" gradientUnits="userSpaceOnUse" x1="0" x2="0" y1="0" y2="${threshold}">
    ${criticalStops}<stop offset="100%" stop-color="${color}"/><stop offset="100%" stop-color="currentColor"/></linearGradient>`:''
  const deltas=[]
  for (let i=1;i<points.length;i++) {
    const dt=points[i].at-points[i-1].at
    if (dt>0) deltas.push(dt)
  }
  deltas.sort((a,b)=>a-b)
  const mid=Math.floor(deltas.length/2)
  const typicalStep=deltas.length?(deltas.length%2?deltas[mid]:(deltas[mid-1]+deltas[mid])/2):0
  const maxGap=typicalStep>0?Math.max(typicalStep*3,180000):0
  const hasBreak=(prev,curr)=>Boolean(curr?.afterOutage) || Boolean(maxGap && prev && curr && curr.at-prev.at>maxGap)
  const dots=[], path=[]
  let connected=false
  let prevPoint=null
  for (const [i,p] of points.entries()) {
    if (!Number.isFinite(p[key])) {
      connected=false
      prevPoint=p
      continue
    }
    if (hasBreak(prevPoint,p)) connected=false
    const x=(duration ? (p.at-start)*w/duration : w).toFixed(1)
    const height=y(p[key])
    path.push(`${connected?'L':'M'}${x} ${height}`)
    const next=points[i+1]
    if (!Number.isFinite(next?.[key]) || hasBreak(p,next)) dots.push(`<circle cx="${x}" cy="${height}" r="3" fill="${chartTone(key,p)==='red'?'var(--red)':showLimit && chartTone(key,p)?color:'currentColor'}"/>`)
    connected=true
    prevPoint=p
  }
  return `<svg class="spark" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" aria-hidden="true">
    ${gradient}${limit}${criticalLine}<path d="${path.join(' ')}" vector-effect="non-scaling-stroke" fill="none" stroke="${alert?'url(#plot-colors)':'currentColor'}" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
    ${dots.join('')}</svg>`
}

function chartLabel(key,scope) {
  if (scope==='node' && key==='gcPressurePeak') return 'GC pressure'
  if (scope==='node' && key==='cpu') return 'CPU usage'
  if (scope==='node' && key==='cachePeak') return 'Vector cache'
  return series[key].label
}

const cacheCharts={cluster:['cachePeak','cpu','heapPeak','diskPeak','search'],node:['cachePeak','cpu','heap','gcPressure','disk']}
export function charts(points, scope, includeCache=false, jvm=[]) {
  const point = points.at(-1)
  const keys=includeCache && cacheCharts[scope] || chartKeys[scope]
  const preview=jvmPreview(jvm)
  return preview+keys.filter(k=>!preview || !['cpu','heap','gcPressure'].includes(k)).map(key => {
    const label = chartLabel(key,scope)
    const value = series[key].format(point[key])
    const tone=chartTone(key,point)
    const limit=metricLimit(key,point.thresholds)
    const threshold=limit==null?'':' · Limit '+percent(limit)
    const before=points.at(-2)?.[key]
    const change=Number.isFinite(before) && Number.isFinite(point[key]) ? point[key]-before : 0
    const delta=Number(change.toFixed(2))
    const diff=delta?(delta>0?'+':'')+number(delta,2)+(limit!=null?' pp':''):''
    const deltaTone=delta>0 && tone?'up-warn':delta>0?'up':delta<0?'down':''
    const sourceMetric=key.endsWith('Peak')?key.slice(0,-'Peak'.length):key==='cpu'?'cpu':''
    const peakNode=sourceMetric?(point[sourceMetric+'Node'] || point[sourceMetric+'Cluster'] || ''):''
    const trend=points.length>1 && points.some(p=>Number.isFinite(p[key]) && p[key]!==point[key]) && Number.isFinite(point[key]) ? sparkline(key,points) : ''
    const avg = key==='cpu' && point.cpuAvg!=null ? 'Avg '+percent(point.cpuAvg) : ''
    const metaParts=[
      diff?`<b class="chart-delta ${deltaTone}">${esc(diff)}</b>`:'',
      limit!=null?`Limit ${percent(limit)}`:avg,
      peakNode?`<em class="chart-source" title="${esc(peakNode)}">${esc(peakNode)}</em>`:''
    ].filter(Boolean)
    return `<button class="chart${tone==='red'?' metric-high':tone?' metric-warn':''}" data-chart="${key}" title="Inspect ${label} history${avg?' · '+avg:''}${threshold}${diff?' · '+diff+' since last sample':''}">
      <span>${label}${tone?icon(tone==='red'?'critical':'issues',16):icon('arrow',16)}</span>
      <div class="chart-value"><strong>${esc(value).replace(' /s','<small> /s</small>')}</strong>${trend}</div>
      ${metaParts.length?`<div class="chart-meta">${metaParts.join('')}</div>`:''}</button>`
  }).join('')
}

function reading(key,p) {
  const metric=key.endsWith('Peak')?key.slice(0,-'Peak'.length):key==='cpu'?'cpu':''
  const source=metric?[p[metric+'Cluster'],p[metric+'Node']]:[]
  const gc=p.collections>0 && ['gcPressure','gcPressurePeak','heap'].includes(key)?number(p.collections)+' GC':''
  return [series[key].format(p[key]),...source,gc,time(p.at)].filter(Boolean).join(' · ')
}

export function largeChart(key, points, scope, forecast) {
  const {color,format} = series[key]
  const cache=key==='cachePeak'
  const label = cache ? (scope==='node'?'Vector page cache':'Max vector page cache') : chartLabel(key,scope)
  const prediction=cache && forecast?`<p class="cache-prediction ${forecast.SecondsToFull?'':'over-budget'}">${esc(forecast.name)} · ${esc(forecastDetail(forecast))}</p>`:''
  const valid = points.filter(p => Number.isFinite(p[key]))
  if (!valid.length) return `<h2>${label}</h2>${prediction}<p>No samples for this metric yet.</p>`
  const values = valid.map(p => p[key])
  const minVal = Math.min(...values)
  const avgVal = values.reduce((sum,v)=>sum+v,0) / values.length
  const peak=valid.reduce((a,b)=>a[key]>b[key]?a:b)
  const ceiling=metricLimit(key,points.at(-1).thresholds)
  const over=cache ? values.filter(v=>v>cacheLimit).length : valid.filter(p=>chartTone(key,p)).length
  const critical=gcCritical(key,points)
  const breaches=Number.isFinite(critical)?`<p><span class="measure yellow">Warning ${percent(ceiling)}</span> · <span class="measure red">Critical ${percent(critical)}</span> · ${sampleCount(over)} flagged</p>`:!cache && ceiling!=null?`<p>Current limit ${percent(ceiling)} · <span class="${over?'measure '+plotTone(key):''}">${sampleCount(over)} flagged</span></p>`:''
  const detail=cache ? `<p>Peak ${esc(reading(key,peak))} · <span class="${over?'over-budget':''}">${over} over 100%</span></p>` : ''
  const last=points.at(-1)
  const sourceMetric=key.endsWith('Peak')?key.slice(0,-'Peak'.length):key==='cpu'?'cpu':''
  const peakSource=sourceMetric?(peak[sourceMetric+'Node'] || peak[sourceMetric+'Cluster'] || ''):''
  const summaryStats=`<div class="facts chart-facts">
    <div><small>Latest</small><b>${esc(format(last[key]))}</b></div>
    <div><small>Min</small><b>${esc(format(minVal))}</b></div>
    <div><small>Average</small><b>${esc(format(avgVal))}</b></div>
    <div><small>Peak${peakSource?' · '+esc(peakSource):''}</small><b>${esc(format(peak[key]))}</b></div>
  </div>`
  const recentRows=valid.slice(-6).reverse().map((p,idx,arr)=>{
    const prev=arr[idx+1]
    const d=prev?Number((p[key]-prev[key]).toFixed(2)):0
    const dText=prev && d?(d>0?'+':'')+number(d,2)+(ceiling!=null?' pp':''):'—'
    const src=sourceMetric?(p[sourceMetric+'Node'] || p[sourceMetric+'Cluster'] || '—'):'Cluster'
    const tone=chartTone(key,p)
    return `<tr><td>${time(p.at)}</td><td class="${tone?'measure '+tone:''}">${esc(format(p[key]))}</td><td>${esc(dText)}</td><td>${esc(src)}</td></tr>`
  }).join('')
  const recentTable=`<div class="chart-recent"><div class="chart-recent-head">Recent samples (${sampleCount(values.length)} total) · 24h retention</div>
    <div class="table-wrap key-table"><table><thead><tr><th>Time</th><th>Value</th><th>Delta</th><th>Source</th></tr></thead><tbody>${recentRows}</tbody></table></div></div>`
  const sameDay=new Date(points[0].at).toDateString()===new Date(last.at).toDateString()
  const tickFmt=ms=>sameDay?time(ms):new Date(ms).toLocaleString('en-GB',{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit'})
  const plotHTML=valid.length<2
    ? `<p class="chart-waiting">Collecting samples — at least 2 readings are needed to draw the chart.</p>`
    : `<div class="large ${color}"><output class="measure ${chartTone(key,last)}">${esc(reading(key,last))}</output>
      <div id="plot" tabindex="0" role="slider" aria-label="${label} samples" aria-valuemin="1" aria-valuemax="${points.length}" aria-valuenow="${points.length}" aria-valuetext="${esc(reading(key,last))}">${sparkline(key,points,true)}<i></i></div></div>
    <div class="ticks"><span>${tickFmt(points[0].at)}</span><span>${tickFmt(last.at)}</span></div>`
  return `<div class="chart-head"><h2>${label}</h2><label class="control chart-range">${select('Time range',{'0':'All (24h)','5':'Last 5m','15':'Last 15m','60':'Last 1h','360':'Last 6h','1440':'Last 24h'},'0')}</label></div>${summaryStats}${detail}${breaches}${prediction}${plotHTML}${recentTable}`
}

export function mountChart(root,key,points,scope,forecast,node,state={},changed=()=>{},entry,showRange=true) {
  const active=document.activeElement
  const scroll=root.querySelector('.query-rows')?.scrollTop
  const focused=active?.id==='plot' && root.contains(active)
  const jvm=key==='jvm'
  const inspected=jvm?state.sampleAt:focused && active.dataset.at
  const rangeKey=!jvm && showRange && state.chartRange || '0'
  const cutoff=Number(rangeKey)>0?Date.now()-Number(rangeKey)*60000:0
  const hasStoredMetric=!jvm && showRange && scope==='cluster' && Array.isArray(entry?.history) &&
    entry.history.length>=points.length && entry.history.some(p=>Number.isFinite(p?.[key]))
  const sourcePoints=hasStoredMetric
    ? entry.history.map(p=>({...p,thresholds:points.at(-1)?.thresholds}))
    : points
  const activePoints=cutoff?sourcePoints.filter(p=>p.at>=cutoff):sourcePoints
  if (jvm) {
    root.innerHTML=jvmChart(points,node)
  } else if (!activePoints.length) {
    root.innerHTML=`<div class="chart-head"><h2>${esc(chartLabel(key,scope))}</h2>${showRange?`<label class="control chart-range">${select('Time range',{'0':'All (24h)','5':'Last 5m','15':'Last 15m','60':'Last 1h','360':'Last 6h','1440':'Last 24h'},rangeKey)}</label>`:''}</div><p class="chart-waiting">No samples in this time range.</p>`
  } else {
    root.innerHTML=largeChart(key,activePoints,scope,forecast)
    if (!showRange) root.querySelector('.chart-range')?.remove()
  }
  const rangeSel=root.querySelector('.chart-range select')
  if (rangeSel) {
    rangeSel.value=rangeKey
    const host=root.querySelector('.chart-range')
    if (rangeSel.selectedOptions[0] && host?.firstChild?.nodeType===3) {
      host.firstChild.textContent=rangeSel.selectedOptions[0].textContent
    }
    rangeSel.onchange=()=>{
      state.chartRange=rangeSel.value
      mountChart(root,key,points,scope,forecast,node,state,changed,entry,showRange)
    }
  }
  const plot=root.querySelector('#plot')
  if (!plot || !activePoints.length) return
  const start=activePoints[0].at, duration=activePoints.at(-1).at-start
  const end=activePoints.length-1
  points=activePoints
  let selected=end
  function show(i,pin=false) {
    selected=Math.max(0,Math.min(i,end))
    const p=points[selected]
    if (jvm && pin) {
      state.sampleAt=p.at
      changed()
    }
    if (jvm) root.querySelector('[data-latest]').disabled=!state.sampleAt
    plot.dataset.at=selected===end && !state.sampleAt?'':p.at
    const cursor=plot.querySelector(jvm?'.jvm-cursor':'i')
    cursor.style.left=(duration?(p.at-start)*100/duration:100)+'%'
    if (jvm) {
      cursor.toggleAttribute('data-cpu',Number.isFinite(p.cpu))
      if (Number.isFinite(p.cpu)) cursor.style.setProperty('--cpu-y',(100-p.cpu*100/Number(cursor.dataset.top))+'%')
    }
    let text
    if (jvm) {
      p.fingerprint=state.fingerprint
      p.minCPU=state.minCPU
      p.pattern=state.groupBy==='pattern'
      text=inspectJVM(root,p)
    }
    else {
      const output=plot.previousElementSibling
      text=reading(key,p)
      output.textContent=text
      output.className='measure '+chartTone(key,p)
    }
    plot.setAttribute('aria-valuenow',selected+1)
    plot.setAttribute('aria-valuetext',text)
  }
  const index=inspected?points.findIndex(p=>p.at===Number(inspected)):-1
  if (jvm && inspected && index<0) {
    root.querySelector('.spike-queries').replaceChildren()
    root.querySelector('.spike-threads').innerHTML='<p>The selected sample is outside this history window. Choose a point or Latest.</p>'
    root.querySelector('.jvm-interval').textContent=time(inspected)+' · Sample unavailable'
    root.querySelector('.jvm-legend').querySelectorAll('b').forEach(b=>b.textContent='—')
    plot.setAttribute('aria-valuetext','Sample unavailable')
  } else show(index<0?end:index)
  if (jvm) {
    if (entry && (!inspected || index>=0)) markRecurring(root,plot,entry,points,()=>{
      const offset=root.querySelector('.query-rows')?.scrollTop
      show(selected)
      const current=root.querySelector('.query-rows')
      if (current && offset) current.scrollTop=offset
    },state.minCPU,state.groupBy)
    const queries=root.querySelector('.query-rows')
    if (queries && scroll && inspected) queries.scrollTop=scroll
    for (const button of root.querySelectorAll('[data-sample]')) button.onclick=()=>{
      show(Number(button.dataset.sample),true)
      plot.focus({preventScroll:true})
    }
    root.querySelector('[data-latest]').onclick=()=>{
      delete state.sampleAt
      show(end)
      changed()
      plot.focus({preventScroll:true})
    }
  }
  if (focused) plot.focus({preventScroll:true})
  plot.onpointermove=e=>{
    if (!jvm || !state.sampleAt) show(nearestSample(points,plot,e.clientX))
  }
  plot.onpointerdown=e=>show(nearestSample(points,plot,e.clientX),true)
  plot.onpointerleave=e=>{if ((!jvm || !state.sampleAt) && e.pointerType==='mouse') show(end)}
  plot.onkeydown=e=>{
    const positions={ArrowLeft:selected-1,ArrowRight:selected+1,ArrowDown:selected-1,ArrowUp:selected+1,Home:0,End:end}
    if (!Object.hasOwn(positions,e.key)) return
    e.preventDefault()
    e.stopPropagation()
    show(positions[e.key],true)
  }
}

const tables = {
  nodes: {
    Node: n => n.name, Status: n=>healthLabels[resourceStatus(n)], CPU: n => n.cpu, Heap: n=>n.heap, Memory: n=>n.memory, Disk: n=>n.disk,
    'GC pressure':n=>n.gcPressure,'High CPU samples':n=>n.jvm?.HighSamples,'Post-GC lows':n=>n.jvm?.HeapLows?.map(percent).join(' → '),
    'Max queue':n=>n.queue,'Max breaker':n=>n.breaker,
    Queued:n=>n.pressure.queued, 'New rejections':n=>n.pressure.rejected, 'Breaker trips':n=>n.pressure.trips,
    'Recurring workers': n => n.threadSampled ? n.hot?.length || 0 : null,
    Shards: n => n.shards.length, Documents: n => n.activity ? n.raw.Documents : null,
    'Logical cores': n => n.raw.AvailableProcessors || null, 'Allocated CPUs': n => n.raw.AllocatedProcessors || null,
    'Vector cache':n=>n.vectorCache?.SearchPercent, IP: n=>n.raw.IP, Roles: n=>n.raw.Roles?.join(', ') || 'Coordinating'
  },
  indices: {
    Index: i => i.name, Health: i => i.status, Issues:i=>i.issues?.length || 0, Alias: i => i.raw.Alias,
    Documents: i => parsed(i.raw.DocsCount), Size: i => i.raw.StoreSize, Primaries: i => i.raw.Primary,
    Replicas: i => i.raw.Replica, Segments: i => i.lucene?.SegmentCount, 'Search /s': i => i.search, 'Index /s': i => i.indexing
  },
  shards: {
    Index: s => s.index.name, Shard: s => s.raw.Shard, Copy: s => s.type, State: s => s.raw.State,
    Node: s => s.raw.Node || 'Unassigned', IP: s => s.raw.IP, Documents: s => parsed(s.raw.Docs), Size: s => s.raw.Store
  }
}

const parsed = s => s ? Number(s) : null
export const metricTabs=['overview',...Object.keys(tables),'caches']
export const sortable=(tab,key)=>Object.hasOwn(tables,tab) && Object.hasOwn(tables[tab],key)

const nodeMeasures={'GC pressure':'gcPressure','Max queue':'queue','Max breaker':'breaker',CPU:'cpu',Heap:'heap',Memory:'memory',Disk:'disk','Vector cache':'cachePeak'}
function cell(key,v,row,t) {
  if (v == null || v === '') return '—'
  if (Object.hasOwn(nodeMeasures,key)) {
    const k=nodeMeasures[key],limit=metricLimit(k,t)
    const tone=metricTone(k,v,t)
    if (k==='queue' || k==='breaker') return `<button class="table-reading measure ${tone}" data-pressure="${k}" data-node="${esc(row.raw.ID)}" title="${esc(row.pressure[k].name)} · View history">${percent(v)}${meter(v,limit,tone)}</button>`
    return `<span class="table-reading measure ${tone}" title="${esc(key)}${limit!=null?' · Limit '+percent(limit):''}">${esc(k==='cachePeak'?cachePercent(v):percent(v))}${meter(v,limit,tone)}</span>`
  }
  if ((key==='New rejections' || key==='Breaker trips') && v>0) return `<span class="measure red" title="Since last sample">${number(v)}</span>`
  if (key==='High CPU samples' && row.jvm?.SustainedCPU) return `<span class="measure red">${number(v)}</span>`
  if (key==='Post-GC lows' && row.jvm?.RisingHeap) return `<span class="measure yellow">${esc(v)}</span>`
  if (key==='Status') return badge(resourceStatus(row),v)
  if (key==='Roles') return `<span class="table-roles" title="${esc(v)}">${esc(v)}</span>`
  if (key==='State') return badge(resourceStatus(row),v)
  if (key==='Issues' && v) return badge(resourceStatus(row),String(v))
  if (key==='Recurring workers' && v) return `<span class="measure red">${icon('flame',14)} ${number(v)}</span>`
  if (key === 'Health') return badge(v)
  if (key === 'Size') return esc(size(v))
  return typeof v === 'number' ? number(v, 2) : esc(v)
}

function sortValue(value, column) {
  if (column !== 'Size') return value
  const match = /^([\d.]+)([kmgtp]?)b$/i.exec(value)
  return match ? Number(match[1]) * 1024 ** (' kmgtp'.indexOf(match[2].toLowerCase() || ' ')) : -1
}

export function table(m, state) {
  if (state.tab === 'overview') return clusterMetrics(m)
  if (state.tab === 'caches') return cacheTables(m,state.query)
  const columns = tables[state.tab]
  const render=(key,row)=>cell(key,columns[key](row),row,m.cluster.raw.Thresholds)
  let rows = m[state.tab]
  if (state.tab !== 'nodes') {
    const systems=m.cluster.raw.SystemIndices
    const isSys=r=>{
      const name=r.index?.name ?? r.name
      return systems?.[name]===true || String(name || '').startsWith('.')
    }
    if (state.scope==='system') rows=rows.filter(isSys)
    else if (state.scope!=='all') rows=rows.filter(r=>!isSys(r))
  }
  if (state.query) rows = rows.filter(r => Object.values(columns).some(fn => String(fn(r) ?? '').toLowerCase().includes(state.query.toLowerCase())))
  if (state.sort) {
    const get = columns[state.sort]
    const cmp = new Intl.Collator('en', {numeric:true})
    rows = [...rows].sort((a,b) => {
      const x = sortValue(get(a),state.sort), y = sortValue(get(b),state.sort)
      return state.dir * (typeof x === 'number' && typeof y === 'number' ? x - y : cmp.compare(x ?? '',y ?? ''))
    })
  }
  if (!state.sort) {
    const rank=r=>healthPriority.indexOf(resourceStatus(r))
    rows=[...rows].sort((a,b)=>rank(a)-rank(b))
  }
  const max = Math.ceil(rows.length / pageSize)
  state.page = Math.max(0, Math.min(state.page, max - 1))
  if (!rows.length) return '<p class="empty-findings">No matching resources</p>'
  const from = state.page * pageSize
  return `<div class="table-wrap key-table"><table><thead><tr>${Object.keys(columns).map(k =>
    `<th aria-sort="${state.sort===k?(state.dir>0?'ascending':'descending'):'none'}"><button data-sort="${k}">${k} ${state.sort === k ? (state.dir > 0 ? '↑' : '↓') : ''}</button></th>`).join('')}</tr></thead><tbody>
    ${rows.slice(from, from + pageSize).map(row =>
      `<tr data-key="${esc(row.key)}">${Object.keys(columns).map((k,i) =>
        `<td>${i ? render(k,row) : `<button>${render(k,row)}</button>`}</td>`).join('')}</tr>`).join('')}
    </tbody></table></div>
    ${max===1?'':`<div class="pager">${from + 1}–${Math.min(from+pageSize,rows.length)} of ${number(rows.length)}
      <button class="control" data-step="-1" ${state.page ? '' : 'disabled'}>Previous</button>
      <button class="control" data-step="1" ${state.page+1 === max ? 'disabled' : ''}>Next</button></div>`}`
}

export function explorer(m, points, state) {
  const systems=m.cluster.raw.SystemIndices
  const isSys=r=>{
    const name=r.index?.name ?? r.name
    return systems?.[name]===true || String(name || '').startsWith('.')
  }
  const includeSys=state.scope==='all'
  const tabCount=k=>{
    if (!m[k]) return null
    if (!['indices','shards'].includes(k)) return m[k].length
    if (state.scope==='system') return m[k].filter(isSys).length
    return includeSys?m[k].length:m[k].filter(r=>!isSys(r)).length
  }
  const hasToolbar = state.tab !== 'overview'
  const toolbar = hasToolbar ? `<div class="table-toolbar">
    <input type="search" id="table-query" aria-label="Filter table" placeholder="Filter ${state.tab==='caches'?'nodes':state.tab}..." value="${esc(state.query)}">
    <div class="table-toolbar-actions">
      ${['indices','shards'].includes(state.tab) ? `<button type="button" id="index-scope" class="control sys-toggle" aria-pressed="${includeSys}" aria-label="Include system indices" title="Include system indices"><span>System indices</span><span class="sys-dot" aria-hidden="true"></span></button>` : ''}
      ${['nodes','shards'].includes(state.tab) ? `<button type="button" class="control dist-jump" data-tool="distribution">Distribution map</button>` : ''}
    </div>
  </div>` : ''
  return `<h1>Metrics</h1><div class="charts">${charts(points,'overview')}</div>
    <div class="tabs">${metricTabs.map(k => {
      const n=tabCount(k)
      return `<button class="${state.tab === k ? 'active' : ''}" aria-pressed="${state.tab===k}" data-table="${k}">${title(k)}${n!=null ? `<span> · ${number(n)}</span>` : ''}</button>`
    }).join('')}</div>${toolbar}
    <div id="table">${table(m,state)}</div>`
}
