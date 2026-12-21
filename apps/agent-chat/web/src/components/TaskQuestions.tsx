import { ArrowUpRight, MessageCircleQuestion } from "lucide-react";
import type { QuestionSummary } from "../taskQuestions";

export function TaskQuestions({ rows, all, showAll, openMessage, openWork }: {
  rows: QuestionSummary[]; all: boolean; showAll: () => void;
  openMessage: (slug: string, seq: number) => void; openWork: (slug: string, id?: string) => void;
}) {
  return <section className="personal-follow-ups" aria-label="Supervisor questions">
    <header><MessageCircleQuestion size={17}/><strong>Awaiting your reply</strong><span>{rows.length}</span>
      {!all && rows.length > 3 && <button onClick={showAll}>Show all</button>}
    </header>
    {(all ? rows : rows.slice(0,3)).map(r => <article className="personal-follow" key={r.room + "/" + r.seq}>
      <div>
        <span data-unread={!r.read}>{r.read ? "Read" : r.delivered ? "Delivered" : "Pending delivery"}</span>
        <strong>{r.title}</strong>
        <small className="follow-sender">From <b>{r.from}</b></small>
        <small>{r.channel} · Follow-up #{r.seq} · v{r.version}</small>
      </div>
      <button type="button" aria-label={`Open message #${r.seq} from ${r.from} in ${r.channel}`} onClick={() => openMessage(r.room,r.seq)}>
        Open message<ArrowUpRight size={14}/>
      </button>
      <button type="button" aria-label={`${r.task} in Work · ${r.channel} · Follow-up #${r.seq}`} onClick={() => openWork(r.room,r.task)}>{r.task} in Work</button>
    </article>)}
  </section>;
}
