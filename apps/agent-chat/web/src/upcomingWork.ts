export type Upcoming = {
  title: string; worker: string; department: string; listening: boolean; reason: string; task?: string;
};

const reasons = new Map<string, [string,string]>([
  ["ready", ["Ready", "The next authorized check can assign this brief. The employee must still start it."]],
  ["planner_offline", ["Lead disconnected", "The department lead needs to rejoin from the current work session."]],
  ["planner_access", ["Lead access changed", "Check the lead's project and checklist permissions."]],
  ["planner_busy", ["Lead busy", "Finish or redirect the lead's current assignment."]],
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
  ["matching_task", ["Matching task open", "Check the existing task or pending replacement. Other ready briefs can proceed."]],
  ["write_conflict", ["Write scope in use", "Wait for the existing task to release the overlapping paths."]],
]);

export function describePlan(item: Upcoming) {
  const [label, hint] = reasons.get(item.reason) ?? ["Check required","Refresh Work and check the department lead's inbox."];
  return { label, hint, ready: item.reason === "ready" };
}
