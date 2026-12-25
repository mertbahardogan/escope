import test from 'node:test'
import assert from 'node:assert/strict'
import {queryWindow,recurrenceList} from './static/recurring.js'
import {spikeQueries} from './static/tasks.js'
import {historyLimit} from './static/model.js'

test('cluster query windows keep CPU and query captures on the same node and poll',()=>{
  const entry={historyNodes:[['a','east'],['b','west']],history:[
    {at:50},{at:100,jvm:[[80],[79]],queries:[{Total:2},{Total:1}]},
    {at:200,jvm:[null,[95]]},{at:300,jvm:[[40],[10]]}
  ]}
  const high=queryWindow(entry,80)
  assert.deepEqual(high,[
    {At:100,Nodes:[{NodeID:'a',Node:'east',CPU:80,Queries:{Total:2}}]},
    {At:200,Nodes:[{NodeID:'b',Node:'west',CPU:95,Queries:undefined}]},
    {At:300,Nodes:[]}
  ])
  assert.equal(queryWindow(entry,0)[0].Nodes.length,2)
  const history=Array.from({length:historyLimit+5},(_,i)=>({at:i+1,jvm:[[82]]}))
  assert.equal(queryWindow(entry,80,history)[0].At,6)
})

test('rankings show observed targets, coverage and the exact node and sample to open',()=>{
  const row={Fingerprint:'abc123',Summary:'Range <amount>',Samples:2,Requests:3,PeakCPU:93,LongestMS:900,LastAt:200,
    Nodes:['east','west'],Indices:['orders-v1'],Targets:['orders-*'],Sightings:[
      {At:200,NodeID:'b',Node:'west',CPU:93,Indices:['orders-v1'],LongestMS:800},
      {At:100,NodeID:'a',Node:'east',CPU:81,Targets:['orders-*'],LongestMS:900}
    ]}
  const report={From:100,To:400,Samples:4,MinCPU:80,HighSamples:4,CapturedSamples:3,MissingCaptures:1,Rows:[row]}
  const list=recurrenceList(report,[{At:100,Nodes:[{}]},{At:200,Nodes:[{}]}],'west','abc123')
  assert.match(list,/Partial coverage/)
  assert.match(list,/Range &lt;amount&gt;.*orders-v1 · Requested orders-\*.*2 \/ 3<\/b> high CPU samples.*3 requests · 2 nodes/s)
  assert.match(list,/data-query-at="200" data-query-node="b".*data-query-at="100" data-query-node="a"/s)
  assert.doesNotMatch(list,/<amount>/)
  assert.match(recurrenceList(report,[],'missing'),/No matching queries/)
  assert.match(recurrenceList({...report,Rows:[],HighSamples:0},[]),/No node reached/)
  const pinned=spikeQueries({queries:{Total:2,Rows:[{ID:'a:1',Summary:'Other'},{...row,ID:'a:2'}]},recurring:new Map([[row.Fingerprint,row]]),fingerprint:row.Fingerprint})
  assert.match(pinned,/selected-query.*data-match="abc123".*2 high CPU samples · 3 requests · 2 nodes.*Other/s)
})

test('patterns can be filtered by exact variant and opened at a matching spike',()=>{
  const hit={At:300,NodeID:'a',Node:'east',CPU:87,Indices:['orders'],Variants:['exact1','exact2']}
  const row={Fingerprint:'shape',Summary:'Match · title',Variants:hit.Variants,Nodes:['east'],Samples:2,Requests:3,PeakCPU:87,LastAt:300,Sightings:[hit]}
  const report={GroupBy:'pattern',MinCPU:80,HighSamples:3,CapturedSamples:3,MissingPatterns:1,Rows:[row]}
  const list=recurrenceList(report,[],'exact2','shape')
  assert.match(list,/1 recurring pattern.*1 search observation without pattern data.*2 variants · Pattern #shape.*data-match="shape".*#exact1 · #exact2/s)
  const rows=['other','exact1','exact2'].map(fp=>({Fingerprint:fp,Pattern:fp==='other'?'other':'shape',Summary:fp}))
  const pinned=spikeQueries({queries:{Total:3,Rows:rows},pattern:true,recurring:new Map([['shape',row]]),fingerprint:'shape'})
  assert.equal(pinned.match(/selected-query/g).length,2)
  assert.match(pinned,/exact1.*data-match="shape".*exact2.*other/s)
})

test('older captures distinguish missing pattern identifiers from an empty result',()=>{
  const report={GroupBy:'pattern',MinCPU:80,HighSamples:2,CapturedSamples:0,MissingPatterns:3,
    TruncatedCaptures:1,Unidentified:2,Rows:[]}
  const legacy=recurrenceList(report,[])
  assert.match(legacy,/Partial coverage · 1 capped node capture · 3 search observations without pattern data · 2 search observations without a fingerprint/)
  assert.match(legacy,/Choose Exact query or collect new samples/)
  assert.doesNotMatch(legacy,/No query repeated/)
  assert.match(recurrenceList({...report,CapturedSamples:1},[]),/Waiting for two samples/)
  assert.match(recurrenceList({...report,CapturedSamples:2},[]),/No query repeated/)
})

test('pattern results escape cluster data in both row text and links to samples',()=>{
  const hit={At:300,NodeID:'a" data-fake="x',Node:'<east>',CPU:90,Targets:['<logs-*>'],Variants:['<variant>']}
  const row={Fingerprint:'pattern"',Summary:'<match>',Variants:hit.Variants,Nodes:[hit.Node],Indices:['<logs>'],
    Samples:2,Requests:2,PeakCPU:90,LastAt:300,Sightings:[hit]}
  const report={GroupBy:'pattern',MinCPU:0,HighSamples:2,CapturedSamples:2,Rows:[row]}
  const html=recurrenceList(report,[],'',row.Fingerprint)
  assert.doesNotMatch(html,/<(?:east|logs|match|variant)|" data-fake="/)
  assert.match(html,/data-pattern="pattern&quot;"/)
  assert.match(html,/data-query-node="a&quot; data-fake=&quot;x"/)
  assert.match(html,/&lt;east&gt;.*Requested &lt;logs-\*&gt;.*#&lt;variant&gt;/s)
})
