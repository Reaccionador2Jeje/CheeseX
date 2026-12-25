// CheeseX local Docker provider. Requires Node 20+ and Docker Compose v2.
import {readFileSync} from 'node:fs'
import {spawnSync} from 'node:child_process'
import {resolve} from 'node:path'
import {pathToFileURL} from 'node:url'

function check(ok, message) {
  if (!ok) throw Error(message)
}
function integer(n, lo, hi) {
  check(Number.isInteger(n) && n >= lo && n <= hi, 'Expected integer '+lo+'..'+hi)
  return n
}
export function plan(apps) {
  check(Array.isArray(apps) && apps.length, 'Expected a nonempty array')
  const services = Object.create(null), networks = {}, ports = new Set()
  for (const app of apps) {
    const {name,image,port,target,cpu=1,ram=256} = app
    check(Object.keys(app).every(k=>['name','image','port','target','cpu','ram'].includes(k)), 'Unknown field')
    check(typeof name==='string' && /^[a-z][a-z0-9-]{0,39}$/.test(name) && !services[name], 'Invalid or duplicate name')
    check(typeof image==='string' && /^[a-z0-9][a-z0-9./_-]*(?::[\w.-]+|@sha256:[a-f0-9]{64})$/.test(image), 'Use a tagged image or SHA256 digest')
    integer(port,1024,65535)
    integer(target,1,65535)
    check(!ports.has(port),'Duplicate host port')
    ports.add(port)
    check(Number.isFinite(cpu) && cpu>=0.1 && cpu<=64,'Invalid CPU limit')
    const net = 'net-'+name
    networks[net]={}
    services[name]={
      image, networks:[net], ports:['127.0.0.1:'+port+':'+target],
      cpus:cpu, mem_limit:integer(ram,64,65536)+'m', pids_limit:128,
      restart:'unless-stopped', init:true, cap_drop:['ALL'],
      security_opt:['no-new-privileges:true'],
      labels:{'io.cheesex.provider':'local'},
      logging:{driver:'local',options:{'max-size':'10m','max-file':'3'}}
    }
  }
  return {services,networks}
}
export function command(config,action,name) {
  const actions = new Map([
    ['up',['up','-d','--wait','--wait-timeout','90']],
    ['status',['ps','-a']],['logs',['logs','--tail','100']],
    ['stop',['stop']],['restart',['restart']],['pull',['pull']],
    ['down',['down','--remove-orphans']],['check',['config','--quiet']]
  ])
  check(actions.has(action),'Use up|status|logs|stop|restart|pull|down|check|plan')
  if(name!==undefined) check(Object.hasOwn(config.services,name) && !['down','check'].includes(action),'Invalid service or action')
  return ['compose','-p','cheesex-local','-f','-',...actions.get(action),...(name?[name]:[])]
}
if(process.argv[1] && import.meta.url===pathToFileURL(resolve(process.argv[1])).href) {
  try {
    const [action,file,name,...extra]=process.argv.slice(2)
    check(file && !extra.length,'Usage: node docker.mjs ACTION apps.json [SERVICE]')
    const config=plan(JSON.parse(readFileSync(file,'utf8')))
    const input=JSON.stringify(config,null,2)
    if(action==='plan') console.log(input)
    else {
      const result=spawnSync('docker',command(config,action,name),{input,stdio:['pipe','inherit','inherit']})
      if(result.error) throw result.error
      process.exitCode=result.status??1
    }
  } catch(e) { console.error('CheeseX:',e.message); process.exitCode=1 }
}
