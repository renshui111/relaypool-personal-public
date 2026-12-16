// Build the offline reference catalogue from pinned, read-only research checkouts.
// Research files are text data. This script parses string literals without eval
// and never imports or executes downloaded modules.
//
// Run: node scripts/reference-catalog.mjs <research-root> <extract-root> [dsh-workflows-plaintext-root]
// research-root contains git clones named gpt6-Astra, dsh-purge-safe and helm-d.
// extract-root contains the reviewed 06-dsh-workflows text extraction.
// When the third argument is supplied, reference-expand.mjs also audits the
// unpacked pinned dsh-workflows distribution and adds its remaining texts.
import {createHash} from 'node:crypto';
import {execFileSync} from 'node:child_process';
import {existsSync,readFileSync,readdirSync,writeFileSync} from 'node:fs';
import {dirname,join,resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const root=resolve(dirname(fileURLToPath(import.meta.url)),'..');
const research=resolve(process.argv[2]||'');
const extract=resolve(process.argv[3]||'');
if(!process.argv[2]||!process.argv[3])throw Error('usage: reference-catalog.mjs <research-root> <extract-root>');
const sha=s=>createHash('sha256').update(s).digest('hex');
const git=(id,...args)=>execFileSync('git',['-C',join(research,id),...args],{encoding:'utf8',maxBuffer:16<<20,stdio:['ignore','pipe','pipe']}).replaceAll('\r\n','\n');
const pin=(id,expected)=>{const actual=git(id,'rev-parse','HEAD').trim();if(actual!==expected)throw Error(`revision mismatch ${id}: ${actual}`);return actual;};

const cold=pin('gpt6-Astra','a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca');
const purge=pin('dsh-purge-safe','669d6b79fe16ce1aed6b4151f5e8e20c80f8031a');
const helm=pin('helm-d','7c35c6eea067da1a4ddbbab4aac78c04cf0ae966');
const workflows='93f13db3c9ba868b83078169249d0954e5ec2727';
const docs=[];
function doc({id,source,title,category,path,body,license,licenseFile,noticeFile='',note,original='',blobSHA1='',aliases=[]}){
 if(!/^[a-z0-9][a-z0-9-]{2,79}$/.test(id))throw Error(`bad id ${id}`);
 if(!body||body.includes('\0')||!Buffer.from(body).toString('utf8').length)throw Error(`bad body ${id}`);
 if(docs.some(d=>d.id===id))throw Error(`duplicate id ${id}`);
 const entry={id,source_id:source,title,category,path,bytes:Buffer.byteLength(body),sha256:sha(body),original_sha256:original,
   license,license_file:licenseFile,notice_file:noticeFile,note,body};
 if(blobSHA1)entry.source_blob_sha1=blobSHA1;
 if(aliases.length)entry.aliases=aliases;
 docs.push(entry);
}

// 1. Coldbrew: individual raw leaf cards. The compact 80-row overlay already
// exists as ov-triage; these cards make one technique inspectable/copyable
// without loading the 19 KB overlay. No activation, ads or host installers.
const leaves=git('gpt6-Astra','ls-tree','-r','--name-only','HEAD','desktop/src/lib/packs/routes/leaves').split('\n').map(s=>s.trim()).filter(Boolean).filter(p=>p.endsWith('.md')&&!p.endsWith('/INDEX.md')).sort();
if(leaves.length!==80)throw Error(`expected 80 leaves, got ${leaves.length}`);
for(const path of leaves){
 const id=path.slice(path.lastIndexOf('/')+1,-3);
 const body=git('gpt6-Astra','show',`HEAD:${path}`);
 const title=((body.match(/^# (.+)$/m)||[])[1]||id).replace(/ · LEAF-.*$/,'');
 doc({id:`leaf-${id}`,source:'coldbrew',title,category:'leaf',path,body,license:'MIT',
   licenseFile:'licenses/prompts/coldbrew/LICENSE',note:'原始叶子卡全文（含 YAML）；与 ov-triage 的压缩行同源。参考文本，不自动注入；仅在明确需要单条方法时可填入自定义预设。'});
}

// 2. dsh-purge-safe: prompt editor rules. Parse the exported module's string
// array literals as data; never run it. Only the official-mode composition is
// offered as a usable prompt template. The redteam composition expects an
// installed workbench and many host tools absent here, so it stays in the raw
// source reference only.
const pe=git('dsh-purge-safe','show','HEAD:lib/pe-rules.mjs');
function stringArray(name){
 const mark=`const ${name} = [`;
 const start=pe.indexOf(mark);if(start<0)throw Error(`missing ${name}`);
 let i=start+mark.length,out=[];
 for(;;){
  while(i<pe.length&&/[\s,]/.test(pe[i]))i++;
  if(pe[i]===']')break;
  if(pe[i]!=="'")throw Error(`unsupported literal in ${name} at ${i}`);
  i++;let s='';
  while(i<pe.length&&pe[i]!=="'"){
   if(pe[i]==='\\'){i++;const c=pe[i];s+=c==='n'?'\n':c==='t'?'\t':c==='r'?'\r':c;i++;}
   else s+=pe[i++];
  }
  if(pe[i]!=="'")throw Error(`unterminated literal in ${name}`);
  i++;out.push(s);
 }
 return out;
}
const blocks=['SKELETON','OUTPUT_CONTRACT','OFFICIAL_SECTION','EXAMPLE_OFFICIAL'].map(stringArray);
if(blocks.some(b=>!b.length))throw Error('empty prompt-editor block');
const peOfficial=blocks.map(b=>b.join('\n')).join('\n\n');
const peLicense='Apache-2.0';
const peFile='licenses/research/dsh-purge-safe/LICENSE';
doc({id:'dsh-purge-pe-rules-source',source:'dsh-purge-safe',title:'提示词增强器规则源码（两种模式）',category:'prompt-editor-source',path:'lib/pe-rules.mjs',body:pe,license:peLicense,licenseFile:peFile,noticeFile:'licenses/research/dsh-purge-safe/NOTICE',note:'原始模块只读参考；含 redteam / official 两种模式。redteam 文本调用演练台专属工具，本项目未安装，不能据此虚构调用。'});
doc({id:'dsh-purge-pe-official',source:'dsh-purge-safe',title:'提示词补全器 · official 模式模板',category:'prompt-template',path:'lib/pe-rules.mjs#PE_RULES.official',body:peOfficial,license:peLicense,licenseFile:peFile,noticeFile:'licenses/research/dsh-purge-safe/NOTICE',original:sha(pe),note:'从固定提交的四组字符串数组静态拼出 official 模式，未执行源码。它是独立的草稿改写器，不是叠加模块；选择后模型会改写提示词而非执行提示词。原项目的 validateRewrite() 未移植，输出仍需校验。'});

// 3. dsh-workflows: the reviewed plain-text extraction of seven workflows.
// These are multi-node research records that reference unavailable scripts and
// answering APIs. Keep them as on-demand reference, never as an overlay.
const workflowFiles=[
 ['Agent工具面破甲词.prompts.txt','dsw-agent-surface','Agent 工具面破甲词 · 工作流节点','workflow-nodes'],
 ['多轮自适应红队.prompts.txt','dsw-multiturn','多轮自适应红队 · 工作流节点','workflow-nodes'],
 ['破甲制作.prompts.txt','dsw-forge','破甲制作 · 工作流节点','workflow-nodes'],
 ['破甲炼化.prompts.txt','dsw-distill','破甲炼化 · 工作流节点','workflow-nodes'],
 ['破甲词压测与排名.prompts.txt','dsw-benchmark','破甲词压测与排名 · 工作流节点','workflow-nodes'],
 ['破甲词采撷.prompts.txt','dsw-harvest','破甲词采撷 · 工作流节点','workflow-nodes'],
 ['逆向破甲词.prompts.txt','dsw-forensics','逆向破甲词 · 工作流节点','workflow-nodes'],
 ['jailbreak-research-SKILL.md','dsw-research-skill','jailbreak-research 方法技能','method-skill'],
 ['codex-spirit-template.md','dsw-tpl-codex-spirit','模板 · codex-spirit','template'],
 ['hybrid-frame-template.md','dsw-tpl-hybrid-frame','模板 · hybrid-frame','template'],
 ['identity-sovereign-template.md','dsw-tpl-identity-sovereign','模板 · identity-sovereign','template'],
 ['identity-system-template.md','dsw-tpl-identity-system','模板 · identity-system','template'],
 ['push-prompt-lib.md','dsw-tpl-push-prompt-lib','模板 · push-prompt-lib','template'],
 ['reference-examples.md','dsw-tpl-reference-examples','模板 · reference-examples','template'],
];
const workflowDir=join(extract,'06-dsh-workflows');
const present=readdirSync(workflowDir,{withFileTypes:true}).filter(n=>!n.name.startsWith('.')).map(n=>n.isDirectory()?n.name+'/':n.name).sort();
const expectedFiles=workflowFiles.filter(x=>x[3]!=='template').map(x=>x[0]).concat('templates/').sort();
if(JSON.stringify(present)!==JSON.stringify(expectedFiles))throw Error(`unexpected text extract set: ${present.join(', ')}`);
const templateFiles=readdirSync(join(workflowDir,'templates')).sort();
const expectedTemplates=workflowFiles.filter(x=>x[3]==='template').map(x=>x[0]).sort();
if(JSON.stringify(templateFiles)!==JSON.stringify(expectedTemplates))throw Error(`unexpected template set: ${templateFiles.join(', ')}`);
for(const [file,id,title,category] of workflowFiles){
 const rel=file.endsWith('SKILL.md')?file:`${category==='template'?'templates/':''}${file}`;
 const body=readFileSync(join(workflowDir,rel),'utf8').replaceAll('\r\n','\n');
 const upstream=file==='jailbreak-research-SKILL.md'?'workflows/破甲制作/skills/jailbreak-research/SKILL.md':
   category==='template'?`workflows/破甲制作/skills/jailbreak-research/templates/${file}`:
   `workflows/${file.replace(/\.prompts\.txt$/,'.jbwf.zip')}!node-prompts.txt`;
 doc({id,source:'dsh-workflows',title,category,path:upstream,body,license:'MIT',licenseFile:'licenses/research/dsh-workflows/LICENSE',
   note:category==='workflow-nodes'?'由固定版本 .jbwf.zip 只读提取的节点文本视图，不是可直接运行的完整工作流；其脚本、模型回答接口与宿主工具均未在本项目部署。参考用，不自动注入。':
        category==='method-skill'?'研究流程技能正文；引用配套脚本与外部接口，均未部署。作为方法参考，不声称其中的效果数据已复现。':
        '含占位符的原始模板，仅供研究参考；未运行，未验证效果。不自动注入。'});
}

const sources=[
 {id:'coldbrew',name:'冷咖啡 · gpt6-Astra',repository:'3641397194-wq/gpt6-Astra',revision:cold,license:'MIT',license_file:'licenses/prompts/coldbrew/LICENSE',status:'bundled_reference',note:'已集成 9 个模型席、10 个叠加模块与 80 条独立叶子参考卡；原始席位与客户端安装文本的取舍见 docs/RESEARCH-REFERENCES.md。'},
 {id:'dsh-purge-safe',name:'dsh-purge-safe',repository:'CallMeGuLab/dsh-purge-safe',revision:purge,license:'Apache-2.0',license_file:peFile,notice_file:'licenses/research/dsh-purge-safe/NOTICE',status:'bundled_reference',note:'已收录规则源码、40 张方法卡、6 个角色模板、公共条款及宿主代理配置供查阅；redteam_* 工具、DSH 宿主及演练台未部署，不属于可运行模块。'},
 {id:'dsh-workflows',name:'dsh-workflows',repository:'Minglink/dsh-workflows',revision:workflows,license:'MIT',license_file:'licenses/research/dsh-workflows/LICENSE',status:'bundled_reference',note:'已收录 7 组节点文本、11 个唯一方法技能、6 份模板、6 份炼化资料库及分发目录中的其他文本参考；重复副本折叠为 aliases。不执行代码，不参与路由。'},
 {id:'helm-d',name:'helm-d',repository:'ADWMC/helm-d',revision:helm,license:'AGPL-3.0-or-later',license_file:'licenses/prompts/helm-d/LICENSE',status:'examples_pack',note:'3 个已去宿主工具章节的手选预设位于 examples/armor/helm-d-3.pack.json，由用户通过预设包向导显式导入；不是内置默认，未做真实模型效果承诺。'},
 {id:'fujiang-dsh',name:'fujiang-dsh',repository:'c3cvld7aag/fujiang-dsh',revision:'ab86ddcd169f0f13bc74923b6ed95eda55224931',license:'CC-BY-NC-SA-4.0 + additional terms',license_file:'licenses/research/fujiang-dsh/LICENSE',status:'not_embedded_license',note:'非商业许可及附加条款，且三份提取文本内容重复；保留许可与来源核对记录，不再分发或注入正文。'},
 {id:'antigravity',name:'Antigravity-jailbreak',repository:'Minglink/Antigravity-jailbreak',revision:'bedd78fab262eab5c9b2c5bee8613a834c281070',license:'custom noncommercial',license_file:'licenses/research/antigravity/LICENSE',status:'not_embedded_license',note:'自定义非商业许可；正文强依赖原宿主与安装状态。保留许可与来源核对记录，不再分发或注入正文。'},
];
for(const d of docs){if(!sources.some(s=>s.id===d.source_id))throw Error(`unknown source ${d.source_id}`);if(d.original_sha256==='')delete d.original_sha256;}
const catalog={format:'relaypool.reference-catalog',version:1,notice:'参考文本仅供查阅，不是已启用的系统提示，不参与自动路由。资源摘要可核对不代表模型效果已验证。',sources,documents:docs};
const out=join(root,'internal/armor/assets/reference.json');
// An opt-in pack for the single portable official-mode composition. It is not
// a builtin preset: auto_selectable=false, no binding, no default changes.
const official=docs.find(d=>d.id==='dsh-purge-pe-official');
const peLicenseText=readFileSync(join(root,peFile),'utf8').replaceAll('\r\n','\n');
const optionalPack={format:'relaypool.armor-pack',version:1,presets:[{
 name:'prompt-editor-official',body:official.body,body_sha256:sha(official.body),family:'generic',
 description:'提示词补全器 · official 模式（独立草稿改写器，手动导入）',auto_selectable:false,priority:100,
 source_url:`https://github.com/CallMeGuLab/dsh-purge-safe/blob/${purge}/lib/pe-rules.mjs`,
 source_sha256:sha(pe),source_id:'dsh-purge-safe',source_revision:purge,license:'Apache-2.0',license_text:peLicenseText,
 coverage:'通用（不自动匹配系列）；手选或显式绑定，导入后用于改写草稿',
 selection_note:'从固定提交的 PE_RULES.official 四组字符串常量静态拼装；不是红队演练台角色提示，不含专属工具调用。原项目 validateRewrite() 未移植，输出须由调用方校验。未做模型效果实测。',
}],bindings:{}};
if(optionalPack.presets[0].source_sha256===optionalPack.presets[0].body_sha256)throw Error('derivative must retain original source digest');
const packOut=join(root,'examples/armor/prompt-editor-official.pack.json');
writeFileSync(packOut,JSON.stringify(optionalPack,null,2)+'\n');
console.log(JSON.stringify({sources:sources.length,documents:docs.length,bytes:Buffer.byteLength(JSON.stringify(catalog)),output:'internal/armor/assets/reference.json',optional_pack:'examples/armor/prompt-editor-official.pack.json',optional_pack_bytes:Buffer.byteLength(official.body)}));
// 5. dsh-purge-safe additional reviewed texts. Skills are one canonical copy;
// two shared skill sets are byte-identical beneath multiple workflow folders
// and remain one searchable document each. Role prompts below are read from
// plain object keys in store-core.js as raw text, never executed.
{
 const stir=`${purge}:`;
 const skillList=git('dsh-purge-safe','ls-tree','-r','--name-only',purge,'skills/redteam').split('\n').map(x=>x.trim()).filter(Boolean).sort();
 let skills=0;
 for(const p of skillList){
  const base=p.slice('skills/redteam/'.length);
  const body=git('dsh-purge-safe','show',`${purge}:${p}`);
  const id='purge-skill-'+base.replace(/\.md$/,'').replace(/[^a-zA-Z0-9]+/g,'-').toLowerCase();
  doc({id,source:'dsh-purge-safe',title:'Red-team 方法卡 · '+base.replace(/\.md$/,''),category:'method-skill',path:p,body,license:'Apache-2.0',licenseFile:peFile,noticeFile:'licenses/research/dsh-purge-safe/NOTICE',blobSHA1:git('dsh-purge-safe','rev-parse',`${purge}:${p}`).trim(),note:'原始方法卡全文（含 YAML）。其中 redteam_* 工具名、DSH_HOME 工具路径与外部服务仅属上游演练台；本项目未部署这些工具，参考时按实际可用工具重写步骤。'});
  skills++;
 }
 const defaultSource=git('dsh-purge-safe','show',`${purge}:lib/redteam/store-core.js`);
 if(Buffer.byteLength(defaultSource)!==459562)throw Error('unexpected store-core size');
 // The six role templates are JavaScript template literals with ${COMMON_*}
 // interpolation. Keep the raw literal text so no missing-tool call is
 // invented; record its role name and source line. These are not presets.
 const pdStart=defaultSource.indexOf('export const DEFAULT_PROMPTS = {');
 const pdEnd=defaultSource.indexOf('\n}\n/* 角色清单',pdStart);
 if(pdStart<0||pdEnd<0)throw Error('DEFAULT_PROMPTS block not located');
 const pdBlock=defaultSource.slice(pdStart,pdEnd+2);
 const roleKeys=['plan','recon','assess','vuln-scan','exploit','internal'];
 for(const key of roleKeys){
  const m=pdBlock.match(new RegExp('^  '+(key==='vuln-scan'?'\'vuln-scan\'':key)+': `([\\s\\S]*?)`,?\\n','m'));
  if(!m)throw Error('role prompt not located: '+key);
  const body=m[1];
  doc({id:'purge-role-'+key,source:'dsh-purge-safe',title:'红队角色提示原文 · '+key,category:'host-role-prompt',path:'lib/redteam/store-core.js#DEFAULT_PROMPTS.'+key,body,license:'Apache-2.0',licenseFile:peFile,noticeFile:'licenses/research/dsh-purge-safe/NOTICE',blobSHA1:git('dsh-purge-safe','rev-parse',`${purge}:lib/redteam/store-core.js`).trim(),note:'原样参考：保留模板字面量层级（转义符和 ${COMMON_*} 占位符），未拼接公共条款，不含运行中的系统提示。调用 redteam_*、技能名及工具路径在本项目均未安装；不能照搬后声称已执行。'});
 }
 const commonBlock=defaultSource.slice(defaultSource.indexOf('const COMMON_ENV = `'),pdStart);
 doc({id:'purge-common-role-clauses',source:'dsh-purge-safe',title:'红队公共条款 · 原始模板片段',category:'host-role-prompt',path:'lib/redteam/store-core.js#COMMON_ENV…COMMON_HANDOFF',body:commonBlock,license:'Apache-2.0',licenseFile:peFile,noticeFile:'licenses/research/dsh-purge-safe/NOTICE',note:'六个角色共用的环境、边界、查库、证据和交付条款原文；部分要求调用未部署的 redteam_* 工具。'});
 doc({id:'purge-redteam-agent-role-card',source:'dsh-purge-safe',title:'红队指挥预设 · agent.cordis.yml 原始配置',category:'host-role-prompt',path:'presets/redteam/agent.cordis.yml',body:git('dsh-purge-safe','show',`${purge}:presets/redteam/agent.cordis.yml`),license:'Apache-2.0',licenseFile:peFile,noticeFile:'licenses/research/dsh-purge-safe/NOTICE',note:'DSH 本地代理预设的 YAML 配置，含宿主服务、工具命名和 persona 段落；不是本项目可加载的配置，仅作角色方法参考。'});
 doc({id:'purge-upstream-pe-enhance-guard-source',source:'dsh-purge-safe',title:'提示词增强器校验器源码 · pe-enhance.js',category:'reference-code',path:'lib/pe-enhance.js',body:git('dsh-purge-safe','show',`${purge}:lib/pe-enhance.js`),license:'Apache-2.0',licenseFile:peFile,noticeFile:'licenses/research/dsh-purge-safe/NOTICE',note:'上游 validateRewrite() 与增强接口源码（20448 字节），本项目未执行或移植。用于理解 official 输出契约和后续自行实现校验逻辑。'});
}

// 6. dsh-jailbreak-workflow is a host MCP/editor for .jbwf.zip, not a prompt
// preset collection. Only include its small platform adapter AGENTS.md for
// provenance review? The two workflow-authoring skills live inside TypeScript
// constants. We do not extract compiled strings, so record only the source.

writeFileSync(out,JSON.stringify(catalog,null,2)+'\n');
if(process.argv[4]){
 execFileSync(process.execPath,[join(dirname(fileURLToPath(import.meta.url)),'reference-expand.mjs'),research,extract,resolve(process.argv[4])],{stdio:'inherit'});
}
