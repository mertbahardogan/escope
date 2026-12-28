import {esc,getIncludeSystem,setIncludeSystem,copyText} from './ui.js'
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
  const {entry,content,el,on,call,tell,index,selection,changed}=ctx
  const indices = entry.data?.indices || []
  const sysMap = entry.data?.cluster.raw.SystemIndices || {}
  const isSys = name => sysMap[name] === true || String(name || '').startsWith('.')
  let includeSystem = getIncludeSystem()
  let currentSettings = null
  let loadedFor = ''
  let requestSeq = 0

  const getTargets = () => {
    const filtered = includeSystem ? indices : indices.filter(i => !isSys(i.name))
    const names = filtered.map(i => i.name)
    const aliases = filtered.flatMap(i => split(i.raw.Alias || '')).filter(a => a !== '-')
    return {names, targets: [...new Set([...names, ...aliases])]}
  }

  const initial = getTargets()
  const requestedIdx = index || selection?.index || ''
  const defaultIdx = requestedIdx ? (initial.targets.includes(requestedIdx) ? requestedIdx : '') : (initial.names[0] || '')
  const selectOptions = list => [['', 'Select an index…'], ...list.map(t => [t, t])]

  content.innerHTML = `<div class="incident-grid">
    <div class="incident-left">
      ${box('Live index action',
        group(
          choose('inc-index','Index or alias',selectOptions(initial.targets),defaultIdx),
          `<button type="button" id="inc-sys-toggle" class="control sys-toggle" aria-pressed="${includeSystem}" aria-label="Include system indices" title="Include system indices"><span>System indices</span><span class="sys-dot" aria-hidden="true"></span></button>` +
          action('inc-load','Load current')
        ) +
        `<div id="inc-current"></div>` +
        `<div id="inc-backing"></div>` +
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
  const indexSel = el('inc-index')
  const settingSel = el('inc-setting')
  const confirmBox = el('inc-confirm')
  const applyBtn = content.querySelector('[data-action="inc-apply"]')

  if (requestedIdx && !defaultIdx) {
    tell(`Requested target "${requestedIdx}" is not available under the current filter. Select an index explicitly.`, true)
  }

  const currentValueFor = key => {
    if (!currentSettings) return '—'
    if (key === 'index.number_of_replicas') return currentSettings.number_of_replicas
    if (key === 'index.refresh_interval') return currentSettings.refresh_interval
    return '—'
  }

  const getNewValue = () => el('inc-new-value')?.value.trim() ?? ''

  function clearTargetState() {
    currentSettings = null
    loadedFor = ''
    el('inc-current').innerHTML = ''
    el('inc-backing').innerHTML = ''
    el('inc-result').innerHTML = ''
    confirmBox.checked = false
  }

  function updatePreview() {
    const idx = ctx.value('inc-index')
    const key = settingSel.value
    const payload = previewPayload(key, getNewValue())
    const jsonText = JSON.stringify(payload, null, 2)
    el('inc-endpoint').textContent = `PUT /${idx || '<index>'}/_settings`
    el('inc-preview').textContent = jsonText
    const ready = Boolean(idx && currentSettings && loadedFor === idx && confirmBox.checked)
    applyBtn.disabled = !ready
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
    const onValueChange = () => {
      confirmBox.checked = false
      updatePreview()
    }
    input.addEventListener('input', onValueChange)
    input.addEventListener('change', onValueChange)
    confirmBox.checked = false
    updatePreview()
  }

  function renderBacking(settings) {
    const backing = settings?.backing_indices || []
    if (!settings?.is_alias && backing.length <= 1) {
      el('inc-backing').innerHTML = ''
      return
    }
    const rows = backing.map(b => `<tr><td>${esc(b.index)}</td><td>${esc(b.number_of_replicas)}</td><td>${esc(b.refresh_interval)}</td></tr>`).join('')
    el('inc-backing').innerHTML = `<div class="inc-alias-note"><strong>Alias affects ${backing.length} index${backing.length === 1 ? '' : 'es'}:</strong><div class="table-wrap key-table"><table><thead><tr><th>Backing index</th><th>Replicas</th><th>Refresh</th></tr></thead><tbody>${rows}</tbody></table></div></div>`
  }

  async function loadCurrent() {
    const seq = ++requestSeq
    const Index = ctx.value('inc-index')
    clearTargetState()
    updatePreview()
    if (!Index) {
      renderValueInput()
      return
    }
    try {
      const loaded = await call('incident-settings', {Index})
      if (seq !== requestSeq || Index !== ctx.value('inc-index')) return
      currentSettings = loaded
      loadedFor = Index
      el('inc-current').innerHTML = stats([
        ['Replicas', currentSettings.number_of_replicas],
        ['Refresh', currentSettings.refresh_interval]
      ])
      renderBacking(currentSettings)
      renderValueInput()
    } catch (err) {
      if (seq !== requestSeq || Index !== ctx.value('inc-index')) return
      clearTargetState()
      renderValueInput()
      throw err
    }
  }

  sysToggle.onclick = () => {
    includeSystem = !includeSystem
    setIncludeSystem(includeSystem)
    sysToggle.setAttribute('aria-pressed', String(includeSystem))
    const list = getTargets().targets
    const prev = ctx.value('inc-index')
    const keep = list.includes(prev) ? prev : ''
    indexSel.innerHTML = options(selectOptions(list), keep)
    if (selection) {
      selection.index = keep
      changed?.()
    }
    ctx.run(loadCurrent)
  }

  settingSel.onchange = renderValueInput
  confirmBox.onchange = updatePreview
  indexSel.onchange = () => {
    const next = ctx.value('inc-index')
    if (selection) {
      selection.index = next
      changed?.()
    }
    clearTargetState()
    updatePreview()
    ctx.run(loadCurrent)
  }
  el('inc-copy').onclick = async () => {
    const text = `${el('inc-endpoint').textContent}\n${el('inc-preview').textContent}`
    const ok = await copyText(text)
    tell(ok ? 'Request copied to clipboard.' : 'Clipboard unavailable — select and copy the JSON manually.', !ok)
  }

  on('inc-load', loadCurrent)
  on('inc-apply', async () => {
    const Index = ctx.value('inc-index')
    const Field = settingSel.value
    const Value = getNewValue()
    if (!Index || !currentSettings || loadedFor !== Index) throw Error('Load current settings for this target first.')
    if (!confirmBox.checked) throw Error('Check the confirmation box before applying.')
    const Fields = (currentSettings.backing_indices || []).map(b => b.index)
    const res = await call('incident-apply', {Index, Field, Value, Fields, Confirm: true})
    el('inc-result').innerHTML = `<pre class="inc-preview inc-response">${esc(JSON.stringify(res, null, 2))}</pre>`
    if (res.acknowledged === true) {
      tell(`Updated ${Field} = ${Value} on ${Index}.`)
    } else if (res.outcome === 'not_acknowledged') {
      tell(`Update was not acknowledged by Elasticsearch for ${Index}.`, true)
    } else {
      tell(res.message || `Update outcome is uncertain for ${Index}; verify current settings.`, true)
    }
    if (res.settings) {
      currentSettings = res.settings
      loadedFor = Index
      el('inc-current').innerHTML = stats([
        ['Replicas', currentSettings.number_of_replicas],
        ['Refresh', currentSettings.refresh_interval]
      ])
      renderBacking(currentSettings)
      confirmBox.checked = false
      updatePreview()
    } else {
      await loadCurrent()
    }
  })

  renderValueInput()
  if (defaultIdx) return loadCurrent()
}
