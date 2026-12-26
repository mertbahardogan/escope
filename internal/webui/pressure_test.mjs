import test from 'node:test'
import assert from 'node:assert/strict'
import {snapshot} from './fixture.mjs'
import {model,historyLimit} from './static/model.js'
import {remember,pressureWindowFor,forecastPressure} from './static/history.js'
import {overview} from './static/overview.js'
import {clusterVertex} from './static/graph.js'
import {pressureLinks,pressureRows,pressureView} from './static/pressure.js'

const now=Date.now()-60*60*1000
function sample(step,search,request,write=0,id='east') {
  const s=snapshot(2,now+step*1000)
  s.Nodes[2].ID=id
  s.Activity['data-east']={UptimeMS:step*1000,ThreadPools:{search:{Rejected:search,Queue:0},write:{Rejected:write,Queue:1}},BreakerTrips:{request}}
  s.Activity['data-west']={ThreadPools:{search:{Rejected:step,Queue:0}},BreakerTrips:{parent:10}}
  return s
}

test('fleet links open independent totals and name the leading cause across pools',()=>{
  const a=sample(1,20,30,10), b=sample(2,22,33,17)
  const entry={id:0,alias:'catalog',data:model(b,a)}
  remember(entry)
  const c=overview([entry]).clusters[0]
  assert.equal(c.pressure.rejected,10)
  assert.equal(c.pressure.trips,3)
  const card=clusterVertex(c,0,0,1)
  assert.match(card,/write pool/)
  assert.match(card,/data-pressure="rejected" data-node="" class="active"[^>]*>\s*<span>Rejections<\/span><b>10/)
  assert.match(card,/data-pressure="trips" data-node="" class="active"[^>]*>\s*<span>Breaker trips<\/span><b>3/)
  const east=entry.data.entities.get('node:data-east')
  assert.match(pressureLinks(east,true),/data-node="east" class="active"/)
  assert.equal(pressureRows(entry,'rejected').rows[0].name,'write')
  assert.deepEqual(pressureRows(entry,'trips','east').rows.map(r=>r.name),['request'])
})

test('per-source history retains bursts through recovery and reload, with gaps for restarted nodes',t=>{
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
  const entry={id:0,alias:'catalog'}
  let before
  for (const s of [sample(1,20,30),sample(2,25,33),sample(3,25,33),sample(4,0,33)]) {
    entry.data=model(s,before)
    remember(entry)
    before=s
  }
  const restored={id:0,alias:'catalog',data:model(sample(5,10,35))}
  remember(restored)
  const [top]=pressureRows(restored,'rejected','east').rows
  assert.deepEqual(top.values,[null,5,0,null,null])
  assert.equal(top.sum,5)
  assert.equal(top.peak,5)
  assert.equal(top.last,now+2000)
  assert.equal(top.count,10)
  assert.match(pressureLinks(restored.data.cluster),/class="earlier"/)
  const html=pressureView(restored,{kind:'trips',node:'east'})
  assert.match(html,/request · data-east <b>\+3/)
  assert.doesNotMatch(html,/parent/)
  const replaced=sample(6,200,300,0,'new')
  restored.data=model(replaced,restored.data.cluster.raw)
  remember(restored)
  assert.equal(pressureRows(restored,'trips','new').rows[0].sum,null)
  assert.equal(pressureRows(restored,'trips','east').rows[0].sum,3)
  assert.doesNotMatch(pressureView(restored,{kind:'trips',node:'new'}),/\+3/)
  restored.data=model({...replaced,ClusterUUID:'changed'})
  remember(restored)
  assert.equal(restored.history.length,1)
})

test('old pressure bursts expire without evicting the longer resource history',()=>{
  const entry={id:0,alias:'catalog'}
  let prev
  for (let step=0;step<historyLimit+2;step++) {
    const next=sample(step,10,step?5:0)
    entry.data=model(next,prev)
    remember(entry)
    prev=next
  }
  assert.equal(entry.history.length,historyLimit+2)
  assert.equal(entry.history.filter(p=>p.pressure).length,historyLimit)
  const {rows}=pressureRows(entry,'trips','east')
  assert.equal(rows[0].sum,0)
  assert.equal(rows[0].last,undefined)
  assert.equal(entry.data.cluster.pressure.recent?.trips,undefined)
})

function usageSample(step,queue,breaker) {
  const s=sample(step,0,0)
  s.Thresholds.PressureWarningPercent=80
  s.Thresholds.PressureCriticalPercent=95
  const east=s.Activity['data-east'], west=s.Activity['data-west']
  east.ThreadPools.search={Queue:queue,QueueSize:100,Rejected:0,UsagePercent:queue}
  east.ThreadPools.merge={Queue:800,QueueSize:-1,Rejected:0,UsagePercent:null}
  west.ThreadPools.search={Queue:400,QueueSize:1000,Rejected:0,UsagePercent:40}
  west.BreakerMemory={parent:{UsedBytes:200,LimitBytes:1000,UsagePercent:20},
    request:{UsedBytes:breaker,EstimatedBytes:breaker/2,LimitBytes:100,Overhead:2,UsagePercent:breaker}}
  return s
}

test('queue and breaker limits warn before events and identify the highest individual usage',()=>{
  const entry={id:0,alias:'catalog',data:model(usageSample(1,80,95))}
  remember(entry)
  const c=overview([entry]).clusters[0]
  assert.equal(c.pressure.queue.node,'data-east')
  assert.equal(c.pressure.queue.name,'search')
  assert.equal(c.pressure.breaker.node,'data-west')
  assert.equal(c.pressure.breaker.name,'request')
  assert.equal(c.pressure.rejected,null)
  assert.equal(c.pressure.trips,null)
  assert.equal(c.status,'red')
  assert.equal(entry.data.entities.get('node:data-east').queue,80)
  assert.equal(entry.data.entities.get('node:data-west').breaker,95)
  assert.deepEqual(entry.data.issues.map(i=>[i.pressure,i.critical]),[['breaker',true],['queue',false]])
  const graph=clusterVertex(c,0,0,1)
  assert.match(graph,/capacity-link yellow" data-pressure="queue"[^>]*80%/)
  assert.match(graph,/capacity-link red" data-pressure="breaker"[^>]*95%/)
  const panel=pressureView(entry,{kind:'breaker'})
  assert.match(panel,/request · data-west/)
  assert.match(panel,/95 B \/ 100 B/)
  assert.match(panel,/× 2 overhead/)
  assert.equal(model(usageSample(2,79,94)).issues[0].critical,false)
  assert.equal(model(usageSample(2,79,79)).issues.length,0)
})

test('usage history tracks peak percentages per source through recovery and missing limits',()=>{
  const entry={id:0,alias:'catalog'}
  let previous
  for (const next of [usageSample(1,87,112),usageSample(2,0,30),usageSample(3,1,0)]) {
    if (previous?.At===now+2000) next.Activity['data-east'].ThreadPools.search={Queue:1}
    entry.data=model(next,previous)
    remember(entry)
    previous=next
  }
  const {rows}=pressureRows(entry,'queue','east')
  const search=rows.find(r=>r.name==='search')
  assert.deepEqual(search.usage,[87,0,null])
  assert.equal(search.high,87)
  assert.equal(rows.find(r=>r.name==='merge').high,null)
  assert.match(pressureView(entry,{kind:'queue',node:'east'}),/800 \/ Unbounded/)
  assert.match(pressureView(entry,{kind:'breaker'}),/Peak 112%/)
  const row=pressureRows(entry,'breaker').rows.find(r=>r.name==='request')
  assert.deepEqual(row.usage,[112,30,0])
  assert.equal(row.high,112)
  assert.equal(entry.data.issues.length,0)
})

test('fleet peak links select the exact node and source even when the leader changes',()=>{
  const first=usageSample(1,87,96)
  const entry={id:0,alias:'catalog',data:model(first)}
  remember(entry)
  const graph=clusterVertex(overview([entry]).clusters[0],0,0,1)
  assert.match(graph,/data-pressure="queue" data-node="east" data-source="\[&quot;east&quot;,&quot;queue&quot;,&quot;search&quot;\]"/)
  assert.match(graph,/data-pressure="breaker" data-node="node-b" data-source="\[&quot;node-b&quot;,&quot;breaker&quot;,&quot;request&quot;\]"/)
  assert.match(graph,/class="pressure-owner">\s*<span>data-east<\/span><span>search<\/span>/)
  assert.match(graph,/class="pressure-owner">\s*<span>data-west<\/span><span>request<\/span>/)
  const after=usageSample(2,1,4)
  after.Activity['data-east'].ThreadPools.write={Queue:90,QueueSize:100,UsagePercent:90}
  entry.data=model(after,first)
  remember(entry)
  assert.equal(entry.data.cluster.pressure.queue.name,'write')
  assert.equal(entry.data.cluster.pressure.breaker.name,'parent')
  for (const [kind,node,name,peak] of [['queue','east','search',87],['breaker','node-b','request',96]]) {
    const source=JSON.stringify([node,kind,name])
    const html=pressureView(entry,{kind,node,source})
    assert.ok(html.includes('<strong>'+name+' · '))
    assert.ok(html.includes('Peak '+peak+'%'))
    assert.match(html,/class="usage-row" data-source="[^"]+" aria-pressed="true"/)
    assert.match(html,/Clear selection/)
  }
})

test('missing peak limits leave an aggregate link and a lost selection never changes sources',()=>{
  const entry={id:0,alias:'catalog',data:model(sample(1,42,22))}
  remember(entry)
  const cluster=overview([entry]).clusters[0]
  assert.doesNotMatch(clusterVertex(cluster,0,0,1),/pressure-links/)
  const graph=clusterVertex(cluster,0,0,1,false,'pressure')
  assert.doesNotMatch(graph,/pressure-owner|data-source=/)
  assert.match(graph,/data-pressure="queue" data-node=""/)
  assert.match(pressureView(entry,{kind:'queue',node:'east',source:'no-longer-present'}),/selected source is unavailable/)
})

test('forecasts use each source separately and keep the incident view focused on CPU and availability',async t=>{
  const entry={id:0,alias:'catalog'}
  for (let i=1;i<=4;i++) {
    const s=usageSample(i,i*5,i*4)
    s.Nodes[2].CPUPercent=95
    entry.data=model(s,entry.data?.cluster.raw)
    remember(entry)
  }
  const slot=(node,kind,name)=>entry.pressureSources.findIndex(([id,,k,n])=>id===node && k===kind && name===n)
  const queue=slot('east','rejected','search'), breaker=slot('node-b','trips','request')
  const projection={
    [queue]:{Samples:4,PointsPerHour:18000,SecondsToFull:16},
    [breaker]:{Samples:4,PointsPerHour:14400,SecondsToFull:21}
  }
  t.mock.method(globalThis,'fetch',async (url,options)=>{
    assert.equal(url,'/api/tools/pressure-forecast')
    const {Window}=JSON.parse(options.body)
    assert.deepEqual(Window.Values,{[queue]:[5,10,15,20],[breaker]:[4,8,12,16]})
    assert.equal(Window.Times.length,4)
    return {ok:true,json:async()=>projection}
  })
  await forecastPressure(entry,new AbortController().signal)
  const cluster=overview([entry]).clusters[0]
  assert.equal(cluster.pressure.queue.node,'data-west')
  assert.equal(cluster.pressure.first.queue.node,'data-east')
  assert.equal(cluster.pressure.breaker.name,'parent')
  assert.equal(cluster.pressure.first.breaker.name,'request')
  assert.equal(cluster.topIssue.metric,'cpu')
  assert.equal(cluster.issueCount,1)
  const card=clusterVertex(cluster,0,0,1)
  assert.match(card,/Max CPU.*Max heap.*Max disk.*To limit/s)
  assert.doesNotMatch(card,/Unassigned|Max Queue|Max Breaker/)
  assert.match(clusterVertex(cluster,0,0,1,false,'pressure'),/Max CPU.*Max Queue.*Max Breaker/s)
  assert.match(card,/data-projection data-pressure="queue" data-node="east".*~16s/)
  assert.match(card,/data-projection data-pressure="breaker" data-node="node-b".*~21s/)
  const node=entry.data.entities.get('node:data-east')
  assert.match(pressureLinks(node,true),/data-projection data-pressure="queue".*~16s/)
  assert.doesNotMatch(pressureLinks(node,true),/data-projection data-pressure="breaker"/)
  const source=JSON.stringify(['east','queue','search'])
  assert.match(pressureView(entry,{kind:'queue',node:'east',source}),/Estimated limit in ~16s.*over 4 samples/)
  assert.match(pressureView(entry,{kind:'breaker'}),/request · data-west · Estimated limit in ~21s/)
  entry.data=model(usageSample(5,10,8),entry.data.cluster.raw)
  remember(entry)
  await forecastPressure(entry,new AbortController().signal)
  assert.doesNotMatch(pressureLinks(entry.data.cluster),/data-projection/)
  assert.equal(fetch.mock.callCount(),1)
})

test('usage windows cannot cross outages, replaced nodes, restarts or capacity changes',()=>{
  for (const change of ['outage','restart','limit','overhead','replacement']) {
    const entry={id:0,alias:'catalog'}
    for (let i=1;i<=4;i++) {
      const s=usageSample(i,i*10,i*10)
      if (i===4) {
        if (change==='outage') entry.error='offline'
        if (change==='restart') s.Activity['data-east'].UptimeMS=1
        if (change==='limit') s.Activity['data-east'].ThreadPools.search.QueueSize=50
        if (change==='overhead') s.Activity['data-west'].BreakerMemory.request.Overhead=3
        if (change==='replacement') s.Nodes[2].ID='replacement'
      }
      entry.data=model(s,entry.data?.cluster.raw)
      remember(entry)
    }
    const name=change==='overhead'?'request':'search'
    const {values}=pressureWindowFor(entry)
    const series=values.find(([slot])=>entry.pressureSources[slot][3]===name)?.[1]
    assert.ok(!series || series.slice(0,-1).every(v=>v===null),change)
  }
})

test('quiet nodes keep event counters in the pressure views until a rejection or trip',()=>{
  const first=usageSample(1,5,0)
  const quiet=model(usageSample(2,5,0),first).entities.get('node:data-east')
  assert.doesNotMatch(pressureLinks(quiet,true,'cpu'),/data-pressure="rejected"/)
  assert.match(pressureLinks(quiet,true,'queue'),/data-pressure="rejected"/)
  const next=usageSample(2,10,0)
  next.Activity['data-east'].ThreadPools.search.Rejected=2
  assert.match(pressureLinks(model(next,first).entities.get('node:data-east'),true,'cpu'),/data-pressure="rejected".*class="active"/)
})
