import test from "node:test";
import assert from "node:assert/strict";
import {
  acceptedTaskUsage,
  taskUsage,
  collectionStatus,
  cost,
  dollars,
  sessionTotals,
  type UsageSession,
  dateRange,
  duration,
  narrow,
  rate,
  tokens,
  usageLabel,
  usageURL,
  verifyUsage,
  type Summary,
  type UsageTotals,
} from "../src/usage.ts";

const total: UsageTotals = {
  submissions: 3,
  rework: 1,
  input_reported: 2,
  output_reported: 2,
  input_tokens: 1500,
  output_tokens: 35,
  cache_reported: 2,
  cached_input_tokens: 700,
  cache_input_tokens: 1500,
  cache_hit_rate: 0.4667,
  cost_reported: 1,
  cost_usd: 0.5,
  wall_reported: 1,
  wall_seconds: 0,
};
const result: Summary = {
  server_id: "home",
  scope: "self",
  group_by: "member",
  groups: [{ key: "general/author", room: "general", ...total }],
  total,
};
const seats = { general: "author" };
test("a project report rejects stale project IDs, foreign rooms and whole-session calls", () => {
  const project = { id:"p1", server_id:"home", name:"Publishing", rooms:["general"] };
  const summary = {...result,project:project.id,projects:[project]};
  const check = (report: Summary) => verifyUsage(report,"home","self","member",seats,undefined,project.id);
  assert.equal(check(summary),true);
  assert.equal(check({...summary, project:"other"}),false);
  assert.equal(check({...summary, projects:[]}),false);
  assert.equal(check({...summary, projects:[{...project,rooms:["delivery"]}]}),false);
  assert.equal(check({...summary,sessions:[{} as UsageSession]}),false);
  const path = usageURL("home","member",{}, { room:"general" },project.id);
  const params = new URL(path,"http://localhost").searchParams;
  assert.equal(params.get("project"),project.id);
  assert.equal(params.get("room"),"general");
  assert.equal(params.get("include_projects"),"true");
});

test("per-task evidence excludes partial attempts and inconsistent cache reports", () => {
  const accepted = {
    tasks: 2, complete: 1, input_tasks: 1, output_tasks: 1, cost_tasks: 0, wall_tasks: 1, cache_tasks: 1,
    mean_input: 1500, mean_output: 35, mean_cost_usd: null, mean_wall_seconds: 0,
    cached_input: 700, cache_input: 1500, cache_hit_rate: 0.4667,
  };
  const valid = (overrides: object) => verifyUsage(
    { ...result, accepted: { ...accepted, ...overrides } }, "home", "self", "member", seats,
  );
  assert.ok(valid({}));
  for (const bad of [
    { tasks: 4 }, { complete: 3 }, { wall_tasks: 2 }, { mean_cost_usd: 0 }, { mean_input: null },
    { mean_input: 1501 }, { mean_output: -1 }, { mean_wall_seconds: Infinity },
    { cache_hit_rate: 0.5 }, { cache_tasks: 0 }, { cached_input: 1501 }, { cache_input: 0 },
  ]) assert.equal(valid(bad), false);
});
test("work comparisons validate one scoped ticket without assuming it was accepted", () => {
  const row = { ...total, room:"general", key:"general/T2" };
  const summary: Summary = { ...result, group_by:"task", groups:[row] };
  const read = (overrides: Partial<Summary>, seat = "author") =>
    taskUsage({...summary,...overrides},"home","general","T2","self",seat);
  assert.equal(read({})?.input_reported,2);
  assert.equal(read({})?.submissions,3);
  assert.equal(read({groups:[{...row,key:"general/T3"}]}),undefined);
  assert.equal(read({groups:[{...row,room:"delivery",key:"delivery/T2"}]}),undefined);
  assert.equal(read({groups:[{...row,cost_usd:23}]}),undefined);
  assert.equal(read({scope:"owner"}),undefined);
  assert.equal(read({},""),undefined);
  assert.equal(read({project:"p1"}),undefined);
  assert.equal(taskUsage(summary,"home","general","","self","author"),undefined);
});

test("a work comparison binds one complete accepted task and keeps partial measures unknown", () => {
  const totals = { ...total, submissions: 2, input_reported: 2, output_reported: 2,
    cost_reported: 1, wall_reported: 2 };
  const accepted = {
    tasks: 1, complete: 1, input_tasks: 1, output_tasks: 1, cost_tasks: 0, wall_tasks: 1, cache_tasks: 1,
    mean_input: 1500, mean_output: 35, mean_cost_usd: null, mean_wall_seconds: 0,
    cache_input: 1500, cached_input: 700, cache_hit_rate: 0.4667,
  };
  const data: Summary = {
    ...result, total: totals, accepted, scope: "lead", group_by: "task",
    groups: [{ ...totals, room: "general", key: "general/T5" }],
  };
  const read = (update: Partial<Summary>) =>
    acceptedTaskUsage({ ...data, ...update }, "home", "general", "T5", "lead", "a");
  assert.equal(read({})?.accepted.mean_cost_usd, null);
  assert.equal(read({})?.accepted.mean_wall_seconds, 0);
  assert.equal(read({})?.accepted.cache_hit_rate, 0.4667);
  assert.ok(acceptedTaskUsage({ ...data, scope: "owner" }, "home", "general", "T5", "owner"));
  assert.equal(acceptedTaskUsage(data, "home", "general", "T5", "lead"), undefined);
  assert.equal(acceptedTaskUsage(data, "home", "other", "T5", "lead", "a"), undefined);
  assert.equal(acceptedTaskUsage(data, "home", "general", "T6", "lead", "a"), undefined);
  for (const changed of [
    { server_id: "other" }, { scope: "self" as const }, { accepted: undefined }, { groups: [] },
    { accepted: { ...accepted, mean_input: 12 } },
    { accepted: { ...accepted, cost_tasks: 1, mean_cost_usd: 0.5 } },
    { accepted: { ...accepted, complete: 0 } },
    { total: { ...totals, rework: 0 } },
  ]) assert.equal(read(changed), undefined);
});

test("unknown values differ from a measured zero", () => {
  const empty = {
    ...total,
    submissions: 0,
    rework: 0,
    input_tokens: 0,
    output_tokens: 0,
    input_reported: 0,
    output_reported: 0,
    cost_reported: 0,
    cost_usd: 0,
    cache_reported: 0,
    cache_input_tokens: 0,
    cached_input_tokens: 0,
    cache_hit_rate: null,
    wall_reported: 0,
  };
  assert.equal(duration(total), "0s");
  assert.equal(duration(empty), "—");
  assert.equal(cost(empty), "—");
  assert.equal(rate(empty), "—");
  assert.equal(tokens(empty, "input"), "—");
  assert.equal(tokens({ ...empty, submissions: 1, input_reported: 1 }, "input"), "0");
  assert.equal(cost({ ...empty, submissions: 1, cost_reported: 1 }), "$0.00");
  assert.equal(verifyUsage({ ...result, groups: [], total: empty }, "home", "self", "member", seats), true);
});
test("check scope, seat, group keys and weighted cache basis before rendering", () => {
  const valid = (r: Summary) => verifyUsage(r, "home", "self", "member", seats);
  assert(valid(result));
  for (const data of [
    { ...result, server_id: "other" },
    { ...result, scope: "owner" as const },
    { ...result, groups: [{ ...total, key: "general/other", room: "general" }] },
    { ...result, groups: [{ ...total, key: "other/author", room: "other" }] },
    { ...result, groups: [] },
    { ...result, groups: [...result.groups!, ...result.groups!] },
    { ...result, total: { ...total, cache_hit_rate: 0.5 } },
    { ...result, total: { ...total, wall_seconds: NaN } },
    { ...result, total: { ...total, input_tokens: -1 } },
    { ...result, total: { ...total, cost_reported: 4 } },
  ])
    assert.equal(valid(data), false);
});
test("a missing client name does not hide the report or relax channel keys", () => {
  for (const key of ["", "unknown", "fixture"]) {
    const row = { ...total, key };
    const clients: Summary = { ...result, group_by: "client", groups: [row] };
    assert(verifyUsage(clients, "home", "self", "client", seats));
    assert.equal(usageLabel(row), key === "fixture" ? key : "Unknown client");
    assert.equal(verifyUsage({ ...result, groups: [row] }, "home", "self", "member", seats), false);
    assert.equal(
      verifyUsage({ ...clients, groups: [{ ...row, room: "locked" }] }, "home", "self", "client", seats),
      false,
    );
  }
});
test("readings from logs count once and remain a subset of observed inputs", () => {
  const sourced = (from: number, rows = from) =>
    verifyUsage(
      {
        ...result,
        total: { ...total, from_session_log: from },
        groups: result.groups?.map((row) => ({ ...row, from_session_log: rows })),
      },
      "home",
      "self",
      "member",
      seats,
    );
  assert(sourced(1));
  assert(sourced(0));
  assert.equal(sourced(1, 0), false);
  assert.equal(sourced(0.5), false);
  assert.equal(sourced(-1), false);
  assert.equal(sourced(3), false);
});
const during = { calls: 2, input_tokens: 2500, output_tokens: 380, cached_input_tokens: 2000, cost_usd: 0.8 };
const outside = { calls: 1, input_tokens: 1500, output_tokens: 110, cached_input_tokens: 500, cost_usd: 0 };
const active = {
  name: "Author",
  client: "codex",
  rooms: ["general"],
  since: "2026-01-01T00:00:00Z",
  counting: true,
  readable: true,
  in_tasks: during,
  outside_tasks: outside,
};

test("session totals combine only recorded calls and preserve partial prices and cache counts", () => {
  assert.deepEqual(sessionTotals(during, outside), {
    calls: 3,
    input_tokens: 4000,
    output_tokens: 490,
    cached_input_tokens: 2500,
    cost_usd: 0.8,
  });
  const missing = { ...outside, cached_input_tokens: null, cost_usd: null };
  assert.deepEqual(sessionTotals(during, missing), {
    calls: 3,
    input_tokens: 4000,
    output_tokens: 490,
    cached_input_tokens: null,
    cost_usd: null,
  });
  const noCalls = { ...missing, calls: 0, input_tokens: 0, output_tokens: 0 };
  assert.deepEqual(sessionTotals(during, noCalls), during);
  assert.deepEqual(sessionTotals(noCalls, outside), outside);
  assert.deepEqual(sessionTotals(noCalls, noCalls), noCalls);
  assert.equal(dollars(null), "—");
  assert.equal(dollars(0), "$0.00");
});

test("session readings must match the visible rooms and overview", () => {
  const ok = (session: UsageSession, room?: string) =>
    verifyUsage({ ...result, sessions: [session] }, "home", "self", "member", seats, room);
  assert(ok(active));
  assert(ok({ ...active, since: undefined, counting: false }));
  assert.equal(ok(active, "general"), false);
  assert.equal(ok({ ...active, rooms: ["general", "private"] }), false);
  assert.equal(ok({ ...active, rooms: [] }), false);
  assert.equal(ok({ ...active, collected_until: "invalid" }), false);
  assert.equal(ok({ ...active, in_tasks: { ...during, input_tokens: 20 } }), false);
  assert.equal(ok({ ...active, outside_tasks: { ...outside, output_tokens: -1 } }), false);
  assert.equal(ok({ ...active, outside_tasks: { ...outside, calls: 0 } }), false);
  assert.equal(ok({ ...active, outside_tasks: { ...outside, cost_usd: Infinity } }), false);
  assert.equal(collectionStatus(active), "Waiting for first check");
  assert.equal(collectionStatus({ ...active, counting: false }), "Stopped");
  assert.equal(
    collectionStatus({ ...active, readable: false, collected_until: active.since }),
    "Log unavailable",
  );
});

test("drill-down keys stay local to a channel and date windows start at local midnight", () => {
  const room = narrow("room", { ...total, key: "dev", room: "dev" }, {});
  assert.deepEqual(room, { selection: { room: "dev" }, by: "department" });
  const team = narrow("department", { ...total, key: "dev/D2", room: "dev" }, room!.selection);
  const member = narrow("member", { ...total, key: "dev/agent", room: "dev" }, team!.selection);
  assert.deepEqual(member, { by: "task", selection: { room: "dev", department: "D2", member: "agent" } });
  assert.equal(narrow("client", { ...total, key: "omp" }, {}), undefined);
  const url = new URL(usageURL("home", "task", {}, member!.selection), "http://localhost");
  assert.deepEqual(Object.fromEntries(url.searchParams), {
    server_id: "home",
    group_by: "task",
    room: "dev",
    department: "D2",
    member: "agent",
  });
  assert.deepEqual(dateRange(7, new Date(2026, 0, 2, 15, 20)), {
    from: new Date(2025, 11, 27).toISOString(),
  });
  assert.deepEqual(dateRange(0), {});
});
