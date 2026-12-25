import test from 'node:test'
import assert from 'node:assert/strict'
import {DatabaseSync} from 'node:sqlite'
import {dockerAPI,panel} from '../../cloudflare/worker/src/docker-panel.mjs'
import {readFileSync,mkdtempSync,writeFileSync,rmSync} from 'node:fs'
import {spawn} from 'node:child_process'
import {once} from 'node:events'
import {tmpdir} from 'node:os'
import {setTimeout as delay} from 'node:timers/promises'

test('Docker panel, targeted task and provider acknowledgment',async()=>{
 new Function(panel.split('<script>')[1].split('</script>')[0])
 const db=new DatabaseSync(':memory:')
 db.exec(readFileSync('../../cloudflare/worker/docker.sql','utf8'))
 const DB={prepare(sql){
   const q=db.prepare(sql)
   return {bind:(...v)=>({first:()=>q.get(...v),run:()=>({meta:q.run(...v)})}),all:()=>({results:q.all()})}
 }}
 const call=(key,body)=>dockerAPI({method:'POST'},{DB},(data,code=200)=>({data,code}),()=>key==='admin',(_,e,id)=>key===id,()=>body)
 const app={name:'memer',source:'Memer@123',status:'running'}
 const sync={provider:'A',sync:true,apps:[app]}
 assert.equal((await call('B',sync)).code,401)
 await call('A',sync)
 await call('B',{...sync,provider:'B'})
 const job={provider:'A',...app,action:'deploy'}
 assert.equal((await call('A',job)).code,401)
 assert.equal((await call('admin',{...job,source:'bad'})).code,409)
 assert.equal((await call('admin',job)).code,200)
 assert.equal((await call('admin',job)).code,409)
 assert.equal((await call('B',{...sync,provider:'B'})).data.task,null)
 const {task}=(await call('A',sync)).data
 assert.equal(task.action,'deploy')
 await call('A',{...sync,ack:task.id})
 assert.equal((await call('A',sync)).data.task,null)
 db.close()
})

test('local panel, approved commit, Docker arguments and status',{timeout:10000},async t=>{
 const dir=mkdtempSync(tmpdir()+'/cx-')
 writeFileSync(dir+'/docker','#!/bin/sh\necho "$@" >> '+dir+'/calls\ncat >/dev/null\necho fake-id\n',{mode:0o700})
 const child=spawn(process.execPath,['provider.mjs','atdev.json'],{env:{...process.env,PATH:dir+':'+process.env.PATH,CHEESEX_TEST_TOKEN_OUTPUT:'1'}})
 t.after(()=>{child.kill();rmSync(dir,{recursive:true,force:true})})
 let output=''
 while(!output.includes('Token local:')) output+=(await once(child.stdout,'data'))[0]
 const token=output.split('Token local:')[1].trim()
 const call=(data,key=token)=>fetch('http://127.0.0.1:9782/v1/docker',{method:'POST',headers:{Authorization:'Bearer '+key},body:JSON.stringify(data)})
 assert.equal((await call({},'bad')).status,401)
 const [app]=await (await call({})).json()
 assert.equal((await call({...app,action:'deploy',source:'evil'})).status,409)
 assert.equal((await call({...app,action:'deploy'})).status,200)
 for(let i=0;i<50;i++){
   if((await (await call({})).json())[0].status==='running')break
   await delay(40)
 }
 assert.equal((await (await call({})).json())[0].status,'running')
 const log=readFileSync(dir+'/calls','utf8')
 assert.ok(log.includes('https://github.com/'+app.source.replace('@','.git#')))
 assert.match(log,/up -d --wait .*--no-deps memer/)
})