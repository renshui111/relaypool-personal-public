// Reward actions use synthetic accounts and responses only.
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
let calls=0,reply={status:'skipped',message:'上游未确认'},accounts=[];
const scope={window:{},URL,Date,RP:{baseUrl:()=> 'http://local',key:{value:'test'},listAccounts:async()=>({data:accounts}),checkinAccount:async()=>{calls++;return reply;},listBenefits:async()=>({data:{offers:[],total:0,nextOffset:null}})}};
runInNewContext(readFileSync(new URL('../web/src/benefits.js',import.meta.url),'utf8'),scope);
const mod=scope.window.RPBenefits,create=()=>mod.createVM(x=>x);
let checks=0;const check=(name,fn)=>{fn();checks++;console.log('通过：'+name);};
check('不接受脚本、HTTP 或嵌入凭证的外链',()=>{for(const v of ['javascript:alert(1)','http://example.com','https://a:b@example.com','//example.com'])assert.equal(mod.safeURL(v),'');assert.equal(mod.safeURL('https://example.com'),'https://example.com/');});
const cap={supported:true,timezone:'UTC+8',day_start_hour:10};
check('Qoder 在北京时间十点切换领取周期',()=>{assert.equal(mod.period('2026-11-16T01:59:59Z',cap),'2026-11-15');assert.equal(mod.period('2026-11-16T02:00:00Z',cap),'2026-11-16');});
check('昨日成功不会当成今日已领，未确认不会当成成功',()=>{const a={checkin:cap,last_checkin_status:'success',last_checkin_at:'2026-11-15T03:00:00Z'};assert.equal(mod.completed(a,'2026-11-16T03:00:00Z'),false);a.last_checkin_at='2026-11-16T03:00:00Z';assert.equal(mod.completed(a,'2026-11-16T04:00:00Z'),true);a.last_checkin_status='skipped';assert.equal(mod.completed(a,'2026-11-16T04:00:00Z'),false);});
accounts=[{id:'a',name:'合成账号',enabled:true,has_credential:true,checkin:cap},{id:'disabled',enabled:false,has_credential:true,checkin:cap},{id:'no-auth',enabled:true,has_credential:false,checkin:cap},{id:'api',enabled:true,has_credential:true,checkin:{supported:false}}];
const vm=create();await vm.loadAccounts();
check('仅已启用且有凭证的支持渠道允许尝试领取',()=>{assert.equal(vm.canClaim(accounts[0]),true);for(const a of accounts.slice(1))assert.equal(vm.canClaim(a),false);});
await vm.claim(accounts[0]);check('未确认结果保持未确认',()=>{assert.equal(vm.results.a.status,'skipped');assert.equal(vm.resultLabel(accounts[0]),'未确认领取');});
let resolveClaim;scope.RP.checkinAccount=()=>{calls++;return new Promise(r=>resolveClaim=r);};
const before=calls,pending=vm.claim(accounts[0]);await vm.claim(accounts[0]);check('双击不会重复提交领取',()=>assert.equal(calls,before+1));resolveClaim({status:'already',message:'今天已领'});await pending;
check('已领过与新增领取成功明确区分',()=>assert.equal(vm.resultLabel(accounts[0]),'已经领过'));
let resolveFeed;scope.RP.listBenefits=()=>new Promise(r=>resolveFeed=r);
const load=vm.loadOffers();vm.dispose();resolveFeed({data:{offers:[{id:'late',title:'旧结果'}]}});await load;check('离页后迟到的目录不会写回',()=>assert.equal(vm.offers.length,0));
const load2=vm.loadOffers();scope.RP.key.value='another';resolveFeed({data:{offers:[{id:'late'}]}});await load2;check('切换账号后旧目录结果不会写回',()=>assert.equal(vm.offers.length,0));
scope.RP.listAccounts=async()=>{throw Error('offline');};await vm.loadAccounts();check('账号读取失败保留数据但禁止领取',()=>{assert.ok(vm.accounts.length);assert.equal(vm.canClaim(accounts[0]),false);});
scope.RP.listBenefits=async()=>({data:{offers:[{id:'s',title:'旧活动',status:'stale',link:'javascript:bad',claimMethod:'auto'}],total:1,nextOffset:7}});await vm.loadOffers();
check('来源标为自动发放不能变成自动领取动作',()=>{assert.equal(vm.offers[0].statusLabel,'待重新核实');assert.equal(vm.offers[0].link,'');assert.equal(calls,before+1);});
let query;scope.RP.listBenefits=async q=>{query=q;return {data:{offers:[],total:1,nextOffset:null}};};await vm.next();
check('分页采用来源 nextOffset 而非自行估算',()=>assert.equal(query.offset,7));
let batchCalls=0;
accounts=[
  {id:'p1',name:'待领一',enabled:true,has_credential:true,checkin:cap},
  {id:'p2',name:'待领二',enabled:true,has_credential:true,checkin:cap},
  {id:'done',name:'已领',enabled:true,has_credential:true,checkin:cap,last_checkin_status:'success',last_checkin_at:new Date().toISOString()}
];
scope.RP.listAccounts=async()=>({data:accounts});
scope.RP.checkinAccount=async id=>{batchCalls++;return {status:'success',message:id+' 领取完成'};};
await vm.loadAccounts();
await vm.claimAll();
check('一键领取全部仅提交未领账号且汇总更新状态',()=>{assert.equal(batchCalls,2);assert.equal(vm.results.p1.status,'success');assert.equal(vm.results.p2.status,'success');assert.equal(vm.results.done,undefined);assert.equal(vm.claimingAll,false);});
let patched=[];
scope.RP.patchAccount=async(id,body)=>{patched.push({id,body});return {id,...body};};
await vm.selectModality('code');
assert.equal(query.modality,'code');
assert.equal(query.offset,0);
await vm.selectStatus('claimable');
assert.equal(query.status,'claimable');
await vm.toggleAutoCheckin(accounts[0],{target:{checked:true}});
check('用途与状态胶囊筛选重置分页且支持快捷切换自动领取',()=>{
  assert.equal(accounts[0].auto_checkin,true);
  assert.equal(patched.at(-1).id,'p1');
  assert.equal(patched.at(-1).body.auto_checkin,true);
});
scope.RP.patchAccount=async()=>{throw Error('save err');};
const ev={target:{checked:false}};
await vm.toggleAutoCheckin(accounts[0],ev);
check('自动领取保存失败时恢复开关原状态',()=>{
  assert.equal(accounts[0].auto_checkin,true);
  assert.equal(ev.target.checked,true);
});
console.log(JSON.stringify({passed:true,checks,real_claims:false}));
