import test from "node:test";
import assert from "node:assert/strict";
import {
  cost,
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
