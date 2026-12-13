// Usage: node scripts/provider-sdk-smoke.mjs <built-server> [path/to/openai/index.mjs]
// Uses a fresh local database and a synthetic upstream. No account is imported
// from an existing instance. See docs/PROVIDERS.md for the tested SDK version.
import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {randomUUID} from 'node:crypto';
import {once} from 'node:events';
import {mkdtemp,rm} from 'node:fs/promises';
import {createServer} from 'node:http';
import {tmpdir} from 'node:os';
import path from 'node:path';
import {setTimeout as wait} from 'node:timers/promises';
import {pathToFileURL} from 'node:url';

assert(process.argv[2],'pass a local server executable');
const {default:OpenAI}=await import(process.argv[3]?pathToFileURL(path.resolve(process.argv[3])).href:'openai');
const key=randomUUID()+randomUUID();
const native=new Set(['openai','claude','gemini']);
const sites=new Map();
const upstreamErrors=[];
const commandProtocols=new Set();
const usage={prompt_tokens:4,completion_tokens:2,total_tokens:6};
const counts={input_tokens:4,output_tokens:2};
const subscriptions={
  codex:{access_token:'test-codex',account_id:'test-user',base_url:'/codex/v1'},
  codearts:{credential_kind:'aksk',access_key:'test-access',secret_key:'test-secret',base_url:'/codearts/api/v2'},
  officeace:{model_app_key:'test-app',model_app_secret:'test-secret',base_url:'/officeace/v2'},
  qoder:{access_token:'dt-test',uid:'test-user'},
  trae:{access_token:'test-trae',uid:'test-user',machine_id:'test-machine',device_id:'test-device'},
  'trae-intl':{access_token:'test-intl',uid:'test-user',timezone:'Asia/Shanghai'}
};

function subscriptionReply(req,res,url){
  const send=(event,data)=>res.write((event?'event: '+event+'\n':'')+'data: '+JSON.stringify(data)+'\n\n');
  if(url.pathname==='/api/remote/v1/chat_sessions'){
    assert.equal(req.method,'POST');
    assert.equal(req.headers.authorization,'Cloud-IDE-JWT test-intl');
    res.setHeader('Content-Type','application/json');
    res.end(JSON.stringify({code:0,data:{chat_session_id:'fixture',message_id:'message'}}));
    return true;
  }
  if(url.pathname==='/api/remote/v1/chat_sessions/fixture/events'){
    assert.equal(url.searchParams.get('reply_to_message_id'),'message');
    res.setHeader('Content-Type','text/event-stream');
    send('plan_item',{id:'one',thought:'ack-trae'});
    send('plan_item',{id:'one',thought:'ack-trae-intl'});
  }else if(url.pathname==='/api/agent/v3/llm_utils_chat'){
    assert.equal(req.headers.authorization,'Cloud-IDE-JWT test-trae');
    res.setHeader('Content-Type','text/event-stream');
    send('output',{response:'ack-trae'});
  }else if(url.pathname==='/algo/api/v2/service/pro/sse/agent_chat_generation'){
    assert.equal(req.headers['x-model-key'],'sample');
    res.setHeader('Content-Type','text/event-stream');
    send('',{statusCodeValue:200,body:JSON.stringify({choices:[{index:0,delta:{content:'ack-qoder'},finish_reason:'stop'}],usage})});
    send('',{statusCodeValue:200,body:'[DONE]'});
    res.end();
    return true;
  }else return false;
  send('token_usage',usage);
  send('done',{});
  res.end();
  return true;
}

function reply(id,stream,text){
  switch(id){
    case 'openai':{
      const response={id:'resp_test',status:'completed',output:[{type:'message',content:[{type:'output_text',text}]}],usage:counts};
      return stream?[{type:'response.created',response:{id:response.id}},{type:'response.output_text.delta',delta:text},{type:'response.completed',response}]:response;
    }
    case 'claude':{
      const message={type:'message',id:'msg_test',role:'assistant',content:[{type:'text',text}],stop_reason:'end_turn',usage:counts};
      return stream?[{type:'message_start',message:{id:message.id,usage:{input_tokens:4}}},{type:'content_block_start',index:0,content_block:{type:'text',text:''}},{type:'content_block_delta',index:0,delta:{type:'text_delta',text}},{type:'content_block_stop',index:0},{type:'message_delta',delta:{stop_reason:'end_turn'},usage:{output_tokens:2}},{type:'message_stop'}]:message;
    }
    case 'gemini':{
      const data={candidates:[{content:{parts:[{text}]},finishReason:'STOP'}],usageMetadata:{promptTokenCount:4,candidatesTokenCount:2,totalTokenCount:6}};
      return stream?[data]:data;
    }
    default:{
      const message={role:'assistant',content:text};
      if(!stream)return {id:'chat_test',choices:[{message,finish_reason:'stop'}],usage};
      // As in LiteLLM's streaming wire tests, usage can arrive after finish.
      return [{choices:[{index:0,delta:message}]},{choices:[{index:0,delta:{},finish_reason:'stop'}]},{choices:[],usage}];
    }
  }
}
const upstream=createServer(async(req,res)=>{
  try{
    const url=new URL(req.url,'http://127.0.0.1');
    res.setHeader('X-RateLimit-Limit-Requests','100');
    res.setHeader('X-RateLimit-Remaining-Requests','0');
    res.setHeader('X-RateLimit-Reset-Requests','2m30s');
    if(subscriptionReply(req,res,url)){req.resume();return;}
    const id=url.pathname.split('/')[1];
    if(id==='muse-app' && url.pathname.endsWith('/readyz')){
      assert.equal(req.headers.authorization,undefined);
      return res.end(JSON.stringify({ready:true,driver:{driver:'fixture'}}));
    }
    const {prefix,model}=sites.get(id);
    if(id==='command-code')commandProtocols.add(url.pathname.substring(prefix.length));
    const protocol=id==='antigravity'?'claude':['muse','muse-code','muse-app','command-code'].includes(id) && url.pathname.endsWith('/responses')?'openai':id;
    const header=({gemini:'x-goog-api-key',claude:'x-api-key',mimo:'api-key'})[protocol]||'authorization';
    const credential='test-'+id;
    if(id==='officeace')assert.equal(req.headers.authorization,'Basic '+Buffer.from('test-app:test-secret').toString('base64'));
    else if(id==='codearts')assert.match(req.headers.authorization,/^SDK-HMAC-SHA256 Access=test-access,/);
    else assert.equal(req.headers[header],header==='authorization'?'Bearer '+credential:credential);
    assert.equal(req.method,'POST');
    let raw='';
    for await(const chunk of req)raw+=chunk;
    const body=JSON.parse(raw);
    const stream=id==='gemini'?url.pathname.endsWith(':streamGenerateContent'):body.stream===true;
    if(id==='typesafe'){
      assert.equal(url.pathname,prefix+'/systemone');
      assert.equal(body.model,model);
      assert.equal(body.questions.check.type,'noul');
      return res.end(JSON.stringify({model,answers:{check:{type:'noul',noul:0.98}},usage:counts}));
    }
    const suffix=({openai:'/responses',codex:'/responses',claude:'/messages',gemini:'/models/'+model+':'+(stream?'streamGenerateContent':'generateContent')})[protocol]||'/chat/completions';
    assert.equal(url.pathname,prefix+suffix);
    if(id!=='gemini')assert.equal(body.model,model);
    const data=reply(id==='codex'?'openai':protocol,stream,'ack-'+id);
    res.setHeader('Content-Type',stream?'text/event-stream':'application/json');
    if(!stream)return res.end(JSON.stringify(data));
    for(const event of data)res.write('data: '+JSON.stringify(event)+'\n\n');
    res.end((native.has(protocol)||id==='codex')?'':'data: [DONE]\n\n');
  }catch(e){
    upstreamErrors.push(e);
    res.writeHead(400).end('unexpected request');
  }
});

async function listen(server){
  server.listen(0,'127.0.0.1');
  await once(server,'listening');
  return '127.0.0.1:'+server.address().port;
}
const reservation=createServer();
const addr=await listen(reservation);
await new Promise(resolve=>reservation.close(resolve));
const base='http://'+addr;
const mock='http://'+await listen(upstream);
const dir=await mkdtemp(path.join(tmpdir(),'relaypool-sdk-'));
const env=Object.fromEntries(Object.entries(process.env).filter(([name])=>!/^RELAYPOOL_|^(HTTPS?|ALL)_PROXY$/i.test(name)));
const server=spawn(path.resolve(process.argv[2]),[],{cwd:dir,windowsHide:true,stdio:'ignore',
  env:{...env,RELAYPOOL_LISTEN:addr,RELAYPOOL_API_KEY:key,RELAYPOOL_DATA_DIR:path.join(dir,'data'),RELAYPOOL_RUNTIME_DIR:path.join(dir,'runtime')}});
const closed=once(server,'close');
async function admin(route,data){
  const result=await fetch(base+'/admin/'+route,{method:data?'POST':'GET',headers:{Authorization:'Bearer '+key,'Content-Type':'application/json'},body:data?JSON.stringify(data):undefined,signal:AbortSignal.timeout(5000)});
  assert(result.ok,route+' HTTP '+result.status);
  return result.json();
}
try{
  for(let i=0;i<100;i++){
    if(server.exitCode!==null)throw Error('test server exited');
    if(await fetch(base+'/readyz').then(r=>r.ok).catch(()=>false))break;
    await wait(100);
  }
  const api=new OpenAI({apiKey:key,baseURL:base+'/v1',maxRetries:0,timeout:5000});
  const channels=(await admin('providers')).data.filter(p=>p.auth_types.includes('api_key'));
  assert.equal(channels.length,47,'unexpected API channel count, review coverage');
  for(const p of channels){
    const id=p.id;
    const model=({'muse-code':'muse-spark-1.3','muse-app':'muse-chat',muse:'muse-spark-1.3',antigravity:'claude-sample',typesafe:'jev-latest','opencode-zen':'deepseek-v4-pro','opencode-go':'glm-5.3','command-code':'gpt-test'})[id]||(native.has(id)?'sample':'openai/sample');
    const prefix='/'+id+new URL(p.default_base_url||mock+(id==='antigravity'?'/antigravity':'/v1')).pathname.replace(/\/$/,'');
    const upstreamPrefix=id==='antigravity'?prefix+'/v1':id.startsWith('opencode-')?prefix.replace(/\/v1$/,'/openai/v1'):prefix;
    sites.set(id,{prefix:upstreamPrefix,model});
    const credential=JSON.stringify({api_key:'test-'+id,models:[model],base_url:mock+prefix});
    const form={provider:id,region:p.default_region,auth_type:'api_key',credential};
    assert.equal((await admin('accounts/preview',form)).state,'local',id);
    await admin('accounts',{...form,name:'sdk-'+id,enabled:true});
  }
  for(const [id,fields] of Object.entries(subscriptions)){
    const prefix=fields.base_url||'';
    const region=['codex','trae-intl'].includes(id)?'global':'cn';
    const credential=JSON.stringify({...fields,region,base_url:mock+prefix,api_host:mock,models:['sample']});
    const form={provider:id,region,auth_type:'oauth',credential};
    assert.equal((await admin('accounts/preview',form)).state,'local',id);
    await admin('accounts',{...form,name:'sdk-'+id,enabled:true});
    sites.set(id,{prefix,model:'sample'});
  }
  assert.equal(sites.size,53,'missing channel');
  const listing=await api.models.list();
  const failures=[];
  for(const [id,{model}] of sites){
    try{
      const qualified=id+'/'+model;
      assert(listing.data.some(m=>m.id===qualified||m.variants?.some(v=>v.id===qualified)),'missing model');
      const content=id==='typesafe'?JSON.stringify({state:'test',questions:{check:{type:'noul',instructions:'Is this text?'}}}):'test';
      const expected=id==='typesafe'?'{"check":{"type":"noul","noul":0.98}}':'ack-'+id;
      const input={model:qualified,messages:[{role:'user',content}]};
      const normal=await api.chat.completions.create(input);
      assert.equal(normal.choices[0].message.content,expected);
      assert.equal(normal.usage?.total_tokens,6);
      const events=await api.chat.completions.create({...input,stream:true,stream_options:{include_usage:true}});
      let text='',tokens,finish;
      for await(const event of events){
        text+=event.choices[0]?.delta?.content||'';
        if(event.usage)tokens=event.usage.total_tokens;
        if(event.choices[0]?.finish_reason)finish=event.choices[0].finish_reason;
      }
      assert.equal(text,expected);
      assert.equal(finish,'stop');
      assert.equal(tokens,6);
      const response=await api.responses.create({model:qualified,input:content});
      assert.equal(response.output_text,expected);
      const msg=await fetch(base+'/v1/messages',{method:'POST',headers:{'x-api-key':key,'anthropic-version':'2023-06-01','Content-Type':'application/json'},body:JSON.stringify(input),signal:AbortSignal.timeout(5000)});
      assert.equal(msg.status,200,'Messages HTTP '+msg.status);
      assert.equal((await msg.json()).content[0].text,expected);
    }catch(e){failures.push(id+': '+e.message);}
  }
  const accounts=(await admin('accounts')).data;
  let verification=0;
  for(const stream of [false,true]){
  const checks=await fetch(base+'/admin/accounts/test',{method:'POST',headers:{Authorization:'Bearer '+key,'Content-Type':'application/json'},body:JSON.stringify({stream,ids:accounts.map(a=>a.id)}),signal:AbortSignal.timeout(30000)});
  assert.equal(checks.status,200);
  const results=(await checks.text()).split('\n').filter(x=>x.startsWith('data:')).map(x=>JSON.parse(x.slice(5))).filter(e=>e.type==='result').map(e=>e.result);
  assert.equal(results.length,sites.size);
  for(const r of results)if(r.status!=='success'||r.stream!==stream)failures.push(r.name+' verification: '+r.message);
  verification+=results.length;
  }
  const overview=await admin('accounts/overview');
  for(const account of overview.accounts){
    const local=await admin('accounts/'+account.id+'/inspect/catalog?local=1');
    if(!local.models?.includes(sites.get(account.provider).model))failures.push(account.provider+' local catalog');
    const win=account.cached_quota?.limits?.[0]?.windows?.[0];
    if(win?.remaining!==0||win.total!==100||!win.reset_at)failures.push(account.provider+' limit window');
  }
  assert.equal(overview.accounts.length,sites.size);
  assert.deepEqual(upstreamErrors.map(e=>e.message),[]);
  assert.deepEqual([...commandProtocols].sort(),['/chat/completions','/responses']);
  assert.deepEqual(failures,[]);
  console.log(JSON.stringify({channels:sites.size,api:channels.length,subscriptions:Object.keys(subscriptions).length,nonstream:sites.size,stream:sites.size,responses:sites.size,messages:sites.size,verification,catalogs:overview.accounts.length,limits:overview.accounts.length,real_upstream:false}));
}finally{
  upstream.close();
  if(server.exitCode===null)server.kill();
  await closed;
  if(path.dirname(dir)===path.resolve(tmpdir())&&path.basename(dir).startsWith('relaypool-sdk-')){
    await rm(dir,{recursive:true,force:true,maxRetries:4,retryDelay:200});
  }
}
