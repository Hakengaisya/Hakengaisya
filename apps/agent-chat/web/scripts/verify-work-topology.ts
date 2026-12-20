import test from "node:test";
import assert from "node:assert/strict";
import { ahead, deliveryMatches, listenerState, dependencies, jobKey, summarize, type Project, type Seat, type Task } from "../src/workTopology.ts";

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

test("review obligations are separate and peer decisions do not reserve an individual", () => {
  const p = room("a",task("T1",{state:"review",worker:"other",reviewer:"a-member"}));
  assert.equal(inspect([p]).people[0].reviews.length,1);
  p.tasks[0].peer_review=true;
  assert.equal(inspect([p]).people[0].reviews.length,0);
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
