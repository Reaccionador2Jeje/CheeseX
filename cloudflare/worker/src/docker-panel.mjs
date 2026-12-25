export const panel = `<!doctype html><html lang="es"><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>CheeseX · Docker</title>
<style>body{margin:auto;max-width:900px;padding:24px;background:#10130f;color:#f4f5ef;font:16px system-ui}
h1{letter-spacing:-1px} b,small{color:#c7ed68}article{background:#191e17;border:1px solid #43513a;border-radius:10px;margin:14px 0;padding:18px;overflow-wrap:anywhere}
button,input{font:inherit;padding:10px;margin:4px;border-radius:5px;border:1px solid #657558;background:#242b20;color:white;max-width:90%}
button{cursor:pointer}button:first-of-type{background:#c7ed68;color:#151912}button:disabled{opacity:.45}p{line-height:1.5}</style>
<h1>Cheese<b>X</b> / Docker</h1>
<p>Proveedores Linux · Aplicaciones autorizadas</p>
<form><input type=password required placeholder="HOSTING_TOKEN" autocomplete=off aria-label="Token de administración"><button>Conectar</button></form>
<p id="msg" role="status"></p><main></main>
<script>
const form=document.querySelector('form'), main=document.querySelector('main'), msg=document.querySelector('#msg')
let token='',busy=false
async function refresh(task){
 if(busy)return
 busy=true
 try{
 const res=await fetch('/v1/docker',{method:'POST',headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},body:JSON.stringify(task||{})})
 if(!res.ok)throw Error('Solicitud rechazada ('+res.status+')')
 const rows=await res.json()
 main.replaceChildren()
 msg.textContent=rows.length?'Actualizado '+new Date().toLocaleTimeString():'Sin aplicaciones registradas'
 for(const row of rows){
 const card=document.createElement('article')
 function line(tag,value){const el=document.createElement(tag);el.textContent=value;card.append(el);return el}
 const stale=Date.now()-row.seen>90000
 line('small',row.host+' · '+row.provider+' · '+(stale?'Sin conexión':'En línea'))
 line('h2',row.name+' · '+row.status)
 line('p',row.source+' · '+row.cpu+' CPU · '+row.ram+' MiB · Puerto local '+row.port)
 for(const [action,label] of [['deploy','Desplegar'],['stop','Detener'],['check','Comprobar']]){
 const btn=line('button',label);btn.disabled=stale||['queued','building'].includes(row.status)
 btn.onclick=()=>refresh({provider:row.provider,name:row.name,source:row.source,action})
 }
 main.append(card)
 }
 }catch(e){msg.textContent=e.message}finally{busy=false}
}
form.onsubmit=e=>{e.preventDefault();token=form.querySelector('input').value;form.reset();refresh()}
setInterval(()=>{if(token)refresh()},5000)
</script></html>`

export const schema = 'CREATE TABLE IF NOT EXISTS docker_nodes (provider TEXT PRIMARY KEY, catalog TEXT NOT NULL, seen INTEGER NOT NULL, task TEXT)'
export async function dockerAPI(request,env,json,hostingAuthorized,providerAuthorized,readJSON){
 if(request.method!=='POST')return json({},405)
 let body
 try{body=await readJSON(request)}catch{return json({},400)}
 if(!body || typeof body!=='object')return json({},400)
 const db=env.DB, now=Date.now()
 if(body.sync===true){
   const id=body.provider
   if(typeof id!=='string'||!await providerAuthorized(request,env,id))return json({},401)
   if(!Array.isArray(body.apps)||body.apps.length>40||body.apps.some(a=>!a||typeof a.name!=='string'||typeof a.source!=='string'))return json({},422)
   const catalog=JSON.stringify(body.apps)
   await db.prepare('INSERT INTO docker_nodes(provider,catalog,seen) VALUES (?,?,?) ON CONFLICT(provider) DO UPDATE SET catalog=excluded.catalog,seen=excluded.seen').bind(id,catalog,now).run()
   const row=await db.prepare('SELECT task FROM docker_nodes WHERE provider=?').bind(id).first()
   const task=JSON.parse(row.task)
   if(task && (task.id===body.ack || now-task.created>900000)){
     await db.prepare('UPDATE docker_nodes SET task=NULL WHERE provider=? AND task=?').bind(id,row.task).run()
     return json({})
   }
   return json({task})
 }
 if(!await hostingAuthorized(request,env))return json({},401)
 if(body.action){
   if(!['deploy','stop','check'].includes(body.action))return json({},422)
   const row=await db.prepare('SELECT catalog FROM docker_nodes WHERE provider=? AND seen>?').bind(body.provider,now-90000).first()
   if(!row||!JSON.parse(row.catalog).some(a=>a.name===body.name&&a.source===body.source))return json({},409)
   const task=JSON.stringify({id:crypto.randomUUID(),created:now,name:body.name,source:body.source,action:body.action})
   const r=await db.prepare('UPDATE docker_nodes SET task=? WHERE provider=? AND task IS NULL AND catalog=?').bind(task,body.provider,row.catalog).run()
   if(!r.meta.changes)return json({},409)
 }
 const {results}=await db.prepare('SELECT * FROM docker_nodes ORDER BY seen DESC LIMIT 100').all()
 return json(results.flatMap(r=>JSON.parse(r.catalog).map(a=>({...a,provider:r.provider,seen:r.seen,status:JSON.parse(r.task)?.name===a.name?'queued':a.status}))))
}