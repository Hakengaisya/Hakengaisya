import assert from "node:assert/strict";
import test from "node:test";
import { personalQuestions, type TaskQuestion } from "../src/taskQuestions.ts";

const names = new Map([["a","Design"],["b","Print"]]);
const seats = {a:"me",b:"other-seat"};
const ticket = {room:"a",id:"T4",state:"working",title:"Catalog",version:2,worker:"me"};
const tasks = [ticket,{...ticket,room:"b",worker:"other-seat"}];
const ref: TaskQuestion = {room:"a",task:"T4",seq:3,version:1,goal_version:1,sender:"manager",worker:"me",read:true,delivered:true};
const later = {...ref,seq:9,version:2,read:false};
const elsewhere = {...ref,room:"b",worker:"other-seat"};

test("a personal queue retains same-number messages in separate channels, unread first", () => {
  const show = (channel="",search="") => personalQuestions([ref,ref,elsewhere,later],tasks,names,seats,channel,search);
  assert.deepEqual(show().map(r=>[r.channel,r.seq]),[["Design",9],["Design",3],["Print",3]]);
  assert.deepEqual(show("b","#3").map(r=>r.channel),["Print"]);
  assert.equal(show("a","catalog").length,2);
  assert.equal(show("","secret").length,0);
});

test("follow-up sender names are searchable within the current channel only", () => {
  const labels = new Map([["a",new Map([["manager","Rory · 103456"]])],["b",new Map([["manager","Robin"]])]]);
  const owner = {...later,sender:"human_a"};
  const missing = {...ref,seq:11,sender:"never_show_this"};
  const show = (query:string) => personalQuestions([ref,elsewhere,owner,missing],tasks,names,seats,"",query,labels);
  assert.deepEqual(show("103456").map(r=>[r.room,r.from]),[["a","Rory · 103456"]]);
  assert.deepEqual(show("robin").map(r=>[r.room,r.from]),[["b","Robin"]]);
  assert.deepEqual(show("owner").map(r=>r.seq),[9]);
  assert.equal(show("never_show_this").length,0);
  assert.equal(show("#11")[0].from,"Sender unavailable");
  assert.equal(personalQuestions([{...ref,sender:"human_b"}],tasks,names,seats,"","",labels)[0].from,"Sender unavailable");
  labels.delete("a");
  assert.equal(show("103456").length,0);
  assert.equal(show("owner")[0].from,"Project owner");
  assert.equal(show("unavailable").length,2);
});

test("no seat, unrelated employee, expired version or stopped task yields no personal question", () => {
  const show = (q: TaskQuestion, job = ticket) => personalQuestions([q],[job],names,seats,"","");
  assert.equal(personalQuestions([ref],tasks,names,undefined,"","").length,0);
  assert.equal(show({...ref,worker:"other"}).length,0);
  assert.equal(show({...ref,goal_version:2}).length,0);
  assert.equal(show(ref,{...ticket,version:3}).length,0);
  assert.equal(show(ref,{...ticket,state:"stopping"}).length,0);
  assert.equal(show({...ref,seq:0}).length,0);
});
