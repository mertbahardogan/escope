import {$,esc,icon} from './ui.js'
import {options} from './workbench.js'
import {recurringTool} from './recurring.js'
import {diagnostics} from './diagnostics.js'
import {incidentActions} from './incident-actions.js'
import {indexTools} from './index-tools.js'
import {operations} from './operations.js'

const panels = [
  ['Diagnostics',diagnostics,[
    ['checks','Health checks','metrics'], [incidentActions,'Incident actions','critical'], ['threads','Hot threads','cpu'], [recurringTool,'Recurring queries','search'], ['distribution','Distribution','topology'],
    ['segments','Segments & Lucene','index'], ['system','System indices','disk'], ['history','History','clock']
  ]],
  ['Inspect data',indexTools,[
    ['schema','Index schema','index'], ['disk','Disk usage','disk'], ['fields','Field queries','search'], ['docvalues','Doc values','data'], ['analyze','Analyze text','doc'], ['vectors','Term vectors','bars']
  ]],
  ['Manage',operations,[
    ['calculator','Calculator','shard'], ['record','Recording & logs','clock'], ['hosts','Connections','cluster']
  ]]
]
  const items=panels.flatMap(([,render,tools])=>tools.map(([id,label,symbol])=>({id:typeof id==='function'?'incident':id,label,symbol,render:typeof id==='function'?id:render})))
let active
export const currentTool = () => active?.id
export function closeTools() {
  active?.controller.abort()
  active=null
  $('workbench').replaceChildren()
  $('workbench').hidden=true
}
export function updateTools() {
  active?.update?.()
}

export function openTools(id,entry,index,sample,selection={},changed=()=>{}) {
  const root=$('workbench')
  const menuOffset=root.querySelector('.tool-menu')?.scrollTop ?? 0
  closeTools()
  const found=items.find(i=>i.id===id)
  const selected=found || items[0]
  if (selected.render!==indexTools && selected.id!=='calculator' && selected.id!=='incident') delete selection.index
  const available=entry.id==null ? [items.find(item=>item.id==='hosts')] : items
  root.hidden=false
  root.innerHTML=`<div class="tool-menu">${panels.map(([label,,tools])=>`<h4>${label}</h4>${tools.map(([key,name,symbol])=>{
    const toolId=typeof key==='function'?'incident':key
    return `<button data-tool="${toolId}" ${selected.id===toolId?'aria-current="page"':''}>${icon(symbol,16)}${name}</button>`
  }).join('')}`).join('')}</div>
    <article><select aria-label="Select tool" id="tool-choice">${options(available.map(i=>[i.id,i.label]),selected.id)}</select>
    <div class="tool-title"><div class="tool-title-left"><button type="button" class="control tool-back" data-back aria-label="Go back">${icon('back',15)} Back</button><div><small>${esc(entry.label)}</small><h1>${selected.label}</h1></div></div></div>
    <div class="tool-status" role="status"></div><div class="tool-content"></div></article>`
  const menu=root.querySelector('.tool-menu')
  menu.hidden=entry.id==null
  menu.scrollTop=menuOffset
  menu.querySelector('[aria-current]').scrollIntoView({block:'nearest'})
  const content=root.querySelector('.tool-content')
  const notice=root.querySelector('.tool-status')
  const controller=new AbortController(), signal=controller.signal
  const el=key=>content.querySelector('#'+key)
  const handlers=new Map()
  const on=(key,fn)=>handlers.set(key,fn)
  const tell=(msg,error=false)=>{
    notice.innerHTML=msg?icon(error?'critical':'check',16)+esc(msg):''
    notice.classList.toggle('failure',error)
    if (error) notice.scrollIntoView({block:'nearest'})
  }
  let busy=false
  async function run(fn,button) {
    if (!fn || busy || signal.aborted) return
    busy=true
    button?.setAttribute('aria-busy','true')
    content.setAttribute('aria-busy','true')
    tell('')
    try { await fn() }
    catch (e) { if (!signal.aborted) tell(e.message,true) }
    finally {
      busy=false
      button?.removeAttribute('aria-busy')
      content.removeAttribute('aria-busy')
    }
  }
  async function call(action,body={}) {
    signal.throwIfAborted()
    const headers={'Content-Type':'application/json'}
    if (entry.catalog) headers['X-Escope-Catalog']=entry.catalog
    const res=await fetch('/api/tools/'+action,{method:'POST',headers,body:JSON.stringify({Cluster:entry.id,...body}),signal})
    if (!res.ok) throw Error(await res.text())
    return res.json()
  }
  const ctx={id:selected.id,entry,index,sample,controller,signal,content,el,call,on,run,tell,selection,
    changed:()=>{if (!signal.aborted) changed()},
    value:key=>el(key).value.trim()}
  active=ctx
  root.onclick=e=>{
    const button=e.target.closest('[data-action]')
    if (button) run(handlers.get(button.dataset.action),button)
  }
  $('tool-choice').onchange=e=>root.querySelector(`[data-tool="${e.target.value}"]`).click()
  run(()=>selected.render(ctx)).then(()=>{
    if (id && !found && !signal.aborted) tell(`Unknown tool "${id}". Showing ${selected.label} instead.`, true)
  })
}
