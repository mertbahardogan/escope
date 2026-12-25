export function snapshot(id=0,At=0) {
  const names=['master','ingest','data-east','data-west','data-north','data-south','data-warm']
  const Nodes=names.map((Name,i)=>({
    Name,ID:'node-'+String.fromCharCode(97+i-2),Roles:[i<2?Name:'data'],
    HeapPercent:!id && i===2?91:30,DiskPercent:!id && i===3?94:40,CPUPercent:10,MemPercent:55
  }))
  const unassigned=id===1 || id===4
  const index='orders'
  return {At,Nodes,Activity:Object.fromEntries(names.map(name=>[name,{}])),
    Health:{ClusterName:'test-'+id,NumberOfNodes:names.length,Status:id===4?'red':unassigned?'yellow':'green',
      ActiveShards:1,UnassignedShards:Number(unassigned)},
    Thresholds:{HighCPUThreshold:80,HighHeapThreshold:85,HighDiskThreshold:90,SlowQueryMS:50},
    Indices:[{Name:index,Health:unassigned?'yellow':'green'}],Traffic:{},
    Shards:[{Index:index,Node:'data-east',Shard:'0',State:'STARTED',Prirep:'p'},
      {Index:index,Node:unassigned?'':'data-west',Shard:'0',State:unassigned?'UNASSIGNED':'STARTED',Prirep:'r'}]
  }
}
