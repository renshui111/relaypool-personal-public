// Exercise the console VM and HTTP client together, with no browser storage or network.
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {test} from 'node:test';
import {runInNewContext} from 'node:vm';

const read = file => readFileSync(new URL('../web/src/'+file, import.meta.url),'utf8');
const app = read('app.js');
const vmSource = app.slice(app.indexOf('function newArmorVM()'), app.indexOf('function newKeysVM()'));
const history = '/admin/armor/pack/history';
const changes = {added:[], updated:[], removed:[]};
const preview = {mode:'replace', base_sha256:'before', next_sha256:'after',
  changes:{presets:changes,bindings:{...changes,removed:['demo']}}};

function setup(options={}) {
  const requests=[];
  const scope={window:{confirm:()=>options.confirm!==false},location:{protocol:'https:',origin:'https://fixture.invalid'},
    reactive:value=>value,toast:()=>{},fetch:async (url,req)=>{
      const path=new URL(url).pathname;
      requests.push({path,...req});
      let data={};
      if(path===history)data={data:[{revision:7,action:'binding'}]};
      if(path.endsWith('/preview'))data=options.preview ?? preview;
      if(path.endsWith('/pack') && req.method==='GET')data={state_sha256:options.base ?? 'before'};
      if(req.method==='PUT' && options.stale)return {ok:false,status:412,text:async()=>JSON.stringify({error:{message:'配置已变化'}})};
      return {ok:true,status:200,text:async()=>JSON.stringify(data)};
    }};
  runInNewContext(read('api.js'),scope);
  scope.RP=scope.window.RP;
  const vm=runInNewContext(vmSource+'\nnewArmorVM()',scope);
  vm.downloadPack=()=>requests.push({method:'download'});
  return {vm,requests};
}

test('历史恢复：预览差异、双指纹、空请求体、成功后刷新',async()=>{
  const {vm,requests}=setup();
  await vm.loadHistory();
  assert.equal(vm.packHistory[0].revision,7);
  await vm.chooseRevision('7');
  assert.equal(vm.packChanges[0].label,'移除绑定');
  assert.equal(vm.packChanges[0].names[0],'demo');
  assert.equal(requests[1].path,history+'/7/preview');
  await vm.installPack();
  assert.equal(requests[2].path,history+'/7/restore');
  assert.equal(requests[2].method,'PUT');
  assert.equal(requests[2].body,undefined);
  assert.equal(requests[2].headers['If-Match'],'"before"');
  assert.equal(requests[2].headers['X-Expected-State-SHA256'],'after');
  assert.equal(requests[3].path,'/admin/armor');
  assert.equal(vm.packPreview,null);
  assert.equal(vm.revision,'');
});

test('取消恢复或目标未变化时不提交',async()=>{
  for(const options of [{confirm:false},{preview:{...preview,next_sha256:'before'}}]) {
    const {vm,requests}=setup(options);
    await vm.chooseRevision('7');
    await vm.installPack();
    assert.equal(requests.length,1);
    assert.equal(vm.packBusy,false);
  }
});

test('冲突后丢弃旧预览，不自动重试',async()=>{
  const {vm,requests}=setup({stale:true});
  await vm.chooseRevision('7');
  await vm.installPack();
  await vm.installPack();
  assert.equal(vm.packPreview,null);
  assert.match(vm.packError,/配置已变化/);
  assert.equal(requests.length,2);
});

test('选择文件后不沿用历史版本，先下载再提交；基线变化则中止',async()=>{
  for(const base of ['before','changed']) {
    const {vm,requests}=setup({base,preview:{...preview,mode:'merge'}});
    await vm.chooseRevision('7');
    const file={size:80,text:async()=>' {"format":"relaypool.armor-pack","version":1}'};
    await vm.readPack({target:{files:[file]}});
    assert.equal(vm.revision,'');
    await vm.installPack();
    if(base==='changed') {
      assert.match(vm.packError,/重新预览/);
      assert.equal(requests.length,3);
    } else {
      assert.equal(requests[3].method,'download');
      assert.equal(requests[4].path,'/admin/armor/pack');
      assert.equal(requests[4].headers['X-Expected-State-SHA256'],'after');
    }
  }
});
