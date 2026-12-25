import {createServer} from 'node:http'
import {randomBytes} from 'node:crypto'
import {hostname} from 'node:os'
import {readFileSync} from 'node:fs'
import {spawn} from 'node:child_process'
import {plan} from './docker.mjs'
import {panel} from '../../cloudflare/worker/src/docker-panel.mjs'

const remote=process.argv[3]==='--connect'
const credentials=remote?JSON.parse(readFileSync(0,'utf8')):null
const token=randomBytes(24).toString('hex')
const inventory=JSON.parse(readFileSync(process.argv[2],'utf8'))
const apps=inventory.map(({repo,commit,...app})=>{
 if(repo!==undefined || commit!==undefined){
   if(!/^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,79}$/.test(repo)||typeof repo!=='string'||typeof commit!=='string'||!/^([0-9a-f]{40})$/.test(commit)||app.image)throw Error('Use repo and full reviewed commit instead of image')
   app.image='cheesex/'+app.name+':'+commit
 }
 return app
})
const config=plan(apps)
if(apps.length>40)throw Error('Maximum 40 apps')
const rows=apps.map((a,i)=>({name:a.name,provider:credentials?.provider_id||'local',host:hostname(),source:inventory[i].repo?'Reaccionador2Jeje/'+inventory[i].repo+'@'+inventory[i].commit:a.image,port:a.port,cpu:a.cpu??1,ram:a.ram??256,status:'unknown'}))
let busy=false,ack
function run(args,input){
 return new Promise((ok,fail)=>{
 const child=spawn('docker',args,{stdio:['pipe','pipe','inherit'],timeout:720000})
 let out=''
 child.stdout.on('data',b=>{out=(out+b).slice(-8192)})
 child.stdin.on('error',()=>{})
 child.on('error',fail)
 child.on('close',code=>code===0?ok(out.trim()):fail(Error('docker exit '+code)))
 child.stdin.end(input)
 })
}
async function execute(task){
 const i=rows.findIndex(a=>a.name===task.name&&a.source===task.source)
 if(i<0||busy||!['deploy','stop','check'].includes(task.action))return false
 const row=rows[i], app=apps[i], source=inventory[i]
 const compose=(...args)=>run(['compose','-p','cheesex-provider','-f','-',...args,app.name],JSON.stringify(config))
 busy=true
 row.status='building'
 try{
 if(task.action==='deploy'){
   if(source.repo)await run(['build','-t',app.image,'https://github.com/Reaccionador2Jeje/'+source.repo+'.git#'+source.commit])
   await compose('up','-d','--wait','--wait-timeout','90','--no-deps')
 }else if(task.action==='stop')await compose('stop')
 row.status=(await compose('ps','--status','running','-q'))?'running':'stopped'
 }catch(e){console.error(app.name,e.message);row.status='failed'}
 finally{busy=false}
 return true
}

const address='127.0.0.1:9782'
createServer(async(req,res)=>{
 res.setHeader('Cache-Control','no-store')
 res.setHeader('Content-Security-Policy',"default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
 function reply(code,body){res.writeHead(code,{'Content-Type':'application/json'});res.end(JSON.stringify(body))}
 if(req.headers.host!==address)return reply(403,{})
 if(req.method==='GET'&&req.url==='/'){res.writeHead(200,{'Content-Type':'text/html; charset=utf-8'});return res.end(panel.replace('HOSTING_TOKEN','Token local'))}
 if(req.method!=='POST'||req.url!=='/v1/docker'||req.headers.authorization!=='Bearer '+token)return reply(401,{})
 try{
 let raw=''
 for await(const part of req){raw+=part;if(raw.length>4096)return reply(413,{})}
 const task=JSON.parse(raw)
 if(task.action){
   if(busy||!rows.some(a=>a.name===task.name&&a.source===task.source)||!['deploy','stop','check'].includes(task.action))return reply(409,{})
   void execute(task)
 }
 reply(200,rows.map(r=>({...r,seen:Date.now()})))
 }catch{reply(400,{})}
}).listen(9782,'127.0.0.1',()=>{
 console.log('CheeseX Docker http://'+address+'/')
 if(process.stdout.isTTY||process.env.CHEESEX_TEST_TOKEN_OUTPUT==='1')console.log('Token local:',token)
 else console.log('Local login requires interactive terminal')
})

async function sync(){
 try{
 const r=await fetch(new URL('/v1/docker',credentials.control_plane),{method:'POST',redirect:'error',signal:AbortSignal.timeout(10000),headers:{Authorization:'Bearer '+credentials.provider_token,'Content-Type':'application/json'},body:JSON.stringify({sync:true,provider:credentials.provider_id,apps:rows,ack})})
 if(!r.ok)throw Error('HTTP '+r.status)
 const {task}=await r.json()
 if(task&&task.id!==ack&&!busy){void execute(task).then(()=>{ack=task.id})}
 }catch(e){console.error('Docker sync:',e.message)}
 setTimeout(sync,10000)
}
if(remote)void sync()
