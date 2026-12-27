import {esc,icon,number,time,percent,bytes,size,unit,sampleCount,getIncludeSystem,setIncludeSystem,copyText} from './ui.js'
import {model,healthLabels,clusterStatus,metricTone,visibleIssues} from './model.js'
import {issueList} from './issues.js'
import {clusterMetrics} from './details.js'
import {action,group,field,choose,grid,quantity,resource,box,stats} from './workbench.js'
import {mountThreads} from './hot-threads.js'
import {recurringQueries,recurringTool} from './recurring.js'
import {history} from './history.js'

const heapAdvisory=75, diskAdvisory=85, sustainedHeap=80, second=1000
const ratio=(n,d)=>d>0 && n!=null?n/d:null
const system=(m,i)=>m.cluster.raw.SystemIndices?.[i.name]===true || String(i.name || '').startsWith('.')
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
    if (id==='distribution') distribution(target,m,ctx)
    if (id==='segments') segments(target,m)
    if (id==='system') systemIndices(target,m)
  }
  ctx.on('reload',async()=>render(model(await ctx.sample(ctx.signal),entry.data.cluster.raw)))
  render(entry.data)
}

function distribution(target,m,ctx={}) {
  const b=m.cluster.raw.Balance
  const allocationUnavailable=(m.cluster.raw.Unavailable || []).includes('shard allocation')
  const nodes=m.nodes.filter(n=>n.groups.includes('data') || n.shards.length)
  let includeSystem=getIncludeSystem()
  let issueFilter=['all','unplaced','stacked','gaps'].includes(ctx.selection?.distFilter)?ctx.selection.distFilter:'all'
  let showSummary=false

  function activeIndices() {
    return includeSystem?m.indices:m.indices.filter(i=>!system(m,i))
  }
  function activeShards() {
    return includeSystem?m.shards:m.shards.filter(s=>!system(m,s.index))
  }

  target.innerHTML=`<div id="dist-stats"></div>`+
    box('Node distribution','<div id="node-dist"></div>')+
    box('Shard distribution map',group(
      choose('copies','Show',['All copies','Primary','Replica'])+
      `<button type="button" id="dist-sys-toggle" class="control sys-toggle" aria-pressed="${includeSystem}" aria-label="Include system indices" title="Include system indices"><span>System indices</span><span class="sys-dot" aria-hidden="true"></span></button>`,
      action('summarize','Summarize','primary'))+
      `<div class="dist-filters" role="group" aria-label="Filter shard distribution">
        <button type="button" class="dist-chip active" data-dist-filter="all">All indices</button>
        <button type="button" class="dist-chip" data-dist-filter="unplaced">Unplaced</button>
        <button type="button" class="dist-chip" data-dist-filter="stacked">Stacked (2+)</button>
        <button type="button" class="dist-chip" data-dist-filter="gaps">Gaps (0)</button>
      </div>
      <div class="dist-legend" aria-label="Shard placement legend">
        <span class="legend-chip"><i class="swatch missing"></i>Unplaced</span>
        <span class="legend-chip"><i class="swatch gap"></i>Gap (0)</span>
        <span class="legend-chip"><i class="swatch ok"></i>1 copy</span>
        <span class="legend-chip"><i class="swatch stacked"></i>2+ stacked</span>
      </div>
      <div id="dist-summary" hidden></div><div id="matrix"></div>`)

  const select=target.querySelector('#copies')
  const sysToggle=target.querySelector('#dist-sys-toggle')
  const summaryBox=target.querySelector('#dist-summary')
  const summaryBtn=target.querySelector('[data-action="summarize"]')
  const statsBox=target.querySelector('#dist-stats')

  function renderTop() {
    if (allocationUnavailable) {
      const unassigned=m.cluster.raw.Health?.UnassignedShards
      const unassignedTone=unassigned?(m.cluster.raw.Health.Status==='red'?'danger':'warning'):''
      statsBox.innerHTML=stats([
        ['Allocation data','Unavailable','warning'],
        ['Min / max','Unknown','warning'],
        ['Unassigned (cluster-wide)',number(unassigned),unassignedTone]
      ])+info(['Shard allocation data is unavailable; per-node shard loads, balance ratio, and unplaced index breakdown cannot be calculated.'])
      grid(target.querySelector('#node-dist'),['Node','IP','Indices','Primaries','Replicas','Shards','Store','Disk used'],nodes.map(n=>
        [resource(n),n.raw.IP,'—','—','—','—',quantity(n.activity?.StoreBytes,bytes),quantity(n.disk,percent,metricTone('disk',n.disk,m.point.thresholds))]))
      return
    }
    const shards=activeShards()
    const missing=shards.filter(s=>!s.node)
    const nodeShards=n=>includeSystem?n.shards:n.shards.filter(s=>!system(m,s.index))
    const nodePrimaries=n=>nodeShards(n).filter(s=>s.type==='Primary').length
    const nodeIndices=n=>new Set(nodeShards(n).map(s=>s.index.name)).size
    const loads=nodes.map(n=>({name:n.name,count:nodeShards(n).length})).sort((a,b)=>b.count-a.count)
    const most=loads[0], least=loads[loads.length-1]
    const ratioVal=most && most.count>0 ? (least.count/most.count)*100 : null
    const scopeLabel=includeSystem?'all indices':'user indices'
    statsBox.innerHTML=(most?stats([
      [`Most loaded (${scopeLabel})`,`${most.name} · ${most.count}`],
      [`Least loaded (${scopeLabel})`,`${least.name} · ${least.count}`],
      ['Min / max',ratioVal==null?'—':percent(ratioVal)],
      ['Unplaced copies',number(missing.length),missing.some(s=>s.type==='Primary')?'danger':missing.length?'warning':'']
    ])+(b && !b.IsBalanced && includeSystem?info([b.Recommendation]):''):'')
    grid(target.querySelector('#node-dist'),['Node','IP','Indices','Primaries','Replicas','Shards','Store','Disk used'],nodes.map(n=>{
      const ns=nodeShards(n), p=nodePrimaries(n)
      return [resource(n),n.raw.IP,nodeIndices(n),p,ns.length-p,ns.length,quantity(n.activity?.StoreBytes,bytes),quantity(n.disk,percent,metricTone('disk',n.disk,m.point.thresholds))]
    }))
  }

  function copyLabel(list) {
    if (!list.length) return ''
    if (list.length>4) return `${list.length} copies`
    return list.map(s=>`${s.type==='Primary'?'P':'R'}${s.raw.Shard ?? ''}`).join(' · ')
  }

  function compute() {
    let stackedCells=0, gapCells=0, unplacedTotal=0, primaryCount=0, replicaCount=0
    const stackedList=[], missingList=[], gapList=[]
    const items=activeIndices()
    const allRows=[]
    for (const i of items) {
      const shards=i.shards.filter(s=>!select.selectedIndex || s.type===select.value)
      const byNode=new Map()
      for (const s of shards) {
        if (s.type==='Primary') primaryCount++; else replicaCount++
        if (!byNode.has(s.node)) byNode.set(s.node,[])
        byNode.get(s.node).push(s)
      }
      function placement(node) {
        const list=(byNode.get(node)||[]).slice().sort((a,b)=>Number(a.type!=='Primary')-Number(b.type!=='Primary') || Number(a.raw.Shard||0)-Number(b.raw.Shard||0))
        const value=list.length
        const isMissing=!node
        const state=isMissing?(value>0?'missing':'gap'):value===0?'gap':value>=2?'stacked':'ok'
        const details=list.map(s=>`${s.type==='Primary'?'P':'R'}${s.raw.Shard ?? ''}${s.raw.State?' ('+s.raw.State+')':''}`).join(', ')
        const label=isMissing?'Unplaced':node.name
        const tip=value?`${i.name} on ${label}: ${value} ${value===1?'copy':'copies'}${details?' · '+details:''}`:`${i.name} on ${label}: gap (0 copies)`
        return {value,text:value,copies:copyLabel(list),share:shards.length?value/shards.length:0,missing:isMissing && value>0,state,title:tip}
      }
      const unplaced=placement()
      const hasUnplaced=unplaced.value>0
      if (hasUnplaced) {
        unplacedTotal+=unplaced.value
        missingList.push({index:i.name,count:unplaced.value,key:i.key})
      }
      const emptyNodes=[]
      let hasStacked=false
      const nodeCells=nodes.map(n=>{
        const cell=placement(n)
        if (cell.value>=2) {
          hasStacked=true
          stackedCells++
          stackedList.push({index:i.name,node:n.name,count:cell.value,key:i.key})
        } else if (cell.value===0 && shards.length>0) {
          gapCells++
          emptyNodes.push(n.name)
        }
        return cell
      })
      const hasGaps=emptyNodes.length>0
      if (hasGaps) gapList.push({index:i.name,nodes:emptyNodes,key:i.key})
      const keep=issueFilter==='all' ||
        (issueFilter==='unplaced' && hasUnplaced) ||
        (issueFilter==='stacked' && hasStacked) ||
        (issueFilter==='gaps' && hasGaps)
      if (keep) allRows.push([resource(i),shards.length,unplaced,...nodeCells])
    }
    const idleNodes=[]
    const nodeLoad=nodes.map(n=>{
      const ns=(includeSystem?n.shards:n.shards.filter(s=>!system(m,s.index))).filter(s=>!select.selectedIndex || s.type===select.value)
      if (!ns.length) idleNodes.push({name:n.name,key:n.key})
      return {name:n.name,key:n.key,count:ns.length}
    })
    const maxLoad=nodeLoad.reduce((max,x)=>Math.max(max,x.count),0)
    const minLoad=nodeLoad.length?nodeLoad.reduce((min,x)=>Math.min(min,x.count),Infinity):0
    const skew=nodeLoad.length?maxLoad-minLoad:0
    return {indexCount:items.length,rows:allRows,stackedCells,gapCells,unplacedTotal,primaryCount,replicaCount,stackedList,missingList,gapList,idleNodes,nodeLoad,skew}
  }

  function renderSummary(data) {
    summaryBox.hidden=!showSummary
    summaryBtn.textContent=showSummary?'Hide summary':'Summarize'
    if (!showSummary) return
    const tips=[]
    if (allocationUnavailable) {
      tips.push('Shard allocation data is unavailable. Summary counts cannot be calculated until allocation data loads.')
    } else {
      if (data.idleNodes.length>0) tips.push(`${number(data.idleNodes.length)} node(s) hold 0 shards (${data.idleNodes.map(x=>x.name).join(', ')}). Check node roles, disk watermarks, or allocation awareness.`)
      if (data.unplacedTotal>0) tips.push(`${number(data.unplacedTotal)} shard copies are unplaced. Check node availability, disk watermarks, or replica count.`)
      if (data.stackedCells>0) tips.push(`${number(data.stackedCells)} node cell(s) hold 2+ shards of the same index. Consider rebalancing or checking shards-per-node settings.`)
      if (data.gapCells>0 && nodes.length>1) tips.push(`${number(data.gapCells)} empty slot(s) found across ${nodes.length} data nodes (some indices have no copy on one or more nodes).`)
      if (data.skew>1 && nodes.length>1) tips.push(`Shard load skew is ${number(data.skew)} between the busiest and least-loaded node.`)
      if (!tips.length) tips.push('Distribution looks balanced with no idle nodes, unplaced copies, gaps, or stacked cells for this filter.')
    }
    const section=(title,items)=>items.length?`<div class="dist-summary-group"><h4>${title}</h4><ul>${items.map(x=>`<li>${x}</li>`).join('')}</ul></div>`:''
    const mdLines=[
      `### Shard distribution summary (${m.cluster.raw.Health.ClusterName})`,
      `- Indices: ${data.indexCount} | Data nodes: ${nodes.length} | Primary/Replica: ${data.primaryCount}/${data.replicaCount}`,
      `- Idle nodes: ${data.idleNodes.length} | Load skew: ${data.skew} | Unplaced: ${data.unplacedTotal} | Stacked (2+): ${data.stackedCells} | Gaps: ${data.gapCells}`,
      ...(data.idleNodes.length?[`- Idle: ${data.idleNodes.map(x=>x.name).join(', ')}`]:[]),
      ...(data.missingList.length?[`- Unplaced: ${data.missingList.map(x=>`${x.index} (${x.count})`).join(', ')}`]:[]),
      ...(data.stackedList.length?[`- Stacked: ${data.stackedList.map(x=>`${x.index} on ${x.node} (${x.count})`).join(', ')}`]:[])
    ].join('\n')
    summaryBox.innerHTML=`<div class="dist-summary-card">
      <div class="dist-summary-head"><button type="button" class="control" data-copy-summary>Copy summary</button></div>
      ${stats([['Indices',number(data.indexCount)],['Data nodes',number(nodes.length)],['Primary / Replica',`${number(data.primaryCount)} / ${number(data.replicaCount)}`],
        ['Idle nodes',number(data.idleNodes.length),data.idleNodes.length?'warning':''],
        ['Load skew',number(data.skew),data.skew>1?'warning':''],
        ['Unplaced',number(data.unplacedTotal),data.unplacedTotal?'danger':''],
        ['Stacked (2+)',number(data.stackedCells),data.stackedCells?'warning':''],
        ['Empty gaps',number(data.gapCells)]])}
      ${info(tips)}
      <div class="dist-summary-cols">
        ${section('Idle nodes (0 shards)',data.idleNodes.map(x=>`<button data-key="${esc(x.key)}">${esc(x.name)}</button>: <span class="measure yellow">0 shards</span>`))}
        ${section('Unplaced shards',data.missingList.slice(0,8).map(x=>`<button data-key="${esc(x.key)}">${esc(x.index)}</button>: <span class="measure red">${x.count} unplaced</span>`))}
        ${section('Stacked placements (2+)',data.stackedList.slice(0,8).map(x=>`<button data-key="${esc(x.key)}">${esc(x.index)}</button> on <b>${esc(x.node)}</b>: <span class="measure yellow">${x.count} copies</span>`))}
        ${section('Node gaps (0 copies)',data.gapList.slice(0,8).map(x=>`<button data-key="${esc(x.key)}">${esc(x.index)}</button> missing on ${x.nodes.map(esc).join(', ')}`))}
      </div>
    </div>`
    summaryBox.querySelector('[data-copy-summary]').onclick=async()=>{
      const ok=await copyText(mdLines)
      ctx.tell?.(ok?'Distribution summary copied as Markdown.':'Clipboard unavailable — copy manually from the summary card.',!ok)
    }
  }

  function matrix() {
    renderTop()
    if (allocationUnavailable) {
      target.querySelector('#matrix').innerHTML=info(['Shard allocation matrix is unavailable because the shard allocation request failed.'])
      renderSummary(compute())
      target.querySelectorAll('[data-dist-filter]').forEach(btn=>btn.classList.toggle('active',btn.dataset.distFilter===issueFilter))
      return
    }
    const data=compute()
    const nodeHeaders=nodes.map(n=>{
      const ns=includeSystem?n.shards:n.shards.filter(s=>!system(m,s.index))
      const p=ns.filter(s=>s.type==='Primary').length
      return `${n.name} (${p}P/${ns.length-p}R)`
    })
    grid(target.querySelector('#matrix'),['Index','Total','Unplaced',...nodeHeaders],data.rows)
    renderSummary(data)
    target.querySelectorAll('[data-dist-filter]').forEach(btn=>btn.classList.toggle('active',btn.dataset.distFilter===issueFilter))
  }

  target.querySelector('.dist-filters').onclick=e=>{
    const chip=e.target.closest('[data-dist-filter]')
    if (!chip) return
    issueFilter=chip.dataset.distFilter
    if (ctx.selection) {
      ctx.selection.distFilter=issueFilter==='all'?'':issueFilter
      ctx.changed?.()
    }
    matrix()
  }
  sysToggle.onclick=()=>{
    includeSystem=!includeSystem
    setIncludeSystem(includeSystem)
    sysToggle.setAttribute('aria-pressed',String(includeSystem))
    matrix()
  }
  summaryBtn.onclick=()=>{
    showSummary=!showSummary
    renderSummary(compute())
  }
  select.onchange=matrix
  matrix()
}

function segments(target,m) {
  const s=m.cluster.raw, t=s.Thresholds
  let includeSystem=getIncludeSystem()
  target.innerHTML=group(`<button type="button" id="seg-sys-toggle" class="control sys-toggle" aria-pressed="${includeSystem}" aria-label="Include system indices" title="Include system indices"><span>System indices</span><span class="sys-dot" aria-hidden="true"></span></button>`)+
    `<div id="seg-stats"></div>`+
    box('Segment analysis','<div id="segment-table"></div>')+
    box('Lucene memory','<div id="lucene-table"></div>')
  const sysToggle=target.querySelector('#seg-sys-toggle')
  function draw() {
    const isSysName=name=>s.SystemIndices?.[name]===true || String(name || '').startsWith('.')
    const rows=(s.SegmentRows || []).filter(r=>includeSystem || !isSysName(r.Index))
    const count=total(rows,r=>r.SegmentCount), mem=total(rows,r=>r.SizeBytes)
    target.querySelector('#seg-stats').innerHTML=stats([['Segments',number(count)],['Memory',bytes(mem)],['Mean memory',bytes(ratio(mem,count))],
      ['Count > '+number(t.HighSegmentThreshold),number(rows.filter(r=>r.SegmentCount>t.HighSegmentThreshold).length)],
      ['Size < '+bytes(t.SmallSegmentThreshold),number(s.Segments?.SmallSegmentIndices)],
      ['Size > '+bytes(t.LargeSegmentThreshold),number(s.Segments?.LargeSegmentIndices)]])
    grid(target.querySelector('#segment-table'),['Index','Count','Memory','Store','Est. size per segment','Findings'],rows.map(r=>{
      const avg=ratio(r.StoreBytes || null,r.SegmentCount)
      const notes=[r.SegmentCount>t.HighSegmentThreshold && 'High count',avg!=null && avg<t.SmallSegmentThreshold && 'Small',avg>t.LargeSegmentThreshold && 'Large']
      const item=m.entities.get('index:'+r.Index)
      return [item?resource(item):r.Index,r.SegmentCount,quantity(r.SizeBytes,bytes),quantity(r.StoreBytes,bytes),quantity(avg,bytes),{text:notes.filter(Boolean).join(' · ') || '—',tone:notes.some(Boolean)?'yellow':''}]
    }))
    const keys=['Segment','Terms','Stored','DocValues','Points','Norms','Index','FixedBitSet','VersionMap']
    grid(target.querySelector('#lucene-table'),['Index','Segments','Terms','Stored fields','Doc values','Points','Norms','Index memory','Fixed bit set','Version map','Unsafe ID timestamp'],
      m.indices.filter(i=>i.lucene && (includeSystem || !system(m,i))).map(i=>[resource(i),...keys.map(k=>quantity(i.lucene[k+'MemoryBytes'],bytes)),i.lucene.MaxUnsafeAutoIDTimestamp]))
  }
  sysToggle.onclick=()=>{
    includeSystem=!includeSystem
    setIncludeSystem(includeSystem)
    sysToggle.setAttribute('aria-pressed',String(includeSystem))
    draw()
  }
  draw()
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
    if (!el('duration').checkValidity() || !el('period').checkValidity()) throw Error('Enter valid duration and interval values in seconds (1–86400).')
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
