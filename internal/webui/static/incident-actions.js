import {esc,getIncludeSystem,setIncludeSystem} from './ui.js'
import {action,box,choose,field,group,options,stats} from './workbench.js'

const actions = [
  ['index.number_of_replicas', 'Set replicas', 'Change replica shard count (0–10). Useful for instantly resolving yellow unassigned replicas or freeing disk.'],
  ['index.refresh_interval', 'Set refresh interval', 'Adjust refresh interval (e.g. -1 to pause refresh during recovery/bulk, or 30s / 5s / 1s).']
]

const split = text => text.split(',').map(s => s.trim()).filter(Boolean)

function previewPayload(key, rawValue) {
  const v = String(rawValue ?? '').trim()
  if (key === 'index.number_of_replicas') return {[key]: /^\d+$/.test(v) ? Number(v) : v}
  return {[key]: v}
}

export async function incidentActions(ctx) {
  const {entry,content,el,on,call,tell,index}=ctx
  const indices = entry.data?.indices || []
  const sysMap = entry.data?.cluster.raw.SystemIndices || {}
  const isSys = name => sysMap[name] === true || String(name || '').startsWith('.')
  let includeSystem = getIncludeSystem()
  let currentSettings = null

  const getTargets = () => {
    const filtered = includeSystem ? indices : indices.filter(i => !isSys(i.name))
    const names = filtered.map(i => i.name)
    const aliases = filtered.flatMap(i => split(i.raw.Alias || '')).filter(a => a !== '-')
    return {names, targets: [...new Set([...names, ...aliases])]}
  }

  const initial = getTargets()
  const defaultIdx = index || initial.names[0] || ''

  content.innerHTML = `<div class="incident-grid">
    <div class="incident-left">
      ${box('Live index action',
        group(
          choose('inc-index','Index or alias',initial.targets.map(t=>[t,t]),defaultIdx),
          `<button type="button" id="inc-sys-toggle" class="control sys-toggle" aria-pressed="${includeSystem}"><span class="sys-dot" aria-hidden="true"></span>Include system indices</button>` +
          action('inc-load','Load current')
        ) +
        `<div id="inc-current"></div>` +
        group(choose('inc-setting','Action',actions.map(([k,label])=>[k,label]),'index.number_of_replicas')) +
        `<p id="inc-help" class="dv-note"></p>` +
        `<div id="inc-value-wrap"></div>` +
        `<label class="tick inc-confirm"><input id="inc-confirm" type="checkbox">I confirm applying this change to the live Elasticsearch cluster</label>` +
        group(action('inc-apply','Apply setting','primary'))
      )}
    </div>
    <div class="incident-right">
      ${box('Request preview',
        `<div class="dv-query-head"><code id="inc-endpoint">PUT /${esc(defaultIdx || '<index>')}/_settings</code><button type="button" class="control" id="inc-copy">Copy JSON</button></div>
         <pre id="inc-preview" class="inc-preview"></pre>
         <div id="inc-result"></div>`
      )}
    </div>
  </div>`

  const sysToggle = el('inc-sys-toggle')
  const settingSel = el('inc-setting')
  const confirmBox = el('inc-confirm')
  const applyBtn = content.querySelector('[data-action="inc-apply"]')

  const currentValueFor = key => {
    if (!currentSettings) return '—'
    if (key === 'index.number_of_replicas') return currentSettings.number_of_replicas
    if (key === 'index.refresh_interval') return currentSettings.refresh_interval
    return '—'
  }

  const getNewValue = () => el('inc-new-value')?.value.trim() ?? ''

  function updatePreview() {
    const idx = ctx.value('inc-index') || '<index>'
    const key = settingSel.value
    const payload = previewPayload(key, getNewValue())
    const jsonText = JSON.stringify(payload, null, 2)
    el('inc-endpoint').textContent = `PUT /${idx}/_settings`
    el('inc-preview').textContent = jsonText
    applyBtn.disabled = !confirmBox.checked || !ctx.value('inc-index')
  }

  function renderValueInput() {
    const key = settingSel.value
    const meta = actions.find(([k]) => k === key)
    el('inc-help').textContent = meta?.[2] || ''
    const cur = currentValueFor(key)
    const wrap = el('inc-value-wrap')
    if (key === 'index.number_of_replicas') {
      wrap.innerHTML = group(field('inc-new-value',`New value (current: ${cur})`,cur !== '—' ? cur : '0','type="number" min="0" max="10" step="1"'))
    } else {
      wrap.innerHTML = group(field('inc-new-value',`New value (current: ${cur})`,cur !== '—' ? cur : '1s','placeholder="-1, 1s, 5s, 30s"'))
    }
    const input = el('inc-new-value')
    input.addEventListener('input', updatePreview)
    input.addEventListener('change', updatePreview)
    confirmBox.checked = false
    updatePreview()
  }

  async function loadCurrent() {
    const Index = ctx.value('inc-index')
    if (!Index) {
      currentSettings = null
      el('inc-current').innerHTML = ''
      renderValueInput()
      return
    }
    currentSettings = await call('incident-settings', {Index})
    if (Index !== ctx.value('inc-index')) return
    el('inc-current').innerHTML = stats([
      ['Replicas', currentSettings.number_of_replicas],
      ['Refresh', currentSettings.refresh_interval]
    ])
    renderValueInput()
  }

  sysToggle.onclick = () => {
    includeSystem = !includeSystem
    setIncludeSystem(includeSystem)
    sysToggle.setAttribute('aria-pressed', String(includeSystem))
    const list = getTargets().targets
    const prev = ctx.value('inc-index')
    el('inc-index').innerHTML = options(list.map(t=>[t,t]), list.includes(prev) ? prev : list[0])
    ctx.run(loadCurrent)
  }

  settingSel.onchange = renderValueInput
  confirmBox.onchange = updatePreview
  el('inc-index').onchange = () => {
    updatePreview()
    ctx.run(loadCurrent)
  }
  el('inc-copy').onclick = () => {
    if (navigator.clipboard) {
      const text = `${el('inc-endpoint').textContent}\n${el('inc-preview').textContent}`
      navigator.clipboard.writeText(text).then(() => tell('Request copied to clipboard.'))
    }
  }

  on('inc-load', loadCurrent)
  on('inc-apply', async () => {
    const Index = ctx.value('inc-index')
    const Field = settingSel.value
    const Value = getNewValue()
    if (!Index) throw Error('Enter an index or alias.')
    if (!confirmBox.checked) throw Error('Check the confirmation box before applying.')
    const res = await call('incident-apply', {Index, Field, Value, Confirm: true})
    el('inc-result').innerHTML = `<pre class="inc-preview inc-response">${esc(JSON.stringify(res, null, 2))}</pre>`
    tell(`Updated ${Field} = ${Value} on ${Index}.`)
    await loadCurrent()
  })

  renderValueInput()
  if (defaultIdx) await loadCurrent()
}
