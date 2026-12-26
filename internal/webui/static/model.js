import {bytes,percent, number, unit} from './ui.js'
import {cacheData,cacheAlert,cachePercent,forecastDetail,cacheLimit,cacheETA} from './caches.js'

export const roles = {master: 'Master', data: 'Data', ingest: 'Ingest', node: 'Other'}
export const vectorCacheMetric='vector-cache'
export const usageKinds={queue:'rejected',breaker:'trips'}
export const measures = {heap: 'JVM heap', cpu: 'CPU', gcPressure:'GC pressure', memory: 'Memory', disk: 'Disk', queue:'Pool queue',breaker:'Breaker memory', [vectorCacheMetric]: 'Vector page cache fit'}
export const healthLabels = {green:'Healthy', yellow:'Warning', red:'Critical', offline:'Unavailable', pending:'Checking'}
export const historyLimit = 60
const parsed = value => {
  const n = parseFloat(value)
  return n >= 0 ? n : null
}
const average = values => {
  const valid = values.filter(v => v != null)
  return valid.length ? valid.reduce((sum, v) => sum + v, 0) / valid.length : null
}
const ratio = (n, d) => n != null && d > 0 ? n / d : null
const delta = (a, b) => a != null && b != null && a >= b ? a - b : null
const collator = new Intl.Collator('en', {numeric: true})
const byName = (a, b) => collator.compare(a.name, b.name)
const byRole = (a, b) => Object.keys(roles).indexOf(a.role) - Object.keys(roles).indexOf(b.role) || byName(a, b)

function rates(now, prev, seconds) {
  const queries = delta(now?.Queries, prev?.Queries)
  const writes = delta(now?.Writes, prev?.Writes)
  return {
    search: ratio(queries, seconds), indexing: ratio(writes, seconds),
    queryLatency: queries == null ? ratio(now?.QueryTime, now?.Queries) : ratio(delta(now.QueryTime, prev.QueryTime), queries),
    writeLatency: writes == null ? ratio(now?.WriteTime, now?.Writes) : ratio(delta(now.WriteTime, prev.WriteTime), writes)
  }
}

export const pressureBytes=(v,digits=1)=>bytes(v,digits).replace(/([KMGT])B$/,'$1iB')

export function pressureAmount(kind,used,limit,compact=false) {
  const queue=kind==='queue'
  const format=v=>queue?number(v):pressureBytes(v,compact?0:1)
  const maximum=limit<0?(queue?'Unbounded':'Unlimited'):format(limit)
  const current=format(used)
  const unit=current.match(/ [KMGT]?i?B$/)?.[0]
  if (compact && unit && maximum.endsWith(unit)) return current.slice(0,-unit.length)+' / '+maximum
  return current+' / '+maximum
}

function busiestSource(sources) {
  const compare=(a,b)=>a<b?-1:a>b?1:0
  return sources.filter(s=>Number.isFinite(s?.usage)).sort((a,b)=>
    b.usage-a.usage || compare(a.node,b.node) || compare(a.id,b.id) || compare(a.name,b.name))[0]
}

function requestPressure(activity,previous,seconds,{Name:node,ID:id}) {
  if (!activity) return {}
  const current=activity.UptimeMS, prior=previous?.UptimeMS
  if (!(seconds>0) || (current!=null && prior!=null && current<prior)) previous=null
  const totals=values=>values.some(Number.isFinite)?values.reduce((sum,v)=>sum+(v ?? 0),0):null
  const pools=Object.entries(activity.ThreadPools || {}).map(([name,pool])=>{
    const before=previous?.ThreadPools?.[name]
    return {name,node,id,count:pool.Rejected,queued:pool.Queue,used:pool.Queue,limit:pool.QueueSize,usage:pool.UsagePercent,rejected:delta(pool.Rejected,before?.Rejected)}
  })
  const breakerNames=new Set([...Object.keys(activity.BreakerTrips || {}),...Object.keys(activity.BreakerMemory || {})])
  const breakers=[...breakerNames].map(name=>{
    const trips=activity.BreakerTrips?.[name], memory=activity.BreakerMemory?.[name]
    return {name,node,id,count:trips,trips:delta(trips,previous?.BreakerTrips?.[name]),used:memory?.UsedBytes,limit:memory?.LimitBytes,
      usage:memory?.UsagePercent,estimated:memory?.EstimatedBytes,overhead:memory?.Overhead}
  })
  return {sources:{rejected:pools,trips:breakers},queue:busiestSource(pools),breaker:busiestSource(breakers),
    queued:totals(pools.map(p=>p.queued)), rejected:totals(pools.map(p=>p.rejected)), trips:totals(breakers.map(b=>b.trips)),
    pools:pools.filter(p=>p.queued || p.rejected).sort((a,b)=>b.rejected-a.rejected || byName(a,b)),
    breakers:breakers.filter(b=>b.trips).sort((a,b)=>b.trips-a.trips || byName(a,b))}
}

function makeNode(node, activity, gc) {
  const r = node.Roles || []
  const groups = []
  if (r.some(x => x === 'data' || x.startsWith('data_'))) groups.push('data')
  if (r.includes('master')) groups.push('master')
  if (r.includes('ingest')) groups.push('ingest')
  if (!groups.length) groups.push('node')
  for (const role of r) {
    if (!Object.hasOwn(roles,role) && !role.startsWith('data_')) groups.push('role:'+role)
  }
  return {
    key: 'node:' + node.Name, kind: 'node', role: groups[0], groups, name: node.Name, raw: node, gc, activity,
    cpu: activity ? parsed(node.CPUPercent) : null, heap: activity ? parsed(node.HeapPercent) : null,
    disk: parsed(node.DiskPercent), memory: activity ? parsed(node.MemPercent) : null, shards: [], indices: new Set()
  }
}

export function sameCluster(a,b) {
  return a.ClusterUUID && b.ClusterUUID ? a.ClusterUUID===b.ClusterUUID : a.Health?.ClusterName===b.Health?.ClusterName
}

const resourceLimit = 1000
export function model(s, prev, selected, sample, displayName) {
  const h = s.Health, stats = s.Stats
  if (prev && !sameCluster(s,prev)) prev=null
  const cluster = {key: 'cluster', kind: 'cluster', name: displayName || h.ClusterName, status: h.Status, raw: s}
  const jvm=new Map(s.JVM?.Nodes?.map(r=>[r.NodeID,r]))
  const gc = new Map(s.GC?.map(x => [x.NodeName, x]))
  const seconds = (s.At - prev?.At) / 1000
  const previous = new Map(prev?.Nodes?.map(n=>[n.Name,n.ID]))
  const cacheByNode=new Map(s.VectorCache?.Nodes?.map(n=>[n.ID,n]))
  const nodes = (s.Nodes || []).map(n => {
    const node=makeNode(n, s.Activity[n.Name], gc.get(n.Name))
    const before=previous.get(n.Name)===n.ID ? prev?.Activity?.[n.Name] : null
    node.jvm=jvm.get(n.ID)
    node.gcPressure=node.jvm?.GCPercent ?? null
    node.thresholds=s.Thresholds
    node.pressure=requestPressure(node.activity,n.ID?before:null,seconds,n)
    for (const key of Object.keys(usageKinds)) node[key]=node.pressure[key]?.usage ?? null
    node.cache=cacheData(node.activity,before,seconds)
    node.vectorCache=cacheByNode.get(n.ID)
    node[vectorCacheMetric]=node.vectorCache?.SearchPercent ?? null
    node.cacheAlert=cacheAlert(node.vectorCache)
    return node
  }).sort(byRole)
  cluster.pressure={thresholds:s.Thresholds}
  for (const key of Object.keys(usageKinds)) cluster.pressure[key]=busiestSource(nodes.map(n=>n.pressure[key]))
  for (const key of ['queued',...Object.values(usageKinds)]) {
    const values=nodes.map(n=>n.pressure[key]).filter(Number.isFinite)
    cluster.pressure[key]=values.length?values.reduce((a,b)=>a+b):null
  }
  const hosts = new Map(nodes.map(n => [n.name, n]))
  const lucene = new Map(s.Lucene?.map(x => [x.IndexName, x]))
  const indices = new Map()
  function addIndex(i) {
    const name = i.Name
    const counters = s.Traffic[name]
    const index = {key: 'index:' + name, kind: 'index', name, raw: i, lucene: lucene.get(name),
      status: i.Health, shards: [], nodes: new Set(), counters, ...rates(counters, prev?.Traffic[name], seconds)}
    indices.set(name, index)
    return index
  }
  for (const i of s.Indices || []) addIndex(i)
  for (const Name of Object.keys(s.Traffic)) {
    if (!indices.has(Name)) addIndex({Name})
  }
  const copies = new Map()
  const shards = (s.Shards || []).map(r => {
    const index = indices.get(r.Index) || addIndex({Name: r.Index})
    const node = hosts.get(r.Node.split(' -> ')[0])
    const type = r.Prirep === 'p' ? 'Primary' : 'Replica'
    const copy = JSON.stringify([r.Index, r.Shard, r.Prirep, r.Node])
    const seq = copies.get(copy) || 0
    copies.set(copy, seq + 1)
    const shard = {key: `shard:${copy}:${seq}`, kind: 'shard', raw: r, name: `${type} ${r.Shard}`, type, index, node}
    index.shards.push(shard)
    if (node) {
      node.shards.push(shard)
      node.indices.add(index)
      index.nodes.add(node)
    }
    return shard
  })
  const allIndices = [...indices.values()].sort(byName)
  function sum(read) {
    const values = allIndices.map(read).filter(v => v != null)
    return values.length ? values.reduce((n, v) => n + v, 0) : null
  }
  const peak=key=>nodes.reduce((top,n)=>Number.isFinite(n[key]) && (!top || n[key]>top[key])?n:top,null)
  const heapPeak=peak('heap'), diskPeak=peak('disk'), gcPeak=peak('gcPressure')
  const reportingCPU = nodes.filter(n => Number.isFinite(n.cpu))
  const busiest=peak('cpu')
  const cpu=stats?.CPUReportingNodes ? stats.MaxCPUPercent : busiest?.cpu ?? null
  const cachePeak=s.VectorCache?.MaxSearchPercent
  const cacheNode=Number.isFinite(cachePeak)?hosts.get(s.VectorCache.MaxSearchNode):null
  const point = {
    gcPressurePeak:gcPeak?.gcPressure ?? null,gcPressureNode:gcPeak?.name,
    sustainedCPU:s.JVM?.SustainedCPU,risingHeap:s.JVM?.RisingHeap,
    heapPeak:heapPeak?.heap ?? null,heapNode:heapPeak?.name,diskPeak:diskPeak?.disk ?? null,diskNode:diskPeak?.name,
    thresholds:s.Thresholds,cachePeak,cacheNode:cacheNode?.name,clusterName:cluster.name,cacheCluster:cluster.name,
    at:s.At,cpu,cpuNode:stats?.MaxCPUNode || busiest?.name,cpuCount:stats?.CPUReportingNodes || reportingCPU.length,
    cpuAvg:stats?.CPUReportingNodes ? stats.AvgCPUPercent : average(reportingCPU.map(n => n.cpu)),cpuHigh:highCPU(cpu,s.Thresholds),
    heap: stats?.TotalHeapBytes ? stats.HeapUsagePercent : average(nodes.map(n => n.heap)),
    disk: stats?.TotalDiskBytes ? stats.DiskUsagePercent : average(nodes.map(n => n.disk)),
    memory: stats?.TotalMemoryBytes ? stats.MemoryUsagePercent : average(nodes.map(n => n.memory)),
    search: sum(i => i.search), indexing: sum(i => i.indexing)
  }
  point.resources = new Map()
  for (const {key, raw, cpu, heap, disk, memory, gcPressure, vectorCache} of nodes) {
    point.resources.set(key, {at: s.At, thresholds:s.Thresholds,id:raw.ID, cpu, heap, disk, memory, gcPressure, cachePeak:vectorCache?.SearchPercent ?? null})
  }
  for (const {key, search, indexing, queryLatency, writeLatency} of allIndices) {
    if (allIndices.length <= resourceLimit || key === selected) {
      point.resources.set(key, {at: s.At, search, indexing, queryLatency, writeLatency})
    }
  }
  cluster.counters = {}
  for (const key of ['Queries', 'QueryTime', 'Writes', 'WriteTime']) {
    cluster.counters[key] = sum(i => i.counters?.[key])
  }
  const entities = [cluster, ...nodes, ...allIndices, ...shards]
  const result = {point, cluster, nodes, indices: allIndices, shards, entities: new Map(entities.map(e => [e.key, e]))}
  updateThreads(result,sample)
  return result
}

export function updateThreads(result,sample) {
  for (const n of result.nodes) {
    n.threadSampled=sample?.blocks?.has(n.raw.ID) || sample?.blocks?.has(n.name)
    n.hot=sample?.recurring?.get(n.raw.ID) || sample?.recurring?.get(n.name)
  }
  result.threadError=sample?.error
  refreshIssues(result)
}

export function applyForecast(result,forecast) {
  result.cluster.forecast=null
  for (const n of result.nodes) {
    const p=forecast && Object.hasOwn(forecast.Nodes,n.raw.ID) && forecast.Nodes[n.raw.ID]
    n.forecast=p ? {...p,name:n.name,at:result.point.at} : null
    if (p && n.raw.ID===forecast.FirstID) result.cluster.forecast=n.forecast
  }
  refreshIssues(result)
}

function refreshIssues(result) {
  for (const issue of result.issues || []) delete issue.target.issues
  result.issues=diagnostics(result)
}

const capacityMetrics=new Set(['shared vector cache','vector cache forecast'])
export function missingMetrics(raw,includeCache=false) {
  const missing=raw.Unavailable || []
  return includeCache?missing:missing.filter(key=>!capacityMetrics.has(key))
}

export function visibleIssues(item,includeCache=false) {
  const issues=item?.issues || []
  return includeCache?issues:issues.filter(i=>!i.panel)
}

export function clusterStatus(data,includeCache=false) {
  const {cluster}=data,issues=visibleIssues(data,includeCache)
  if (cluster.status === 'red' || issues.some(i => i.critical)) return 'red'
  if (cluster.status === 'yellow' || issues.length || missingMetrics(cluster.raw,includeCache).length) return 'yellow'
  return 'green'
}

export function resourceStatus(item,includeCache=false) {
  const issues=visibleIssues(item,includeCache)
  if (item.status==='red' || issues.some(i=>i.critical)) return 'red'
  if (item.kind==='shard' && item.raw.State!=='STARTED') return item.type==='Primary' && item.raw.State==='UNASSIGNED'?'red':'yellow'
  if (issues.length || item.status==='yellow') return 'yellow'
  if (item.kind==='node' && !item.activity) return 'offline'
  return item.status || 'green'
}

const thresholdKeys={gcPressure:'GCWarningPercent',gcPressurePeak:'GCWarningPercent',queue:'PressureWarningPercent',breaker:'PressureWarningPercent',heapPeak:'HighHeapThreshold',diskPeak:'HighDiskThreshold',cpu:'HighCPUThreshold',heap:'HighHeapThreshold',memory:'HighMemoryThreshold',disk:'HighDiskThreshold'}
export const metricLimit=(key,t)=>key==='cachePeak'?cacheLimit:t?.[thresholdKeys[key]]

export function metricTone(key,value,t) {
  const limit=metricLimit(key,t)
  if (!Number.isFinite(value) || !Number.isFinite(limit)) return ''
  if (Object.hasOwn(usageKinds,key)) return value>=t.PressureCriticalPercent?'red':value>=limit?'yellow':''
  if (key==='gcPressure' || key==='gcPressurePeak') return value>=t.GCCriticalPercent?'red':value>=limit?'yellow':''
  if (key==='cpu') return value>=limit?'red':''
  if (key==='cachePeak') return value>limit?'red':''
  return value>limit?'yellow':''
}

export const highCPU=(value,t)=>metricTone('cpu',value,t)==='red'
export const issueTone=i=>i.tone || (i.critical?'red':'yellow')
export const healthPriority=['red','offline','yellow','green','pending']
const priority={allocation:0,requests:1,sustained:2,gcPressure:3,cpu:4,threads:5,heap:6,disk:6,slow:7,pressure:8,other:9,memory:10}
export const issueOrder=(a,b)=>Number(!!a.panel)-Number(!!b.panel) ||
  healthPriority.indexOf(issueTone(a))-healthPriority.indexOf(issueTone(b)) ||
  (a.rank ?? priority.other)-(b.rank ?? priority.other) || (b.excess ?? 0)-(a.excess ?? 0)

const spikeMinRate = 5
const spikeMinBaseline = 1
const spikeFactor = 2.5

function detectRateSpikes(entry) {
  const {data} = entry
  if (!data?.point || !Array.isArray(entry.history)) return
  data.issues = data.issues.filter(i => !i.rateSpike)
  data.cluster.issues = (data.cluster.issues || []).filter(i => !i.rateSpike)
  const prior = entry.history.filter(p => p.at < data.point.at).slice(-10)
  if (prior.length < 2) return
  const checks = [
    ['search', 'Sudden search rate spike', 'Check Recurring queries for new heavy searches and monitor node CPU, query latency, and caches.'],
    ['indexing', 'Sudden indexing rate spike', 'Check bulk writers and segment count. Consider temporarily raising refresh_interval in Incident actions.']
  ]
  for (const [key, label, advice] of checks) {
    const current = data.point[key]
    if (!Number.isFinite(current) || current < spikeMinRate) continue
    const samples = prior.map(p => p[key]).filter(v => Number.isFinite(v) && v >= 0)
    if (samples.length < 2) continue
    const baseline = samples.reduce((sum, v) => sum + v, 0) / samples.length
    if (baseline < spikeMinBaseline || current / baseline < spikeFactor) continue
    const ratio = current / baseline
    const issue = {
      target: data.cluster,
      label,
      detail: `${unit(current, ' /s')} vs baseline ${unit(baseline, ' /s')} (${number(ratio, 1)}×)`,
      advice,
      critical: ratio >= 5,
      rateSpike: true,
      brief: `${key === 'search' ? 'Search' : 'Index'} ${number(ratio, 1)}× spike`,
      rank: priority.slow,
      excess: ratio
    }
    data.issues.push(issue)
    data.cluster.issues.push(issue)
  }
  data.issues.sort(issueOrder)
  data.cluster.issues.sort(issueOrder)
}

export function trackIssues(entry) {
  const {data}=entry
  detectRateSpikes(entry)
  const complete=!entry.error && !data.cluster.raw.Health.TimedOut && !missingMetrics(data.cluster.raw).length && !data.threadError
  const previous=complete && entry.lastIssues
  const next=new Set()
  for (const issue of visibleIssues(data)) {
    const {target,label}=issue
    const id=JSON.stringify([target.kind,target.raw.ID || target.key,label,issueTone(issue)])
    next.add(id)
    issue.fresh=!!previous && !previous.has(id)
  }
  data.cleared=previous?[...previous].filter(id=>!next.has(id)).length:0
  entry.lastIssues=complete?next:null
}

function diagnostics({cluster, nodes, indices, shards}) {
  const s = cluster.raw, h = s.Health, t = s.Thresholds
  const issues = []
  function add(target, label, detail, advice, critical = false, fields={}) {
    const issue = {target, label, detail, advice, critical,...fields}
    issues.push(issue)
    target.issues ||= []
    target.issues.push(issue)
  }
  const missing=missingMetrics(s)
  if (missing.length) add(cluster,'Incomplete metrics',missing.join(', '),'Check Elasticsearch monitoring permissions and retry the sample.')
  if (missing.length<missingMetrics(s,true).length) add(cluster,'Vector estimate unavailable','Missing cache measurements',
    'Check monitoring permissions for the vector indices.',false,{panel:'caches'})
  if (h.TimedOut) add(cluster, 'Health request timed out', 'Incomplete cluster response', 'Check the elected master and the pending task queue.')
  if ((h.Status==='red' && !shards.some(x=>x.raw.State==='UNASSIGNED' && x.type==='Primary')) || (h.Status==='yellow' && !h.UnassignedShards)) {
    add(cluster, 'Cluster health is ' + h.Status, 'Shard allocation is incomplete', 'Review primary availability and allocation settings.', h.Status === 'red',{rank:priority.allocation})
  }
  if (h.UnassignedShards) {
    const advice = 'Inspect the affected shard copies and check allocation constraints and free disk space.'
    const missing = shards.filter(x => x.raw.State === 'UNASSIGNED')
    const byIndex = new Map()
    for (const shard of missing) {
      const entry = byIndex.get(shard.index) || {count:0, critical:false}
      entry.count++
      entry.critical ||= shard.type === 'Primary'
      byIndex.set(shard.index,entry)
    }
    for (const [index, problem] of byIndex) {
      add(index, 'Unassigned shards', number(problem.count) + ' unassigned', advice, problem.critical,
        {brief:problem.critical?'Unassigned primary':number(problem.count)+' unassigned',rank:priority.allocation,excess:problem.count})
    }
    if (missing.length < h.UnassignedShards) {
      add(cluster, 'Unassigned shards', number(h.UnassignedShards) + ' in cluster', advice, h.Status === 'red',{rank:priority.allocation})
    }
  }
  if (h.NumberOfPendingTasks > 0) {
    add(cluster, 'Pending cluster tasks', number(h.NumberOfPendingTasks)+' pending · longest wait '+unit(h.TaskMaxWaitingInQueueMillis,' ms'),
      'Check the master node and the longest task queue wait.',false,{brief:number(h.NumberOfPendingTasks)+' pending tasks',rank:priority.allocation})
  }
  if (h.RelocatingShards || h.InitializingShards) {
    add(cluster, 'Shard recovery in progress', `${h.RelocatingShards} relocating · ${h.InitializingShards} initializing`, 'Monitor recovery before making allocation changes.')
  }
  if (s.Balance && !s.Balance.IsBalanced) {
    add(cluster, 'Uneven shard distribution', percent(s.Balance.BalanceRatio * 100) + ' min/max ratio', s.Balance.Recommendation)
  }
  const checks = [
    ['heap', 'High JVM heap usage', 'Review old-generation pressure and collection times. Check memory-heavy queries and aggregations.'],
    ['disk', 'High disk usage', 'Check disk watermarks, retention and shard placement before allocating more data.'],
    ['cpu', 'High CPU usage', 'Compare indexing and search rates with other nodes. Check hot threads for expensive work.'],
    ['memory', 'High memory usage', 'Compare OS memory with heap pressure and cache use.']
  ]
  for (const node of nodes) {
    const {rejected,trips,pools,breakers}=node.pressure
    const counts=(rows,key)=>rows.filter(r=>r[key]).map(r=>r.name+' '+number(r[key])).join(' · ')
    if (rejected>0) add(node,'Thread pool rejections',counts(pools,'rejected')+' since last sample',
      'Check the affected thread pool, queued work and hot threads before increasing concurrency.',true,
      {pressure:'rejected',cause:pools[0].name+' pool',brief:number(rejected)+' rejected',rank:priority.requests,excess:rejected})
    if (trips>0) add(node,'Circuit breaker trips',counts(breakers,'trips')+' since last sample',
      'Check JVM heap and the affected breaker. Review large requests and aggregations.',true,
      {pressure:'trips',cause:breakers[0].name+' breaker',brief:number(trips)+(trips===1?' breaker trip':' breaker trips'),rank:priority.requests,excess:trips})
    for (const [kind,counter] of Object.entries(usageKinds)) {
      const peak=node.pressure[kind], tone=metricTone(kind,peak?.usage,t)
      if (!tone || node.pressure[counter]>0) continue
      const queue=kind==='queue'
      const cause=peak.name+(queue?' pool':' breaker')
      const amount=pressureAmount(kind,peak.used,peak.limit)
      const advice=queue?'Check queued work and hot threads. Reduce concurrency before requests are rejected.':
        'Check heap usage and memory-heavy searches or aggregations before requests trip the breaker.'
      add(node,queue?'High thread pool queue usage':'High circuit breaker memory usage',
        cause+' · '+amount+' · '+percent(peak.usage),advice,tone==='red',
        {pressure:kind,brief:measures[kind]+' '+percent(peak.usage),cause,rank:priority.pressure,excess:peak.usage})
    }
    const alert=node.cacheAlert
    if (alert) add(node,alert.label,alert.detail,alert.advice,alert.critical,{panel:'cache',brief:alert.caption})
    if (node.forecast && !alert?.critical) {
      const full=!node.forecast.SecondsToFull
      add(node,full?'Vector cache budget reached':'Vector cache demand is rising',forecastDetail(node.forecast),
        'Review local vector indices and shard placement before adding more vectors.',full,{panel:'cache',brief:'Cache · '+cacheETA(node.forecast),forecast:true})
    }
    if (node.hot) {
      const top=node.hot[0]
      add(node,'Recurring hot threads',`${top.label} · ${percent(top.value)} CPU · ${top.streak} samples`,top.hint,false,{brief:'Worker '+percent(top.value),thread:true,rank:priority.threads,excess:top.value})
    }
    const j=node.jvm
    if (j?.SustainedCPU) {
      const run=number(j.HighSamples)+' samples'
      add(node,'Sustained high CPU',percent(node.cpu)+' · at least '+percent(t.HighCPUThreshold)+' for '+run,
        'Inspect recurring hot threads and compare search and indexing rates across nodes.',true,
        {metric:'cpu',value:node.cpu,limit:t.HighCPUThreshold,brief:'CPU high · '+run,rank:priority.sustained,excess:j.HighSamples,signal:'cpu'})
    }
    if (j?.RisingHeap) {
      const lows=j.HeapLows.map(percent).join(' → ')
      add(node,'Heap rising after GC','Sampled lows '+lows,
        'Compare old generation usage, breaker memory and aggregation load across collections.',false,
        {metric:'heap',brief:'Heap ↑ after GC',rank:priority.heap,excess:node.heap,signal:'heap'})
    }
    const gcTone=metricTone('gcPressure',node.gcPressure,t)
    if (gcTone) {
      add(node,'High GC pressure',percent(node.gcPressure)+' · '+number(j.GCTimeMS)+' ms in '+number(j.ElapsedMS)+' ms',
        'Check the collectors taking the most time and whether heap use falls after collections.',gcTone==='red',
        {metric:'gcPressure',value:node.gcPressure,limit:t.GCWarningPercent,brief:'GC '+percent(node.gcPressure),rank:priority.gcPressure,excess:node.gcPressure})
    }
    for (const [key,label,advice] of checks) {
      if (key==='cpu' && j?.SustainedCPU || key==='heap' && j?.RisingHeap) continue
      const value=node[key], tone=metricTone(key,value,t)
      if (!tone) continue
      const limit=metricLimit(key,t)
      add(node,label,`${percent(value)} used · limit ${limit}%`,advice,tone==='red',
        {metric:key,value,limit,excess:value-limit,brief:(key==='memory'?'OS RAM':measures[key])+' '+percent(value),rank:priority[key]})
    }
  }
  const scales = new Map(s.Scale?.OverScaledIndices?.map(x => [x.Name, x]))
  for (const index of indices) {
    if (['red', 'yellow'].includes(index.status) && !index.issues) {
      add(index, 'Index health is ' + index.status, index.raw.Status, 'Inspect the state of each primary and replica in the shard graph.', index.status === 'red')
    }
    if (index.lucene?.SegmentCount > t.HighSegmentThreshold) {
      add(index, 'High segment count', number(index.lucene.SegmentCount) + ' segments', 'Review the refresh interval and merge workload.')
    }
    if (index.queryLatency > t.SlowQueryMS) add(index,'Slow searches',unit(index.queryLatency,' ms per query'),
      'Review expensive queries, shard sizes and cache usage.',false,{brief:'Search '+unit(index.queryLatency,' ms'),rank:priority.slow,excess:index.queryLatency})
    if (index.writeLatency > t.SlowIndexMS) add(index, 'Slow indexing', unit(index.writeLatency,' ms per write'),
      'Review indexing pressure, refresh intervals and disk load.',false,{brief:'Indexing '+unit(index.writeLatency,' ms'),rank:priority.slow,excess:index.writeLatency})
    const scale = scales.get(index.name)
    if (scale) add(index, 'Shard sizing', scale.WarningType, scale.WarningMessage)
  }
  for (const target of new Set(issues.map(i=>i.target))) target.issues.sort(issueOrder)
  return issues.sort(issueOrder)
}

export const series = {
  cpu: {label: 'Max CPU', format: percent, color: 'mint'},
  cpuAvg: {label: 'Avg CPU', format: percent, color: 'blue'},
  cachePeak: {label: 'Max vector cache', format: cachePercent, color: 'mint'},
  gcPressure: {label:'GC pressure',format:percent,color:'gold'},
  gcPressurePeak: {label:'Max GC pressure',format:percent,color:'gold'},
  heapPeak: {label:'Max JVM heap', format:percent, color:'purple'},
  diskPeak: {label:'Max disk', format:percent, color:'gold'},
  heap: {label: 'JVM heap', format: percent, color: 'purple'},
  search: {label: 'Search rate', format: n => unit(n, ' /s'), color: 'blue'},
  indexing: {label: 'Indexing rate', format: n => unit(n, ' /s'), color: 'orange'},
  memory: {label: 'Memory usage', format: percent, color: 'cyan'},
  disk: {label: 'Disk usage', format: percent, color: 'gold'},
  queryLatency: {label: 'Query time', format: n => unit(n, ' ms'), color: 'mint'},
  writeLatency: {label: 'Index time', format: n => unit(n, ' ms'), color: 'purple'}
}
