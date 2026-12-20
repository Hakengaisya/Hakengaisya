import assert from "node:assert/strict";
import test from "node:test";
import {
  canExecute,
  canLead,
  channelContribution,
  chooseWork,
  invitationPreview,
  normalizeWork,
  posting,
  teamAccess,
  toggleWork,
  workAccess,
  type WorkSeats,
  workRoles,
  workRolesText,
  workSummary,
} from "../src/workRoles.ts";

test("invitation previews combine pending edits and respect an explicitly empty Work list", () => {
  const group = {id:"A",name:"Staff",color:"blue" as const,server_id:"home",revision:4,access_ids:["member"]};
  const edits = (id:string,assign=true) => ({id,revision:4,assign});
  const groups = [
    {...group,work:[],speech:"silent" as const,wake:"mentions" as const},
    {...group,id:"B",work:["plan" as const],access_ids:[],speech:"addressed" as const},
    {...group,id:"C",work:["review" as const],access_ids:[],speech:"queue" as const,wake:"priority" as const},
    {...group,id:"D",work:null},
  ];
  const before = structuredClone(groups);
  const limited = invitationPreview("lead",groups,"member",[]);
  assert.deepEqual(limited.work,[]);
  assert.equal(limited.fromGroups,true);
  assert.equal(channelContribution({channel_type:"roadmap"},limited),"Read only");
  assert.equal(channelContribution({channel_type:"work"},limited),"Chat disabled");
  assert.equal(channelContribution({channel_type:"announcement"},limited),"Publish");
  const draft = invitationPreview("worker",groups,"member",[edits("B"),edits("C")]);
  assert.deepEqual(draft.work,["plan","review"]);
  assert.equal(draft.wake,"priority");
  assert.equal(channelContribution({channel_type:"work"},draft),"Speaking queue");
  assert.equal(channelContribution({channel_type:"roadmap"},draft),"Read & edit");
  assert.equal(channelContribution({channel_type:"announcement",comments_enabled:true},draft),"Read & comment");
  assert.equal(channelContribution({channel_type:"announcement",feed:{source:"",shared:true,purpose:"progress"}},limited),"Read only");
  assert.equal(channelContribution({channel_type:"review",feed:{source:"a",purpose:"review"}},draft),"Read only");
  const reset = invitationPreview("worker",groups,"member",[edits("A",false)]);
  assert.deepEqual(reset.work,["execute","review"]);
  assert.equal(reset.fromGroups,false);
  assert.equal(channelContribution({channel_type:"announcement"},reset),"Read only");
  assert.equal(channelContribution({channel_type:"work"},reset),"Read & post");
  assert.deepEqual(invitationPreview("lead",groups,undefined,[]).work,workRoles.map(r=>r.role));
  assert.equal(invitationPreview("worker",groups,undefined,[{...edits("B"),revision:3}]).stale,true);
  assert.equal(invitationPreview("worker",groups,undefined,[edits("removed")]).stale,true);
  assert.deepEqual(groups,before);
});

test("saved channel labels match the same invitation preview", () => {
  for (const level of ["worker","lead"] as const) {
    const grant = invitationPreview(level,[],undefined,[]);
    for (const channel_type of ["roadmap","announcement","review","work"] as const) {
      const channel = {channel_type,comments_enabled:true};
      const writable = level === "lead" || channel_type === "review" || channel_type === "work";
      assert.equal(channelContribution(channel,grant),posting(grant,{...channel,writable,muted:false}));
    }
  }
});

test("work roles list the contract roles in order", () => {
  assert.deepEqual(
    workRoles.map((r) => [r.role, r.label]),
    [
      ["plan", "Plan"],
      ["execute", "Execute"],
      ["review", "Review"],
      ["dispatch", "Dispatch"],
    ],
  );
});

test("planning can widen a worker or be revoked from a Lead without changing rank", () => {
  const plan = workAccess({ role: "worker", work: ["plan"] });
  assert.equal(plan.plan, true);
  assert.equal(plan.intake, false);
  assert.equal(workAccess({ role: "worker", work: ["plan", "execute"] }).intake, true);
  const reduced = workAccess({ role: "lead", work: ["execute", "review"] });
  assert.equal(reduced.plan, false);
  assert.equal(reduced.intake, false);
  assert.equal(reduced.execute, true);
  assert.equal(reduced.dispatch, false);
  assert.equal(workAccess({ role: "lead", work: [] }).execute, false);
});

test("the same team position permits different actions after a role change", () => {
  const planner = workAccess({ role: "worker", work: ["plan"] });
  const dispatcher = workAccess({ role: "worker", work: ["dispatch"] });
  const own = teamAccess(planner, true, false);
  assert.ok(own.plan && own.revise && !own.remove && !own.dispatch);
  const parent = teamAccess(planner, false, true);
  assert.ok(parent.plan && parent.remove && !parent.revise && !parent.dispatch);
  const assigning = teamAccess(dispatcher, true, false);
  assert.ok(assigning.dispatch && !assigning.plan && !assigning.capacity);
  const supervising = teamAccess(dispatcher, false, true);
  assert.ok(supervising.capacity && !supervising.dispatch && !supervising.plan);
  assert.equal(teamAccess(planner, false, false).plan, false);
});

test("appointment and assignment choices follow current seat grants independently", () => {
  const board: WorkSeats = {
    invited_seats: ["planner", "lead", "reviewer"],
    lead_seats: ["lead"],
    work_roles: { planner: ["plan"], lead: ["execute"], reviewer: ["review"] },
  };
  assert.ok(canLead(board, "planner") && !canExecute(board, "planner"));
  assert.ok(!canLead(board, "lead") && canExecute(board, "lead"));
  assert.ok(!canLead(board, "reviewer") && !canExecute(board, "reviewer"));
  assert.ok(canLead(board, "local") && canExecute(board, "local"));
  board.work_roles = { lead: ["dispatch"] };
  assert.ok(canLead(board, "lead") && !canExecute(board, "lead"));
  assert.equal(canLead(board, "planner"), false);
});

test("missing or null work is not set; an empty set stays set", () => {
  assert.equal(normalizeWork(undefined), undefined);
  assert.equal(normalizeWork(null), undefined);
  assert.deepEqual(normalizeWork([]), []);
});

test("normalization drops duplicates and unknown roles and keeps contract order", () => {
  assert.deepEqual(normalizeWork(["dispatch", "plan", "dispatch", "sign", "review"]), ["plan", "review", "dispatch"]);
});

test("choosing roles pre-selects execute and review only when nothing is set", () => {
  assert.deepEqual(chooseWork(undefined), ["execute", "review"]);
  assert.deepEqual(chooseWork(null), ["execute", "review"]);
  assert.deepEqual(chooseWork([]), []);
  assert.deepEqual(chooseWork(["dispatch", "plan"]), ["plan", "dispatch"]);
  // The pre-selection is a fresh array each time.
  chooseWork(undefined).push("plan");
  assert.deepEqual(chooseWork(undefined), ["execute", "review"]);
});

test("toggling keeps order, ignores repeats and may empty the set", () => {
  assert.deepEqual(toggleWork(["review"], "plan", true), ["plan", "review"]);
  assert.deepEqual(toggleWork(["plan", "review"], "plan", true), ["plan", "review"]);
  assert.deepEqual(toggleWork(["review"], "review", false), []);
  assert.deepEqual(toggleWork(undefined, "dispatch", true), ["execute", "review", "dispatch"]);
});

test("group summaries name set roles, say none for an empty set and hide unset work", () => {
  assert.equal(workSummary(["review", "plan"]), "Work · plan, review");
  assert.equal(workSummary([]), "Work · none");
  assert.equal(workSummary(undefined), undefined);
  assert.equal(workSummary(null), undefined);
});

test("resolved invitation roles use labels in contract order", () => {
  assert.equal(workRolesText(["dispatch", "execute", "plan", "review"]), "Work roles: Plan, Execute, Review, Dispatch");
  assert.equal(workRolesText(["review", "execute"]), "Work roles: Execute, Review");
  assert.equal(workRolesText([]), "Work roles: None");
  assert.equal(workRolesText(undefined), undefined);
});
