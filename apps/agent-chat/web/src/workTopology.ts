import type { WaitReason } from "./taskWait";
import type { WorkRole } from "./types/domain";
import type { ProjectView } from "./projectViews";
import type { Upcoming } from "./upcomingWork";

const wakeLabels = new Map([
  ["unattempted", "No attempt recorded"],
  ["running", "Resume in progress"],
  ["interrupted", "Resume unconfirmed"],
  ["failed", "Resume failed"],
  ["finished", "Exited without a read receipt"],
]);

export type Seat = {
  work_roles?: WorkRole[];
  room: string; member_id: string; status: string; listener_active: boolean;
  can_execute: boolean; muted: boolean; chat_only: boolean;
  delivery?: {read: number; delivered: number; listener_started: boolean; auto_wake: boolean;
    wake?: {seq:number; state:string; recorded_at?:string; visible_seq?:number}};
};
export function ahead(s: Seat) {
  const d = s.delivery;
  return !!d && Number.isSafeInteger(d.read) && d.read >= 0 &&
    Number.isSafeInteger(d.delivered) && d.delivered > d.read;
}

export function wakeReceipt(s: Seat) {
  const d = s.delivery;
  const w = d?.wake;
  if (!d?.auto_wake || !w || s.muted || s.status === "offline" || !Number.isSafeInteger(d.read) ||
      d.read < 0 || !Number.isSafeInteger(w.seq) || w.seq <= d.read) return;
  const label = wakeLabels.get(w.state);
  if (!label) return;
  const needsCheck = w.state === "failed" || w.state === "interrupted" || w.state === "finished";
  const link = w.visible_seq && Number.isSafeInteger(w.visible_seq) && w.visible_seq > 0 && w.visible_seq <= w.seq ? w.visible_seq : undefined;
  return {seq:w.seq, label, needsCheck, recorded:w.recorded_at, link};
}

export function listenerState(s: Seat) {
  if (s.status === "offline") return "Offline";
  if (s.muted) return "Muted";
  if (s.listener_active) return "Listening";
  if (s.status === "working" || s.status === "thinking") return "In a turn";
  if (s.delivery?.auto_wake) return "Auto-wake enabled";
  if (s.delivery?.listener_started) return "Wait ended";
  return "No active listener";
}

export function deliveryMatches(seats: Seat[], channel: string, filter: string) {
  if (!filter) return true;
  return seats.some(s => (!channel || channel === s.room) && (
    filter === "wake" ? !!wakeReceipt(s) : filter === "check" ? !!wakeReceipt(s)?.needsCheck :
    filter === "gap" ? ahead(s) : filter === "listening" ? s.listener_active :
    filter === "offline" ? s.status === "offline" :
    filter === "muted" ? s.muted :
    filter === "no_wait" && !s.listener_active && !s.muted && s.status !== "offline" &&
      s.status !== "working" && s.status !== "thinking"
  ));
}

export type Person = { id: string; name: string; seats: Seat[] };
type SeatAction = {
  operation: "capacity" | "request_capacity" | "review_capacity" | "withdraw_capacity";
  revision: number; supervisor: string;
};
export type Department = {
  capacity?: number; requested_capacity?: number; seat_action?: SeatAction; staff_revision?: number;
  release?: {revision:number; members:string[]};
  id: string; name: string; lead: string; staff: string[]; parent: string;
};
export type TopologyTarget = { room: string; id: string; project?: string; channel?: string; departmentTarget?: boolean };
export type SeatIntent = TopologyTarget & {
  operation: SeatAction["operation"] | "staff" | "release"; revision: number; supervisor: string; member?: string;
  prepared?: number;
  departmentTarget: true; server: string; capacity: number; requested?: number; lead: string; parent: string;
};
export type TopologyIntent = AssignmentIntent | SeatIntent;

export function seatIntent(server: string, p: Project, d: Department): (SeatIntent & SeatAction) | undefined {
  const step = d.seat_action;
  const supervisor = d.parent ? p.departments.find(parent => parent.id === d.parent)?.lead : p.director;
  if (p.held || !step || !d.capacity || !Number.isSafeInteger(d.capacity) || d.capacity < 1 ||
      d.capacity > 1000 || !d.lead || !step.supervisor || supervisor !== step.supervisor ||
      !Number.isSafeInteger(step.revision) || step.revision < 0) return;
  const pending = step.operation === "review_capacity" || step.operation === "withdraw_capacity";
  if (pending) {
    if (!d.requested_capacity || !Number.isSafeInteger(d.requested_capacity) || d.requested_capacity > 1000 ||
      d.requested_capacity <= d.capacity || !step.revision || d.lead === supervisor) return;
  } else if (d.requested_capacity || (step.operation !== "capacity" && step.operation !== "request_capacity") ||
    (step.operation === "request_capacity" && (d.capacity === 1000 || d.lead === supervisor))) return;
  return {...step,departmentTarget:true,server,room:p.room,id:d.id,lead:d.lead,parent:d.parent,
    capacity:d.capacity,requested:d.requested_capacity};
}

export function staffIntent(server: string, p: Project, d: Department): SeatIntent | undefined {
  const revision = d.staff_revision;
  const supervisor = d.parent ? p.departments.find(parent => parent.id === d.parent)?.lead : p.director;
  if (p.held || !supervisor || !d.lead || !d.capacity || d.staff.length >= d.capacity ||
    !Number.isSafeInteger(d.capacity) || d.capacity > 1000 || revision === undefined ||
    !Number.isSafeInteger(revision) || revision < 0) return;
  return {operation:"staff",departmentTarget:true,server,room:p.room,id:d.id,lead:d.lead,parent:d.parent,
    supervisor,capacity:d.capacity,revision};
}

// Use only the current channel's public seat IDs. Team changes must not change the label.
export function staffLabels(roster: Iterable<readonly [string,string]>) {
  const names = new Map(roster);
  const key = (label: string) => label.normalize("NFKC").trim().toLowerCase();
  const groups = new Map<string,string[]>();
  for (const [id, name] of names) {
    const k = key(name);
    const ids = groups.get(k);
    if (ids) ids.push(id);
    else groups.set(k,[id]);
  }
  const used = new Set(groups.keys());
  for (const ids of groups.values()) {
    if (ids.length < 2) continue;
    let size = 6;
    while (new Set(ids.map(id => id.slice(-size))).size < ids.length) size++;
    for (const id of ids.sort()) {
      const base = names.get(id) + " · " + id.slice(-size);
      let label = base;
      for (let i=2; used.has(key(label)); i++) label = base + " (" + i + ")";
      names.set(id,label);
      used.add(key(label));
    }
  }
  return names;
}

export function releaseIntent(server: string, p: Project, d: Department, member: string): SeatIntent | undefined {
  const revision = d.release?.revision;
  const supervisor = d.parent ? p.departments.find(team => team.id === d.parent)?.lead : p.director;
  if (p.held || !supervisor || !d.lead || !member || member === d.lead || member === p.director ||
      !d.staff.includes(member) || !d.release?.members.includes(member) || !d.capacity ||
      !Number.isSafeInteger(d.capacity) || d.capacity < 1 || d.capacity > 1000 ||
      !revision || !Number.isSafeInteger(revision) || revision < 1 ||
      p.tasks.some(task => !closed(task) && (task.worker === member || task.replacement === member))) return;
  return {operation:"release",departmentTarget:true,server,room:p.room,id:d.id,lead:d.lead,parent:d.parent,
    supervisor,capacity:d.capacity,revision,member,
    prepared:p.upcoming?.filter(plan => plan.department === d.id && plan.worker === member).length};
}

export function matchesSeats(intent: SeatIntent, server: string, room: string, supervisor: string | undefined, team?: {
  id: string; lead: string; parent: string; capacity: number; capacity_revision?: number; staff: string[];
  capacity_request?: { revision:number; requested_by:string; supervisor:string; requested:number; current:number };
}, boardRevision?: number) {
  if (!team || intent.server !== server || intent.room !== room || team.id !== intent.id ||
      team.lead !== intent.lead || team.parent !== intent.parent ||
      supervisor !== intent.supervisor || team.capacity !== intent.capacity) return false;
  if (intent.operation === "release")
    return !!intent.member && team.staff.includes(intent.member) && intent.revision === boardRevision;
  if (intent.operation === "staff")
    return team.staff.length < team.capacity && (team.capacity_revision ?? 0) === intent.revision;
  const pending = team.capacity_request;
  if (intent.operation === "capacity" || intent.operation === "request_capacity")
    return !pending && (team.capacity_revision ?? 0) === intent.revision;
  return !!pending && pending.revision === intent.revision && pending.requested_by === intent.lead &&
    pending.supervisor === supervisor && pending.current === intent.capacity && pending.requested === intent.requested;
}
const validSequence = (seq?: number) => seq && Number.isSafeInteger(seq) && seq > 0 ? seq : undefined;

export function sourceLinks(task: Task) {
  const seq = validSequence(task.message_seq);
  const ref = task.checklist;
  return {
    message: seq ? {seq, changed:task.message_changed === true} : undefined,
    checklist: ref && /^[a-z0-9][a-z0-9-]{0,47}$/.test(ref.room) && /^rm_[a-z0-9]+$/.test(ref.item) ? ref : undefined,
  };
}

export function waitLinks(task: Task) {
  const wait = task.wait;
  if (!wait || closed(task)) return {};
  return {
    question: wait.reason === "question_wait" && task.state !== "stopping" && wait.for !== "stop"
      ? validSequence(wait.question_seq) : undefined,
    notice: wait.notice ? validSequence(wait.notice_seq) : undefined,
  };
}

export type AssignmentIntent = TopologyTarget & {
  departmentTarget?: false;
  op: "assign" | "revise" | "follow_up";
  goal: number; currentGoal: number;
  server: string; version: number; state: "queued" | "assigned" | "working";
  department: string; worker: string;
};
export type Task = {
  message_seq?: number; message_changed?: boolean; checklist?: {room:string;item:string};
  follow_up?: {can_send:boolean;count:number;oldest_seq?:number};
  goal_version?: number; next_goal_version?: number;
  can_assign?: boolean; can_revise?: boolean; change_pending?: boolean;
  prior?: { id: string; version: number; revision: number; worker?: string; stop_revision?: number; same_conversation?: boolean };
  id: string; title: string; department: string; version: number;
  state: "queued" | "assigned" | "working" | "stopping" | "review" | "accepted" | "cancelled";
  worker: string; replacement?: string; reviewer: string; peer_review?: boolean;
  from: string; depends_on: string[]; waiting_for?: string[]; blocked_by?: string;
  duplicate_of?: string; wait?: WaitReason;
  retired_inputs?: { id: string; reason: "stopping" | "cancelled" | "missing"; stopping_task?: string; replacement?: string }[];
};
export type Project = {
  goal_version?: number;
  room: string; title: string; held: boolean; director: string;
  departments: Department[]; tasks: Task[]; upcoming?: Upcoming[];
};
export function earlierGoal(p: Project, task: Task) {
  const current = p.goal_version;
  const assigned = task.goal_version;
  return !closed(task) && !!current && !!assigned && Number.isSafeInteger(current) &&
    Number.isSafeInteger(assigned) && assigned > 0 && assigned < current;
}

function assignmentIntent(op: AssignmentIntent["op"], server: string, project: Project, task: Task): AssignmentIntent | undefined {
  if (task.state === "queued") {
    if (op !== "assign" || task.worker || !task.can_assign || project.held || task.blocked_by ||
      task.waiting_for?.length || task.duplicate_of || task.retired_inputs?.length) return;
  } else if (op === "assign" || !task.worker || (task.state !== "assigned" && task.state !== "working")) return;
  return { op, server, room:project.room, id:task.id, version:task.version, state:task.state,
    department:task.department, worker:task.worker, goal:task.goal_version ?? 1, currentGoal:project.goal_version ?? 1 };
}

export function queuedIntent(server: string, project: Project, task: Task) {
  return assignmentIntent("assign",server,project,task);
}

export function revisionIntent(owner: boolean, server: string, project: Project, task: Task) {
  if (!owner || !task.can_revise) return;
  return assignmentIntent("revise",server,project,task);
}

export function followUpIntent(server: string, project: Project, task: Task) {
  if (project.held || !task.follow_up?.can_send) return;
  return assignmentIntent("follow_up",server,project,task);
}

export function pendingFollowUp(task: Task) {
  const pending = task.follow_up;
  const seq = validSequence(pending?.oldest_seq);
  if (seq && pending && Number.isSafeInteger(pending.count) && pending.count > 0 &&
    (task.state === "assigned" || task.state === "working")) return {seq, count:pending.count};
  return;
}

export function matchesAssignment(intent: AssignmentIntent, server: string, room: string, task?: {
  id: string; version: number; state: string; department: string; worker: string; dispute?: string; goal_version?: number;
  blocked_by?: string; waiting_for?: string[]; duplicate_of?: string;
}, currentGoal = 1) {
  if (intent.op === "assign" && (task?.state !== "queued" || task.worker || task.blocked_by ||
    task.duplicate_of || task.waiting_for?.length)) return false;
  return !!task && !task.dispute && server === intent.server && room === intent.room &&
    currentGoal === intent.currentGoal && (task.goal_version ?? 1) === intent.goal &&
    task.id === intent.id && task.version === intent.version && task.worker === intent.worker &&
    task.department === intent.department && task.state === intent.state;
}

export type ReportingStep = { member: string; team?: Department; role: "Employee" | "Lead" | "Director" };

export function reportingLine(p: Project, department: string, employee = "") {
  const steps: ReportingStep[] = [];
  const teams = new Map(p.departments.map(team => [team.id,team]));
  const seen = new Set<string>();
  const members = new Set<string>();
  let t = teams.get(department);
  if (!t) return { steps, complete:false };
  if (employee && employee !== t.lead) {
    if (!t.staff.includes(employee)) return { steps, complete:false };
    steps.push({member:employee,team:t,role:"Employee"});
    members.add(employee);
  }
  while (t) {
    if (!t.lead || seen.has(t.id) || members.has(t.lead)) return {steps,complete:false};
    seen.add(t.id);
    members.add(t.lead);
    const director = p.director === t.lead;
    steps.push({member:t.lead,team:t,role:director ? "Director" : "Lead"});
    if (director) return {steps,complete:!t.parent};
    if (!t.parent) {
      if (!p.director || members.has(p.director)) return {steps,complete:false};
      steps.push({member:p.director,role:"Director"});
      return {steps,complete:true};
    }
    t = teams.get(t.parent);
  }
  return { steps, complete:false };
}

export function handoffTeams(p: Project,t: Task) {
  if (!t.from) return;
  const source = p.tasks.find(job => job.id === t.from && job.state === "accepted");
  const from = p.departments.find(d => d.id === source?.department);
  const to = p.departments.find(d => d.id === t.department);
  if (from && to && from.id !== to.id) return {from,to};
  return undefined;
}

export type Snapshot = { projects?: ProjectView[]; server_id: string; rooms: Project[]; people: Person[] };
export type Job = { project: Project; task: Task; blocked: boolean; missingExecution: boolean; missingReview: boolean };
export const statusText = {
  working: "Working", assigned: "Not started", queued: "Unassigned", review: "In review",
  stopping: "Stopping", accepted: "Accepted", cancelled: "Cancelled",
  blocked: "Blocked", idle: "Available", active: "Client busy", unavailable: "Unavailable",
};
export type State = keyof typeof statusText;
export const closed = (t: Task) => t.state === "accepted" || t.state === "cancelled";
export const seatKey = (slug: string, id: string) => slug + "/" + id;
export const jobKey = (job: Job) => seatKey(job.project.room, job.task.id);
export const taskState = (job: Job) => job.blocked ? "blocked" : job.task.state;

export type Employee = Person & {
  state: State; execution: Job[]; submitted: Job[]; reviews: Job[]; reservedElsewhere?: boolean;
};

export function summarize(data: Snapshot, blockedWait: (wait: WaitReason) => boolean) {
  const seats = new Map<string, Employee>();
  const rosters = new Map<string,Map<string,string>>();
  const people: Employee[] = data.people.map(person => {
    const row: Employee = { ...person, state: "unavailable", execution: [], submitted: [], reviews: [] };
    for (const seat of person.seats) {
      seats.set(seatKey(seat.room, seat.member_id), row);
      const roster = rosters.get(seat.room) ?? new Map<string,string>();
      roster.set(seat.member_id, person.name);
      rosters.set(seat.room,roster);
    }
    return row;
  });
  for (const [room, roster] of rosters) rosters.set(room,staffLabels(roster));
  const seatName = (seat: Seat) => rosters.get(seat.room)?.get(seat.member_id);
  const personName = (row: Employee, channel = "") => {
    if (channel) {
      const seat = row.seats.find(s => s.room === channel);
      return seat ? seatName(seat) ?? row.name : row.name;
    }
    let first: Seat | undefined;
    for (const seat of row.seats) {
      if (seatName(seat) !== row.name && (!first || seat.room < first.room)) first = seat;
    }
    return first ? seatName(first) ?? row.name : row.name;
  };
  const lookup = (project: Project, member: string) => seats.get(seatKey(project.room, member));
  const name = (p: Project, member: string) => !member ? "Unassigned" :
    member === "human_" + p.room ? "Owner" : rosters.get(p.room)?.get(member) ?? "Former member";
  const jobs: Job[] = [];
  const held = new Set(data.rooms.filter(p => p.held).map(p => p.room));
  for (const project of data.rooms) {
    for (const task of project.tasks) {
      const worker = lookup(project, task.worker);
      const seat = worker?.seats.find(s => s.room === project.room);
      const executing = ["working", "assigned", "stopping"].includes(task.state);
      const missingExecution = task.state === "assigned" && !!seat && !seat.can_execute;
      const reviewer = task.state === "review" && !task.peer_review ? lookup(project, task.reviewer) : undefined;
      const reviewSeat = reviewer?.seats.find(s => s.room === project.room && s.member_id === task.reviewer);
      const missingReview = !!reviewSeat && (reviewSeat.chat_only || reviewSeat.work_roles?.includes("review") === false);
      const blocked = !closed(task) && Boolean(missingExecution || missingReview || project.held || task.retired_inputs?.length || task.waiting_for?.length || task.blocked_by ||
        task.duplicate_of || (task.wait && (blockedWait(task.wait) || task.wait.reason === "question_wait")) ||
        (executing && (seat?.muted || seat?.status === "offline")));
      const job = { project, task, blocked, missingExecution, missingReview };
      jobs.push(job);
      if (executing) {
        worker?.execution.push(job);
        if (task.replacement && task.replacement !== task.worker) lookup(project, task.replacement)?.execution.push(job);
      } else if (task.state === "review") {
        worker?.submitted.push(job);
        reviewer?.reviews.push(job);
      }
    }
  }
  for (const row of people) {
    const tasks = row.execution;
    if (tasks.some(j => j.blocked)) row.state = "blocked";
    else if (tasks.some(j => j.task.state === "working")) row.state = "working";
    else if (tasks.some(j => j.task.state === "stopping" && lookup(j.project, j.task.worker) === row)) row.state = "stopping";
    else if (tasks.length) row.state = "assigned";
    else if (row.seats.some(s => s.status === "working" || s.status === "thinking")) row.state = "active";
    else if (row.seats.some(s => s.can_execute && !s.muted && s.status !== "offline" && !held.has(s.room))) row.state = "idle";
  }
  const priority: State[] = ["blocked", "assigned", "working", "stopping", "active", "idle", "unavailable"];
  people.sort((a,b) => priority.indexOf(a.state) - priority.indexOf(b.state) || a.name.localeCompare(b.name));
  return { people, jobs, lookup, name, personName };
}

export type Model = ReturnType<typeof summarize>;

export function upcomingRows(project: Project, model: Model) {
  return (project.upcoming ?? []).map(item => {
    const person = model.lookup(project,item.worker);
    const reservedElsewhere = !!person && (!!person.reservedElsewhere ||
      person.execution.some(job => job.project.room !== project.room));
    return { item, team: project.departments.find(d => d.id === item.department)?.name ?? item.department,
      worker: model.name(project,item.worker), ready: item.reason === "ready", reservedElsewhere };
  });
}

type PlannedDelivery = ReturnType<typeof upcomingRows>[number] & { project: Project };

export function plansByEmployee(projects: Project[], model: Model) {
  const groups = new Map<string,PlannedDelivery[]>();
  for (const project of projects) {
    for (const row of upcomingRows(project,model)) {
      const person = model.lookup(project,row.item.worker);
      if (!person) continue;
      const list = groups.get(person.id) ?? [];
      list.push({...row,project});
      groups.set(person.id,list);
    }
  }
  return groups;
}

export function reservationLabel(person: Employee, plans: readonly PlannedDelivery[] = []) {
  if (person.reservedElsewhere) return "Reserved outside this view";
  return plans.some(row => row.reservedElsewhere) ? "Reserved in another channel" : "";
}

export function accountForOtherChannels(current: Model, visible: Model) {
  const all = new Map(visible.people.map(person => [person.id,person]));
  for (const row of current.people) {
    const global = all.get(row.id);
    if (!global) continue;
    if (row.state === "idle" && global.state !== "idle") row.state = "unavailable";
    if (!row.execution.length && global.execution.length) row.reservedElsewhere = true;
  }
}

export function staffCapacity(p: Project, team: Department, model: Model) {
  const staff = new Set(team.staff.filter(id => id !== team.lead));
  let available = 0;
  let reserved = 0;
  for (const id of staff) {
    const person = model.lookup(p,id);
    const seat = person?.seats.find(s => s.room === p.room && s.member_id === id);
    if (!seat || !person) continue;
    if (person.execution.length || person.reservedElsewhere) reserved++;
    else if (!p.held && person.state === "idle" && seat.can_execute && !seat.chat_only &&
        !seat.muted && seat.status !== "offline") available++;
  }
  const limit = team.capacity;
  const vacant = limit !== undefined && Number.isSafeInteger(limit) && limit >= staff.size ? limit - staff.size : undefined;
  const jobs = p.tasks.filter(t => t.department === team.id && !closed(t));
  return { assigned:staff.size, available, reserved, vacant,
    review:jobs.filter(t => t.state === "review").length,
    queued:jobs.filter(t => t.state === "queued").length };
}
export type Link = { from: string; to: string; type: "input" | "handoff" | "conflict" | "duplicate" | "replacement" };
export const box = { width: 216, height: 100, dx: 264, dy: 122 };

export function dependencies(jobs: Job[]) {
  const ids = new Map(jobs.map(job => [job.task.id, job]));
  const links: Link[] = [];
  const suggestions = new Set<string>();
  for (const { task: t } of jobs) {
    const add = (from: string | undefined, type: Link["type"]) => {
      if (from && from !== t.id && ids.has(from)) links.push({ from, to: t.id, type });
    };
    for (const id of new Set(t.depends_on)) add(id, "input");
    add(t.from, "handoff");
    add(t.blocked_by, "conflict");
    add(t.duplicate_of, "duplicate");
    for (const ref of t.retired_inputs ?? []) {
      if (ref.reason !== "cancelled" || !ref.replacement || !t.depends_on.includes(ref.id) || !ids.has(ref.id) || !ids.has(ref.replacement)) continue;
      const key = ref.id + "/" + ref.replacement;
      if (suggestions.has(key)) continue;
      suggestions.add(key);
      links.push({ from:ref.id, to:ref.replacement, type:"replacement" });
    }
  }
  const fanout = new Map<string, string[]>();
  const remaining = new Map<string, number>();
  const level = new Map<string, number>();
  for (const { from, to } of links) {
    if (!fanout.has(from)) fanout.set(from, []);
    fanout.get(from)!.push(to);
    remaining.set(to, (remaining.get(to) ?? 0) + 1);
  }
  const queue = [...ids.keys()].filter(id => !remaining.has(id));
  for (const id of queue) {
    for (const to of fanout.get(id) ?? []) {
      level.set(to, Math.max(level.get(to) ?? 0, (level.get(id) ?? 0) + 1));
      remaining.set(to, remaining.get(to)! - 1);
      if (!remaining.get(to)) queue.push(to);
    }
  }
  const columns = new Map<number, number>();
  const nodes = new Map<string, { x: number; y: number; job: Job }>();
  let width = 0, height = 0;
  for (const [id, job] of ids) {
    const col = level.get(id) ?? 0;
    const row = columns.get(col) ?? 0;
    columns.set(col, row + 1);
    const x = col * box.dx, y = row * box.dy;
    nodes.set(id, { x, y, job });
    width = Math.max(width, x + box.width);
    height = Math.max(height, y + box.height);
  }
  return { nodes, links, width, height };
}
