/*! SPDX-License-Identifier: GPL-3.0-only */
/*! 4da36cb5b10a77d06dbbf8d98a4d4e39 */
import { sha256Digest } from './canonical.ts';
import {
  addCheck,
  advance,
  applyVerdict,
  type Dispute,
  escalate,
  fileRebuttals,
  fileResponses,
  normalizeDisputeSpec,
  owesFiling,
  recordRun,
  reopen,
  submitProposal,
  undecided,
  withdrawProposal,
} from './company-dispute.ts';
import {
  needsPeerVotes,
  normalizePolicy,
  type PeerVote,
  peerEligible,
  type ReviewPolicy,
  type ReviewState,
  recordPeerVote,
  reviewResult,
} from './company-review.ts';
import { prepareDispatch, prepareReview } from './dispatch.ts';
import { normalizeWrites, scopesConflict } from './planning.ts';
import { createSupervision, directSupervisor } from './supervision.ts';
import type { Difficulty, PacketUsage, Run } from './types.ts';
import { check, isRecord, isText } from './validate.ts';
import { applyEvents, createWorkRun } from './workflow.ts';

interface Seat {
  member_id: string;
  display_name: string;
  client_type: string;
  conversation_ref: string;
  workspace: string;
  status: string;
  muted: boolean;
  is_human: boolean;
}
interface CapacityRequest {
  revision: number;
  requested_by: string;
  supervisor: string;
  current: number;
  requested: number;
  reason: string;
}
type CapacityOutcome = 'approved' | 'declined' | 'withdrawn' | 'superseded';
interface Department {
  id: string;
  name: string;
  lead: string;
  parent: string;
  capacity: number;
  capacity_revision?: number;
  capacity_request?: CapacityRequest;
  capacity_decision?: CapacityRequest & {
    decision: CapacityOutcome;
    by: string;
    decided_revision: number;
    note?: string;
  };
  staff: string[];
}
interface GoalUpdate {
  version: number;
  objective: string;
  constraints: string[];
  criteria: string[];
  decisions: string[];
  reason?: string;
}
interface Goal extends GoalUpdate {
  revision: number;
  actor?: string;
  affected?: { id: string; version: number; department: string };
}
const workTypes = [
  'implementation',
  'debugging',
  'testing',
  'code-review',
  'research',
  'technical-product-design',
] as const;
interface WorkRequirements {
  task_type: (typeof workTypes)[number];
  difficulty: Difficulty;
}
const defaultRequirements: WorkRequirements = {
  task_type: 'implementation',
  difficulty: 'standard',
};

function workRequirements(value: unknown): WorkRequirements {
  check(
    isRecord(value) &&
      Object.keys(value).every((key) => key === 'task_type' || key === 'difficulty') &&
      workTypes.some((kind) => kind === value.task_type) &&
      typeof value.difficulty === 'string' &&
      ['routine', 'standard', 'complex'].includes(value.difficulty),
    'Choose a supported task type and difficulty',
  );
  return {
    task_type: value.task_type as WorkRequirements['task_type'],
    difficulty: value.difficulty as Difficulty,
  };
}

function taskProfile(requirements: WorkRequirements) {
  const { task_type, difficulty } = requirements;
  const domain =
    task_type === 'technical-product-design' ? 'technical-product-design' : 'software-engineering';
  const skills = [task_type];
  return { domain, task_type, difficulty, skills };
}

interface Scope {
  requirements?: WorkRequirements;
  depends_on?: string[];
  goal_version?: number;
  constraints?: string[];
  review_policy?: ReviewPolicy;
  department: string;
  title: string;
  acceptance: string;
  writes: string[];
  worker: string;
}
interface ExcludedVote extends PeerVote {
  excluded_at: number;
}
interface ReviewRecord {
  revision: number;
  version: number;
  goal_version: number;
  reviewer: string;
  worker: string;
  decision: 'accepted' | 'returned';
  criterion: string;
  result: string;
  submitted_evidence: string;
  note?: string;
  evidence?: string;
  votes?: ReviewState['review_votes'];
  excluded_votes?: ExcludedVote[];
  peer_signoff?: boolean;
}
interface Job extends Scope, ReviewState {
  dismissed_worker_name?: string;
  previous_review_authority?: string;
  review_history?: ReviewRecord[];
  excluded_votes?: ExcludedVote[];
  review_bindings?: Record<string, string>;
  id: string;
  version: number;
  state: 'queued' | 'assigned' | 'working' | 'stopping' | 'review' | 'accepted' | 'cancelled';
  reviewer?: string;
  request_id?: string;
  claim_revision?: number;
  from?: string;
  handoff_offer?: { actor: string; revision: number; version: number };
  source?: string;
  replacement?: Scope;
  message_source?: { seq: number; id: number; created_at: string; edited_at?: string };
  supersedes?: { id: string; version: number; revision: number };
  superseded_by?: string;
  change_request?: { actor: string; revision: number; version: number };
  stop_receipt?: { actor: string; revision: number; evidence: string };
  binding?: string;
  result?: string;
  evidence?: string;
  feedback?: string;
  reuse?: boolean;
  run?: Run;
  dispatch?: ReturnType<typeof prepareDispatch>;
  usage?: PacketUsage;
  /** Dispute this proposal task competes in. */
  dispute?: string;
  /** Isolated worktree resolved by the runner; never a host path. */
  workspace?: { kind: 'worktree'; branch: string; path_key: string };
}
interface Board {
  goals?: Goal[];
  revision: number;
  director: string;
  objective: string;
  departments: Department[];
  jobs: Job[];
  sessions: string[];
  disputes?: Dispute[];
  /** D12: committed plans with their request digest and the IDs given to each ref. */
  plans?: PlanRecord[];
}
interface PlanRecord {
  request_id: string;
  digest: string;
  revision: number;
  actor: string;
  departments: Record<string, string>;
  tasks: Record<string, string>;
}
type ScopeSource = Pick<
  Action,
  | 'requirements'
  | 'review_policy'
  | 'constraints'
  | 'depends_on'
  | 'writes'
  | 'title'
  | 'acceptance'
>;
interface Action {
  departments?: unknown;
  tasks?: unknown;
  capacity_revision?: number;
  requirements?: WorkRequirements;
  depends_on?: string[];
  goal?: GoalUpdate;
  goal_version?: number;
  review_policy?: ReviewPolicy;
  decision?: 'approve' | 'changes' | 'withdraw';
  vote_revision?: number;
  review_revision?: number;
  failed_constraint?: number;
  op: string;
  request_id?: string;
  id?: string;
  version?: number;
  title?: string;
  department?: string;
  parent?: string;
  member?: string;
  previous?: string;
  worker?: string;
  capacity?: number;
  constraints?: string[];
  writes?: string[];
  acceptance?: string;
  result?: string;
  evidence?: string;
  note?: string;
  usage?: PacketUsage;
  dispute?: string;
  base?: unknown;
  checks?: unknown;
  rules?: unknown;
  proposals?: unknown;
  commit?: string;
  claims?: unknown;
  rebuttals?: unknown;
  responses?: unknown;
  run?: string;
  observed?: unknown;
  outcome?: string;
  rationale?: string;
  proposal?: string;
  check?: string;
  spec?: unknown;
}
export interface CompanyRequest {
  /** Internal only. The Hub binds this change to an owner-authorized invitation removal. */
  dismissal?: { member: string; successors: Record<string, string> };
  /** A prior committed event for this room, sender and request ID. */
  previousFollowUp?: {
    revision: number;
    id: string;
    version: number;
    goal_version: number;
    worker: string;
    note: string;
  };
  /** A chat reference validated by the Hub before commit. */
  messageSource?: Job['message_source'] & { room: string };
  room: string;
  actor: string;
  human: boolean;
  /** Set by the Hub only for the owner-side check runner; agent seats never carry it. */
  runner?: boolean;
  /** Host folder of this room's proposal worktrees; inbox only, never stored on the board. */
  worktreeRoot?: string;
  lead?: boolean;
  workerOnly?: boolean;
  held?: boolean;
  leadSeats?: string[];
  /** Effective review grants when group responsibilities are enabled. */
  reviewSeats?: string[];
  /** Every invitation seat in the room; its client binding does not decide authority. */
  invitedSeats?: string[];
  /** D50: the resolved work roles of every invitation seat, sent by the Hub. */
  workRoles?: Record<string, WorkRole[]>;
  roster: Seat[];
  board: Board | null;
  change: Action;
}
export type WorkRole = 'plan' | 'execute' | 'review' | 'dispatch';
// The work role an AI seat needs for each operation (D50); positions still bound where it may act.
// Submitting or stopping work already started, the owner's operations and dispute participation
// need no role. Who may close a review beyond this is D52's review policy.
const WORK_OF_OP: Partial<Record<string, WorkRole>> = {
  open: 'plan',
  intake: 'plan',
  department: 'plan',
  rename_department: 'plan',
  remove_department: 'plan',
  create: 'plan',
  revise: 'plan',
  cancel: 'plan',
  claim: 'execute',
  start: 'execute',
  vote: 'review',
  accept: 'review',
  return: 'review',
  assign: 'dispatch',
  staff_assign: 'dispatch',
  plan: 'plan',
  follow_up: 'dispatch',
  handoff: 'dispatch',
  offer_handoff: 'dispatch',
  staff: 'dispatch',
  release: 'dispatch',
  capacity: 'dispatch',
  request_capacity: 'dispatch',
  approve_capacity: 'dispatch',
  decline_capacity: 'dispatch',
  withdraw_capacity: 'dispatch',
};
const WORK_REFUSAL: Record<WorkRole, string> = {
  plan: 'Your access groups do not allow planning work. Send the brief to a member who may plan.',
  execute: 'Your access groups do not allow taking work. Ask the lead to assign another employee.',
  review: 'Your access groups do not allow reviewing work. Ask the owner or another reviewer.',
  dispatch:
    'Your access groups do not allow dispatching work. Send the brief to a member who may dispatch.',
};
// Operations open to worker-level invitations when the Hub sends no work roles.
const WORKER_OPS = [
  'claim',
  'start',
  'submit',
  'stopped',
  'vote',
  'dispute_submit',
  'dispute_rebut',
  'dispute_respond',
  'dispute_withdraw',
];
function invitedSeat(input: CompanyRequest, id: string) {
  return input.invitedSeats
    ? input.invitedSeats.includes(id)
    : input.roster.find((s) => s.member_id === id)?.client_type === 'invited';
}
/**
 * D50: whether a seat holds a work role. The Hub sends the resolved roles of every invitation
 * seat; seats outside an invitation are not limited by roles. Without workRoles the invitation
 * role decides as before D50: the actor's lead and workerOnly flags, and leadSeats for others.
 */
function holdsWork(input: CompanyRequest, id: string, role: WorkRole) {
  if (input.workRoles) return !invitedSeat(input, id) || !!input.workRoles[id]?.includes(role);
  if (id === input.actor)
    return role === 'plan'
      ? input.lead === true && !input.workerOnly
      : role !== 'dispatch' || !input.workerOnly;
  return (
    !invitedSeat(input, id) ||
    !!input.leadSeats?.includes(id) ||
    role === 'execute' ||
    role === 'review'
  );
}
const label = (s: unknown, field: string, limit = 500) => {
  check(isText(s) && s.trim().length <= limit, `Supply ${field} (up to ${limit} characters)`);
  return s.trim();
};
function taskConstraints(value: unknown) {
  check(Array.isArray(value) && value.length <= 12, 'Supply up to 12 task constraints');
  const rules = value.map((line) => label(line, 'a task constraint'));
  check(new Set(rules).size === rules.length, 'Remove duplicate task constraints');
  return rules;
}

function reviewField(value: unknown, field: string, required: boolean) {
  if (!required && (value === undefined || (typeof value === 'string' && !value.trim()))) return '';
  return label(value, field);
}
const live = (j: Job) => !['cancelled', 'accepted'].includes(j.state);
// A task ID is T plus the revision that created it; plans and disputes add a letter.
const taskRevision = (id: string) => Number.parseInt(id.slice(1), 10);
const planDepartmentFields = ['ref', 'title', 'member', 'capacity', 'parent'];
const planTaskFields = [
  'ref',
  'department',
  'title',
  'acceptance',
  'writes',
  'requirements',
  'depends_on',
  'constraints',
  'review_policy',
];
function planList(value: unknown, field: string, min: number, max: number) {
  const list = value === undefined && min === 0 ? [] : value;
  check(
    Array.isArray(list) && list.length >= min && list.length <= max,
    `Supply ${min ? `${min} to ${max}` : `up to ${max}`} ${field} in the plan`,
  );
  check(list.every(isRecord), `Describe each of the plan's ${field} as an object`);
  return list as Record<string, unknown>[];
}
// Refs name new entries within one plan; departments and tasks use separate names.
function planRef(entry: Record<string, unknown>, seen: Map<string, string>, fields: string[]) {
  check(
    Object.keys(entry).every((key) => fields.includes(key)),
    `Use only ${fields.join(', ')} in each plan entry`,
  );
  const ref = entry.ref;
  check(
    typeof ref === 'string' && /^[a-z0-9][a-z0-9_-]{0,31}$/.test(ref),
    'Name each plan entry with a ref of up to 32 lowercase letters, digits, - or _',
  );
  check(!seen.has(ref), `Use each ref once in the plan: ${ref}`);
  return ref;
}
const chatOnly = (s: Seat) =>
  ['codex-worker', 'omp-worker', 'claude-worker', 'antigravity-worker'].includes(
    s.client_type.trim().toLowerCase(),
  );
function context(s: Seat) {
  return sha256Digest([
    s.client_type,
    s.conversation_ref.trim().toLowerCase() || s.member_id,
    s.workspace,
  ]);
}
function peerContext(seat: Seat) {
  return sha256Digest([
    seat.client_type.trim().toLowerCase(),
    seat.conversation_ref.trim().toLowerCase() || seat.member_id,
  ]);
}

/** Workers, leads and staff of the other proposals of a dispute: never independent of this one. */
function competitors(board: Board, job: Job) {
  if (!job.dispute) return [];
  return board.jobs
    .filter((other) => other.dispute === job.dispute && other.id !== job.id)
    .flatMap((other) => {
      const d = board.departments.find((entry) => entry.id === other.department);
      return [other.worker, ...(d ? [d.lead, ...d.staff] : [])];
    });
}

const panel = 'peer_review';

function panelReview(board: Board, job: Job) {
  return (
    (job.worker === board.director || job.reviewer === panel) &&
    job.review_policy?.mode === 'cross_review'
  );
}

function canVote(board: Board, job: Job, seat: Seat, access: CompanyRequest) {
  const member = seat.member_id;
  if (
    !holdsWork(access, member, 'review') ||
    (access.reviewSeats && !access.reviewSeats.includes(member))
  )
    return false;
  const eligible = panelReview(board, job)
    ? access.leadSeats?.includes(member) || job.review_policy?.reviewers?.includes(member)
    : member === board.director ||
      board.departments.some((d) => d.lead === member || d.staff.includes(member)) ||
      job.review_policy?.reviewers?.includes(member);
  return (
    !!eligible &&
    !seat.is_human &&
    !chatOnly(seat) &&
    !competitors(board, job).includes(member) &&
    peerEligible(
      job,
      member,
      job.binding === context(seat) || job.review_bindings?.[job.worker] === peerContext(seat),
    )
  );
}

// A recorded vote can outlive its connection. A changed identity or lost authority
// makes it ineligible. Do not change stored votes as a side effect of reading.
function ineligibleVotes(board: Board, job: Job, access: CompanyRequest) {
  if (!panelReview(board, job)) return [];
  return (job.review_votes ?? []).filter((v) => {
    const peer = access.roster.find((s) => s.member_id === v.member);
    return (
      !peer ||
      peer.muted ||
      !canVote(board, job, peer, access) ||
      job.review_bindings?.[v.member] !== peerContext(peer)
    );
  });
}

function excludeVotes(job: Job, excluded: PeerVote[], revision: number) {
  if (!excluded.length) return;
  job.excluded_votes = [
    ...(job.excluded_votes ?? []),
    ...excluded.map((v) => ({ ...v, excluded_at: revision })),
  ];
  job.review_votes = job.review_votes?.filter((v) => !excluded.includes(v));
  for (const v of excluded) delete job.review_bindings?.[v.member];
}

// Existing in-flight runs named the owner before director deliveries had a peer gate.
// Preserve the original assignment journal and record the transition on this review.
function bindPanel(job: Job, run: Run, owner: string) {
  const packet = run.packets.work_delivery;
  if (packet?.supervisor_context === panel) return;
  const prior = prepareReview(run, 'work_delivery');
  check(
    prior.actor_context === owner &&
      job.reviewer === owner &&
      packet.assignment?.owner_context === job.worker &&
      packet.result &&
      run.supervision,
    'Cannot resolve the original review assignment',
  );
  job.previous_review_authority = owner;
  job.reviewer = panel;
  run.supervision = createSupervision(owner, [
    { supervisor_context: owner, subordinate_context: panel },
    ...run.supervision.reporting_lines.map((line) =>
      line.subordinate_context === job.worker ? { ...line, supervisor_context: panel } : line,
    ),
  ]);
  packet.supervisor_context = panel;
  packet.assignment.supervisor_context = panel;
  packet.assignment.reviewer_context = panel;
}

function reporting(board: Board) {
  // Acting owners can cover several vacancies, including a nested department.
  const owner = [board.director, ...board.departments.map((d) => d.lead)].find((id) =>
    id.startsWith('human_'),
  );
  const lines = board.departments.flatMap((d) => [
    ...(d.lead === owner || (d.lead === board.director && !d.parent)
      ? []
      : [{ supervisor_context: supervisor(board, d), subordinate_context: d.lead }]),
    ...d.staff.map((subordinate_context) => ({ supervisor_context: d.lead, subordinate_context })),
  ]);
  if (owner && board.director !== owner)
    lines.push({ supervisor_context: owner, subordinate_context: board.director });
  return createSupervision(owner ?? board.director, lines);
}
// A member is free when no live task holds it as worker or as the replacement worker.
// A submitted version reserves its paths and reviewer, but no longer executes.
function executing(j: Job) {
  return j.state === 'assigned' || j.state === 'working' || j.state === 'stopping';
}

function busy(board: Board, member: string, binding?: string, except?: string) {
  return board.jobs.some(
    (j) =>
      j.id !== except &&
      executing(j) &&
      (j.worker === member ||
        j.replacement?.worker === member ||
        (!!binding && j.binding === binding)),
  );
}

function namedReviewer(input: CompanyRequest, job: Scope, seat: Seat) {
  return job.review_policy?.reviewers?.some(
    (id) =>
      id === seat.member_id ||
      input.roster.some((peer) => peer.member_id === id && peerContext(peer) === peerContext(seat)),
  );
}

function reviewConflict(
  board: Board,
  job: Scope & Pick<Job, 'workspace'>,
  seat: Seat,
  except: string,
) {
  const binding = context(seat);
  return board.jobs.find(
    (other) =>
      other.id !== except &&
      other.state === 'review' &&
      (other.worker === seat.member_id || other.binding === binding) &&
      writesConflict(job, other),
  );
}

function department(board: Board, id: unknown) {
  const d = board.departments.find((d) => d.id === id);
  check(d, 'Select a department in this room');
  return d;
}

function originalTask(board: Board, job: Job) {
  return (
    board.jobs.find(
      (other) =>
        live(other) &&
        other.department === job.department &&
        other.from === job.from &&
        other.dispute === job.dispute &&
        taskKey(other) === taskKey(job),
    ) ?? job
  );
}

function taskKey(scope: Pick<Scope, 'title' | 'acceptance' | 'writes'>) {
  const clean = (value: string) => value.trim().replace(/\s+/g, ' ');
  return sha256Digest([
    clean(scope.title),
    clean(scope.acceptance),
    scope.writes.map((w) => w.toLowerCase()).sort(),
  ]);
}

// Jobs in different workspaces never share files: competing proposals each own a worktree.
function writesConflict(a: Pick<Job, 'workspace' | 'writes'>, b: Job) {
  return (
    (a.workspace?.path_key ?? '') === (b.workspace?.path_key ?? '') &&
    scopesConflict(a.writes, b.writes)
  );
}

function claimBlocker(board: Board, job: Job) {
  return board.jobs.find(
    (other) =>
      other.id !== job.id &&
      ['assigned', 'working', 'stopping', 'review'].includes(other.state) &&
      writesConflict(job, other),
  );
}

function pendingHandoff(job: Job) {
  return job.state === 'queued' && !!job.from && !job.handoff_offer;
}

function prerequisites(board: Board, team: Department, ids: unknown, prior?: Job) {
  check(Array.isArray(ids) && ids.length <= 12, 'Select up to 12 prerequisite tasks');
  if (!ids.length) return [];
  const unique = new Set<string>();
  const tasks = new Map(board.jobs.map((job) => [job.id, job]));
  for (const id of ids) {
    check(typeof id === 'string' && !unique.has(id), 'Select each prerequisite once');
    const input = tasks.get(id);
    check(
      input && input !== prior && !input.dispute && input.department === team.id,
      'Select a different task from this department. Use handoff for other departments.',
    );
    check(
      input.state !== 'cancelled' && input.state !== 'stopping',
      'Replace or remove the retired prerequisite',
    );
    unique.add(id);
  }
  if (prior) {
    const pending = [...unique],
      seen = new Set<string>();
    while (pending.length) {
      const id = pending.pop();
      if (id === undefined) break;
      check(id !== prior.id, 'A replacement cannot depend on a task waiting for its predecessor');
      if (seen.has(id)) continue;
      seen.add(id);
      pending.push(...(tasks.get(id)?.depends_on ?? []));
    }
  }
  return [...unique].sort();
}

function retiredInputs(board: Board, job: Job, waiting: string[]) {
  const retired = [];
  for (const id of waiting) {
    let source = board.jobs.find((v) => v.id === id && v.department === job.department);
    if (source && source.state !== 'cancelled' && source.state !== 'stopping') continue;
    const seen = new Set([id]);
    while (source?.superseded_by && !seen.has(source.superseded_by)) {
      const next = source.superseded_by;
      seen.add(next);
      source = board.jobs.find((v) => v.id === next && v.department === job.department);
    }
    retired.push({
      id,
      ...(source && source.state !== 'cancelled' && source.state !== 'stopping'
        ? { replacement: source.id }
        : {}),
    });
  }
  return retired;
}

function waitingFor(board: Board, job: Scope) {
  return (
    job.depends_on?.filter(
      (id) =>
        !board.jobs.some(
          (source) =>
            source.id === id &&
            source.department === job.department &&
            !source.dispute &&
            source.state === 'accepted' &&
            source.result,
        ),
    ) ?? []
  );
}

function requireInputs(board: Board, job: Scope) {
  const waiting = waitingFor(board, job);
  check(
    !waiting.length,
    `Waiting for accepted inputs from ${waiting.join(', ')}. Keep this task queued.`,
  );
}

function availableForClaim(board: Board, job: Job) {
  return (
    job.state === 'queued' &&
    !pendingHandoff(job) &&
    !waitingFor(board, job).length &&
    !claimBlocker(board, job) &&
    originalTask(board, job) === job
  );
}

function lastCorrection(job: Job) {
  const prior = job.review_history?.at(-1);
  if (prior?.decision !== 'returned') return undefined;
  return {
    revision: prior.revision,
    version: prior.version,
    goal_version: prior.goal_version,
    criterion: prior.criterion,
    result: prior.result,
    evidence: prior.evidence,
    note: prior.note,
  };
}

function goalAtHead(board: Board): Goal {
  return (
    board.goals?.at(-1) ?? {
      version: 1,
      revision: 1,
      objective: board.objective,
      constraints: [],
      criteria: [],
      decisions: [],
    }
  );
}

function goalList(value: unknown, field: string) {
  check(Array.isArray(value) && value.length <= 12, `Supply up to 12 entries for ${field}`);
  const lines = value.map((line) => label(line, field));
  check(new Set(lines).size === lines.length, `Remove duplicate entries for ${field}`);
  return lines;
}

function supervisor(board: Board, team: Department) {
  return team.parent ? department(board, team.parent).lead : board.director;
}

export function nextCompanyWork(input: CompanyRequest) {
  const { room, actor, roster, board, held, workerOnly } = input;
  const seat = roster.find((m) => m.member_id === actor && !m.is_human);
  check(
    seat && !seat.muted && seat.status !== 'offline' && !chatOnly(seat),
    'Use a connected work seat',
  );
  const dispatches = holdsWork(input, actor, 'dispatch');
  const executes = holdsWork(input, actor, 'execute');
  const reviews = holdsWork(input, actor, 'review');
  const requests =
    held || !dispatches
      ? []
      : board?.departments.flatMap((d) =>
          d.capacity_request?.supervisor === actor && supervisor(board, d) === actor
            ? [{ department: d.id, name: d.name, ...d.capacity_request }]
            : [],
        );
  const goal =
    board &&
    (dispatches || holdsWork(input, actor, 'plan')) &&
    (actor === board.director || board.departments.some((d) => d.lead === actor))
      ? goalAtHead(board)
      : undefined;
  const pendingReviews = board?.jobs
    .filter((j) => j.state === 'review' && j.worker === actor)
    .map((j) => ({ id: j.id, version: j.version, department: j.department, reviewer: j.reviewer }));
  const view = {
    ...(pendingReviews?.length ? { pending_reviews: pendingReviews } : {}),
    ...(requests?.length ? { capacity_requests: requests } : {}),
    room,
    member_id: actor,
    revision: board?.revision ?? 0,
    held: !!held,
    objective: goal?.objective ?? null,
    ...(goal
      ? {
          goal: {
            version: goal.version,
            revision: goal.revision,
            constraints: goal.constraints,
            criteria: goal.criteria,
            decisions: goal.decisions,
            affected: goal.affected,
            actor: goal.actor,
            reason: goal.reason,
          },
        }
      : {}),
  };
  if (!board) return { ...view, items: [] };
  const items = [];
  for (const j of board.jobs) {
    if (!live(j)) continue;
    const d = department(board, j.department);
    const correction =
      !held &&
      j.state !== 'stopping' &&
      j.state !== 'working' &&
      (j.worker === actor || d.lead === actor || j.reviewer === actor)
        ? lastCorrection(j)
        : undefined;
    const identity = {
      ...(correction ? { correction } : {}),
      id: j.id,
      version: j.version,
      goal_version: j.goal_version ?? 1,
      ...(j.requirements ? { requirements: j.requirements } : {}),
      department: d.id,
      state: j.state,
      title: j.title,
      acceptance: j.acceptance,
      ...(j.constraints?.length ? { constraints: j.constraints } : {}),
      ...(j.depends_on?.length ? { depends_on: j.depends_on } : {}),
      ...(j.supersedes ? { supersedes: j.supersedes } : {}),
      ...(j.message_source ? { message_source: j.message_source } : {}),
    };
    const excluded = j.state === 'review' ? ineligibleVotes(board, j, input) : [];
    const ballot = (j.review_votes ?? []).filter((v) => !excluded.includes(v));
    const previousVote = ballot.find((v) => v.member === actor);
    const previousRevision = excluded.find((v) => v.member === actor)?.revision;
    const full = ballot.length >= (j.review_policy?.required_count ?? 0);
    // A pre-upgrade ballot can be full while its owner signature is still pending.
    const reconfirm = panelReview(board, j) && full && previousVote;
    if (j.worker === actor && j.state !== 'review') {
      check(j.binding === context(seat), 'Use the assigned conversation');
      if (j.state === 'stopping') {
        items.unshift({ ...identity, action: 'stopped', writes: [], release: j.writes });
      } else if (held) {
        items.push({ ...identity, action: 'wait', writes: [] });
      } else if (j.state === 'assigned') {
        items.push({ ...identity, action: 'start', writes: [], proposed_writes: j.writes });
      } else if (j.state === 'working' && j.dispute && !adoptedProposal(board, j)) {
        const d = board.disputes?.find((entry) => entry.id === j.dispute);
        if (d && owesFiling(d, j.id))
          items.push({
            ...identity,
            action: held ? 'wait' : `dispute_${d.phase}`,
            writes: j.writes,
            dispute: {
              id: d.id,
              round: d.round,
              phase: d.phase,
              workspace: j.workspace,
              ...(input.worktreeRoot && j.workspace
                ? { path: `${input.worktreeRoot}/${j.workspace.path_key}` }
                : {}),
              checks: d.checks,
              claims: d.claims,
            },
          });
      } else if (j.state === 'working') {
        check(
          j.run && j.run.packets.work_delivery?.status === 'running',
          'Missing active delivery',
        );
        const packet = j.run.packets.work_delivery;
        check(
          packet.assignment?.owner_context === actor &&
            packet.assignment?.reviewer_context === (j.reviewer ?? d.lead),
          'Current delivery owner or reviewer changed',
        );
        items.push({
          ...identity,
          action: 'submit',
          writes: j.writes,
          reviewer: j.reviewer ?? d.lead,
          dispatch: j.dispatch ?? {
            run_id: j.run.run_id,
            packet_id: packet.id,
            actor_context: actor,
            objective: packet.objective,
            acceptance: packet.checks,
            writes: j.writes,
            legacy: true,
          },
          source: j.source,
          feedback: j.feedback,
        });
      }
    } else if (
      (!workerOnly || !!input.workRoles) &&
      reviews &&
      (!input.reviewSeats || input.reviewSeats.includes(actor)) &&
      j.state === 'review' &&
      actor === (j.reviewer ?? d.lead) &&
      actor !== j.worker
    ) {
      check(j.run, 'Missing active review');
      const review = prepareReview(j.run, 'work_delivery');
      check(review.actor_context === actor, 'Only the current reviewer may inspect this delivery');
      items.push({
        ...identity,
        action: held ? 'wait' : 'review',
        writes: [],
        worker: j.worker,
        review: held ? undefined : review,
        review_policy: j.review_policy,
        review_outcome: j.review_outcome,
        review_votes: j.review_votes,
        review_revision: j.review_revision,
        can_vote: canVote(board, j, seat, input) && !previousVote && !full,
      });
    } else if (
      reviews &&
      j.state === 'review' &&
      canVote(board, j, seat, input) &&
      (reconfirm || (!previousVote && !full)) &&
      !ballot.some((v) => v.member !== actor && j.review_bindings?.[v.member] === peerContext(seat))
    ) {
      items.push({
        ...identity,
        action: held ? 'wait' : 'vote',
        ...(panelReview(board, j) ? { peer_signoff: true } : {}),
        ...(reconfirm && !held
          ? { vote_revision: reconfirm.revision, previous_vote: reconfirm }
          : {}),
        ...(previousRevision && !held ? { vote_revision: previousRevision, recheck: true } : {}),
        writes: [],
        worker: j.worker,
        result: held ? undefined : j.result,
        evidence: held ? undefined : j.evidence,
        review_policy: j.review_policy,
        review_revision: j.review_revision,
      });
    } else if (dispatches && j.state === 'queued' && actor === d.lead) {
      const pending = waitingFor(board, j);
      const retired = held ? [] : retiredInputs(board, j, pending);
      items.push({
        ...identity,
        action: held || pending.length ? 'wait' : 'assign',
        ...(!held &&
        !pending.length &&
        !j.dispute &&
        !j.worker &&
        d.staff.length < d.capacity &&
        (j.goal_version ?? 1) === goal?.version &&
        !claimBlocker(board, j) &&
        originalTask(board, j) === j
          ? {
              staff_assign: {
                capacity_revision: d.capacity_revision ?? 0,
                vacancies: d.capacity - d.staff.length,
              },
            }
          : {}),
        ...(pending.length ? { waiting_for: pending } : {}),
        ...(retired.length ? { retired_inputs: retired } : {}),
        ...(pendingHandoff(j) && !held && !pending.length ? { can_offer: true, from: j.from } : {}),
        writes: [],
        proposed_writes: j.writes,
        source: j.source,
        feedback: j.feedback,
      });
    } else if (
      j.state === 'queued' &&
      d.staff.includes(actor) &&
      executes &&
      !namedReviewer(input, j, seat) &&
      !busy(board, actor, context(seat)) &&
      availableForClaim(board, j)
    ) {
      // A free employee of the department may take a queued task itself.
      items.push({
        ...identity,
        action: held ? 'wait' : 'claim',
        writes: [],
        proposed_writes: j.writes,
        source: j.source,
        feedback: j.feedback,
      });
    }
  }
  return { ...view, items };
}

function adoptedProposal(board: Board, job: Job) {
  const d = board.disputes?.find((entry) => entry.id === job.dispute);
  return d?.state === 'adopted' && d.verdict?.proposal === job.id;
}

export function changeCompany(input: CompanyRequest) {
  const { actor, human, roster, change: c, room } = input;
  const board: Board = structuredClone(
    input.board ?? {
      revision: 0,
      director: '',
      objective: '',
      departments: [],
      jobs: [],
      sessions: [],
    },
  );
  const seat = (id: unknown) => {
    const s = roster.find((m) => m.member_id === id && !m.is_human);
    check(s, 'Choose a room employee');
    check(
      !chatOnly(s),
      'Dedicated chat-only sessions cannot operate the task tools. Choose a connected MCP session.',
    );
    check(!s.muted && s.status !== 'offline', 'Employee is offline or muted');
    return s;
  };
  const manager = (id: unknown) => {
    const s = seat(id);
    const invited = input.invitedSeats
      ? input.invitedSeats.includes(s.member_id)
      : s.client_type === 'invited';
    // A management position needs planning or dispatching; what the holder may do there follows
    // its own roles.
    check(
      !invited ||
        (input.workRoles
          ? holdsWork(input, s.member_id, 'plan') || holdsWork(input, s.member_id, 'dispatch')
          : input.leadSeats?.includes(s.member_id)),
      input.workRoles
        ? 'Choose an employee whose access groups allow planning or dispatching work'
        : 'Choose an employee with Lead access',
    );
    return s.member_id;
  };
  if (!human) seat(actor);
  const canOpen =
    !human &&
    (input.workRoles
      ? invitedSeat(input, actor) && holdsWork(input, actor, 'plan')
      : input.lead === true);
  if (!human && input.workRoles) {
    const need = WORK_OF_OP[c.op];
    if (need) check(holdsWork(input, actor, need), WORK_REFUSAL[need]);
    // Registering one's own work also takes it on; naming a worker dispatches the task.
    if (c.op === 'intake') check(holdsWork(input, actor, 'execute'), WORK_REFUSAL.execute);
    if ((c.op === 'create' || c.op === 'revise') && c.worker)
      check(holdsWork(input, actor, 'dispatch'), WORK_REFUSAL.dispatch);
  }
  // Work goes only to a seat that may start it.
  if (input.workRoles && c.worker && ['assign', 'staff_assign', 'create', 'revise'].includes(c.op))
    check(
      holdsWork(input, c.worker, 'execute'),
      'Choose an employee whose access groups allow taking work',
    );
  if (input.workerOnly && !input.workRoles && !WORKER_OPS.includes(c.op))
    check(false, 'Only a Lead can manage the board. Send the prepared brief to a Lead or owner.');
  const ownerID = `human_${room}`;
  const reviewerFor = (worker: string, policy?: ReviewPolicy) => {
    if (policy?.mode === 'human_only') return ownerID;
    const id = worker === board.director ? null : directSupervisor(reporting(board), worker);
    if (id === ownerID && policy?.mode === 'cross_review') return panel;
    check(id || worker === board.director, 'Missing direct supervisor');
    return id ?? (policy?.mode === 'cross_review' ? panel : ownerID);
  };
  let id = '';
  const reuse = (id: string, revision: number) => ({
    board,
    revision,
    id,
    reused: true,
    targets: [],
    message: '',
  });
  const revision = board.revision + 1;
  const targets = new Set<string>();
  const tell = (id: string) => {
    if (id && id !== actor) targets.add(id);
  };
  let message = '';
  let peerResult: 'accept' | 'return' | undefined;
  const owner = () => check(human, 'Only the project owner can do this');
  const saveGoal = (affected?: Job) => {
    owner();
    const data = c.goal;
    const opening = c.op === 'open';
    const previous = goalAtHead(board);
    check(
      data && data.version === (opening ? 0 : previous.version),
      'Project goal changed. Refresh Work before revising.',
    );
    const goal: Goal = {
      version: data.version + 1,
      revision,
      actor: ownerID,
      objective: label(data.objective, 'the project goal'),
      constraints: goalList(data.constraints, 'project constraints'),
      criteria: goalList(data.criteria, 'acceptance criteria'),
      decisions: goalList(data.decisions, 'approved decisions'),
      ...(opening ? {} : { reason: label(data.reason, 'a reason for the goal change') }),
      ...(affected
        ? {
            affected: {
              id: affected.id,
              version: affected.version,
              department: affected.department,
            },
          }
        : {}),
    };
    if (opening) check(goal.objective === board.objective, 'The opening objectives must match');
    else {
      check(
        goal.objective !== previous.objective ||
          (['constraints', 'criteria', 'decisions'] as const).some(
            (key) => sha256Digest(goal[key]) !== sha256Digest(previous[key]),
          ),
        'Change the goal, constraints, criteria or decisions before saving',
      );
      tell(board.director);
    }
    board.objective = goal.objective;
    board.goals = [...(opening ? [] : (board.goals ?? [previous])), goal];
    return goal;
  };
  if (c.goal !== undefined) {
    check(
      c.op === 'open' || c.op === 'revise' || c.op === 'revise_goal',
      'Use a project goal change or an owner task revision',
    );
    owner();
  }
  const manages = (d: Department) =>
    check(
      human || actor === d.lead,
      'Only this department lead or the project owner can dispatch here',
    );
  const capacity = (n: unknown) => {
    check(
      typeof n === 'number' && Number.isSafeInteger(n) && n > 0 && n <= 1000,
      'Choose a capacity between 1 and 1000',
    );
    return n;
  };
  const resolveCapacity = (team: Department, decision: CapacityOutcome, note?: string) => {
    const request = team.capacity_request;
    check(request, 'No pending capacity request. Refresh the board.');
    team.capacity_decision = { ...request, decision, by: actor, decided_revision: revision, note };
    team.capacity_revision = revision;
    delete team.capacity_request;
    tell(request.requested_by);
    tell(request.supervisor);
  };
  const addSeat = (id: string) => {
    const chosen = seat(id);
    const bound = [
      board.director,
      ...board.departments.flatMap((d) => [d.lead, ...d.staff]),
    ].filter(Boolean);
    check(!bound.includes(id), 'This employee already has a reporting line');
    check(
      !roster.some((s) => bound.includes(s.member_id) && context(s) === context(chosen)),
      'This session already occupies a company position',
    );
  };
  const place = (team: Department, member: string) => {
    addSeat(member);
    check(team.staff.length < team.capacity, 'No available seats. Request more capacity.');
    team.staff.push(member);
    tell(team.lead);
    tell(member);
  };
  const makeScope = (d: Department, worker = c.worker ?? '', from: ScopeSource = c): Scope => {
    if (worker) {
      check(
        d.lead === worker || d.staff.includes(worker),
        'Assign work within the receiving department',
      );
    }
    const goalVersion = goalAtHead(board).version;
    const original = c.op === 'revise' ? board.jobs.find((j) => j.id === c.id) : undefined;
    const requirements =
      from.requirements === undefined
        ? (original?.requirements ?? defaultRequirements)
        : workRequirements(from.requirements);
    const policy = normalizePolicy(
      from.review_policy === undefined ? original?.review_policy : from.review_policy,
    );
    const samePolicy =
      original?.review_policy && sha256Digest(policy) === sha256Digest(original.review_policy);
    if (original?.review_policy && !human)
      check(samePolicy, 'Only the owner can change a review policy during revision');
    if (policy.reviewers && !samePolicy) {
      const recipients = policy.reviewers.map((id) => seat(id));
      check(
        policy.reviewers.every(
          (id) =>
            holdsWork(input, id, 'review') &&
            (!input.reviewSeats || input.reviewSeats.includes(id)),
        ),
        'Choose members whose access groups allow reviewing work',
      );
      check(
        new Set(recipients.map(peerContext)).size === recipients.length,
        'Each reviewer must use a distinct conversation',
      );
    }
    const constraints =
      from.constraints === undefined ? original?.constraints : taskConstraints(from.constraints);
    const depends = prerequisites(
      board,
      d,
      from.depends_on === undefined ? (original?.depends_on ?? []) : from.depends_on,
      original,
    );
    const writes = normalizeWrites(from.writes ?? []);
    check(writes.length <= 32 && writes.every((s) => s.length < 256), 'Write scope is too large');
    return {
      department: d.id,
      goal_version: goalVersion,
      requirements,
      ...(depends.length ? { depends_on: depends } : {}),
      review_policy: policy,
      ...(constraints?.length ? { constraints } : {}),
      title: label(from.title, 'work objective'),
      acceptance: label(from.acceptance, 'a completion check'),
      worker,
      writes,
    };
  };
  const assignment = (job: Job) => {
    const d = department(board, job.department);
    if (!job.worker) {
      job.state = 'queued';
      tell(d.lead);
      return;
    }
    requireInputs(board, job);
    const s = seat(job.worker);
    const binding = context(s);
    check(
      !busy(board, s.member_id, binding, job.id),
      'This session is still assigned. Change its current task or wait for release.',
    );
    const stopping = board.jobs.find(
      (other) =>
        other.state === 'stopping' && other.dismissed_worker_name && writesConflict(job, other),
    );
    check(!stopping, `Write scope overlaps ${stopping?.id} pending stop confirmation`);
    const conflict = reviewConflict(board, job, s, job.id);
    check(!conflict, `Write scope overlaps ${conflict?.id} under review`);
    check(!namedReviewer(input, job, s), 'A producer cannot review its own work');
    job.reviewer = reviewerFor(job.worker, job.review_policy);
    delete job.review_votes;
    delete job.excluded_votes;
    delete job.review_outcome;
    delete job.review_revision;
    delete job.signed_by;
    delete job.previous_review_authority;
    delete job.dismissed_worker_name;
    job.review_bindings = { [job.worker]: peerContext(s) };
    job.binding = binding;
    job.reuse = board.sessions.includes(binding) && !!s.conversation_ref;
    job.state = 'assigned';
    tell(s.member_id);
  };
  const addJob = (scope: Scope, source?: Job) => {
    const job: Job = { ...scope, id: `T${revision}`, version: 1, state: 'queued' };
    if (source) {
      job.from = source.id;
      job.source = source.result;
    }
    assignment(job);
    id = job.id;
    board.jobs.push(job);
    return job;
  };
  const replaceTask = (j: Job, scope: Scope) => {
    const replacement = addJob(scope, j.from ? board.jobs.find((v) => v.id === j.from) : undefined);
    // A pre-upgrade stop request may have no structured change record.
    if (j.change_request) {
      const { version, revision } = j.change_request;
      replacement.supersedes = { id: j.id, version, revision };
    }
    if (j.message_source) replacement.message_source = j.message_source;
    j.superseded_by = replacement.id;
    return replacement;
  };
  const src = input.messageSource;
  if (src) {
    check(
      c.op === 'create' &&
        src.room === room &&
        (human || holdsWork(input, actor, 'plan')) &&
        !!c.request_id &&
        !c.worker,
      'Queue a chat request with a stable request ID before assignment',
    );
  }
  const requestID =
    c.request_id === undefined ? undefined : label(c.request_id, 'a stable request ID', 128);
  if (requestID)
    check(
      ['intake', 'create', 'handoff', 'dispute_open', 'follow_up', 'plan'].includes(c.op),
      'Use request_id only for new work or a follow-up',
    );
  const disputeOf = () => {
    const d = board.disputes?.find((entry) => entry.id === c.dispute);
    check(d, 'Unknown dispute in this room');
    id = d.id;
    return d;
  };
  // The proposal task the acting team files for: its worker in the bound session or its lead.
  const teamJob = (d: Dispute) => {
    const j = board.jobs.find((job) => job.id === c.id && job.dispute === d.id);
    check(j, 'Name your proposal task in this dispute');
    check(
      !human &&
        ((actor === j.worker && j.binding === context(seat(actor))) ||
          actor === department(board, j.department).lead),
      'Only the proposal worker or its lead can file for this proposal',
    );
    check(j.state === 'working', 'Start the proposal task before filing');
    return j;
  };
  // Stops or closes proposal tasks that lost; their workers confirm with stopped.
  const retire = (jobIDs: string[]) => {
    for (const jobID of jobIDs) {
      const j = board.jobs.find((job) => job.id === jobID);
      if (!j || !live(j) || j.state === 'stopping') continue;
      j.version++;
      j.state = j.state === 'working' ? 'stopping' : 'cancelled';
      tell(j.worker);
      tell(department(board, j.department).lead);
    }
  };
  const disputeMessage = (d: Dispute, what: string, notes: string[]) =>
    [`Dispute ${d.id} · ${d.title} · ${what}`, ...notes].join(' · ');
  const notifyFilers = (d: Dispute) => {
    for (const p of d.proposals) {
      if (!owesFiling(d, p.job)) continue;
      const j = board.jobs.find((job) => job.id === p.job);
      if (j) tell(j.worker || department(board, j.department).lead);
    }
  };
  const existing = (scope: Scope, source?: Job) => {
    const key = taskKey(scope);
    const prior = requestID && board.jobs.find((j) => j.request_id === requestID);
    if (prior) {
      check(
        prior.from === source?.id &&
          (prior.goal_version ?? 1) === (c.goal_version ?? 1) &&
          !!prior.message_source === !!src &&
          (!c.department || prior.department === scope.department) &&
          taskKey(prior) === key &&
          sha256Digest(prior.requirements ?? defaultRequirements) ===
            sha256Digest(scope.requirements) &&
          sha256Digest(prior.depends_on ?? []) === sha256Digest(scope.depends_on ?? []) &&
          sha256Digest(prior.constraints ?? []) === sha256Digest(scope.constraints ?? []) &&
          (!c.review_policy ||
            sha256Digest(normalizePolicy(prior.review_policy)) ===
              sha256Digest(scope.review_policy)),
        'Request ID already used for different work. Check the original task.',
      );
      return prior;
    }
    const pending = board.jobs.find(
      (j) =>
        j.state === 'stopping' &&
        j.replacement?.department === scope.department &&
        j.from === source?.id &&
        taskKey(j.replacement) === key,
    );
    check(
      !pending,
      `The same task is pending a stop on ${pending?.id}. Recheck the board after release.`,
    );
    const duplicate = board.jobs.find(
      (j) =>
        live(j) && j.from === source?.id && j.department === scope.department && taskKey(j) === key,
    );
    if (duplicate)
      check(
        sha256Digest(duplicate.requirements ?? defaultRequirements) ===
          sha256Digest(scope.requirements),
        'Existing task has different work requirements. Revise that task instead.',
      );
    if (duplicate)
      check(
        sha256Digest(duplicate.depends_on ?? []) === sha256Digest(scope.depends_on ?? []),
        'Existing task has different inputs. Revise that task instead.',
      );
    if (duplicate)
      check(
        (duplicate.goal_version ?? 1) === scope.goal_version,
        'Existing task follows an earlier goal. Revise that task instead.',
      );
    if (duplicate)
      check(
        sha256Digest(duplicate.constraints ?? []) === sha256Digest(scope.constraints ?? []),
        'Existing task has different constraints. Revise that task instead.',
      );
    if (duplicate && c.review_policy)
      check(
        sha256Digest(normalizePolicy(duplicate.review_policy)) ===
          sha256Digest(scope.review_policy),
        'Existing task has a different review policy',
      );
    return duplicate;
  };
  const newTeam = (lead: string, name: string, slots: number, parent = '', id = `D${revision}`) => {
    if (parent || lead !== board.director) addSeat(lead);
    check(
      !board.departments.some((d) => d.name.toLowerCase() === name.toLowerCase()),
      'Department name already used',
    );
    const d: Department = { id, name, lead, parent, capacity: slots, staff: [] };
    board.departments.push(d);
    tell(lead);
    return d;
  };
  const current = () => {
    const j = board.jobs.find((job) => job.id === c.id);
    check(j, 'Unknown task in this room');
    id = j.id;
    check(
      j.version === c.version,
      j.superseded_by
        ? `This task changed. See replacement ${j.superseded_by}.`
        : `This task changed. Refresh before acting. Current version is ${j.version}.`,
    );
    check(live(j), 'This task is closed');
    return j;
  };
  const asWorker = (j: Job) => {
    check(
      !human && actor === j.worker && j.binding === context(seat(actor)),
      'Only the assigned employee in the same session can acknowledge this task',
    );
  };
  const describe = (job: Job) =>
    job.id +
    ' v' +
    job.version +
    ' / ' +
    department(board, job.department).name +
    ' / ' +
    job.title;
  // A plan can open the project; a replay of a committed plan returns it unchanged.
  const planReplay =
    c.op === 'plan' && requestID ? board.plans?.find((p) => p.request_id === requestID) : undefined;
  if (c.op === 'plan' && !planReplay) {
    if (!board.director) {
      check(human || canOpen, 'Only the owner or an invited Lead can organize a project');
      check(
        human || c.member === undefined || c.member === actor,
        'A Lead can only open a project as themselves',
      );
      board.director = manager(human ? c.member : actor);
      board.objective = label(c.title, 'project objective');
    } else
      check(
        c.title === undefined && c.member === undefined,
        'The project is already open. Remove title and member from the plan.',
      );
  }
  // A first queued task can create its project and team in the same transition.
  if (c.op === 'create' && !c.department && !board.departments.length) {
    check(human || canOpen, 'Only the owner or an invited Lead can organize a project');
    if (!board.director) {
      check(
        human || !c.member || c.member === actor,
        'A Lead can only open a project as themselves',
      );
      board.director = manager(human ? c.member : actor);
      board.objective = label(c.title, 'project objective');
    }
    check(human || actor === board.director, 'Ask the director to organize departments first');
    newTeam(board.director === ownerID ? ownerID : manager(board.director), 'Delivery', 1);
  }
  check(c.op === 'open' || c.op === 'intake' || board.director, 'Open a project first');
  check(typeof c.op === 'string', 'Supply a company action');
  if (c.depends_on !== undefined)
    check(
      c.op === 'create' || c.op === 'revise',
      'Set prerequisites when creating or revising a task',
    );
  if (c.requirements !== undefined)
    check(
      ['intake', 'create', 'handoff', 'revise'].includes(c.op),
      'Set work requirements on the task brief or a revision',
    );
  if (c.constraints !== undefined)
    check(
      ['intake', 'create', 'handoff', 'revise'].includes(c.op),
      'Set task constraints on the brief or a revision',
    );
  if (['create', 'intake', 'handoff', 'revise'].includes(c.op) && c.goal === undefined) {
    const replay = requestID && board.jobs.find((j) => j.request_id === requestID);
    check(
      (c.goal_version ?? 1) === goalAtHead(board).version ||
        (replay && (c.goal_version ?? 1) === (replay.goal_version ?? 1)),
      'Project goal changed. Check the current goal_version and refresh the task brief.',
    );
  }
  if (c.failed_constraint !== undefined)
    check(c.op === 'return', 'Only a return may identify a failed constraint');
  if (c.worker !== undefined) check(typeof c.worker === 'string', 'Employee ID must be text');
  if (c.parent !== undefined) check(typeof c.parent === 'string', 'Parent department must be text');
  function finishReview(decision: 'accept' | 'return') {
    const j = current();
    const d = department(board, j.department);
    check(
      actor !== j.worker &&
        (peerResult
          ? !human && panelReview(board, j)
          : actor === (j.reviewer ?? d.lead) && !panelReview(board, j)) &&
        human === (actor === ownerID) &&
        j.run &&
        j.state === 'review',
      'Only the direct lead or designated independent reviewer can review this submission',
    );
    const accepted = decision === 'accept';
    if (!peerResult && j.review_revision !== undefined)
      check(c.review_revision === j.review_revision, 'Peer votes changed. Refresh this review.');
    if (j.review_policy?.mode === 'human_only')
      check(human, 'Only the owner can sign a human-only review');
    if (!human)
      check(
        j.review_bindings?.[j.worker] !== peerContext(seat(actor)),
        'Use a reviewer conversation independent of the producer',
      );
    if (!human && input.reviewSeats)
      check(input.reviewSeats.includes(actor), 'This seat cannot review work');
    if (peerResult || (accepted && needsPeerVotes(j))) {
      check(
        reviewResult(j) === (accepted ? 'passed' : 'failed'),
        'Peer review requires all votes and the specified approval percentage',
      );
      for (const vote of j.review_votes ?? []) {
        const peer = roster.find((s) => s.member_id === vote.member && !s.is_human && !s.muted);
        check(
          peer &&
            canVote(board, j, peer, input) &&
            j.review_bindings?.[vote.member] === peerContext(peer),
          'A reviewer has changed. Recheck this submission.',
        );
      }
    }
    const decidingVote = peerResult
      ? j.review_votes?.find((v) => v.decision === (accepted ? 'approve' : 'changes'))
      : undefined;
    if (peerResult) {
      check(decidingVote, 'The ballot has no supporting decision');
      bindPanel(j, j.run, ownerID);
    }
    const signer = decidingVote?.member ?? actor;
    j.signed_by = signer;
    if (j.review_policy?.mode === 'cross_review' && !needsPeerVotes(j))
      j.review_outcome = accepted ? 'passed' : 'failed';
    const ownerAccept = human && accepted;
    const evidence = reviewField(
      decidingVote?.evidence ?? c.evidence,
      'review evidence',
      !ownerAccept || !!j.review_policy?.require_owner_evidence,
    );
    const feedback = reviewField(
      decidingVote?.note ?? c.note,
      'review note',
      !ownerAccept || !!j.review_policy?.require_owner_note,
    );
    const packet = j.run.packets.work_delivery;
    const expected = j.requirements ? taskProfile(j.requirements) : undefined;
    check(
      packet &&
        packet.checks.length === 1 &&
        packet.checks[0] === j.acceptance &&
        packet.objective === j.title &&
        (!expected ||
          (packet.task_type === expected.task_type &&
            packet.difficulty === expected.difficulty &&
            j.run.domain === expected.domain &&
            sha256Digest(packet.skills ?? []) === sha256Digest(expected.skills))) &&
        sha256Digest(j.run.constraints) === sha256Digest(j.constraints ?? []) &&
        sha256Digest(packet.declared_writes ?? []) === sha256Digest(j.writes) &&
        (j.run.external_inputs.goal_version ?? 1) === (j.goal_version ?? 1),
      'The submitted brief differs from the dispatch. Check the task revision before review.',
    );
    check(
      packet.result &&
        packet.result.outputs[0]?.reference === j.result &&
        packet.result.evidence[0]?.reference === j.evidence &&
        j.result &&
        j.evidence,
      'The submitted result differs from the recorded evidence. Recheck the submission.',
    );
    const failed = c.failed_constraint;
    check(
      failed === undefined ||
        (Number.isSafeInteger(failed) && failed >= 0 && failed < j.run.constraints.length),
      'Select a failed constraint from the current task.',
    );
    const criterion = failed === undefined ? j.acceptance : j.run.constraints[failed];
    const record: ReviewRecord = {
      revision,
      version: j.version,
      goal_version: j.goal_version ?? 1,
      reviewer: signer,
      worker: j.worker,
      decision: accepted ? 'accepted' : 'returned',
      criterion,
      result: j.result,
      submitted_evidence: j.evidence,
      ...(feedback ? { note: feedback } : {}),
      ...(evidence ? { evidence } : {}),
      ...(j.review_votes?.length ? { votes: structuredClone(j.review_votes) } : {}),
      ...(j.excluded_votes?.length ? { excluded_votes: structuredClone(j.excluded_votes) } : {}),
      ...(peerResult ? { peer_signoff: true } : {}),
    };
    j.review_history = [...(j.review_history ?? []), record];
    if (feedback) j.feedback = feedback;
    else delete j.feedback;
    j.run = applyEvents(j.run, [
      {
        type: 'review',
        id: 'review',
        expected_revision: j.run.revision,
        packet_id: 'work_delivery',
        attempt: 1,
        actor_context: peerResult ? panel : actor,
        decision: accepted ? 'accepted' : 'rejected',
        checks: [
          {
            index: 0,
            result: accepted ? 'pass' : 'fail',
            // Reference the recorded decision without attributing generated text to the owner.
            evidence_reference: evidence || `company-event:${room}/${revision}`,
            note: feedback || 'Owner accepted without a separate note.',
          },
        ],
      },
    ]);
    j.state = accepted ? 'accepted' : 'queued';
    j.version++;
    tell(j.worker);
    if (accepted) tell(directSupervisor(reporting(board), d.lead) ?? '');
    else {
      j.worker = '';
      delete j.reviewer;
      delete j.handoff_offer;
      delete j.usage;
      delete j.reuse;
      delete j.binding;
      delete j.result;
      delete j.evidence;
      tell(d.lead);
    }
    message =
      (peerResult ? 'Peer ballot · ' : '') +
      (accepted ? 'Department accepted · ' : 'Returned for correction · ') +
      [describe(j), accepted ? '' : `Failed check · ${criterion}`, feedback, evidence]
        .filter(Boolean)
        .join(' · ');
  }
  switch (c.op) {
    case 'open': {
      check(human || canOpen, 'Only the owner or an invited Lead can open a project');
      check(
        human || c.member === undefined || c.member === actor,
        'A Lead can only open a project as themselves',
      );
      const objective = label(c.title, 'project objective');
      if (board.director) return reuse('project', 1);
      board.objective = objective;
      board.director = manager(human ? c.member : actor);
      if (c.goal !== undefined) saveGoal();
      id = 'project';
      tell(board.director);
      message =
        'Project opened · ' +
        board.objective +
        '. Organize departments with company_action. Ask the owner for any additional channel access.';
      break;
    }
    case 'revise_goal': {
      check(
        c.id === undefined && c.worker === undefined && c.department === undefined,
        'Use a task revision to redirect a specific assignment',
      );
      const goal = saveGoal();
      id = 'project';
      message = `Project goal v${goal.version} · New work only · Current assignments keep their briefs`;
      break;
    }
    case 'intake': {
      check(canOpen, 'An invited Lead must register work from their own seat');
      check(
        c.member === undefined && c.worker === undefined,
        'Intake uses the acting Lead. Use create for delegation.',
      );
      if (!board.director) {
        board.director = actor;
        board.objective = label(c.title, 'project objective');
      }
      if (board.departments.length === 0 && !c.department) {
        check(actor === board.director, 'Ask the director to organize departments first');
        newTeam(actor, 'Delivery', 1);
      }
      const replay = requestID ? board.jobs.find((j) => j.request_id === requestID) : undefined;
      const teams = board.departments.filter((d) => d.lead === actor);
      const d = c.department
        ? department(board, c.department)
        : replay
          ? department(board, replay.department)
          : teams.length === 1
            ? teams[0]
            : board.departments.length === 1
              ? board.departments[0]
              : undefined;
      check(d, 'Select a department you lead or ask the director to assign this work');
      const scope = makeScope(d, '');
      const prior = existing(scope);
      if (prior) return reuse(prior.id, taskRevision(prior.id));
      manages(d);
      scope.worker = actor;
      const j = addJob(scope);
      j.request_id = requestID;
      message = `Work registered · ${describe(j)} · Check ${j.acceptance}`;
      break;
    }
    case 'dismiss': {
      owner();
      const removal = input.dismissal;
      check(
        removal && !input.runner && actor === ownerID && removal.member === c.member,
        'Use an owner dismissal preview',
      );
      const old = removal.member;
      const departing = roster.find((m) => m.member_id === old && !m.is_human);
      check(departing, 'The departing employee changed');
      const choices = new Map(Object.entries(removal.successors));
      const posts = new Set(board.departments.filter((d) => d.lead === old).map((d) => d.id));
      const director = board.director === old;
      if (director) posts.add('director');
      const promoted = new Set<string>();
      for (const [position, id] of choices) {
        check(
          posts.has(position) && id !== old && invitedSeat(input, id),
          'Choose a current successor for this position',
        );
        const candidate = seat(manager(id));
        check(
          !busy(board, id, context(candidate)) &&
            !board.jobs.some((j) => j.state === 'review' && j.worker === id),
          'Choose an employee without outstanding work',
        );
        check(
          !board.departments.some((d) => d.lead === id) && board.director !== id,
          'Choose an employee without a management position',
        );
        check(
          !board.departments.some((d) => d.staff.includes(id) && !posts.has(d.id)),
          'Choose an employee in the affected team or an unassigned seat',
        );
        check(
          !promoted.has(id) ||
            (choices.get('director') === id &&
              [...choices.values()].filter((v) => v === id).length === 2 &&
              board.departments.some((d) => !d.parent && choices.get(d.id) === id)),
          'Only the director may also lead one top-level department',
        );
        promoted.add(id);
      }
      for (const d of board.departments) {
        d.staff = d.staff.filter((id) => id !== old && !promoted.has(id));
        if (d.lead === old) d.lead = choices.get(d.id) ?? ownerID;
        if (
          d.capacity_request &&
          (d.capacity_request.requested_by === old || d.capacity_request.supervisor === old)
        )
          resolveCapacity(d, 'superseded');
        if (posts.has(d.id) || (d.parent ? posts.has(d.parent) : director))
          d.capacity_revision = revision;
      }
      if (director) board.director = choices.get('director') ?? ownerID;
      const held = [];
      for (const j of board.jobs) {
        if (j.worker === old) j.dismissed_worker_name = departing.display_name;
        if (!live(j)) continue;
        if (j.replacement?.worker === old) j.replacement.worker = '';
        if (j.worker === old && j.state === 'working') {
          j.change_request = { actor: ownerID, revision, version: j.version };
          j.state = 'stopping';
          j.version++;
          if (!j.dispute) {
            const {
              department,
              title,
              acceptance,
              writes,
              requirements,
              constraints,
              goal_version,
              depends_on,
              review_policy,
            } = j;
            j.replacement = {
              department,
              title,
              acceptance,
              writes,
              requirements,
              constraints,
              goal_version,
              depends_on,
              review_policy,
              worker: '',
            };
          }
        }
        if (j.worker === old && j.state === 'stopping') {
          held.push(j.id);
          if (j.replacement) j.replacement.worker = '';
        }
        if (j.worker === old && j.state === 'assigned') {
          j.version++;
          j.state = 'queued';
          j.worker = '';
          delete j.reviewer;
          delete j.claim_revision;
          delete j.binding;
          delete j.reuse;
          delete j.review_bindings;
        }
        if (j.state === 'review' && j.review_votes?.some((v) => v.member === old)) {
          excludeVotes(
            j,
            j.review_votes.filter((v) => v.member === old),
            revision,
          );
          j.review_revision = revision;
          j.review_outcome = reviewResult(j);
        }
        if (j.reviewer !== old || j.state === 'stopping') continue;
        // Preserve the delivery and its original journal. A replacement never inherits the vote.
        const reviewer = j.review_policy?.mode === 'cross_review' ? panel : ownerID;
        j.previous_review_authority = old;
        j.reviewer = reviewer;
        const packet = j.run?.packets.work_delivery;
        if (j.run && packet?.assignment) {
          j.run.supervision = createSupervision(reviewer, [
            { supervisor_context: reviewer, subordinate_context: j.worker },
          ]);
          packet.supervisor_context = reviewer;
          packet.assignment.supervisor_context = reviewer;
          packet.assignment.reviewer_context = reviewer;
          if (j.dispatch?.supervision)
            j.dispatch.supervision = {
              supervisor_context: reviewer,
              reports_to: reviewer,
              acceptance_authority: reviewer,
              root_context: reviewer,
            };
        }
      }
      board.sessions = board.sessions.filter((v) => v !== context(departing));
      id = 'project';
      const transfers = [...posts].map((key) => {
        const role = key === 'director' ? 'Director' : department(board, key).name;
        const replacement = choices.get(key);
        return `${role} → ${replacement ? seat(replacement).display_name : 'Owner (temporary)'}`;
      });
      message = [
        `Employee released · ${departing.display_name}`,
        ...transfers,
        held.length ? `Stop confirmation required for ${held.join(', ')}` : '',
      ]
        .filter(Boolean)
        .join(' · ');
      break;
    }
    case 'director':
    case 'lead': {
      owner();
      const d = c.op === 'lead' ? department(board, c.department) : undefined;
      const next = manager(c.member);
      const previous = d?.lead ?? board.director;
      check(c.previous === previous, 'The manager changed. Refresh the board.');
      if (!d || d.parent || next !== board.director) addSeat(next);
      if (!d && previous !== ownerID)
        check(
          board.departments.filter((team) => team.lead === previous).length <= 1,
          'Reassign extra director-led departments before replacing this director',
        );
      check(
        !board.jobs.some((j) => {
          if (!live(j)) return false;
          const team = department(board, j.department);
          if (d && team === d && (j.worker === previous || j.replacement?.worker === previous))
            return true;
          return j.worker === team.lead && (d ? team.parent === d.id : !team.parent);
        }),
        'Finish or transfer the affected assignments before changing leadership',
      );
      if (d) {
        check(
          !board.jobs.some(
            (j) => j.department === d.id && ['working', 'stopping', 'review'].includes(j.state),
          ),
          'Finish or stop active work in this department before replacing the lead',
        );
        d.lead = next;
      } else {
        board.director = next;
      }
      for (const team of board.departments) {
        if (d ? team !== d && team.parent !== d.id : team.parent) continue;
        team.capacity_revision = revision;
        if (team.capacity_request) resolveCapacity(team, 'superseded', 'Leadership changed');
      }
      tell(next);
      tell(previous);
      message = `Leadership changed · ${d?.name ?? board.objective} · ${seat(next).display_name}`;
      break;
    }
    case 'plan': {
      check(
        human || actor === board.director,
        'Only the project lead or the owner can submit a plan',
      );
      check(requestID, 'Supply a stable request ID for the plan');
      check(
        c.worker === undefined && c.id === undefined && c.department === undefined,
        'A plan queues new tasks. Assign them afterwards.',
      );
      const digest = sha256Digest([
        c.title ?? '',
        c.member ?? '',
        c.goal_version ?? 0,
        c.departments ?? [],
        c.tasks ?? [],
      ]);
      if (planReplay) {
        check(
          planReplay.digest === digest,
          'Request ID already used for a different plan. Check the original plan.',
        );
        return reuse('project', planReplay.revision);
      }
      check(
        c.goal_version === goalAtHead(board).version,
        'The project goal changed. Check the current goal_version before submitting the plan.',
      );
      const teams = planList(c.departments, 'departments', 0, 12);
      const items = planList(c.tasks, 'tasks', 1, 26);
      const teamRefs = new Map<string, string>();
      const created = new Set<string>();
      teams.forEach((entry, index) => {
        const ref = planRef(entry, teamRefs, planDepartmentFields);
        let parent = '';
        if (entry.parent !== undefined) {
          check(typeof entry.parent === 'string', 'Parent department must be text');
          check(
            !teams.slice(index).some((later) => later.ref === entry.parent),
            'List each parent department before its sub-departments',
          );
          const planned = teamRefs.get(entry.parent);
          if (planned) parent = planned;
          else {
            const above = department(board, entry.parent);
            check(human || actor === above.lead, 'Only the parent lead can form this department');
            parent = above.id;
          }
        }
        const team = newTeam(
          manager(entry.member),
          label(entry.title, 'department name', 60),
          capacity(entry.capacity),
          parent,
          `D${revision}${String.fromCharCode(97 + index)}`,
        );
        teamRefs.set(ref, team.id);
        created.add(team.id);
      });
      const taskRefs = new Map<string, string>();
      for (const [index, entry] of items.entries())
        taskRefs.set(
          planRef(entry, taskRefs, planTaskFields),
          `T${revision}${String.fromCharCode(97 + index)}`,
        );
      const lines = reporting(board);
      const planned = new Map<string, string[]>();
      const jobs = items.map((entry) => {
        const ref = entry.ref as string;
        check(typeof entry.department === 'string', `Choose a department for task ${ref}`);
        const team = department(board, teamRefs.get(entry.department) ?? entry.department);
        if (!created.has(team.id))
          check(
            human || actor === team.lead || actor === directSupervisor(lines, team.lead),
            'Send the goal to the lead of this department',
          );
        const depends = entry.depends_on ?? [];
        check(Array.isArray(depends) && depends.length <= 12, 'Select up to 12 prerequisite tasks');
        const local: string[] = [];
        const earlier: unknown[] = [];
        for (const input of depends) {
          const inPlan = typeof input === 'string' ? taskRefs.get(input) : undefined;
          if (inPlan === undefined) earlier.push(input);
          else {
            check(
              input !== ref && !local.includes(inPlan),
              `Select each prerequisite of ${ref} once`,
            );
            local.push(inPlan);
          }
        }
        const scope = makeScope(team, '', {
          ...(entry as ScopeSource),
          depends_on: earlier as string[],
        });
        const id = taskRefs.get(ref) as string;
        planned.set(id, local);
        const job: Job = {
          ...scope,
          id,
          version: 1,
          state: 'queued',
          request_id: `${requestID}#${ref}`,
        };
        const duplicate = board.jobs.find(
          (j) =>
            live(j) && !j.from && j.department === job.department && taskKey(j) === taskKey(job),
        );
        check(
          !duplicate,
          `Task ${ref} already exists as ${duplicate?.id}. Revise that task instead.`,
        );
        return job;
      });
      const byID = new Map(jobs.map((job) => [job.id, job]));
      const refOf = new Map([...taskRefs].map(([ref, id]) => [id, ref]));
      for (const job of jobs)
        for (const input of planned.get(job.id) ?? [])
          check(
            byID.get(input)?.department === job.department,
            `Task ${refOf.get(job.id)} depends on another department. Use a handoff after ${refOf.get(input)} is accepted.`,
          );
      // Each planned input must finish first; a cycle never could.
      const reaches = (from: string, to: string) => {
        const pending = [...(planned.get(from) ?? [])];
        const seen = new Set<string>();
        while (pending.length) {
          const next = pending.pop() as string;
          if (next === to) return true;
          if (seen.has(next)) continue;
          seen.add(next);
          pending.push(...(planned.get(next) ?? []));
        }
        return false;
      };
      for (const job of jobs)
        check(
          !reaches(job.id, job.id),
          `Task ${refOf.get(job.id)} depends on itself through the plan`,
        );
      for (const [i, a] of jobs.entries())
        for (const b of jobs.slice(i + 1)) {
          check(
            taskKey(a) !== taskKey(b) || a.department !== b.department,
            `Tasks ${refOf.get(a.id)} and ${refOf.get(b.id)} are the same work`,
          );
          if (scopesConflict(a.writes, b.writes))
            check(
              a.department === b.department && (reaches(a.id, b.id) || reaches(b.id, a.id)),
              `Tasks ${refOf.get(a.id)} and ${refOf.get(b.id)} write the same paths. Order them with depends_on in one department or split the scope.`,
            );
        }
      for (const job of jobs) {
        const inputs = [
          ...new Set([...(job.depends_on ?? []), ...(planned.get(job.id) ?? [])]),
        ].sort();
        if (inputs.length) job.depends_on = inputs;
        assignment(job);
        board.jobs.push(job);
      }
      board.plans = [
        ...(board.plans ?? []),
        {
          request_id: requestID,
          digest,
          revision,
          actor: human ? ownerID : actor,
          departments: Object.fromEntries(teamRefs),
          tasks: Object.fromEntries(taskRefs),
        },
      ];
      id = 'project';
      const shown = jobs.slice(0, 6).map(describe).join('; ');
      message =
        `Plan committed · ${teams.length} new departments, ${jobs.length} queued tasks · ${shown}` +
        (jobs.length > 6 ? ` and ${jobs.length - 6} more` : '');
      break;
    }
    case 'department': {
      const parent = c.parent ? department(board, c.parent) : undefined;
      check(
        human || actor === (parent?.lead ?? board.director),
        'Only the parent lead can form this department',
      );
      const lead = manager(c.member);
      const d = newTeam(
        lead,
        label(c.title, 'department name', 60),
        capacity(c.capacity),
        parent?.id,
      );
      id = d.id;
      message =
        'Department formed · ' +
        d.name +
        ' (' +
        d.id +
        '), ' +
        d.capacity +
        ' seats. Recruit and assign within your team.';
      break;
    }
    case 'rename_department':
    case 'remove_department': {
      const d = department(board, c.department);
      const parent = supervisor(board, d);
      check(
        human || actor === parent || (actor === d.lead && c.op === 'rename_department'),
        'Only the supervising lead or owner can change this department',
      );
      id = d.id;
      if (c.op === 'remove_department') {
        check(!d.capacity_request, 'Resolve the pending capacity request first');
        check(
          !d.staff.length &&
            !board.departments.some((child) => child.parent === d.id) &&
            !board.jobs.some((j) => j.department === d.id),
          'Only empty departments without children or task history can be removed',
        );
        board.departments = board.departments.filter((team) => team !== d);
        message = `Department removed · ${d.name}`;
      } else {
        const name = label(c.title, 'department name', 60);
        check(
          !board.departments.some(
            (team) => team !== d && team.name.toLowerCase() === name.toLowerCase(),
          ),
          'Department name already used',
        );
        message = `Department renamed · ${d.name} to ${name}`;
        d.name = name;
      }
      tell(d.lead);
      break;
    }
    case 'request_capacity': {
      const d = department(board, c.department);
      const parent = supervisor(board, d);
      check(
        !human && actor === d.lead && actor !== parent,
        'Only the department lead can request seats from their supervisor',
      );
      check(c.version === (d.capacity_revision ?? 0), 'Capacity changed. Refresh the board.');
      const requested = capacity(c.capacity);
      check(requested > d.capacity, 'Request a higher total number of seats');
      const reason = label(c.note, 'a reason for more seats');
      const pending = d.capacity_request;
      if (pending) {
        check(
          requested === pending.requested && reason === pending.reason,
          'A capacity request is already pending',
        );
        return reuse(d.id, pending.revision);
      }
      id = d.id;
      d.capacity_request = {
        revision,
        requested_by: actor,
        supervisor: parent,
        current: d.capacity,
        requested,
        reason,
      };
      tell(parent);
      message = `Seats requested · ${d.name} · ${d.capacity} to ${requested} · Review in Work`;
      break;
    }
    case 'approve_capacity':
    case 'decline_capacity':
    case 'withdraw_capacity': {
      const d = department(board, c.department);
      const request = d.capacity_request;
      check(
        request &&
          c.version === request.revision &&
          d.capacity === request.current &&
          d.lead === request.requested_by &&
          supervisor(board, d) === request.supervisor,
        'Capacity request changed. Refresh the board.',
      );
      check(c.capacity === undefined, 'Decide the requested total without changing it');
      id = d.id;
      if (c.op === 'withdraw_capacity') {
        check(!human && actor === request.requested_by, 'Only the requester can withdraw');
        resolveCapacity(d, 'withdrawn');
      } else {
        check(
          human || (actor === request.supervisor && actor !== request.requested_by),
          'Only the direct supervisor or owner can decide this request',
        );
        if (c.op === 'approve_capacity') {
          d.capacity = request.requested;
          resolveCapacity(d, 'approved');
        } else {
          resolveCapacity(d, 'declined', label(c.note, 'a reason for declining'));
        }
      }
      message = `Seat request #${request.revision} ${d.capacity_decision?.decision} · ${d.name} · ${d.capacity} seats · See Work`;
      break;
    }
    case 'capacity':
    case 'staff':
    case 'release': {
      const d = department(board, c.department);
      id = d.id;
      if (c.op === 'capacity') {
        check(human || actor === supervisor(board, d), 'Capacity belongs to the parent supervisor');
        check(!d.capacity_request, 'Resolve the pending capacity request first');
        check(
          c.version === undefined || c.version === (d.capacity_revision ?? 0),
          'Capacity changed. Refresh the board.',
        );
        const next = capacity(c.capacity);
        check(next >= d.staff.length, 'Release employees before reducing capacity');
        d.capacity = next;
        d.capacity_revision = revision;
        tell(d.lead);
        message =
          d.name +
          ' · ' +
          next +
          ' seats. Assign available employees or invite approved colleagues.';
      } else {
        manages(d);
        const member = label(c.member, 'employee ID', 100);
        if (c.op === 'staff') {
          place(d, member);
          message = `${seat(member).display_name} joined ${d.name}`;
        } else {
          check(d.staff.includes(member), 'Employee is not on this team');
          check(
            !board.jobs.some(
              (j) => live(j) && (j.worker === member || j.replacement?.worker === member),
            ),
            'Finish or transfer this employee’s work first',
          );
          d.staff = d.staff.filter((id) => id !== member);
          message =
            'Released from ' +
            d.name +
            ' · ' +
            (roster.find((s) => s.member_id === member)?.display_name ?? member);
          tell(d.lead);
          tell(member);
        }
      }
      break;
    }
    case 'create':
    case 'handoff': {
      const replay = requestID ? board.jobs.find((j) => j.request_id === requestID) : undefined;
      const implied =
        c.op === 'create' && !c.department
          ? (replay?.department ??
            (board.departments.length === 1 ? board.departments[0]?.id : undefined))
          : undefined;
      const d = department(board, c.department ?? implied);
      let source: Job | undefined;
      if (c.op === 'handoff') {
        source = board.jobs.find((j) => j.id === c.id);
        check(
          source &&
            source.state === 'accepted' &&
            source.version === c.version &&
            source.department !== d.id,
          'A handoff needs a current accepted task from a different department',
        );
        manages(department(board, source.department));
        check(!c.worker, 'The receiving lead assigns their own employees');
      } else {
        check(
          human ||
            actor === d.lead ||
            (!c.worker && actor === directSupervisor(reporting(board), d.lead)),
          'Send the goal to the lead of this department',
        );
      }
      const scope = makeScope(d);
      const prior = existing(scope, source);
      if (prior) {
        if (src)
          check(
            prior.message_source?.id === src.id &&
              prior.message_source.seq === src.seq &&
              prior.message_source.created_at === src.created_at &&
              prior.message_source.edited_at === src.edited_at,
            'This work already exists. Open the original task.',
          );
        return reuse(prior.id, taskRevision(prior.id));
      }
      const j = addJob(scope, source);
      if (src)
        j.message_source = {
          seq: src.seq,
          id: src.id,
          created_at: src.created_at,
          edited_at: src.edited_at,
        };
      j.request_id = requestID;
      message = (source ? `Handoff from ${source.id} · ` : 'New work · ') + describe(j);
      if (j.source) message += ` · Input ${j.source}`;
      message += ` · Check ${j.acceptance}`;
      const waiting = waitingFor(board, j);
      if (waiting.length) message += ` · Waiting for ${waiting.join(', ')}`;
      break;
    }
    case 'follow_up': {
      const job = board.jobs.find((entry) => entry.id === c.id);
      check(job, 'Unknown task in this room');
      check(
        human || (actor !== job.worker && actor === directSupervisor(reporting(board), job.worker)),
        'Only the project owner or the direct supervisor may follow up',
      );
      check(requestID && requestID === c.request_id, 'Supply a stable follow-up request ID');
      const note = label(c.note, 'a question for the assigned employee', 1200);
      const previous = input.previousFollowUp;
      if (previous) {
        check(
          previous.id === job.id &&
            previous.version === c.version &&
            previous.goal_version === c.goal_version &&
            previous.worker === c.worker &&
            previous.note.trim() === note,
          'This follow-up request ID was already used for a different message',
        );
        return reuse(job.id, previous.revision);
      }
      current();
      check(!input.held, 'Resume the channel before following up');
      check(
        !job.dispute && ['assigned', 'working'].includes(job.state),
        'Choose an assigned or active task outside a dispute',
      );
      check(
        c.worker === job.worker && c.goal_version === (job.goal_version ?? 1),
        'The target or goal changed. Refresh the task before sending',
      );
      const recipient = seat(job.worker);
      check(context(recipient) === job.binding, 'The assigned conversation changed');
      if (job.state === 'working') {
        const packet = job.run?.packets.work_delivery;
        check(
          packet?.status === 'running' && packet.assignment?.owner_context === job.worker,
          'Check the active dispatch before sending',
        );
      }
      tell(job.worker);
      message = `Follow-up · ${job.id} v${job.version} · Goal v${job.goal_version ?? 1}\n${note}`;
      break;
    }
    case 'offer_handoff': {
      const j = current();
      const team = department(board, j.department);
      manages(team);
      check(pendingHandoff(j), 'Choose a pending handoff for this department');
      requireInputs(board, j);
      check(originalTask(board, j) === j, 'Offer the original task first');
      j.handoff_offer = { actor: human ? ownerID : actor, revision, version: j.version };
      j.version++;
      tell(team.lead);
      message = `Open for team claims · ${describe(j)} · Check ${j.acceptance}`;
      break;
    }
    case 'staff_assign':
    case 'assign': {
      const j = current();
      const team = department(board, j.department);
      manages(team);
      const original = originalTask(board, j);
      check(
        original === j,
        `Duplicate task. Assign the existing card ${original.id} first or revise this scope.`,
      );
      check(
        j.state === 'queued' && isText(c.worker),
        'Choose a queued task and an available employee',
      );
      const placing = c.op === 'staff_assign';
      if (placing) {
        check(!input.held, 'Resume the channel before adding and assigning an employee');
        check(
          !j.dispute && !j.worker && c.department === team.id,
          'Select the receiving team and its queued task',
        );
        check(
          c.member === undefined && c.capacity === undefined,
          'Select a worker and use an existing vacancy',
        );
        check(
          c.capacity_revision === (team.capacity_revision ?? 0),
          'The team changed. Check its capacity again.',
        );
        check(
          c.goal_version === goalAtHead(board).version && c.goal_version === (j.goal_version ?? 1),
          'The project goal changed. Review the task before adding an employee.',
        );
        const blocker = claimBlocker(board, j);
        check(!blocker, `Write scope overlaps ${blocker?.id}. Keep this task queued.`);
        place(team, c.worker);
      }
      check(
        team.lead === c.worker || team.staff.includes(c.worker),
        'Assign within your department',
      );
      j.worker = c.worker;
      j.version++;
      assignment(j);
      const prefix = placing ? `${seat(j.worker).display_name} joined ${team.name} · ` : '';
      message = `${prefix}Assignment · ${describe(j)} · Check ${j.acceptance}`;
      break;
    }
    case 'claim': {
      check(!human, 'The owner assigns work. Claim from an employee seat.');
      const j = board.jobs.find((job) => job.id === c.id);
      check(j, 'Unknown task in this room');
      if (
        j.state === 'assigned' &&
        j.worker === actor &&
        j.claim_revision &&
        c.version === j.version - 1 &&
        j.binding === context(seat(actor))
      )
        return reuse(j.id, j.claim_revision);
      if (j.state !== 'queued' && j.worker) {
        const holder = roster.find((s) => s.member_id === j.worker)?.display_name ?? j.worker;
        check(false, `Already claimed by ${holder}. Pick another task.`);
      }
      current();
      check(j.state === 'queued', 'Only a queued task can be claimed');
      const d = department(board, j.department);
      check(
        d.lead === actor || d.staff.includes(actor),
        'Claim tasks in your own department. Ask its lead to add you.',
      );
      check(
        !pendingHandoff(j) || (actor === d.lead && holdsWork(input, actor, 'dispatch')),
        'Wait for the receiving lead to assign this handoff or open it for team claims',
      );
      const original = originalTask(board, j);
      check(original === j, `Duplicate task. Claim the existing card ${original.id}.`);
      requireInputs(board, j);
      const blocker = claimBlocker(board, j);
      check(!blocker, `Write scope overlaps ${blocker?.id}`);
      j.worker = actor;
      j.claim_revision = revision;
      j.version++;
      assignment(j);
      tell(d.lead);
      message = `Claimed · ${describe(j)} · ${seat(actor).display_name} · Check ${j.acceptance}`;
      break;
    }
    case 'revise':
    case 'cancel': {
      const j = current();
      const d = department(board, j.department);
      manages(d);
      if (j.dispute) {
        check(c.op === 'cancel', 'Proposal tasks change through their dispute');
        const dispute = board.disputes?.find((entry) => entry.id === j.dispute);
        check(!dispute || !undecided(dispute), 'Withdraw or cancel through the dispute');
      }
      check(j.state !== 'stopping', 'Wait for the current worker to release the task');
      const goal = c.goal !== undefined ? saveGoal(j) : undefined;
      const replacement = c.op === 'revise' ? makeScope(d) : undefined;

      const previous = j.worker;
      if (replacement) {
        const key = taskKey(replacement);
        check(
          !board.jobs.some(
            (other) =>
              other !== j &&
              live(other) &&
              other.department === j.department &&
              other.from === j.from &&
              (taskKey(other) === key || (other.replacement && taskKey(other.replacement) === key)),
          ),
          'Another live task already has this scope',
        );
      }
      if (replacement?.worker) {
        requireInputs(board, replacement);
        const nextWorker = seat(replacement.worker);
        check(
          !namedReviewer(input, replacement, nextWorker),
          'A producer cannot review its own work',
        );
        check(
          !busy(board, replacement.worker, context(nextWorker), j.id),
          'Replacement employee is busy',
        );
        const conflict = reviewConflict(board, replacement, nextWorker, j.id);
        check(!conflict, `Write scope overlaps ${conflict?.id} under review`);
      }
      const prior = describe(j);
      j.change_request = { actor: human ? ownerID : actor, revision, version: j.version };
      j.version++;
      if (j.state === 'working') {
        j.state = 'stopping';
        j.replacement = replacement;
        message =
          'Stop ' +
          prior +
          ' at the next safe point. Confirm stopped on ' +
          j.id +
          ' v' +
          j.version +
          ' after writes cease.' +
          (replacement ? ` Next · ${replacement.title}` : '');
      } else {
        j.state = 'cancelled';
        message = `Closed · ${prior}`;
        if (replacement) message += ` → ${describe(replaceTask(j, replacement))}`;
      }
      if (goal) message = `Project goal v${goal.version} · ${message}`;
      tell(previous);
      tell(d.lead);
      break;
    }
    case 'stopped': {
      const j = current();
      check(j.state === 'stopping', 'No stop pending');
      if (!human) asWorker(j);
      const evidence = label(
        c.evidence,
        human ? 'evidence that the worker has stopped' : 'stop evidence',
      );
      j.stop_receipt = { actor: human ? ownerID : actor, revision, evidence };
      const next = j.replacement;
      delete j.dispatch;
      delete j.replacement;
      j.state = 'cancelled';
      j.version++;
      message = `Stop confirmed · ${j.id} · ${evidence}`;
      if (next) {
        if (
          !roster.some(
            (s) =>
              s.member_id === next.worker && s.status !== 'offline' && !s.muted && !chatOnly(s),
          )
        )
          next.worker = '';
        const replacement = replaceTask(j, next);
        message += ` → ${describe(replacement)}`;
      }
      tell(department(board, j.department).lead);
      break;
    }
    case 'start': {
      const j = current();
      asWorker(j);
      check(j.state === 'assigned', 'Only an assigned task can start');
      requireInputs(board, j);
      if (j.dispute)
        check(
          board.disputes?.find((d) => d.id === j.dispute)?.state === 'arguing' ||
            adoptedProposal(board, j),
          'This dispute no longer accepts proposal work',
        );
      delete j.claim_revision;
      for (const other of board.jobs) {
        if (other.id !== j.id && ['working', 'stopping', 'review'].includes(other.state))
          check(!writesConflict(j, other), `Write scope overlaps ${other.id}`);
      }
      const tree = reporting(board);
      const reviewer = reviewerFor(j.worker, j.review_policy);
      j.reviewer = reviewer;
      const hierarchy =
        reviewer === ownerID || reviewer === panel
          ? createSupervision(reviewer, [
              { supervisor_context: reviewer, subordinate_context: j.worker },
            ])
          : tree;
      const contextInputs: Record<string, unknown> = { goal_version: j.goal_version ?? 1 };
      if (j.supersedes) contextInputs.replaced_task = j.supersedes;
      if (j.from) {
        const source = board.jobs.find((job) => job.id === j.from);
        check(
          source?.state === 'accepted' && source.result && source.result === j.source,
          'Handoff needs the accepted source deliverable',
        );
        contextInputs.accepted_handoff = {
          task: source.id,
          goal_version: source.goal_version ?? 1,
          department: source.department,
          reference: source.result,
          evidence: source.evidence,
          ...(source.feedback ? { review: source.feedback } : {}),
        };
      }
      if (j.depends_on?.length)
        contextInputs.accepted_inputs = j.depends_on.map((id) => {
          const source = board.jobs.find((v) => v.id === id);
          check(
            source?.state === 'accepted' && source.result && source.department === j.department,
            'Recheck the prerequisite delivery',
          );
          return {
            task: source.id,
            version: source.version,
            goal_version: source.goal_version ?? 1,
            reference: source.result,
            evidence: source.evidence,
          };
        });
      const correction = lastCorrection(j);
      if (correction) contextInputs.correction = correction;
      if (j.feedback) contextInputs.review_feedback = j.feedback;
      const { domain, ...profile } = taskProfile(j.requirements ?? defaultRequirements);
      if (j.requirements) contextInputs.work_requirements = profile;
      const task = {
        id: 'delivery',
        objective: j.title,
        ...profile,
        inputs: ['task_brief', ...Object.keys(contextInputs)],
        outputs: ['delivery'],
        writes: j.writes,
        acceptance: [j.acceptance],
        depends_on: [],
        supervisor_context: reviewer,
      };
      const run = createWorkRun({
        run_id: `${room}-${j.id}-${j.version}`,
        domain,
        lead_context: hierarchy.root_context,
        objective: j.title,
        constraints: j.constraints ?? [],
        acceptance: [j.acceptance],
        reporting_lines: hierarchy.reporting_lines,
        external_inputs: contextInputs,
        work_items: [
          task,
          {
            id: 'integration',
            objective: 'Independent project handover',
            task_type: 'verification',
            difficulty: 'standard',
            skills: ['verification'],
            depends_on: ['delivery'],
            inputs: ['delivery'],
            writes: [],
            outputs: ['handover'],
            acceptance: [j.acceptance],
          },
        ],
      });
      const assigned = applyEvents(run, [
        {
          type: 'assign',
          id: 'assign',
          actor_context: reviewer,
          packet_id: 'work_delivery',
          expected_revision: 0,
          attempt: 1,
          assignment: {
            owner_context: actor,
            reviewer_context: reviewer,
            contributor_contexts: [],
            writes: j.writes,
          },
        },
      ]);
      const dispatch = prepareDispatch(assigned, 'work_delivery');
      check(
        dispatch.actor_context === j.worker &&
          dispatch.supervision?.acceptance_authority === reviewer,
        'Dispatch authority differs from department',
      );
      j.dispatch = dispatch;
      j.run = applyEvents(assigned, [
        {
          type: 'start',
          id: 'start',
          expected_revision: 1,
          packet_id: 'work_delivery',
          attempt: 1,
          actor_context: actor,
        },
      ]);
      if (!board.sessions.includes(j.binding as string)) board.sessions.push(j.binding as string);
      j.state = 'working';
      j.version++;
      message = `Started · ${describe(j)}`;
      tell(reviewer);
      break;
    }
    case 'submit': {
      const j = current();
      asWorker(j);
      check(j.state === 'working' && j.run, 'No active work to submit');
      if (j.dispute)
        check(
          adoptedProposal(board, j),
          'A proposal is submitted for review only after the owner adopts it',
        );
      j.result = label(c.result, 'deliverable reference');
      j.evidence = label(c.evidence, 'check evidence');
      j.run = applyEvents(j.run, [
        {
          type: 'submit',
          id: 'submit',
          expected_revision: j.run.revision,
          packet_id: 'work_delivery',
          attempt: 1,
          actor_context: actor,
          outputs: [{ id: 'delivery', reference: j.result, summary: j.title }],
          evidence: [{ reference: j.evidence, summary: j.acceptance }],
          usage: c.usage,
        },
      ]);
      delete j.dispatch;
      j.usage = j.run.packets.work_delivery.result?.usage;
      j.state = 'review';
      j.version++;
      if (!panelReview(board, j)) tell(j.reviewer ?? department(board, j.department).lead);
      if (j.review_policy?.mode === 'cross_review') {
        j.review_outcome = 'pending';
        j.review_votes = [];
        const conversations = new Set<string>();
        for (const m of roster) {
          if (
            m.is_human ||
            m.muted ||
            m.status === 'offline' ||
            chatOnly(m) ||
            !canVote(board, j, m, input) ||
            conversations.has(peerContext(m))
          )
            continue;
          conversations.add(peerContext(m));
          if (needsPeerVotes(j) || panelReview(board, j)) tell(m.member_id);
        }
      }
      message = `Review needed · ${describe(j)} · ${j.result} · ${j.evidence}`;
      if (panelReview(board, j) || needsPeerVotes(j)) {
        message +=
          ' · Vote in Work or use company_action with op=vote. A chat reply does not record a vote.';
        if (!panelReview(board, j)) message += ' The assigned reviewer signs after the ballot.';
      } else if (j.reviewer === ownerID) {
        message += ' · Awaiting owner review.';
      }
      if (panelReview(board, j) && targets.size < (j.review_policy?.required_count ?? 1))
        message += ' · Waiting for independent reviewers. Add eligible peers in this channel.';
      break;
    }
    case 'vote': {
      const j = current();
      check(
        !human && j.state === 'review' && j.run && canVote(board, j, seat(actor), input),
        'Only an eligible independent employee may cast a peer vote',
      );
      check(
        c.decision === 'withdraw' || c.decision === 'approve' || c.decision === 'changes',
        'Choose approve, changes or withdraw',
      );
      const excluded = ineligibleVotes(board, j, input);
      const previous = excluded.find((v) => v.member === actor);
      if (previous)
        check(c.vote_revision === previous.revision, 'This vote changed. Refresh before acting.');
      excludeVotes(j, excluded, revision);
      const binding = peerContext(seat(actor));
      const bindings = j.review_bindings ?? {};
      check(
        !bindings[actor] || bindings[actor] === binding,
        'Use the original reviewer conversation',
      );
      check(
        !Object.entries(bindings).some(([id, v]) => id !== actor && v === binding),
        'Each vote needs a distinct conversation',
      );
      const vote =
        c.decision === 'withdraw'
          ? null
          : {
              decision: c.decision,
              evidence: label(c.evidence, 'review evidence'),
              note: label(c.note, 'review note'),
            };
      if (previous && !vote) {
        // The old binding was already retired, but its revision still guards the withdrawal.
        j.review_revision = revision;
        j.review_outcome = reviewResult(j);
      } else recordPeerVote(j, actor, revision, previous ? undefined : c.vote_revision, vote);
      if (vote) bindings[actor] = binding;
      else delete bindings[actor];
      j.review_bindings = bindings;
      const count = j.review_votes?.length ?? 0;
      if (j.review_outcome !== 'pending' && !panelReview(board, j))
        tell(j.reviewer ?? department(board, j.department).lead);
      message = `Peer review · ${describe(j)} · ${count}/${j.review_policy?.required_count} · ${j.review_outcome}`;
      if (excluded.length && j.review_outcome === 'pending') {
        message += ` · ${excluded.length} prior vote(s) excluded after a reviewer change. Independent reviews still needed.`;
        const seen = new Set(Object.values(bindings));
        for (const candidate of roster) {
          const key = peerContext(candidate);
          if (
            candidate.muted ||
            candidate.status === 'offline' ||
            seen.has(key) ||
            !canVote(board, j, candidate, input)
          )
            continue;
          seen.add(key);
          tell(candidate.member_id);
        }
      }
      if (panelReview(board, j) && j.review_outcome !== 'pending') {
        peerResult = j.review_outcome === 'passed' ? 'accept' : 'return';
        finishReview(peerResult);
      }
      break;
    }
    case 'accept':
    case 'return':
      finishReview(c.op);
      break;
    case 'dispute_open': {
      // Checks run as commands under the owner's account, so only the owner defines them.
      owner();
      const spec = normalizeDisputeSpec({ base: c.base, checks: c.checks, rules: c.rules });
      check(
        Array.isArray(c.proposals) && c.proposals.length >= 2 && c.proposals.length <= 6,
        'A dispute needs between 2 and 6 proposals',
      );
      const entries = c.proposals.map((raw) => {
        check(typeof raw === 'object' && raw !== null, 'Describe each proposal as an object');
        const p = raw as { department?: unknown; title?: unknown; worker?: unknown };
        const team = department(board, p.department);
        check(p.worker === undefined || typeof p.worker === 'string', 'Employee ID must be text');
        return { team, title: label(p.title, 'a proposal title', 120), worker: p.worker ?? '' };
      });
      const teams = entries.map((e) => e.team);
      check(new Set(teams).size === teams.length, 'Give each proposal its own department');
      const disputeID = `X${revision}`;
      const title = label(c.title, 'a dispute title', 120);
      const objective = label(c.acceptance, 'the shared objective and completion check');
      const policy = normalizePolicy(c.review_policy);
      const writes = normalizeWrites(c.writes ?? []);
      check(writes.length <= 32 && writes.every((s) => s.length < 256), 'Write scope is too large');
      const requestDigest = sha256Digest([
        title,
        objective,
        spec,
        policy,
        writes,
        entries.map((e) => [e.team.id, e.title, e.worker]),
      ]);
      const prior = requestID && board.disputes?.find((d) => d.request_id === requestID);
      if (prior) {
        check(
          prior.request_digest === requestDigest,
          'Request ID already used for a different dispute. Check the original dispute.',
        );
        return reuse(prior.id, prior.opened_revision);
      }
      check(
        (board.disputes ?? []).filter(undecided).length < 8,
        'Decide or cancel an open dispute first; at most 8 can be undecided',
      );
      const dispute: Dispute = {
        id: disputeID,
        version: 1,
        opened_revision: revision,
        ...(requestID ? { request_id: requestID } : {}),
        request_digest: requestDigest,
        title,
        objective,
        opener: ownerID,
        state: 'arguing',
        phase: 'submit',
        round: 1,
        ...spec,
        proposals: [],
        filed: [],
        claims: [],
        rebuttals: [],
        defenses: [],
        runs: [],
        seq: 0,
        history: [],
      };
      entries.forEach((entry, index) => {
        if (entry.worker)
          check(
            entry.team.lead === entry.worker || entry.team.staff.includes(entry.worker),
            'Assign work within the receiving department',
          );
        const jobID = `T${revision}${String.fromCharCode(97 + index)}`;
        const job: Job = {
          department: entry.team.id,
          review_policy: policy,
          title: `${title} · ${entry.title}`,
          acceptance: objective,
          writes,
          worker: entry.worker,
          id: jobID,
          goal_version: goalAtHead(board).version,
          version: 1,
          state: 'queued',
          dispute: disputeID,
          workspace: {
            kind: 'worktree',
            branch: `arena/${disputeID}/${jobID}`,
            path_key: `${disputeID}-${jobID}`.toLowerCase(),
          },
        };
        assignment(job);
        board.jobs.push(job);
        dispute.proposals.push({ job: jobID });
      });
      board.disputes = [...(board.disputes ?? []), dispute];
      id = disputeID;
      message = disputeMessage(
        dispute,
        `opened with ${dispute.proposals.length} proposals on base ${spec.base.commit}`,
        [`Checks ${Object.keys(spec.checks).join(', ')}`],
      );
      break;
    }
    case 'dispute_submit':
    case 'dispute_rebut':
    case 'dispute_respond':
    case 'dispute_withdraw': {
      const d = disputeOf();
      const j = teamJob(d);
      let what: string;
      if (c.op === 'dispute_submit') {
        const count = submitProposal(d, j.id, c.commit, c.claims);
        what = `${j.id} submitted ${c.commit} with ${count} new claim(s)`;
      } else if (c.op === 'dispute_rebut') {
        what = `${j.id} filed ${fileRebuttals(d, j.id, c.rebuttals)} rebuttal(s)`;
      } else if (c.op === 'dispute_respond') {
        what = `${j.id} answered ${fileResponses(d, j.id, c.responses)} contested claim(s)`;
      } else {
        withdrawProposal(d, j.id);
        retire([j.id]);
        what = `${j.id} withdrew`;
      }
      d.version++;
      const notes = advance(d);
      notifyFilers(d);
      message = disputeMessage(d, what, notes);
      break;
    }
    case 'dispute_check_result':
    case 'dispute_runner_note': {
      check(human && input.runner === true, 'Only the check runner can record results');
      const d = disputeOf();
      const note = c.note === undefined ? undefined : label(c.note, 'a runner note', 300);
      if (c.op === 'dispute_runner_note') {
        // A runner problem the owner must see; the dispute itself does not change.
        check(note, 'Supply a runner note');
        message = disputeMessage(d, `runner: ${note}`, []);
        break;
      }
      const run = recordRun(d, c.run, c.observed);
      d.version++;
      const notes = advance(d);
      notifyFilers(d);
      // The teams whose evidence this run settles: the measured proposal and, for a rebuttal,
      // the proposal that filed it.
      const filer =
        run.kind === 'rebuttal' ? d.rebuttals.find((b) => b.id === run.ref)?.by : undefined;
      for (const jobID of [run.job, filer]) {
        const j = board.jobs.find((job) => job.id === jobID);
        if (j && live(j)) tell(j.worker || department(board, j.department).lead);
      }
      message = disputeMessage(
        d,
        `${run.id} ${run.check} on ${run.job}@${run.commit}: ${run.status}${run.holds === undefined ? '' : run.holds ? ', holds' : ', fails'}${note ? ` (${note})` : ''}`,
        notes,
      );
      break;
    }
    case 'dispute_escalate':
    case 'dispute_cancel': {
      owner();
      const d = disputeOf();
      if (c.op === 'dispute_escalate') {
        escalate(d);
        message = disputeMessage(d, 'escalated to the owner', []);
      } else {
        check(undecided(d), 'This dispute is already closed');
        d.state = 'cancelled';
        for (const run of d.runs) if (run.status === 'pending') run.status = 'abandoned';
        retire(d.proposals.map((p) => p.job));
        message = disputeMessage(d, 'cancelled', []);
      }
      d.version++;
      break;
    }
    case 'dispute_add_check': {
      owner();
      const d = disputeOf();
      check(c.version === d.version, 'This dispute changed. Refresh before adding a check.');
      const added = addCheck(d, c.check, c.spec);
      d.version++;
      for (const p of d.proposals) {
        const j = !p.withdrawn && board.jobs.find((job) => job.id === p.job);
        if (j && live(j)) tell(j.worker || department(board, j.department).lead);
      }
      message = disputeMessage(d, `check ${c.check} added: ${added.description}`, []);
      break;
    }
    case 'dispute_verdict':
    case 'dispute_reopen': {
      owner();
      const d = disputeOf();
      check(c.version === d.version, 'This dispute changed. Refresh before deciding.');
      if (c.op === 'dispute_reopen') {
        reopen(d);
        notifyFilers(d);
        message = disputeMessage(d, `reopened in round ${d.round}`, []);
      } else {
        const { stops, record } = applyVerdict(d, {
          outcome: c.outcome,
          proposal: c.proposal,
          rationale: c.rationale,
          by: actor,
          revision,
        });
        retire(stops);
        const winner = d.verdict?.proposal;
        if (winner) {
          const j = board.jobs.find((job) => job.id === winner);
          if (j) tell(j.worker || department(board, j.department).lead);
        }
        message = [
          disputeMessage(d, `verdict ${d.verdict?.outcome}${winner ? ` ${winner}` : ''}`, []),
          ...record,
        ].join('\n');
      }
      d.version++;
      break;
    }
    default:
      throw new Error('Unknown company action');
  }
  if (!input.board && !board.goals) board.goals = [{ ...goalAtHead(board), actor, revision }];
  // Recheck after replacements are installed. A stop request alone releases no writes.
  const released = ['submit', 'accept', 'return', 'stopped', 'revise', 'cancel'].includes(
    peerResult ?? c.op,
  )
    ? input.board?.jobs.find((job) => job.id === c.id && job.state !== 'queued')
    : undefined;
  const freed = released?.worker && !busy(board, released.worker) ? released.worker : undefined;
  let unlocked = false;
  const affected: string[] = [];
  let nextClaim: { id: string; version: number } | undefined;
  for (const job of board.jobs) {
    const inputs =
      job.state === 'stopping'
        ? job.replacement?.depends_on
        : job.state === 'queued'
          ? job.depends_on
          : undefined;
    const depends = !!c.id && inputs?.includes(c.id);
    if (depends && ['cancel', 'revise', 'stopped'].includes(c.op)) {
      tell(department(board, job.department).lead);
      affected.push(job.id);
    }
    if (job.state !== 'queued') continue;
    const opened =
      job.id === id ||
      (depends && (peerResult ?? c.op) === 'accept') ||
      (released && writesConflict(released, job));
    const returning = freed && job.department === released?.department;
    if (!opened && !returning) continue;
    if (!availableForClaim(board, job)) continue;
    const team = department(board, job.department);
    if (opened && job.id !== id) {
      tell(team.lead);
      unlocked = true;
    }
    const candidates = returning && freed === team.lead ? [team.lead, ...team.staff] : team.staff;
    for (const member of candidates) {
      if (!opened && member !== freed) continue;
      const s = roster.find((entry) => entry.member_id === member);
      if (
        s &&
        !s.muted &&
        s.status !== 'offline' &&
        !chatOnly(s) &&
        holdsWork(input, member, 'execute') &&
        !namedReviewer(input, job, s) &&
        !busy(board, member, context(s))
      ) {
        if (member === freed) {
          unlocked = true;
          if (member === actor && !input.held) nextClaim ??= { id: job.id, version: job.version };
        }
        tell(member);
      }
    }
  }
  if (affected.length) {
    const labels = affected.slice(0, 8).join(', ');
    const rest = affected.length > 8 ? ` and ${affected.length - 8} more` : '';
    message += ` · Review inputs in Work for ${labels}${rest}`;
  }
  if (unlocked) message += ' · More work available in company_inbox';
  reporting(board);
  board.revision = revision;
  const notifications = [...targets].filter((id) =>
    roster.some((s) => s.member_id === id && !s.is_human),
  );
  return {
    board,
    targets: notifications,
    message,
    revision,
    id,
    reused: false,
    ...(peerResult
      ? { peerDecision: board.jobs.find((j) => j.id === id)?.review_history?.at(-1) }
      : {}),
    stopReceipt: c.op === 'stopped',
    nextClaim,
    // The verdict event is the channel's decision record: the Hub posts it as a decision.
    decision: c.op === 'dispute_verdict',
    dispatch: c.op === 'start' ? board.jobs.find((j) => j.id === id)?.dispatch : undefined,
  };
}
