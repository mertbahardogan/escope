import {$, icon, esc, title, select, time, getIncludeSystem, setIncludeSystem, copyText} from './ui.js'
import {model, sameCluster, updateThreads, applyForecast, trackIssues, visibleIssues, missingMetrics, measures, vectorCacheMetric, roles, historyLimit, healthLabels} from './model.js'
import {drawGraph, drawOverview, initGraph, fit, defaultFilters} from './graph.js'
import {details} from './details.js'
import {issueView,issueResults,issueChanges,capacityFilter,formatIncidentMarkdown} from './issues.js'
import {charts, mountChart, explorer, table} from './metrics.js'
import {allClusters, aggregate, overview, overviewPanel, comparison, statusOf, sampleClusters} from './overview.js'

import {nearestSample} from './jvm.js'
import {recurringTool} from './recurring.js'
import {mountTasks} from './tasks.js'
import {mountThreads,captureCPU} from './hot-threads.js'
import {openTools,closeTools,updateTools,currentTool} from './tools.js'
import {pressureView,applyPressureForecast} from './pressure.js'
import {rememberThreads} from './thread-history.js'
import {remember,rememberQueries,cacheSamples,jvmSamples,forecastCache,forecastPressure} from './history.js'
import {readRoute,routeHash,intervals,views,defaultTable,defaultInterval,defaultMetric,clusterViews} from './routes.js'

const api = '/api/clusters'
const healthOptions = {'':'All statuses',...healthLabels}
delete healthOptions.pending
let selection={},pendingTool=false,pendingScroll=false
let threadPanel
let catalog,current, data, points, request, timer
let entries = [], overviewPoints = [], statusFilter = ''
const isOverview = () => current === allClusters
const cacheView = () => metric===vectorCacheMetric
let view = 'topology', focus = 'cluster', trail = [], filters = defaultFilters()
let metric = defaultMetric, interval = defaultInterval, grid = defaultTable('overview')

function saveRoute(replace=false) {
  if (!entries.length) return
  const hash=routeHash({entries,id:current,view,focus,filters,metric,status:statusFilter,grid,interval,selection,
    expanded:document.body.classList.contains('expanded')})
  if (hash===location.hash) return
  const url=new URL(location.href)
  url.hash=hash
  if (replace) history.replaceState(null,'',url)
  else history.pushState(null,'',url)
}

function showMetric() {
  const fleet=isOverview()
  const compact=cacheView()?'Vector cache':metric==='gcPressure'?'GC':metric==='breaker'?'Breaker':metric==='queue'?'Queue':null
  $('metric').innerHTML=icon('metrics',16)+(fleet?select('Cluster view',clusterViews,metric,metric==='pressure'?'Pressure':null):select('Node metric',measures,metric,compact))
}

function restoreRoute() {
  if (!entries.length) return
  const route=readRoute(location.hash,entries)
  if ($('dialog').open) $('dialog').close()
  interval=route.interval
  for (const entry of entries) entry.period=interval
  statusFilter=route.status
  $('interval').innerHTML=select('Refresh interval',intervals,interval)
  $('health-filter').innerHTML=icon('filters',16)+select('Filter clusters by health',healthOptions,statusFilter)
  changeCluster(route.id,route.focus,route)
}

function closeMenus() {
  document.querySelectorAll('.menu').forEach(m => m.hidden = true)
  document.querySelectorAll('[aria-haspopup][aria-expanded]').forEach(b => b.setAttribute('aria-expanded','false'))
}

function toggle(button, id) {
  const opening = $(id).hidden
  closeMenus()
  $(id).hidden = !opening
  $(button).setAttribute('aria-expanded', String(opening))
}

function showDialog(body) {
  $('dialog').innerHTML = `<button id="close" aria-label="Close">${icon('close')}</button>${body}`
  $('close').onclick = () => $('dialog').close()
  $('dialog').showModal()
}

function showPressure() {
  const state=selection, pressure=state.pressure
  const entry=entries.find(e=>e.alias===pressure.alias)
  if (!entry?.data) return
  const dialog=$('dialog')
  if (!dialog.open) {
    showDialog('<section id="pressure-dialog"></section>')
    dialog.addEventListener('close',()=>{
      if (selection===state && state.pressure===pressure) {
        delete state.pressure
        saveRoute(true)
      }
    },{once:true})
  }
  const root=$('pressure-dialog')
  if (!root) return
  const active=root.contains(document.activeElement)?document.activeElement:null
  const offset=dialog.scrollTop
  const scroll=new Map([...root.querySelectorAll('[data-scroll]')].map(el=>[el.dataset.scroll,el.scrollTop]))
  root.innerHTML=pressureView(entry,pressure)
  for (const el of root.querySelectorAll('[data-scroll]')) el.scrollTop=scroll.get(el.dataset.scroll) || 0
  if (active) {
    const key=Object.keys(active.dataset)[0]
    const next=[...root.querySelectorAll('button,select')].find(b=>key?b.dataset[key]===active.dataset[key]:b.id===active.id)
    next?.focus({preventScroll:true})
  }
  dialog.scrollTop=offset
  function update(changes) {
    Object.assign(pressure,changes)
    saveRoute(true)
    showPressure()
  }
  $('pressure-node').onchange=e=>update({node:e.target.value,source:''})
  root.onclick=e=>{
    const d=e.target.closest('button')?.dataset
    if (!d) return
    if (d.kind) update({kind:d.kind,source:d.focus,all:false})
    if ('source' in d) update({source:pressure.source===d.source?'':d.source})
    if ('toggleIdle' in d) update({all:!pressure.all})
  }
}

function draw() {
  if (!data || view !== 'topology') return
  if (isOverview()) drawOverview(data,statusFilter,metric)
  else drawGraph(data, data.entities.get(focus), filters, metric, trail)
}

function chartSamples() {
  if (isOverview() || view !== 'topology' || focus === 'cluster') return points
  const current = data.entities.get(focus)
  const samples = points.map(p => p.resources.get(focus)).filter(p=>p && (current.kind!=='node' || p.id===current.raw.ID))
  if (samples.at(-1)?.at !== data.point.at) samples.push({...current, at: data.point.at})
  return samples
}

function drawChart(key) {
  const entity=view==='topology' && !isOverview() ? data.entities.get(focus) : data.cluster
  const entry=entries[current]
  let samples=chartSamples()
  if (entry && (entity?.kind==='node' || entity?.kind==='cluster')) {
    const recent=entry.history.slice(-historyLimit)
    if (key==='cachePeak') samples=cacheSamples(entry,recent,entity.raw.ID)
    else if (entity.kind==='node' && ['jvm','cpu','heap','gcPressure'].includes(key)) samples=jvmSamples(entry,recent,entity.raw.ID)
  }
  mountChart($('chart-dialog'),key,samples,entity?.kind,entity?.forecast,entity?.name,selection,()=>saveRoute(true),entry)
}

function showChart(key) {
  const state=selection
  state.chart=key
  const historyLink=['cachePeak','gcPressure','gcPressurePeak','jvm'].includes(key) && !isOverview()
  showDialog('<div id="chart-dialog"></div>'+(historyLink?`<button id="cache-history" class="link">View full history ${icon('arrow',16)}</button>`:''))
  if (historyLink) $('cache-history').onclick=()=>{
    const entity=view==='topology' && data.entities.get(focus)
    $('dialog').close()
    openTool('history',{series:key==='gcPressure'?'gcPressurePeak':key,historyNode:entity?.kind==='node'?entity.raw.ID:'',sampleAt:state.sampleAt})
  }
  drawChart(key)
  $('dialog').addEventListener('close',()=>{
    delete state.chart
    delete state.sampleAt
    if (state===selection) saveRoute(true)
  },{once:true})
  saveRoute(true)
}

function showDetails(entity) {
  const root=$('details')
  root.innerHTML=details(data,entity,selection.cache,metric)
  const target=root.querySelector('.threads-panel')
  if (!target) return
  const tasks=root.querySelector('#node-tasks')
  if (threadPanel) {
    if (tasks) tasks.replaceWith(threadPanel.tasks)
    target.replaceWith(threadPanel.panel)
    return
  }
  const controller=new AbortController()
  const entry=entries[current]
  threadPanel={controller,panel:target,id:entity.raw.ID,key:entity.key,entry,tasks}
  if (tasks) threadPanel.updateTasks=mountTasks(tasks,entry,entity.raw.ID,controller.signal,signal=>readTasks(entry,signal))
  mountThreads(target,threadPanel.entry,controller.signal,entity.kind==='node'?entity.raw:null,selection,()=>saveRoute(true))
}

function sampleStatus() {
  const status=$('sample-status')
  const at=isOverview() ? points?.at(-1)?.at : data?.point?.at
  const stale=isOverview() ? data?.counts.offline : entries[current]?.error
  const paused=!interval
  status.className=stale?'stale':paused?'paused':''
  const state=stale?(isOverview()?stale+' unavailable':'Unavailable'):paused?'Paused':'Updated'
  status.innerHTML=data ? issueChanges(data)+`<span><i class="dot"></i>${state}${at?' '+time(at):''}</span>`:''
}

function issueFocus(root) {
  const active=document.activeElement.closest('.issue-row')
  if (!active || !root.contains(active)) return
  const identity=el=>JSON.stringify([el.dataset.cluster,el.dataset.resource || el.dataset.key,el.closest('.issue-group').querySelector('h3').textContent])
  const last=identity(active)
  return ()=>[...root.querySelectorAll('.issue-row')].find(r=>identity(r)===last)?.focus({preventScroll:true})
}

function renderIssues() {
  const active=document.activeElement
  const field=active===$('issue-query') && active
  const pos=field && field.selectionStart
  const severity=active.dataset?.severity
  const picker=active.closest('#issue-cluster')
  const refocus=issueFocus($('explorer'))
  $('explorer').innerHTML=issueView(data,selection)
  if (field) {
    $('issue-query').focus({preventScroll:true})
    $('issue-query').setSelectionRange(pos,pos)
  } else if (severity!=null) {
    $('explorer').querySelector(`[data-severity="${severity}"]`)?.focus({preventScroll:true})
  } else if (picker) $('issue-cluster')?.querySelector('select').focus({preventScroll:true})
  else refocus?.()
}

function render() {
  if (data && !isOverview() && !data.entities.has(focus)) {
    focus = 'cluster'
    trail = []
    if (selection.chart==='jvm') {
      delete selection.chart
      $('dialog').close()
    }
    saveRoute(true)
  }
  if (threadPanel && (!data || view!=='topology' || threadPanel.entry!==entries[current] ||
      threadPanel.key!==focus || data?.entities?.get(focus)?.raw.ID!==threadPanel.id)) {
    threadPanel.controller.abort()
    threadPanel=null
  }
  sampleStatus()
  document.title = `${isOverview() ? 'All clusters' : entries[current]?.label} · ${title(view)} · escope`
  $('topology').hidden = $('details').hidden = !data || view !== 'topology'
  $('explorer').hidden = view === 'tools' && !pendingTool || !!data && view === 'topology'
  const issues=visibleIssues(data)
  const urgent=issues.some(i=>i.critical || i.tone==='offline')
  document.querySelector('nav').innerHTML = views.filter(k=>data || k==='tools' || k==='topology').map(k =>
    `<button data-view="${k}" ${view === k ? 'aria-current="page"' : ''}>${icon(k,17)}${title(k)}
    ${k === 'issues' && issues.length ? `<span class="count${urgent?' urgent':''}">${issues.length}</span>` : ''}</button>`).join('')
  if (view==='tools' || !data) return
  if (view==='issues') return renderIssues()
  const refocus=issueFocus($('details'))
  if (isOverview()) {
    if (view === 'topology') {
      draw()
      $('charts').hidden = !data.reporting || !points.length
      $('charts').innerHTML = points.length ? charts(points,'cluster',cacheView()) : ''
      $('details').innerHTML = overviewPanel(data,statusFilter)
      refocus?.()
      if (!$('results').hidden) search()
    } else {
      const offset=$('explorer').querySelector('.table-wrap')?.scrollLeft
      $('explorer').innerHTML = comparison(data,points)
      if (offset) $('explorer').querySelector('.table-wrap').scrollLeft=offset
    }
    return
  }
  if (view === 'topology') {
    draw()
    const entity = data.entities.get(focus)
    $('charts').hidden = entity.kind === 'shard'
    const entry=entries[current]
    const samples=entity.kind==='node'?jvmSamples(entry,entry.history,entity.raw.ID):[]
    $('charts').innerHTML = $('charts').hidden ? '' : charts(chartSamples(),entity.kind,cacheView() || selection.cache,samples)
    showDetails(entity)
    refocus?.()
    if (!$('results').hidden) search()
  } else {
    const field = document.activeElement === $('table-query') && $('table-query')
    const pos = field && field.selectionStart
    const offsets = [...$('explorer').querySelectorAll('.table-wrap')].map(el=>el.scrollLeft)
    $('explorer').innerHTML = explorer(data,points,grid)
    if (field && $('table-query')) {
      $('table-query').focus({preventScroll:true})
      $('table-query').setSelectionRange(pos,pos)
    }
    $('explorer').querySelectorAll('.table-wrap').forEach((el,i)=>{if (offsets[i]) el.scrollLeft=offsets[i]})
  }
}

function mountTool() {
  pendingTool=false
  $('explorer').hidden=true
  const entry=entries[current]
  openTools(selection.tool,entry,selection.index,signal=>readSnapshot(entry,signal),selection,()=>saveRoute(true))
  selection.tool=currentTool()
}

function openTool(name,options={}) {
  if (!entries.length) {
    $('explorer').hidden=true
    return openTools('hosts',{catalog,label:'Setup'})
  }
  if (isOverview()) return changeCluster(entries.find(e=>e.data && !e.error)?.id ?? 0,'cluster',null,{tool:name || 'checks'})
  const item=data?.entities.get(focus)
  const index=selection.index || (item?.kind==='index'?item.name:item?.index?.name)
  navigate('tools',null,false)
  selection={tool:name,index,mode:name==='threads'?selection.mode:undefined,...options}
  mountTool()
  saveRoute()
}

function navigate(next, key,write=true,mode) {
  if (write) {
    pendingTool=false
    if (next!==view || key && key!==focus) selection={mode}
    if (view==='topology' && next==='issues' && cacheView() && data?.issues.some(i=>i.panel)) selection.severity=capacityFilter
  }
  if (next!=='tools' && currentTool()) closeTools()
  closeMenus()
  if ((next !== 'topology' || data?.entities?.get(key)?.kind==='node') && document.body.classList.contains('expanded')) $('expand').click()
  if (key) {
    if (key === 'cluster') trail = []
    else if (key !== focus) {
      const previous = trail.indexOf(key)
      if (previous >= 0) trail = trail.slice(0, previous)
      else trail.push(focus)
    }
    focus = key
    $('query').value = ''
    $('query').blur()
    $('details').scrollTop = 0
    fit()
  }
  view = next
  if (isOverview() && data) data=overview(entries,view==='topology' && cacheView())
  $('explorer').scrollTop = 0
  render()
  pendingScroll=next==='topology' && key && key!=='cluster' && matchMedia('(max-width: 850px)').matches
  if (!pendingScroll) window.scrollTo(0,0)
  scrollToDetails()
  if (write) saveRoute()
}

function scrollToDetails() {
  if (!pendingScroll || !data) return
  pendingScroll=false
  const key=focus
  requestAnimationFrame(()=>{
    if (view==='topology' && key!=='cluster' && focus===key && !document.body.classList.contains('expanded')) {
      $('details').scrollIntoView({behavior:'smooth',block:'start'})
    }
  })
}

function back() {
  if (isOverview() || !entries.length) return
  if (!trail.length && entries.length > 1) return changeCluster(allClusters)
  const target = trail.pop()
  const old = focus
  const next = target && data?.entities.has(target) ? target : 'cluster'
  if (old !== next) {
    selection={}
    focus=next
    navigate('topology',next)
  }
}

function showFilters() {
  const nodes = isOverview() ? [] : data?.nodes || []
  const extra = new Set(nodes.flatMap(n => n.groups.filter(k => k.startsWith('role:'))))
  const choices = [...Object.entries(roles), ...[...extra].sort().map(key => [key,title(key.slice('role:'.length).replaceAll('_',' '))])]
  const active = filters.layer === 'indices' || filters.warnings || filters.roles.size!==1 || !filters.roles.has('data')
  $('filter').innerHTML = icon('filters',16) + 'Filters' + (active ? '<i></i>' : '')
  $('filters').innerHTML = `<div class="section-title"><h3>Graph filters</h3><button class="link" id="reset">Reset</button></div>
    <div class="switch">${['nodes','indices'].map(layer => `<button data-layer="${layer}" class="${layer === filters.layer ? 'chosen' : ''}">${title(layer)}</button>`).join('')}</div>
    ${filters.layer === 'nodes' ? choices.map(([key,label]) =>
      `<label><input type="checkbox" value="${esc(key)}" ${filters.roles.has(key) ? 'checked' : ''}>${esc(label)}</label>`).join('') : ''}
    <label><input type="checkbox" value="warnings" ${filters.warnings ? 'checked' : ''}>Issues only</label>`
  draw()
}

const toolShortcuts = [
  ['distribution','Distribution map','topology'],
  ['incident','Incident actions','critical'],
  ['docvalues','Doc values (_source disabled)','data'],
  ['recurring-queries','Recurring queries','search'],
  ['segments','Segments & Lucene','index'],
  ['schema','Index schema','index'],
  ['disk','Disk usage','disk'],
  ['fields','Field queries','search'],
  ['analyze','Analyze text','doc'],
  ['vectors','Term vectors','bars'],
  ['threads','Hot threads','cpu'],
  ['checks','Health checks','metrics'],
  ['history','History','clock'],
  ['calculator','Calculator','shard'],
  ['hosts','Connections','cluster']
]

function search() {
  const raw = $('query').value.trim().toLowerCase()
  const toolOnly = raw.startsWith('>')
  const q = toolOnly ? raw.slice(1).trim() : raw
  const matches = []
  if (!isOverview() && (toolOnly || q.length >= 2)) {
    for (const [id,label,sym] of toolShortcuts) {
      if (!q || label.toLowerCase().includes(q) || id.includes(q)) {
        matches.push(`<button data-tool="${id}">${icon(sym,16)}<span>${esc(label)}</span><small>Tool</small></button>`)
      }
    }
  }
  if (!toolOnly && isOverview()) {
    for (const c of data.clusters) {
      const status = healthLabels[c.status]
      if ([c.label,c.alias,c.name,status].some(s => s.toLowerCase().includes(q))) {
        matches.push(`<button data-cluster="${c.id}" class="${c.status}"><i class="dot"></i><span>${esc(c.label)}</span><small>${status}</small></button>`)
      }
    }
  }
  if (!toolOnly) for (const r of data?.entities?.values() || []) {
    const label = r.kind === 'shard' ? `${r.index.name} · ${r.name} · ${r.raw.Node || 'Unassigned'}` : r.name
    if ([label,r.raw.Alias,r.raw.IP,r.raw.State].some(v => v?.toLowerCase().includes(q))) {
      matches.push(`<button data-key="${esc(r.key)}">${icon(r.role || r.kind,16)}<span>${esc(label)}</span><small>${title(r.kind)}</small></button>`)
    }
    if (matches.length === 30) break
  }
  $('results').innerHTML = matches.join('') || '<p>No matching resources</p>'
  $('results').hidden = false
}

function schedule() {
  clearTimeout(timer)
  if (interval && !request) timer = setTimeout(refresh, interval * 1000)
}

async function json(path, signal) {
  const response = await fetch(path,{signal,headers:catalog?{'X-Escope-Catalog':catalog}:{}})
  if (path===api) catalog=response.headers.get('X-Escope-Catalog')
  if (!response.ok) throw new Error((await response.text()).trim() || 'Cluster request failed.')
  return response.json()
}

function hotThreads() {
  selection.dialog='threads'
  showDialog('<h2>Hot threads</h2><div id="thread-dialog"></div>')
  const controller = new AbortController()
  const state=selection
  $('dialog').addEventListener('close', () => {
    controller.abort()
    if (selection===state) {
      selection={}
      saveRoute(true)
    }
  }, {once:true})
  mountThreads($('thread-dialog'),entries[current],controller.signal,null,state,()=>saveRoute(true))
  saveRoute(true)
}

function pushSample(history, point) {
  history.push(point)
  if (history.length > historyLimit) history.shift()
}

function renderPicker() {
  const multiple = entries.length > 1 || isOverview()
  const choices = multiple ? [{label:'All clusters',id:allClusters},...entries] : entries
  $('cluster').innerHTML = `${icon(isOverview() ? 'topology' : 'cluster')}<span>${esc(isOverview() ? 'All clusters' : entries[current]?.label)}</span>${icon('down',16)}`
  $('clusters').innerHTML = '<h3>Clusters</h3>' + choices.map(c =>
    `<button data-cluster="${c.id}">${c.id === allClusters ? icon('topology',16) : `<i class="dot ${statusOf(c)}"></i>`}<span>${esc(c.label)}</span>${c.id === current ? icon('check',16) : ''}</button>`).join('')
}

function present() {
  renderPicker()
  if (isOverview()) {
    data = overview(entries,view==='topology' && cacheView())
    $('message').textContent = ''
  } else {
    const entry = entries[current]
    data = entry.data
    const missing=data && missingMetrics(data.cluster.raw,cacheView() || view==='metrics' || selection.cache)
    const stale = data ? 'Showing the last sample from ' + time(data.point.at) + '. ' : ''
    $('message').textContent = entry.error ? stale + entry.error : missing?.length ? 'Unavailable metrics — ' + missing.join(', ') : ''
    if (!data) {
      const message = entry.error ? 'No current sample. Refresh to retry.' : 'Reading cluster metrics…'
      $('explorer').innerHTML = `<div class="loading"><div>${message}
        ${entries.length > 1 ? '<button class="link" data-cluster="all">Back to all clusters</button>' : ''}</div></div>`
    }
  }
  render()
  scrollToDetails()
  if (pendingTool && (data || entries[current]?.error)) {
    mountTool()
    saveRoute(true)
  }
  if (selection.pressure) showPressure()
  if (selection.dialog==='threads' && data && !$('dialog').open) hotThreads()
  if (selection.chart && data && points.length) {
    if (!$('dialog').open) showChart(selection.chart)
    else if ($('chart-dialog')) drawChart(selection.chart)
  }
}

async function readTasks(entry,signal) {
  try {
    return await json(api+'/'+entry.id+'/tasks',signal)
  } catch {
    return {error:'Tasks unavailable. Check cluster monitoring access.'}
  }
}

async function readSnapshot(entry,signal) {
  return json(api + '/' + entry.id, signal)
}

async function refresh() {
  if (request) return
  clearTimeout(timer)
  const controller = new AbortController()
  request = controller
  $('refresh').classList.add('busy')
  try {
    const targets = isOverview() ? entries : [entries[current]]
    await sampleClusters(targets, async entry => {
      try {
        const cpuPending=captureCPU(entry,controller.signal)
        const tasksPending=readTasks(entry,controller.signal)
        entry.taskPending=tasksPending
        if (threadPanel?.entry===entry) threadPanel.updateTasks?.(tasksPending)
        const snap=await readSnapshot(entry,controller.signal)
        if (request !== controller) return
        if (entry.data && !sameCluster(snap,entry.data.cluster.raw)) {
          entry.points.length=0
          entry.lastIssues=null
        }
        const early=view==='topology' && (!entry.data || entry.error)
        const previous=entry.error?null:entry.data?.cluster.raw
        const ready=early?null:await cpuPending
        if (request !== controller) return
        entry.data=model(snap,previous,focus,ready,entry.displayName)
        pushSample(entry.points,entry.data.point)
        remember(entry)
        entry.error=''
        if (early) {
          entry.awaitingThreads=true
          entry.cpuSample=null
          present()
        }
        const [cpu,tasks]=await Promise.all([cpuPending,tasksPending,forecastCache(entry,controller.signal),forecastPressure(entry,controller.signal)])
        if (request !== controller) return
        entry.awaitingThreads=false
        entry.cpuSample=cpu
        if (early) updateThreads(entry.data,cpu)
        rememberQueries(entry,tasks,snap.At)
        rememberThreads(entry,cpu,snap.At)
        trackIssues(entry)
      } catch (err) {
        if (request !== controller) return
        entry.lastIssues=null
        entry.awaitingThreads=false
        entry.cpuSample={error:err.message,at:Date.now()}
        if (entry.data) {
          applyPressureForecast(entry)
          if (entry.data.cluster.forecast) applyForecast(entry.data,null)
          updateThreads(entry.data,entry.cpuSample)
        }
        entry.error = err.message
      }
      entry.taskPending=null
      if (isOverview()) present()
    },controller.signal)
    if (request !== controller) return
    if (isOverview()) {
      const samples = entries.filter(c => !c.error && c.data).map(c => c.data.point)
      if (samples.length) pushSample(overviewPoints,aggregate(samples,Date.now()))
    }
    present()
    if (!isOverview()) entries[current].threadListeners?.forEach(update=>update(false))
    updateTools()
  } finally {
    if (request === controller) {
      request = null
      $('refresh').classList.remove('busy')
      schedule()
    }
  }
}

function changeCluster(id, key = 'cluster',route,initial={}) {
  if (document.body.classList.contains('expanded')) $('expand').click()
  document.querySelector('nav').innerHTML = ''
  request?.abort()
  for (const entry of entries) {
    entry.awaitingThreads=false
    entry.taskPending=null
  }
  request = null
  $('refresh').classList.remove('busy')
  data = null
  const fromFleet=isOverview()
  current = id
  metric=route?.metric || initial.metric || (fromFleet && cacheView()?vectorCacheMetric:defaultMetric)
  showMetric()
  points = isOverview() ? overviewPoints : entries[id].points
  filters = route?.filters ?? defaultFilters()
  grid = route?.grid ?? initial.grid ?? defaultTable('overview')
  setIncludeSystem(grid.scope === 'all')
  selection = route?.selection ?? initial
  pendingTool = route?.view==='tools' || !!initial.tool
  if (currentTool()) closeTools()
  $('return').hidden = isOverview() || entries.length < 2
  $('health-filter').hidden = !isOverview()
  const topoSys = $('topology-sys-toggle')
  if (topoSys) {
    topoSys.hidden = isOverview() || view !== 'topology'
    topoSys.setAttribute('aria-pressed', String(getIncludeSystem()))
  }
  $('query').placeholder = isOverview() ? 'Search clusters' : 'Search resources'
  $('query').setAttribute('aria-label', isOverview() ? 'Search clusters' : 'Find a node, index or shard')
  $('topology').hidden = $('details').hidden = true
  $('explorer').hidden = false
  focus = 'cluster'
  trail = []
  navigate(pendingTool?'tools':initial.grid?'metrics':route?.view || 'topology',key,false)
  showFilters()
  present()
  if (route?.expanded) $('expand').click()
  saveRoute(!!route)
  if (!data || (isOverview() ? interval || entries.some(e=>!e.data && !e.error) : entries[id].error)) refresh()
  else schedule()
}

function init() {
  initGraph()
  $('return').innerHTML = icon('back',16) + '<span>All clusters</span>'
  $('return').title = 'All clusters'
  $('return').setAttribute('aria-label','All clusters')
  const updateFilter = () => {
    $('health-filter').innerHTML = icon('filters',16) + select('Filter clusters by health',healthOptions,statusFilter)
  }
  updateFilter()
  $('health-filter').onchange = e => {
    statusFilter = e.target.value
    updateFilter()
    $('details').innerHTML=overviewPanel(data,statusFilter)
    saveRoute(true)
    fit()
    draw()
  }
  new ResizeObserver(draw).observe($('viewport'))
  $('lens').innerHTML = icon('search',17)
  $('refresh').innerHTML = icon('refresh',16)
  $('refresh').onclick = () => entries.length ? refresh() : start()
  $('interval').innerHTML = select('Refresh interval',intervals,interval)
  $('interval').onchange = e => {
    interval = +e.target.value
    for (const entry of entries) {
      entry.period=interval
      entry.threadListeners?.forEach(update=>update(true))
    }
    $('interval').innerHTML = select('Refresh interval',intervals,interval)
    sampleStatus()
    saveRoute(true)
    schedule()
  }
  showMetric()
  $('metric').onchange = e => {
    metric = e.target.value
    showMetric()
    if (isOverview()) {
      statusFilter=''
      updateFilter()
      data=overview(entries,cacheView())
    }
    saveRoute(true)
    render()
  }
  $('cluster').onclick = () => toggle('cluster','clusters')
  $('filter').onclick = () => { showFilters(); toggle('filter','filters') }
  $('filters').onchange = e => {
    const {value,checked} = e.target
    if (value === 'warnings') filters.warnings = checked
    else if (checked) filters.roles.add(value)
    else filters.roles.delete(value)
    showFilters()
    saveRoute(true)
  }
  function highlight(target) {
    const row=target?.closest('#details .issue-row,#details .row[data-key],#details .thread-target')
    for (const button of $('scene').querySelectorAll('.related')) button.classList.remove('related')
    if (!row) return
    const key=isOverview()?'cluster':'key'
    const item=[...$('scene').querySelectorAll('[data-'+key+']')].find(el=>el.dataset[key]===row.dataset[key])
    item?.classList.add('related')
  }
  for (const event of ['focusin','pointerover']) $('details').addEventListener(event,e=>highlight(e.target))
  for (const event of ['focusout','pointerleave']) $('details').addEventListener(event,()=>highlight())
  $('query').oninput = search
  $('query').onfocus = () => { closeMenus(); search() }
  $('query').onkeydown = e => {
    if (e.key === 'Enter') $('results').querySelector('button')?.click()
    if (e.key === 'ArrowDown') $('results').querySelector('button')?.focus()
  }
  $('explorer').onchange = e => {
    if (e.target.closest('#issue-cluster')) {
      selection.issueCluster=e.target.value
      renderIssues()
      saveRoute(true)
    }
  }
  $('explorer').addEventListener('click', e => {
    if (e.target.closest('#index-scope')) {
      const next = grid.scope !== 'all'
      grid.scope = next ? 'all' : 'user'
      setIncludeSystem(next)
      grid.page = 0
      render()
      saveRoute(true)
    }
  })
  const topoSysBtn = $('topology-sys-toggle')
  if (topoSysBtn) {
    topoSysBtn.onclick = () => {
      const next = !getIncludeSystem()
      setIncludeSystem(next)
      grid.scope = next ? 'all' : 'user'
      topoSysBtn.setAttribute('aria-pressed', String(next))
      render()
      saveRoute(true)
    }
  }
  window.addEventListener('escope:system-toggle', e => {
    const desired = e.detail ? 'all' : 'user'
    const btn = $('topology-sys-toggle')
    if (btn) btn.setAttribute('aria-pressed', String(Boolean(e.detail)))
    if (grid.scope !== desired) {
      grid.scope = desired
      grid.page = 0
      saveRoute(true)
    }
  })
  $('explorer').oninput = e => {
    if (e.target.id==='issue-query') {
      selection.issueSearch=e.target.value
      $('issue-results').innerHTML=issueResults(data,selection)
      saveRoute(true)
    }
    if (e.target.id === 'table-query') {
      grid.query = e.target.value
      grid.page = 0
      $('table').innerHTML = table(data,grid)
      saveRoute(true)
    }
  }
}

document.addEventListener('click', e => {
  if (!e.composedPath().some(el=>el.matches?.('.picker,.search'))) closeMenus()
  const b = e.target.closest('button,[data-key],[data-cluster]')
  if (!b) return
  const d = b.closest('[data-key],[data-cluster]')?.dataset || b.dataset
  const pressure=e.target.closest('[data-pressure]')?.dataset
  if (pressure) {
    const entry=entries[d.cluster ?? current]
    if (!entry?.data) return
    selection.pressure={kind:pressure.pressure,node:pressure.node,source:pressure.source || '',alias:entry.alias}
    showPressure()
    saveRoute()
    return
  }
  if ('severity' in d || 'resetIssues' in d) {
    if ('resetIssues' in d) selection={}
    else selection.severity=d.severity
    renderIssues()
    saveRoute(true)
    return
  }
  if ('statusFilter' in d) {
    const select=$('health-filter').querySelector('select')
    select.value=statusFilter===d.statusFilter?'':d.statusFilter
    select.dispatchEvent(new Event('change',{bubbles:true}))
    return
  }
  if (d.cluster) {
    if (!entries.length) return location.reload()
    const selected=currentTool()
    const id=d.cluster === allClusters ? allClusters : +d.cluster
    const targetGrid=b.dataset.inspect?defaultTable(b.dataset.inspect):null
    if (targetGrid?.tab==='shards') targetGrid.query='UNASSIGNED'
    const targetMetric=b.dataset.metric || (b.classList.contains('cpu-node')?defaultMetric:null)
    changeCluster(id,b.dataset.resource ?? d.resource,null,{tool:id===allClusters?null:selected,cache:b.dataset.panel==='cache',grid:targetGrid,metric:targetMetric})
    if (b.dataset.chart && data) showChart(b.dataset.chart)
    return
  }
  if ('recurring' in d) {
    if ($('dialog').open) $('dialog').close()
    return openTool(recurringTool,{fingerprint:d.match,minCPU:selection.minCPU,groupBy:selection.groupBy})
  }
  if (d.queryAt) return openTool('history',{series:'jvm',historyNode:d.queryNode,sampleAt:Number(d.queryAt),fingerprint:d.match,minCPU:selection.minCPU,groupBy:selection.groupBy})
  if (b.hasAttribute('data-copy-incident') && data) {
    const md=formatIncidentMarkdown(data,selection)
    copyText(md).then(ok=>{
      if (!b.isConnected) return
      b.textContent=ok?'Copied!':'Copy failed'
      setTimeout(()=>{if (b.isConnected) b.textContent='Copy summary'},1500)
    })
    return
  }
  if (b.hasAttribute('data-back')) {
    if (history.length > 1) history.back()
    else navigate('topology')
    return
  }
  if (d.view==='tools' || d.tool) {
    const extra=d.distFilter?{distFilter:d.distFilter}:undefined
    return openTool(d.tool,extra)
  }
  if (!data && d.view!=='topology') return
  if ('findings' in d) return $('details').querySelector('.issue')?.scrollIntoView({block:'center'})
  if (b.id === 'hot') hotThreads()
  if (d.view) return navigate(d.view)
  if (d.key) {
    if (d.metric) {
      metric=d.metric
      showMetric()
    }
    const showOverview = d.key === 'cluster' && view === 'issues'
    if (showOverview) grid = defaultTable('overview')
    const past=e.target.closest('[data-past]')
    const cacheChart=e.target.closest('[data-cache-chart]')
    const mode=b.classList.contains('thread-target')?selection.mode:undefined
    navigate(showOverview ? 'metrics' : 'topology',d.key,true,mode)
    if (d.panel==='cache') {
      selection.cache=true
      render()
      saveRoute(true)
    }
    if (cacheChart) showChart('cachePeak')
    if (past) $('node-threads')?.querySelector('.history-toggle[aria-expanded="false"]')?.click()
  }
  if ('home' in d) navigate('topology','cluster')
  if ('back' in d) back()
  if (d.table) {
    grid={...defaultTable(d.table),scope:getIncludeSystem()?'all':'user'}
    if ('unassigned' in d) grid.query='UNASSIGNED'
    navigate('metrics')
  }
  if (d.sort || d.step) {
    if (d.step) grid.page += +d.step
    else {
      grid.dir = grid.sort === d.sort ? -grid.dir : 1
      grid.sort = d.sort
      grid.page = 0
    }
    const left=$('table').querySelector('.table-wrap')?.scrollLeft
    $('table').innerHTML = table(data, grid)
    if (left) $('table').querySelector('.table-wrap').scrollLeft=left
    if (d.sort) $('table').querySelector('[aria-sort]:not([aria-sort=none]) button')?.focus({preventScroll:true})
    saveRoute(true)
  }
  if (d.layer || b.id === 'reset') {
    filters = defaultFilters()
    if (d.layer) filters.layer = d.layer
    showFilters()
    saveRoute(true)
  }
  if (d.chart) {
    const preview=e.target.closest('.jvm-preview .jvm-traces')
    if (preview && d.chart==='jvm') {
      const entry=entries[current]
      const samples=jvmSamples(entry,entry.history,data.entities.get(focus).raw.ID)
      selection.sampleAt=samples[nearestSample(samples,preview,e.clientX)]?.at
    }
    showChart(d.chart)
  }
})

document.addEventListener('keydown', e => {
  if ($('dialog').open) return
  if (!data && e.key!=='Escape') return
  if (e.key === 'Escape') {
    if (document.querySelector('.menu:not([hidden])')) { closeMenus(); $('query').blur() }
    else if (document.body.classList.contains('expanded')) $('expand').click()
    else if (view !== 'topology') navigate('topology')
    else back()
  }
  if (!entries.length) return
  if (e.key === '/' && !e.target.matches('input,select,textarea') && !e.ctrlKey && !e.metaKey) {
    e.preventDefault()
    if (view==='issues') return $('issue-query')?.focus()
    if (view==='metrics' && $('table-query')) return $('table-query').focus()
    if (view !== 'topology') navigate('topology')
    $('query').focus()
  }
  if (!e.target.matches('input,select,textarea') && !e.ctrlKey && !e.metaKey && !e.altKey) {
    const k=e.key.toLowerCase()
    if (k==='1') return navigate('topology')
    if (k==='2') return navigate('metrics')
    if (k==='3') return navigate('issues')
    if (k==='4' && !isOverview()) return openTool()
    if (k==='r') return refresh()
    if (k==='s') {
      const next=!getIncludeSystem()
      setIncludeSystem(next)
      grid.scope=next?'all':'user'
      grid.page=0
      render()
      saveRoute(true)
    }
  }
})

async function start() {
  try {
    const clusters=await json(api)
    entries=clusters.map(({alias,displayName},id)=>({alias,displayName,label:displayName || alias,id,catalog,period:interval,points:[]}))
    if (!entries.length) {
      current=allClusters
      $('topology').hidden=$('details').hidden=$('cluster').hidden=true
      $('explorer').hidden=false
      $('explorer').innerHTML='<div class="loading"><div><h2>No connections</h2><p>Add an Elasticsearch connection to start monitoring.</p><button class="control" data-tool="hosts">Add connection</button></div></div>'
      return
    }
    restoreRoute()
  } catch (err) {
    $('message').textContent = err.message
  }
}
init()
window.addEventListener('popstate',restoreRoute)
$('expand').addEventListener('click',()=>saveRoute(true))
start()
