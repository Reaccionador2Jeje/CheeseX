import test from 'node:test'
import assert from 'node:assert/strict'
import {plan,command} from './docker.mjs'
const app={name:'web',image:'example:v1',port:9080,target:8080}
const cfg=plan([app])
test('loopback, quotas and no Docker socket',()=>{
  assert.deepEqual(cfg.services.web.ports,['127.0.0.1:9080:8080'])
  assert.equal(cfg.services.web.mem_limit,'256m')
  assert.equal(cfg.services.web.volumes,undefined)
})
test('separate networks',()=>{
  const p=plan([app,{...app,name:'api',port:9081}])
  assert.notDeepEqual(p.services.web.networks,p.services.api.networks)
})
test('reject collisions',()=>{
  for(const change of [{name:'api'},{port:9081}]) assert.throws(()=>plan([app,{...app,...change}]))
})
test('reject invalid limits, interpolation and extra privileges',()=>{
  for(const change of [{cpu:0},{ram:-1},{target:65536},{image:'$IMAGE'},{privileged:true},{name:'--help'}])
    assert.throws(()=>plan([{...app,...change}]))
})
test('only known actions and services',()=>{
  assert.throws(()=>command(cfg,'exec'))
  assert.throws(()=>command(cfg,'down','web'))
  assert.throws(()=>command(cfg,'up','--build'))
  assert.deepEqual(command(cfg,'stop','web').slice(-2),['stop','web'])
})
