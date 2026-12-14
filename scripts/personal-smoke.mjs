// Read-only browser/API smoke check for a local personal-edition deployment.
// Set RELAYPOOL_SMOKE_KEY_FILE to a local file containing the management key.
import {spawn} from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import {tmpdir} from 'node:os';
import assert from 'node:assert/strict';
const base=process.env.RELAYPOOL_SMOKE_BASE||'http://127.0.0.1:8788';
assert(['127.0.0.1','localhost'].includes(new URL(base).hostname));
const key=fs.readFileSync(process.env.RELAYPOOL_SMOKE_KEY_FILE==='-'?0:process.env.RELAYPOOL_SMOKE_KEY_FILE,'utf8').trim();
const headers={Authorization:'Bearer '+key};
let checks=0;
const check=(ok,label)=>{assert(ok,label);checks++;};
for(const route of ['/healthz','/readyz','/admin/accounts','/admin/keys','/admin/stats','/v1/models','/console/']){
 const r=await fetch(base+route,{headers});check(r.status===200,route);
}
check((await fetch(base+'/admin/accounts')).status===401,'authentication still required');
for(const route of ['/user/','/user/api/register','/admin/users','/admin/commerce','/payments/epay/notify','/admin/network','/admin/network/tunnel','/console/user/','/console/users.js','/console/commerce.js','/console/network.js']){
 check((await fetch(base+route,{headers})).status===404,'removed '+route);
}
const browser=process.env.RELAYPOOL_BROWSER||'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe';
const profile=fs.mkdtempSync(path.join(tmpdir(),'relaypool-personal-smoke-'));
let stderr='';
const child=spawn(browser,['--headless=new','--disable-gpu','--no-first-run','--no-default-browser-check','--remote-debugging-port=0','--user-data-dir='+profile,'about:blank'],{stdio:['ignore','ignore','pipe'],windowsHide:true});
child.stderr.on('data',d=>stderr+=d.toString());
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
let ws;
try{
 let match;for(let i=0;i<100;i++){match=stderr.match(/DevTools listening on (ws:\/\/[^\s]+)/);if(match)break;
  // Windows Edge may write only the profile's DevToolsActivePort file.
  const portFile=path.join(profile,'DevToolsActivePort');
  if(fs.existsSync(portFile)){
   const port=Number(fs.readFileSync(portFile,'utf8').split(/\r?\n/)[0]);
   if(Number.isInteger(port)&&port>0&&port<65536){match=[null,'ws://127.0.0.1:'+port];break;}
  }
  await sleep(100);}
 assert(match,'browser debugger did not start');
 const debugOrigin=new URL(match[1]);
 const tabs=await(await fetch('http://'+debugOrigin.host+'/json/list')).json();
 ws=new WebSocket(tabs.find(t=>t.type==='page').webSocketDebuggerUrl);
 await new Promise((res,rej)=>{ws.addEventListener('open',res,{once:true});ws.addEventListener('error',rej,{once:true});});
 let id=0;const pending=new Map(),errors=[];
 ws.addEventListener('message',e=>{const m=JSON.parse(e.data);if(m.id&&pending.has(m.id)){const p=pending.get(m.id);pending.delete(m.id);clearTimeout(p.timer);m.error?p.reject(Error(m.error.message)):p.resolve(m.result);}if(m.method==='Runtime.exceptionThrown')errors.push(m.params.exceptionDetails.exception?.description?.split('\n')[0]||m.params.exceptionDetails.text);});
 const send=(method,params={})=>new Promise((resolve,reject)=>{const i=++id;const timer=setTimeout(()=>{pending.delete(i);reject(Error('CDP timeout '+method));},15000);pending.set(i,{resolve,reject,timer});ws.send(JSON.stringify({id:i,method,params}));});
 const evaluate=async expression=>{const r=await send('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});if(r.exceptionDetails)throw Error(r.exceptionDetails.text);return r.result.value;};
 await send('Runtime.enable');
 await send('Page.navigate',{url:base+'/console/'});
 for(let i=0;i<100;i++){if(await evaluate('Boolean(window.RPAPP?.gate)'))break;await sleep(100);}
 await evaluate(`window.RPAPP.gate.keyInput=${JSON.stringify(key)}; window.RPAPP.gate.submit()`);
 for(let i=0;i<100;i++){if(await evaluate('Boolean(window.RPAPP?.authed && window.RPAPP?.overview)'))break;await sleep(100);}
 check(await evaluate('Boolean(window.RPAPP?.authed)'),'browser login: '+await evaluate('JSON.stringify({hasApp:!!window.RPAPP,error:window.RPAPP?.conn?.connError,title:document.title})')+' '+errors.join('; '));
 for(const route of ['overview','accounts','chat','armor','logs','keys','settings']){
  await evaluate(`location.hash='#/${route}'`);
  let loaded=false;for(let i=0;i<100;i++){loaded=await evaluate(`window.RPAPP?.route===${JSON.stringify(route)} && !!document.querySelector('.route.${route==='accounts'?'accounts-page':route==='overview'?'overview-page':route==='chat'?'chat-route':route==='logs'?'logs-page':route==='keys'?'keys-page':route==='settings'?'settings-page':'route'}')`);if(loaded)break;await sleep(100);}
  check(loaded,'browser route '+route);
  if(route==='logs' && process.env.RELAYPOOL_SMOKE_VERIFY==='1'){
   const results=await evaluate(`(async()=>{
    const logs=RPAPP.logs,next=()=>new Promise(r=>setTimeout(r,60));
    logs.advancedOpen=true;
    logs.list=[{id:'req_fixture',requested_model:'vendor/sample',mapped_model:'sample-v2',status:'ok',protocol:'chat.completions',created_at:new Date().toISOString(),reply_state:'truncated',attempt_count:2,route_trace:{target_model:'sample',reported_model_differs:true,prior_ms:70,changed_provider:true,steps:[{strategy:'adaptive',matched:4,candidates:2,cooling:1,busy:1},{strategy:'adaptive',matched:1,candidates:1}]}}];
    await next();
    const options=document.querySelector('#logs-reply')?.options.length;
    document.querySelector('.log-row')?.click();await next();
    const panel=document.querySelector('.log-route-report'), summary=panel?.innerText||'';
    panel?.querySelector('button')?.click();await next();
    const filter=logs.filter.reply_state;
    await logs.clearFilters();
    return [options,summary,filter,logs.filter.reply_state];
   })()`);
   check(results[0]===8,'reply category options');
   for(const label of ['达到输出上限','跨渠道换号','冷却 1','并发已满 1','第 2 次选号','型号与路由目标有差异'])check(results[1].includes(label),'trace UI '+label);
   check(results[2]==='truncated' && results[3]==='','reply filters and reset');
  }
 }
 check(await evaluate(`!document.querySelector('a[href="#/users"],a[href="#/commerce"],a[href="#/network"]')`),'removed navigation');
 for(const route of ['users','commerce','network']){await evaluate(`location.hash='#/${route}'`);await sleep(300);check(await evaluate(`window.RPAPP.route==='overview'`),'removed browser route '+route);}
 if(process.env.RELAYPOOL_SMOKE_PROVIDERS==='1'){
  await evaluate("location.hash='#/accounts'");
  for(let i=0;i<100;i++){if(await evaluate("window.RPAPP.route==='accounts' && window.RPAPP.accounts.providers.length>0"))break;await sleep(100);}
  await evaluate("window.RPAPP.accounts.openAPICreate()");
  await sleep(100);
  check(await evaluate("document.querySelector('#field-6').options.length===window.RPAPP.accounts.providers.filter(p=>p.auth_types.includes('api_key')).length"),'API-only selector');
  const choose=async family=>{
    await evaluate(`(()=>{const el=document.querySelector('#field-6'); el.value=${JSON.stringify(family)}; el.dispatchEvent(new Event('change',{bubbles:true}))})()`);
    await sleep(100);
  };
  const apiProfiles=await evaluate("window.RPAPP.accounts.providers.filter(p=>p.auth_types.includes('api_key')).map(p=>p.id)");
  for(const family of apiProfiles){
    await choose(family);
    check(await evaluate(`(()=>{const a=window.RPAPP.accounts,p=a.selectedProvider;
      return p.id===${JSON.stringify(family)} && a.form.auth_type==='api_key'
        && document.querySelector('#field-7').value===p.default_region
        && document.querySelector('#field-13').value===(p.default_base_url||'')
        && document.querySelector('#field-14').value==='';
    })()`),'API form defaults '+family);
  }
  await choose('muse-app');
  check(await evaluate("document.querySelector('#field-13').value==='http://127.0.0.1:18610/v1' && !!document.querySelector('#bridge-account')"),'Muse App bridge form');
  await choose('muse-code');
  check(await evaluate("document.querySelector('#field-13').value==='http://127.0.0.1:8788/v1' && !document.querySelector('#bridge-account')"),'Muse Code bridge form');
  await choose('glm');
  check(await evaluate("window.RPAPP.accounts.selectedProvider.models_required && document.querySelector('#field-7').value==='cn'"),'GLM manual model form');
  await evaluate(`for(const [id,value] of [['field-14','synthetic-preview-key'],['field-15','sample']]){
    const el=document.getElementById(id);el.value=value;el.dispatchEvent(new Event('input',{bubbles:true}));
  }`);
  await evaluate("document.querySelector('#account-preview').click()");
  for(let i=0;i<60;i++){if(await evaluate("!!window.RPAPP.accounts.preview"))break;await sleep(100);}
  check(await evaluate("window.RPAPP.accounts.preview?.state==='local'"),'local credential preview');
  await choose('openrouter');
  check(await evaluate("!window.RPAPP.accounts.preview && !document.querySelector('#field-14').value && document.querySelector('#field-7').value==='global' && document.querySelector('#field-13').value==='https://openrouter.ai/api/v1'"),'switching clears key, model preview and changes region');
  await evaluate("window.RPAPP.accounts.preview={state:'catalog',details:[{id:'openai/example',tools:true,context_window:2048}]}");
  await sleep(100);
  await evaluate("document.querySelector('.acc-preview-models button').click()");
  check(await evaluate("window.RPAPP.accounts.form.api_models==='openai/example'"),'catalog model selection retains organization prefix');
  await evaluate("document.querySelector('.acc-preview-models button').click()");
  check(await evaluate("window.RPAPP.accounts.form.api_models===''"),'remove model selection');
  await evaluate("window.RPAPP.accounts.closeOnboard()");
  check(await evaluate("window.RPAPP.accounts.providers.filter(p=>p.browser_login).length===14&&window.RPAPP.accounts.providers.filter(p=>p.quota_supported).length===22"),'provider capabilities');
  // Exercise each real platform button against a simulated browser handshake.
  // No provider requests or account changes are made by this section.
  const quick=await evaluate(`(async()=>{
   const a=RPAPP.accounts,real={open:window.open,start:RP.startLogin,poll:RP.loginStatus,cancel:RP.cancelLogin};
   const results=[],next=()=>new Promise(r=>setTimeout(r,20));
   let sent,opened,blocked=false;
   try{
    window.open=()=>blocked?null:{document:document.implementation.createHTMLDocument(),location:{replace(url){opened=url}},close(){}};
    RP.startLogin=async req=>{
     sent=req;
     const mode=req.provider.startsWith("muse-")?"local_browser":req.provider==="codex"?"device":"callback";
     return {auth_url:"https://example.invalid/"+req.provider,mode,login_id:"fixture"};
    };
    RP.loginStatus=async()=>({status:"pending"});
    RP.cancelLogin=async()=>{};
    for(const p of a.loginProviders){
     sent=opened=null;
     a.openOnboard('login');await next();
     const btn=[...document.querySelectorAll('[data-login]')].find(el=>el.dataset.login===p.id);
     btn?.click();await next();
     results.push([p.id,!!btn && sent?.provider===p.id && sent.region===p.default_region &&
       !sent.client_id && !sent.client_secret && !sent.project_id && !sent.proxy_url && a.login.step==='wait' &&
       (p.id.startsWith("muse-")?!opened:opened===a.login.authUrl)]);
     a.closeOnboard();await next();
    }
    blocked=true;a.openOnboard('login');await next();
    document.querySelector('[data-login="workbuddy"]').click();await next();
    results.push(['blocked',a.login.popupBlocked && document.body.innerText.includes('授权页未自动打开')]);
    a.closeOnboard();
   }finally{window.open=real.open;RP.startLogin=real.start;RP.loginStatus=real.poll;RP.cancelLogin=real.cancel;}
   return results;
  })()`);
  check(quick.length===15,'all browser buttons');
  for(const [family,ok] of quick)check(ok,'one click '+family);
  for(const family of ['grok','gemini','antigravity']){
   await evaluate("window.RPAPP.accounts.openOnboard('login')");
   await sleep(80);
   await evaluate(`(()=>{document.querySelector('#login-advanced').click();const el=document.querySelector('#login-provider');el.value='${family}';el.dispatchEvent(new Event('change',{bubbles:true}))})()`);
   await sleep(80);
   if(family==='grok'){
    check(await evaluate("!!document.querySelector('#login-client')"),'xAI client field');
   }else{
    check(await evaluate("document.body.innerText.includes('使用 Google 登录') && document.querySelector('#login-google-client')?.closest('details')?.open===false && !document.querySelector('#login-google-project').value"),'Google defaults '+family);
    await evaluate("Object.assign(window.RPAPP.accounts.login,{step:'wait',mode:'google_code',authUrl:'https://accounts.google.com/'})");
    await sleep(80);
    check(await evaluate("!!document.querySelector('#login-callback') && document.body.innerText.includes('Google 一次性授权码')"),'Google code input '+family);
   }
   await evaluate("window.RPAPP.accounts.closeOnboard()");
  }
  for(const family of ['muse-code','muse-app']){
   await evaluate("window.RPAPP.accounts.openOnboard('login')");
   await sleep(80);
   await evaluate(`(()=>{document.querySelector('#login-advanced').click();const el=document.querySelector('#login-provider');el.value='${family}';el.dispatchEvent(new Event('change',{bubbles:true}))})()`);
   await sleep(80);
   check(await evaluate(`window.RPAPP.accounts.login.form.provider==='${family}' && document.querySelector('#login-region').value==='global' && document.body.innerText.includes('${family==='muse-app'?'网关主机':'官方 Muse Code'}')`),'Muse login form '+family);
   await evaluate("Object.assign(window.RPAPP.accounts.login,{step:'wait',mode:'local_browser',progress:'模拟授权进度'})");
   await sleep(80);
   check(await evaluate("document.body.innerText.includes('模拟授权进度')&&!document.body.innerText.includes('打开授权页')"),'Muse local login progress '+family);
   await evaluate("window.RPAPP.accounts.closeOnboard()");
  }
 }
 if(process.env.RELAYPOOL_SMOKE_HUAWEI==='1'){
  await evaluate(`location.hash='#/accounts'`);
  for(let i=0;i<100;i++){if(await evaluate(`window.RPAPP.route==='accounts' && window.RPAPP.accounts.providers.length>0`))break;await sleep(100);}
  for(const family of ['codearts','officeace']){
   check(await evaluate(`window.RPAPP.accounts.providers.some(p=>p.id===${JSON.stringify(family)}&&p.browser_login&&p.regions.length===1&&p.regions[0]==='cn')`),'Huawei provider '+family);
   await evaluate(`window.RPAPP.accounts.form.provider=${JSON.stringify(family)};window.RPAPP.accounts.selectProvider()`);await sleep(50);
   check(await evaluate(`window.RPAPP.accounts.form.region==='cn' && window.RPAPP.accounts.form.auth_type==='oauth'`),'Huawei credential form '+family);
   check(await evaluate(`window.RPAPP.accounts.credentialExample.includes(${JSON.stringify(family==='codearts'?'access_key':'model_app_key')})`),'Huawei credential guidance '+family);
  }
  await evaluate(`window.RPAPP.accounts.login.openPanel();window.RPAPP.accounts.login.form.provider='codearts';window.RPAPP.accounts.selectLoginProvider()`);
  check(await evaluate(`window.RPAPP.accounts.login.form.region==='cn' && window.RPAPP.accounts.loginProviders.some(p=>p.id==='officeace')`),'Huawei browser login selection');
  await evaluate(`window.RPAPP.accounts.closeLogin()`);
 }
 // Opt in only on an isolated smoke server. The account is disabled and the endpoint is local.
 if(process.env.RELAYPOOL_SMOKE_VERIFY==='1'){
  const fixture=await evaluate(`RP.createAccount({name:'verification-test',provider:'openai-compatible',region:'global',enabled:false,auth_type:'api_key',credential:JSON.stringify({api_key:'fixture',base_url:'http://127.0.0.1:9/v1',models:['sample']})})`);
  try{
   await evaluate("location.hash='#/accounts'");
   for(let i=0;i<80;i++){if(await evaluate("RPAPP.route==='accounts'"))break;await sleep(100);}
   await evaluate("RPAPP.accounts.viewMode='cards';RPAPP.accounts.reload()");
   await sleep(100);
   check(await evaluate(`(()=>{
    const card=[...document.querySelectorAll('.acc-blade')].find(c=>c.querySelector('.acc-blade-name')?.title.includes(${JSON.stringify(fixture.id)}));
    const button=[...(card?.querySelectorAll('button')||[])].find(b=>b.textContent.trim()==='详情');
    button?.click();return !!button;
   })()`),'click account detail');
   for(let i=0;i<80;i++){if(await evaluate("!!document.querySelector('.account-page [aria-label=账号网络出口]')"))break;await sleep(100);}
   check(await evaluate("document.querySelector('.account-page h1')?.textContent.includes('verification-test') && !!document.querySelector('.account-page [aria-label=账号网络出口]')"),'render account and egress '+errors.join('; '));
   for(let i=0;i<80;i++){if(await evaluate("!!window.RPAPP.accountDetail?.verification"))break;await sleep(100);}
   check(await evaluate("window.RPAPP.accountDetail?.verification?.plan===null && document.querySelector('[aria-label=验证模型]')?.value==='sample'"),'verification defaults '+errors.join('; '));
   check(await evaluate("!!document.querySelector('#account-media-panel') && document.querySelector('[aria-label=媒体类型]').options.length===2"),'media generation controls');
   await evaluate("window.RPAPP.accountDetail.probeStream=true;window.RPAPP.accountDetail.savePlan(true)");
   check(await evaluate("window.RPAPP.accountDetail.verification.plan?.model==='sample' && window.RPAPP.accountDetail.verification.plan?.stream===true && document.body.innerText.includes('下次验证')"),'verification plan persisted');
   await evaluate("window.RPAPP.accountDetail.savePlan(false)");
   check(await evaluate("window.RPAPP.accountDetail.verification.plan===null"),'verification plan disabled');
   const states=await evaluate(`(async()=>{
    const d=RPAPP.accountDetail, original=RP.getAccountDetail, getVerification=RP.getVerification;
    const acc=d.acc, next=()=>new Promise(r=>setTimeout(r,50));
    let unblock,late;
    try {
     RP.getAccountDetail=()=>new Promise(resolve=>late=resolve);
     const first=d.init('late');await next();
     const loading=document.body.innerText.includes('加载节点详情中');
     RP.getAccountDetail=original;
     RP.getVerification=()=>new Promise(resolve=>unblock=resolve);
     await d.init(acc.id);await next();
     const ready=!!document.querySelector('.account-page h1') && !d.loading;
     unblock({plan:null});late({account:{...acc,id:'late',name:'stale'}});await first;await next();
     const current=d.acc.id===acc.id;
     RP.getAccountDetail=async()=>{throw Error('测试读取失败')};
     await d.init(acc.id);await next();
     const retry=[...document.querySelectorAll('.account-page button')].find(b=>b.innerText==='重试');
     RP.getAccountDetail=original;RP.getVerification=getVerification;
     retry?.click();await next();
     return [loading,ready,current,!!retry,d.acc?.id===acc.id && !!document.querySelector('.account-page h1')];
    }finally{RP.getAccountDetail=original;RP.getVerification=getVerification;}
   })()`);
   for(const [i,name] of ['loading','independent verification','ignore stale responses','show retry','recover'].entries())check(states[i],'account detail '+name);
  }finally{await evaluate("RP.deleteAccount("+JSON.stringify(fixture.id)+")");}
 }
 check(errors.length===0,'no browser exceptions: '+errors.join('; '));
 console.log(JSON.stringify({passed:true,checks,real_upstream_chat_called:false}));
}finally{
 if(ws?.readyState===WebSocket.OPEN){
  ws.send(JSON.stringify({id:999999,method:'Browser.close'}));
  for(let i=0;i<40&&child.exitCode===null;i++)await sleep(100);
 }
 if(ws)ws.close();
 if(child.exitCode===null)child.kill();
 // Only remove the unique temporary profile allocated by this script.
 await sleep(500);
 if(path.dirname(profile)===path.resolve(tmpdir())&&path.basename(profile).startsWith('relaypool-personal-smoke-'))try{fs.rmSync(profile,{recursive:true,force:true,maxRetries:5,retryDelay:200});}catch(e){console.warn('Temporary browser profile cleanup failed',e.code);process.exitCode=1;}
}
