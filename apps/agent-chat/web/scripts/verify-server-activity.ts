import assert from "node:assert/strict";
import test from "node:test";
import { exactMessageTime, messageAge } from "../src/messageTime.ts";

test("message age steps through minutes, hours, days and months with the original instant intact", () => {
  const iso = "2026-01-02T13:04:09+09:00";
  const instant = Date.parse(iso);
  const r = new Intl.RelativeTimeFormat(undefined, { numeric: "always" });
  const at = (minutes: number) => messageAge(iso, instant + minutes * 60000);
  assert.equal(at(0.99), "Just now");
  assert.equal(at(1), r.format(-1, "minute"));
  assert.equal(at(59), r.format(-59, "minute"));
  assert.equal(at(60), r.format(-1, "hour"));
  assert.equal(at(1439), r.format(-23, "hour"));
  assert.equal(at(1440), r.format(-1, "day"));
  assert.equal(at(29 * 1440), r.format(-29, "day"));
  assert.equal(at(30 * 1440), r.format(-1, "month"));
  assert.equal(at(65 * 1440), r.format(-2, "month"));
  assert.equal(at(-1), exactMessageTime(iso));
  assert.equal(exactMessageTime(iso), exactMessageTime(new Date(instant).toISOString()));
  assert.ok(exactMessageTime(iso).includes(new Intl.DateTimeFormat().resolvedOptions().timeZone));
  assert.equal(messageAge("invalid", instant), "");
});
import { currentWait, taskLabels, waitDescription, type ListedJob } from "../src/taskWait.ts";
import { staffLabels } from "../src/workTopology.ts";
import { ringFrames, serverActivity } from "../src/serverActivity.ts";
import { mergeRoster, parseWSEvent, type Attention, type Room } from "../src/types/domain.ts";
import { deliveryGap, listenerLabel } from "../src/listener.ts";
import { decisionLabelsBySeat, visibleDecisions, type PendingDecision } from "../src/decisions.ts";

test("new member snapshots preserve intervening presence, joins and removals within one room", () => {
  const ts = "2026-10-01T10:00:00Z";
  assert.deepEqual(parseWSEvent({type:"roster.changed",room_slug:"art",ts,payload:{}}),
    {type:"roster.changed",room_slug:"art",ts});
  assert.equal(parseWSEvent({type:"roster.changed",ts}),null);
  const person = (id:string) => ({room_slug:"art",member_id:id,removed:false,status:"idle"});
  const a = person("a"), b = person("b"), retired = person("removed");
  const joined = person("new"), active = {...a,status:"working"};
  const initial = [a,b,retired];
  const snapshot = [a,b,{...retired,removed:true},{...a,room_slug:"elsewhere"}];
  assert.deepEqual(mergeRoster("art",initial,[active,joined],snapshot),[active,joined]);
  assert.deepEqual(mergeRoster("art",initial,initial,[a,b]),[a,b]);
  assert.deepEqual(mergeRoster("art",initial,[active,b],[]),[]);
  const prior = {...a,display_name:"First"};
  const renamed = {...prior,display_name:"Second"};
  const online = {...prior,status:"online"};
  assert.deepEqual(mergeRoster("art",[prior],[online],[renamed]),[{...renamed,status:"online"}]);
  assert.deepEqual(mergeRoster("art",[],[joined],[a,b]),[a,b,joined]);
  assert.deepEqual(mergeRoster("art",initial,initial,[a,{...b,status:"offline"}]),[a,{...b,status:"offline"}]);
});

test("only direct decision authors use a visible seat from the same channel", () => {
  const review: PendingDecision = {action:"review", room:"studio", project:"studio", task:"T7", version:3,
    author:"Taylor", author_seat:"staff_123456", title:"Layout"};
  const request: PendingDecision = {action:"capacity", room:"studio", department:"D3", version:8,
    author:"Taylor",author_seat:"staff_987654", title:"Copy", current_capacity:1, requested_capacity:2};
  const raw = [review, request];
  const labels = new Map([["studio",new Map([["staff_123456","Taylor · 123456 (2)"],["staff_987654","Taylor · 987654"]])]]);
  const shown = decisionLabelsBySeat(raw,labels);
  assert.deepEqual(shown.map(d=>d.author),["Taylor · 123456 (2)","Taylor · 987654"]);
  assert.deepEqual(raw.map(d=>d.author),["Taylor","Taylor"]);
  const names = new Map([["studio","Studio"]]);
  assert.deepEqual(visibleDecisions(shown,names,"","123456 (2)"),[shown[0]]);
  assert.deepEqual(visibleDecisions(shown,names,"studio","987654"),[shown[1]]);
  for (const changes of [{question_id:"q1",message_seq:10},{project:"other"},{room:"other"},
    {author_seat:undefined},{author_seat:"missing"},{action:"approval" as const}]) {
    const item = {...review,...changes};
    assert.equal(decisionLabelsBySeat([item],labels)[0],item);
  }
});

test("personal decisions respect both room grants and match the task, author or source channel", () => {
  const card: PendingDecision = {
    room: "discussion", project: "proof", question_id: "q1", message_seq: 32, action: "review",
    task: "T15", version: 3, title: "Autumn catalog", author: "Sam",
  };
  const names = new Map([["discussion", "Drafts"], ["proof", "Print"]]);
  for (const term of ["#32", "T15", "Sam", "PRINT", "Drafts", "review", "catalog"]) {
    assert.deepEqual(visibleDecisions([card], names, "proof", term), [card]);
  }
  assert.deepEqual(visibleDecisions([card], names, "discussion", ""), [card]);
  assert.deepEqual(visibleDecisions([card], names, "elsewhere", ""), []);
  for (const hidden of ["discussion", "proof"]) {
    const limited = new Map(names);
    limited.delete(hidden);
    assert.deepEqual(visibleDecisions([card], limited, "", ""), []);
  }
});

test("seat decisions stay in the visible channel and match the department or requesting lead", () => {
  const names = new Map([["general","General"],["other","Other"]]);
  const request:PendingDecision = {room:"general", action:"capacity", department:"D1", title:"Proofs",
    author:"Robin", version:4, current_capacity:1, requested_capacity:3};
  for (const term of ["Seat request","D1","Proofs","Robin","general"]) {
    assert.deepEqual(visibleDecisions([request],names,"general",term),[request]);
  }
  assert.deepEqual(visibleDecisions([request],names,"other",""),[]);
  assert.deepEqual(visibleDecisions([request],new Map(),"",""),[]);
  for (const changes of [{department:""},{version:0},{task:"T5"},{message_seq:2},{requested_capacity:1},
    {requested_capacity:1.5},{requested_capacity:1001},{current_capacity:0}]) {
    assert.deepEqual(visibleDecisions([{...request,...changes}],names,"",""),[]);
  }
});

test("a live listener can have delivered messages beyond its read position", () => {
  const member = { is_human: false, removed: false, last_read_seq: 43, last_delivered_seq: 47 };
  assert.match(deliveryGap(member) ?? "", /#43.*#47/);
  assert.equal(deliveryGap({ ...member, last_delivered_seq: undefined }), undefined);
  assert.equal(deliveryGap({ ...member, last_delivered_seq: 43 }), undefined);
  assert.equal(deliveryGap({ ...member, last_read_seq: 48 }), undefined);
  assert.equal(deliveryGap({ ...member, last_read_seq: -1 }), undefined);
  assert.equal(deliveryGap({ ...member, removed: true }), undefined);
  assert.equal(deliveryGap({ ...member, is_human: true }), undefined);
});

test("only a real message wait marks a seat as listening", () => {
  const seat = { status: "listening" as const, muted: false, removed: false, is_human: false, listener_active: false };
  assert.equal(listenerLabel(seat)?.label, "No listener");
  assert.equal(listenerLabel({ ...seat, listener_active: true })?.label, "Listening");
  assert.equal(listenerLabel({ ...seat, listener_started: true })?.label, "Wait ended");
  assert.equal(listenerLabel({ ...seat, status: "working" })?.tone, "turn");
  assert.equal(listenerLabel({ ...seat, auto_wake: true })?.tone, "wake");
  assert.equal(listenerLabel({ ...seat, listener_active: true, status: "offline" }), undefined);
  assert.equal(listenerLabel({ ...seat, listener_active: undefined }), undefined);
});

const room = (slug: string, attention: Partial<Attention>) => ({ slug, attention }) as Room;

test("peer review and a room question do not send the owner to recover a missing worker", () => {
  for (const [reason, label] of [["peer_review", "Waiting for independent reviewers"], ["question_wait", "Waiting for a room answer"]]) {
    const status = waitDescription({ reason, for: "review", next: "Open Work" });
    assert.equal(status.reason, label);
    assert.equal(status.blocked, false);
  }
});

test("work uses the wait for the current assignment only", () => {
  const task: ListedJob = {
    room: "delivery", id: "T2", version: 3, goal_version: 2, department: "D1", state: "working",
    worker: "writer", reviewer: "lead",
    wait: { for: "submit", reason: "no_listener", next: "Check the client." },
  };
  assert.deepEqual(currentWait(task.room, task, task), task.wait);
  assert.equal(currentWait("other", task, task), undefined);
  for (const change of [
    { version: 4 }, { id: "T3" }, { goal_version: 3 }, { department: "D2" }, { worker: "other" },
    { reviewer: "another" }, { state: "stopping" },
  ]) assert.equal(currentWait(task.room, { ...task, ...change }, task), undefined);
  for (const state of ["accepted", "cancelled"]) {
    const closed = { ...task, state };
    assert.equal(currentWait(task.room, closed, closed), undefined);
  }
});

test("Tasks resolves a namesake without a job and keeps wait and reviewer labels local", () => {
  const task = {room:"proof",id:"T1",department:"D1",version:1,state:"assigned",worker:"abc123456",
    worker_name:"Jo",reviewer:"def654321",reviewer_name:"Jo",wait:{on:"abc123456",on_name:"Jo",for:"start",reason:"listening",next:"Check"}};
  const rows = [task,{...task,room:"another"}, {...task,room:"removed",reviewer:"peer_review",reviewer_name:"Independent peers"}];
  const names = {proof:{abc123456:"Jo",def654321:"Jo",idle:"Jo · 123456"},another:{abc123456:"Jo"},removed:{}};
  const original = structuredClone(rows);
  const labels = new Map(Object.entries(names).map(([room,roster]) => [room,staffLabels(Object.entries(roster))]));
  const [a,b,c] = taskLabels(rows,labels);
  assert.equal(a.worker_name,"Jo · 123456 (2)");
  assert.equal(a.wait?.on_name,a.worker_name);
  assert.equal(a.reviewer_name,"Jo · 654321");
  assert.equal(b.worker_name,"Jo");
  assert.equal(c.reviewer_name,"Independent peers");
  assert.equal(c.wait?.on_name,"Jo");
  assert.deepEqual(taskLabels(rows,new Map()),original);
  assert.deepEqual(rows,original);
});

test("Work labels the current waiting seat without changing server evidence", () => {
  const names = new Map([["worker","Morgan · 123456 (2)"],["lead","Morgan · 654321"]]);
  const row: ListedJob = {
    room:"proof",id:"T3",version:1,department:"D2",state:"assigned",worker:"worker",reviewer:"lead",
    wait:{for:"start",reason:"listening",on:"worker",on_name:"Morgan",next:"Check Work.",notice_seq:11,notice:"delivered"},
  };
  const before = structuredClone(row);
  assert.deepEqual(currentWait("proof",row,row,names),{...row.wait,on_name:names.get("worker")});
  assert.equal(currentWait("proof",row,row,new Map()),row.wait);
  assert.equal(currentWait("other",row,row,names),undefined);
  assert.equal(currentWait("proof",{...row,version:2},row,names),undefined);
  assert.equal(currentWait("proof",{...row,worker:"new"},row,names),undefined);
  assert.deepEqual(row,before);
  const review = {...row,state:"review",wait:{...row.wait!,for:"review",on:"lead"}};
  assert.equal(currentWait("proof",review,review,names)?.on_name,names.get("lead"));
  const missing = {...row,wait:{...row.wait!,on:undefined}};
  assert.equal(currentWait("proof",missing,missing,names)?.on_name,"Morgan");
});

test("the blocked filter keeps ordinary waits and delivery receipts separate", () => {
  const describe = (reason: string) => waitDescription({ for: "start", reason, next: "Check progress." });
  for (const reason of ["channel_paused", "turn_limit", "seat_offline", "no_listener",
    "wake_failed", "wake_interrupted", "wake_unanswered", "worker_idle", "inputs_pending", "write_conflict"])
    assert.equal(describe(reason).blocked, true, reason);
  for (const reason of ["listening", "busy", "wake_pending", "session_busy", "read", "delivered", "waking", "other"])
    assert.equal(describe(reason).blocked, false, reason);
  assert.equal(describe("wake_interrupted").reason, "Previous resume unconfirmed");
  assert.equal(describe("other").reason, "Waiting for action");
  assert.equal(describe("read").reason, "Read, awaiting action");
});

test("progress, blockers and ordinary unread messages only light the active colors", () => {
  const first = room("feed", { updates: 2 });
  const one = serverActivity([first]);
  assert.deepEqual(one.dots, []);
  assert.deepEqual(one.palette, ["#57dbab"]);
  assert.deepEqual(ringFrames(one.palette), []);
  const more = room("discussion", { conversations: 5, blockers: 1 });
  const three = serverActivity([first, more, room("again", { updates: 1 })]);
  assert.deepEqual(three.dots, []);
  assert.equal(three.count.updates, 3);
  assert.deepEqual(three.destinations.get("updates"), ["feed", "again"]);
  assert.deepEqual(three.palette, ["#ff997b", "#7664e6", "#57dbab"]);
  const frames = ringFrames(three.palette);
  assert.deepEqual(Array.from(new Set(frames.map((f) => f.color))), three.palette);
  assert.equal(frames[0].color, frames.at(-1)?.color);
  assert.equal(frames.at(-1)?.offset, 1);
  assert.ok(frames.slice(1).every((frame, i) => frame.offset > frames[i].offset));
});

test("only resolved mentions and required decisions have dots", () => {
  const listed = room("a", { conversations: 9, mentions: 2 });
  const pending = room("b", { pending: 4 });
  const urgent = room("c", { urgent: 1 });
  assert.deepEqual(serverActivity([pending]).dots, []);
  assert.deepEqual(serverActivity([listed]).palette, ["#7664e6"]);
  assert.deepEqual(serverActivity([listed, pending]).dots, ["mentions"]);
  assert.deepEqual(serverActivity([listed, urgent, pending]).dots, ["urgent", "mentions"]);
  const cleared = serverActivity([{ ...listed, archived: true }, { ...urgent, channel_type: "roadmap" }]);
  assert.deepEqual(cleared.palette, []);
  assert.deepEqual(cleared.dots, []);
});
