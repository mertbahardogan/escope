import test from 'node:test'
import assert from 'node:assert/strict'
import {cpuSample} from './static/thread-model.js'
import {threadRow} from './static/hot-threads.js'
import {model,updateThreads} from './static/model.js'
import {snapshot} from './fixture.mjs'
import {rankWorkers,rememberThreads,sampleLimit} from './static/thread-history.js'

const sample={nodes:['node-a','node-b'],rows:[
  {node:'data-east',nodeID:'node-a',session:'session',mode:'cpu',value:83,other:2,label:'Segment merge',name:'elasticsearch[data-east][merge][T#7]'},
  {node:'data-west',nodeID:'node-b',mode:'cpu',value:2,idle:98,label:'Network transport',name:'elasticsearch[data-west][transport_worker][T#1]'},
  {node:'data-east',nodeID:'node-a',session:'session',mode:'cpu',value:1,other:89,label:'Search',name:'elasticsearch[data-east][search][T#2]'}
]}
const changed=row=>({...sample,rows:[{...sample.rows[0],...row}]})
const idle={nodes:['node-a'],rows:[]}

test('thread summaries separate other and idle time',()=>{
  const [,transport,search]=sample.rows
  assert.match(threadRow(transport,83,false),/98% idle/)
  assert.match(threadRow(search,83,false),/89% other/)
})

test('live thread summaries show the worker and recurrence without the JVM dump',()=>{
  const capture=cpuSample(sample,cpuSample(sample))
  const top=capture.rows[0]
  const summary=threadRow(top,top.value,true)
  assert.match(summary,/Segment merge/)
  assert.match(summary,/data-east · T#7/)
  assert.match(summary,/83%/)
  assert.match(summary,/2 consecutive samples/)
  assert.doesNotMatch(summary,/elasticsearch\[|SegmentMerger|org\.apache|<pre|<details|unique snapshot/)
  assert.doesNotMatch(threadRow(top,top.value,false),/data-east/)
})

test('repeated hot samples follow the worker, node ID and JVM session',()=>{
  const first=cpuSample(sample)
  assert.equal(first.recurring.size,0)
  assert.equal(first.blocks.size,2)
  assert.ok(first.blocks.has('node-a'))
  assert.equal(first.rows[0].nodeID,'node-a')
  const second=cpuSample(sample,first)
  assert.equal(second.recurring.size,1)
  assert.equal(second.recurring.get('node-a')[0].streak,2)
  assert.equal(cpuSample(sample,second).recurring.get('node-a')[0].streak,3)
  for (const next of [changed({nodeID:'new-id'}),changed({session:'restart'}),changed({name:'T#9'}),changed({value:79.9}),idle]) {
    const nextSample=cpuSample(next,second)
    assert.equal(nextSample.recurring.size,0)
    assert.equal(cpuSample(sample,nextSample).recurring.size,0)
  }
  assert.equal(cpuSample(sample,{error:'unavailable'}).recurring.size,0)
})

test('recurring CPU samples link to the same node in the graph and issue list',()=>{
  const snap=snapshot()
  const raw=sample
  const capture=cpuSample(raw,cpuSample(raw))
  const data=model(snap,null,'cluster',capture)
  const node=data.entities.get('node:data-east')
  assert.equal(node.hot[0].label,'Segment merge')
  assert.ok(data.issues.some(i=>i.target===node && i.label==='Recurring hot threads'))
  assert.equal(data.entities.get('node:data-west').hot,undefined)
  updateThreads(data,{error:'unavailable'})
  assert.equal(node.hot,undefined)
  assert.equal(node.threadSampled,undefined)
  assert.ok(!data.issues.some(i=>i.label==='Recurring hot threads'))
  assert.equal(node.issues.filter(i=>i.label==='High JVM heap usage').length,1)
})

test('worker history ranks recurring CPU after a drop, idle sample and browser reload',()=>{
  const storage=new Map()
  const old=Object.getOwnPropertyDescriptor(globalThis,'localStorage')
  Object.defineProperty(globalThis,'localStorage',{value:{getItem:key=>storage.get(key),setItem:(k,v)=>storage.set(k,v)},configurable:true})
  try {
    const entry={alias:'east',data:model(snapshot())}
    for (const [i,raw] of [sample,sample,idle,sample,changed({value:10})].entries()) {
      rememberThreads(entry,cpuSample(raw,null,i*10000))
    }
    const again={alias:'east',data:model(snapshot())}
    rememberThreads(again,{error:'unavailable'})
    assert.equal(again.data.entities.get('node:data-east').pastHot.hot,3)
    rememberThreads(again,cpuSample(idle,null,50000))
    const node=[...again.workerHistory.values()].find(h=>h.samples.some(s=>s.rows.some(t=>t.label==='Segment merge')))
    const [first]=rankWorkers(node.samples,10)
    assert.equal(node.samples.length,6)
    assert.equal(first.peak,83)
    assert.equal(first.hot,3)
    assert.equal(first.longest,2)
    assert.equal(first.lastHot,30000)
    assert.equal(first.readings.at(-1).value,10)
    assert.ok(![...storage.values()].join('').includes('Unknown Source'))
    const other={alias:'other',data:entry.data}
    rememberThreads(other,cpuSample(idle,null,60000))
    assert.equal([...other.workerHistory.values()].flatMap(h=>h.samples).length,1)
    for (let i=1;i<=sampleLimit;i++) rememberThreads(again,cpuSample(idle,null,50000+i))
    assert.equal(node.samples.length,sampleLimit)
    assert.equal(rankWorkers(node.samples,10).length,0)
    assert.equal(again.data.entities.get('node:data-east').pastHot,undefined)
  } finally {
    if (old) Object.defineProperty(globalThis,'localStorage',old)
    else delete globalThis.localStorage
  }
})
