import {esc,icon,number} from './ui.js'

export const action = (id,label,style='') => `<button type="button" data-action="${id}" class="control ${style}">${label}</button>`
export const group = (body,actions) => `<div class="inputs">${body}${actions?`<div class="input-actions">${actions}</div>`:''}</div>`
export const field = (id,label,value='',attrs='') => `<label>${label}<input id="${id}" value="${esc(value)}" ${attrs}></label>`
export const check = (id,label) => `<label class="tick"><input id="${id}" type="checkbox">${label}</label>`
export const options = (items,selected) => items.map(item => {
  const [key,label] = Array.isArray(item) ? item : [item,item]
  return `<option value="${esc(key)}" ${key===selected?'selected':''}>${esc(label)}</option>`
}).join('')
export const choose = (id,label,items,selected) => `<label>${label}<select id="${id}">${options(items,selected)}</select></label>`
export const box = (heading,body) => `<section class="tool-box">${heading?`<h3>${heading}</h3>`:''}${body}</section>`
export const stats = rows => `<div class="facts">${rows.map(([label,value,tone])=>`<div><small>${esc(label)}</small><b${tone?` class="${esc(tone)}"`:''}>${esc(value)}</b></div>`).join('')}</div>`
export const resource = entity => ({text:entity.name,key:entity.key})
export const quantity = (value,format,tone='') => ({text:format(value),value,tone:tone===true?'red':tone})
const pageSize = 50
const collator = new Intl.Collator('en',{numeric:true,sensitivity:'base'})
const value = cell => cell?.value ?? cell?.text ?? cell ?? ''
function cellHTML(cell) {
  if (cell?.tone) return `<span class="measure ${esc(cell.tone)}">${esc(cell.text)}</span>`
  if (cell?.share!=null) {
    const level=cell.share ? 14+Math.round(cell.share*55) : 0
    const tone=cell.missing?'red':cell.state==='stacked'?'gold':'mint'
    const stateClass=cell.state?` placement-${esc(cell.state)}`:''
    const tip=cell.title?` title="${esc(cell.title)}"`:''
    const copies=cell.copies?` data-copies="${esc(cell.copies)}"`:''
    return `<span class="placement ${tone}${stateClass}" style="--level:${level}%"${tip}${copies}>${esc(cell.text)}</span>`
  }
  if (cell?.key) return `<button data-key="${esc(cell.key)}">${esc(cell.text)}</button>`
  return esc(cell?.text ?? cell ?? '—')
}

export function grid(target,headers,rows,filter=true) {
  let page=0, sort=-1, direction=1, query=''
  target.innerHTML = (filter ? `<div class="tool-filter">${icon('search',15)}<input type="search" placeholder="Filter rows…" aria-label="Filter rows"></div>` : '')+'<div></div>'
  const body = target.lastElementChild
  function draw() {
    const offset=body.querySelector('.table-wrap')?.scrollLeft
    const shown = query ? rows.filter(row=>row.some(c=>String(c?.text ?? c ?? '').toLowerCase().includes(query))) : [...rows]
    if (sort>=0) shown.sort((a,b)=>{
      const x=value(a[sort]), y=value(b[sort])
      return direction * (typeof x==='number' && typeof y==='number' ? x-y : collator.compare(x,y))
    })
    const from=page*pageSize
    body.innerHTML = `<div class="table-wrap key-table"><table><thead><tr>${headers.map((h,i)=>`<th aria-sort="${i===sort?(direction===1?'ascending':'descending'):'none'}"><button data-col="${i}">${esc(h)} ${i===sort ? (direction===1?'↑':'↓'):''}</button></th>`).join('')}</tr></thead>
      <tbody>${shown.slice(from,from+pageSize).map(row=>`<tr>${row.map(c=>`<td>${cellHTML(c)}</td>`).join('')}</tr>`).join('')}</tbody></table></div>
      <div class="pager">${shown.length ? `${from+1}–${Math.min(from+pageSize,shown.length)} of ${number(shown.length)}` : 'No matching rows'}
      ${shown.length>pageSize ? `<button class="control" data-move="-1" ${!page?'disabled':''}>Previous</button>
      <button class="control" data-move="1" ${from+pageSize>=shown.length?'disabled':''}>Next</button>`:''}</div>`
    if (offset) body.querySelector('.table-wrap').scrollLeft=offset
  }
  target.oninput=e=>{query=e.target.value.toLowerCase(); page=0; draw()}
  body.onclick=e=>{
    const d=e.target.closest('button')?.dataset
    if (d?.col!=null) {
      direction=sort===+d.col?-direction:1
      sort=+d.col
      page=0
    } else if (d?.move) page+=+d.move
    else return
    draw()
    if (d.col!=null) body.querySelector(`[data-col="${sort}"]`).focus({preventScroll:true})
  }
  draw()
}

export function download(name,content) {
  const link=document.createElement('a')
  link.href=URL.createObjectURL(new Blob([content],{type:'text/plain;charset=utf-8'}))
  link.download=name
  link.click()
  setTimeout(()=>URL.revokeObjectURL(link.href),1000)
}
