// Test the account detail actions against synthetic admin responses.
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {runInNewContext} from "node:vm";

const source = readFileSync(new URL("../web/src/app.js", import.meta.url), "utf8");
const start = source.indexOf("      egressText:");
const end = source.indexOf("      probeBusy:", start);
assert(start > 0 && end > start);
let confirm = false, calls = 0;
const RP = {
  baseUrl: () => "http://localhost",
  setAccountEgress: async (id, body) => {
    calls++;
    assert.equal(id, "one");
    if (body.inherit) return {enabled:false};
    assert.equal(body.proxy_url, "http://proxy.example:8080");
    return {enabled:true, endpoint:body.proxy_url};
  },
  testAccountEgress: async () => ({ip:"203.0.113.1", other_accounts:2})
};
const vm = {acc:{id:"one"}, quota:{state:"ok"}};
Object.assign(vm, runInNewContext("({" + source.slice(start,end) + "})", {vm,RP,window:{confirm:()=>confirm}}));
vm.egressText = " http://proxy.example:8080 ";
await vm.changeEgress("save");
assert.equal(vm.acc.egress.enabled,true);
assert.equal(vm.egressText,"");
assert.equal(vm.quota,null);
await vm.changeEgress("test");
assert.match(vm.egressResult,/203\.0\.113\.1/);
assert.match(vm.egressError,/2 个账号/);
await vm.changeEgress("inherit");
assert.equal(calls,1);
confirm = true;
await vm.changeEgress("inherit");
assert.equal(vm.acc.egress.enabled,false);
assert.equal(calls,2);
RP.testAccountEgress = async () => {vm.acc={id:"two"};return {ip:"203.0.113.2"};};
await vm.changeEgress("test");
assert.equal(vm.egressResult,"");
assert.equal(vm.egressBusy,false);
console.log("Egress checks passed with synthetic accounts.");
