// 验证筛选边界和凭证类型/地区识别，使用合成账号。
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import assert from 'node:assert/strict';
const context={window:{},URL};runInNewContext(readFileSync(new URL('../web/src/shared.js',import.meta.url),'utf8'),context);runInNewContext(readFileSync(new URL('../web/src/accounts.js',import.meta.url),'utf8'),context);
const a=context.window.RPAccounts;let checks=0;const check=fn=>{fn();checks++;};
const rows=[{id:'one',name:'国内主号',provider:'workbuddy',region:'cn',enabled:true,has_credential:true,status:'ready',ready:true,models:['glm-5.3']},{id:'two',name:'海外停用',provider:'workbuddy',region:'global',enabled:false,has_credential:true,status:'ready',models:['gpt-test']},{id:'three',name:'缺凭证',provider:'deepseek',region:'cn',enabled:true,has_credential:false,models:[]},{id:'four',name:'冷却',provider:'deepseek',region:'cn',enabled:true,has_credential:true,status:'cooldown',models:['deepseek-test']}];
for(const [options,ids] of [[{query:' GLM-5.3 '},'one'],[{provider:'workbuddy',region:'global'},'two'],[{state:'ready'},'one'],[{state:'disabled'},'two'],[{state:'missing'},'three'],[{state:'cooldown'},'four'],[{query:'不存在'},''],[{},'one,two,three,four']])check(()=>assert.equal(a.filter(rows,options).map(r=>r.id).join(','),ids));
check(()=>assert.equal(a.summary(rows).missing,1));check(()=>assert.equal(a.summary(rows).ready,1));check(()=>assert.equal(a.state({...rows[0],ready:false}),'unverified'));
check(()=>assert.equal(a.credentialKind({api_key:'synthetic'}).auth_type,'api_key'));check(()=>assert.equal(a.credentialKind({OPENAI_API_KEY:'synthetic'}).auth_type,'api_key'));check(()=>assert.equal(a.credentialKind({tokens:{access_token:'synthetic'}}).auth_type,'oauth'));
for(const [input,family,expected] of [[{auth:{domain:'https://www.workbuddy.ai'}},'workbuddy','global'],[{domain:'copilot.tencent.com'},'workbuddy','cn'],[{domain:'codebuddy.cn.evil.example'},'workbuddy',''],[{domain:'www.workbuddy.ai.evil.example'},'workbuddy',''],[{domain:'qoder.sh'},'qoder','global'],[{region:'SG'},'trae-intl','global'],[{domain:'trae.cn'},'trae','cn']])check(()=>assert.equal(a.region(input,family),expected));
check(()=>{a.filter(rows,{sort:'name'});assert.equal(rows.map(r=>r.id).join(','),'one,two,three,four');});
check(()=>{
  const ranked=[{id:'low',priority:10,weight:90,enabled:true,has_credential:true,status:'ready',ready:true},{id:'high',priority:80,weight:10,enabled:true,has_credential:true,status:'cooldown'},{id:'off',priority:99,weight:100,enabled:false,has_credential:true}];
  assert.equal(a.filter(ranked,{sort:'priority'}).map(r=>r.id).join(','),'off,high,low');
  assert.equal(a.filter(ranked,{sort:'state'}).map(r=>r.id).join(','),'low,high,off');
});
check(()=>{
  assert.equal(a.filter(rows,{state:'attention'}).map(r=>r.id).join(','),'three,four');
  const s=a.summary([...rows,{id:'five',enabled:true,has_credential:true,status:'ready',ready:true,checkin:{supported:true},auto_checkin:true}]);
  assert.equal(s.cooldown,1);
  assert.equal(s.attention,2);
  assert.equal(s.autoCheckin,1);
  assert.equal(a.quotaProgress(null),null);
  assert.equal(a.quotaProgress({state:'unsupported'}),null);
  const qp=a.quotaProgress({state:'ok',amounts:[{label:'月度积分',remaining:120,total:1000,unit:'pts'}]});
  assert.equal(qp.pct,12);
  assert.equal(qp.tone,'err');
  const groups=a.groupModels(['deepseek-v4.1-flash','hy4flash','kling-video-v3','claude-sonnet-4.5']);
  assert.equal(groups.length,4);
  assert.equal(a.groupModels(['deepseek-v4.1-flash','hy4flash'],'hy4')[0].id,'hunyuan');
});
check(()=>{
  assert.equal(a.classifyModel('us.anthropic.claude-sonnet-4-5-20250929-v1:0').id,'claude');
  assert.equal(a.classifyModel('accounts/fireworks/models/deepseek-v3').id,'deepseek');
  assert.equal(a.classifyModel('bge-m3').id,'embedding');
  assert.equal(a.classifyModel('llama-3.3-70b:free').id,'llama');
  const trafficRows=[
    {id:'a1',name:'Alpha',provider:'workbuddy',region:'cn',enabled:true,has_credential:true,credential_nickname:'al***@example.com',credential_domain:'codebuddy.cn',remote_uid:'u100',traffic:{requests:3,total_tokens:500}},
    {id:'a2',name:'Beta',provider:'claude',region:'global',enabled:true,has_credential:true,traffic:{requests:19,total_tokens:8000}}
  ];
  assert.equal(a.filter(trafficRows,{sort:'traffic'}).map(r=>r.id).join(','),'a2,a1');
  assert.equal(a.filter(trafficRows,{query:'al***@example.com'}).map(r=>r.id).join(','),'a1');
  assert.equal(a.filter(trafficRows,{query:'u100'}).map(r=>r.id).join(','),'a1');
  assert.equal(a.identityLabel(trafficRows[0]),'al***@example.com · codebuddy.cn');
  assert.equal(a.summary(trafficRows).traffic24hRequests,22);
});
check(()=>{
 const form={provider:'qwen',region:'cn',api_key:' sample ',api_models:'foo，foo, bar',auth_type:'api_key',api_base_url:'https://{workspace_id}.cn-beijing.maas.aliyuncs.com/compatible-mode/v1',workspace_id:'ws-test'};
 const p={endpoints:[{url:form.api_base_url,region:'cn'}]};
 const value=JSON.parse(a.buildCredential(form,p));
 assert.deepEqual(value.models,['foo','bar']);
 assert.equal(value.api_key,'sample');
 assert.equal(value.base_url,'https://ws-test.cn-beijing.maas.aliyuncs.com/compatible-mode/v1');
 for(const changes of [{region:'global'},{api_key:'Bearer test'},{workspace_id:''},{api_base_url:'https://example.com/v1/chat/completions'},{api_models:''}])assert.throws(()=>a.buildCredential({...form,...changes},{...p,models_required:true}));
 const oauth={provider:'qoder',auth_type:'oauth',region:'global',credential:'{"personal_token":"sample"}',api_models:'auto'};
 assert.deepEqual(JSON.parse(a.buildCredential(oauth,{})),{personal_token:'sample',region:'global',models:['auto']});
});
console.log(JSON.stringify({passed:true,checks}));
