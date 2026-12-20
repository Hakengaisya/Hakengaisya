import assert from "node:assert/strict";
import test from "node:test";
import { compareWork, compareWording, diffValues, taskComparisons, type WorkRecord } from "../src/workComparison.ts";

function ticket(id: string, extra: Partial<WorkRecord> = {}): WorkRecord {
  return { id, version:1, state:"queued", department:"A", title:"Publish", acceptance:"Proof checked", writes:[], ...extra };
}
const original = ticket("T3",{state:"accepted",version:4,worker:"one",result:"Proof",evidence:"Checks passed"});
const old = ticket("T7",{department:"B",state:"cancelled",superseded_by:"T10",from:"T3",worker:"two",version:5});
const target = ticket("T10",{department:"B",from:"T3",worker:"three",supersedes:{id:"T7",version:2,revision:8}});

test("a revised handoff has two distinct sources on the current board", () => {
  const choices = taskComparisons(target,[original,old,target]);
  assert.deepEqual(choices.map(o => [o.kind,o.previous.id,o.originalVersion]),[["handoff","T3",4],["revision","T7",2]]);
  const rows = compareWork(choices[0],x=>x,x=>x);
  assert.equal(rows.find(r=>r.label==="Evidence")?.left[0].value,"Checks passed");
  assert.equal(rows.find(r=>r.label==="Delivery")?.right.length,0);
  const revision = compareWork(choices[1],()=>"Same label",x=>x);
  assert.equal(revision.find(r=>r.label==="Employee")?.changed,true);
  assert.equal(revision.find(r=>r.label==="Acceptance")?.changed,false);
});

test("missing, unaccepted or unrelated sources never produce a comparison", () => {
  assert.deepEqual(taskComparisons(target,[target]),[]);
  assert.deepEqual(taskComparisons(target,[{...original,state:"review"},{...old,superseded_by:"T11"}]),[]);
  assert.deepEqual(taskComparisons(target,[{...original,department:"B"},{...old,department:"C"}]),[]);
});

test("write comparisons normalize separators, case and order but keep actual differences", () => {
  assert.equal(diffValues(["src/a","src/b/"],["SRC\\b","src/A"],true).changed,false);
  const diff = diffValues(["a","b"],["a","c"],true);
  assert.deepEqual(diff.left.map(v=>v.changed),[false,true]);
  assert.deepEqual(diff.right.map(v=>v.changed),[false,true]);
  assert.equal(diffValues(["A"],["a"]).changed,true);
});

test("wording preserves both sources including whitespace, punctuation and repeated phrases", () => {
  for (const [before,after] of [
    ["Proof 03 is final.","Proof 04 is final!"],
    ["Ship the catalog","Ship the winter catalog"],
    ["Proof proof proof","Proof proof"],
    ["Page\tone\nPage two","Page one\r\nPage two"],
    ["<b>Scope</b> & notes","<i>Scope</i> & notes"],
    ["\u6821\u5bf9\u7b2c\u4e00\u9875","\u6821\u5bf9\u7b2c\u4e8c\u9875"],
    ["e\u0301 and an emoji \u{1f9d1}\u200d\u{1f4bb}","e and an emoji \u{1f9d1}\u200d\u{1f3a8}"],
  ]) {
    const pair = compareWording(before,after);
    assert.ok(pair);
    const join = (parts: typeof pair.left) => parts.map(p => p.value).join("");
    assert.equal(join(pair.left),before);
    assert.equal(join(pair.right),after);
    assert.equal(join(pair.left.filter(p => !p.changed)),join(pair.right.filter(p => !p.changed)));
    assert.ok([...pair.left,...pair.right].some(p => p.changed));
  }
  const pair = compareWording("Proof 03 is final.","Proof 04 is final!");
  assert.deepEqual(pair?.left.filter(p => p.changed).map(p => p.value),["03","."]);
  assert.deepEqual(pair?.right.filter(p => p.changed).map(p => p.value),["04","!"]);
  assert.equal(compareWording("Proof","Proof"),undefined);
  assert.equal(compareWording("","Proof"),undefined);
  assert.equal(compareWording("A ".repeat(900),"B ".repeat(900)),undefined);
  assert.equal(compareWording("x".repeat(4097),"Proof"),undefined);
});

test("inline changes stay within text fields of a valid pair", () => {
  const updated = {...target, title:"Publish now", acceptance:"Proof reviewed",goal_version:2,
    result:"Updated proof",evidence:"Checks passed twice", writes:["new"]};
  const [choice] = taskComparisons(updated,[original,updated]);
  const rows = compareWork(choice,x=>x,x=>x);
  assert.deepEqual(rows.filter(r=>r.wording).map(r=>r.label),["Objective","Acceptance","Delivery","Evidence"]);
  assert.equal(rows.find(r=>r.label==="Write scope")?.right[0].changed,true);
});

test("pending stop preview never claims a replacement exists or inherited prior evidence", () => {
  const stop = ticket("T4",{state:"stopping",evidence:"Previous",replacement:{title:"Later",acceptance:"Check",writes:[]}});
  const [choice] = taskComparisons(stop,[stop]);
  assert.equal(choice.kind,"pending");
  assert.equal(choice.current.id,"");
  assert.equal(choice.current.state,"proposed");
  assert.equal(choice.current.evidence,undefined);
  assert.deepEqual(taskComparisons({...stop,state:"working"},[stop]),[]);
});
