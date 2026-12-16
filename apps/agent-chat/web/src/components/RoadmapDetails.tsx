import { CalendarClock, Check, ChevronRight, CircleCheck, ListChecks, ListTodo, Plus } from "lucide-react";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import type { RoadmapItem } from "../types/domain";
import { itemProgress, toggleCheck } from "../roadmapChecks";

const inline = ["p", "strong", "em", "code", "a", "del", "br"];
function Markdown({ text, compact = false }: { text: string; compact?: boolean }) {
  return (
    <ReactMarkdown
      remarkPlugins={[remarkGfm]}
      allowedElements={
        compact
          ? inline
          : [
              ...inline,
              "ul",
              "ol",
              "li",
              "blockquote",
              "pre",
              "h2",
              "h3",
              "h4",
              "hr",
              "table",
              "thead",
              "tbody",
              "th",
              "tr",
              "td",
            ]
      }
      unwrapDisallowed
      skipHtml
      components={{
        a: ({ href, children }) =>
          href && /^https?:\/\//i.test(href) ? (
            <a href={href} target="_blank" rel="noopener noreferrer">
              {children}
            </a>
          ) : (
            <>{children}</>
          ),
      }}
    >
      {text}
    </ReactMarkdown>
  );
}

function Stamp({ at, short = false }: { at: string; short?: boolean }) {
  const date = new Date(at);
  if (!Number.isFinite(date.getTime())) return null;
  return (
    <time title={date.toLocaleString()} dateTime={at}>
      {date.toLocaleString(
        undefined,
        short
          ? { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }
          : { dateStyle: "medium", timeStyle: "short" },
      )}
    </time>
  );
}

export function ProgressIcon({ value }: { value: number }) {
  return (
    <svg
      viewBox="0 0 20 20"
      width="18"
      height="18"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      aria-hidden
    >
      <circle cx="10" cy="10" r="8" opacity=".32" />
      <circle
        cx="10"
        cy="10"
        r="8"
        transform="rotate(-90 10 10)"
        pathLength="1"
        strokeDasharray={value + " 1"}
        strokeLinecap="round"
      />
      <path d="m6.5 10 2.4 2.4 4.8-5" strokeLinecap="round" strokeLinejoin="round" opacity=".35" />
      <path
        d="m6.5 10 2.4 2.4 4.8-5"
        strokeLinecap="round"
        strokeLinejoin="round"
        pathLength="1"
        strokeDasharray={value + " 1"}
      />
    </svg>
  );
}

export function RoadmapStats({ item }: { item: RoadmapItem }) {
  const { linked, done, total } = itemProgress(item);
  return (
    <span className="roadmap-stats">
      {total > 0 && (
        <span title={linked.length ? "Accepted tasks" : "Completed checks"} className="roadmap-fraction">
          {linked.length ? <ListTodo size={13} /> : <ListChecks size={14} />}
          {done}/{total}
        </span>
      )}
      <Stamp at={item.updated_at} short />
    </span>
  );
}

export function RoadmapDetails({
  item,
  busy,
  save,
  convert,
  route,
  openWork,
  children,
}: {
  item: RoadmapItem;
  busy: boolean;
  save?: (details: string) => void;
  convert?: () => void;
  route?: () => void;
  openWork: (slug: string, id?: string) => void;
  children?: React.ReactNode;
}) {
  const { checks, linked, accepted } = itemProgress(item);
  return (
    <div className="roadmap-details">
      {checks.total > 0 && (
        <div className="roadmap-check-progress">
          <ListChecks size={16} />
          <strong>Checks</strong>
          <div
            role="progressbar"
            aria-label="Completed checks"
            aria-valuemin={0}
            aria-valuemax={checks.total}
            aria-valuenow={checks.done}
          >
            <span style={{ width: (100 * checks.done) / checks.total + "%" }} />
          </div>
          <b>
            {checks.done} of {checks.total}
          </b>
        </div>
      )}
      {checks.parts.length > 0 && (
        <div className="roadmap-parts">
          {checks.parts.map((part, index) =>
            part.type === "note" ? (
              <div className="roadmap-prose" key={index}>
                <Markdown text={part.text} />
              </div>
            ) : (
              <div
                className="roadmap-check"
                key={part.offset}
                data-checked={part.checked}
                style={{ marginInlineStart: part.depth * 14 }}
              >
                <button
                  type="button"
                  role="checkbox"
                  aria-checked={part.checked}
                  aria-label={part.text}
                  disabled={busy || !save}
                  onClick={() => save?.(toggleCheck(item.details ?? "", part))}
                >
                  <span>{part.checked && <Check size={12} strokeWidth={3} />}</span>
                </button>
                <div>
                  <Markdown text={part.text} compact />
                </div>
              </div>
            ),
          )}
        </div>
      )}
      {Boolean(item.tasks?.length) && (
        <section className="roadmap-work">
          <header>
            <ListTodo size={15} />
            <strong>Linked tasks</strong>
            {linked.length > 0 && (
              <span>
                {accepted} of {linked.length} accepted
              </span>
            )}
          </header>
          {item.tasks!.map((task) => (
            <button
              type="button"
              key={task.room + "/" + task.id}
              onClick={() => openWork(task.room, task.id)}
            >
              {task.state === "accepted" ? <CircleCheck size={14} /> : <ChevronRight size={14} />}
              <span>{task.title}</span>
              <small>
                #{task.room} / {task.id} ·{" "}
                {(task.round ?? 0) < (item.rework_count ?? 0) ? "Previous round" : task.state}
              </small>
            </button>
          ))}
        </section>
      )}
      {children}
      <footer>
        <span>
          <CalendarClock size={14} /> <Stamp at={item.updated_at} />
          {item.updated_by && <span> · {item.updated_by}</span>}
        </span>
        {(route || convert) && (
          <div className="route-actions">
            {route && (
              <button className="secondary" type="button" disabled={busy} onClick={route}>
                <ChevronRight size={15} /> Route to roadmap
              </button>
            )}
            {convert && (
              <button className="secondary" type="button" disabled={busy} onClick={convert}>
                <Plus size={15} /> Create task
              </button>
            )}
          </div>
        )}
      </footer>
    </div>
  );
}
