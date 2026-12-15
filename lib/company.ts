/*! SPDX-License-Identifier: GPL-3.0-only */
/*! 4da36cb5b10a77d06dbbf8d98a4d4e39 */
import { sha256Digest } from './canonical.ts';
import {
  needsPeerVotes,
  normalizePolicy,
  peerEligible,
  type ReviewPolicy,
  type ReviewState,
  recordPeerVote,
  reviewResult,
} from './company-review.ts';
import { prepareDispatch, prepareReview } from './dispatch.ts';
import { normalizeWrites, scopesConflict } from './planning.ts';
import { createSupervision, directSupervisor } from './supervision.ts';
import type { PacketUsage, Run } from './types.ts';
import { check, isText } from './validate.ts';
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
interface Department {
  id: string;
  name: string;
  lead: string;
  parent: string;
  capacity: number;
  staff: string[];
}
interface Scope {
  review_policy?: ReviewPolicy;
  department: string;
  title: string;
  acceptance: string;
  writes: string[];
  worker: string;
}
interface Job extends Scope, ReviewState {
  review_bindings?: Record<string, string>;
  id: string;
  version: number;
  state: 'queued' | 'assigned' | 'working' | 'stopping' | 'review' | 'accepted' | 'cancelled';
  reviewer?: string;
  request_id?: string;
  claim_revision?: number;
  from?: string;
  source?: string;
  replacement?: Scope;
  binding?: string;
  result?: string;
  evidence?: string;
  feedback?: string;
  reuse?: boolean;
  run?: Run;
  dispatch?: ReturnType<typeof prepareDispatch>;
  usage?: PacketUsage;
}
interface Board {
  revision: number;
  director: string;
  objective: string;
  departments: Department[];
  jobs: Job[];
  sessions: string[];
}
interface Action {
  review_policy?: ReviewPolicy;
  decision?: 'approve' | 'changes' | 'withdraw';
  vote_revision?: number;
  review_revision?: number;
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
  writes?: string[];
  acceptance?: string;
  result?: string;
  evidence?: string;
  note?: string;
  usage?: PacketUsage;
}
export interface CompanyRequest {
  room: string;
  actor: string;
  human: boolean;
  lead?: boolean;
  workerOnly?: boolean;
  held?: boolean;
  leadSeats?: string[];
  /** Every invitation seat in the room; its client binding does not decide authority. */
  invitedSeats?: string[];
  roster: Seat[];
  board: Board | null;
  change: Action;
}
const label = (s: unknown, field: string, limit = 500) => {
  check(isText(s) && s.trim().length <= limit, `Supply ${field} (up to ${limit} characters)`);
  return s.trim();
};
function reviewField(value: unknown, field: string, required: boolean) {
  if (!required && (value === undefined || (typeof value === 'string' && !value.trim()))) return '';
  return label(value, field);
}
const live = (j: Job) => !['cancelled', 'accepted'].includes(j.state);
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

function canVote(board: Board, job: Job, seat: Seat) {
  const member = seat.member_id;
  const projectMember =
    member === board.director ||
    board.departments.some((d) => d.lead === member || d.staff.includes(member));
  return (
    !!(projectMember || job.review_policy?.reviewers?.includes(member)) &&
    peerEligible(
      job,
      member,
      job.binding === context(seat) || job.review_bindings?.[job.worker] === peerContext(seat),
    )
  );
}

function reporting(board: Board) {
  return createSupervision(
    board.director,
    board.departments.flatMap((d) => [
      ...(d.lead === board.director && !d.parent
        ? []
        : [
            {
              supervisor_context: d.parent ? department(board, d.parent).lead : board.director,
              subordinate_context: d.lead,
            },
          ]),
      ...d.staff.map((subordinate_context) => ({
        supervisor_context: d.lead,
        subordinate_context,
      })),
    ]),
  );
}
// A member is free when no live task holds it as worker or as the replacement worker.
function busy(board: Board, member: string) {
  return board.jobs.some(
    (j) => live(j) && (j.worker === member || j.replacement?.worker === member),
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

function claimBlocker(board: Board, job: Job) {
  return board.jobs.find(
    (other) =>
      other.id !== job.id &&
      ['assigned', 'working', 'stopping', 'review'].includes(other.state) &&
      scopesConflict(job.writes, other.writes),
  );
}

function availableForClaim(board: Board, job: Job) {
  return job.state === 'queued' && !claimBlocker(board, job) && originalTask(board, job) === job;
}

export function nextCompanyWork(input: CompanyRequest) {
  const { room, actor, roster, board, held, workerOnly } = input;
  const seat = roster.find((m) => m.member_id === actor && !m.is_human);
  check(
    seat && !seat.muted && seat.status !== 'offline' && seat.client_type !== 'codex-worker',
    'Use a connected work seat',
  );
  const view = {
    room,
    member_id: actor,
    revision: board?.revision ?? 0,
    held: !!held,
    objective: board?.objective ?? null,
  };
  if (!board) return { ...view, items: [] };
  const items = [];
  for (const j of board.jobs) {
    if (!live(j)) continue;
    const d = department(board, j.department);
    const identity = {
      id: j.id,
      version: j.version,
      department: d.id,
      state: j.state,
      title: j.title,
      acceptance: j.acceptance,
    };
    if (j.worker === actor && j.state !== 'review') {
      check(j.binding === context(seat), 'Use the assigned conversation');
      if (j.state === 'stopping') {
        items.unshift({ ...identity, action: 'stopped', writes: [], release: j.writes });
      } else if (held) {
        items.push({ ...identity, action: 'wait', writes: [] });
      } else if (j.state === 'assigned') {
        items.push({ ...identity, action: 'start', writes: [], proposed_writes: j.writes });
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
      !workerOnly &&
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
        can_vote:
          canVote(board, j, seat) &&
          !j.review_votes?.some((v) => v.member === actor) &&
          (j.review_votes?.length ?? 0) < (j.review_policy?.required_count ?? 0),
      });
    } else if (
      j.state === 'review' &&
      canVote(board, j, seat) &&
      !j.review_votes?.some((v) => v.member === actor) &&
      (j.review_votes?.length ?? 0) < (j.review_policy?.required_count ?? 0)
    ) {
      items.push({
        ...identity,
        action: held ? 'wait' : 'vote',
        writes: [],
        worker: j.worker,
        result: held ? undefined : j.result,
        evidence: held ? undefined : j.evidence,
        review_policy: j.review_policy,
        review_revision: j.review_revision,
      });
    } else if (!workerOnly && j.state === 'queued' && actor === d.lead) {
      items.push({
        ...identity,
        action: held ? 'wait' : 'assign',
        writes: [],
        proposed_writes: j.writes,
        source: j.source,
        feedback: j.feedback,
      });
    } else if (
      j.state === 'queued' &&
      d.staff.includes(actor) &&
      !j.review_policy?.reviewers?.includes(actor) &&
      !busy(board, actor) &&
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
      s.client_type !== 'codex-worker',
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
    check(
      !invited || input.leadSeats?.includes(s.member_id),
      'Choose an employee with Lead access',
    );
    return s.member_id;
  };
  if (!human) seat(actor);
  const canOpen = !human && input.lead === true;
  if (input.workerOnly)
    check(
      ['claim', 'start', 'submit', 'stopped', 'vote'].includes(c.op),
      'Only a Lead can manage the board. Send the prepared brief to a Lead or owner.',
    );
  const ownerID = `human_${room}`;
  const reviewerFor = (worker: string, policy?: ReviewPolicy) => {
    if (policy?.mode === 'human_only') return ownerID;
    const id = directSupervisor(reporting(board), worker);
    check(id || worker === board.director, 'Missing direct supervisor');
    return id ?? ownerID;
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
  const owner = () => check(human, 'Only the project owner can do this');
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
  const makeScope = (d: Department, worker = c.worker ?? ''): Scope => {
    if (worker) {
      check(
        d.lead === worker || d.staff.includes(worker),
        'Assign work within the receiving department',
      );
    }
    const original = c.op === 'revise' ? board.jobs.find((j) => j.id === c.id) : undefined;
    const policy = normalizePolicy(
      c.review_policy === undefined ? original?.review_policy : c.review_policy,
    );
    const samePolicy =
      original?.review_policy && sha256Digest(policy) === sha256Digest(original.review_policy);
    if (original?.review_policy && !human)
      check(samePolicy, 'Only the owner can change a review policy during revision');
    if (policy.reviewers && !samePolicy) {
      const recipients = policy.reviewers.map((id) => seat(id));
      check(
        new Set(recipients.map(peerContext)).size === recipients.length,
        'Each reviewer must use a distinct conversation',
      );
    }
    const writes = normalizeWrites(c.writes ?? []);
    check(writes.length <= 32 && writes.every((s) => s.length < 256), 'Write scope is too large');
    return {
      department: d.id,
      review_policy: policy,
      title: label(c.title, 'work objective'),
      acceptance: label(c.acceptance, 'a completion check'),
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
    const s = seat(job.worker);
    const binding = context(s);
    check(
      !board.jobs.some(
        (other) =>
          other.id !== job.id &&
          live(other) &&
          (other.worker === s.member_id ||
            other.binding === binding ||
            other.replacement?.worker === s.member_id),
      ),
      'This session is still assigned. Change its current task or wait for release.',
    );
    check(
      !job.review_policy?.reviewers?.some(
        (id) =>
          id === job.worker ||
          roster.some((peer) => peer.member_id === id && peerContext(peer) === peerContext(s)),
      ),
      'A producer cannot review its own work',
    );
    job.reviewer = reviewerFor(job.worker, job.review_policy);
    delete job.review_votes;
    delete job.review_outcome;
    delete job.review_revision;
    delete job.signed_by;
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
  const requestID =
    c.request_id === undefined ? undefined : label(c.request_id, 'a stable request ID', 128);
  if (requestID)
    check(['intake', 'create', 'handoff'].includes(c.op), 'Use request_id only for new work');
  const existing = (scope: Scope, source?: Job) => {
    const key = taskKey(scope);
    const prior = requestID && board.jobs.find((j) => j.request_id === requestID);
    if (prior) {
      check(
        prior.from === source?.id &&
          (!c.department || prior.department === scope.department) &&
          taskKey(prior) === key &&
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
    if (duplicate && c.review_policy)
      check(
        sha256Digest(normalizePolicy(duplicate.review_policy)) ===
          sha256Digest(scope.review_policy),
        'Existing task has a different review policy',
      );
    return duplicate;
  };
  const newTeam = (lead: string, name: string, slots: number, parent = '') => {
    if (parent || lead !== board.director) addSeat(lead);
    check(
      !board.departments.some((d) => d.name.toLowerCase() === name.toLowerCase()),
      'Department name already used',
    );
    const d: Department = { id: `D${revision}`, name, lead, parent, capacity: slots, staff: [] };
    board.departments.push(d);
    tell(lead);
    return d;
  };
  const current = () => {
    const j = board.jobs.find((job) => job.id === c.id);
    check(j, 'Unknown task in this room');
    id = j.id;
    check(j.version === c.version, 'This task changed. Refresh before acting.');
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
    newTeam(manager(board.director), 'Delivery', 1);
  }
  check(c.op === 'open' || c.op === 'intake' || board.director, 'Open a project first');
  check(typeof c.op === 'string', 'Supply a company action');
  if (c.worker !== undefined) check(typeof c.worker === 'string', 'Employee ID must be text');
  if (c.parent !== undefined) check(typeof c.parent === 'string', 'Parent department must be text');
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
      id = 'project';
      tell(board.director);
      message =
        'Project opened · ' +
        board.objective +
        '. Organize departments with company_action. Ask the owner for any additional channel access.';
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
      if (prior) return reuse(prior.id, Number(prior.id.slice(1)));
      manages(d);
      scope.worker = actor;
      const j = addJob(scope);
      j.request_id = requestID;
      message = `Work registered · ${describe(j)} · Check ${j.acceptance}`;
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
      if (!d)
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
      tell(next);
      tell(previous);
      message = `Leadership changed · ${d?.name ?? board.objective} · ${seat(next).display_name}`;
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
      const parent = d.parent ? department(board, d.parent).lead : board.director;
      check(
        human || actor === parent || (actor === d.lead && c.op === 'rename_department'),
        'Only the supervising lead or owner can change this department',
      );
      id = d.id;
      if (c.op === 'remove_department') {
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
    case 'capacity':
    case 'staff':
    case 'release': {
      const d = department(board, c.department);
      id = d.id;
      if (c.op === 'capacity') {
        check(
          human || actor === (d.parent ? department(board, d.parent).lead : board.director),
          'Capacity belongs to the parent supervisor',
        );
        const next = capacity(c.capacity);
        check(next >= d.staff.length, 'Release employees before reducing capacity');
        d.capacity = next;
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
          addSeat(member);
          check(d.staff.length < d.capacity, 'No available seats. Request more capacity.');
          d.staff.push(member);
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
        }
        tell(d.lead);
        tell(member);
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
      if (prior) return reuse(prior.id, Number(prior.id.slice(1)));
      const j = addJob(scope, source);
      j.request_id = requestID;
      message = (source ? `Handoff from ${source.id} · ` : 'New work · ') + describe(j);
      if (j.source) message += ` · Input ${j.source}`;
      message += ` · Check ${j.acceptance}`;
      break;
    }
    case 'assign': {
      const j = current();
      manages(department(board, j.department));
      const original = originalTask(board, j);
      check(
        original === j,
        `Duplicate task. Assign the existing card ${original.id} first or revise this scope.`,
      );
      check(
        j.state === 'queued' && isText(c.worker),
        'Choose a queued task and an available employee',
      );
      check(
        department(board, j.department).lead === c.worker ||
          department(board, j.department).staff.includes(c.worker),
        'Assign within your department',
      );
      j.worker = c.worker;
      j.version++;
      assignment(j);
      message = `Assignment · ${describe(j)} · Check ${j.acceptance}`;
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
      const original = originalTask(board, j);
      check(original === j, `Duplicate task. Claim the existing card ${original.id}.`);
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
      check(j.state !== 'stopping', 'Wait for the current worker to release the task');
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
        const nextWorker = seat(replacement.worker);
        check(
          !replacement.review_policy?.reviewers?.some(
            (id) =>
              id === nextWorker.member_id ||
              roster.some(
                (peer) => peer.member_id === id && peerContext(peer) === peerContext(nextWorker),
              ),
          ),
          'A producer cannot review its own work',
        );
        check(
          !board.jobs.some(
            (other) =>
              other.id !== j.id &&
              live(other) &&
              (other.worker === replacement.worker ||
                other.replacement?.worker === replacement.worker),
          ),
          'Replacement employee is busy',
        );
      }
      const prior = describe(j);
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
        if (replacement)
          message +=
            ' → ' +
            describe(
              addJob(replacement, j.from ? board.jobs.find((v) => v.id === j.from) : undefined),
            );
      }
      tell(previous);
      tell(d.lead);
      break;
    }
    case 'stopped': {
      const j = current();
      check(j.state === 'stopping', 'No stop pending');
      if (human) label(c.evidence, 'evidence that the worker has stopped');
      else asWorker(j);
      const next = j.replacement;
      delete j.dispatch;
      delete j.replacement;
      j.state = 'cancelled';
      j.version++;
      message = `Stop confirmed · ${j.id} · ${label(c.evidence, 'stop evidence')}`;
      if (next) {
        if (
          !roster.some(
            (s) =>
              s.member_id === next.worker &&
              s.status !== 'offline' &&
              !s.muted &&
              s.client_type !== 'codex-worker',
          )
        )
          next.worker = '';
        const replacement = addJob(
          next,
          j.from ? board.jobs.find((v) => v.id === j.from) : undefined,
        );
        message += ` → ${describe(replacement)}`;
      }
      tell(department(board, j.department).lead);
      break;
    }
    case 'start': {
      const j = current();
      asWorker(j);
      check(j.state === 'assigned', 'Only an assigned task can start');
      delete j.claim_revision;
      for (const other of board.jobs) {
        if (other.id !== j.id && ['working', 'stopping', 'review'].includes(other.state))
          check(!scopesConflict(j.writes, other.writes), `Write scope overlaps ${other.id}`);
      }
      const tree = reporting(board);
      const reviewer = reviewerFor(j.worker, j.review_policy);
      j.reviewer = reviewer;
      const hierarchy =
        j.review_policy?.mode === 'human_only'
          ? createSupervision(ownerID, [
              { supervisor_context: ownerID, subordinate_context: j.worker },
            ])
          : reviewer === ownerID
            ? createSupervision(ownerID, [
                { supervisor_context: ownerID, subordinate_context: board.director },
                ...tree.reporting_lines,
              ])
            : tree;
      const contextInputs: Record<string, unknown> = {};
      if (j.from) {
        const source = board.jobs.find((job) => job.id === j.from);
        check(
          source?.state === 'accepted' && source.result && source.result === j.source,
          'Handoff needs the accepted source deliverable',
        );
        contextInputs.accepted_handoff = {
          task: source.id,
          department: source.department,
          reference: source.result,
          evidence: source.evidence,
          ...(source.feedback ? { review: source.feedback } : {}),
        };
      }
      if (j.feedback) contextInputs.review_feedback = j.feedback;
      const task = {
        id: 'delivery',
        objective: j.title,
        task_type: 'implementation',
        skills: ['implementation'],
        difficulty: 'standard' as const,
        inputs: ['task_brief', ...Object.keys(contextInputs)],
        outputs: ['delivery'],
        writes: j.writes,
        acceptance: [j.acceptance],
        depends_on: [],
        supervisor_context: reviewer,
      };
      const run = createWorkRun({
        run_id: `${room}-${j.id}-${j.version}`,
        domain: 'software-engineering',
        lead_context: hierarchy.root_context,
        objective: board.objective,
        constraints: [],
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
      tell(j.reviewer ?? department(board, j.department).lead);
      if (j.review_policy?.mode === 'cross_review') {
        j.review_outcome = 'pending';
        j.review_votes = [];
        for (const m of roster) {
          if (
            m.is_human ||
            m.muted ||
            m.status === 'offline' ||
            m.client_type === 'codex-worker' ||
            !canVote(board, j, m)
          )
            continue;
          if (needsPeerVotes(j) || j.reviewer === ownerID) tell(m.member_id);
        }
      }
      message = `Review needed · ${describe(j)} · ${j.result} · ${j.evidence}`;
      break;
    }
    case 'vote': {
      const j = current();
      check(
        !human && j.state === 'review' && j.run && canVote(board, j, seat(actor)),
        'Only an eligible independent employee may cast a peer vote',
      );
      check(
        c.decision === 'withdraw' || c.decision === 'approve' || c.decision === 'changes',
        'Choose approve, changes or withdraw',
      );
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
      recordPeerVote(j, actor, revision, c.vote_revision, vote);
      if (vote) bindings[actor] = binding;
      else delete bindings[actor];
      j.review_bindings = bindings;
      const count = j.review_votes?.length ?? 0;
      if (j.review_outcome !== 'pending') tell(j.reviewer ?? department(board, j.department).lead);
      message = `Peer review · ${describe(j)} · ${count}/${j.review_policy?.required_count} · ${j.review_outcome}`;
      break;
    }
    case 'accept':
    case 'return': {
      const j = current();
      const d = department(board, j.department);
      check(
        actor !== j.worker &&
          actor === (j.reviewer ?? d.lead) &&
          human === (actor === ownerID) &&
          j.run &&
          j.state === 'review',
        'Only the direct lead or designated independent reviewer can review this submission',
      );
      const accepted = c.op === 'accept';
      if (j.review_revision !== undefined)
        check(c.review_revision === j.review_revision, 'Peer votes changed. Refresh this review.');
      if (j.review_policy?.mode === 'human_only')
        check(human, 'Only the owner can sign a human-only review');
      if (!human)
        check(
          j.review_bindings?.[j.worker] !== peerContext(seat(actor)),
          'Use a reviewer conversation independent of the producer',
        );
      if (accepted && needsPeerVotes(j)) {
        check(
          reviewResult(j) === 'passed',
          'Peer review requires all votes and the specified approval percentage',
        );
        for (const vote of j.review_votes ?? []) {
          const peer = roster.find((s) => s.member_id === vote.member && !s.is_human && !s.muted);
          check(
            peer &&
              canVote(board, j, peer) &&
              j.review_bindings?.[vote.member] === peerContext(peer),
            'A reviewer has changed. Recheck this submission.',
          );
        }
      }
      j.signed_by = actor;
      if (j.review_policy?.mode === 'cross_review' && !needsPeerVotes(j))
        j.review_outcome = accepted ? 'passed' : 'failed';
      const ownerAccept = human && accepted;
      const evidence = reviewField(
        c.evidence,
        'review evidence',
        !ownerAccept || !!j.review_policy?.require_owner_evidence,
      );
      const feedback = reviewField(
        c.note,
        'review note',
        !ownerAccept || !!j.review_policy?.require_owner_note,
      );
      if (feedback) j.feedback = feedback;
      else delete j.feedback;
      j.run = applyEvents(j.run, [
        {
          type: 'review',
          id: 'review',
          expected_revision: j.run.revision,
          packet_id: 'work_delivery',
          attempt: 1,
          actor_context: actor,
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
        delete j.usage;
        delete j.reuse;
        delete j.binding;
        delete j.result;
        delete j.evidence;
        tell(d.lead);
      }
      message =
        (accepted ? 'Department accepted · ' : 'Returned for correction · ') +
        [describe(j), feedback, evidence].filter(Boolean).join(' · ');
      break;
    }
    default:
      throw new Error('Unknown company action');
  }
  // Recheck after replacements are installed. A stop request alone releases no writes.
  const released =
    ['accept', 'return', 'stopped', 'revise', 'cancel'].includes(c.op) &&
    input.board?.jobs.find((job) => job.id === c.id && job.state !== 'queued');
  let unlocked = false;
  for (const job of board.jobs) {
    if (job.state !== 'queued') continue;
    if (job.id !== id && !(released && scopesConflict(released.writes, job.writes))) continue;
    if (!availableForClaim(board, job)) continue;
    const team = department(board, job.department);
    if (job.id !== id) {
      tell(team.lead);
      unlocked = true;
    }
    for (const member of team.staff) {
      const s = roster.find((entry) => entry.member_id === member);
      if (
        s &&
        !s.muted &&
        s.status !== 'offline' &&
        s.client_type !== 'codex-worker' &&
        !job.review_policy?.reviewers?.includes(member) &&
        !busy(board, member)
      )
        tell(member);
    }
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
    stopReceipt: c.op === 'stopped',
    dispatch: c.op === 'start' ? board.jobs.find((j) => j.id === id)?.dispatch : undefined,
  };
}
