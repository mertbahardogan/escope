import test, {after,afterEach,before} from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {setImmediate as settle} from 'node:timers/promises'
import {JSDOM,VirtualConsole} from 'jsdom'
import {snapshot} from './fixture.mjs'
import {model} from './static/model.js'
import {openTools,closeTools,updateTools} from './static/tools.js'

const errors=[], requests=[]
const virtualConsole=new VirtualConsole()
virtualConsole.on('jsdomError',err=>errors.push(err.cause || err))
const {window}=new JSDOM(readFileSync(new URL('static/index.html',import.meta.url),'utf8'),{
  url:'http://localhost/#interval=0',virtualConsole
})
const {document,location,history,localStorage,AbortController}=window
Object.assign(globalThis,{window,document,location,history,localStorage,AbortController,
  matchMedia:()=>({matches:false}),requestAnimationFrame:fn=>fn(),ResizeObserver:class {observe(){}},
  confirm:()=>true})
window.scrollTo=()=>{}
window.HTMLDialogElement.prototype.showModal=function(){this.open=true}
window.HTMLDialogElement.prototype.close=function(){this.open=false;this.dispatchEvent(new window.Event("close"))}
Object.defineProperties(document.getElementById('viewport'),{clientWidth:{value:1100},clientHeight:{value:850}})
window.HTMLElement.prototype.scrollIntoView=()=>{}
before(async()=>{
  await import('./static/app.js')
  await settle()
})
afterEach(()=>{
  closeTools()
  routes.clear()
  requests.length=0
  offline=false
  assert.deepEqual(errors,[])
})
after(()=>window.close())

const get=selector=>{
  const node=document.querySelector(selector)
  assert.ok(node,'Missing '+selector+' at '+location.hash+' '+document.querySelector('#message').textContent)
  return node
}
const text=selector=>get(selector).textContent
async function click(selector) {
  get(selector).click()
  await settle()
}
async function change(selector,value,type='change') {
  const node=get(selector)
  node.value=value
  node.dispatchEvent(new window.Event(type,{bubbles:true}))
  await settle()
}
const action=name=>click(`#workbench [data-action="${name}"]`)
const input=(selector,value)=>change(selector,value,'input')
const alias='catalog',label='Catalog <East>',nodeID='node-a',nodeName='data-east'
const task={ID:'node-a:5',Kind:'Search',Summary:'Match · title',Indices:['orders'],RunningMS:300,Pattern:'shape',Fingerprint:'exact'}
const queries={Total:1,Rows:[task]}
const threads={nodes:[nodeID],interval:'500ms',rows:[
  {nodeID,node:nodeName,session:'s',value:95,mode:'cpu',name:'search[T#1]',label:'Search',frame:'IndexSearcher.search'}
]}
let at=Date.now(),offline=false
function sample(id=0) {
  at+=5000
  const s=snapshot(id,at)
  s.Nodes[2].CPUPercent=id?15:95
  s.JVM={Nodes:[{Node:nodeName,NodeID:nodeID,CPU:s.Nodes[2].CPUPercent,Heap:65,GCPercent:12,GCTimeMS:600,ElapsedMS:5000,Collections:2}]}
  s.Indices[0].Alias='live'
  return s
}
const routes=new Map()
globalThis.fetch=async(path,options={})=>{
  const url=new URL(path,location.href)
  const endpoint=url.pathname.split('/').at(-1)
  const body=options.body?JSON.parse(options.body):{}
  requests.push({endpoint,body,options})
  const json=value=>({ok:true,headers:new Headers({'X-Escope-Catalog':'test'}),json:async()=>structuredClone(value)})
  if (routes.has(endpoint)) return routes.get(endpoint)(body,json)
  switch (endpoint) {
    case 'clusters': return json([{alias,displayName:label},{alias:'logs'}])
    case '0': case '1':
      if (offline && endpoint==='0') return {ok:false,text:async()=>'Connection lost'}
      return json(sample(+endpoint))
    case 'hot-threads': return json(threads)
    case 'tasks': return json({At:at,Nodes:{[nodeID]:{Tasks:[task],Queries:queries}}})
    default: throw Error('Unexpected request '+path)
  }
}

test('fleet render, drilldown, paused refresh and recovery keep cluster data isolated',async()=>{
  assert.equal(document.querySelectorAll('.cluster-name').length,2)
  assert.ok(text('.cluster-name').includes(label))
  assert.equal(document.querySelector('.cluster-name east'),null)
  await change('#health-filter select','yellow')
  assert.equal(document.querySelectorAll('.cluster-name').length,1)
  await change('#health-filter select','')
  await click('.cluster-vertex[data-cluster="0"] .cpu-node')
  assert.match(text('#details'),/data-east/)
  assert.match(location.hash,/cluster=catalog/)
  assert.match(text('#node-threads'),/Search/)
  await click('#refresh')
  await click('#node-threads .history-toggle')
  assert.match(text('#node-threads .thread-history'),/2 samples/)
  await click('#node-threads .history-toggle')
  await click('.jvm-preview')
  assert.match(text('#chart-dialog'),/GC pressure/)
  get('#dialog').close()
  await settle()
  offline=true
  await click('#refresh')
  assert.match(text('#message'),/last sample/i)
  offline=false
  await click('#refresh')
  assert.doesNotMatch(text('#message'),/last sample/i)
  assert.ok(requests.some(r=>r.options.headers?.['X-Escope-Catalog']==='test'))
})

test('topology filters, chart controls and table navigation update the URL',async()=>{
  history.replaceState(null,'','#cluster=catalog&interval=0')
  window.dispatchEvent(new window.PopStateEvent('popstate'))
  await settle()
  await click('#filter')
  await click('#filters [data-layer="indices"]')
  assert.match(location.hash,/indices/)
  await click('#reset')
  await click('#filter')
  await input('#query','orders')
  await click('#results [data-key="index:orders"]')
  assert.match(text('#details'),/orders/)
  await click('#in')
  assert.ok(get('#viewport').classList.contains('zoomed'))
  await click('#out')
  await click('#fit')
  await click('#expand')
  assert.ok(document.body.classList.contains('expanded'))
  await click('#expand')
  await click('nav [data-view="metrics"]')
  for (const tab of ['nodes','indices','shards','caches']) {
    await click(`.tabs [data-table="${tab}"]`)
    await input('#table-query',tab==='nodes'?'east':'')
    if (tab!=='caches') await click('#table [data-sort]')
    assert.ok(get('#table').querySelector('tbody tr'))
  }
  await click('nav [data-view="issues"]')
  await input('#issue-query','no matches')
  assert.match(text('#explorer'),/No issues match/)
  await click('[data-reset-issues]')
  await click('.brand')
  assert.equal(document.querySelectorAll('.cluster-name').length,2)
  history.replaceState(null,'','#cluster=logs&interval=0&view=metrics')
  window.dispatchEvent(new window.PopStateEvent('popstate'))
  await settle()
  assert.match(text('#table'),/test-1/)
})

function workspace() {
  const s=sample(1)
  s.SegmentRows=[{Index:'orders',SegmentCount:40,SizeBytes:400,StoreBytes:800}]
  s.Thresholds.HighSegmentThreshold=30
  s.SystemIndices={orders:true}
  const history=[at-5000,at].map(at=>({at,jvm:[[95,80,22,1,220,1400]],queries:[queries],cacheValues:[52]}))
  return {id:0,alias,label,catalog:'test',data:model(s),history,historyNodes:[[nodeID,nodeName]],period:0}
}
async function tool(id,entry=workspace(),index='') {
  openTools(id,entry,index,async()=>sample(0))
  await settle()
  assert.equal(text('.tool-status'),'')
  return entry
}
function reply(endpoint,value) {
  routes.set(endpoint,(_,json)=>json(value))
}
const latest=endpoint=>requests.findLast(r=>r.endpoint===endpoint)?.body
const mapping=[
  {Path:'title',Type:'text',Analyzer:'folded',SearchAnalyzer:'expanded',Index:'true'},
  {Path:'sku',Type:'keyword',Normalizer:'lowercase'},
  {Path:'embedding',Type:'dense_vector'}
]

test('diagnostics distinguish active replicas from unassigned copies and expose per-node history',async()=>{
  await tool('checks')
  assert.match(text('#report'),/yellow/)
  await action('once')
  assert.match(text('#report'),/green/)
  await action('monitor')
  assert.match(text('#trends'),/Monitoring/)
  await action('monitor')
  assert.match(text('#trends'),/Check complete/)
  await tool('distribution')
  await click('#dist-sys-toggle')
  await change('#copies','Replica')
  assert.match(text('#matrix tbody'),/orders/)
  assert.equal(text('#matrix tbody td:nth-child(3)'),'1')
  await action('reload')
  assert.equal(text('#matrix tbody td:nth-child(3)'),'0')
  await tool('segments')
  assert.match(text('#segment-table'),/High count/)
  await tool('system')
  assert.match(text('#sys-shards'),/UNASSIGNED/)
  await tool('history')
  await change('#history-series','jvm')
  await change('#history-node',nodeID)
  assert.match(text('#timeline'),/data-east/)
  assert.match(text('#readings'),/Active searches/)
  await change('#history-series','cachePeak')
  assert.match(text('#readings'),/52%/)
  await change('#history-range','5')
  updateTools()
  assert.equal(get('#history-range').value,'5')
})

test('index selection, escaped schema values, field counts and terms use the selected index',async()=>{
  reply('session',{})
  reply('mapping',mapping)
  reply('settings',[{Key:'index.analysis.analyzer.folded.type',Value:'custom'}])
  routes.set('set-index',({Index},json)=>json({DefaultIndex:Index}))
  await tool('schema')
  assert.match(text('#schema-table'),/embedding/)
  await action('analyzers')
  assert.doesNotMatch(text('#schema-table'),/embedding/)
  await action('settings')
  assert.match(text('#schema-table'),/index.analysis.analyzer.folded/)
  await input('#index-name','live')
  await action('set-default')
  assert.match(text('#selected-index'),/live/)
  await action('clear-default')
  assert.ok(get('[data-action="clear-default"]').disabled)
  reply('exists',7)
  reply('cardinality',3)
  await tool('fields')
  await action('exists')
  assert.match(text('.tool-status'),/field path/)
  await action('load-fields')
  assert.equal(get('#paths').children.length,3)
  await input('#path','variants.sku')
  await input('#term-value','blu')
  await click('#nested')
  await action('exists')
  assert.deepEqual(latest('exists'),{Cluster:0,Index:'orders',Field:'variants.sku',Nested:true,Value:'blu'})
  assert.match(text('#answer'),/Matching documents7/)
  await action('cardinality')
  assert.equal(latest('cardinality').Value,'')
  assert.match(text('#answer'),/Distinct values3/)
  reply('vectors',[{field:'title',term:'<unsafe>',term_freq:5},{field:'title',term:'other',term_freq:2}])
  await tool('vectors')
  await input('#document','42')
  await input('#fields','title, body')
  await input('#term','<unsafe>')
  await action('vectors')
  assert.deepEqual(latest('vectors').Fields,['title','body'])
  assert.match(text('#vector-table'),/<unsafe>/)
  assert.doesNotMatch(text('#vector-table'),/other/)
  assert.equal(document.querySelector('#vector-table unsafe'),null)
})

test('analysis resolves index and search analyzers and ignores an older mapping response',async()=>{
  reply('session',{})
  reply('settings',[])
  reply('analyze',{tokens:[{token:'notebook',type:'word',position:0,start_offset:0,end_offset:6}]})
  const pending=Promise.withResolvers()
  routes.set('mapping',async({Index},json)=>json(Index==='stale'?await pending.promise:mapping))
  await tool('analyze',workspace(),'stale')
  await input('#index-name','orders')
  pending.resolve([{Path:'stale',Type:'text'}])
  await settle()
  assert.equal(get('#mapped-field').options.length,2)
  assert.match(text('#resolved'),/folded/)
  await change('#usage','search')
  await input('#text','Laptop')
  await action('analyze')
  assert.equal(latest('analyze').Analyzer,'expanded')
  assert.match(text('#answer'),/notebook/)
  await change('#mapped-field','sku')
  await action('analyze')
  assert.equal(latest('analyze').Mode,'normalizer')
  await change('#mode','tokenizer')
  await click('#index-analysis')
  await input('#analyzer','whitespace')
  await action('analyze')
  assert.deepEqual(latest('analyze'),{Cluster:0,Index:'',Mode:'tokenizer',Analyzer:'whitespace',Text:'Laptop'})
})

test('disk analysis asks for confirmation and marks partial results',async t=>{
  reply('session',{})
  reply('disk-usage',{Shards:{failed:1,total:2,successful:1},Indices:{
    orders:{store_size_in_bytes:100,all_fields:{total_in_bytes:80},fields:{title:{total_in_bytes:60}}}
  }})
  await tool('disk')
  const confirm=t.mock.method(globalThis,'confirm',()=>false)
  const previous=latest('disk-usage')
  await action('disk-usage')
  assert.equal(latest('disk-usage'),previous)
  confirm.mock.mockImplementation(()=>true)
  await action('disk-usage')
  assert.equal(latest('disk-usage').Confirm,true)
  assert.match(text('.tool-status'),/Partial results/)
  assert.match(text('#usage-0'),/title/)
})

test('calculator blocks invalid dimensions, preserves saved fields and handles expired plans',async()=>{
  const defaults=['3','0','3','2','90','100','50','50','64','2000','0','8','16','1','2','0']
  reply('defaults',defaults)
  reply('session',{})
  reply('calculate',{Result:{HasExpectedNodes:true,PrimarySlotsFilled:3,ReplicaSlotsFilled:6,ClusterBytes:1000,Allocation:[]},Nodes:[],Resources:[]})
  routes.set('save-plan',({Fields},json)=>json({Calculator:{Fields}}))
  reply('clear-plan',{})
  await tool('calculator')
  assert.match(text('#plan'),/All copies placed/)
  await click('#enable-knn')
  await input('#input-10','0')
  await action('save')
  assert.match(text('.tool-status'),/positive dimension/)
  await input('#input-10','768')
  await action('save')
  assert.equal(latest('save-plan').Fields[10],'768')
  await action('defaults')
  assert.equal(get('#enable-knn').checked,false)
  await action('restore')
  assert.equal(get('#enable-knn').checked,true)
  await action('delete')
  assert.ok(get('[data-action="restore"]').disabled)
  routes.set('calculate',()=>({ok:false,text:async()=>'Session expired'}))
  await action('compute')
  assert.match(text('.tool-status.failure'),/Session expired/)
  assert.equal(text('#plan'),'')
})

test('connection editing never pre-fills passwords or sends hidden credentials',async()=>{
  const host={Alias:alias,Host:'https://example.org',DisplayName:label,Secure:true,Username:'reader'}
  const cfg={CanReload:true,Hosts:[host],Timeout:10,Active:alias}
  reply('hosts',cfg)
  reply('save-host',cfg)
  reply('ping',{})
  await tool('hosts')
  await action('ping')
  assert.match(text('#ping-result'),/successful/)
  await action('edit-0')
  assert.equal(get('#password').value,'')
  assert.equal(get('#username').value,'reader')
  await input('#password','test-only')
  await input('#url','https://user:password@example.org')
  await click('#workbench form button')
  assert.match(text('.tool-status'),/without credentials/)
  assert.equal(latest('save-host'),undefined)
  await input('#url',host.Host)
  await click('#secure')
  await click('#workbench form button')
  assert.deepEqual(latest('save-host'),{Cluster:0,...host,Secure:false,Password:'',Username:'',Confirm:true})
  assert.match(text('.tool-status'),/Reload the graph/)
})

test('recording requires confirmation and reports the active log after a start',async t=>{
  const idle={DefaultInterval:10,Logs:[]}
  const name='escope_test.log'
  reply('recording',idle)
  reply('start',{Active:name,Logs:[name],PID:42})
  reply('stop',{...idle,Logs:[name]})
  await tool('record')
  const confirm=t.mock.method(globalThis,'confirm',()=>false)
  await action('start')
  assert.equal(latest('start'),undefined)
  confirm.mock.mockImplementation(()=>true)
  await input('#seconds','3')
  await action('start')
  assert.equal(latest('start').Seconds,3)
  assert.equal(get('#log').value,name)
  assert.match(text('.tool-content'),/PID 42/)
  await action('stop')
  assert.equal(latest('stop').Confirm,true)
  assert.match(text('.tool-content'),/Recorder idle/)
})

test('recurring report switches grouping without accepting stale results',async()=>{
  const pending=Promise.withResolvers()
  const report={HighSamples:2,CapturedSamples:2,MinCPU:80,Rows:[]}
  routes.set('recurring-queries',async({GroupBy},json)=>json(GroupBy==='exact'?await pending.promise:{...report,GroupBy}))
  await tool('recurring-queries')
  await change('#query-group','pattern')
  assert.match(text('#recurring-list'),/0 recurring patterns/)
  pending.resolve({...report,GroupBy:'exact'})
  await settle()
  assert.match(text('#recurring-list'),/0 recurring patterns/)
  await click('[data-all-cpu]')
  assert.equal(latest('recurring-queries').MinCPU,0)
  assert.equal(latest('recurring-queries').QueryHistory.length,2)
  routes.set('recurring-queries',()=>({ok:false}))
  await change('#query-cpu','95')
  assert.match(text('#recurring-list'),/history unavailable/)
})

test('recurring validation error clears after manual fix and Include all CPU levels',async()=>{
  reply('recurring-queries',{HighSamples:2,CapturedSamples:2,MinCPU:50,Rows:[]})
  await tool('recurring-queries')
  await change('#query-cpu','101')
  assert.match(text('.tool-status'),/between 0 and 100/)
  await change('#query-cpu','50')
  assert.equal(text('.tool-status'),'')
  await change('#query-cpu','101')
  assert.match(text('.tool-status'),/between 0 and 100/)
  await click('[data-all-cpu]')
  assert.equal(text('.tool-status'),'')
})

test('docvalues viewer preserves apostrophes and escaped characters verbatim',async()=>{
  const query=JSON.stringify({size:5,_source:false,docvalue_fields:["owner's_name","path\\to\"key"]},null,2)
  reply('session',{DefaultIndex:'orders'})
  reply('docvalues',{
    index:'orders',
    endpoint:'http://127.0.0.1:19200',
    source_enabled:false,
    total_hits:1,
    available_fields:[{path:"owner's_name",type:'keyword',doc_values:true}],
    selected_fields:["owner's_name"],
    documents:[{id:'1',fields:{"owner's_name":['alice']}}],
    query
  })
  openTools('docvalues',workspace(),'',async()=>sample(0))
  await settle()
  assert.equal(get('.dv-code').textContent,query)
  assert.match(text('[data-copy-curl]'),/^Copy cURL$/)
})

test('distribution distinguishes failed allocation requests from empty successful results',async()=>{
  const failed=snapshot(1,at)
  failed.Health.Status='red'
  failed.Health.UnassignedShards=2
  failed.Shards=[]
  failed.Unavailable=['shard allocation']
  openTools('distribution',{alias:'failed',id:0,label:'Failed',data:model(failed)})
  await settle()
  assert.match(text('#dist-stats'),/Unavailable/)
  assert.match(text('#dist-stats'),/Unknown/)
  assert.match(text('#dist-stats'),/Unassigned \(cluster-wide\)/)
  assert.doesNotMatch(text('#dist-stats'),/100%/)

  const empty=snapshot(1,at)
  empty.Health.Status='green'
  empty.Health.UnassignedShards=0
  empty.Shards=[]
  empty.Unavailable=[]
  openTools('distribution',{alias:'empty',id:0,label:'Empty',data:model(empty)})
  await settle()
  assert.match(text('#dist-stats'),/Min \/ max/)
  assert.match(text('#dist-stats'),/—/)
  assert.doesNotMatch(text('#dist-stats'),/100%/)
  assert.match(text('#dist-stats'),/Unplaced copies/)
})
