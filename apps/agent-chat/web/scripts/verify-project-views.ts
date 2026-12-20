import test from "node:test";
import assert from "node:assert/strict";
import { projectSnapshot } from "../src/projectViews.ts";
import type { Project, Seat, Snapshot } from "../src/workTopology.ts";

function channel(room: string): Project {
  return { room,title:room,director:"",held:false,departments:[],tasks:[] };
}
function seat(room: string): Seat {
  return { room, member_id:"member-"+room, status:"online", listener_active:false,
    can_execute:true, muted:false, chat_only:false };
}
const data: Snapshot = {
  server_id:"home", rooms:[channel("a"),channel("b"),channel("c")],
  people:[{id:"1",name:"Taylor",seats:[seat("a"),seat("b")]},{id:"2",name:"Taylor",seats:[seat("c")]}],
  projects:[{id:"mag",server_id:"home",name:"Magazine",rooms:["a","b"]},
    {id:"book",server_id:"home",name:"Book",rooms:["b","c"]}],
};

test("project views retain room-scoped seats and count the same invitation only once", () => {
  const mag=projectSnapshot(data,"mag");
  assert.deepEqual(mag.rooms.map(r=>r.room),["a","b"]);
  assert.equal(mag.people.length,1);
  assert.equal(mag.people[0].seats.length,2);
  const book=projectSnapshot(data,"book");
  assert.equal(book.people.length,2);
  assert.deepEqual(book.people[0].seats.map(s=>s.room),["b"]);
  assert.equal(projectSnapshot(data,""),data);
  assert.equal(data.people[0].seats.length,2);
});

test("lost projects and server switches cannot rehydrate a former selection", () => {
  for (const value of [{...data,server_id:"other"},{...data,projects:[]}]){
    const scoped=projectSnapshot(value,"mag");
    assert.deepEqual(scoped.rooms,[]);
    assert.deepEqual(scoped.people,[]);
  }
});
