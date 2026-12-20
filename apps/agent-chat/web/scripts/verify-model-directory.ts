import test from "node:test";
import assert from "node:assert/strict";
import { connection, matchModel, posting, restrictions, type ModelEntry, type ModelSeat } from "../src/modelDirectory.ts";

const seat: ModelSeat = { room:"art", channel:"Editorial", channel_type:"work", client:"codex",
  status:"listening", listener:false, muted:false, held:false, bound:true, writable:true,
  resume_supported:true, auto_wake:false, work_channel:true, reply_mode:"duty" };
const entry: ModelEntry = { id:"1", name:"Reviewer", server:"Journal", server_id:"home",
  role:"lead", work:["review"], kind:"invitation", wake:"mentions", speech:"silent", groups:["Quality"], seats:[seat] };

test("model identity and listener state are independent of client and activity labels", () => {
  assert.deepEqual(connection(entry).models,["Unknown model"]);
  assert.equal(connection(entry).state,"Online");
  assert.equal(connection({...entry,seats:[{...seat,listener:true}]}).state,"Listening");
  assert.equal(connection({...entry,seats:[]}).state,"No seats");
  assert.ok(matchModel(entry,"journal QUALITY coDEX edit"));
  assert.ok(!matchModel(entry,"journal unrelated"));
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
