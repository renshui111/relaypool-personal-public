// Add the remaining texts of the pinned dsh-workflows distribution.
// Each file must match the GitHub tree manifest's exact byte length and Git
// blob SHA-1. Text is read as data; nothing is imported, built or executed.
// Run via reference-catalog.mjs or directly after it with:
//   node scripts/reference-expand.mjs <research-root> <extract-root> <plaintext-root>
import {createHash} from 'node:crypto';
import {execFileSync} from 'node:child_process';
import {existsSync,readFileSync,readdirSync,writeFileSync} from 'node:fs';
import {dirname,join,resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const root=resolve(dirname(fileURLToPath(import.meta.url)),'..');
const [research,extract,plain]=process.argv.slice(2).map(x=>resolve(x||''));
if(!research||!extract||!plain)throw Error('usage: reference-expand.mjs <research-root> <extract-root> <plaintext-root>');
const revision='93f13db3c9ba868b83078169249d0954e5ec2727';
const sha=b=>createHash('sha256').update(b).digest('hex');
const gitBlobSHA1=b=>createHash('sha1').update('blob '+b.length+'\0').update(b).digest('hex');
const refFile=join(root,'internal/armor/assets/reference.json');
const catalog=JSON.parse(readFileSync(refFile,'utf8'));
if(catalog.format!=='relaypool.reference-catalog'||catalog.version!==1)throw Error('wrong catalogue format');
// The base generator rewrites the catalog on each run. Start from its docs so
// additions made there (dsh-purge-safe roles/skills) are preserved. A direct
// second run without regenerating is rejected instead of adding duplicates.
for(const d of catalog.documents){
 if(d.id.startsWith('dsw2-'))throw Error('already expanded; run reference-catalog.mjs first');
 delete d.aliases;
}
const docs=catalog.documents;
if(docs.length<96||!docs.some(d=>d.id==='dsh-purge-pe-official'))throw Error('expected reviewed base catalog, got '+docs.length);
const pin=JSON.parse(readFileSync(join(root,'scripts/research-workflows-tree.json'),'utf8'));
if(pin.revision!==revision)throw Error('pin revision');
const blobs=new Map(pin.paths.filter(x=>x.path.startsWith('workflows/')).map(x=>[x.path,x]));
if(blobs.size!==141)throw Error('unexpected pinned tree size '+blobs.size);
const rows=[];
function walk(d,rel=''){for(const n of readdirSync(d,{withFileTypes:true})){if(n.name.startsWith('.')||n.name==='node_modules')continue;const full=join(d,n.name),r=rel?rel+'/'+n.name:n.name;if(n.isDirectory())walk(full,r);else rows.push({full,rel:r});}}
walk(plain);
let matched=0;
const byHash=new Map();
for(const file of rows){
 const p=file.rel,seg=p.split('/');
 if(seg.some(x=>x==='..'))throw Error('path traversal '+p);
 let upstream;
 if(seg.length>=3&&seg[0]===seg[1])upstream='workflows/'+seg[0]+'/'+seg.slice(2).join('/');
 else if(seg.length===1&&/^[^/]+\.jbwf\.zip$/.test(p))upstream='workflows/'+p;
 else throw Error('unexpected layout '+p);
 const meta=blobs.get(upstream);if(!meta)throw Error('local file not in pin '+p);
 const buf=readFileSync(file.full);
 if(buf.length!==meta.bytes||gitBlobSHA1(buf)!==meta.sha1)throw Error('upstream blob mismatch '+p);
 matched++;
 if(!/\.(md|txt|ya?ml|js|py|json)$/i.test(p)||meta.bytes===0)continue;
 const raw=buf.toString('utf8');
 if(!raw||raw.includes('\0')||!Buffer.from(raw,'utf8').equals(buf))throw Error('not plain utf8 '+p);
 // Keep the exact original UTF-8 bytes. Text mode is reported in metadata;
 // Git's blob hash above was verified on bytes, not on line endings.
 const textPath=p.split('/').slice(1).join('/');
 const hash=sha(buf);
 if(byHash.has(hash)){byHash.get(hash).aliases.push(textPath);continue;}
 byHash.set(hash,{path:textPath,body:raw,hash,aliases:[],upstream:meta.sha1});
}
if(matched!==141)throw Error('not all pinned files matched: '+matched);
const ids=new Set(docs.map(d=>d.id));
let added=0;
for(const rec of byHash.values()){
 const p=rec.path;
 const known=docs.find(d=>d.source_id==='dsh-workflows'&&d.sha256===rec.hash);
 if(known){known.aliases=[...(known.aliases||[]),p,...rec.aliases];continue;}
 const parts=p.split('/'),rel=parts.slice(2).join('/'),base=rel.split('/').pop();
 const slug=rel.replace(/\.(md|txt|yaml|yml|js|py|json)$/i,'').replace(/^skills\//,'').replace(/^library\//,'lib-').replace(/^templates\//,'tpl-').replace(/[^a-zA-Z0-9]+/g,'-').replace(/^-|-$/g,'').toLowerCase();
 let id=('dsw2-'+slug).slice(0,75).replace(/-$/,'');
 if(ids.has(id)){let k=2;while(ids.has(id.slice(0,73)+'-'+k))k++;id=id.slice(0,73)+'-'+k;}
 ids.add(id);
 let title=((rec.body.match(/^#\s+(.+)$/m)||[])[1]||base).trim();
 if(title.length>100)title=title.slice(0,100);
 const category=/\/library\//.test(rel)?'method-library':/\/templates\//.test(rel)?'template':/\.(ya?ml|json)$/i.test(base)?'data-or-template':/\/skills\//.test(rel)?'method-skill':/\.(py|js)$/i.test(base)?'reference-code':'project-doc';
 const note=/\/library\//.test(rel)?'dsh-workflows 炼化资料库条目（原样文本）；记载的方法与外部项目效果数据未由本项目复现。参考用，不自动注入。':
   category==='data-or-template'?'含槽位、模板或版本图的原始文件，仅作只读参考；其中的脚本、模型答题接口或占位符均需调用者自行处理，不自动注入。':
   category==='method-skill'?'上游工作流方法技能正文（原样）；其中的命令、脚本、外部接口与效果数据未由本项目执行或复现。参考用，不自动注入。':
   category==='reference-code'?'上游脚本源码只读参考，未执行或安装。若据其编写逻辑，应先核对接口、依赖与必要性；不能据此声称命令已运行。':
   /\.js$/i.test(base)?'上游测试夹具的 JavaScript 文本，仅作数据查看，不执行；其中出现的提示文本不是已启用预设。':
   '从固定提交的完整工作流分发目录逐文件核对收录的方法或说明文档；不代表宿主能力、脚本或外部接口已部署。';
 docs.push({id,source_id:'dsh-workflows',title,category,path:revision+':'+p,bytes:Buffer.byteLength(rec.body),sha256:sha(rec.body),source_blob_sha1:rec.upstream,license:'MIT',license_file:'licenses/research/dsh-workflows/LICENSE',note,aliases:rec.aliases,body:rec.body});
 added++;
}
for(const s of catalog.sources){
 if(s.id==='dsh-workflows'){s.revision=revision;s.distribution_files_verified=matched;}
}
writeFileSync(refFile,JSON.stringify(catalog,null,2)+'\n');
console.log(JSON.stringify({pinned_blobs_verified:matched,unique_texts:byHash.size,new_documents:added,total_documents:docs.length}));
