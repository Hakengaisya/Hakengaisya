import assert from "node:assert/strict";
import test from "node:test";
import { describePlan } from "../src/upcomingWork.ts";

const plan = { title:"Review proof", worker:"W", department:"D1", listening:true, reason:"ready" };
test("incoming briefs separate readiness from listening and start authority", () => {
  assert.equal(describePlan({...plan,listening:false}).ready,true);
  assert.match(describePlan(plan).hint,/must still start/);
  for (const reason of ["worker_busy","worker_missing_execute","planner_offline","source_changed","queued","write_conflict","new_reason"]) {
    const description = describePlan({...plan,reason});
    assert.equal(description.ready,false);
    assert.ok(description.hint);
  }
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
