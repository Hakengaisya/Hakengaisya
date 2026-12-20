import test from "node:test";
import { posting } from "../src/workRoles.ts";
import assert from "node:assert/strict";
import { connection, handoffRoom, matchModel, removalPreview, restrictions, turnUsage, workload, workSummary, type ModelEntry, type ModelSeat } from "../src/modelDirectory.ts";

const seat: ModelSeat = { room:"art", channel:"Editorial", channel_type:"work", client:"codex",
  status:"listening", listener:false, muted:false, held:false, bound:true, writable:true,
  resume_supported:true, auto_wake:false, work_channel:true, reply_mode:"duty" };
const entry: ModelEntry = { id:"1", name:"Reviewer", server:"Journal", server_id:"home",
  role:"lead", work:["review"], kind:"invitation", wake:"mentions", speech:"silent", groups:["Quality"], seats:[seat] };

test("removing one direct channel affects its dedicated feeds and preserves the shared pair", () => {
  const active:ModelSeat = {...seat,access_kind:"direct",positions:["director","lead"],tasks:{
    assigned:0,working:1,stopping:0,reserved:0,submitted:1,reviews:1}};
  const direct:ModelSeat = {...active,room:"proof",positions:[],tasks:{...active.tasks!,working:0,submitted:0,reviews:0}};
  const feed = (room:string,source_room?:string):ModelSeat => ({...seat,room,source_room,
    access_kind:source_room ? "project_feed" : "shared_feed",work_channel:false});
  const seats = [active,direct,feed("notes","art"),feed("qa","art"),feed("other","proof"),feed("progress"),feed("review")];
  const before = structuredClone(seats);
  const e = {...entry,seats};
  const scope = removalPreview(e,"art");
  assert.deepEqual(scope?.lost.map(s => s.room),["art","notes","qa"]);
  assert.deepEqual(scope?.retained.map(s => s.room),["proof","other","progress","review"]);
  assert.deepEqual(scope?.review,[active]);
  assert.deepEqual(removalPreview(e,"proof")?.review,[]);
  assert.deepEqual(removalPreview(e)?.lost,seats);
  assert.deepEqual(removalPreview(e)?.retained,[]);
  for (const id of ["progress","notes","another-server"]) assert.equal(removalPreview(e,id),undefined);
  assert.equal(removalPreview({...e,kind:"local"}),undefined);
  assert.equal(removalPreview({...e,seats:[active]},"art"),undefined);
  assert.equal(removalPreview({...e,seats:[active,active]}),undefined);
  assert.equal(removalPreview({...e,seats:[active,feed("stale","absent")]}),undefined);
  assert.equal(removalPreview(entry),undefined);
  assert.deepEqual(seats,before);
});

test("handoff links match a current board by server and room, never by title", () => {
  const direct:ModelSeat = {...seat,access_kind:"direct",positions:["lead"]};
  const current = {...entry,seats:[direct]};
  const board = {slug:direct.room,server_id:entry.server_id,channel_type:"work" as const,archived:false};
  assert.equal(handoffRoom(current,direct,[board]),board.slug);
  assert.equal(handoffRoom(current,direct,[]),undefined);
  assert.equal(handoffRoom(current,direct,[board,board]),undefined);
  assert.equal(handoffRoom({...current,kind:"local"},direct,[board]),undefined);
  assert.equal(handoffRoom({...current,server_id:"outside"},direct,[board]),undefined);
  assert.equal(handoffRoom({...current,seats:[]},direct,[board]),undefined);
  for (const changed of [{archived:true},{slug:"other"},{server_id:"private"},{channel_type:"review" as const},
    {feed:{source:direct.room,purpose:"progress" as const}}]) {
    assert.equal(handoffRoom(current,direct,[{...board,...changed}]),undefined);
  }
  for (const channel_type of ["discussion","management","review","work","announcement","roadmap"] as const) {
    const target = {...direct,channel_type};
    assert.equal(handoffRoom({...current,seats:[target]},target,[{...board,channel_type}]),
      channel_type === "roadmap" || channel_type === "announcement" ? undefined : board.slug);
  }
  for (const changed of [{access_kind:"project_feed" as const},{access_kind:"shared_feed" as const},
    {source_room:"other"},{work_channel:false}]) {
    const target = {...direct,...changed};
    assert.equal(handoffRoom({...current,seats:[target]},target,[board]),undefined);
  }
});

test("an idle leadership position and unknown Work status still need inspection", () => {
  const blank:ModelSeat = {...seat,access_kind:"direct",tasks:{assigned:0,working:0,stopping:0,reserved:0,submitted:0,reviews:0}};
  const leader:ModelSeat = {...blank,room:"lead",positions:["director","lead"]};
  const unknown = {...blank,room:"pending",tasks:undefined};
  assert.deepEqual(removalPreview({...entry,seats:[blank,leader,unknown]})?.review,[leader,unknown]);
});

test("model identity and listener state are independent of client and activity labels", () => {
  assert.deepEqual(connection(entry).models,["Unknown model"]);
  assert.equal(connection(entry).state,"Online");
  assert.equal(connection({...entry,seats:[{...seat,listener:true}]}).state,"Listening");
  assert.equal(connection({...entry,seats:[]}).state,"No seats");
  assert.ok(matchModel(entry,"journal QUALITY coDEX edit"));
  assert.ok(!matchModel(entry,"journal unrelated"));
});

test("workload and channel limits do not depend on the presence label", () => {
  const empty = {assigned:0,working:0,stopping:0,reserved:0,submitted:0,reviews:0};
  const busy = {...seat,listener:true,turns_used:4,turn_limit:12,tasks:{...empty,working:1,submitted:2,reviews:1}};
  assert.equal(workSummary(seat),"Work status unknown");
  assert.equal(workSummary({...seat,work_channel:false}),"");
  assert.equal(workSummary({...seat,tasks:empty}),"No open assignments");
  assert.equal(workload([busy,seat]),"1 reserved · 2 submitted · 1 to review");
  assert.equal(workload([{...seat,tasks:empty}]),"");
  assert.equal(workSummary(busy),"1 working · 2 submitted · 1 to review");
  assert.equal(connection({...entry,seats:[busy]}).state,"Listening");
  assert.equal(turnUsage(busy),"Channel turns · 4 of 12");
  assert.equal(turnUsage({...busy,turn_limit:0}),"Channel turns · 4 used · No limit");
  assert.equal(turnUsage(seat),"Turn limit unknown");
  assert.ok(matchModel({...entry,seats:[busy]},"journal submitted"));
});

test("published access distinguishes feeds, comments, roadmap edits and posting restrictions", () => {
  const announcement = {...seat,channel_type:"announcement",comments_enabled:true};
  for (const access_kind of ["project_feed","shared_feed"] as const) {
    assert.equal(posting(entry,{...announcement,access_kind}),"Read only");
    assert.equal(posting(entry,{...seat,channel_type:"review",access_kind}),"Read only");
  }
  assert.equal(posting(entry,announcement),"Publish");
  assert.equal(posting(entry,{...announcement,writable:false}),"Read & comment");
  assert.equal(posting(entry,{...announcement,writable:false,muted:true}),"Muted");
  assert.equal(posting(entry,{...announcement,writable:false,comments_enabled:false}),"Read only");
  assert.equal(posting(entry,{...seat,channel_type:"roadmap"}),"Read & edit");
  assert.equal(posting({...entry,speech:"queue"},seat),"Speaking queue");
  assert.equal(posting({...entry,speech:"free"},seat),"Read & post");
  assert.equal(posting({...entry,speech:"unknown"},seat),"Chat access unknown");
});

test("work eligibility is not inferred from an invitation level or requested model", () => {
  assert.equal(posting(entry,seat),"Chat disabled");
  assert.equal(posting(entry,{...seat,writable:false}),"Read only");
  assert.equal(posting({...entry,speech:"addressed"},seat),"Replies only");
  assert.deepEqual(restrictions(entry,seat),["No execution role","Auto-wake off"]);
  const local: ModelEntry = {...entry,kind:"local",seats:[{...seat,model:"demo-model"}]};
  assert.ok(matchModel(local,"demo-model"));
  assert.ok(restrictions(local,local.seats[0]).includes("Chat only"));
  const paused = {...seat,held:true,muted:true,status:"offline"};
  assert.ok(restrictions(entry,paused).includes("Channel on hold"));
  assert.ok(restrictions(entry,paused).includes("Offline"));
});
