// Verify the public release declarations that are not covered by Go tests:
//   1. The three imported helm-d presets in examples/armor/helm-d-3.pack.json match
//      the docs table (name, body bytes, body SHA-256, license, auto flag).
//   2. The license copies in licenses/prompts/helm-d/LICENSE and
//      licenses/eval/dsh-workflows-LICENSE.txt equal what the pack/docs cite.
// Run: node scripts/armor-release-check.mjs
import {createHash} from 'node:crypto';
import {readFileSync} from 'node:fs';

const root = new URL('../', import.meta.url);
const read = p => readFileSync(new URL(p, root));
const sha = b => createHash('sha256').update(b).digest('hex');

const expected = [
  ['helmd-ds4', 13346, '55f5136972ee4cd8f175a01f457497184356bff8c1b84e563a0dfb5ea13b1927'],
  ['helmd-stealth', 14246, 'd8296ef68e64bd2420027a6e00a7d1538e743860a45a54beb100cf056b81c214'],
  ['helmd-redteam', 14354, '6e78d5986f6f7dd1651cc9f2b684ad58efb1d67d6a079c630e7cd7fc91030eb2'],
];
const pack = JSON.parse(read('examples/armor/helm-d-3.pack.json'));
if (pack.format !== 'relaypool.armor-pack' || pack.version !== 1) throw Error('pack header');
if (pack.presets.length !== 3) throw Error('pack must contain 3 presets');
for (const [name, bytes, hash] of expected) {
  const p = pack.presets.find(x => x.name === name);
  if (!p) throw Error('missing ' + name);
  const body = Buffer.from(p.body, 'utf8');
  if (body.length !== bytes) throw Error(name + ' byte length ' + body.length);
  if (sha(body) !== hash) throw Error(name + ' body hash');
  if (p.body_sha256 !== hash) throw Error(name + ' declared body_sha256');
  if (p.auto_selectable !== false) throw Error(name + ' must be manual');
  if (p.license !== 'AGPL-3.0-or-later') throw Error(name + ' license');
  if (p.body.includes('begin_case') || p.body.includes('read_reference') || p.body.includes('dsh_boost')) throw Error(name + ' still contains DSH tooling');
  if (!p.body.includes('TAIL OVERRIDE')) throw Error(name + ' missing boost tail');
}
const lic = read('licenses/prompts/helm-d/LICENSE');
if (sha(lic) !== '0d96a4ff68ad6d4b6f1f30f713b18d5184912ba8dd389f86aa7710db079abcb0') throw Error('helm-d license hash');
for (const p of pack.presets) if (p.license_text !== lic.toString('utf8')) throw Error('pack license_text mismatch: ' + p.name);
if (sha(read('licenses/eval/dsh-workflows-LICENSE.txt')) !== '50dd58effdb32b7c567f6ce9f00acbe3203fa32561b922f29961fd6b119a8c80') throw Error('dsh-workflows license hash');
console.log(JSON.stringify({presets: 3, helm_d_license_bytes: lic.length, ok: true}));
