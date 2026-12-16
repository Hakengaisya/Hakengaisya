import assert from "node:assert/strict";
import test from "node:test";
import { normalizeDisputeSpec } from "../../../../lib/company-dispute.ts";
import {
  buildAddCheck,
  buildDisputeOpen,
  competingReviewer,
  defaultDispute,
  describeRun,
  disputeView,
  emptyOpenFields,
  ownerAction,
  ownerActions,
  proposalTaskActions,
  spikeTasks,
  verdictOptions,
  type CheckFields,
  type Dispute,
  type EvidenceRun,
  type OpenFields,
  type ProposalJob,
} from "../src/disputes.ts";

const alpha = "b".repeat(40);
const beta = "c".repeat(40);
const observed = (exit: number, metrics: Record<string, number> = {}, stale = false) => ({
  exit,
  timed_out: false,
  metrics,
  stdout_sha256: "0".repeat(64),
  duration_ms: 120,
  ...(stale ? { stale: true } : {}),
});
const run = (
  id: string,
  kind: EvidenceRun["kind"],
  ref: string,
  job: string,
  check: string,
  status: EvidenceRun["status"],
  result?: { exit: number; holds: boolean; metrics?: Record<string, number>; stale?: boolean },
): EvidenceRun => ({
  id,
  kind,
  ref,
  job,
  commit: job === "T10a" ? alpha : beta,
  check,
  status,
  ...(result
    ? {
        observed: observed(result.exit, result.metrics, result.stale),
        ...(result.stale ? {} : { holds: result.holds }),
      }
    : {}),
});
const claim = (id: string, proposal: string, status: Dispute["claims"][number]["status"], check = "build") => ({
  id,
  proposal,
  round: 1,
  text: `Statement ${id}`,
  check,
  expect: { exit: 0 },
  status,
  commit: proposal === "T10a" ? alpha : beta,
});
const jobs: ProposalJob[] = [
  { id: "T10a", title: "Digest choice · BLAKE2b", department: "D2", worker: "alphaDev", state: "working" },
  { id: "T10b", title: "Digest choice · HMAC-SHA256", department: "D3", worker: "betaDev", state: "working" },
  { id: "T10c", title: "Digest choice · CRC", department: "D4", worker: "", state: "cancelled" },
];

test("a competing department cannot review an adopted proposal", () => {
  const tasks = [
    { id: "A", department: "one", worker: "author", dispute: "X" },
    { id: "B", department: "two", worker: "rival", dispute: "X" },
    { id: "C", department: "three", worker: "peer", dispute: "Y" },
  ];
  const teams = [{ id: "two", lead: "supervisor", staff: ["assistant"] }];
  for (const member of ["rival", "supervisor", "assistant"])
    assert.equal(competingReviewer(tasks[0]!, member, tasks, teams), true);
  assert.equal(competingReviewer(tasks[0]!, "peer", tasks, teams), false);
  assert.equal(competingReviewer({ id: "ordinary" }, "rival", tasks, teams), false);
});

function arguing(): Dispute {
  return {
    id: "X10",
    version: 14,
    title: "Digest choice",
    objective: "Payments digests verify and stay fast",
    state: "arguing",
    phase: "rebut",
    round: 2,
    base: { repository: "https://github.com/example/app.git", commit: "a".repeat(40) },
    checks: {
      bench: { argv: ["node", "bench.ts"], timeout_s: 300, description: "Throughput", metric: "ops" },
      build: { argv: ["npm", "run", "build"], timeout_s: 300, description: "Builds" },
      interop: { argv: ["node", "interop.ts"], timeout_s: 60, description: "Reads stored records" },
    },
    rules: { max_rounds: 3, no_shrink_rounds: 2, max_claims: 4, max_rebuttals: 3 },
    proposals: [
      { job: "T10a", commit: alpha },
      { job: "T10b", commit: beta },
      { job: "T10c", withdrawn: true },
    ],
    filed: ["T10a"],
    claims: [
      claim("C1", "T10a", "pending"),
      { ...claim("C2", "T10a", "supported", "bench"), expect: { metric: "ops", op: ">=", value: 1000 } },
      claim("C3", "T10b", "refuted"),
      claim("C4", "T10b", "contested"),
      claim("C5", "T10b", "superseded"),
      claim("C6", "T10a", "withdrawn"),
      claim("C7", "T10a", "unverified"),
      { ...claim("C8", "T10b", "supported"), round: 2, revises: "C5" },
      claim("C9", "T10c", "contested"),
    ],
    rebuttals: [
      {
        id: "B1",
        by: "T10a",
        target: "C4",
        round: 1,
        text: "Old records fail",
        check: "interop",
        expect: { exit_not: 0 },
        status: "valid",
      },
      {
        id: "B2",
        by: "T10a",
        target: "C4",
        round: 1,
        text: "Too slow",
        check: "bench",
        expect: { metric: "ops", op: "<", value: 10 },
        status: "invalid",
      },
    ],
    defenses: [
      {
        id: "F1",
        claim: "C4",
        round: 1,
        text: "Migration converts them",
        check: "build",
        expect: { exit: 0 },
        status: "holds",
      },
      {
        id: "F2",
        claim: "C4",
        round: 1,
        text: "Measured on the old commit",
        check: "build",
        expect: { exit: 0 },
        status: "moot",
      },
    ],
    runs: [
      run("R1", "claim", "C1", "T10a", "build", "pending"),
      run("R2", "claim", "C2", "T10a", "bench", "done", { exit: 0, holds: true, metrics: { ops: 1200 } }),
      run("R3", "claim", "C3", "T10b", "build", "done", { exit: 1, holds: false }),
      run("R4", "claim", "C4", "T10b", "build", "done", { exit: 0, holds: true }),
      run("R5", "rebuttal", "B1", "T10b", "interop", "done", { exit: 2, holds: true }),
      run("R6", "defense", "F1", "T10b", "build", "done", { exit: 0, holds: true }),
      run("R7", "claim", "C7", "T10a", "build", "stale", { exit: 0, holds: true, stale: true }),
      run("R8", "claim", "C3", "T10b", "build", "abandoned"),
    ],
    history: [{ round: 1, open_points: 2 }],
  };
}

function decided(): Dispute {
  const d = arguing();
  d.state = "adopted";
  d.version = 20;
  d.filed = [];
  d.runs = d.runs.filter((r) => r.status !== "pending");
  d.claims = d.claims.map((c) => (c.status === "pending" ? { ...c, status: "unverified" } : c));
  d.history = [
    { round: 1, open_points: 2 },
    { round: 2, open_points: 1, stop: "max_rounds" },
  ];
  d.checks.bench = { ...d.checks.bench!, better: "higher" };
  d.checks.latency = { argv: ["node", "latency.ts"], timeout_s: 60, description: "Latency", metric: "ms", better: "lower" };
  const counts = { pending: 0, supported: 1, refuted: 0, contested: 0, superseded: 0, withdrawn: 1, unverified: 2 };
  d.package = {
    stop: "max_rounds",
    round: 2,
    proposals: [
      { job: "T10a", commit: alpha, withdrawn: false, counts, score: 2, metric_wins: 1 },
      {
        job: "T10b",
        commit: beta,
        withdrawn: false,
        counts: { ...counts, supported: 1, refuted: 1, contested: 1, superseded: 1, withdrawn: 0, unverified: 0 },
        score: 0,
        metric_wins: 0,
      },
      {
        job: "T10c",
        withdrawn: true,
        counts: { ...counts, supported: 0, withdrawn: 0, unverified: 0 },
        score: 0,
        metric_wins: 0,
      },
    ],
    // T10b never measured latency, so that ranked check has no leader.
    metrics: [
      {
        check: "bench",
        metric: "ops",
        better: "higher",
        values: [
          { job: "T10a", value: 1200, run: "R2" },
          { job: "T10b", value: 900, run: "R9" },
        ],
        leader: "T10a",
      },
      { check: "latency", metric: "ms", better: "lower", values: [{ job: "T10a", value: 3.5, run: "R10" }] },
    ],
    open_points: [{ claim: "C4", proposal: "T10b", rebuttals: ["B1"], defenses: ["F1"] }],
    recommendation: { outcome: "adopt", proposal: "T10a", reason: "Highest score (2) with no open points" },
  };
  d.verdict = {
    outcome: "adopt",
    proposal: "T10a",
    rationale: "Faster and the interop gap is covered by the migration.",
    by: "human_work",
    revision: 31,
    dissent: [{ job: "T10b", claims: [{ id: "C4", text: "Statement C4", check: "build", status: "contested" }] }],
    spikes: [{ claim: "C4", question: 'Resolve C4 of T10b: "Statement C4" holds on build but valid rebuttals (B1 on interop) contradict it' }],
  };
  return d;
}

test("an arguing dispute shows every claim status, its latest runs, valid rebuttals and open points", () => {
  const v = disputeView(arguing(), jobs);
  assert.equal(v.status, "Round 2 of 3 · rebuttals");
  assert.deepEqual(
    v.proposals.map((p) => [p.job, p.title, p.department, p.commit?.[0], p.withdrawn, p.owes, p.score]),
    [
      ["T10a", "BLAKE2b", "D2", "b", false, false, 1],
      ["T10b", "HMAC-SHA256", "D3", "c", false, true, 0],
      ["T10c", "CRC", "D4", undefined, true, false, 0],
    ],
  );
  const claims = new Map(v.proposals.flatMap((p) => p.claims).map((c) => [c.id, c]));
  assert.deepEqual(
    ["C1", "C2", "C3", "C4", "C5", "C6", "C7", "C8"].map((id) => claims.get(id)?.status),
    ["pending", "supported", "refuted", "contested", "superseded", "withdrawn", "unverified", "supported"],
  );
  const supported = claims.get("C2");
  assert.equal(supported?.expect, "ops >= 1000");
  assert.equal(supported?.checkDescription, "Throughput");
  assert.equal(describeRun(supported!.run!), "R2 holds · exit 0 · ops=1200");
  assert.equal(describeRun(claims.get("C1")!.run!), "R1 running");
  // The abandoned re-run is the latest run of C3, so it is what the desk shows.
  assert.equal(describeRun(claims.get("C3")!.run!), "R8 abandoned");
  const stale = claims.get("C7")!.run!;
  assert.equal(stale.exit, undefined);
  assert.equal(describeRun(stale), "R7 stale worktree");
  assert.equal(claims.get("C8")?.revises, "C5");
  const contested = claims.get("C4")!;
  assert.deepEqual(
    contested.rebuttals.map((b) => [b.id, b.by, b.check, b.checkDescription, b.expect, describeRun(b.run!)]),
    [["B1", "T10a", "interop", "Reads stored records", "exit not 0", "R5 holds · exit 2"]],
  );
  assert.deepEqual(
    contested.defenses.map((f) => [f.id, f.status]),
    [["F1", "holds"]],
  );
  // A contested claim of a withdrawn proposal is no open point.
  assert.deepEqual(
    v.openPoints.map((c) => c.id),
    ["C4"],
  );
  assert.deepEqual(v.history, [{ round: 1, openPoints: 2 }]);
  assert.deepEqual(v.actions, { escalate: true, cancel: true, reopen: false, verdict: false, addCheck: true });
  assert.deepEqual(v.options, []);
  assert.equal(v.package, undefined);
  assert.equal(v.verdict, undefined);
});

test("a decided dispute shows the package, verdict, dissent and spikes and allows nothing", () => {
  const v = disputeView(decided(), jobs);
  assert.equal(v.status, "Adopted");
  assert.equal(v.package?.stop, "Round limit reached");
  assert.equal(v.package?.recommendation, "Adopt T10a");
  assert.match(v.package?.reason ?? "", /no open points/);
  assert.deepEqual(
    v.package?.scores.map((s) => [s.job, s.title, s.score, s.counts.refuted, s.withdrawn]),
    [
      ["T10a", "BLAKE2b", 2, 0, false],
      ["T10b", "HMAC-SHA256", 0, 1, false],
      ["T10c", "CRC", 0, 0, true],
    ],
  );
  assert.equal(v.verdict?.label, "Adopted T10a");
  assert.equal(v.verdict?.rationale, "Faster and the interop gap is covered by the migration.");
  assert.deepEqual(
    v.verdict?.dissent.map((e) => [e.job, e.claims.map((c) => c.id)]),
    [["T10b", ["C4"]]],
  );
  assert.equal(v.verdict?.spikes.length, 1);
  assert.match(v.verdict?.spikes[0]?.question ?? "", /B1 on interop/);
  assert.deepEqual(v.history.at(-1), { round: 2, openPoints: 1, stop: "Round limit reached" });
  assert.ok(v.proposals.every((p) => !p.owes));
  assert.deepEqual(v.actions, { escalate: false, cancel: false, reopen: false, verdict: false, addCheck: false });
  assert.deepEqual(v.options, []);
  const split = decided();
  split.state = "split";
  split.verdict = { ...split.verdict!, outcome: "split", proposal: undefined, dissent: [] };
  assert.equal(disputeView(split, jobs).verdict?.label, "Split into spikes");
  assert.equal(defaultDispute([decided(), arguing()]), "X10");
  assert.equal(defaultDispute([split]), "X10");
  assert.equal(defaultDispute([]), undefined);
});

test("the decision package compares metrics per live proposal and marks a leader only when the policy set one", () => {
  const v = disputeView(decided(), jobs);
  // The withdrawn proposal gets no column.
  assert.deepEqual(v.package?.columns, ["T10a", "T10b"]);
  assert.deepEqual(v.package?.metrics, [
    {
      check: "bench",
      metric: "ops",
      direction: "Higher is better",
      values: [
        { job: "T10a", value: 1200, run: "R2", leader: true },
        { job: "T10b", value: 900, run: "R9", leader: false },
      ],
      leader: "T10a",
    },
    {
      check: "latency",
      metric: "ms",
      direction: "Lower is better",
      values: [
        { job: "T10a", value: 3.5, run: "R10", leader: false },
        { job: "T10b", leader: false },
      ],
    },
  ]);
  assert.deepEqual(
    v.package?.scores.map((s) => [s.job, s.score, s.metricWins]),
    [
      ["T10a", 2, 1],
      ["T10b", 0, 0],
      ["T10c", 0, 0],
    ],
  );
  // Proposal cards show the package score once it exists, so the two never disagree.
  assert.deepEqual(
    v.proposals.map((p) => p.score),
    v.package?.scores.map((s) => s.score),
  );
  assert.deepEqual(
    v.checks.map((c) => [c.id, c.metric, c.better]),
    [
      ["bench", "ops", "Higher is better"],
      ["build", undefined, undefined],
      ["interop", undefined, undefined],
      ["latency", "ms", "Lower is better"],
    ],
  );
  // An unranked metric is listed without a leader even if one value is highest.
  const unranked = decided();
  unranked.package!.metrics = [{ ...unranked.package!.metrics![0]!, better: undefined, leader: undefined }];
  assert.deepEqual(
    disputeView(unranked, jobs).package?.metrics.map((m) => [m.direction, m.leader, m.values.map((c) => c.leader)]),
    [["Not ranked", undefined, [false, false]]],
  );
  // A package stored before metric comparison has no metrics and no wins.
  const legacy = decided();
  delete legacy.package!.metrics;
  for (const p of legacy.package!.proposals) delete p.metric_wins;
  const old = disputeView(legacy, jobs).package;
  assert.deepEqual(old?.metrics, []);
  assert.ok(old?.scores.every((s) => s.metricWins === 0));
});

test("spikes of a split verdict link their task or offer a keyed draft, replacing cancelled attempts", () => {
  const split = decided();
  split.state = "split";
  split.verdict = {
    ...split.verdict!,
    outcome: "split",
    proposal: undefined,
    dissent: [],
    spikes: [
      { claim: "C4", question: "Resolve C4" },
      { claim: "C9", question: "Resolve C9 ".repeat(60) },
    ],
  };
  const spike = (id: string, request_id: string, state: string): ProposalJob => ({
    id,
    title: "Spike",
    department: "D2",
    worker: "",
    state,
    request_id,
  });
  // No task yet: both rows offer a first attempt; the title stays within the task limit.
  const fresh = spikeTasks(split, jobs);
  assert.deepEqual(
    fresh.map((s) => [s.claim, s.task, s.draft?.request_id, s.draft?.previous]),
    [
      ["C4", undefined, "spike:X10:C4:1", undefined],
      ["C9", undefined, "spike:X10:C9:1", undefined],
    ],
  );
  assert.equal(fresh[0]?.draft?.title, "Spike X10 C4: Resolve C4");
  assert.match(fresh[0]?.draft?.acceptance ?? "", /C4 holds against its valid rebuttals/);
  assert.equal(fresh[1]?.draft?.title.length, 500);
  // A live task links; a cancelled one is replaced by the next attempt; another dispute's spike is ignored.
  const later = spikeTasks(split, [
    ...jobs,
    spike("T21", "spike:X10:C4:1", "working"),
    spike("T22", "spike:X10:C9:1", "cancelled"),
    spike("T23", "spike:X11:C9:1", "queued"),
  ]);
  assert.deepEqual(
    later.map((s) => [s.claim, s.task, s.draft?.request_id, s.draft?.previous]),
    [
      ["C4", { id: "T21", state: "working" }, undefined, undefined],
      ["C9", undefined, "spike:X10:C9:2", "T22"],
    ],
  );
  // Only a split dispute has spike tasks.
  assert.deepEqual(spikeTasks(decided(), jobs), []);
});

test("owner actions follow the dispute state and carry the reviewed version", () => {
  const at = (state: Dispute["state"], extra: Partial<Dispute> = {}) => ownerActions({ ...arguing(), state, ...extra });
  const pkg = decided().package;
  const verdict = decided().verdict;
  assert.deepEqual(at("arguing"), { escalate: true, cancel: true, reopen: false, verdict: false, addCheck: true });
  assert.deepEqual(at("decision", { package: pkg }), {
    escalate: false,
    cancel: true,
    reopen: false,
    verdict: true,
    addCheck: false,
  });
  assert.deepEqual(at("decision"), { escalate: false, cancel: true, reopen: false, verdict: false, addCheck: false });
  assert.deepEqual(at("deferred", { verdict: { ...verdict!, outcome: "defer" } }), {
    escalate: false,
    cancel: true,
    reopen: true,
    verdict: false,
    addCheck: false,
  });
  for (const state of ["adopted", "split", "cancelled"] as const)
    assert.deepEqual(at(state), { escalate: false, cancel: false, reopen: false, verdict: false, addCheck: false });

  const deciding: Dispute = { ...arguing(), state: "decision", package: pkg, proposals: [...arguing().proposals, { job: "T10d" }] };
  // Withdrawn proposals and proposals without a commit cannot be adopted.
  assert.deepEqual(
    verdictOptions(deciding, jobs).map((o) => [o.value, o.recommended]),
    [
      ["adopt:T10a", true],
      ["adopt:T10b", false],
      ["split", false],
      ["defer", false],
    ],
  );
  assert.equal(verdictOptions(deciding, jobs)[0]?.label, "Adopt T10a · BLAKE2b");

  assert.deepEqual(ownerAction(deciding, "verdict", 14, { choice: "adopt:T10a", rationale: "  Faster.  " }), {
    ok: true,
    payload: { op: "dispute_verdict", dispute: "X10", version: 14, outcome: "adopt", proposal: "T10a", rationale: "Faster." },
  });
  assert.deepEqual(ownerAction(deciding, "verdict", 14, { choice: "split", rationale: "Open points" }), {
    ok: true,
    payload: { op: "dispute_verdict", dispute: "X10", version: 14, outcome: "split", rationale: "Open points" },
  });
  const refused = ownerAction(deciding, "verdict", 14, { choice: "", rationale: " " });
  assert.equal(refused.ok, false);
  assert.deepEqual(Object.keys(refused.ok ? {} : refused.errors).sort(), ["choice", "rationale"]);
  assert.deepEqual(ownerAction(deciding, "reopen", 15), {
    ok: true,
    payload: { op: "dispute_reopen", dispute: "X10", version: 15 },
  });
  assert.deepEqual(ownerAction(deciding, "escalate", 14), { ok: true, payload: { op: "dispute_escalate", dispute: "X10" } });
  assert.deepEqual(ownerAction(deciding, "cancel", 14), { ok: true, payload: { op: "dispute_cancel", dispute: "X10" } });
});

test("proposal tasks offer only the task actions the policy allows", () => {
  const ordinary = { id: "T3" };
  assert.deepEqual(proposalTaskActions([], ordinary), { revise: true, cancel: true, submit: true });
  // While the dispute is argued, a proposal task is never changed, cancelled or submitted.
  assert.deepEqual(proposalTaskActions([arguing()], { id: "T10a", dispute: "X10" }), {
    revise: false,
    cancel: false,
    submit: false,
  });
  // After adoption only the winner goes to review; both may be cancelled, neither revised.
  assert.deepEqual(proposalTaskActions([decided()], { id: "T10a", dispute: "X10" }), {
    revise: false,
    cancel: true,
    submit: true,
  });
  assert.deepEqual(proposalTaskActions([decided()], { id: "T10b", dispute: "X10" }), {
    revise: false,
    cancel: true,
    submit: false,
  });
});

function filled(): OpenFields {
  return {
    ...emptyOpenFields(),
    title: " Digest choice ",
    objective: "Payments digests verify",
    acceptance: "All checks pass",
    repository: "https://github.com/example/app.git",
    commit: "a".repeat(40),
    writes: "src/digest\n\n",
    rules: { max_rounds: "4", no_shrink_rounds: "", max_claims: "", max_rebuttals: "0" },
    checks: [
      { id: "build", argv: "npm\r\n run \n\nbuild\n", description: "Builds", metric: "", better: "", timeout: "" },
      { id: "bench", argv: "node\nbench.ts", description: "Throughput", metric: "ops", better: "", timeout: "60" },
    ],
    proposals: [
      { department: "D2", title: "BLAKE2b", worker: "alphaDev" },
      { department: "D3", title: "HMAC-SHA256", worker: "" },
    ],
  };
}

test("the open form builds the dispute_open action that the policy normalizer accepts", () => {
  const built = buildDisputeOpen(filled());
  assert.ok(built.ok, JSON.stringify(built));
  const payload = built.payload;
  assert.deepEqual(payload, {
    op: "dispute_open",
    title: "Digest choice",
    acceptance: "Payments digests verify · Acceptance: All checks pass",
    base: { repository: "https://github.com/example/app.git", commit: "a".repeat(40) },
    checks: {
      build: { argv: ["npm", "run", "build"], description: "Builds" },
      bench: { argv: ["node", "bench.ts"], description: "Throughput", timeout_s: 60, metric: "ops" },
    },
    rules: { max_rounds: 4, max_rebuttals: 0 },
    proposals: [
      { department: "D2", title: "BLAKE2b", worker: "alphaDev" },
      { department: "D3", title: "HMAC-SHA256" },
    ],
    writes: ["src/digest"],
  });
  const spec = normalizeDisputeSpec(payload);
  assert.deepEqual(spec.checks.build, { argv: ["npm", "run", "build"], timeout_s: 300, description: "Builds" });
  assert.deepEqual(spec.checks.bench, { argv: ["node", "bench.ts"], timeout_s: 60, description: "Throughput", metric: "ops" });
  assert.deepEqual(spec.rules, { max_rounds: 4, no_shrink_rounds: 2, max_claims: 4, max_rebuttals: 0 });
});

test("missing fields and malformed argv produce field errors instead of an action", () => {
  const empty = buildDisputeOpen(emptyOpenFields());
  assert.equal(empty.ok, false);
  assert.deepEqual(Object.keys(empty.ok ? {} : empty.errors).sort(), [
    "acceptance",
    "checks.0.argv",
    "checks.0.description",
    "checks.0.id",
    "commit",
    "objective",
    "proposals.0.department",
    "proposals.0.title",
    "proposals.1.department",
    "proposals.1.title",
    "repository",
    "title",
  ]);
  const errorsOf = (change: (f: OpenFields) => void) => {
    const f = filled();
    change(f);
    const built = buildDisputeOpen(f);
    assert.equal(built.ok, false);
    return built.ok ? {} : built.errors;
  };
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks[0]!.argv = " \n\n "))), ["checks.0.argv"]);
  assert.deepEqual(
    Object.keys(errorsOf((f) => (f.checks[0]!.argv = Array.from({ length: 65 }, () => "x").join("\n")))),
    ["checks.0.argv"],
  );
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks[1]!.argv = `node\n${"x".repeat(513)}`))), ["checks.1.argv"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks[1]!.argv = "node\nbad\0arg"))), ["checks.1.argv"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks[1]!.id = "build"))), ["checks.1.id"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks[0]!.id = "Build"))), ["checks.0.id"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks[1]!.metric = "9ops"))), ["checks.1.metric"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks[1]!.timeout = "3601"))), ["checks.1.timeout"]);
  // A ranking needs a metric to rank by.
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks[0]!.better = "higher"))), ["checks.0.better"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.checks = []))), ["checks"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.commit = "A".repeat(40)))), ["commit"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.repository = "C:\\work\\app"))), ["repository"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.rules.no_shrink_rounds = "1.5"))), ["rules.no_shrink_rounds"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.proposals[1]!.department = "D2"))), ["proposals.1.department"]);
  assert.deepEqual(Object.keys(errorsOf((f) => f.proposals.pop())), ["proposals"]);
  assert.deepEqual(Object.keys(errorsOf((f) => (f.objective = "x".repeat(480)))), ["acceptance"]);
});

test("a ranked metric check carries its direction in dispute_open", () => {
  const f = filled();
  f.checks[1]!.better = "lower";
  const built = buildDisputeOpen(f);
  assert.ok(built.ok, JSON.stringify(built));
  assert.deepEqual(built.payload.checks.bench, {
    argv: ["node", "bench.ts"],
    description: "Throughput",
    timeout_s: 60,
    metric: "ops",
    better: "lower",
  });
  assert.equal(normalizeDisputeSpec(built.payload).checks.bench?.better, "lower");
});

test("the add-check dialog builds dispute_add_check for the reviewed version with the open form's rules", () => {
  const d = arguing();
  const fields: CheckFields = {
    id: " rounding ",
    argv: "node\n rounding.ts \n",
    description: " Decimal rounding matches ",
    metric: "errors",
    better: "lower",
    timeout: "120",
  };
  const added = buildAddCheck(d, 14, fields);
  assert.deepEqual(added, {
    ok: true,
    payload: {
      op: "dispute_add_check",
      dispute: "X10",
      version: 14,
      check: "rounding",
      spec: {
        argv: ["node", "rounding.ts"],
        description: "Decimal rounding matches",
        timeout_s: 120,
        metric: "errors",
        better: "lower",
      },
    },
  });
  // The policy reads the spec like a catalog entry of dispute_open.
  assert.ok(added.ok);
  assert.deepEqual(normalizeDisputeSpec({ base: d.base, checks: { rounding: added.payload.spec }, rules: {} }).checks, {
    rounding: { argv: ["node", "rounding.ts"], timeout_s: 120, description: "Decimal rounding matches", metric: "errors", better: "lower" },
  });
  // Without a metric, a check is pass/fail only and its payload has neither field.
  const plain = buildAddCheck(d, 14, { ...fields, metric: "", better: "", timeout: "" });
  assert.deepEqual(plain.ok && plain.payload.spec, {
    argv: ["node", "rounding.ts"],
    description: "Decimal rounding matches",
  });
  const errorsOf = (patch: Partial<CheckFields>, dispute = d) => {
    const built = buildAddCheck(dispute, 14, { ...fields, ...patch });
    assert.equal(built.ok, false);
    return Object.keys(built.ok ? {} : built.errors).sort();
  };
  assert.deepEqual(errorsOf({ id: "bench" }), ["id"]);
  assert.deepEqual(errorsOf({ id: "Rounding" }), ["id"]);
  assert.deepEqual(errorsOf({ metric: "" }), ["better"]);
  assert.deepEqual(errorsOf({ metric: "9errors" }), ["metric"]);
  assert.deepEqual(errorsOf({ argv: " \n ", description: " ", timeout: "0" }), ["argv", "description", "timeout"]);
  const catalog = (size: number) => ({
    ...d,
    checks: Object.fromEntries(Array.from({ length: size }, (_, i) => [`c${i}`, d.checks.build!])),
  });
  assert.ok(buildAddCheck(catalog(15), 14, fields).ok);
  assert.deepEqual(errorsOf({}, catalog(16)), ["checks"]);
});
