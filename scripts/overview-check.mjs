// 概览展示逻辑的边界验收，使用合成响应，不调用正式服务。
import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import {fileURLToPath} from 'node:url';
import assert from 'node:assert/strict';
const saved=new Map(),storage={getItem:key=>saved.get(key)??null,setItem:(key,value)=>saved.set(key,value)};
const callbacks=[],scope={window:{localStorage:storage,RPFMT:{dur:()=>"一分钟",latency:value=>value+" ms"}},document:{hidden:false},setInterval:fn=>callbacks.push(fn),Intl,Date,Set,Map,Number,Promise};
runInNewContext(readFileSync(fileURLToPath(new URL('../web/src/shared.js',import.meta.url)),'utf8'),scope);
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
let versionCalls=0,recentCalls=0;
const autoVM=create();
scope.RP={version:async()=>{versionCalls++;return {version:'v1'};},readyz:async()=>({ok:true}),listAccounts:async()=>({data:[{id:'a',name:'A',enabled:true,has_credential:true,status:'ready'}]}),listArmor:async()=>({data:[]}),keyPermissions:async()=>({armor:{enabled:false}}),checkinSchedule:async()=>({enabled:true,hours:[9]}),listRequests:async()=>{recentCalls++;return {data:[]};},stats:async key=>({...vm.stats,window:key,window_label:key,accounts:[{account_id:'a',requests:2,successes:2,failures:0,total_tokens:50,tokens_reported:1,cached_tokens:0,sample_input_tokens:0,cache_samples:0}]})};
await autoVM.reload(false);
await autoVM.reload(true);
check('自动轮询跳过已加载的静态元数据接口',()=>{assert.equal(versionCalls,1);assert.equal(recentCalls,2);});
autoVM.accounts.push({id:'idle',name:'空闲',enabled:true,has_credential:true,status:'ready'});
autoVM.hideIdleAccounts=true;
check('支持隐藏零调用账号但保留有记录账号',()=>{assert.equal(autoVM.hasIdleAccounts,true);assert.equal(autoVM.visibleAccountActivity.length,1);assert.equal(autoVM.visibleAccountActivity[0].account_id,'a');});

// Phase 1 新增概览功能回归测试：7 档窗口、全局筛选回滚、高清图表几何、模型拓扑与快捷操作。
const p1=create();
check('默认支持 7 档时间窗口含全部与今日',()=>{
  const keys=p1.windowOptions.map(w=>w.key);
  for(const k of ['1h','6h','today','24h','7d','30d','all'])assert.ok(keys.includes(k),k);
});
let filterCalls=[];
scope.RP={
  ...scope.RP,
  stats:async(key,filter)=>{
    filterCalls.push({key,filter:filter||null});
    if(filter?.provider==='bad')throw new Error('过滤失败');
    return {window:key,window_label:key,summary:{requests:4,successes:3,failures:1,in_flight:0,tokens_reported:2,total_tokens:100,prompt_tokens:70,completion_tokens:30},series:[
      {start:'2026-12-09T01:00:00Z',requests:2,successes:2,failures:0,in_flight:0,total_tokens:60,prompt_tokens:40,completion_tokens:20,tokens_reported:1,avg_latency_ms:400,latency_samples:2,avg_ttfb_ms:120,ttfb_samples:2},
      {start:'2026-12-09T02:00:00Z',requests:1,successes:1,failures:0,in_flight:0,total_tokens:0,prompt_tokens:0,completion_tokens:0,tokens_reported:0,avg_latency_ms:0,latency_samples:0,avg_ttfb_ms:0,ttfb_samples:0},
      {start:'2026-12-09T03:00:00Z',requests:1,successes:0,failures:1,in_flight:0,total_tokens:40,prompt_tokens:30,completion_tokens:10,tokens_reported:1,avg_latency_ms:800,latency_samples:1,avg_ttfb_ms:0,ttfb_samples:0}
    ],models:[{model:'claude-sonnet-4.5',requests:4,successes:3,failures:1,total_tokens:100}],providers:[],accounts:[],errors:[]};
  },
  clearAccountCooldown:async()=>({ok:true}),
  checkinAccount:async()=>({status:'success'}),
  getAccountQuota:async(id)=>({supported:true,status:'ok',quota:{remaining:800,total:1000,unit:'积分'}})
};
await p1.setWindow('all');
check('支持切换全部时间窗口',()=>assert.equal(p1.window,'all'));
await p1.setFilterScope('p:workbuddy');
check('按渠道筛选透传参数并更新状态',()=>{
  assert.equal(p1.filterScope,'p:workbuddy');
  assert.equal(filterCalls.at(-1).filter.provider,'workbuddy');
});
await p1.setFilterScope('p:bad');
check('筛选失败时保留原筛选条件',()=>assert.equal(p1.filterScope,'p:workbuddy'));
await p1.clearFilter();
check('高清 chartView 在缺少样本处正确断开且无 NaN',()=>{
  p1.selectChartMode('tokens');
  const cv=p1.chartView;
  assert.equal((cv.paths[0].d.match(/M/g)||[]).length,2);
  assert.ok(!/NaN|Infinity/.test(cv.paths[0].d+cv.paths[0].areaD));
  p1.selectChartMode('requests');
  const cvReq=p1.chartView;
  assert.ok(cvReq.paths[0].d.includes('C'),'3 点连续数据应生成三次平滑样条');
  assert.equal(cvReq.paths[2].mutedZero,true,'0 值的在途系列应抑制底线渲染');
  p1.chartIndex=2;p1.cursorPct=99;
  assert.equal(p1.chartView.popoverLeftPct,86);
  p1.selectChartStyle('bar');
  assert.ok(p1.chartView.bars.length>0);
});
p1.accounts=[
  {id:'wb1',name:'WorkBuddy 主力',provider:'workbuddy',region:'cn',enabled:true,has_credential:true,status:'ready',priority:20,weight:100,in_flight:1,effective_max_inflight:4,quota_supported:true,models:['claude-sonnet-4.5','deepseek-v4.1-flash','hy4flash','hy4flash-free','kling-video-v3','auto'],checkin:{supported:true,timezone:'UTC+8'}},
  {id:'ca1',name:'华为云码道',provider:'codearts',region:'cn',enabled:true,has_credential:true,status:'ready',priority:10,weight:50,in_flight:0,effective_max_inflight:2,models:['claude-sonnet-4.5','deepseek-v4.1-flash-1017'],model_cooldowns:{'claude-sonnet-4.5':'2026-12-10T00:00:00Z'}}
];
check('跨平台同源模型自动归并且大分类→小分类层次清晰',()=>{
  const routes=p1.modelRoutes;
  const sonnet=routes.find(r=>r.model==='claude-sonnet-4.5');
  assert.ok(sonnet && sonnet.accounts_total===2 && sonnet.accounts_ready===1 && sonnet.accounts_cooling===1);
  assert.equal(sonnet.matches[1].state,'model_cooldown');
  const ds=routes.find(r=>r.model==='deepseek-v4.1-flash');
  assert.ok(ds && ds.accounts_total===2 && ds.aliases.length===2,'deepseek-v4.1-flash 与 -1017 应归并为同一核心模型');
  assert.equal(ds.category_label,'DeepSeek');
  assert.equal(ds.subcategory,'DeepSeek V4.1 系列');
  const hy=routes.find(r=>r.model==='hunyuan-4-flash');
  assert.ok(hy && hy.accounts_total===1 && hy.aliases.length===2,'hy4flash 与 hy4flash-free 应合并且不重复计数账号');
  assert.equal(hy.category_id,'hunyuan');
  const kling=routes.find(r=>r.model==='kling-video-v3');
  assert.equal(kling.category_id,'media');
  const autoRoute=routes.find(r=>r.model==='auto');
  assert.equal(autoRoute.category_id,'routing');
  assert.ok(p1.groupedModelTree.some(c=>c.id==='deepseek' && c.subcategories.some(s=>s.name==='DeepSeek V4.1 系列')));
  p1.selectCategory('media');
  assert.equal(p1.activeModelRoute.category_id,'media');
  p1.selectCategory('all');
  assert.equal(p1.allCategoriesCollapsed,false,'初始应处于展开状态');
  p1.toggleAllCategories();
  assert.equal(p1.allCategoriesCollapsed,true,'首次切换应全部折叠');
  assert.ok(p1.groupedModelTree.every(c=>c.collapsed===true));
  p1.toggleAllCategories();
  assert.equal(p1.allCategoriesCollapsed,false,'再次切换应全部展开');
  assert.ok(p1.groupedModelTree.every(c=>c.collapsed===false));
});
check('能识别冷却账号与当日待领福利账号',()=>{
  assert.equal(p1.coolingItems.length,1);
  assert.equal(p1.pendingClaimAccounts.length,1);
});
await p1.refreshQuotas(true);
check('刷新额度写入格式化剩余额度',()=>assert.ok(p1.accountQuotaView(p1.accounts[0]).text.includes('800 / 1,000')));
await p1.claimPendingBenefits();
check('一键领取福利产生状态通知',()=>assert.ok(p1.actionNotice.includes('已一键领取')));
check('仪表盘圆环弧长、10段LED矩阵与并发块辅助计算准确',()=>{
  assert.ok(p1.reliabilityArc.offset>=0 && p1.reliabilityArc.offset<113.1);
  assert.equal(p1.cacheSegments.length,10);
  assert.equal(p1.slotBlocks({in_flight:1,max_inflight:4}).filter(b=>b.on).length,1);
  assert.ok(p1.chartView.latestDot && p1.chartView.latestDot.xPct>0);
});
check('支持从 summary 读取缓存汇总与上一周期环比趋势',()=>{
  const prevStats=p1.stats;
  p1.stats={
    ...prevStats,
    summary:{...prevStats.summary,requests:20,successes:19,failures:1,latency_avg_ms:400,latency_samples:19,total_tokens:2000,tokens_reported:20,cached_input_tokens:600,cache_sample_input_tokens:1000,cache_samples:10},
    prev_summary:{requests:10,successes:8,failures:2,success_pct:80,latency_avg_ms:500,latency_samples:10,total_tokens:1000,tokens_reported:10,cached_input_tokens:300,cache_sample_input_tokens:1000,cache_samples:5},
  };
  assert.equal(p1.cacheTotals.read,600);
  assert.equal(p1.cacheHitRate,60);
  assert.equal(p1.kpiDeltas.requests.text,'+100% 较上期');
  assert.equal(p1.kpiDeltas.success.tone,'good');
  assert.equal(p1.kpiDeltas.latency.tone,'good');
  assert.equal(p1.kpiDeltas.cache.text,'+30.0 pt');
  p1.stats=prevStats;
});

const overviewCalls=[];
scope.RP.overview=async(params)=>{
  overviewCalls.push(params);
  return {
    ready:{ok:true},
    accounts:[{id:'acc_1',name:'测试号',provider:'workbuddy',region:'cn',enabled:true,has_credential:true,models:['glm-5.2']}],
    recent:[{id:'req_ov1',status:'ok',mapped_model:'glm-5.2',provider:'workbuddy',account_id:'acc_1',created_at:new Date().toISOString()}],
    version:{version:'v-unified'},
    armor:{enabled:true,default:'glm',families:['glm'],count:1},
    key_armor:{enabled:true},
    schedule:{enabled:true,hours:[9],timezone:'Asia/Shanghai',utc_offset:'+08:00'},
    stats:{
      window:'24h',
      summary:{requests:4,successes:3,failures:1,failover_requests:1,failover_recovered:1,extra_attempts:1,armor_requests:2},
      series:[{start:new Date().toISOString(),requests:4,successes:3,failures:1}],
      accounts:[{account_id:'acc_1',requests:4,successes:3,failures:1}],
      providers:[{provider:'workbuddy',requests:4,successes:3,failures:1,success_pct:75}],
      models:[],model_accounts:[],
      errors:[{kind:'rate_limit',count:1,share:100}],
      diagnostics:[
        {severity:'warn',kind:'provider_degraded',title:'渠道 workbuddy 成功率偏低',detail:'测试详情',provider:'workbuddy'},
        {severity:'ok',kind:'failover_rescued',title:'换号自愈 1 次',detail:'明细'},
      ],
    },
  };
};
const vmUnified=create();
await vmUnified.reload(false);
await vmUnified.reload(true);
check('聚合接口首次携带静态信息而自动轮询跳过静态信息并映射诊断指标',()=>{
  assert.equal(overviewCalls.length,2);
  assert.equal(overviewCalls[0].include_static,1);
  assert.equal(overviewCalls[1].include_static,0);
  assert.equal(vmUnified.failoverSummary.recovered,1);
  assert.equal(vmUnified.failoverSummary.armor,2);
  assert.equal(vmUnified.backendDiagnostics.length,2);
  assert.equal(vmUnified.alertDiagnostics.length,1);
  assert.equal(vmUnified.alertDiagnostics[0].kind,'provider_degraded');
});
console.log(JSON.stringify({passed:true,checks:checked,real_upstream_called:false}));
