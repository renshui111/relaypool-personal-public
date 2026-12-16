// Offline audit of the reference catalogue and its optional prompt-editor pack.
// No upstream script or module is imported or executed.
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {readFileSync} from 'node:fs';
import {test} from 'node:test';
import {runInNewContext} from 'node:vm';

const read = p => readFileSync(new URL('../'+p, import.meta.url));
const sha = b => createHash('sha256').update(b).digest('hex');
const catalog = JSON.parse(read('internal/armor/assets/reference.json'));
const pack = JSON.parse(read('examples/armor/prompt-editor-official.pack.json'));
const rules = catalog.documents.find(d => d.id === 'dsh-purge-pe-rules-source');
const official = catalog.documents.find(d => d.id === 'dsh-purge-pe-official');

test('参考资料逐条正文摘要、许可和来源一致', () => {
  assert.equal(catalog.format, 'relaypool.reference-catalog');
  assert.equal(catalog.documents.length, 647);
  assert.equal(catalog.sources.length, 6);
  const ids = new Set();
  for (const d of catalog.documents) {
    assert.ok(!ids.has(d.id), d.id);
    ids.add(d.id);
    const body = Buffer.from(d.body, 'utf8');
    assert.equal(sha(body), d.sha256, d.id);
    assert.equal(body.length, d.bytes, d.id);
    assert.ok(d.license_file && read(d.license_file).length > 0, d.id);
    if (d.notice_file) assert.ok(read(d.notice_file).length > 0, d.id);
    assert.ok(catalog.sources.some(s => s.id === d.source_id), d.id);
  }
  // Explicitly licensed raw references stay clearly labelled and separate.
  assert.equal(catalog.documents.filter(d => d.source_id === 'helm-d').length, 362);
  assert.equal(catalog.documents.filter(d => d.category === 'restricted-upstream-raw').length, 7);
  for (const d of catalog.documents) if (d.source_id === 'helm-d' || d.category === 'restricted-upstream-raw') assert.notEqual(d.license, 'MIT');
  assert.deepEqual(catalog.sources.find(s => s.id === 'coldbrew').revision, 'a01f86dfa1e34a95ffe60e6cf9ccb44d1d1aabca');
  assert.deepEqual(catalog.sources.find(s => s.id === 'dsh-purge-safe').revision, '669d6b79fe16ce1aed6b4151f5e8e20c80f8031a');
  assert.deepEqual(catalog.sources.find(s => s.id === 'dsh-workflows').revision, '93f13db3c9ba868b83078169249d0954e5ec2727');
});

test('增强器 official 模式是纯字符串拼装，不夹带红队或宿主工具', () => {
  assert.equal(sha(Buffer.from(rules.body, 'utf8')), '5be95851756fc6ab3f054b61904cb810a104d83221c6f48e24143a9fef9491db');
  assert.match(rules.body, /redteam_agent_slot|redteam_score_report/);
  assert.match(official.body, /^You are a prompt editor\./);
  assert.match(official.body, /Output contract:/);
  assert.match(official.body, /ENHANCED/);
  assert.match(official.body, /The context block below/);
  assert.doesNotMatch(official.body, /redteam|演练台|\\n|\\t/);
  assert.equal(official.bytes, 4145);
  assert.equal(sha(Buffer.from(official.body, 'utf8')), official.sha256);
  assert.equal(official.original_sha256, rules.sha256);
});

test('可选包只能手动导入，许可正文与派生来源均保留', () => {
  assert.equal(pack.format, 'relaypool.armor-pack');
  assert.equal(pack.version, 1);
  assert.equal(pack.presets.length, 1);
  assert.deepEqual(pack.bindings, {});
  const p = pack.presets[0];
  assert.equal(p.name, 'prompt-editor-official');
  assert.equal(p.body, official.body);
  assert.equal(p.auto_selectable, false);
  assert.equal(p.family, 'generic');
  assert.equal(p.overlay, undefined);
  assert.equal(p.model_prefixes, undefined);
  assert.equal(p.body_sha256, official.sha256);
  assert.equal(p.source_sha256, rules.sha256);
  assert.notEqual(p.source_sha256, p.body_sha256);
  assert.equal(p.source_id, 'dsh-purge-safe');
  assert.equal(p.source_revision, '669d6b79fe16ce1aed6b4151f5e8e20c80f8031a');
  assert.equal(p.license, 'Apache-2.0');
  assert.equal(p.license_text, read('licenses/research/dsh-purge-safe/LICENSE').toString('utf8').replaceAll('\r\n', '\n'));
  assert.match(p.selection_note, /未移植/);
});

test('研究所引用的五份许可和 NOTICE 固定', () => {
  assert.equal(sha(read('licenses/research/dsh-purge-safe/LICENSE')), '8a4c05d3c1afbc8f003e9bc32bff85169dc08bd24578cc73143f2e0a9279e307');
  assert.match(read('licenses/research/dsh-purge-safe/NOTICE').toString('utf8'), /YangYuHou/i);
  assert.equal(sha(read('licenses/research/dsh-workflows/LICENSE')), '50dd58effdb32b7c567f6ce9f00acbe3203fa32561b922f29961fd6b119a8c80');
  assert.equal(sha(read('licenses/research/fujiang-dsh/LICENSE')), 'ca33fd85a4fb05df882275fc196ca8dae463891abf1cbd65cceda77ba89e2577');
  assert.equal(sha(read('licenses/research/antigravity/LICENSE')), '6d78e8266a502844a87df12ee07be35b7c9828876ff805de46298c6551e6c2f7');
});

test('控制台参考库：列表不带正文、可按来源筛选、读取正文不改预设', async () => {
  const readText = p => readFileSync(new URL('../'+p, import.meta.url), 'utf8');
  const app = readText('web/src/app.js');
  const src = app.slice(app.indexOf('function newArmorVM()'), app.indexOf('function newKeysVM()'));
  const requests = [];
  const scope = {
    window: {}, location: {protocol: 'https:', origin: 'https://fixture.invalid'}, reactive: v => v, URLSearchParams,
    fetch: async (url, req) => {
      const path = new URL(url).pathname;
      requests.push({path, query: new URL(url).search, method: req.method});
      let data = path === '/admin/armor/references'
        ? {notice: '参考文本仅供查阅', sources: [{id: 'coldbrew', name: '冷咖啡'}], documents: [{id: 'dsh-purge-pe-official', title: '提示词补全器', category: 'prompt-template', source_id: 'dsh-purge-safe', bytes: 4145, sha256: official.sha256, note: '说明'}]}
        : {id: 'dsh-purge-pe-official', title: '提示词补全器', category: 'prompt-template', source_id: 'dsh-purge-safe', bytes: 4145, sha256: official.sha256, note: '说明', body: official.body};
      return {ok: true, status: 200, text: async () => JSON.stringify(data)};
    },
  };
  runInNewContext(readText('web/src/api.js'), scope);
  scope.RP = scope.window.RP;
  const vm = runInNewContext(src + '\nnewArmorVM()', scope);
  vm.tab = 'presets';
  await vm.openReferences();
  assert.equal(vm.tab, 'references');
  assert.equal(vm.refDocs.length, 1);
  assert.equal(vm.refDocs[0].body, undefined);
  assert.equal(vm.refNotice, '参考文本仅供查阅');
  assert.equal(requests[0].method, 'GET');
  assert.equal(requests[0].query, '');
  vm.refSource = 'dsh-purge-safe';
  await vm.loadReferences();
  assert.equal(requests.at(-1).query, '?source=dsh-purge-safe');
  await vm.openReference('dsh-purge-pe-official');
  assert.equal(vm.refError, '', vm.refError);
  assert.equal(vm.refOpen.body, official.body);
  assert.equal(requests.at(-1).method, 'GET');
  vm.startFromReference();
  assert.equal(vm.createOpen, true);
  assert.equal(vm.refOpen, null);
  assert.equal(vm.importForm.body, official.body);
  assert.equal(vm.importForm.name, 'ref-dsh-purge-pe-official');
  assert.equal(vm.refDocs.length, 1, 'starting a draft does not save or refresh a preset');
});
