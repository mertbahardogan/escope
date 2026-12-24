export const reports = {cpu:'CPU', wait:'Wait', block:'Blocked', mem:'Memory'}
export const highShare = 80
export const elevatedShare = 50
export function workerIdentity(name) {
  return name.match(/\[(T#\d+)\]/)?.[1] || name.replace(/^elasticsearch\[[^\]]+\]\[([^\]]+)\]$/, '$1')
}

export const workerKey=t=>JSON.stringify([t.nodeID || t.node,t.session,t.name,t.mode])
export const recurringSamples=2
const maxGapPeriods=2,manualGapSeconds=60,millisPerSecond=1000
export const cpuSampleGap=period=>(period*maxGapPeriods || manualGapSeconds)*millisPerSecond
export function cpuSample(report,previous,at=Date.now()) {
  const rows=report.rows.filter(t=>t.mode==='cpu').map(t=>({...t}))
  const streaks=new Map(),recurring=new Map(),blocks=new Set(report.nodes)
  for (const t of rows) {
    if (t.value<highShare || !t.node) continue
    const key=workerKey(t)
    t.streak=(previous?.streaks?.get(key) || 0)+1
    streaks.set(key,t.streak)
    t.repeated=t.streak>=recurringSamples
    if (!t.repeated) continue
    const id=t.nodeID || t.node
    if (!recurring.has(id)) recurring.set(id,[])
    recurring.get(id).push(t)
  }
  return {at,report,rows,blocks,streaks,recurring}
}
