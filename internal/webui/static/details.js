import {icon, esc, badge, bytes, number, size, percent, unit, title, time} from './ui.js'
import {series,usageKinds,measures, clusterStatus, healthLabels, resourceStatus,metricTone,metricLimit,visibleIssues,vectorCacheMetric} from './model.js'
import {issueList,meter,issueCount,issueTarget} from './issues.js'
import {nodeCaches,sharedCache,vectorRows} from './caches.js'

function row(label,value,symbol,dest,tone,attrs='') {
  const content = `<span>${symbol ? icon(symbol,16) : ''}${esc(label)}</span><b${tone?` class="measure ${esc(tone)}"`:''}>${esc(value ?? '—')}${dest ? icon('right',14) : ''}</b>`
  return dest ? `<button class="row" data-table="${dest}"${attrs}>${content}</button>` : `<div class="row">${content}</div>`
}

function block(label, html, extra = '') {
  return `<section class="block"><div class="section-title"><h3>${label}</h3>${extra}</div>${html}</section>`
}

function resourceBars(values, thresholds, busiest) {
  const cpu = values.kind==='node' ? {cpu:'CPU'} : {cpu:series.cpu.label,cpuAvg:series.cpuAvg.label}
  const labels = {...cpu, heap: 'JVM heap', memory: 'Memory', disk: 'Disk'}
  const bars = Object.entries(labels).map(([k, label]) => {
    const value = values[k]
    const tone=metricTone(k,value,thresholds)
    const limit=metricLimit(k,thresholds)
    return `<button class="bar ${tone || (k==='cpuAvg'?'cpu-average':'')}" data-chart="${k}" title="View ${esc(label)} history${limit!=null?' · Limit '+percent(limit):''}">
      <span>${label}</span>${meter(value,limit,tone) || '<span></span>'}<b>${percent(value)}</b></button>`
  })
  return block('Resource usage', (busiest ? entityLink(busiest,'Highest CPU') : '') + bars.join(''))
}

function entityLink(item, text) {
  return `<button class="row" data-key="${esc(item.key)}"><span>${icon(item.role || item.kind,16)}${esc(item.name)}</span><b>${esc(text)}${icon('right',14)}</b></button>`
}

function clusterPanel(m,includeCache) {
  const {Stats: s, Health: h} = m.cluster.raw
  const findings=visibleIssues(m,includeCache)
  const count=findings.length
  const status=clusterStatus(m,includeCache)
  const summary =
    row('Cluster name',h.ClusterName)+
    row('Nodes',number(h.NumberOfNodes),'node','nodes')+
    row('Unassigned shards',number(h.UnassignedShards),'shard','shards',h.UnassignedShards?h.Status:'',' data-unassigned')+
    row('Pending tasks',number(h.NumberOfPendingTasks),'clock','overview',h.NumberOfPendingTasks?'yellow':'')+
    `<div class="index-links"><button class="link" data-tool="distribution" ${h.UnassignedShards?'data-dist-filter="unplaced"':''}>${h.UnassignedShards?'Inspect unplaced shards':'Shard distribution map'}</button><button class="link" data-tool="distribution" data-dist-filter="stacked">Stacked shards</button></div>`
  const hot=m.nodes.filter(n=>n.hot).sort((a,b)=>b.hot[0].value-a.hot[0].value)
  const recurring=hot.length ? block(`${icon('flame',16)} Recurring hot threads`,hot.map(n=>{
    const thread=n.hot[0]
    return `<button class="row recurring" data-key="${esc(n.key)}">
      <span>${esc(n.name)}<small>${esc(thread.label)}${thread.worker?' · T#'+esc(thread.worker):''}</small></span>
      <b>${percent(thread.value)} CPU<small>${number(thread.streak)} consecutive samples</small></b>${icon('right',14)}
    </button>`
  }).join('')) :
    ''
  const past=m.nodes.filter(n=>n.pastHot && !n.hot).sort((a,b)=>b.pastHot.hot-a.pastHot.hot)
  const pastWorkers=past.length ? block('Earlier CPU peaks',past.map(n=>
    `<button class="row recurring past" data-key="${esc(n.key)}" data-past>
      <span>${esc(n.name)}<small>${esc(n.pastHot.label)}</small></span>
      <b>${percent(n.pastHot.peak)} peak<small>${n.pastHot.hot} hot samples</small></b>${icon('right',16)}
    </button>`).join('')):''
  const issues = block(`Active issues <span class="count">${count}</span>`, issueList(findings),
    `<button class="link" data-view="issues">View all ${icon('arrow',14)}</button>`)
  return `<section class="summary">
    <div class="heading"><h2>Cluster overview</h2>${badge(status,healthLabels[status])}</div>
    <p>Elasticsearch ${esc(s?.ESVersion || '')} · Allocation ${esc(h.Status)}</p>
    ${count?`<button class="finding-jump ${status}" ${issueTarget(findings[0])}>${icon(status==='red'?'critical':'issues',16)}
      <span>${esc(findings[0].brief || findings[0].label)}</span><small>${issueCount(count)}</small>${icon('right',16)}</button>`:''}${summary}</section>
    <section id="cluster-threads" class="block threads-panel"></section>
    ${recurring}${issues}${resourceBars(m.point,m.cluster.raw.Thresholds,m.entities.get('node:'+m.point.cpuNode))}${pastWorkers}
    ${block('Resources',row('Indices',number(s?.TotalIndices ?? m.indices.length),'index','indices')+
      row('Active shards',number(h.ActiveShards),'shard','shards')+row('Documents',number(s?.TotalDocuments),'doc')+row('Store size',bytes(s?.UsedDiskBytes),'disk'))}
    <div class="panel-footer"><button class="control" data-table="overview">${icon('metrics',16)} View all metrics ${icon('arrow',16)}</button>
    <small>${icon('clock',14)} Updated ${time(m.point.at)}</small></div>`
}

export function clusterMetrics(m) {
  const {Stats:s, Health:h, Resources:r, Balance:b, Segments:g, Thresholds:t} = m.cluster.raw
  const counters = m.cluster.counters
  const sections = [
    block('Cluster health',
      row('Cluster name',h.ClusterName)+row('Status',h.Status,null,null,h.Status) + row('Timed out',h.TimedOut?'Yes':'No',null,null,h.TimedOut?'yellow':'') +
      row('Pending tasks',number(h.NumberOfPendingTasks),null,null,h.NumberOfPendingTasks?'yellow':'') + row('In-flight fetches', number(h.NumberOfInFlightFetch)) +
      row('Longest queue wait', unit(h.TaskMaxWaitingInQueueMillis,' ms')) + row('Elasticsearch', s?.ESVersion) + row('JVM', s?.JVMVersions?.join(', ')) +
      '<button id="hot" class="link">Inspect hot threads</button>'),
    block('Traffic totals',
      row('Queries', number(counters.Queries)) + row('Query time', unit(counters.QueryTime,' ms')) +
      row('Writes', number(counters.Writes)) + row('Indexing time', unit(counters.WriteTime,' ms'))),
    block('Nodes',
      row('Total', number(h.NumberOfNodes)) + row('Data', number(s?.DataNodes)) + row('Master-eligible', number(s?.MasterNodes)) +
      row('Ingest', number(s?.IngestNodes)) + row('Coordinating only', number(s?.CoordinatingNodes)) +
      row('Max GC pressure',percent(m.point.gcPressurePeak)+(m.point.gcPressureNode?' · '+m.point.gcPressureNode:''),null,null,metricTone('gcPressure',m.point.gcPressurePeak,t))+
      row('Max CPU',percent(m.point.cpu)+(m.point.cpuNode?' · '+m.point.cpuNode:''),null,null,metricTone('cpu',m.point.cpu,t)) + row('Avg CPU',percent(m.point.cpuAvg))),
    block('Storage & memory',
      row('Disk capacity', bytes(s?.TotalDiskBytes)) + row('Available', bytes(s?.AvailableDiskBytes)) + row('Index store', bytes(s?.UsedDiskBytes)) +
      row('RAM used / total', bytes(s?.UsedMemoryBytes) + ' / ' + bytes(s?.TotalMemoryBytes)) +
      row('Heap used / max', bytes(s?.UsedHeapBytes) + ' / ' + bytes(s?.TotalHeapBytes))+
      '<button class="link cache-link" data-table="caches">Page cache & vectors</button>'),
    block('Shards',
      row('Active', number(h.ActiveShards)) + row('Active primaries', number(h.ActivePrimaryShards)) + row('Active share', percent(h.ActiveShardsPercentAsNumber)) +
      row('Relocating', number(h.RelocatingShards)) + row('Initializing', number(h.InitializingShards)) +
      row('Unassigned',number(h.UnassignedShards),null,null,h.UnassignedShards?h.Status:'') + row('Delayed unassigned', number(h.DelayedUnassignedShards)) +
      row('Average shard size', unit(s?.AvgShardSizeGB, ' GB'))),
    block('Indices & segments',
      row('Total indices', number(s?.TotalIndices)) + row('Documents', number(s?.TotalDocuments)) +
      row('Indices without an alias', number(m.indices.filter(i => (i.raw.Alias === '-' || i.raw.Alias === '') && m.cluster.raw.SystemIndices?.[i.name]!==true).length)) +
      row('High segment threshold', number(t.HighSegmentThreshold)) + row('High segment count',number(g?.HighSegmentIndices),null,null,g?.HighSegmentIndices?'yellow':'') +
      row('Small segments', number(g?.SmallSegmentIndices)) + row('Large segments', number(g?.LargeSegmentIndices))),
    block('Shard balance', b ? row('Most loaded', b.MostLoadedNode) + row('Most shards', number(b.MaxShards)) +
      row('Least loaded', b.LeastLoadedNode) + row('Fewest shards', number(b.MinShards)) +
      row('Balance ratio', percent(b.BalanceRatio * 100)) + `<p>${esc(b.Recommendation)}</p>` : 'Unavailable')
  ]
  if (r?.NodeCount) {
    sections.push(block('Data nodes', row('Node count', number(r.NodeCount)) + row('Available disk', bytes(r.DiskAvailable)) + row('Total disk', bytes(r.DiskTotal)) +
      [['CPU','Host CPU'],['Heap','Heap']].map(([k,label]) => row(label + ' average', percent(r[k+'Usage'])) +
        ['Min','Max'].map(type => row(label + ' ' + type.toLowerCase(), percent(r[k+'Usage'+type]) + ' · ' + r[k+'Usage'+type+'Node'])).join('')).join('')))
  }
  return `<div class="grid">${sections.join('')}</div>`
}

function jvmPanel(item) {
  const j=item.jvm
  if (!j) return ''
  const tone=metricTone('gcPressure',j.GCPercent,item.thresholds)
  const lows=j.HeapLows?.map(percent).join(' → ')
  const cpu=j.SustainedCPU?`<button class="row" data-chart="cpu"><span>High CPU since ${time(j.HighSince)}</span><b class="measure red">${number(j.HighSamples)} samples ${icon('arrow',14)}</b></button>`:''
  const collectors=Object.entries(j.Collectors || {}).sort((a,b)=>b[1].TimeMS-a[1].TimeMS)
  const activity=collectors.filter(([,c])=>c.Count || c.TimeMS).map(([name,c])=>
    row(name==='young'?'Young GC':name==='old'?'Old GC':name,number(c.Count)+' × · '+number(c.TimeMS)+' ms')).join('')
  const pressure=j.GCPercent==null?'<p>Waiting for comparable JVM samples</p>':
    `<button class="bar ${tone}" data-chart="gcPressure" title="GC pressure history"><span>GC pressure</span>${meter(j.GCPercent,item.thresholds.GCWarningPercent,tone)}<b>${percent(j.GCPercent)}</b></button>`+
    row(number(j.Collections)+(j.Collections===1?' collection':' collections'),number(j.GCTimeMS)+' ms in '+number(j.ElapsedMS/1000,2)+' s')+activity
  const heap=lows?`<button class="row" data-chart="heap"><span>Post-GC lows</span><b class="measure ${j.RisingHeap?'yellow':''}">${lows} ${icon('arrow',14)}</b></button>`:''
  const chart=`<button class="link" data-chart="jvm">Compare history ${icon('arrow',14)}</button>`
  return block('JVM pressure',cpu+pressure+heap+(j.OldPercent==null?'':row('Old generation',percent(j.OldPercent))),chart)
}

function gcMetrics(gc) {
  if (!gc) return ''
  const pools = [['Total heap','TotalHeap'],['Eden','EdenSpace'],['Survivor','SurvivorSpace'],['Old generation','OldGeneration']]
  const performance = row('Heap pressure', gc.Performance.MemoryPressure) + row('Frequency', unit(gc.Performance.Frequency, ' /s')) +
    row('Throughput', percent(gc.Performance.Throughput))
  return block('JVM memory pools', pools.map(([label,k]) => {
    const {Used, Max, Percent} = gc[k]
    return row(label, bytes(Used) + ' / ' + (Max > 0 ? bytes(Max) + ' · ' + percent(Percent) : '—'))
  }).join('')) + block('GC since JVM start', performance +
    ['Young','Old','Full'].map(k => {
      const data = gc[k+'GC']
      return row((k==='Full'?'G1 concurrent':k)+' collections', number(data.Count)) + row('Total / average', unit(data.TotalTime,' ms') + ' / ' + unit(data.AvgTime,' ms'))
    }).join(''))
}

function pressurePanel(item) {
  const {queued,rejected,trips,pools,breakers}=item.pressure
  if (queued==null && rejected==null && trips==null && !item.pressure.breaker) return ''
  const details=pools.map(p=>row(p.name,number(p.queued)+' queued · '+number(p.rejected)+' rejected',null,null,p.rejected?'red':'')).join('')+
    breakers.map(b=>row(b.name+' breaker',number(b.trips)+' trips',null,null,'red')).join('')
  const usage=Object.keys(usageKinds).map(kind=>{
    const peak=item.pressure[kind]
    if (!peak) return ''
    return `<button class="row pressure-jump" data-pressure="${kind}" data-node="${esc(item.raw.ID)}">
      <span>${measures[kind]} · ${esc(peak.name)}</span><b class="${metricTone(kind,peak.usage,item.thresholds)}">${percent(peak.usage)} ${icon('arrow',14)}</b></button>`
  }).join('')
  return block('Request pressure',usage+row('Queued now',number(queued))+
    [['rejected','New rejections'],['trips','New breaker trips']].map(([kind,label])=>
      `<button class="row pressure-jump" data-pressure="${kind}" data-node="${esc(item.raw.ID)}">
        <span>${label}</span><b class="${item.pressure[kind]?'red':''}">${number(item.pressure[kind])} ${icon('arrow',14)}</b></button>`).join('')+details)
}

function nodePanel(item,cache,thresholds) {
  const n = item.raw
  return resourceBars(item,thresholds) + pressurePanel(item) +
    block('Node details', row('Roles', n.Roles?.join(', ') || 'Coordinating') + row('Logical CPU cores', number(n.AvailableProcessors || null)) +
      row('Allocated to Elasticsearch', number(n.AllocatedProcessors || null)) + row('Host CPU', percent(item.activity?.CPU)) +
      row('Load (1 min)', number(item.activity?.Load, 2)) + row('Heap used / max', size(n.HeapUsed) + ' / ' + size(n.HeapMax)) +
      row('Disk free / total', size(n.DiskAvail) + ' / ' + size(n.DiskTotal)) +
      row('Documents', number(item.activity ? n.Documents : null)) + row('Store size', bytes(item.activity?.StoreBytes)) + shardCounts(item) + row('Indices', number(item.indices.size))) +
    gcMetrics(item.gc) + cache + nodeCaches(item,block,row)
}

function shardCounts(item) {
  const primaries = item.shards.filter(s => s.type === 'Primary').length
  return row('Shards', number(item.shards.length)) + row('Primary / replica', primaries + ' / ' + (item.shards.length - primaries))
}

function indexPanel(item) {
  const r = item.raw, l = item.lucene, t = item.counters
  const vectors=vectorRows(t?.Vectors,row)
  const lucene = l ? block('Lucene memory',
    row('Segment count', number(l.SegmentCount)) +
    [['Segments','Segment'],['Index','Index'],['Terms','Terms'],['Stored fields','Stored'],['Doc values','DocValues'],['Points','Points'],
      ['Norms','Norms'],['Fixed bit set','FixedBitSet'],['Version map','VersionMap']].map(([k,key]) => row(k,bytes(l[key+'MemoryBytes']))).join('') +
      row('Last unsafe auto ID timestamp', l.MaxUnsafeAutoIDTimestamp)) : ''
  return `<div class="index-links"><button class="link" data-tool="schema">Mappings & settings</button><button class="link" data-tool="docvalues">Doc values</button><button class="link" data-tool="fields">Field queries</button><button class="link" data-tool="disk">Disk usage</button><button class="link" data-tool="analyze">Analyze text</button><button class="link" data-tool="calculator">Cache fit</button></div>` + block('Index details', row('Status',r.Status) + row('Aliases',r.Alias) + row('Documents',number(r.DocsCount)) + row('Store size',size(r.StoreSize)) +
    row('Primary shards',r.Primary) + row('Replicas per primary',r.Replica) + row('Hosting nodes',number(item.nodes.size))) +
    block('Traffic', row('Search rate',unit(item.search,' /s')) + row('Indexing rate',unit(item.indexing,' /s')) +
      row('Average query time',unit(item.queryLatency,' ms')) + row('Average index time',unit(item.writeLatency,' ms')) +
      row('Queries',number(t?.Queries)) + row('Query time',unit(t?.QueryTime,' ms')) +
      row('Writes',number(t?.Writes)) + row('Indexing time',unit(t?.WriteTime,' ms'))) + lucene +
    (vectors ? block('Vector files · all copies',vectors,'<button class="link" data-table="caches">Compare nodes</button>') : '')
}

function shardPanel(item) {
  const r = item.raw
  return block('Shard details', row('State',r.State) + row('Copy',item.type) + row('Documents',number(r.Docs)) + row('Store size',size(r.Store)) +
    row('Node',r.Node || 'Unassigned') + row('IP address',r.IP || '—')) +
    block('Related resources', entityLink(item.index, 'Index') + (item.node ? entityLink(item.node,'Node') : ''))
}

export function details(m,item,cacheFirst=false,metric='cpu') {
  const includeCache=cacheFirst || metric===vectorCacheMetric
  if (item.kind==='cluster') return clusterPanel(m,includeCache)
  const findings=visibleIssues(item,includeCache)
  const render = {node: nodePanel, index: indexPanel, shard: shardPanel}
  const cache=item.kind==='node'?sharedCache(item,block,row):''
  const first=cacheFirst && item.kind==='node' ? cache || block('Shared page cache','<p>Cache measurements are unavailable for this node.</p>') : ''
  const status=resourceStatus(item,includeCache)
  const extra=item.kind!=='node'?'':metric==='heap'?row('JVM heap',percent(item.heap)+' · '+size(item.raw.HeapUsed)+' / '+size(item.raw.HeapMax)):
    metric==='disk'?row('Disk usage',percent(item.disk)+' · '+size(item.raw.DiskAvail)+' free'):''
  const jvm=item.kind==='node'?jvmPanel(item):''
  const inspectMemory=metric==='heap' || metric==='gcPressure' || item.jvm?.RisingHeap || metricTone('gcPressure',item.gcPressure,item.thresholds)
  const subtitle = item.kind === 'node' ? [item.raw.IP,item.raw.AvailableProcessors>0 ? item.raw.AvailableProcessors+' logical CPU cores':''].filter(Boolean).join(' · ') : item.kind === 'shard' ? item.index.name : 'Index'
  return `<div class="summary"><button class="link" data-home>${icon('back',15)} Cluster overview</button>
    <div class="heading"><h2>${esc(item.name)}</h2>${badge(status,healthLabels[status] || status)}</div>
    <p>${esc(subtitle)}</p>${extra}${findings.length?`<button class="finding-jump ${status}" data-findings>${icon(status==='red'?'critical':'issues',16)}<span>${esc(findings[0].brief || findings[0].label)}</span>${findings.length>1?' +'+(findings.length-1):''}${icon('down',16)}</button>`:''}</div>${first}${inspectMemory?jvm:''}${item.kind==='node'?'<section id="node-tasks" class="block" aria-label="Active tasks"></section><section id="node-threads" class="block threads-panel"></section>':''}${inspectMemory?'':jvm}${findings.length ? issueList(findings,true,false) : ''}${render[item.kind](item,cacheFirst?'':cache,m.cluster.raw.Thresholds)}`
}
