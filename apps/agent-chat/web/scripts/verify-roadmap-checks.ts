import assert from "node:assert/strict";
import test from "node:test";
import { changeImpact, latestReplacement, validGoalImpact, validImpact } from "../src/changeImpact.ts";
import { deliverySteps, itemProgress, parseChecks, toggleCheck } from "../src/roadmapChecks.ts";
import type { RoadmapItem } from "../src/types/domain.ts";

test("goal impact rejects stale boards, unknown goals and invalid plan data", () => {
  const row={goal:2,title:"Front cover",department:"D2",lead_held:true,owner_held:true};
  const report={room:"print",goal:2,revision:7,plans:[row,{...row,goal:1}]};
  assert.equal(validGoalImpact(report,"print",2,7),true);
  for(const patch of [{goal:1},{room:"other"},{revision:6}])
    assert.equal(validGoalImpact({...report,...patch},"print",2,7),false);
  for(const patch of [{goal:3},{goal:0},{goal:1.5},{title:""},{department:""}])
    assert.equal(validGoalImpact({...report,plans:[{...row,...patch}]},"print",2,7),false);
});

test("a planned task can be the direct or indirect source of a pending change",()=>{
  const target={room:"print",task:"T12a",version:1,department:"D9b",revision:15};
  const plan={title:"Proof",worker:"A",depth:1,via:target.task};
  const report={...target,plans:[plan,{...plan,depth:2,via:"T12z"}]};
  assert.equal(validImpact(report,target),true);
  for(const via of ["T12aa","T00a","T12A","T12-a","T12b.","T12a"])
    assert.equal(validImpact({...target,plans:[{...plan,depth:2,via}]},target),false);
  assert.equal(validImpact(report,{...target,version:2}),false);
});

test("upcoming impact belongs to one exact task version and rejects broken routes", () => {
  const target={room:"print",task:"T4",version:2,department:"D1",revision:7};
  const plan={title:"Proof",worker:"A",depth:1,via:"T4"};
  const report={...target,plans:[plan,{...plan,depth:2,via:"T7",lead_held:true}]};
  assert.equal(validImpact(report,target),true);
  assert.equal(validImpact({...report,plans:[]},target),true);
  for(const patch of [{task:"T5"},{version:1},{room:"other"},{revision:8},{department:"D2"}]){
    assert.equal(validImpact({...report,...patch},target),false);
  }
  for(const patch of [{worker:""},{title:""},{depth:0},{depth:2},{via:"T3"},{via:"T0",depth:2}]){
    assert.equal(validImpact({...target,plans:[{...plan,...patch}]},target),false);
  }
});

test("delivery drafts keep hierarchy, duplicates and source lines separate from fenced examples", () => {
  const item = { status:"pending",details:"Private discussion\r\n[ ] Print\r\n  - [ ] Index\r\n  [x] Done\n~~~\n[ ] Sample\n~~~\n[X] Closed\n  [ ] Child\n[ ] Online\n\t[ ] Index\n\t[ ] Publish" } as RoadmapItem;
  const steps = deliverySteps(item);
  assert.deepEqual(steps.map(t=>[t.line,t.title,t.parents,t.repeated]),[
    [3,"Index",["Print"],true],[11,"Index",["Online"],true],[12,"Publish",["Online"],false],
  ]);
  assert.equal(deliverySteps({...item,details:"[ ] "+"x".repeat(201)})[0].shortened,true);
  for (const restrict of [{status:"done"},{status:"in_progress"},{delivery_check:"Already routed"},
    {message_source:{}},{source:{}},{tasks:[{round:0}]},{routes:[{round:0}]}]) {
    assert.deepEqual(deliverySteps({...item,...restrict} as RoadmapItem),[]);
  }
});

test("indented examples are not counted, drafted or changed when toggling the real child", () => {
  for (const details of [
    "- [ ] Story\r\n    ```text\r\n    [ ] Example\r\n    ```\r\n  - [ ] Real leaf",
    "- [ ] Story\n\t~~~text\n\t[ ] Example\n\t~~~~\n\t[ ] Real leaf",
    "- [ ] Story\n    ````\n    ```\n    ~~~~\n    ```` text\n    [ ] Example\n    ````\n    [ ] Real leaf",
    "- [ ] Story\n```\n    ```\n    [ ] Example\n```\n  [ ] Real leaf",
  ]) {
    const { parts, total } = parseChecks(details);
    assert.equal(total, 2);
    const child = parts.at(-1)!;
    assert.equal(child.type, "check");
    assert.equal(toggleCheck(details, child), details.replace("[ ] Real leaf", "[x] Real leaf"));
    assert.deepEqual(deliverySteps({ status: "pending", details } as RoadmapItem), [
      { title: "Real leaf", line: details.split("\n").length, parents: ["Story"], repeated: false, shortened: false },
    ]);
  }
});

test("dependency impact covers queued work once at the nearest depth", () => {
  const task = (id: string, depends_on: string[], state = "queued") => ({ id, state, version: 1, title: id, depends_on });
  const tasks = [
    task("A", [], "working"), task("B", ["A"]), task("C", ["B", "D"]), task("D", ["A"]),
    task("unused", ["A"], "cancelled"), task("finished", ["A"], "accepted"),
    { ...task("switch", [], "stopping"), replacement: { depends_on: ["C"] } },
    task("independent", [], "working"),
  ];
  assert.deepEqual(changeImpact(tasks, "A").map(r => [r.job.id, r.depth, r.via]),
    [["B", 1, "A"], ["D", 1, "A"], ["C", 2, "B"], ["switch", 3, "C"]]);
  const old = { ...task("retired", [], "cancelled"), superseded_by: "later" };
  const later = { ...task("later", [], "cancelled"), superseded_by: "A" };
  assert.equal(latestReplacement([...tasks, old, later], "retired")?.id, "A");
  assert.equal(latestReplacement([old, { ...later, superseded_by: "retired" }], "retired"), undefined);
  assert.equal(latestReplacement([old], "retired"), undefined);
});

test("checkboxes preserve prose, duplicate lines, indentation, links and verbatim samples", () => {
  const source =
    "## Setup\r\n[X] Export\r\n  - [ ] Verify\r\n  - [ ] Verify\r\n1. [x] Check\r\n\n```text\n[ ] Example\n```\n~~~\n[x] Sample\n~~~\n[link](https://example.org)";
  const { parts, done, total } = parseChecks(source);
  assert.equal(done, 2);
  assert.equal(total, 4);
  const entry = parts[3];
  assert.equal(entry.type, "check");
  assert.equal(entry.depth, 1);
  assert.equal(toggleCheck(source, entry), source.replace("[ ] Verify\r\n1.", "[x] Verify\r\n1."));
  assert.equal(parseChecks("[X]  \n\nplain [x] words\n[x]linked").total, 0);
});

test("task progress belongs to visible current tasks and stays separate from detail checks", () => {
  const item = {
    details: "[ ] Open\n[x] Closed",
    rework_count: 1,
    tasks: [
      { state: "accepted", round: 0 },
      { state: "cancelled", round: 1 },
      { state: "working", round: 1 },
      { state: "accepted", round: 1 },
      { state: "review", round: 1 },
    ],
  } as RoadmapItem;
  const progress = itemProgress(item);
  assert.equal(progress.total, 3);
  assert.equal(progress.done, 1);
  assert.equal(progress.partial, true);
  assert.equal(progress.checks.total, 2);
  assert.equal(itemProgress({ ...item, tasks: [] }).total, 2);
});
