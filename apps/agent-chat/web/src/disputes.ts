// Dispute desk view model (docs/adversarial-mode.md, "Web UI"). Read-only mirror of the board
// fields in lib/company-dispute.ts that the desk shows, plus the owner action payloads.

export type Comparison = "<" | "<=" | ">" | ">=" | "==" | "!=";
export interface Expect {
  exit?: number;
  exit_not?: number;
  metric?: string;
  op?: Comparison;
  value?: number;
}
/** Which way a check's metric ranks proposals; only a check with a metric has one. */
export type Better = "higher" | "lower";
export interface DisputeCheck {
  argv: string[];
  timeout_s: number;
  description: string;
  metric?: string;
  better?: Better;
}
export interface Observed {
  exit: number;
  timed_out: boolean;
  metrics: Record<string, number>;
  duration_ms: number;
  stale?: boolean;
}
export type ClaimStatus =
  | "pending"
  | "supported"
  | "refuted"
  | "contested"
  | "superseded"
  | "withdrawn"
  | "unverified";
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
  status: "pending" | "valid" | "invalid" | "moot" | "unverified";
}
export interface Defense {
  id: string;
  claim: string;
  round: number;
  text: string;
  check: string;
  expect: Expect;
  status: "pending" | "holds" | "fails" | "moot" | "unverified";
}
export interface EvidenceRun {
  id: string;
  kind: "claim" | "rebuttal" | "defense";
  ref: string;
  job: string;
  commit: string;
  check: string;
  status: "pending" | "done" | "stale" | "abandoned";
  observed?: Observed;
  holds?: boolean;
}
export type StopReason = "converged" | "max_rounds" | "no_shrink" | "owner" | "withdrawn";
/** One catalog check with a metric, measured on the live proposals' current commits. */
export interface MetricComparison {
  check: string;
  metric: string;
  better?: Better;
  values: { job: string; value: number; run: string }[];
  /** The strictly best proposal, set only for a ranked check every live proposal measured. */
  leader?: string;
}
export interface DecisionPackage {
  stop: StopReason;
  round: number;
  proposals: {
    job: string;
    commit?: string;
    withdrawn: boolean;
    counts: Record<ClaimStatus, number>;
    /** Supported minus refuted claims plus metric wins. */
    score: number;
    /** Absent in packages built before metric comparison. */
    metric_wins?: number;
  }[];
  /** Absent in packages built before metric comparison. */
  metrics?: MetricComparison[];
  open_points: { claim: string; proposal: string; rebuttals: string[]; defenses: string[] }[];
  recommendation: { outcome: "adopt" | "split" | "undecided"; proposal?: string; reason: string };
}
export interface Verdict {
  outcome: "adopt" | "split" | "defer";
  proposal?: string;
  rationale: string;
  by: string;
  revision: number;
  dissent: { job: string; claims: Pick<Claim, "id" | "text" | "check" | "status">[] }[];
  spikes: { claim: string; question: string }[];
}
export type Phase = "submit" | "rebut" | "respond";
export type DisputeState = "arguing" | "decision" | "adopted" | "split" | "deferred" | "cancelled";
export interface Dispute {
  id: string;
  version: number;
  title: string;
  objective: string;
  state: DisputeState;
  phase: Phase;
  round: number;
  base: { repository: string; commit: string };
  checks: Record<string, DisputeCheck>;
  rules: { max_rounds: number; no_shrink_rounds: number; max_claims: number; max_rebuttals: number };
  proposals: { job: string; commit?: string; withdrawn?: boolean }[];
  filed: string[];
  claims: Claim[];
  rebuttals: Rebuttal[];
  defenses: Defense[];
  runs: EvidenceRun[];
  history: { round: number; open_points: number; stop?: StopReason }[];
  package?: DecisionPackage;
  verdict?: Verdict;
  previous_verdicts?: Verdict[];
}
/** The board job behind a proposal; only the fields the desk shows. */
export interface ProposalJob {
  id: string;
  title: string;
  department: string;
  worker: string;
  state: string;
  request_id?: string;
}

export const stateLabels: Record<DisputeState, string> = {
  arguing: "Arguing",
  decision: "Awaiting verdict",
  adopted: "Adopted",
  split: "Split",
  deferred: "Deferred",
  cancelled: "Cancelled",
};
export const phaseLabels: Record<Phase, string> = {
  submit: "submissions",
  rebut: "rebuttals",
  respond: "responses",
};
export const betterLabels: Record<Better, string> = {
  higher: "Higher is better",
  lower: "Lower is better",
};
export const stopLabels: Record<StopReason, string> = {
  converged: "No open points left",
  max_rounds: "Round limit reached",
  no_shrink: "Open points stopped shrinking",
  owner: "Escalated by the owner",
  withdrawn: "Fewer than two proposals left",
};

export const undecided = (d: Pick<Dispute, "state">) =>
  d.state === "arguing" || d.state === "decision" || d.state === "deferred";

/**
 * Which ordinary task actions the policy allows on a proposal task: it is never revised,
 * cancelled only once its dispute is decided, and submitted for review only after adoption.
 */
export function proposalTaskActions(disputes: Dispute[] | undefined, job: { id: string; dispute?: string }) {
  if (!job.dispute) return { revise: true, cancel: true, submit: true };
  const d = disputes?.find((entry) => entry.id === job.dispute);
  const adopted = d?.state === "adopted" && d.verdict?.proposal === job.id;
  return { revise: false, cancel: !d || !undecided(d), submit: adopted };
}

export function competingReviewer(
  job: { id: string; dispute?: string },
  member: string,
  jobs: { id: string; dispute?: string; worker: string; department: string }[],
  teams: { id: string; lead: string; staff: string[] }[],
) {
  return !!job.dispute && jobs.some(other => {
    if (job.dispute !== other.dispute || job.id === other.id) return false;
    const team = teams.find(d => d.id === other.department);
    return member === other.worker || member === team?.lead || !!team?.staff.includes(member);
  });
}

export interface SpikeTask {
  claim: string;
  question: string;
  /** The live or accepted task created for this spike. */
  task?: { id: string; state: string };
  /** Prefilled `create` fields when no live task exists; `previous` is the last cancelled attempt. */
  draft?: { request_id: string; title: string; acceptance: string; previous?: string };
}

/**
 * One row per spike of a split verdict. The owner creates each task and picks its department; the
 * request ID names the dispute, the claim and the attempt, so a repeated click reuses the task and
 * a cancelled attempt can be replaced by a new one.
 */
export function spikeTasks(d: Dispute, jobs: ProposalJob[] = []): SpikeTask[] {
  if (d.state !== "split" || !d.verdict) return [];
  return d.verdict.spikes.map(({ claim, question }) => {
    const prefix = `spike:${d.id}:${claim}:`;
    const attempts = jobs.filter((j) => j.request_id?.startsWith(prefix));
    const current = attempts.find((j) => j.state !== "cancelled");
    if (current) return { claim, question, task: { id: current.id, state: current.state } };
    return {
      claim,
      question,
      draft: {
        request_id: prefix + (attempts.length + 1),
        title: `Spike ${d.id} ${claim}: ${question}`.slice(0, 500),
        acceptance: `Report whether ${claim} holds against its valid rebuttals, citing check runs or evidence the owner can repeat`,
        ...(attempts.length ? { previous: attempts.at(-1)!.id } : {}),
      },
    };
  });
}

export function describeExpect(e: Expect) {
  if (e.exit !== undefined) return `exit ${e.exit}`;
  if (e.exit_not !== undefined) return `exit not ${e.exit_not}`;
  return `${e.metric} ${e.op} ${e.value}`;
}

export interface RunView {
  id: string;
  status: EvidenceRun["status"];
  holds?: boolean;
  exit?: number;
  timedOut: boolean;
  metrics: [string, number][];
  durationMs?: number;
}

/** One line for a run: status, then exit code, timeout and metrics when observed. */
export function describeRun(run: RunView) {
  if (run.status === "pending") return `${run.id} running`;
  if (run.status === "abandoned") return `${run.id} abandoned`;
  if (run.status === "stale") return `${run.id} stale worktree`;
  return [
    `${run.id} ${run.holds ? "holds" : "fails"}`,
    run.timedOut ? "timed out" : `exit ${run.exit}`,
    ...run.metrics.map(([name, value]) => `${name}=${value}`),
  ].join(" · ");
}

export interface FilingView {
  id: string;
  text: string;
  check: string;
  checkDescription: string;
  expect: string;
  status: string;
  round: number;
  by?: string;
  run?: RunView;
}
export interface ClaimView extends FilingView {
  proposal: string;
  status: ClaimStatus;
  revises?: string;
  rebuttals: FilingView[];
  defenses: FilingView[];
}
export interface ProposalView {
  job: string;
  title: string;
  department?: string;
  worker?: string;
  commit?: string;
  withdrawn: boolean;
  owes: boolean;
  score: number;
  claims: ClaimView[];
}
export interface OwnerActions {
  escalate: boolean;
  cancel: boolean;
  reopen: boolean;
  verdict: boolean;
  addCheck: boolean;
}
export interface VerdictOption {
  value: string;
  label: string;
  recommended: boolean;
}
export interface DisputeView {
  id: string;
  version: number;
  title: string;
  objective: string;
  state: DisputeState;
  status: string;
  base: Dispute["base"];
  rules: Dispute["rules"];
  checks: {
    id: string;
    argv: string[];
    description: string;
    metric?: string;
    better?: string;
    timeout: number;
  }[];
  history: { round: number; openPoints: number; stop?: string }[];
  proposals: ProposalView[];
  openPoints: ClaimView[];
  package?: {
    stop: string;
    round: number;
    scores: {
      job: string;
      title: string;
      commit?: string;
      withdrawn: boolean;
      score: number;
      metricWins: number;
      counts: Record<ClaimStatus, number>;
    }[];
    /** The live proposals, in package order: one value column each. */
    columns: string[];
    metrics: {
      check: string;
      metric: string;
      direction: string;
      /** One cell per column; a proposal without a measured value has no `value`. */
      values: { job: string; value?: number; run?: string; leader: boolean }[];
      leader?: string;
    }[];
    recommendation: string;
    reason: string;
  };
  verdict?: Verdict & { label: string };
  earlierVerdicts: number;
  actions: OwnerActions;
  options: VerdictOption[];
}

/**
 * What the owner may do now: escalate or add a check while argued, decide in decision, reopen
 * when deferred.
 */
export function ownerActions(d: Dispute): OwnerActions {
  return {
    escalate: d.state === "arguing",
    cancel: undecided(d),
    reopen: d.state === "deferred" && !!d.verdict,
    verdict: d.state === "decision" && !!d.package,
    addCheck: d.state === "arguing",
  };
}

const proposalTitle = (d: Dispute, job?: ProposalJob) => {
  if (!job) return "";
  const prefix = `${d.title} · `;
  return job.title.startsWith(prefix) ? job.title.slice(prefix.length) : job.title;
};

/** Verdict choices: adopt any live proposal with a commit, split or defer. */
export function verdictOptions(d: Dispute, jobs: ProposalJob[] = []): VerdictOption[] {
  if (!ownerActions(d).verdict) return [];
  const rec = d.package?.recommendation;
  return [
    ...d.proposals
      .filter((p) => !p.withdrawn && p.commit)
      .map((p) => {
        const title = proposalTitle(
          d,
          jobs.find((j) => j.id === p.job),
        );
        return {
          value: `adopt:${p.job}`,
          label: `Adopt ${p.job}${title ? ` · ${title}` : ""}`,
          recommended: rec?.outcome === "adopt" && rec.proposal === p.job,
        };
      }),
    { value: "split", label: "Split into spikes", recommended: rec?.outcome === "split" },
    { value: "defer", label: "Defer", recommended: false },
  ];
}

export function disputeView(d: Dispute, jobs: ProposalJob[] = []): DisputeView {
  const describe = (id: string) => d.checks[id]?.description ?? "";
  // The latest run decides what the desk shows for a claim, rebuttal or defense.
  const lastRun = (kind: EvidenceRun["kind"], ref: string): RunView | undefined => {
    const run = d.runs.findLast((r) => r.kind === kind && r.ref === ref);
    return (
      run && {
        id: run.id,
        status: run.status,
        holds: run.holds,
        exit: run.observed && !run.observed.stale ? run.observed.exit : undefined,
        timedOut: !!run.observed?.timed_out,
        metrics: Object.entries(run.observed?.metrics ?? {}),
        durationMs: run.observed?.duration_ms,
      }
    );
  };
  const claimView = (c: Claim): ClaimView => ({
    id: c.id,
    proposal: c.proposal,
    text: c.text,
    check: c.check,
    checkDescription: describe(c.check),
    expect: describeExpect(c.expect),
    status: c.status,
    round: c.round,
    ...(c.revises ? { revises: c.revises } : {}),
    run: lastRun("claim", c.id),
    rebuttals: d.rebuttals
      .filter((b) => b.target === c.id && b.status === "valid")
      .map((b) => ({
        id: b.id,
        text: b.text,
        check: b.check,
        checkDescription: describe(b.check),
        expect: describeExpect(b.expect),
        status: b.status,
        round: b.round,
        by: b.by,
        run: lastRun("rebuttal", b.id),
      })),
    defenses: d.defenses
      .filter((f) => f.claim === c.id && f.status !== "moot")
      .map((f) => ({
        id: f.id,
        text: f.text,
        check: f.check,
        checkDescription: describe(f.check),
        expect: describeExpect(f.expect),
        status: f.status,
        round: f.round,
        run: lastRun("defense", f.id),
      })),
  });
  const claims = new Map(d.claims.map((c) => [c.id, claimView(c)]));
  const withdrawn = new Set(d.proposals.filter((p) => p.withdrawn).map((p) => p.job));
  const proposals = d.proposals.map((p): ProposalView => {
    const job = jobs.find((j) => j.id === p.job);
    const own = d.claims.filter((c) => c.proposal === p.job);
    return {
      job: p.job,
      title: proposalTitle(d, job),
      ...(job ? { department: job.department, worker: job.worker } : {}),
      ...(p.commit ? { commit: p.commit } : {}),
      withdrawn: !!p.withdrawn,
      owes:
        d.state === "arguing" &&
        !p.withdrawn &&
        !d.filed.includes(p.job) &&
        (d.phase !== "respond" || own.some((c) => c.status === "contested")),
      // Once the package exists its score (with metric wins) is the one the owner decides on.
      score:
        d.package?.proposals.find((x) => x.job === p.job)?.score ??
        own.filter((c) => c.status === "supported").length -
          own.filter((c) => c.status === "refuted").length,
      claims: own.map((c) => claims.get(c.id) as ClaimView),
    };
  });
  const pkg = d.package;
  const verdict = d.verdict;
  const status =
    d.state === "arguing"
      ? `Round ${d.round} of ${d.rules.max_rounds} · ${phaseLabels[d.phase]}`
      : d.state === "decision" && pkg
        ? `${stateLabels.decision} · ${stopLabels[pkg.stop]}`
        : stateLabels[d.state];
  return {
    id: d.id,
    version: d.version,
    title: d.title,
    objective: d.objective,
    state: d.state,
    status,
    base: d.base,
    rules: d.rules,
    checks: Object.entries(d.checks).map(([id, c]) => ({
      id,
      argv: c.argv,
      description: c.description,
      ...(c.metric ? { metric: c.metric } : {}),
      ...(c.better ? { better: betterLabels[c.better] } : {}),
      timeout: c.timeout_s,
    })),
    history: d.history.map((h) => ({
      round: h.round,
      openPoints: h.open_points,
      ...(h.stop ? { stop: stopLabels[h.stop] } : {}),
    })),
    proposals,
    openPoints: d.claims
      .filter((c) => c.status === "contested" && !withdrawn.has(c.proposal))
      .map((c) => claims.get(c.id) as ClaimView),
    ...(pkg
      ? {
          package: {
            stop: stopLabels[pkg.stop],
            round: pkg.round,
            scores: pkg.proposals.map((p) => ({
              job: p.job,
              title: proposals.find((entry) => entry.job === p.job)?.title ?? "",
              ...(p.commit ? { commit: p.commit } : {}),
              withdrawn: p.withdrawn,
              score: p.score,
              metricWins: p.metric_wins ?? 0,
              counts: p.counts,
            })),
            columns: pkg.proposals.filter((p) => !p.withdrawn).map((p) => p.job),
            metrics: (pkg.metrics ?? []).map((m) => ({
              check: m.check,
              metric: m.metric,
              direction: m.better ? betterLabels[m.better] : "Not ranked",
              values: pkg.proposals
                .filter((p) => !p.withdrawn)
                .map(({ job }) => {
                  const measured = m.values.find((v) => v.job === job);
                  return {
                    job,
                    ...(measured ? { value: measured.value, run: measured.run } : {}),
                    leader: m.leader === job,
                  };
                }),
              ...(m.leader ? { leader: m.leader } : {}),
            })),
            recommendation:
              pkg.recommendation.outcome === "adopt"
                ? `Adopt ${pkg.recommendation.proposal}`
                : pkg.recommendation.outcome === "split"
                  ? "Split into spikes"
                  : "No clear winner",
            reason: pkg.recommendation.reason,
          },
        }
      : {}),
    ...(verdict
      ? {
          verdict: {
            ...verdict,
            label:
              verdict.outcome === "adopt"
                ? `Adopted ${verdict.proposal}`
                : verdict.outcome === "split"
                  ? "Split into spikes"
                  : "Deferred",
          },
        }
      : {}),
    earlierVerdicts: d.previous_verdicts?.length ?? 0,
    actions: ownerActions(d),
    options: verdictOptions(d, jobs),
  };
}

/** The dispute to show first: the oldest one still undecided, else the latest. */
export function defaultDispute(disputes: Dispute[]) {
  return (disputes.find(undecided) ?? disputes.at(-1))?.id;
}

// Open-dispute form. Field errors use the keys of the form: "title", "checks.0.argv",
// "proposals.1.department" and so on.
export interface CheckFields {
  id: string;
  argv: string;
  description: string;
  metric: string;
  better: "" | Better;
  timeout: string;
}
export interface ProposalFields {
  department: string;
  title: string;
  worker: string;
}
export interface OpenFields {
  title: string;
  objective: string;
  acceptance: string;
  repository: string;
  commit: string;
  writes: string;
  rules: { max_rounds: string; no_shrink_rounds: string; max_claims: string; max_rebuttals: string };
  checks: CheckFields[];
  proposals: ProposalFields[];
}
export interface CheckSpec {
  argv: string[];
  description: string;
  timeout_s?: number;
  metric?: string;
  better?: Better;
}
export interface DisputeOpen {
  op: "dispute_open";
  title: string;
  acceptance: string;
  base: { repository: string; commit: string };
  checks: Record<string, CheckSpec>;
  rules: Partial<Dispute["rules"]>;
  proposals: { department: string; title: string; worker?: string }[];
  writes?: string[];
}
export interface DisputeAddCheck {
  op: "dispute_add_check";
  dispute: string;
  version: number;
  check: string;
  spec: CheckSpec;
}
export type Built<T> = { ok: true; payload: T } | { ok: false; errors: Record<string, string> };

export const emptyCheck = (): CheckFields => ({
  id: "",
  argv: "",
  description: "",
  metric: "",
  better: "",
  timeout: "",
});
export const emptyProposal = (): ProposalFields => ({ department: "", title: "", worker: "" });
export const emptyOpenFields = (): OpenFields => ({
  title: "",
  objective: "",
  acceptance: "",
  repository: "",
  commit: "",
  writes: "",
  rules: { max_rounds: "", no_shrink_rounds: "", max_claims: "", max_rebuttals: "" },
  checks: [emptyCheck()],
  proposals: [emptyProposal(), emptyProposal()],
});

// Same limits as normalizeDisputeSpec and dispute_open in lib/.
const checkPattern = /^[a-z0-9][a-z0-9_-]{0,39}$/;
const metricPattern = /^[A-Za-z][A-Za-z0-9_.-]{0,63}$/;
const commitPattern = /^[0-9a-f]{7,64}$/;
const ruleLimits: Record<keyof OpenFields["rules"], [number, number]> = {
  max_rounds: [1, 10],
  no_shrink_rounds: [1, 10],
  max_claims: [1, 12],
  max_rebuttals: [0, 12],
};
const maxChecks = 16;

type Errors = Record<string, string>;
function required(errors: Errors, key: string, value: string, limit: number, what: string) {
  const v = value.trim();
  if (!v || v.length > limit) errors[key] = `Enter ${what} (up to ${limit} characters).`;
  return v;
}
function whole(errors: Errors, key: string, value: string, min: number, max: number) {
  const v = value.trim();
  if (!v) return undefined;
  const n = Number(v);
  if (!Number.isSafeInteger(n) || n < min || n > max)
    errors[key] = `Use a whole number from ${min} to ${max}.`;
  return n;
}

/**
 * Validates one check of a form into its ID and catalog entry. Errors use `prefix` + the field
 * name; `taken` holds the IDs the catalog already has.
 */
function checkSpec(
  c: CheckFields,
  prefix: string,
  taken: (id: string) => boolean,
  errors: Errors,
): [string, CheckSpec] {
  const id = c.id.trim();
  if (!checkPattern.test(id))
    errors[`${prefix}id`] = "Use lowercase letters, digits, - or _ (up to 40, starting alphanumeric).";
  else if (taken(id)) errors[`${prefix}id`] = "Another check already has this name.";
  // One argument per line; surrounding blanks and empty lines are dropped.
  const argv = c.argv
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  if (argv.length < 1 || argv.length > 64)
    errors[`${prefix}argv`] = "Enter 1 to 64 arguments, one per line.";
  else if (argv.some((a) => a.length > 512 || a.includes("\0")))
    errors[`${prefix}argv`] = "Keep each argument within 512 characters, without NUL.";
  const description = required(errors, `${prefix}description`, c.description, 300, "a description");
  const metric = c.metric.trim();
  if (metric && !metricPattern.test(metric))
    errors[`${prefix}metric`] = "Start with a letter; use letters, digits, ., - or _.";
  if (c.better && !metric)
    errors[`${prefix}better`] = "Only a check that reports a metric can rank proposals.";
  const timeout = whole(errors, `${prefix}timeout`, c.timeout, 1, 3600);
  return [
    id,
    {
      argv,
      description,
      ...(timeout === undefined ? {} : { timeout_s: timeout }),
      ...(metric ? { metric } : {}),
      ...(metric && c.better ? { better: c.better } : {}),
    },
  ];
}

/** Turns the open-dispute form into the dispute_open action, or field errors. */
export function buildDisputeOpen(fields: OpenFields): Built<DisputeOpen> {
  const errors: Errors = {};
  const title = required(errors, "title", fields.title, 120, "a title");
  const objective = required(errors, "objective", fields.objective, 500, "the objective");
  const acceptance = required(errors, "acceptance", fields.acceptance, 500, "the acceptance check");
  const combined = `${objective} · Acceptance: ${acceptance}`;
  if (objective && acceptance && combined.length > 500)
    errors.acceptance = "Objective and acceptance together are limited to 485 characters.";
  const repository = required(errors, "repository", fields.repository, 200, "the repository");
  if (
    repository &&
    (/^[A-Za-z]:[\\/]/.test(repository) || repository.startsWith("/") || repository.includes("\\"))
  )
    errors.repository = "Name the repository by remote URL or name, not by a host path.";
  const commit = fields.commit.trim();
  if (!commitPattern.test(commit))
    errors.commit = "Enter a lowercase commit hash (7 to 64 hex characters).";
  const checks: DisputeOpen["checks"] = {};
  if (fields.checks.length < 1 || fields.checks.length > maxChecks)
    errors.checks = `Define between 1 and ${maxChecks} checks.`;
  fields.checks.forEach((c, i) => {
    const [id, spec] = checkSpec(c, `checks.${i}.`, (id) => Object.hasOwn(checks, id), errors);
    checks[id] = spec;
  });
  const rules: DisputeOpen["rules"] = {};
  for (const [name, [min, max]] of Object.entries(ruleLimits) as [
    keyof OpenFields["rules"],
    [number, number],
  ][]) {
    const n = whole(errors, `rules.${name}`, fields.rules[name], min, max);
    if (n !== undefined) rules[name] = n;
  }
  if (fields.proposals.length < 2 || fields.proposals.length > 6)
    errors.proposals = "A dispute needs 2 to 6 proposals.";
  const seen = new Set<string>();
  const proposals = fields.proposals.map((p, i) => {
    const key = `proposals.${i}`;
    if (!p.department) errors[`${key}.department`] = "Choose a department.";
    else if (seen.has(p.department))
      errors[`${key}.department`] = "Give each proposal its own department.";
    seen.add(p.department);
    const proposalTitle = required(errors, `${key}.title`, p.title, 120, "the approach");
    return { department: p.department, title: proposalTitle, ...(p.worker ? { worker: p.worker } : {}) };
  });
  const writes = fields.writes
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  if (Object.keys(errors).length) return { ok: false, errors };
  return {
    ok: true,
    payload: {
      op: "dispute_open",
      title,
      acceptance: combined,
      base: { repository, commit },
      checks,
      rules,
      proposals,
      ...(writes.length ? { writes } : {}),
    },
  };
}

/**
 * Turns the add-check form into the dispute_add_check action for the dispute version the owner
 * reviewed, or field errors keyed by field name ("id", "argv", ...; "checks" for a full catalog).
 */
export function buildAddCheck(
  d: Pick<Dispute, "id" | "checks">,
  version: number,
  fields: CheckFields,
): Built<DisputeAddCheck> {
  const errors: Errors = {};
  if (Object.keys(d.checks).length >= maxChecks)
    errors.checks = `This dispute already has ${maxChecks} checks, the most it can hold.`;
  const [check, spec] = checkSpec(fields, "", (id) => Object.hasOwn(d.checks, id), errors);
  if (Object.keys(errors).length) return { ok: false, errors };
  return { ok: true, payload: { op: "dispute_add_check", dispute: d.id, version, check, spec } };
}

export type OwnerOp = "escalate" | "cancel" | "reopen" | "verdict";

/** The owner action for one dispute; reopen and verdict carry the version the owner reviewed. */
export function ownerAction(
  d: Pick<Dispute, "id">,
  op: OwnerOp,
  version: number,
  verdict?: { choice: string; rationale: string },
): Built<Record<string, unknown>> {
  if (op === "escalate" || op === "cancel")
    return { ok: true, payload: { op: `dispute_${op}`, dispute: d.id } };
  if (op === "reopen") return { ok: true, payload: { op: "dispute_reopen", dispute: d.id, version } };
  const errors: Record<string, string> = {};
  const choice = verdict?.choice ?? "";
  const rationale = verdict?.rationale.trim() ?? "";
  const adopt = choice.startsWith("adopt:") ? choice.slice(6) : "";
  if (!adopt && choice !== "split" && choice !== "defer") errors.choice = "Choose an outcome.";
  if (!rationale || rationale.length > 2000)
    errors.rationale = "Write the rationale (up to 2000 characters).";
  if (Object.keys(errors).length) return { ok: false, errors };
  return {
    ok: true,
    payload: {
      op: "dispute_verdict",
      dispute: d.id,
      version,
      outcome: adopt ? "adopt" : choice,
      ...(adopt ? { proposal: adopt } : {}),
      rationale,
    },
  };
}
