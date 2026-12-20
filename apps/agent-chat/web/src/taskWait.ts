export interface WaitReason {
  for: string;
  reason: string;
  next: string;
  on?: string;
  on_name?: string;
  notice?: "pending" | "delivered" | "read";
  notice_seq?: number;
  question_seq?: number;
  since?: string;
  detail?: string;
}

type Job = {
  id: string;
  version: number;
  state: string;
  worker?: string;
  reviewer?: string;
  department: string;
  goal_version?: number;
};

export type ListedJob = Job & { room: string; wait?: WaitReason };
export type SeatNames = Record<string,Record<string,string>>;

export function taskLabels<T extends ListedJob & { worker_name?:string; reviewer_name?:string }>(
  jobs: T[], byRoom: ReadonlyMap<string,ReadonlyMap<string,string>>,
) {
  return jobs.map(row => {
    const labels = byRoom.get(row.room);
    if (!labels) return row;
    return {
      ...row,
      worker_name: row.worker ? labels.get(row.worker) ?? row.worker_name : row.worker_name,
      reviewer_name: row.reviewer ? labels.get(row.reviewer) ?? row.reviewer_name : row.reviewer_name,
      wait: labeledWait(row.wait,labels),
    };
  });
}

const reasons = new Map<string, string>([
  ["channel_paused", "Channel paused"],
  ["turn_limit", "Turn limit reached"],
  ["duplicate", "Duplicate task"],
  ["inputs_pending", "Waiting for inputs"],
  ["write_conflict", "Write scope in use"],
  ["no_staff", "No eligible employee"],
  ["staff_busy", "Team at capacity"],
  ["nobody_reachable", "No employee reachable"],
  ["unclaimed", "Awaiting a claim"],
  ["owner", "Owner decision needed"],
  ["peer_review", "Waiting for independent reviewers"],
  ["question_wait", "Waiting for a room answer"],
  ["seat_removed", "Employee removed"],
  ["seat_muted", "Employee muted"],
  ["seat_offline", "Employee offline"],
  ["listening", "Listening for work"],
  ["busy", "Seat marked active"],
  ["no_listener", "No listener available"],
  ["wake_unsupported", "Resume unavailable"],
  ["session_busy", "Conversation busy elsewhere"],
  ["wake_pending", "Resume queued"],
  ["waking", "Resuming session"],
  ["wake_failed", "Resume failed"],
  ["wake_interrupted", "Previous resume unconfirmed"],
  ["wake_unanswered", "Resume ended without a read receipt"],
  ["delivered", "Delivered, unread"],
  ["read", "Read, awaiting action"],
  ["worker_idle", "Turn ended before submission"],
]);

const steps = new Map([
  ["claim", "Claim"], ["lead", "Assignment"], ["start", "Start"],
  ["submit", "Delivery"], ["stop", "Stop confirmation"], ["review", "Review"],
]);

const blocked = new Set([
  "channel_paused", "turn_limit", "duplicate", "write_conflict", "inputs_pending", "no_staff", "nobody_reachable",
  "seat_removed", "seat_muted", "seat_offline", "no_listener", "wake_unsupported",
  "wake_failed", "wake_interrupted", "wake_unanswered", "worker_idle",
]);

export function waitDescription(wait: WaitReason) {
  const reason = reasons.get(wait.reason) ?? "Waiting for action";
  const step = steps.get(wait.for) ?? "Next step";
  const notice = wait.notice === "read" ? "Marked read" :
    wait.notice === "delivered" ? "Delivered" : "Pending delivery";
  return { reason, step, notice, blocked: blocked.has(wait.reason) };
}

// The task list and Work can arrive in either order during a change.
export function currentWait(room: string, job: Job, row?: ListedJob, labels?: ReadonlyMap<string,string>) {
  if (!row || row.room !== room || row.id !== job.id || row.version !== job.version ||
    row.state !== job.state || row.department !== job.department ||
    (row.goal_version ?? 1) !== (job.goal_version ?? 1) ||
    (row.worker ?? "") !== (job.worker ?? "") || (row.reviewer ?? "") !== (job.reviewer ?? "") ||
    job.state === "accepted" || job.state === "cancelled") return;
  return labeledWait(row.wait,labels);
}

export function labeledWait(wait?: WaitReason, labels?: ReadonlyMap<string,string>) {
  const label = wait?.on && labels?.get(wait.on);
  return wait && label && label !== wait.on_name ? { ...wait, on_name: label } : wait;
}
