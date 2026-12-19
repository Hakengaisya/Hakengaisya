import type { WorkRole } from "./types/domain";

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
