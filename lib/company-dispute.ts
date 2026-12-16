import { sha256Digest } from './canonical.ts';
import { check, isText } from './validate.ts';

// Adversarial development (D11, docs/adversarial-mode.md). Pure dispute state:
// the company policy owns jobs, seats and authority; this module owns claims,
// rebuttals, runner results, rounds and the decision package.

export type Comparison = '<' | '<=' | '>' | '>=' | '==' | '!=';
export interface Expect {
  exit?: number;
  exit_not?: number;
  metric?: string;
  op?: Comparison;
  value?: number;
}
export interface DisputeCheck {
  argv: string[];
  timeout_s: number;
  description: string;
  metric?: string;
  /** Which way the metric improves; the best measured proposal wins a point. */
  better?: 'higher' | 'lower';
}
export interface DisputeRules {
  max_rounds: number;
  no_shrink_rounds: number;
  max_claims: number;
  max_rebuttals: number;
}
export interface Observed {
  exit: number;
  timed_out: boolean;
  metrics: Record<string, number>;
  stdout_sha256: string;
  duration_ms: number;
  stale?: boolean;
}
export type ClaimStatus =
  | 'pending'
  | 'supported'
  | 'refuted'
  | 'contested'
  | 'superseded'
  | 'withdrawn'
  | 'unverified';
export interface Claim {
  id: string;
  proposal: string;
  round: number;
  text: string;
  check: string;
  expect: Expect;
  status: ClaimStatus;
  commit: string;
  revises?: string;
}
export interface Rebuttal {
  id: string;
  by: string;
  target: string;
  round: number;
  text: string;
  check: string;
  expect: Expect;
  status: 'pending' | 'valid' | 'invalid' | 'moot' | 'unverified';
}
export interface Defense {
  id: string;
  claim: string;
  round: number;
  text: string;
  check: string;
  expect: Expect;
  status: 'pending' | 'holds' | 'fails' | 'moot' | 'unverified';
}
export interface EvidenceRun {
  id: string;
  kind: 'claim' | 'rebuttal' | 'defense';
  ref: string;
  job: string;
  commit: string;
  check: string;
  status: 'pending' | 'done' | 'stale' | 'abandoned';
  observed?: Observed;
  holds?: boolean;
}
export interface Proposal {
  job: string;
  commit?: string;
  withdrawn?: boolean;
}
export type StopReason = 'converged' | 'max_rounds' | 'no_shrink' | 'owner' | 'withdrawn';
export interface DecisionPackage {
  stop: StopReason;
  round: number;
  proposals: {
    job: string;
    commit?: string;
    withdrawn: boolean;
    counts: Record<ClaimStatus, number>;
    metric_wins: number;
    /** supported - refuted + metric_wins */
    score: number;
  }[];
  /** Latest measured value of each catalog metric per live proposal on its current commit. */
  metrics: {
    check: string;
    metric: string;
    better?: 'higher' | 'lower';
    values: { job: string; value: number; run: string }[];
    leader?: string;
  }[];
  open_points: { claim: string; proposal: string; rebuttals: string[]; defenses: string[] }[];
  recommendation: { outcome: 'adopt' | 'split' | 'undecided'; proposal?: string; reason: string };
  digest: string;
}
export interface Verdict {
  outcome: 'adopt' | 'split' | 'defer';
  proposal?: string;
  rationale: string;
  by: string;
  revision: number;
  package_digest: string;
  dissent: {
    job: string;
    claims: Pick<Claim, 'id' | 'text' | 'check' | 'status'>[];
  }[];
  spikes: { claim: string; question: string }[];
}
export type Phase = 'submit' | 'rebut' | 'respond';
export interface Dispute {
  id: string;
  version: number;
  opened_revision: number;
  request_id?: string;
  /** Digest of the normalized open request, compared when a request ID is replayed. */
  request_digest: string;
  title: string;
  objective: string;
  opener: string;
  state: 'arguing' | 'decision' | 'adopted' | 'split' | 'deferred' | 'cancelled';
  phase: Phase;
  round: number;
  base: { repository: string; commit: string };
  checks: Record<string, DisputeCheck>;
  rules: DisputeRules;
  proposals: Proposal[];
  filed: string[];
  claims: Claim[];
  rebuttals: Rebuttal[];
  defenses: Defense[];
  runs: EvidenceRun[];
  seq: number;
  history: { round: number; open_points: number; stop?: StopReason }[];
  package?: DecisionPackage;
  verdict?: Verdict;
  previous_verdicts?: Verdict[];
}

const MAX_RUNS = 500;
const commitPattern = /^[0-9a-f]{7,64}$/;
const checkPattern = /^[a-z0-9][a-z0-9_-]{0,39}$/;
const metricPattern = /^[A-Za-z][A-Za-z0-9_.-]{0,63}$/;
const comparisons: Comparison[] = ['<', '<=', '>', '>=', '==', '!='];

const text = (value: unknown, field: string, limit = 500) => {
  check(
    isText(value) && value.trim().length <= limit,
    `Supply ${field} (up to ${limit} characters)`,
  );
  return value.trim();
};
const integer = (value: unknown, field: string, min: number, max: number, fallback: number) => {
  if (value === undefined) return fallback;
  check(
    typeof value === 'number' && Number.isSafeInteger(value) && value >= min && value <= max,
    `Choose ${field} between ${min} and ${max}`,
  );
  return value;
};
const record = (value: unknown, field: string) => {
  check(
    typeof value === 'object' && value !== null && !Array.isArray(value),
    `Supply ${field} as an object`,
  );
  return value as Record<string, unknown>;
};
const list = (value: unknown, field: string, max: number) => {
  if (value === undefined) return [];
  check(Array.isArray(value) && value.length <= max, `Supply up to ${max} ${field}`);
  return value as unknown[];
};

export function normalizeCommit(value: unknown) {
  check(
    typeof value === 'string' && commitPattern.test(value),
    'Supply a full or abbreviated lowercase commit hash',
  );
  return value;
}

export function normalizeExpect(value: unknown): Expect {
  const e = record(value, 'an expectation');
  const keys = Object.keys(e).sort().join(',');
  const code = (n: unknown) => {
    check(
      typeof n === 'number' && Number.isSafeInteger(n) && n >= -255 && n <= 255,
      'Exit codes are integers between -255 and 255',
    );
    return n;
  };
  if (keys === 'exit') return { exit: code(e.exit) };
  if (keys === 'exit_not') return { exit_not: code(e.exit_not) };
  check(
    keys === 'metric,op,value',
    'Expect exactly one of {exit}, {exit_not} or {metric, op, value}',
  );
  check(
    typeof e.metric === 'string' && metricPattern.test(e.metric),
    'Name the metric with letters, digits, dots, dashes or underscores',
  );
  check(comparisons.includes(e.op as Comparison), `Compare with one of ${comparisons.join(' ')}`);
  check(typeof e.value === 'number' && Number.isFinite(e.value), 'Compare with a finite number');
  return { metric: e.metric, op: e.op as Comparison, value: e.value };
}

export function normalizeObserved(value: unknown): Observed {
  const o = record(value, 'the observed result');
  check(
    typeof o.exit === 'number' && Number.isSafeInteger(o.exit),
    'Observed exit must be an integer',
  );
  check(typeof o.timed_out === 'boolean', 'Observed timed_out must be true or false');
  const metrics: Record<string, number> = {};
  const raw = o.metrics === undefined ? {} : record(o.metrics, 'observed metrics');
  check(Object.keys(raw).length <= 32, 'Report up to 32 metrics');
  for (const [name, n] of Object.entries(raw)) {
    check(metricPattern.test(name), 'Invalid metric name');
    check(typeof n === 'number' && Number.isFinite(n), `Metric ${name} must be a finite number`);
    metrics[name] = n;
  }
  check(
    typeof o.stdout_sha256 === 'string' && /^[0-9a-f]{64}$/.test(o.stdout_sha256),
    'Report the stdout sha256',
  );
  check(
    typeof o.duration_ms === 'number' && Number.isSafeInteger(o.duration_ms) && o.duration_ms >= 0,
    'Report the duration in milliseconds',
  );
  if (o.stale !== undefined) check(typeof o.stale === 'boolean', 'stale must be true or false');
  return {
    exit: o.exit,
    timed_out: o.timed_out,
    metrics,
    stdout_sha256: o.stdout_sha256,
    duration_ms: o.duration_ms,
    ...(o.stale ? { stale: true } : {}),
  };
}

/** Whether an observation satisfies an expectation; a stale worktree satisfies nothing. */
export function evaluate(expect: Expect, observed: Observed) {
  if (observed.stale) return false;
  if (expect.exit !== undefined) return !observed.timed_out && observed.exit === expect.exit;
  if (expect.exit_not !== undefined) return observed.timed_out || observed.exit !== expect.exit_not;
  const actual = observed.metrics[expect.metric as string];
  if (actual === undefined || expect.value === undefined) return false;
  switch (expect.op) {
    case '<':
      return actual < expect.value;
    case '<=':
      return actual <= expect.value;
    case '>':
      return actual > expect.value;
    case '>=':
      return actual >= expect.value;
    case '==':
      return actual === expect.value;
    case '!=':
      return actual !== expect.value;
  }
  return false;
}

export function normalizeDisputeSpec(input: {
  base: unknown;
  checks: unknown;
  rules: unknown;
}): Pick<Dispute, 'base' | 'checks' | 'rules'> {
  const base = record(input.base, 'the base');
  const repository = text(base.repository, 'the repository name or remote URL', 200);
  check(
    !/^[A-Za-z]:[\\/]/.test(repository) &&
      !repository.startsWith('/') &&
      !repository.includes('\\'),
    'Name the repository by remote URL or name, not by a host path',
  );
  const raw = record(input.checks, 'the check catalog');
  const ids = Object.keys(raw);
  check(ids.length >= 1 && ids.length <= MAX_CHECKS, 'Define between 1 and 16 checks');
  const checks: Record<string, DisputeCheck> = {};
  for (const id of ids.sort()) checks[id] = normalizeCheck(id, raw[id]);
  const rules = input.rules === undefined ? {} : record(input.rules, 'the rules');
  return {
    base: { repository, commit: normalizeCommit(base.commit) },
    checks,
    rules: {
      max_rounds: integer(rules.max_rounds, 'max_rounds', 1, 10, 3),
      no_shrink_rounds: integer(rules.no_shrink_rounds, 'no_shrink_rounds', 1, 10, 2),
      max_claims: integer(rules.max_claims, 'max_claims', 1, 12, 4),
      max_rebuttals: integer(rules.max_rebuttals, 'max_rebuttals', 0, 12, 3),
    },
  };
}

const MAX_CHECKS = 16;

function normalizeCheck(id: string, value: unknown): DisputeCheck {
  check(checkPattern.test(id), `Check ID ${id} must use lowercase letters, digits, - or _`);
  const spec = record(value, `check ${id}`);
  check(
    Array.isArray(spec.argv) &&
      spec.argv.length >= 1 &&
      spec.argv.length <= 64 &&
      spec.argv.every(
        (a) => typeof a === 'string' && a.length > 0 && a.length <= 512 && !a.includes('\0'),
      ),
    `Check ${id} needs an argv list of 1 to 64 non-empty arguments without NUL characters`,
  );
  if (spec.metric !== undefined)
    check(
      typeof spec.metric === 'string' && metricPattern.test(spec.metric),
      `Check ${id} has an invalid metric name`,
    );
  if (spec.better !== undefined) {
    check(
      spec.better === 'higher' || spec.better === 'lower',
      `Check ${id} ranks with better: higher or lower`,
    );
    check(spec.metric !== undefined, `Check ${id} can only rank a metric it reports`);
  }
  return {
    argv: [...(spec.argv as string[])],
    timeout_s: integer(spec.timeout_s, `the timeout of ${id}`, 1, 3600, 300),
    description: text(spec.description, `a description of check ${id}`, 300),
    ...(spec.metric ? { metric: spec.metric as string } : {}),
    ...(spec.better ? { better: spec.better as 'higher' | 'lower' } : {}),
  };
}

/** The owner extends the catalog of an argued dispute; teams may bind statements to it next. */
export function addCheck(d: Dispute, id: unknown, spec: unknown) {
  check(d.state === 'arguing', 'Checks can be added only while the dispute is argued');
  check(typeof id === 'string', 'Name the new check');
  check(!Object.hasOwn(d.checks, id), `Check ${id} already exists`);
  check(Object.keys(d.checks).length < MAX_CHECKS, 'A dispute holds at most 16 checks');
  d.checks[id] = normalizeCheck(id, spec);
  return d.checks[id];
}

const next = (d: Dispute, prefix: string) => `${prefix}${++d.seq}`;
const liveProposals = (d: Dispute) => d.proposals.filter((p) => !p.withdrawn);
const proposalOf = (d: Dispute, job: string) => {
  const p = d.proposals.find((entry) => entry.job === job);
  check(p, 'This task is not a proposal of the dispute');
  return p;
};

function queueRun(
  d: Dispute,
  kind: EvidenceRun['kind'],
  ref: string,
  job: string,
  checkID: string,
) {
  check(d.runs.length < MAX_RUNS, 'This dispute reached its evidence run limit. Escalate it.');
  const commit = proposalOf(d, job).commit;
  check(commit, 'The proposal has no submitted commit');
  const run: EvidenceRun = {
    id: next(d, 'R'),
    kind,
    ref,
    job,
    commit,
    check: checkID,
    status: 'pending',
  };
  d.runs.push(run);
  return run;
}

function claimDraft(d: Dispute, raw: unknown) {
  const c = record(raw, 'a claim');
  const checkID = c.check;
  check(
    typeof checkID === 'string' && Object.hasOwn(d.checks, checkID),
    'Bind each statement to a check from the dispute catalog',
  );
  return { text: text(c.text, 'the statement'), check: checkID, expect: normalizeExpect(c.expect) };
}

function requirePhase(d: Dispute, phase: Phase, job: string) {
  check(d.state === 'arguing', 'This dispute is not in an argument round');
  check(d.phase === phase, `This round is in the ${d.phase} phase`);
  const p = proposalOf(d, job);
  check(!p.withdrawn, 'This proposal was withdrawn');
  check(!d.filed.includes(job), `This proposal already filed its ${phase} for round ${d.round}`);
}

/** A team submits its worktree commit and new claims for this round. */
export function submitProposal(
  d: Dispute,
  job: string,
  commitValue: unknown,
  claimsValue: unknown,
) {
  requirePhase(d, 'submit', job);
  const commit = normalizeCommit(commitValue);
  const drafts = list(claimsValue, 'claims', d.rules.max_claims).map((c) => claimDraft(d, c));
  const p = proposalOf(d, job);
  const changed = p.commit !== commit;
  p.commit = commit;
  if (changed) {
    // A new commit revises the whole proposal: earlier statements are re-checked, and
    // rebuttals and defenses measured on the old commit no longer bear on them.
    for (const claim of d.claims) {
      if (claim.proposal !== job || !['supported', 'contested', 'pending'].includes(claim.status))
        continue;
      claim.status = 'pending';
      claim.commit = commit;
      queueRun(d, 'claim', claim.id, job, claim.check);
      for (const rebuttal of d.rebuttals)
        if (rebuttal.target === claim.id && rebuttal.status === 'valid') rebuttal.status = 'moot';
      for (const defense of d.defenses)
        if (defense.claim === claim.id && defense.status !== 'pending') defense.status = 'moot';
    }
  }
  for (const draft of drafts) {
    const claim: Claim = {
      id: next(d, 'C'),
      proposal: job,
      round: d.round,
      ...draft,
      status: 'pending',
      commit,
    };
    d.claims.push(claim);
    queueRun(d, 'claim', claim.id, job, claim.check);
  }
  d.filed.push(job);
  return drafts.length;
}

/** A team files rebuttals against other proposals' claims, possibly none. */
export function fileRebuttals(d: Dispute, job: string, value: unknown) {
  requirePhase(d, 'rebut', job);
  const drafts = list(value, 'rebuttals', d.rules.max_rebuttals);
  const seen = new Set<string>();
  for (const raw of drafts) {
    const r = record(raw, 'a rebuttal');
    const target = d.claims.find((claim) => claim.id === r.target);
    check(target, 'Target a claim of this dispute by its ID');
    check(target.proposal !== job, 'Rebut another proposal, not your own');
    check(!proposalOf(d, target.proposal).withdrawn, 'That proposal was withdrawn');
    check(
      target.status === 'supported' || target.status === 'contested',
      `Claim ${target.id} is already ${target.status}`,
    );
    const draft = claimDraft(d, raw);
    // A rebuttal on another check contests the claim, so it must show that the target fails that
    // check; a passing result there ("test exits 0" against a speed claim) shows nothing adverse.
    check(
      draft.check === target.check ||
        draft.expect.exit_not === 0 ||
        (draft.expect.exit !== undefined && draft.expect.exit !== 0),
      'A rebuttal on another check must show that check failing: expect {exit_not: 0} or a non-zero {exit}',
    );
    const key = sha256Digest([target.id, draft.check, draft.expect]);
    check(!seen.has(key), 'Each rebuttal needs a different target, check or expectation');
    seen.add(key);
    const rebuttal: Rebuttal = {
      id: next(d, 'B'),
      by: job,
      target: target.id,
      round: d.round,
      ...draft,
      status: 'pending',
    };
    d.rebuttals.push(rebuttal);
    queueRun(d, 'rebuttal', rebuttal.id, target.proposal, rebuttal.check);
  }
  d.filed.push(job);
  return drafts.length;
}

/** A team defends, revises or withdraws its contested claims. */
export function fileResponses(d: Dispute, job: string, value: unknown) {
  requirePhase(d, 'respond', job);
  const contested = d.claims.filter((c) => c.proposal === job && c.status === 'contested');
  const drafts = list(value, 'responses', contested.length);
  const answered = new Set<string>();
  for (const raw of drafts) {
    const r = record(raw, 'a response');
    const claim = contested.find((c) => c.id === r.claim);
    check(claim, 'Respond only to your own contested claims');
    check(!answered.has(claim.id), 'Respond once per claim');
    answered.add(claim.id);
    if (r.action === 'withdraw') {
      claim.status = 'withdrawn';
    } else if (r.action === 'defend') {
      const draft = claimDraft(d, raw);
      const defense: Defense = {
        id: next(d, 'F'),
        claim: claim.id,
        round: d.round,
        ...draft,
        status: 'pending',
      };
      d.defenses.push(defense);
      queueRun(d, 'defense', defense.id, job, defense.check);
    } else {
      check(r.action === 'revise', 'Choose defend, revise or withdraw');
      const draft = claimDraft(d, r.revised);
      claim.status = 'superseded';
      const revised: Claim = {
        id: next(d, 'C'),
        proposal: job,
        round: d.round,
        ...draft,
        status: 'pending',
        commit: proposalOf(d, job).commit as string,
        revises: claim.id,
      };
      d.claims.push(revised);
      queueRun(d, 'claim', revised.id, job, revised.check);
    }
  }
  d.filed.push(job);
  return drafts.length;
}

/** The runner reports one execution. The policy, not the runner, judges the expectation. */
export function recordRun(d: Dispute, runID: unknown, observedValue: unknown) {
  check(d.state === 'arguing', 'This dispute no longer accepts evidence');
  const run = d.runs.find((r) => r.id === runID);
  check(run, 'Unknown evidence run');
  check(run.status === 'pending', `Run ${run.id} is already ${run.status}`);
  const observed = normalizeObserved(observedValue);
  run.observed = observed;
  // A dirty or moved worktree verifies nothing: neither pass nor fail.
  if (observed.stale) {
    run.status = 'stale';
    const entry =
      run.kind === 'claim'
        ? d.claims.find((c) => c.id === run.ref)
        : run.kind === 'defense'
          ? d.defenses.find((f) => f.id === run.ref)
          : d.rebuttals.find((b) => b.id === run.ref);
    if (entry?.status === 'pending') entry.status = 'unverified';
    return run;
  }
  run.status = 'done';
  if (run.kind === 'claim') {
    const claim = d.claims.find((c) => c.id === run.ref) as Claim;
    run.holds = evaluate(claim.expect, observed);
    if (claim.status === 'pending') claim.status = run.holds ? 'supported' : 'refuted';
    return run;
  }
  if (run.kind === 'defense') {
    const defense = d.defenses.find((f) => f.id === run.ref) as Defense;
    run.holds = evaluate(defense.expect, observed);
    defense.status = run.holds ? 'holds' : 'fails';
    return run;
  }
  const rebuttal = d.rebuttals.find((b) => b.id === run.ref) as Rebuttal;
  const target = d.claims.find((c) => c.id === rebuttal.target) as Claim;
  run.holds = evaluate(rebuttal.expect, observed);
  if (!run.holds) rebuttal.status = 'invalid';
  else if (target.status !== 'supported' && target.status !== 'contested') rebuttal.status = 'moot';
  // A same-check rebuttal is a re-measurement: it refutes only when that measurement breaks the
  // claim's own expectation. Two bounds that both hold ("ops >= 2M" and "ops < 10M") contradict nothing.
  else if (rebuttal.check === target.check && evaluate(target.expect, observed))
    rebuttal.status = 'invalid';
  else {
    rebuttal.status = 'valid';
    target.status = rebuttal.check === target.check ? 'refuted' : 'contested';
  }
  return run;
}

export function openPoints(d: Dispute) {
  return d.claims.filter((c) => c.status === 'contested' && !proposalOf(d, c.proposal).withdrawn);
}

function noShrinkStreak(d: Dispute) {
  let streak = 0;
  for (let i = d.history.length - 1; i > 0; i--) {
    if (d.history[i].open_points >= d.history[i - 1].open_points) streak++;
    else break;
  }
  return streak;
}

export function decisionPackage(d: Dispute, stop: StopReason): DecisionPackage {
  const statuses: ClaimStatus[] = [
    'pending',
    'supported',
    'refuted',
    'contested',
    'superseded',
    'withdrawn',
    'unverified',
  ];
  // A metric point needs a measured value from every live proposal and a strict best.
  const live = liveProposals(d);
  const metrics = Object.keys(d.checks)
    .sort()
    .flatMap((checkID) => {
      const { metric, better } = d.checks[checkID];
      if (!metric) return [];
      const values = live.flatMap((p) => {
        const run = [...d.runs]
          .reverse()
          .find(
            (r) =>
              r.job === p.job &&
              r.commit === p.commit &&
              r.check === checkID &&
              r.status === 'done' &&
              r.observed?.metrics[metric] !== undefined,
          );
        return run
          ? [{ job: p.job, value: run.observed?.metrics[metric] as number, run: run.id }]
          : [];
      });
      if (!values.length) return [];
      let leader: string | undefined;
      if (better && values.length >= 2 && values.length === live.length) {
        const [first, second] = [...values].sort((a, b) =>
          better === 'lower' ? a.value - b.value : b.value - a.value,
        );
        if (first.value !== second.value) leader = first.job;
      }
      return [
        {
          check: checkID,
          metric,
          ...(better ? { better } : {}),
          values,
          ...(leader ? { leader } : {}),
        },
      ];
    });
  const proposals = d.proposals.map((p) => {
    const counts = Object.fromEntries(statuses.map((s) => [s, 0])) as Record<ClaimStatus, number>;
    for (const claim of d.claims) if (claim.proposal === p.job) counts[claim.status]++;
    const metric_wins = metrics.filter((m) => m.leader === p.job).length;
    return {
      job: p.job,
      ...(p.commit ? { commit: p.commit } : {}),
      withdrawn: !!p.withdrawn,
      counts,
      metric_wins,
      score: counts.supported - counts.refuted + metric_wins,
    };
  });
  const open = openPoints(d).map((claim) => ({
    claim: claim.id,
    proposal: claim.proposal,
    rebuttals: d.rebuttals
      .filter((b) => b.target === claim.id && b.status === 'valid')
      .map((b) => b.id),
    defenses: d.defenses
      .filter((f) => f.claim === claim.id && f.status !== 'moot')
      .map((f) => f.id),
  }));
  const scored = proposals.filter((p) => !p.withdrawn);
  const best = Math.max(...scored.map((p) => p.score));
  const leaders = scored.filter((p) => p.score === best);
  const recommendation: DecisionPackage['recommendation'] = open.length
    ? {
        outcome: 'split',
        reason: `${open.length} open point(s) rest on conflicting executed evidence`,
      }
    : leaders.length === 1
      ? {
          outcome: 'adopt',
          proposal: leaders[0].job,
          reason: `Highest score (${best}: supported minus refuted plus metric wins) with no open points`,
        }
      : { outcome: 'undecided', reason: 'Evidence does not separate the proposals' };
  const body = { stop, round: d.round, proposals, metrics, open_points: open, recommendation };
  return { ...body, digest: sha256Digest(body) };
}

function enterDecision(d: Dispute, stop: StopReason) {
  for (const run of d.runs) if (run.status === 'pending') run.status = 'abandoned';
  for (const claim of d.claims) if (claim.status === 'pending') claim.status = 'unverified';
  for (const rebuttal of d.rebuttals) if (rebuttal.status === 'pending') rebuttal.status = 'moot';
  for (const defense of d.defenses) if (defense.status === 'pending') defense.status = 'fails';
  const last = d.history.at(-1);
  if (last?.round === d.round) last.stop = stop;
  else d.history.push({ round: d.round, open_points: openPoints(d).length, stop });
  d.state = 'decision';
  d.package = decisionPackage(d, stop);
}

/** Moves completed phases forward. Returns short notes for the room message. */
export function advance(d: Dispute) {
  const notes: string[] = [];
  while (d.state === 'arguing') {
    const live = liveProposals(d);
    if (live.length < 2) {
      enterDecision(d, 'withdrawn');
      notes.push('decision: a single proposal remains');
      break;
    }
    if (d.runs.some((r) => r.status === 'pending')) break;
    const needed =
      d.phase === 'respond'
        ? live.filter((p) => d.claims.some((c) => c.proposal === p.job && c.status === 'contested'))
        : live;
    if (needed.some((p) => !d.filed.includes(p.job))) break;
    d.filed = [];
    if (d.phase === 'submit') {
      d.phase = 'rebut';
      notes.push(`round ${d.round}: rebuttals open`);
      continue;
    }
    if (d.phase === 'rebut') {
      d.phase = 'respond';
      continue;
    }
    const open = openPoints(d).length;
    d.history.push({ round: d.round, open_points: open });
    const stop: StopReason | undefined =
      open === 0
        ? 'converged'
        : d.round >= d.rules.max_rounds
          ? 'max_rounds'
          : noShrinkStreak(d) >= d.rules.no_shrink_rounds
            ? 'no_shrink'
            : undefined;
    if (stop) {
      enterDecision(d, stop);
      notes.push(`decision: ${stop}, ${open} open point(s)`);
      break;
    }
    d.round++;
    d.phase = 'submit';
    notes.push(`round ${d.round - 1} closed with ${open} open point(s); round ${d.round} opens`);
  }
  return notes;
}

/** Whether the team behind this proposal still owes a filing in the current phase. */
export function owesFiling(d: Dispute, job: string) {
  if (d.state !== 'arguing' || d.filed.includes(job)) return false;
  const p = d.proposals.find((entry) => entry.job === job);
  if (!p || p.withdrawn) return false;
  if (d.phase !== 'respond') return true;
  return d.claims.some((c) => c.proposal === job && c.status === 'contested');
}

export function escalate(d: Dispute) {
  check(d.state === 'arguing', 'Only an argued dispute can be escalated');
  enterDecision(d, 'owner');
}

export function withdrawProposal(d: Dispute, job: string) {
  check(d.state === 'arguing', 'Withdraw while the dispute is argued');
  const p = proposalOf(d, job);
  check(!p.withdrawn, 'This proposal was already withdrawn');
  p.withdrawn = true;
  d.filed = d.filed.filter((id) => id !== job);
  // Runs against the withdrawn proposal, rebuttals of it included, are no longer needed.
  for (const run of d.runs) {
    if (run.status !== 'pending' || run.job !== job) continue;
    run.status = 'abandoned';
    const rebuttal = run.kind === 'rebuttal' && d.rebuttals.find((b) => b.id === run.ref);
    if (rebuttal) rebuttal.status = 'moot';
    const defense = run.kind === 'defense' && d.defenses.find((f) => f.id === run.ref);
    if (defense) defense.status = 'moot';
  }
  for (const claim of d.claims)
    if (claim.proposal === job && claim.status === 'pending') claim.status = 'unverified';
}

/**
 * Applies the owner's verdict. Returns the proposal jobs that must stop and the lines the channel's
 * decision record carries: rationale, package digest, dissent and spikes. Dissent and spikes name
 * claim IDs only; their text stays in the verdict on the board, which keeps the record bounded.
 */
export function applyVerdict(
  d: Dispute,
  input: { outcome: unknown; proposal: unknown; rationale: unknown; by: string; revision: number },
) {
  check(d.state === 'decision' && d.package, 'This dispute is not awaiting a verdict');
  const outcome = input.outcome;
  check(
    outcome === 'adopt' || outcome === 'split' || outcome === 'defer',
    'Choose adopt, split or defer',
  );
  const rationale = text(input.rationale, 'a written rationale', 2000);
  let winner: string | undefined;
  if (outcome === 'adopt') {
    const p = d.proposals.find((entry) => entry.job === input.proposal);
    check(p && !p.withdrawn, 'Adopt one live proposal of this dispute');
    check(p.commit, 'Adopt a proposal that submitted a commit');
    winner = p.job;
  } else check(input.proposal === undefined, 'Only adopt names a proposal');
  const dissent =
    outcome === 'adopt'
      ? liveProposals(d)
          .filter((p) => p.job !== winner)
          .map((p) => ({
            job: p.job,
            claims: d.claims
              .filter(
                (c) =>
                  c.proposal === p.job && (c.status === 'supported' || c.status === 'contested'),
              )
              .map(({ id, text, check, status }) => ({ id, text, check, status })),
          }))
          .filter((entry) => entry.claims.length)
      : [];
  const spikes =
    outcome === 'split'
      ? openPoints(d).map((claim) => ({
          claim: claim.id,
          question: `Resolve ${claim.id} of ${claim.proposal}: "${claim.text}" holds on ${claim.check} but valid rebuttals (${d.rebuttals
            .filter((b) => b.target === claim.id && b.status === 'valid')
            .map((b) => `${b.id} on ${b.check}`)
            .join(', ')}) contradict it`,
        }))
      : [];
  d.verdict = {
    outcome,
    ...(winner ? { proposal: winner } : {}),
    rationale,
    by: input.by,
    revision: input.revision,
    package_digest: d.package.digest,
    dissent,
    spikes,
  };
  d.state = outcome === 'adopt' ? 'adopted' : outcome === 'split' ? 'split' : 'deferred';
  const rec = d.package.recommendation;
  const record = [
    `Rationale: ${rationale}`,
    `Decision package ${d.package.digest} · round ${d.package.round} · stop ${d.package.stop} · recommended ${rec.outcome}${rec.proposal ? ` ${rec.proposal}` : ''}`,
  ];
  if (dissent.length)
    record.push(
      `Dissent: ${dissent.map((entry) => `${entry.job} ${entry.claims.map((c) => `${c.id} ${c.status}`).join(', ')}`).join('; ')}`,
    );
  if (spikes.length) record.push(`Spikes: ${spikes.map((s) => s.claim).join(', ')}`);
  const stops =
    outcome === 'defer' ? [] : d.proposals.map((p) => p.job).filter((job) => job !== winner);
  return { stops, record };
}

export function reopen(d: Dispute) {
  check(d.state === 'deferred' && d.verdict, 'Only a deferred dispute can be reopened');
  d.previous_verdicts = [...(d.previous_verdicts ?? []), d.verdict];
  delete d.verdict;
  delete d.package;
  d.state = 'arguing';
  d.round++;
  d.phase = 'submit';
  d.filed = [];
}

/** A dispute that is still deciding which proposal wins. */
export function undecided(d: Dispute) {
  return d.state === 'arguing' || d.state === 'decision' || d.state === 'deferred';
}
