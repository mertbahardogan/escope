import {recurringTool} from './recurring.js'
import {pressureKinds} from './pressure.js'
import {allClusters} from './overview.js'
import {measures,roles,healthLabels,series,vectorCacheMetric} from './model.js'
import {defaultFilters} from './graph.js'
import {metricTabs,sortable} from './metrics.js'
import {issueSeverities} from './issues.js'
import {reports} from './thread-model.js'

export const intervals={5:'5s',10:'10s',30:'30s',60:'1m',0:'Off'}
export const views=['topology','metrics','issues','tools']
export const defaultTable=tab=>({tab,scope:'user',query:'',page:0,sort:'',dir:1})
export const defaultInterval=10
export const defaultMetric='cpu'
export const clusterViews={[defaultMetric]:'Incidents',pressure:'Request pressure',[vectorCacheMetric]:'Vector cache'}

export function readRoute(hash,entries) {
  const p=new URLSearchParams(hash.replace(/^#/,''))
  const get=k=>p.get(k) || ''
  const alias=p.get('cluster')
  const match=entries.find(e=>e.alias===alias)
  const id=match?.id ?? (entries.length===1 && !p.has('all') ? 0 : allClusters)
  const fleet=id===allClusters
  if (alias!=null && !match) return readRoute('',entries)
  const view=views.includes(get('view')) && !(fleet && get('view')==='tools') ? get('view') : 'topology'
  const filters=defaultFilters()
  if (!fleet) {
    if (get('layer')==='indices') filters.layer='indices'
    filters.warnings=get('issues')==='1'
    if (p.has('roles')) filters.roles=new Set(get('roles').split(',').filter(k=>Object.hasOwn(roles,k) || /^role:[\w-]+$/.test(k)))
  }
  const tab=!fleet && metricTabs.includes(get('tab')) ? get('tab') : 'overview'
  const grid=defaultTable(tab)
  if (view==='metrics' && ['indices','shards'].includes(tab) && ['all','user','system'].includes(get('scope'))) grid.scope=get('scope')
  else if (view==='topology' && ['all','user','system'].includes(get('scope'))) grid.scope=get('scope')
  if (tab!=='overview') {
    grid.query=get('q')
    if (sortable(tab,get('sort'))) {
      grid.sort=get('sort')
      grid.dir=get('dir')==='desc' ? -1 : 1
    }
    const page=Number(get('page'))
    if (Number.isSafeInteger(page) && page>0) grid.page=page-1
  }
  const selection={}
  if (view==='issues') {
    if (issueSeverities.includes(get('severity'))) selection.severity=get('severity')
    if (fleet && entries.some(e=>e.alias===get('connection'))) selection.issueCluster=get('connection')
    selection.issueSearch=get('q')
  }
  if (view==='tools') {
    selection.tool=get('tool')
    selection.index=get('index')
    if (selection.tool==='distribution' && ['unplaced','stacked','gaps'].includes(get('distFilter'))) selection.distFilter=get('distFilter')
    if (selection.tool==='calculator') selection.vector=get('field')
    if (selection.tool==='calculator' && get('scope')==='all') selection.shared=true
    selection.schema=get('schema')
    selection.series=get('series')
    if (['cachePeak','gcPressurePeak','jvm'].includes(selection.series)) selection.historyNode=get('node')
    selection.range=get('range')
    if (selection.tool===recurringTool || selection.tool==='history' && selection.series==='jvm') {
      if (get('groupBy')==='pattern') selection.groupBy='pattern'
      if (/^[0-9a-f]+$/.test(get('fingerprint'))) selection.fingerprint=get('fingerprint')
      if (/^(?:100|[0-9]{1,2})$/.test(get('minCPU'))) selection.minCPU=Number(get('minCPU'))
    }
  }
  if (!fleet && view==='topology' && get('resource').startsWith('node:') && get('panel')==='cache') selection.cache=true
  if (view!=='tools' && Object.hasOwn(pressureKinds,get('pressure')) && (!fleet || entries.some(e=>e.alias===get('target')))) {
    selection.pressure={kind:get('pressure'),alias:fleet?get('target'):entries[id].alias,node:get('node'),source:get('source')}
  } else if (get('dialog')==='threads' && view==='metrics' && !fleet) selection.dialog='threads'
  else if (['topology','metrics'].includes(view) && (Object.hasOwn(series,get('chart')) || !fleet && view==='topology' && get('resource').startsWith('node:') && get('chart')==='jvm')) selection.chart=get('chart')
  const at=Number(get('sample'))
  if ((selection.chart==='jvm' || selection.tool==='history' && selection.series==='jvm') && Number.isSafeInteger(at) && at>0) selection.sampleAt=at
  if (Object.hasOwn(reports,get('mode'))) selection.mode=get('mode')
  selection.threadNode=get('threadNode')
  selection.history=get('history')==='1'
  return {id,view,grid,selection,filters,focus:!fleet && view==='topology' && get('resource') || 'cluster',
    metric:Object.hasOwn(fleet?clusterViews:measures,get('metric'))?get('metric'):defaultMetric,
    interval:Object.hasOwn(intervals,get('interval'))?Number(get('interval')):defaultInterval,
    status:fleet && get('status')!=='pending' && Object.hasOwn(healthLabels,get('status'))?get('status'):'',
    expanded:view==='topology' && get('expanded')==='1'}
}

export function routeHash({entries,id,view,focus,filters,metric,status,grid,interval,expanded,selection}) {
  const p=new URLSearchParams()
  const fleet=id===allClusters
  if (!fleet) p.set('cluster',entries[id].alias)
  else if (entries.length===1) p.set('all','1')
  if (view!=='topology') p.set('view',view)
  if (interval!==defaultInterval) p.set('interval',interval)
  if (fleet && metric!==defaultMetric && view==='topology') p.set('metric',metric)
  if (fleet && status && view==='topology') p.set('status',status)
  if (!fleet && view==='topology') {
    if (focus!=='cluster') p.set('resource',focus)
    if (selection.cache && focus.startsWith('node:')) p.set('panel','cache')
    if (metric!==defaultMetric) p.set('metric',metric)
    if (filters.layer!=='nodes') p.set('layer',filters.layer)
    if (filters.warnings) p.set('issues','1')
    const enabled=[...filters.roles].sort().join(',')
    if (enabled!=='data') p.set('roles',enabled)
  }
  if (view==='topology' && expanded) p.set('expanded','1')
  if (view==='metrics' && !fleet && grid.tab!=='overview') {
    p.set('tab',grid.tab)
    if (['indices','shards'].includes(grid.tab) && grid.scope && grid.scope!=='user') p.set('scope',grid.scope)
    if (grid.query) p.set('q',grid.query)
    if (grid.page) p.set('page',grid.page+1)
    if (grid.sort) p.set('sort',grid.sort)
    if (grid.dir<0) p.set('dir','desc')
  }
  if (view==='issues') {
    if (selection.severity) p.set('severity',selection.severity)
    if (fleet && selection.issueCluster) p.set('connection',selection.issueCluster)
    if (selection.issueSearch) p.set('q',selection.issueSearch)
  }
  if (view==='tools') {
    p.set('tool',selection.tool)
    if (selection.index) p.set('index',selection.index)
    if (selection.tool==='distribution' && selection.distFilter && selection.distFilter!=='all') p.set('distFilter',selection.distFilter)
    if (selection.tool==='calculator' && selection.vector) p.set('field',selection.vector)
    if (selection.tool==='calculator' && selection.shared) p.set('scope','all')
    if (selection.tool==='schema' && selection.schema && selection.schema!=='mapping') p.set('schema',selection.schema)
    if (selection.tool===recurringTool || selection.tool==='history' && selection.series==='jvm') {
      if (selection.groupBy==='pattern') p.set('groupBy','pattern')
      if (selection.fingerprint) p.set('fingerprint',selection.fingerprint)
      if (selection.minCPU!=null) p.set('minCPU',selection.minCPU)
    }
    if (selection.tool==='history') {
      if (selection.series && selection.series!=='heap') p.set('series',selection.series)
      if (['cachePeak','gcPressurePeak','jvm'].includes(selection.series) && selection.historyNode) p.set('node',selection.historyNode)
      if (selection.range && selection.range!=='0') p.set('range',selection.range)
    }
  }
  if (selection.pressure) {
    const {kind,alias,node,source}=selection.pressure
    p.set('pressure',kind)
    if (fleet) p.set('target',alias)
    if (node) p.set('node',node)
    if (source) p.set('source',source)
  }
  if (selection.dialog) p.set('dialog',selection.dialog)
  if (selection.chart) p.set('chart',selection.chart)
  if ((selection.chart==='jvm' || selection.tool==='history' && selection.series==='jvm') && selection.sampleAt) p.set('sample',selection.sampleAt)
  if (selection.tool==='threads' || selection.dialog==='threads' || (!fleet && view==='topology' && (focus==='cluster' || focus.startsWith('node:')))) {
    if (selection.threadNode) p.set('threadNode',selection.threadNode)
    if (selection.mode && selection.mode!=='cpu') p.set('mode',selection.mode)
    if (selection.history) p.set('history','1')
  }
  return p.size ? '#'+p : ''
}
