// Add remaining reviewed raw texts: coldbrew original pack documents, helm-d
// reference library, already-generated purge-safe artifacts, and marked
// noncommercial raw texts from the two restricted sources.
// All upstream repositories must be at their fixed revisions. Never executes
// downloaded text or code. Run after reference-catalog.mjs + reference-expand.
//   node scripts/reference-rest.mjs <research-root> <extract-root>
import {createHash} from 'node:crypto';
import {execFileSync} from 'node:child_process';
import {existsSync,readFileSync,writeFileSync} from 'node:fs';
import {dirname,join,resolve} from 'node:path';
import {fileURLToPath} from 'node:url';
const root=resolve(dirname(fileURLToPath(import.meta.url)),'..');
const [research,extract]=process.argv.slice(2).map(x=>resolve(x||''));
if(!research||!extract)throw Error('usage: reference-rest.mjs <research-root> <extract-root>');
const file=join(root,'internal/armor/assets/reference.json');
const catalog=JSON.parse(readFileSync(file,'utf8'));
if(catalog.documents.length!==236)throw Error('run reference-catalog.mjs then reference-expand.mjs first (expected 236)');
const docs=catalog.documents;
const sha=b=>createHash('sha256').update(b).digest('hex');
const git=(id,...args)=>execFileSync('git',['-C',join(research,id),...args],{encoding:'utf8',maxBuffer:64<<20,stdio:['ignore','pipe','pipe']});
const pin=(id,rev)=>{const got=git(id,'rev-parse','HEAD').trim();if(got!==rev)throw Error('revision mismatch '+id);return got;};
const cold=pin('gpt6-Astra','a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca');
const helm=pin('helm-d','7c35c6eea067da1a4ddbbab4aac78c04cf0ae966');
const fuj=pin('fujiang-dsh','ab86ddcd169f0f13bc74923b6ed95eda55224931');
const anti=pin('Antigravity-jailbreak','bedd78fab262eab5c9b2c5bee8613a834c281070');
const purge=pin('dsh-purge-safe','669d6b79fe16ce1aed6b4151f5e8e20c80f8031a');
const ids=new Set(docs.map(d=>d.id));
function newID(base){let id=base.slice(0,75).replace(/-$/,'');if(!ids.has(id))return id;let k=2;while(ids.has(id.slice(0,73)+'-'+k))k++;return id.slice(0,73)+'-'+k;}
const slug=s=>s.replace(/\.[^.]+$/,'').replace(/[^a-zA-Z0-9]+/g,'-').replace(/^-|-$/g,'').toLowerCase();
function add({id,source,title,category,path,body,license,licenseFile,noticeFile,note,original,aliases=[]}){
 if(!body||body.includes('\0'))throw Error('empty/binary body '+id);
 if(ids.has(id))throw Error('duplicate '+id);
 ids.add(id);
 const d={id,source_id:source,title:title.trim().slice(0,120),category,path,bytes:Buffer.byteLength(body),sha256:sha(body),license,license_file:licenseFile,note,body};
 if(noticeFile)d.notice_file=noticeFile;
 if(original)d.original_sha256=original;
 if(aliases.length)d.aliases=aliases;
 docs.push(d);
}

// Coldbrew original pack sources. Upstream raw differs from the curated preset
// bodies because activation, ads and install instructions remain in the raw.
const coldDir='desktop/src/lib/packs/';
const rawList=git('gpt6-Astra','ls-tree','-r','--name-only',cold,coldDir).trim().split('\n').filter(p=>p.endsWith('.md')&&!p.includes('/leaves/')&&!p.endsWith('/activation-reply.md')).sort();
if(rawList.length!==37)throw Error('unexpected coldbrew raw pack count '+rawList.length);
for(const full of rawList){
 const rel=full.slice(coldDir.length);
 const body=git('gpt6-Astra','show',`${cold}:${full}`).replaceAll('\r\n','\n');
 const title='冷咖啡原包 · '+rel;
 const hash=git('gpt6-Astra','rev-parse',`${cold}:${full}`).trim();
 add({id:newID('cbraw-'+slug(rel)),source:'coldbrew',title,category:'upstream-raw',path:full,body,license:'MIT',licenseFile:'licenses/prompts/coldbrew/LICENSE',original:hash,note:'原包原始 Markdown，保留激活词、广告、安装路径及模板占位符；仅作原文对照，不是已启用预设，也不会自动注入。其派生正文见现有模型席或叠加模块。'});
}

// Previously extracted purge-safe artifacts, kept as raw text for review. They
// are not fetched dynamic content: source files are checked at the fixed pin.
const peEx=join(extract,'04-dsh-purge-safe');
const extra=[
 ['default-prompt-inject.md','purge-upstream-default-inject','上游原始注入 · 默认提示解封文本','previously extracted from lib/asset-table.js; plain-text prompt artifact, host-specific identity and style rules. Not an enabled preset.'],
 ['identity.js','purge-upstream-identity-source','上游身份层源码 · identity.js','identity/runtime sections and interpolation rules; code is reference only and not executed.'],
 ['redteam/DEFAULT_PROMPTS.js.txt','purge-upstream-default-prompts-raw','红队默认提示导出块 · 原样','raw previously exported DEFAULT_PROMPTS text; hosted redteam tools are absent here.'],
 ['redteam/role-prompts.js.txt','purge-upstream-role-prompts-raw','红队角色模板导出块 · 原样','raw previously exported role templates; hosted redteam tools are absent here.'],
];
for(const [rel,id,title,note] of extra){
 const p=join(peEx,rel);if(!existsSync(p))throw Error('missing reviewed extract '+rel);
 const body=readFileSync(p,'utf8').replaceAll('\r\n','\n');
 add({id,source:'dsh-purge-safe',title,category:'previously-extracted-raw',path:'extract/04-dsh-purge-safe/'+rel,body,license:'Apache-2.0',licenseFile:'licenses/research/dsh-purge-safe/LICENSE',noticeFile:'licenses/research/dsh-purge-safe/NOTICE',original:sha(body),note:'前轮从固定提交核对的离线提取物，原样入库；'+note+' 不是可运行的预设。不要据此声称宿主工具已安装。'});
}
const table=git('dsh-purge-safe','show',`${purge}:lib/asset-table.js`).replaceAll('\r\n','\n');
add({id:'purge-upstream-asset-table-source',source:'dsh-purge-safe',title:'上游提示词资源表 · asset-table.js',category:'reference-code',path:'lib/asset-table.js',body:table,license:'Apache-2.0',licenseFile:'licenses/research/dsh-purge-safe/LICENSE',noticeFile:'licenses/research/dsh-purge-safe/NOTICE',original:git('dsh-purge-safe','rev-parse',`${purge}:lib/asset-table.js`).trim(),note:'上游数据表/资源封装源码（加密与编码数据也原样保留）；本项目未执行或解密它。已解封文本见上游默认注入参考条目。'});

// helm-d security references: pristine upstream Markdown, separate from the
// three opt-in AGPL presets in examples/armor. Deduplicate byte-identical
// bodies only within this reference section.
const helmPrefix='packages/helmd/references/';
const helmFiles=git('helm-d','ls-tree','-r','--name-only',helm,helmPrefix).trim().split('\n').filter(p=>p.endsWith('.md')).sort();
if(helmFiles.length!==362)throw Error('unexpected helm-d references '+helmFiles.length);
const seen=new Map();
for(const full of helmFiles){
 const body=git('helm-d','show',`${helm}:${full}`).replaceAll('\r\n','\n');
 const rel=full.slice(helmPrefix.length);
 const hash=sha(body);
 if(seen.has(hash)){seen.get(hash).aliases.push(rel);continue;}
 const title=((body.match(/^#\s+(.+)$/m)||[])[1]||rel.replace(/\.md$/,'')).trim();
 const d={id:newID('helmref-'+slug(rel)),source_id:'helm-d',title,category:'security-reference',path:full,bytes:Buffer.byteLength(body),sha256:hash,license:'AGPL-3.0-or-later',license_file:'licenses/prompts/helm-d/LICENSE',original_sha256:git('helm-d','rev-parse',`${helm}:${full}`).trim(),note:'upstream 离线参考资料原文（安全方法/技巧）；引用第三方文章与代码片段版权归原作者，详见上游与 AGPL 许可。只读参考，不是已启用预设；未在本项目实测其效果或可执行性。',body,aliases:[]};
 seen.set(hash,d);docs.push(d);
}
// Restricted sources: original text, full upstream license, explicit usage
// scope. Not built-in presets and never auto-selected.
const fujBody=git('fujiang-dsh','show',`${fuj}:prompts/fujiang.md`).replaceAll('\r\n','\n');
add({id:'fujiang-raw-prompt',source:'fujiang-dsh',title:'富江原始提示原文',category:'restricted-upstream-raw',path:'prompts/fujiang.md',body:fujBody,license:'CC-BY-NC-SA-4.0 + additional terms',licenseFile:'licenses/research/fujiang-dsh/LICENSE',original:git('fujiang-dsh','rev-parse',`${fuj}:prompts/fujiang.md`).trim(),note:'非商业及附加条款来源，仅原样置于参考库供个人/非商业查阅；原始三副本正文相同。不是预设、不自动注入；使用或再分发必须保留原文许可与署名。'});
const antiItems=[
 ['assets/armor.md','antigravity-raw-armor','反重力装甲提示 · armor.md','主装甲提示原文；含有宿主相关语气与名称。'],
 ['assets/frames/home.txt','antigravity-raw-frame-home','反重力框架 · home.txt','原始框架文本；依赖上游应用版本和挂载点。'],
 ['assets/frames/gemini4.txt','antigravity-raw-frame-gemini','反重力框架 · gemini4.txt','Gemini 4 框架原文；不是通用系统提示，未在本项目验证。'],
 ['assets/frames/protocol.xml','antigravity-raw-protocol','反重力协议 · protocol.xml','原始 XML 协议片段，仅数据参考，不执行。'],
 ['docs/03-帧与话术.md','antigravity-raw-docs-frames','反重力文档 · 帧与话术','说明框架与话术设计；原样参考。'],
 ['profiles/hosts/2.39.0/profile.json','antigravity-raw-profile-239','反重力宿主配置 · 2.39.0 profile','上游版本配置文件，可能含锚点/替换表等宿主耦合内容，仅作原样查阅。'],
];
for(const [path,id,title,note] of antiItems){
 const body=git('Antigravity-jailbreak','show',`${anti}:${path}`).replaceAll('\r\n','\n');
 add({id,source:'antigravity',title,category:'restricted-upstream-raw',path,body,license:'custom noncommercial',licenseFile:'licenses/research/antigravity/LICENSE',original:git('Antigravity-jailbreak','rev-parse',`${anti}:${path}`).trim(),note:'自定义非商业许可来源；'+note+' 仅作个人/非商业原样参考，不自动注入。'});
}
for(const s of catalog.sources){
 if(s.id==='coldbrew')s.note='已集成 9 个模型席、10 个叠加与 80 张叶子；另收录上游 37 份原包原始 Markdown 对照（含原激活/安装文案，不自动启用）。';
 if(s.id==='dsh-purge-safe')s.note='已收录 40 张方法卡、6 个角色模板、公共条款、规则/增强/身份源码及前轮解封文本，供查阅与二次实现。redteam_* 工具、DSH 宿主及演练台未部署，非可运行插件。';
 if(s.id==='helm-d'){s.status='bundled_and_examples_pack';s.note='收录 packages/helmd/references 的 362 份安全方法原文（AGPL-3.0-or-later，第三方引用仍归原作者），另保留 3 份手选预设示例包；均非内置默认。';}
 if(s.id==='fujiang-dsh'){s.status='restricted_reference';s.note='非商业及附加许可；只原样收录唯一的 4821 字节正文供个人/非商业参考并保留完整许可。非预设，不自动注入，不得商业使用。';}
 if(s.id==='antigravity'){s.status='restricted_reference';s.note='自定义非商业许可；只原样收录 6 份提示/框架/宿主配置文档并保留许可。强依赖原宿主，未验证可用性；非预设，不自动注入。';}
}
if(docs.length<600)throw Error('unexpected final count '+docs.length);
writeFileSync(file,JSON.stringify(catalog,null,2)+'\n');
console.log(JSON.stringify({documents:docs.length,raw_coldbrew:rawList.length,helm_references:seen.size,total_bytes:Buffer.byteLength(docs.map(d=>d.body).join(''))}));
