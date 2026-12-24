import {bytes,number,esc,percent,unit} from './ui.js'

const bytesPerKiB=1024
const caches=[['Query','QueryCache'],['Request','RequestCache'],['Field data','FieldData']]
const valid=n=>Number.isFinite(n) && n>=0
const pageCacheNote='Elasticsearch does not report OS page cache residency or evictions.'
const throughput=n=>valid(n)?bytes(n)+'/s':'—'

const secondsPerMinute=60, secondsPerHour=3600, secondsPerDay=86400, daysPerYear=365
export const cacheLimit=100

export function cacheETA(p) {
  const seconds=p.SecondsToFull
  if (!seconds) return 'Full now'
  if (seconds<secondsPerMinute) return '~'+Math.max(1,Math.round(seconds))+'s'
  if (seconds<secondsPerHour) return '~'+Math.round(seconds/secondsPerMinute)+'m'
  if (seconds<secondsPerDay) return '~'+number(seconds/secondsPerHour,1)+'h'
  if (seconds<daysPerYear*secondsPerDay) return '~'+number(seconds/secondsPerDay,1)+'d'
  return '>1y'
}

export function forecastDetail(p) {
  if (!p.SecondsToFull) return 'Vector search has reached the page cache budget.'
  const rate=Number(p.PointsPerHour.toPrecision(3))
  const when=p.SecondsToFull<daysPerYear*secondsPerDay ? ' ('+new Date(p.at+p.SecondsToFull*1000).toLocaleString()+')' : ''
  return `Estimated 100% in ${cacheETA(p)}${when} · +${rate} percentage points/hour over ${p.Samples} readings`
}

export function cacheAlert(n) {
  const critical=n?.SearchShortfall>0
  if (!critical && !(n?.FullShortfall>0)) return
  const deficit=critical?n.SearchShortfall:n.FullShortfall
  const workload=critical?'Vector search':'Full vector index store'
  return {
    critical,caption:(critical?'Cache':'Full')+' −'+bytes(deficit,0),
    label:workload+' exceeds page cache budget',
    detail:`${workload} needs ${bytes(deficit)} more than the ${bytes(n.Budget)} budget for ${number(n.Indices?.length)} local vector ${n.Indices?.length===1?'index':'indices'}.`,
    advice:critical?'Review the largest vector indices on this node. Consider redistributing shards, quantizing vectors or adding RAM.':
      'The full store includes originals and non-vector fields. Check the search estimate before sizing for frequent rescoring.'
  }
}

const smallestPercent=0.01
export const cachePercent=v=>!valid(v)?'—':v>0 && v<smallestPercent?'<0.01%':number(v,2)+'%'
export const fitText=(status,shortfall,remaining)=>shortfall>0?bytes(shortfall)+' short':valid(remaining)?bytes(remaining)+' left':status

export function cacheData(now,previous,seconds) {
  if (!now) return null
  if (valid(previous?.UptimeMS) && valid(now.UptimeMS) && now.UptimeMS<previous.UptimeMS) previous=null
  function rate(value,before) {
    return valid(before) && valid(value) && value>=before && seconds>0 ? (value-before)/seconds : null
  }
  const read=rate(now.ReadKB,previous?.ReadKB)
  const outsideHeap=now.RAMBytes>0 && now.HeapMaxBytes>0 ? Math.max(0,now.RAMBytes-now.HeapMaxBytes) : null
  const stores=caches.filter(([,key])=>now[key]).map(([name,key])=>{
    const {Bytes,Hits,Misses,Evictions}=now[key]
    const hitRate=valid(Hits) && valid(Misses) && Hits+Misses>0 ? Hits*100/(Hits+Misses) : null
    return {name,bytes:Bytes,hits:Hits,misses:Misses,hitRate,evictions:Evictions,rate:rate(Evictions,previous?.[key]?.Evictions)}
  })
  return {outsideHeap,readBytes:read==null?null:read*bytesPerKiB,readOps:rate(now.ReadOps,previous?.ReadOps),stores}
}

export function vectorRows(v,row) {
  if (!(v?.Count>0 || v?.FileBytes>0)) return ''
  return row('Dense vectors',number(v.Count))+row('Vector files',bytes(v.FileBytes))+
    [['HNSW graph',v.GraphBytes],['Vector data',v.DataBytes],['Scalar quantized',v.QuantizedBytes],['Binary quantized',v.BinaryBytes]]
      .filter(([,value])=>value>0).map(([label,value])=>row(label,bytes(value))).join('')
}

export function sharedCache(node,block,row) {
  const n=node.vectorCache
  return n ? block('Shared page cache',
    (node.forecast?row('Time to 100%',cacheETA(node.forecast)):'')+
    row('Budget',bytes(n.Budget))+row('Search files',bytes(n.SearchBytes)+' · '+cachePercent(n.SearchPercent))+row('Search fit',fitText(n.SearchFit,n.SearchShortfall,n.SearchRemainingBytes))+
    row('Full store',bytes(n.StoreBytes)+' · '+cachePercent(n.FullPercent))+row('Full fit',fitText(n.FullFit,n.FullShortfall,n.FullRemainingBytes))+
    (n.Indices?.length?`<div class="cache-store"><h4>Search files by index</h4>${n.Indices.map(i=>row(i.Index,bytes(i.SearchBytes))).join('')}</div>`:''),
    '<button class="link" data-table="caches">Compare nodes</button>') : ''
}

export function nodeCaches(node,block,row) {
  const c=node.cache, a=node.activity
  if (!c) return ''
  const memory=node.groups.includes('data') ? block('Page cache & vectors',
    row('RAM limit',bytes(a.RAMBytes))+row('RAM minus max heap',bytes(c.outsideHeap))+
    row('OS free RAM',bytes(a.FreeBytes))+vectorRows(a.Vectors,row)+
    row('Disk reads',throughput(c.readBytes))+row('Read operations',unit(c.readOps,' /s'))+
    `<p class="cache-note">${pageCacheNote}</p>`) : ''
  const stores=c.stores.length ? block('Elasticsearch caches',c.stores.map(s=>
    `<div class="cache-store"><h4>${s.name} · ${bytes(s.bytes)}</h4>`+
    (s.hits!=null?row('Hit rate',percent(s.hitRate)):'')+
    row('Evictions',number(s.evictions))+row('Evictions /s',number(s.rate,2))+'</div>').join(''),
    '<button class="link" data-table="caches">Compare nodes</button>') : ''
  return memory+stores
}

function comparison(title,note,headers,rows) {
  return `<section class="cache-section"><h2>${title}</h2><p>${note}</p>
    <div class="table-wrap"><table><thead><tr>${headers.map(h=>`<th>${h}</th>`).join('')}</tr></thead>
    <tbody>${rows.map(([item,...cells])=>`<tr data-key="${esc(item.key)}"><td><button>${esc(item.name)}</button></td>${cells.map(v=>`<td class="${v?.tone || ''}">${esc(v?.text ?? v)}</td>`).join('')}</tr>`).join('')}</tbody></table></div></section>`
}

export function cacheTables(m,query) {
  const matches=n=>n.name.toLowerCase().includes(query.toLowerCase())
  const nodes=m.nodes.filter(n=>n.groups.includes('data') && matches(n))
  const vectors=m.indices.filter(i=>i.counters?.Vectors?.Count>0 && (!query || [...i.nodes].some(matches)))
  if (!nodes.length) return '<p>No matching data nodes</p>'
  const report=m.cluster.raw.VectorCache
  const fit=(status,shortfall,remaining,tone)=>({text:fitText(status,shortfall,remaining),tone:shortfall>0?tone:''})
  const owners=nodes.filter(n=>n.vectorCache)
  const combined=owners.length?comparison('Shared page cache · all vector indices',
    `Each budget excludes maximum JVM heap and ${number(report.ReserveGiB,2)} GiB of reserve. ${esc((report.Warnings || []).join(' '))}`,
    ['Data node','Indices','Budget','Search files','Search %','Time to 100%','Search fit','Full store','Full %','Full fit'],owners.map(node=>{
      const n=node.vectorCache
      return [node,number(n.Indices?.length),bytes(n.Budget),bytes(n.SearchBytes),cachePercent(n.SearchPercent),
        node.forecast?{text:cacheETA(node.forecast),tone:node.forecast.SecondsToFull?'store-short':'search-short'}:'—',fit(n.SearchFit,n.SearchShortfall,n.SearchRemainingBytes,'search-short'),
        bytes(n.StoreBytes),cachePercent(n.FullPercent),fit(n.FullFit,n.FullShortfall,n.FullRemainingBytes,'store-short')]
    })):''
  const memory=comparison('Page cache & vectors',pageCacheNote+' RAM outside the heap is shared with native memory and other processes.',
    ['Data node','RAM minus max heap','Vector files','HNSW graph','OS free RAM','Disk reads','Read ops /s'],
    nodes.map(n=>[n,bytes(n.cache?.outsideHeap),bytes(n.activity?.Vectors?.FileBytes),
      bytes(n.activity?.Vectors?.GraphBytes),bytes(n.activity?.FreeBytes),throughput(n.cache?.readBytes),number(n.cache?.readOps,2)]))
  const files=vectors.length?comparison('Vector files by index','File sizes include all shard copies. Only a portion may be resident in memory.',
    ['Index','Dense vectors','Vector files','HNSW graph','Vector data','Scalar quantized','Binary quantized'],
    vectors.map(i=>{
      const v=i.counters.Vectors
      return [i,number(v.Count),bytes(v.FileBytes),bytes(v.GraphBytes),bytes(v.DataBytes),bytes(v.QuantizedBytes),bytes(v.BinaryBytes)]
    })):''
  const rows=nodes.flatMap(n=>(n.cache?.stores || []).map(s=>
    [n,s.name,number(s.evictions),number(s.rate,2),bytes(s.bytes),percent(s.hitRate),number(s.hits),number(s.misses)]))
  const stores=rows.length?comparison('Elasticsearch caches','Hit rate and evictions are cumulative. Per-second rates use the last two readings.',
    ['Data node','Cache','Evictions','Evictions /s','Memory','Hit rate','Hits','Misses'],rows):''
  return combined+memory+files+stores
}
