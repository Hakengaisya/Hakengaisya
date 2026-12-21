import { ArrowUpRight, ClipboardCheck, GitMerge, ListOrdered, MessageCircleQuestion, Scale, UsersRound } from "lucide-react";
import { decisionLabels, type PendingDecision } from "../decisions";
import "../styles/decision-queue.css";

const icons = {
  capacity: UsersRound, answer: MessageCircleQuestion, approval: ClipboardCheck, rank: ListOrdered,
  review: ClipboardCheck, merge: GitMerge, review_and_merge: ClipboardCheck, verdict: Scale,
};

export function DecisionQueue({ items, names, all, showAll, openMessage, openWork }: {
  items: PendingDecision[];
  names: Map<string, string>;
  all: boolean;
  showAll: () => void;
  openMessage: (slug: string, seq: number) => void;
  openWork: (slug: string, id: string) => void;
}) {
  if (!items.length) return null;
  const rows = all ? items : items.slice(0, 3);
  return (
    <section className="decision-queue" aria-label="Needs your decision">
      <header>
        <h2>Needs your decision <span>{items.length}</span></h2>
        {rows.length < items.length && (
          <button type="button" onClick={showAll}>Show all {items.length}</button>
        )}
      </header>
      {rows.map(item => {
        const Icon = icons[item.action] ?? MessageCircleQuestion;
        const { task, project, message_seq: seq } = item;
        const team = item.action === "capacity" ? item.department : undefined;
        const destination = seq ? "#" + seq : team ? team + " · Request " + item.version : task + " · v" + item.version;
        const title = team ? item.title + " · " + item.current_capacity + " → " + item.requested_capacity + " seats" : item.title;
        return (
          <div className="decision-entry" key={item.question_id ?? item.room + "/" + (team ?? task)}>
            <button type="button" className="decision-source"
              onClick={() => seq ? openMessage(item.room, seq) : openWork(item.room, team ?? task ?? "")}
              aria-label={`Open ${decisionLabels[item.action]} · ${title} · ${item.author} · ${names.get(item.room)} ${destination}`}>
              <Icon size={18} aria-hidden />
              <span className="decision-copy">
                <span className="decision-kind">
                  {item.blocking && <b>Blocking</b>}
                  {decisionLabels[item.action]}
                </span>
                <strong>{title}</strong>
                <span className="decision-origin">{item.author} · {names.get(item.room)} {destination}</span>
              </span>
              <ArrowUpRight size={16} aria-hidden />
            </button>
            {task && project && seq && (
              <button className="decision-task" type="button" onClick={() => openWork(project, task)}
                aria-label={`Open ${task} in Work · ${names.get(project)}`}>
                {task} · v{item.version}
              </button>
            )}
          </div>
        );
      })}
    </section>
  );
}
