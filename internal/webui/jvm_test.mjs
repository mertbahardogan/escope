import test from 'node:test'
import assert from 'node:assert/strict'
import {snapshot} from './fixture.mjs'
import {model,metricTone,resourceStatus} from './static/model.js'
import {clusterVertex} from './static/graph.js'
import {overview} from './static/overview.js'
import {details} from './static/details.js'
import {issuePreview} from './static/issues.js'
import {rememberThreads} from './static/thread-history.js'
import {cpuSample} from './static/thread-model.js'
import {jvmChart,heapChange,jvmPreview,spikeThreads,nearestSample} from './static/jvm.js'
import {spikeQueries} from './static/tasks.js'
import {remember,rememberQueries,jvmSamples,historyCSV,jvmCSV} from './static/history.js'
import {largeChart,table} from './static/metrics.js'

function sample(at) {
  const s=snapshot(2,at)
  Object.assign(s.Thresholds,{GCWarningPercent:25,GCCriticalPercent:50})
  s.Nodes[2].CPUPercent=99
  s.Nodes[3].CPUPercent=85
  const east={Node:'data-east',NodeID:'node-a',CPU:99,Heap:55,HighSamples:1,GCPercent:52,ElapsedMS:5000,GCTimeMS:2600,Collections:3,
    Collectors:{old:{Count:1,TimeMS:2500},young:{Count:2,TimeMS:100}},RisingHeap:true,HeapLows:[40,45,55]}
  const west={Node:'data-west',NodeID:'node-b',CPU:85,Heap:30,HighSamples:4,HighSince:at-30000,SustainedCPU:true,GCPercent:0,Collections:0}
  s.JVM={Nodes:[east,west],SustainedCPU:west,RisingHeap:east,MaxGC:east}
  return s
}

test('JVM warnings link distinct sustained, peak and rising nodes without duplicating CPU or heap incidents',()=>{
  const data=model(sample(50000))
  const [cluster]=overview([{id:0,data}]).clusters
  const card=clusterVertex(cluster,0,0,1)
  assert.equal(cluster.status,'red')
  assert.match(card,/cluster-cause red.*data-resource="node:data-west".*CPU high · 4 samples/s)
  assert.match(card,/cpu-node" data-resource="node:data-east"/)
  assert.match(card,/jvm-signals.*data-resource="node:data-east" data-metric="heap"/s)
  assert.match(card,/node-peak red.*data-resource="node:data-east" data-metric="gcPressure".*52%/)
  assert.equal(data.issues.filter(i=>i.metric==='cpu').length,2)
  const preview=issuePreview(data.issues)
  assert.match(preview,/40% → 45% → 55%/)
  const east=data.entities.get('node:data-east')
  const panel=details(data,east,false,'gcPressure')
  assert.match(panel,/JVM pressure.*2,600 ms in 5 s.*Old GC.*Young GC.*Post-GC lows.*40% → 45% → 55%.*node-threads/s)
  const grid=table(data,{tab:'nodes',sort:'GC pressure',dir:-1,page:0})
  assert.match(grid,/52%/)
  assert.match(grid,/Post-GC lows/)
})

test('GC severity uses interval thresholds and missing intervals stay unavailable',()=>{
  const s=sample(10000)
  assert.equal(metricTone('gcPressure',24.9,s.Thresholds),'')
  assert.equal(metricTone('gcPressure',25,s.Thresholds),'yellow')
  assert.equal(metricTone('gcPressure',50,s.Thresholds),'red')
  s.Nodes[2].CPUPercent=10
  s.JVM.Nodes=[{NodeID:'node-a',Node:'data-east',GCPercent:null}]
  delete s.JVM.SustainedCPU
  delete s.JVM.RisingHeap
  const data=model(s)
  const east=data.entities.get('node:data-east')
  assert.equal(resourceStatus(east),'green')
  assert.equal(data.point.gcPressurePeak,null)
  assert.match(details(data,east),/Waiting for comparable JVM samples/)
})

test('GC history selects the node ID and keeps a gap when the JVM did not report',()=>{
  const entry={alias:'orders',id:0}
  for (const at of [10000,20000,30000]) {
    const s=sample(at)
    if (at===20000) s.JVM.Nodes.shift()
    entry.data=model(s)
    remember(entry)
  }
  const csv=historyCSV(entry.history,entry.historyNodes).split('\n')
  assert.match(csv[0],/peak_gc_node,"gc_pressure_pct data-east \(node-a\)","gc_pressure_pct data-west \(node-b\)"/)
  assert.match(csv[1],/52,"data-east",52,0,/)
  assert.match(csv[2],/0,"data-west",,0,/)
  const points=jvmSamples(entry,entry.history,'node-a')
  assert.deepEqual(points.map(p=>p.gcPressure),[52,undefined,52])
  assert.deepEqual(points.map(p=>p.collections),[3,undefined,3])
  const chart=largeChart('gcPressure',points,'node')
  assert.match(chart,/GC pressure.*Warning 25%.*Critical 50%.*3 GC/s)
  assert.match(chart,/metric-limit yellow.*metric-limit red/s)
  assert.deepEqual(jvmSamples(entry,entry.history,'node-b').map(p=>p.gcPressure),[0,0,0])
})

test('shared JVM chart aligns pressure and heap changes with the same node and sample',()=>{
  const entry={alias:'orders',id:0}
  const mb=1024**2
  for (const [at,gc,delta] of [[10000,0,null],[20000,54,-18],[30000,12,3]]) {
    const s=sample(at)
    Object.assign(s.JVM.Nodes[0],{GCPercent:gc,Collections:gc?2:0,HeapUsedBytes:55*mb,GCHeapDeltaBytes:delta==null?null:delta*mb,GCHeapDeltaPoints:delta})
    entry.data=model(s)
    remember(entry)
  }
  const points=jvmSamples(entry,entry.history,'node-a')
  assert.deepEqual(points.map(heapChange),['—','−18 MB · −18 pp','+3 MB · +3 pp'])
  assert.match(jvmPreview(points),/data-chart="jvm".*Last GC interval.*\+3 MB/s)
  const plot=jvmChart(points,'<east>')
  assert.match(plot,/&lt;east&gt;.*CPU.*JVM heap.*GC pressure/s)
  assert.match(plot,/Peak GC 54%.*High CPU and GC pressure coincided in 1 sample/s)
  assert.match(plot,/Net heap change.*Heap 52 MB → 55 MB/s)
  assert.equal(plot.match(/class="gc-mark"/g).length,2)
  assert.match(jvmCSV(points,'node-a'),/"node-a",99,55,54,2,2600,57671680,-18874368,-18/)
  assert.doesNotMatch(jvmChart(jvmSamples(entry,entry.history,'node-b'),'west'),/gc-mark|Net heap change <b>/)
  assert.equal(jvmSamples(entry,entry.history,'replaced').length,0)
})

test('shared JVM chart keeps missing samples as gaps and supports older browser history',()=>{
  const entry={data:model(sample(40000)),historyNodes:[['node-a','east']]}
  const points=jvmSamples(entry,[
    {at:10000,jvm:[[80,60,15,1]]},{at:20000,jvm:[]},{at:30000,jvm:[[85,44,102,3]]},
    {at:40000,jvm:[[82,50,0,0]],afterOutage:true}
  ],'node-a')
  const plot=jvmChart(points,'east')
  assert.match(plot,/class="trace-cpu" viewBox=[^>]+><path d="M[^"]+M[^"]+M[^"]+"/)
  assert.match(plot,/200%/)
  assert.equal(heapChange(points[2]),'—')
  assert.equal(heapChange({collections:2,heapDeltaPoints:-10}),'−10 pp')
  assert.equal(heapChange({collections:1,heapDeltaBytes:0}),'0 B')
})

test('hot threads are tied to a node ID and exact dashboard poll, including after reload',()=>{
  const storage=new Map()
  const old=Object.getOwnPropertyDescriptor(globalThis,'localStorage')
  Object.defineProperty(globalThis,'localStorage',{configurable:true,value:{
    getItem:k=>storage.get(k),setItem:(k,v)=>storage.set(k,v)
  }})
  try {
    const entry={alias:'catalog'}
    const row=(nodeID,name,label,value)=>({nodeID,name,label,mode:'cpu',node:'data-east',session:'s',value,frame:'IndexSearcher.search'})
    const report={interval:'500ms',nodes:['node-a','node-b'],rows:[row('node-b','other','Wrong node',98),row('node-a','[search][T#4]','Search',85)]}
    for (const at of [10000,20000,30000,40000]) {
      entry.data=model(sample(at))
      remember(entry)
      if (at===10000) rememberThreads(entry,cpuSample(report,null,at+570),at)
      if (at===20000) rememberThreads(entry,cpuSample({...report,rows:[]},null,at+550),at)
      if (at===30000) rememberThreads(entry,cpuSample(report,null,at))
      if (at===40000) rememberThreads(entry,{error:'unavailable',at:at+500},at)
    }
    const restored={alias:'catalog',data:model(sample(50000))}
    remember(restored)
    const points=jvmSamples(restored,restored.history,'node-a')
    const first=spikeThreads(points[0])
    assert.match(first,/Hot threads.*500ms.*Search.*T#4.*85%.*IndexSearcher.search/s)
    assert.doesNotMatch(first,/Wrong node/)
    assert.match(spikeThreads(points[1]),/no active threads/)
    for (const point of points.slice(2)) assert.match(spikeThreads(point),/No hot thread capture/)
    const other={alias:'other',data:restored.data,historyNodes:restored.historyNodes}
    assert.equal(jvmSamples(other,restored.history,'node-a')[0].threads,undefined)
    const replacement=model(sample(10000))
    replacement.nodes.find(n=>n.raw.ID==='node-a').raw.ID='new-id'
    const fresh={alias:'catalog',data:replacement,historyNodes:[['new-id','data-east']]}
    assert.equal(jvmSamples(fresh,restored.history,'new-id')[0].threads,undefined)
  } finally {
    if (old) Object.defineProperty(globalThis,'localStorage',old)
    else delete globalThis.localStorage
  }
})

test('point selection follows elapsed time and escapes captured workers',()=>{
  const points=[{at:10},{at:12},{at:110}]
  const plot={getBoundingClientRect:()=>({left:20,width:100})}
  assert.equal(nearestSample(points,plot,22),1)
  assert.equal(nearestSample(points,plot,70),1)
  assert.equal(nearestSample(points,plot,74),2)
  assert.equal(nearestSample([],plot,50),-1)
  assert.match(spikeThreads({at:10,awaiting:true}),/Sampling hot threads/)
  const panel=spikeThreads({at:10,threads:{rows:[{name:'<i>',label:'<b>',frame:'<script>',value:90}]}})
  assert.match(panel,/&lt;i&gt;.*&lt;script&gt;/s)
})

test('queries stay with the same node and refresh and expire with the JVM series',()=>{
  const entry={alias:'catalog'}
  const row={ID:'coord:87',Indices:['orders-01','<unsafe>'],Shards:2,RunningMS:1200,Summary:'Range · price <script>',Fingerprint:'abcd'}
  const capture={Nodes:{
    'node-a':{Queries:{At:10002,Total:1,Rows:[row]},Tasks:[{Label:'Live operation'}]},
    'node-b':{Queries:{At:10002,Total:0}}
  }}
  for (const at of [10000,20000,30000]) {
    entry.data=model(sample(at))
    remember(entry)
    rememberQueries(entry,capture,10000)
  }
  const history=JSON.parse(JSON.stringify(entry.history))
  const points=jvmSamples(entry,history,'node-a')
  const first=spikeQueries(points[0])
  assert.match(first,/orders-01, &lt;unsafe&gt;.*1.2 s.*Range · price &lt;script&gt;.*2 local shards.*Request 87.*abcd/s)
  assert.doesNotMatch(first,/<script>|Live operation/)
  assert.match(spikeQueries(jvmSamples(entry,history,'node-b')[0]),/No active searches/)
  assert.match(spikeQueries(points[1]),/No query capture/)
  assert.match(spikeQueries({awaiting:true}),/Sampling queries/)
  assert.match(jvmChart(points,'east'),/data-sample="0">Longest search 1.2 s/)
  assert.match(jvmCSV(points,'node-a'),/orders-01/)
  assert.doesNotMatch(JSON.stringify(history),/Live operation/)
  for (let i=4;i<=61;i++) {
    entry.data=model(sample(i*10000))
    remember(entry)
  }
  assert.equal(entry.history[0].queries,undefined)
  assert.equal(entry.history[0].jvm,undefined)
})
