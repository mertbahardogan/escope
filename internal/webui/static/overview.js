import {badge, bytes, esc, icon, number, percent, time, unit} from './ui.js'
import {cachePercent,cacheETA} from './caches.js'
import {charts} from './metrics.js'
import {issuePreview,issueTarget} from './issues.js'
import {healthLabels, healthPriority, clusterStatus, issueOrder,metricTone,metricLimit,visibleIssues} from './model.js'

export const allClusters = 'all'
const simultaneousClusters = 3

export async function sampleClusters(entries, read, signal) {
  const queue = entries.values()
  async function worker() {
    for (const entry of queue) {
      if (signal.aborted) return
      await read(entry)
    }
  }
  await Promise.all(Array.from({length:Math.min(simultaneousClusters,entries.length)}, worker))
}

export function statusOf(entry,includeCache=false) {
  if (entry.error) return 'offline'
  if (!entry.data) return 'pending'
  return clusterStatus(entry.data,includeCache)
}

export function aggregate(points, at) {
  const result = {at,cpu:null,cpuAvg:null,cachePeak:null,cpuHigh:points.some(p=>p.cpuHigh)}
  const limits=points[0]?.thresholds
  if (limits && points.every(p=>['cpu','heap','memory','disk'].every(k=>metricLimit(k,p.thresholds)===metricLimit(k,limits)))) result.thresholds=limits
  let cpuTotal = 0, cpuCount = 0
  for (const p of points) {
    for (const key of ['heap','disk','gcPressure']) {
      const peak=key+'Peak'
      if (Number.isFinite(p[peak]) && (result[peak]==null || p[peak]>result[peak])) {
        result[peak]=p[peak]
        result[key+'Node']=p[key+'Node']
        result[key+'Cluster']=p.clusterName
      }
    }
    if (Number.isFinite(p.cachePeak) && (result.cachePeak==null || p.cachePeak>result.cachePeak)) {
      result.cachePeak=p.cachePeak
      result.cacheNode=p.cacheNode
      result.cacheCluster=p.cacheCluster
    }
    if (p.cpu != null && (result.cpu == null || p.cpu > result.cpu)) {
      result.cpu=p.cpu
      result.cpuNode=p.cpuNode
      result.cpuCluster=p.clusterName
    }
    if (p.cpuAvg != null && p.cpuCount) {
      cpuTotal += p.cpuAvg * p.cpuCount
      cpuCount += p.cpuCount
    }
  }
  if (cpuCount) result.cpuAvg = cpuTotal / cpuCount
  for (const key of ['heap','memory','disk','search','indexing']) {
    const values = points.map(p => p[key]).filter(v => v != null)
    const total = values.reduce((sum, n) => sum+n,0)
    const rate = key === 'search' || key === 'indexing'
    result[key] = values.length ? total / (rate ? 1 : values.length) : null
  }
  return result
}

export function overview(entries,includeCache=false) {
  const counts = Object.fromEntries(healthPriority.map(k => [k,0]))
  const issues = [], reporting = []
  const clusters = entries.map(entry => {
    const {alias,id,data,error,label=alias} = entry
    const status = statusOf(entry,includeCache)
    counts[status]++
    const active = data && !error
    const warnings = active ? [...data.issues] : []
    if (active) reporting.push(data)
    if (error) warnings.push({label:'Cluster unavailable',detail:error})
    const findings=warnings.map(issue=>({...issue,alias,clusterLabel:label,id,tone:error?'offline':issue.critical?'red':'yellow'}))
    for (const issue of findings) issues.push(issue)
    const operational=visibleIssues({issues:findings})
    const topIssue=operational[0]
    const cacheNodes=active?data.nodes.filter(n=>n.cacheAlert):[]
    return {alias,label,id,status,topIssue,pressure:active?data.cluster.pressure:null,health:active?data.cluster.raw.Health:null,forecast:active?data.cluster.forecast:null,cacheNodes:cacheNodes.length,searchShort:cacheNodes.some(n=>n.cacheAlert.critical),
      hotNodes:active?data.nodes.filter(n=>n.hot).length:0,issueCount:includeCache?findings.length:operational.length, nodes:active ? data.cluster.raw.Health.NumberOfNodes : null,
      name:active ? data.cluster.raw.Health.ClusterName : '', uuid:active ? (data.cluster.raw.ClusterUUID || '') : '', stats:active ? data.cluster.raw.Stats : null, point:active ? data.point : null}
  })
  issues.sort(issueOrder)
  const nodes = clusters.reduce((sum,c) => sum + c.nodes,0)
  const indices = reporting.reduce((sum,m) => sum + (m.cluster.raw.Stats?.TotalIndices ?? m.indices.length),0)
  const shards = reporting.reduce((sum,m) => sum + m.cluster.raw.Health.ActiveShards,0)
  return {clusters, counts, issues, includeCache, nodes, indices, shards, reporting:reporting.length,cleared:reporting.reduce((sum,d)=>sum+(d.cleared || 0),0)}
}

export function overviewPanel(m,filter='') {
  const total = m.clusters.length
  const issues=visibleIssues(m,m.includeCache)
  const groups = Object.entries(m.counts).filter(([key,count]) => count || ['green','yellow','red'].includes(key))
  const row = (key,label,value) => `<div class="row"><span>${icon(key,16)}${label}</span><b>${number(value)}</b></div>`
  const top=issues[0]
  const priorityCard=top?`<section class="block top-priority ${top.tone}"><div class="section-title"><h3>Top priority</h3>${badge(top.tone,healthLabels[top.tone])}</div>
    <p><b>${esc(top.label)}</b>${top.detail?' · '+esc(top.detail):''}</p>
    <button class="control" ${issueTarget(top)}>Jump to cause ${icon('arrow',14)}</button></section>`:''
  return `<section class="summary">
    <div class="heading"><h2>Cluster health</h2><span class="cluster-total">${total} connections</span></div>
    <div class="distribution">${groups.map(([k,n]) => `<i class="${k}" style="flex:${n}" title="${n} ${healthLabels[k]}" ${n ? '' : 'hidden'}></i>`).join('')}</div>
    <div class="breakdown">${groups.map(([k,n]) => `<button class="${k}" data-status-filter="${k}" aria-pressed="${filter===k}" ${(!n && filter!==k) || k==='pending'?'disabled':''}><b>${n}</b>${healthLabels[k]}</button>`).join('')}</div>
  </section>${priorityCard}
  <section class="block"><div class="section-title"><h3>Active issues <span class="count">${issues.length}</span></h3>
    <button class="link" data-view="issues">View all ${icon('arrow',14)}</button></div>
    ${issuePreview(issues,m.counts.pending)}
  </section>
  <section class="block"><div class="section-title"><h3>Resources</h3><small>${m.reporting} of ${total} reporting</small></div>
    ${row('node','Nodes',m.nodes)}${row('index','Indices',m.indices)}${row('shard','Active shards',m.shards)}
  </section>
  <div class="panel-footer"><button class="control" data-view="metrics">${icon('metrics',16)} Compare clusters ${icon('arrow',16)}</button></div>`
}

function peakCell(c,key) {
  const node=c.point?.[key+'Node'], value=c.point?.[key+'Peak']
  const tone=metricTone(key,value,c.point?.thresholds)
  return node?`<td><button class="measure ${tone}" title="${esc(node)}" data-resource="node:${esc(node)}" data-metric="${key}">${percent(value)} ${icon('arrow',14)}</button></td>`:'<td>—</td>'
}

export function comparison(m,points) {
  const rows = [...m.clusters].sort((a,b) => healthPriority.indexOf(a.status)-healthPriority.indexOf(b.status))
  return `<h1>Compare clusters</h1><div class="charts">${m.reporting && points.length ? charts(points,'overview') : ''}</div>
    <div class="table-wrap key-table"><table><thead><tr>${['Connection','Health','Issues','Top finding','Nodes','Max CPU','Avg CPU','Max heap','Max GC pressure','Max disk','Unassigned','Pending','Search /s','Index /s','Heap','Memory','Disk','Store size','Max vector cache','Peak cache node','First to 100%','Cluster name','Updated'].map(label => `<th>${label}</th>`).join('')}</tr></thead>
    <tbody>${rows.map(c => `<tr data-cluster="${c.id}"><td><button>${esc(c.label)}</button></td>
      <td>${badge(c.status,healthLabels[c.status])}</td><td>${c.issueCount}</td>
      <td>${c.topIssue?`<button class="table-finding ${c.topIssue.tone}" ${issueTarget(c.topIssue)}>${esc(c.topIssue.brief || c.topIssue.label)} ${icon('arrow',14)}</button>`:'—'}</td>
      <td>${number(c.nodes)}</td>
      <td class="${c.point?.cpuHigh?'cpu-high':''}" title="${esc(c.point?.cpuNode)}">${percent(c.point?.cpu)}</td>
      <td>${percent(c.point?.cpuAvg)}</td>
      ${['heap','gcPressure','disk'].map(key=>peakCell(c,key)).join('')}
      <td class="measure ${c.health?.UnassignedShards?c.health.Status:''}">${number(c.health?.UnassignedShards)}</td>
      <td class="measure ${c.health?.NumberOfPendingTasks?'yellow':''}">${number(c.health?.NumberOfPendingTasks)}</td>
      <td>${unit(c.point?.search,'')}</td><td>${unit(c.point?.indexing,'')}</td>
      ${['heap','memory','disk'].map(k => `<td class="measure ${metricTone(k,c.point?.[k],c.point?.thresholds)}">${percent(c.point?.[k])}</td>`).join('')}
      <td>${bytes(c.stats?.UsedDiskBytes)}</td>
      <td class="${c.point?.cachePeak>100?'cache-high':''}">${esc(cachePercent(c.point?.cachePeak))}</td>
      <td>${c.point?.cacheNode?`<button data-resource="node:${esc(c.point.cacheNode)}" data-panel="cache">${esc(c.point.cacheNode)} ${icon('arrow',14)}</button>`:'—'}</td>
      <td>${c.forecast?`<button class="cache-prediction ${c.forecast.SecondsToFull?'':'over-budget'}" data-resource="node:${esc(c.forecast.name)}" data-chart="cachePeak">${esc(c.forecast.name)} · ${esc(cacheETA(c.forecast))} ${icon('arrow',14)}</button>`:'—'}</td>
      <td>${esc(c.name || '—')}</td><td>${c.point ? time(c.point.at) : '—'}</td></tr>`).join('')}</tbody></table></div>`
}
