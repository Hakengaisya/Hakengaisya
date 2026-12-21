export const decisionLabels = {
  capacity: "Seat request",
  answer: "Question",
  approval: "Approval",
  rank: "Ranking",
  verdict: "Verdict",
  review: "Review",
  merge: "Merge permission",
  review_and_merge: "Review and merge permission",
};

export type PendingDecision = {
  room: string;
  question_id?: string;
  message_seq?: number;
  action: keyof typeof decisionLabels;
  title: string;
  author: string;
  author_seat?: string;
  blocking?: boolean;
  project?: string;
  task?: string;
  department?: string;
  current_capacity?: number;
  requested_capacity?: number;
  version?: number;
};

export function decisionLabelsBySeat(
  rows: PendingDecision[],
  labels: ReadonlyMap<string,ReadonlyMap<string,string>>,
) {
  return rows.map(item => {
    if (!item.author_seat || item.question_id || item.message_seq) return item;
    const direct = item.action === "review" && item.task && item.project === item.room;
    if (!direct && item.action !== "capacity") return item;
    const author = labels.get(item.room)?.get(item.author_seat);
    return author && author !== item.author ? { ...item, author } : item;
  });
}

export function visibleDecisions(
  rows: PendingDecision[],
  names: Map<string, string>,
  channel: string,
  query: string,
) {
  const term = query.trim().toLowerCase();
  return rows.filter(item =>
    names.has(item.room) && (!item.project || names.has(item.project)) &&
    (item.action !== "capacity" || (!!item.department && !item.task && !item.message_seq &&
      !!item.version && Number.isSafeInteger(item.version) && item.version > 0 &&
      !!item.current_capacity && Number.isSafeInteger(item.current_capacity) && item.current_capacity > 0 &&
      !!item.requested_capacity && Number.isSafeInteger(item.requested_capacity) &&
      item.requested_capacity > item.current_capacity && item.requested_capacity <= 1000)) &&
    (!channel || channel === item.room || channel === item.project) &&
    [item.title, item.author, names.get(item.room), names.get(item.project ?? ""),
      item.task, item.department, item.message_seq && "#" + item.message_seq, decisionLabels[item.action]]
      .join(" ").toLowerCase().includes(term)
  );
}
