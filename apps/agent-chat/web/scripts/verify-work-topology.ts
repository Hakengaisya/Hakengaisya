import test from "node:test";
import assert from "node:assert/strict";
import { accountForOtherChannels, ahead, deliveryMatches, listenerState, dependencies, earlierGoal, followUpIntent, handoffTeams, jobKey, matchesAssignment, matchesSeats, pendingFollowUp, plansByEmployee, queuedIntent, releaseIntent, reportingLine, reservationLabel, revisionIntent, seatIntent, sourceLinks, staffCapacity, staffIntent, staffLabels, summarize, upcomingRows, waitLinks, wakeReceipt, type Project, type Seat, type Task } from "../src/workTopology.ts";

function seat(room: string, extra: Partial<Seat> = {}): Seat {
  return { room, member_id: room + "-member", status: "online", listener_active: true,
    can_execute: true, muted: false, chat_only: false, ...extra };
}
function task(id: string, extra: Partial<Task> = {}): Task {
  return { id, state:"queued", department:"D1", title:"Work", version:1, depends_on:[],
    worker:"", reviewer:"", from:"", ...extra };
}
function room(slug: string, ...tasks: Task[]): Project {
  return { room:slug, title:slug, director:"", departments:[], held:false, tasks };
}
function inspect(rooms: Project[], seats = rooms.map(r => seat(r.room))) {
  return summarize({ server_id:"home", rooms, people:[{id:"one",name:"Person",seats}] },
    w => w.reason === "worker_idle");
}

test("people keep planned work separate from live assignments across projects", () => {
  const a = room("layout");
  const b = room("proof", task("T1",{state:"working",worker:"proof-member"}));
  const brief = {title:"Publication", department:"D1", worker:"layout-member", reason:"ready", listening:true};
  a.upcoming = [brief,{...brief,reason:"input_pending",task:"T5"},{...brief,worker:"retired"}];
  const all = inspect([a,b]);
  const rows = plansByEmployee([a,b],all).get("one")!;
  assert.equal(rows.length,2);
  assert.equal(rows[0].reservedElsewhere,true);
  assert.equal(reservationLabel(all.people[0],rows),"Reserved in another channel");
  assert.equal(rows[1].item.task,"T5");
  assert.equal(all.people[0].execution.length,1);
  assert.equal(all.people[0].state,"working");
  assert.equal(plansByEmployee([b],all).size,0);
  const selected = inspect([a]);
  accountForOtherChannels(selected,all);
  assert.equal(plansByEmployee([a],selected).get("one")?.[0].reservedElsewhere,true);
  assert.equal(reservationLabel(selected.people[0],plansByEmployee([a],selected).get("one")),"Reserved outside this view");
  a.upcoming = [];
  assert.equal(plansByEmployee([a],selected).size,0);
  assert.equal(reservationLabel(selected.people[0]),"Reserved outside this view");
  const fresh = inspect([a]);
  accountForOtherChannels(fresh,inspect([a,room("proof")]));
  assert.equal(reservationLabel(fresh.people[0]),"");
  assert.equal(fresh.people[0].state,"idle");
});

test("upcoming work uses local seats and departments without reserving an employee", () => {
  const a = room("catalog");
  const b = room("proofs");
  const worker = "local";
  const team = { id:"D2", name:"Cover", lead:"lead", staff:[worker], parent:"", capacity:1 };
  a.departments = [team];
  b.departments = [{...team, name:"Copy"}];
  const plan = { title:"Prepare", worker, department:"D2", reason:"ready", listening:false };
  a.upcoming = [plan];
  b.upcoming = [{...plan, reason:"todo_pending", listening:true}];
  const model = summarize({server_id:"home", rooms:[a,b], people:[
    {id:"one",name:"Rory",seats:[seat(a.room,{member_id:worker})]},
    {id:"two",name:"Jo",seats:[seat(b.room,{member_id:worker})]},
  ]}, () => false);
  assert.deepEqual(upcomingRows(a,model),[{item:plan, team:"Cover", worker:"Rory", ready:true, reservedElsewhere:false}]);
  assert.deepEqual(upcomingRows(b,model),[{item:b.upcoming[0], team:"Copy", worker:"Jo", ready:false, reservedElsewhere:false}]);
  assert.equal(model.jobs.length,0);
  assert.equal(staffCapacity(a,team,model).reserved,0);
  assert.equal(staffCapacity(a,team,model).available,1);
  const byPerson = plansByEmployee([a,b],model);
  assert.equal(byPerson.get("one")?.length,1);
  assert.equal(byPerson.get("one")?.[0].project,a);
  assert.equal(byPerson.get("two")?.[0].project,b);
  assert.equal(byPerson.get("two")?.[0].ready,false);
  assert.equal(plansByEmployee([b],model).has("one"),false);
  assert.deepEqual(upcomingRows(room("private"),model),[]);
  assert.deepEqual(upcomingRows({...a,upcoming:undefined},model),[]);
});

test("a channel-ready brief keeps a separate cross-channel reservation warning", () => {
  const a = room("catalog");
  const b = room("proofs",task("T1",{worker:"proofs-member",state:"working"}));
  a.upcoming = [{title:"Prepare",worker:"catalog-member",department:"D2",reason:"ready",listening:false}];
  const visible = inspect([a,b]);
  const current = inspect([a]);
  assert.equal(upcomingRows(a,current)[0].reservedElsewhere,false);
  assert.equal(upcomingRows(a,visible)[0].reservedElsewhere,true);
  accountForOtherChannels(current,visible);
  const [brief] = upcomingRows(a,current);
  assert.equal(brief.ready,true);
  assert.equal(brief.reservedElsewhere,true);
  assert.equal(current.jobs.length,0);
});

test("wake evidence is local to the seat and disappears on read", () => {
  const make = (state: string,seq=7,read=5) => seat("dev",{delivery:{read,delivered:6,listener_started:true,auto_wake:true,wake:{seq,state}}});
  const other = seat("other");
  for (const state of ["unattempted","running","interrupted","failed","finished"]) {
    const current = make(state);
    assert.equal(wakeReceipt(current)?.seq,7);
    const linked = (visible_seq:number) => wakeReceipt(seat("dev",{delivery:{...current.delivery!,wake:{state,seq:7,visible_seq}}}))?.link;
    assert.equal(linked(3),3);
    assert.equal(linked(7),7);
    assert.equal(linked(0),undefined);
    assert.equal(linked(9),undefined);
    assert.equal(deliveryMatches([current,other],"","wake"),true);
    assert.equal(deliveryMatches([current,other],"other","wake"),false);
    assert.equal(deliveryMatches([current],"dev","check"),!["unattempted","running"].includes(state));
    assert.equal(wakeReceipt(make(state,7,7)),undefined);
    assert.equal(wakeReceipt({...current,muted:true}),undefined);
    assert.equal(wakeReceipt({...current,status:"offline"}),undefined);
  }
  for (const invalid of [make("other"),make("failed",1.5,0),make("failed",9,-1),make("failed",Number.MAX_SAFE_INTEGER+1)])
    assert.equal(wakeReceipt(invalid),undefined);
  assert.equal(wakeReceipt(other),undefined);
});

test("delivery positions are independent of a listener, an active turn and another channel", () => {
  const delivery = {read:3,delivered:9,auto_wake:false,listener_started:true};
  const first = seat("a",{delivery,listener_active:false});
  const second = seat("b",{delivery:{...delivery,read:9}});
  assert.equal(ahead(first),true);
  assert.equal(ahead(second),false);
  assert.equal(ahead(seat("a")),false);
  assert.equal(ahead({...first,delivery:{...delivery,read:-1}}),false);
  assert.equal(listenerState(first),"Wait ended");
  assert.equal(listenerState(second),"Listening");
  assert.equal(listenerState({...first,status:"thinking"}),"In a turn");
  assert.equal(listenerState({...first,muted:true}),"Muted");
  assert.equal(listenerState({...first,status:"offline"}),"Offline");
  assert.equal(deliveryMatches([first,second],"b","gap"),false);
  assert.equal(deliveryMatches([first,second],"a","gap"),true);
  assert.equal(deliveryMatches([first,second],"","listening"),true);
  assert.equal(deliveryMatches([first,second],"a","listening"),false);
  assert.equal(deliveryMatches([{...first,status:"working"}],"","no_wait"),false);
});

test("same ticket number in two channels keeps reviews separate from execution", () => {
  const one = room("alpha",task("T1",{state:"review",worker:"alpha-member"}));
  const two = room("beta",task("T1",{state:"working",worker:"beta-member"}));
  const { people, jobs } = inspect([one,two]);
  assert.equal(people[0].state,"working");
  assert.equal(jobKey(people[0].submitted[0]),"alpha/T1");
  assert.equal(jobKey(people[0].execution[0]),"beta/T1");
  assert.equal(jobs.length,2);
  assert.equal(inspect([one]).people[0].state,"idle");
});

test("a task source is independent from notices, questions and a private checklist", () => {
  const checklist = {room:"todo-list",item:"rm_example1"};
  const j = task("T1",{message_seq:9,message_changed:true,checklist});
  assert.deepEqual(sourceLinks(j),{message:{seq:9,changed:true},checklist});
  assert.deepEqual(waitLinks(j),{});
  assert.equal(sourceLinks({...j,checklist:undefined}).message?.seq,9);
  for (const message_seq of [undefined,0,-2,1.5,Number.MAX_SAFE_INTEGER+1]) {
    assert.deepEqual(sourceLinks({...j,message_seq}),{message:undefined,checklist});
  }
  for (const bad of [{room:""}, {room:"other/room"}, {item:""}, {item:"not-an-item"}])
    assert.equal(sourceLinks({...j,checklist:{...checklist,...bad}}).checklist,undefined);
});

test("live room questions and task notices use distinct verified sequence numbers", () => {
  const wait = {for:"submit",reason:"question_wait",next:"Inspect",notice:"read" as const,notice_seq:11,question_seq:19};
  const job = task("T1",{state:"working",wait});
  assert.deepEqual(waitLinks(job),{question:19,notice:11});
  assert.deepEqual(waitLinks({...job,state:"accepted"}),{});
  assert.deepEqual(waitLinks({...job,state:"cancelled"}),{});
  assert.equal(waitLinks({...job,state:"stopping"}).question,undefined);
  assert.equal(waitLinks({...job,wait:{...wait,reason:"read"}}).question,undefined);
  assert.equal(waitLinks({...job,wait:{...wait,notice:undefined}}).notice,undefined);
  for (const n of [0,-1,2.5,Number.MAX_SAFE_INTEGER+1,undefined]) {
    const result = waitLinks({...job,wait:{...wait,question_seq:n,notice_seq:n}});
    assert.ok(!result.question && !result.notice);
  }
});

test("an earlier goal flags open work in its own channel without blocking execution", () => {
  const active = task("T1",{worker:"a-member",state:"working",goal_version:1,can_revise:true});
  const project = {...room("a",active),goal_version:2};
  const other = {...room("b",active),goal_version:1};
  assert.equal(earlierGoal(project,active),true);
  assert.equal(earlierGoal(other,active),false);
  assert.equal(inspect([project]).jobs[0].blocked,false);
  assert.equal(earlierGoal(project,{...active,state:"stopping",next_goal_version:2}),true);
  for (const state of ["accepted","cancelled"] as const)
    assert.equal(earlierGoal(project,{...active,state}),false);
  for (const goal_version of [0,-1,1.5,2,3,undefined])
    assert.equal(earlierGoal(project,{...active,goal_version}),false);
  for (const goal_version of [0,1.5,Number.MAX_SAFE_INTEGER+1,undefined])
    assert.equal(earlierGoal({...project,goal_version},active),false);
  const intent = revisionIntent(true,"home",project,active);
  assert.ok(intent);
  assert.equal(matchesAssignment(intent,"home","a",active,2),true);
  assert.equal(matchesAssignment(intent,"home","a",active,3),false);
  assert.equal(matchesAssignment(intent,"home","a",{...active,goal_version:2},2),false);
});

test("assignment opens for a ready queue entry and becomes stale on a claim, hold or goal change", () => {
  const queued = task("T1",{can_assign:true,goal_version:2});
  const p = {...room("a",queued),goal_version:3};
  const pick = queuedIntent("home",p,queued);
  assert.ok(pick);
  assert.equal(pick.op,"assign");
  assert.equal(pick.worker,"");
  assert.equal(matchesAssignment(pick,"home","a",queued,3),true);
  assert.equal(matchesAssignment(pick,"home","a",queued,4),false);
  assert.equal(matchesAssignment(pick,"home","b",queued,3),false);
  assert.equal(queuedIntent("home",{...p,held:true},queued),undefined);
  assert.equal(queuedIntent("home",p,{...queued,can_assign:undefined}),undefined);
  for (const change of [{worker:"claimed"},{state:"assigned" as const},{waiting_for:["T2"]},
      {blocked_by:"T3"},{duplicate_of:"T4"}]) {
    const updated = {...queued,...change};
    assert.equal(queuedIntent("home",p,updated),undefined);
    assert.equal(matchesAssignment(pick,"home","a",updated,3),false);
  }
  assert.equal(queuedIntent("home",p,{...queued,retired_inputs:[{id:"T3",reason:"missing"}]}),undefined);
  assert.equal(matchesAssignment(pick,"home","a",{...queued,dispute:"contest"},3),false);
  assert.equal(revisionIntent(true,"home",p,{...queued,can_revise:true}),undefined);
});

test("a follow-up reuses only the live target and keeps pending references separate", () => {
  const follow_up = {can_send:true,count:2,oldest_seq:9};
  const active = task("T1",{worker:"a-member",state:"working",goal_version:1,follow_up});
  const p = {...room("a",active),goal_version:3};
  const ask = followUpIntent("home",p,active);
  assert.ok(ask);
  assert.equal(ask.op,"follow_up");
  assert.equal(ask.goal,1);
  assert.equal(revisionIntent(true,"home",p,active),undefined);
  assert.equal(matchesAssignment(ask,"home","a",active,3),true);
  assert.equal(matchesAssignment(ask,"home","a",active,4),false);
  assert.equal(matchesAssignment(ask,"home","a",{...active,worker:"other"},3),false);
  assert.equal(followUpIntent("home",{...p,held:true},active),undefined);
  assert.equal(followUpIntent("home",p,{...active,follow_up:undefined}),undefined);
  const paused = {...active,follow_up:{...follow_up,can_send:false}};
  assert.equal(followUpIntent("home",p,paused),undefined);
  assert.deepEqual(pendingFollowUp(paused),{seq:9,count:2});
  for (const state of ["queued","stopping","review","cancelled","accepted"] as const) {
    assert.equal(followUpIntent("home",p,{...active,state}),undefined);
    assert.equal(pendingFollowUp({...active,state}),undefined);
  }
  for (const value of [-1,0,0.5,Number.MAX_SAFE_INTEGER+1]) {
    assert.equal(pendingFollowUp({...active,follow_up:{...follow_up,count:value}}),undefined);
    assert.equal(pendingFollowUp({...active,follow_up:{...follow_up,oldest_seq:value}}),undefined);
  }
});

test("a revision draft targets the original live assignment in its own channel", () => {
  const active = task("T1",{worker:"a-member",state:"working",can_revise:true});
  const p = room("a",active);
  const intent = revisionIntent(true,"home",p,active);
  assert.ok(intent);
  assert.equal(matchesAssignment(intent,"home","a",active),true);
  assert.equal(matchesAssignment(intent,"other","a",active),false);
  assert.equal(matchesAssignment(intent,"home","b",active),false);
  assert.equal(matchesAssignment(intent,"home","a"),false);
  for (const stale of [{id:"T2"},{worker:"other"},{department:"D2"},{version:2},{state:"stopping"},{dispute:"contest"}])
    assert.equal(matchesAssignment(intent,"home","a",{...active,...stale}),false);
  assert.equal(revisionIntent(false,"home",p,active),undefined);
  assert.equal(revisionIntent(true,"home",p,{...active,can_revise:undefined}),undefined);
  for (const state of ["queued","stopping","review","cancelled","accepted"] as const)
    assert.equal(revisionIntent(true,"home",p,{...active,state}),undefined);
});

test("employee labels are stable across team changes and scoped to a visible channel", () => {
  const entries = [["mem_a123456","Jo"],["mem_b123456","jo"],["mem_c987654","Lee"]] as const;
  const names = staffLabels(entries);
  assert.equal(names.get(entries[0][0]),"Jo · a123456");
  assert.equal(names.get(entries[1][0]),"jo · b123456");
  assert.equal(names.get(entries[2][0]),"Lee");
  assert.deepEqual(names,staffLabels([...entries].reverse()));
  assert.equal(new Set(staffLabels([["mem_abc123","Pat"],["mem_def123","Pat"],["mem_third","Pat · abc123"]]).values()).size,3);
  const a = room("print"), b = room("digital");
  const data = {server_id:"home",rooms:[a,b],people:[
    {id:"one",name:"Taylor",seats:[seat(a.room,{member_id:"mem_x012345"}),seat(b.room,{member_id:"mem_y123456"})]},
    {id:"two",name:"Taylor",seats:[seat(a.room,{member_id:"mem_z987654"})]},
  ]};
  const model = summarize(data,()=>false);
  const first = model.lookup(a,"mem_x012345")!;
  assert.equal(model.name(a,"mem_x012345"),"Taylor · 012345");
  assert.equal(model.name(a,"mem_z987654"),"Taylor · 987654");
  assert.equal(model.personName(first),model.name(a,"mem_x012345"));
  assert.equal(model.personName(first,a.room),model.name(a,"mem_x012345"));
  assert.equal(model.personName(first,b.room),"Taylor");
  assert.equal(model.name(b,"mem_y123456"),"Taylor");
  assert.equal(model.name(b,"mem_x012345"),"Former member");
  assert.equal(summarize({...data, people:data.people.slice(0,1)},()=>false).name(a,"mem_x012345"),"Taylor");
});

test("releasing staff from a full team requires the same employee and board", () => {
  const team = {id:"D2",name:"Proof",lead:"editor",parent:"",staff:["sam"],capacity:1,
    release:{revision:7,members:["sam"]}};
  const p = {...room("a"),director:"boss",departments:[team]};
  const plans = ["sam","jo"].map(worker => ({worker, department:team.id, reason:"ready", title:"Proof", listening:false}));
  assert.equal(releaseIntent("home",{...p,upcoming:plans},team,"sam")?.prepared,1);
  const intent = releaseIntent("home",p,team,"sam");
  assert.ok(intent);
  assert.equal(intent.member,"sam");
  assert.equal(matchesSeats(intent,"home","a","boss",team,7),true);
  assert.equal(matchesSeats(intent,"home","a","boss",team,9),false);
  assert.equal(matchesSeats(intent,"home","a","boss",{...team,staff:["jo"]},7),false);
  assert.equal(matchesSeats(intent,"home","a","new",team,7),false);
  assert.equal(matchesSeats(intent,"home","a","boss",{...team,lead:"new"},7),false);
  assert.equal(releaseIntent("home",p,team,"jo"),undefined);
  assert.equal(releaseIntent("home",p,{...team,release:undefined},"sam"),undefined);
  assert.equal(releaseIntent("home",{...p,held:true},team,"sam"),undefined);
  for (const t of [task("T1",{state:"review",worker:"sam"}),task("T2",{state:"stopping",replacement:"sam"}),
    task("T3",{state:"assigned",worker:"sam"}),task("T4",{state:"working",worker:"sam"})])
    assert.equal(releaseIntent("home",{...p,tasks:[t]},team,"sam"),undefined);
});

test("staff placement binds a team vacancy and keeps pending increases out of the limit", () => {
  const team = {id:"D2",name:"Proof",lead:"editor",parent:"",staff:["sam"],capacity:2,
    staff_revision:0,requested_capacity:4};
  const p = {...room("a"),director:"boss",departments:[team]};
  const intent = staffIntent("home",p,team);
  assert.ok(intent);
  assert.equal(intent.operation,"staff");
  assert.equal(matchesSeats(intent,"home","a","boss",team),true);
  assert.equal(matchesSeats(intent,"home","a","boss",{...team,capacity_revision:2}),false);
  assert.equal(matchesSeats(intent,"home","a","boss",{...team,staff:["sam","ash"]}),false);
  assert.equal(matchesSeats(intent,"home","a","director",team),false);
  assert.equal(staffIntent("home",{...p,held:true},team),undefined);
  assert.equal(staffIntent("home",p,{...team,capacity:1}),undefined);
  for (const staff_revision of [undefined, -1, Number.MAX_SAFE_INTEGER+1, 0.25])
    assert.equal(staffIntent("home",p,{...team,staff_revision}),undefined);
});

test("a department draft checks the original reporting line, capacity and request revision", () => {
  const parent = {id:"D1",name:"Studio",lead:"parent",parent:"",staff:[]};
  const child = {id:"D2",name:"Proof",lead:"editor",parent:"D1",capacity:2,staff:[]};
  const p = {...room("a"),director:"director",departments:[parent,child]};
  const step = {operation:"request_capacity" as const,supervisor:"parent",revision:0};
  const ask = seatIntent("home",p,{...child,seat_action:step});
  assert.ok(ask);
  assert.equal(matchesSeats(ask,"home","a","parent",child),true);
  assert.equal(matchesSeats(ask,"other","a","parent",child),false);
  assert.equal(matchesSeats(ask,"home","b","parent",child),false);
  assert.equal(matchesSeats(ask,"home","a","boss",child),false);
  assert.equal(matchesSeats(ask,"home","a","parent",{...child,capacity_revision:8}),false);
  const team = {...child,requested_capacity:4,seat_action:{...step,operation:"review_capacity" as const,revision:8}};
  const request = {supervisor:"parent",requested_by:"editor",revision:8,current:2,requested:4};
  const review = seatIntent("home",p,team);
  assert.ok(review);
  const current = {...child,capacity_request:request};
  assert.equal(matchesSeats(ask,"home","a","parent",current),false);
  assert.equal(matchesSeats(review,"home","a","parent",current),true);
  assert.equal(matchesSeats(review,"home","a","parent",child),false);
  for (const changed of [{revision:9},{requested_by:"new"},{requested:5},{current:3},{supervisor:"boss"}])
    assert.equal(matchesSeats(review,"home","a","parent",{...current,capacity_request:{...request,...changed}}),false);
  assert.equal(seatIntent("home",{...p,held:true},team),undefined);
  assert.equal(seatIntent("home",p,child),undefined);
  assert.equal(seatIntent("home",p,{...team,requested_capacity:2}),undefined);
  assert.equal(seatIntent("home",p,{...team,seat_action:{...team.seat_action,supervisor:"director"}}),undefined);
});

test("staff seats exclude the lead, count once and distinguish review from execution", () => {
  const p = room("a",task("T1",{state:"review",worker:"a-member"}),task("T2"),task("T3",{department:"D2"}));
  const team = { id:"D1", name:"Editorial", lead:"lead", parent:"", staff:["lead","a-member","a-member"], capacity:3 };
  const other = room("b");
  const seats = (extra: Partial<Seat> = {}) => staffCapacity(p,team,inspect([p,other],[seat("a",extra),seat("b")]));
  assert.deepEqual(seats(),{assigned:1,available:1,reserved:0,vacant:2,review:1,queued:1});
  for (const restriction of [{muted:true},{status:"offline"},{can_execute:false},{chat_only:true}]) {
    assert.equal(seats(restriction).available,0);
  }
  p.held = true;
  assert.equal(seats().available,0);
  p.held = false;
  other.tasks.push(task("T1",{state:"working",worker:"b-member"}));
  assert.equal(seats().reserved,1);
  assert.equal(seats().available,0);
  assert.equal(staffCapacity(p,{...team,capacity:undefined},inspect([p])).vacant,undefined);
  assert.equal(staffCapacity(p,{...team,staff:[]},inspect([p])).vacant,3);
});

test("a listener, a client turn, reserved execution and a stalled employee are distinct", () => {
  const p = room("alpha");
  const status = (extra: Partial<Seat> = {}) => inspect([p],[seat("alpha",extra)]).people[0].state;
  assert.equal(status(),"idle");
  assert.equal(status({ status:"thinking" }),"active");
  for (const s of [{muted:true},{status:"offline"},{can_execute:false}]) assert.equal(status(s),"unavailable");
  p.held = true;
  assert.equal(status(),"unavailable");
  p.held = false;
  const t = task("T1",{state:"assigned",worker:"alpha-member"});
  p.tasks.push(t);
  assert.equal(status(),"assigned");
  t.state = "working";
  assert.equal(status(),"working");
  assert.equal(status({status:"offline"}),"blocked");
  t.wait = {reason:"worker_idle",for:"submit",next:"Follow up"};
  assert.equal(status(),"blocked");
  t.wait.reason = "question_wait";
  assert.equal(status(),"blocked");
  t.state = "stopping";
  t.worker = "other";
  t.replacement = "alpha-member";
  delete t.wait;
  assert.equal(status(),"assigned");
});

test("losing execution authority blocks starting, but permits finishing and stopping", () => {
  const t = task("T1",{state:"assigned",worker:"a-member",wait:{reason:"read",for:"start",next:"Start"}});
  const p = room("a",t);
  const restricted = [seat("a",{can_execute:false})];
  assert.equal(inspect([p],restricted).people[0].state,"blocked");
  assert.equal(inspect([p],restricted).jobs[0].missingExecution,true);
  assert.equal(inspect([p]).people[0].state,"assigned");
  for (const state of ["working","stopping"] as const) {
    t.state=state;
    assert.equal(inspect([p],restricted).people[0].state,state);
    assert.equal(inspect([p],restricted).jobs[0].blocked,false);
  }
});

test("missing review access only blocks a known direct reviewer in the source channel", () => {
  const p = room("a",task("T1",{state:"review",worker:"other",reviewer:"a-member"}));
  const sameID = seat("b",{member_id:"a-member",work_roles:["review"]});
  for (const restricted of [seat("a",{work_roles:[]}),seat("a",{work_roles:["execute"]}),seat("a",{chat_only:true})]) {
    const model=inspect([p,room("b")],[sameID,restricted]);
    assert.equal(model.jobs[0].missingReview,true);
    assert.equal(model.jobs[0].blocked,true);
    assert.equal(model.people[0].execution.length,0);
  }
  for (const visible of [seat("a"),seat("a",{work_roles:["review"]})])
    assert.equal(inspect([p],[visible]).jobs[0].missingReview,false);
  p.tasks[0].peer_review=true;
  assert.equal(inspect([p],[seat("a",{work_roles:[]})]).jobs[0].missingReview,false);
  p.tasks[0].peer_review=false;
  p.tasks[0].reviewer="human_a";
  assert.equal(inspect([p],[seat("a",{work_roles:[]})]).jobs[0].missingReview,false);
});

test("review obligations are separate and peer decisions do not reserve an individual", () => {
  const p = room("a",task("T1",{state:"review",worker:"other",reviewer:"a-member"}));
  assert.equal(inspect([p]).people[0].reviews.length,1);
  p.tasks[0].peer_review=true;
  assert.equal(inspect([p]).people[0].reviews.length,0);
});

test("reporting lines keep each seat within its project and collapse a director who also leads", () => {
  const p = room("one");
  p.director = "director";
  p.departments = [
    {id:"D1",name:"Research",lead:"director",staff:[],parent:""},
    {id:"D2",name:"Analysis",lead:"lead",staff:["worker"],parent:"D1"},
  ];
  const chain = reportingLine(p,"D2","worker");
  assert.equal(chain.complete,true);
  assert.deepEqual(chain.steps.map(s=>s.member),["worker","lead","director"]);
  assert.deepEqual(reportingLine(p,"D2","lead").steps.map(s=>s.role),["Lead","Director"]);
  assert.equal(reportingLine(p,"D2","unrelated").complete,false);
  assert.equal(reportingLine(room("two"),"D2","worker").steps.length,0);
  p.departments[0].lead = "parent";
  assert.equal(reportingLine(p,"D2","worker").steps.length,4);
  p.departments[0].parent = "D2";
  assert.equal(reportingLine(p,"D2","worker").complete,false);
  p.departments[0].parent = "gone";
  assert.equal(reportingLine(p,"D2","worker").complete,false);
});

test("handoff responsibility requires an accepted source and separate current teams", () => {
  const p = room("dev",task("T1",{state:"accepted",department:"A"}));
  const next = task("T2",{from:"T1",department:"B"});
  p.departments = ["A","B"].map(id=>({id,name:"Same label",lead:"lead-"+id,staff:[],parent:""}));
  assert.equal(handoffTeams(p,next)?.from.lead,"lead-A");
  assert.equal(handoffTeams(p,next)?.to.lead,"lead-B");
  assert.equal(handoffTeams(p,{...next,department:"A"}),undefined);
  p.tasks[0].state="review";
  assert.equal(handoffTeams(p,next),undefined);
});

test("retired dependencies remain blocked with one distinct replacement edge", () => {
  const previous = task("T1",{state:"cancelled"});
  const candidate = task("T2",{state:"accepted"});
  const dependent = (id: string) => task(id,{depends_on:["T1"],retired_inputs:[{id:"T1",reason:"cancelled",replacement:"T2"}]});
  const {jobs} = inspect([room("main",previous,candidate,dependent("T3"),dependent("T4"))]);
  const graph = dependencies(jobs);
  assert.equal(graph.links.filter(edge=>edge.type==="replacement").length,1);
  assert.deepEqual(graph.links.filter(edge=>edge.type==="input").map(e=>[e.from,e.to]),[["T1","T3"],["T1","T4"]]);
  assert.deepEqual(jobs.map(j=>j.blocked),[false,false,true,true]);
  assert.equal(dependencies(jobs.filter(j=>j.task.id!=="T2")).links.length,2);
});

test("a stop further down the chain keeps the old input without a replacement line", () => {
  const previous = task("T1",{state:"cancelled"});
  const stopping = task("T2",{state:"stopping"});
  const dependent = task("T3",{depends_on:["T1"],retired_inputs:[{id:"T1",reason:"stopping",stopping_task:"T2"}]});
  const {jobs} = inspect([room("main",previous,stopping,dependent)]);
  assert.deepEqual(dependencies(jobs).links,[{from:"T1",to:"T3",type:"input"}]);
  assert.equal(jobs[2].blocked,true);
});

test("handoffs, inputs and write conflicts retain their own edge type and order", () => {
  const p = room("a", task("T4",{blocked_by:"T3"}),task("T2",{from:"T1"}),
    task("T1",{state:"accepted"}),task("T3",{depends_on:["T2","absent"],waiting_for:["T2"]}));
  const { jobs } = inspect([p]);
  const graph = dependencies(jobs);
  assert.equal(graph.nodes.size,4);
  assert.equal(graph.links.length,3);
  assert.deepEqual(graph.links.map(e => e.type),["conflict","handoff","input"]);
  for (const { from,to } of graph.links) assert.ok(graph.nodes.get(from)!.x < graph.nodes.get(to)!.x);
  assert.deepEqual(jobs.map(j => j.blocked),[true,false,false,true]);
});
