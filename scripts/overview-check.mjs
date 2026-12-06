// 概览展示逻辑的边界验收，使用合成响应，不调用正式服务。
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
const saved=new Map(),storage={getItem:key=>saved.get(key)??null,setItem:(key,value)=>saved.set(key,value)};
const callbacks=[],scope={window:{localStorage:storage,RPFMT:{dur:()=>"一分钟",latency:value=>value+" ms"}},document:{hidden:false},setInterval:fn=>callbacks.push(fn),Intl,Date,Set,Map,Number,Promise};
runInNewContext(readFileSync(fileURLToPath(new URL('../web/src/overview.js',import.meta.url)),'utf8'),scope);
const create=()=>scope.window.RPOverview.createVM(x=>x);
let checked=0;
function check(name,fn){fn();checked++;console.log('通过：'+name);}
const vm=create();
check('统计尚未读取时不宣称没有请求',()=>assert.ok(vm.chartEmpty.includes('暂不可用')));
check('有效零耗时与缺失耗时分别显示',()=>{assert.equal(vm.duration(0),'0 ms');assert.equal(vm.duration(12),'12 ms');for(const value of [null,undefined,'',NaN,-1])assert.equal(vm.duration(value),'—');});
vm.setAutoRefresh(false);
check('关闭自动刷新后重新创建页面仍保留选择',()=>assert.equal(create().autoRefresh,false));
vm.setAutoRefresh(true);
check('自动刷新可再次开启并保存',()=>assert.equal(create().autoRefresh,true));
scope.window.localStorage=undefined;
check('浏览器存储不可用时页面仍可使用',()=>{const fresh=create();assert.equal(fresh.autoRefresh,true);fresh.setAutoRefresh(false);assert.equal(fresh.autoRefresh,false);});
scope.window.localStorage=storage;
vm.accounts=[{id:'no-credential',enabled:true,status:'ready',models:['m']},{id:'healthy',enabled:true,status:'ready',has_credential:true,models:['m','n']},{id:'cooling',enabled:true,status:'cooldown',has_credential:true,models:['m']},{id:'bad',enabled:true,ready:false,has_credential:true,models:[]},{id:'disabled',enabled:false,has_credential:true}];
check('未配置和停用账号不会冒充可调度',()=>{assert.equal(vm.counts.ready,1);assert.equal(vm.counts.offline,2);assert.equal(vm.counts.disabled,1);assert.equal(vm.counts.cooldown,1);});
check('型号目录按实际型号去重',()=>assert.equal(vm.counts.models,2));
check('问题提醒跳过人工停用账号',()=>assert.ok(vm.issues.every(i=>i.id!=='disabled')));
vm.stats={summary:{requests:3,successes:1,failures:1,in_flight:1,tokens_reported:0},series:[{start:'2026-10-10T00:00:00Z',requests:1,successes:1,failures:0,in_flight:0,total_tokens:0,tokens_reported:0}]};
check('成功率分母排除正在生成',()=>assert.equal(vm.completed,2));
check('成功率与结果占比使用各自正确分母',()=>{assert.equal(vm.successRate,50);assert.ok(Math.abs(vm.requestSegments[0].share-100/3)<0.001);});
check('零用量构成不会出现无效百分比',()=>assert.ok(vm.tokenParts.every(p=>p.share===0)));
const perAccount=create();
perAccount.accounts=[{id:'a',name:'账号 A'},{id:'idle',name:'闲置'}];
perAccount.stats={accounts:[
  {account_id:'a',requests:3,cached_tokens:90,sample_input_tokens:100,cache_samples:1},
  {account_id:'deleted',requests:1,cached_tokens:0,sample_input_tokens:900,cache_samples:1},
  {account_id:'',requests:1,cached_tokens:0,sample_input_tokens:0,cache_samples:0}
]};
check('账号汇总保留闲置、已移除和未分配记录',()=>{
  assert.deepEqual(Array.from(perAccount.accountActivity,r=>r.name),['账号 A','deleted','未记录账号','闲置']);
  assert.equal(perAccount.accountActivity[3].requests,0);
});
check('缓存命中率按有上报的输入量加权',()=>{
  const t=perAccount.cacheTotals;
  assert.equal(t.samples,2); assert.equal(100*t.read/t.input,9);
});
const empty=create();
check('未读取数据不显示成功率或健康状态',()=>{assert.equal(empty.successRate,null);assert.equal(empty.serviceTone,'unknown');});
empty.stats={summary:{requests:2,in_flight:2}};
check('全部请求进行中时成功率仍然未知',()=>assert.equal(empty.successRate,null));
empty.stats={summary:{prompt_tokens:30,completion_tokens:10},models:[{model:'a',requests:1},{model:'b',requests:5}],errors:[{kind:'a',count:1},{kind:'b',count:3}]};
check('输入输出占比独立于请求数',()=>{assert.equal(empty.tokenParts[0].share,75);assert.equal(empty.tokenParts[1].share,25);});
check('摘要按实际数量选取且不修改原始排序',()=>{assert.equal(empty.topModel.model,'b');assert.equal(empty.topFailure.kind,'b');assert.equal(empty.stats.models[0].model,'a');assert.equal(empty.stats.errors[0].kind,'a');});
vm.selectChartMode('tokens');
check('未知用量不伪造零用量图表',()=>assert.equal(vm.chartHasData,false));
vm.stats.summary.tokens_reported=1;vm.stats.series[0].tokens_reported=1;
check('确实上报零用量仍有样本',()=>assert.equal(vm.chartHasData,true));
vm.stats.series.push({start:'2026-10-10T01:00:00Z',tokens_reported:0},{start:'2026-10-10T02:00:00Z',tokens_reported:1,total_tokens:15});
check('未知时段断开线段且零曲线不除零',()=>{assert.equal((vm.chart.paths[0].d.match(/M/g)||[]).length,2);assert.ok(!/NaN|Infinity/.test(vm.chart.paths[0].d));});
vm.ready={ok:false};check('后台未就绪时不宣称已准备好',()=>assert.ok(vm.serviceTitle.includes('不可确认')));
const success={version:async()=>({version:'fixture'}),readyz:async()=>({ok:true}),listAccounts:async()=>({data:vm.accounts}),listArmor:async()=>({data:[]}),keyPermissions:async()=>({armor:{enabled:false}}),checkinSchedule:async()=>({enabled:true,hours:[9,21]}),listRequests:async()=>({data:[]}),stats:async key=>({...vm.stats,window:key,window_label:key})};
scope.RP=success;
await vm.reload();
check('全局预设关闭也明确展示',()=>assert.equal(vm.armorLabel,'已关闭'));
success.stats=async()=>{throw new Error('模拟统计暂不可读');};
await vm.reload();
check('统计失败不清空账号或隐藏错误',()=>{assert.equal(vm.accounts.length,5);assert.ok(vm.statsError);assert.equal(vm.stats.summary.requests,3);});
await vm.setWindow('1h');
check('范围切换失败保留原范围及其统计',()=>{assert.equal(vm.window,'24h');assert.equal(vm.stats.window,'24h');assert.ok(vm.statsError);});
let release;success.stats=key=>new Promise(resolve=>{release=()=>resolve({...vm.stats,window:key,window_label:key});});
const pending=vm.setWindow('7d');await vm.setWindow('1h');
check('切换读取期间不提前改标签也不叠加请求',()=>{assert.equal(vm.window,'24h');assert.equal(vm.statsLoading,true);});
release();await pending;
check('成功读取后范围与数据一起切换',()=>{assert.equal(vm.window,'7d');assert.equal(vm.stats.window,'7d');assert.equal(vm.statsLoading,false);});
success.stats=async key=>({...vm.stats,window:key,window_label:key});
const originalVersion=success.version,originalArmor=success.listArmor;
success.version=success.listArmor=async()=>{throw Error('模拟部分模块失败');};
await vm.reload();
check('部分模块失败保留旧数据并逐项标明',()=>{assert.equal(vm.version.version,'fixture');assert.ok(vm.failedSections.includes('版本信息'));assert.ok(vm.failedSections.includes('预设目录'));assert.equal(vm.error,'');});
success.version=originalVersion;success.listArmor=originalArmor;await vm.reload();
check('恢复读取后清除部分模块失败提示',()=>assert.equal(vm.failedSections.length,0));
success.listAccounts=async()=>{throw new Error('模拟账号列表失败');};
await vm.reload();
check('账号失败保留旧数据并标记失败',()=>{assert.equal(vm.accounts.length,5);assert.ok(vm.error);});
let reads=0;const watch=create();watch.reload=async()=>{reads++;};scope.window.RPAPP={authed:true,route:'chat',overview:watch};
callbacks[0]();check('离开概览不轮询',()=>assert.equal(reads,0));
scope.window.RPAPP.route='overview';scope.document.hidden=true;callbacks[0]();check('隐藏页面不轮询',()=>assert.equal(reads,0));
scope.document.hidden=false;watch.refreshing=true;callbacks[0]();check('刷新不会叠加请求',()=>assert.equal(reads,0));
watch.refreshing=false;callbacks[0]();check('可见概览允许自动刷新',()=>assert.equal(reads,1));
console.log(JSON.stringify({passed:true,checks:checked,real_upstream_called:false}));
