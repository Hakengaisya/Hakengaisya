import assert from "node:assert/strict";
import test from "node:test";
import { candidateRows, matchesPlan, evidenceValue, orderEvidence, reviewReservation, reviewWaitLabel, type SeatEvidence, type Order } from "../src/assignmentEvidence.ts";

const unknown: SeatEvidence = {
  member:"first",availability:"available",submissions:0,rework:0,
  accepted:{ tasks:0,complete:0,input_tasks:0,output_tasks:0,cost_tasks:0,wall_tasks:0,cache_tasks:0,
    mean_input:null,mean_output:null,mean_cost_usd:null,mean_wall_seconds:null,cache_input:0,cached_input:0,cache_hit_rate:null },
};
const first: SeatEvidence = {
  ...unknown, member:"measured",submissions:4,rework:1,
  accepted:{...unknown.accepted,tasks:3,complete:2,mean_cost_usd:0,cost_tasks:1,mean_wall_seconds:300,wall_tasks:2,
    mean_input:2000,input_tasks:2,cache_tasks:1,cache_input:300,cached_input:150,cache_hit_rate:.5},
};
const second: SeatEvidence = {
  ...first,member:"second",submissions:10,rework:2,
  accepted:{...first.accepted,tasks:8,mean_cost_usd:2,mean_wall_seconds:0,mean_input:100,
    cache_input:1000,cached_input:750,cache_hit_rate:.75},
};

test("plan comparisons belong to the current owner reference, board, employee and whole team", () => {
  const target = { room:"work",reference:"a".repeat(64),revision:6,department:"D2",worker:first.member };
  const report = { ...target,members:[first,second,unknown] };
  const ids = [unknown.member,second.member,first.member];
  assert.equal(matchesPlan(report,target,ids),true);
  for (const change of [{room:"news"},{reference:"b".repeat(64)},{revision:7},{department:"D3"},
    {worker:second.member},{members:[first,second,second]},{members:[first,second]}]) {
    assert.equal(matchesPlan({...report,...change},target,ids),false);
  }
  assert.equal(matchesPlan(report,target,[...ids,"new"]),false);
  assert.equal(matchesPlan(report,target,[...ids,first.member]),false);
  assert.equal(matchesPlan({...report,members:[second]},target,[second.member]),false);
});

test("metric choice changes order, keeps unknown last and distinguishes observed zero", () => {
  const rows = [unknown,first,second];
  const names = (order: Order) => orderEvidence(rows,order,false).map(r=>r.member);
  assert.deepEqual(names("cost"),["measured","second","first"]);
  for (const order of ["time","input","cache","accepted","rework"] as const)
    assert.deepEqual(names(order),["second","measured","first"]);
  assert.equal(evidenceValue(unknown,"rework"),null);
  assert.equal(evidenceValue(first,"rework"),.25);
  assert.deepEqual(rows,[unknown,first,second]);
});

test("employee review holds follow the current board and identify each overlapping review", () => {
  const a = {id:"T1",state:"review",worker:"sam",department:"D2"};
  const b = {...a,id:"T2",worker:"ash"};
  const q = {...a,id:"T3",worker:"",state:"queued",blocked_by:a.id,review_holds:{sam:a.id,ash:b.id}};
  assert.equal(reviewReservation(q,[a,b],"sam"),a.id);
  assert.equal(reviewReservation(q,[a,b],"ash"),b.id);
  assert.equal(reviewReservation(q,[a,b],"lee"),undefined);
  const other = {...q,review_holds:{sam:"other_department"}};
  assert.equal(reviewReservation(other,[a,b],"sam"),"other_department");
  assert.equal(reviewWaitLabel("other_department"),"Review in another team");
  assert.equal(reviewWaitLabel(a.id),"Waiting on T1");
  assert.equal(reviewReservation({...other,blocked_by:undefined},[a,b],"sam"),undefined);
  assert.equal(reviewReservation(q,[a,{...b,state:"accepted"}],"ash"),undefined);
  assert.equal(reviewReservation(q,[a,{...b,department:"D4"}],"ash"),undefined);
  assert.equal(reviewReservation({...q,blocked_by:undefined},[a,b],"ash"),undefined);
  assert.equal(reviewReservation({...q,review_holds:undefined},[a,b],"sam"),a.id);
});

test("a channel candidate can be compared without duplicating or changing team evidence", () => {
  const team=[unknown,first];
  const pool=[second];
  assert.deepEqual(candidateRows(team,undefined),team);
  assert.deepEqual(candidateRows(team,pool),[unknown,first,second]);
  assert.equal(candidateRows(team,[first]),undefined);
  assert.equal(candidateRows(team,[second,second]),undefined);
  assert.equal(candidateRows(team,[{...second,member:""}]),undefined);
  assert.deepEqual(team,[unknown,first]);
  assert.deepEqual(orderEvidence(candidateRows(team,pool)??[],"time",true).map(r=>r.member),["second","measured","first"]);
});

test("eligibility remains authoritative and equal metrics retain team order", () => {
  const excluded = ["busy","muted","chat_only","no_execute","offline","reviewer","removed","review_hold"]
    .map(availability=>({...first,member:availability,availability}));
  const tied = {...first,member:"last"};
  const rows = [...excluded,unknown,first,tied];
  assert.deepEqual(orderEvidence(rows,"cost",true),[first,tied,unknown]);
  assert.deepEqual(orderEvidence(rows,"availability",false).slice(0,3),[unknown,first,tied]);
  assert.deepEqual(orderEvidence(excluded,"time",true),[]);
});
