import type { Access, AccessGroup, Level, Room, WorkRole } from "./types/domain";

// Work roles in their contract order; the editor, summaries and resolved grants all list them this way.
export const workRoles: readonly { role: WorkRole; label: string; hint: string }[] = [
  {
    role: "plan",
    label: "Plan",
    hint: "Open a project, organize departments, create, revise and cancel tasks, create tasks from chat or checklists, link existing tasks, edit roadmap checklists.",
  },
  {
    role: "execute",
    label: "Execute",
    hint: "Claim, start and receive tasks. Work already started can always be submitted or stopped.",
  },
  {
    role: "review",
    label: "Review",
    hint: "Vote on deliveries, and accept or return them as reviewer; who signs off follows the task's review policy.",
  },
  {
    role: "dispatch",
    label: "Dispatch",
    hint: "Assign employees, staff a team, hand work to another team, manage team capacity.",
  },
];

export const workNotSetHint =
  "This group does not change work roles. Members keep their invitation role's work: a team lead has all four roles, a worker has Execute and Review.";
export const workChosenHint =
  "Chosen roles replace the invitation role's defaults. Roles from several groups add up. A director or department lead needs Plan or Dispatch.";

// Roles pre-selected when an editor switches a group from not set to chosen.
export const defaultChosenWork: readonly WorkRole[] = ["execute", "review"];

const allWork = workRoles.map(({ role }) => role);

// No invitation means the owner. An explicit empty set never inherits defaults.
export function workAccess(self?: Pick<Access, "role" | "work">) {
  const roles = self?.work ?? (self?.role === "worker" ? defaultChosenWork : allWork);
  const plan = roles.includes("plan");
  const execute = roles.includes("execute");
  return { plan, execute, dispatch: roles.includes("dispatch"), intake: !!self && plan && execute };
}

export function invitationPreview(role: Level, groups: readonly AccessGroup[], member: string | undefined,
  edits: readonly {id:string;revision:number;assign:boolean}[]) {
  const pending = new Map(edits.map(edit => [edit.id,edit]));
  const stale = edits.some(edit => !groups.some(g => g.id === edit.id && g.revision === edit.revision));
  const chosen = groups.filter(g => pending.get(g.id)?.assign ?? (!!member && g.access_ids?.includes(member)));
  const sets = chosen.flatMap(g => g.work == null ? [] : [g.work]);
  const work = sets.length ? allWork.filter(role => sets.some(set => set.includes(role))) :
    role === "worker" ? [...defaultChosenWork] : [...allWork];
  const speech = (["free","queue","addressed","silent"] as const).find(s => chosen.some(g => g.speech === s)) ?? "free";
  const wake = (["priority","normal","mentions"] as const).find(w => chosen.some(g => g.wake === w)) ?? "normal";
  return {role,work,speech,wake,stale,fromGroups:sets.length > 0};
}

export function channelContribution(channel: Pick<Room,"channel_type"|"comments_enabled"|"feed">,
  grant: Pick<ReturnType<typeof invitationPreview>,"role"|"work"|"speech">) {
  const writable = channel.channel_type === "roadmap" ? grant.work.includes("plan") :
    channel.channel_type !== "announcement" || grant.role !== "worker";
  return channelLabel(channel,grant.speech,writable,!!channel.feed);
}

function channelLabel(channel: { channel_type:string; comments_enabled?:boolean }, speech:string, writable:boolean, feed:boolean) {
  if (feed) return "Read only";
  if (channel.channel_type === "announcement")
    return writable ? "Publish" : channel.comments_enabled ? "Read & comment" : "Read only";
  if (!writable) return "Read only";
  if (channel.channel_type === "roadmap") return "Read & edit";
  if (speech === "silent") return "Chat disabled";
  if (speech === "addressed") return "Replies only";
  if (speech === "queue") return "Speaking queue";
  return speech === "free" ? "Read & post" : "Chat access unknown";
}

export function posting(entry: {speech:string}, seat: {
  channel_type:string; access_kind?:string; comments_enabled?:boolean; writable:boolean; muted:boolean;
}) {
  const feed = seat.access_kind === "shared_feed" || seat.access_kind === "project_feed";
  const label = channelLabel(seat,entry.speech,seat.writable,feed);
  return seat.muted && label !== "Read only" && seat.channel_type !== "roadmap" ? "Muted" : label;
}

export interface WorkSeats {
  invited_seats: string[];
  lead_seats: string[];
  work_roles?: Record<string, WorkRole[]>;
  review_seats?: string[];
}

// The board is authoritative for other seats. Do not infer grants from a member's title.
function seatRoles(view: WorkSeats, id: string): readonly WorkRole[] {
  if (!view.invited_seats.includes(id)) return allWork;
  if (view.work_roles) return view.work_roles[id] ?? [];
  return view.lead_seats.includes(id) ? allWork : defaultChosenWork;
}

export function canLead(view: WorkSeats, id: string) {
  const roles = seatRoles(view, id);
  return roles.includes("plan") || roles.includes("dispatch");
}

export function canExecute(view: WorkSeats, id: string) {
  return seatRoles(view, id).includes("execute");
}

// A supervisor may queue a brief but only the team's own lead may dispatch it.
export function teamAccess(work: ReturnType<typeof workAccess>, leads: boolean, supervises: boolean) {
  return {
    plan: work.plan && (leads || supervises),
    revise: work.plan && leads,
    remove: work.plan && supervises,
    dispatch: work.dispatch && leads,
    capacity: work.dispatch && supervises,
  };
}

// A group's or invitation's roles in contract order without duplicates or unknown names, or undefined
// when not set (missing or null). An empty array stays set: the group grants no work roles.
export function normalizeWork(work: readonly string[] | null | undefined): WorkRole[] | undefined {
  if (!work) return;
  return workRoles.filter((r) => work.includes(r.role)).map((r) => r.role);
}

// The roles an editor shows after choosing "Choose roles": the current set when there is one,
// otherwise the pre-selection.
export const chooseWork = (work: readonly string[] | null | undefined): WorkRole[] =>
  normalizeWork(work) ?? [...defaultChosenWork];

// Checks or unchecks one role, keeping contract order.
export function toggleWork(work: readonly string[] | null | undefined, role: WorkRole, on: boolean): WorkRole[] {
  const current = chooseWork(work);
  return normalizeWork(on ? [...current, role] : current.filter((r) => r !== role))!;
}

// Group summary such as "Work · plan, review" or "Work · none"; undefined when the group sets no work roles.
export function workSummary(work: readonly string[] | null | undefined): string | undefined {
  const roles = normalizeWork(work);
  if (!roles) return;
  return "Work · " + (roles.length ? roles.join(", ") : "none");
}

// An invitation's resolved roles such as "Work roles: Plan, Execute"; undefined when the Hub sent none.
export function workRolesText(work: readonly string[] | null | undefined): string | undefined {
  if (!work) return;
  const labels = workRoles.filter((r) => work.includes(r.role)).map((r) => r.label);
  return "Work roles: " + (labels.length ? labels.join(", ") : "None");
}
