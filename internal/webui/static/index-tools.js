import {esc,number,bytes,percent} from './ui.js'
import {action,field,group,check,choose,grid,options,box,stats,quantity} from './workbench.js'

const split=text=>text.split(',').map(s=>s.trim()).filter(Boolean)
const suggestions=(id,items)=>`<datalist id="${id}">${options(items)}</datalist>`
const requireValue=(ctx,id,label)=>{
  const value=ctx.value(id)
  if (!value) throw Error('Enter '+label+'.')
  return value
}

export async function indexTools(ctx) {
  const {entry,content,on,index,el,tell,call}=ctx
  const state=await call('session')
  const indices=entry.data?.indices || []
  const names=indices.map(i=>i.name)
  const aliases=indices.flatMap(i=>split(i.raw.Alias || '')).filter(a=>a!=='-')
  const current=index || state.DefaultIndex || names.find(n=>!n.startsWith('.')) || names[0] || ''
  const targets=[...new Set([...names,...aliases])]
  content.innerHTML=box('',group(field('index-name','Index or alias',current,'list="index-names" autocomplete="off"')+
    suggestions('index-names',targets),action('set-default','Set default')+action('clear-default','Clear default'))+
    '<p id="selected-index"></p>')+'<div id="query-tool"></div><div id="answer"></div>'
  const update=state=>{
    el('selected-index').textContent='Default index · '+(state.DefaultIndex || 'None')
    content.querySelector('[data-action="clear-default"]').disabled=!state.DefaultIndex
  }
  update(state)
  ctx.target=()=>requireValue(ctx,'index-name','an index or alias')
  on('set-default',async()=>{
    update(await call('set-index',{Index:ctx.target()}))
    tell('Default index saved for this host.')
  })
  on('clear-default',async()=>{
    update(await call('set-index',{Index:''}))
    tell('Default index cleared.')
  })
  el('index-name').oninput=()=>el('answer').replaceChildren()
  el('index-name').onfocus=e=>e.target.select()
  const saveIndex=()=>{
    ctx.selection.index=ctx.value('index-name')
    ctx.changed()
  }
  el('index-name').addEventListener('change',saveIndex)
  el('index-name').addEventListener('input',()=>{
    if (targets.includes(ctx.value('index-name'))) saveIndex()
  })
  saveIndex()
  if (ctx.id==='analyze') return analyze(ctx)
  if (ctx.id==='disk') return diskUsage(ctx)
  if (ctx.id==='schema') return schema(ctx)
  if (ctx.id==='fields') return fields(ctx)
  if (ctx.id==='vectors') return vectors(ctx)
}

async function schema(ctx) {
  const {el,call,on,target,run}=ctx
  const views={mapping:'Mappings',settings:'Settings',analyzers:'Analyzers'}
  let current=Object.hasOwn(views,ctx.selection.schema)?ctx.selection.schema:'mapping'
  el('query-tool').innerHTML=group(Object.entries(views).map(([id,title])=>action(id,title)).join(''))
  async function read(view) {
    const Index=target()
    current=view
    ctx.selection.schema=view
    ctx.selection.index=Index
    ctx.changed()
    el('query-tool').querySelectorAll('button').forEach(b=>b.classList.toggle('primary',b.dataset.action===current))
    el('answer').replaceChildren()
    const rows=await call(view==='settings'?'settings':'mapping',{Index}) || []
    if (Index!==ctx.value('index-name')) return
    el('answer').innerHTML=box(views[view]+' · '+esc(Index),'<div id="schema-table"></div>')
    if (view==='settings') {
      grid(el('schema-table'),['Setting','Value','Index'],rows.map(r=>[r.Key,r.Value,r.SourceIndex || Index]))
    } else {
      const selected=rows.filter(r=>view==='mapping' || [r.Analyzer,r.SearchAnalyzer,r.Normalizer].some(v=>v && v!=='-'))
      grid(el('schema-table'),['Field','Type','Analyzer','Search analyzer','Normalizer','Indexed','Stored','Index'],
        selected.sort((a,b)=>a.Path.localeCompare(b.Path)).map(r=>[r.Path,r.Type,r.Analyzer,r.SearchAnalyzer,r.Normalizer,r.Index,r.Store,r.SourceIndex || Index]))
    }
  }
  for (const view of Object.keys(views)) on(view,()=>read(view))
  el('index-name').onkeydown=e=>{if(e.key==='Enter') run(()=>read(current))}
  el('index-name').addEventListener('input',()=>{
    if (el('index-name').list && Array.from(el('index-name').list.options).some(o=>o.value===ctx.value('index-name'))) run(()=>read(current))
  })
  if (ctx.value('index-name')) await read(current)
}

function fields(ctx) {
  const {el,value,on,call,target}=ctx
  el('query-tool').innerHTML=box('Field queries',group(field('path','Field path','','list="paths" placeholder="status"')+
    suggestions('paths',[])+field('term-value','Exact value (optional)','','placeholder="Any value"')+
    check('nested','Nested'))+group(action('exists','Count documents','primary')+action('cardinality','Cardinality')+
    action('load-fields','Load fields')))
  on('load-fields',async()=>{
    const rows=await call('mapping',{Index:target()}) || []
    el('paths').innerHTML=options(rows.map(r=>r.Path))
    if (rows.length) el('path').value=rows[0].Path
    ctx.tell(`${rows.length} field suggestions loaded.`)
  })
  for (const op of ['exists','cardinality']) on(op,async()=>{
    const Index=target(), Field=requireValue(ctx,'path','a field path'), Nested=el('nested').checked
    const Value=op==='exists'?value('term-value'):''
    el('answer').replaceChildren()
    const count=await call(op,{Index,Field,Nested,Value})
    el('answer').innerHTML=stats([[op==='exists'?'Matching documents':'Distinct values',number(count)],['Index',Index],
      [Nested?'Nested field':'Field',Field],['Value',Value || 'Any']])
  })
}

function vectors(ctx) {
  const {el,value,on,call,target}=ctx
  el('query-tool').innerHTML=box('Document terms',group(field('document','Document ID','')+
    field('fields','Fields (comma-separated)','','placeholder="All fields"')+field('term','Term (optional)','','placeholder="Any term"'))+
    group(action('vectors','Load term vectors','primary')))
  on('vectors',async()=>{
    const Document=requireValue(ctx,'document','a document ID')
    const Fields=split(value('fields')), term=value('term')
    el('answer').replaceChildren()
    const terms=await call('vectors',{Index:target(),Document,Fields}) || []
    const matches=terms.filter(t=>!term || t.term===term).sort((a,b)=>a.field.localeCompare(b.field) || b.term_freq-a.term_freq)
    el('answer').innerHTML=stats([['Terms',number(matches.length)],['Fields',new Set(matches.map(t=>t.field)).size],
      ['Highest frequency',matches.reduce((max,t)=>Math.max(max,t.term_freq),0)]])+'<div id="vector-table"></div>'
    grid(el('vector-table'),['Field','Term','Frequency'],matches.map(t=>[t.field,t.term,t.term_freq]))
  })
}

const stringTypes=new Set(['text','match_only_text','search_as_you_type','keyword'])
const configured=name=>!!name && name!=='-'
export function mappedAnalysis(row,search=false) {
  if (search && configured(row.SearchAnalyzer)) return {Mode:'analyzer',Analyzer:row.SearchAnalyzer,label:row.SearchAnalyzer}
  if (configured(row.Normalizer)) return {Mode:'normalizer',Analyzer:row.Normalizer,label:row.Normalizer+' (normalizer)'}
  const label=configured(row.Analyzer) ? row.Analyzer : row.Type==='keyword'?'keyword':'Index default'
  return {Mode:'field',Analyzer:row.Path,label}
}

function analyze(ctx) {
  const {el,on,call,value,target,tell,signal}=ctx
  const modes=[['field','From mapping'],['analyzer','Analyzer'],['tokenizer','Tokenizer'],['normalizer','Normalizer']]
  const builtins={analyzer:['standard','whitespace','keyword','simple','english'],tokenizer:['standard','whitespace','keyword','letter','lowercase'],normalizer:['lowercase']}
  let custom=[],settingsIndex='',rows=[],loaded='',loading=false,generation=0
  el('query-tool').innerHTML=box('Token stream',
    group(choose('mode','Source',modes)+choose('mapped-field','Mapped field',[])+
      choose('usage','Use',[['index','Index time'],['search','Search time']])+action('discover','Reload mapping')+
      field('analyzer','Name','standard','list="analyzers"')+suggestions('analyzers',[])+
      check('index-analysis','Use selected index'))+
    '<p id="resolved"></p>'+
    `<label>Text<textarea id="text" rows="4" placeholder="Enter text to analyze"></textarea></label>`+
    group(action('analyze','Analyze text','primary')))
  const selected=()=>rows[el('mapped-field').selectedIndex]
  async function discoverNames() {
    const Index=value('index-name'),mode=value('mode')
    if (mode==='field') return
    const choices=builtins[mode]
    if (custom.some(parts=>parts[3]===value('analyzer'))) el('analyzer').value=choices[0]
    el('analyzers').innerHTML=options(choices)
    if (!Index || !el('index-analysis').checked) return
    const token=generation
    if (settingsIndex!==Index) {
      let settings
      try {settings=await call('settings',{Index})}
      catch {return}
      if (signal.aborted || token!==generation || mode!==value('mode') || !el('index-analysis').checked) return
      settingsIndex=Index
      custom=(settings || []).map(r=>r.Key.split('.')).filter(parts=>parts[0]==='index' && parts[1]==='analysis')
    }
    const names=custom.filter(parts=>parts[2]===mode).map(parts=>parts[3])
    el('analyzers').innerHTML=options([...new Set([...names,...choices])])
    if (names.length && choices.includes(value('analyzer'))) el('analyzer').value=names[0]
  }
  const discover=ctx.content.querySelector('[data-action="discover"]')
  function update() {
    el('answer').replaceChildren()
    const auto=value('mode')==='field',row=selected()
    discover.hidden=!auto
    for (const key of ['analyzer','index-analysis']) el(key).parentElement.hidden=auto
    el('mapped-field').parentElement.hidden=!auto
    el('usage').parentElement.hidden=!auto || !configured(row?.SearchAnalyzer)
    el('resolved').hidden=!auto
    if (!auto) return
    if (!row) {
      el('resolved').textContent=loaded?'No text or keyword fields found. Choose an analyzer or tokenizer.':'Choose an index to load its mapping.'
      return
    }
    const resolved=mappedAnalysis(row,value('usage')==='search')
    el('resolved').innerHTML=`${resolved.Mode==='normalizer'?'Normalizer':'Analyzer'} · <b>${esc(resolved.label)}</b> · ${esc(row.Path)} (${esc(row.Type)})`
  }
  function clear() {
    generation++
    rows=[]
    settingsIndex=''
    loaded=''
    loading=false
    el('mapped-field').replaceChildren()
    update()
  }
  async function read() {
    const Index=value('index-name')
    if (value('mode')!=='field') return discoverNames()
    if (!Index) return
    clear()
    const token=generation
    loading=true
    el('resolved').textContent='Reading field mappings…'
    try {
      const mapping=await call('mapping',{Index}) || []
      if (signal.aborted || token!==generation) return
      loaded=Index
      rows=mapping.filter(f=>stringTypes.has(f.Type) && f.Index!=='false')
        .sort((a,b)=>Number(a.Type==='keyword')-Number(b.Type==='keyword') || a.Path.localeCompare(b.Path))
      const multi=new Set(mapping.map(r=>r.SourceIndex)).size>1
      el('mapped-field').innerHTML=options(rows.map(f=>[f.Path,`${f.Path} · ${f.Type}${multi?' · '+f.SourceIndex:''}`]))
      update()
    } catch(e) {
      if (signal.aborted || token!==generation || !el('resolved')) return
      el('resolved').textContent='Mapping unavailable. Check the index and permissions, or choose an analyzer or tokenizer.'
    } finally {
      if (token===generation) loading=false
    }
  }
  el('mode').onchange=()=>{
    tell('')
    update()
    if (value('mode')==='field') {if (!loaded) read()}
    else {
      el('index-analysis').checked=!!value('index-name')
      el('analyzer').value=builtins[value('mode')][0]
      discoverNames()
    }
  }
  el('index-analysis').onchange=()=>{
    el('analyzer').value=builtins[value('mode')][0]
    discoverNames()
  }
  el('analyzer').onfocus=e=>e.target.select()
  el('mapped-field').onchange=()=>{el('usage').value='index';update()}
  el('usage').onchange=update
  el('index-name').oninput=e=>{
    clear()
    if (Array.from(e.target.list.options).some(o=>o.value===value('index-name'))) read()
  }
  el('index-name').onchange=()=>{if (!loaded && !loading) read()}
  el('index-name').onkeydown=e=>{if (e.key==='Enter') read()}
  on('discover',read)
  on('analyze',async()=>{
    const Text=el('text').value
    if (!Text) throw Error('Enter text to analyze.')
    let Index='',Mode=value('mode'),Analyzer=value('analyzer')
    if (Mode==='field') {
      const row=selected()
      if (!row || loaded!==target()) throw Error('Choose a mapped field or use a manual analyzer.')
      Index=row.SourceIndex || loaded
      const resolved=mappedAnalysis(row,value('usage')==='search')
      Mode=resolved.Mode
      Analyzer=resolved.Analyzer
    } else if (el('index-analysis').checked) Index=target()
    if (!Analyzer) throw Error('Enter an analyzer or tokenizer name.')
    el('answer').replaceChildren()
    const token=generation
    const {tokens}=await call('analyze',{Index,Text,Analyzer,Mode})
    if (signal.aborted || token!==generation) return
    grid(el('answer'),['Token','Type','Position','Start offset','End offset'],(tokens || []).map(t=>[t.token,t.type,t.position,t.start_offset,t.end_offset]))
    el('answer').scrollIntoView({block:'nearest'})
  })
  update()
  read()
}

const categories=[
  ['Inverted index',f=>f.inverted_index?.total_in_bytes],
  ['Stored fields',f=>f.stored_fields_in_bytes],
  ['Doc values',f=>f.doc_values_in_bytes],
  ['Points',f=>f.points_in_bytes],
  ['Norms',f=>f.norms_in_bytes],
  ['Term vectors',f=>f.term_vectors_in_bytes],
  ['kNN vectors',f=>f.knn_vectors_in_bytes],
  ['Doc values skipper',f=>f.doc_values_skipper_in_bytes],
  ['Bloom filter',f=>f.bloom_filter_in_bytes]
]

function diskUsage(ctx) {
  const {on,call,el,target,tell}=ctx
  el('query-tool').innerHTML=box('Estimated disk usage by field',
    '<p class="warning">This can flush the index and use substantial CPU and disk I/O.</p>'+
    group(action('disk-usage','Analyze disk usage','primary')))
  on('disk-usage',async()=>{
    const Index=target()
    if (!confirm(`Run expensive disk analysis on “${Index}”? This can affect cluster performance.`)) return
    el('answer').replaceChildren()
    tell('Analyzing disk usage…')
    const {Indices,Shards}=await call('disk-usage',{Index,Confirm:true})
    tell('')
    if (Index!==ctx.value('index-name')) return
    if (Shards.failed) tell(`Partial results · ${Shards.failed} of ${Shards.total} shards failed.`,true)
    const entries=Object.entries(Indices).sort(([a],[b])=>a.localeCompare(b))
    if (!entries.length) return tell('No disk usage results were returned.',true)
    el('answer').innerHTML=entries.map(([name,index],i)=>box(esc(name),stats([
      ['Store size',bytes(index.store_size_in_bytes)],['Estimated fields',bytes(index.all_fields.total_in_bytes)],
      ['Fields',number(Object.keys(index.fields || {}).length)],['Successful shards',Shards.successful+' / '+Shards.total]
    ])+`<div id="usage-${i}"></div>`)).join('')
    entries.forEach(([,index],i)=>{
      const total=index.all_fields.total_in_bytes
      const rows=Object.entries(index.fields || {}).sort(([,a],[,b])=>b.total_in_bytes-a.total_in_bytes)
      const used=categories.filter(([,get])=>rows.some(([,f])=>get(f)>0))
      grid(el('usage-'+i),['Field','Total','Share',...used.map(([key])=>key)],rows.map(([name,f])=>{
        const share=total?f.total_in_bytes/total:0
        return [name,quantity(f.total_in_bytes,bytes),{text:percent(share*100),value:share,share},
          ...used.map(([,get])=>quantity(get(f) || 0,bytes))]
      }))
    })
    el('answer').scrollIntoView({block:'start'})
  })
}
