import {bytes,esc,icon,number,percent,sampleCount,time} from './ui.js'
import {workerIdentity,highShare,elevatedShare} from './thread-model.js'
import {spikeQueries,elapsed} from './tasks.js'
import {metricTone} from './model.js'

export const jvmLabel='CPU, heap & GC'
const metrics={cpu:'CPU',heap:'JVM heap',gcPressure:'GC pressure'}
const scale=100, tick=25, msPerSecond=1000
const axis=points=>{
  const first=points[0].at, span=points.at(-1).at-first
  const max=Math.max(scale,...points.flatMap(p=>Object.keys(metrics).map(k=>p[k]).filter(Number.isFinite)))
  const top=Math.ceil(max/scale)*scale
  return {top,x:p=>span?(p.at-first)*scale/span:scale,y:v=>scale-v*scale/top}
}

export function heapChange(p) {
  if (!(p.collections>0)) return '—'
  const signed=(n,format)=>!Number.isFinite(n)?'':(n<0?'−':n>0?'+':'')+format(Math.abs(n))
  return [signed(p.heapDeltaBytes,n=>bytes(n,1)),signed(p.heapDeltaPoints,n=>number(n,1)+' pp')].filter(Boolean).join(' · ') || '—'
}

function readings(p) {
  return Object.entries(metrics).map(([key,label])=>
    `<span class="trace-${key}">${label} <b class="measure ${metricTone(key,p[key],p.thresholds)}">${percent(p[key])}</b></span>`).join('')
}

function traces(points,compact=false) {
  const {x,y,top}=axis(points)
  const ticks=Array.from({length:scale/tick+1},(_,i)=>i*tick*top/scale)
  const lines=Object.keys(metrics).map(key=>{
    let path='',connected=false
    const dots=[]
    for (const [i,p] of points.entries()) {
      if (!Number.isFinite(p[key])) {
        connected=false
        continue
      }
      const cx=x(p), cy=y(p[key])
      path+=(connected && !p.breakBefore?'L':'M')+cx+','+cy
      connected=true
      if (!Number.isFinite(points[i+1]?.[key]) || points[i+1]?.breakBefore) {
        dots.push(`<i class="trace-dot trace-${key}" style="left:${cx}%;top:${cy}%"></i>`)
      }
    }
    return `<svg class="trace-${key}" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true"><path d="${path}" vector-effect="non-scaling-stroke"/></svg>${dots.join('')}`
  })
  const grid=ticks.map(v=>`<span class="jvm-grid" style="top:${y(v)}%">${compact?'':`<small>${v}%</small>`}</span>`).join('')
  const marks=points.filter(p=>p.collections>0).map(p=>
    `<i class="gc-mark" style="left:${x(p)}%;top:${y(p.gcPressure ?? 0)}%" title="${time(p.at)} · ${number(p.collections)} GC · Net heap change ${heapChange(p)}"></i>`).join('')
  return grid+lines.join('')+marks
}

export function jvmPreview(points) {
  if (!points.length) return ''
  const last=points.at(-1)
  const recent=points.findLast(p=>p.collections>0)
  const change=recent && heapChange(recent)
  const note=change && change!=='—'?`Last GC interval · Net heap ${change}`:sampleCount(points.length)
  return `<button class="jvm-preview" data-chart="jvm" aria-label="Compare CPU, JVM heap and GC pressure history">
    <span class="jvm-legend">${readings(last)}${icon('expand',15)}</span>
    <span class="jvm-traces">${traces(points,true)}</span>
    <span class="ticks"><span>${points.length>1?time(points[0].at):''}</span><span>${note}</span><span>${time(last.at)}</span></span></button>`
}

export function jvmChart(points,node) {
  const title=`<h2>${jvmLabel}</h2><div class="jvm-name">${esc(node)} · ${sampleCount(points.length)}</div>`
  if (!points.length || !points.some(p=>Object.keys(metrics).some(k=>Number.isFinite(p[k])))) return title+'<p>No samples for this node yet.</p>'
  const last=points.at(-1)
  const peak=key=>points.reduce((best,p,i)=>Number.isFinite(p[key]) && (best<0 || p[key]>=points[best][key])?i:best,-1)
  const collection=points.findLastIndex(p=>p.collections>0)
  const duration=p=>p?.queries?.Rows?.[0]?.RunningMS ?? -1
  const longest=points.reduce((best,p,i)=>duration(p)>=0 && duration(p)>=duration(points[best])?i:best,-1)
  const queryJump=longest<0?'':`<button class="link" data-sample="${longest}">Longest search ${elapsed(duration(points[longest]))}</button>`
  const jump=(label,i,key)=>i<0?'':`<button class="link" data-sample="${i}">${label} ${key?percent(points[i][key]):time(points[i].at)}</button>`
  const overlap=points.filter(p=>p.cpu>=p.thresholds?.HighCPUThreshold && p.gcPressure>=p.thresholds?.GCWarningPercent).length
  return `${title}<div class="jvm-legend">${readings(last)}</div>
    <div class="jvm-axis">
      <div id="plot" class="jvm-traces" role="slider" tabindex="0" aria-label="Node samples" aria-valuemin="1" aria-valuemax="${points.length}">
        ${traces(points)}<i class="jvm-cursor" data-top="${axis(points).top}"></i>
      </div>
      <div class="ticks"><span>${time(points[0].at)}</span><span>${time(last.at)}</span></div>
    </div>
    <output class="jvm-interval">${interval(last)}</output>
    <div class="jvm-jumps">${jump('Peak CPU',peak('cpu'),'cpu')}${jump('Peak GC',peak('gcPressure'),'gcPressure')}${jump('Last GC',collection)}${queryJump}<button class="link" data-latest>Latest</button></div>
    <div class="query-links"><button class="link" data-recurring>Recurring queries ${icon('arrow',14)}</button></div>
    <div class="spike-details">
    <section class="spike-queries" aria-label="Queries at selected sample">${spikeQueries(last)}</section>
    <section class="spike-threads" aria-label="Hot threads at selected sample">${spikeThreads(last)}</section></div>
    ${overlap?`<p>High CPU and GC pressure coincided in ${sampleCount(overlap)} across this chart.</p>`:''}
    <p class="jvm-note">Net heap change includes allocations between polls.</p>`
}

function interval(p) {
  const pressure=metricTone('gcPressure',p.gcPressure,p.thresholds)
  const warning=pressure?` <b class="measure ${pressure}">High GC pressure</b> ·`:''
  const count=p.collections==null?'GC unavailable':number(p.collections)+(p.collections===1?' collection':' collections')
  const duration=p.gcMS!=null?' · '+number(p.gcMS)+' ms'+(p.elapsedMS?' in '+number(p.elapsedMS/msPerSecond,2)+' s':''):''
  const before=p.heapBytes!=null && p.heapDeltaBytes!=null?bytes(p.heapBytes-p.heapDeltaBytes,1)+' → ':''
  const heap=p.heapBytes!=null?'Heap '+before+bytes(p.heapBytes,1):''
  const change=p.collections>0?`<span>Net heap change <b>${heapChange(p)}</b></span>`:''
  return `<span><time>${time(p.at)}</time> ·${warning} ${count}${duration}</span>${change}<small>${heap}</small>`
}

export function nearestSample(points,plot,clientX) {
  if (!points.length) return -1
  const start=points[0].at,duration=points.at(-1).at-start
  const box=plot.getBoundingClientRect()
  const position=start+duration*(clientX-box.left)/box.width
  return points.reduce((a,b,i)=>Math.abs(points[a].at-position)<Math.abs(b.at-position)?a:i,0)
}

export function spikeThreads(p) {
  const capture=p.threads
  const heading=`<div class="spike-heading"><h3>Hot threads · ${time(p.at)}</h3><small>${capture?.interval?esc(capture.interval)+' · ':''}CPU per core</small></div>`
  if (!capture) return heading+`<p>${p.awaiting?'Sampling hot threads…':'No hot thread capture for this sample.'}</p>`
  if (!capture.rows.length) return heading+'<p>Elasticsearch reported no active threads.</p>'
  return heading+capture.rows.map(t=>{
    const tone=t.value>=highShare?'red':t.value>=elevatedShare?'yellow':''
    const worker=workerIdentity(t.name)
    return `<div class="spike-worker"><span><strong>${esc(t.label)}</strong> <small>${esc(worker)}</small></span>
      <b class="measure ${tone}">${percent(t.value)}</b>
      ${t.frame?`<small>${esc(t.frame)}</small>`:''}</div>`
  }).join('')
}

export function inspectJVM(root,p) {
  const workers=root.querySelector('.spike-threads')
  workers.innerHTML=spikeThreads(p)
  const queries=root.querySelector('.spike-queries')
  queries.innerHTML=spikeQueries(p)
  const legend=root.querySelector('.jvm-legend'), detail=root.querySelector('.jvm-interval')
  legend.innerHTML=readings(p)
  detail.innerHTML=interval(p)
  return [...legend.children,...detail.children,queries.querySelector('h3'),workers].map(el=>el.textContent).join(' · ')
}
