export type Upcoming = {
  goal_version?: number; current_goal?: number;
  retired_input_ids?: string[];
  title: string; worker: string; department: string; listening: boolean; reason: string; task?: string;
};

export type OwnerPlan = Upcoming & { reference: string; owner_held: boolean; lead_held: boolean; source_title: string; todo_title: string };
export function ownerPlan(item: Upcoming): item is OwnerPlan {
  const row = item as Partial<OwnerPlan>;
  return typeof row.reference === "string" && /^[0-9a-f]{64}$/.test(row.reference) &&
    typeof row.owner_held === "boolean" && typeof row.lead_held === "boolean" &&
    typeof row.source_title === "string" && typeof row.todo_title === "string";
}

export type OwnerTodo = { project:string; reference:string; revision:number; room:string; item:string };

export function currentTodo(target: OwnerTodo, room: string, plan: OwnerPlan, revision: number) {
  return target?.project === room && target.reference === plan.reference && target.revision === revision &&
    plan.reason === "todo_pending" && !plan.lead_held && !plan.owner_held &&
    Number.isSafeInteger(revision) && revision > 0 &&
    typeof target.room === "string" && /^[a-z0-9][a-z0-9-]{0,47}$/.test(target.room) && target.room !== room &&
    typeof target.item === "string" && /^rm_[0-9abcdefghjkmnpqrstvwxyz]{13}$/.test(target.item);
}

export type Replacement = { id: string; label: string; blocked?: string };
export type PlanMove = { revision: number; worker?: Replacement };

export function validPlanMove(plan: OwnerPlan, move: PlanMove, current: number, candidates: Replacement[]) {
  const chosen = move.worker;
  if (earlierPlanGoal(plan) || !chosen || chosen.blocked || chosen.id === plan.worker || !chosen.id || !Number.isSafeInteger(current) ||
      current < 1 || move.revision !== current) return false;
  const matches = candidates.filter(c => c.id === chosen.id);
  return matches.length === 1 && matches[0]?.label === chosen.label && !matches[0].blocked;
}

export function currentPlan(items: Upcoming[], selection: OwnerPlan) {
  const found = items.filter(ownerPlan).filter(item => item.reference === selection.reference);
  return found.length === 1 && found[0]?.owner_held === selection.owner_held &&
    found[0].goal_version === selection.goal_version && found[0].current_goal === selection.current_goal &&
    found[0].lead_held === selection.lead_held && found[0].department === selection.department &&
    found[0].worker === selection.worker && found[0].title === selection.title &&
    found[0].source_title === selection.source_title && found[0].todo_title === selection.todo_title;
}

const reasons = new Map<string, [string,string]>([
  ["ready", ["Ready", "The next authorized check can assign this brief. The employee must still start it."]],
  ["planner_offline", ["Lead disconnected", "The department lead needs to rejoin from the current work session."]],
  ["planner_access", ["Lead access changed", "Check the lead's project and checklist permissions."]],
  ["planner_busy", ["Lead busy", "Finish or redirect the lead's current assignment."]],
  ["owner_held", ["Paused by owner", "Only the project owner can release this pause. Other plans can continue."]],
  ["plan_held", ["Paused by lead", "Only this plan is paused. Its lead can resume it when ready."]],
  ["channel_held", ["Project on hold", "Check the project pause and turn limit."]],
  ["checklist_held", ["Checklist on hold", "Check both lists for a pause or a turn limit."]],
  ["scope_changed", ["Scope changed", "Check the goal and reporting line before preparing another brief."]],
  ["source_changed", ["Roadmap changed", "Review the latest source and withdraw the outdated plan."]],
  ["todo_full", ["Todo list full", "Withdraw this brief and prepare it for another list. Other ready lists can continue."]],
  ["todo_pending", ["Existing Todo", "Finish this list first. Other ready lists can continue."]],
  ["queued", ["Queued task first", "Assign or claim the existing task."]],
  ["worker_busy", ["Employee busy", "Wait for the current execution to finish or choose a different employee."]],
  ["worker_missing_execute", ["Execution role required", "Check the employee's current work roles."]],
  ["worker_unavailable", ["Employee unavailable", "Check whether the seat is offline, muted or limited to chat."]],
  ["brief_text_invalid", ["Brief needs editing", "Withdraw this brief and prepare it again with a valid title, acceptance and write paths."]],
  ["input_pending", ["Waiting for input", "This brief can proceed after all required deliveries are accepted."]],
  ["input_retired", ["Input unavailable", "The original lead needs to check this prerequisite before the plan can proceed."]],
  ["matching_task", ["Matching task open", "Check the existing task or pending replacement. Other ready briefs can proceed."]],
  ["write_conflict", ["Write scope in use", "Wait for the existing task to release the overlapping paths."]],
]);

export type BlockerTask = { id: string; version: number; state: string; department: string };
export type InputJob = BlockerTask & {
  superseded_by?: string; supersedes?: {id:string}; dispute?: string; result?: string;
};
export type BlockerTarget = BlockerTask & { room: string; retiredInput?: string };

type InputLink = { target: BlockerTarget; label: string };
type RetiredPlan = { id: string; links: InputLink[]; hint: string };

export function retiredPlans(room: string, item: Pick<Upcoming,"department"|"reason"|"task"|"retired_input_ids">, jobs: readonly InputJob[]): RetiredPlan[] {
  if (!room || !item.department || ["ready","channel_held","planner_access"].includes(item.reason)) return [];
  // Older Hubs only report the primary blocked task.
  const ids = item.retired_input_ids ?? (item.reason === "input_retired" && item.task ? [item.task] : []);
  if (!Array.isArray(ids) || !ids.length || ids.length > 12) return [];
  const byID = new Map<string,InputJob | undefined>();
  for (const job of jobs) byID.set(job.id,byID.has(job.id) ? undefined : job);
  const get = (id: string) => {
    const task = byID.get(id);
    if (task && typeof id === "string" && /^T[1-9]\d*[a-z]?$/.test(id) && task.department === item.department && !task.dispute &&
      Number.isSafeInteger(task.version) && task.version > 0) return task;
    return undefined;
  };
  return [...new Set(ids)].flatMap(id => retiredPlan(room, id, get) ?? []);
}

function retiredPlan(room: string, input: string, get: (id:string) => InputJob | undefined): RetiredPlan | undefined {
  const link = ({id,version,department,state}:InputJob,label:string): InputLink => ({
    target:{room,id,version,department,state,retiredInput:input}, label,
  });
  const original = get(input);
  if (!original || (original.state !== "cancelled" && original.state !== "stopping")) return;
  const links: InputLink[] = [];
  const seen = new Set<string>();
  let current = original;
  if (original.state === "cancelled") links.push(link(original,"Cancelled"));
  while (current.state === "cancelled") {
    if (seen.has(current.id)) return;
    seen.add(current.id);
    if (!current.superseded_by) {
      return {id:input,links,hint:"No replacement is linked. The original lead needs to review this plan."};
    }
    const next = get(current.superseded_by);
    if (!next || next.supersedes?.id !== current.id) return;
    current = next;
  }
  if (current.state === "stopping") {
    return {id:input,links:[...links,link(current,"Stopping")],hint:"Wait for the employee to confirm the stop."};
  }
  if (!["queued","assigned","working","review","accepted"].includes(current.state) ||
      (current.state === "accepted" && !current.result)) return;
  return {id:input,links:[...links,link(current,"Replacement")],
    hint:"The original lead must confirm the replacement for " + input + "."};
}

export function blockerTarget(room: string, item: Upcoming, jobs: readonly InputJob[]): BlockerTarget | undefined {
  if (!room || !item.task || !/^T[1-9]\d*[a-z]?$/.test(item.task)) return;
  const matches = jobs.filter(job => job.id === item.task);
  if (matches.length !== 1) return;
  const task = matches[0];
  if (!task || task.dispute || !Number.isSafeInteger(task.version) || task.version < 1) return;
  const { id, version, state, department } = task;
  const executing = ["assigned", "working", "stopping"].includes(state);
  const reserved = executing || state === "review";
  const linked = (item.reason === "planner_busy" && executing) ||
    (item.reason === "queued" && state === "queued") ||
    (item.reason === "input_pending" && department === item.department && ["queued", "assigned", "working", "review"].includes(state)) ||
    (item.reason === "matching_task" && department === item.department && (reserved || state === "queued")) ||
    (item.reason === "write_conflict" && reserved);
  if (!linked) return;
  return { room, id, version, state, department };
}

export function currentBlocker(room: string, target: BlockerTarget, jobs: readonly InputJob[]) {
  if (target.retiredInput) {
    const source = {department:target.department,reason:"input_retired",task:target.retiredInput};
    if (!retiredPlans(room,source,jobs)[0]?.links.some(link => link.target.id === target.id)) return false;
  }
  const matches = jobs.filter(job => job.id === target.id);
  const job = matches[0];
  return room === target.room && matches.length === 1 && !!job && !job.dispute && job.version === target.version &&
    job.department === target.department && job.state === target.state;
}

// Keep browser anchoring from looking like a manual scroll while either initial list is pending.
export function trackWorkJump(panel: HTMLElement, card: HTMLElement, pending: { plans: boolean; tasks: boolean }) {
  let position = panel.scrollTop;
  const active = card.ownerDocument.activeElement;
  const controller = new AbortController();
  panel.dataset.workJump = "";
  const cancel = () => {
    controller.abort();
    delete panel.dataset.workJump;
  };
  for (const event of ["wheel", "pointerdown", "touchstart", "keydown"]) {
    panel.addEventListener(event, cancel, { capture:true, passive:true, signal:controller.signal });
  }
  return {
    cancel,
    settle(source: keyof typeof pending) {
      if (controller.signal.aborted || !pending[source]) return;
      pending[source] = false;
      if (panel.scrollTop !== position || !panel.contains(card) || card.dataset.focused !== "true" ||
        card.ownerDocument.activeElement !== active || card.ownerDocument.querySelector("dialog[open]")) {
        cancel();
        return;
      }
      const viewport = panel.getBoundingClientRect();
      const top = card.getBoundingClientRect().top;
      if (top < viewport.top || top + 48 > viewport.bottom) {
        card.scrollIntoView({block:"start"});
        position = panel.scrollTop;
      }
      if (!pending.tasks && !pending.plans) cancel();
    },
  };
}

export type PlanFilter = "All" | "Ready" | "Held";

export function filterPlans(items: Upcoming[], filter: PlanFilter, query: string, labels: {
  team: (id:string) => string; name: (id:string) => string; owner: boolean;
  target: (item: Upcoming) => BlockerTarget | undefined;
  retired?: (item: Upcoming) => RetiredPlan[];
}) {
  const terms = query.trim().normalize("NFKC").toLowerCase().split(/\s+/).filter(Boolean);
  const counts = new Map<string,number>();
  const identity = (item: Upcoming) => JSON.stringify([item.department,item.worker,item.title]);
  for (const item of items) counts.set(identity(item),(counts.get(identity(item)) ?? 0)+1);
  return items.flatMap((item,index) => {
    const {label, hint, ready} = describePlan(item);
    const goal = earlierPlanGoal(item);
    if (filter !== "All" && (filter === "Ready") !== ready) return [];
    const team = labels.team(item.department);
    const worker = labels.name(item.worker);
    const target = labels.target(item);
    const retired = labels.retired?.(item) ?? [];
    const action = labels.owner && ownerPlan(item) ? item : undefined;
    const reference = action && (counts.get(identity(item)) ?? 0) > 1 ? action.reference.slice(0,8) : "";
    if (terms.length) {
      const text = [item.title,team,worker,label,goal,target?.id,...retired.flatMap(r => r.links.map(l => l.label+" "+l.target.id)),item.listening ? "Listening" : "",
        action?.source_title,action?.todo_title,reference].join(" ").normalize("NFKC").toLowerCase();
      if (!terms.every(term => text.includes(term))) return [];
    }
    return [{item,index,team,worker,target,retired,action,reference,goal,label,hint,ready}];
  });
}

export function earlierPlanGoal(item: Upcoming) {
  const {goal_version: saved, current_goal: current} = item;
  if (saved && current && Number.isSafeInteger(saved) && Number.isSafeInteger(current) &&
      saved > 0 && saved < current) return "Saved goal v" + saved + " · Current v" + current;
  return "";
}

export function describePlan(item: Upcoming) {
  if (item.reason === "scope_changed" && earlierPlanGoal(item)) {
    return {label:"Earlier goal", hint:"The original lead can confirm the brief if it still meets the current goal.", ready:false};
  }
  const [label, hint] = reasons.get(item.reason) ?? ["Check required","Refresh Work and check the department lead's inbox."];
  return { label, hint, ready: item.reason === "ready" };
}
