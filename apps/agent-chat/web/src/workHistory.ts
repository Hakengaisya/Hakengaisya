import type { ProjectView } from "./projectViews";

export type NoteScope = "employee" | "department" | "project";

export type LessonSource = {
  note_id: number;
  task: string;
  seq: number;
  version: number;
  next: string;
  evidence: string;
  replaced?: boolean;
};

export const outcomeLabels = {
  verified: "Verified",
  regression: "Regression",
  inconclusive: "Inconclusive",
} as const;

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
  trial?: { source: LessonSource; outcome: keyof typeof outcomeLabels };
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
  suggestions?: LessonSource[];
  comparison?: { lesson_id?: number; task: string; seq: number; earlier_returns: number; current_returns: number };
  can_write?: NoteScope[];
};

export type HistoryPage = { records: WorkRecord[]; next_before?: number; projects?: ProjectView[]; project_scope?: string };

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

export function historyMatches(item: WorkRecord, term: string) {
  const note = item.notes ?? [];
  return [item.title, item.channel, item.author, item.employee, item.task, item.team, item.task_type,
    eventLabel(item.action), ...note.flatMap(n => [n.author, n.finding, n.evidence, n.next, n.trial?.source.task,
      n.trial?.source.next, n.trial?.source.evidence, n.trial && outcomeLabels[n.trial.outcome]])]
    .join(" ").toLowerCase().includes(term.trim().toLowerCase());
}
