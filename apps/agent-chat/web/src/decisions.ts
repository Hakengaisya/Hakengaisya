export const decisionLabels = {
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
  blocking?: boolean;
  project?: string;
  task?: string;
  version?: number;
};

export function visibleDecisions(
  rows: PendingDecision[],
  names: Map<string, string>,
  channel: string,
  query: string,
) {
  const term = query.trim().toLowerCase();
  return rows.filter(item =>
    names.has(item.room) && (!item.project || names.has(item.project)) &&
    (!channel || channel === item.room || channel === item.project) &&
    [item.title, item.author, names.get(item.room), names.get(item.project ?? ""),
      item.task, item.message_seq && "#" + item.message_seq, decisionLabels[item.action]]
      .join(" ").toLowerCase().includes(term)
  );
}
