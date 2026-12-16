import assert from 'node:assert/strict';
import test from 'node:test';
import { type CompanyRequest, changeCompany, nextCompanyWork } from '../lib/company.ts';
import type { Dispute } from '../lib/company-dispute.ts';

const owner = 'human_work';
const checks = {
  build: { argv: ['npm', 'run', 'build'], description: 'Builds' },
  bench: { argv: ['node', 'bench.ts'], description: 'Throughput', metric: 'ops' },
  interop: { argv: ['node', 'interop.ts'], description: 'Reads stored records' },
};
const base = { repository: 'https://github.com/example/app.git', commit: 'a'.repeat(40) };
const alphaCommit = 'b'.repeat(40);
const betaCommit = 'c'.repeat(40);
// Replayed requests return no decision flag; only a fresh verdict event is a decision.
const isDecision = (result: object) => 'decision' in result && result.decision === true;
const twoProposals = [
  { department: 'D2', title: 'a' },
  { department: 'D3', title: 'b' },
];

function fixture(rules: Record<string, number> = {}) {
  const roster = ['director', 'alphaLead', 'alphaDev', 'betaLead', 'betaDev', 'other'].map(
    (member_id) => ({
      member_id,
      display_name: member_id,
      client_type: 'invited',
      conversation_ref: member_id,
      workspace: 'fixture',
      status: 'online',
      muted: false,
      is_human: false,
    }),
  );
  const input: CompanyRequest = {
    roster,
    room: 'work',
    actor: 'director',
    human: false,
    lead: true,
    leadSeats: ['director', 'alphaLead', 'betaLead', 'other'],
    board: null,
    change: { op: 'open', title: 'Payments' },
  };
  const apply = (actor: string, change: CompanyRequest['change'], runner?: boolean) => {
    const result = changeCompany({ ...input, actor, change, human: actor === owner, runner });
    input.board = result.board;
    return result;
  };
  apply('director', input.change);
  apply('director', { op: 'department', member: 'alphaLead', title: 'Alpha', capacity: 2 });
  apply('director', { op: 'department', member: 'betaLead', title: 'Beta', capacity: 2 });
  apply('alphaLead', { op: 'staff', department: 'D2', member: 'alphaDev' });
  apply('betaLead', { op: 'staff', department: 'D3', member: 'betaDev' });
  const opened = apply(owner, {
    op: 'dispute_open',
    title: 'Digest choice',
    acceptance: 'Payments digests verify and stay fast',
    writes: ['src/digest'],
    base,
    checks,
    rules: { max_rounds: 3, no_shrink_rounds: 2, ...rules },
    proposals: [
      { department: 'D2', title: 'BLAKE2b', worker: 'alphaDev' },
      { department: 'D3', title: 'HMAC-SHA256', worker: 'betaDev' },
    ],
  });
  const disputeID = opened.id;
  const [alpha, beta] = opened.board.jobs.filter((j) => j.dispute === disputeID).map((j) => j.id);
  const dispute = () => input.board?.disputes?.find((d) => d.id === disputeID) as Dispute;
  const job = (id: string) => input.board?.jobs.find((j) => j.id === id);
  const start = (worker: string, id: string) =>
    apply(worker, { op: 'start', id, version: job(id)?.version });
  const file = (actor: string, jobID: string, change: Record<string, unknown>) =>
    apply(actor, { ...change, dispute: disputeID, id: jobID } as CompanyRequest['change']);
  const pending = () => dispute().runs.filter((r) => r.status === 'pending');
  const report = (run: string, exit: number, metrics: Record<string, number> = {}, stale = false) =>
    apply(
      owner,
      {
        op: 'dispute_check_result',
        dispute: disputeID,
        run,
        observed: {
          exit,
          timed_out: false,
          metrics,
          stdout_sha256: '0'.repeat(64),
          duration_ms: 10,
          ...(stale ? { stale: true } : {}),
        },
      },
      true,
    );
  // Both teams start and submit one claim each; every claim holds.
  const argue = () => {
    start('alphaDev', alpha);
    start('betaDev', beta);
    file('alphaDev', alpha, {
      op: 'dispute_submit',
      commit: alphaCommit,
      claims: [
        {
          text: 'Faster than 900 ops',
          check: 'bench',
          expect: { metric: 'ops', op: '>', value: 900 },
        },
      ],
    });
    file('betaDev', beta, {
      op: 'dispute_submit',
      commit: betaCommit,
      claims: [{ text: 'Reads stored records', check: 'interop', expect: { exit: 0 } }],
    });
    for (const run of pending()) report(run.id, 0, run.check === 'bench' ? { ops: 1000 } : {});
  };
  // Beta contests alpha's speed claim with the interop check; alpha files no rebuttal.
  const contestAlpha = () => {
    const claim = dispute().claims[0];
    file('betaDev', beta, {
      op: 'dispute_rebut',
      rebuttals: [
        {
          target: claim.id,
          text: 'Breaks stored records',
          check: 'interop',
          expect: { exit_not: 0 },
        },
      ],
    });
    file('alphaDev', alpha, { op: 'dispute_rebut', rebuttals: [] });
    report(pending()[0].id, 3);
    return claim;
  };
  return {
    input,
    apply,
    disputeID,
    alpha,
    beta,
    dispute,
    job,
    start,
    file,
    pending,
    report,
    argue,
    contestAlpha,
  };
}

test('competing proposals share paths in their worktrees while live-workspace tasks still serialize', () => {
  const f = fixture();
  assert.equal(f.job(f.alpha)?.state, 'assigned');
  assert.deepEqual(f.job(f.alpha)?.writes, f.job(f.beta)?.writes);
  assert.notEqual(f.job(f.alpha)?.workspace?.path_key, f.job(f.beta)?.workspace?.path_key);
  f.start('alphaDev', f.alpha);
  f.start('betaDev', f.beta);
  assert.equal(f.job(f.beta)?.state, 'working');

  // A live-workspace task on the same path is not blocked by either worktree.
  const hotfix = f.apply('director', {
    op: 'create',
    department: 'D2',
    title: 'Hotfix digest',
    acceptance: 'Tests pass',
    writes: ['src/digest/a.ts'],
  });
  f.apply('alphaLead', { op: 'claim', id: hotfix.id, version: 1 });
  f.start('alphaLead', hotfix.id);
  assert.equal(f.job(hotfix.id)?.state, 'working');

  // A second live-workspace task on that path is still refused.
  const ops = f.apply('director', { op: 'department', member: 'other', title: 'Ops', capacity: 1 });
  const second = f.apply('other', {
    op: 'intake',
    department: ops.id,
    title: 'Another digest change',
    acceptance: 'Tests pass',
    writes: ['src/digest'],
  });
  assert.throws(() => f.start('other', second.id), new RegExp(`Write scope overlaps ${hotfix.id}`));
});

test('the opener, the teams, the owner and the runner keep separate authority', () => {
  const f = fixture();
  // Checks become commands under the owner's account: no Lead key may define them.
  for (const lead of ['director', 'alphaLead'])
    assert.throws(
      () =>
        f.apply(lead, {
          op: 'dispute_open',
          title: 'Mine',
          acceptance: 'x',
          base,
          checks,
          proposals: twoProposals,
        }),
      /Only the project owner/,
    );
  assert.throws(
    () => f.apply('director', { op: 'dispute_escalate', dispute: f.disputeID }),
    /Only the project owner/,
  );
  f.start('alphaDev', f.alpha);
  const submit = { op: 'dispute_submit', commit: alphaCommit, claims: [] };
  assert.throws(() => f.file('betaDev', f.alpha, submit), /proposal worker or its lead/);
  f.file('alphaLead', f.alpha, submit);
  assert.throws(() => f.file('alphaDev', f.alpha, submit), /already filed/);

  f.start('betaDev', f.beta);
  f.file('betaDev', f.beta, {
    op: 'dispute_submit',
    commit: betaCommit,
    claims: [{ text: 'Builds', check: 'build', expect: { exit: 0 } }],
  });
  const result = {
    op: 'dispute_check_result',
    dispute: f.disputeID,
    run: f.pending()[0].id,
    observed: { exit: 0, timed_out: false, stdout_sha256: '0'.repeat(64), duration_ms: 1 },
  };
  assert.throws(() => f.apply('betaDev', result), /Only the check runner/);
  assert.throws(() => f.apply(owner, result), /Only the check runner/);

  const version = f.job(f.beta)?.version;
  assert.throws(
    () => f.apply('betaDev', { op: 'submit', id: f.beta, version, result: 'x', evidence: 'y' }),
    /after the owner adopts it/,
  );
  assert.throws(
    () => f.apply('betaLead', { op: 'cancel', id: f.beta, version }),
    /through the dispute/,
  );
  assert.throws(
    () => f.apply('betaLead', { op: 'revise', id: f.beta, version, title: 'x', acceptance: 'y' }),
    /through their dispute/,
  );
});

test('a claim whose own check fails is refuted at submission', () => {
  const f = fixture();
  f.start('alphaDev', f.alpha);
  f.file('alphaDev', f.alpha, {
    op: 'dispute_submit',
    commit: alphaCommit,
    claims: [{ text: 'Reads stored records', check: 'interop', expect: { exit: 0 } }],
  });
  f.report(f.pending()[0].id, 1);
  assert.equal(f.dispute().claims[0].status, 'refuted');
  assert.equal(f.dispute().phase, 'submit', 'beta still owes its submission');
});

test('an invalid rebuttal changes nothing and a same-check re-measurement refutes', () => {
  const f = fixture();
  f.argue();
  assert.equal(f.dispute().phase, 'rebut');
  const [alphaClaim, betaClaim] = f.dispute().claims;
  f.file('betaDev', f.beta, {
    op: 'dispute_rebut',
    rebuttals: [
      {
        target: alphaClaim.id,
        text: 'It is slow',
        check: 'bench',
        expect: { metric: 'ops', op: '<', value: 500 },
      },
    ],
  });
  f.file('alphaDev', f.alpha, {
    op: 'dispute_rebut',
    rebuttals: [
      { target: betaClaim.id, text: 'Interop breaks', check: 'interop', expect: { exit_not: 0 } },
    ],
  });
  for (const run of f.pending())
    f.report(run.id, run.job === f.alpha ? 0 : 1, run.job === f.alpha ? { ops: 1000 } : {});
  const d = f.dispute();
  assert.equal(d.rebuttals[0].status, 'invalid');
  assert.equal(d.claims[0].status, 'supported');
  assert.equal(d.rebuttals[1].status, 'valid');
  assert.equal(d.claims[1].status, 'refuted');
  assert.equal(d.state, 'decision');
  assert.equal(d.package?.stop, 'converged');
  assert.deepEqual(d.package?.recommendation, {
    outcome: 'adopt',
    proposal: f.alpha,
    reason: 'Highest score (1: supported minus refuted plus metric wins) with no open points',
  });
});

test('a same-check rebuttal whose bound agrees with the claim refutes nothing', () => {
  const f = fixture();
  f.argue();
  const [alphaClaim, betaClaim] = f.dispute().claims;
  // Found in the first live run: "ops < 2000" and the claim's "ops > 900" both hold at 1000.
  f.file('betaDev', f.beta, {
    op: 'dispute_rebut',
    rebuttals: [
      {
        target: alphaClaim.id,
        text: 'Not that fast',
        check: 'bench',
        expect: { metric: 'ops', op: '<', value: 2000 },
      },
    ],
  });
  f.file('alphaDev', f.alpha, { op: 'dispute_rebut', rebuttals: [] });
  f.report(f.pending()[0].id, 0, { ops: 1000 });
  const d = f.dispute();
  assert.equal(d.runs.at(-1)?.holds, true);
  assert.equal(d.rebuttals[0].status, 'invalid');
  assert.equal(d.claims[0].status, 'supported');
  assert.equal(d.claims[1].id, betaClaim.id);
  assert.equal(d.package?.proposals.find((p) => p.job === f.alpha)?.score, 1);
});

test('a run result reaches the team it measures and the team that filed the rebuttal', () => {
  const f = fixture();
  const dev = (job: string) => (job === f.alpha ? 'alphaDev' : 'betaDev');
  f.start('alphaDev', f.alpha);
  f.start('betaDev', f.beta);
  f.file('alphaDev', f.alpha, {
    op: 'dispute_submit',
    commit: alphaCommit,
    claims: [{ text: 'Fast', check: 'bench', expect: { metric: 'ops', op: '>', value: 900 } }],
  });
  f.file('betaDev', f.beta, {
    op: 'dispute_submit',
    commit: betaCommit,
    claims: [{ text: 'Reads stored records', check: 'interop', expect: { exit: 0 } }],
  });
  // Both teams have filed, so before the change nobody heard of a result in mid-phase.
  const [first, second] = f.pending();
  assert.deepEqual(f.report(first.id, 0, { ops: 1000 }).targets, [dev(first.job)]);
  assert.deepEqual([...f.report(second.id, 0, { ops: 1000 }).targets].sort(), [
    'alphaDev',
    'betaDev',
  ]);
  const claim = f.dispute().claims.find((c) => c.proposal === f.alpha);
  f.file('betaDev', f.beta, {
    op: 'dispute_rebut',
    rebuttals: [
      { target: claim?.id, text: 'Breaks records', check: 'interop', expect: { exit_not: 0 } },
    ],
  });
  f.file('alphaDev', f.alpha, { op: 'dispute_rebut', rebuttals: [] });
  // The rebuttal runs on Alpha's commit; Beta filed it and owes nothing in the respond phase.
  const targets: string[] = f.report(f.pending()[0].id, 3).targets;
  assert.ok(targets.includes('betaDev'));
});

test('a rebuttal on another check must show that check failing', () => {
  const f = fixture();
  f.argue();
  const alphaClaim = f.dispute().claims.find((c) => c.proposal === f.alpha);
  const rebut = (check: string, expect: object) =>
    f.file('betaDev', f.beta, {
      op: 'dispute_rebut',
      rebuttals: [{ target: alphaClaim?.id, text: 'Contest', check, expect }],
    });
  assert.throws(() => rebut('interop', { exit: 0 }), /must show that check failing/);
  assert.throws(() => rebut('interop', { exit_not: 2 }), /must show that check failing/);
  assert.throws(
    () => rebut('build', { metric: 'ops', op: '<', value: 1 }),
    /must show that check failing/,
  );
  // A re-measurement on the claim's own check may use a metric bound.
  rebut('bench', { metric: 'ops', op: '<', value: 900 });
  assert.equal(f.dispute().rebuttals.length, 1);
});

test('a different-check rebuttal opens a point that only the claim owner is asked to answer', () => {
  const f = fixture();
  f.argue();
  const alphaClaim = f.contestAlpha();
  assert.equal(f.dispute().claims[0].status, 'contested');
  assert.equal(f.dispute().phase, 'respond');
  assert.deepEqual(
    nextCompanyWork({ ...f.input, actor: 'alphaDev', workerOnly: true }).items.map((i) => i.action),
    ['dispute_respond'],
  );
  assert.deepEqual(nextCompanyWork({ ...f.input, actor: 'betaDev', workerOnly: true }).items, []);
  f.file('alphaDev', f.alpha, {
    op: 'dispute_respond',
    responses: [
      {
        claim: alphaClaim.id,
        action: 'revise',
        revised: {
          text: 'Fast for new records only',
          check: 'bench',
          expect: { metric: 'ops', op: '>', value: 900 },
        },
      },
    ],
  });
  f.report(f.pending()[0].id, 0, { ops: 950 });
  const d = f.dispute();
  assert.equal(d.claims[0].status, 'superseded');
  assert.equal(d.claims.at(-1)?.status, 'supported');
  assert.equal(d.claims.at(-1)?.revises, alphaClaim.id);
  assert.equal(d.package?.stop, 'converged');
});

test('a defended point stays open and the round limit recommends a split', () => {
  const f = fixture({ max_rounds: 1 });
  f.argue();
  const alphaClaim = f.contestAlpha();
  f.file('alphaDev', f.alpha, {
    op: 'dispute_respond',
    responses: [
      {
        claim: alphaClaim.id,
        action: 'defend',
        text: 'It still builds',
        check: 'build',
        expect: { exit: 0 },
      },
    ],
  });
  f.report(f.pending()[0].id, 0);
  const d = f.dispute();
  assert.equal(d.defenses[0].status, 'holds');
  assert.equal(d.claims[0].status, 'contested');
  assert.equal(d.package?.stop, 'max_rounds');
  assert.equal(d.package?.recommendation.outcome, 'split');
  assert.equal(d.package?.open_points[0].claim, alphaClaim.id);
});

test('open points that do not shrink stop the dispute before the round limit', () => {
  const f = fixture({ max_rounds: 5, no_shrink_rounds: 1 });
  f.argue();
  f.contestAlpha();
  f.file('alphaDev', f.alpha, { op: 'dispute_respond', responses: [] });
  assert.equal(f.dispute().round, 2);
  f.file('alphaDev', f.alpha, { op: 'dispute_submit', commit: alphaCommit, claims: [] });
  f.file('betaDev', f.beta, { op: 'dispute_submit', commit: betaCommit, claims: [] });
  assert.equal(f.pending().length, 0, 'an unchanged commit is not re-checked');
  f.file('betaDev', f.beta, { op: 'dispute_rebut', rebuttals: [] });
  f.file('alphaDev', f.alpha, { op: 'dispute_rebut', rebuttals: [] });
  f.file('alphaDev', f.alpha, { op: 'dispute_respond', responses: [] });
  const d = f.dispute();
  assert.deepEqual(
    d.history.map((h) => [h.round, h.open_points, h.stop]),
    [
      [1, 1, undefined],
      [2, 1, 'no_shrink'],
    ],
  );
  assert.equal(d.state, 'decision');
});

test('a new commit re-checks the proposal and a stale worktree verifies nothing', () => {
  const f = fixture();
  f.argue();
  f.contestAlpha();
  f.file('alphaDev', f.alpha, { op: 'dispute_respond', responses: [] });
  const fixed = 'd'.repeat(40);
  f.file('alphaDev', f.alpha, { op: 'dispute_submit', commit: fixed, claims: [] });
  const rerun = f.pending();
  assert.equal(rerun.length, 1);
  assert.equal(rerun[0].commit, fixed);
  f.report(rerun[0].id, 0, { ops: 990 });
  assert.equal(f.dispute().claims[0].status, 'supported');
  f.file('betaDev', f.beta, {
    op: 'dispute_submit',
    commit: betaCommit,
    claims: [{ text: 'Builds', check: 'build', expect: { exit: 0 } }],
  });
  f.report(f.pending()[0].id, 0, {}, true);
  assert.equal(f.dispute().claims.at(-1)?.status, 'unverified');
  assert.equal(f.dispute().runs.at(-1)?.status, 'stale');
});

test('a stale worktree leaves rebuttals and defenses unverified instead of failing them', () => {
  const f = fixture();
  f.argue();
  const [alphaClaim] = f.dispute().claims;
  f.file('betaDev', f.beta, {
    op: 'dispute_rebut',
    rebuttals: [
      { target: alphaClaim.id, text: 'Breaks records', check: 'interop', expect: { exit_not: 0 } },
    ],
  });
  f.file('alphaDev', f.alpha, { op: 'dispute_rebut', rebuttals: [] });
  f.report(f.pending()[0].id, 3, {}, true);
  assert.equal(f.dispute().rebuttals[0].status, 'unverified');
  assert.equal(f.dispute().claims[0].status, 'supported', 'nothing was contested');
  assert.equal(f.dispute().runs.at(-1)?.holds, undefined);
});

test('a new commit moots rebuttals and defenses measured on the old commit', () => {
  const f = fixture({ max_rounds: 2, no_shrink_rounds: 5 });
  f.argue();
  const alphaClaim = f.contestAlpha();
  f.file('alphaDev', f.alpha, {
    op: 'dispute_respond',
    responses: [
      {
        claim: alphaClaim.id,
        action: 'defend',
        text: 'Builds',
        check: 'build',
        expect: { exit: 0 },
      },
    ],
  });
  f.report(f.pending()[0].id, 0, {}, true);
  assert.equal(f.dispute().defenses[0].status, 'unverified');
  // Round 2: alpha moves to a new commit; the old contest and defense no longer apply.
  f.file('alphaDev', f.alpha, { op: 'dispute_submit', commit: 'e'.repeat(40), claims: [] });
  f.file('betaDev', f.beta, { op: 'dispute_submit', commit: betaCommit, claims: [] });
  assert.equal(f.dispute().rebuttals[0].status, 'moot');
  assert.equal(f.dispute().defenses[0].status, 'moot');
  f.report(f.pending()[0].id, 0, { ops: 990 });
  const second = f.contestAlpha();
  assert.equal(second.id, alphaClaim.id);
  f.file('alphaDev', f.alpha, { op: 'dispute_respond', responses: [] });
  const d = f.dispute();
  assert.equal(d.package?.stop, 'max_rounds');
  assert.deepEqual(d.package?.open_points, [
    { claim: alphaClaim.id, proposal: f.alpha, rebuttals: [d.rebuttals[1].id], defenses: [] },
  ]);
});

test('withdrawing one of three proposals drops the pending runs against it', () => {
  const f = fixture();
  f.apply('director', { op: 'department', member: 'other', title: 'Gamma', capacity: 1 });
  const gammaDept = f.input.board?.departments.at(-1)?.id;
  const opened = f.apply(owner, {
    op: 'dispute_open',
    title: 'Three ways',
    acceptance: 'Pick one',
    base,
    checks,
    proposals: [
      { department: 'D2', title: 'a', worker: 'alphaLead' },
      { department: 'D3', title: 'b', worker: 'betaLead' },
      { department: gammaDept, title: 'c', worker: 'other' },
    ],
  });
  const d = () => f.input.board?.disputes?.find((x) => x.id === opened.id) as Dispute;
  const [a, b, c] = d().proposals.map((p) => p.job);
  const workers: Record<string, string> = { [a]: 'alphaLead', [b]: 'betaLead', [c]: 'other' };
  const file = (job: string, change: Record<string, unknown>) =>
    f.apply(workers[job], { ...change, dispute: opened.id, id: job } as CompanyRequest['change']);
  const report = (run: string) =>
    f.apply(
      owner,
      {
        op: 'dispute_check_result',
        dispute: opened.id,
        run,
        observed: { exit: 0, timed_out: false, stdout_sha256: '0'.repeat(64), duration_ms: 1 },
      },
      true,
    );
  for (const job of [a, b, c]) {
    f.start(workers[job], job);
    file(job, {
      op: 'dispute_submit',
      commit: 'f'.repeat(40),
      claims: [{ text: 'Builds', check: 'build', expect: { exit: 0 } }],
    });
  }
  for (const run of d().runs.filter((r) => r.status === 'pending')) report(run.id);
  const cClaim = d().claims.find((claim) => claim.proposal === c)?.id;
  file(a, {
    op: 'dispute_rebut',
    rebuttals: [{ target: cClaim, text: 'No', check: 'interop', expect: { exit_not: 0 } }],
  });
  file(c, { op: 'dispute_withdraw' });
  const run = d().runs.at(-1);
  assert.equal(run?.job, c);
  assert.equal(run?.status, 'abandoned');
  assert.equal(d().rebuttals[0].status, 'moot');
  assert.equal(d().state, 'arguing', 'two proposals remain');
});

test('the owner adopts one proposal; losers stop, dissent is kept and the winner goes to review', () => {
  const f = fixture({ max_rounds: 1 });
  f.argue();
  const [alphaClaim, betaClaim] = f.dispute().claims;
  f.file('betaDev', f.beta, { op: 'dispute_rebut', rebuttals: [] });
  f.file('alphaDev', f.alpha, {
    op: 'dispute_rebut',
    rebuttals: [
      {
        target: betaClaim.id,
        text: 'Interop alone is not enough',
        check: 'build',
        expect: { exit_not: 0 },
      },
    ],
  });
  f.report(f.pending()[0].id, 0);
  const d = f.dispute();
  assert.equal(d.rebuttals[0].status, 'invalid');
  assert.equal(d.state, 'decision');
  const verdict = { op: 'dispute_verdict', dispute: f.disputeID, version: d.version };
  assert.throws(
    () => f.apply('director', { ...verdict, outcome: 'adopt', proposal: f.beta, rationale: 'x' }),
    /Only the project owner/,
  );
  assert.throws(
    () => f.apply(owner, { ...verdict, outcome: 'adopt', proposal: f.beta }),
    /written rationale/,
  );
  assert.throws(
    () => f.apply(owner, { ...verdict, version: d.version - 1, outcome: 'defer', rationale: 'x' }),
    /changed/,
  );
  const event = f.apply(owner, {
    ...verdict,
    outcome: 'adopt',
    proposal: f.beta,
    rationale: 'Interop is a hard requirement; the speed advantage is recorded as dissent.',
  });
  const decided = f.dispute();
  const pkg = d.package;
  assert.ok(pkg);
  const recommended = `${pkg.recommendation.outcome}${pkg.recommendation.proposal ? ` ${pkg.recommendation.proposal}` : ''}`;
  assert.equal(isDecision(event), true);
  assert.deepEqual(event.message.split('\n'), [
    `Dispute ${f.disputeID} · Digest choice · verdict adopt ${f.beta}`,
    'Rationale: Interop is a hard requirement; the speed advantage is recorded as dissent.',
    `Decision package ${pkg.digest} · round 1 · stop ${pkg.stop} · recommended ${recommended}`,
    `Dissent: ${f.alpha} ${alphaClaim.id} supported`,
  ]);
  assert.equal(decided.state, 'adopted');
  assert.equal(decided.verdict?.package_digest, d.package?.digest);
  assert.deepEqual(decided.verdict?.dissent, [
    {
      job: f.alpha,
      claims: [{ id: alphaClaim.id, text: alphaClaim.text, check: 'bench', status: 'supported' }],
    },
  ]);
  assert.equal(f.job(f.alpha)?.state, 'stopping');
  f.apply('alphaDev', {
    op: 'stopped',
    id: f.alpha,
    version: f.job(f.alpha)?.version,
    evidence: 'Worktree left as submitted',
  });
  assert.equal(f.job(f.alpha)?.state, 'cancelled');
  f.apply('betaDev', {
    op: 'submit',
    id: f.beta,
    version: f.job(f.beta)?.version,
    result: `arena/${f.disputeID}/${f.beta}@${betaCommit}`,
    evidence: 'Runner evidence in the dispute package',
  });
  assert.equal(f.job(f.beta)?.state, 'review');
  // Found in the second live run: the losing lead was offered, and cast, the winner's peer vote.
  // One "changes" vote would have made peer votes mandatory and blocked the winner's acceptance.
  const review = { id: f.beta, version: f.job(f.beta)?.version, evidence: 'Runs', note: 'Read' };
  for (const loser of ['alphaLead', 'alphaDev']) {
    assert.ok(
      !nextCompanyWork({ ...f.input, actor: loser }).items.some((i) => i.action === 'vote'),
    );
    assert.throws(
      () => f.apply(loser, { op: 'vote', ...review, decision: 'changes' }),
      /eligible independent/,
    );
  }
  assert.deepEqual(f.job(f.beta)?.review_votes, []);
  f.apply('betaLead', { op: 'accept', ...review });
  assert.equal(f.job(f.beta)?.state, 'accepted');
});

test('split turns open points into spike questions and stops every proposal', () => {
  const f = fixture({ max_rounds: 1 });
  f.argue();
  const alphaClaim = f.contestAlpha();
  f.file('alphaDev', f.alpha, { op: 'dispute_respond', responses: [] });
  const event = f.apply(owner, {
    op: 'dispute_verdict',
    dispute: f.disputeID,
    version: f.dispute().version,
    outcome: 'split',
    rationale: 'Measure stored-record compatibility before choosing.',
  });
  const d = f.dispute();
  assert.equal(d.state, 'split');
  assert.equal(isDecision(event), true);
  assert.equal(event.message.split('\n').at(-1), `Spikes: ${alphaClaim.id}`);
  assert.doesNotMatch(event.message, /Dissent:/);
  assert.equal(d.verdict?.spikes.length, 1);
  assert.match(d.verdict?.spikes[0].question ?? '', new RegExp(`${alphaClaim.id}.*interop`));
  assert.equal(f.job(f.alpha)?.state, 'stopping');
  assert.equal(f.job(f.beta)?.state, 'stopping');
});

test('a withdrawal ends the argument and a deferred dispute reopens in a new round', () => {
  const f = fixture();
  f.argue();
  f.file('betaDev', f.beta, { op: 'dispute_withdraw' });
  const d = f.dispute();
  assert.equal(d.state, 'decision');
  assert.equal(d.package?.stop, 'withdrawn');
  assert.equal(f.job(f.beta)?.state, 'stopping');
  const deferred = f.apply(owner, {
    op: 'dispute_verdict',
    dispute: f.disputeID,
    version: d.version,
    outcome: 'defer',
    rationale: 'Wait for the next release window.',
  });
  assert.equal(f.dispute().state, 'deferred');
  assert.equal(isDecision(deferred), true);
  assert.equal(deferred.message.split('\n').length, 3);
  const reopened = f.apply(owner, {
    op: 'dispute_reopen',
    dispute: f.disputeID,
    version: f.dispute().version,
  });
  assert.equal(isDecision(reopened), false);
  assert.equal(f.dispute().state, 'arguing');
  assert.equal(f.dispute().round, 2);
  assert.equal(f.dispute().previous_verdicts?.[0].outcome, 'defer');
});

// Both teams file against the same ranked speed check before either can withdraw.
function rankedRound(
  alphaOps: number,
  betaOps: number | undefined,
  betaAction: 'pass' | 'withdraw' = 'pass',
) {
  const f = fixture({ max_rounds: 1 });
  const speed = {
    argv: ['node', 'speed.ts'],
    description: 'Calls per second',
    metric: 'ops',
    better: 'higher',
  };
  const add = (actor: string, change: Record<string, unknown>) =>
    f.apply(actor, {
      op: 'dispute_add_check',
      dispute: f.disputeID,
      version: f.dispute().version,
      check: 'speed',
      spec: speed,
      ...change,
    } as CompanyRequest['change']);
  const added = add(owner, {});
  f.start('alphaDev', f.alpha);
  f.start('betaDev', f.beta);
  const fast = { text: 'Fast', check: 'speed', expect: { metric: 'ops', op: '>', value: 900 } };
  f.file('alphaDev', f.alpha, { op: 'dispute_submit', commit: alphaCommit, claims: [fast] });
  f.file('betaDev', f.beta, { op: 'dispute_submit', commit: betaCommit, claims: [fast] });
  for (const run of f.pending()) {
    const ops = run.job === f.alpha ? alphaOps : betaOps;
    f.report(run.id, 0, ops === undefined ? {} : { ops });
  }
  f.file('alphaDev', f.alpha, { op: 'dispute_rebut', rebuttals: [] });
  if (betaAction === 'withdraw') f.file('betaDev', f.beta, { op: 'dispute_withdraw' });
  else f.file('betaDev', f.beta, { op: 'dispute_rebut', rebuttals: [] });
  return { f, add, added };
}

test('the owner adds a check to an argued dispute and teams are told', () => {
  const { f, add, added } = rankedRound(1000, 2000);
  assert.deepEqual([...added.targets].sort(), ['alphaDev', 'betaDev']);
  assert.match(added.message, /check speed added: Calls per second/);
  assert.equal(f.dispute().checks.speed.better, 'higher');
  // Decided now: the catalog is closed.
  assert.throws(() => add(owner, { check: 'later' }), /only while the dispute is argued/);
  const g = fixture();
  const addTo = (actor: string, change: Record<string, unknown>) =>
    g.apply(actor, {
      op: 'dispute_add_check',
      dispute: g.disputeID,
      version: g.dispute().version,
      check: 'speed',
      spec: { argv: ['node', 'speed.ts'], description: 'Speed', metric: 'ops' },
      ...change,
    } as CompanyRequest['change']);
  assert.throws(() => addTo('director', {}), /Only the project owner/);
  assert.throws(() => addTo(owner, { version: g.dispute().version - 1 }), /changed/);
  assert.throws(() => addTo(owner, { check: 'bench' }), /already exists/);
  assert.throws(() => addTo(owner, { check: 'Bad ID' }), /lowercase/);
  assert.throws(
    () => addTo(owner, { spec: { argv: ['node', 'x'], description: 'X', better: 'higher' } }),
    /only rank a metric/,
  );
});

test('the best value on a ranked metric wins a point; a tie wins nothing', () => {
  const won = rankedRound(1000, 2000).f;
  const pkg = won.dispute().package;
  assert.deepEqual(
    pkg?.metrics.map(({ check, metric, better, leader, values }) => ({
      check,
      metric,
      better,
      leader,
      values: values.map((v) => [v.job, v.value]),
    })),
    [
      {
        check: 'speed',
        metric: 'ops',
        better: 'higher',
        leader: won.beta,
        values: [
          [won.alpha, 1000],
          [won.beta, 2000],
        ],
      },
    ],
  );
  assert.deepEqual(
    pkg?.proposals.map((p) => [p.job, p.metric_wins, p.score]),
    [
      [won.alpha, 0, 1],
      [won.beta, 1, 2],
    ],
  );
  assert.equal(pkg?.recommendation.proposal, won.beta);
  const tied = rankedRound(1500, 1500).f.dispute().package;
  assert.equal(tied?.metrics[0].leader, undefined);
  assert.deepEqual(
    tied?.proposals.map((p) => p.metric_wins),
    [0, 0],
  );
  assert.equal(tied?.recommendation.outcome, 'undecided');
});

test('withdrawal keeps the remaining measurement but awards no solo metric win', () => {
  const { f } = rankedRound(1000, 2000, 'withdraw');
  const pkg = f.dispute().package;
  assert.ok(pkg);
  assert.equal(pkg.stop, 'withdrawn');
  assert.deepEqual(
    pkg.metrics[0].values.map(({ job, value }) => [job, value]),
    [[f.alpha, 1000]],
  );
  assert.equal(pkg.metrics[0].leader, undefined);
  assert.deepEqual(
    pkg.proposals.map((p) => [p.job, p.metric_wins]),
    [
      [f.alpha, 0],
      [f.beta, 0],
    ],
  );
  assert.equal(pkg.proposals.find((p) => p.job === f.alpha)?.score, 1);
  assert.equal(pkg.recommendation.proposal, f.alpha);
});

test('a missing measurement from a live rival earns no comparison point', () => {
  const { f } = rankedRound(1000, undefined);
  const pkg = f.dispute().package;
  assert.ok(pkg);
  assert.equal(pkg.stop, 'converged');
  assert.equal(pkg.metrics[0].leader, undefined);
  assert.equal(pkg.proposals.find((p) => p.job === f.alpha)?.metric_wins, 0);
});

test('a request ID retry returns the original dispute and undecided disputes are capped', () => {
  const f = fixture();
  const open = {
    op: 'dispute_open',
    request_id: 'arena/digest-retry',
    title: 'Retry',
    acceptance: 'Same objective',
    base,
    checks,
    proposals: twoProposals,
  };
  const first = f.apply(owner, open);
  const again = f.apply(owner, open);
  assert.equal(again.reused, true);
  assert.equal(again.id, first.id);
  assert.equal(f.input.board?.disputes?.length, 2);
  assert.throws(
    () => f.apply(owner, { ...open, checks: { build: checks.build } }),
    /already used for a different dispute/,
  );
  for (let i = 0; i < 6; i++)
    f.apply(owner, { ...open, request_id: undefined, title: `Another ${i}` });
  assert.throws(
    () => f.apply(owner, { ...open, request_id: undefined, title: 'Ninth' }),
    /at most 8 can be undecided/,
  );
});

test('the catalog rejects host paths and expectations must be machine-checkable', () => {
  const f = fixture();
  const open = (change: Record<string, unknown>) =>
    f.apply(owner, {
      op: 'dispute_open',
      title: 'Bad',
      acceptance: 'x',
      base,
      checks,
      proposals: twoProposals,
      ...change,
    });
  assert.throws(
    () => open({ base: { repository: 'C:\\work\\app', commit: base.commit } }),
    /not by a host path/,
  );
  assert.throws(() => open({ checks: { 'Bad ID': checks.build } }), /lowercase letters/);
  assert.throws(
    () => open({ checks: { build: { argv: ['node', 'a\0b'], description: 'x' } } }),
    /without NUL characters/,
  );
  assert.throws(
    () =>
      open({
        proposals: [
          { department: 'D2', title: 'a' },
          { department: 'D2', title: 'b' },
        ],
      }),
    /its own department/,
  );
  f.start('alphaDev', f.alpha);
  const claim = (c: Record<string, unknown>) =>
    f.file('alphaDev', f.alpha, { op: 'dispute_submit', commit: alphaCommit, claims: [c] });
  assert.throws(
    () => claim({ text: 'Vague', check: 'build', expect: { exit: 0, metric: 'ops' } }),
    /exactly one of/,
  );
  assert.throws(
    () => claim({ text: 'Unknown', check: 'lint', expect: { exit: 0 } }),
    /check from the dispute catalog/,
  );
});
