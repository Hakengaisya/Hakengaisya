import assert from "node:assert/strict";
import test from "node:test";
import { blockerTarget, currentBlocker, currentTodo, earlierPlanGoal, filterPlans, retiredPlans, trackWorkJump, currentPlan, describePlan, ownerPlan, validPlanMove, type Upcoming } from "../src/upcomingWork.ts";

function lateQueue(plans = true, tasks = false) {
  const calls: unknown[] = [];
  const doc = { activeElement:{}, querySelector:(): object | null => null };
  const card = { ownerDocument:doc, dataset:{focused:"true"},
    getBoundingClientRect:() => ({top:1350}), scrollIntoView:(opt:unknown) => calls.push(opt) };
  const panel = Object.assign(new EventTarget(), { dataset:{} as {workJump?:string}, scrollTop:0, contains:(el:unknown) => el === card,
    getBoundingClientRect:() => ({top:90,bottom:770}) });
  const jump = trackWorkJump(panel as unknown as HTMLElement,card as unknown as HTMLElement,{plans,tasks});
  return { panel,card,doc,jump,calls };
}

test("late plans bring the linked header back once without taking focus", () => {
  const {jump,calls} = lateQueue();
  jump.settle("plans");
  jump.settle("plans");
  assert.deepEqual(calls,[{block:"start"}]);
  const seen = lateQueue();
  seen.card.getBoundingClientRect = () => ({top:130});
  seen.jump.settle("plans");
  assert.deepEqual(seen.calls,[]);
  const clipped = lateQueue();
  clipped.card.getBoundingClientRect = () => ({top:757});
  clipped.jump.settle("plans");
  assert.equal(clipped.calls.length,1);
});

test("task waits and plans may arrive in either order and each settles once", () => {
  for (const first of ["plans","tasks"] as const) {
    const last = first === "plans" ? "tasks" : "plans";
    const {jump,panel,card,calls} = lateQueue(true,true);
    card.scrollIntoView = opt => { calls.push(opt); panel.scrollTop += 480; };
    assert.equal(panel.dataset.workJump,"");
    jump.settle(first);
    jump.settle(first);
    assert.equal(calls.length,1);
    assert.equal(panel.dataset.workJump,"");
    jump.settle(last);
    assert.equal(calls.length,2);
    assert.equal(panel.dataset.workJump,undefined);
    jump.settle(last);
    assert.equal(calls.length,2);

    const stopped = lateQueue(true,true);
    stopped.jump.settle(first);
    stopped.panel.dispatchEvent(new Event("wheel"));
    stopped.jump.settle(last);
    assert.equal(stopped.calls.length,1);
    assert.equal(stopped.panel.dataset.workJump,undefined);
  }
  const only = lateQueue(false,true);
  only.jump.settle("plans");
  assert.equal(only.calls.length,0);
  only.jump.settle("tasks");
  assert.equal(only.calls.length,1);
  assert.equal(only.panel.dataset.workJump,undefined);
});

test("a late plan list respects scrolling, changed focus, open forms and expired targets", () => {
  const changes: ((f: ReturnType<typeof lateQueue>) => void)[] = [
    f => { f.panel.scrollTop = 40; },
    f => { f.doc.activeElement = {}; },
    f => { f.doc.querySelector = () => ({}); },
    f => { f.panel.contains = () => false; },
    f => { f.card.dataset.focused = "false"; },
    f => f.jump.cancel(),
    ...["wheel","pointerdown","touchstart","keydown"].map(type =>
      (f: ReturnType<typeof lateQueue>) => f.panel.dispatchEvent(new Event(type))),
  ];
  for (const change of changes) {
    const f = lateQueue();
    change(f);
    f.jump.settle("plans");
    assert.equal(f.panel.dataset.workJump,undefined);
    assert.deepEqual(f.calls,[]);
  }
});

const draft = { title:"Layout", department:"D1", worker:"W", task:"T3", listening:true, reason:"matching_task" };
const held = { id:"T3", state:"review", version:3, department:"D1" };

test("plan filters match visible labels across fields while keeping source order and identity", () => {
  const first = {...draft, reference:"a".repeat(64), lead_held:false, owner_held:false,
    source_title:"Spring catalog",todo_title:"Print queue"};
  const second = {...first,reference:"b".repeat(64),source_title:"Summer catalog",reason:"ready"};
  const rows = [first,second,{...draft,title:"Spine",reason:"other",listening:false}];
  const labels = {team:() => "Editorial",name:() => "Alex",owner:true,
    target:(item:Upcoming) => blockerTarget("print",item,[held])};
  const hits = (query:string) => filterPlans(rows,"All",query,labels);
  assert.deepEqual(hits("  EDITORIAL alex  LaYouT  ").map(row => row.item),[first,second]);
  assert.deepEqual(hits("matching task T3").map(row => row.item),[first]);
  assert.deepEqual(hits("listening").map(row => row.item),[first,second]);
  assert.equal(hits("Ｓｐｒｉｎｇ queue")[0]?.reference,"aaaaaaaa");
  assert.equal(hits("bbbbbbbb")[0]?.action,second);
  assert.equal(hits("b".repeat(9)).length,0);
  assert.equal(hits("hidden").length,0);
  assert.deepEqual(filterPlans(rows,"Held","",labels).map(r => r.index),[0,2]);
  assert.deepEqual(filterPlans(rows,"Ready","summer",labels).map(r => r.index),[1]);
  assert.deepEqual(filterPlans(rows,"Ready","spring",labels),[]);
  assert.equal(filterPlans(rows,"All","queue",{...labels,owner:false}).length,0);
  assert.equal(filterPlans(rows,"All","aaaaaaaa",{...labels,owner:false}).length,0);
  assert.equal(filterPlans(rows,"All","T3",{...labels,target:()=>undefined}).length,0);
  assert.equal(filterPlans([first],"All","aaaaaaaa",labels).length,0);
  assert.equal(currentPlan(rows,second),true);
});

test("a Todo lookup must identify the current project, plan, board and valid destination", () => {
  const plan = {...draft,reason:"todo_pending",reference:"a".repeat(64),lead_held:false,owner_held:false,
    source_title:"Catalog",todo_title:"Print"};
  const target = {project:"home",reference:plan.reference,revision:3,room:"print-2",item:"rm_0123456789abc"};
  assert.equal(currentTodo(target,"home",plan,3),true);
  for (const change of [{reference:"other"},{project:"another"},{revision:4},{room:"home"},{room:"../print"},
    {room:""},{item:"rm_abc"},{item:"T5"},{item:"rm_0123456789abc."}]) {
    assert.equal(currentTodo({...target,...change},"home",plan,3),false);
  }
  for (const change of [{owner_held:true},{lead_held:true},{reason:"ready"},{reason:"source_changed"}]) {
    assert.equal(currentTodo(target,"home",{...plan,...change},3),false);
  }
});

test("owner confirmation requires the same visible version and both hold states", () => {
  const row = {...draft, reference:"a".repeat(64), lead_held:true,owner_held:false,source_title:"Export",todo_title:"Todo"};
  const other = {...row,reference:"b".repeat(64)};
  assert.equal(ownerPlan(draft),false);
  assert.equal(ownerPlan({...row, reference:"invalid"}),false);
  assert.equal(currentPlan([row,other],row),true);
  assert.equal(currentPlan([other],row),false);
  assert.equal(currentPlan([row,row],row),false);
  for (const change of [{department:"D3"},{title:"Reprint"},{worker:"V"},{owner_held:true},{lead_held:false},
    {source_title:"New plan"},{todo_title:"Other"}]) {
    assert.equal(currentPlan([{...row,...change}],row),false);
  }
  assert.equal(describePlan({...row,reason:"owner_held"}).label,"Paused by owner");
});

test("changing a planned employee requires a current choice and exact board", () => {
  const row = {...draft,reference:"a".repeat(64),owner_held:true,lead_held:true,source_title:"Copy",todo_title:"Todo"};
  const worker = {id:"V",label:"Robin · abcd12"};
  const choice = {revision:8,worker};
  assert.equal(validPlanMove(row,choice,8,[worker]),true);
  assert.equal(validPlanMove(row,{revision:8},8,[worker]),false);
  assert.equal(validPlanMove(row,choice,9,[worker]),false);
  assert.equal(validPlanMove(row,choice,8,[worker,worker]),false);
  assert.equal(validPlanMove({...row,worker:"V"},choice,8,[worker]),false);
  for (const delta of [{id:"V2"},{label:"Robin"},{blocked:"Busy"},{blocked:"Offline"}]) {
    assert.equal(validPlanMove(row,choice,8,[{...worker,...delta}]),false);
  }
});

test("only earlier saved goals show version drift and invalidate a stale owner action", () => {
  const plan = {...draft,reason:"scope_changed",reference:"b".repeat(64),owner_held:false,lead_held:false,
    source_title:"Index",todo_title:"Printing"};
  const earlier = {...plan,goal_version:1,current_goal:3};
  const paused = {...earlier,reason:"owner_held",owner_held:true};
  assert.equal(describePlan(plan).label,"Scope changed");
  assert.equal(describePlan(earlier).label,"Earlier goal");
  assert.equal(describePlan(paused).label,"Paused by owner");
  assert.equal(earlierPlanGoal(paused),"Saved goal v1 · Current v3");
  assert.equal(currentPlan([earlier],plan),false);
  assert.equal(currentPlan([{...earlier,current_goal:4}],earlier),false);
  assert.equal(currentPlan([paused],paused),true);
  const worker={id:"A",label:"Alex"};
  assert.equal(validPlanMove(earlier,{revision:3,worker},3,[worker]),false);
  const context={owner:true,name:()=>"Morgan",team:()=>"Print",target:()=>undefined};
  assert.equal(filterPlans([earlier,paused,plan],"Held","saved v1",context).length,2);
  for(const value of [undefined,0,-1,1.5,3,4,Number.MAX_SAFE_INTEGER+1]){
    assert.equal(earlierPlanGoal({...earlier,goal_version:value}),"");
  }
  for(const value of [undefined,0,-1,1,2.5,Number.MAX_SAFE_INTEGER+1]){
    assert.equal(earlierPlanGoal({...earlier,current_goal:value}),"");
  }
});

test("plan tasks retain exact blocker and replacement links without accepting malformed IDs",()=>{
  for (const id of ["T1a","T123z"]) {
    const original={...held,id,department:"D1a"};
    const input={...draft,task:id,department:"D1a",reason:"input_pending"};
    const link=blockerTarget("print",input,[original]);
    assert.deepEqual(link,{room:"print",...original});
    assert.ok(link);
    assert.equal(currentBlocker("other",link,[original]),false);
    assert.equal(blockerTarget("print",input,[{...original,dispute:"X1"}]),undefined);
    assert.equal(currentBlocker("print",link,[{...original,dispute:"X1"}]),false);
    assert.equal(currentBlocker("print",link,[{...original,version:original.version+1}]),false);
    const old={...original,state:"cancelled",superseded_by:"T456"};
    const next={...original,id:"T456",state:"queued",supersedes:{id}};
    const retired={...input,reason:"input_retired"};
    assert.deepEqual(retiredPlans("print",retired,[old,next])[0]?.links.map(i=>i.target.id),[id,"T456"]);
    assert.deepEqual(retiredPlans("print",retired,[{...old,dispute:"X1"},next]),[]);
    assert.deepEqual(retiredPlans("print",retired,[old,{...next,department:"D1b"}]),[]);
  }
  for(const id of ["T0a","T01a","T1A","T1aa","T1a3","T1a/","D1a","T1a "]) {
    const row={...draft,task:id,reason:"input_pending"};
    assert.equal(blockerTarget("print",row,[{...held,id}]),undefined);
    assert.deepEqual(retiredPlans("print",{...row,reason:"input_retired"},[{...held,id,state:"cancelled"}]),[]);
  }
});

test("an upcoming hold opens only an eligible task in the current channel", () => {
  const link = blockerTarget("print",draft,[held]);
  assert.deepEqual(link,{room:"print", ...held});
  assert.ok(link);
  assert.equal(currentBlocker("print",link,[held]),true);
  assert.equal(currentBlocker("other",link,[held]),false);
  assert.equal(currentBlocker("print",link,[held,held]),false);
  for (const change of [{version:4},{state:"accepted"},{department:"D2"},{id:"T7"}]) {
    assert.equal(currentBlocker("print",link,[{...held,...change}]),false);
  }
  assert.equal(blockerTarget("print",draft,[]),undefined);
  assert.equal(blockerTarget("print",draft,[held,held]),undefined);
  for (const change of [{id:"D1"},{version:0},{state:"cancelled"},{state:"accepted"},{department:"D2"}]) {
    assert.equal(blockerTarget("print",draft,[{...held,...change}]),undefined);
  }
  for (const reason of ["todo_pending","ready","unknown","planner_busy","queued"]) {
    assert.equal(blockerTarget("print",{...draft,reason},[held]),undefined);
  }
  for (const [reason,state] of [["queued","queued"],["planner_busy","working"],["write_conflict","stopping"]]) {
    const job = {...held,department:"D2",state};
    assert.deepEqual(blockerTarget("print",{...draft,reason},[job]),{room:"print",...job});
  }
});

const plan = { title:"Review proof", worker:"W", department:"D1", listening:true, reason:"ready" };
test("a prepared prerequisite opens only its active input in the same department", () => {
  const dependent = {...draft, reason:"input_pending"};
  assert.equal(describePlan(dependent).label, "Waiting for input");
  assert.equal(describePlan(dependent).ready, false);
  for (const state of ["queued","assigned","working","review"]) {
    assert.equal(blockerTarget("print",dependent,[{...held,state}])?.id,"T3");
  }
  assert.equal(blockerTarget("print",dependent,[{...held,department:"D2"}]),undefined);
  for (const state of ["accepted","cancelled","stopping"]) {
    assert.equal(blockerTarget("print",dependent,[{...held,state}]),undefined);
  }
  const retired = {...dependent,reason:"input_retired"};
  assert.equal(blockerTarget("print",retired,[held]),undefined);
  assert.equal(describePlan(retired).label,"Input unavailable");
});

test("a retired plan offers only verified original, successor and stopping links", () => {
  const row = {...draft,reason:"input_retired"};
  const old = {...held,state:"cancelled",superseded_by:"T9"};
  const middle = {...held,id:"T9",state:"cancelled",supersedes:{id:"T3"},superseded_by:"T13"};
  const next = {...held,id:"T13",supersedes:{id:"T9"}};
  const jobs = [old,middle,next];
  const report = retiredPlans("print",row,jobs)[0]!;
  assert.deepEqual(report.links.map(link => [link.label,link.target.id]),[["Cancelled","T3"],["Replacement","T13"]]);
  const selection = report.links[1]!.target;
  assert.equal(currentBlocker("print",selection,jobs),true);
  assert.equal(currentBlocker("elsewhere",selection,jobs),false);
  assert.equal(currentBlocker("print",selection,[old,next]),false);
  assert.equal(currentBlocker("print",selection,[old,middle,{...next,version:4}]),false);
  const stopped = {...next,state:"stopping"};
  assert.equal(currentBlocker("print",selection,[old,middle,stopped]),false);
  assert.deepEqual(retiredPlans("print",row,[old,middle,stopped])[0]?.links.map(l=>l.label),["Cancelled","Stopping"]);
  assert.equal(retiredPlans("print",row,[{...old,state:"stopping"}])[0]?.links[0]?.label,"Stopping");
  assert.equal(retiredPlans("print",row,[{...old,superseded_by:undefined}])[0]?.links.length,1);
  assert.equal(retiredPlans("print",row,[old,middle,{...next,state:"accepted",result:"ok"}])[0]?.links.length,2);
  for (const invalid of [
    [held], [old], [old,middle], [old,old,middle,next], [old,middle,next,next],
    [old,middle,{...next,dispute:"X1"}], [old,middle,{...next,state:"accepted"}],
    [old,middle,{...next,version:0}], [old,middle,{...next,supersedes:{id:"T7"}}],
    [old,{...middle,department:"other"},next], [{...old,dispute:"X1"},middle,next],
    [{...old,supersedes:{id:"T9"}},{...middle,superseded_by:"T3"}],
  ]) assert.deepEqual(retiredPlans("print",row,invalid),[]);
  const labels = {owner:false,team:()=>"Production",name:()=>"Morgan",target:()=>undefined,retired:()=>[report]};
  assert.equal(filterPlans([row],"Held","Replacement T13",labels).length,1);
  assert.equal(filterPlans([row],"Held","T9",labels).length,0);
});

test("retired input links remain visible and searchable alongside other waits", () => {
  const row = {...draft, reason:"owner_held", goal_version:1,current_goal:2,
    retired_input_ids:["T3","T7","T3","T9","T11","T15","T17"]};
  const jobs = [
    {...held,state:"cancelled",superseded_by:"T6"},
    {...held,id:"T6",state:"assigned",supersedes:{id:"T3"}},
    {...held,id:"T7",state:"stopping"},
    {...held,id:"T9",state:"cancelled",dispute:"D2"},
    {...held,id:"T11",state:"cancelled",department:"D2"},
    {...held,id:"T15",state:"review"},
  ];
  const labels = {owner:true,team:()=>"Production",name:()=>"Morgan",target:()=>undefined,
    retired:(item:Upcoming)=>retiredPlans("print",item,jobs)};
  const result = filterPlans([row],"Held","owner v1 T3 replacement T6 stopping T7",labels)[0]!;
  assert.equal(result.label,"Paused by owner");
  assert.match(result.hint,/owner/);
  assert.equal(result.goal,"Saved goal v1 · Current v2");
  assert.deepEqual(result.retired.map(r=>r.links.map(l=>l.target.id)),[["T3","T6"],["T7"]]);
  for (const query of ["T9","T11","T15","T17"]) assert.equal(filterPlans([row],"Held",query,labels).length,0);
  for (const reason of ["plan_held","scope_changed","queued","input_retired"]) {
    assert.equal(retiredPlans("print",{...row,reason},jobs).length,2);
  }
  for (const reason of ["planner_access","channel_held","ready"]) {
    assert.deepEqual(retiredPlans("print",{...row,reason},jobs),[]);
  }
  const target = result.retired[1]!.links[0]!.target;
  assert.equal(currentBlocker("print",target,jobs),true);
  assert.equal(currentBlocker("print",target,jobs.map(j=>j.id==="T7"?{...j,state:"cancelled"}:j)),false);
});

test("incoming briefs separate readiness from listening and start authority", () => {
  assert.equal(describePlan({...plan,listening:false}).ready,true);
  assert.match(describePlan(plan).hint,/must still start/);
  for (const reason of ["worker_busy","worker_missing_execute","planner_offline","source_changed","queued","write_conflict","new_reason"]) {
    const description = describePlan({...plan,reason});
    assert.equal(description.ready,false);
    assert.ok(description.hint);
  }
  const paused = {...plan,reason:"plan_held"};
  assert.equal(describePlan(paused).label,"Paused by lead");
  assert.equal(describePlan(paused).ready,false);
  assert.equal(blockerTarget("print",{...paused,task:held.id},[held]),undefined);
  const invalid = describePlan({...plan,reason:"brief_text_invalid"});
  assert.equal(invalid.ready,false);
  assert.equal(invalid.label,"Brief needs editing");
  assert.match(invalid.hint,/Withdraw/);
  const match = describePlan({...plan,reason:"matching_task",task:"T3"});
  assert.equal(match.ready,false);
  assert.equal(match.label,"Matching task open");
  assert.match(match.hint,/Other ready briefs/);
  const full = describePlan({...plan,reason:"todo_full"});
  assert.equal(full.label,"Todo list full");
  assert.equal(full.ready,false);
  assert.match(full.hint,/another list/);
  const pending = describePlan({...plan,reason:"todo_pending"});
  assert.equal(pending.ready,false);
  assert.match(pending.hint,/Other ready lists/);
  assert.equal(describePlan({...plan,reason:"worker_missing_execute"}).label,"Execution role required");
});
