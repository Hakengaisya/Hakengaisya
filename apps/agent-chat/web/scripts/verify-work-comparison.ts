import assert from "node:assert/strict";
import test from "node:test";
import { goalPair, compareGoals, compareWork, compareWording, diffValues, taskComparisons, type WorkRecord } from "../src/workComparison.ts";
import { correctionChanges, correctionPairs, type WorkNote } from "../src/workHistory.ts";

const record = { id: 19, room: "lab", channel: "Lab", revision: 2, seq: 15, at: "", action: "accept", actor: "lead", author: "Taylor", title: "Proof" };
const entry: WorkNote = { record_id: 19, id: 5, scope: "employee", actor: "a", author: "Morgan", at: "",
  finding: "Footer clipped", evidence: "Preview 1", next: "Check footer", replaced: true };
const update = { ...entry, id: 8, author: "Alex", supersedes: 5, evidence: "Preview 2" };
const latest = { ...update, id: 9, supersedes: 8, replaced: false, finding: "Margin clipped" };

test("log corrections use the immediate visible author seat and version within a milestone", () => {
  for (const scope of ["employee", "department", "project"] as const) {
    const notes = [latest, entry, update].map(n => ({ ...n, scope }));
    const pairs = correctionPairs({ ...record, notes });
    assert.equal(pairs.size, 2);
    assert.equal(pairs.get(9), notes[2]);
    assert.equal(pairs.get(8), notes[1]);
    assert.equal(correctionPairs({ ...record, notes: notes.slice(0, 2) }).size, 0);
  }
  assert.deepEqual(correctionChanges(update, latest), [{ label: "Finding", before: "Footer clipped", after: "Margin clipped" }]);
  assert.deepEqual(correctionChanges(entry, update), [{ label: "Evidence", before: "Preview 1", after: "Preview 2" }]);
  assert.deepEqual(correctionChanges(entry, { ...entry, next: "Check margin" }).map(r => r.label), ["Next time"]);
  assert.deepEqual(correctionChanges(entry, { ...entry, author: "Renamed" }), []);
});

test("history never guesses at a hidden, mismatched, ambiguous or circular correction", () => {
  const invalid: WorkNote[][] = [
    [update], [entry], [entry, { ...update, supersedes: 4 }],
    [{ ...entry, actor: "b", author: update.author }, update],
    [entry, { ...update, record_id: 20 }], [{ ...entry, record_id: 18 }, update],
    [entry, { ...update, scope: "project" }], [{ ...entry, replaced: false }, update],
    [{ ...entry, supersedes: 8 }, update], [entry, { ...update, id: 4 }],
    [entry, { ...update, id: 8.5 }], [entry, { ...update, id: 2 ** 53 }],
    [entry, { ...update, supersedes: 8 }], [entry, entry, update], [entry, update, update],
    [entry, update, { ...latest, supersedes: entry.id }],
  ];
  for (const notes of invalid) assert.equal(correctionPairs({ ...record, notes }).size, 0);
  assert.equal(correctionPairs({ ...record, id: 20, notes: [entry, update] }).size, 0);
  assert.equal(correctionPairs(record).size, 0);
});

test("department corrections distinguish the lesson version, advice, evidence and outcome", () => {
  const source = { note_id: 1, task: "T2", seq: 28, version: 4, next: "Check page", evidence: "PDF" };
  const verified: WorkNote = { ...entry, scope: "department", trial: { source, outcome: "verified" } };
  const changed: WorkNote = { ...verified, trial: { source, outcome: "inconclusive" } };
  assert.deepEqual(correctionChanges(verified, changed), [{ label: "Outcome", before: "Verified", after: "Inconclusive" }]);
  const next = { ...source, note_id: 2, next: "Check row", evidence: "Screen" };
  const rows = correctionChanges(verified, { ...verified, trial: { source: next, outcome: "verified" } });
  assert.deepEqual(rows.map(r => r.label), ["Lesson", "Advice", "Source evidence"]);
  assert.match(rows[0].after, /Note #2/);
  const removed = correctionChanges(verified, { ...verified, trial: undefined });
  assert.equal(removed.length, 4);
  assert.ok(removed.every(row => row.after === ""));
});

function ticket(id: string, extra: Partial<WorkRecord> = {}): WorkRecord {
  return { id, version:1, state:"queued", department:"A", title:"Publish", acceptance:"Proof checked", writes:[], ...extra };
}
const original = ticket("T3",{state:"accepted",version:4,worker:"one",result:"Proof",evidence:"Checks passed"});
const old = ticket("T7",{department:"B",state:"cancelled",superseded_by:"T10",from:"T3",worker:"two",version:5});
const target = ticket("T10",{department:"B",from:"T3",worker:"three",supersedes:{id:"T7",version:2,revision:8}});

test("goal comparison requires two exact visible versions with the current head", () => {
  const saved={version:1,revision:1,objective:"First edition",constraints:[],criteria:[],decisions:[]};
  const current={...saved,version:3,revision:8,objective:"Third edition"};
  assert.deepEqual(goalPair([saved,current],1,3),{left:saved,right:current});
  for (const list of [undefined,[],[current],[saved],[saved,saved,current],[saved,current,current],
    [current,saved],[saved,current,{...current,version:4,revision:10}],[saved,{...current,revision:1}],
    [saved,{...current,objective:""}]]) {
    assert.equal(goalPair(list,1,3),undefined);
  }
  for(const n of [0,1.5,2,3,4,undefined]) assert.equal(goalPair([saved,current],n,3),undefined);
});

test("goal fields compare numbered entries and preserve the recorded wording", () => {
  const left={version:2,revision:5,objective:"For staff",constraints:["Keep credits","No loans"],
    criteria:["Printed","Signed"],decisions:["Digital"],reason:"For staff"};
  const right={...left,version:3,revision:8,objective:"For visitors",constraints:["Keep credits","No ads"],
    criteria:["Signed","Printed"],reason:"New readers"};
  const rows=compareGoals(left,right);
  assert.deepEqual(rows.filter(r=>r.changed).map(r=>r.label),["Objective","Hard constraints","Acceptance criteria","Reason for change"]);
  assert.equal(rows[0]?.wording?.right.filter(p=>p.changed).map(p=>p.value).join(""),"visitors");
  assert.equal(rows[1]?.right[1]?.rule?.other,undefined);
  assert.equal(rows[2]?.ruleLabel,"Criterion");
  assert.equal(rows[2]?.right[0]?.rule?.other,2);
  assert.equal(rows[3]?.changed,false);
  assert.equal(rows[4]?.right[0]?.value,"New readers");
  assert.equal(compareGoals(left,left).some(r=>r.changed),false);
});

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

test("review positions remain visible in changes-only even when only rule order changed", () => {
  const left = ["Cover", "Index", "Signatures"];
  const right = ["Index", "Cover", "Signatures"];
  const previous = ticket("T7",{constraints:left,writes:["src/a","src/b"],depends_on:["T1","T2"]});
  const current = ticket("T8",{constraints:right,writes:["src/b","src/a"],depends_on:["T2","T1"]});
  for (const kind of ["revision","pending","handoff"] as const) {
    const rows=compareWork({kind,previous,current,originalVersion:1},x=>x,x=>x);
    assert.deepEqual(rows.filter(row=>row.changed).map(row=>row.label),["Constraints"]);
    const pair=rows.find(row=>row.label==="Constraints")!;
    assert.deepEqual(pair.left.map(r=>r.value),left);
    assert.deepEqual(pair.right.map(r=>r.value),right);
    for (const values of [pair.left,pair.right]) {
      assert.deepEqual(values.map(r=>r.changed),[true,true,false]);
      assert.deepEqual(values.map(r=>r.rule?.position),[1,2,3]);
      assert.deepEqual(values.map(r=>r.rule?.other),[2,1,3]);
    }
  }
});

test("added and removed constraints keep exact text and their displayed numbers", () => {
  const same = "Check  layout\nincluding cover";
  function compare(left:string[],right:string[]) {
    return compareWork({kind:"revision",previous:ticket("T4",{constraints:left}),current:ticket("T6",{constraints:right}),
      originalVersion:2},x=>x,x=>x).find(row=>row.label==="Constraints")!;
  }
  assert.equal(compare([same],[same]).changed,false);
  assert.equal(compare([same],[]).changed,true);
  assert.equal(compare([],[same]).changed,true);
  const diff=compare([same,"Check index"],["Check photos",same,"Check Index"]);
  assert.deepEqual(diff.left.map(r=>r.rule?.other),[2,undefined]);
  assert.deepEqual(diff.right.map(r=>r.rule?.other),[undefined,1,undefined]);
  assert.equal(diff.left[0]?.value,same);
  assert.equal(diff.right[1]?.value,same);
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
