import test from 'node:test'
import assert from 'node:assert/strict'
import {readRoute,routeHash} from './static/routes.js'
import {allClusters} from './static/overview.js'

const entries=[{alias:'prod & east',id:0},{alias:'all',id:1}]
const encode=state=>routeHash({...state,entries})

test('bookmarks identify a connection by alias and round-trip graph state and shard keys',()=>{
  const state=readRoute('#cluster=prod+%26+east&interval=0&metric=cpu&roles=data,role:ml&issues=1&expanded=1',entries)
  state.focus='shard:'+JSON.stringify(['events + #1','0','r','data & east'])+':0'
  const hash=encode(state)
  const moved=readRoute(hash,[{alias:'all',id:0},{alias:'prod & east',id:1}])
  assert.deepEqual(moved,{...state,id:1})
  assert.equal(readRoute('#cluster=all',entries).id,1)
  assert.equal(readRoute('#cluster=all',entries).metric,'cpu')
  assert.equal(readRoute('#cluster=removed&view=tools&tool=hosts',entries).id,allClusters)
  assert.equal(readRoute('',entries.slice(0,1)).id,0)
  assert.equal(readRoute('#all=1',entries.slice(0,1)).id,allClusters)
  assert.equal(readRoute('#cluster=all&roles=',entries).filters.roles.size,0)
})

test('metrics, tools and thread selection survive navigation without serializing form data',()=>{
  for (const tail of [
    'view=tools&tool=calculator&scope=all',
    'view=tools&tool=recurring-queries&fingerprint=01bdfae342&minCPU=0',
    'view=tools&tool=recurring-queries&groupBy=pattern&fingerprint=011234abcd&minCPU=5',
    'view=tools&tool=history&fingerprint=01bdfae342&minCPU=75&series=jvm&node=es-id&sample=1773100000000',
    'view=tools&tool=calculator&index=items&field=items%2Fdetails.embedding',
    'view=metrics&tab=caches','view=metrics&tab=indices&scope=user&q=foo%26bar&page=2&sort=Documents&dir=desc',
    'resource=node%3Adata-west&panel=cache','resource=node%3Adata-west&chart=cachePeak',
    'view=tools&tool=history&series=cachePeak&node=es-id&range=60',
    'view=tools&tool=history&series=jvm&node=es-id&range=30','resource=node%3Adata-west&chart=jvm',
    'resource=node%3Adata-west&chart=jvm&sample=1773100000000','view=tools&tool=history&series=jvm&node=es-id&sample=1773100000000',
    'view=tools&tool=history&series=gcPressurePeak&node=es-id&range=60','metric=gcPressure','resource=node%3Adata-west&chart=gcPressure',
    'resource=node%3Adata-east&mode=wait&history=1','view=tools&tool=schema&index=orders&schema=settings',
    'view=tools&tool=threads&threadNode=data-east&history=1','view=tools&tool=history&series=cpu&range=30',
    'view=metrics&dialog=threads&mode=mem','chart=heap','mode=wait&history=1','metric=heap','metric=vector-cache'
  ]) {
    const hash='#cluster=all&'+tail
    const state=readRoute(hash,entries)
    state.selection.password='secret'
    state.selection.text='query text'
    assert.equal(encode(state),hash)
  }
})

test('invalid route values fall back to known options',()=>{
  const state=readRoute('#cluster=all&view=metrics&tab=nodes&scope=system&sort=constructor&page=-1&mode=toString&interval=2&metric=bad',entries)
  assert.equal(encode(state),'#cluster=all&view=metrics&tab=nodes')
  assert.equal(state.selection.mode,undefined)
  assert.equal(state.grid.sort,'')
  assert.equal(state.interval,10)
  assert.equal(readRoute('#view=tools&tool=hosts',entries).view,'topology')
})

test('issue filters survive refresh and only use known severity and connection values',()=>{
  const hash='#view=issues&severity=yellow&connection=prod+%26+east&q=data-east'
  assert.equal(encode(readRoute(hash,entries)),hash)
  assert.equal(encode(readRoute('#view=issues&severity=unknown&connection=missing',entries)),'#view=issues')
  assert.equal(encode(readRoute('#cluster=all&view=issues&severity=red&connection=all',entries)),'#cluster=all&view=issues&severity=red')
})

test('the fleet opens on incidents and bookmarks the dedicated vector comparison',()=>{
  assert.equal(readRoute('',entries).metric,'cpu')
  assert.equal(encode(readRoute('#metric=heap',entries)),'')
  assert.equal(encode(readRoute('#metric=pressure',entries)),'#metric=pressure')
  assert.equal(encode(readRoute('#chart=jvm',entries)),'')
  assert.equal(encode(readRoute('#metric=vector-cache',entries)),'#metric=vector-cache')
})

test('counter history restores cluster, node and selected source',()=>{
  for (const hash of [
    '#pressure=trips&target=prod+%26+east&node=xyz&source=%5B%22xyz%22%2C%22trips%22%2C%22parent%22%5D',
    '#cluster=all&resource=node%3Adata-a&pressure=rejected&node=a',
    '#view=issues&connection=all&pressure=trips&target=all'
  ]) assert.equal(encode(readRoute(hash,entries)),hash)
  assert.equal(encode(readRoute('#pressure=trips&target=removed',entries)),'')
  assert.equal(encode(readRoute('#pressure=constructor&target=all',entries)),'')
})
