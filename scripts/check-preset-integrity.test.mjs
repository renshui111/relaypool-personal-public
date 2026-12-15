import assert from 'node:assert/strict';
import {test} from 'node:test';
import {readBundle, verifyBundle} from './check-preset-integrity.mjs';

// Faults are injected into a private Map; the checkout is never modified.
const baseline = readBundle();
const index = 'prompts/_index.json';
const name = JSON.parse(baseline.get(index))[0].name;
const copies = [`prompts/${name}.md`, `internal/armor/assets/presets/${name}.md`];

test('允许多个索引条目引用同一来源，不把校验成功当作模型效果', () => {
  assert.deepEqual(verifyBundle(baseline), {presets: 13, documents: 12, copies: 26, efficacy_verified: false});
});

function reject(title, change, error) {
  test(title, () => {
    const files = new Map(baseline);
    change(files);
    assert.throws(() => verifyBundle(files), error);
  });
}
reject('内嵌副本缺失', files => files.delete(copies[1]), /文件缺失/);
reject('磁盘副本多出未登记的 TXT', files => files.set('prompts/new.TXT', Buffer.alloc(1)), /未列入清单/);
reject('两份正文同步漂移', files => {
  for (const file of copies) files.set(file, Buffer.concat([files.get(file), Buffer.from('!')]));
}, /元数据或正文不符/);
reject('内嵌副本多出重复元数据字段', files => {
  const text = files.get(copies[1]).toString().replace('<!-- armor\n', '<!-- armor\nauto: false\n');
  files.set(copies[1], Buffer.from(text));
}, /元数据或正文不符/);
for (const path of [index, 'internal/armor/assets/library.json', 'licenses/prompts/coldbrew/LICENSE',
  'licenses/prompts/quincunx/LICENSE', 'licenses/prompts/quincunx/ATTRIBUTION.md']) {
  reject(`文件偏离审核基线：${path}`, files => files.set(path, Buffer.from('[]')), /审核基线不符/);
}
