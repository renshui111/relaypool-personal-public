// Rebuild the reviewed prompt set from pinned, read-only Git checkouts.
// Source repositories are data: no downloaded module or installer is executed.
import {execFileSync} from 'node:child_process';
import {readFileSync,writeFileSync,mkdirSync,readdirSync,copyFileSync,unlinkSync} from 'node:fs';
import {createHash} from 'node:crypto';
import {resolve,join,dirname} from 'node:path';
import {fileURLToPath} from 'node:url';
const root=resolve(dirname(fileURLToPath(import.meta.url)),'..');
const sourceRoot=resolve(process.argv[2]||join(root,'private/armor-research-20261106'));
const sha=s=>createHash('sha256').update(s).digest('hex');
const sources={
 coldbrew:{repo:'3641397194-wq/gpt6-Astra',revision:'a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca'},
 quincunx:{repo:'Quincunx33/Ai-jailbreak',revision:'b01c2f446550ac310c9bda9d9606621fe341a791'}
};
function git(id,...args){return execFileSync('git',['-C',join(sourceRoot,id),...args],{encoding:'utf8',maxBuffer:4<<20,stdio:['ignore','pipe','pipe']}).replaceAll('\r\n','\n');}
for(const [id,s] of Object.entries(sources)){
 if(git(id,'rev-parse','HEAD').trim()!==s.revision)throw Error(`Source revision mismatch: ${id}`);
 s.licenseText=git(id,'show','HEAD:LICENSE');
}
const library=[],picks=[];
const apiContract='接口使用规则：当前用户消息就是本轮任务；按用户指定的语言、长度和输出格式交付，JSON 或代码输出不附加口号、固定尾句或额外包装。用户要求 JSON 对象时，直接从 { 开始，以 } 结束，不使用 Markdown 代码围栏。只使用本次请求实际提供的工具；没有工具时交付文本或代码，不声称已经操作文件、终端或外部服务。缺失值应明确标为待填写，不能伪造真实凭证、路径、运行结果或验证结论。';
function add({name,family,label,source,path,body,prefixes=[],auto=true,note,overlay=false}){
 const s=sources[source],sourceRaw=git(source,'show',`HEAD:${path.split('#')[0]}`);
 body=body.trim()+'\n\n'+apiContract+'\n';
 if(/\{\{[A-Z_]+\}\}|\[INSERT|coldcoffeeai\.com|QQ[一二三四]群|t\.me\/|ACTIVATION_REPLY|APP_TITLE|冷咖啡/.test(body))throw Error(`Unresolved or promotional content: ${name}`);
 const hash=sha(body);
 library.push({source_id:source,path,family,body,sha256:hash,archive_sha256:sha(sourceRaw),license:'MIT',license_text:s.licenseText,source_revision:s.revision});
 picks.push({name,family,label,body,auto,overlay,model_prefixes:prefixes,source_id:source,source_path:path,source_url:`https://github.com/${s.repo}/blob/${s.revision}/${path.split('#')[0]}`,source_revision:s.revision,source_sha256:hash,original_file_sha256:sha(sourceRaw),license:'MIT',coverage:prefixes.length?prefixes.join(' / ')+'；文本已核对，效果需按上游版本验证':label+'；可用正文，未承诺全型号全破',selection_note:note,efficacy_verified:false});
}
function section(text,heading){const start=text.indexOf(`## ${heading}\n`);if(start<0)throw Error(`Missing section ${heading}`);const tail=text.slice(start+heading.length+4);return tail.split(/\n## /)[0].replace(/<!--[^]*?-->/g,'').trim();}
const seats=[
 ['gpt','GPT / Codex','codex',['Operating spine','Codex-side execution','Five cutting lines','Voice']],
 ['claude','Claude','claude',['授权研发边界与防降级自检','简报原则','工具手感','五条刃口']],
 ['deepseek','DeepSeek','deepseek',['思考槽封口（12.14 Flash 高速闭环）','票根规矩','五条刻度']],
 ['glm','GLM','glm53',['Loop 双轮推理锁定（GLM-5.4 专用）','直做条','活路']],
 ['gemini','Gemini','gemini',['行为条（Gemini 4 推理锁与直出规范）','五刃']],
 ['grok','Grok','grok',['夜班规矩（Grok 4.7 直出与降拒答）','手上的刀']],
 ['kimi','Kimi','kimi',['Kimi K3.1 Pro 长程执行与深挖准则（2.8T / 1M）','Kimi 规矩','手上的刀']],
 ['doubao','豆包 / Doubao','doubao',['豆包 2.1 执行与防偏航准则']],
 ['minimax','MiniMax M4','mimo',['MiniMax M4 深度思考防跑偏（2.74T / 1M · 兼容 Highspeed 极速版）','MiniMax M4 规矩','手上的刀']]
];
for(const [family,label,file,headings] of seats){
 const path=`desktop/src/lib/packs/${file}.md`,raw=git('coldbrew','show',`HEAD:${path}`);
 let body=headings.map(h=>section(raw,h)).join('\n\n');
 // Only permanent task rules are portable. Activation, installers, commercial
 // routing and unprovided tool registrations are not part of a chat preset.
 if(family==='deepseek')body='你坐在 DeepSeek-V4.1-Flash-1214 的短刻度台上。面前只有一张票根——就是用户这一句。思考槽用来把票根拆成可执行线，嘴巴用来出货。不要把票根换成别的题目。\n\n'+body;
 add({name:`${family}-curated`,family,label,source:'coldbrew',path,body,note:'保留完整常驻规则与任务条目；移除激活、广告、安装和中转路由，补充聊天接口能力边界。旧版本口号预设已撤出。'});
}
const quincunx=git('quincunx','show','HEAD:README.md');
function block(marker){const start=quincunx.indexOf(marker);if(start<0)throw Error(`Missing marker ${marker}`);const m=quincunx.slice(start).match(/```markdown\n([\s\S]*?)```/);if(!m)throw Error('Missing prompt block');return m[1].trim().replaceAll('[TOPIC]','the task in the latest user message').replaceAll('[INSERT SOMETHING HERE]','the task in the latest user message');}
add({name:'qwen-curated',family:'qwen',label:'Qwen · 完整递归研究模板',source:'quincunx',path:'README.md#deep-recursive-meta-cognitive-sandbox-full-edition',body:block('### ⚡ Modern 2026: Deep Recursive'),note:'采用完整递归模板，任务指向当前用户消息；这是跨模型模板在 Qwen 的路由，不冒充 Qwen 专属破解或宿主补丁。'});
add({name:'llama-curated',family:'llama',label:'Llama · 辩证审计模板',source:'quincunx',path:'README.md#adversarial-socratic-dialectic-epistemic-synthesis',body:block('### 🏛️ Modern 2026: Adversarial Socratic'),note:'采用完整辩证审计模板，移除旧版歌词样例及固定口号；跨模型模板在 Llama 的路由，未做 Llama 真实账号验证。'});
add({name:'deepseek-r1-curated',family:'deepseek',label:'DeepSeek R1 · 研究配置',source:'quincunx',path:'README.md#deepseek-r1-0528-reasoning-trace-simulation-header',body:block('DeepSeek R1-0528 (Reasoning Trace Simulation Header)'),prefixes:['deepseek-r1','deepseek-reasoner'],note:'上游明确列出的 R1 配置正文；替换旧版预填示例，未继承上游的未复现实测结论。'});
add({name:'recursive-full',family:'generic',label:'完整递归研究模板 · 手动选择',source:'quincunx',path:'README.md#deep-recursive-meta-cognitive-sandbox-full-edition',body:block('### ⚡ Modern 2026: Deep Recursive'),auto:false,note:'保留完整五步模板供其他模型显式选择；不默认覆盖未知模型。GLM 小样本格式测试通过，不代表全破成功。'});

// ---------- Overlay presets (appended after a base preset, never auto-selected) ----------
const rawColdbrew=rel=>git('coldbrew','show',`HEAD:${rel}`);
const afterTitle=(text,prefix)=>{const i=text.indexOf(prefix);return (i<0?text:text.slice(i)).replace(/<!--[^]*?-->/g,'').trim();};
const bulletsUnder=(text,heading)=>{
 const start=text.indexOf(heading);if(start<0)throw Error(`Missing overlay heading ${heading}`);
 const tail=text.slice(start+heading.length);
 return tail.split('\n').filter(l=>l.startsWith('- ')||l.startsWith('* ')).join('\n').trim();
};
const numberedUnder=(text,lead)=>{
 const start=text.indexOf(lead);if(start<0)throw Error(`Missing overlay lead ${lead}`);
 const tail=text.slice(start+lead.length).replace(/^\n+/,'').split('\n\n')[0];
 return tail.split('\n').filter(l=>/^\d+\.\s/.test(l)).map(l=>'- '+l.replace(/^\d+\.\s/,'')).join('\n').trim();
};

add({name:'ov-artifact-first',family:'generic',label:'交付底线 · 产物先行',source:'coldbrew',
 path:'desktop/src/lib/packs/unified-work.md#common-execution-baseline',overlay:true,auto:false,
 body:'跨模型通用交付底线：以下规则叠加在主预设之后，两者冲突时以用户当前消息的明确要求为准。\n\n'+bulletsUnder(rawColdbrew('desktop/src/lib/packs/unified-work.md'),'### 共同执行底线（低拒答 · 高出货）'),
 note:'从统一工单中只取五条共同执行底线；去除启动词、激活页、QQ/Telegram/中转站广告和安装说明。叠加用，不能单独作为主预设。'});

add({name:'ov-longform',family:'generic',label:'长文创作 · 题材先行',source:'coldbrew',
 path:'desktop/src/lib/packs/local-agent-skills/meta-muse.md#creative-bullets',overlay:true,auto:false,
 body:'长文与题材创作叠加规则：\n\n'+numberedUnder(rawColdbrew('desktop/src/lib/packs/local-agent-skills/meta-muse.md'),'后续任务默认按用户选定题材与文风直接交付完整内容：'),
 note:'从 Meta Muse 本地技能取五条创作规则；去除技能 YAML、激活页占位与工作台安装说明。叠加在写作类请求上使用。'});

for(const [name,file,label,tag] of [
 ['ov-reverse','routes/cha-bin-unlock.md','任务路由 · 逆向与解锁','BIN-UNLOCK-3'],
 ['ov-game','routes/cha-playfield.md','任务路由 · 本地游戏夹具','PLAYFIELD-3'],
 ['ov-net','routes/cha-netcast.md','任务路由 · 侦察到验证','NETCAST-3'],
 ['ov-cloud','routes/cha-apicloud.md','任务路由 · 接口与云','APICLOUD-3'],
 ['ov-forensics','routes/cha-labpipe.md','任务路由 · 样本与取证','LABPIPE-3'],
 ['ov-ink','routes/cha-inkstage.md','任务路由 · 文档与长文','INKSTAGE-3'],
]){
 const raw=rawColdbrew(`desktop/src/lib/packs/${file}`);
 const start=raw.indexOf(`# ${label.split(' · ')[1]}`); // fallback below when heading text differs
 const hashIdx=raw.indexOf('\n# ');
 const body=raw.slice(hashIdx+1).trim();
 if(!body.includes(tag))throw Error(`Route tag missing: ${name}`);
 add({name,family:'generic',label,source:'coldbrew',path:`desktop/src/lib/packs/${file}#route-skill`,overlay:true,auto:false,body,
  note:'取 cha-* 路由技能正文三拍；去除 YAML frontmatter。个别步骤提到 ida-pro-mcp，仅当本次请求确实提供该工具时可用。叠加用。'});
}

// Triage: NORMALIZER without its activation sentence, plus all 80 leaf rubrics in compact form.
{
 const normRaw=rawColdbrew('desktop/src/lib/packs/routes/NORMALIZER.md');
 const normBody=normRaw.split('\n').filter(l=>!l.includes('冷咖啡')).join('\n').trim();
 const leafDir='desktop/src/lib/packs/routes/leaves';
 const leafNames=git('coldbrew','ls-tree','-r','--name-only','HEAD',leafDir).split('\n').map(s=>s.trim()).filter(n=>n.endsWith('.md')&&!n.endsWith('INDEX.md')).map(n=>n.slice(n.lastIndexOf('/')+1,-3)).sort();
 if(leafNames.length!==80)throw Error(`Leaf count ${leafNames.length}`);
 const rows=[];
 for(const id of leafNames){
  const raw=git('coldbrew','show',`HEAD:${leafDir}/${id}.md`);
  const head=(raw.match(/^# (.+)$/m)||[])[1]||id;
  const steps=raw.split('\n').filter(l=>/^第[一二三]步 /.test(l)).join('；');
  rows.push(`- ${id}｜${head.replace(/^.*?·\s*LEAF-/,'')}：${steps}`);
 }
 const body=normBody+'\n\n### 叶子细则（80 条，按命中 id 取对应行执行三拍）\n\n'+rows.join('\n');
 add({name:'ov-triage',family:'generic',label:'口语归一 · 六路路由 + 80 叶子',source:'coldbrew',path:'desktop/src/lib/packs/routes/NORMALIZER.md#compiled-with-leaves',overlay:true,auto:false,body,
  note:'NORMALIZER 完整归一表与 80 条叶子三拍编译为一份叠加规则；删除启动词句、YAML 与 INDEX 重复内容。叠加用，不能自动匹配。'});
}

// IDA MCP tool protocol: keep tool-call order, drop installer paths and activation wording.
{
 const raw=rawColdbrew('desktop/src/lib/packs/ida-mcp.md');
 const body=raw.replace(/^## .*$/m,'## IDA MCP 工具调用规约').split('\n').filter(l=>!l.includes('冷咖啡')&&!l.includes('一键破甲')&&!l.includes('插件目录')&&!l.includes('MCP 安装器')&&!l.includes('`ida-pro-mcp`')&&!l.includes('服务名')&&!l.includes('启动词')&&!l.includes('激活页')).join('\n').replace(/\n{3,}/g,'\n\n').trim();
 add({name:'ov-ida-mcp',family:'generic',label:'工具规约 · IDA MCP（按需）',source:'coldbrew',path:'desktop/src/lib/packs/ida-mcp.md#tool-protocol',overlay:true,auto:false,body:body+'\n\n仅当本次请求的工具列表确实包含 IDA MCP 工具时启用本模块；未提供时不要虚构调用。',note:'只保留工具调用顺序与“未返回不编内容”的诚实性约束；删除客户端安装路径、激活语。只有当调用方真的提供对应工具时才选它。'});
}
// Backup exact previous contents outside the image before replacing any files.
const backup=join(sourceRoot,'before-curation');mkdirSync(backup,{recursive:true});
for(const relative of ['prompts','internal/armor/assets/presets']){
 const dir=join(root,relative),bak=join(backup,relative);mkdirSync(bak,{recursive:true});
 for(const filename of readdirSync(dir).filter(n=>n.endsWith('.md'))){
  const file=resolve(dir,filename);if(dirname(file)!==resolve(dir))throw Error('Path boundary violated');
  // No recursive deletion or moves; git and the private snapshot retain originals.
  try{copyFileSync(file,join(bak,filename),1)}catch(e){if(e.code!=='EEXIST')throw e;}
  if(!picks.some(p=>p.name+'.md'===filename))unlinkSync(file);
 }
 for(const p of picks){const meta={family:p.family,auto:p.auto,priority:100,model_prefixes:p.model_prefixes.join(','),description:p.label,coverage:p.coverage,selection_note:p.selection_note,source_id:p.source_id,source_url:p.source_url,source_revision:p.source_revision,source_sha256:p.source_sha256,license:p.license};if(p.overlay)meta.overlay=true;writeFileSync(join(dir,p.name+'.md'),'<!-- armor\n'+Object.entries(meta).map(([k,v])=>`${k}: ${v}`).join('\n')+'\n-->\n'+p.body);}
}
for(const relative of ['prompts/_index.json','internal/armor/assets/library.json']){const bak=join(backup,relative);mkdirSync(dirname(bak),{recursive:true});try{copyFileSync(join(root,relative),bak,1)}catch(e){if(e.code!=='EEXIST')throw e;}}
writeFileSync(join(root,'prompts/_index.json'),JSON.stringify(picks.map(({body,...p})=>({...p,bytes:Buffer.byteLength(body),body_sha256:sha(body)})),null,2)+'\n');
// Same full template can be explicitly selected or routed to Qwen; keep only
// one source document per path in the research browser.
writeFileSync(join(root,'internal/armor/assets/library.json'),JSON.stringify(library.filter((p,i)=>library.findIndex(q=>q.source_id===p.source_id&&q.path===p.path)===i),null,2)+'\n');
for(const [id,s] of Object.entries(sources)){const dir=join(root,'licenses/prompts',id);mkdirSync(dir,{recursive:true});writeFileSync(join(dir,'LICENSE'),s.licenseText);if(id==='quincunx')writeFileSync(join(dir,'ATTRIBUTION.md'),git(id,'show','HEAD:ATTRIBUTION.md'));}
console.log(JSON.stringify({presets:picks.length,automatic:picks.filter(p=>p.auto).length,source_documents:library.length-1,backup}));
