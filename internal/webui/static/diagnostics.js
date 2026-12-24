import {esc,icon,number,time,percent,bytes,size,unit,sampleCount} from './ui.js'
import {model,healthLabels,clusterStatus,metricTone,visibleIssues} from './model.js'
import {issueList} from './issues.js'
import {clusterMetrics} from './details.js'
import {action,group,field,choose,grid,quantity,resource,box,stats} from './workbench.js'
import {mountThreads} from './hot-threads.js'
import {recurringQueries,recurringTool} from './recurring.js'
import {history} from './history.js'

const heapAdvisory=75, diskAdvisory=85, sustainedHeap=80, second=1000
const ratio=(n,d)=>d>0 && n!=null?n/d:null
const system=(m,i)=>m.cluster.raw.SystemIndices?.[i.name]===true
const info=items=>items.filter(Boolean).map(text=>`<p>${esc(text)}</p>`).join('')
const total=(rows,get)=>rows.reduce((sum,row)=>sum+get(row),0)
const shortcut=(id,name)=>`<button class="link" data-tool="${id}">${name} ${icon('arrow',14)}</button>`

export function diagnostics(ctx) {
  const {entry,content,id}=ctx
  if (id==='threads') return mountThreads(content,entry,ctx.signal,null,ctx.selection,ctx.changed)
  if (!entry.data) {
    content.innerHTML=box('No cluster sample','<p>Waiting for metrics. Check the connection or choose another cluster.</p>')
    ctx.update=()=>{if(entry.data) {ctx.update=null;diagnostics(ctx)}}
    return
  }
  if (id===recurringTool) return recurringQueries(ctx)
  if (id==='history') return history(ctx)
  if (id==='checks') return checks(ctx)
  content.innerHTML=group(action('reload',icon('refresh',15)+' Refresh')+'<p id="asof"></p>')+'<div id="analysis"></div>'
  function render(m) {
    ctx.el('asof').textContent='Sampled '+time(m.point.at)
    const target=ctx.el('analysis')
    if (id==='distribution') distribution(target,m)
    if (id==='segments') segments(target,m)
    if (id==='system') systemIndices(target,m)
  }
  ctx.on('reload',async()=>render(model(await ctx.sample(ctx.signal),entry.data.cluster.raw)))
  render(entry.data)
}

function distribution(target,m) {
  const b=m.cluster.raw.Balance
  const nodes=m.nodes.filter(n=>n.groups.includes('data') || n.shards.length)
  const missing=m.shards.filter(s=>!s.node)
  target.innerHTML=(b?stats([['Most loaded',b.MostLoadedNode+' · '+b.MaxShards],['Least loaded',b.LeastLoadedNode+' · '+b.MinShards],
    ['Min / max',percent(b.BalanceRatio*100)],['Unplaced copies',number(missing.length),missing.some(s=>s.type==='Primary')?'danger':missing.length?'warning':'']])+(b.IsBalanced?'':info([b.Recommendation])):'')+
    box('Node distribution','<div id="node-dist"></div>')+box('Shard distribution',group(
      choose('copies','Show',['All copies','Primary','Replica']))+'<div id="matrix"></div>')
  const primaries=n=>n.shards.filter(s=>s.type==='Primary').length
  grid(target.querySelector('#node-dist'),['Node','IP','Indices','Primaries','Replicas','Shards','Store','Disk used'],nodes.map(n=>
    [resource(n),n.raw.IP,n.indices.size,primaries(n),n.shards.length-primaries(n),n.shards.length,quantity(n.activity?.StoreBytes,bytes),quantity(n.disk,percent,metricTone('disk',n.disk,m.point.thresholds))]))
  const select=target.querySelector('#copies')
  function matrix() {
    const rows=m.indices.map(i=>{
      const shards=i.shards.filter(s=>!select.selectedIndex || s.type===select.value)
      const counts=new Map()
      for (const s of shards) counts.set(s.node,(counts.get(s.node)||0)+1)
      function placement(node) {
        const value=counts.get(node)||0
        return {value,text:value,share:shards.length?value/shards.length:0,missing:!node}
      }
      return [resource(i),shards.length,placement(),...nodes.map(placement)]
    })
    grid(target.querySelector('#matrix'),['Index','Total','Unplaced',...nodes.map(n=>n.name)],rows)
  }
  select.onchange=matrix
  matrix()
}

function segments(target,m) {
  const s=m.cluster.raw, t=s.Thresholds
  const rows=s.SegmentRows || [], count=total(rows,r=>r.SegmentCount), mem=total(rows,r=>r.SizeBytes)
  target.innerHTML=stats([['Segments',number(count)],['Memory',bytes(mem)],['Mean memory',bytes(ratio(mem,count))],
    ['Count > '+number(t.HighSegmentThreshold),number(s.Segments?.HighSegmentIndices)],['Size < '+bytes(t.SmallSegmentThreshold),number(s.Segments?.SmallSegmentIndices)],['Size > '+bytes(t.LargeSegmentThreshold),number(s.Segments?.LargeSegmentIndices)]])+
    box('Segment analysis','<div id="segment-table"></div>')+
    box('Lucene memory','<div id="lucene-table"></div>')
  grid(target.querySelector('#segment-table'),['Index','Count','Memory','Store','Est. size per segment','Findings'],rows.map(r=>{
    const avg=ratio(r.StoreBytes || null,r.SegmentCount)
    const notes=[r.SegmentCount>t.HighSegmentThreshold && 'High count',avg!=null && avg<t.SmallSegmentThreshold && 'Small',avg>t.LargeSegmentThreshold && 'Large']
    const item=m.entities.get('index:'+r.Index)
    return [item?resource(item):r.Index,r.SegmentCount,quantity(r.SizeBytes,bytes),quantity(r.StoreBytes,bytes),quantity(avg,bytes),{text:notes.filter(Boolean).join(' · ') || '—',tone:notes.some(Boolean)?'yellow':''}]
  }))
  const keys=['Segment','Terms','Stored','DocValues','Points','Norms','Index','FixedBitSet','VersionMap']
  grid(target.querySelector('#lucene-table'),['Index','Segments','Terms','Stored fields','Doc values','Points','Norms','Index memory','Fixed bit set','Version map','Unsafe ID timestamp'],
    m.indices.filter(i=>i.lucene).map(i=>[resource(i),...keys.map(k=>quantity(i.lucene[k+'MemoryBytes'],bytes)),i.lucene.MaxUnsafeAutoIDTimestamp]))
}

function systemIndices(target,m) {
  const indices=m.indices.filter(i=>system(m,i)), shards=m.shards.filter(s=>system(m,s.index))
  target.innerHTML=box('System indices · '+indices.length,'<div id="sys-indices"></div>')+box('System shards · '+shards.length,'<div id="sys-shards"></div>')
  grid(target.querySelector('#sys-indices'),['Index','Health','Status','Documents','Size','Primaries','Replicas','Alias'],indices.map(i=>
    [resource(i),i.status,i.raw.Status,i.raw.DocsCount,size(i.raw.StoreSize),i.raw.Primary,i.raw.Replica,i.raw.Alias]))
  grid(target.querySelector('#sys-shards'),['Index','Shard','State','Size','Node','IP'],shards.map(s=>
    [resource(s.index),resource(s),s.raw.State,size(s.raw.Store),s.raw.Node || 'Unassigned',s.raw.IP]))
}

function reading(m) {
  const {Health:h,Resources:r}=m.cluster.raw
  const c=m.cluster.counters
  return {time:m.point.at,health:h.Status,missing:h.UnassignedShards,cpu:m.point.cpu,cpuAvg:m.point.cpuAvg,cpuHigh:m.point.cpuHigh,heap:r?.HeapUsage ?? m.point.heap,
    disk:r?.DiskTotal ? 100*(1-r.DiskAvailable/r.DiskTotal) : m.point.disk, query:ratio(c.QueryTime,c.Queries),write:ratio(c.WriteTime,c.Writes)}
}

function report(target,m) {
  const s=m.cluster.raw, h=s.Health, w=s.ShardWarnings, sample=reading(m)
  const noAlias=m.indices.filter(i=>!system(m,i) && (i.raw.Alias==='-' || i.raw.Alias===''))
  const plans=s.Scale?.OverScaledIndices || []
  const advice=[
    ...(w?.CriticalIssues || []),...(w?.WarningIssues || []),...(w?.Recommendations || []),
    h.DelayedUnassignedShards && 'Delayed allocation is active. Check whether the missing nodes will rejoin.',
    h.NumberOfInFlightFetch && 'Monitor in-flight shard fetches and node response times.',
    h.TaskMaxWaitingInQueueMillis>second && 'Cluster tasks have waited over a second. Inspect master load.',
    h.ActiveShardsPercentAsNumber<100 && 'Review replica settings and node availability until all shard copies are active.',
    sample.disk>diskAdvisory && 'Data node disk use exceeds 85%. Review retention and index lifecycle policies.',
    sample.heap>heapAdvisory && 'Average heap use exceeds 75%. Monitor garbage collection and memory pressure.',
    ...m.nodes.filter(n=>n.heap>heapAdvisory).map(n=>`${n.name} uses ${percent(n.heap)} heap. Check old generation and heap sizing.`),
    s.Segments?.SmallSegmentIndices && 'Review small segments and refresh intervals in Segments & Lucene.',
    ...(s.Scale?.WarningIssues || [])
  ]
  const status=clusterStatus(m)
  target.innerHTML=stats([['Overall',healthLabels[status],'measure '+status],['Allocation',h.Status,'measure '+h.Status],['Unassigned',number(h.UnassignedShards),h.UnassignedShards?'measure '+h.Status:''],
    ['Mean query',unit(sample.query,' ms')],['Mean write',unit(sample.write,' ms')],['Sample',time(m.point.at)]])+
    box('Findings & recommendations',issueList(visibleIssues(m),true)+info(advice)+group(shortcut('threads','Hot threads')+shortcut('distribution','Distribution')+shortcut('segments','Segments & Lucene')))+
    (plans.length?box('Shard sizing recommendations','<div id="plans"></div>'+shortcut('calculator','Model shard placement')):'')+
    (noAlias.length?box('Indices without aliases · '+noAlias.length,'<div id="alias-list"></div>'):'')+
    clusterMetrics(m)
  if (plans.length) grid(target.querySelector('#plans'),['Index','Primaries','Suggested','Range','Confidence','Reasoning','Size','Documents','Search /s','Write /s'],plans.map(p=>{
    const r=p.Recommendation
    return [{text:p.Name,key:'index:'+p.Name},p.PrimaryShards,r.Recommended,`${r.MinAcceptable}–${r.MaxAcceptable}`,percent(r.Confidence*100),r.Reasoning,bytes(p.IndexSize),number(p.DocCount),number(m.entities.get('index:'+p.Name)?.search,2),number(m.entities.get('index:'+p.Name)?.indexing,2)]
  }),false)
  if (noAlias.length) grid(target.querySelector('#alias-list'),['Index','Health','Documents','Size'],noAlias.map(i=>[resource(i),i.status,i.raw.DocsCount,size(i.raw.StoreSize)]),false)
}

function trends(target,rows,t,done) {
  const hits=check=>rows.filter(check).length
  const warn=[
    hits(r=>r.health==='red') && 'Red allocation detected. Recover missing primaries first.',
    hits(r=>r.missing>0) && 'Check allocation decisions for unassigned copies.',
    hits(r=>r.cpuHigh) && 'High CPU on at least one node. Check hot threads for recurring workers.',
    hits(r=>r.heap>sustainedHeap)>rows.length/3 && 'Sustained heap pressure. Inspect JVM pools and collection times.',
    hits(r=>r.disk>diskAdvisory) && 'Disk use above 85%. Review retention and disk watermarks.',
    hits(r=>r.query>t.SlowQueryMS) && 'Slow searches. Review query profiles and shard fan-out.',
    hits(r=>r.write>t.SlowIndexMS) && 'Slow writes. Check bulk size, refresh and merge pressure.'
  ]
  target.innerHTML=box(`${done?'Check complete':'Monitoring'} · ${sampleCount(rows.length)}`,info(warn)+
    '<div id="trend-table"></div>')
  grid(target.querySelector('#trend-table'),['Time','Health','Unassigned','Max CPU','Avg CPU','Heap','Disk','Mean query ms','Mean write ms'],
    [...rows].reverse().map(r=>[time(r.time),{text:r.health,tone:r.health},quantity(r.missing,number,r.missing && r.health),quantity(r.cpu,percent,r.cpuHigh),quantity(r.cpuAvg,percent),
      quantity(r.heap,percent,metricTone('heap',r.heap,t)),quantity(r.disk,percent,metricTone('disk',r.disk,t)),
      quantity(r.query,n=>number(n,2),r.query>t.SlowQueryMS?'yellow':''),quantity(r.write,n=>number(n,2),r.write>t.SlowIndexMS?'yellow':'')]),false)
}

function checks(ctx) {
  const {content,el,on,entry,signal,value,run}=ctx
  const seconds='type="number" min="1" max="86400" required'
  content.innerHTML=box('',group(field('duration','Duration (s)',60,seconds)+field('period','Interval (s)',5,seconds),
    action('monitor','Start timed check','primary')+action('once','Check now')))+
    '<div id="trends"></div><div id="report"></div>'
  let previous=entry.data, timer, rows=[], running=false
  report(el('report'),previous)
  function finish() {
    clearTimeout(timer)
    running=false
    content.querySelector('[data-action=monitor]').textContent='Start timed check'
    content.querySelector('[data-action=once]').disabled=false
    if (rows.length) trends(el('trends'),rows,previous.cluster.raw.Thresholds,true)
  }
  signal.addEventListener('abort',()=>clearTimeout(timer),{once:true})
  async function read() {
    const snapshot=await ctx.sample(signal)
    previous=model(snapshot,previous.cluster.raw)
    report(el('report'),previous)
  }
  on('once',read)
  on('monitor',async()=>{
    if (running) return finish()
    if (!el('duration').reportValidity() || !el('period').reportValidity()) return
    const duration=+value('duration')*second, step=+value('period')*second
    const end=Date.now()+duration
    rows=[]
    running=true
    content.querySelector('[data-action=monitor]').textContent='Stop check'
    content.querySelector('[data-action=once]').disabled=true
    async function tick() {
      try {
        const next=Date.now()+step
        await read()
        rows.push(reading(previous))
        trends(el('trends'),rows,previous.cluster.raw.Thresholds,false)
        if (Date.now()>=end) return finish()
        timer=setTimeout(()=>run(tick),Math.max(0,Math.min(end,next)-Date.now()))
      } catch(e) {finish();throw e}
    }
    await tick()
  })
}
