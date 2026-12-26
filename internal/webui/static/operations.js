import {esc,icon,bytes,number,percent,unit} from './ui.js'
import {fitText,cachePercent} from './caches.js'
import {action,group,field,choose,options,grid,check,box,stats,quantity,download} from './workbench.js'

export function operations(ctx) {
  return {calculator,record,hosts}[ctx.id](ctx)
}

const inputs=['Data nodes','Dedicated masters','Primary shards','Replicas per shard','Primary size (GiB)','Documents','Read RPS','Write RPS','RAM / data node (GiB)','Disk / data node (GiB)']
const vectorInputs=['Dimensions','Quantization','HNSW M','Vectors / document','OS reserve (GiB / node)','Primary size']
const encodings=[['0','Float32'],['8','Int8'],['4','Int4'],['1','BBQ']]
const sizeModes=[['0','Excludes vectors'],['1','Includes vectors']]
const fractional=new Set(['Primary size (GiB)','Read RPS','Write RPS','RAM / data node (GiB)','Disk / data node (GiB)'])
const fixed=v=>number(v,2)
const gib=v=>unit(v,' GiB')

function vectorPlan(p,placed) {
  if (!p) return ''
  const fit=(ok,ram)=>placed ? gib(ram)+(ok?' · fits':' · shortfall') : 'Unplaced copies'
  const tone=ok=>placed && (ok?'fits':'shortfall')
  const size=v=>v>=1?fixed(v)+' GiB':bytes(v*1024**3)
  return box('kNN · busiest data node',stats([['Page cache budget',size(p.CachePerNodeGiB)],
    ['Search cache needed',placed?size(p.SearchPerNodeGiB):'—'],['Full cache needed',placed?size(p.FullPerNodeGiB):'—'],
    ['RAM for search',fit(p.SearchFits,p.RAMForSearchGiB),tone(p.SearchFits)],['RAM for all data',fit(p.AllFits,p.RAMForAllGiB),tone(p.AllFits)]])+
    '<p>RAM targets include the OS reserve and a 50% heap capped at 31 GiB. Search uses the graph and encoded vectors. Full cache includes originals and other index data.</p>')+
    stats([['Raw vectors',size(p.RawGiB)],['Quantized vectors',size(p.QuantizedGiB)],['HNSW graph',size(p.GraphGiB)],['Search · all copies',size(p.SearchGiB)],['Full store · all copies',size(p.FullGiB)]])
}

const sharedScope='_all'
const tone=(status,level='shortfall')=>status==='Fits'?'fits':status==='Shortfall'?level:''

function cacheOwners(el,nodes,shared) {
  const fit=(status,shortfall,remaining,level)=>({text:fitText(status,shortfall,remaining),value:shortfall>0?-shortfall:remaining,tone:shortfall>0?level:status==='Fits'?'green':''})
  grid(el('cache-owners'),['Node','Search %','Search fit','Full %','Full fit','Budget','Search files','Full store',shared?'Indices':'Copies','RAM','Heap'],
    nodes.map(n=>[shared?{text:n.Name,key:'node:'+n.Name}:n.Name,
      quantity(n.SearchPercent,cachePercent,n.SearchShortfall>0?'red':''),fit(n.SearchFit,n.SearchShortfall,n.SearchRemainingBytes,'red'),
      quantity(n.FullPercent,cachePercent,n.FullShortfall>0?'yellow':''),fit(n.FullFit,n.FullShortfall,n.FullRemainingBytes,'yellow'),
      ...[n.Budget,n.SearchBytes,n.StoreBytes].map(v=>quantity(v,bytes)),shared?n.Indices?.length:n.Copies,quantity(n.RAM,bytes),quantity(n.Heap,bytes)]),false)
}

function sharedReport(el,p) {
  const nodes=p.Nodes || []
  const report=el('live-report')
  el('live-reserve').value=p.ReserveGiB
  el('live-reserve').parentElement.hidden=false
  report.innerHTML=stats([
    ['Search cache',p.SearchFit,tone(p.SearchFit)],['Full store',p.FullFit,tone(p.FullFit,'warning')],
    ['Vector indices',number(p.Indices)],['Data nodes',number(nodes.length)]
  ])+(p.Warnings || []).map(w=>`<p class="warning">${esc(w)}</p>`).join('')
  if (!nodes.length) {
    if (!p.Warnings?.length) report.insertAdjacentHTML('beforeend','<p>No local vector data reported.</p>')
    return
  }
  report.insertAdjacentHTML('beforeend','<div id="cache-owners"></div>'+
    '<p>Each node shares one budget across its local primary and replica shards. Search uses graph and encoded vector files. Full store includes originals and other fields in those indices.</p>'+
    '<details id="cache-breakdown"><summary>Local files by index</summary><div id="cache-indices"></div></details>')
  cacheOwners(el,nodes,true)
  grid(el('cache-indices'),['Node','Index','Search files','Full store'],nodes.flatMap(n=>(n.Indices || []).map(i=>
    [{text:n.Name,key:'node:'+n.Name},{text:i.Index,key:'index:'+i.Index},quantity(i.SearchBytes,bytes),quantity(i.StoreBytes,bytes)])))
}

function liveReport(el,p,shared) {
  const supported=p.Vectors.filter(v=>v.Supported)
  const multi=new Set(p.Vectors.map(v=>v.Index)).size>1
  const label=v=>multi?v.Index+'/'+v.Path:v.Path
  const selector=el('vector-field')
  selector.innerHTML=options(supported.map(v=>[v.Index+'/'+v.Path,label(v)]),p.Selected)
  selector.parentElement.hidden=!supported.length
  el('live-reserve').value=p.ReserveGiB
  el('live-reserve').parentElement.hidden=false
  el('live-report').innerHTML=stats([
    ['Selected · search',p.SearchFit,tone(p.SearchFit)],['Selected · full',p.FullFit,tone(p.FullFit,'warning')],
    ['Shard owners',number(p.Nodes?.length || 0)],['Vector fields',number(p.Vectors.length)]
  ])
  const body=el('live-report')
  const summary=shared?.Nodes?.length ?
    `<span class="${tone(shared.SearchFit)}">Search · ${esc(shared.SearchFit)}</span><span class="${tone(shared.FullFit,'warning')}">Full · ${esc(shared.FullFit)}</span>`:''
  body.insertAdjacentHTML('beforeend',`<div class="shared-summary"><button class="link" data-action="compare-all">All vector indices ${icon('arrow',14)}</button>${summary}</div>`+
    (p.Vectors.length?'<div id="vector-fields"></div>':'<p>No dense vector fields in this mapping.</p>')+
    '<div id="cache-owners"></div>'+
    (p.Warnings || []).map(w=>`<p class="warning">${esc(w)}</p>`).join(''))
  if (p.Vectors.length) grid(el('vector-fields'),['Field','Dims','Quantization','M','Element','Index type','Primary vectors','Search files · all copies'],
    p.Vectors.map(v=>[label(v),v.Dimensions || '—',v.Quantization,v.M || '—',v.Element,v.Kind,number(v.Vectors),quantity(v.SearchBytes,bytes)]),false)
  if (p.Nodes?.length) cacheOwners(el,p.Nodes,false)
}

async function calculator(ctx) {
  const {content,call,el,on,signal,tell,run}=ctx
  const defaults=await call('defaults')
  let state=await call('session')
  const indexes=ctx.entry.data?.indices || []
  const aliases=indexes.flatMap(i=>(i.raw.Alias || '').split(',').map(a=>a.trim()).filter(a=>a && a!=='-'))
  const names=[...new Set([...indexes.map(i=>i.name),...aliases,state.DefaultIndex,ctx.index].filter(Boolean))].sort()
  content.innerHTML=box('Live cache fit',group(
    choose('plan-index','Index or alias',[[sharedScope,'All vector indices'],['','Manual sizing'],...names])+
    choose('vector-field','Field to model',[])+
    field('live-reserve','OS reserve (GiB / node)','','type="number" min="0" step="any"')+
    action('refresh-index','Refresh estimate'))+'<div id="live-report"></div>')+
    '<div id="projection">'+box('Sizing inputs',group(action('seed','From cluster')+action('restore','Load snapshot')+action('defaults','Defaults'))+
    '<p id="plan-source"></p><div id="parameters"></div>'+check('enable-knn','Plan kNN vector search')+'<div id="knn-parameters"></div>'+
    group(action('compute','Calculate','primary')+action('save','Save snapshot · Ctrl+S')+action('delete','Clear snapshot','danger')))+
    '<div id="plan"></div></div>'
  const index=el('plan-index'),vector=el('vector-field'),reserve=el('live-reserve')
  const refresh=content.querySelector('[data-action="refresh-index"]')
  function resetLive() {
    el('live-report').replaceChildren()
    vector.parentElement.hidden=reserve.parentElement.hidden=true
    vector.replaceChildren()
    reserve.value=''
    refresh.disabled=!index.value
  }
  index.value=''
  resetLive()
  function update() {
    for (const key of ['restore','delete']) content.querySelector(`[data-action="${key}"]`).disabled=!state.Calculator?.Fields
  }
  const read=()=>[...inputs,...vectorInputs].map((_,i)=>{
    if (i<inputs.length || el('enable-knn').checked) return ctx.value('input-'+i)
    return i===inputs.length?'0':el('input-'+i).value || defaults[i]
  })
  function validatedFields() {
    if (el('enable-knn').checked && Number(el('input-'+inputs.length).value)<=0) throw Error('Enter a positive dimension count for kNN.')
    return read()
  }
  async function compute() {
    const Fields=validatedFields()
    el('plan').replaceChildren()
    const {Result:r,Nodes:nodes,Resources:resources}=await call('calculate',{Fields})
    const current=read()
    if (Fields.some((f,i)=>f!==current[i])) return
    if (el('plan-source').textContent===editedLabel) el('plan-source').textContent='Custom sizing inputs'
    const warnings=[...(r.Messages || [])]
    const guidance={
      'high-danger':'Average primary size exceeds 50 GiB. Consider more primaries.',
      'low-danger':'Primaries average under 8 GiB. Consider fewer shards to reduce overhead.',
      'low-warning':'Primaries average under 13 GiB. Check whether fewer shards would fit the workload.'
    }
    if (r.SizeWarning) warnings.push(guidance[r.SizeWarning])
    if (!r.HasExpectedNodes) warnings.push('Check data node count. Each copy of a shard needs a different node.')
    if ((resources || []).some(n=>n.DataGiB>n.DiskCapGiB)) warnings.push('Data exceeds disk capacity on at least one node.')
    el('plan').innerHTML=vectorPlan(r.KNN,r.HasExpectedNodes)+stats([['Total store',bytes(r.ClusterBytes)],['Per primary',gib(r.GBPerPrimaryShard)],['Primaries',r.PrimarySlotsFilled+' / '+Fields[2]],
      ['Replicas',r.ReplicaSlotsFilled+' / '+Number(Fields[2])*Number(Fields[3])],['Reads / copy',fixed(r.ReadPerPiece)],['Writes / shard',fixed(r.WritePerShard)]])+
      box(r.HasExpectedNodes && r.PrimarySlotsFilled?'All copies placed':'Incomplete placement',
        warnings.map(w=>`<p class="warning">${esc(w)}</p>`).join('')+'<div id="allocation"></div>')+
      box('Node capacity & cache fit','<div id="capacity"></div>')+box('Heap budgets (GiB)','<div id="budgets"></div>')
    grid(el('allocation'),['Node','Primaries','Replicas','Read RPS','Write RPS','Docs','Primary size','Stored','Placement'],(nodes || []).map(n=>
      [n.NodeIndex,n.Primaries,n.Replicas,fixed(n.ReadRPS),fixed(n.WriteRPS),number(n.Docs),bytes(n.BytesPrim),bytes(n.BytesAll),
        r.Allocation[n.NodeIndex].map(p=>p.Name).join(', ')]),false)
    grid(el('capacity'),['Node','RAM','Heap cap','Heap / RAM','Page cache','Cache coverage','Data','Disk','Used'],(resources || []).map(n=>
      [n.NodeIndex,gib(n.RAMGiB),gib(n.HeapCapGiB),percent(n.HeapOfRAMPct),gib(n.OSPageCacheGiB),quantity(n.PageCacheCoversHotPct,percent),
        gib(n.DataGiB),gib(n.DiskCapGiB),percent(n.DiskUsePct)]),false)
    grid(el('budgets'),['Node','Field data','Query buffer','Index buffer','Available'],(resources || []).map(n=>
      [n.NodeIndex,fixed(n.FieldDataGiB),fixed(n.QueryBufferGiB),fixed(n.IndexBufferGiB),fixed(n.HeapAvailGiB)]),false)
  }
  async function load(fields,source) {
    el('parameters').innerHTML=inputs.map((label,i)=>field('input-'+i,label,fields[i],`type="number" min="0" step="${fractional.has(label)?'any':'1'}" required`)).join('')
    const enabled=el('enable-knn')
    enabled.checked=Number(fields[inputs.length])>0
    const panel=el('knn-parameters')
    panel.innerHTML=vectorInputs.map((label,n)=>{
      const i=inputs.length+n,id='input-'+i
      if (label==='Quantization') return choose(id,label,encodings,fields[i])
      if (label==='Primary size') return choose(id,label,sizeModes,fields[i])
      const reserve=label.startsWith('OS reserve')
      const value=n===0 && !enabled.checked?'768':fields[i]
      return field(id,label,value,`type="number" min="${reserve?0:1}" step="${reserve?'any':1}" required`)
    }).join('')
    panel.hidden=!enabled.checked
    enabled.onchange=()=>{panel.hidden=!enabled.checked;edited()}
    el('plan-source').textContent=source
    update()
    if (enabled.checked && Number(fields[inputs.indexOf('Documents')])===0) {
      el('plan').replaceChildren()
      return
    }
    await compute()
  }
  const editedLabel='Edited · Calculate to update placement.'
  const edited=()=>{el('plan').replaceChildren();el('plan-source').textContent=editedLabel}
  el('parameters').oninput=el('knn-parameters').oninput=edited
  on('compute',async()=>{
    await compute()
    if (el('plan').firstChild) el('plan').scrollIntoView({block:'start'})
  })
  function setRoute(Index,Field) {
    ctx.selection.shared=Index===sharedScope
    ctx.selection.index=ctx.selection.shared?'':Index
    ctx.selection.vector=Field
    ctx.changed()
  }
  async function manual(fields,source) {
    index.value=''
    resetLive()
    setRoute('','')
    el('projection').hidden=false
    await load(fields,source)
  }
  async function readShared(ReserveGiB,cached) {
    index.value=sharedScope
    resetLive()
    setRoute(sharedScope,'')
    if (el('projection').hidden) {
      el('projection').hidden=false
      await load(defaults,'Built-in defaults')
    }
    index.disabled=refresh.disabled=reserve.disabled=true
    el('live-report').textContent='Reading local vector files…'
    try {
      const p=cached || await call('vector-cache',{ReserveGiB})
      if (!signal.aborted) sharedReport(el,p)
    } catch(e) {
      if (!signal.aborted) el('live-report').textContent='Shared page cache estimate unavailable.'
      throw e
    } finally {
      index.disabled=refresh.disabled=reserve.disabled=false
    }
  }
  on('compare-all',()=>readShared(Number(reserve.value)))
  async function readIndex(Index,Field='',ReserveGiB) {
    if (Index===sharedScope) return readShared(ReserveGiB)
    if (!Index) return manual(defaults,'Built-in defaults')
    index.value=Index
    setRoute(Index,Field)
    index.disabled=vector.disabled=refresh.disabled=reserve.disabled=true
    el('live-report').textContent='Reading mappings and shard statistics…'
    el('projection').hidden=true
    try {
      const p=await call('index-plan',{Index,Field,ReserveGiB})
      if (signal.aborted) return
      let shared=ctx.entry.data?.cluster.raw.VectorCache
      if (shared && shared.ReserveGiB!==p.ReserveGiB) {
        shared=await call('vector-cache',{ReserveGiB:p.ReserveGiB}).catch(()=>null)
        if (signal.aborted) return
      }
      liveReport(el,p,shared)
      setRoute(Index,Field?p.Selected:'')
      el('projection').hidden=false
      const source=p.Selected?'Projection · '+p.Selected+' · one field across all documents':'Index statistics · '+Index
      await load(p.Fields,source)
    } catch(e) {
      if (!signal.aborted && el('projection').hidden) {
        resetLive()
        el('live-report').textContent='Could not load the selected index. Check the mapping, settings and monitoring permissions.'
      }
      throw e
    } finally {
      index.disabled=vector.disabled=refresh.disabled=reserve.disabled=false
    }
  }
  index.onchange=()=>run(()=>readIndex(index.value))
  const refreshIndex=()=>{
    if (!reserve.checkValidity()) throw Error('Enter a valid non-negative reserve value.')
    return readIndex(index.value,vector.value,reserve.value===''?undefined:Number(reserve.value))
  }
  vector.onchange=()=>run(refreshIndex)
  reserve.onchange=()=>run(refreshIndex)
  on('refresh-index',refreshIndex)
  on('restore',()=>manual(state.Calculator.Fields,'Saved snapshot'))
  on('defaults',()=>manual(defaults,'Built-in defaults'))
  on('seed',async()=>{
    if (index.value===sharedScope) return load(await call('seed-plan'),'Cluster statistics')
    if (index.value || state.DefaultIndex) return readIndex(index.value || state.DefaultIndex)
    return manual(await call('seed-plan'),'Cluster statistics')
  })
  const save=async()=>{
    state=await call('save-plan',{Fields:validatedFields()})
    update()
    tell('Calculator snapshot saved for this host.')
    await compute()
  }
  on('save',save)
  document.addEventListener('keydown',e=>{
    if (!el('projection').hidden && (e.ctrlKey || e.metaKey) && e.key.toLowerCase()==='s') {e.preventDefault();run(save)}
  },{signal})
  on('delete',async()=>{
    if (!confirm('Clear the saved calculator snapshot for this host?')) return
    state=await call('clear-plan')
    update()
    tell('Snapshot cleared. Current inputs are unchanged.')
  })
  const saved=state.Calculator?.Fields?.length===inputs.length+vectorInputs.length
  const shared=ctx.entry.data?.cluster.raw.VectorCache
  if (ctx.index) await readIndex(ctx.index,ctx.selection.vector)
  else if (state.DefaultIndex && !saved && !ctx.selection.shared) await readIndex(state.DefaultIndex)
  else {
    await load(saved?state.Calculator.Fields:defaults,saved?'Saved snapshot':'Built-in defaults')
    if (shared || ctx.selection.shared) await readShared(undefined,shared)
  }
}

async function record(ctx) {
  const {content,el,on,call,value,entry}=ctx
  function render(status) {
    const logs=status.Logs || []
    const logActions=logs.length ? choose('log','Log file',logs,status.Active)+action('download','Download last 512 KiB') : '<p>No recordings yet.</p>'
    content.innerHTML=box(status.Active?'Recording · '+esc(status.Active):'Recorder idle',
      group(status.Active ? action('stop','Stop recording','danger')+'<p>'+esc('PID '+status.PID)+'</p>' :
        field('seconds','Sample interval (s)',status.DefaultInterval,'type="number" min="1" max="86400" required')+action('start','Start recording','primary')))+
      box('Recording logs',group(logActions+action('read',icon('refresh',15)+' Refresh')))
  }
  on('start',async()=>{
    if (!el('seconds').checkValidity()) throw Error('Enter a sample interval between 1 and 86400 seconds.')
    if (!confirm('Start background recording for '+entry.label+' on the server? Recording continues after closing the dashboard.')) return
    render(await call('start',{Seconds:Number(value('seconds'))}))
  })
  on('stop',async()=>{
    if (confirm('Stop the active escope recording?')) render(await call('stop',{Confirm:true}))
  })
  on('download',async()=>{
    const Log=value('log')
    const text=await call('log',{Log})
    if (text) download(Log,text)
    else ctx.tell('Waiting for the first sample…')
  })
  const refresh=async()=>render(await call('recording'))
  on('read',refresh)
  await refresh()
}

async function hosts(ctx) {
  const {content,el,value,on,call,tell}=ctx
  let cfg
  function render(next) {
    cfg=next
    content.innerHTML=(ctx.entry.id!=null?group(action('ping','Test current connection')+'<p id="ping-result"></p>'):'')+box('Saved connections',`${cfg.CanReload?'':'<p>Limited to the startup connection.</p>'}
      <div class="host-list">${cfg.Hosts.map((h,i)=>`<div class="host-row"><div><b>${esc(h.DisplayName || h.Alias)}</b>${h.DisplayName?` · ${esc(h.Alias)}`:''} ${h.Alias===cfg.Active?'<small class="active-label">Active</small>':''}
      <p>${esc(h.Host || 'Invalid host')} · ${h.Secure?'User '+esc(h.Username):'No authentication'}</p></div>
      ${h.Alias===cfg.Active?'':action('switch-'+i,'Set active')}${action('edit-'+i,'Edit')}${action('delete-'+i,'Delete','danger')}</div>`).join('') || '<p>No saved connections.</p>'}</div>`+
      group((cfg.CanReload?action('apply','Reload graph'):'')+action('clear','Clear hosts','danger')))+
      box('Add or replace a connection',`<form autocomplete="off">${group(field('alias','Alias','','required placeholder="production"')+
      field('display-name','Display name','','placeholder="Optional"')+field('url','Elasticsearch URL','','required type="url" placeholder="https://cluster.example:9200"')+check('secure','Authentication'))}
      <div id="credentials" hidden>${group(field('username','Username')+field('password','Password','','type="password" autocomplete="new-password"'))}</div>
      ${group('<button class="control primary">Test and save host</button>')}</form>`)+
      box('Connection timeout',group(field('timeout','Seconds',cfg.Timeout,'type="number" min="1" max="3600" required')+action('timeout','Save timeout')))
    const toggle=()=>{
      el('credentials').hidden=!el('secure').checked
      el('password').required=el('username').required=el('secure').checked
    }
    el('secure').onchange=toggle
    cfg.Hosts.forEach((h,i)=>{
      on('switch-'+i,()=>change('active-host',{Alias:h.Alias}))
      on('edit-'+i,()=>{
        el('alias').value=h.Alias
        el('display-name').value=h.DisplayName || ''
        el('url').value=h.Host
        el('secure').checked=h.Secure
        el('username').value=h.Username
        el('password').value=''
        toggle()
        el('url').focus()
      })
      on('delete-'+i,()=>{
        if(confirm('Delete connection '+h.Alias+'?')) return change('delete-host',{Alias:h.Alias,Confirm:true})
      })
    })
    content.querySelector('form').onsubmit=e=>{
      e.preventDefault()
      ctx.run(async()=>{
        const Alias=value('alias'),Host=value('url'),Secure=el('secure').checked
        const url=new URL(Host)
        if (!Alias || !['http:','https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash) throw Error('Enter an alias and HTTP or HTTPS URL without credentials or query parameters.')
        const Confirm=cfg.Hosts.some(h=>h.Alias===Alias)
        if (Confirm && !confirm('Replace the saved connection for '+Alias+'?')) return
        await change('save-host',{Alias,DisplayName:value('display-name'),Host,Secure,Username:Secure?value('username'):'',Password:Secure?el('password').value:'',Confirm})
      })
    }
  }
  async function change(name,q) {
    render(await call(name,q))
    tell(cfg.CanReload && name!=='timeout'?'Saved. Reload the graph to apply changes.':'Connection settings saved.')
  }
  on('ping',async()=>{
    el('ping-result').textContent='Testing…'
    try {
      await call('ping')
      el('ping-result').textContent=ctx.entry.label+' · Connection successful'
    } catch(e) {el('ping-result').textContent='';throw e}
  })
  on('clear',()=>{
    if (confirm('Remove all saved connections? Calculator snapshots and default indices will be preserved.')) return change('clear-hosts',{Confirm:true})
  })
  on('timeout',()=>{
    if (!el('timeout').checkValidity()) throw Error('Enter a valid timeout value in seconds.')
    return change('timeout',{Seconds:Number(value('timeout'))})
  })
  on('apply',async()=>{
    await call('apply-hosts',{Confirm:true})
    location.reload()
  })
  render(await call('hosts'))
}
