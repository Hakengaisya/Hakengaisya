export type NoteScope = "employee" | "department" | "project";

export type WorkNote = {
  id: number;
  record_id: number;
  scope: NoteScope;
  actor: string;
  author: string;
  at: string;
  finding: string;
  evidence: string;
  next: string;
  supersedes?: number;
  replaced?: boolean;
};

export type WorkRecord = {
  id: number;
  room: string;
  channel: string;
  revision: number;
  seq: number;
  at: string;
  action: string;
  actor: string;
  author: string;
  task?: string;
  title: string;
  version?: number;
  goal_version?: number;
  department?: string;
  team?: string;
  worker?: string;
  employee?: string;
  previous?: string;
  task_type?: string;
  difficulty?: string;
  attempt?: number;
  historical?: boolean;
  notes?: WorkNote[];
  missing_note?: NoteScope;
  comparison?: { task: string; seq: number; earlier_returns: number; current_returns: number };
  can_write?: NoteScope[];
};

export type HistoryPage = { records: WorkRecord[]; next_before?: number };

const milestones: Record<string, string> = {
  open: "Opened project", revise_goal: "Changed goal", intake: "Registered work",
  department: "Formed department", rename_department: "Renamed department",
  remove_department: "Closed department", staff: "Added employee", release: "Released employee",
  create: "Created task", assign: "Assigned", claim: "Claimed", start: "Started",
  submit: "Submitted", vote: "Peer review", accept: "Accepted", return: "Returned",
  revise: "Revised", cancel: "Cancelled", stopped: "Stopped", handoff: "Handed off",
  follow_up: "Followed up", offer_handoff: "Offered handoff",
};

export function eventLabel(event: string) {
  return milestones[event] ?? event.replaceAll("_", " ");
}

export const scopeLabels: Record<NoteScope, string> = {
  employee: "Employee log", department: "Department log", project: "Project record",
};

export function historyMatches(item: WorkRecord, term: string, kind: string) {
  const note = item.notes ?? [];
  if (kind === "rework" && item.action !== "return" && !(item.attempt && item.attempt > 1)) return false;
  if (kind === "notes" && note.length === 0) return false;
  if (kind === "missing" && !item.missing_note) return false;
  if (kind === "decisions" && !["accept", "return", "revise_goal", "revise", "cancel", "dispute_verdict"].includes(item.action)) return false;
  return [item.title, item.channel, item.author, item.employee, item.task, item.team, item.task_type,
    eventLabel(item.action), ...note.flatMap(n => [n.author, n.finding, n.evidence, n.next])]
    .join(" ").toLowerCase().includes(term.trim().toLowerCase());
}
