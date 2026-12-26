import {esc,icon,number,percent,badge,select} from './ui.js'
import {healthLabels,issueTone,visibleIssues} from './model.js'
import {pressureTarget} from './pressure.js'

export const capacityFilter='cache'
export const issueSeverities=['red','yellow','offline',capacityFilter]
const maxPreview=4
const targetName=i=>i.target?.kind==='cluster' && i.clusterLabel ? '' : i.target?.name
const resourceName=i=>[i.clusterLabel,targetName(i)].filter(Boolean).join(' · ')
const marker=tone=>icon(tone==='offline'?'offline':tone==='red'?'critical':'issues',16)
const fresh=i=>i.fresh?'<small class="new-issue">New</small>':''
export const issueCount=n=>number(n)+(n===1?' issue':' issues')

export function issueTarget(i) {
  if (i.target?.kind==='cluster') {
    const tab=i.panel || 'overview'
    return i.id!=null?`data-cluster="${i.id}" data-inspect="${tab}"`:`data-table="${tab}"`
  }
  const key=esc(i.target?.key || 'cluster')
  const target=i.id!=null?`data-cluster="${i.id}" data-resource="${key}"`:`data-key="${key}"`
  const metric=i.metric?` data-metric="${i.metric}"`:''
  if (i.pressure) return target+' '+pressureTarget(i.pressure,i.target.raw.ID,i.target.pressure[i.pressure]?.name)
  return target+metric+(i.panel?' data-panel="cache"':'')+(i.forecast?' data-chart="cachePeak"':'')
}

export function meter(value,limit,tone='') {
  if (!Number.isFinite(value)) return ''
  const tick=Number.isFinite(limit)?`<i style="left:${Math.min(limit,100)}%"></i>`:''
  return `<span class="reading-track ${tone}" aria-hidden="true"><span style="width:${Math.min(100,Math.max(0,value))}%"></span>${tick}</span>`
}

function grouped(issues) {
  const groups=new Map()
  for (const i of issues) {
    const key=JSON.stringify([issueTone(i),i.label,i.limit,i.advice])
    if (!groups.has(key)) groups.set(key,[])
    groups.get(key).push(i)
  }
  return [...groups.values()]
}

function issueRow(i,compact) {
  const tone=issueTone(i)
  const action=i.forecast || i.pressure?'View history':i.panel?'View cache':i.thread || i.metric==='cpu'?'Hot threads':i.target?.kind==='index'?'Inspect index':i.target?.kind==='node'?'Inspect node':'Open cluster'
  const reading=i.metric && !i.signal?`<span class="issue-reading">${meter(i.value,i.limit,tone)}<b>${percent(i.value)}</b></span>`:`<span class="issue-evidence">${esc(i.detail)}</span>`
  return `<button class="issue-row ${tone}" ${issueTarget(i)} title="${esc([i.label,i.detail,action].filter(Boolean).join(' · '))}">
    <span class="issue-identity">${icon(i.target?.kind || 'cluster',16)}<span>${esc(resourceName(i))}</span>${fresh(i)}</span>
    ${reading}<span class="issue-open">${compact?'':action}${icon('right',16)}</span></button>`
}

function groupBlock(group,compact,hidden=0) {
  const i=group[0],tone=issueTone(i)
  const limit=i.limit!=null?`<small>Limit ${percent(i.limit)}</small>`:''
  const suggestion=i.advice || (i.label==='Cluster unavailable'?'Check cluster connectivity, firewall rules, and monitoring credentials in Connections.':'')
  return `<section class="issue-group ${tone}"><div class="issue-group-head">
    ${compact?marker(tone):badge(tone,healthLabels[tone])}
    <h3>${esc(i.label)}${hidden?' · +'+number(hidden)+' more':''}</h3>${limit}</div>
    ${!compact && suggestion?`<div class="issue-suggestion"><b>Suggestion</b><span>${esc(suggestion)}</span></div>`:''}
    ${group.map(item=>issueRow(item,compact)).join('')}</section>`
}

const healthy='<div class="good">'+icon('check')+' No active issues in the available metrics</div>'

export function issuePreview(issues,checking=false) {
  if (!issues.length) return checking?'<p>Checking clusters…</p>':healthy
  const groups=grouped(issues).slice(0,maxPreview)
  let extra=maxPreview-groups.length
  const preview=groups.map(group=>{
    const size=Math.min(group.length,1+extra)
    extra-=size-1
    return groupBlock(group.slice(0,size),true,group.length-size)
  })
  return `<div class="issue-preview">${preview.join('')}</div>`
}

export function issueList(issues,full=false,linked=true) {
  if (!issues?.length) return healthy
  if (!full) return issuePreview(issues)
  if (linked) return grouped(issues).map(group=>groupBlock(group,false)).join('')
  return issues.map(i=>`<div class="issue ${issueTone(i)}"><span class="alert-icon">${marker(issueTone(i))}</span>
    <span><b>${esc(i.label)}</b><small>${esc(i.detail)}</small><p>${esc(i.advice)}</p></span></div>`).join('')
}

export function issueChanges(data) {
  const added=data.issues.filter(i=>i.fresh).length
  const changes=[added && number(added)+' new',data.cleared && number(data.cleared)+' cleared'].filter(Boolean)
  return changes.length?`<span class="issue-changes">${changes.join(' · ')} since last sample</span>`:''
}

export function filteredIssues(data,state) {
  const q=state.issueSearch?.trim().toLowerCase()
  return data.issues.filter(i=>(!state.issueCluster || state.issueCluster===i.alias) &&
    (state.severity===capacityFilter?!!i.panel:!i.panel && (!state.severity || state.severity===issueTone(i))) &&
    (!q || [i.alias,resourceName(i),i.label,i.detail,i.advice].some(v=>v?.toLowerCase().includes(q))))
}

export function issueResults(data,state) {
  const visible=filteredIssues(data,state)
  if (visible.length) return grouped(visible).map(g=>groupBlock(g,false)).join('')
  if (state.issueSearch || state.severity || state.issueCluster) {
    return '<div class="empty-findings">No issues match these filters<button class="link" data-reset-issues>Clear filters</button></div>'
  }
  return issuePreview([],data.counts?.pending)
}

export function formatIncidentMarkdown(data,state={}) {
  const list=filteredIssues(data,state)
  const title=data.clusters?'All clusters':(data.cluster?.raw.Health.ClusterName || 'Cluster')
  const lines=[
    `### escope incident summary (${title})`,
    `- Time: ${new Date().toISOString()}`,
    `- Active issues: ${list.length}`
  ]
  for (const g of grouped(list)) {
    const first=g[0]
    const advice=first.advice || (first.label==='Cluster unavailable'?'Check cluster connectivity, firewall rules, and monitoring credentials in Connections.':'')
    lines.push(`- **[${healthLabels[issueTone(first)]}] ${first.label}** (${g.length}): ${g.map(x=>resourceName(x) || x.detail).slice(0,6).join(', ')}`)
    if (advice) lines.push(`  - Suggestion: ${advice}`)
  }
  return lines.join('\n')
}

export function issueView(data,state) {
  const choices=['',...issueSeverities].filter(k=>k!=='offline' || data.clusters || state.severity===k)
  const incidents=visibleIssues(data)
  const matches=i=>!state.issueCluster || i.alias===state.issueCluster
  const selected=incidents.filter(matches)
  const filters=choices.map(k=>{
    if (k===capacityFilter) {
      if (incidents.length===data.issues.length && state.severity!==k) return ''
      const count=data.issues.filter(i=>i.panel && matches(i)).length
      return `<button data-severity="${k}" aria-pressed="${state.severity===k}">Vector cache <b>${number(count)}</b></button>`
    }
    const count=k?selected.filter(i=>issueTone(i)===k).length:selected.length
    return `<button class="${k}" data-severity="${k}" aria-pressed="${(state.severity || '')===k}">
      ${k?'<i class="dot"></i>':''}${healthLabels[k] || 'Incidents'} <b>${number(count)}</b></button>`
  }).join('')
  const clusters=data.clusters?Object.fromEntries([['','All clusters'],...data.clusters.map(c=>[c.alias,c.label])]):null
  return `<div class="issue-heading"><h1>Active issues <span class="count">${number(incidents.length)}</span></h1>${issueChanges(data)}<button type="button" class="control copy-incident-btn" data-copy-incident>Copy summary</button></div>
    <div class="issue-controls"><div class="severity-tabs" role="group" aria-label="Severity">${filters}</div>
    ${clusters?`<label class="control" id="issue-cluster">${select('Filter issues by cluster',clusters,state.issueCluster || '')}</label>`:''}
    <label class="search">${icon('search',16)}<input type="search" id="issue-query" aria-label="Search issues" placeholder="Search issues" value="${esc(state.issueSearch)}"></label></div>
    <div id="issue-results" class="issue-list">${issueResults(data,state)}</div>`
}
