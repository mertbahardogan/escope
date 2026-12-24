import {cacheETA as timeToLimit} from './caches.js'
import {esc,number,time,sampleCount,icon,percent} from './ui.js'
import {historyLimit,usageKinds,metricTone,pressureAmount,pressureBytes} from './model.js'

export const pressureKinds={queue:'Thread pool queue usage',breaker:'Circuit breaker memory',rejected:'Thread pool rejections',trips:'Circuit breaker trips'}
const keys=Object.values(usageKinds)
const tabs={queue:'Queue',breaker:'Breaker memory',rejected:'Rejections',trips:'Breaker trips'}
const fullPercent=100, minutesPerHour=60
const largest=values=>values.reduce((peak,v)=>Number.isFinite(v) && (peak==null || v>peak)?v:peak,null)
const compactLimit=1000
const shortCount=new Intl.NumberFormat('en',{notation:'compact',maximumFractionDigits:1})
const identity=(id,kind,name)=>JSON.stringify([id,kind,name])
const total=values=>values.some(Number.isFinite)?values.reduce((sum,v)=>sum+(v ?? 0),0):null

export function capturePressure(entry,sample) {
  const sources=entry.pressureSources
  const slots=new Map(sources.map(([id,,kind,name],i)=>[identity(id,kind,name),i]))
  const values=[],usage=[],state=[]
  const nodes=new Map()
  for (const node of entry.data.nodes) {
    const {ID}=node.raw
    if (!ID) continue
    nodes.set(ID,node)
    for (const kind of keys) {
      for (const source of node.pressure.sources?.[kind] || []) {
        const key=identity(ID,kind,source.name)
        const slot=slots.get(key) ?? sources.length
        const renamed=sources[slot]?.[1]!==node.name
        sources[slot]=[ID,node.name,kind,source.name]
        values[slot]=source[kind]
        if (!Number.isFinite(source.usage)) continue
        usage[slot]=source.usage
        const [limit,overhead,uptime,since]=entry.pressureState?.[slot] || []
        const current=node.activity?.UptimeMS ?? null
        const restart=uptime!=null && current!=null && current<uptime
        const same=limit===source.limit && overhead===(source.overhead ?? null)
        const resume=same && !restart && !renamed && !sample.afterOutage && sample.at>entry.history.at(-1)?.at
        state[slot]=[source.limit,source.overhead ?? null,current,resume?since:sample.at]
      }
    }
  }
  entry.pressureState=state
  sample.pressure=values
  sample.usage=usage
  const expired=entry.history.at(-historyLimit)
  if (expired) {delete expired.pressure; delete expired.usage}
  for (const point of entry.history.slice(1-historyLimit)) {
    if (!Array.isArray(point.pressure)) continue
    point.pressure.forEach((value,i)=>{
      if (!(value>0) || !sources[i]) return
      const [id,,kind]=sources[i]
      for (const target of [nodes.get(id),entry.data.cluster]) {
        if (target?.pressure) (target.pressure.recent ||= {})[kind]=point.at
      }
    })
  }
}

export function applyPressureForecast(entry,forecast={}) {
  const {cluster,nodes}=entry.data
  const slots=new Map(entry.pressureSources.map(([id,,kind,name],i)=>[identity(id,kind,name),i]))
  cluster.pressure.first={}
  for (const node of nodes) {
    node.pressure.first={}
    for (const [kind,counter] of Object.entries(usageKinds)) {
      for (const source of node.pressure.sources?.[counter] || []) {
        const slot=slots.get(identity(source.id,counter,source.name))
        source.forecast=forecast[slot]
        if (!source.forecast) continue
        for (const {pressure} of [node,cluster]) {
          const first=pressure.first[kind]
          const diff=source.forecast.SecondsToFull-first?.forecast.SecondsToFull
          if (!first || diff<0 || diff===0 && source.usage>first.usage) pressure.first[kind]=source
        }
      }
    }
  }
}

export function pressureTarget(kind,id,name) {
  const source=id && name?` data-source="${esc(identity(id,kind,name))}"`:''
  return `data-pressure="${kind}" data-node="${esc(id)}"${source}`
}

function capacityLink(target,kind,compact) {
  const p=target.pressure,peak=p[kind],usage=peak?.usage
  const tone=metricTone(kind,usage,target.thresholds || p.thresholds)
  const queue=kind==='queue'
  const label=(compact?'':'Max ')+(queue?'Queue':'Breaker')
  const detail=peak?pressureAmount(kind,peak.used,peak.limit):'No usable limit'
  const title=esc([pressureKinds[kind],target.label || target.name,peak?.node!==target.name?peak?.node:'',peak?.name,detail,percent(usage),'View history'].filter(Boolean).join(' · '))
  const owner=compact?'':peak?`<span class="pressure-owner">
    <span>${esc(peak.node)}</span><span>${esc(peak.name)}</span></span>`:`<span>${detail}</span>`
  const jump=compact?pressureTarget(kind,target.raw?.ID):pressureTarget(kind,peak?.id,peak?.name)
  const value=compact && usage!=null?compactPercent(usage):percent(usage)
  return `<button class="capacity-link ${tone}" ${jump} title="${title}" aria-label="${title}">
    <span>${label}</span>${owner}<b>${value}</b></button>`
}

function estimate(p) {
  return p.SecondsToFull?'↑ To limit '+timeToLimit(p):'At limit'
}

function predictionDetail(p) {
  if (!p.SecondsToFull) return 'At limit'
  const rate=Number((p.PointsPerHour/minutesPerHour).toPrecision(3))
  return 'Estimated limit in '+timeToLimit(p)+' · +'+rate+' percentage points/min over '+p.Samples+' samples'
}

function predictionLinks(target,compact) {
  const first=target.pressure.first
  if (!first) return ''
  const links=Object.keys(usageKinds).map(kind=>{
    const s=first[kind]
    if (!s) return ''
    const label=kind==='queue'?'Queue':'Breaker'
    const title=esc([pressureKinds[kind],s.node,s.name,percent(s.usage),predictionDetail(s.forecast),'View history'].join(' · '))
    const tone=metricTone(kind,s.usage,target.thresholds || target.pressure.thresholds)
    const eta=s.forecast.SecondsToFull?timeToLimit(s.forecast):'At limit'
    return `<button class="pressure-eta ${tone}" data-projection ${pressureTarget(kind,s.id,s.name)} title="${title}" aria-label="${title}">
      ${s.forecast.SecondsToFull?icon('rising',14):''}<span>${label}</span> <b>${esc(eta)}</b></button>`
  }).join('')
  return links?`<div class="pressure-outlook">${compact?'':'<span>To limit</span>'}${links}</div>`:''
}

function compactPercent(value) {
  if (value>0 && value<1) return '&lt;1%'
  return Math.floor(value)+'%'
}

export function pressureLinks(target,compact=false,metric='') {
  const p=target.pressure
  if (!p) return ''
  const labels=compact?['Rejected','Trips']:['Rejections','Breaker trips']
  const focused=metric==='pressure' || Object.hasOwn(usageKinds,metric)
  const capacity=Object.keys(usageKinds).filter(kind=>focused || metricTone(kind,p[kind]?.usage,target.thresholds || p.thresholds))
    .map(kind=>capacityLink(target,kind,compact)).join('')
  const events=keys.map((kind,i)=>{
    const value=p[kind]
    const prior=p.recent?.[kind]
    if (!focused && !value && !prior) return ''
    const state=value>0?'active':prior?'earlier':''
    const note=value==null?'No comparable sample':number(value)+' since last sample'
    const earlier=prior && !value?' · Last increase '+time(prior):''
    const title=esc(pressureKinds[kind]+' · '+(target.label || target.name)+' · '+note+earlier+' · View history')
    const count=value>=compactLimit?shortCount.format(value):number(value)
    return `<button data-pressure="${kind}" data-node="${esc(target.raw?.ID)}" class="${state}" title="${title}" aria-label="${title}">
      <span>${labels[i]}</span><b>${count}</b></button>`
  }).join('')
  const content=capacity+predictionLinks(target,compact)+events
  return content?'<div class="pressure-links">'+content+'</div>':''
}

export function pressureRows(entry,kind,nodeID='',selected='') {
  const metric=usageKinds[kind] || kind
  const capacity=metric!==kind
  const history=entry.history.slice(-historyLimit).filter(s=>Array.isArray(s.pressure))
  const current=new Map()
  for (const node of entry.data.nodes) {
    for (const source of node.pressure.sources?.[metric] || []) {
      current.set(identity(node.raw.ID,metric,source.name),source)
    }
  }
  const rows=[]
  entry.pressureSources.forEach(([id,node,type,name],slot)=>{
    if (type!==metric || nodeID && nodeID!==id) return
    const counters=current.get(identity(id,metric,name))
    const values=history.map(p=>Number.isFinite(p.pressure[slot])?p.pressure[slot]:null)
    const sum=total(values)
    const usage=history.map(p=>Number.isFinite(p.usage?.[slot])?p.usage[slot]:null)
    const high=largest(usage)
    if (!counters && !sum && !(capacity && high>0) && selected!==identity(id,kind,name)) return
    const last=values.findLastIndex(v=>v>0)
    rows.push({id,node,name,forecast:counters?.forecast,values,sum,usage,high,now:usage.at(-1),used:counters?.used,limit:counters?.limit,overhead:counters?.overhead,estimated:counters?.estimated,latest:values.at(-1),count:counters?.count,queue:counters?.queued,
      last:history[last]?.at,peak:sum==null?null:Math.max(...values)})
  })
  if (capacity) rows.sort((a,b)=>(b.now ?? -1)-(a.now ?? -1) || (b.high ?? -1)-(a.high ?? -1) || b.latest-a.latest || (b.used || 0)-(a.used || 0) || a.name.localeCompare(b.name) || a.node.localeCompare(b.node))
  else rows.sort((a,b)=>b.latest-a.latest || b.sum-a.sum || b.queue-a.queue || b.count-a.count || a.name.localeCompare(b.name) || a.node.localeCompare(b.node))
  return {history,rows}
}

function timeline(history,values,kind,thresholds,leaders) {
  const peak=Math.max(kind?fullPercent:1,...values)
  return `<div class="pressure-bars">${values.map((v,i)=>{
    const leader=leaders?.[i]
    const label=time(history[i].at)+' · '+(kind?percent(v):v==null?'No comparison':number(v))+(leader?' · '+leader.name+' · '+leader.node:'')
    const tone=kind?metricTone(kind,v,thresholds) || 'normal':'burst'
    return `<span title="${esc(label)}"><i class="${v==null?'gap':v?tone:''}" style="height:${100*v/peak}%"></i></span>`
  }).join('')}</div>`
}

function capacityView(kind,history,rows,picked,thresholds) {
  const queue=kind==='queue'
  const values=picked?.usage || history.map((_,i)=>largest(rows.map(r=>r.usage[i])))
  const leaders=values.map((v,i)=>v==null?null:picked || rows.find(r=>r.usage[i]===v))
  const top=picked || leaders.at(-1)
  const idle=queue && !picked && top?.now===0
  const title=idle?'Bounded queues idle':top?esc(top.name+' · '+top.node):'No usage percentage available'
  const amount=r=>pressureAmount(kind,r.used,r.limit)
  const peak=largest(values)
  const overhead=top?.overhead!=null && top.overhead!==1 && !queue?
    `<small>Estimated ${pressureBytes(top.estimated)} × ${number(top.overhead,3)} overhead</small>`:''
  const active=values.at(-1)
  const first=picked || rows.filter(r=>r.forecast).sort((a,b)=>a.forecast.SecondsToFull-b.forecast.SecondsToFull)[0]
  const predictionText=first?.forecast?esc(predictionDetail(first.forecast)):''
  const prediction=!predictionText?'':picked?`<div class="pressure-prediction">${predictionText}</div>`:
    `<button class="pressure-prediction" data-source="${esc(identity(first.id,kind,first.name))}">
      ${icon('rising',16)}<span>${esc(first.name+' · '+first.node)} · ${predictionText}</span></button>`
  const series=`<div class="pressure-series">
    <div><strong>${title}</strong>${picked?'<button class="link" data-source="">Clear selection</button>':'<small>Highest usage</small>'}</div>
    <div><span class="measure ${metricTone(kind,active,thresholds)}">${percent(active)}${top && !idle?' · '+esc(amount(top)):''}</span><span>Peak ${percent(peak)}</span></div>
    ${overhead}${prediction}${timeline(history,values,kind,thresholds,leaders)}
    <div><small>${time(history[0].at)}</small><small>${time(history.at(-1).at)}</small></div></div>`
  const columns=`<div class="usage-row"><span>${queue?'Pool':'Breaker'} / node</span><span>${queue?'Queued':'Used'} / limit</span><span>Usage</span><span>Peak</span><span>${queue?'Rejected':'Trips'}</span></div>`
  const ordered=picked?[picked,...rows.filter(r=>r!==picked)]:rows
  const table=ordered.map(r=>`<button class="usage-row" data-source="${esc(identity(r.id,kind,r.name))}" aria-pressed="${r===picked}" title="View history for ${esc(r.name)} on ${esc(r.node)}">
    <span><b>${esc(r.name)} ${icon('right',13)}</b><small>${esc(r.node)}</small>${r.forecast?`<small class="eta-label">${esc(estimate(r.forecast))}</small>`:''}</span>
    <span>${esc(amount(r))}</span>
    <span class="measure ${metricTone(kind,r.now,thresholds)}">${percent(r.now)}<i><i style="width:${Math.min(fullPercent,r.now || 0)}%"></i></i></span>
    <span class="measure ${metricTone(kind,r.high,thresholds)}">${percent(r.high)}</span>
    <span class="${r.latest?'red':''}">${number(r.latest)}</span></button>`).join('')
  return series+`<h3>${queue?'Thread pools':'Circuit breakers'}</h3><div class="pressure-list" data-scroll="sources">${columns}${table}</div>`
}

export function pressureView(entry,selection) {
  const {kind,node,source}=selection
  const pools=kind==='rejected' || kind==='queue'
  const {history,rows}=pressureRows(entry,kind,node,source)
  const options=new Map(entry.data.nodes.map(n=>[n.raw.ID,n.name]))
  for (const r of rows) {
    if (!options.has(r.id)) options.set(r.id,r.node+' · previous node')
  }
  if (node && !options.has(node)) options.set(node,node)
  const picked=rows.find(r=>identity(r.id,kind,r.name)===source)
  const visible=rows.filter(r=>r.sum || r.count || r.queue || r===picked)
  const label=pools?'Pool':'Breaker'
  const controls=Object.keys(tabs).map(key=>{
    const related=picked && (usageKinds[key] || key)===(usageKinds[kind] || kind)
    const focus=related?identity(picked.id,key,picked.name):''
    return `<button data-kind="${key}" data-focus="${esc(focus)}" aria-pressed="${kind===key}">${tabs[key]}</button>`
  }).join('')
  const picker=`<select aria-label="Filter by node" id="pressure-node"><option value="">All nodes</option>${[...options].map(([id,name])=>
    `<option value="${esc(id)}" ${node===id?'selected':''}>${esc(name)}</option>`).join('')}</select>`
  const heading=`<div class="pressure-title"><small>${esc(entry.label)}</small><h2>${pressureKinds[kind]}</h2></div>
    <div class="pressure-controls"><div>${controls}</div>${picker}</div>
    ${entry.pressureForecastError?'<p>Time to limit unavailable.</p>':''}
    ${entry.error?'<p class="red">Cluster unavailable · Last successful sample '+time(entry.data.point.at)+'</p>':''}`
  if (source && !picked) return heading+'<p>History for the selected source is unavailable.</p><button class="link" data-source="">Clear selection</button>'
  if (!history.length || !rows.length) return heading+'<p>No '+label.toLowerCase()+' counters reported for this selection.</p>'
  const status=entry.temporary?'<p>History stays in this tab. Browser storage is unavailable.</p>':''
  if (Object.hasOwn(usageKinds,kind)) return heading+capacityView(kind,history,rows,picked,entry.data.cluster.raw.Thresholds)+status
  const list=selection.all || !visible.length?rows:visible
  const values=picked?.values || history.map((_,i)=>total(rows.map(r=>r.values[i])))
  const latest=values.at(-1)
  const sum=total(values)
  const title=picked?esc(picked.name+' · '+picked.node):node?esc(options.get(node)):'All nodes'
  const info=sum==null?'Waiting for a comparable sample':sum?number(sum)+' across '+sampleCount(history.length):'No new events in '+sampleCount(history.length)
  const detail=picked?`<small>Peak ${number(picked.peak)}${pools?' · Queued '+number(picked.queue):''} · Lifetime ${number(picked.count)}</small>`:''
  const series=`<div class="pressure-series">
    <div><strong>${title}</strong>${picked?'<button class="link" data-source="">Clear selection</button>':''}</div>
    <div><span class="${latest?'red':''}">${latest==null?'—':number(latest)+' new'}</span><span>${info}</span></div>
    ${detail}${timeline(history,values)}
    <div><small>${time(history[0]?.at)}</small><small>${time(history.at(-1)?.at)}</small></div></div>`
  const toggle=visible.length && visible.length<rows.length?`<button class="link" data-toggle-idle>${selection.all?'Hide idle':'Show all ('+number(rows.length)+')'}</button>`:''
  const table=`<div class="pressure-caption"><h3>${pools?'Thread pools':'Circuit breakers'}</h3>${toggle}</div>
    <div class="pressure-list" data-scroll="sources"><div class="pressure-columns"><span>${label} / node</span><span>New</span><span>Window</span>
      <span>Peak</span>${pools?'<span>Queue</span>':''}<span>Lifetime</span></div>
    ${list.map(r=>`<button class="pressure-columns" data-source="${esc(identity(r.id,kind,r.name))}" aria-pressed="${r===picked}" title="View history for ${esc(r.name)} on ${esc(r.node)}">
      <span><b>${esc(r.name)} ${icon('right',13)}</b><small>${esc(r.node)}${r.last?' · '+time(r.last):''}</small></span>
      <span class="${r.latest?'red':''}">${number(r.latest)}</span><span>${number(r.sum)}</span><span>${number(r.peak)}</span>
      ${pools?`<span>${number(r.queue)}</span>`:''}<span>${number(r.count)}</span></button>`).join('')}</div>`
  const events=history.flatMap((p,i)=>{
    if (!values[i]) return []
    const causes=(picked?[picked]:rows).filter(r=>r.values[i]).map(r=>
      `<span>${esc(r.name)} · ${esc(r.node)} <b>+${number(r.values[i])}</b></span>`).join('')
    return [`<div><time title="${esc(new Date(p.at).toLocaleString())}">${time(p.at)}</time><div>${causes}</div></div>`]
  }).reverse()
  const log=events.length?`<h3>Recent increases</h3><div class="pressure-events" data-scroll="events">${events.join('')}</div>`:''
  return heading+series+log+table+status
}
