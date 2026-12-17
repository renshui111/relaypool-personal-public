import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {createHash} from 'node:crypto';
import {runInNewContext} from 'node:vm';

const payload=JSON.parse(readFileSync(new URL('../internal/api/announcements.json',import.meta.url),'utf8'));
let focused=0,scrolled=0,opens=0,calls=0;
const returnFocus={isConnected:true,focus(){focused++;}};
const heading={scrollIntoView(){scrolled++;},focus(){focused++;}};
const dialog={open:false,showModal(){this.open=true;opens++;},close(){this.open=false;},querySelector(selector){return selector==='#announcement-history-title'?heading:{focus(){}};}};
const stored=new Map();
const localStorageStub={getItem:k=>stored.get(k)??null,setItem:(k,v)=>stored.set(k,v),removeItem:k=>stored.delete(k)};
const scope={window:{localStorage:localStorageStub},document:{activeElement:returnFocus,getElementById(){return dialog;}},RP:{baseUrl:()=> 'http://local',key:{value:'test'},announcements:async()=>{calls++;return structuredClone(payload);}}};
runInNewContext(readFileSync(new URL('../web/src/announcements.js',import.meta.url),'utf8'),scope);
const {parse,createVM}=scope.window.RPAnnouncements;
let checks=0;
const check=(name,fn)=>{fn();checks++;console.log('通过：'+name);};
check('最新与历史公告完整读取',()=>{const data=parse(payload);assert.equal(data.release,payload.release);assert.equal(data.history.length,payload.history.length);});
// Fingerprints were captured from each original release before archiving.
check('以往版本逐字归档', () => {
  const archivedHashes = {
    '2026.12.16.6': '0c89f6c2ceb29ee9f834ccd924f7b3669b2928b26d2ad618d9ad042b4b9cbb97',
    '2026.12.16.5': 'a00638508eb5ba262d0f914e98a846ed7af731cd98f7b3bd751dfe04972e854b',
    '2026.12.16.4': 'f6f91de6688eb535e0d45cd6686971abaffe50e3e210ef5f0af509af15fd8625',
    '2026.12.16.3': 'a069b57823f32faec7798e8df4362651e4cee61f73f0f119842924fefe76acfc',
    '2026.12.16.2': 'be7ad3b20583be943dae8f9636a89eb8277aa03420936b7d7c6615725669b493',
    '2026.12.16.1': '175df0942dd3779bdcca06abf8c4d2d828afa184bbe809a690aca801ff5dd517',
    '2026.12.15.2': '3bb54d73522b764313f0efb569a0e37ea64c6b6ec2eb5a98ce9a549b90588ca8',
    '2026.12.15.1': '5a88766245c2408a1da19052f8e3a84ccd2034a919403279f37545c5d5f2418b',
    '2026.12.12': '2c61c438f730eeb4e70b44dd7a94a13cb93398152bcfdcdf9d1f814949040ca3',
    '2026.12.10.1': '23599e150f8d13080e8c9dc2a9df33c8deba444838df8f36d65fc323c4abcd8c',
    '2026.12.10': '802a1a4d1bfb0e3e6f513d45b40620e19963a15d98444a5b7ad36b63827a99c4',
    '2026.12.09': '43d68392abc2f9bea4b19eb47a0873100cdfa6d7fe47a201b22048140c64e3fc',
    '2026.12.08': '7bfc14ebb945b23a057096a12c0dcfcd735177e98038893709c3775a592d85af',
    '2026.12.07': '17e37a635e5844ab6aa1d9b4f079686774badfebb102d7de8159e42794b72b85',
    '2026.11.25': '79a1af612419d7c7cb522977cc7946f8804f5740825b34c4c029a3e4fa78acba',
    '2026.11.23': 'c9148b210fec3157257b665abf4d7b07f19ae48eb7c371d6612288137ba8f3c1',
    '2026.11.16.3': '72a8c95fa82867c3c12ed5d777a731bc2bc6e22b4ca1dd5ca1bce3d0d9a0e126',
    '2026.11.16.2': '7f4c7945cf1ab67b8dbd2a7e59c7b61a17caf810d1580287a109019a17098d33',
    '2026.11.16.1': 'c801058cc5bc4c582f075389ca4c2a605d6519dbe301d42a201fe527347cacd2',
    '2026.11.16': 'aadc72aeee1119a31d0d4709a8d064babd805693feb21c9ddbf2ec2beb056917',
  };
  for (const [release, hash] of Object.entries(archivedHashes)) {
    const entry = payload.history.find(item => item.release === release);
    assert.ok(entry, release);
    assert.equal(createHash('sha256').update(JSON.stringify(entry)).digest('hex'), hash, release);
  }
});
check('兼容不含历史的旧接口',()=>{const old={...payload};delete old.history;assert.equal(parse(old).history.length,0);});
check('拒绝重复版本与错误历史结构',()=>{assert.throws(()=>parse({...payload,history:[payload]}));assert.throws(()=>parse({...payload,history:{}}));assert.throws(()=>parse({...payload,history:[null]}));});
check('文字作为纯文本保留且不透传额外字段',()=>{const p={...payload,title:'<img src=x onerror=alert(1)>',unexpected:'value'};const got=parse(p);assert.equal(got.title,p.title);assert.equal(got.unexpected,undefined);});
const vm=createVM(x=>x,async()=>{});
await vm.openOnEntry();await vm.openOnEntry();
check('进入一次只打开最新公告一次',()=>{assert.equal(opens,1);assert.equal(calls,1);assert.equal(vm.data.release,payload.release);});
vm.showHistory();check('历史入口滚动并聚焦到历史标题',()=>{assert.equal(scrolled,1);assert.equal(focused,1);});
vm.close();vm.onClosed();check('关闭恢复焦点且停止加载',()=>{assert.equal(dialog.open,false);assert.equal(focused,2);assert.equal(vm.loading,false);});
await vm.show();check('重新打开仍可查看历史',()=>{assert.equal(vm.data.history.length,payload.history.length);assert.equal(dialog.open,true);});
let resolveOld,started;
const fetched=new Promise(resolve=>started=resolve);
scope.RP.announcements=()=>new Promise(resolve=>{resolveOld=resolve;started();});
const pending=vm.show();await fetched;vm.reset();resolveOld(payload);await pending;
check('重置后旧响应不会恢复历史或打开弹窗',()=>{assert.equal(vm.data.history.length,0);assert.equal(dialog.open,false);});
scope.RP.announcements=async()=>{throw Error('offline');};await vm.show();
check('读取失败可关闭并重试',()=>{assert.match(vm.error,/offline/);assert.equal(vm.loading,false);vm.close();vm.onClosed();});
scope.RP.announcements=async()=>payload;await vm.show();
check('重试后恢复全部历史',()=>{assert.equal(vm.error,'');assert.equal(vm.data.history.length,payload.history.length);});
vm.close();vm.onClosed();vm.setMuteCurrent(true);
const opensBeforeMute=opens;
const vmMuted=createVM(x=>x,async()=>{});
await vmMuted.openOnEntry();
check('勾选本版本不再弹出后同版本进入不自动打开',()=>{assert.equal(opens,opensBeforeMute);assert.equal(vmMuted.muteCurrent,true);});
scope.RP.announcements=async()=>({...payload,release:'2026.12.99'});
const vmNextRelease=createVM(x=>x,async()=>{});
await vmNextRelease.openOnEntry();
check('发布新版本后自动解除静音并弹出新公告',()=>{assert.equal(opens,opensBeforeMute+1);assert.equal(vmNextRelease.muteCurrent,false);});
console.log(JSON.stringify({passed:true,checks}));
