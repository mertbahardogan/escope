import test from 'node:test'
import assert from 'node:assert/strict'
import {snapshot} from './fixture.mjs'
import {remember,cacheSamples,historyCSV,forecastWindowFor} from './static/history.js'
import {model,measures,vectorCacheMetric,applyForecast,metricTone,resourceStatus,trackIssues,visibleIssues} from './static/model.js'
import {cachePercent,cacheTables} from './static/caches.js'
import {details} from './static/details.js'
import {execFileSync} from 'node:child_process'
import {charts,largeChart,sparkline,table} from './static/metrics.js'
import {filteredIssues,issueView,issueChanges,issuePreview} from './static/issues.js'
import {overview, aggregate, sampleClusters, comparison} from './static/overview.js'
import {mappedAnalysis,shellQuote,highlightJSON,buildDocValuesCurl} from './static/index-tools.js'
import {graphLayout,clusterLayout,clusterVertex,defaultFilters,spokes,heatScale} from './static/graph.js'

const now = Date.now() - 60 * 60 * 1000

test('connects nodes, indices and copies, including missing replicas', () => {
  const data = model(snapshot(1, now))
  const unassigned = data.shards.find(s => s.raw.State === 'UNASSIGNED')
  assert.equal(unassigned.node, undefined)
  assert.ok(unassigned.index.shards.includes(unassigned))
  assert.equal(data.issues[0].target, unassigned.index)
  assert.equal(data.issues[0].critical, false)
  const primary = unassigned.index.shards.find(s => s.type === 'Primary')
  assert.ok(primary.node.indices.has(primary.index))
  assert.ok(primary.node.shards.includes(primary))
  assert.ok(primary.index.nodes.has(primary.node))
  assert.equal(data.entities.size, 1 + data.nodes.length + data.indices.length + data.shards.length)
})

test('uses counter differences and elapsed time, ignoring counter resets', () => {
  const previous = snapshot(2, now)
  const current = snapshot(2, now + 2000)
  const name = current.Indices[0].Name
  previous.Traffic[name] = {Queries:25,QueryTime:50,Writes:10,WriteTime:20}
  current.Traffic[name] = {Queries:31,QueryTime:68,Writes:3,WriteTime:8}
  const key = 'index:' + name
  assert.equal(model(previous).point.search,null)
  const data = model(current,previous)
  const index = data.entities.get(key)
  assert.equal(index.search,3)
  assert.equal(index.queryLatency,3)
  assert.equal(index.indexing,null)
  assert.equal(data.point.resources.get(key).search,3)
})

test('reports high node usage and slow queries on the affected resources', () => {
  const s = snapshot(0,now)
  const name = s.Indices[0].Name
  s.Traffic[name] = {Queries:10,QueryTime:1000}
  const {issues} = model(s)
  assert.ok(issues.some(i => i.target.name === name && i.label === 'Slow searches' && i.brief==='Search 100 ms'))
  assert.ok(issues.some(i => i.target.disk > s.Thresholds.HighDiskThreshold))
  assert.ok(issues.some(i => i.target.heap > s.Thresholds.HighHeapThreshold))
})

test('overview combines diagnostics and ignores stale values from unavailable clusters', () => {
  const entries = ['alpha','beta','gamma','delta','epsilon'].map((alias,id) => ({alias,id,data:model(snapshot(id,now))}))
  entries.push({...entries[0],alias:'unreachable',id:entries.length,error:'Timeout'})
  entries.push({alias:'queued', id:entries.length})
  const all = overview(entries)
  assert.equal(all.clusters.length, entries.length)
  assert.equal(all.clusters[0].status, 'yellow')
  assert.equal(all.clusters[2].status, 'green')
  assert.equal(all.clusters[4].status, 'red')
  assert.equal(all.counts.offline,1)
  assert.equal(all.counts.pending,1)
  assert.equal(all.issues[0].critical,true)
  assert.equal(all.nodes,(entries.length-2)*snapshot().Nodes.length)
  assert.equal(all.reporting,entries.length-2)
  assert.ok(all.issues.some(i => i.alias === 'unreachable' && i.detail === 'Timeout'))
  const partial = entries[2]
  partial.data.cluster.raw.Unavailable = ['index statistics']
  assert.equal(overview([partial]).clusters[0].status,'yellow')
})

test('aggregates rates and percentages only from reporting samples', () => {
  const point = aggregate([{cpu:20,cpuAvg:20,cpuCount:1,heap:null,search:1},{cpu:90,cpuAvg:60,cpuCount:3,cpuHigh:true,heap:30,search:3},{cpu:null,cpuAvg:null,cpuCount:0}],now)
  assert.equal(point.cpu,90)
  assert.equal(point.cpuAvg,50)
  assert.equal(point.cpuHigh,true)
  assert.equal(point.heap,30)
  assert.equal(point.search,4)
  assert.equal(point.indexing,null)
})

test('samples every alias with bounded concurrency and honors cancellation', async () => {
  const entries = Array.from({length:23},(_,n) => n)
  let busy = 0, peak = 0
  const seen = new Set()
  const controller = new AbortController()
  await sampleClusters(entries,async n => {
    seen.add(n)
    peak = Math.max(peak,++busy)
    await Promise.resolve()
    busy--
  },controller.signal)
  assert.deepEqual([...seen],entries)
  assert.equal(peak,3)
  controller.abort()
  await sampleClusters(entries, () => assert.fail('sample after abort'),controller.signal)
})

test('all clusters remain on the same graph even on narrow screens', () => {
  for (const count of [1,2,6,9,17,40]) {
    for (const [w,h] of [[390,590],[1100,680]]) {
      const {positions,scale} = clusterLayout(count,w,h)
      assert.equal(positions.length,count)
      assert.equal(new Set(positions.map(String)).size,count)
      assert.ok(scale > 0 && scale <= 1)
      assert.ok(positions.every(([x,y]) => Math.abs(x)<w/2 && Math.abs(y)<h/2))
    }
  }
})

test('the node graph defaults to data roles and accepts specialized and mixed roles',()=>{
  const s=snapshot(0,now)
  s.Nodes[0].Roles=['master','ml']
  s.Nodes[2].Roles=['data_warm','ingest']
  const m=model(s)
  const filters=defaultFilters()
  const visible=()=>spokes(m,m.cluster,filters).map(n=>n.name)
  assert.deepEqual([...filters.roles],['data'])
  assert.equal(visible().length,5)
  assert.ok(visible().includes(s.Nodes[2].Name))
  assert.ok(!visible().includes(s.Nodes[0].Name))
  filters.roles.add('role:ml')
  assert.ok(visible().includes(s.Nodes[0].Name))
  filters.roles.add('ingest')
  assert.equal(visible().length,s.Nodes.length)
  assert.deepEqual([...defaultFilters().roles],['data'])
})

test('heat colors follow the selected metric and handle missing, equal and zero values',()=>{
  const nodes=[{cpu:0,heap:71},{cpu:10,heap:60},{cpu:20,heap:39},{cpu:null}]
  const cpu=heatScale(nodes,'cpu')
  assert.deepEqual([cpu.low,cpu.high],[0,20])
  assert.deepEqual(nodes.map(cpu.color),['var(--mint)','var(--gold)','var(--red)','var(--muted)'])
  const heap=heatScale(nodes,'heap')
  assert.equal(heap.color(nodes[0]),'var(--red)')
  assert.equal(heap.color(nodes[2]),'var(--mint)')
  assert.equal(heatScale([nodes[0],nodes[0]],'heap').color(nodes[0]),'var(--blue)')
  assert.equal(heatScale([nodes[3]],'cpu').low,null)
})

test('fits every node, index and shard with unique coordinates and no pages',()=>{
  for (const count of [0,1,2,3,7,21,72,128,999]) {
    for (const [w,h] of [[320,590],[1080,650]]) {
      const {positions,scale}=graphLayout(count,w,h)
      assert.equal(positions.length,count)
      assert.equal(new Set(positions.map(String)).size,count)
      assert.ok(scale>0 && scale<=1)
      assert.ok(positions.every(([x,y])=>Math.abs(x)<w/2 && Math.abs(y)<h/2))
    }
  }
})

test('uses the display name and retains the actual cluster name',()=>{
  const data=model(snapshot(),null,'cluster',null,'Orders')
  assert.equal(data.cluster.name,'Orders')
  const [c]=overview([{id:0,alias:'east',label:'Orders',data}]).clusters
  assert.equal(c.label,'Orders')
  assert.equal(c.name,'test-0')
})

test('mapped analyzers, multi-fields, search analyzers and normalizers',()=>{
  const field={Path:'title',Type:'text',Analyzer:'english',SearchAnalyzer:'standard'}
  assert.equal(mappedAnalysis(field).Mode,'field')
  assert.equal(mappedAnalysis(field,true).Analyzer,'standard')
  assert.equal(mappedAnalysis({Path:'title.raw',Type:'keyword'}).label,'keyword')
  assert.equal(mappedAnalysis({Path:'region',Normalizer:'lowercase'}).Mode,'normalizer')
})

test('migrates old samples once and isolates rates and history across cluster replacements', t => {
  const first=snapshot(0,now), second=snapshot(0,now+2000)
  first.ClusterUUID='old'
  second.ClusterUUID='new'
  const legacy='escope.history.'+JSON.stringify([false,'main',first.Health.ClusterName])
  const storage=new Map([[legacy,JSON.stringify([{at:now-2000,cpu:33}])]])
  const original=Object.getOwnPropertyDescriptor(globalThis,'localStorage')
  Object.defineProperty(globalThis,'localStorage',{configurable:true,value:{
    getItem:key=>storage.get(key) ?? null,
    setItem:(key,value)=>storage.set(key,value),
    removeItem:key=>storage.delete(key)
  }})
  t.after(()=>{
    if (original) Object.defineProperty(globalThis,'localStorage',original)
    else delete globalThis.localStorage
  })
  const name=first.Indices[0].Name
  first.Traffic[name]={Queries:100}
  second.Traffic[name]={Queries:120}
  const entry={alias:'main',data:model(first)}
  remember(entry)
  assert.equal(storage.has(legacy),false)
  assert.deepEqual(entry.history.map(p=>p.at),[now-2000,now])
  assert.equal(entry.history[0].cpu,null)
  assert.equal(entry.history[0].cpuAvg,33)
  assert.equal(entry.history[1].cpu,10)
  assert.equal(entry.history[1].cpuAvg,10)
  entry.data=model(second,first)
  remember(entry)
  assert.equal(entry.data.entities.get('index:'+name).search,null)
  assert.deepEqual(entry.history.map(p=>p.at),[now+2000])
})

test('one busy node drives cluster CPU and critical status even if its role is hidden',()=>{
  const s=snapshot(2,now)
  s.Nodes[0].CPUPercent='80%'
  s.Nodes[1].CPUPercent='-'
  s.Nodes[2].CPUPercent='0%'
  s.Nodes[3].CPUPercent='-1%'
  const data=model(s)
  assert.equal(data.point.cpu,80)
  assert.equal(data.point.cpuAvg,22)
  assert.equal(data.point.cpuNode,'master')
  assert.equal(data.point.cpuCount,5)
  assert.equal(data.point.cpuHigh,true)
  assert.equal(data.issues[0].target.name,'master')
  const all=overview([{alias:'east',id:0,data}])
  assert.equal(all.clusters[0].status,'red')
  assert.equal(s.Health.Status,'green')
  const html=comparison(all,[data.point])
  assert.match(html,/<th>Max CPU<\/th><th>Avg CPU<\/th>/)
  assert.match(html,/class="cpu-high" title="master">80%<\/td>\s*<td>22%/)
  assert.match(charts([data.point],'cluster'),/Max CPU/)
  const nodeSamples=[data.point.resources.get('node:master')]
  assert.match(charts(nodeSamples,'node'),/CPU usage/)
  assert.match(largeChart('cpu',nodeSamples,'node'),/CPU usage/)
  s.Nodes[0].CPUPercent='79%'
  const cooler=model(s)
  assert.equal(cooler.point.cpuHigh,false)
  assert.equal(overview([{alias:'east',id:0,data:cooler}]).clusters[0].status,'green')
})

test('no CPU readings stay unavailable and a genuine zero is included',()=>{
  const s=snapshot(2,now)
  s.Activity={}
  const empty=model(s)
  assert.equal(empty.point.cpu,null)
  assert.equal(empty.point.cpuAvg,null)
  assert.equal(empty.point.cpuHigh,false)
  assert.equal(aggregate([empty.point],now).cpu,null)
  s.Activity.master={}
  s.Nodes[0].CPUPercent='0%'
  const idle=model(s)
  assert.equal(idle.point.cpu,0)
  assert.equal(idle.point.cpuAvg,0)
})

test('cluster cards link to the current max CPU node across roles and drop stale links',()=>{
  const s=snapshot(2,now)
  const card=error=>{
    const data=model(s)
    const entry={alias:'east',id:0,data,error}
    return clusterVertex(overview([entry]).clusters[0],0,0,1)
  }
  s.Nodes[0].CPUPercent='91%'
  assert.match(card(),/data-resource="node:master"/)
  s.Nodes[2].CPUPercent='98%'
  const next=card()
  assert.match(next,/data-resource="node:data-east"/)
  assert.match(next,/<span>data-east<\/span><span>Hot threads/)
  assert.doesNotMatch(next,/cpu-node" data-resource="node:master"/)
  assert.doesNotMatch(card('Unavailable'),/cpu-node/)
  s.Activity={}
  assert.doesNotMatch(card(),/cpu-node/)
  s.Nodes[0].CPUPercent='0%'
  s.Nodes[0].Name='master "A" & west'
  s.Activity[s.Nodes[0].Name]={}
  assert.match(card(),/data-resource="node:master &quot;A&quot; &amp; west"/)
})

test('node cache comparison uses Elasticsearch counters and separates memory sizing from evictions',()=>{
  const before=snapshot(0,now), after=snapshot(0,now+2000)
  const current=after.Activity['data-east']
  Object.assign(before.Activity['data-east'],{ReadKB:10,ReadOps:22,UptimeMS:4000,QueryCache:{Evictions:10}})
  Object.assign(current,{RAMBytes:4096,HeapMaxBytes:1024,FreeBytes:0,ReadKB:18,ReadOps:26,UptimeMS:6000,
    QueryCache:{Hits:7,Misses:3,Evictions:13},RequestCache:{Hits:0,Misses:0,Evictions:0},
    Vectors:{Count:34,FileBytes:8500,GraphBytes:124}})
  const node=()=>model(after,before).entities.get('node:data-east')
  const cache=node().cache
  assert.equal(cache.outsideHeap,3072)
  assert.equal(cache.readBytes,4096)
  assert.equal(cache.readOps,2)
  assert.equal(cache.stores[0].hitRate,70)
  assert.equal(cache.stores[0].rate,1.5)
  assert.equal(cache.stores[1].hitRate,null)
  assert.equal(cache.stores[1].rate,null)
  assert.equal(model(after).entities.get('node:data-east').cache.readBytes,null)
  current.QueryCache.Evictions=0
  assert.equal(node().cache.stores[0].rate,null)
  current.UptimeMS=500
  assert.equal(node().cache.readOps,null)
  current.UptimeMS=7000
  after.Nodes.find(n=>n.Name==='data-east').ID='replacement-node'
  assert.equal(node().cache.readBytes,null)
  delete current.HeapMaxBytes
  assert.equal(node().cache.outsideHeap,null)
})

test('shared cache deficits follow the node ID and clear on the next healthy reading',()=>{
  const raw=snapshot(2,now)
  const [a,b,c]=raw.Nodes.slice(2)
  const indices=[{Index:'images',SearchBytes:700},{Index:'books',SearchBytes:500}]
  raw.VectorCache={ReserveGiB:0.5,Nodes:[
    {ID:a.ID,Indices:indices,Budget:1000,SearchBytes:1200,StoreBytes:3000,SearchShortfall:200,FullShortfall:2000},
    {ID:b.ID,Indices:indices.slice(1),Budget:1000,SearchBytes:500,StoreBytes:1400,FullShortfall:400},
    {ID:c.ID,Indices:indices,SearchFit:'Unknown',FullFit:'Unknown'}
  ]}
  const m=model(raw)
  assert.equal(m.issues.length,2)
  assert.equal(m.issues[0].target.raw.ID,a.ID)
  assert.equal(m.issues[0].critical,true)
  assert.match(m.issues[0].detail,/200 B more/)
  assert.equal(m.issues[1].critical,false)
  assert.match(m.issues[1].detail,/400 B more/)
  assert.equal(spokes(m,m.cluster,{...defaultFilters(),warnings:true}).length,0)
  const flags=spokes(m,m.cluster,{...defaultFilters(),warnings:true},true)
  assert.deepEqual(flags.map(n=>n.cacheAlert.caption),['Cache −200 B','Full −400 B'])
  const fleet=overview([{id:0,label:'Catalog',data:m}]).clusters[0]
  assert.equal(fleet.cacheNodes,2)
  assert.equal(fleet.status,'green')
  assert.equal(fleet.issueCount,0)
  assert.doesNotMatch(clusterVertex(fleet,0,0,1),/cache-count|cache-node|Cache −/)
  const focused=overview([{id:0,label:'Catalog',data:m}],true).clusters[0]
  assert.equal(focused.status,'red')
  assert.match(clusterVertex(focused,0,0,1,true),/cache-count search-short/)
  const next=model({...raw,VectorCache:{Nodes:[]},At:now+1000},raw)
  assert.equal(next.issues.length,0)
  assert.equal(next.entities.get('node:'+a.Name).cacheAlert,undefined)
})

test('vector cache heat uses the search share even when every node fits',()=>{
  const raw=snapshot(2,now)
  const [a,b,c,d]=raw.Nodes.slice(2)
  const report={Budget:100000,Indices:[],SearchFit:'Fits',FullFit:'Fits'}
  raw.VectorCache={ReserveGiB:0.15,Nodes:[
    {...report,ID:a.ID,SearchPercent:0.026,SearchRemainingBytes:99974,FullPercent:85},
    {...report,ID:b.ID,SearchPercent:0.108,SearchRemainingBytes:99892,FullPercent:25},
    {...report,ID:c.ID,SearchPercent:null},
    {...report,ID:d.ID,SearchPercent:0,SearchRemainingBytes:100000}
  ]}
  const m=model(raw)
  const nodes=[a,b,c,d].map(n=>m.entities.get('node:'+n.Name))
  const heat=heatScale(nodes.slice(0,3),vectorCacheMetric)
  assert.equal(measures[vectorCacheMetric],'Vector page cache fit')
  assert.deepEqual([heat.low,heat.high],[0.026,0.108])
  assert.deepEqual(nodes.slice(0,3).map(heat.color),['var(--mint)','var(--red)','var(--muted)'])
  assert.deepEqual(nodes.map(n=>cachePercent(n[vectorCacheMetric])),['0.03%','0.11%','—','0%'])
  assert.equal(cachePercent(0.0001),'<0.01%')
  assert.equal(cachePercent(134.5),'134.5%')
  assert.equal(heatScale(nodes,vectorCacheMetric).low,0)
  assert.equal(m.issues.length,0)
  assert.match(cacheTables(m,''),/0.11%.*left/)
})

test('cluster cards link the vector peak separately from CPU and put its cache first',()=>{
  const raw=snapshot(2,now)
  const [cpu,cache]=raw.Nodes.slice(2)
  cpu.CPUPercent='95%'
  raw.VectorCache={MaxSearchNode:cache.Name,MaxSearchPercent:0.026,Nodes:[
    {ID:cache.ID,SearchPercent:0.026,SearchRemainingBytes:99974,Indices:[{Index:'images',SearchBytes:26}]}
  ]}
  function fleet(error) {
    return overview([{alias:'east',label:'East',id:0,data:model(raw),error}])
  }
  const card=error=>clusterVertex(fleet(error).clusters[0],0,0,1,true)
  assert.match(card(),/cpu-node" data-resource="node:data-east"/)
  assert.match(card(),/cache-node" data-resource="node:data-west" data-panel="cache"/)
  assert.match(card(),/Max vector cache.*0.03%/)
  assert.match(comparison(fleet(),[]),/data-resource="node:data-west" data-panel="cache"/)
  const m=model(raw),node=m.entities.get('node:'+cache.Name)
  const direct=details(m,node,true),standard=details(m,node)
  assert.match(direct,/Shared page cache[\s\S]*images[\s\S]*node-threads/)
  assert.match(standard,/node-threads[\s\S]*Shared page cache/)
  assert.equal(direct.split('Shared page cache').length,2)
  raw.VectorCache.MaxSearchNode=cpu.Name
  raw.VectorCache.MaxSearchPercent=104.7
  assert.match(card(),/cache-peak cache-high.*104.7%/)
  assert.match(card(),/cache-node" data-resource="node:data-east"/)
  assert.doesNotMatch(card('Offline'),/cache-node/)
  raw.VectorCache.MaxSearchPercent=null
  assert.doesNotMatch(card(),/cache-node/)
  raw.VectorCache.MaxSearchPercent=0
  assert.match(card(),/Max vector cache.*0%/)
  assert.match(card(),/cache-node" data-resource="node:data-east"/)
})

test('vector cache history preserves peaks, missing readings, and distinct node IDs after reload', t=>{
  const storage=new Map()
  const original=Object.getOwnPropertyDescriptor(globalThis,'localStorage')
  Object.defineProperty(globalThis,'localStorage',{configurable:true,value:{
    getItem:key=>storage.get(key) ?? null,
    setItem:(key,value)=>storage.set(key,value)
  }})
  t.after(()=>{
    if (original) Object.defineProperty(globalThis,'localStorage',original)
    else delete globalThis.localStorage
  })
  function sample(step,a,b,id='old') {
    const s=snapshot(2,now+step*1000)
    const [east,west]=s.Nodes.slice(2)
    east.ID=id
    if (a!=null || b!=null) s.VectorCache={
      MaxSearchNode:a>b?east.Name:west.Name,MaxSearchPercent:Math.max(a,b),
      Nodes:[{...east,SearchPercent:a},{...west,SearchPercent:b}].sort((x,y)=>y.SearchPercent-x.SearchPercent)
    }
    return model(s)
  }
  const entry={alias:'catalog',data:sample(0,0,83)}
  const node=entry.data.point.resources.get('node:data-east')
  assert.equal(node.cachePeak,0)
  assert.doesNotMatch(charts([node],'node'),/Vector cache/)
  assert.match(charts([node],'node',true),/Vector cache.*?0%/s)
  remember(entry)
  entry.data=sample(1,117.55,50)
  assert.doesNotMatch(charts([entry.data.point],'cluster'),/cachePeak/)
  assert.match(charts([entry.data.point],'cluster',true),/metric-high" data-chart="cachePeak"/)
  remember(entry)
  entry.data=sample(2,null,null)
  remember(entry)
  const restored={alias:'catalog',data:sample(3,91,35,'new')}
  remember(restored)
  const points=restored.history
  assert.deepEqual(cacheSamples(restored,points,'old').map(p=>p.cachePeak),[0,117.55,null,null])
  assert.deepEqual(cacheSamples(restored,points,'new').map(p=>p.cachePeak),[null,null,null,91])
  assert.deepEqual(cacheSamples(restored,points,'node-b').map(p=>p.cachePeak),[83,50,null,35])
  const chart=largeChart('cachePeak',points)
  assert.match(chart,/117.55% · data-east/)
  assert.match(chart,/1 over 100%/)
  assert.match(chart,/cache-limit/)
  assert.match(chart,/d="M[\d. ]+L[\d. ]+M[\d. ]+"/)
  const fleet=aggregate([entry.data.point,restored.data.point,sample(4,30,130).point],now)
  assert.equal(fleet.cachePeak,130)
  assert.equal(fleet.cacheNode,'data-west')
  assert.equal(aggregate([entry.data.point],now).cachePeak,null)
  const csv=historyCSV(points,restored.historyNodes).split('\n')
  assert.match(csv[1],/"data-west",83,0,$/)
  assert.match(csv[2],/"data-east",50,117.55,$/)
  assert.match(csv[3],/"",,,$/)
  assert.match(csv[4],/"data-east",35,,91$/)
})

test('vector cache chart escapes node names and preserves small percentages and gaps',()=>{
  const html=largeChart('cachePeak',[{at:now,cachePeak:0.002,cacheNode:'<node>'},{at:now+1000,cachePeak:null}])
  assert.match(html,/&lt;0.01% · &lt;node&gt;/)
  assert.match(html,/<div><small>Latest<\/small><b>—<\/b><\/div>/)
  assert.match(html,/chart-waiting/)
  assert.doesNotMatch(html,/cache-limit|NaN|<node>/)
})

test('cache forecasts link the first node to fill separately from the highest percentage and survive issue filters',()=>{
  const raw=snapshot(2,now)
  const [a,b]=raw.Nodes.slice(2)
  raw.VectorCache={MaxSearchNode:b.Name,MaxSearchPercent:95,Nodes:[
    {...a,SearchPercent:70,Indices:[]},{...b,SearchPercent:95,Indices:[]}
  ]}
  const data=model(raw)
  const entry={id:0,alias:'catalog',data}
  const trend={Samples:4,PointsPerHour:1800,SecondsToFull:60}
  applyForecast(data,{FirstID:a.ID,Nodes:{[a.ID]:trend}})
  const card=error=>clusterVertex(overview([{...entry,error}],true).clusters[0],0,0,1,true)
  assert.match(card(),/cache-rising/)
  assert.match(card(),/class="cache-node" data-resource="node:data-west"/)
  assert.match(card(),/class="cache-estimate" data-resource="node:data-east" data-chart="cachePeak"/)
  assert.match(card(),/~1m to full/)
  assert.doesNotMatch(card('offline'),/cache-estimate/)
  assert.equal(data.cluster.forecast.name,a.Name)
  assert.equal(data.issues.length,1)
  assert.deepEqual(spokes(data,data.cluster,{...defaultFilters(),warnings:true},true).map(n=>n.name),[a.Name])
  assert.match(largeChart('cachePeak',[data.point],'cluster',data.cluster.forecast),/data-east · Estimated 100% in ~1m/)
  applyForecast(data,{FirstID:b.ID,Nodes:{[b.ID]:{Samples:0,PointsPerHour:0,SecondsToFull:0}}})
  assert.match(card(),/cache-full/)
  assert.match(card(),/Full now/)
  assert.equal(data.issues.length,1)
  assert.equal(data.issues[0].critical,true)
  applyForecast(data,null)
  assert.equal(data.issues.length,0)
  assert.doesNotMatch(card(),/cache-estimate/)
})

test('cache prediction inputs preserve node gaps and reset on an outage',()=>{
  const entry={data:model(snapshot(2,now)),historyNodes:[['a','A'],['b','B'],['new','A']],
    history:Array.from({length:20},(_,i)=>({at:now+i*10000,cacheValues:[i===19?null:i,42,i<17?null:i]}))}
  const w=forecastWindowFor(entry)
  assert.equal(w.Times.length,12)
  assert.deepEqual(w.values.map(v=>v[0]),['new'])
  assert.deepEqual(w.values[0][1].slice(-4),[null,17,18,19])
  entry.history.at(-1).afterOutage=true
  assert.equal(forecastWindowFor(entry).values.length,0)
})

test('relative heat stays independent of actual critical and warning thresholds',()=>{
  const s=snapshot(2,now)
  const node=s.Nodes[3]
  node.CPUPercent=12
  const normal=model(s), highest=normal.entities.get('node:'+node.Name)
  assert.equal(heatScale(normal.nodes,'cpu').color(highest),'var(--red)')
  assert.equal(resourceStatus(highest),'green')
  node.CPUPercent=s.Thresholds.HighCPUThreshold
  node.HeapPercent=s.Thresholds.HighHeapThreshold
  const data=model(s), peak=data.entities.get(highest.key)
  assert.equal(resourceStatus(peak),'red')
  assert.deepEqual(peak.issues.map(i=>i.metric),['cpu'])
  assert.equal(metricTone('cpu',null,s.Thresholds),'')
  assert.equal(metricTone('heap',node.HeapPercent+1,s.Thresholds),'yellow')
  assert.match(details(data,peak),/badge red/)
  const grid=table(data,{tab:'nodes',page:0})
  assert.ok(grid.indexOf(peak.key)<grid.indexOf('node:master'))
  assert.match(grid,/table-reading measure red/)
  const samples=[normal.point,{...data.point,at:now+1000}]
  const plot=largeChart('cpu',samples,'cluster')
  assert.match(plot,/Current limit 80%/)
  assert.match(plot,/1 sample flagged/)
  assert.match(plot,/metric-limit red/)
  assert.match(plot,/aria-valuemax="2"/)
  assert.match(charts(samples,'cluster'),/class="spark"/)
  assert.doesNotMatch(largeChart('heap',samples,'cluster'),/metric-limit red/)
})

test('issues group repeated causes, rank affected nodes and link directly to the right connection',()=>{
  const s=snapshot(2,now)
  s.Nodes[3].CPUPercent=91
  s.Nodes[2].CPUPercent=99
  s.Nodes[3].DiskPercent=92
  const data=model(s)
  const fleet=overview([{alias:'east',label:'East <test>',id:0,data},{alias:'west',label:'West',id:1,error:'Cannot connect'}])
  const critical=filteredIssues(fleet,{severity:'red'})
  assert.deepEqual(critical.map(i=>i.value),[99,91])
  assert.deepEqual(filteredIssues(fleet,{severity:'offline'}).map(i=>i.alias),['west'])
  assert.equal(filteredIssues(fleet,{issueCluster:'west',issueSearch:'disk'}).length,0)
  assert.equal(filteredIssues(fleet,{issueSearch:'DATA-WEST'}).length,2)
  const html=issueView(fleet,{severity:'red'})
  assert.equal(html.match(/High CPU usage<\/h3>/g).length,1)
  assert.equal(html.match(/Check hot threads for expensive work/g).length,1)
  assert.match(html,/data-cluster="0" data-resource="node:data-east"/)
  assert.match(html,/East &lt;test&gt;/)
  assert.doesNotMatch(html,/<test>/)
  assert.match(clusterVertex(fleet.clusters[0],0,0,1),/cluster-cause red.*data-resource="node:data-east"/)
  assert.match(issueView(fleet,{issueSearch:'unmatched'}),/Clear filters/)
})

test('new and cleared issues are compared only across complete samples',()=>{
  const entry={}
  function sample(cpu,unavailable=false) {
    const s=snapshot(2,now)
    s.Nodes[2].CPUPercent=cpu
    if (unavailable) s.Unavailable=['Nodes']
    entry.data=model(s)
    trackIssues(entry)
    return issueChanges(entry.data)
  }
  assert.equal(sample(80),'')
  assert.equal(sample(94),'')
  assert.match(sample(7),/1 cleared/)
  assert.match(sample(98),/1 new/)
  assert.equal(sample(5,true),'')
  assert.equal(sample(94),'')
  entry.error='Unavailable'
  assert.equal(sample(4),'')
  entry.error=''
  assert.equal(sample(95),'')
})

test('incident cards prioritize allocation, CPU and peak nodes independently of vector forecasts',()=>{
  const s=snapshot(2,now)
  const [a,b,c]=s.Nodes.slice(2)
  Object.assign(a,{CPUPercent:92,HeapPercent:45,DiskPercent:62})
  b.HeapPercent=96
  c.DiskPercent=95
  s.VectorCache={MaxSearchNode:a.Name,MaxSearchPercent:120,Nodes:[{ID:a.ID,SearchPercent:120,SearchShortfall:200,Budget:1000}]}
  const data=model(s)
  applyForecast(data,{FirstID:a.ID,Nodes:{[a.ID]:{SecondsToFull:0}}})
  const fleet=overview([{alias:'catalog',id:0,data}])
  const cluster=fleet.clusters[0], card=clusterVertex(cluster,0,0,1)
  assert.equal(cluster.topIssue.metric,'cpu')
  assert.equal(cluster.issueCount,3)
  assert.equal(visibleIssues(data,true).length,4)
  assert.equal(data.issues.at(-1).panel,'cache')
  assert.match(card,/Max CPU.*92%/)
  assert.match(card,/data-resource="node:data-west" data-metric="heap".*96%/)
  assert.match(card,/data-resource="node:data-north" data-metric="disk".*95%/)
  assert.doesNotMatch(card,/cache|forecast|vector/i)
  assert.match(charts([data.point],'cluster'),/Max JVM heap.*96%.*Max disk.*95%/s)
  assert.equal(aggregate([data.point],now).diskNode,c.Name)
  s.Health.Status='red'
  s.Health.UnassignedShards=1
  s.Shards[0].State='UNASSIGNED'
  s.Shards[0].Node=''
  const problem=model(s)
  assert.equal(problem.issues[0].brief,'Unassigned primary')
  assert.equal(problem.issues[0].target.kind,'index')
  assert.equal(problem.issues[0].critical,true)
})

test('rejections and breaker trips use comparable samples and name the affected pool',()=>{
  function sample(at,uptime,rejected,trips) {
    const s=snapshot(2,at)
    s.Activity['data-east']={UptimeMS:uptime,ThreadPools:{search:{Queue:4,Rejected:rejected}},BreakerTrips:{request:trips}}
    return s
  }
  const before=sample(now,9000,100,9),after=sample(now+1000,10000,104,10)
  const current=model(after,before)
  const east=current.entities.get('node:data-east')
  assert.equal(model(before).issues.length,0)
  assert.equal(east.pressure.queued,4)
  assert.equal(east.pressure.rejected,4)
  assert.equal(east.pressure.trips,1)
  assert.equal(resourceStatus(east),'red')
  assert.match(east.issues[0].detail,/search 4 since last sample/)
  assert.match(east.issues[1].detail,/request 1 since last sample/)
  assert.match(details(current,east),/Request pressure.*New rejections.*New breaker trips/s)
  assert.equal(model(sample(now+2000,11000,104,10),after).issues.length,0)
  assert.equal(model(sample(now+2000,11000,1,0),after).issues.length,0)
  assert.equal(model(sample(now+2000,300,105,11),after).issues.length,0)
  after.Nodes[2].ID='replaced'
  assert.equal(model(after,before).issues.length,0)
})

test('capacity estimates and missing vector measurements stay separate from operational health',()=>{
  const sample=snapshot(2,now)
  sample.Unavailable=['shared vector cache']
  const data=model(sample)
  const fleet=overview([{alias:'east',id:0,data}])
  assert.equal(fleet.clusters[0].status,'green')
  assert.equal(fleet.clusters[0].issueCount,0)
  assert.equal(filteredIssues(fleet,{}).length,0)
  assert.equal(filteredIssues(fleet,{severity:'cache'}).length,1)
  assert.match(issueView(fleet,{severity:'cache'}),/data-inspect="caches"/)
  assert.doesNotMatch(issueView(fleet,{}),/Vector estimate unavailable/)
  sample.Unavailable.push('node statistics')
  const partial=overview([{alias:'east',id:0,data:model(sample)}])
  assert.equal(partial.clusters[0].status,'yellow')
  assert.equal(partial.clusters[0].topIssue.detail,'node statistics')
})

test('the sidebar keeps distinct incidents visible during widespread rejections',()=>{
  const a=snapshot(2,now), b=snapshot(2,now+1000)
  for (const {Name} of a.Nodes) {
    a.Activity[Name].ThreadPools={search:{Rejected:0}}
    b.Activity[Name].ThreadPools={search:{Rejected:1}}
  }
  b.Nodes[2].CPUPercent=96
  b.Nodes[3].DiskPercent=93
  b.Nodes[4].HeapPercent=92
  const data=model(b,a)
  const preview=issuePreview(data.issues)
  assert.match(preview,/Thread pool rejections · \+6 more/)
  assert.match(preview,/High CPU usage/)
  assert.match(preview,/High disk usage/)
  assert.match(preview,/High JVM heap usage/)
  assert.equal(preview.match(/class="issue-row /g).length,4)
  assert.equal(issueView(data,{}).match(/class="issue-row /g).length,10)
})

test('sparkline breaks on even-median outage gaps and explicit afterOutage markers',()=>{
  const points=[
    {at:0,cpu:10},
    {at:10000,cpu:12},
    {at:20000,cpu:14},
    {at:220000,cpu:12},
    {at:670000,cpu:95}
  ]
  const svg=sparkline('cpu',points)
  const d=svg.match(/<path d="([^"]+)"/)?.[1] || ''
  assert.equal((d.match(/M/g) || []).length,2,d)
  assert.equal((svg.match(/<circle /g) || []).length,2,svg)

  const markedOnly=[
    {at:0,cpu:10},
    {at:5000,cpu:12},
    {at:10000,cpu:90,afterOutage:true}
  ]
  const markedSVG=sparkline('cpu',markedOnly)
  const markedPath=markedSVG.match(/<path d="([^"]+)"/)?.[1] || ''
  assert.equal((markedPath.match(/M/g) || []).length,2,markedPath)
  assert.equal((markedSVG.match(/<circle /g) || []).length,2,markedSVG)
})

test('docvalues cURL builder quotes safely, encodes index, and isolates endpoints',()=>{
  const query=JSON.stringify({size:10,_source:false,docvalue_fields:["owner's_name","a\"b\\c"]},null,2)
  const quoted=shellQuote(query)
  const parsed=execFileSync('sh',['-c',`printf '%s' ${quoted}`],{encoding:'utf8'})
  assert.equal(parsed,query)

  const east=buildDocValuesCurl({index:'orders/v1',endpoint:'https://user:secret@east.example:19200/es/?x=1#y',query})
  assert.equal(east.isTemplate,false)
  assert.equal(east.endpointPath,'/orders%2Fv1/_search')
  assert.match(east.command,/https:\/\/east\.example:19200\/es\/orders%2Fv1\/_search/)
  assert.doesNotMatch(east.command,/secret|user:/)

  const west=buildDocValuesCurl({index:'logs',endpoint:'http://west.example:19201/',query})
  assert.equal(west.isTemplate,false)
  assert.match(west.command,/http:\/\/west\.example:19201\/logs\/_search/)

  const fallback=buildDocValuesCurl({index:'orders',query})
  assert.equal(fallback.isTemplate,true)
  assert.match(fallback.command,/<ELASTICSEARCH_URL>\/orders\/_search/)

  const html=highlightJSON(query)
  assert.doesNotMatch(html,/&#39;<span|&#<span/)
})
