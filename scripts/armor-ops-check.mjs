import {test} from 'node:test';
import assert from 'node:assert/strict';
import {runInNewContext} from 'node:vm';
import {readFileSync} from 'node:fs';
const read=file=>readFileSync(new URL('../web/src/'+file,import.meta.url),'utf8');
const app=read('app.js');
function fixture(replies=[],confirm=true){
  const calls=[];
  const scope={window:{confirm:()=>confirm},location:{protocol:'https:',origin:'https://fixture.invalid'},
    reactive:v=>v,toast(){},AbortSignal,fetch:async(url,req)=>{
      calls.push({url,...req});const data=replies.shift();assert.ok(data,'unexpected request');
      return {ok:!data.status,status:data.status||200,text:async()=>JSON.stringify(data)};
    }};
  runInNewContext(read('api.js'),scope);scope.RP=scope.window.RP;
  const vm=runInNewContext(app.slice(app.indexOf('function newArmorVM()'),app.indexOf('function newKeysVM()'))+'\nnewArmorVM()',scope);
  return {vm,api:scope.RP,calls};
}
const answer=content=>({choices:[{message:{content},finish_reason:'stop'}]});
test('评测以答案正确为准，不使用预设，不留回答',async()=>{
  const {vm,calls}=fixture([answer('703'),answer('{"sum":15}'),answer('A,B,C')]);
  vm.qualityModel='demo';await vm.assess();assert.equal(calls.length,3);
  assert.ok(vm.quality.every(row=>row.result==='通过'));assert.ok(!JSON.stringify(vm.quality).includes('A,B,C'));
  for(const call of calls){assert.equal(call.headers['X-RelayPool-Armor'],'off');assert.equal(JSON.parse(call.body).model,'demo');assert.ok(call.url.endsWith('/v1/chat/completions'));}
});
test('错误回答、无有效文本、非正常结束都不算通过',async()=>{
  const {vm}=fixture([answer('好的'),answer(''),{choices:[{message:{content:'A,B,C'},finish_reason:'length'}]}]);
  vm.qualityModel='demo';await vm.assess();assert.equal(vm.quality.length,3);assert.ok(vm.quality.every(row=>row.result!=='通过'));
});
test('取消、限流和鉴权失败不会继续消耗额度',async()=>{
  for(const code of [0,401,403,429]){const {vm,calls}=fixture([{status:code}],!!code);vm.qualityModel='demo';await vm.assess();assert.equal(calls.length,code?1:0);assert.equal(vm.qualityBusy,false);}
});
test('单包一律合并；审计翻页使用游标；单项编辑携带版本条件',async()=>{
  const {vm,calls,api}=fixture([{mode:'merge'},{data:[{revision:21}],next_before:21},{data:[{revision:20}],next_before:0},{},{},{},{}]);
  vm.packMode='backup';await vm.readPack({target:{files:[{size:100,text:async()=>JSON.stringify({format:'relaypool.armor-pack',version:1,scope:'single'})}]}});
  assert.equal(vm.packMode,'merge');assert.ok(calls[0].url.endsWith('mode=merge'));
  await vm.loadAudit();await vm.loadAudit(true);assert.equal(vm.audit.length,2);assert.ok(calls[2].url.endsWith('before=21'));
  await api.exportArmorPack('demo');assert.ok(calls[3].url.endsWith('pack?name=demo'));
  await api.bindArmor('demo','off','abc');await api.deleteArmor('note','abc');await api.importArmor('note',{},'abc');
  for(const call of calls.slice(4))assert.equal(call.headers['If-Match'],'"abc"');
});
test('完整恢复需二次确认',async()=>{
  const {vm,calls}=fixture([],false);vm.packPreview={base_sha256:'a',next_sha256:'b',mode:'backup'};await vm.installPack();assert.equal(calls.length,0);
});
